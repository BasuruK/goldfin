package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5/pgxpool"
)

// newStartable saves Workflow "w" (Daily): Invoices → Read → Extract, over Dataset "d1" with Documents b then a.
func newStartable(t *testing.T) *runFixture {
	t.Helper()
	f := &runFixture{workflowHandler: newResolver(t)}
	f.exec(t, `INSERT INTO datasets (id, name) VALUES ('d1', 'Invoices'), ('d2', 'Receipts')`)
	f.exec(t, `INSERT INTO dataset_documents (id, dataset_id, name, media_type, size, uploaded_at) VALUES
		('a', 'd1', 'a.pdf', 'application/pdf', 7, now()), ('b', 'd1', 'b.pdf', 'application/pdf', 9, now() - interval '1 hour')`)
	f.exec(t, `INSERT INTO workflows (id, name, nodes_json) VALUES ('g', 'G', '[]')`)
	f.exec(t, `INSERT INTO saved_workflows (id, name, graph_id) VALUES ('w', 'Daily', 'g')`)
	f.setNodes(t, startNodes("openai-responses", "m", "p"))
	return f
}

func startNodes(connectorID, modelID, promptID string) []workflow.Node {
	return []workflow.Node{
		{ID: "s", Name: "Invoices", Operation: workflow.Dataset, DatasetID: "d1"},
		{ID: "ocr", Name: "Read", ConnectorID: "foundry-ocr", ModelID: "m", InputNodeIDs: []string{"s"}},
		{ID: "llm", Name: "Extract", ConnectorID: connectorID, ModelID: modelID, PromptID: promptID, InputNodeIDs: []string{"ocr"}},
	}
}

func (f *runFixture) setNodes(t *testing.T, nodes []workflow.Node) {
	t.Helper()
	raw, err := json.Marshal(nodes)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE workflows SET nodes_json=$1 WHERE id='g'`, raw)
}

func (f *runFixture) prepare(t *testing.T) runStart {
	t.Helper()
	start, err := f.prepareRun(t.Context(), "w")
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func (f *runFixture) wantRuns(t *testing.T, want int) {
	t.Helper()
	var got int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM runs`).Scan(&got); err != nil || got != want {
		t.Fatalf("%d Runs saved, want %d: %v", got, want, err)
	}
}

func TestPrepareRunRefuses(t *testing.T) {
	nodes := func(change func([]workflow.Node)) []workflow.Node {
		out := startNodes("openai-responses", "m", "p")
		change(out)
		return out
	}
	for name, c := range map[string]struct {
		nodes []workflow.Node
		sql   string
		want  error
	}{
		"no Dataset node": {nodes: nodes(func(n []workflow.Node) { n[0].Operation, n[0].DatasetID = workflow.File, "" }),
			want: refusal("A Run needs a Workflow that starts from a Dataset node. Add one to its graph, then save.")},
		"no chosen Dataset": {nodes: nodes(func(n []workflow.Node) { n[0].DatasetID = "" }),
			want: refusal("Choose a Dataset on the Dataset node, then save.")},
		"model disabled":  {nodes: startNodes("openai-responses", "off", "p"), want: refusal("Extract: The model is not enabled on this Connector.")},
		"Connector gone":  {nodes: startNodes("gone", "m", "p"), want: refusal("Extract: The Connector cannot run this node.")},
		"Prompt gone":     {nodes: startNodes("openai-responses", "m", "gone"), want: refusal("Extract: The Connector cannot run this node.")},
		"wrong Connector": {nodes: startNodes("foundry-ocr", "", ""), want: refusal("Extract: The Connector cannot run this node.")},
		"Credential unreadable": {sql: `UPDATE connectors SET credential_ciphertext='short'::bytea WHERE id='openai-responses'`,
			want: refusal("Goldfin could not read a Connector or its Credential, so the Run did not start.")},
		"Credential in a node's name": {nodes: nodes(func(n []workflow.Node) { n[0].Name = "saved-key-openai-responses" }), want: refusedCredentialText},
		"Credential in an unresolved node's name": {nodes: append(startNodes("openai-responses", "m", "p"),
			workflow.Node{ID: "x", Name: "saved-key-openai-responses", ConnectorID: "gone"}), want: refusedCredentialText},
		"Credential in the Workflow's name": {sql: `UPDATE saved_workflows SET name='Uses saved-key-openai-responses'`, want: refusedCredentialText},
		"Workflow gone":                     {sql: `DELETE FROM saved_workflows`, want: errWorkflowMissing},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStartable(t)
			if len(c.nodes) > 0 {
				f.setNodes(t, c.nodes)
			}
			f.exec(t, c.sql)
			if _, err := f.prepareRun(t.Context(), "w"); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
}

func TestSaveRunFixesTheDocumentList(t *testing.T) {
	f := newStartable(t)
	start := f.prepare(t)
	run, err := f.saveRun(t.Context(), start)
	if err != nil || run.ID == "" || run.DatasetName != "Invoices" || run.State != "running" || run.StartedAt.Location() != time.UTC {
		t.Fatalf("run = %+v, error = %v", run, err)
	}
	// None of these may reach the Run.
	f.exec(t, `INSERT INTO dataset_documents (id, dataset_id, name, media_type, size) VALUES ('late', 'd1', 'late.pdf', 'application/pdf', 1)`)
	f.exec(t, `DELETE FROM dataset_documents WHERE id='a'`)
	f.exec(t, `UPDATE datasets SET name='Renamed' WHERE id='d1'`)
	var got string
	var same bool
	if err := f.pool.QueryRow(t.Context(), `SELECT concat_ws(' ', r.workflow_id, r.workflow_name, r.dataset_name, r.state,
		string_agg(concat_ws(',', d.position, d.document_id, d.document_name, d.document_size, d.state), ' ' ORDER BY d.position)),
		r.definitions = $2::jsonb AND r.started_at = $3
		FROM runs r JOIN run_documents d ON d.run_id=r.id WHERE r.id=$1 GROUP BY r.id`, run.ID, start.definitions, run.StartedAt).Scan(&got, &same); err != nil {
		t.Fatal(err)
	}
	if want := "w Daily Invoices running 0,b,b.pdf,9,pending 1,a,a.pdf,7,pending"; got != want || !same {
		t.Fatalf("saved %q, want %q; definitions and start time match: %t", got, want, same)
	}
}

func TestSaveRunRefusesAndSavesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		sql  string
		runs int
		want error
	}{
		"empty Dataset": {`DELETE FROM dataset_documents`, 0, refusal("This Workflow's Dataset has no Documents. Add one, then start the Run.")},
		"a Run in progress": {`INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state) VALUES ('w', 'Daily', 'Invoices', '{}', 'running')`, 1,
			refusal("A Run is in progress on Workflow Daily.")},
		"Credential in the Dataset's name": {`UPDATE datasets SET name='saved-key-openai-responses' WHERE id='d1'`, 0, refusedCredentialText},
		"Credential in a Document's name":  {`UPDATE dataset_documents SET name='saved-key-openai-responses.pdf' WHERE id='a'`, 0, refusedCredentialText},
		"Workflow deleted since":           {`DELETE FROM saved_workflows`, 0, errWorkflowMissing},
		"Dataset deleted since":            {`DELETE FROM dataset_documents; DELETE FROM datasets WHERE id='d1'`, 0, refusedNoDataset},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStartable(t)
			start := f.prepare(t)
			f.exec(t, c.sql)
			if _, err := f.saveRun(t.Context(), start); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			f.wantRuns(t, c.runs)
		})
	}
}

// Everything a Run uses was read before the edits, so its copy still says exactly what it executes with.
func TestAnEditBetweenReadingAndSavingReachesNeitherTheCopyNorTheExecution(t *testing.T) {
	f := newStartable(t)
	start := f.prepare(t)
	f.setNodes(t, []workflow.Node{{ID: "s", Name: "Receipts", Operation: workflow.Dataset, DatasetID: "d2"}})
	f.exec(t, `UPDATE connectors SET base_url='https://edited.example.test', credential_ciphertext='edited'::bytea, name='Edited'`)
	f.exec(t, `INSERT INTO prompt_versions (id, prompt_id, version, content) VALUES ('p-v3', 'p', 3, 'Edited.')`)
	run, err := f.saveRun(t.Context(), start)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := f.pool.QueryRow(t.Context(), `SELECT definitions FROM runs WHERE id=$1 AND dataset_name='Invoices'`, run.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	again, err := snapshotDefinitions(start.graph.Nodes, start.resolved) // What the Run executes with.
	if err != nil {
		t.Fatal(err)
	}
	var saved, executed runDefinitions
	if json.Unmarshal(raw, &saved) != nil || json.Unmarshal(again, &executed) != nil {
		t.Fatalf("unreadable definitions: %s", raw)
	}
	savedJSON, _ := json.Marshal(saved)
	executedJSON, _ := json.Marshal(executed)
	if !bytes.Equal(savedJSON, executedJSON) || strings.Contains(strings.ToLower(string(raw)), "edited") || saved.Prompts["llm"].Version != 2 {
		t.Fatalf("saved %s\nexecutes with %s", savedJSON, executedJSON)
	}
}

func TestARunSavedButNeverExecutedIsClosedAtTheNextStartup(t *testing.T) {
	f := newStartable(t)
	run, err := f.saveRun(t.Context(), f.prepare(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewRuns(t.Context(), f.pool); err != nil {
		t.Fatal(err)
	}
	f.wantRun(t, run.ID, "interrupted 2/0/0/0")
	if _, err := f.saveRun(t.Context(), f.prepare(t)); err != nil {
		t.Fatalf("the Workflow is still blocked: %v", err)
	}
}

// WaitUntilBlocked returns once that many connections wait for a lock that the given one holds.
func WaitUntilBlocked(t *testing.T, pool *pgxpool.Pool, holder uint32, waiting int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		var blocked bool
		err := pool.QueryRow(ctx, `SELECT count(*) = $2 FROM pg_stat_activity WHERE $1::int = ANY(pg_blocking_pids(pid))`, int64(holder), waiting).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSaveRunWaitsForADocumentDeleteAndSeesItsResult(t *testing.T) {
	f := newStartable(t)
	f.exec(t, `DELETE FROM dataset_documents WHERE id='b'`)
	start := f.prepare(t)
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// As a Document delete does.
	if _, err := tx.Exec(t.Context(), `SELECT FROM datasets WHERE id='d1' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		_, err := f.saveRun(t.Context(), start)
		saved <- err
	}()
	WaitUntilBlocked(t, f.pool, tx.Conn().PgConn().PID(), 1)
	if _, err := tx.Exec(t.Context(), `DELETE FROM dataset_documents WHERE id='a'`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-saved; !errors.Is(err, refusedEmptyDataset) {
		t.Fatalf("got %v, want the empty Dataset refused", err)
	}
	f.wantRuns(t, 0)
}

// LostCommit breaks the connection of a pool's first commit. Postgres gets that commit only when the test sends it.
type LostCommit struct {
	Pool   *pgxpool.Pool
	lost   atomic.Bool
	conn   net.Conn
	commit []byte
}

func NewLostCommit(t *testing.T, pool *pgxpool.Pool) *LostCommit {
	t.Helper()
	l := &LostCommit{}
	config := pool.Config()
	dial := config.ConnConfig.DialFunc
	config.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		return &losingConn{Conn: conn, lost: l}, err
	}
	var err error
	if l.Pool, err = pgxpool.NewWithConfig(t.Context(), config); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Pool.Close)
	t.Cleanup(func() {
		if l.conn != nil {
			_ = l.conn.Close()
		}
	})
	return l
}

// Send lets Postgres apply the lost commit, and returns once it has.
func (l *LostCommit) Send(t *testing.T) {
	t.Helper()
	_ = l.conn.SetDeadline(time.Now().Add(5 * time.Second)) // pgx left an expired one.
	if _, err := l.conn.Write(l.commit); err != nil {
		t.Fatal(err)
	}
	if _, err := l.conn.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
}

type losingConn struct {
	net.Conn
	lost   *LostCommit
	broken atomic.Bool
}

func (c *losingConn) Write(p []byte) (int, error) {
	if !c.broken.Load() && bytes.Contains(p, []byte("commit\x00")) && c.lost.lost.CompareAndSwap(false, true) {
		c.lost.conn, c.lost.commit = c.Conn, bytes.Clone(p)
		c.broken.Store(true)
	}
	if c.broken.Load() {
		return 0, io.ErrUnexpectedEOF
	}
	return c.Conn.Write(p)
}

// Read keeps pgx's cleanup from taking the answer that Send waits for.
func (c *losingConn) Read(p []byte) (int, error) {
	if c.broken.Load() {
		return 0, io.ErrUnexpectedEOF
	}
	return c.Conn.Read(p)
}

func (c *losingConn) Close() error {
	if c.broken.Load() {
		return nil // Postgres still holds the transaction open.
	}
	return c.Conn.Close()
}

func TestARunWhoseCommitGaveNoAnswerIsClosed(t *testing.T) {
	for name, applied := range map[string]bool{"Postgres applies it late": true, "Postgres never gets it": false} {
		t.Run(name, func(t *testing.T) {
			f := newStartable(t)
			start := f.prepare(t)
			lost := NewLostCommit(t, f.pool)
			h := *f.workflowHandler
			h.pool = lost.Pool
			run, err := h.saveRun(t.Context(), start)
			if !errors.Is(err, refusedUnconfirmed) || run.ID == "" {
				t.Fatalf("run = %+v, error = %v", run, err)
			}
			config := f.pool.Config()
			config.ConnConfig.RuntimeParams["lock_timeout"] = "50" // So the first attempt fails, and a later one must close it.
			if h.pool, err = pgxpool.NewWithConfig(t.Context(), config); err != nil {
				t.Fatal(err)
			}
			defer h.pool.Close()
			closed := make(chan struct{})
			go func() {
				defer close(closed)
				(&runner{workflowHandler: &h}).closeUnconfirmedRun(t.Context(), "w", run.ID)
			}()
			select {
			case <-closed:
				t.Fatal("gave up while Postgres could still save the Run")
			case <-time.After(300 * time.Millisecond):
			}
			if applied {
				lost.Send(t)
			} else {
				_ = lost.conn.Close()
			}
			<-closed
			if applied {
				f.wantRun(t, run.ID, "interrupted 2/0/0/0")
			} else {
				f.wantRuns(t, 0)
			}
			if _, err := f.saveRun(t.Context(), start); err != nil {
				t.Fatalf("the Workflow is still blocked: %v", err)
			}
		})
	}
}
