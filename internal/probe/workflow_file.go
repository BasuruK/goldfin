package probe

import (
	"slices"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/document"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/workflow"
)

type workflowDocument struct {
	sourceID string
	data     []byte
	mimeType string
}

func prepareDocument(nodes []workflow.Node, data []byte, declaredMIME string) (workflowDocument, error) {
	// ponytail: a Dataset node's graph is refused until a Probe can read a stored Document (#343).
	if slices.ContainsFunc(nodes, func(n workflow.Node) bool { return n.Operation == workflow.Dataset }) {
		return workflowDocument{}, refusedDatasetSource
	}
	doc := workflowDocument{sourceID: workflow.SourceNodeID(nodes), data: data}
	if doc.sourceID == "" {
		doc.mimeType = document.DetectOCRType(declaredMIME, data)
		if doc.mimeType == "" {
			return workflowDocument{}, refusedUnknownType
		}
		return doc, nil
	}
	doc.mimeType = document.DetectType(declaredMIME, data)
	if !doc.supportedBy(nodes) {
		return workflowDocument{}, refusedUnsuitedType
	}
	return doc, nil
}

func (doc workflowDocument) llmInput(node workflow.Node, outputs, names map[string]string) (string, llm.Document) {
	var attachment llm.Document
	if i := slices.Index(node.InputNodeIDs, doc.sourceID); i >= 0 && doc.mimeType != "text/plain" {
		attachment = llm.Document{Bytes: doc.data, MIMEType: doc.mimeType}
		node.InputNodeIDs = slices.Delete(slices.Clone(node.InputNodeIDs), i, i+1)
	}
	return joinNodeInputs(node, outputs, names), attachment
}

// A saved LLM requires a Prompt, and OCR forbids one. Check all consumers before any paid call.
func (doc workflowDocument) supportedBy(nodes []workflow.Node) bool {
	if doc.mimeType == "" {
		return false
	}
	for _, node := range nodes {
		if !slices.Contains(node.InputNodeIDs, doc.sourceID) {
			continue
		}
		if node.PromptID == "" && doc.mimeType == "text/plain" {
			return false
		}
		if node.PromptID != "" && doc.mimeType == azureocr.DOCXMIME {
			return false
		}
	}
	return true
}
