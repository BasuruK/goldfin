package probe_test

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/azureocr"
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

func TestWorkflowDatasetNodeSavesButIsNotProbedYet(t *testing.T) {
	h, pool := newHandlerWithPool(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("provider called for a graph that starts from a Dataset node")
		return response(http.StatusBadRequest, nil), nil
	}))
	ocr := strings.Replace(fileOCR(t, h), `["f"]`, `["s"]`, 1)
	if _, err := pool.Exec(t.Context(), `INSERT INTO datasets(id,name) VALUES ('d1','Invoices')`); err != nil {
		t.Fatal(err)
	}
	// A new Dataset node has no Dataset chosen yet.
	for name, setting := range map[string]string{"daily": `"datasetId":"d1",`, "new": ""} {
		graphID := createWorkflow(t, h, `{"name":"`+name+`","nodes":[{"id":"s","name":"Invoices","operation":"dataset",`+setting+`"inputNodeIds":[]},`+ocr+`]}`)
		if _, err := pool.Exec(t.Context(), `INSERT INTO saved_workflows(id,name,graph_id) VALUES ($1,$1,$2)`, name, graphID); err != nil {
			t.Fatal(err)
		}
		// Both the Node Graph route and the saved Workflow route run a Probe.
		for _, path := range []string{"/api/v1/workflows/" + graphID + "/probe", "/api/v1/saved-workflows/" + name + "/probe"} {
			req := workflowProbeRequest(t, graphID, syntheticPDFDocument(), "application/pdf")
			req.URL.Path = path
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			const want = `{"message":"Probing a Workflow that starts from a Dataset node is not available yet."}`
			if rec.Code != http.StatusConflict || strings.TrimSpace(rec.Body.String()) != want {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
			}
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/saved-workflows/"+name+"/probe", nil))
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"probe":null}` {
			t.Fatalf("a refused Probe was kept: %d %s", rec.Code, rec.Body.String())
		}
	}
}
