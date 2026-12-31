package probe

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// refusal is why a graph cannot run on a Document. No Connector has been called when it is returned.
type refusal string

func (r refusal) Error() string { return string(r) }

const (
	refusedUpload         refusal = "This Workflow starts from a Dataset node. Choose a Document from its Dataset."
	refusedStoredDocument refusal = "Upload a Document. This Workflow does not start from a Dataset node."
	refusedNoDataset      refusal = "Choose a Dataset on the Dataset node, then save."
	refusedMissing        refusal = "This Document is not in the Workflow's Dataset. It may have been deleted."
	refusedUnknownType    refusal = "Invalid Workflow Probe request."
	refusedUnsuitedType   refusal = "Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs."
)

// execute runs a graph over one Document's bytes; declaredMIME is the sender's media type.
// The error is a refusal, or says that execution itself could not proceed. A failed node is a result.
func (h *workflowHandler) execute(ctx context.Context, graph workflow.Graph, data []byte, declaredMIME string) ([]workflowNodeProbe, error) {
	order, err := workflow.ExecutionOrder(graph)
	if err != nil {
		return nil, err
	}
	doc, err := prepareDocument(graph.Nodes, data, declaredMIME)
	if err != nil {
		return nil, err
	}
	return h.runWorkflowNodes(ctx, graph.Nodes, order, doc)
}

func (h *workflowHandler) runWorkflowNodes(ctx context.Context, nodes []workflow.Node, order []string, doc workflowDocument) ([]workflowNodeProbe, error) {
	byID := make(map[string]workflow.Node, len(nodes))
	names := make(map[string]string, len(nodes))
	for _, node := range nodes {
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
		if item.Kind != workflow.File && item.Kind != workflow.Dataset {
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
	case workflow.File, workflow.Dataset:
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
