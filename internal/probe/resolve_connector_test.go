package probe

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/secretbox"
	"github.com/BasuruK/goldfin/internal/testdb"
	"github.com/BasuruK/goldfin/internal/workflow"
)

const savedSetAt = "2026-12-01T10:00:00+05:30"

// newResolver saves Prompt p at version 2, and one Connector per provider and API mode, named by its ID.
// Each has the model "m" enabled and "off" disabled, and the Credential "saved-key-" plus its ID.
func newResolver(t *testing.T) *workflowHandler {
	t.Helper()
	pool, db := testdb.New(t)
	testdb.MigrateUp(t, t.Context(), db)
	box, err := secretbox.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO prompts (id, name) VALUES ('p', 'P')`)
	exec(`INSERT INTO prompt_versions (id, prompt_id, version, content) VALUES ('p-v1', 'p', 1, 'old'), ('p-v2', 'p', 2, 'Read it.')`)
	for _, c := range []struct{ id, provider, mode, apiVersion string }{
		{"azure-ocr", "azure_document_intelligence", "", "2024-11-30"},
		{"foundry-ocr", "azure_foundry", "", ""},
		{"foundry-chat", "azure_foundry", "chat_completions", ""},
		{"openai-responses", "openai", "responses", ""},
		{"openai-chat", "openai", "chat_completions", ""},
		{"compatible-responses", "openai_compatible", "responses", ""},
		{"compatible-chat", "openai_compatible", "chat_completions", ""},
	} {
		sealed, err := box.Encrypt([]byte("saved-key-" + c.id))
		if err != nil {
			t.Fatal(err)
		}
		exec(`INSERT INTO connectors (id, name, provider_type, base_url, api_version, llm_api_mode, credential_label, credential_ciphertext, credential_set_at)
			VALUES ($1, 'Name of ' || $1, $2, 'https://provider.example.test/v1', NULLIF($3, ''), NULLIF($4, ''), 'Label of ' || $1, $5, $6::text::timestamptz)`,
			c.id, c.provider, c.apiVersion, c.mode, sealed, savedSetAt)
		exec(`INSERT INTO connector_models (connector_id, model_id, enabled, source) VALUES ($1, 'm', true, 'manual'), ($1, 'off', false, 'manual')`, c.id)
	}
	return &workflowHandler{pool: pool, ocr: ocrHandler{box: box}, llm: llmHandler{box: box}}
}

func TestResolveKeepsWhichConnectorAndCredential(t *testing.T) {
	h := newResolver(t)
	for name, c := range map[string]struct {
		node     workflow.Node
		provider string
		err      error
	}{
		"Azure Document Intelligence": {workflow.Node{ConnectorID: "azure-ocr"}, "azure_document_intelligence", nil},
		"Foundry OCR":                 {workflow.Node{ConnectorID: "foundry-ocr", ModelID: "m"}, "azure_foundry", nil},
		"OCR model disabled":          {workflow.Node{ConnectorID: "foundry-ocr", ModelID: "off"}, "azure_foundry", errDisabledModel},
		"OCR model missing":           {workflow.Node{ConnectorID: "foundry-ocr"}, "azure_foundry", errWrongConnector},
		"LLM":                         {workflow.Node{ConnectorID: "compatible-chat", ModelID: "m", PromptID: "p"}, "openai_compatible", nil},
		"LLM model disabled":          {workflow.Node{ConnectorID: "openai-chat", ModelID: "off", PromptID: "p"}, "openai", errDisabledModel},
		"LLM Prompt missing":          {workflow.Node{ConnectorID: "openai-chat", ModelID: "m", PromptID: "gone"}, "openai", errUnknownPrompt},
	} {
		t.Run(name, func(t *testing.T) {
			c.node.ID = "n"
			resolved, err := h.resolveWorkflow(t.Context(), []workflow.Node{c.node})
			if err != nil || !errors.Is(resolved["n"].err, c.err) {
				t.Fatalf("errors = %v, %v; want node error %v", err, resolved["n"].err, c.err)
			}
			id, got := c.node.ConnectorID, resolved["n"].connector
			if got.ProviderType != c.provider || got.name != "Name of "+id || got.credentialLabel != "Label of "+id {
				t.Fatalf("connector = %+v", got)
			}
			want := time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC)
			if got.credentialSetAt == nil || *got.credentialSetAt != want {
				t.Fatalf("set at %v, want %v in UTC", got.credentialSetAt, want)
			}
		})
	}
}

func TestResolveKeepsWhatWasReadOfABrokenConnector(t *testing.T) {
	h := newResolver(t)
	for _, c := range []struct {
		sql      string
		hasSetAt bool
	}{
		{`UPDATE connectors SET credential_ciphertext = '\x00'`, true},
		{`UPDATE connectors SET credential_label = NULL, credential_ciphertext = NULL, credential_set_at = NULL`, false},
	} {
		if _, err := h.pool.Exec(t.Context(), c.sql); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"foundry-ocr", "openai-chat"} {
			res, err := h.resolveWorkflowNode(t.Context(), workflow.Node{ConnectorID: id, ModelID: "m", PromptID: "p"})
			if err != nil || res.err == nil || res.connector.name != "Name of "+id || (res.connector.credentialSetAt != nil) != c.hasSetAt {
				t.Fatalf("%s: resolution = %+v, %v", c.sql, res, err)
			}
		}
	}
}

func TestResolveKeepsTheProviderWhenNothingElseIsRead(t *testing.T) {
	h := newResolver(t)
	if _, err := h.pool.Exec(t.Context(), `INSERT INTO connectors (id, name, provider_type, base_url) VALUES ('web', 'Web', 'web_request', 'https://x.example.test')`); err != nil {
		t.Fatal(err)
	}
	res, err := h.resolveWorkflowNode(t.Context(), workflow.Node{ConnectorID: "web"})
	if err != nil || res.kind != "" || res.connector.ProviderType != "web_request" {
		t.Fatalf("resolution = %+v, %v", res, err)
	}
	res.keepConnector(connectorRecord{})
	if res.connector.ProviderType != "web_request" {
		t.Fatalf("connector = %+v", res.connector)
	}
}
