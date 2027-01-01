// Package handler mounts the Connector API and Probe routes on one HTTP handler.
package handler

import (
	"net/http"

	"github.com/BasuruK/goldfin/internal/api"
	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/probe"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New wires Connector create/list and Probe routes. Probe routes use the executor budget; Connector routes keep the short database guard.
func New(pool *pgxpool.Pool, box *secretbox.Box, store blobstore.Store, transport http.RoundTripper) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(probe.OCRPattern, probe.NewOCRHandler(pool, box, transport))
	mux.Handle(probe.LLMPattern, probe.NewLLMHandler(pool, box, transport))
	workflowProbe := probe.NewWorkflowHandler(pool, box, store, transport)
	mux.Handle(probe.WorkflowProbePattern, workflowProbe)
	mux.Handle("POST "+api.SavedWorkflowsPath+"/{savedID}/probe", workflowProbe)
	mux.Handle("/", api.NewHandler(pool, box, store))
	return mux
}

// NewWithRuns adds the routes that start and stop a Run to New's. Call it once per process: it owns the one runner.
func NewWithRuns(runs *probe.Runs, pool *pgxpool.Pool, box *secretbox.Box, store blobstore.Store, transport http.RoundTripper) http.Handler {
	mux := http.NewServeMux()
	start, stop := probe.NewRunHandlers(runs, pool, box, store, transport)
	mux.Handle("POST "+api.SavedWorkflowsPath+"/{savedID}/runs", start)
	mux.Handle("POST "+api.RunsPath+"/{runID}/stop", stop)
	mux.Handle("/", New(pool, box, store, transport))
	return mux
}
