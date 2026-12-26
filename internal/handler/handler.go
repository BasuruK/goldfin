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
// No route uses the blob store yet; Dataset uploads are its first user.
func New(pool *pgxpool.Pool, box *secretbox.Box, _ blobstore.Store, transport http.RoundTripper) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(probe.OCRPattern, probe.NewOCRHandler(pool, box, transport))
	mux.Handle(probe.LLMPattern, probe.NewLLMHandler(pool, box, transport))
	workflowProbe := probe.NewWorkflowHandler(pool, box, transport)
	mux.Handle(probe.WorkflowProbePattern, workflowProbe)
	mux.Handle("POST "+api.SavedWorkflowsPath+"/{savedID}/probe", workflowProbe)
	mux.Handle("/", api.NewHandler(pool, box))
	return mux
}
