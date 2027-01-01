package probe

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/foundryocr"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/workflow"
)

const fakeKey = "fake-Key/+<a&b>\"\\ %41é"

func snapshotNodes() []workflow.Node {
	return []workflow.Node{
		{ID: "doc", Name: "Document", Operation: workflow.File},
		{ID: " read ", Name: "Read", ConnectorID: "c1", InputNodeIDs: []string{"doc"}, Position: &workflow.Position{X: 1, Y: 2.5}},
		{ID: "extract", Name: "Extract", ConnectorID: "c2", ModelID: "gpt-x", PromptID: "p1", InputNodeIDs: []string{"read"}},
	}
}

func savedConnector(provider, mode string) connectorRecord {
	setAt := time.Date(2026, 12, 1, 4, 30, 0, 0, time.UTC)
	return connectorRecord{
		ConnectorInfo: workflow.ConnectorInfo{ProviderType: provider, LLMApiMode: mode},
		name:          "Gateway (EU)", credentialLabel: "Key A", credentialSetAt: &setAt,
	}
}

func azureResolution(baseURL, apiVersion, credential string) nodeResolution {
	const provider = "azure_document_intelligence"
	return nodeResolution{kind: workflow.KindOCR, connector: savedConnector(provider, ""), ocr: &ocrResolved{
		provider: provider, azure: azureocr.Config{BaseURL: baseURL, APIVersion: apiVersion, Credential: credential},
	}}
}

func foundryResolution(baseURL, model string) nodeResolution {
	return nodeResolution{kind: workflow.KindOCR, connector: savedConnector("azure_foundry", ""), ocr: &ocrResolved{
		provider: "azure_foundry", foundry: foundryocr.Config{BaseURL: baseURL, Model: model, Credential: fakeKey},
	}}
}

func llmResolution(baseURL, mode, model, prompt, credential string) nodeResolution {
	return nodeResolution{kind: workflow.KindLLM, connector: savedConnector("openai_compatible", mode), llm: &llmNodeResolved{
		cfg:           llm.Config{BaseURL: baseURL, APIMode: mode, Model: model, Prompt: prompt, Credential: credential},
		promptVersion: &promptVersionResponse{ID: "v3", Version: 3, Content: prompt},
	}}
}

// The whole record is pinned: stored Runs keep this shape, and #358 reads graph.nodes from it.
func TestSnapshotRecordsGraphPromptAndConnectorsInFormatVersion1(t *testing.T) {
	raw, err := snapshotDefinitions(snapshotNodes(), map[string]nodeResolution{
		"doc":     {kind: workflow.File},
		"read":    azureResolution("https://ocr.example.test/base?region=eu", "2024-11-30", fakeKey),
		"extract": llmResolution("https://llm.example.test/v1", llm.APIModeResponses, "gpt-x", "Read 100% of it <now>, not %2541.", fakeKey),
	})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"formatVersion":1,
		"graph":{"nodes":[
			{"operation":"file","id":"doc","name":"Document","connectorId":"","inputNodeIds":[]},
			{"id":" read ","name":"Read","connectorId":"c1","inputNodeIds":["doc"],"position":{"x":1,"y":2.5}},
			{"id":"extract","name":"Extract","connectorId":"c2","modelId":"gpt-x","promptId":"p1","inputNodeIds":["read"]}]},
		"connectors":{
			"read":{"kind":"ocr","provider":"azure_document_intelligence","name":"Gateway (EU)","credential":{"label":"Key A","setAt":"2026-12-01T04:30:00Z"},
				"apiVersion":"2024-11-30","modelId":"prebuilt-read","method":"POST",
				"url":"https://ocr.example.test/base/documentintelligence/documentModels/prebuilt-read:analyze?api-version=2024-11-30&region=eu",
				"headers":{"Ocp-Apim-Subscription-Key":"{{credential}}"}},
			"extract":{"kind":"llm","provider":"openai_compatible","name":"Gateway (EU)","credential":{"label":"Key A","setAt":"2026-12-01T04:30:00Z"},
				"apiMode":"responses","modelId":"gpt-x","method":"POST","url":"https://llm.example.test/v1/responses",
				"headers":{"Authorization":"Bearer {{credential}}","Content-Type":"application/json"}}},
		"prompts":{"extract":{"versionId":"v3","version":3,"content":"Read 100% of it <now>, not %2541."}}}`
	var gotJSON, wantJSON any
	if json.Unmarshal(raw, &gotJSON) != nil || json.Unmarshal([]byte(want), &wantJSON) != nil || !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Fatalf("record = %s", raw)
	}
	var stored struct {
		Graph struct{ Nodes []workflow.Node }
	}
	if err := json.Unmarshal(raw, &stored); err != nil || len(stored.Graph.Nodes) != 3 || stored.Graph.Nodes[1].ConnectorID != "c1" {
		t.Fatalf("graph read back = %+v, %v", stored.Graph.Nodes, err)
	}
}

func TestSnapshotMatchesTheRequestSent(t *testing.T) {
	const base = "https://provider.example.test/a%20b/?region=eu+west"
	var sent *http.Request
	var body struct{ Model string }
	transport := snapshotTransport(func(r *http.Request) (*http.Response, error) {
		sent, body.Model = r, "" // Azure's body is the Document; its model is in the URL.
		_ = json.NewDecoder(r.Body).Decode(&body)
		return nil, errors.New("stop")
	})
	callLLM := func(res nodeResolution) { _, _ = llm.New(transport).Complete(t.Context(), res.llm.cfg, "text") }
	pdf := []byte("%PDF-1.7")
	for name, c := range map[string]struct {
		res  nodeResolution
		call func(nodeResolution)
	}{
		"Azure Document Intelligence": {azureResolution(base, "2024-11-30 preview", fakeKey), func(res nodeResolution) {
			_, _ = azureocr.New(transport).Extract(t.Context(), res.ocr.azure, azureocr.Document{Bytes: pdf, MIMEType: "application/pdf"})
		}},
		"Foundry OCR": {foundryResolution(base, "mistral-ocr"), func(res nodeResolution) {
			_, _ = foundryocr.New(transport).Extract(t.Context(), res.ocr.foundry, foundryocr.Document{Bytes: pdf, MIMEType: "application/pdf"})
		}},
		"LLM responses":        {llmResolution(base, llm.APIModeResponses, "m", "p", fakeKey), callLLM},
		"LLM chat completions": {llmResolution(base, llm.APIModeChat, "m", "p", fakeKey), callLLM},
	} {
		t.Run(name, func(t *testing.T) {
			sent = nil
			c.call(c.res)
			def, _, _, err := defineConnector(c.res)
			if err != nil || sent == nil {
				t.Fatalf("definition error %v, request sent %v", err, sent != nil)
			}
			if def.Method != sent.Method || def.URL != sent.URL.String() {
				t.Fatalf("recorded %s %s, sent %s %s", def.Method, def.URL, sent.Method, sent.URL)
			}
			if name == "Azure Document Intelligence" {
				sent.Header.Del("Content-Type") // Each Document's own type, so it is not recorded.
			} else if body.Model != def.ModelID {
				t.Fatalf("recorded model %q, sent %q", def.ModelID, body.Model)
			}
			recorded := http.Header{}
			for key, value := range def.Headers {
				recorded.Set(key, strings.ReplaceAll(value, "{{credential}}", fakeKey))
			}
			if !reflect.DeepEqual(recorded, sent.Header) {
				t.Fatal("the recorded headers are not exactly those sent")
			}
		})
	}
}

type snapshotTransport func(*http.Request) (*http.Response, error)

func (f snapshotTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSnapshotRefusesACredentialAnywhere(t *testing.T) {
	const key, base = fakeKey, "https://llm.example.test/v1"
	query, path := url.QueryEscape(key), url.PathEscape(key)
	named, labelled := llmResolution(base, llm.APIModeChat, "m", "p", key), llmResolution(base, llm.APIModeChat, "m", "p", key)
	named.connector.name, labelled.connector.credentialLabel = "Gateway "+key, key
	okLLM := llmResolution(base, llm.APIModeChat, "m", "p", key)
	node := workflow.Node{ID: "n", Name: "N", ConnectorID: "c"}
	for name, c := range map[string]struct {
		node workflow.Node
		res  nodeResolution
	}{
		"URL host, lowercased":     {node, llmResolution("https://hostkey.example.test", llm.APIModeChat, "m", "p", "HostKey")},
		"URL path":                 {node, llmResolution(base+"/"+path, llm.APIModeChat, "m", "p", key)},
		"URL path, cleaned":        {node, llmResolution(base+"/fake//Key", llm.APIModeChat, "m", "p", "fake//Key")},
		"URL path, cleaned, other": {workflow.Node{ID: "n", ConnectorID: "c"}, llmResolution(base+"/unrelated/../key", llm.APIModeChat, "m", "p", key)},
		"URL path, encoded twice":  {node, llmResolution(base+"/"+url.PathEscape(path), llm.APIModeChat, "m", "p", key)},
		"URL path, encoded deeply": {node, llmResolution(base+"/%2525252525252541", llm.APIModeChat, "m", "p", key)},
		"URL query value":          {node, foundryResolution(base+"?region="+query, "m")},
		"URL query key":            {node, foundryResolution(base+"?"+query+"=1", "m")},
		"URL user":                 {node, foundryResolution("https://user:other@ocr.example.test", "m")},
		"URL secret parameter":     {node, foundryResolution(base+"?Access_Token=other", "m")},
		"URL broken query":         {node, foundryResolution(base+"?a=%zz", "m")},
		"URL without https":        {node, foundryResolution("http://ocr.example.test", "m")},
		"URL unparseable":          {node, foundryResolution("https://ocr.example.test/%zz"+key, "m")},
		"API version":              {node, azureResolution(base, key, key)},
		"OCR model":                {node, foundryResolution(base, key)},
		"LLM model":                {node, llmResolution(base, llm.APIModeChat, "x"+key+"x", "p", key)},
		"Prompt text":              {node, llmResolution(base, llm.APIModeChat, "m", "Use "+key+" 100%", key)},
		"Prompt text, encoded":     {node, llmResolution(base, llm.APIModeChat, "m", "Use "+query+" 100%", key)},
		"Connector name":           {node, named},
		"Credential label":         {node, labelled},
		"node with a kind set":     {workflow.Node{ID: "n", Name: key, Operation: workflow.KindLLM, ConnectorID: "c"}, okLLM},
		"node name":                {workflow.Node{ID: "n", Name: key, ConnectorID: "c"}, okLLM},
		"node ID":                  {workflow.Node{ID: key, ConnectorID: "c"}, okLLM},
		"ports key":                {workflow.Node{ID: "n", ConnectorID: "c", Ports: map[string]workflow.Ports{key: {}}}, okLLM},
		"number":                   {workflow.Node{ID: "n", ConnectorID: "c", DisplayID: 12345678}, llmResolution(base, llm.APIModeChat, "m", "p", "12345678")},
	} {
		t.Run(name, func(t *testing.T) {
			// The other node comes first, so its Connector's own Credential is not the one that matches.
			nodes := []workflow.Node{{ID: "other", ConnectorID: "c0"}, c.node}
			raw, err := snapshotDefinitions(nodes, map[string]nodeResolution{
				"other": llmResolution(base, llm.APIModeChat, "m", "p", "unrelated/../key"), strings.TrimSpace(c.node.ID): c.res,
			})
			if raw != nil || (!errors.Is(err, errDefinitionURL) && !errors.Is(err, refusedCredentialText)) || strings.Contains(err.Error(), key) {
				t.Fatalf("record = %q, error = %v; want a fixed refusal", raw, err)
			}
		})
	}
}

func TestSnapshotRefusesAnUnknownRequest(t *testing.T) {
	const base = "https://provider.example.test"
	ocr, provider := foundryResolution(base, "m"), llmResolution(base, llm.APIModeChat, "m", "p", fakeKey)
	ocr.ocr.provider, provider.connector.ProviderType = "other_ocr", "other_llm"
	for name, res := range map[string]nodeResolution{
		"OCR provider": ocr, "LLM provider": provider, "API mode": llmResolution(base, "other", "m", "p", fakeKey),
	} {
		raw, err := snapshotDefinitions([]workflow.Node{{ID: "n"}}, map[string]nodeResolution{"n": res})
		if raw != nil || !errors.Is(err, errDefinitionRequest) {
			t.Errorf("%s: record = %s, error = %v", name, raw, err)
		}
	}
}

func TestSnapshotMarksAnUnresolvedConnector(t *testing.T) {
	nodes := []workflow.Node{{ID: "gone", ConnectorID: "c1"}, {ID: "blank", ConnectorID: "c3"}}
	blank := llmResolution("https://llm.example.test", llm.APIModeChat, "m", "p", " ")
	blank.llm.promptVersion = nil
	raw, err := snapshotDefinitions(nodes, map[string]nodeResolution{"gone": {err: errors.New("detail not to store")}, "blank": blank})
	if err != nil || !strings.HasSuffix(string(raw), `"gone":{"unresolved":true}},"prompts":{}}`) {
		t.Fatalf("record = %s, error = %v", raw, err)
	}
}

// Its Credential was never read, so nothing can show that the name and label are free of it.
func TestSnapshotOmitsTextItCannotCheckForAnUnresolvedConnector(t *testing.T) {
	res := nodeResolution{kind: workflow.KindLLM, connector: savedConnector("openai", llm.APIModeChat), err: errDisabledModel}
	res.connector.name, res.connector.credentialLabel = "Gateway unread-key", "unread-key"
	raw, err := snapshotDefinitions([]workflow.Node{{ID: "n", ConnectorID: "c"}}, map[string]nodeResolution{"n": res})
	if err != nil || !strings.Contains(string(raw), `"connectors":{"n":{"kind":"llm","unresolved":true,"provider":"openai"}}`) {
		t.Fatalf("record = %s, error = %v", raw, err)
	}
}
