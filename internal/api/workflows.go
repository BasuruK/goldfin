package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

const WorkflowsPath = "/api/v1/workflows"

type workflowResponse struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Color     string          `json:"color,omitempty"`
	Nodes     []workflow.Node `json:"nodes"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func (s *server) registerWorkflowRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+WorkflowsPath, s.listWorkflows)
	mux.HandleFunc("POST "+WorkflowsPath, s.createWorkflow)
	mux.HandleFunc("POST "+WorkflowsPath+"/check-toon", checkToon)
	mux.HandleFunc("GET "+WorkflowsPath+"/{id}", s.getWorkflow)
	mux.HandleFunc("PUT "+WorkflowsPath+"/{id}", s.updateWorkflow)
	mux.HandleFunc("PATCH "+WorkflowsPath+"/{id}", s.renameWorkflow)
	mux.HandleFunc("DELETE "+WorkflowsPath+"/{id}", s.deleteWorkflow)
}

func (s *server) listWorkflows(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name, COALESCE(color, ''), nodes_json, created_at, updated_at
		FROM workflows
		ORDER BY created_at, id`)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not load Workflows."})
		return
	}
	defer rows.Close()
	out := []workflowResponse{}
	for rows.Next() {
		item, err := scanWorkflowRow(rows)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not load Workflows."})
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not load Workflows."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": out})
}

func (s *server) createWorkflow(w http.ResponseWriter, r *http.Request) {
	s.saveWorkflow(w, r, "")
}

func (s *server) getWorkflow(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow."})
		return
	}
	out, err := s.loadWorkflow(r.Context(), id)
	if errors.Is(err, errWorkflowNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not load the Workflow."})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) updateWorkflow(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow."})
		return
	}
	s.saveWorkflow(w, r, id)
}

func (s *server) renameWorkflow(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	name, color, err := decodeWorkflowPatch(w, r)
	if id == "" || err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow name or color."})
		return
	}
	// An empty value leaves that field as it is.
	out, err := scanWorkflowRow(s.pool.QueryRow(r.Context(), `
		UPDATE workflows
		SET name = COALESCE(NULLIF($2, ''), name), color = COALESCE(NULLIF($3, ''), color), updated_at = now()
		WHERE id = $1
		RETURNING id, name, COALESCE(color, ''), nodes_json, created_at, updated_at`, id, name, color))
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not rename the Workflow."})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// cardColor is the #rrggbb form an HTML colour input sends.
var cardColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// decodeWorkflowPatch reads a rename, a colour change, or both; it returns "" for a field the body leaves out.
func decodeWorkflowPatch(w http.ResponseWriter, r *http.Request) (name, color string, err error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || rejectDuplicateJSONKeys(raw) != nil {
		return "", "", errInvalidWorkflow
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var body struct {
		Name  *string `json:"name"`
		Color *string `json:"color"`
	}
	if err := dec.Decode(&body); err != nil || (body.Name == nil && body.Color == nil) {
		return "", "", errInvalidWorkflow
	}
	if body.Name != nil {
		if name, err = workflow.NormalizeName(*body.Name); err != nil {
			return "", "", err
		}
	}
	if body.Color != nil {
		if color = *body.Color; !cardColor.MatchString(color) {
			return "", "", errInvalidWorkflow
		}
	}
	return name, color, nil
}

func (s *server) saveWorkflow(w http.ResponseWriter, r *http.Request, id string) {
	graph, err := decodeWorkflowBody(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow."})
		return
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not save the Workflow."})
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	catalog := workflowCatalog{ctx: ctx, tx: tx}
	graph, _, err = workflow.Validate(graph, catalog)
	if err == nil {
		err = catalog.checkDatasets(graph.Nodes)
	}
	if status, message := workflowValidationStatus(err); status != 0 {
		writeJSON(w, status, map[string]string{"message": message})
		return
	}

	var out workflowResponse
	status := http.StatusCreated
	if id == "" {
		out, err = insertWorkflow(ctx, tx, graph)
	} else {
		status = http.StatusOK
		out, err = replaceWorkflow(ctx, tx, id, graph)
	}
	if errors.Is(err, errWorkflowNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not save the Workflow."})
		return
	}
	writeJSON(w, status, out)
}

func (s *server) deleteWorkflow(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow."})
		return
	}
	tag, err := s.pool.Exec(r.Context(), `DELETE FROM workflows WHERE id = $1`, id)
	if foreignKeyViolation(err) {
		writeJSON(w, http.StatusConflict, map[string]string{"message": "Delete the Workflows linked to this Node Graph before deleting it."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not delete the Workflow."})
		return
	}
	if tag.RowsAffected() == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var errWorkflowNotFound = errors.New("workflow not found")

type workflowCatalog struct {
	ctx context.Context
	tx  pgx.Tx
}

func (c workflowCatalog) Connector(id string) (workflow.ConnectorInfo, error) {
	var connector workflow.ConnectorInfo
	// Keep the validated kind stable until the Workflow write commits.
	err := c.tx.QueryRow(c.ctx, `SELECT provider_type, COALESCE(llm_api_mode, '') FROM connectors WHERE id = $1 FOR SHARE`, id).
		Scan(&connector.ProviderType, &connector.LLMApiMode)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflow.ConnectorInfo{}, workflow.ErrMissingReference
	}
	return connector, err
}

func (c workflowCatalog) ModelEnabled(connectorID, modelID string) (bool, error) {
	var enabled bool
	err := c.tx.QueryRow(c.ctx, `
		SELECT enabled FROM connector_models
		WHERE connector_id = $1 AND model_id = $2`, connectorID, modelID,
	).Scan(&enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return enabled, nil
}

func (c workflowCatalog) PromptExists(id string) (bool, error) {
	var one int
	err := c.tx.QueryRow(c.ctx, `SELECT 1 FROM prompts WHERE id = $1 FOR KEY SHARE`, id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// checkDatasets refuses a Dataset node that names a Dataset which does not exist.
func (c workflowCatalog) checkDatasets(nodes []workflow.Node) error {
	for _, node := range nodes {
		// A new Dataset node has no Dataset chosen yet.
		if node.DatasetID == "" {
			continue
		}
		var one int
		// Keeps the Dataset until the Workflow write commits; a Dataset delete takes FOR UPDATE.
		err := c.tx.QueryRow(c.ctx, `SELECT 1 FROM datasets WHERE id = $1 FOR KEY SHARE`, node.DatasetID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return workflow.ErrInvalid
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func workflowValidationStatus(err error) (int, string) {
	if err == nil {
		return 0, ""
	}
	if errors.Is(err, workflow.ErrInvalid) {
		return http.StatusBadRequest, "Invalid Workflow."
	}
	return http.StatusServiceUnavailable, "Could not validate the Workflow."
}

func insertWorkflow(ctx context.Context, tx pgx.Tx, graph workflow.Graph) (workflowResponse, error) {
	nodesJSON, err := json.Marshal(graph.Nodes)
	if err != nil {
		return workflowResponse{}, err
	}
	var out workflowResponse
	err = tx.QueryRow(ctx, `
		INSERT INTO workflows (name, nodes_json)
		VALUES ($1, $2::jsonb)
		RETURNING id, name, COALESCE(color, ''), nodes_json, created_at, updated_at`,
		graph.Name, nodesJSON,
	).Scan(&out.ID, &out.Name, &out.Color, &nodesJSON, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return workflowResponse{}, err
	}
	if err := json.Unmarshal(nodesJSON, &out.Nodes); err != nil {
		return workflowResponse{}, err
	}
	return out, nil
}

func replaceWorkflow(ctx context.Context, tx pgx.Tx, id string, graph workflow.Graph) (workflowResponse, error) {
	nodesJSON, err := json.Marshal(graph.Nodes)
	if err != nil {
		return workflowResponse{}, err
	}
	var out workflowResponse
	err = tx.QueryRow(ctx, `
		UPDATE workflows
		SET name = $2, nodes_json = $3::jsonb, updated_at = now()
		WHERE id = $1
		RETURNING id, name, COALESCE(color, ''), nodes_json, created_at, updated_at`,
		id, graph.Name, nodesJSON,
	).Scan(&out.ID, &out.Name, &out.Color, &nodesJSON, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflowResponse{}, errWorkflowNotFound
	}
	if err != nil {
		return workflowResponse{}, err
	}
	if err := json.Unmarshal(nodesJSON, &out.Nodes); err != nil {
		return workflowResponse{}, err
	}
	return out, nil
}

func (s *server) loadWorkflow(ctx context.Context, id string) (workflowResponse, error) {
	var out workflowResponse
	var nodesJSON []byte
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, COALESCE(color, ''), nodes_json, created_at, updated_at
		FROM workflows WHERE id = $1`, id,
	).Scan(&out.ID, &out.Name, &out.Color, &nodesJSON, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workflowResponse{}, errWorkflowNotFound
	}
	if err != nil {
		return workflowResponse{}, err
	}
	if err := json.Unmarshal(nodesJSON, &out.Nodes); err != nil {
		return workflowResponse{}, err
	}
	return out, nil
}

type workflowRowScanner interface {
	Scan(dest ...any) error
}

func scanWorkflowRow(rows workflowRowScanner) (workflowResponse, error) {
	var out workflowResponse
	var nodesJSON []byte
	if err := rows.Scan(&out.ID, &out.Name, &out.Color, &nodesJSON, &out.CreatedAt, &out.UpdatedAt); err != nil {
		return workflowResponse{}, err
	}
	if err := json.Unmarshal(nodesJSON, &out.Nodes); err != nil {
		return workflowResponse{}, err
	}
	return out, nil
}

var errInvalidWorkflow = errors.New("invalid workflow")

func decodeWorkflowBody(w http.ResponseWriter, r *http.Request) (workflow.Graph, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		return workflow.Graph{}, err
	}
	if err := rejectDuplicateJSONKeys(raw); err != nil {
		return workflow.Graph{}, errInvalidWorkflow
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var body struct {
		Name  string            `json:"name"`
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := dec.Decode(&body); err != nil {
		return workflow.Graph{}, errInvalidWorkflow
	}
	if body.Nodes == nil {
		return workflow.Graph{}, errInvalidWorkflow
	}
	nodes := make([]workflow.Node, 0, len(body.Nodes))
	for _, nodeRaw := range body.Nodes {
		nodeDec := json.NewDecoder(bytes.NewReader(nodeRaw))
		nodeDec.DisallowUnknownFields()
		var node workflow.Node
		if err := nodeDec.Decode(&node); err != nil {
			return workflow.Graph{}, errInvalidWorkflow
		}
		if node.InputNodeIDs == nil {
			node.InputNodeIDs = []string{}
		}
		nodes = append(nodes, node)
	}
	return workflow.Graph{Name: body.Name, Nodes: nodes}, nil
}

// checkToon exercises the same conversion as a Probe without returning any content.
func checkToon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	var samples map[string]string
	if err != nil || json.Unmarshal(raw, &samples) != nil || samples == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid samples."})
		return
	}
	invalid := []string{}
	for id, sample := range samples {
		if _, err := workflow.ToJSON(sample); err != nil {
			invalid = append(invalid, id)
		}
	}
	writeJSON(w, http.StatusOK, map[string][]string{"invalid": invalid})
}
