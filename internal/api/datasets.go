package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/workflow"
	"github.com/jackc/pgx/v5"
)

const DatasetsPath = "/api/v1/datasets"

// deleteDatasetBudget allows each byte delete of a full Dataset 600 ms.
// ponytail: a delete that runs out keeps the Dataset and starts over when repeated; delete the bytes in
// parallel, or in the background, when a store is that slow. Each upload or Node Graph save waiting on the
// Dataset row lock also holds a pool connection, so a slow store during a delete can exhaust the pool; when other
// routes answer 503 during a Dataset delete, make those requests fail at once instead of waiting.
const deleteDatasetBudget = maxDatasetDocuments * 600 * time.Millisecond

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
	mux.HandleFunc("PATCH "+DatasetsPath+"/{id}", s.renameDataset)
}

func (s *server) getDataset(w http.ResponseWriter, r *http.Request) {
	failure := map[string]string{"message": "Could not load the Dataset."}
	notFound := map[string]string{"message": "Dataset not found."}
	id := r.PathValue("id")
	// Postgres text cannot hold NUL or invalid UTF-8, so no Dataset has such an id.
	if !postgresText(id) {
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

func (s *server) renameDataset(w http.ResponseWriter, r *http.Request) {
	name, ok := decodeDatasetName(w, r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "Enter a Dataset name of 1 to 80 characters."})
		return
	}
	var out datasetSummary
	id := r.PathValue("id")
	err := pgx.ErrNoRows
	if postgresText(id) {
		err = s.pool.QueryRow(r.Context(), `
			UPDATE datasets SET name = $2, updated_at = now() WHERE id = $1
			RETURNING id, name, created_at, (SELECT count(*) FROM dataset_documents WHERE dataset_id = $1)`, id, name,
		).Scan(&out.ID, &out.Name, &out.CreatedAt, &out.DocumentCount)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Dataset not found."})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not save the Dataset."})
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

func (s *server) deleteDataset(w http.ResponseWriter, r *http.Request) {
	outlastServerTimeouts(w, deleteDatasetBudget)
	id := r.PathValue("id")
	var graphs []string
	err := pgx.ErrNoRows
	if postgresText(id) {
		graphs, err = s.removeDataset(r.Context(), id)
	}
	var run *activeRunError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Dataset not found."})
	case errors.As(err, &run):
		writeJSON(w, http.StatusConflict, map[string]string{"message": activeRunMessage(run.WorkflowName)})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"message": "Could not delete the Dataset."})
	case len(graphs) > 0:
		writeJSON(w, http.StatusConflict, map[string]string{"message": "Remove this Dataset from these Node Graphs before deleting it: " + strings.Join(graphs, ", ")})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// removeDataset deletes every Document's bytes, then the rows. A Dataset that Node Graphs use is left whole,
// and their names are returned. After a failed erase the Dataset stays with the Documents not yet erased, and
// repeating the delete finishes the job. It holds the Dataset's row lock that insertDocument takes, so an upload
// either lands before the Documents are listed, or finds no Dataset and deletes its own bytes.
func (s *server) removeDataset(ctx context.Context, id string) (graphs []string, err error) {
	// The rows of erased Documents must go even when the delete ran out of time or its caller left.
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), deleteDatasetBudget+10*time.Second)
	defer cancel()
	var eraseErr error
	err = pgx.BeginFunc(keep, s.pool, func(tx pgx.Tx) error {
		var found string
		if err := tx.QueryRow(ctx, `SELECT id FROM datasets WHERE id = $1 FOR UPDATE`, id).Scan(&found); err != nil {
			return err
		}
		name, err := activeRunUsingDataset(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := refuseActiveRun(name); err != nil {
			return err
		}
		graphs, err = referencingWorkflows(ctx, tx, "datasetId", id)
		if err != nil || len(graphs) > 0 {
			return err
		}
		var erased []string
		erased, eraseErr = s.eraseDocuments(ctx, tx, id)
		// Committed even after a failed erase, so no erased Document stays listed.
		if _, err := tx.Exec(keep, `DELETE FROM dataset_documents WHERE id = ANY($1)`, erased); err != nil {
			return err
		}
		if eraseErr == nil {
			_, err = tx.Exec(keep, `DELETE FROM datasets WHERE id = $1`, id)
		}
		return err
	})
	return graphs, errors.Join(err, eraseErr)
}

// eraseDocuments deletes the bytes of the Dataset's Documents until one fails, and returns those it erased;
// the rows stay.
func (s *server) eraseDocuments(ctx context.Context, tx pgx.Tx, datasetID string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM dataset_documents WHERE dataset_id = $1`, datasetID)
	if err != nil {
		return nil, err
	}
	documentIDs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	for i, documentID := range documentIDs {
		// ponytail: a delete the store applied but reported as failed leaves that one Document listed without
		// bytes until the delete is repeated, as in removeDocument.
		if err := s.store.Delete(ctx, documentID); err != nil {
			return documentIDs[:i], err
		}
	}
	return documentIDs, nil
}

func decodeDatasetName(w http.ResponseWriter, r *http.Request) (string, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	// A map keeps keys exact; a struct would also take "Name" for "name".
	var body map[string]string
	if err != nil || rejectDuplicateJSONKeys(raw) != nil || json.Unmarshal(raw, &body) != nil || len(body) != 1 {
		return "", false
	}
	name, err := workflow.NormalizeName(body["name"])
	return name, err == nil
}
