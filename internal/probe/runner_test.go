package probe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BasuruK/goldfin/internal/llm"
)

// addRun saves another Run, of its own Workflow, with n pending Documents that share the stored bytes of "shared".
func (f *runFixture) addRun(t *testing.T, runID string, n int) {
	t.Helper()
	f.exec(t, `INSERT INTO saved_workflows (id, name, graph_id) VALUES ('w-' || $1::text, $1, 'g')`, runID)
	f.exec(t, `INSERT INTO runs (id, workflow_id, workflow_name, dataset_name, definitions, state)
		VALUES ($1, 'w-' || $1::text, 'Daily', 'Invoices', '{}', 'running')`, runID)
	f.exec(t, `INSERT INTO dataset_documents (id, dataset_id, name, media_type, size)
		SELECT $1::text || i, 'd1', 'x', 'application/pdf', 1 FROM generate_series(1, $2::int) i`, runID, n)
	f.exec(t, `INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		SELECT $1, i, $1::text || i, 'x', 1, 'pending' FROM generate_series(1, $2::int) i`, runID, n)
	for i := range n {
		if err := f.store.Put(t.Context(), fmt.Sprint(runID, i+1), []byte(runPDF)); err != nil {
			t.Fatal(err)
		}
	}
}

// wantRun checks a Run as "state pending/running/completed/failed", counting its Documents.
func (f *runFixture) wantRun(t *testing.T, runID, want string) {
	t.Helper()
	var got string
	if err := f.pool.QueryRow(t.Context(), `SELECT r.state || ' ' || concat_ws('/', count(*) FILTER (WHERE d.state='pending'),
		count(*) FILTER (WHERE d.state='running'), count(*) FILTER (WHERE d.state='completed'), count(*) FILTER (WHERE d.state='failed'))
		FROM runs r JOIN run_documents d ON d.run_id=r.id WHERE r.id=$1 GROUP BY r.id`, runID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Run %s is %q, want %q", runID, got, want)
	}
}

// failWrites makes writes that match when fail, by their order: nextval survives the rollback.
func (f *runFixture) failWrites(t *testing.T, table, when, attempts string) {
	t.Helper()
	f.exec(t, `CREATE SEQUENCE `+table+`_writes`)
	f.exec(t, `CREATE FUNCTION fail_`+table+`() RETURNS trigger LANGUAGE plpgsql AS
		$$BEGIN IF nextval('`+table+`_writes') `+attempts+` THEN RAISE 'disk full'; END IF; RETURN NEW; END$$`)
	f.exec(t, `CREATE TRIGGER fail BEFORE UPDATE ON `+table+` FOR EACH ROW WHEN (`+when+`) EXECUTE FUNCTION fail_`+table+`()`)
}

func okAnswer() (*http.Response, error) {
	return answer(http.StatusOK, llmBody("completed", "total: 5")), nil
}

func TestRunnerExecutesFourDocumentsAtOnceAcrossRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		f := newRun(t, func(*http.Request) (*http.Response, error) { <-release; return okAnswer() }, "a", "b", "c")
		f.addRun(t, "second", 3)
		r := &runner{workflowHandler: f.workflowHandler}
		var runs sync.WaitGroup
		for _, id := range []string{"r", "second"} {
			runs.Go(func() { r.executeRun(t.Context(), id, f.graph, f.resolved) })
		}
		for _, started := range []int{4, 5, 6} {
			synctest.Wait()
			var got int
			if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM run_documents WHERE state<>'pending'`).Scan(&got); err != nil || got != started {
				t.Fatalf("%d Documents started, want %d: %v", got, started, err)
			}
			release <- struct{}{}
		}
		close(release)
		runs.Wait()
		f.wantRun(t, "r", "completed 0/0/3/0")
		f.wantRun(t, "second", "completed 0/0/3/0")
	})
}

func TestRunnerSecondRunProgressesWhileA200DocumentRunWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRun(t, func(r *http.Request) (*http.Response, error) {
			wait := time.Second
			if r.URL.Host == "slow.example.test" {
				wait = 4 * time.Minute // As long as a node that sits out a rate limit.
			}
			select {
			case <-r.Context().Done():
				return nil, r.Context().Err()
			case <-time.After(wait):
				return okAnswer()
			}
		}, "a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
		f.addRun(t, "large", 200)
		r := &runner{workflowHandler: f.workflowHandler}
		slow := maps.Clone(f.resolved)
		slow["llm"] = llmResolution("https://slow.example.test/v1", llm.APIModeResponses, "m", "p", fakeKey)
		ctx, stop := context.WithCancel(t.Context())
		var large sync.WaitGroup
		large.Go(func() { r.executeRun(ctx, "large", f.graph, slow) })
		synctest.Wait() // The large Run holds every place and waits for a fifth.
		started := time.Now()
		r.executeRun(t.Context(), "r", f.graph, f.resolved)
		f.wantRun(t, "r", "completed 0/0/10/0")
		// It waits once for a place. In arrival order alone it would wait again for nearly every Document.
		if took := time.Since(started); took > 5*time.Minute {
			t.Fatalf("the second Run took %s", took)
		}
		stop()
		large.Wait()
	})
}

func TestRunnerOneFailureDoesNotStopTheOthers(t *testing.T) {
	var calls atomic.Int32
	var removed sync.Once
	var f *runFixture
	f = newRun(t, func(*http.Request) (*http.Response, error) {
		// No Document ends before this, so "f" is removed after the Run listed it and before its turn.
		removed.Do(func() { f.exec(t, `DELETE FROM run_documents WHERE id='row-f'`) })
		switch n := calls.Add(1); {
		case n == 1: // The TOON error quotes the NUL, which Postgres refuses.
			return answer(http.StatusOK, llmBody("completed", "a: \"\\\x00\"")), nil
		case n <= 5: // More than the places, so a leaked one would stop the Run.
			return answer(http.StatusInternalServerError, `{}`), nil
		}
		return okAnswer()
	}, "a", "b", "c", "d", "e", "f", "g")
	(&runner{workflowHandler: f.workflowHandler}).executeRun(t.Context(), "r", f.graph, f.resolved)
	f.wantRun(t, "r", "completed 0/0/1/5")
}

// staggeredCalls answers the nth call after n seconds, unless the call is stopped first.
type staggeredCalls struct{ atomic.Int32 }

func (c *staggeredCalls) answer(r *http.Request) (*http.Response, error) {
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-time.After(time.Duration(c.Add(1)) * time.Second):
		return okAnswer()
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func TestRunnerStopsWhenResultsCannotBeSaved(t *testing.T) {
	logs := captureLogs(t)
	synctest.Test(t, func(t *testing.T) {
		var calls staggeredCalls
		f := newRun(t, calls.answer, "a", "b", "c", "d", "e", "f", "g")
		f.failWrites(t, "run_documents", "NEW.state IN ('completed', 'failed')", "IN (2, 3)") // The second result, then the first try to close its row.
		f.failWrites(t, "runs", "true", "<= 2")                                               // The database is still down for the first two attempts to close.
		started := time.Now()
		(&runner{workflowHandler: f.workflowHandler}).executeRun(t.Context(), "r", f.graph, f.resolved)
		// The first Document was saved and let a fifth start. The second was lost, so the other three stopped with it.
		f.wantRun(t, "r", "interrupted 2/0/1/4")
		var lost int
		if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM run_documents WHERE finished_at IS NOT NULL
			AND failure_reason='Goldfin could not save this Run''s results, so the Run stopped.'`).Scan(&lost); err != nil || lost != 4 {
			t.Fatalf("%d rows give the reason, want 4: %v", lost, err)
		}
		if calls.Load() != 5 {
			t.Fatalf("%d LLM calls, want 5", calls.Load())
		}
		if took := time.Since(started); took != 9*time.Second { // Lost at 2 s, then waits of 1 s, 2 s and 4 s.
			t.Fatalf("closed after %s", took)
		}
		if got := logs.String(); !strings.Contains(got, `msg="stopped a Run" runId=r`) || !strings.Contains(got, "runId=r sqlstate=P0001") || strings.Contains(got, "disk full") {
			t.Fatalf("the log must say why without the database's text: %s", got)
		}
	})
}

func TestRunnerOutlastsAnOutageAtItsStartAndFinish(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRun(t, nil, "a")
		f.failWrites(t, "runs", "true", "<= 1")
		f.exec(t, `ALTER TABLE run_documents RENAME TO gone`)
		var run sync.WaitGroup
		run.Go(func() {
			(&runner{workflowHandler: f.workflowHandler}).executeRun(t.Context(), "r", f.graph, f.resolved)
		})
		time.Sleep(10 * time.Second) // The fake clock: several attempts have failed by now.
		f.exec(t, `ALTER TABLE gone RENAME TO run_documents`)
		run.Wait()
		f.wantRun(t, "r", "completed 0/0/1/0")
	})
}

func TestRunnerStopsRepeatingAtShutdown(t *testing.T) {
	logs := captureLogs(t)
	synctest.Test(t, func(t *testing.T) {
		f := newRun(t, nil, "a")
		f.exec(t, `ALTER TABLE run_documents RENAME TO gone`)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second) // Between the second attempt and the third.
		defer cancel()
		(&runner{workflowHandler: f.workflowHandler}).executeRun(ctx, "r", f.graph, f.resolved)
		if attempts := strings.Count(logs.String(), "could not read or close"); attempts != 2 || f.calls.Load() != 0 || ctx.Err() == nil {
			t.Fatalf("returned early, or after %d attempts and %d provider calls", attempts, f.calls.Load())
		}
	})
}

func TestRunnerDoesNotOverwriteARunClosedMeanwhile(t *testing.T) {
	for name, c := range map[string]struct{ failWhen, want string }{
		"every Document ended":    {"false", "cancelled 0/0/1/0"},
		"results cannot be saved": {"NEW.state='completed'", "cancelled 0/1/0/0"},
	} {
		t.Run(name, func(t *testing.T) {
			var f *runFixture
			f = newRun(t, func(*http.Request) (*http.Response, error) {
				_, err := f.pool.Exec(context.Background(), `UPDATE runs SET state='cancelled', finished_at=now()`)
				if err != nil {
					return nil, err
				}
				return okAnswer()
			}, "a")
			f.failWrites(t, "run_documents", c.failWhen, ">= 1")
			(&runner{workflowHandler: f.workflowHandler}).executeRun(t.Context(), "r", f.graph, f.resolved)
			f.wantRun(t, "r", c.want)
		})
	}
}

func TestRunnerClaimsEachDocumentOnce(t *testing.T) {
	f := newRun(t, nil, "a", "b", "c", "d", "e", "f")
	r := &runner{workflowHandler: f.workflowHandler}
	var writers sync.WaitGroup
	for range 2 {
		writers.Go(func() { r.executeRun(t.Context(), "r", f.graph, f.resolved) })
	}
	writers.Wait()
	f.wantRun(t, "r", "completed 0/0/6/0")
	if f.calls.Load() != 12 {
		t.Fatalf("%d provider calls for 6 Documents, want 12", f.calls.Load())
	}
}

func TestRunnerStartsNoDocumentAfterShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls staggeredCalls
		f := newRun(t, calls.answer, "a", "b", "c", "d", "e", "f")
		f.addRun(t, "next", 5)
		r := &runner{workflowHandler: f.workflowHandler}
		ctx, shutDown := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer shutDown()
		r.executeRun(ctx, "r", f.graph, f.resolved)
		f.wantRun(t, "r", "running 1/4/1/0") // Left for whoever shut it down to close.
		if calls.Load() != 5 {
			t.Fatalf("%d LLM calls, want 5", calls.Load())
		}
		r.executeRun(t.Context(), "next", f.graph, f.resolved) // Every place came back.
		f.wantRun(t, "next", "completed 0/0/5/0")
	})
}

func TestRunnerStoppedRunKeepsNoPlace(t *testing.T) {
	r := &runner{}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	places := &runPlaces{granted: make(chan struct{}, 1)}
	for range 100 { // select picks at random between the grant and the stop.
		if !r.takePlace(stopped, places) {
			t.Fatal("a granted place was dropped")
		}
		r.releasePlace(places)
	}
	for range 4 {
		r.takePlace(t.Context(), places)
	}
	if r.takePlace(stopped, &runPlaces{granted: make(chan struct{}, 1)}) {
		t.Fatal("a stopped Run got a fifth place")
	}
	for range 4 {
		r.releasePlace(places)
	}
	if r.executing != 0 || len(r.waiting) != 0 {
		t.Fatalf("%d places held, %d Runs waiting", r.executing, len(r.waiting))
	}
}

func TestRunnerStopEndsEveryWaitAtOnce(t *testing.T) {
	for name, earlier := range map[string]string{
		"first stop": `SELECT`,
		"an earlier stop committed without learning it": `WITH r AS (UPDATE runs SET state='cancelled', finished_at=now())
			UPDATE run_documents SET state='cancelled', finished_at=now() WHERE state='running'`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newRun(t, func(*http.Request) (*http.Response, error) {
					refused := answer(http.StatusTooManyRequests, `{}`)
					refused.Header.Set("Retry-After", "60")
					return refused, nil
				}, "a", "b", "c", "d", "e")
				r := &runner{workflowHandler: f.workflowHandler}
				var run sync.WaitGroup
				run.Go(func() { r.executeRun(t.Context(), "r", f.graph, f.resolved) })
				synctest.Wait() // Four Documents wait for the rate limit, and the fifth for a place.
				f.wantRun(t, "r", "running 1/4/0/0")
				f.exec(t, earlier)
				calls, stopped := f.calls.Load(), time.Now()
				if ended, err := r.stopRun(t.Context(), "r"); err != nil || ended.State != "cancelled" {
					t.Fatalf("%+v, %v", ended, err)
				}
				run.Wait()
				f.wantRun(t, "r", "cancelled 1/0/0/0")
				var kept int // The OCR results that the cancelled Documents had already saved.
				if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM run_documents WHERE state='cancelled' AND results::text LIKE '%total 5%'`).Scan(&kept); err != nil || kept != 4 {
					t.Fatalf("%d cancelled Documents kept their finished node, want 4: %v", kept, err)
				}
				if took := time.Since(stopped); took != 0 || calls != 8 || f.calls.Load() != calls {
					t.Fatalf("ended after %s with %d provider calls, then %d", took, calls, f.calls.Load())
				}
				r.stops.Range(func(id, _ any) bool { t.Errorf("Run %s still has its cancel", id); return true })
				if r.executing != 0 || len(r.waiting) != 0 {
					t.Fatalf("%d places held, %d Runs waiting", r.executing, len(r.waiting))
				}
			})
		})
	}
}

func TestRunnerStopsARunThatNothingExecutes(t *testing.T) {
	f := newRun(t, nil, "a")
	r := &runner{workflowHandler: f.workflowHandler}
	closed, closeBrowser := context.WithCancel(t.Context())
	closeBrowser()
	if ended, err := r.stopRun(closed, "r"); err != nil || ended.State != "cancelled" {
		t.Fatalf("%+v, %v", ended, err)
	}
	r.closeUnconfirmedRun(t.Context(), "w", "r") // It may still be waiting to close the Run.
	f.wantRun(t, "r", "cancelled 1/0/0/0")
}

func TestRunnerStopCancelsADocumentThatStartsWhileItWaits(t *testing.T) {
	f := newRun(t, nil, "a", "b")
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// As executeRunDocument does.
	if _, err := tx.Exec(t.Context(), `UPDATE run_documents SET state='running' WHERE id='row-a' AND EXISTS (SELECT FROM runs WHERE id='r' FOR SHARE)`); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() {
		_, err := (&runner{workflowHandler: f.workflowHandler}).stopRun(t.Context(), "r")
		stopped <- err
	}()
	WaitUntilBlocked(t, f.pool, tx.Conn().PgConn().PID(), 1)
	if err := errors.Join(tx.Commit(t.Context()), <-stopped); err != nil {
		t.Fatal(err)
	}
	f.wantRun(t, "r", "cancelled 1/0/0/0")
}
