package probe

import (
	"context"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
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

// executeDocument runs one Document against a graph using Connectors resolved earlier.
// afterNode, when set, gets every result so far as each node ends, and its error stops execution.
func (h *workflowHandler) executeDocument(ctx context.Context, graph workflow.Graph, resolved map[string]nodeResolution, data []byte, declaredMIME string, afterNode func([]workflowNodeProbe) error) ([]workflowNodeProbe, error) {
	order, err := workflow.ExecutionOrder(graph)
	if err != nil {
		return nil, err
	}
	doc, err := prepareDocument(graph.Nodes, data, declaredMIME)
	if err != nil {
		return nil, err
	}
	return h.runWorkflowNodes(ctx, graph.Nodes, order, doc, resolved, afterNode)
}

func (h *workflowHandler) runWorkflowNodes(ctx context.Context, nodes []workflow.Node, order []string, doc workflowDocument, resolved map[string]nodeResolution, afterNode func([]workflowNodeProbe) error) ([]workflowNodeProbe, error) {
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
		item := h.runWorkflowNode(ctx, nodeID, byID[nodeID], names, outputs, stopped, doc, resolved[nodeID])
		results = append(results, item)
		if afterNode != nil {
			if err := afterNode(results); err != nil {
				return nil, err
			}
		}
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

func (h *workflowHandler) runWorkflowNode(ctx context.Context, nodeID string, node workflow.Node, names, outputs, stopped map[string]string, doc workflowDocument, resolution nodeResolution) workflowNodeProbe {
	modelID := strings.TrimSpace(node.ModelID)
	started := time.Now()
	kind := resolution.kind
	item := workflowNodeProbe{NodeID: nodeID, NodeName: names[nodeID], ModelID: modelID, Kind: kind}
	switch kind {
	case workflow.File, workflow.Dataset:
		item.Status = "completed"
	case workflow.Convert, workflow.Display:
		source := strings.TrimSpace(node.InputNodeIDs[0])
		item = runOperation(node, item, outputs[source], stopped[source])
		item.DurationMs = time.Since(started).Milliseconds()
	case workflow.KindOCR:
		item = h.runOCRNode(ctx, doc.data, doc.mimeType, item, started, resolution.ocr, resolution.err)
	case workflow.KindLLM:
		input, attachment := doc.llmInput(node, outputs, names)
		item = h.runLLMNode(ctx, item, started, resolution.llm, resolution.err, input, attachment)
	default:
		item = failedWorkflowNode(nodeID, names[nodeID], modelID, started)
	}
	return item
}

func failedWorkflowNode(nodeID, nodeName, modelID string, started time.Time) workflowNodeProbe {
	return workflowNodeProbe{
		NodeID: nodeID, NodeName: nodeName, ModelID: modelID, Status: "failed",
		DurationMs: time.Since(started).Milliseconds(), Error: "The Connector cannot run this node.",
	}
}
