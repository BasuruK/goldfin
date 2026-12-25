package api_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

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

// insertDocument writes the row an upload would; there is no upload route yet.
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
		for method, body := range map[string]string{http.MethodGet: "", http.MethodPatch: `{"name":"Bills"}`} {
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
