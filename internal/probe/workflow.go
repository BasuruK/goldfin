package probe

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/blobstore"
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
	pool  *pgxpool.Pool
	store blobstore.Store
	ocr   ocrHandler
	llm   llmHandler

	rateLimits rateLimits // Zero on the shared handler; a Run sets it on its own copy.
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

func newWorkflowHandler(pool *pgxpool.Pool, box *secretbox.Box, store blobstore.Store, transport http.RoundTripper) *workflowHandler {
	return &workflowHandler{
		pool:  pool,
		store: store,
		ocr: ocrHandler{
			pool:            pool,
			box:             box,
			azureExecutor:   azureocr.New(transport),
			foundryExecutor: foundryocr.New(transport),
		},
		llm: llmHandler{pool: pool, box: box, executor: llm.New(transport)},
	}
}

// NewWorkflowHandler runs one Document, uploaded or stored in a Dataset, through a saved Workflow synchronously.
func NewWorkflowHandler(pool *pgxpool.Pool, box *secretbox.Box, store blobstore.Store, transport http.RoundTripper) http.Handler {
	h := newWorkflowHandler(pool, box, store, transport)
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
	sent, err := readWorkflowDocument(w, r)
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
	// A graph that orders has every node in its order, so the node count sizes the budget before execution.
	routeDeadline := time.Now().Add(workflowRouteBudget(len(wf.Nodes)))
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(routeDeadline)
	_ = rc.SetWriteDeadline(routeDeadline)

	doc, err := h.chooseDocument(r.Context(), wf.Nodes, sent)
	if err != nil {
		rejectWorkflowExecution(w, err)
		return
	}
	resolved, err := h.resolveWorkflow(r.Context(), wf.Nodes)
	if err != nil {
		rejectWorkflowExecution(w, err)
		return
	}
	results, err := h.executeDocument(r.Context(), workflow.Graph{Name: wf.Name, Nodes: wf.Nodes}, resolved, doc.data, doc.mimeType, nil)
	if err != nil {
		rejectWorkflowExecution(w, err)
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
			documentName: doc.name, documentSize: len(doc.data),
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

func (h *workflowHandler) runOCRNode(ctx context.Context, document []byte, documentMIME string, item workflowNodeProbe, started time.Time, resolved *ocrResolved, resolveErr error) workflowNodeProbe {
	if resolveErr != nil {
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = workflowNodeOCRError(resolveErr)
		return item
	}
	execCtx, cancel := context.WithTimeout(ctx, azureocr.ProcessingBudget)
	defer cancel()
	var err error
	doc := azureocr.Document{Bytes: document, MIMEType: documentMIME}
	var content string
	switch resolved.provider {
	case "azure_document_intelligence":
		err = h.rateLimits.send(execCtx, func(wait retryWait) error {
			config := resolved.azure
			config.RetryPoll = wait
			extraction, err := h.ocr.azureExecutor.Extract(execCtx, config, doc)
			content = extraction.Content
			return err
		})
	case "azure_foundry":
		err = h.rateLimits.send(execCtx, func(retryWait) error {
			extraction, err := h.ocr.foundryExecutor.Extract(execCtx, resolved.foundry, foundryocr.Document{Bytes: document, MIMEType: documentMIME})
			content = extraction.Content
			return err
		})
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

func (h *workflowHandler) runLLMNode(ctx context.Context, item workflowNodeProbe, started time.Time, resolved *llmNodeResolved, resolveErr error, input string, attachment llm.Document) workflowNodeProbe {
	if resolveErr != nil {
		item.Status = "failed"
		item.DurationMs = time.Since(started).Milliseconds()
		item.Error = workflowNodeLLMError(resolveErr)
		return item
	}
	cfg := resolved.cfg
	if resolved.promptVersion != nil {
		v := resolved.promptVersion.Version
		item.PromptVersion = &v
	}
	execCtx, execCancel := context.WithTimeout(ctx, llm.CompletionBudget)
	defer execCancel()
	cfg.Document = attachment
	var result llm.Result
	err := h.rateLimits.send(execCtx, func(retryWait) error {
		var err error
		result, err = h.llm.executor.Complete(execCtx, cfg, input)
		return err
	})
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

// readWorkflowDocument returns the uploaded Document, or the ID of a stored one.
func readWorkflowDocument(w http.ResponseWriter, r *http.Request) (probeDocument, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/form-data") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
		return probeDocument{}, errInvalidProbeRequest
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDocumentBytes+maxMultipartOverhead)
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
		return probeDocument{}, errInvalidProbeRequest
	}
	sent, err := readProbeParts(reader)
	if err != nil {
		rejectWorkflowDocument(w, err)
	}
	return sent, err
}

// readProbeParts reads the one part a Probe request carries.
func readProbeParts(reader *multipart.Reader) (probeDocument, error) {
	var sent probeDocument
	for parts := 0; ; parts++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return probeDocument{}, err
		}
		if parts > 0 {
			return probeDocument{}, errInvalidProbeRequest
		}
		if err := readProbePart(part, &sent); err != nil {
			return probeDocument{}, err
		}
	}
	if len(sent.data) == 0 && sent.storedID == "" {
		return probeDocument{}, errInvalidProbeRequest
	}
	return sent, nil
}

// readProbePart takes the "document" upload, or the "documentId" of a stored Document.
func readProbePart(part *multipart.Part, sent *probeDocument) error {
	var err error
	switch part.FormName() {
	case "document":
		// FileName drops only this platform's separators; a Windows client's path must go too.
		sent.name = part.FileName()
		sent.name = sent.name[strings.LastIndexByte(sent.name, '\\')+1:]
		sent.mimeType = strings.TrimSpace(part.Header.Get("Content-Type"))
		sent.data, err = readBoundedBytes(part, maxDocumentBytes)
	case "documentId":
		var id []byte
		id, err = readBoundedBytes(part, maxDocumentIDBytes)
		sent.storedID = string(id)
		// Postgres cannot compare a text column with these, so they would answer 503.
		if !utf8.Valid(id) || bytes.IndexByte(id, 0) >= 0 {
			return errInvalidProbeRequest
		}
	default:
		err = errInvalidProbeRequest
	}
	return err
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

func rejectWorkflowExecution(w http.ResponseWriter, err error) {
	status, message := http.StatusServiceUnavailable, "Could not run the Workflow Probe."
	var reason refusal
	if errors.As(err, &reason) {
		message = string(reason)
		switch reason {
		case refusedUpload, refusedStoredDocument, refusedNoDataset:
			status = http.StatusConflict
		case refusedMissing:
			// Not 404, which on this route means the Workflow is gone.
			status = http.StatusGone
		case refusedUnknownType:
			status = http.StatusBadRequest
		case refusedUnsuitedType:
			status = http.StatusUnsupportedMediaType
		}
	}
	writeJSON(w, status, map[string]string{"message": message})
}

func workflowNodeOCRError(err error) string {
	switch {
	case errors.Is(err, errDisabledModel):
		return "The model is not enabled on this Connector."
	case errors.Is(err, errWrongConnector):
		return "The Connector cannot run this node."
	case errors.Is(err, azureocr.ErrInvalidInput), errors.Is(err, foundryocr.ErrInvalidInput):
		return "Invalid OCR settings for this node."
	case errors.Is(err, errRateLimited):
		return "Rate limited."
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
	case errors.Is(err, errRateLimited):
		return "Rate limited."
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
