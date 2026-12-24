package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

const DatasetsPath = "/api/v1/datasets"

type datasetResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
}

type datasetSummary struct {
	datasetResponse
	DocumentCount int `json:"documentCount"`
}

type datasetDocument struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	MediaType  string    `json:"mediaType"`
	Size       int64     `json:"size"`
	UploadedAt time.Time `json:"uploadedAt"`
}

type datasetDetail struct {
	datasetResponse
	Documents []datasetDocument `json:"documents"`
}

func (s *server) registerDatasetRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+DatasetsPath, s.listDatasets)
	mux.HandleFunc("POST "+DatasetsPath, s.createDataset)
	mux.HandleFunc("GET "+DatasetsPath+"/{id}", s.getDataset)
}

func (s *server) getDataset(w http.ResponseWriter, r *http.Request) {
	failure := map[string]string{"message": "Could not load the Dataset."}
	notFound := map[string]string{"message": "Dataset not found."}
	id := r.PathValue("id")
	// Postgres text cannot hold NUL or invalid UTF-8, so no Dataset has such an id.
	if !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		writeJSON(w, http.StatusNotFound, notFound)
		return
	}
	var out datasetDetail
	err := s.pool.QueryRow(r.Context(), `SELECT id, name, created_at FROM datasets WHERE id = $1`, id).
		Scan(&out.ID, &out.Name, &out.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, notFound)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, failure)
		return
	}
	rows, err := s.pool.Query(r.Context(), `
		SELECT id, name, media_type, size, uploaded_at
		FROM dataset_documents
		WHERE dataset_id = $1
		ORDER BY uploaded_at, id`, out.ID)
	if err == nil {
		out.Documents, err = pgx.CollectRows(rows, pgx.RowToStructByPos[datasetDocument])
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) listDatasets(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `
		SELECT d.id, d.name, d.created_at, count(doc.id)
		FROM datasets d
		LEFT JOIN dataset_documents doc ON doc.dataset_id = d.id
		GROUP BY d.id
		ORDER BY d.created_at, d.id`)
	var out []datasetSummary
	if err == nil {
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[datasetSummary])
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not load Datasets."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": out})
}

func (s *server) createDataset(w http.ResponseWriter, r *http.Request) {
	name, ok := decodeDatasetName(w, r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Enter a Dataset name of 1 to 80 characters."})
		return
	}
	var out datasetSummary
	err := s.pool.QueryRow(r.Context(), `
		INSERT INTO datasets (name) VALUES ($1)
		RETURNING id, name, created_at`, name,
	).Scan(&out.ID, &out.Name, &out.CreatedAt)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not save the Dataset."})
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func decodeDatasetName(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || rejectDuplicateJSONKeys(raw) != nil {
		return "", false
	}
	var body struct {
		Name string `json:"name"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		return "", false
	}
	name, err := workflow.NormalizeName(body.Name)
	return name, err == nil
}
