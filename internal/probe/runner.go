package probe

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// maxExecutingDocuments is shared by all Runs (ADR 0017).
const maxExecutingDocuments = 4

// runner executes Runs in the background. One runner serves the whole process, because it holds the shared limit.
type runner struct {
	*workflowHandler

	mu        sync.Mutex
	executing int
	waiting   []*runPlaces // In arrival order, at most one entry per Run.
}

// runPlaces is one Run's part of the shared limit.
type runPlaces struct {
	held    int // Guarded by runner.mu.
	granted chan struct{}
}

// executeRun executes a saved Run's pending Documents and closes the Run. It returns once none of them is executing.
// When ctx ends first, whoever ended it must close the Run and its unfinished rows: this leaves them as they were.
func (r *runner) executeRun(ctx context.Context, runID string, graph workflow.Graph, resolved map[string]nodeResolution) {
	var rowIDs []string
	if !r.try(ctx, runID, func(ctx context.Context) (err error) {
		rows, _ := r.pool.Query(ctx, `SELECT id FROM run_documents WHERE run_id=$1 AND state='pending' ORDER BY position`, runID) // CollectRows returns its error.
		rowIDs, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	}) {
		return
	}
	places := &runPlaces{granted: make(chan struct{}, 1)}
	var executing sync.WaitGroup
	for _, rowID := range rowIDs {
		if !r.takePlace(ctx, places) {
			break
		}
		executing.Go(func() {
			defer r.releasePlace(places)
			// shortcut: a lost result does not stop the Run yet, which then stays open. Fix before anything starts a Run.
			_ = r.executeRunDocument(ctx, graph, resolved, rowID)
		})
	}
	executing.Wait()
	r.try(ctx, runID, func(ctx context.Context) error {
		// This changes nothing while a Document is open, or once another writer has closed or deleted the Run.
		_, err := r.pool.Exec(ctx, `UPDATE runs SET state='completed', finished_at=now() WHERE id=$1 AND state='running'
 AND NOT EXISTS (SELECT FROM run_documents WHERE run_id=$1 AND state IN ('pending', 'running'))`, runID)
		return err
	})
}

// try makes one attempt at a database step, and reports whether it succeeded.
func (r *runner) try(ctx context.Context, runID string, step func(context.Context) error) bool {
	attempt, cancel := context.WithTimeout(context.WithoutCancel(ctx), workflowSaveBudget)
	defer cancel()
	err := step(attempt)
	if err == nil {
		return true
	}
	var pgErr *pgconn.PgError
	sqlstate := ""
	if errors.As(err, &pgErr) {
		sqlstate = pgErr.Code
	}
	slog.Error("could not read or close a Run", "runId", runID, "sqlstate", sqlstate)
	return false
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
