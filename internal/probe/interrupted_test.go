package probe

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const restarted = "The API restarted before this Document finished."

func TestNewRunsClosesLeftRunsAndKeepsResults(t *testing.T) {
	f := newRun(t, nil, "done", "midway", "last", "unreached")
	if err := f.execute(t.Context(), "done"); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE run_documents SET state='running', results='[{"nodeId":"s","status":"completed"}]' WHERE id='row-midway'`)
	// A crash between the last node's save and the final write.
	f.exec(t, `UPDATE run_documents SET state='running', results=(SELECT results FROM run_documents WHERE id='row-done') WHERE id='row-last'`)
	f.addRun(t, "other", 2)
	f.addRun(t, "ended", 1) // Every Document ended, but the Run was not closed.
	f.exec(t, `UPDATE run_documents SET state='completed', finished_at=now() WHERE run_id='ended'`)
	f.addRun(t, "cancelled", 1)
	f.exec(t, `UPDATE runs SET state='cancelled', finished_at=now() WHERE id='cancelled'`)
	f.exec(t, `UPDATE run_documents SET state='running' WHERE run_id='cancelled'`)

	for range 2 { // A second cleanup changes nothing.
		if _, err := NewRuns(t.Context(), f.pool); err != nil {
			t.Fatal(err)
		}
		f.wantRun(t, "r", "interrupted 1/0/1/2")
		f.wantRun(t, "other", "interrupted 2/0/0/0")
		f.wantRun(t, "ended", "interrupted 0/0/1/0")
		f.wantRun(t, "cancelled", "cancelled 0/1/0/0")
		f.wantRow(t, "done", "completed||"+savedAll)
		f.wantRow(t, "unreached", "pending||")
		f.wantClosedRows(t, 2)
	}
	var results string
	if err := f.pool.QueryRow(t.Context(), `SELECT string_agg(jsonb_array_length(results)::text, ',' ORDER BY position)
		FROM run_documents WHERE id IN ('row-midway', 'row-last')`).Scan(&results); err != nil || results != "1,5" {
		t.Fatalf("finished nodes kept: %s, want 1,5: %v", results, err)
	}

	f.exec(t, `INSERT INTO runs (id, workflow_id, workflow_name, dataset_name, definitions, state) VALUES ('new', 'w', 'Daily', 'Invoices', '{}', 'running')`)
	f.exec(t, `INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state) VALUES ('new', 0, 'done', 'done', 1, 'pending')`)
	(&runner{workflowHandler: f.workflowHandler}).executeRun(t.Context(), "new", f.graph, f.resolved)
	f.wantRun(t, "new", "completed 0/0/1/0")
	f.wantRun(t, "r", "interrupted 1/0/1/2") // Not resumed.
}

// wantClosedRows counts the rows that say the API restarted and have a finish time.
func (f *runFixture) wantClosedRows(t *testing.T, want int) {
	t.Helper()
	var got int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM run_documents WHERE state='failed' AND finished_at IS NOT NULL AND failure_reason=$1`,
		restarted).Scan(&got); err != nil || got != want {
		t.Fatalf("%d rows give the reason, want %d: %v", got, want, err)
	}
}

func TestNewRunsThatFailsChangesNothingAndHidesTheDatabaseText(t *testing.T) {
	f := newRun(t, nil, "a")
	f.exec(t, `UPDATE run_documents SET state='running'`)
	f.failWrites(t, "run_documents", "true", "<= 1")
	if _, err := NewRuns(t.Context(), f.pool); err == nil || !strings.Contains(err.Error(), "P0001") || strings.Contains(err.Error(), "disk full") {
		t.Fatalf("got %v, want only the SQLSTATE", err)
	}
	late, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	if _, err := NewRuns(late, f.pool); err == nil || !strings.Contains(err.Error(), "timed out true") {
		t.Fatalf("got %v, want the missed limit", err)
	}
	f.wantRun(t, "r", "running 0/1/0/0")
}

func TestRunsShutdownEndsLikeACrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls staggeredCalls
		f := newRun(t, calls.answer, "a", "b", "c", "d", "e", "f")
		runs, err := NewRuns(t.Context(), f.pool)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, `UPDATE runs SET state='running', finished_at=NULL`) // NewRuns closed the fixture's Run.
		ctx, done, ok := runs.Begin()
		if !ok {
			t.Fatal("a Run was refused before shutdown")
		}
		release := make(chan struct{})
		go func() {
			defer done()
			(&runner{workflowHandler: f.workflowHandler}).executeRun(ctx, "r", f.graph, f.resolved)
			<-release
		}()
		time.Sleep(1500 * time.Millisecond) // The fake clock: one Document has ended and four are executing.
		stopped := make(chan error, 1)
		go func() { stopped <- runs.Shutdown(t.Context()) }()
		synctest.Wait()
		f.wantRun(t, "r", "running 1/4/1/0") // Nothing is closed until the Run has returned.
		close(release)
		if err := <-stopped; err != nil {
			t.Fatal(err)
		}
		if _, _, ok := runs.Begin(); ok {
			t.Fatal("a Run started after shutdown")
		}
		f.wantRun(t, "r", "interrupted 1/0/1/4")
		f.wantClosedRows(t, 4)
		if calls.Load() != 5 {
			t.Fatalf("%d LLM calls, want 5", calls.Load())
		}
	})
}

func TestRunsShutdownOutOfTimeLeavesRunsForTheNextStart(t *testing.T) {
	f := newRun(t, nil, "a")
	signal, stop := context.WithCancel(t.Context())
	runs, err := NewRuns(signal, f.pool)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE runs SET state='running', finished_at=NULL`)
	_, done, ok := runs.Begin()
	if !ok {
		t.Fatal("a Run was refused before shutdown")
	}
	defer done()
	stop()
	if _, _, ok := runs.Begin(); ok {
		t.Fatal("a Run started after the signal")
	}
	if err := runs.Shutdown(signal); err == nil {
		t.Fatal("reported a clean stop while a Run was executing")
	}
	f.wantRun(t, "r", "running 1/0/0/0")
}
