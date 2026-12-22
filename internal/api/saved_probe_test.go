package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestGetSavedProbe(t *testing.T) {
	h, pool, _ := newAPI(t)
	get := func(path string, status int) string {
		t.Helper()
		rec := request(t, h, http.MethodGet, path, "")
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET %s got %d %q, want %d: %s", path, rec.Code, rec.Header().Get("Cache-Control"), status, rec.Body.String())
		}
		return strings.TrimSpace(rec.Body.String())
	}
	create := func(path, body string) string {
		t.Helper()
		var item struct{ ID string }
		rec := request(t, h, http.MethodPost, path, body)
		if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil || rec.Code != http.StatusCreated {
			t.Fatalf("POST %s got %d: %s %v", path, rec.Code, rec.Body.String(), err)
		}
		return item.ID
	}
	ocr, llm, prompt := seedOCRAndLLM(t, h)
	graph := create("/api/v1/workflows", validWorkflowBody(ocr, llm, prompt))
	saved := create(library, `{"name":"Daily","graphId":"`+graph+`"}`)
	probe := library + "/" + saved + "/probe"

	if got := get(library+"/missing/probe", 404); got != `{"message":"Workflow not found."}` {
		t.Fatal(got)
	}
	if got := get(probe, 200); got != `{"probe":null}` {
		t.Fatal(got)
	}
	// The Probe POST shares the path with the GET; an empty body is refused by the Probe handler, not the mux.
	if rec := request(t, h, http.MethodPost, probe, ""); rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
		t.Fatalf("POST %s got %d", probe, rec.Code)
	}

	if _, err := pool.Exec(t.Context(), `
		INSERT INTO workflow_probes (workflow_id, workflow_name, graph_nodes, results, document_name, document_size, duration_ms, finished_at)
		SELECT $1, 'Daily as run', nodes_json, '[{"nodeId":"ocr","status":"completed"}]', 'invoice.pdf', 12345, 4200, '2026-12-22T15:00:00Z'
		FROM workflows WHERE id = $2`, saved, graph); err != nil {
		t.Fatal(err)
	}
	var got struct{ Probe map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(get(probe, 200)), &got); err != nil {
		t.Fatal(err)
	}
	var current map[string]json.RawMessage
	if err := json.Unmarshal([]byte(get(library+"/"+saved, 200)), &current); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"workflowId":   `"` + saved + `"`,
		"workflowName": `"Daily as run"`,
		"graphNodes":   string(current["nodes"]),
		"nodes":        `[{"nodeId":"ocr","status":"completed"}]`,
		"documentName": `"invoice.pdf"`,
		"documentSize": `12345`,
		"durationMs":   `4200`,
		"finishedAt":   `"2026-12-22T15:00:00Z"`,
	}
	if len(got.Probe) != len(want) {
		t.Fatalf("fields %v", got.Probe)
	}
	for field, value := range want {
		if string(got.Probe[field]) != value {
			t.Errorf("%s = %s, want %s", field, got.Probe[field], value)
		}
	}

	if _, err := pool.Exec(t.Context(), `DROP TABLE workflow_probes`); err != nil {
		t.Fatal(err)
	}
	if got := get(probe, 503); got != `{"message":"The Workflow library is unavailable. Try again."}` {
		t.Fatal(got)
	}
}
