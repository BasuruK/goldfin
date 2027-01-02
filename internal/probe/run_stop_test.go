package probe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/probe"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newStopAPI is newRunAPI with that many Documents and its own provider.
func newStopAPI(t *testing.T, documents int, provider func(*http.Request)) *runAPI {
	t.Helper()
	a := newRunAPI(t)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &blobstore.Fake{}
	a.serveWith = func(pool *pgxpool.Pool) {
		a.Handler = handler.NewWithRuns(a.runs, pool, box, store, roundTripFunc(func(r *http.Request) (*http.Response, error) {
			a.calls.Add(1)
			provider(r)
			return response(http.StatusOK, []byte(testLLMUsageBody)), nil // Even when the call was cancelled.
		}))
	}
	a.serveWith(a.pool)
	if _, err := a.pool.Exec(t.Context(), `DELETE FROM dataset_documents`); err != nil {
		t.Fatal(err)
	}
	for i := range documents {
		storeDocument(t, a, "d1", fmt.Sprintf("%%PDF-1.4\n%d\n%%%%EOF", i))
	}
	return a
}

func (a *runAPI) send(t *testing.T, method, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, nil))
	if method == http.MethodPost && rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the answer may be cached")
	}
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func (a *runAPI) startID(t *testing.T) string {
	t.Helper()
	code, body := a.start(t)
	var run struct{ ID string }
	if err := json.Unmarshal([]byte(body), &run); err != nil || code != http.StatusCreated {
		t.Fatalf("start: %d %s", code, body)
	}
	return run.ID
}

// stop returns the state that the answer gives.
func (a *runAPI) stop(t *testing.T, runID string) string {
	t.Helper()
	code, body := a.send(t, http.MethodPost, "/api/v1/runs/"+runID+"/stop")
	var run struct{ State string }
	if err := json.Unmarshal([]byte(body), &run); err != nil || code != http.StatusOK {
		t.Errorf("stop: %d %s", code, body)
	}
	return run.State
}

const savedRuns = `SELECT COALESCE(string_agg(r::text || (SELECT string_agg(d::text, '' ORDER BY position) FROM run_documents d WHERE run_id=r.id), ''), '') FROM runs r`

func TestStopKeepsFinishedResultsAndDiscardsLateOnes(t *testing.T) {
	var calls atomic.Int32
	a := newStopAPI(t, 6, func(r *http.Request) {
		if calls.Add(1) > 1 {
			<-r.Context().Done() // Only the stop ends these calls, and their answers come after it.
		}
	})
	id := a.startID(t)
	const counted = `SELECT string_agg(state, '/' ORDER BY state) FROM run_documents`
	for deadline := time.Now().Add(10 * time.Second); a.calls.Load() < 5 || a.query(t, counted) != "completed/pending/running/running/running/running"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("Documents are %s after %d provider calls", a.query(t, counted), a.calls.Load())
		}
	}
	code, body := a.send(t, http.MethodPost, "/api/v1/runs/"+id+"/stop")
	var run map[string]string
	if err := json.Unmarshal([]byte(body), &run); err != nil || code != http.StatusOK || len(run) != 5 || run["id"] != id ||
		run["datasetName"] != "Invoices" || run["state"] != "cancelled" || !strings.HasSuffix(run["startedAt"], "Z") || !strings.HasSuffix(run["finishedAt"], "Z") {
		t.Fatalf("%d %s", code, body)
	}
	saved := a.query(t, savedRuns)
	if got := a.query(t, counted); got != "cancelled/cancelled/cancelled/cancelled/completed/pending" || strings.Count(saved, "extracted") != 1 {
		t.Fatalf("Documents are %s, saved %s", got, saved)
	}
	if code, again := a.send(t, http.MethodPost, "/api/v1/runs/"+id+"/stop"); code != http.StatusOK || again != body {
		t.Fatalf("a second stop: %d %s, want %s", code, again, body)
	}
	a.wantNothingHeld(t) // Waits for the late answers, and for the shutdown's own cleanup.
	if got := a.query(t, savedRuns); got != saved || a.calls.Load() != 5 {
		t.Fatalf("%d provider calls, want 5; saved %s, want %s", a.calls.Load(), got, saved)
	}
}

func TestStopOfAFinishedRunChangesNothing(t *testing.T) {
	a := newStopAPI(t, 2, func(*http.Request) {})
	id := a.startID(t)
	a.wantStates(t, "completed completed/completed")
	saved := a.query(t, savedRuns)
	if state := a.stop(t, id); state != "completed" || a.query(t, savedRuns) != saved {
		t.Fatalf("answered %q, saved %s, want %s", state, a.query(t, savedRuns), saved)
	}
}

func TestStopThatFailsLeavesTheRunExecuting(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	release := make(chan struct{})
	a := newStopAPI(t, 2, func(r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	id := a.startID(t)
	a.wantStates(t, "running running/running")
	for _, unknown := range []string{"unknown", "%00"} {
		if code, body := a.send(t, http.MethodPost, "/api/v1/runs/"+unknown+"/stop"); code != http.StatusNotFound || body != `{"message":"Run not found."}` {
			t.Fatalf("Run %s: %d %s", unknown, code, body)
		}
	}
	// The Run's own statement has already succeeded when this fails.
	for _, sql := range []string{`ALTER TABLE run_documents RENAME COLUMN finished_at TO gone`, `ALTER TABLE run_documents RENAME COLUMN gone TO finished_at`} {
		if strings.HasSuffix(sql, "TO finished_at") {
			if code, body := a.send(t, http.MethodPost, "/api/v1/runs/"+id+"/stop"); code != http.StatusServiceUnavailable || body != `{"message":"Could not confirm that the Run stopped. Try again."}` {
				t.Fatalf("%d %s", code, body)
			}
		}
		if _, err := a.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if got := logs.String(); strings.Count(got, "could not stop a Run") != 1 || !strings.Contains(got, "sqlstate=42703") || strings.Contains(got, "column") {
		t.Fatalf("log: %s", got)
	}
	close(release)
	a.wantStates(t, "completed completed/completed")
}

// startTrace runs onSaved between a start's commit and its execution, and counts the Documents that the Run then tries to start.
type startTrace struct {
	onSaved func()
	saved   atomic.Bool
	tried   atomic.Int32
}

func (s *startTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(data.SQL, "UPDATE run_documents SET state='running'") {
		s.tried.Add(1)
	}
	return ctx
}

func (s *startTrace) TraceQueryEnd(_ context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if data.CommandTag.String() == "COMMIT" && s.saved.CompareAndSwap(false, true) {
		s.onSaved()
	}
}

func TestStopBetweenTheSaveAndTheExecutionStartsNoCall(t *testing.T) {
	a := newStopAPI(t, 2, func(*http.Request) {})
	trace := &startTrace{onSaved: func() {
		if state := a.stop(t, a.query(t, `SELECT id FROM runs`)); state != "cancelled" {
			t.Errorf("answered %q", state)
		}
	}}
	config := a.pool.Config()
	config.ConnConfig.Tracer = trace
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	a.serveWith(traced)
	a.startID(t)
	for deadline := time.Now().Add(10 * time.Second); trace.tried.Load() < 2; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the Run did not execute after the stop, so this proves nothing")
		}
	}
	a.wantNothingHeld(t)
	a.wantStates(t, "cancelled pending/pending")
	if a.calls.Load() != 0 {
		t.Fatalf("%d provider calls", a.calls.Load())
	}
}

func TestStopBeforeTheFinishKeepsEveryDocumentCompleted(t *testing.T) {
	release := make(chan struct{})
	a := newStopAPI(t, 1, func(*http.Request) { <-release })
	id := a.startID(t)
	a.wantStates(t, "running running")
	tx, err := a.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT FROM runs FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	answered := make(chan string, 1)
	go func() { answered <- a.stop(t, id) }()
	probe.WaitUntilBlocked(t, a.pool, tx.Conn().PgConn().PID(), 1)
	close(release) // The Document ends while the stop waits for the Run, and the finish waits behind the stop.
	a.wantStates(t, "running completed")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if state := <-answered; state != "cancelled" {
		t.Fatalf("answered %q", state)
	}
	a.wantNothingHeld(t)
	a.wantStates(t, "cancelled completed")
}

func TestStopRacesLeaveOneFinalState(t *testing.T) {
	for name, rival := range map[string]func(*testing.T, *runAPI, string){
		"the last Document and the finish": func(*testing.T, *runAPI, string) {},
		"another stop":                     func(t *testing.T, a *runAPI, id string) { a.stop(t, id) },
		"a shutdown":                       func(t *testing.T, a *runAPI, _ string) { a.wantNothingHeld(t) },
		"a Run delete":                     func(t *testing.T, a *runAPI, id string) { a.send(t, http.MethodDelete, "/api/v1/runs/"+id) },
		"a Workflow delete":                func(t *testing.T, a *runAPI, _ string) { a.send(t, http.MethodDelete, "/api/v1/saved-workflows/daily") },
	} {
		t.Run(name, func(t *testing.T) {
			release := make(chan struct{})
			a := newStopAPI(t, 2, func(*http.Request) { <-release })
			id := a.startID(t)
			a.wantStates(t, "running running/running")
			var code int
			var body string
			var writers sync.WaitGroup
			for _, write := range []func(){func() { code, body = a.send(t, http.MethodPost, "/api/v1/runs/"+id+"/stop") }, func() { rival(t, a, id) }, func() { close(release) }} {
				writers.Go(write)
			}
			writers.Wait()
			a.wantNothingHeld(t)
			got := a.query(t, `SELECT COALESCE((SELECT state || ' ' || (SELECT string_agg(DISTINCT state, '/' ORDER BY state) FROM run_documents) FROM runs), 'deleted')`)
			allowed := map[string]string{"completed": "completed", "cancelled": "cancelled, completed, cancelled/completed", "interrupted": "failed, completed/failed"}
			if got == "deleted" && strings.HasSuffix(name, "delete") && (code == http.StatusOK || code == http.StatusNotFound) {
				return // The Run had ended, by the stop or before it.
			}
			ended, documents, _ := strings.Cut(got, " ")
			if code != http.StatusOK || !strings.Contains(body, `"state":"`+ended+`"`) || !strings.Contains(", "+allowed[ended]+",", ", "+documents+",") {
				t.Fatalf("answered %d %s, saved %q", code, body, got)
			}
		})
	}
}
