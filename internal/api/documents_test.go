package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

// spyStore is the Fake with a record of the keys written, and a hook that runs once the bytes are in.
type spyStore struct {
	blobstore.Fake
	mu       sync.Mutex
	keys     []string
	budget   time.Duration // what was left of the context at the last write
	afterPut func() error
	// beforeDelete, when set, runs first; its error is what Delete answers, and the bytes stay.
	beforeDelete func(ctx context.Context, key string) error
}

func (s *spyStore) Delete(ctx context.Context, key string) error {
	if s.beforeDelete != nil {
		if err := s.beforeDelete(ctx, key); err != nil {
			return err
		}
	}
	return s.Fake.Delete(ctx, key)
}

func (s *spyStore) Put(ctx context.Context, key string, data []byte) error {
	err := s.Fake.Put(ctx, key, data)
	s.mu.Lock()
	s.keys = append(s.keys, key)
	if deadline, ok := ctx.Deadline(); ok {
		s.budget = time.Until(deadline)
	}
	s.mu.Unlock()
	if err == nil && s.afterPut != nil {
		return s.afterPut()
	}
	return err
}

func newUploadAPI(t *testing.T) (http.Handler, *pgxpool.Pool, *spyStore) {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	store := &spyStore{}
	return handler.New(pool, box, store, nil), pool, store
}

func named(name string) string { return multipart.FileContentDisposition("document", name) }

// uploadBody builds a multipart body with one part, carrying data, per Content-Disposition.
func uploadBody(t *testing.T, data []byte, dispositions ...string) (string, []byte) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, disposition := range dispositions {
		part, err := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {disposition}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return form.FormDataContentType(), body.Bytes()
}

func upload(ctx context.Context, h http.Handler, datasetID, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/datasets/"+datasetID+"/documents", bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type uploaded struct {
	ID, Name, MediaType, UploadedAt string
	Size                            int
}

func uploadDocument(t *testing.T, h http.Handler, datasetID, name string, data []byte) uploaded {
	t.Helper()
	contentType, body := uploadBody(t, data, named(name))
	res := upload(t.Context(), h, datasetID, contentType, body)
	var out uploaded
	if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &out) != nil {
		t.Fatalf("upload %s: %d %s", name, res.Code, res.Body)
	}
	return out
}

func docx(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, name := range []string{"[Content_Types].xml", "word/document.xml"} {
		if _, err := archive.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestAPIUploadsEachSupportedTypeWithItsOwnIDAndTheNameAsUploaded(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	seen := map[string]bool{}
	for _, c := range []struct {
		name, mediaType string
		data            []byte
	}{
		{"a.pdf", "application/pdf", []byte("%PDF-1.7")},
		{" Scan 1.JPG ", "image/jpeg", []byte{0xFF, 0xD8, 0xFF}},
		{`é "q".png`, "image/png", []byte("\x89PNG\r\n\x1a\n")},
		{"letter.docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", docx(t)},
		{"notes.txt", "text/plain", []byte("total 10")},
		{"notes.txt", "text/plain", []byte("another with the same name")},
	} {
		got := uploadDocument(t, handler, id, c.name, c.data)
		if got.ID == "" || seen[got.ID] || got.Name != c.name || got.MediaType != c.mediaType ||
			got.Size != len(c.data) || got.UploadedAt == "" {
			t.Fatalf("%s: %+v", c.name, got)
		}
		seen[got.ID] = true
		if windows := uploadDocument(t, handler, id, `C:\scans\`+c.name, c.data); windows.Name != c.name {
			t.Fatalf("a Windows path was kept: %q", windows.Name)
		} else {
			seen[windows.ID] = true
		}
		// The Document id is the blob key, which is how a delete will find the bytes.
		if stored, err := store.Get(t.Context(), got.ID); err != nil || !bytes.Equal(stored, c.data) {
			t.Fatalf("%s: stored %q %v", c.name, stored, err)
		}
	}
	res := request(t, handler, http.MethodGet, "/api/v1/datasets/"+id, "")
	var opened struct{ Documents []uploaded }
	if err := json.Unmarshal(res.Body.Bytes(), &opened); err != nil || len(opened.Documents) != len(seen) {
		t.Fatalf("opened: %s", res.Body)
	}
}

func countDocuments(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM dataset_documents").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// largest is a text Document of exactly 30 MB.
var largest = bytes.Repeat([]byte("a"), 30_000_000)

func TestAPIRefusesAnUploadWithAReasonAndKeepsNothing(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	const (
		notOne      = `Send one Document in the "document" multipart field.`
		tooLarge    = "The Document is over 30 MB."
		badName     = "The Document name must not be blank, and must be valid UTF-8 without NUL."
		unsupported = "Unsupported Document type. Upload a PDF, JPEG, PNG, DOCX or plain-text Document."
	)
	text := []byte("total 10")
	form := func(data []byte, dispositions ...string) func() (string, []byte) {
		return func() (string, []byte) { return uploadBody(t, data, dispositions...) }
	}
	for name, c := range map[string]struct {
		body    func() (string, []byte)
		status  int
		message string
	}{
		"empty":              {form(nil, named("a.txt")), http.StatusBadRequest, "The Document is empty."},
		"a zip":              {form([]byte("PK\x03\x04"), named("a.zip")), http.StatusBadRequest, unsupported},
		"one byte over":      {form(append(largest, 'a'), named("a.txt")), http.StatusRequestEntityTooLarge, tooLarge},
		"body over the cap":  {form(largest, named(string(largest[:2<<20]))), http.StatusRequestEntityTooLarge, tooLarge},
		"not multipart":      {func() (string, []byte) { return "application/pdf", []byte("%PDF-1.7") }, http.StatusBadRequest, notOne},
		"no parts":           {form(nil), http.StatusBadRequest, notOne},
		"another field":      {form(text, `form-data; name="file"; filename="a.txt"`), http.StatusBadRequest, notOne},
		"two Documents":      {form(text, named("a.txt"), named("b.txt")), http.StatusBadRequest, notOne},
		"no name":            {form(text, `form-data; name="document"`), http.StatusBadRequest, badName},
		"blank name":         {form(text, named(" \t")), http.StatusBadRequest, badName},
		"NUL in the name":    {form(text, `form-data; name="document"; filename*=utf-8''a%00b`), http.StatusBadRequest, badName},
		"name that is bytes": {form(text, "form-data; name=\"document\"; filename=\"a\xff\""), http.StatusBadRequest, badName},
		"not what it says it is": {func() (string, []byte) {
			return "multipart/form-data; boundary=b", []byte("--b\r\nContent-Disposition: " + named("a.pdf") +
				"\r\nContent-Type: application/pdf\r\n\r\ntotal 10\r\n--b--\r\n")
		}, http.StatusBadRequest, unsupported},
		"cut off": {func() (string, []byte) {
			contentType, body := uploadBody(t, text, named("a.txt"))
			return contentType, body[:len(body)/2+20]
		}, http.StatusBadRequest, notOne},
	} {
		t.Run(name, func(t *testing.T) {
			contentType, body := c.body()
			res := upload(t.Context(), handler, id, contentType, body)
			var got map[string]string
			if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != c.status || got["message"] != c.message {
				t.Fatalf("got %d %s", res.Code, res.Body)
			}
		})
	}
	if len(store.keys) != 0 || countDocuments(t, pool) != 0 {
		t.Fatalf("kept %d blobs, %d Documents", len(store.keys), countDocuments(t, pool))
	}
}

func TestAPIAcceptsADocumentOfExactlyThirtyMegabytes(t *testing.T) {
	handler, _, _ := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	if got := uploadDocument(t, handler, id, "a.txt", largest); got.Size != 30_000_000 {
		t.Fatalf("size: %d", got.Size)
	}
}

func TestAPIUploadToAnUnknownDatasetIsNotFoundAndWritesNoBytes(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	contentType, body := uploadBody(t, []byte("total 10"), named("a.txt"))
	for _, id := range []string{"missing", "%00", "%FF"} {
		res := upload(t.Context(), handler, id, contentType, body)
		var got map[string]string
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != http.StatusNotFound ||
			got["message"] != "Dataset not found." || len(store.keys) != 0 {
			t.Fatalf("%s: got %d %s, %d blobs written", id, res.Code, res.Body, len(store.keys))
		}
	}
}

func TestAPIFailedUploadLeavesNoDocumentNoBytesAndNoContentsInLogsOrErrors(t *testing.T) {
	var logs bytes.Buffer
	previous, writer, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(previous)
		log.SetOutput(writer)
		log.SetFlags(flags)
	})
	const secret = "PAYSLIP-4417"
	exec := func(t *testing.T, pool *pgxpool.Pool, sql string) {
		t.Helper()
		if _, err := pool.Exec(context.WithoutCancel(t.Context()), sql); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		// sabotage runs once the bytes are stored.
		sabotage func(t *testing.T, pool *pgxpool.Pool, cancel context.CancelFunc) error
		status   int
	}{
		"the store fails after writing": {func(*testing.T, *pgxpool.Pool, context.CancelFunc) error {
			return blobstore.ErrUnavailable
		}, http.StatusServiceUnavailable},
		"the row is refused": {func(t *testing.T, pool *pgxpool.Pool, _ context.CancelFunc) error {
			exec(t, pool, "ALTER TABLE dataset_documents ADD CHECK (size < 0) NOT VALID")
			return nil
		}, http.StatusServiceUnavailable},
		"the request is cancelled": {func(_ *testing.T, _ *pgxpool.Pool, cancel context.CancelFunc) error {
			cancel()
			return nil
		}, http.StatusServiceUnavailable},
		"the Dataset is deleted": {func(t *testing.T, pool *pgxpool.Pool, _ context.CancelFunc) error {
			exec(t, pool, "DELETE FROM datasets")
			return nil
		}, http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			handler, pool, store := newUploadAPI(t)
			id := createDataset(t, handler, "Invoices").ID
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			store.afterPut = func() error { return c.sabotage(t, pool, cancel) }
			contentType, body := uploadBody(t, []byte(secret), named("a.txt"))
			res := upload(ctx, handler, id, contentType, body)
			if res.Code != c.status || strings.Contains(res.Body.String(), secret) {
				t.Fatalf("got %d %s", res.Code, res.Body)
			}
			if len(store.keys) != 1 || countDocuments(t, pool) != 0 {
				t.Fatalf("%d writes, %d Documents", len(store.keys), countDocuments(t, pool))
			}
			if _, err := store.Get(t.Context(), store.keys[0]); !errors.Is(err, blobstore.ErrNotFound) {
				t.Fatalf("bytes left behind: %v", err)
			}
		})
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatal("the Document contents reached the logs")
	}
}

func TestAPIRefusesThe201stDocumentWhenTwoUploadsArriveTogether(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := pool.Exec(ctx, `
		INSERT INTO dataset_documents (dataset_id, name, media_type, size)
		SELECT $1, 'a.txt', 'text/plain', 1 FROM generate_series(1, 199)`, id); err != nil {
		t.Fatal(err)
	}
	// Holding back inserts puts both uploads inside their transaction before either can add a row.
	hold, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(context.WithoutCancel(ctx)) }()
	var holder int
	if err := hold.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&holder); err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, "LOCK TABLE dataset_documents IN EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	contentType, body := uploadBody(t, []byte("total 10"), named("b.txt"))
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- upload(ctx, handler, id, contentType, body) }()
	}
	for blocked := 0; blocked < 2; time.Sleep(10 * time.Millisecond) {
		// Both wait on a lock: behind the test, or one behind the other.
		if err := pool.QueryRow(ctx, `
			WITH RECURSIVE blocked(pid) AS (
				SELECT pid FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
				UNION
				SELECT a.pid FROM pg_stat_activity a JOIN blocked b ON b.pid = ANY(pg_blocking_pids(a.pid))
			)
			SELECT count(*) FROM blocked`, holder).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
	}
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	first, second := <-results, <-results
	if first.Code > second.Code {
		first, second = second, first
	}
	if first.Code != http.StatusCreated || second.Code != http.StatusConflict ||
		!strings.Contains(second.Body.String(), `"The Dataset already holds 200 Documents."`) {
		t.Fatalf("got %d %s and %d %s", first.Code, first.Body, second.Code, second.Body)
	}
	kept := 0
	for _, key := range store.keys {
		if _, err := store.Get(ctx, key); err == nil {
			kept++
		}
	}
	if n := countDocuments(t, pool); n != 200 || kept != 1 {
		t.Fatalf("%d Documents, %d blobs", n, kept)
	}
	// The limit is per Dataset.
	uploadDocument(t, handler, createDataset(t, handler, "Receipts").ID, "c.txt", []byte("total 10"))
}

func TestAPIGivesAnUploadItsOwnDeadlineAndLeavesOtherRoutesAsTheyWere(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	server := httptest.NewUnstartedServer(handler)
	server.Config.ReadTimeout, server.Config.WriteTimeout = 500*time.Millisecond, 500*time.Millisecond
	server.Start()
	defer server.Close()
	// slowly sends the body in two halves, further apart than the server's timeouts.
	slowly := func(path, contentType string, body []byte) int {
		t.Helper()
		reader, writer := io.Pipe()
		go func() {
			_, _ = writer.Write(body[:len(body)/2])
			time.Sleep(time.Second)
			_, _ = writer.Write(body[len(body)/2:])
			_ = writer.Close()
		}()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", contentType)
		res, err := server.Client().Do(req)
		if err != nil {
			return 0
		}
		defer func() { _ = res.Body.Close() }()
		return res.StatusCode
	}
	contentType, body := uploadBody(t, []byte("total 10"), named("a.txt"))
	if status := slowly("/api/v1/datasets/"+id+"/documents", contentType, body); status != http.StatusCreated {
		t.Fatalf("slow upload: %d", status)
	}
	// The database and store work has longer than the five seconds other routes get.
	if store.budget < time.Minute {
		t.Fatalf("the write had %s left", store.budget)
	}
	if status := slowly("/api/v1/datasets", "application/json", []byte(`{"name":"Slow"}`)); status == http.StatusCreated {
		t.Fatal("another route outlived the server's timeouts")
	}
}

func deleteDocument(t *testing.T, h http.Handler, datasetID, documentID string) *httptest.ResponseRecorder {
	t.Helper()
	return request(t, h, http.MethodDelete, "/api/v1/datasets/"+datasetID+"/documents/"+documentID, "")
}

func TestAPIDeletesADocumentAndItsBytesAndKeepsTheOthers(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	gone := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	kept := uploadDocument(t, handler, id, "b.txt", []byte("total 20"))
	res := deleteDocument(t, handler, id, gone.ID)
	if res.Code != http.StatusNoContent || res.Body.Len() != 0 {
		t.Fatalf("got %d %s", res.Code, res.Body)
	}
	if n := countDocuments(t, pool); n != 1 {
		t.Fatalf("%d Documents", n)
	}
	if _, err := store.Get(t.Context(), gone.ID); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("bytes left behind: %v", err)
	}
	if _, err := store.Get(t.Context(), kept.ID); err != nil {
		t.Fatalf("another Document's bytes: %v", err)
	}
}

// listedDocuments counts the Documents the Dataset still shows.
func listedDocuments(t *testing.T, h http.Handler, datasetID string) int {
	t.Helper()
	res := request(t, h, http.MethodGet, "/api/v1/datasets/"+datasetID, "")
	var opened struct{ Documents []uploaded }
	if err := json.Unmarshal(res.Body.Bytes(), &opened); err != nil || res.Code != http.StatusOK {
		t.Fatalf("open: %d %s", res.Code, res.Body)
	}
	return len(opened.Documents)
}

func wantMessage(t *testing.T, res *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	var got map[string]string
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != status || got["message"] != message {
		t.Fatalf("got %d %s, want %d %q", res.Code, res.Body, status, message)
	}
}

func TestAPIKeepsADocumentListedAndReportsAnErrorWhenTheStoreIsUnreachable(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	store.beforeDelete = func(context.Context, string) error { return blobstore.ErrUnavailable }
	wantMessage(t, deleteDocument(t, handler, id, doc.ID), http.StatusServiceUnavailable, "Could not delete the Document.")
	if n := listedDocuments(t, handler, id); n != 1 {
		t.Fatalf("%d Documents listed", n)
	}
}

func TestAPIReportsADocumentOfAnotherDatasetAsNotFoundAndDeletesNothing(t *testing.T) {
	handler, _, store := newUploadAPI(t)
	invoices := createDataset(t, handler, "Invoices").ID
	receipts := createDataset(t, handler, "Receipts").ID
	doc := uploadDocument(t, handler, invoices, "a.txt", []byte("total 10"))
	wantMessage(t, deleteDocument(t, handler, receipts, doc.ID), http.StatusNotFound, "Document not found.")
	if _, err := store.Get(t.Context(), doc.ID); err != nil || listedDocuments(t, handler, invoices) != 1 {
		t.Fatalf("the Document was touched: %v", err)
	}
}

func TestAPIReportsAnUnknownDocumentAsNotFound(t *testing.T) {
	handler, _, _ := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	// The last two of each decode to bytes Postgres text cannot hold.
	for _, c := range [][2]string{
		{id, "missing"}, {id, "%00"}, {id, "%FF"},
		{"missing", doc.ID}, {"%00", doc.ID}, {"%FF", doc.ID},
	} {
		wantMessage(t, deleteDocument(t, handler, c[0], c[1]), http.StatusNotFound, "Document not found.")
	}
}

func TestAPICompletesAHalfFinishedDeleteWhenItIsRepeated(t *testing.T) {
	handler, pool, store := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	// A reference to the row makes Postgres refuse its delete, after the bytes are gone.
	if _, err := pool.Exec(t.Context(), "CREATE TABLE hold (id text REFERENCES dataset_documents)"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO hold VALUES ($1)", doc.ID); err != nil {
		t.Fatal(err)
	}
	wantMessage(t, deleteDocument(t, handler, id, doc.ID), http.StatusServiceUnavailable, "Could not delete the Document.")
	if _, err := store.Get(t.Context(), doc.ID); !errors.Is(err, blobstore.ErrNotFound) || listedDocuments(t, handler, id) != 1 {
		t.Fatalf("want the bytes gone and the Document listed: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "DROP TABLE hold"); err != nil {
		t.Fatal(err)
	}
	if res := deleteDocument(t, handler, id, doc.ID); res.Code != http.StatusNoContent || listedDocuments(t, handler, id) != 0 {
		t.Fatalf("repeat: %d %s", res.Code, res.Body)
	}
}

func TestAPIDeletingADocumentFreesAPlaceInAFullDataset(t *testing.T) {
	handler, pool, _ := newUploadAPI(t)
	id := createDataset(t, handler, "Invoices").ID
	doc := uploadDocument(t, handler, id, "a.txt", []byte("total 10"))
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO dataset_documents (dataset_id, name, media_type, size)
		SELECT $1, 'a.txt', 'text/plain', 1 FROM generate_series(1, 199)`, id); err != nil {
		t.Fatal(err)
	}
	contentType, body := uploadBody(t, []byte("total 10"), named("b.txt"))
	wantMessage(t, upload(t.Context(), handler, id, contentType, body), http.StatusConflict, "The Dataset already holds 200 Documents.")
	if res := deleteDocument(t, handler, id, doc.ID); res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
	uploadDocument(t, handler, id, "b.txt", []byte("total 10"))
}
