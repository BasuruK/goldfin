package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/BasuruK/goldfin/internal/document"
	"github.com/jackc/pgx/v5"
)

const (
	// MaxDocumentBytes is the largest Document accepted: 30 MB (ADR 0017).
	MaxDocumentBytes = 30_000_000
	// maxUploadOverhead is the room for multipart framing around the bytes.
	maxUploadOverhead = 1 << 20
)

var (
	errNotOneDocument   = errors.New("the upload is not one Document")
	errDocumentTooLarge = errors.New("the Document is too large")
)

type refusal struct {
	status  int
	message string
}

// readDocumentPart returns the one "document" part, reading at most one byte over the limit.
func readDocumentPart(r *http.Request) (name, declared string, data []byte, err error) {
	reader, err := r.MultipartReader()
	if err != nil {
		return
	}
	part, err := reader.NextPart()
	if err != nil {
		return
	}
	if part.FormName() != "document" {
		err = errNotOneDocument
		return
	}
	data, err = io.ReadAll(io.LimitReader(part, MaxDocumentBytes+1))
	if err != nil {
		return
	}
	if len(data) > MaxDocumentBytes {
		err = errDocumentTooLarge
		return
	}
	// FileName drops only this platform's separators; a Windows client's path must go too.
	name, declared = part.FileName(), part.Header.Get("Content-Type")
	name = name[strings.LastIndexByte(name, '\\')+1:]
	if _, next := reader.NextPart(); !errors.Is(next, io.EOF) {
		err = errors.Join(errNotOneDocument, next)
	}
	return
}

// readDocument returns the uploaded Document and its bytes, or why it is refused.
func readDocument(w http.ResponseWriter, r *http.Request) (datasetDocument, []byte, *refusal) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxDocumentBytes+maxUploadOverhead)
	name, declared, data, err := readDocumentPart(r)
	out := datasetDocument{Name: name, Size: int64(len(data))}
	var overCap *http.MaxBytesError
	if errors.Is(err, errDocumentTooLarge) || errors.As(err, &overCap) {
		return out, nil, &refusal{http.StatusRequestEntityTooLarge, "The Document is over 30 MB."}
	}
	if err != nil {
		return out, nil, &refusal{http.StatusBadRequest, `Send one Document in the "document" multipart field.`}
	}
	if len(data) == 0 {
		return out, nil, &refusal{http.StatusBadRequest, "The Document is empty."}
	}
	if strings.TrimSpace(name) == "" || !postgresText(name) {
		return out, nil, &refusal{http.StatusBadRequest, "The Document name must not be blank, and must be valid UTF-8 without NUL."}
	}
	if out.MediaType = document.DetectType(declared, data); out.MediaType == "" {
		return out, nil, &refusal{http.StatusBadRequest, "Unsupported Document type. Upload a PDF, JPEG, PNG, DOCX or plain-text Document."}
	}
	return out, data, nil
}

// postgresText reports whether a Postgres text column can hold s.
func postgresText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func (s *server) uploadDocument(w http.ResponseWriter, r *http.Request) {
	out, data, refused := readDocument(w, r)
	if refused != nil {
		writeJSON(w, refused.status, map[string]string{"message": refused.message})
		return
	}
	datasetID := r.PathValue("id")
	// Postgres mints the id only for a Dataset that exists, so an unknown one writes no bytes.
	err := pgx.ErrNoRows
	if postgresText(datasetID) {
		err = s.pool.QueryRow(r.Context(), `SELECT gen_random_uuid()::text FROM datasets WHERE id = $1`, datasetID).Scan(&out.ID)
	}
	if err == nil {
		err = s.saveDocument(r.Context(), datasetID, &out, data)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Dataset not found."})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not save the Document."})
	default:
		writeJSON(w, http.StatusCreated, out)
	}
}

// saveDocument writes the bytes under the Document id, then the row.
func (s *server) saveDocument(ctx context.Context, datasetID string, doc *datasetDocument, data []byte) error {
	if err := s.store.Put(ctx, doc.ID, data); err != nil {
		return err
	}
	return s.pool.QueryRow(ctx, `
		INSERT INTO dataset_documents (id, dataset_id, name, media_type, size)
		VALUES ($1, $2, $3, $4, $5) RETURNING uploaded_at`,
		doc.ID, datasetID, doc.Name, doc.MediaType, doc.Size).Scan(&doc.UploadedAt)
}
