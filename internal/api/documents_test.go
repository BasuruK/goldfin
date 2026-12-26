package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"sync"
	"testing"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

// spyStore is the Fake with a record of the keys written.
type spyStore struct {
	blobstore.Fake
	mu   sync.Mutex
	keys []string
}

func (s *spyStore) Put(ctx context.Context, key string, data []byte) error {
	err := s.Fake.Put(ctx, key, data)
	s.mu.Lock()
	s.keys = append(s.keys, key)
	s.mu.Unlock()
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
