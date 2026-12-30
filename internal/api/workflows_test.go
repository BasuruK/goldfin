package api_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type wfNode struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ConnectorID  string   `json:"connectorId"`
	ModelID      string   `json:"modelId,omitempty"`
	PromptID     string   `json:"promptId,omitempty"`
	InputNodeIDs []string `json:"inputNodeIds"`
	Position     *struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"position"`
}

type workflowItem struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Color     string   `json:"color"`
	Nodes     []wfNode `json:"nodes"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

func seedOCRAndLLM(t *testing.T, handler http.Handler) (ocrID, llmID, promptID string) {
	t.Helper()
	ocr := request(t, handler, http.MethodPost, "/api/v1/connectors", `{
		"name":"OCR","providerType":"azure_document_intelligence",
		"baseUrl":"https://ocr.example.cognitiveservices.azure.com",
		"credential":"secret","credentialLabel":"key"
	}`)
	var ocrConn connector
	if err := json.Unmarshal(ocr.Body.Bytes(), &ocrConn); err != nil {
		t.Fatal(err)
	}
	llm := request(t, handler, http.MethodPost, "/api/v1/connectors", `{
		"name":"LLM","providerType":"openai",
		"baseUrl":"https://api.openai.com/v1",
		"credential":"secret","credentialLabel":"key",
		"llmApiMode":"responses",
		"models":[{"id":"gpt-4o","enabled":true}]
	}`)
	var llmConn connector
	if err := json.Unmarshal(llm.Body.Bytes(), &llmConn); err != nil {
		t.Fatal(err)
	}
	promptResp := request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"Extract","content":"body"}`)
	var saved prompt
	if err := json.Unmarshal(promptResp.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	return ocrConn.ID, llmConn.ID, saved.ID
}

func validWorkflowBody(ocrID, llmID, promptID string) string {
	return `{
		"name":" Invoices ",
		"nodes":[
			{"id":"n1","name":"OCR","connectorId":"` + ocrID + `","inputNodeIds":[]},
			{"id":"n2","name":"Extract","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":["n1"]}
		]
	}`
}

func TestAPICreatesWorkflow(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", validWorkflowBody(ocrID, llmID, promptID))
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var got workflowItem
	if err := json.Unmarshal(created.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.Name != "Invoices" || len(got.Nodes) != 2 {
		t.Fatalf("created: %+v", got)
	}
	if got.Nodes[0].InputNodeIDs == nil {
		t.Fatal("inputNodeIds must not be null in API response")
	}
}

func TestAPIRenamesWorkflowWithoutReplacingNodes(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	body := strings.Replace(validWorkflowBody(ocrID, llmID, promptID), `"inputNodeIds":[]`, `"inputNodeIds":[],"position":{"x":25,"y":90}`, 1)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", body)
	var before workflowItem
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &before) != nil {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	path := "/api/v1/workflows/" + before.ID
	renamed := request(t, handler, http.MethodPatch, path, `{"name":"  Paid invoices  "}`)
	var after workflowItem
	if renamed.Code != http.StatusOK || json.Unmarshal(renamed.Body.Bytes(), &after) != nil {
		t.Fatalf("rename: %d %s", renamed.Code, renamed.Body.String())
	}
	if after.ID != before.ID || after.Name != "Paid invoices" || !reflect.DeepEqual(after.Nodes, before.Nodes) {
		t.Fatalf("rename changed more than the name: before=%+v after=%+v", before, after)
	}

	invalid := request(t, handler, http.MethodPatch, path, `{"name":"Discard","nodes":[]}`)
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("rename with nodes: %d %s", invalid.Code, invalid.Body.String())
	}
	saved := request(t, handler, http.MethodGet, path, "")
	var reloaded workflowItem
	if saved.Code != http.StatusOK || json.Unmarshal(saved.Body.Bytes(), &reloaded) != nil || !reflect.DeepEqual(after, reloaded) {
		t.Fatalf("reload: %d %s", saved.Code, saved.Body.String())
	}
}

func TestAPIRecolorsWorkflowWithoutRenaming(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", validWorkflowBody(ocrID, llmID, promptID))
	var before workflowItem
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &before) != nil || before.Color != "" {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	path := "/api/v1/workflows/" + before.ID
	recolored := request(t, handler, http.MethodPatch, path, `{"color":"#7a3fc0"}`)
	var after workflowItem
	if recolored.Code != http.StatusOK || json.Unmarshal(recolored.Body.Bytes(), &after) != nil {
		t.Fatalf("recolor: %d %s", recolored.Code, recolored.Body.String())
	}
	if after.Color != "#7a3fc0" || after.Name != before.Name || !reflect.DeepEqual(after.Nodes, before.Nodes) {
		t.Fatalf("recolor changed more than the color: before=%+v after=%+v", before, after)
	}
	for _, body := range []string{`{"color":"pink"}`, `{"color":"#FFF"}`, `{"color":"#7A3FC0"}`, `{"color":""}`, `{}`} {
		if got := request(t, handler, http.MethodPatch, path, body); got.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", body, got.Code, got.Body.String())
		}
	}
	renamed := request(t, handler, http.MethodPatch, path, `{"name":"Kept color"}`)
	if renamed.Code != http.StatusOK || !strings.Contains(renamed.Body.String(), `"color":"#7a3fc0"`) {
		t.Fatalf("rename dropped the color: %d %s", renamed.Code, renamed.Body.String())
	}
}

func TestAPICreatesWorkflowWithOmittedInputNodeIds(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	body := `{"name":"W","nodes":[
		{"id":"n1","name":"OCR","connectorId":"` + ocrID + `"},
		{"id":"n2","name":"Extract","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":["n1"]}
	]}`
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	if !strings.Contains(created.Body.String(), `"inputNodeIds":[]`) {
		t.Fatalf("want empty array for OCR node: %s", created.Body.String())
	}
}

func TestAPICreatesWorkflowNormalizesPaddedFields(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	body := `{"name":" Padded ","nodes":[
		{"id":" n1 ","name":" OCR ","connectorId":" ` + ocrID + ` "},
		{"id":"n2","name":"Extract","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":[" n1 "]}
	]}`
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var got workflowItem
	if err := json.Unmarshal(created.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Padded" || got.Nodes[0].ID != "n1" || got.Nodes[0].ConnectorID != ocrID {
		t.Fatalf("normalized: %+v", got)
	}
}

func TestAPIListsAndGetsWorkflow(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", validWorkflowBody(ocrID, llmID, promptID))
	var first workflowItem
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	listed := request(t, handler, http.MethodGet, "/api/v1/workflows", "")
	var list struct {
		Workflows []workflowItem `json:"workflows"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil || listed.Code != http.StatusOK || len(list.Workflows) != 1 {
		t.Fatalf("list: %d %s", listed.Code, listed.Body.String())
	}
	got := request(t, handler, http.MethodGet, "/api/v1/workflows/"+first.ID, "")
	var one workflowItem
	if err := json.Unmarshal(got.Body.Bytes(), &one); err != nil || got.Code != http.StatusOK || one.ID != first.ID {
		t.Fatalf("get: %d %s", got.Code, got.Body.String())
	}
}

func TestAPIUpdatesAndDeletesWorkflow(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", validWorkflowBody(ocrID, llmID, promptID))
	var first workflowItem
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	updated := request(t, handler, http.MethodPut, "/api/v1/workflows/"+first.ID, `{
		"name":"Receipts",
		"nodes":[
			{"id":"n1","name":"OCR","connectorId":"`+ocrID+`"},
			{"id":"n2","name":"Extract","connectorId":"`+llmID+`","modelId":"gpt-4o","promptId":"`+promptID+`","inputNodeIds":["n1"]}
		]
	}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("update: %d %s", updated.Code, updated.Body.String())
	}
	var saved workflowItem
	if err := json.Unmarshal(updated.Body.Bytes(), &saved); err != nil || saved.Name != "Receipts" {
		t.Fatalf("updated: %+v", saved)
	}
	deleted := request(t, handler, http.MethodDelete, "/api/v1/workflows/"+first.ID, "")
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
	}
	missing := request(t, handler, http.MethodGet, "/api/v1/workflows/"+first.ID, "")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("after delete: %d", missing.Code)
	}
}

func TestAPIRejectsInvalidWorkflow(t *testing.T) {
	handler, pool, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	cases := []struct {
		name string
		body string
	}{
		{"empty_name", `{"name":"  ","nodes":[{"id":"n1","name":"OCR","connectorId":"` + ocrID + `"}]}`},
		{"cycle", `{"name":"W","nodes":[
			{"id":"a","name":"A","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":["b"]},
			{"id":"b","name":"B","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":["a"]}
		]}`},
		{"ocr_with_inputs", `{"name":"W","nodes":[
			{"id":"a","name":"A","connectorId":"` + ocrID + `","inputNodeIds":["b"]},
			{"id":"b","name":"B","connectorId":"` + ocrID + `"}
		]}`},
		{"llm_without_inputs", `{"name":"W","nodes":[
			{"id":"a","name":"LLM","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":[]}
		]}`},
		{"missing_connector", `{"name":"W","nodes":[{"id":"n1","name":"OCR","connectorId":"missing"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, handler, http.MethodPost, "/api/v1/workflows", tc.body)
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusBadRequest || got["message"] != "Invalid Workflow." {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
		})
	}
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM workflows").Scan(&n); err != nil || n != 0 {
		t.Fatalf("invalid inserts: %d err=%v", n, err)
	}
}

func TestAPIWorkflowNotFound(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	putBody := validWorkflowBody(ocrID, llmID, promptID)
	for _, tc := range []struct {
		method string
		body   string
	}{
		{http.MethodGet, ""},
		{http.MethodPut, putBody},
		{http.MethodDelete, ""},
	} {
		rec := request(t, handler, tc.method, "/api/v1/workflows/missing-id", tc.body)
		if tc.method == http.MethodDelete {
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: %d", tc.method, rec.Code)
			}
			continue
		}
		var got map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusNotFound || got["message"] != "Workflow not found." {
			t.Fatalf("%s: %d %s", tc.method, rec.Code, rec.Body.String())
		}
	}
}

func TestAPIPutRejectsInvalidBodyBeforeNotFound(t *testing.T) {
	handler, _, _ := newAPI(t)
	rec := request(t, handler, http.MethodPut, "/api/v1/workflows/missing", `{"name":"  ","nodes":[]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Invalid Workflow.") {
		t.Fatalf("put invalid before 404: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAPIPutEmptyGraphOnMissingWorkflowIsNotFound(t *testing.T) {
	handler, _, _ := newAPI(t)
	rec := request(t, handler, http.MethodPut, "/api/v1/workflows/missing", `{"name":"W","nodes":[]}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("put empty graph on missing id: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAPICreatesEmptyWorkflow(t *testing.T) {
	handler, _, _ := newAPI(t)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", `{"name":"Empty","nodes":[]}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create empty: %d %s", created.Code, created.Body.String())
	}
	if !strings.Contains(created.Body.String(), `"nodes":[]`) {
		t.Fatalf("empty nodes must be an array: %s", created.Body.String())
	}
}

func TestAPIRoundTripsNodePositions(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	body := `{"name":"Positioned","nodes":[
		{"id":"n1","name":"OCR","connectorId":"` + ocrID + `","position":{"x":40,"y":120}},
		{"id":"n2","name":"Extract","connectorId":"` + llmID + `","modelId":"gpt-4o","promptId":"` + promptID + `","inputNodeIds":["n1"],"position":{"x":320.5,"y":-8}}
	]}`
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var saved workflowItem
	if err := json.Unmarshal(created.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Nodes[0].Position == nil || saved.Nodes[0].Position.X != 40 || saved.Nodes[0].Position.Y != 120 {
		t.Fatalf("first position: %+v", saved.Nodes[0].Position)
	}
	if saved.Nodes[1].Position == nil || saved.Nodes[1].Position.X != 320.5 || saved.Nodes[1].Position.Y != -8 {
		t.Fatalf("second position: %+v", saved.Nodes[1].Position)
	}
	loaded := request(t, handler, http.MethodGet, "/api/v1/workflows/"+saved.ID, "")
	var got workflowItem
	if err := json.Unmarshal(loaded.Body.Bytes(), &got); err != nil || loaded.Code != http.StatusOK {
		t.Fatalf("get: %d %s", loaded.Code, loaded.Body.String())
	}
	if got.Nodes[1].Position == nil || got.Nodes[1].Position.X != 320.5 || got.Nodes[1].Position.Y != -8 {
		t.Fatalf("loaded position: %+v", got.Nodes[1].Position)
	}
	updated := request(t, handler, http.MethodPut, "/api/v1/workflows/"+saved.ID, body)
	var afterPut workflowItem
	if err := json.Unmarshal(updated.Body.Bytes(), &afterPut); err != nil || updated.Code != http.StatusOK {
		t.Fatalf("put: %d %s", updated.Code, updated.Body.String())
	}
	if afterPut.Nodes[0].Position == nil || afterPut.Nodes[0].Position.X != 40 {
		t.Fatalf("position after put: %+v", afterPut.Nodes[0].Position)
	}
}

func TestAPIOmitsAbsentPositions(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	created := request(t, handler, http.MethodPost, "/api/v1/workflows", validWorkflowBody(ocrID, llmID, promptID))
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	if strings.Contains(created.Body.String(), "position") {
		t.Fatalf("absent position must not be written: %s", created.Body.String())
	}
}

func TestAPIRejectsBadPositions(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, _, _ := seedOCRAndLLM(t, handler)
	for _, tc := range []struct{ name, position string }{
		{"only_x", `{"x":1}`},
		{"only_y", `{"y":1}`},
		{"unknown_key", `{"x":1,"y":2,"z":3}`},
		{"not_numbers", `{"x":"1","y":2}`},
		{"null_x", `{"x":null,"y":2}`},
		{"null_y", `{"x":1,"y":null}`},
		{"null_both", `{"x":null,"y":null}`},
		{"not_an_object", `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"name":"W","nodes":[{"id":"n1","name":"OCR","connectorId":"` + ocrID + `","position":` + tc.position + `}]}`
			rec := request(t, handler, http.MethodPost, "/api/v1/workflows", body)
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusBadRequest || got["message"] != "Invalid Workflow." {
				t.Fatalf("got %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAPIRejectsUnknownWorkflowFields(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, llmID, promptID := seedOCRAndLLM(t, handler)
	cases := []struct {
		name string
		body string
	}{
		{"top_level", `{"name":"W","nodes":[],"extra":"x"}`},
		{"node_level", `{"name":"W","nodes":[{"id":"n1","name":"OCR","connectorId":"` + ocrID + `","kind":"ocr"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, handler, http.MethodPost, "/api/v1/workflows", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("post: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
	put := request(t, handler, http.MethodPut, "/api/v1/workflows/missing", `{"name":"W","extra":1,"nodes":[
		{"id":"n1","name":"OCR","connectorId":"`+ocrID+`"},
		{"id":"n2","name":"Extract","connectorId":"`+llmID+`","modelId":"gpt-4o","promptId":"`+promptID+`","inputNodeIds":["n1"]}
	]}`)
	if put.Code != http.StatusBadRequest {
		t.Fatalf("put unknown field: %d %s", put.Code, put.Body.String())
	}
}

func TestAPIRejectsNULInWorkflowName(t *testing.T) {
	handler, _, _ := newAPI(t)
	ocrID, _, _ := seedOCRAndLLM(t, handler)
	rec := request(t, handler, http.MethodPost, "/api/v1/workflows", `{"name":"Bad\u0000","nodes":[{"id":"n1","name":"OCR","connectorId":"`+ocrID+`"}]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("nul name: %d %s", rec.Code, rec.Body.String())
	}
}

// datasetGraph is a Node Graph body whose only node is a Dataset node.
func datasetGraph(name, datasetID string) string {
	return `{"name":"` + name + `","nodes":[{"id":"s","name":"Source","operation":"dataset","datasetId":"` + datasetID + `"}]}`
}

func saveGraph(t *testing.T, handler http.Handler, body string) workflowItem {
	t.Helper()
	res := request(t, handler, http.MethodPost, "/api/v1/workflows", body)
	var out workflowItem
	if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &out) != nil {
		t.Fatalf("save Node Graph: %d %s", res.Code, res.Body)
	}
	return out
}

func TestAPIRefusesANodeGraphThatNamesAMissingDataset(t *testing.T) {
	handler, _, _ := newAPI(t)
	// A new Dataset node has no Dataset chosen yet.
	graph := saveGraph(t, handler, datasetGraph("New", ""))
	path := "/api/v1/workflows/" + graph.ID
	wantMessage(t, request(t, handler, http.MethodPost, "/api/v1/workflows", datasetGraph("Broken", "missing")), http.StatusBadRequest, "Invalid Workflow.")
	wantMessage(t, request(t, handler, http.MethodPut, path, datasetGraph("New", "missing")), http.StatusBadRequest, "Invalid Workflow.")
	// The Dataset node is checked wherever it sits in the saved list.
	ocrID, _, _ := seedOCRAndLLM(t, handler)
	last := `{"name":"Broken","nodes":[{"id":"o","name":"OCR","connectorId":"` + ocrID + `","inputNodeIds":["s"]},
		{"id":"s","name":"Source","operation":"dataset","datasetId":"missing"}]}`
	wantMessage(t, request(t, handler, http.MethodPost, "/api/v1/workflows", last), http.StatusBadRequest, "Invalid Workflow.")
	saveGraph(t, handler, datasetGraph("Daily", createDataset(t, handler, "Invoices").ID))

	res := request(t, handler, http.MethodGet, "/api/v1/workflows", "")
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "missing") || strings.Contains(res.Body.String(), "Broken") {
		t.Fatalf("a refused save was kept: %d %s", res.Code, res.Body)
	}
}

func TestAPIReportsADatasetItCannotLookUpAsAnOutageNotAnInvalidNodeGraph(t *testing.T) {
	handler, pool, _ := newAPI(t)
	if _, err := pool.Exec(t.Context(), "ALTER TABLE datasets RENAME TO unreachable"); err != nil {
		t.Fatal(err)
	}
	res := request(t, handler, http.MethodPost, "/api/v1/workflows", datasetGraph("Daily", "d1"))
	wantMessage(t, res, http.StatusServiceUnavailable, "Could not validate the Workflow.")
}

func TestCheckTOONReturnsOnlyInvalidSampleIDs(t *testing.T) {
	handler, _, _ := newAPI(t)
	const path = "/api/v1/workflows/check-toon"
	res := request(t, handler, http.MethodPost, path, `{"pre":"plain text","valid":"total: 4.50","post":"q[2]: 1"}`)
	if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("check: %d %s %v", res.Code, res.Body, res.Header())
	}
	var result map[string][]string
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	invalid := result["invalid"]
	if len(result) != 1 || len(invalid) != 2 || !strings.Contains(strings.Join(invalid, ","), "pre") || !strings.Contains(strings.Join(invalid, ","), "post") {
		t.Fatalf("invalid IDs: %v", result)
	}
	for _, body := range []string{"null", "[]", `{"sample":1}`, "{", "{}" + strings.Repeat(" ", 1<<20)} {
		res := request(t, handler, http.MethodPost, path, body)
		if res.Code != http.StatusBadRequest || strings.TrimSpace(res.Body.String()) != `{"message":"Invalid samples."}` {
			t.Fatalf("invalid request: %d %s", res.Code, res.Body)
		}
	}
	res = request(t, handler, http.MethodPost, path, "{}"+strings.Repeat(" ", (1<<20)-2))
	if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != `{"invalid":[]}` {
		t.Fatalf("empty set within size limit: %d %s", res.Code, res.Body)
	}
}
