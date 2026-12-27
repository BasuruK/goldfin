package probe

import (
	"net/http"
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

func prepareDocument(w http.ResponseWriter, nodes []workflow.Node, data []byte, header string) (workflowDocument, bool) {
	// ponytail: a Dataset node's graph is refused until a Probe can read a stored Document (#343).
	if slices.ContainsFunc(nodes, func(n workflow.Node) bool { return n.Operation == workflow.Dataset }) {
		writeJSON(w, http.StatusConflict, map[string]string{"message": "Probing a Workflow that starts from a Dataset node is not available yet."})
		return workflowDocument{}, false
	}
	doc := workflowDocument{sourceID: workflow.SourceNodeID(nodes), data: data}
	if doc.sourceID == "" {
		doc.mimeType = document.DetectOCRType(header, data)
		if doc.mimeType == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
			return doc, false
		}
		return doc, true
	}
	doc.mimeType = document.DetectType(header, data)
	if !doc.supportedBy(nodes) {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"message": "Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs."})
		return doc, false
	}
	return doc, true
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
