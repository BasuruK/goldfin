package probe_test

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const startPath = "/api/v1/saved-workflows/daily/runs"

// runAPI serves Workflow "daily", Invoices → Extract, over a Dataset with two stored Documents.
type runAPI struct {
	http.Handler
	pool  *pgxpool.Pool
	runs  *probe.Runs
	calls atomic.Int32
	// answer, when set, holds each provider call until it receives.
	answer chan struct{}
	// serveWith replaces the pool that requests use.
	serveWith func(*pgxpool.Pool)
}

func newRunAPI(t *testing.T) *runAPI {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := &runAPI{pool: pool}
	if a.runs, err = probe.NewRuns(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	store := &blobstore.Fake{}
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		a.calls.Add(1)
		if a.answer != nil {
			select {
			case <-a.answer:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return response(http.StatusOK, []byte(testLLMUsageBody)), nil
	})
	a.serveWith = func(pool *pgxpool.Pool) { a.Handler = handler.NewWithRuns(a.runs, pool, box, store, transport) }
	a.serveWith(pool)
	datasetProbe(t, a, pool, fileLLM(t, a, `"f"`))
	storeDocument(t, a, "d1", "%PDF-1.4\n1\n%%EOF")
	storeDocument(t, a, "d1", "%PDF-1.4\n2\n%%EOF")
	return a
}

func (a *runAPI) start(t *testing.T) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, startPath, nil))
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the answer may be cached")
	}
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

func (a *runAPI) query(t *testing.T, sql string) string {
	t.Helper()
	var got string
	if err := a.pool.QueryRow(t.Context(), sql).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// wantStates waits for the states of every Run, each with its Documents'.
func (a *runAPI) wantStates(t *testing.T, want string) {
	t.Helper()
	got := ""
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		got = a.query(t, `SELECT COALESCE(string_agg(r.state || ' ' || (SELECT string_agg(state, '/' ORDER BY position) FROM run_documents WHERE run_id=r.id), ', ' ORDER BY started_at), '') FROM runs r`)
		if got == want {
			return
		}
	}
	t.Fatalf("Runs are %q, want %q", got, want)
}

// wantNothingHeld fails when a start kept its place, or gave it back twice.
func (a *runAPI) wantNothingHeld(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := a.runs.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestStartRunAnswersAtOnceAndExecutesToTheEnd(t *testing.T) {
	a := newRunAPI(t)
	a.answer = make(chan struct{})
	code, body := a.start(t) // No provider call has been answered yet.
	var run map[string]any
	if err := json.Unmarshal([]byte(body), &run); err != nil || code != http.StatusCreated || len(run) != 4 ||
		run["datasetName"] != "Invoices" || run["state"] != "running" || !strings.HasSuffix(run["startedAt"].(string), "Z") {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := a.start(t); code != http.StatusConflict || body != `{"message":"A Run is in progress on Workflow Daily."}` {
		t.Fatalf("a second Run: %d %s", code, body)
	}
	close(a.answer)
	a.wantStates(t, "completed completed/completed")
	list := httptest.NewRecorder()
	a.ServeHTTP(list, httptest.NewRequestWithContext(t.Context(), http.MethodGet, startPath, nil))
	if !strings.Contains(list.Body.String(), `"id":"`+run["id"].(string)+`"`) || !strings.Contains(list.Body.String(), `"startedAt":"`+run["startedAt"].(string)+`"`) {
		t.Fatalf("started %s, listed %s", body, list.Body)
	}
	if saved := a.query(t, `SELECT string_agg(r.definitions::text || d.results::text, '') FROM runs r JOIN run_documents d ON d.run_id=r.id`); !strings.Contains(saved, "extracted") || strings.Contains(saved, testLLMCredential) {
		t.Fatalf("saved %s", saved)
	}
	if code, body := a.start(t); code != http.StatusCreated {
		t.Fatalf("a Run after the first ended: %d %s", code, body)
	}
	a.wantStates(t, "completed completed/completed, completed completed/completed")
	a.wantNothingHeld(t)
}

func TestStartRunRefusalsSaveNothing(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	const moved = `UPDATE workflows SET nodes_json=jsonb_set(nodes_json::jsonb, '{0,datasetId}', '"d2"')`
	for name, c := range map[string]struct {
		sql     string
		code    int
		message string
	}{
		"Workflow gone": {`DELETE FROM saved_workflows`, http.StatusNotFound, "Workflow not found."},
		"empty Dataset": {moved, http.StatusConflict, "This Workflow's Dataset has no Documents. Add one, then start the Run."},
		"Credential in the Workflow's text": {`UPDATE saved_workflows SET name='` + testLLMCredential + `'`, http.StatusUnprocessableEntity,
			"A Connector's Credential also appears in this Workflow's own text, such as a name, a Prompt or a Connector setting, so it cannot be copied into a Run. A short or common Credential can cause this."},
		"Credential unreadable": {`UPDATE connectors SET credential_ciphertext='short'::bytea`, http.StatusServiceUnavailable,
			"Goldfin could not read a Connector or its Credential, so the Run did not start."},
		"database fault while reading": {`ALTER TABLE connectors RENAME COLUMN provider_type TO gone`, http.StatusServiceUnavailable, "Could not start the Run."},
		"database fault while saving":  {`ALTER TABLE run_documents DROP COLUMN document_size`, http.StatusServiceUnavailable, "Could not start the Run."},
	} {
		t.Run(name, func(t *testing.T) {
			logs.Reset()
			a := newRunAPI(t)
			if _, err := a.pool.Exec(t.Context(), c.sql); err != nil {
				t.Fatal(err)
			}
			if code, body := a.start(t); code != c.code || body != `{"message":"`+c.message+`"}` {
				t.Fatalf("%d %s", code, body)
			}
			if n := a.query(t, `SELECT count(*)::text FROM runs`); n != "0" || a.calls.Load() != 0 {
				t.Fatalf("%s Runs saved, %d provider calls", n, a.calls.Load())
			}
			a.wantNothingHeld(t)
			if got := logs.String(); strings.Contains(got, "could not start a Run") != (c.code == http.StatusServiceUnavailable) ||
				strings.Contains(got, "sqlstate=42703") != strings.HasPrefix(name, "database fault") || strings.Contains(got, "column") || strings.Contains(got, testLLMCredential) {
				t.Fatalf("log: %s", got)
			}
		})
	}
}

// holdSaves keeps every save waiting until release. wait returns once that many are.
func (a *runAPI) holdSaves(t *testing.T) (wait func(saves int), release func()) {
	t.Helper()
	tx, err := a.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(t.Context(), `SELECT FROM datasets WHERE id='d1' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	holder := tx.Conn().PgConn().PID()
	return func(saves int) { probe.WaitUntilBlocked(t, a.pool, holder, saves) }, func() {
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTwoStartsAtOnceLeaveOneRun(t *testing.T) {
	a := newRunAPI(t)
	a.answer = make(chan struct{})
	wait, release := a.holdSaves(t)
	var codes [2]int
	var starts sync.WaitGroup
	for i := range codes {
		starts.Go(func() { codes[i], _ = a.start(t) })
	}
	wait(2)
	release()
	starts.Wait()
	if codes[0]+codes[1] != http.StatusCreated+http.StatusConflict {
		t.Fatalf("answers %v, want one 201 and one 409", codes)
	}
	close(a.answer)
	a.wantStates(t, "completed completed/completed")
	a.wantNothingHeld(t)
}

func TestClosingTheBrowserDoesNotAffectTheRun(t *testing.T) {
	a := newRunAPI(t)
	gone := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		go func() {
			<-r.Context().Done()
			close(gone)
		}()
		a.ServeHTTP(w, r)
	}))
	defer srv.Close()
	wait, release := a.holdSaves(t) // So that the browser closes in the middle of the save.
	ctx, closeBrowser := context.WithCancel(t.Context())
	defer closeBrowser()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+startPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	answered := make(chan error, 1)
	go func() {
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = res.Body.Close()
		}
		answered <- err
	}()
	wait(1)
	closeBrowser()
	if err := <-answered; err == nil {
		t.Fatal("the browser got an answer before it closed")
	}
	<-gone // The server has noticed.
	release()
	a.wantStates(t, "completed completed/completed")
	a.wantNothingHeld(t)
}

func TestShutdownStopsAStartedRunAndRefusesTheNext(t *testing.T) {
	a := newRunAPI(t)
	a.answer = make(chan struct{})
	if code, body := a.start(t); code != http.StatusCreated {
		t.Fatalf("%d %s", code, body)
	}
	a.wantStates(t, "running running/running")
	a.wantNothingHeld(t)
	a.wantStates(t, "interrupted failed/failed")
	if code, body := a.start(t); code != http.StatusServiceUnavailable || body != `{"message":"The API is stopping. Start the Run again once it is back."}` {
		t.Fatalf("%d %s", code, body)
	}
	a.wantStates(t, "interrupted failed/failed")
}

func TestStartRunWithALostCommitExecutesNothingAndFreesTheWorkflow(t *testing.T) {
	a := newRunAPI(t)
	lost := probe.NewLostCommit(t, a.pool)
	a.serveWith(lost.Pool)
	if code, body := a.start(t); code != http.StatusServiceUnavailable || body != `{"message":"Goldfin could not confirm that the Run was saved, so it will not execute. Try again."}` {
		t.Fatalf("%d %s", code, body)
	}
	lost.Send(t) // Postgres saves the Run after all.
	a.wantStates(t, "interrupted pending/pending")
	if a.calls.Load() != 0 {
		t.Fatalf("%d provider calls for a Run reported as not started", a.calls.Load())
	}
	if code, body := a.start(t); code != http.StatusCreated {
		t.Fatalf("the Workflow is still blocked: %d %s", code, body)
	}
	a.wantStates(t, "interrupted pending/pending, completed completed/completed")
	a.wantNothingHeld(t)
}

// panicOnSave stands for a programming error while a Run is being saved.
type panicOnSave struct{}

func (panicOnSave) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(data.SQL, "INSERT INTO runs") {
		panic("save")
	}
	return ctx
}

func (panicOnSave) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestAPanicWhileSavingDoesNotHoldUpShutdown(t *testing.T) {
	a := newRunAPI(t)
	config := a.pool.Config()
	config.ConnConfig.Tracer = panicOnSave{}
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	a.serveWith(traced)
	func() {
		defer func() { // net/http recovers it the same way.
			if recover() == nil {
				t.Error("the save did not panic")
			}
		}()
		a.start(t)
	}()
	a.wantNothingHeld(t)
	a.wantStates(t, "")
}
