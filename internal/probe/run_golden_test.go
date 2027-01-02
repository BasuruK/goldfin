package probe_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/probe"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
)

// Characters that are easy to lose: outer spaces and newlines, quotes, a backslash, non-ASCII and HTML characters.
const goldenRunPrompt = "  Extract the \"total\" — and the 'date' — as JSON.\n\tKeep C:\\temp, <b>&</b>, é, 日本 and 🧾.  \n\n"

// goldenInstructions is goldenRunPrompt as the request body carries it.
const goldenInstructions = `"  Extract the \"total\" — and the 'date' — as JSON.\n\tKeep C:\\temp, \u003cb\u003e\u0026\u003c/b\u003e, é, 日本 and 🧾.  \n\n"`

// Each Credential differs in every encoding the scan looks for, and is not ASCII only.
const (
	goldenOCRCredential = `ocr/k3y+="q"\<&> é` // #nosec G101 -- fixture Credential with no provider access.
	goldenLLMCredential = `llm/s3c+="z"\<&> ü` // #nosec G101 -- fixture Credential with no provider access.
)

type goldenDocument struct {
	data   string // The Document's bytes, which also mark its provider calls.
	name   string
	ocr    []byte   // The recorded result of the OCR poll.
	text   string   // The text in it.
	llm    []string // One answer per LLM call, "429" for a rate limit.
	state  string
	reason string // null, or the quoted failure reason.
	nodes  string
}

// goldenRun is a finished Run over three Documents, started through the real routes with recorded provider responses.
type goldenRun struct {
	*runAPI
	documents                  []goldenDocument
	documentIDs                []string
	ocrID, llmID, promptID, id string
	ocrSent                    map[string][]string // By Document name.
	llmSent                    map[string][]string // The URL, headers and body of each call.
}

// withGoldenRun checks a golden Run inside synctest, which makes the poll and rate limit waits instant and exact.
func withGoldenRun(t *testing.T, check func(*testing.T, *goldenRun)) {
	t.Helper()
	documents := goldenDocuments(t)
	synctest.Test(t, func(t *testing.T) { check(t, runGolden(t, documents)) })
}

func goldenDocuments(t *testing.T) []goldenDocument {
	t.Helper()
	invoiceText := string(azureFixture(t, "content.txt"))
	ocrNode := func(text string) string {
		return `{"nodeId":"s","nodeName":"Invoices","kind":"dataset","status":"completed","durationMs":0},{"nodeId":"ocr","nodeName":"Scan","kind":"ocr","status":"completed","text":` + text + `,"durationMs":2000}`
	}
	llmNode := func(rest string) string {
		return `{"nodeId":"llm","nodeName":"Extract","kind":"llm","modelId":"gpt-test","promptVersion":1,` + rest + `}`
	}
	return []goldenDocument{
		{
			name: "invoice", data: "%PDF-1.4\ninvoice\n%%EOF",
			ocr: azureFixture(t, "succeeded.json"), text: invoiceText,
			llm:   []string{testLLMUsageBody},
			state: "completed", reason: "null",
			nodes: `[` + ocrNode(marshal(t, invoiceText)) + `,` + llmNode(`"status":"completed","text":"extracted","durationMs":0,"usage":{"inputTokens":1433,"outputTokens":320,"totalTokens":1753}`) + `]`,
		},
		{
			name: "receipt", data: "%PDF-1.4\nreceipt, two\n%%EOF",
			ocr: []byte(`{"status":"succeeded","analyzeResult":{"content":"Receipt — total 12,50 €","pages":[{}]}}`), text: "Receipt — total 12,50 €",
			llm:   []string{"429", `{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"{\"total\":\"12,50 €\"}"}]}]}`},
			state: "completed", reason: "null",
			nodes: `[` + ocrNode(`"Receipt — total 12,50 €"`) + `,` + llmNode(`"status":"completed","text":"{\"total\":\"12,50 €\"}","durationMs":7000`) + `]`,
		},
		{
			name: "smudged", data: "%PDF-1.4\nsmudged, three\n%%EOF",
			ocr: []byte(`{"status":"succeeded","analyzeResult":{"content":"t0tal ??","pages":[{}]}}`), text: "t0tal ??",
			llm:   []string{`{"output":[`},
			state: "failed", reason: `"Extract: Could not complete the LLM request."`,
			nodes: `[` + ocrNode(`"t0tal ??"`) + `,` + llmNode(`"status":"failed","durationMs":0,"error":"Could not complete the LLM request."`) + `]`,
		},
	}
}

func runGolden(t *testing.T, documents []goldenDocument) *goldenRun {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	runs, err := probe.NewRuns(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}

	// Documents execute at once in any order, so each call is matched to its Document by content.
	var mu sync.Mutex
	ocrSent := map[string][]string{}
	llmSent := map[string][]string{} // The URL, headers and body of each call, by Document name.
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var body []byte
		if r.Body != nil {
			var err error
			if body, err = io.ReadAll(r.Body); err != nil {
				return nil, err
			}
		}
		mu.Lock()
		defer mu.Unlock()
		for _, d := range documents {
			operation := testBaseURL + "/documentintelligence/documentModels/prebuilt-read/analyzeResults/" + d.name
			var payload struct{ Input string }
			switch {
			case r.Method == http.MethodGet && r.URL.String() == operation:
				ocrSent[d.name] = append(ocrSent[d.name], "GET "+r.Header.Get("Ocp-Apim-Subscription-Key"))
				return response(http.StatusOK, d.ocr), nil
			case string(body) == d.data:
				ocrSent[d.name] = append(ocrSent[d.name], "POST "+r.URL.String()+" "+r.Header.Get("Ocp-Apim-Subscription-Key"))
				res := response(http.StatusAccepted, nil)
				res.Header.Set("Operation-Location", operation)
				return res, nil
			case json.Unmarshal(body, &payload) == nil && payload.Input == d.text:
				var headers bytes.Buffer
				if err := r.Header.Write(&headers); err != nil {
					return nil, err
				}
				llmSent[d.name] = append(llmSent[d.name], r.URL.String()+"\n"+headers.String()+"\n"+string(body))
				call := len(llmSent[d.name]) - 1
				if call >= len(d.llm) {
					t.Errorf("%s: LLM call %d", d.name, call+1)
					return response(http.StatusInternalServerError, nil), nil
				}
				if d.llm[call] == "429" {
					res := response(http.StatusTooManyRequests, nil)
					res.Header.Set("Retry-After", "7")
					return res, nil
				}
				return response(http.StatusOK, []byte(d.llm[call])), nil
			}
		}
		t.Errorf("unmatched provider call: %s %s %q", r.Method, r.URL, body)
		return response(http.StatusInternalServerError, nil), nil
	})
	a := &runAPI{pool: pool, runs: runs, Handler: handler.NewWithRuns(runs, pool, box, &blobstore.Fake{}, transport)}

	connector := func(fields map[string]any) string {
		t.Helper()
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/connectors", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		a.ServeHTTP(rec, req)
		var saved struct{ ID string }
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &saved) != nil {
			t.Fatalf("create Connector: %d %s", rec.Code, rec.Body)
		}
		return saved.ID
	}
	ocrID := connector(map[string]any{"name": "Golden OCR", "providerType": "azure_document_intelligence", "baseUrl": testBaseURL,
		"credential": goldenOCRCredential, "credentialLabel": "OCR key"})
	llmID := connector(map[string]any{"name": "Golden LLM", "providerType": "openai", "baseUrl": testLLMBaseURL,
		"credential": goldenLLMCredential, "credentialLabel": "LLM key", "llmApiMode": "responses",
		"models": []map[string]any{{"id": testLLMModel, "enabled": true}}})
	promptID, _ := createPrompt(t, a, "Golden Run", goldenRunPrompt)
	datasetProbe(t, a, pool, `{"id":"ocr","name":"Scan","connectorId":"`+ocrID+`","inputNodeIds":["f"]},
		{"id":"llm","name":"Extract","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID+`","inputNodeIds":["ocr"]}`)
	g := &goldenRun{runAPI: a, documents: documents, ocrID: ocrID, llmID: llmID, promptID: promptID, ocrSent: ocrSent, llmSent: llmSent}
	for _, d := range documents {
		g.documentIDs = append(g.documentIDs, storeDocument(t, a, "d1", d.data))
	}

	code, body := a.start(t)
	var run struct{ ID string }
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &run) != nil {
		t.Fatalf("start: %d %s", code, body)
	}
	g.id = run.ID
	a.wantStates(t, "completed completed/completed/failed")
	a.wantNothingHeld(t) // Returns once the runner has left the database.
	return g
}

func TestRunGoldenThreeDocumentsProduceKnownResults(t *testing.T) {
	withGoldenRun(t, func(t *testing.T, g *goldenRun) {
		run := g.get(t, "/api/v1/runs/"+g.id)
		var listed []string
		for i, d := range g.documents {
			row := g.query(t, `SELECT jsonb_build_object('position', position, 'documentId', document_id, 'name', document_name,
 'size', document_size, 'state', state, 'reason', failure_reason, 'results', results)::text FROM run_documents WHERE run_id='`+g.id+`' AND document_id='`+g.documentIDs[i]+`'`)
			wantJSON(t, d.name+" row", decodeJSON(t, row), `{"position":`+marshal(t, i)+`,"documentId":"`+g.documentIDs[i]+`","name":"upload.pdf","size":`+
				marshal(t, len(d.data))+`,"state":"`+d.state+`","reason":`+d.reason+`,"results":`+d.nodes+`}`)

			document := g.get(t, "/api/v1/runs/"+g.id+"/documents/"+g.documentIDs[i])
			dropTimes(t, document, "durationMs", "finishedAt")
			wantJSON(t, d.name+" served", document, `{"workflowId":"daily","workflowName":"Daily","documentName":"upload.pdf","documentSize":`+
				marshal(t, len(d.data))+`,"graphNodes":`+goldenGraph(g)+`,"nodes":`+d.nodes+`}`)

			summary := run["documents"].([]any)[i].(map[string]any)
			dropTimes(t, summary, "id", "durationMs", "finishedAt")
			reason := ""
			if d.state == "failed" {
				reason = `,"failureReason":` + d.reason
			}
			listed = append(listed, `{"documentId":"`+g.documentIDs[i]+`","name":"upload.pdf","size":`+marshal(t, len(d.data))+`,"state":"`+d.state+`"`+reason+`}`)
		}
		dropTimes(t, run, "startedAt", "finishedAt")
		wantJSON(t, "Run", run, `{"id":"`+g.id+`","workflowId":"daily","workflowName":"Daily","datasetName":"Invoices","state":"completed",
 "documentStateCounts":{"pending":0,"running":0,"completed":2,"failed":1,"cancelled":0},"documents":[`+strings.Join(listed, ",")+`]}`)
		for _, d := range g.documents {
			want := []string{"POST " + testBaseURL + "/documentintelligence/documentModels/prebuilt-read:analyze?api-version=2024-11-30 " + goldenOCRCredential, "GET " + goldenOCRCredential}
			if !slices.Equal(g.ocrSent[d.name], want) || len(g.llmSent[d.name]) != len(d.llm) {
				t.Errorf("%s: OCR calls %q, %d LLM calls", d.name, g.ocrSent[d.name], len(g.llmSent[d.name]))
			}
		}

		versionID := g.query(t, `SELECT id::text FROM prompt_versions`)
		definitions := decodeJSON(t, g.query(t, `SELECT definitions::text FROM runs`))
		wantJSON(t, "definitions", definitions, `{"formatVersion":1,"graph":{"nodes":`+goldenGraph(g)+`},
 "connectors":{
  "ocr":{"kind":"ocr","provider":"azure_document_intelligence","name":"Golden OCR","credential":{"label":"OCR key","setAt":"2000-01-01T00:00:00Z"},"apiVersion":"2024-11-30",
   "modelId":"prebuilt-read","method":"POST","headers":{"Ocp-Apim-Subscription-Key":"{{credential}}"},
   "url":"`+testBaseURL+`/documentintelligence/documentModels/prebuilt-read:analyze?api-version=2024-11-30"},
  "llm":{"kind":"llm","provider":"openai","name":"Golden LLM","credential":{"label":"LLM key","setAt":"2000-01-01T00:00:00Z"},"apiMode":"responses","modelId":"gpt-test",
   "method":"POST","headers":{"Authorization":"Bearer {{credential}}","Content-Type":"application/json"},"url":"`+testLLMBaseURL+`/responses"}},
 "prompts":{"llm":{"versionId":"`+versionID+`","version":1,"content":`+marshal(t, goldenRunPrompt)+`}}}`)
	})
}

func TestRunGoldenPromptReachesTheProviderExactlyAsSaved(t *testing.T) {
	withGoldenRun(t, func(t *testing.T, g *goldenRun) {
		// Saving a Prompt does not trim it, and neither does a Run.
		if saved := g.query(t, `SELECT content FROM prompt_versions`); saved != goldenRunPrompt {
			t.Fatalf("saved %q", saved)
		}
		for _, d := range g.documents {
			input := marshal(t, d.text)
			want := `{"input":` + input + `,"instructions":` + goldenInstructions + `,"model":"gpt-test","store":false}`
			for _, sent := range g.llmSent[d.name] {
				_, body, _ := strings.Cut(sent, "\n\n")
				if body != want {
					t.Errorf("%s sent\n%q\nwant\n%q", d.name, body, want)
				}
			}
		}
	})
}

func TestRunGoldenRateLimitedCallSendsTheSameBytesAgain(t *testing.T) {
	withGoldenRun(t, func(t *testing.T, g *goldenRun) {
		sent := g.llmSent["receipt"]
		want := testLLMBaseURL + "/responses\nAuthorization: Bearer " + goldenLLMCredential + "\r\nContent-Type: application/json\r\n\n" +
			`{"input":"Receipt — total 12,50 €","instructions":` + goldenInstructions + `,"model":"gpt-test","store":false}`
		if len(sent) != 2 || sent[0] != want || sent[1] != sent[0] {
			t.Fatalf("sent\n%q\nwant twice\n%q", sent, want)
		}
	})
}

// goldenGraph is the saved Workflow's node list, as the Run keeps and serves it.
func goldenGraph(g *goldenRun) string {
	return `[{"id":"s","name":"Invoices","connectorId":"","operation":"dataset","datasetId":"d1","inputNodeIds":[]},
 {"id":"ocr","name":"Scan","connectorId":"` + g.ocrID + `","inputNodeIds":["s"]},
 {"id":"llm","name":"Extract","connectorId":"` + g.llmID + `","modelId":"gpt-test","promptId":"` + g.promptID + `","inputNodeIds":["ocr"]}]`
}

func (g *goldenRun) get(t *testing.T, path string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	g.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	var got map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
	}
	return got
}

func marshal(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func decodeJSON(t *testing.T, raw string) any {
	t.Helper()
	var got any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("%v in %s", err, raw)
	}
	return got
}

// wantJSON compares whole values, so an added, lost or changed field fails.
func wantJSON(t *testing.T, name string, got any, want string) {
	t.Helper()
	if !reflect.DeepEqual(got, decodeJSON(t, want)) {
		t.Errorf("%s:\n got %s\nwant %s", name, marshal(t, got), want)
	}
}

// dropTimes removes values that differ between Runs, each of which must be there.
func dropTimes(t *testing.T, object map[string]any, keys ...string) {
	t.Helper()
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Errorf("no %s in %v", key, object)
		}
		delete(object, key)
	}
}
