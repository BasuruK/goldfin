package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/api"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Exact-body assertions below also pin that neither value is ever returned.
const secretDefinitions = `{"formatVersion":1,"graph":{"nodes":[{"id":"read","name":"Read","connectorId":"c1","inputNodeIds":[]}]},` +
	`"connectors":[{"id":"c1","credential":"super-secret-api-key-value"}]}`

func newRunsAPI(t *testing.T) (h http.Handler, pool *pgxpool.Pool, savedID string) {
	t.Helper()
	h, pool, _ = newAPI(t)
	var graph, saved struct{ ID string }
	rec := request(t, h, http.MethodPost, "/api/v1/workflows", `{"name":"Base","nodes":[]}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &graph); err != nil || rec.Code != http.StatusCreated {
		t.Fatal(rec.Code, rec.Body.String(), err)
	}
	rec = request(t, h, http.MethodPost, library, `{"name":"Daily","graphId":"`+graph.ID+`"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil || rec.Code != http.StatusCreated {
		t.Fatal(rec.Code, rec.Body.String(), err)
	}
	return h, pool, saved.ID
}

func execSQL(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// insertRun starts the Run at the given hour; an ended Run finishes an hour later.
func insertRun(t *testing.T, pool *pgxpool.Pool, id, workflowID, state string, hour int) {
	t.Helper()
	execSQL(t, pool, `
		INSERT INTO runs (id, workflow_id, workflow_name, dataset_name, definitions, state, started_at, finished_at)
		VALUES ($1, $2, 'Daily', 'Invoices', $3::jsonb, $4::text, make_timestamptz(2026, 12, 25, $5, 0, 0, 'UTC'),
			CASE WHEN $4::text <> 'running' THEN make_timestamptz(2026, 12, 25, $5 + 1, 0, 0, 'UTC') END)`,
		id, workflowID, secretDefinitions, state, hour)
}

func getBody(t *testing.T, h http.Handler, path string, status int) string {
	t.Helper()
	rec := request(t, h, http.MethodGet, path, "")
	if rec.Code != status {
		t.Fatalf("GET %s got %d: %s", path, rec.Code, rec.Body.String())
	}
	return strings.TrimSpace(rec.Body.String())
}

func TestListWorkflowRuns(t *testing.T) {
	h, pool, savedID := newRunsAPI(t)
	path := library + "/" + savedID + "/runs"
	if got := getBody(t, h, path, 200); got != `{"runs":[]}` {
		t.Fatal(got)
	}
	// Inserted against the expected order, two of them tied on the start time.
	insertRun(t, pool, "run-b", savedID, "completed", 10)
	insertRun(t, pool, "run-a", savedID, "cancelled", 10)
	insertRun(t, pool, "run-live", savedID, "running", 11)
	want := `{"runs":[` +
		`{"id":"run-live","datasetName":"Invoices","state":"running","startedAt":"2026-12-25T11:00:00Z"},` +
		`{"id":"run-a","datasetName":"Invoices","state":"cancelled","startedAt":"2026-12-25T10:00:00Z","finishedAt":"2026-12-25T11:00:00Z"},` +
		`{"id":"run-b","datasetName":"Invoices","state":"completed","startedAt":"2026-12-25T10:00:00Z","finishedAt":"2026-12-25T11:00:00Z"}]}`
	if got := getBody(t, h, path, 200); got != want {
		t.Fatal(got)
	}
}

func TestGetRunViewHasCountsForEachState(t *testing.T) {
	h, pool, savedID := newRunsAPI(t)
	insertRun(t, pool, "run-mix", savedID, "completed", 10)
	// 1 pending, 2 running, 3 completed, 4 failed, 5 cancelled, inserted last position first.
	execSQL(t, pool, `
		INSERT INTO run_documents (id, run_id, position, document_id, document_name, document_size, state,
			failure_reason, duration_ms, finished_at, results)
		SELECT 'row-' || p, 'run-mix', p, 'doc-' || p, 'invoice.pdf', 100,
			CASE WHEN p < 1 THEN 'pending' WHEN p < 3 THEN 'running' WHEN p < 6 THEN 'completed' WHEN p < 10 THEN 'failed' ELSE 'cancelled' END,
			CASE WHEN p BETWEEN 6 AND 9 THEN 'Rate limited' END,
			CASE WHEN p >= 3 THEN 50 END,
			CASE WHEN p >= 3 THEN timestamptz '2026-12-25T10:30:00Z' END,
			'[{"nodeId":"read","text":"heavy ocr text"}]'
		FROM generate_series(14, 0, -1) p`)
	body := getBody(t, h, api.RunsPath+"/run-mix", 200)
	var view struct{ Documents []json.RawMessage }
	if err := json.Unmarshal([]byte(body), &view); err != nil || len(view.Documents) != 15 {
		t.Fatal(err, body)
	}
	head := `{"id":"run-mix","workflowId":"` + savedID + `","workflowName":"Daily","datasetName":"Invoices","state":"completed",` +
		`"startedAt":"2026-12-25T10:00:00Z","finishedAt":"2026-12-25T11:00:00Z",` +
		`"documentStateCounts":{"pending":1,"running":2,"completed":3,"failed":4,"cancelled":5},"documents":[`
	if !strings.HasPrefix(body, head) || strings.Contains(body, "heavy ocr text") {
		t.Fatal(body)
	}
	for position, want := range map[int]string{
		0: `{"id":"row-0","documentId":"doc-0","name":"invoice.pdf","size":100,"state":"pending"}`,
		1: `{"id":"row-1","documentId":"doc-1","name":"invoice.pdf","size":100,"state":"running","nodes":[{"nodeId":"read"}]}`,
		6: `{"id":"row-6","documentId":"doc-6","name":"invoice.pdf","size":100,"state":"failed",` +
			`"failureReason":"Rate limited","durationMs":50,"finishedAt":"2026-12-25T10:30:00Z"}`,
		14: `{"id":"row-14","documentId":"doc-14","name":"invoice.pdf","size":100,"state":"cancelled",` +
			`"durationMs":50,"finishedAt":"2026-12-25T10:30:00Z"}`,
	} {
		if got := string(view.Documents[position]); got != want {
			t.Errorf("document %d: %s", position, got)
		}
	}
}

func TestGetRunDocument(t *testing.T) {
	h, pool, savedID := newRunsAPI(t)
	insertRun(t, pool, "run-a", savedID, "running", 11)
	insertRun(t, pool, "run-b", savedID, "completed", 10)
	// Both Runs hold doc-1, so a lookup that ignored the Run would mix them up.
	execSQL(t, pool, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state, results, duration_ms, finished_at)
		VALUES ('run-a', 0, 'doc-1', 'invoice.pdf', 500, 'running', '[{"nodeId":"read","text":"text of A"}]', NULL, NULL),
			('run-a', 1, 'doc-2', 'invoice.pdf', 500, 'pending', '[]', NULL, NULL),
			('run-b', 0, 'doc-1', 'invoice.pdf', 500, 'completed', '[{"nodeId":"read","text":"text of B"}]', 4200, '2026-12-25T10:30:00Z'),
			('run-b', 1, 'only-b', 'invoice.pdf', 500, 'completed', '[]', 0, '2026-12-25T10:30:00Z')`)
	graphNodes := `[{"id":"read","name":"Read","connectorId":"c1","inputNodeIds":[]}]`
	// The body is bare and exact: no extra field, and no duration or finish time before the Document ends.
	body := func(nodes, rest string) string {
		return `{"workflowId":"` + savedID + `","workflowName":"Daily","graphNodes":` + graphNodes +
			`,"nodes":` + nodes + `,"documentName":"invoice.pdf","documentSize":500` + rest + `}`
	}
	ended := body(`[{"text":"text of B","nodeId":"read"}]`, `,"durationMs":4200,"finishedAt":"2026-12-25T10:30:00Z"`)
	for path, want := range map[string]string{
		"/run-a/documents/doc-1": body(`[{"text":"text of A","nodeId":"read"}]`, ""),
		"/run-a/documents/doc-2": body(`[]`, ""),
		"/run-b/documents/doc-1": ended,
	} {
		if got := getBody(t, h, api.RunsPath+path, 200); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
	execSQL(t, pool, `INSERT INTO workflow_probes (workflow_id, workflow_name, graph_nodes, results, document_name, document_size, duration_ms, finished_at)
		SELECT $1, 'Daily', $2::jsonb, results, document_name, document_size, duration_ms, finished_at
		FROM run_documents WHERE run_id = 'run-b' AND position = 0`, savedID, graphNodes)
	if got := getBody(t, h, library+"/"+savedID+"/probe", 200); got != `{"probe":`+ended+`}` {
		t.Error("saved Probe differs:", got)
	}
	for _, path := range []string{"/run-a/documents/only-b", "/run-a/documents/missing", "/run-a/documents/%00", "/%00/documents/doc-1"} {
		if got := getBody(t, h, api.RunsPath+path, 404); got != `{"message":"Document not found."}` {
			t.Errorf("%s: %s", path, got)
		}
	}
	// A snapshot without graph.nodes shows an empty graph.
	execSQL(t, pool, `UPDATE runs SET definitions = '{}' WHERE id = 'run-b'`)
	if got := getBody(t, h, api.RunsPath+"/run-b/documents/doc-1", 200); !strings.Contains(got, `"graphNodes":[],`) {
		t.Error(got)
	}
}

// sentQueries records each query with its arguments, to replay it and read the rows it returns.
type sentQueries [][]any

func (q *sentQueries) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	*q = append(*q, append([]any{data.SQL}, data.Args...))
	return ctx
}

func (*sentQueries) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestRunReadsLeaveExtractedTextInTheDatabase(t *testing.T) {
	_, pool, savedID := newRunsAPI(t)
	insertRun(t, pool, "run-text", savedID, "running", 10)
	execSQL(t, pool, `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state, results)
		SELECT 'run-text', p, 'doc-' || p, 'invoice.pdf', 100, (ARRAY['running', 'completed'])[p + 1],
			'[{"nodeId":"read","text":"heavy ocr text"}]'
		FROM generate_series(0, 1) p`)
	var sent sentQueries
	config := pool.Config()
	config.ConnConfig.Tracer = &sent
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	h := handler.New(traced, nil, nil, nil)
	getBody(t, h, library+"/"+savedID+"/runs", 200)
	getBody(t, h, api.RunsPath+"/run-text", 200)
	if len(sent) == 0 {
		t.Fatal("no queries recorded")
	}
	for _, query := range sent {
		rows, err := pool.Query(t.Context(), query[0].(string), query[1:]...)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			if bytes.Contains(bytes.Join(rows.RawValues(), nil), []byte("heavy ocr text")) {
				t.Errorf("the database returned extracted text for: %s", query[0])
			}
		}
		if rows.Err() != nil {
			t.Fatal(rows.Err())
		}
	}
}

func TestRunReadsRefuse(t *testing.T) {
	const (
		noWorkflow = `{"message":"Workflow not found."}`
		noRun      = `{"message":"Run not found."}`
		failed     = `{"message":"Could not load the Run."}`
	)
	list, view := library+"/{saved}/runs", api.RunsPath+"/run-one"
	document := view + "/documents/doc-1"
	for name, tc := range map[string]struct {
		breakSQL, path, want string
		status               int
	}{
		"unknown Workflow":        {path: library + "/missing/runs", status: 404, want: noWorkflow},
		"unreadable Workflow ID":  {path: library + "/%00/runs", status: 404, want: noWorkflow},
		"unknown Run":             {path: api.RunsPath + "/missing", status: 404, want: noRun},
		"unreadable Run ID":       {path: api.RunsPath + "/%ff", status: 404, want: noRun},
		"list without Workflows":  {breakSQL: `ALTER TABLE saved_workflows RENAME TO gone`, path: list, status: 503, want: failed},
		"list without Runs":       {breakSQL: `DROP TABLE runs CASCADE`, path: list, status: 503, want: failed},
		"list with a broken Run":  {breakSQL: `ALTER TABLE runs ALTER dataset_name DROP NOT NULL; UPDATE runs SET dataset_name = NULL`, path: list, status: 503, want: failed},
		"view without Runs":       {breakSQL: `DROP TABLE runs CASCADE`, path: view, status: 503, want: failed},
		"view without Documents":  {breakSQL: `DROP TABLE run_documents`, path: view, status: 503, want: failed},
		"view with a broken row":  {breakSQL: `ALTER TABLE run_documents ALTER document_name DROP NOT NULL; UPDATE run_documents SET document_name = NULL`, path: view, status: 503, want: failed},
		"view failing in a fetch": {breakSQL: `UPDATE run_documents SET results = '1'`, path: view, status: 503, want: failed},
		"Document without table":  {breakSQL: `DROP TABLE run_documents`, path: document, status: 503, want: failed},
		"Document with bad graph": {breakSQL: `UPDATE runs SET definitions = '{"graph":{"nodes":1}}'`, path: document, status: 503, want: failed},
	} {
		t.Run(name, func(t *testing.T) {
			h, pool, savedID := newRunsAPI(t)
			insertRun(t, pool, "run-one", savedID, "running", 10)
			execSQL(t, pool, `
				INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
				VALUES ('run-one', 0, 'doc-1', 'invoice.pdf', 100, 'running')`)
			if tc.breakSQL != "" {
				execSQL(t, pool, tc.breakSQL)
			}
			if got := getBody(t, h, strings.Replace(tc.path, "{saved}", savedID, 1), tc.status); got != tc.want {
				t.Fatal(got)
			}
		})
	}
}
