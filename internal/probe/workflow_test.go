package probe_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

const foundryOCRBody = `{"pages":[{"markdown":"foundry text"}]}`

func foundryHost(r *http.Request) bool {
	return strings.Contains(r.URL.Host, "foundry")
}

func newHandlerWithPool(t *testing.T, transport http.RoundTripper) (http.Handler, *pgxpool.Pool) {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return handler.New(pool, box, &blobstore.Fake{}, transport), pool
}

func workflowProbeRequest(t *testing.T, workflowID string, document []byte, mime string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="document"; filename="fixture.docx"`)
	header.Set("Content-Type", mime)
	part, err := writer.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(document); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/workflows/"+workflowID+"/probe", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.ContentLength = int64(buf.Len())
	return req
}

func probeWithNodeOutputs(t *testing.T, h http.Handler, workflowID string) *httptest.ResponseRecorder {
	t.Helper()
	req := workflowProbeRequest(t, workflowID, syntheticPDFDocument(), "application/pdf")
	req.Header.Set("Goldfin-Node-Outputs", "true")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func createWorkflow(t *testing.T, h http.Handler, body string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/workflows", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create Workflow: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("created Workflow: %s", rec.Body.String())
	}
	return created.ID
}

func linearWorkflowBody(ocrID, llmID, promptID, ocrModel string) string {
	ocrNode := `{"id":"ocr","name":"Scan","connectorId":"` + ocrID + `","inputNodeIds":[]}`
	if ocrModel != "" {
		ocrNode = `{"id":"ocr","name":"Scan","connectorId":"` + ocrID + `","modelId":"` + ocrModel + `","inputNodeIds":[]}`
	}
	return `{"name":"Linear","nodes":[` + ocrNode + `,
		{"id":"llm","name":"Extract","connectorId":"` + llmID + `","modelId":"` + testLLMModel + `","promptId":"` + promptID + `","inputNodeIds":["ocr"]}
	]}`
}

func TestWorkflowProbeLinearAzureOCRToLLM(t *testing.T) {
	document := azureFixture(t, "invoice.docx")
	running := azureFixture(t, "running.json")
	succeeded := azureFixture(t, "succeeded.json")
	wantOCR := string(azureFixture(t, "content.txt"))
	ocrCalls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Host, "ocr.example") {
			ocrCalls++
			if ocrCalls == 1 {
				res := response(http.StatusAccepted, nil)
				res.Header.Set("Operation-Location", testOperationURL)
				return res, nil
			}
			if ocrCalls == 2 {
				return response(http.StatusOK, running), nil
			}
			return response(http.StatusOK, succeeded), nil
		}
		return response(http.StatusOK, []byte(testLLMUsageBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createAzureConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, wantVersion := createPrompt(t, h, "Extract", "Extract fields.")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, ""))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		WorkflowID string            `json:"workflowId"`
		Nodes      []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.WorkflowID != wfID || len(got.Nodes) != 2 {
		t.Fatalf("response: %+v err=%v", got, err)
	}
	var ocrNode map[string]any
	if json.Unmarshal(got.Nodes[0], &ocrNode) != nil {
		t.Fatal("ocr node")
	}
	if ocrNode["nodeId"] != "ocr" || ocrNode["kind"] != "ocr" || ocrNode["status"] != "completed" || ocrNode["text"] != wantOCR {
		t.Fatalf("OCR node: %+v", ocrNode)
	}
	if _, ok := ocrNode["usage"]; ok {
		t.Fatalf("OCR node must omit usage: %+v", ocrNode)
	}
	var llmNode struct {
		NodeID        string `json:"nodeId"`
		Kind          string `json:"kind"`
		Status        string `json:"status"`
		PromptVersion *int   `json:"promptVersion"`
		Usage         *struct {
			InputTokens  *int64 `json:"inputTokens"`
			OutputTokens *int64 `json:"outputTokens"`
			TotalTokens  *int64 `json:"totalTokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(got.Nodes[1], &llmNode) != nil {
		t.Fatal("llm node")
	}
	if llmNode.NodeID != "llm" || llmNode.Kind != "llm" || llmNode.Status != "completed" {
		t.Fatalf("LLM node: %+v", llmNode)
	}
	if llmNode.PromptVersion == nil || *llmNode.PromptVersion != wantVersion {
		t.Fatalf("promptVersion: %+v", llmNode.PromptVersion)
	}
	if llmNode.Usage == nil || llmNode.Usage.InputTokens == nil || *llmNode.Usage.InputTokens != 1433 ||
		llmNode.Usage.OutputTokens == nil || *llmNode.Usage.OutputTokens != 320 ||
		llmNode.Usage.TotalTokens == nil || *llmNode.Usage.TotalTokens != 1753 {
		t.Fatalf("usage: %+v", llmNode.Usage)
	}
}

func TestWorkflowProbeLinearFoundryOCRToFoundryLLM(t *testing.T) {
	const prompt = "Extract the field.\nPreserve its value. "
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/providers/mistral/azure/ocr":
			return response(http.StatusOK, []byte(foundryOCRBody)), nil
		case "/openai/v1/chat/completions":
			var payload struct {
				Model    string `json:"model"`
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if r.Header.Get("Authorization") != "Bearer fixture-llm-key" || payload.Model != testLLMModel ||
				len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || payload.Messages[0].Content != prompt ||
				payload.Messages[1].Role != "user" || payload.Messages[1].Content != "foundry text" {
				t.Fatalf("unexpected Foundry LLM request: %+v", payload)
			}
			return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"partial result"},"finish_reason":"length"}]}`)), nil
		default:
			t.Fatal("unexpected provider path")
			return nil, nil
		}
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	create := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/connectors", strings.NewReader(
		`{"name":"Foundry LLM","providerType":"azure_foundry","kind":"llm","baseUrl":"https://foundry.example.test/openai/v1","credential":"fixture-llm-key","credentialLabel":"Fixture","models":[{"id":"`+testLLMModel+`","enabled":true}]}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(create, req)
	var connector struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	}
	if create.Code != http.StatusCreated || json.Unmarshal(create.Body.Bytes(), &connector) != nil || connector.Kind != "llm" {
		t.Fatalf("create Foundry LLM Connector: %d %s", create.Code, create.Body.String())
	}

	promptID, _ := createPrompt(t, h, "P", prompt)
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, connector.ID, promptID, testFoundryModel))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, syntheticPDFDocument(), "application/pdf"))
	var got struct {
		Nodes []struct {
			Kind       string `json:"kind"`
			Status     string `json:"status"`
			Text       string `json:"text"`
			StopReason string `json:"stopReason"`
		} `json:"nodes"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Nodes) != 2 {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	ocr, llm := got.Nodes[0], got.Nodes[1]
	if ocr.Kind != "ocr" || ocr.Status != "completed" || ocr.Text != "foundry text" ||
		llm.Kind != "llm" || llm.Status != "incomplete" || llm.Text != "partial result" || llm.StopReason != "length" {
		t.Fatalf("probe nodes: %+v", got.Nodes)
	}
}

func TestWorkflowProbeFanInJoinsInInputOrder(t *testing.T) {
	document := syntheticPDFDocument()
	ocrResponses := []string{"alpha", "beta"}
	ocrIdx := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			body := fmt.Sprintf(`{"pages":[{"markdown":%q}]}`, ocrResponses[ocrIdx])
			ocrIdx++
			return response(http.StatusOK, []byte(body)), nil
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(raw, &payload) != nil {
			t.Fatal("LLM payload")
		}
		var input string
		if json.Unmarshal(payload["input"], &input) != nil {
			t.Fatal("input field")
		}
		want := "## First\nalpha\n\n## Second\nbeta"
		if input != want {
			t.Fatalf("fan-in input:\n got %q\nwant %q", input, want)
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, `{"name":"Fan-in","nodes":[
		{"id":"a","name":"First","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"b","name":"Second","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"join","name":"Join","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID+`","inputNodeIds":["a","b"]}
	]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowProbeFanInHonorsInputNodeIdsOrder(t *testing.T) {
	document := syntheticPDFDocument()
	ocrResponses := []string{"alpha", "beta"}
	ocrIdx := 0
	var gotJoin string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			body := fmt.Sprintf(`{"pages":[{"markdown":%q}]}`, ocrResponses[ocrIdx])
			ocrIdx++
			return response(http.StatusOK, []byte(body)), nil
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(raw, &payload) != nil {
			t.Fatal("LLM payload")
		}
		if json.Unmarshal(payload["input"], &gotJoin) != nil {
			t.Fatal("input field")
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, `{"name":"Fan-in","nodes":[
		{"id":"a","name":"First","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"b","name":"Second","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"join","name":"Join","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID+`","inputNodeIds":["b","a"]}
	]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	want := "## Second\nbeta\n\n## First\nalpha"
	if gotJoin != want {
		t.Fatalf("fan-in input:\n got %q\nwant %q", gotJoin, want)
	}
}

func TestWorkflowProbeMultipleRootOCRNodesShareDocument(t *testing.T) {
	document := syntheticPDFDocument()
	foundryCalls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			foundryCalls++
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"x"}]}`)), nil
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, `{"name":"Multi-root","nodes":[
		{"id":"r1","name":"R1","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"r2","name":"R2","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"l","name":"L","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID+`","inputNodeIds":["r1","r2"]}
	]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK || foundryCalls != 2 {
		t.Fatalf("probe: %d calls=%d %s", rec.Code, foundryCalls, rec.Body.String())
	}
}

func TestWorkflowProbeIncompleteLLMContinuesDownstream(t *testing.T) {
	document := syntheticPDFDocument()
	incompleteBody := `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"partial"}]}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`
	llmCalls := 0
	var downstreamInput string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"ocr"}]}`)), nil
		}
		llmCalls++
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(raw, &payload) != nil {
			t.Fatal("LLM payload")
		}
		if llmCalls == 2 {
			if json.Unmarshal(payload["input"], &downstreamInput) != nil {
				t.Fatal("downstream input")
			}
		}
		if llmCalls == 1 {
			return response(http.StatusOK, []byte(incompleteBody)), nil
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P1", "one")
	promptID2, _ := createPrompt(t, h, "P2", "two")
	wfID := createWorkflow(t, h, `{"name":"Incomplete","nodes":[
		{"id":"o","name":"O","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"l1","name":"L1","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID+`","inputNodeIds":["o"]},
		{"id":"l2","name":"L2","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID2+`","inputNodeIds":["l1"]}
	]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			NodeID     string `json:"nodeId"`
			Status     string `json:"status"`
			StopReason string `json:"stopReason"`
			Text       string `json:"text"`
			Usage      *struct {
				InputTokens  *int64 `json:"inputTokens"`
				OutputTokens *int64 `json:"outputTokens"`
				TotalTokens  *int64 `json:"totalTokens"`
			} `json:"usage"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 3 {
		t.Fatal(err)
	}
	if got.Nodes[1].Status != "incomplete" || got.Nodes[1].Text != "partial" || got.Nodes[1].StopReason != "max_output_tokens" {
		t.Fatalf("incomplete node: %+v", got.Nodes[1])
	}
	if got.Nodes[1].Usage == nil || got.Nodes[1].Usage.TotalTokens == nil || *got.Nodes[1].Usage.TotalTokens != 15 {
		t.Fatalf("incomplete usage: %+v", got.Nodes[1].Usage)
	}
	if got.Nodes[2].Status != "completed" || llmCalls != 2 {
		t.Fatalf("downstream: %+v llmCalls=%d", got.Nodes[2], llmCalls)
	}
	if downstreamInput != "partial" {
		t.Fatalf("l2 input=%q", downstreamInput)
	}
}

func TestWorkflowProbeFailFastPreservesCompletedNodes(t *testing.T) {
	document := syntheticPDFDocument()
	llmCalls := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"ok"}]}`)), nil
		}
		llmCalls++
		if llmCalls == 1 {
			return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
		}
		if llmCalls == 2 {
			return response(http.StatusInternalServerError, []byte(`{"error":"fail"}`)), nil
		}
		t.Fatal("downstream node should not run")
		return nil, nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID1, _ := createPrompt(t, h, "P1", "body")
	promptID2, _ := createPrompt(t, h, "P2", "body")
	promptID3, _ := createPrompt(t, h, "P3", "body")
	wfID := createWorkflow(t, h, `{"name":"Fail-fast","nodes":[
		{"id":"o","name":"O","connectorId":"`+ocrID+`","modelId":"`+testFoundryModel+`","inputNodeIds":[]},
		{"id":"l1","name":"L1","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID1+`","inputNodeIds":["o"]},
		{"id":"l2","name":"L2","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID2+`","inputNodeIds":["l1"]},
		{"id":"l3","name":"L3","connectorId":"`+llmID+`","modelId":"`+testLLMModel+`","promptId":"`+promptID3+`","inputNodeIds":["l2"]}
	]}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			NodeID string `json:"nodeId"`
			Status string `json:"status"`
			Text   string `json:"text"`
			Error  string `json:"error"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 3 {
		t.Fatal(err)
	}
	if got.Nodes[0].Status != "completed" || got.Nodes[0].Text != "ok" {
		t.Fatalf("completed: %+v", got.Nodes[0])
	}
	if got.Nodes[1].Status != "completed" {
		t.Fatalf("l1: %+v", got.Nodes[1])
	}
	if got.Nodes[2].Status != "failed" || got.Nodes[2].Text != "" || got.Nodes[2].Error == "" {
		t.Fatalf("failed node: %+v", got.Nodes[2])
	}
	if llmCalls != 2 {
		t.Fatalf("llmCalls=%d", llmCalls)
	}
}

func TestWorkflowProbeDisabledModelFailsClosed(t *testing.T) {
	document := syntheticPDFDocument()
	transport := roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider should not be called")
		return nil, nil
	})
	h, pool := newHandlerWithPool(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	if _, err := pool.Exec(t.Context(), `UPDATE connector_models SET enabled = false WHERE model_id = $1`, testFoundryModel); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 1 {
		t.Fatal(err)
	}
	if got.Nodes[0].Status != "failed" || !strings.Contains(got.Nodes[0].Error, "not enabled") {
		t.Fatalf("failed closed: %+v", got.Nodes[0])
	}
}

func TestWorkflowProbeResolvesLatestPromptVersion(t *testing.T) {
	document := syntheticPDFDocument()
	const wantPrompt = "v2 content"
	var sawInstructions bool
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"t"}]}`)), nil
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(raw, &payload) != nil {
			t.Fatal("LLM payload")
		}
		var instructions string
		if json.Unmarshal(payload["instructions"], &instructions) == nil && instructions == wantPrompt {
			sawInstructions = true
		}
		if _, ok := payload["response_format"]; ok {
			t.Fatal("response_format present")
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "Versioned", "v1")
	_, v2 := createPromptVersion(t, h, promptID, "v2 content")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			NodeID        string `json:"nodeId"`
			PromptVersion *int   `json:"promptVersion"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 2 {
		t.Fatal(err)
	}
	if got.Nodes[1].PromptVersion == nil || *got.Nodes[1].PromptVersion != v2 {
		t.Fatalf("want latest version %d got %v", v2, got.Nodes[1].PromptVersion)
	}
	if !sawInstructions {
		t.Fatal("latest Prompt content was not sent verbatim as instructions")
	}
}

func TestWorkflowProbeDisabledLLMModelFailsClosed(t *testing.T) {
	document := syntheticPDFDocument()
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"t"}]}`)), nil
		}
		t.Fatal("LLM provider should not be called")
		return nil, nil
	})
	h, pool := newHandlerWithPool(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	if _, err := pool.Exec(t.Context(), `UPDATE connector_models SET enabled = false WHERE model_id = $1`, testLLMModel); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			NodeID string `json:"nodeId"`
			Status string `json:"status"`
			Error  string `json:"error"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 2 {
		t.Fatal(err)
	}
	if got.Nodes[0].Status != "completed" || got.Nodes[1].Status != "failed" || !strings.Contains(got.Nodes[1].Error, "not enabled") {
		t.Fatalf("nodes: %+v", got.Nodes)
	}
}

func TestWorkflowProbeMissingConnectorFailsFastOnLaterNode(t *testing.T) {
	document := syntheticPDFDocument()
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"t"}]}`)), nil
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h, pool := newHandlerWithPool(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	if _, err := pool.Exec(t.Context(), `DELETE FROM connectors WHERE id = $1`, llmID); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			Status string `json:"status"`
			Text   string `json:"text"`
			Error  string `json:"error"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 2 {
		t.Fatal(err)
	}
	if got.Nodes[0].Status != "completed" || got.Nodes[0].Text != "t" {
		t.Fatalf("ocr: %+v", got.Nodes[0])
	}
	if got.Nodes[1].Status != "failed" || got.Nodes[1].Error == "" {
		t.Fatalf("llm: %+v", got.Nodes[1])
	}
}

func TestWorkflowProbeRejectsInvalidDocumentUpload(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider should not run")
		return nil, nil
	}))
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/workflows/"+wfID+"/probe", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad content-type: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, []byte("not-a-pdf"), "application/pdf"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mime: %d %s", rec.Code, rec.Body.String())
	}
}

func TestWorkflowProbeMissingWorkflow404(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, nil), nil
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, "00000000-0000-4000-8000-000000000001", syntheticPDFDocument(), "application/pdf"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("404: %d %s", rec.Code, rec.Body.String())
	}
}

func createPromptVersion(t *testing.T, h http.Handler, promptID, content string) (string, int) {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"content": content})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/prompts/"+promptID+"/versions", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("version: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		LatestVersion *struct {
			Version int `json:"version"`
		} `json:"latestVersion"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.LatestVersion == nil {
		t.Fatalf("version response: %s", rec.Body.String())
	}
	return promptID, created.LatestVersion.Version
}

func TestWorkflowDisplaysAndConversion(t *testing.T) {
	calls := 0
	h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if strings.Contains(r.URL.Host, "ocr.example") {
			if calls == 1 {
				res := response(http.StatusAccepted, nil)
				res.Header.Set("Operation-Location", testOperationURL)
				return res, nil
			}
			return response(http.StatusOK, azureFixture(t, "succeeded.json")), nil
		}
		return response(http.StatusOK, []byte(strings.Replace(testLLMUsageBody, "extracted", `invoice: INV-042\nitems[1]{sku,qty}:\n  A,2`, 1))), nil
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), "POST", "/api/v1/workflows/check-toon", strings.NewReader(`{"good":"invoice: INV-042","bad":"items[3]: 1,2"}`)))
	if calls != 0 || rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"invalid":["bad"]}` {
		t.Fatalf("sample check: %d %s", calls, rec.Body)
	}
	ocr := createAzureConnector(t, h)
	llm := createOpenAIConnector(t, h)
	prompt, _ := createPrompt(t, h, "Invoice", "Extract TOON.")
	body := fmt.Sprintf(`{"name":"Display visibility","nodes":[
	 {"id":"visible","name":"Visible","operation":"display","displayId":2,"inputNodeIds":["convert"]},
	 {"id":"ocr","name":"OCR","connectorId":"%s","inputNodeIds":[]},
	 {"id":"llm","name":"LLM","connectorId":"%s","modelId":"%s","promptId":"%s","format":"toon","inputNodeIds":["ocr"]},
	 {"id":"convert","name":"Convert","operation":"toon-json","inputNodeIds":["llm"]},
	 {"id":"hidden","name":"Hidden","operation":"display","displayId":1,"inactive":true,"inputNodeIds":["llm"]},
	 {"id":"later","name":"Later conversion","operation":"toon-json","inputNodeIds":["llm"]}
	]}`, ocr, llm, testLLMModel, prompt)
	id := createWorkflow(t, h, body)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, azureFixture(t, "invoice.docx"), "application/vnd.openxmlformats-officedocument.wordprocessingml.document"))
	var result struct {
		Nodes []struct{ NodeID, Text, Status string }
	}
	wantOrder := []string{"ocr", "llm", "convert", "visible", "hidden", "later"}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Nodes) != len(wantOrder) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	for i, node := range result.Nodes {
		if node.NodeID != wantOrder[i] || node.Status != "completed" {
			t.Fatalf("unexpected node %d: %+v", i, node)
		}
		if node.NodeID != "visible" && node.Text != "" {
			t.Fatalf("unexpected text for node %s: %q", node.NodeID, node.Text)
		}
	}
	var compact bytes.Buffer
	if json.Compact(&compact, []byte(result.Nodes[3].Text)) != nil || compact.String() != `{"invoice":"INV-042","items":[{"qty":2,"sku":"A"}]}` {
		t.Fatal(rec.Body.String())
	}
}

func TestWorkflowConversionErrorIncludesParserReason(t *testing.T) {
	h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"x"}]}`)), nil
		}
		return response(http.StatusOK, []byte(strings.Replace(testLLMUsageBody, "extracted", `invoice: private-value\nitems[3]: 1,2`, 1))), nil
	}))
	ocr := createFoundryConnector(t, h)
	llm := createOpenAIConnector(t, h)
	prompt, _ := createPrompt(t, h, "Invoice", "Extract TOON.")
	body := fmt.Sprintf(`{"name":"Conversion","nodes":[
  {"id":"ocr","name":"OCR","connectorId":"%s","modelId":"%s","inputNodeIds":[]},
  {"id":"llm","name":"LLM","connectorId":"%s","modelId":"%s","promptId":"%s","format":"toon","inputNodeIds":["ocr"]},
  {"id":"convert","name":"Convert","operation":"toon-json","inputNodeIds":["llm"]},
  {"id":"display","name":"Output","operation":"display","displayId":1,"inputNodeIds":["convert"]}
 ]}`, ocr, testFoundryModel, llm, testLLMModel, prompt)
	id := createWorkflow(t, h, body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, syntheticPDFDocument(), "application/pdf"))
	var result struct {
		Nodes []struct{ Status, Error string }
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Nodes) != 3 || result.Nodes[2].Status != "failed" ||
		result.Nodes[2].Error != "Could not convert the TOON response to JSON.\nline 2: inline array declares 3 values but carries 2" || strings.Contains(rec.Body.String(), "private-value") {
		t.Fatalf("unexpected Probe failure: %d %s", rec.Code, rec.Body)
	}

	rec = probeWithNodeOutputs(t, h, id)
	var inspected struct {
		Nodes []struct{ Text, Error string }
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &inspected) != nil || len(inspected.Nodes) != 3 ||
		inspected.Nodes[0].Text != "x" || inspected.Nodes[1].Text != "invoice: private-value\nitems[3]: 1,2" ||
		inspected.Nodes[2].Error != result.Nodes[2].Error || inspected.Nodes[2].Text != "" {
		t.Fatalf("unexpected node outputs: %d %s", rec.Code, rec.Body)
	}
}

func TestWorkflowProbeDisplaysIncompleteTOONUnchanged(t *testing.T) {
	const partial = "items[3]: 1,2"
	h := newHandler(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(foundryOCRBody)), nil
		}
		body := fmt.Sprintf(`{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}]}`, partial)
		return response(http.StatusOK, []byte(body)), nil
	}))
	ocr := createFoundryConnector(t, h)
	llm := createOpenAIConnector(t, h)
	prompt, _ := createPrompt(t, h, "Invoice", "Extract TOON.")
	id := createWorkflow(t, h, fmt.Sprintf(`{"name":"Incomplete TOON","nodes":[
	 {"id":"ocr","name":"OCR","connectorId":"%s","modelId":"%s","inputNodeIds":[]},
	 {"id":"llm","name":"LLM","connectorId":"%s","modelId":"%s","promptId":"%s","format":"toon","inputNodeIds":["ocr"]},
	 {"id":"convert","name":"Convert","operation":"toon-json","inputNodeIds":["llm"]},
	 {"id":"display","name":"Output","operation":"display","displayId":1,"inputNodeIds":["convert"]},
	 {"id":"inactive","name":"Hidden","operation":"display","displayId":2,"inactive":true,"inputNodeIds":["convert"]}
	]}`, ocr, testFoundryModel, llm, testLLMModel, prompt))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, syntheticPDFDocument(), "application/pdf"))
	var result struct {
		Nodes []struct{ NodeID, Status, StopReason, Text string }
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Nodes) != 5 {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	for _, node := range result.Nodes[1:] {
		wantText := ""
		if node.NodeID == "display" {
			wantText = partial
		}
		if node.Status != "incomplete" || node.StopReason != "max_output_tokens" || node.Text != wantText {
			t.Fatalf("unexpected incomplete node: %+v", node)
		}
	}
	if result.Nodes[3].NodeID != "display" || result.Nodes[4].NodeID != "inactive" {
		t.Fatalf("missing Displays: %+v", result.Nodes)
	}
	rec = probeWithNodeOutputs(t, h, id)
	result.Nodes = nil
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || len(result.Nodes) != 5 ||
		result.Nodes[1].Text != partial || result.Nodes[2].Text != partial || result.Nodes[3].Text != partial ||
		result.Nodes[4].Text != "" {
		t.Fatalf("unexpected incomplete outputs: %d %s", rec.Code, rec.Body)
	}
}

func TestWorkflowProbeConnectorLookupFailureReturns503(t *testing.T) {
	h, pool := newHandlerWithPool(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("unexpected provider request to %s", r.URL.Host)
		return nil, nil
	}))
	ocr := createFoundryConnector(t, h)
	llm := createOpenAIConnector(t, h)
	prompt, _ := createPrompt(t, h, "Invoice", "Extract text.")
	id := createWorkflow(t, h, linearWorkflowBody(ocr, llm, prompt, testFoundryModel))

	// The Workflow still loads, but Connector resolution fails in this test's schema.
	if _, err := pool.Exec(t.Context(), "ALTER TABLE connectors RENAME TO unavailable_connectors"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, id, syntheticPDFDocument(), "application/pdf"))
	if rec.Code != http.StatusServiceUnavailable || strings.TrimSpace(rec.Body.String()) != `{"message":"Could not run the Workflow Probe."}` {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
}

func TestSavedWorkflowProbeUsesLinkedGraph(t *testing.T) {
	h, pool := newHandlerWithPool(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, []byte(foundryOCRBody)), nil
	}))
	graphID := createWorkflow(t, h, `{"name":"Base","nodes":[]}`)
	if _, err := pool.Exec(t.Context(), `INSERT INTO saved_workflows(id,name,graph_id) VALUES ('daily','Daily',$1)`, graphID); err != nil {
		t.Fatal(err)
	}
	probe := func() *httptest.ResponseRecorder {
		req := workflowProbeRequest(t, "daily", syntheticPDFDocument(), "application/pdf")
		req.URL.Path = "/api/v1/saved-workflows/daily/probe"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	ocrID := createFoundryConnector(t, h)
	nodes := `[{"id":"read","name":"Read","connectorId":"` + ocrID + `","modelId":"` + testFoundryModel + `","inputNodeIds":[]}]`
	if _, err := pool.Exec(t.Context(), `UPDATE workflows SET nodes_json=$1 WHERE id=$2`, nodes, graphID); err != nil {
		t.Fatal(err)
	}
	rec := probe()
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"workflowId":"daily"`) ||
		!strings.Contains(rec.Body.String(), `"nodeId":"read"`) || !strings.Contains(rec.Body.String(), `"text":"foundry text"`) {
		t.Fatalf("probe got %d %s", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM saved_workflows WHERE id='daily'`); err != nil {
		t.Fatal(err)
	}
	if rec := probe(); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted Workflow returned %d", rec.Code)
	}
}
