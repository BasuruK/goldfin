package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const library = "/api/v1/saved-workflows"

type savedWorkflow struct {
	workflowItem
	GraphID   string `json:"graphId"`
	GraphName string `json:"graphName"`
}

func TestSavedWorkflowLibrary(t *testing.T) {
	h, _, _ := newAPI(t)
	call := func(method, path, body string, status int) []byte {
		t.Helper()
		rec := request(t, h, method, path, body)
		if rec.Code != status {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	graph := workflowItem{}
	if err := json.Unmarshal(call("POST", "/api/v1/workflows", `{"name":"Base","nodes":[]}`, 201), &graph); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/workflows/" + graph.ID
	if got := strings.TrimSpace(string(call("GET", library, "", 200))); got != `{"workflows":[]}` {
		t.Fatal(got)
	}
	var saved savedWorkflow
	body := `{"name":" Daily ","graphId":"` + graph.ID + `"}`
	if err := json.Unmarshal(call("POST", library, body, 201), &saved); err != nil ||
		saved.ID == "" || saved.ID == graph.ID || saved.Name != "Daily" ||
		saved.GraphID != graph.ID || saved.GraphName != "Base" || len(saved.Nodes) != 0 || saved.CreatedAt == "" || saved.UpdatedAt == "" {
		t.Fatalf("created %+v: %v", saved, err)
	}
	item := library + "/" + saved.ID
	if !strings.Contains(string(call("DELETE", path, "", 409)), "Node Graph") {
		t.Fatal("missing linked graph explanation")
	}
	ocr, llm, prompt := seedOCRAndLLM(t, h)
	call("PUT", path, validWorkflowBody(ocr, llm, prompt), 200)
	var list struct {
		Workflows []savedWorkflow `json:"workflows"`
	}
	if err := json.Unmarshal(call("GET", library, "", 200), &list); err != nil || len(list.Workflows) != 1 {
		t.Fatal("expected one saved Workflow", err)
	}
	current := list.Workflows[0]
	if current.ID != saved.ID || current.Name != "Daily" || current.GraphName != "Invoices" || len(current.Nodes) != 2 || current.Nodes[1].PromptID != prompt {
		t.Fatalf("stale link: %+v", current)
	}
	call("PATCH", item, `{"name":"Monthly","color":"#abc123"}`, 200)
	var got savedWorkflow
	if err := json.Unmarshal(call("GET", item, "", 200), &got); err != nil ||
		got.Name != "Monthly" || got.Color != "#abc123" || got.GraphName != "Invoices" || got.GraphID != graph.ID {
		t.Fatalf("updated: %+v %v", got, err)
	}
	call("PATCH", item, `{"graphId":"other"}`, 400)
	call("DELETE", item, "", 204)
	call("GET", item, "", 404)
	call("PATCH", item, `{"name":"Lost"}`, 404)
	call("DELETE", item, "", 404)
	call("GET", path, "", 200)
	call("DELETE", path, "", 204)
	call("POST", library, body, 404)
}

func TestSavedWorkflowRejectsInvalidDefinition(t *testing.T) {
	h, _, _ := newAPI(t)
	for _, body := range []string{
		`{}`,
		`{"name":"Daily"}`,
		`{"graphId":"a","name":" "}`,
		`{"name":"Daily","graphId":" "}`,
		`{"name":"Daily","graphId":"a","nodes":[]}`,
		`{"name":"Daily","graphId":"a","graphId":"b"}`,
		`{"name":"Daily","graphId":"a"}{}`,
		`{"name":"Daily","graphId":"a\u0000"}`,
	} {
		if rec := request(t, h, http.MethodPost, library, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d", body, rec.Code)
		}
	}
}
