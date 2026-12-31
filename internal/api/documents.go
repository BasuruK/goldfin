package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BasuruK/goldfin/internal/document"
	"github.com/jackc/pgx/v5"
)

const (
	// MaxDocumentBytes is the largest Document accepted: 30 MB (ADR 0017).
	MaxDocumentBytes = 30_000_000
	// maxDatasetDocuments is the most Documents a Dataset holds (ADR 0017).
	maxDatasetDocuments = 200
	// maxUploadOverhead is the room for multipart framing around the bytes.
	maxUploadOverhead = 1 << 20
	// uploadBudget covers 30 MB arriving at 1 Mbit/s, which takes four minutes, and then being saved.
	uploadBudget = 5 * time.Minute
)

var (
	errNotOneDocument   = errors.New("the upload is not one Document")
	errDocumentTooLarge = errors.New("the Document is too large")
	errDatasetFull      = errors.New("the Dataset is full")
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
	outlastServerTimeouts(w, uploadBudget)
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
	case errors.Is(err, errDatasetFull):
		writeJSON(w, http.StatusConflict, map[string]string{"message": "The Dataset already holds 200 Documents."})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not save the Document."})
	default:
		writeJSON(w, http.StatusCreated, out)
	}
}

// saveDocument writes the bytes under the Document id, then the row. If either write fails it deletes the bytes.
func (s *server) saveDocument(ctx context.Context, datasetID string, doc *datasetDocument, data []byte) error {
	err := s.store.Put(ctx, doc.ID, data)
	if err == nil {
		err = s.insertDocument(ctx, datasetID, doc)
	}
	if err != nil {
		// The request may be why the write failed, so the delete does not inherit its cancellation.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		// ponytail: a commit that Postgres applied but could not confirm loses a listed Document's bytes here;
		// look for the row first when that is seen. A failed delete, a crash between the two writes, or a timed-out
		// put that the store finishes after this delete leaves bytes with no row; add a sweep when such bytes are seen.
		_ = s.store.Delete(cleanup, doc.ID)
	}
	return err
}

// insertDocument holds the Dataset's row lock, so uploads count and insert one at a time. A Dataset delete
// must take the same lock before it lists the Documents whose bytes it removes.
func (s *server) insertDocument(ctx context.Context, datasetID string, doc *datasetDocument) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var found string
		if err := tx.QueryRow(ctx, `SELECT id FROM datasets WHERE id = $1 FOR UPDATE`, datasetID).Scan(&found); err != nil {
			return err
		}
		var held int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM dataset_documents WHERE dataset_id = $1`, datasetID).Scan(&held); err != nil {
			return err
		}
		if held >= maxDatasetDocuments {
			return errDatasetFull
		}
		return tx.QueryRow(ctx, `
			INSERT INTO dataset_documents (id, dataset_id, name, media_type, size)
			VALUES ($1, $2, $3, $4, $5) RETURNING uploaded_at`,
			doc.ID, datasetID, doc.Name, doc.MediaType, doc.Size).Scan(&doc.UploadedAt)
	})
}

func (s *server) deleteDocument(w http.ResponseWriter, r *http.Request) {
	datasetID, documentID := r.PathValue("id"), r.PathValue("documentID")
	err := pgx.ErrNoRows
	if postgresText(datasetID) && postgresText(documentID) {
		err = s.removeDocument(r.Context(), datasetID, documentID)
	}
	var run *activeRunError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Document not found."})
	case errors.As(err, &run):
		writeJSON(w, http.StatusConflict, map[string]string{"message": activeRunMessage(run.WorkflowName)})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not delete the Document."})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// removeDocument holds the Dataset's row lock, refuses a Document an active Run uses, then deletes the bytes,
// then the row, so a failure leaves the Document listed, and a repeat finishes the job because deleting a
// missing key succeeds. A Document the Dataset does not hold is pgx.ErrNoRows.
func (s *server) removeDocument(ctx context.Context, datasetID, documentID string) error {
	var id string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM datasets WHERE id = $1 FOR UPDATE`, datasetID).Scan(&id); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM dataset_documents WHERE id = $1 AND dataset_id = $2`,
			documentID, datasetID).Scan(&id); err != nil {
			return err
		}
		name, err := activeRunUsingDocument(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := refuseActiveRun(name); err != nil {
			return err
		}
		if err := s.store.Delete(ctx, id); err != nil {
			return err
		}
		// ponytail: nothing sweeps a row whose delete failed here; it stays listed until the delete is repeated.
		_, err = tx.Exec(ctx, `DELETE FROM dataset_documents WHERE id = $1`, id)
		return err
	})
	return err
}
