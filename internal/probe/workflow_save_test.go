package probe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type savedProbeRow struct {
	workflowName, documentName string
	graphNodes, results        []byte
	documentSize, durationMs   int64
	finishedAt                 time.Time
}

// savedProbeFixture saves Workflow "daily" whose Foundry OCR node feeds an active and an inactive Display.
func savedProbeFixture(t *testing.T, transport http.RoundTripper) (http.Handler, *pgxpool.Pool, string) {
	t.Helper()
	h, pool := newHandlerWithPool(t, transport)
	graphID := createWorkflow(t, h, `{"name":"Base","nodes":[]}`)
	ocrID := createFoundryConnector(t, h)
	nodes := `[{"id":"read","name":"Read","connectorId":"` + ocrID + `","modelId":"` + testFoundryModel + `","inputNodeIds":[],"extra":"kept"},
	 {"id":"show","name":"Show","operation":"display","displayId":1,"inputNodeIds":["read"]},
	 {"id":"hide","name":"Hide","operation":"display","displayId":2,"inactive":true,"inputNodeIds":["read"]}]`
	if _, err := pool.Exec(t.Context(), `UPDATE workflows SET nodes_json=$1 WHERE id=$2`, nodes, graphID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO saved_workflows(id,name,graph_id) VALUES ('daily','Daily',$1)`, graphID); err != nil {
		t.Fatal(err)
	}
	return h, pool, nodes
}

func savedProbeRequest(t *testing.T, filename string, document []byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="document"; filename="`+filename+`"`)
	header.Set("Content-Type", "application/pdf")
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
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/saved-workflows/daily/probe", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

type savedProbeResponse struct {
	Saved *bool             `json:"saved"`
	Nodes []json.RawMessage `json:"nodes"`
}

func runSavedProbe(t *testing.T, h http.Handler, req *http.Request, wantSaved bool) savedProbeResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var got savedProbeResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Saved == nil || *got.Saved != wantSaved || len(got.Nodes) == 0 {
		t.Fatalf("want saved=%v with results, got %d %s", wantSaved, rec.Code, rec.Body)
	}
	return got
}

func readSavedProbe(t *testing.T, pool *pgxpool.Pool) savedProbeRow {
	t.Helper()
	var row savedProbeRow
	err := pool.QueryRow(t.Context(), `SELECT workflow_name, graph_nodes, results, document_name, document_size, duration_ms, finished_at
	 FROM workflow_probes WHERE workflow_id='daily'`).
		Scan(&row.workflowName, &row.graphNodes, &row.results, &row.documentName, &row.documentSize, &row.durationMs, &row.finishedAt)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func ocrTransport(markdown func() string) http.RoundTripper {
	return roundTripFunc(func(*http.Request) (*http.Response, error) {
		body, err := json.Marshal(map[string]any{"pages": []any{map[string]string{"markdown": markdown()}}})
		return response(http.StatusOK, body), err
	})
}

func savedTexts(t *testing.T, results []byte) (texts []string) {
	t.Helper()
	var nodes []struct{ Text string }
	if err := json.Unmarshal(results, &nodes); err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		texts = append(texts, node.Text)
	}
	return texts
}

func TestSavedProbeKeepsOutputsGraphAndDocumentDetails(t *testing.T) {
	h, pool, nodes := savedProbeFixture(t, ocrTransport(func() string {
		time.Sleep(20 * time.Millisecond)
		return "extracted"
	}))
	before := time.Now().Add(-time.Second)
	got := runSavedProbe(t, h, savedProbeRequest(t, `scans/old\invoice.pdf`, syntheticPDFDocument()), true)

	// Goldfin-Node-Outputs is omitted: the response hides node outputs, the row does not.
	responseNodes, err := json.Marshal(got.Nodes)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"", "extracted", ""}; !reflect.DeepEqual(savedTexts(t, responseNodes), want) {
		t.Fatalf("response outputs: %s", responseNodes)
	}
	row := readSavedProbe(t, pool)
	if want := []string{"extracted", "extracted", ""}; !reflect.DeepEqual(savedTexts(t, row.results), want) {
		t.Fatalf("saved outputs: %s", row.results)
	}
	var savedGraph, loadedGraph any
	if json.Unmarshal(row.graphNodes, &savedGraph) != nil || json.Unmarshal([]byte(nodes), &loadedGraph) != nil || !reflect.DeepEqual(savedGraph, loadedGraph) {
		t.Fatalf("saved graph: %s", row.graphNodes)
	}
	if row.workflowName != "Daily" || row.documentName != "invoice.pdf" || row.documentSize != int64(len(syntheticPDFDocument())) {
		t.Fatalf("saved row: %+v", row)
	}
	if row.durationMs < 20 || row.durationMs > time.Since(before).Milliseconds() || row.finishedAt.Before(before) || row.finishedAt.After(time.Now()) {
		t.Fatalf("saved timing: %d %s", row.durationMs, row.finishedAt)
	}
}

func TestSavedProbeBlanksInactiveDisplayOfCutOffAnswer(t *testing.T) {
	h, pool, _ := savedProbeFixture(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, []byte(`{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"partial"}]}]}`)), nil
	}))
	llmID := createOpenAIConnector(t, h)
	promptID, _ := createPrompt(t, h, "Extract", "Extract fields.")
	nodes := `[{"id":"llm","name":"LLM","connectorId":"` + llmID + `","modelId":"` + testLLMModel + `","promptId":"` + promptID + `","inputNodeIds":[]},
	 {"id":"hide","name":"Hide","operation":"display","displayId":1,"inactive":true,"inputNodeIds":["llm"]}]`
	if _, err := pool.Exec(t.Context(), `UPDATE workflows SET nodes_json=$1`, nodes); err != nil {
		t.Fatal(err)
	}
	runSavedProbe(t, h, savedProbeRequest(t, "invoice.pdf", syntheticPDFDocument()), true)
	row := readSavedProbe(t, pool)
	if want := []string{"partial", ""}; !reflect.DeepEqual(savedTexts(t, row.results), want) {
		t.Fatalf("saved outputs: %s", row.results)
	}
}

func TestSavedProbeWithFailedNodeReplacesPrevious(t *testing.T) {
	var fail atomic.Bool
	h, pool, _ := savedProbeFixture(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
		if fail.Load() {
			return response(http.StatusInternalServerError, nil), nil
		}
		return response(http.StatusOK, []byte(foundryOCRBody)), nil
	}))
	runSavedProbe(t, h, savedProbeRequest(t, "first.pdf", syntheticPDFDocument()), true)
	fail.Store(true)
	runSavedProbe(t, h, savedProbeRequest(t, "second.pdf", syntheticPDFDocument()), true)
	row := readSavedProbe(t, pool)
	if row.documentName != "second.pdf" || !strings.Contains(string(row.results), `"failed"`) || strings.Contains(string(row.results), "foundry text") {
		t.Fatalf("saved row: %s %s", row.documentName, row.results)
	}
}

func TestSavedProbeStoppedOrRejectedKeepsPrevious(t *testing.T) {
	logs := captureLogs(t)
	var stop atomic.Pointer[context.CancelFunc]
	h, pool, _ := savedProbeFixture(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if cancel := stop.Load(); cancel != nil {
			(*cancel)()
			return nil, context.Canceled
		}
		return response(http.StatusOK, []byte(foundryOCRBody)), nil
	}))
	runSavedProbe(t, h, savedProbeRequest(t, "first.pdf", syntheticPDFDocument()), true)
	want := readSavedProbe(t, pool)

	rejected := httptest.NewRecorder()
	h.ServeHTTP(rejected, savedProbeRequest(t, "empty.pdf", nil))
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("rejected probe: %d %s", rejected.Code, rejected.Body)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop.Store(&cancel)
	runSavedProbe(t, h, savedProbeRequest(t, "stopped.pdf", syntheticPDFDocument()).WithContext(ctx), false)

	if got := readSavedProbe(t, pool); !reflect.DeepEqual(got, want) {
		t.Fatalf("previous row changed: %+v", got)
	}
	if logs.Len() != 0 {
		t.Fatalf("a stopped Probe must not attempt a write: %s", logs)
	}
}

func TestSavedProbeWriteFailureStillReturnsResults(t *testing.T) {
	for name, sqlstate := range map[string]string{"Workflow deleted mid-Probe": "23503", "NUL in extracted text": "22P05"} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			var pool *pgxpool.Pool
			h, pool, _ := savedProbeFixture(t, ocrTransport(func() string {
				if sqlstate == "22P05" {
					return "private-text\x00"
				}
				if _, err := pool.Exec(t.Context(), `DELETE FROM saved_workflows WHERE id='daily'`); err != nil {
					t.Error(err)
				}
				return "private-text"
			}))
			req := savedProbeRequest(t, "private-name.pdf", syntheticPDFDocument())
			req.Header.Set("Goldfin-Node-Outputs", "true")
			got := runSavedProbe(t, h, req, false)
			if !strings.Contains(string(got.Nodes[0]), "private-text") {
				t.Fatalf("results lost: %s", got.Nodes[0])
			}
			line := logs.String()
			if !strings.Contains(line, "daily") || !strings.Contains(line, "sqlstate="+sqlstate) ||
				strings.Contains(line, "private-") || strings.Contains(line, testFoundryCredential) {
				t.Fatalf("unexpected log: %s", line)
			}
		})
	}
}

func TestSavedProbeLastToFinishIsKept(t *testing.T) {
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	h, pool, _ := savedProbeFixture(t, ocrTransport(func() string {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			return "slow"
		}
		return "quick"
	}))
	slowRequest := savedProbeRequest(t, "slow.pdf", syntheticPDFDocument())
	slow := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(slow, slowRequest)
	}()
	<-started
	runSavedProbe(t, h, savedProbeRequest(t, "quick.pdf", syntheticPDFDocument()), true)
	close(release)
	<-done
	if row := readSavedProbe(t, pool); row.documentName != "slow.pdf" || !strings.Contains(string(row.results), "slow") {
		t.Fatalf("saved row: %s %s", row.documentName, row.results)
	}
}

func TestNodeGraphProbeSavesNothing(t *testing.T) {
	h, pool, _ := savedProbeFixture(t, ocrTransport(func() string { return "extracted" }))
	var graphID string
	if err := pool.QueryRow(t.Context(), `SELECT graph_id FROM saved_workflows WHERE id='daily'`).Scan(&graphID); err != nil {
		t.Fatal(err)
	}
	rec := probeWithNodeOutputs(t, h, graphID)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"saved"`) {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body)
	}
	var rows int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM workflow_probes`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("saved %d rows, err=%v", rows, err)
	}
}

func TestSavedProbeKeepsNoDocumentBytesOrCredential(t *testing.T) {
	logs := captureLogs(t)
	h, pool, _ := savedProbeFixture(t, ocrTransport(func() string { return "extracted" }))
	runSavedProbe(t, h, savedProbeRequest(t, "invoice.pdf", syntheticPDFDocument()), true)
	var stored string
	if err := pool.QueryRow(t.Context(), `SELECT row_to_json(p)::text FROM workflow_probes p`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{testFoundryCredential, "synthetic fixture body", "JVBERi0"} {
		if strings.Contains(stored, secret) || strings.Contains(logs.String(), secret) {
			t.Fatalf("%q reached the table or logs: %s %s", secret, stored, logs)
		}
	}
}
