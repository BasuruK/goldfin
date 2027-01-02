package probe

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/foundryocr"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/BasuruK/goldfin/internal/workflow"
)

const runPDF = "%PDF-1.4\n%%EOF"

// runFixture is a Run with one pending row, "row-<name>", per Document. No Connector is saved, so looking one up would fail.
type runFixture struct {
	*workflowHandler
	graph    workflow.Graph
	resolved map[string]nodeResolution
	calls    atomic.Int32 // Provider calls: one for OCR, then one for the LLM.
}

// newRun executes Invoices → Read (OCR) → Extract (LLM) → To JSON → Hidden, an inactive Display. A nil answer succeeds.
func newRun(t *testing.T, answerLLM func(*http.Request) (*http.Response, error), names ...string) *runFixture {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	store := &blobstore.Fake{}
	f := &runFixture{
		graph: workflow.Graph{Name: "G", Nodes: []workflow.Node{
			{ID: "s", Name: "Invoices", Operation: workflow.Dataset, DatasetID: "d1"},
			{ID: "ocr", Name: "Read", ConnectorID: "c1", InputNodeIDs: []string{"s"}},
			{ID: "llm", Name: "Extract", ConnectorID: "c2", PromptID: "p1", Format: "toon", InputNodeIDs: []string{"ocr"}},
			{ID: "json", Name: "To JSON", Operation: workflow.Convert, InputNodeIDs: []string{"llm"}},
			{ID: "show", Name: "Hidden", Operation: workflow.Display, DisplayID: 1, Inactive: true, InputNodeIDs: []string{"json"}},
		}},
		resolved: map[string]nodeResolution{
			"s":    {kind: workflow.Dataset},
			"ocr":  foundryResolution("https://ocr.example.test/v1", "mistral-ocr"),
			"llm":  llmResolution("https://llm.example.test/v1", llm.APIModeResponses, "m", "p", fakeKey),
			"json": {kind: workflow.Convert}, "show": {kind: workflow.Display},
		},
	}
	transport := snapshotTransport(func(r *http.Request) (*http.Response, error) {
		f.calls.Add(1)
		if r.URL.Host == "ocr.example.test" {
			return answer(http.StatusOK, `{"pages":[{"markdown":"total 5"}]}`), nil
		}
		if answerLLM == nil {
			return answer(http.StatusOK, llmBody("completed", "total: 5")), nil
		}
		return answerLLM(r)
	})
	f.workflowHandler = &workflowHandler{pool: pool, store: store,
		ocr: ocrHandler{foundryExecutor: foundryocr.New(transport)}, llm: llmHandler{executor: llm.New(transport)}}
	f.exec(t, `INSERT INTO datasets (id, name) VALUES ('d1', 'Invoices');
		INSERT INTO workflows (id, name, nodes_json) VALUES ('g', 'G', '[]');
		INSERT INTO saved_workflows (id, name, graph_id) VALUES ('w', 'Daily', 'g');
		INSERT INTO runs (id, workflow_id, workflow_name, dataset_name, definitions, state) VALUES ('r', 'w', 'Daily', 'Invoices', '{}', 'running')`)
	for i, name := range names {
		f.exec(t, `INSERT INTO dataset_documents (id, dataset_id, name, media_type, size) VALUES ($1, 'd1', $1, 'application/pdf', 1)`, name)
		f.exec(t, `INSERT INTO run_documents (id, run_id, position, document_id, document_name, document_size, state) VALUES ('row-' || $1::text, 'r', $2, $1, $1, 1, 'pending')`, name, i)
		if err := store.Put(t.Context(), name, []byte(runPDF)); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func answer(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func llmBody(status, text string) string {
	quoted, _ := json.Marshal(text)
	return `{"status":"` + status + `","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":` + string(quoted) + `}]}]}`
}

func (f *runFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *runFixture) execute(ctx context.Context, name string) error {
	return f.executeRunDocument(ctx, f.graph, f.resolved, "row-"+name)
}

func (f *runFixture) start(t *testing.T) <-chan error {
	done := make(chan error, 1)
	go func() { done <- f.execute(t.Context(), "a") }()
	return done
}

// wantRow checks a row as "state|reason|node:status:text,…" and that only an ended Document has a duration and finish time.
func (f *runFixture) wantRow(t *testing.T, name, want string) {
	t.Helper()
	var got string
	var hasDuration, hasFinish bool
	if err := f.pool.QueryRow(t.Context(), `SELECT state || '|' || COALESCE(failure_reason, '') || '|' || COALESCE((
		SELECT string_agg(concat_ws(':', n->>'nodeId', n->>'status', n->>'text'), ',' ORDER BY i) FROM jsonb_array_elements(results) WITH ORDINALITY e(n, i)), ''),
		duration_ms IS NOT NULL, finished_at IS NOT NULL FROM run_documents WHERE id = 'row-' || $1::text`, name).Scan(&got, &hasDuration, &hasFinish); err != nil {
		t.Fatal(err)
	}
	ended := strings.HasPrefix(want, "completed|") || strings.HasPrefix(want, "failed|")
	if got != want || hasDuration != ended || hasFinish != ended {
		t.Fatalf("row %s (duration %t, finish %t), want %s", got, hasDuration, hasFinish, want)
	}
}

func (f *runFixture) wantError(t *testing.T, name string, want error) {
	t.Helper()
	if err := f.execute(t.Context(), name); !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

const (
	savedRead = "s:completed,ocr:completed:total 5"
	savedAll  = savedRead + ",llm:completed:total: 5,json:completed:{\n  \"total\": 5\n},show:completed"
)

func TestRunDocumentKeepsEveryNodeAndNamesTheOneThatFailed(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"completed": {http.StatusOK, llmBody("completed", "total: 5"), "completed||" + savedAll},
		// The inactive Display would repeat the cut-off text, which a saved Probe blanks.
		"cut-off answer": {http.StatusOK, llmBody("incomplete", "total: "),
			"completed||" + savedRead + ",llm:incomplete:total: ,json:incomplete:total: ,show:incomplete"},
		"NUL": {http.StatusOK, llmBody("completed", "a: \x00"), "completed||" + savedRead + ",llm:completed:a: \uFFFD,json:completed:{\n  \"a\": \"\\u0000\"\n},show:completed"},
		"NUL stop reason": {http.StatusOK, strings.Replace(llmBody("incomplete", "x"), "max_output_tokens", `odd\u0000`, 1),
			"completed||" + savedRead + ",llm:incomplete:x,json:incomplete:x,show:incomplete"},
		"NUL in a node error": {http.StatusOK, llmBody("completed", "a: \"x\\\x00\""),
			"failed|To JSON: Could not convert the TOON response to JSON.|" + savedRead + ",llm:completed:a: \"x\\\uFFFD\",json:failed"},
		"provider error": {http.StatusInternalServerError, `{"error":{"message":"private"}}`,
			"failed|Extract: LLM Connector returned HTTP 500.|" + savedRead + ",llm:failed"},
		"node error that quotes the answer": {http.StatusOK, llmBody("completed", "private: 1\nprivate: 2"),
			"failed|To JSON: Could not convert the TOON response to JSON.|" + savedRead + ",llm:completed:private: 1\nprivate: 2,json:failed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRun(t, func(*http.Request) (*http.Response, error) { return answer(c.status, c.body), nil }, "a")
			f.wantError(t, "a", nil)
			f.wantRow(t, "a", c.want)
		})
	}
}

type storeGet struct {
	blobstore.Store
	get func() ([]byte, error)
}

func (s storeGet) Get(context.Context, string) ([]byte, error) { return s.get() }

func TestRunDocumentThatCannotStartFailsWithAReason(t *testing.T) {
	for name, c := range map[string]struct {
		arrange func(*runFixture) error
		reason  string
	}{
		"unsuited type": {func(f *runFixture) error {
			_, err := f.pool.Exec(t.Context(), `UPDATE dataset_documents SET media_type = 'text/plain'`)
			return errors.Join(err, f.store.Put(t.Context(), "a", []byte("plain text")))
		}, string(refusedUnsuitedRun)},
		"missing bytes": {func(f *runFixture) error { return f.store.Delete(t.Context(), "a") }, string(refusedMissing)},
		"unread bytes": {func(f *runFixture) error {
			f.store = storeGet{get: func() ([]byte, error) { return nil, blobstore.ErrUnavailable }}
			return nil
		}, string(refusedUnread)},
		"graph without an order": {func(f *runFixture) error { f.graph.Nodes[1].InputNodeIDs = []string{"json"}; return nil },
			"This Workflow's graph cannot be executed."},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRun(t, nil, "a")
			if err := c.arrange(f); err != nil {
				t.Fatal(err)
			}
			f.wantError(t, "a", nil)
			f.wantRow(t, "a", "failed|"+c.reason+"|")
			if f.calls.Load() != 0 {
				t.Fatal("a provider was called")
			}
		})
	}
}

func TestRunDocumentNodeTimeoutFailsOnlyItsDocument(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls int
		f := newRun(t, func(r *http.Request) (*http.Response, error) {
			if calls++; calls > 1 {
				return answer(http.StatusOK, llmBody("completed", "total: 5")), nil
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		}, "slow", "next", "ocr")
		f.wantError(t, "slow", nil)
		f.wantRow(t, "slow", "failed|Extract: LLM timed out.|"+savedRead+",llm:failed")
		var ms int64
		if err := f.pool.QueryRow(t.Context(), `SELECT duration_ms FROM run_documents WHERE id='row-slow'`).Scan(&ms); err != nil || ms != llm.CompletionBudget.Milliseconds() {
			t.Fatalf("duration %d ms, %v", ms, err)
		}
		f.wantError(t, "next", nil)
		calls, f.resolved["ocr"] = 0, foundryResolution("https://llm.example.test/v1", "m") // OCR now gets the slow answer.
		f.wantError(t, "ocr", nil)
		f.wantRow(t, "ocr", "failed|Read: OCR timed out.|s:completed,ocr:failed")
	})
}

func TestRunDocumentStoppedKeepsFinishedNodesAndDoesNotEnd(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	f := newRun(t, func(r *http.Request) (*http.Response, error) {
		stop()
		<-r.Context().Done()
		return nil, r.Context().Err()
	}, "midway", "unreached")
	for _, name := range []string{"midway", "unreached"} {
		if err := f.execute(ctx, name); !errors.Is(err, errRunDocumentStopped) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	f.wantRow(t, "midway", "running||"+savedRead)
	f.wantRow(t, "unreached", "pending||")
}

func TestRunDocumentWhoseLastNodeFinishedBeforeTheStopCompletes(t *testing.T) {
	f := newRun(t, nil, "a")
	ctx, stop := context.WithCancel(t.Context())
	f.store = storeGet{get: func() ([]byte, error) { stop(); return []byte(runPDF), nil }}
	f.graph.Nodes = f.graph.Nodes[:1] // A source node makes no call, so it finishes after the stop.
	if err := f.execute(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	f.wantRow(t, "a", "completed||s:completed")
}

func TestRunDocumentCancelledWhileANodeRunsIsNotOverwritten(t *testing.T) {
	reached, release := make(chan struct{}), make(chan struct{})
	f := newRun(t, func(*http.Request) (*http.Response, error) {
		close(reached)
		<-release
		return answer(http.StatusOK, llmBody("completed", "late")), nil
	}, "a")
	done := f.start(t)
	select {
	case <-reached:
	case err := <-done:
		t.Fatalf("ended before the LLM call: %v", err)
	}
	f.wantRow(t, "a", "running||"+savedRead) // Progress shows, and a crash here would keep it.
	whileLocked(t, f, `UPDATE run_documents SET state='cancelled'`, func() { close(release) })
	if err := <-done; !errors.Is(err, errRunDocumentNotHeld) {
		t.Fatal(err)
	}
	f.wantRow(t, "a", "cancelled||"+savedRead)
}

// whileLocked changes the row on a second connection, and commits only once the execution waits for that row.
func whileLocked(t *testing.T, f *runFixture, change string, start func()) {
	t.Helper()
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), change); err != nil {
		t.Fatal(err)
	}
	start()
	for deadline := time.Now().Add(4 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var blocked bool
		err := f.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid)))`,
			tx.Conn().PgConn().PID()).Scan(&blocked)
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("no write waited for the row: %v", err)
		}
		if blocked {
			break
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestRunDocumentIsClaimedOnce(t *testing.T) {
	f := newRun(t, nil, "a")
	var done <-chan error
	whileLocked(t, f, `UPDATE run_documents SET state='running'`, func() { done = f.start(t) })
	if err := <-done; !errors.Is(err, errRunDocumentNotHeld) || f.calls.Load() != 0 {
		t.Fatalf("%v after %d provider calls", err, f.calls.Load())
	}
	f.wantRow(t, "a", "running||")
}

func TestRunDocumentFinalWriteDoesNotOverwriteACancel(t *testing.T) {
	f := newRun(t, nil, "b")
	// The cancel lands with the last node's save, so only the final write can still overwrite it.
	f.exec(t, `CREATE FUNCTION cancel_row() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN NEW.state = ''cancelled''; RETURN NEW; END'`)
	f.exec(t, `CREATE TRIGGER cancel_row BEFORE UPDATE ON run_documents FOR EACH ROW
		WHEN (jsonb_array_length(NEW.results) = 5) EXECUTE FUNCTION cancel_row()`)
	f.wantError(t, "b", errRunDocumentNotHeld)
	f.wantRow(t, "b", "cancelled||"+savedAll)
}

func TestRunDocumentSaveFailureIsNotAFailedDocument(t *testing.T) {
	for column, calls := range map[string]int32{"state": 0, "results": 0, "duration_ms": 2} {
		t.Run(column, func(t *testing.T) {
			f := newRun(t, nil, "a")
			f.exec(t, `ALTER TABLE run_documents DROP COLUMN `+column)
			err := f.execute(t.Context(), "a")
			if !errors.Is(err, errRunDocumentNotSaved) || !strings.Contains(err.Error(), "42703") {
				t.Fatal(err)
			}
			if f.calls.Load() != calls {
				t.Fatalf("%d provider calls, want %d", f.calls.Load(), calls)
			}
		})
	}
}

func TestRunDocumentOfAStoppedRunIsNotClaimed(t *testing.T) {
	f := newRun(t, nil, "a")
	var done <-chan error
	whileLocked(t, f, `UPDATE runs SET state='cancelled', finished_at=now()`, func() { done = f.start(t) })
	if err := <-done; !errors.Is(err, errRunDocumentNotHeld) {
		t.Fatal(err)
	}
	f.wantRow(t, "a", "pending||")
}
