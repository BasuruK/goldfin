package probe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/blobstore"
	"github.com/BasuruK/goldfin/internal/handler"
	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestResolveWorkflowIgnoresConnectorEditsDuringExecution edits the downstream LLM while OCR is paused.
func TestResolveWorkflowIgnoresConnectorEditsDuringExecution(t *testing.T) {
	document := syntheticPDFDocument()
	const wantPrompt = "snapshot prompt v1"
	const editedPrompt = "must not see this"
	wantLLMHost := "llm.example.test"
	const editedLLMBase = "https://llm-edited.example.test/v1"
	var ocrPaused atomic.Bool
	ocrReady := make(chan struct{})
	releaseOCR := make(chan struct{})
	var sawLLMHost atomic.Value
	var sawInstructions atomic.Value
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			if ocrPaused.CompareAndSwap(false, true) {
				close(ocrReady)
				<-releaseOCR
			}
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"ocr ok"}]}`)), nil
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		var payload map[string]json.RawMessage
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, err
		}
		var instructions string
		_ = json.Unmarshal(payload["instructions"], &instructions)
		sawLLMHost.Store(r.URL.Host)
		sawInstructions.Store(instructions)
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h, pool := newHandlerWithPool(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "Snap", wantPrompt)
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
		done <- rec
	}()
	select {
	case <-ocrReady:
	case rec := <-done:
		t.Fatalf("probe stopped before OCR: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(t.Context(), `UPDATE connectors SET base_url = $1 WHERE id = $2`, editedLLMBase, llmID); err != nil {
		t.Fatal(err)
	}
	createPromptVersion(t, h, promptID, editedPrompt)
	close(releaseOCR)
	rec := <-done
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	host, _ := sawLLMHost.Load().(string)
	if host != wantLLMHost {
		t.Fatalf("LLM host %q, want snapshot %q", host, wantLLMHost)
	}
	instructions, _ := sawInstructions.Load().(string)
	if instructions != wantPrompt {
		t.Fatalf("instructions %q, want snapshot %q", instructions, wantPrompt)
	}
	if !strings.Contains(rec.Body.String(), `"promptVersion":1,`) {
		t.Fatalf("want the snapshot's promptVersion 1: %s", rec.Body.String())
	}
}

func TestResolveWorkflowEmptyPromptIDFailsLLMNode(t *testing.T) {
	document := syntheticPDFDocument()
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"t"}]}`)), nil
		}
		t.Fatal("LLM must not run when promptId is empty")
		return nil, nil
	})
	h, pool := newHandlerWithPool(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "Unused", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	nodes := `[{"id":"ocr","name":"Scan","connectorId":"` + ocrID + `","modelId":"` + testFoundryModel + `","inputNodeIds":[]},
		{"id":"llm","name":"Extract","connectorId":"` + llmID + `","modelId":"` + testLLMModel + `","promptId":"","inputNodeIds":["ocr"]}]`
	if _, err := pool.Exec(t.Context(), `UPDATE workflows SET nodes_json=$1 WHERE id=$2`, nodes, wfID); err != nil {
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
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 2 {
		t.Fatal(err)
	}
	if got.Nodes[1].Status != "failed" {
		t.Fatalf("llm: %+v", got.Nodes[1])
	}
}

func TestResolveWorkflowDeletedPromptFailsAtLLMNode(t *testing.T) {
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
	promptID, _ := createPrompt(t, h, "Gone", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	if _, err := pool.Exec(t.Context(), `DELETE FROM prompt_versions WHERE prompt_id = $1`, promptID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM prompts WHERE id = $1`, promptID); err != nil {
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
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 2 {
		t.Fatal(err)
	}
	if got.Nodes[0].Status != "completed" || got.Nodes[1].Status != "failed" {
		t.Fatalf("nodes: %+v", got.Nodes)
	}
}

func TestResolveWorkflowDoesNotLogDecryptedCredentials(t *testing.T) {
	document := syntheticPDFDocument()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if foundryHost(r) {
			return response(http.StatusOK, []byte(`{"pages":[{"markdown":"t"}]}`)), nil
		}
		if strings.Contains(r.Header.Get("Authorization"), testLLMCredential) {
			return response(http.StatusBadGateway, []byte(`{"error":"down"}`)), nil
		}
		return response(http.StatusOK, []byte(testLLMSuccessBody)), nil
	})
	h := newHandler(t, transport)
	ocrID := createFoundryConnector(t, h)
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, llmID, promptID, testFoundryModel))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, workflowProbeRequest(t, wfID, document, "application/pdf"))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Nodes []struct {
			Status string `json:"status"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Nodes) != 2 || got.Nodes[1].Status != "failed" {
		t.Fatalf("the LLM node must have failed: %v %s", err, rec.Body.String())
	}
	for _, secret := range []string{testFoundryCredential, testLLMCredential} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("logs leaked credential %q", secret)
		}
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("response leaked credential %q", secret)
		}
	}
}

// deadlineTracer records how long the OCR Connector lookup was given.
type deadlineTracer struct{ ocrLeft atomic.Int64 }

func (d *deadlineTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if deadline, ok := ctx.Deadline(); ok && strings.Contains(q.SQL, "api_version") && strings.Contains(q.SQL, "credential_ciphertext") {
		d.ocrLeft.Store(int64(time.Until(deadline)))
	}
	return ctx
}

func (*deadlineTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestResolveWorkflowGivesOCRItsProcessingBudget(t *testing.T) {
	h, pool := newHandlerWithPool(t, ocrTransport(func() string { return "t" }))
	ocrID := createFoundryConnector(t, h)
	promptID, _ := createPrompt(t, h, "P", "body")
	wfID := createWorkflow(t, h, linearWorkflowBody(ocrID, createOpenAIConnector(t, h), promptID, testFoundryModel))
	tracer := &deadlineTracer{}
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = tracer
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h = handler.New(traced, box, &blobstore.Fake{}, ocrTransport(func() string { return "t" }))
	h.ServeHTTP(httptest.NewRecorder(), workflowProbeRequest(t, wfID, syntheticPDFDocument(), "application/pdf"))
	if left := time.Duration(tracer.ocrLeft.Load()); left < azureocr.ProcessingBudget-time.Minute {
		t.Fatalf("OCR Connector lookup had %s, want about %s", left, azureocr.ProcessingBudget)
	}
}
