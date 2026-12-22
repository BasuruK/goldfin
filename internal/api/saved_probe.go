package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

type savedProbeResponse struct {
	WorkflowID   string          `json:"workflowId"`
	WorkflowName string          `json:"workflowName"`
	GraphNodes   []workflow.Node `json:"graphNodes"`
	Nodes        json.RawMessage `json:"nodes"`
	DocumentName string          `json:"documentName"`
	DocumentSize int64           `json:"documentSize"`
	DurationMs   int64           `json:"durationMs"`
	FinishedAt   time.Time       `json:"finishedAt"`
}

func (s *server) getSavedProbe(w http.ResponseWriter, r *http.Request) {
	var out savedProbeResponse
	var found bool
	// The COALESCEs only let a Workflow without a Probe scan; found discards those values.
	err := s.pool.QueryRow(r.Context(), `
		SELECT p.workflow_id IS NOT NULL, w.id, COALESCE(p.workflow_name, ''), COALESCE(p.graph_nodes, '[]'), COALESCE(p.results, '[]'),
			COALESCE(p.document_name, ''), COALESCE(p.document_size, 0), COALESCE(p.duration_ms, 0), COALESCE(p.finished_at, 'epoch')
		FROM saved_workflows w LEFT JOIN workflow_probes p ON p.workflow_id = w.id
		WHERE w.id = $1`, r.PathValue("id")).Scan(
		&found, &out.WorkflowID, &out.WorkflowName, &out.GraphNodes, &out.Nodes,
		&out.DocumentName, &out.DocumentSize, &out.DurationMs, &out.FinishedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
	case err != nil:
		workflowUnavailable(w)
	case !found:
		writeJSON(w, http.StatusOK, map[string]any{"probe": nil})
	default:
		out.FinishedAt = out.FinishedAt.UTC()
		writeJSON(w, http.StatusOK, map[string]any{"probe": out})
	}
}
