package probe_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/jackc/pgx/v5/pgxpool"
)

const fileSource = `{"id":"f","name":"Document","operation":"file","inputNodeIds":[]}`

func fileLLM(t *testing.T, h http.Handler, inputs string) string {
	t.Helper()
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "Extract fields.")
	return `{"id":"llm","name":"Extract","connectorId":"` + llmID + `","modelId":"` + testLLMModel + `","promptId":"` + promptID + `","inputNodeIds":[` + inputs + `]}`
}

func TestWorkflowFilePassesUTF8OnlyToLLM(t *testing.T) {
	for _, document := range []string{"  Mjöl: 五\r\n", "Page 1\fPage 2\n"} {
		t.Run(strconv.Quote(document), func(t *testing.T) {
			h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var payload struct{ Input string }
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Input != document {
					t.Fatalf("LLM input %q, error %v", payload.Input, err)
				}
				return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
			}))
			id := createWorkflow(t, h, `{"name":"Read text","nodes":[`+fileSource+`,`+fileLLM(t, h, `"f"`)+`]}`)
			req := workflowProbeRequest(t, id, []byte(document), "text/plain; charset=utf-8")
			req.Header.Set("Goldfin-Node-Outputs", "true")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var result struct {
				Nodes []struct {
					Kind, Status string
					Text         *string
				}
			}
			if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Nodes) != 2 {
				t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
			}
			file := result.Nodes[0]
			if file.Kind != "file" || file.Status != "completed" || file.Text != nil || result.Nodes[1].Status != "completed" {
				t.Fatalf("outputs: %s", rec.Body.String())
			}
		})
	}
}

func fileOCR(t *testing.T, h http.Handler) string {
	t.Helper()
	return `{"id":"ocr","name":"OCR","connectorId":"` + createFoundryConnector(t, h) + `","modelId":"` + testFoundryModel + `","inputNodeIds":["f"]}`
}

func TestWorkflowFileReachesBothOCRAndLLM(t *testing.T) {
	document := syntheticPDFDocument()
	dataURL := "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(document)
	h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte(dataURL)) {
			t.Fatalf("missing native Document: %s, %v", body, err)
		}
		if foundryHost(r) {
			return response(http.StatusOK, []byte(foundryOCRBody)), nil
		}
		if !bytes.Contains(body, []byte(`"text":"foundry text"`)) {
			t.Fatalf("wrong text input: %s", body)
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	}))
	id := createWorkflow(t, h, `{"name":"Inspect both","nodes":[`+fileSource+`,`+fileOCR(t, h)+`,`+fileLLM(t, h, `"f","ocr"`)+`]}`)
	rec := probeWithNodeOutputs(t, h, id)
	if rec.Code != http.StatusOK || strings.Count(rec.Body.String(), `"status":"completed"`) != 3 || strings.Contains(rec.Body.String(), "base64") {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowFileRejectsIncompatibleInputsBeforeAnyProviderCalls(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called before checking every File consumer")
		return response(http.StatusBadRequest, nil), nil
	}))
	llm := fileLLM(t, h, `"f"`)
	ocr := fileOCR(t, h)
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	if _, err := writer.Create("other.xml"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, nodes, mime string
		data              []byte
	}{
		{"DOCX cannot reach LLM", ocr + "," + llm, azureocr.DOCXMIME, azureFixture(t, "invoice.docx")},
		{"text cannot reach OCR", llm + "," + ocr, "text/plain", []byte("Sample")},
		{"ZIP is not DOCX", ocr, azureocr.DOCXMIME, archive.Bytes()},
		{"unlabelled ZIP", ocr, "", archive.Bytes()},
		{"unlabelled binary", llm, "", []byte{1, 2, 3, 4}},
		{"unlabelled GIF", llm, "", []byte("GIF89a")},
		{"invalid UTF-8", llm, "text/plain", []byte{0xff, 0xfe, 0x31}},
		{"binary with a text prefix", llm, "application/octet-stream", []byte(strings.Repeat("x", 512) + "\x00")},
		{"fake PDF", llm, "application/pdf", []byte("sample")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := createWorkflow(t, h, `{"name":"`+tc.name+`","nodes":[`+fileSource+`,`+tc.nodes+`]}`)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, workflowProbeRequest(t, id, tc.data, tc.mime))
			const want = `{"message":"Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs."}`
			if rec.Code != http.StatusUnsupportedMediaType || strings.TrimSpace(rec.Body.String()) != want {
				t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestWorkflowWithoutAFileNodeRefusesAnUnknownDocumentType(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called for a Document of unknown type")
		return response(http.StatusBadRequest, nil), nil
	}))
	ocr := strings.Replace(fileOCR(t, h), `["f"]`, `[]`, 1)
	id := createWorkflow(t, h, `{"name":"No File node","nodes":[`+ocr+`]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, []byte{1, 2, 3, 4}, ""))
	if rec.Code != http.StatusBadRequest || strings.TrimSpace(rec.Body.String()) != `{"message":"Invalid Workflow Probe request."}` {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowStoredGraphThatCannotBeOrderedIsNotProbed(t *testing.T) {
	h, pool := newHandlerWithPool(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called for a graph that cannot be ordered")
		return response(http.StatusBadRequest, nil), nil
	}))
	id := createWorkflow(t, h, `{"name":"Emptied","nodes":[`+fileSource+`,`+fileOCR(t, h)+`]}`)
	if _, err := pool.Exec(t.Context(), `UPDATE workflows SET nodes_json = '[]' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, syntheticPDFDocument(), "application/pdf"))
	if rec.Code != http.StatusServiceUnavailable || strings.TrimSpace(rec.Body.String()) != `{"message":"Could not run the Workflow Probe."}` {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowFileAttachesAnImageWithoutSendingText(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Input []struct {
				Content []struct {
					Type string
					URL  string `json:"image_url"`
				}
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Input) != 1 || len(payload.Input[0].Content) != 1 {
			t.Fatalf("expected just one attachment: %+v, %v", payload, err)
		}
		part := payload.Input[0].Content[0]
		if part.Type != "input_image" || part.URL != "data:image/png;base64,iVBORw0KGgo=" {
			t.Fatalf("wrong image: %+v", part)
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	}))
	id := createWorkflow(t, h, `{"name":"Read image","nodes":[`+fileSource+`,`+fileLLM(t, h, `"f"`)+`]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, []byte("\x89PNG\r\n\x1a\n"), "application/octet-stream"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"text":"extracted"`) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowFileDOCXReachesOnlyOCR(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if foundryHost(r) {
			if !bytes.Contains(body, []byte("data:"+azureocr.DOCXMIME+";base64,")) {
				t.Fatal("missing DOCX")
			}
			return response(http.StatusOK, []byte(foundryOCRBody)), nil
		}
		if !bytes.Contains(body, []byte(`"input":"foundry text"`)) {
			t.Fatal("LLM must receive only OCR text")
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	}))
	id := createWorkflow(t, h, `{"name":"Read DOCX","nodes":[`+fileSource+`,`+fileOCR(t, h)+`,`+fileLLM(t, h, `"ocr"`)+`]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, azureFixture(t, "invoice.docx"), azureocr.DOCXMIME))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"text":"extracted"`) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
}

// datasetProbe saves Workflow "daily", whose Dataset node "d1" feeds consumer (a node that reads "f").
func datasetProbe(t *testing.T, h http.Handler, pool *pgxpool.Pool, consumer string) string {
	t.Helper()
	if _, err := pool.Exec(t.Context(), `INSERT INTO datasets(id,name) VALUES ('d1','Invoices'),('d2','Receipts')`); err != nil {
		t.Fatal(err)
	}
	graphID := createWorkflow(t, h, `{"name":"Base","nodes":[{"id":"s","name":"Invoices","operation":"dataset","datasetId":"d1","inputNodeIds":[]},`+
		strings.Replace(consumer, `["f"]`, `["s"]`, 1)+`]}`)
	if _, err := pool.Exec(t.Context(), `INSERT INTO saved_workflows(id,name,graph_id) VALUES ('daily','Daily',$1)`, graphID); err != nil {
		t.Fatal(err)
	}
	return graphID
}

// probeForm posts multipart parts in order; a "document" part is a file, any other part a field.
func probeForm(t *testing.T, h http.Handler, path string, parts ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, part := range parts {
		create := writer.CreateFormField
		if part[0] == "document" {
			create = func(name string) (io.Writer, error) { return writer.CreateFormFile(name, "upload.pdf") }
		}
		w, err := create(part[0])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, part[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// storeDocument uploads a Document into a Dataset and returns its ID.
func storeDocument(t *testing.T, h http.Handler, datasetID, data string) string {
	t.Helper()
	rec := probeForm(t, h, "/api/v1/datasets/"+datasetID+"/documents", [2]string{"document", data})
	var stored struct{ ID string }
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &stored) != nil || stored.ID == "" {
		t.Fatalf("store Document: %d %s", rec.Code, rec.Body)
	}
	return stored.ID
}

func latestProbe(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/saved-workflows/daily/probe", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("latest Probe: %d %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

const savedDailyProbe = "/api/v1/saved-workflows/daily/probe"

func TestWorkflowProbeOfAStoredDocumentBecomesTheLatestProbe(t *testing.T) {
	h, pool := newHandlerWithPool(t, ocrTransport(func() string { return "extracted" }))
	datasetProbe(t, h, pool, fileOCR(t, h))
	id := storeDocument(t, h, "d1", string(syntheticPDFDocument()))

	rec := probeForm(t, h, savedDailyProbe, [2]string{"documentId", id})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":true`) || !strings.Contains(rec.Body.String(), `"text":"extracted"`) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	kept := latestProbe(t, h)
	for _, want := range []string{`"documentName":"upload.pdf"`, `"documentSize":34,`, `"kind":"dataset","nodeId":"s","status":"completed"`, `"text":"extracted"`} {
		if !strings.Contains(kept, want) {
			t.Fatalf("latest Probe lacks %s: %s", want, kept)
		}
	}
}

func TestWorkflowProbeSendsAStoredTextDocumentToTheLLMAsStored(t *testing.T) {
	const text = "  Mjöl: 五\r\n"
	h, pool := newHandlerWithPool(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var payload struct{ Input string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Input != text {
			t.Errorf("LLM input %q, error %v", payload.Input, err)
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	}))
	datasetProbe(t, h, pool, fileLLM(t, h, `"f"`))

	rec := probeForm(t, h, savedDailyProbe, [2]string{"documentId", storeDocument(t, h, "d1", text)})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"saved":true`) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
}

// refusedProbe checks the answer and that no provider call or latest Probe followed from it.
func refusedProbe(t *testing.T, h http.Handler, rec *httptest.ResponseRecorder, status int, message, kept string) {
	t.Helper()
	if rec.Code != status || strings.TrimSpace(rec.Body.String()) != `{"message":"`+message+`"}` {
		t.Fatalf("want %d %q, got %d %s", status, message, rec.Code, rec.Body)
	}
	if got := latestProbe(t, h); got != kept {
		t.Fatalf("a refused Probe replaced the latest one: %s", got)
	}
}

func TestWorkflowProbeRefusesTheWrongKindOfDocumentForTheGraphSource(t *testing.T) {
	h, pool := newHandlerWithPool(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called for a refused Probe")
		return response(http.StatusBadRequest, nil), nil
	}))
	ocr := fileOCR(t, h)
	graphID := datasetProbe(t, h, pool, ocr)
	id := storeDocument(t, h, "d1", string(syntheticPDFDocument()))
	const needsStored = "This Workflow starts from a Dataset node. Choose a Document from its Dataset."

	// Both the Node Graph route and the saved Workflow route run a Probe.
	for _, path := range []string{"/api/v1/workflows/" + graphID + "/probe", savedDailyProbe} {
		rec := probeForm(t, h, path, [2]string{"document", string(syntheticPDFDocument())})
		refusedProbe(t, h, rec, http.StatusConflict, needsStored, `{"probe":null}`+"\n")
	}

	fileGraph := createWorkflow(t, h, `{"name":"Uploads","nodes":[`+fileSource+`,`+ocr+`]}`)
	rec := probeForm(t, h, "/api/v1/workflows/"+fileGraph+"/probe", [2]string{"documentId", id})
	refusedProbe(t, h, rec, http.StatusConflict, "Upload a Document. This Workflow does not start from a Dataset node.", `{"probe":null}`+"\n")

	unset := createWorkflow(t, h, `{"name":"Unset","nodes":[{"id":"s","name":"Invoices","operation":"dataset","inputNodeIds":[]},`+
		strings.Replace(ocr, `["f"]`, `["s"]`, 1)+`]}`)
	for _, part := range [][2]string{{"document", string(syntheticPDFDocument())}, {"documentId", id}} {
		rec := probeForm(t, h, "/api/v1/workflows/"+unset+"/probe", part)
		refusedProbe(t, h, rec, http.StatusConflict, "Choose a Dataset on the Dataset node, then save.", `{"probe":null}`+"\n")
	}
}

func TestWorkflowProbeRefusesAStoredDocumentItsDatasetDoesNotHoldAndKeepsTheLatestProbe(t *testing.T) {
	h, pool := newHandlerWithPool(t, ocrTransport(func() string { return "extracted" }))
	datasetProbe(t, h, pool, fileOCR(t, h))
	pdf := string(syntheticPDFDocument())
	deleted, elsewhere := storeDocument(t, h, "d1", pdf), storeDocument(t, h, "d2", pdf)
	if rec := probeForm(t, h, savedDailyProbe, [2]string{"documentId", deleted}); rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	kept := latestProbe(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/api/v1/datasets/d1/documents/"+deleted, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	// A delete removes the bytes before the row, so a delete that failed midway leaves a row without them.
	if _, err := pool.Exec(t.Context(), `INSERT INTO dataset_documents(id,dataset_id,name,media_type,size) VALUES ('nobytes','d1','a.pdf','application/pdf',1)`); err != nil {
		t.Fatal(err)
	}
	const gone = "This Document is not in the Workflow's Dataset. It may have been deleted."

	for _, id := range []string{deleted, "nobytes", elsewhere, "never-existed"} {
		refusedProbe(t, h, probeForm(t, h, savedDailyProbe, [2]string{"documentId", id}), http.StatusGone, gone, kept)
	}
}

func TestWorkflowProbeRefusesAMalformedStoredDocumentRequestAndAnUnsuitedType(t *testing.T) {
	h, pool := newHandlerWithPool(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called for a refused Probe")
		return response(http.StatusBadRequest, nil), nil
	}))
	datasetProbe(t, h, pool, fileOCR(t, h))
	text := storeDocument(t, h, "d1", "plain text")
	id, upload := [2]string{"documentId", text}, [2]string{"document", "%PDF-1.4"}

	for name, parts := range map[string][][2]string{
		"both": {id, upload}, "both, upload first": {upload, id}, "twice": {id, id}, "neither": {},
		"empty": {{"documentId", ""}}, "NUL": {{"documentId", "\x00a"}}, "not UTF-8": {{"documentId", "\xff"}}, "unknown part": {{"datasetId", "d1"}},
	} {
		t.Run(name, func(t *testing.T) {
			refusedProbe(t, h, probeForm(t, h, savedDailyProbe, parts...), http.StatusBadRequest, "Invalid Workflow Probe request.", `{"probe":null}`+"\n")
		})
	}
	// Not multipart, and multipart with no boundary.
	for _, contentType := range []string{"application/json", "multipart/form-data"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, savedDailyProbe, strings.NewReader(""))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		refusedProbe(t, h, rec, http.StatusBadRequest, "Invalid Workflow Probe request.", `{"probe":null}`+"\n")
	}
	// 100 bytes is the longest ID looked up.
	refusedProbe(t, h, probeForm(t, h, savedDailyProbe, [2]string{"documentId", strings.Repeat("a", 100)}), http.StatusGone,
		"This Document is not in the Workflow's Dataset. It may have been deleted.", `{"probe":null}`+"\n")
	refusedProbe(t, h, probeForm(t, h, savedDailyProbe, [2]string{"documentId", strings.Repeat("a", 101)}),
		http.StatusRequestEntityTooLarge, "Request is too large.", `{"probe":null}`+"\n")
	// OCR cannot read a plain-text Document.
	refusedProbe(t, h, probeForm(t, h, savedDailyProbe, id), http.StatusUnsupportedMediaType,
		"Choose a PDF, JPEG or PNG. Use DOCX only with OCR, and UTF-8 text only with LLMs.", `{"probe":null}`+"\n")
}

type unreachableStore struct{ blobstore.Store }

func (unreachableStore) Get(context.Context, string) ([]byte, error) {
	return nil, blobstore.ErrUnavailable
}

func TestWorkflowProbeReportsAStoredDocumentItCannotReadAsAFailureNotAsDeleted(t *testing.T) {
	noProvider := roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called for a Document that was not read")
		return response(http.StatusBadRequest, nil), nil
	})
	h, pool := newHandlerWithPool(t, noProvider)
	datasetProbe(t, h, pool, fileOCR(t, h))
	id := [2]string{"documentId", storeDocument(t, h, "d1", string(syntheticPDFDocument()))}
	const failed, none = "Could not run the Workflow Probe.", `{"probe":null}` + "\n"

	down := handler.New(pool, nil, unreachableStore{}, noProvider)
	refusedProbe(t, h, probeForm(t, down, savedDailyProbe, id), http.StatusServiceUnavailable, failed, none)
	if _, err := pool.Exec(t.Context(), `ALTER TABLE dataset_documents RENAME TO unreadable`); err != nil {
		t.Fatal(err)
	}
	refusedProbe(t, h, probeForm(t, h, savedDailyProbe, id), http.StatusServiceUnavailable, failed, none)
}
