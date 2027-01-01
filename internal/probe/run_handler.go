package probe

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/jackc/pgx/v5/pgxpool"
)

const refusedStopping refusal = "The API is stopping. Start the Run again once it is back."

type runHandler struct {
	*runner
	runs *Runs
}

// NewRunHandler starts Runs of saved Workflows. Call it once per process, as it owns the one runner.
func NewRunHandler(runs *Runs, pool *pgxpool.Pool, box *secretbox.Box, store blobstore.Store, transport http.RoundTripper) http.Handler {
	h := &runHandler{runs: runs, runner: &runner{workflowHandler: newWorkflowHandler(pool, box, store, transport)}}
	return http.HandlerFunc(h.startRun)
}

// startRun saves a Run and answers, leaving it to execute in the background.
//
//nolint:contextcheck // The Run must outlive the request, so it executes with the context that Runs.Begin returns.
func (h *runHandler) startRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	workflowID := r.PathValue("savedID")
	start, err := h.prepareRun(r.Context(), workflowID)
	if err != nil {
		rejectRun(w, workflowID, err)
		return
	}
	runCtx, done, ok := h.runs.Begin()
	if !ok {
		rejectRun(w, workflowID, refusedStopping)
		return
	}
	// Called once on every path, a panic included: a shutdown waits for it.
	inBackground := false
	defer func() {
		if !inBackground {
			done()
		}
	}()
	run, err := h.saveRun(r.Context(), start)
	var background func(context.Context)
	switch {
	case err == nil:
		background = func(ctx context.Context) { h.executeRun(ctx, run.ID, start.graph, start.resolved) }
	case errors.Is(err, refusedUnconfirmed):
		background = func(ctx context.Context) { h.closeUnconfirmedRun(ctx, workflowID, run.ID) }
	default:
		rejectRun(w, workflowID, err)
		return
	}
	inBackground = true
	go func() {
		defer done()
		background(runCtx)
	}()
	if err != nil {
		rejectRun(w, workflowID, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func rejectRun(w http.ResponseWriter, workflowID string, err error) {
	status, message := http.StatusServiceUnavailable, "Could not start the Run."
	var reason refusal
	switch {
	case errors.Is(err, errWorkflowMissing):
		status, message = http.StatusNotFound, "Workflow not found."
	case errors.As(err, &reason):
		message = string(reason)
		switch reason {
		case refusedStopping, refusedUnreadNode, refusedUnconfirmed:
		case refusedCredentialText:
			status = http.StatusUnprocessableEntity
		default:
			status = http.StatusConflict
		}
	}
	if status == http.StatusServiceUnavailable {
		// Not the error, whose text can name the database.
		slog.Error("could not start a Run", "workflowId", workflowID, "reason", message, "sqlstate", sqlstateOf(err),
			"timedOut", errors.Is(err, context.DeadlineExceeded))
	}
	writeJSON(w, status, map[string]string{"message": message})
}
