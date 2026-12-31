package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const runInProgressOnDaily = "A Run is in progress on Workflow Daily."

func seedSavedWorkflowForRun(t *testing.T, pool *pgxpool.Pool) (savedID string) {
	t.Helper()
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO workflows (id, name, nodes_json) VALUES ('g-run', 'Invoices', '[]')`); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO saved_workflows (id, name, graph_id) VALUES ('daily-saved', 'Daily', 'g-run')
		RETURNING id`).Scan(&savedID); err != nil {
		t.Fatal(err)
	}
	return savedID
}

func insertRunningRun(t *testing.T, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, workflowID string) (runID string) {
	t.Helper()
	const definitions = `{"formatVersion":1,"graph":{"nodes":[]}}`
	if err := db.QueryRow(t.Context(), `
		INSERT INTO runs (workflow_id, workflow_name, dataset_name, definitions, state)
		VALUES ($1, 'Daily', 'Invoices', $2::jsonb, 'running')
		RETURNING id`, workflowID, definitions).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	return runID
}

func addRunDocument(t *testing.T, pool *pgxpool.Pool, runID, documentID string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO run_documents (run_id, position, document_id, document_name, document_size, state)
		VALUES ($1, 0, $2, 'invoice.pdf', 12345, 'pending')`, runID, documentID); err != nil {
		t.Fatal(err)
	}
}

func TestAPIRefusesToDeleteADocumentAnActiveRunUsesAndNamesTheWorkflow(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	savedID := seedSavedWorkflowForRun(t, pool)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	runID := insertRunningRun(t, pool, savedID)
	addRunDocument(t, pool, runID, doc.ID)

	wantMessage(t, deleteDocument(t, handler, id, doc.ID), http.StatusConflict, runInProgressOnDaily)
	if _, err := store.Get(t.Context(), doc.ID); err != nil || listedDocuments(t, handler, id) != 1 {
		t.Fatalf("the Document was touched: %v", err)
	}
}

func TestAPIRefusesToDeleteADatasetAnActiveRunUsesAndNamesTheWorkflow(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	savedID := seedSavedWorkflowForRun(t, pool)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	runID := insertRunningRun(t, pool, savedID)
	addRunDocument(t, pool, runID, doc.ID)

	wantMessage(t, deleteDataset(t, handler, id), http.StatusConflict, runInProgressOnDaily)
	if _, err := store.Get(t.Context(), doc.ID); err != nil || countDocuments(t, pool) != 1 {
		t.Fatalf("the Dataset was touched: %v", err)
	}
}

func TestAPIRefusesToDeleteASavedWorkflowAnActiveRunUsesAndNamesTheWorkflow(t *testing.T) {
	handler, pool, _ := newUploadAPI(t)
	graph := saveGraph(t, handler, `{"name":"Base","nodes":[]}`)
	saved := request(t, handler, http.MethodPost, library, `{"name":" Daily ","graphId":"`+graph.ID+`"}`)
	var item savedWorkflow
	if saved.Code != http.StatusCreated || json.Unmarshal(saved.Body.Bytes(), &item) != nil {
		t.Fatalf("save Workflow: %d %s", saved.Code, saved.Body)
	}
	savedID := item.ID
	insertRunningRun(t, pool, savedID)

	wantMessage(t, request(t, handler, http.MethodDelete, library+"/"+savedID, ""), http.StatusConflict, runInProgressOnDaily)
	if res := request(t, handler, http.MethodGet, library+"/"+savedID, ""); res.Code != http.StatusOK {
		t.Fatalf("Workflow was deleted: %d %s", res.Code, res.Body)
	}
}

func TestAPIDeleteIsAllowedAgainOnceTheRunEnds(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	savedID := seedSavedWorkflowForRun(t, pool)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	runID := insertRunningRun(t, pool, savedID)
	addRunDocument(t, pool, runID, doc.ID)
	if _, err := pool.Exec(t.Context(), `UPDATE saved_workflows SET name = 'Nightly' WHERE id = $1`, savedID); err != nil {
		t.Fatal(err)
	}
	const onNightly = "A Run is in progress on Workflow Nightly."

	wantMessage(t, deleteDocument(t, handler, id, doc.ID), http.StatusConflict, onNightly)

	finished := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(t.Context(), `UPDATE runs SET state = 'completed', finished_at = $2 WHERE id = $1`, runID, finished); err != nil {
		t.Fatal(err)
	}
	if res := deleteDocument(t, handler, id, doc.ID); res.Code != http.StatusNoContent {
		t.Fatalf("document delete: %d %s", res.Code, res.Body)
	}
	doc2 := uploadDocument(t, handler, id, "b.txt", []byte("total 20"))
	runID = insertRunningRun(t, pool, savedID)
	addRunDocument(t, pool, runID, doc2.ID)
	wantMessage(t, deleteDataset(t, handler, id), http.StatusConflict, onNightly)
	if _, err := pool.Exec(t.Context(), `UPDATE runs SET state = 'cancelled', finished_at = $2 WHERE id = $1`, runID, finished); err != nil {
		t.Fatal(err)
	}
	if res := deleteDataset(t, handler, id); res.Code != http.StatusNoContent {
		t.Fatalf("dataset delete: %d %s", res.Code, res.Body)
	}

	graph := saveGraph(t, handler, `{"name":"Other","nodes":[]}`)
	var saved savedWorkflow
	res := request(t, handler, http.MethodPost, library, `{"name":"Monthly","graphId":"`+graph.ID+`"}`)
	if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &saved) != nil {
		t.Fatalf("save: %d %s", res.Code, res.Body)
	}
	runID = insertRunningRun(t, pool, saved.ID)
	wantMessage(t, request(t, handler, http.MethodDelete, library+"/"+saved.ID, ""), http.StatusConflict, "A Run is in progress on Workflow Monthly.")
	if _, err := pool.Exec(t.Context(), `UPDATE runs SET state = 'interrupted', finished_at = $2 WHERE id = $1`, runID, finished); err != nil {
		t.Fatal(err)
	}
	if res := request(t, handler, http.MethodDelete, library+"/"+saved.ID, ""); res.Code != http.StatusNoContent {
		t.Fatalf("workflow delete: %d %s", res.Code, res.Body)
	}
	if _, err := store.Get(t.Context(), doc2.ID); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("dataset delete left bytes: %v", err)
	}
}

func TestAPIADeleteThatArrivesWhileARunIsBeingStartedIsRefused(t *testing.T) {
	for _, target := range []string{"Document", "Dataset"} {
		t.Run(target, func(t *testing.T) {
			handler, pool, store := newUploadAPI(t)
			savedID := seedSavedWorkflowForRun(t, pool)
			id := createDataset(t, handler, "Invoices").ID
			doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			hold, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
			if _, err := hold.Exec(ctx, "LOCK TABLE datasets IN EXCLUSIVE MODE"); err != nil {
				t.Fatal(err)
			}
			path := id
			if target == "Document" {
				path += "/documents/" + doc.ID
			}
			deleted := startDelete(ctx, handler, path)
			waitForBlocked(ctx, t, pool, 1, deleted)

			runID := insertRunningRun(t, pool, savedID)
			addRunDocument(t, pool, runID, doc.ID)
			if err := hold.Rollback(ctx); err != nil {
				t.Fatal(err)
			}

			wantMessage(t, <-deleted, http.StatusConflict, runInProgressOnDaily)
			if _, err := store.Get(t.Context(), doc.ID); err != nil || listedDocuments(t, handler, id) != 1 {
				t.Fatalf("the %s was touched: %v", target, err)
			}
		})
	}
}

// The uncommitted Run holds its Workflow's row through the foreign key, so only a delete that locks the row
// before looking for a Run waits long enough to see it.
func TestAPIAWorkflowDeleteThatArrivesWhileARunIsBeingStartedIsRefused(t *testing.T) {
	handler, pool, _ := newUploadAPI(t)
	savedID := seedSavedWorkflowForRun(t, pool)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = start.Rollback(context.WithoutCancel(ctx)) }()
	insertRunningRun(t, start, savedID)
	deleted := make(chan *httptest.ResponseRecorder, 1)
	go func() { deleted <- request(t, handler, http.MethodDelete, library+"/"+savedID, "") }()
	waitForBlockedOn(ctx, t, pool, "saved_workflows", 1, deleted)
	if err := start.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	wantMessage(t, <-deleted, http.StatusConflict, runInProgressOnDaily)
}

func TestAPIAFailedActiveRunLookupDeletesNothing(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	savedID := seedSavedWorkflowForRun(t, pool)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	if _, err := pool.Exec(t.Context(), `ALTER TABLE runs RENAME COLUMN state TO unreadable`); err != nil {
		t.Fatal(err)
	}

	wantMessage(t, deleteDocument(t, handler, id, doc.ID), http.StatusServiceUnavailable, "Could not delete the Document.")
	wantMessage(t, deleteDataset(t, handler, id), http.StatusServiceUnavailable, "Could not delete the Dataset.")
	if res := request(t, handler, http.MethodDelete, library+"/"+savedID, ""); res.Code != http.StatusServiceUnavailable {
		t.Fatalf("Workflow delete: %d %s", res.Code, res.Body)
	}
	if _, err := store.Get(t.Context(), doc.ID); err != nil || listedDocuments(t, handler, id) != 1 {
		t.Fatalf("the Document was touched: %v", err)
	}
}

func TestAPIAddingADocumentDuringARunDoesNotJoinThatRun(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	savedID := seedSavedWorkflowForRun(t, pool)
	id := createDataset(t, handler, "Invoices").ID
	first := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	runID := insertRunningRun(t, pool, savedID)
	addRunDocument(t, pool, runID, first.ID)

	late := uploadDocument(t, handler, id, "b.txt", []byte("total 20"))
	if res := deleteDocument(t, handler, id, late.ID); res.Code != http.StatusNoContent {
		t.Fatalf("new Document delete: %d %s", res.Code, res.Body)
	}
	wantMessage(t, deleteDocument(t, handler, id, first.ID), http.StatusConflict, runInProgressOnDaily)
	var runDocs int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM run_documents WHERE run_id = $1`, runID).Scan(&runDocs); err != nil || runDocs != 1 {
		t.Fatalf("run_documents count: %d err=%v", runDocs, err)
	}
	if _, err := store.Get(t.Context(), first.ID); err != nil {
		t.Fatalf("first Document bytes: %v", err)
	}
}
