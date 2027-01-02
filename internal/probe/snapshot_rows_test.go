package probe

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/workflow"
)

// Every provider and API mode pair, from saved rows through resolution to the copy.
func TestSnapshotCopiesResolvedRows(t *testing.T) {
	const base, responses, chat = "https://provider.example.test/v1/", llm.APIModeResponses, llm.APIModeChat
	h := newResolver(t)
	for name, want := range map[string]connectorDefinition{
		"azure-ocr": {Kind: "ocr", Provider: "azure_document_intelligence", APIVersion: "2024-11-30", ModelID: "prebuilt-read",
			URL: base + "documentintelligence/documentModels/prebuilt-read:analyze?api-version=2024-11-30"},
		"foundry-ocr":          {Kind: "ocr", Provider: "azure_foundry", ModelID: "m", URL: base + "providers/mistral/azure/ocr"},
		"foundry-chat":         {Kind: "llm", Provider: "azure_foundry", APIMode: chat, ModelID: "m", URL: base + "chat/completions"},
		"openai-responses":     {Kind: "llm", Provider: "openai", APIMode: responses, ModelID: "m", URL: base + "responses"},
		"openai-chat":          {Kind: "llm", Provider: "openai", APIMode: chat, ModelID: "m", URL: base + "chat/completions"},
		"compatible-responses": {Kind: "llm", Provider: "openai_compatible", APIMode: responses, ModelID: "m", URL: base + "responses"},
		"compatible-chat":      {Kind: "llm", Provider: "openai_compatible", APIMode: chat, ModelID: "m", URL: base + "chat/completions"},
		"openai-chat disabled": {Kind: "llm", Provider: "openai", Unresolved: true},
	} {
		t.Run(name, func(t *testing.T) {
			id := strings.TrimSuffix(name, " disabled")
			node := workflow.Node{ID: "n", ConnectorID: id, ModelID: want.ModelID, PromptID: "p"}
			if want.APIVersion != "" {
				node.ModelID = ""
			}
			if want.Unresolved {
				node.ModelID = "off"
			}
			resolved, err := h.resolveWorkflow(t.Context(), []workflow.Node{node})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := snapshotDefinitions([]workflow.Node{node}, resolved)
			var record runDefinitions
			if err != nil || json.Unmarshal(raw, &record) != nil {
				t.Fatalf("record = %s, error = %v", raw, err)
			}
			got := record.Connectors["n"]
			got.Method, got.Headers = "", nil // TestSnapshotMatchesTheRequestSent covers these.
			if !want.Unresolved {
				want.Name = "Name of " + id
				want.Credential = &credentialUsed{Label: "Label of " + id, SetAt: time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC)}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("connector = %+v, want %+v", got, want)
			}
			if prompt := record.Prompts["n"]; want.APIMode != "" && prompt != (promptDefinition{"p-v2", 2, "Read it."}) {
				t.Fatalf("prompt = %+v", prompt)
			}
		})
	}
}
