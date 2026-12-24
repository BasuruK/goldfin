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

	"github.com/jackc/pgx/v5"
)

const (
	DatasetsPath        = "/api/v1/datasets"
	datasetMaxNameRunes = 80
)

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
	var out datasetDetail
	err := s.pool.QueryRow(r.Context(), `SELECT id, name, created_at FROM datasets WHERE id = $1`, r.PathValue("id")).
		Scan(&out.ID, &out.Name, &out.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Dataset not found."})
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
	name := strings.TrimSpace(body.Name)
	// Postgres text cannot hold NUL, so reject it here as a 400 rather than fail the insert as a 503.
	return name, name != "" && utf8.RuneCountInString(name) <= datasetMaxNameRunes && !strings.ContainsRune(name, 0)
}
