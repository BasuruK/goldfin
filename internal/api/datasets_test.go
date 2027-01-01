package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type dataset struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	CreatedAt     string `json:"createdAt"`
	DocumentCount int    `json:"documentCount"`
}

func createDataset(t *testing.T, handler http.Handler, name string) dataset {
	t.Helper()
	body, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		t.Fatal(err)
	}
	res := request(t, handler, http.MethodPost, "/api/v1/datasets", string(body))
	var out dataset
	if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &out) != nil {
		t.Fatalf("create Dataset: %d %s", res.Code, res.Body)
	}
	return out
}

func TestAPICreatesADataset(t *testing.T) {
	handler, _, _ := newAPI(t)
	got := createDataset(t, handler, " Invoices ")
	if got.ID == "" || got.Name != "Invoices" || got.CreatedAt == "" || got.DocumentCount != 0 {
		t.Fatalf("created Dataset: %+v", got)
	}
}

// badDatasetNames are the bodies that neither create nor rename a Dataset.
var badDatasetNames = map[string]string{
	"blank":         `{"name":"  "}`,
	"over_long":     `{"name":"` + strings.Repeat("é", 81) + `"}`,
	"missing":       `{}`,
	"nul":           `{"name":"A\u0000B"}`,
	"not_a_string":  `{"name":1}`,
	"unknown_field": `{"name":"A","color":"#111111"}`,
	"duplicate_key": `{"name":"A","name":"B"}`,
	"other_case":    `{"Name":"A"}`,
	"both_cases":    `{"name":"A","Name":"B"}`,
	"not_an_object": `[]`,
}

func TestAPIRefusesABlankOrOverLongDatasetName(t *testing.T) {
	handler, pool, _ := newAPI(t)
	for name, body := range badDatasetNames {
		t.Run(name, func(t *testing.T) {
			res := request(t, handler, http.MethodPost, "/api/v1/datasets", body)
			wantMessage(t, res, http.StatusBadRequest, "Enter a Dataset name of 1 to 80 characters.")
		})
	}
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM datasets").Scan(&n); err != nil || n != 0 {
		t.Fatalf("invalid inserts: %d err=%v", n, err)
	}
	// The limit counts characters, not bytes.
	createDataset(t, handler, strings.Repeat("é", 80))
}

// insertDocument writes an upload's row without its bytes, so a test can choose uploadedAt.
func insertDocument(t *testing.T, pool *pgxpool.Pool, datasetID, name, mediaType string, size int, uploadedAt string) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(t.Context(), `
		INSERT INTO dataset_documents (dataset_id, name, media_type, size, uploaded_at)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`, datasetID, name, mediaType, size, uploadedAt,
	).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAPIListsDatasetsWithDocumentCounts(t *testing.T) {
	handler, pool, _ := newAPI(t)
	empty := request(t, handler, http.MethodGet, "/api/v1/datasets", "")
	if empty.Code != http.StatusOK || strings.TrimSpace(empty.Body.String()) != `{"datasets":[]}` {
		t.Fatalf("empty list: %d %s", empty.Code, empty.Body)
	}
	invoices := createDataset(t, handler, "Invoices")
	receipts := createDataset(t, handler, "Receipts")
	insertDocument(t, pool, invoices.ID, "a.pdf", "application/pdf", 10, "2026-12-01T00:00:00Z")
	insertDocument(t, pool, invoices.ID, "a.pdf", "application/pdf", 10, "2026-12-02T00:00:00Z")

	res := request(t, handler, http.MethodGet, "/api/v1/datasets", "")
	var list struct {
		Datasets []dataset `json:"datasets"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &list); err != nil || res.Code != http.StatusOK {
		t.Fatalf("list: %d %s", res.Code, res.Body)
	}
	invoices.DocumentCount = 2
	if want := []dataset{invoices, receipts}; !slices.Equal(list.Datasets, want) {
		t.Fatalf("list: %+v, want %+v", list.Datasets, want)
	}
}

func TestAPIOpensADatasetWithItsDocuments(t *testing.T) {
	handler, pool, _ := newAPI(t)
	invoices := createDataset(t, handler, "Invoices")
	receipts := createDataset(t, handler, "Receipts")
	later := insertDocument(t, pool, invoices.ID, "scan.png", "image/png", 20, "2026-12-02T00:00:00Z")
	earlier := insertDocument(t, pool, invoices.ID, "a.pdf", "application/pdf", 10, "2026-12-01T00:00:00Z")
	insertDocument(t, pool, receipts.ID, "other.txt", "text/plain", 30, "2026-12-03T00:00:00Z")

	type document struct {
		ID         string    `json:"id"`
		Name       string    `json:"name"`
		MediaType  string    `json:"mediaType"`
		Size       int64     `json:"size"`
		UploadedAt time.Time `json:"uploadedAt"`
	}
	open := func(id string) (string, []document) {
		t.Helper()
		res := request(t, handler, http.MethodGet, "/api/v1/datasets/"+id, "")
		var got struct {
			Name      string     `json:"name"`
			Documents []document `json:"documents"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != http.StatusOK || got.Documents == nil {
			t.Fatalf("open: %d %s", res.Code, res.Body)
		}
		for i := range got.Documents {
			got.Documents[i].UploadedAt = got.Documents[i].UploadedAt.UTC()
		}
		return got.Name, got.Documents
	}
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }

	name, documents := open(invoices.ID)
	want := []document{
		{earlier, "a.pdf", "application/pdf", 10, day(1)},
		{later, "scan.png", "image/png", 20, day(2)},
	}
	if name != "Invoices" || !slices.Equal(documents, want) {
		t.Fatalf("opened %q: %+v, want %+v", name, documents, want)
	}
	if _, documents := open(createDataset(t, handler, "Empty").ID); len(documents) != 0 {
		t.Fatalf("empty Dataset: %+v", documents)
	}
}

func TestAPIReportsAnUnknownDataset(t *testing.T) {
	handler, _, _ := newAPI(t)
	// The last two decode to bytes Postgres text cannot hold.
	for _, id := range []string{"missing", "%00", "%FF"} {
		for method, body := range map[string]string{
			http.MethodGet: "", http.MethodPatch: `{"name":"Bills"}`, http.MethodDelete: "",
		} {
			res := request(t, handler, method, "/api/v1/datasets/"+id, body)
			wantMessage(t, res, http.StatusNotFound, "Dataset not found.")
		}
	}
}

func TestAPIRenamesADatasetByTheSameRulesAsCreatingOne(t *testing.T) {
	handler, pool, _ := newAPI(t)
	invoices := createDataset(t, handler, "Invoices")
	insertDocument(t, pool, invoices.ID, "a.pdf", "application/pdf", 10, "2026-12-01T00:00:00Z")
	path := "/api/v1/datasets/" + invoices.ID
	res := request(t, handler, http.MethodPatch, path, `{"name":" Bills "}`)
	want := invoices
	want.Name, want.DocumentCount = "Bills", 1
	var got dataset
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != http.StatusOK || got != want {
		t.Fatalf("rename: %d %s, want %+v", res.Code, res.Body, want)
	}
	for name, body := range badDatasetNames {
		t.Run(name, func(t *testing.T) {
			res := request(t, handler, http.MethodPatch, path, body)
			wantMessage(t, res, http.StatusBadRequest, "Enter a Dataset name of 1 to 80 characters.")
		})
	}
	var stored string
	if err := pool.QueryRow(t.Context(), "SELECT name FROM datasets").Scan(&stored); err != nil || stored != "Bills" {
		t.Fatalf("stored name %q err=%v", stored, err)
	}
	if _, err := pool.Exec(t.Context(), "ALTER TABLE datasets ADD CHECK (name = '') NOT VALID"); err != nil {
		t.Fatal(err)
	}
	wantMessage(t, request(t, handler, http.MethodPatch, path, `{"name":"Refused"}`), http.StatusServiceUnavailable, "Could not save the Dataset.")
}

func deleteDataset(t *testing.T, h http.Handler, id string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, h, http.MethodDelete, "/api/v1/datasets/"+id, "")
}

func TestAPIDeletesADatasetWithItsDocumentsBytesAndKeepsTheOthers(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	invoices := createDataset(t, handler, "Invoices").ID
	receipts := createDataset(t, handler, "Receipts").ID
	gone := []uploaded{
		uploadDocument(t, handler, invoices, "a.txt", []byte("total 10")),
		uploadDocument(t, handler, invoices, "b.txt", []byte("total 20")),
	}
	kept := uploadDocument(t, handler, receipts, "c.txt", []byte("total 30"))

	res := deleteDataset(t, handler, invoices)
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 {
		t.Fatalf("got %d %s", res.Code, res.Body)
	}
	for _, doc := range gone {
		if _, err := store.Get(t.Context(), doc.ID); !errors.Is(err, blobstore.ErrNotFound) {
			t.Fatalf("bytes left behind: %v", err)
		}
	}
	wantMessage(t, request(t, handler, http.MethodGet, "/api/v1/datasets/"+invoices, ""), http.StatusNotFound, "Dataset not found.")
	if _, err := store.Get(t.Context(), kept.ID); err != nil || countDocuments(t, pool) != 1 || listedDocuments(t, handler, receipts) != 1 {
		t.Fatalf("another Dataset was touched: %v, %d Documents", err, countDocuments(t, pool))
	}
	// An empty Dataset goes too, and a repeat finds nothing.
	empty := createDataset(t, handler, "Empty").ID
	if res := deleteDataset(t, handler, empty); res.Code != http.StatusNoContent {
		t.Fatalf("empty: %d %s", res.Code, res.Body)
	}
	wantMessage(t, deleteDataset(t, handler, empty), http.StatusNotFound, "Dataset not found.")
}

func TestAPIKeepsADatasetWhoseDocumentCannotBeDeletedAndFinishesTheJobWhenRepeated(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	var docs []uploaded
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		docs = append(docs, uploadDocument(t, handler, id, name, []byte("total 10")))
	}
	// The second erase fails with the caller already gone: the first Document must still be unlisted.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	erases := 0
	store.beforeDelete = func(context.Context, string) error {
		if erases++; erases == 2 {
			cancel()
			return blobstore.ErrUnavailable
		}
		return nil
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/v1/datasets/"+id, nil))
	wantMessage(t, res, http.StatusServiceUnavailable, "Could not delete the Dataset.")
	rows, err := pool.Query(t.Context(), `SELECT id FROM dataset_documents`)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(listed) != 2 {
		t.Fatalf("want the erased Document unlisted and the other two kept: %d %v", len(listed), err)
	}
	for _, doc := range docs {
		if _, err := store.Get(t.Context(), doc.ID); (err == nil) != slices.Contains(listed, doc.ID) {
			t.Fatalf("Document %s is listed without bytes, or has bytes and is not listed: %v", doc.Name, err)
		}
	}
	store.beforeDelete = nil
	if res := deleteDataset(t, handler, id); res.Code != http.StatusNoContent || countDocuments(t, pool) != 0 {
		t.Fatalf("repeat: %d %s", res.Code, res.Body)
	}
	for _, doc := range docs {
		if _, err := store.Get(t.Context(), doc.ID); !errors.Is(err, blobstore.ErrNotFound) {
			t.Fatalf("bytes left behind: %v", err)
		}
	}
}

func TestAPIRefusesToDeleteADatasetThatNodeGraphsUseAndNamesThem(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	weekly := saveGraph(t, handler, datasetGraph("Weekly", id))
	daily := saveGraph(t, handler, datasetGraph("Daily", id))
	saveGraph(t, handler, datasetGraph("Other", createDataset(t, handler, "Receipts").ID))

	const inUse = "Remove this Dataset from these Node Graphs before deleting it: "
	wantMessage(t, deleteDataset(t, handler, id), http.StatusConflict, inUse+"Daily, Weekly")
	if _, err := store.Get(t.Context(), doc.ID); err != nil || countDocuments(t, pool) != 1 {
		t.Fatalf("a refused delete erased something: %v, %d Documents", err, countDocuments(t, pool))
	}

	// Once no Node Graph names it, the Dataset goes.
	if res := request(t, handler, http.MethodPut, "/api/v1/workflows/"+daily.ID, datasetGraph("Daily", "")); res.Code != http.StatusOK {
		t.Fatalf("update: %d %s", res.Code, res.Body)
	}
	wantMessage(t, deleteDataset(t, handler, id), http.StatusConflict, inUse+"Weekly")
	if res := request(t, handler, http.MethodDelete, "/api/v1/workflows/"+weekly.ID, ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete Node Graph: %d %s", res.Code, res.Body)
	}
	if res := deleteDataset(t, handler, id); res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
}

func TestAPIADeleteThatArrivesWhileANodeGraphIsBeingSavedIsRefused(t *testing.T) {
	handler, pool, _ := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Holding back inserts keeps the save between its Dataset check and its write while the delete arrives.
	hold, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, "LOCK TABLE workflows IN EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	saved := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		saved <- request(t, handler, http.MethodPost, "/api/v1/workflows", datasetGraph("Daily", id))
	}()
	waitForBlocked(ctx, t, pool, 1, saved)
	deleted := startDelete(ctx, handler, id)
	waitForBlocked(ctx, t, pool, 2, deleted)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if res := <-saved; res.Code != http.StatusCreated {
		t.Fatalf("save: %d %s", res.Code, res.Body)
	}
	wantMessage(t, <-deleted, http.StatusConflict, "Remove this Dataset from these Node Graphs before deleting it: Daily")
}

func TestAPIANodeGraphSaveThatArrivesWhileItsDatasetIsBeingDeletedIsRefused(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	paused, release := pauseFirstDelete(t, store)
	deleted := startDelete(ctx, handler, id)
	<-paused

	saved := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		saved <- request(t, handler, http.MethodPost, "/api/v1/workflows", datasetGraph("Daily", id))
	}()
	waitForBlocked(ctx, t, pool, 1, saved)
	release()

	if res := <-deleted; res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
	wantMessage(t, <-saved, http.StatusBadRequest, "Invalid Workflow.")
}

// pauseFirstDelete holds the first byte delete until release is called; paused is closed once it is held.
func pauseFirstDelete(t *testing.T, store *spyStore) (paused <-chan struct{}, release func()) {
	t.Helper()
	held, resume := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	store.beforeDelete = func(ctx context.Context, _ string) error {
		if !first.CompareAndSwap(false, true) {
			return nil
		}
		close(held)
		select {
		case <-resume:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	release = sync.OnceFunc(func() { close(resume) })
	t.Cleanup(release)
	return held, release
}

// waitForBlocked returns once n requests wait on a lock behind another transaction on the Datasets table.
// It fails if a request answers first, because that one did not wait.
func waitForBlocked(ctx context.Context, t *testing.T, pool *pgxpool.Pool, n int, answered <-chan *httptest.ResponseRecorder) {
	t.Helper()
	waitForBlockedOn(ctx, t, pool, "datasets", n, answered)
}

func waitForBlockedOn(ctx context.Context, t *testing.T, pool *pgxpool.Pool, table string, n int, answered <-chan *httptest.ResponseRecorder) {
	t.Helper()
	for blocked := 0; blocked < n; time.Sleep(10 * time.Millisecond) {
		select {
		case res := <-answered:
			t.Fatalf("answered without waiting: %d %s", res.Code, res.Body)
		default:
		}
		// The regclass is this test's own schema, so other tests' locks are not counted.
		if err := pool.QueryRow(ctx, `
			SELECT count(DISTINCT pid) FROM pg_locks
			WHERE relation = $1::text::regclass AND cardinality(pg_blocking_pids(pid)) > 0`, table).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
	}
}

// startDelete deletes under /api/v1/datasets/ without blocking the test; the answer arrives on the channel.
func startDelete(ctx context.Context, h http.Handler, path string) <-chan *httptest.ResponseRecorder {
	answer := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodDelete, "/api/v1/datasets/"+path, nil))
		answer <- rec
	}()
	return answer
}

func TestAPIAnUploadThatArrivesWhileItsDatasetIsBeingDeletedLeavesNoBytes(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	paused, release := pauseFirstDelete(t, store)
	deleted := startDelete(ctx, handler, id)
	<-paused

	contentType, body := uploadBody(t, []byte("total 20"), named("late.txt"))
	uploadAnswer := make(chan *httptest.ResponseRecorder, 1)
	go func() { uploadAnswer <- upload(ctx, handler, id, contentType, body) }()
	waitForBlocked(ctx, t, pool, 1, uploadAnswer)
	release()

	if res := <-deleted; res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
	wantMessage(t, <-uploadAnswer, http.StatusNotFound, "Dataset not found.")
	for _, key := range store.keys {
		if _, err := store.Get(ctx, key); !errors.Is(err, blobstore.ErrNotFound) {
			t.Fatalf("bytes left behind: %v", err)
		}
	}
	if len(store.keys) != 2 || countDocuments(t, pool) != 0 {
		t.Fatalf("%d writes, %d Documents", len(store.keys), countDocuments(t, pool))
	}
}

func TestAPIADeleteThatArrivesWhileAnUploadIsBeingSavedRemovesThatUploadsBytes(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	// Holding back inserts keeps the upload inside its transaction while the delete arrives.
	hold, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := hold.Exec(ctx, "LOCK TABLE dataset_documents IN EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	contentType, body := uploadBody(t, []byte("total 10"), named("a.txt"))
	uploadAnswer := make(chan *httptest.ResponseRecorder, 1)
	go func() { uploadAnswer <- upload(ctx, handler, id, contentType, body) }()
	waitForBlocked(ctx, t, pool, 1, uploadAnswer)
	deleted := startDelete(ctx, handler, id)
	waitForBlocked(ctx, t, pool, 2, deleted)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	if res := <-uploadAnswer; res.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", res.Code, res.Body)
	}
	if res := <-deleted; res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
	if _, err := store.Get(ctx, store.keys[0]); !errors.Is(err, blobstore.ErrNotFound) || countDocuments(t, pool) != 0 {
		t.Fatalf("left behind: %v, %d Documents", err, countDocuments(t, pool))
	}
}

func TestAPIMakesADocumentDeleteAndASecondDatasetDeleteWaitDuringADatasetDelete(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	doc := uploadDocument(t, handler, id, "b.txt", []byte("total 20"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	paused, release := pauseFirstDelete(t, store)
	first := startDelete(ctx, handler, id)
	<-paused

	docDeleted := make(chan *httptest.ResponseRecorder, 1)
	go func() { docDeleted <- deleteDocument(t, handler, id, doc.ID) }()
	second := startDelete(ctx, handler, id)
	waitForBlocked(ctx, t, pool, 2, second)
	release()

	if res := <-first; res.Code != http.StatusNoContent {
		t.Fatalf("first delete: %d %s", res.Code, res.Body)
	}
	wantMessage(t, <-docDeleted, http.StatusNotFound, "Document not found.")
	wantMessage(t, <-second, http.StatusNotFound, "Dataset not found.")
	if countDocuments(t, pool) != 0 {
		t.Fatalf("%d Documents", countDocuments(t, pool))
	}
}

func TestAPIGivesADatasetDeleteItsOwnDeadline(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	var budget time.Duration
	// The delete runs for longer than the server's timeouts.
	store.beforeDelete = func(ctx context.Context, _ string) error {
		if deadline, ok := ctx.Deadline(); ok {
			budget = time.Until(deadline)
		}
		time.Sleep(time.Second)
		return ctx.Err()
	}
	server := httptest.NewUnstartedServer(handler)
	server.Config.ReadTimeout, server.Config.WriteTimeout = 500*time.Millisecond, 500*time.Millisecond
	server.Start()
	defer server.Close()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodDelete, server.URL+"/api/v1/datasets/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("no answer: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	// 200 Documents need longer than the five seconds other routes get.
	if res.StatusCode != http.StatusNoContent || budget < time.Minute || budget > 2*time.Minute {
		t.Fatalf("got %d with %s to delete", res.StatusCode, budget)
	}
}

// deadlineRecorder keeps the write deadline a handler sets on its connection.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	write time.Time
}

func (r *deadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	r.write = deadline
	return nil
}

func TestAPILeavesADatasetDeleteTimeToAnswerAfterItsBudgetEnds(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	var budgetEnds time.Time
	store.beforeDelete = func(ctx context.Context, _ string) error {
		budgetEnds, _ = ctx.Deadline()
		return nil
	}
	rec := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/api/v1/datasets/"+id, nil))
	// The connection stays open 30 seconds past the budget.
	if margin := rec.write.Sub(budgetEnds); rec.Code != http.StatusNoContent || margin < 30*time.Second || margin > 31*time.Second {
		t.Fatalf("got %d with %s to answer", rec.Code, margin)
	}
}
