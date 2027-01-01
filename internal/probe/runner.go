package probe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// maxExecutingDocuments is shared by all Runs (ADR 0017).
	maxExecutingDocuments = 4

	// Also given to the Documents stopped with the one that was lost.
	failedUnsaved = "Goldfin could not save this Run's results, so the Run stopped."

	failedRestarted = "The API restarted before this Document finished."
)

// Runs holds the process's background Runs, so that a shutdown can stop them and wait for them.
type Runs struct {
	pool *pgxpool.Pool
	ctx  context.Context
	stop context.CancelFunc

	mu        sync.Mutex // Orders Begin against Shutdown.
	executing sync.WaitGroup
}

// NewRuns closes every Run an earlier process left in progress, so none can start before that. Runs stop when ctx ends.
// It assumes that no other api process uses the database: it would interrupt that process's Runs.
func NewRuns(ctx context.Context, pool *pgxpool.Pool) (*Runs, error) {
	if err := interruptLeftRuns(ctx, pool); err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	return &Runs{pool: pool, ctx: ctx, stop: stop}, nil
}

// Begin reserves a Run before it is saved, and returns false once the process is stopping: save nothing then.
// Execute the Run with the returned context, which outlives the request. Call done exactly once: after executeRun
// returns, or when the Run was not saved.
func (r *Runs) Begin() (ctx context.Context, done func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ctx.Err() != nil {
		return nil, nil, false
	}
	r.executing.Add(1)
	return r.ctx, r.executing.Done, true
}

// Shutdown refuses new Runs, stops those executing, waits for them and closes what they left.
// When ctx ends first it returns an error, and the next NewRuns closes them.
func (r *Runs) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	r.stop()
	r.mu.Unlock()
	ended := make(chan struct{})
	go func() {
		r.executing.Wait()
		close(ended)
	}()
	select {
	case <-ended:
		return interruptLeftRuns(ctx, r.pool)
	case <-ctx.Done():
		return errors.New("the Runs did not stop in time, so the next start closes them")
	}
}

// interruptLeftRuns closes every Run in progress. Call it only while none is executing.
func interruptLeftRuns(ctx context.Context, pool *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, workflowSaveBudget)
	defer cancel()
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Runs first, as executeRunDocument locks them.
		rows, _ := tx.Query(ctx, `UPDATE runs SET state='interrupted', finished_at=now() WHERE state='running' RETURNING id`) // CollectRows returns its error.
		runIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE run_documents SET state='failed', failure_reason=$2, finished_at=now()
 WHERE run_id=ANY($1) AND state='running'`, runIDs, failedRestarted)
		return err
	})
	if err != nil {
		// The error text can name the database.
		return fmt.Errorf("could not close the Runs left in progress (sqlstate %q, timed out %t)", sqlstateOf(err), errors.Is(err, context.DeadlineExceeded))
	}
	return nil
}

func sqlstateOf(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// runner executes Runs in the background. One runner serves the whole process, because it holds the shared limit.
type runner struct {
	*workflowHandler

	mu        sync.Mutex
	executing int
	waiting   []*runPlaces // In arrival order, at most one entry per Run.

	stops sync.Map // Run ID to the context.CancelFunc of its executeRun.
}

// runPlaces is one Run's part of the shared limit.
type runPlaces struct {
	held    int // Guarded by runner.mu.
	granted chan struct{}
}

// executeRun executes a saved Run's pending Documents and closes the Run. It returns once none of them is executing.
// When ctx ends first, whoever ended it must close the Run and its unfinished rows: this leaves them as they were.
func (r *runner) executeRun(ctx context.Context, runID string, graph workflow.Graph, resolved map[string]nodeResolution) {
	// Before any Document starts. A stop that came earlier finds nothing to cancel, but it has already committed, so no
	// Document of this Run can start.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.stops.Store(runID, cancel)
	defer r.stops.Delete(runID)
	var rowIDs []string
	if !r.untilDone(ctx, runID, func(ctx context.Context) (err error) {
		rows, _ := r.pool.Query(ctx, `SELECT id FROM run_documents WHERE run_id=$1 AND state='pending' ORDER BY position`, runID) // CollectRows returns its error.
		rowIDs, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}) {
		return
	}
	documents, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	places := &runPlaces{granted: make(chan struct{}, 1)}
	var executing sync.WaitGroup
	for _, rowID := range rowIDs {
		if !r.takePlace(documents, places) {
			break
		}
		executing.Go(func() {
			defer r.releasePlace(places)
			if err := r.executeRunDocument(documents, graph, resolved, rowID); errors.Is(err, errRunDocumentNotSaved) {
				stop(err)
			}
		})
	}
	executing.Wait()
	if cause := context.Cause(documents); errors.Is(cause, errRunDocumentNotSaved) {
		slog.Error("stopped a Run", "runId", runID, "error", cause) // The cause holds only a SQLSTATE.
		r.untilDone(ctx, runID, func(ctx context.Context) error { return r.interruptRun(ctx, runID) })
		return
	}
	r.untilDone(ctx, runID, func(ctx context.Context) error {
		// This changes nothing while a Document is open, or once another writer has closed or deleted the Run.
		_, err := r.pool.Exec(ctx, `UPDATE runs SET state='completed', finished_at=now() WHERE id=$1 AND state='running'
 AND NOT EXISTS (SELECT FROM run_documents WHERE run_id=$1 AND state IN ('pending', 'running'))`, runID)
		return err
	})
}

// interruptRun closes a Run that cannot save results. Finished Documents and those never reached stay as they are.
func (r *runner) interruptRun(ctx context.Context, runID string) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		closed, err := tx.Exec(ctx, `UPDATE runs SET state='interrupted', finished_at=now() WHERE id=$1 AND state='running'`, runID)
		if err != nil || closed.RowsAffected() == 0 {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE run_documents SET state='failed', failure_reason=$2, finished_at=now()
 WHERE run_id=$1 AND state='running'`, runID, failedUnsaved)
		return err
	})
}

// stopRun cancels a Run in progress and returns how the Run ended. One that had already ended keeps its state.
func (r *runner) stopRun(ctx context.Context, runID string) (endedRun, error) {
	// A browser that closes must not come between the commit and the cancel.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), workflowSaveBudget)
	defer cancel()
	var run endedRun
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Runs first, as executeRunDocument locks them.
		if _, err := tx.Exec(ctx, `UPDATE runs SET state='cancelled', finished_at=now() WHERE id=$1 AND state='running'`, runID); err != nil {
			return err
		}
		// A new statement, so it sees every Document that started before the Run was locked. An ended Run has none running.
		if _, err := tx.Exec(ctx, `UPDATE run_documents SET state='cancelled', finished_at=now() WHERE run_id=$1 AND state='running'`, runID); err != nil {
			return err
		}
		return noRowsAs(tx.QueryRow(ctx, `SELECT id, dataset_name, state, started_at, finished_at FROM runs WHERE id=$1`, runID).
			Scan(&run.ID, &run.DatasetName, &run.State, &run.StartedAt, &run.FinishedAt), errRunMissing)
	})
	if err != nil {
		return endedRun{}, err
	}
	// Only after the commit, so that a late result finds no running row. Also when the Run had already ended: an earlier
	// stop may have committed without learning it.
	if cancelRun, ok := r.stops.Load(runID); ok {
		cancelRun.(context.CancelFunc)()
	}
	run.StartedAt, run.FinishedAt = run.StartedAt.UTC(), run.FinishedAt.UTC()
	return run, nil
}

// untilDone repeats a database step until it succeeds, so an outage cannot leave the Run open and blocking its Workflow.
// It tries at least once, and returns false when ctx ends first.
func (r *runner) untilDone(ctx context.Context, runID string, step func(context.Context) error) bool {
	for wait := firstBackoff; ; wait = min(2*wait, maxBackoff) {
		attempt, cancel := context.WithTimeout(context.WithoutCancel(ctx), workflowSaveBudget)
		err := step(attempt)
		cancel()
		if err == nil {
			return true
		}
		slog.Error("could not read or close a Run", "runId", runID, "sqlstate", sqlstateOf(err), "retryIn", wait)
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
	}
}

// takePlace waits for one of the shared places, and returns false when ctx ends first.
func (r *runner) takePlace(ctx context.Context, places *runPlaces) bool {
	r.mu.Lock()
	r.waiting = append(r.waiting, places)
	r.grantPlaces()
	r.mu.Unlock()
	select {
	case <-places.granted:
		return true
	case <-ctx.Done():
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := slices.Index(r.waiting, places); i >= 0 {
		r.waiting = slices.Delete(r.waiting, i, i+1)
		return false
	}
	<-places.granted // Granted as ctx ended. The Document refuses to start, and its goroutine gives the place back.
	return true
}

func (r *runner) releasePlace(places *runPlaces) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.executing--
	places.held--
	r.grantPlaces()
}

// grantPlaces gives each free place to the waiting Run that holds the fewest. In arrival order alone, a Run whose
// Documents sit out rate limits would take back every place a faster Run frees. Callers hold mu.
func (r *runner) grantPlaces() {
	for r.executing < maxExecutingDocuments && len(r.waiting) > 0 {
		next := slices.MinFunc(r.waiting, func(a, b *runPlaces) int { return a.held - b.held })
		r.waiting = slices.DeleteFunc(r.waiting, func(p *runPlaces) bool { return p == next })
		r.executing++
		next.held++
		next.granted <- struct{}{}
	}
}
