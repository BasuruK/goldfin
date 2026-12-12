package api

import (
	"reflect"
	"testing"
)

func TestDecodeConnectorBodyDefaults(t *testing.T) {
	const base = `"name":" Gateway ","baseUrl":" https://example.com "`
	const createFields = `,"credential":" demo ","credentialLabel":" Test "`
	const models = `,"models":[{"id":" Model ","enabled":true},{"id":"model","enabled":null}]`
	wantModels := []connectorModelRequest{{ID: "Model", Enabled: true}, {ID: "model"}}
	foundry := &connectorEditContext{existingProvider: "azure_foundry", existingKind: "llm", hasStoredCredential: true}
	for _, tc := range []struct {
		name, fields string
		edit         *connectorEditContext
		want         connectorRequest
	}{
		{"omitted models", `,"providerType":"web_request"`, nil, connectorRequest{ProviderType: "web_request"}},
		{"null models", `,"providerType":"web_request","models":null`, nil, connectorRequest{ProviderType: "web_request", Models: []connectorModelRequest{}}},
		{"Azure API version", `,"providerType":"azure_document_intelligence","apiVersion":" "` + createFields, nil,
			connectorRequest{ProviderType: "azure_document_intelligence", APIVersion: "2024-11-30", Credential: "demo", CredentialLabel: "Test"}},
		{"explicit Azure API version", `,"providerType":"azure_document_intelligence","apiVersion":" 2023-07-31 "` + createFields, nil,
			connectorRequest{ProviderType: "azure_document_intelligence", APIVersion: "2023-07-31", Credential: "demo", CredentialLabel: "Test"}},
		{"OpenAI mode", `,"providerType":"openai"` + createFields + models, nil, connectorRequest{
			ProviderType: "openai", LLMApiMode: "responses", Credential: "demo", CredentialLabel: "Test", Models: wantModels,
		}},
		{"OpenAI compatible mode", `,"providerType":" openai_compatible ","llmApiMode":" "` + createFields + models, nil, connectorRequest{
			ProviderType: "openai_compatible", LLMApiMode: "chat_completions", Credential: "demo", CredentialLabel: "Test", Models: wantModels,
		}},
		{"Foundry edit with omitted provider and kind", models, foundry, connectorRequest{
			ProviderType: "azure_foundry", Kind: "llm", LLMApiMode: "chat_completions", Models: wantModels,
		}},
		{"Foundry edit with blank provider and explicit kind", `,"providerType":" ","kind":"ocr"` + models, foundry, connectorRequest{
			ProviderType: "azure_foundry", Kind: "ocr", Models: wantModels,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.want
			want.Name, want.BaseURL = "Gateway", "https://example.com"
			got, err := decodeConnectorBody([]byte(`{`+base+tc.fields+`}`), tc.edit)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded Connector differs from expected defaults and fields (error %v)", err)
			}
		})
	}
}

func TestDecodeConnectorBodyRejectsInvalidFields(t *testing.T) {
	const base = `"name":"Gateway","baseUrl":"https://example.com"`
	const models = `,"models":[{"id":"Model","enabled":true}]`
	const foundry = `,"providerType":"azure_foundry"` + models
	edit := &connectorEditContext{existingProvider: "azure_foundry", existingKind: "llm", hasStoredCredential: true}
	for _, tc := range []struct{ name, fields string }{
		{"null provider", `,"providerType":null` + models},
		{"mis-cased field", foundry + `,"LLMApiMode":"chat_completions"`},
		{"null string", foundry + `,"llmApiMode":null`},
		{"wrong string type", foundry + `,"apiVersion":false`},
		{"changed provider", `,"providerType":"openai","models":[{"id":"Model","enabled":true}]`},
		{"mis-cased provider", `,"providerType":"Azure_Foundry","models":[{"id":"Model","enabled":true}]`},
		{"null kind", foundry + `,"kind":null`},
		{"empty kind", foundry + `,"kind":""`},
		{"padded kind", foundry + `,"kind":" llm "`},
		{"mis-cased kind", foundry + `,"kind":"LLM"`},
		{"Foundry LLM with responses mode", foundry + `,"llmApiMode":"responses"`},
		{"Foundry OCR with chat mode", foundry + `,"kind":"ocr","llmApiMode":"chat_completions"`},
		{"duplicate trimmed model", `,"models":[{"id":"Model","enabled":true},{"id":" Model ","enabled":false}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeConnectorBody([]byte(`{`+base+tc.fields+`}`), edit)
			if err == nil || err.Error() != "invalid Connector" || !reflect.DeepEqual(got, connectorRequest{}) {
				t.Fatal("want a zero request and invalid Connector error")
			}
		})
	}
}

func TestDecodeConnectorBodyRejectsUnsupportedProviderFields(t *testing.T) {
	const base = `"name":"Gateway","baseUrl":"https://example.com","credential":"demo","credentialLabel":"Test"`
	const azure = `,"providerType":"azure_document_intelligence"`
	const openai = `,"providerType":"openai"` + `,"models":[{"id":"Model","enabled":true}]`
	for _, tc := range []struct{ name, fields string }{
		{"web request kind", `,"providerType":"web_request","kind":"ocr"`},
		{"web request mode", `,"providerType":"web_request","llmApiMode":"responses"`},
		{"Document Intelligence mode", azure + `,"llmApiMode":"responses"`},
		{"Document Intelligence models", azure + `,"models":[{"id":"Model","enabled":true}]`},
		{"OpenAI API version", openai + `,"apiVersion":"2024-11-30"`},
		{"mis-cased OpenAI mode", openai + `,"llmApiMode":"Responses"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeConnectorBody([]byte(`{`+base+tc.fields+`}`), nil)
			if err == nil || err.Error() != "invalid Connector" || !reflect.DeepEqual(got, connectorRequest{}) {
				t.Fatal("want a zero request and invalid Connector error")
			}
		})
	}
}
