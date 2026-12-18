package probe

import (
	"archive/zip"
	"bytes"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/workflow"
)

type workflowDocument struct {
	sourceID string
	data     []byte
	mimeType string
}

func prepareDocument(w http.ResponseWriter, nodes []workflow.Node, data []byte, header string) (workflowDocument, bool) {
	doc := workflowDocument{sourceID: workflow.FileNodeID(nodes), data: data, mimeType: normalizeDocumentMIME(header, data)}
	if doc.sourceID == "" {
		if doc.mimeType == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid Workflow Probe request."})
			return doc, false
		}
		return doc, true
	}
	if doc.mimeType == "" && isUTF8Text(header, data) {
		doc.mimeType = "text/plain"
	}
	if !doc.supportedBy(nodes) {
		writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"message": "Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs."})
		return doc, false
	}
	return doc, true
}

func isUTF8Text(header string, data []byte) bool {
	declared, _, _ := mime.ParseMediaType(header)
	sniffed := http.DetectContentType(data)
	if azureocr.SupportedMIME(declared) || !strings.HasPrefix(sniffed, "text/") || !utf8.Valid(data) {
		return false
	}
	return bytes.IndexFunc(data, func(r rune) bool {
		return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' && r != '\f'
	}) < 0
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
	if doc.mimeType == "" || (doc.mimeType == azureocr.DOCXMIME && !isDOCX(doc.data)) {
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

// Check the directory only, without expanding untrusted ZIP contents.
func isDOCX(data []byte) bool {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	return slices.ContainsFunc(reader.File, func(f *zip.File) bool { return f.Name == "word/document.xml" }) &&
		slices.ContainsFunc(reader.File, func(f *zip.File) bool { return f.Name == "[Content_Types].xml" })
}
