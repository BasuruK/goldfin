package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
)

type countingProvider struct{ calls int }

func (p *countingProvider) RoundTrip(*http.Request) (*http.Response, error) {
	p.calls++
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"pages":[{"markdown":"read"}]}`))}, nil
}

func TestAPIServerRefusesRequestsFromOtherWebsites(t *testing.T) {
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	provider := &countingProvider{}
	h := configureAPIServer(t.Context(), handler.New(pool, box, &blobstore.Fake{}, provider)).Handler

	send := func(method, path, contentType, body string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, "https://api.goldfin.localhost"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	connector := send(http.MethodPost, "/api/v1/connectors", "application/json",
		`{"name":"OCR","providerType":"azure_foundry","baseUrl":"https://foundry.example.com","credential":"fixture","credentialLabel":"Key","models":[{"id":"mistral-document-ai-2505","enabled":true}]}`, nil)
	var created struct{ ID string }
	if err := json.Unmarshal(connector.Body.Bytes(), &created); err != nil || connector.Code != http.StatusCreated {
		t.Fatalf("create Connector: %d %s", connector.Code, connector.Body)
	}
	if _, err := pool.Exec(t.Context(), `WITH graph AS (INSERT INTO workflows(name, nodes_json) VALUES ('Base', $1) RETURNING id)
		INSERT INTO saved_workflows(id, name, graph_id) SELECT 'daily', 'Daily', id FROM graph`,
		`[{"id":"read","name":"Read","connectorId":"`+created.ID+`","modelId":"mistral-document-ai-2505","inputNodeIds":[]}]`); err != nil {
		t.Fatal(err)
	}

	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	part, err := writer.CreateFormFile("document", "page.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("%PDF-1.4\n")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	probe := func(headers map[string]string) *httptest.ResponseRecorder {
		return send(http.MethodPost, "/api/v1/saved-workflows/daily/probe", writer.FormDataContentType(), form.String(), headers)
	}
	addPrompt := func(headers map[string]string) *httptest.ResponseRecorder {
		return send(http.MethodPost, "/api/v1/prompts", "application/json", `{"name":"Invoice","content":"Extract the total."}`, headers)
	}
	saved := func() (prompts, probes int) {
		if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM prompts), (SELECT count(*) FROM workflow_probes)`).Scan(&prompts, &probes); err != nil {
			t.Fatal(err)
		}
		return prompts, probes
	}

	for name, headers := range map[string]map[string]string{
		"another website":             {"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"},
		"another app on this machine": {"Origin": "https://other.goldfin.localhost", "Sec-Fetch-Site": "same-site"},
		"a sandboxed page":            {"Origin": "null", "Sec-Fetch-Site": "cross-site"},
		"a browser without Sec-Fetch": {"Origin": "https://evil.example"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			for _, rec := range []*httptest.ResponseRecorder{probe(headers), addPrompt(headers)} {
				if rec.Code != http.StatusForbidden || rec.Header().Get("Content-Type") != "application/json" ||
					strings.TrimSpace(rec.Body.String()) != `{"message":"Goldfin refused a request from another website."}` {
					t.Fatalf("got %d %s", rec.Code, rec.Body)
				}
			}
			if prompts, probes := saved(); prompts != 0 || probes != 0 || provider.calls != 0 {
				t.Fatalf("a refused request saved %d Prompts and %d Probes and made %d provider calls", prompts, probes, provider.calls)
			}
			if rec := send(http.MethodGet, "/api/v1/prompts", "", "", headers); rec.Code != http.StatusOK {
				t.Fatalf("GET got %d %s", rec.Code, rec.Body)
			}
		})
	}

	for name, headers := range map[string]map[string]string{
		// The dev proxy sends the page's Origin with the api's Host.
		"the web app through its proxy": {"Origin": "https://goldfin.localhost", "Sec-Fetch-Site": "same-origin"},
		"curl":                          nil,
	} {
		t.Run("serves "+name, func(t *testing.T) {
			if _, err := pool.Exec(t.Context(), `TRUNCATE prompts, workflow_probes CASCADE`); err != nil {
				t.Fatal(err)
			}
			provider.calls = 0
			if rec := probe(headers); rec.Code != http.StatusOK {
				t.Fatalf("Probe got %d %s", rec.Code, rec.Body)
			}
			if rec := addPrompt(headers); rec.Code != http.StatusCreated {
				t.Fatalf("Prompt got %d %s", rec.Code, rec.Body)
			}
			if prompts, probes := saved(); prompts != 1 || probes != 1 || provider.calls != 1 {
				t.Fatalf("saved %d Prompts and %d Probes with %d provider calls", prompts, probes, provider.calls)
			}
		})
	}
}
