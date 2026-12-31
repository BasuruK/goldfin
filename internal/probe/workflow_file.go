package probe

import (
	"context"
	"errors"
	"slices"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/document"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// maxDocumentIDBytes is well over a Document ID, which is a UUID as text.
const maxDocumentIDBytes = 100

// probeDocument is the Document a Probe runs on. A request carries an upload, or storedID alone.
type probeDocument struct {
	storedID string
	name     string
	mimeType string // as declared; prepareDocument detects the one to run with
	data     []byte
}

// chooseDocument returns the upload, or reads the stored Document from the Dataset the graph starts from.
func (h *workflowHandler) chooseDocument(ctx context.Context, nodes []workflow.Node, doc probeDocument) (probeDocument, error) {
	source := slices.IndexFunc(nodes, func(n workflow.Node) bool { return n.Operation == workflow.Dataset })
	switch {
	case source < 0 && doc.storedID == "":
		return doc, nil
	case source < 0:
		return probeDocument{}, refusedStoredDocument
	case nodes[source].DatasetID == "":
		return probeDocument{}, refusedNoDataset
	case doc.storedID == "":
		return probeDocument{}, refusedUpload
	}
	queryCtx, cancel := context.WithTimeout(ctx, workflowResolveBudget)
	defer cancel()
	err := h.pool.QueryRow(queryCtx, `SELECT name, media_type FROM dataset_documents WHERE id = $1 AND dataset_id = $2`,
		doc.storedID, nodes[source].DatasetID).Scan(&doc.name, &doc.mimeType)
	if errors.Is(err, pgx.ErrNoRows) {
		return probeDocument{}, refusedMissing
	}
	if err != nil {
		return probeDocument{}, err
	}
	// The store has its own request timeout, and 30 MB can outlast the query's budget.
	doc.data, err = h.store.Get(ctx, doc.storedID)
	// A delete removes the bytes first, so a row can be left without them.
	if errors.Is(err, blobstore.ErrNotFound) {
		return probeDocument{}, refusedMissing
	}
	return doc, err
}

type workflowDocument struct {
	sourceID string
	data     []byte
	mimeType string
}

func prepareDocument(nodes []workflow.Node, data []byte, declaredMIME string) (workflowDocument, error) {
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
