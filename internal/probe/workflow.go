package probe

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/foundryocr"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	workflowProbePath      = "/api/v1/workflows/{id}/probe"
	WorkflowProbePattern   = "POST " + workflowProbePath
	workflowResolveBudget  = 5 * time.Second
	workflowUploadRoutePad = 30 * time.Second
	workflowSaveBudget     = 5 * time.Second
)

type workflowHandler struct {
	pool *pgxpool.Pool
	ocr  ocrHandler
	llm  llmHandler
}

type workflowProbeResponse struct {
	WorkflowID string              `json:"workflowId"`
	Nodes      []workflowNodeProbe `json:"nodes"`
	// Saved is set only for a saved Workflow; nil keeps the Node Graph response without the key.
	Saved *bool `json:"saved,omitempty"`
}

type workflowNodeProbe struct {
	NodeID        string            `json:"nodeId"`
	NodeName      string            `json:"nodeName"`
	Kind          string            `json:"kind"`
	ModelID       string            `json:"modelId,omitempty"`
	PromptVersion *int              `json:"promptVersion,omitempty"`
	Status        string            `json:"status"`
	StopReason    string            `json:"stopReason,omitempty"`
	Text          string            `json:"text,omitempty"`
	DurationMs    int64             `json:"durationMs"`
	Error         string            `json:"error,omitempty"`
	Usage         *llmUsageResponse `json:"usage,omitempty"`
}

// NewWorkflowHandler runs one uploaded Document through a saved Workflow synchronously.
func NewWorkflowHandler(pool *pgxpool.Pool, box *secretbox.Box, transport http.RoundTripper) http.Handler {
	h := workflowHandler{
		pool: pool,
		ocr: ocrHandler{
			pool:            pool,
			box:             box,
			azureExecutor:   azureocr.New(transport),
			foundryExecutor: foundryocr.New(transport),
		},
		llm: llmHandler{pool: pool, box: box, executor: llm.New(transport)},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		uploadBudget := workflowRouteBudget(1)
		deadline := time.Now().Add(uploadBudget)
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline)
		h.serveWorkflowProbe(w, r)
	})
}

func (h *workflowHandler) serveWorkflowProbe(w http.ResponseWriter, r *http.Request) {
	arrived := time.Now()
	savedID := r.PathValue("savedID")
	workflowID := strings.TrimSpace(cmp.Or(savedID, r.PathValue("id")))
	if workflowID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
		return
	}
	document, documentName, documentMIME, err := readWorkflowDocument(w, r)
	if err != nil {
		return
	}
	loadCtx, loadCancel := context.WithTimeout(r.Context(), workflowResolveBudget)
	wf, err := h.loadWorkflow(loadCtx, workflowID, savedID != "")
	loadCancel()
	if errors.Is(err, errWorkflowMissing) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Workflow not found."})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not run the Workflow Probe."})
		return
	}
	graph := workflow.Graph{Name: wf.Name, Nodes: wf.Nodes}
	order, err := workflow.ExecutionOrder(graph)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not run the Workflow Probe."})
		return
	}
	doc, ok := prepareDocument(w, wf.Nodes, document, documentMIME)
	if !ok {
		return
	}
	routeBudget := workflowRouteBudget(len(order))
	routeDeadline := time.Now().Add(routeBudget)
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(routeDeadline)
	_ = rc.SetWriteDeadline(routeDeadline)

	results, runErr := h.runWorkflowNodes(r.Context(), wf, order, doc)
	if runErr != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not run the Workflow Probe."})
		return
	}
	finished := time.Now()
	response := workflowProbeResponse{WorkflowID: workflowID, Nodes: results}
	if savedID != "" {
		// The row keeps what the Workflows page receives, whatever this caller asked for.
		kept := slices.Clone(results)
		clearHiddenWorkflowOutputs(kept, wf.Nodes, true)
		saved := h.saveProbe(r.Context(), savedWorkflowProbe{
			workflowID: workflowID, workflow: wf, results: kept,
			documentName: documentName, documentSize: len(document),
			duration: finished.Sub(arrived), finishedAt: finished,
		})
		response.Saved = &saved
	}
	clearHiddenWorkflowOutputs(results, wf.Nodes, r.Header.Get("Goldfin-Node-Outputs") == "true")
	writeJSON(w, http.StatusOK, response)
}

type savedWorkflowProbe struct {
	workflowID   string
	workflow     storedWorkflow
	results      []workflowNodeProbe
	documentName string
	documentSize int
	duration     time.Duration
	finishedAt   time.Time
}

// saveProbe replaces the Workflow's latest Probe and reports whether it was written.
// ponytail: the last write wins; compare finished_at in the upsert if overlapping Probes ever land out of order.
func (h *workflowHandler) saveProbe(ctx context.Context, p savedWorkflowProbe) bool {
	// A stopped Probe can surface as a failed node, so the request says whether it was stopped.
	if ctx.Err() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, workflowSaveBudget)
	defer cancel()
	results, err := json.Marshal(p.results)
	if err == nil {
		_, err = h.pool.Exec(ctx, `INSERT INTO workflow_probes
 (workflow_id, workflow_name, graph_nodes, results, document_name, document_size, duration_ms, finished_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
 ON CONFLICT (workflow_id) DO UPDATE SET workflow_name=EXCLUDED.workflow_name, graph_nodes=EXCLUDED.graph_nodes,
 results=EXCLUDED.results, document_name=EXCLUDED.document_name, document_size=EXCLUDED.document_size,
 duration_ms=EXCLUDED.duration_ms, finished_at=EXCLUDED.finished_at`,
			p.workflowID, p.workflow.Name, p.workflow.NodesJSON, results,
			p.documentName, p.documentSize, p.duration.Milliseconds(), p.finishedAt)
	}
	if err != nil {
		// Only the SQLSTATE: the error text can quote extracted text or the file name.
		var pgErr *pgconn.PgError
		sqlstate := ""
		if errors.As(err, &pgErr) {
			sqlstate = pgErr.Code
		}
		slog.Error("could not save the latest Probe", "workflowId", p.workflowID, "sqlstate", sqlstate,
			"timedOut", errors.Is(err, context.DeadlineExceeded))
		return false
	}
	return true
}

func (h *workflowHandler) runWorkflowNodes(ctx context.Context, wf storedWorkflow, order []string, doc workflowDocument) ([]workflowNodeProbe, error) {
	byID := make(map[string]workflow.Node, len(wf.Nodes))
	names := make(map[string]string, len(wf.Nodes))
	for _, node := range wf.Nodes {
		id := strings.TrimSpace(node.ID)
		byID[id] = node
		names[id] = strings.TrimSpace(node.Name)
	}
	outputs := make(map[string]string, len(order))
	if doc.mimeType == "text/plain" {
		outputs[doc.sourceID] = string(doc.data)
	}
	stopped := make(map[string]string)
	results := make([]workflowNodeProbe, 0, len(order))
	for _, nodeID := range order {
		item, err := h.runWorkflowNode(ctx, nodeID, byID[nodeID], names, outputs, stopped, doc)
		if err != nil {
			return nil, err
		}
		results = append(results, item)
		if item.Status == "failed" {
			break
		}
		if item.Kind != workflow.File {
			outputs[nodeID] = item.Text
			stopped[nodeID] = item.StopReason
		}
	}
	return results, nil
}

func (h *workflowHandler) runWorkflowNode(ctx context.Context, nodeID string, node workflow.Node, names, outputs, stopped map[string]string, doc workflowDocument) (workflowNodeProbe, error) {
	connectorID := strings.TrimSpace(node.ConnectorID)
	modelID := strings.TrimSpace(node.ModelID)
	started := time.Now()
	kind := node.Operation
	if kind == "" {
		kindCtx, cancel := context.WithTimeout(ctx, workflowResolveBudget)
		resolved, err := h.nodeKind(kindCtx, connectorID)
		cancel()
		if err != nil {
			if isInvalidConnectorID(err) || errors.Is(err, pgx.ErrNoRows) {
				return failedWorkflowNode(nodeID, names[nodeID], modelID, started), nil
			}
			return workflowNodeProbe{}, err
		}
		kind = resolved
	}
	item := workflowNodeProbe{NodeID: nodeID, NodeName: names[nodeID], ModelID: modelID, Kind: kind}
	switch kind {
	case workflow.File:
		item.Status = "completed"
	case workflow.Convert, workflow.Display:
		source := strings.TrimSpace(node.InputNodeIDs[0])
		item = runOperation(node, item, outputs[source], stopped[source])
		item.DurationMs = time.Since(started).Milliseconds()
	case workflow.KindOCR:
		item = h.runOCRNode(ctx, doc.data, doc.mimeType, item, started, connectorID, modelID)
	case workflow.KindLLM:
		input, attachment := doc.llmInput(node, outputs, names)
		item = h.runLLMNode(ctx, item, started, connectorID, modelID, input, strings.TrimSpace(node.PromptID), attachment)
	default:
		item = failedWorkflowNode(nodeID, names[nodeID], modelID, started)
	}
	return item, nil
}

func failedWorkflowNode(nodeID, nodeName, modelID string, started time.Time) workflowNodeProbe {
	return workflowNodeProbe{
		NodeID: nodeID, NodeName: nodeName, ModelID: modelID, Status: "failed",
		DurationMs: time.Since(started).Milliseconds(), Error: "The Connector cannot run this node.",
	}
}

// clearHiddenWorkflowOutputs blanks outputs per caller, and only in a graph with Displays.
func clearHiddenWorkflowOutputs(results []workflowNodeProbe, nodes []workflow.Node, includeNodeOutputs bool) {
	if !slices.ContainsFunc(nodes, func(n workflow.Node) bool { return n.Operation == workflow.Display }) {
		return
	}
	byID := make(map[string]workflow.Node, len(nodes))
	for _, node := range nodes {
		byID[strings.TrimSpace(node.ID)] = node
	}
	for i := range results {
		node := byID[results[i].NodeID]
		visible := includeNodeOutputs
		if node.Operation == workflow.Display {
			visible = !node.Inactive
		}
		if !visible {
			results[i].Text = ""
		}
	}
}

func workflowRouteBudget(nodeCount int) time.Duration {
	if nodeCount < 1 {
		nodeCount = 1
	}
	perNode := azureocr.ProcessingBudget + llm.CompletionBudget
	return perNode*time.Duration(nodeCount) + workflowUploadRoutePad
}

var errWorkflowMissing = errors.New("workflow not found")

type storedWorkflow struct {
	Name      string
	Nodes     []workflow.Node
	NodesJSON []byte // as loaded, so a saved Probe keeps the graph that ran
}

func (h *workflowHandler) loadWorkflow(ctx context.Context, id string, linked bool) (storedWorkflow, error) {
	var wf storedWorkflow
	query := `SELECT name, nodes_json FROM workflows WHERE id = $1`
	if linked {
		query = `SELECT w.name, g.nodes_json FROM saved_workflows w
 JOIN workflows g ON g.id=w.graph_id WHERE w.id=$1`
	}
	err := h.pool.QueryRow(ctx, query, id).Scan(&wf.Name, &wf.NodesJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return storedWorkflow{}, errWorkflowMissing
	}
	if err != nil {
		return storedWorkflow{}, err
	}
	if err := json.Unmarshal(wf.NodesJSON, &wf.Nodes); err != nil {
		return storedWorkflow{}, err
	}
	return wf, nil
}

func (h *workflowHandler) nodeKind(ctx context.Context, connectorID string) (string, error) {
	var connector workflow.ConnectorInfo
	err := h.pool.QueryRow(ctx, `SELECT provider_type, COALESCE(llm_api_mode, '') FROM connectors WHERE id = $1`, connectorID).
		Scan(&connector.ProviderType, &connector.LLMApiMode)
	return connector.Kind(), err
}

func joinNodeInputs(node workflow.Node, outputs map[string]string, names map[string]string) string {
	inputs := node.InputNodeIDs
	if len(inputs) == 1 {
		return outputs[strings.TrimSpace(inputs[0])]
	}
	var b strings.Builder
	for i, raw := range inputs {
		id := strings.TrimSpace(raw)
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("## ")
		b.WriteString(names[id])
		b.WriteString("\n")
		b.WriteString(outputs[id])
	}
	return b.String()
}

func (h *workflowHandler) runOCRNode(ctx context.Context, document []byte, documentMIME string, item workflowNodeProbe, started time.Time, connectorID, modelID string) workflowNodeProbe {
	execCtx, cancel := context.WithTimeout(ctx, azureocr.ProcessingBudget)
	defer cancel()
	resolved, err := h.ocr.resolve(execCtx, connectorID, modelID)
	if err != nil {
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = workflowNodeOCRError(err)
		return item
	}
	doc := azureocr.Document{Bytes: document, MIMEType: documentMIME}
	var content string
	switch resolved.provider {
	case "azure_document_intelligence":
		var extraction azureocr.Extraction
		extraction, err = h.ocr.azureExecutor.Extract(execCtx, resolved.azure, doc)
		content = extraction.Content
	case "azure_foundry":
		var extraction foundryocr.Extraction
		extraction, err = h.ocr.foundryExecutor.Extract(execCtx, resolved.foundry, foundryocr.Document{Bytes: document, MIMEType: documentMIME})
		content = extraction.Content
	default:
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = "The Connector cannot run this node."
		return item
	}
	if err != nil {
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = workflowNodeOCRError(err)
		return item
	}
	item.Status = "completed"
	item.Text = content
	item.DurationMs = time.Since(started).Milliseconds()
	return item
}

func (h *workflowHandler) runLLMNode(ctx context.Context, item workflowNodeProbe, started time.Time, connectorID, modelID, input, promptID string, attachment llm.Document) workflowNodeProbe {
	resolveCtx, resolveCancel := context.WithTimeout(ctx, llmResolveBudget)
	cfg, promptVersion, err := h.llm.resolve(resolveCtx, connectorID, modelID, &promptID)
	resolveCancel()
	if err != nil {
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = workflowNodeLLMError(err)
		return item
	}
	if promptVersion != nil {
		v := promptVersion.Version
		item.PromptVersion = &v
	}
	execCtx, execCancel := context.WithTimeout(ctx, llm.CompletionBudget)
	defer execCancel()
	cfg.Document = attachment
	result, err := h.llm.executor.Complete(execCtx, cfg, input)
	if err != nil {
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = workflowNodeLLMError(err)
		return item
	}
	item.DurationMs = time.Since(started).Milliseconds()
	if result.Usage != nil {
		item.Usage = &llmUsageResponse{
			InputTokens:  result.Usage.InputTokens,
			OutputTokens: result.Usage.OutputTokens,
			TotalTokens:  result.Usage.TotalTokens,
		}
	}
	if result.Stopped != "" {
		item.Status = "incomplete"
		item.StopReason = result.Stopped
		item.Text = result.Content
		return item
	}
	item.Status = "completed"
	item.Text = result.Content
	return item
}

// readWorkflowDocument returns the Document, its base file name and its media type.
func readWorkflowDocument(w http.ResponseWriter, r *http.Request) ([]byte, string, string, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/form-data") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
		return nil, "", "", errInvalidProbeRequest
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDocumentBytes+maxMultipartOverhead)
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
		return nil, "", "", errInvalidProbeRequest
	}
	var document []byte
	var documentName, documentMIME string
	documentSeen := false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			rejectWorkflowDocument(w, err)
			return nil, "", "", err
		}
		switch part.FormName() {
		case "document":
			if documentSeen {
				writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
				return nil, "", "", errInvalidProbeRequest
			}
			documentSeen = true
			// FileName drops only this platform's separators; a Windows client's path must go too.
			documentName = part.FileName()
			documentName = documentName[strings.LastIndexByte(documentName, '\\')+1:]
			documentMIME = strings.TrimSpace(part.Header.Get("Content-Type"))
			document, err = readBoundedBytes(part, maxDocumentBytes)
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
			return nil, "", "", errInvalidProbeRequest
		}
		if err != nil {
			rejectWorkflowDocument(w, err)
			return nil, "", "", err
		}
	}
	if !documentSeen || len(document) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
		return nil, "", "", errInvalidProbeRequest
	}
	return document, documentName, documentMIME, nil
}

var errInvalidProbeRequest = errors.New("invalid workflow probe request")

func rejectWorkflowDocument(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.Is(err, errTooLarge) || errors.As(err, &maxBytesErr) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"message": "Request is too large."})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
}

func workflowNodeOCRError(err error) string {
	switch {
	case errors.Is(err, errDisabledModel):
		return "The model is not enabled on this Connector."
	case errors.Is(err, errWrongConnector):
		return "The Connector cannot run this node."
	case errors.Is(err, azureocr.ErrInvalidInput), errors.Is(err, foundryocr.ErrInvalidInput):
		return "Invalid OCR settings for this node."
	case errors.Is(err, context.DeadlineExceeded):
		return "OCR timed out."
	case errors.Is(err, context.Canceled):
		return "OCR was canceled."
	default:
		return "Could not extract the Document."
	}
}

func workflowNodeLLMError(err error) string {
	var statusErr llm.HTTPStatusError
	if errors.As(err, &statusErr) {
		return llm.ConnectorHTTPMessage(statusErr)
	}
	switch {
	case errors.Is(err, errDisabledModel):
		return "The model is not enabled on this Connector."
	case errors.Is(err, errWrongConnector), errors.Is(err, errUnknownPrompt):
		return "The Connector cannot run this node."
	case errors.Is(err, llm.ErrInvalidInput):
		return "Invalid LLM settings for this node."
	case errors.Is(err, context.DeadlineExceeded):
		return "LLM timed out."
	case errors.Is(err, context.Canceled):
		return "LLM was canceled."
	default:
		return "Could not complete the LLM request."
	}
}

func runOperation(node workflow.Node, item workflowNodeProbe, input, stopped string) workflowNodeProbe {
	item.Status = "completed"
	if stopped != "" {
		item.Status = "incomplete"
		item.StopReason = stopped
		item.Text = input
		return item
	}
	if node.Operation == workflow.Display {
		if !node.Inactive {
			item.Text = input
		}
		return item
	}
	converted, err := workflow.ToJSON(input)
	if err != nil {
		item.Status = "failed"
		item.Error = "Could not convert the TOON response to JSON.\n" + err.Error()
		return item
	}
	item.Text = converted
	return item
}
