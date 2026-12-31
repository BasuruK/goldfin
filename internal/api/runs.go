package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// RunsPath is the collection for a single Run and its Documents.
const RunsPath = "/api/v1/runs"

type runListItem struct {
	ID          string     `json:"id"`
	DatasetName string     `json:"datasetName"`
	State       string     `json:"state"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
}

type documentStateCounts struct {
	Pending   int `json:"pending"`
	Running   int `json:"running"`
	Completed int `json:"completed"`
	Failed    int `json:"failed"`
	Cancelled int `json:"cancelled"`
}

type runDocumentSummary struct {
	ID            string          `json:"id"`
	DocumentID    string          `json:"documentId"`
	Name          string          `json:"name"`
	Size          int64           `json:"size"`
	State         string          `json:"state"`
	FailureReason *string         `json:"failureReason,omitempty"`
	DurationMs    *int64          `json:"durationMs,omitempty"`
	FinishedAt    *time.Time      `json:"finishedAt,omitempty"`
	Nodes         json.RawMessage `json:"nodes,omitempty"`
}

type runDetailResponse struct {
	ID                  string               `json:"id"`
	WorkflowID          string               `json:"workflowId"`
	WorkflowName        string               `json:"workflowName"`
	DatasetName         string               `json:"datasetName"`
	State               string               `json:"state"`
	StartedAt           time.Time            `json:"startedAt"`
	FinishedAt          *time.Time           `json:"finishedAt,omitempty"`
	DocumentStateCounts documentStateCounts  `json:"documentStateCounts"`
	Documents           []runDocumentSummary `json:"documents"`
}

// runDocumentResponse is a saved Probe whose duration and finish time are absent until the Document ends.
type runDocumentResponse struct {
	savedProbeResponse
	DurationMs *int64     `json:"durationMs,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

func (s *server) registerRunRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+SavedWorkflowsPath+"/{id}/runs", s.listWorkflowRuns)
	mux.HandleFunc("GET "+RunsPath+"/{runID}", s.getRun)
	mux.HandleFunc("DELETE "+RunsPath+"/{runID}", s.deleteRun)
	mux.HandleFunc("GET "+RunsPath+"/{runID}/documents/{documentID}", s.getRunDocument)
}

func (s *server) listWorkflowRuns(w http.ResponseWriter, r *http.Request) {
	workflowID := r.PathValue("id")
	if !postgresText(workflowID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	var exists bool
	if err := s.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM saved_workflows WHERE id = $1)`, workflowID).Scan(&exists); err != nil {
		runUnavailable(w)
		return
	}
	if !exists {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, dataset_name, state, started_at, finished_at
		FROM runs
		WHERE workflow_id = $1
		ORDER BY started_at DESC, id`, workflowID)
	if err != nil {
		runUnavailable(w)
		return
	}
	defer rows.Close()
	items := []runListItem{}
	for rows.Next() {
		var item runListItem
		if err := rows.Scan(&item.ID, &item.DatasetName, &item.State, &item.StartedAt, &item.FinishedAt); err != nil {
			runUnavailable(w)
			return
		}
		inUTC(&item.StartedAt, item.FinishedAt)
		items = append(items, item)
	}
	if rows.Err() != nil {
		runUnavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": items})
}

func (s *server) getRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runID")
	if !postgresText(runID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Run not found."})
		return
	}
	out, err := s.loadRunDetail(r.Context(), runID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Run not found."})
	case err != nil:
		runUnavailable(w)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *server) deleteRun(w http.ResponseWriter, r *http.Request) {
	runID := r.PathValue("runID")
	if !postgresText(runID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Run not found."})
		return
	}
	// One statement, so a Run cannot change state between the check and the delete. run_documents cascades.
	tag, err := s.pool.Exec(r.Context(), `DELETE FROM runs WHERE id = $1 AND state <> 'running'`, runID)
	if err == nil && tag.RowsAffected() > 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Nothing was deleted; this read only picks the message.
	var found bool
	if err == nil {
		err = s.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT FROM runs WHERE id = $1)`, runID).Scan(&found)
	}
	switch {
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not delete the Run."})
	case !found:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Run not found."})
	default:
		writeJSON(w, http.StatusConflict, map[string]string{"message": "Stop this Run before deleting it."})
	}
}

func (s *server) loadRunDetail(ctx context.Context, runID string) (runDetailResponse, error) {
	var out runDetailResponse
	err := s.pool.QueryRow(ctx, `
		SELECT id, workflow_id, workflow_name, dataset_name, state, started_at, finished_at
		FROM runs WHERE id = $1`, runID).
		Scan(&out.ID, &out.WorkflowID, &out.WorkflowName, &out.DatasetName, &out.State, &out.StartedAt, &out.FinishedAt)
	if err != nil {
		return runDetailResponse{}, err
	}
	inUTC(&out.StartedAt, out.FinishedAt)
	out.Documents, err = s.runDocumentSummaries(ctx, runID)
	if err != nil {
		return runDetailResponse{}, err
	}
	// Counted from the list just read, so the two cannot disagree.
	for _, doc := range out.Documents {
		switch doc.State {
		case "pending":
			out.DocumentStateCounts.Pending++
		case "running":
			out.DocumentStateCounts.Running++
		case "completed":
			out.DocumentStateCounts.Completed++
		case "failed":
			out.DocumentStateCounts.Failed++
		case "cancelled":
			out.DocumentStateCounts.Cancelled++
		}
	}
	return out, nil
}

func (s *server) runDocumentSummaries(ctx context.Context, runID string) ([]runDocumentSummary, error) {
	// Extracted text stays in the database: this view is polled.
	rows, err := s.pool.Query(ctx, `
		SELECT id, document_id, document_name, document_size, state, failure_reason, duration_ms, finished_at,
			CASE WHEN state = 'running' THEN (SELECT COALESCE(jsonb_agg(node - 'text'), '[]') FROM jsonb_array_elements(results) node) END
		FROM run_documents
		WHERE run_id = $1
		ORDER BY position`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := []runDocumentSummary{}
	for rows.Next() {
		var doc runDocumentSummary
		if err := rows.Scan(&doc.ID, &doc.DocumentID, &doc.Name, &doc.Size, &doc.State, &doc.FailureReason,
			&doc.DurationMs, &doc.FinishedAt, &doc.Nodes); err != nil {
			return nil, err
		}
		inUTC(doc.FinishedAt)
		docs = append(docs, doc)
	}
	return docs, rows.Err()
}

func (s *server) getRunDocument(w http.ResponseWriter, r *http.Request) {
	runID, documentID := r.PathValue("runID"), r.PathValue("documentID")
	if !postgresText(runID) || !postgresText(documentID) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Document not found."})
		return
	}
	var out runDocumentResponse
	// A Run's definitions are {"graph":{"nodes":[workflow.Node, …]}}, as starting a Run (#350) must write them.
	// Only that list is read, so the snapshot's Connector definitions stay in the database.
	err := s.pool.QueryRow(r.Context(), `
		SELECT r.workflow_id, r.workflow_name, COALESCE(r.definitions->'graph'->'nodes', '[]'), d.results,
			d.document_name, d.document_size, d.duration_ms, d.finished_at
		FROM runs r
		JOIN run_documents d ON d.run_id = r.id
		WHERE r.id = $1 AND d.document_id = $2`, runID, documentID).
		Scan(&out.WorkflowID, &out.WorkflowName, &out.GraphNodes, &out.Nodes,
			&out.DocumentName, &out.DocumentSize, &out.DurationMs, &out.FinishedAt)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Document not found."})
	case err != nil:
		runUnavailable(w)
	default:
		inUTC(out.FinishedAt)
		writeJSON(w, http.StatusOK, out)
	}
}

func inUTC(times ...*time.Time) {
	for _, t := range times {
		if t != nil {
			*t = t.UTC()
		}
	}
}

func runUnavailable(w http.ResponseWriter) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not load the Run."})
}
