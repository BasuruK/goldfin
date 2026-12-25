// Package probe runs synchronous Probes. It is the only production path that decrypts stored Credentials (ADR 0013).
package probe

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/api"
	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/document"
	"github.com/BasuruK/goldfin/internal/foundryocr"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	ocrPath              = "/api/v1/probes/ocr"
	OCRPattern           = "POST " + ocrPath
	maxDocumentBytes     = api.MaxDocumentBytes
	maxMultipartOverhead = 1 << 20
)

type ocrHandler struct {
	pool            *pgxpool.Pool
	box             *secretbox.Box
	azureExecutor   *azureocr.Executor
	foundryExecutor *foundryocr.Executor
}

type ocrResolved struct {
	provider string
	azure    azureocr.Config
	foundry  foundryocr.Config
}

// NewOCRHandler decrypts the saved Connector Credential and calls the Connector's OCR provider synchronously.
func NewOCRHandler(pool *pgxpool.Pool, box *secretbox.Box, transport http.RoundTripper) http.Handler {
	h := ocrHandler{
		pool:            pool,
		box:             box,
		azureExecutor:   azureocr.New(transport),
		foundryExecutor: foundryocr.New(transport),
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		routeBudget := azureocr.ProcessingBudget + 30*time.Second
		deadline := time.Now().Add(routeBudget)
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(deadline)
		_ = rc.SetWriteDeadline(deadline)
		h.serveOCR(w, r)
	})
}

func (h *ocrHandler) serveOCR(w http.ResponseWriter, r *http.Request) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/form-data") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDocumentBytes+maxMultipartOverhead)
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
		return
	}
	var connectorID, modelID string
	var upload []byte
	var documentMIME string
	connectorIDSeen := false
	modelIDSeen := false
	documentSeen := false
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			rejectRequest(w, err)
			return
		}
		name := part.FormName()
		switch name {
		case "connectorId":
			if connectorIDSeen {
				writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
				return
			}
			connectorIDSeen = true
			var data []byte
			data, err = readBoundedBytes(part, 256)
			connectorID = string(data)
		case "modelId":
			if modelIDSeen {
				writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
				return
			}
			modelIDSeen = true
			var data []byte
			data, err = readBoundedBytes(part, 256)
			modelID = string(data)
		case "document":
			if documentSeen {
				writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
				return
			}
			documentSeen = true
			documentMIME = strings.TrimSpace(part.Header.Get("Content-Type"))
			upload, err = readBoundedBytes(part, maxDocumentBytes)
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
			return
		}
		if err != nil {
			rejectRequest(w, err)
			return
		}
	}
	connectorID = strings.TrimSpace(connectorID)
	if (modelIDSeen && strings.TrimSpace(modelID) == "") || connectorID == "" || len(upload) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
		return
	}
	documentMIME = document.DetectOCRType(documentMIME, upload)
	if documentMIME == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), azureocr.ProcessingBudget)
	defer cancel()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(azureocr.ProcessingBudget))
	resolved, err := h.resolve(ctx, connectorID, modelID)
	if err != nil {
		if errors.Is(err, errWrongConnector) || errors.Is(err, errDisabledModel) || isInvalidConnectorID(err) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not run OCR."})
		return
	}
	doc := azureocr.Document{Bytes: upload, MIMEType: documentMIME}
	var extraction azureocr.Extraction
	switch resolved.provider {
	case "azure_document_intelligence":
		extraction, err = h.azureExecutor.Extract(ctx, resolved.azure, doc)
	case "azure_foundry":
		var foundryResult foundryocr.Extraction
		foundryResult, err = h.foundryExecutor.Extract(ctx, resolved.foundry, foundryocr.Document{Bytes: upload, MIMEType: documentMIME})
		extraction = azureocr.Extraction{Content: foundryResult.Content, Pages: foundryResult.Pages}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
		return
	}
	if err != nil {
		if errors.Is(err, azureocr.ErrInvalidInput) || errors.Is(err, foundryocr.ErrInvalidInput) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
			return
		}
		status, message := ocrFailure(err)
		writeJSON(w, status, map[string]string{"message": message})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": extraction.Content, "pages": extraction.Pages})
}

func (h *ocrHandler) resolve(ctx context.Context, connectorID, modelID string) (ocrResolved, error) {
	modelID = strings.TrimSpace(modelID)
	var connector workflow.ConnectorInfo
	var baseURL, apiVersion string
	var ciphertext []byte
	err := h.pool.QueryRow(ctx, `
		SELECT provider_type, base_url, COALESCE(api_version, ''), COALESCE(llm_api_mode, ''), credential_ciphertext
		FROM connectors WHERE id = $1`, connectorID,
	).Scan(&connector.ProviderType, &baseURL, &apiVersion, &connector.LLMApiMode, &ciphertext)
	if err != nil {
		return ocrResolved{}, err
	}
	if connector.Kind() != workflow.KindOCR || len(ciphertext) == 0 {
		return ocrResolved{}, errWrongConnector
	}
	switch connector.ProviderType {
	case "azure_document_intelligence":
		if modelID != "" || apiVersion == "" {
			return ocrResolved{}, errWrongConnector
		}
	case "azure_foundry":
		if modelID == "" {
			return ocrResolved{}, errWrongConnector
		}
		var enabled bool
		err = h.pool.QueryRow(ctx, `
			SELECT enabled FROM connector_models
			WHERE connector_id = $1 AND model_id = $2`, connectorID, modelID,
		).Scan(&enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return ocrResolved{}, errDisabledModel
		}
		if err != nil {
			return ocrResolved{}, err
		}
		if !enabled {
			return ocrResolved{}, errDisabledModel
		}
	}
	plain, err := h.box.Decrypt(ciphertext)
	if err != nil {
		return ocrResolved{}, err
	}
	credential := string(plain)
	if connector.ProviderType == "azure_document_intelligence" {
		return ocrResolved{
			provider: connector.ProviderType,
			azure:    azureocr.Config{BaseURL: baseURL, APIVersion: apiVersion, Credential: credential},
		}, nil
	}
	return ocrResolved{
		provider: connector.ProviderType,
		foundry:  foundryocr.Config{BaseURL: baseURL, Model: modelID, Credential: credential},
	}, nil
}

var errTooLarge = errors.New("field too large")

func rejectRequest(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.Is(err, errTooLarge) || errors.As(err, &maxBytesErr) {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"message": "Request is too large."})
		return
	}
	writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Invalid OCR request."})
}

func readBoundedBytes(part *multipart.Part, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(part, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

func ocrFailure(err error) (int, string) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "OCR timed out."
	case errors.Is(err, context.Canceled):
		return http.StatusBadRequest, "OCR was canceled."
	default:
		return http.StatusBadGateway, "Could not extract the Document."
	}
}
