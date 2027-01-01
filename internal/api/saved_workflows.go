package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const SavedWorkflowsPath = "/api/v1/saved-workflows"

type savedWorkflowResponse struct {
	workflowResponse
	GraphID   string `json:"graphId"`
	GraphName string `json:"graphName"`
}

func (s *server) registerSavedWorkflowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+SavedWorkflowsPath, s.listSavedWorkflows)
	mux.HandleFunc("POST "+SavedWorkflowsPath, s.createSavedWorkflow)
	mux.HandleFunc("GET "+SavedWorkflowsPath+"/{id}", s.getSavedWorkflow)
	mux.HandleFunc("PATCH "+SavedWorkflowsPath+"/{id}", s.patchSavedWorkflow)
	mux.HandleFunc("DELETE "+SavedWorkflowsPath+"/{id}", s.deleteSavedWorkflow)
	mux.HandleFunc("GET "+SavedWorkflowsPath+"/{id}/probe", s.getSavedProbe)
}

// A Workflow owns its folder metadata. Nodes always come from the linked Node Graph.
const linkedGraph = `
	SELECT w.id, w.name, COALESCE(w.color, ''), w.created_at, w.updated_at, g.id, g.name, g.nodes_json
	FROM entries w JOIN workflows g ON g.id = w.graph_id`

func scanSavedWorkflow(row workflowRowScanner) (savedWorkflowResponse, error) {
	var out savedWorkflowResponse
	err := row.Scan(&out.ID, &out.Name, &out.Color, &out.CreatedAt, &out.UpdatedAt, &out.GraphID, &out.GraphName, &out.Nodes)
	return out, err
}

func (s *server) listSavedWorkflows(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `WITH entries AS (SELECT * FROM saved_workflows)`+linkedGraph+` ORDER BY w.created_at, w.id`)
	if err != nil {
		workflowUnavailable(w)
		return
	}
	defer rows.Close()
	items := []savedWorkflowResponse{}
	for rows.Next() {
		item, err := scanSavedWorkflow(rows)
		if err != nil {
			workflowUnavailable(w)
			return
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		workflowUnavailable(w)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": items})
}

func (s *server) getSavedWorkflow(w http.ResponseWriter, r *http.Request) {
	row := s.pool.QueryRow(r.Context(), `WITH entries AS (SELECT * FROM saved_workflows WHERE id = $1)`+linkedGraph, r.PathValue("id"))
	writeSavedWorkflow(w, http.StatusOK, row)
}

func (s *server) createSavedWorkflow(w http.ResponseWriter, r *http.Request) {
	name, graphID, err := decodeSavedWorkflow(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Enter a Workflow name and choose a Node Graph."})
		return
	}
	row := s.pool.QueryRow(r.Context(), `WITH entries AS (
		INSERT INTO saved_workflows (name, graph_id) VALUES ($1, $2) RETURNING *
	)`+linkedGraph, name, graphID)
	writeSavedWorkflow(w, http.StatusCreated, row)
}

func decodeSavedWorkflow(w http.ResponseWriter, r *http.Request) (string, string, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || rejectDuplicateJSONKeys(raw) != nil {
		return "", "", errInvalidWorkflow
	}
	var body struct {
		Name    string `json:"name"`
		GraphID string `json:"graphId"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return "", "", errInvalidWorkflow
	}
	graphID := strings.TrimSpace(body.GraphID)
	if graphID == "" || strings.ContainsRune(graphID, 0) {
		return "", "", errInvalidWorkflow
	}
	name, err := workflow.NormalizeName(body.Name)
	return name, graphID, err
}

func (s *server) patchSavedWorkflow(w http.ResponseWriter, r *http.Request) {
	name, color, err := decodeWorkflowPatch(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow name or color."})
		return
	}
	row := s.pool.QueryRow(r.Context(), `WITH entries AS (
		UPDATE saved_workflows
		SET name = COALESCE(NULLIF($2, ''), name), color = COALESCE(NULLIF($3, ''), color), updated_at = now()
		WHERE id = $1 RETURNING *
	)`+linkedGraph, r.PathValue("id"), name, color)
	writeSavedWorkflow(w, http.StatusOK, row)
}

func (s *server) deleteSavedWorkflow(w http.ResponseWriter, r *http.Request) {
	err := s.removeSavedWorkflow(r.Context(), r.PathValue("id"))
	var run *activeRunError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
	case errors.As(err, &run):
		writeJSON(w, http.StatusConflict, map[string]string{"message": activeRunMessage(run.WorkflowName)})
	case err != nil:
		workflowUnavailable(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *server) removeSavedWorkflow(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM saved_workflows WHERE id = $1 FOR UPDATE`, id).Scan(&id); err != nil {
			return err
		}
		name, err := activeRunUsingSavedWorkflow(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := refuseActiveRun(name); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM saved_workflows WHERE id = $1`, id)
		return err
	})
}

func workflowUnavailable(w http.ResponseWriter) {
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "The Workflow library is unavailable. Try again."})
}

func foreignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func writeSavedWorkflow(w http.ResponseWriter, status int, row pgx.Row) {
	item, err := scanSavedWorkflow(row)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
	case foreignKeyViolation(err):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Node Graph not found."})
	case err != nil:
		workflowUnavailable(w)
	default:
		writeJSON(w, status, item)
	}
}
