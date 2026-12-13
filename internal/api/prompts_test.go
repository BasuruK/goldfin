package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type promptVersion struct {
	ID        string `json:"id"`
	Version   int    `json:"version"`
	Content   string `json:"content"`
	CreatedAt string `json:"createdAt"`
}

type prompt struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Color         string         `json:"color"`
	CreatedAt     string         `json:"createdAt"`
	LatestVersion *promptVersion `json:"latestVersion"`
}

func TestAPICreatesPromptWithVersionOne(t *testing.T) {
	handler, _, _ := newAPI(t)
	body := `{"name":" Invoices ","content":"Extract totals.\n"}`
	created := request(t, handler, http.MethodPost, "/api/v1/prompts", body)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var got prompt
	if err := json.Unmarshal(created.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.Name != "Invoices" || got.LatestVersion == nil ||
		got.LatestVersion.Version != 1 || got.LatestVersion.Content != "Extract totals.\n" ||
		got.LatestVersion.ID == "" {
		t.Fatalf("created Prompt: %+v", got)
	}
}

func TestAPIAppendsPromptVersionWithoutRewritingPrior(t *testing.T) {
	handler, pool, _ := newAPI(t)
	created := request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"Invoices","content":"v1 text"}`)
	var first prompt
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	second := request(t, handler, http.MethodPost, "/api/v1/prompts/"+first.ID+"/versions", `{"content":"v2 text"}`)
	if second.Code != http.StatusCreated {
		t.Fatalf("append: %d %s", second.Code, second.Body.String())
	}
	var updated prompt
	if err := json.Unmarshal(second.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.LatestVersion.Version != 2 || updated.LatestVersion.Content != "v2 text" {
		t.Fatalf("latest: %+v", updated.LatestVersion)
	}
	var priorContent string
	if err := pool.QueryRow(t.Context(), `
		SELECT content FROM prompt_versions WHERE prompt_id = $1 AND version = 1`, first.ID,
	).Scan(&priorContent); err != nil || priorContent != "v1 text" {
		t.Fatalf("version 1 content: %q err=%v", priorContent, err)
	}
}

func TestAPIListsPromptsWithLatestVersion(t *testing.T) {
	handler, _, _ := newAPI(t)
	request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"A","content":"one"}`)
	request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"B","content":"two"}`)
	listed := request(t, handler, http.MethodGet, "/api/v1/prompts", "")
	var list struct {
		Prompts []prompt `json:"prompts"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil || listed.Code != http.StatusOK {
		t.Fatalf("list: %d %s", listed.Code, listed.Body.String())
	}
	if len(list.Prompts) != 2 || list.Prompts[0].LatestVersion == nil || list.Prompts[1].LatestVersion == nil {
		t.Fatalf("list: %+v", list.Prompts)
	}
}

func TestAPIRenamesPrompt(t *testing.T) {
	handler, _, _ := newAPI(t)
	created := request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"Old","content":"body"}`)
	var first prompt
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	renamed := request(t, handler, http.MethodPatch, "/api/v1/prompts/"+first.ID, `{"name":" New name "}`)
	if renamed.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", renamed.Code, renamed.Body.String())
	}
	var got prompt
	if err := json.Unmarshal(renamed.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "New name" || got.LatestVersion.Content != "body" || got.LatestVersion.Version != 1 {
		t.Fatalf("renamed: %+v", got)
	}
}

func TestAPIRejectsInvalidPrompt(t *testing.T) {
	handler, pool, _ := newAPI(t)
	cases := []struct {
		name               string
		method, path, body string
		status             int
		message            string
	}{
		{"empty_name", http.MethodPost, "/api/v1/prompts", `{"name":"  ","content":"x"}`, http.StatusBadRequest, "Invalid Prompt."},
		{"nul_in_name", http.MethodPost, "/api/v1/prompts", `{"name":"A\u0000B","content":"x"}`, http.StatusBadRequest, "Invalid Prompt."},
		{"nul_in_content", http.MethodPost, "/api/v1/prompts", `{"name":"A","content":"x\u0000y"}`, http.StatusBadRequest, "Invalid Prompt."},
		{"missing_content", http.MethodPost, "/api/v1/prompts", `{"name":"A"}`, http.StatusBadRequest, "Invalid Prompt."},
		{"unknown_prompt", http.MethodPost, "/api/v1/prompts/missing/versions", `{"content":"x"}`, http.StatusNotFound, "Prompt not found."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, handler, tc.method, tc.path, tc.body)
			var got map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != tc.status || got["message"] != tc.message {
				t.Fatalf("got %d %s, want %d %q", rec.Code, rec.Body.String(), tc.status, tc.message)
			}
			if strings.Contains(rec.Body.String(), "v1 text") {
				t.Fatal("leaked content in error")
			}
		})
	}
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM prompts").Scan(&n); err != nil || n != 0 {
		t.Fatalf("invalid inserts: %d err=%v", n, err)
	}
}

func TestPromptCardEditsPreserveVersion(t *testing.T) {
	handler, _, _ := newAPI(t)
	created := request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"Original","content":"body"}`)
	var first prompt
	if err := json.Unmarshal(created.Body.Bytes(), &first); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/prompts/" + first.ID
	for _, tc := range []struct{ body, name, color string }{
		{`{"color":"#123abc"}`, "Original", "#123abc"},
		{`{"name":"Updated"}`, "Updated", "#123abc"},
		{`{"name":" Final ","color":"#fefefe"}`, "Final", "#fefefe"},
	} {
		res := request(t, handler, http.MethodPatch, path, tc.body)
		var got prompt
		if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || res.Code != http.StatusOK || got.Name != tc.name || got.Color != tc.color || got.LatestVersion == nil || got.LatestVersion.ID != first.LatestVersion.ID {
			t.Fatalf("patch %s: %d %s", tc.body, res.Code, res.Body.String())
		}
	}
	for _, body := range []string{`{}`, `{"color":null}`, `{"color":"red","name":"Wrong"}`, `{"name":" ","color":"#111111"}`, `{"color":"#123456","content":"new"}`} {
		if res := request(t, handler, http.MethodPatch, path, body); res.Code != http.StatusBadRequest {
			t.Fatalf("accepted invalid patch %s", body)
		}
	}
	listed := request(t, handler, http.MethodGet, "/api/v1/prompts", "")
	var list struct {
		Prompts []prompt `json:"prompts"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil || len(list.Prompts) != 1 || list.Prompts[0].Color != "#fefefe" || list.Prompts[0].Name != "Final" || list.Prompts[0].LatestVersion.Version != 1 {
		t.Fatalf("list after edits: %s", listed.Body.String())
	}
}

func TestDeletePromptProtectsWorkflowsAndDeletesAllVersions(t *testing.T) {
	handler, pool, _ := newAPI(t)
	ocr, llm, id := seedOCRAndLLM(t, handler)
	path := "/api/v1/prompts/" + id
	if res := request(t, handler, http.MethodPost, path+"/versions", `{"content":"Second"}`); res.Code != http.StatusCreated {
		t.Fatal(res.Body.String())
	}
	res := request(t, handler, http.MethodPost, "/api/v1/workflows", validWorkflowBody(ocr, llm, id))
	var graph workflowItem
	if res.Code != http.StatusCreated || json.Unmarshal(res.Body.Bytes(), &graph) != nil {
		t.Fatal(res.Body.String())
	}
	versions := func(want int) {
		t.Helper()
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM prompt_versions WHERE prompt_id=$1`, id).Scan(&n); err != nil || n != want {
			t.Fatalf("versions %d, want %d: %v", n, want, err)
		}
	}
	if res := request(t, handler, http.MethodDelete, path, ""); res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "Invoices") {
		t.Fatalf("in use: %d %s", res.Code, res.Body)
	}
	versions(2)
	if res := request(t, handler, http.MethodDelete, "/api/v1/workflows/"+graph.ID, ""); res.Code != http.StatusNoContent {
		t.Fatal(res.Body.String())
	}
	if res := request(t, handler, http.MethodDelete, path, ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
	versions(0)
	if res := request(t, handler, http.MethodDelete, path, ""); res.Code != http.StatusNotFound {
		t.Fatalf("repeat delete: %d", res.Code)
	}
}

func TestPromptDeleteRollsBackVersionsWhenPromptDeleteFails(t *testing.T) {
	handler, pool, _ := newAPI(t)
	res := request(t, handler, http.MethodPost, "/api/v1/prompts", `{"name":"Locked","content":"keep this version"}`)
	var created prompt
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil || res.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", res.Code, res.Body)
	}
	if _, err := pool.Exec(t.Context(), "CREATE TABLE prompt_delete_guard (prompt_id text REFERENCES prompts(id))"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "INSERT INTO prompt_delete_guard VALUES ($1)", created.ID); err != nil {
		t.Fatal(err)
	}
	res = request(t, handler, http.MethodDelete, "/api/v1/prompts/"+created.ID, "")
	if res.Code != http.StatusServiceUnavailable || !strings.Contains(res.Body.String(), "Could not delete the Prompt.") {
		t.Fatalf("delete: %d %s", res.Code, res.Body)
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM prompt_versions WHERE prompt_id = $1", created.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("remaining versions: %d, error: %v", count, err)
	}
}
