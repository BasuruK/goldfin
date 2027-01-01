package probe

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/workflow"
)

// definitionsFormat must rise when this JSON shape or the request a provider client sends changes (ADR 0017),
// so a reader can tell older Runs apart.
const definitionsFormat = 1

const authPlaceholder = "{{credential}}"

// maxPercentDecodes bounds the scan. Text that needs this many passes to decode is refused, even if it is clean.
const maxPercentDecodes = 5

// refusedCredentialText is a refusal, not a fault: the operator can fix it. It names no node and no value,
// because either could be the Credential.
const refusedCredentialText refusal = "A Connector's Credential also appears in this Workflow's own text, such as a name, " +
	"a Prompt or a Connector setting, so it cannot be copied into a Run. A short or common Credential can cause this."

// Neither can follow a normal Connector save, so they stay faults.
var (
	errDefinitionURL     = errors.New("a Connector URL cannot be copied into a Run")
	errDefinitionRequest = errors.New("a Connector sends a request that a Run cannot describe")
)

// runDefinitions is what a Run keeps of the Workflow it ran (ADR 0008). Connectors and Prompts are keyed by trimmed node ID.
type runDefinitions struct {
	FormatVersion int                            `json:"formatVersion"`
	Graph         definitionGraph                `json:"graph"`
	Connectors    map[string]connectorDefinition `json:"connectors"`
	Prompts       map[string]promptDefinition    `json:"prompts"`
}

type definitionGraph struct {
	Nodes []workflow.Node `json:"nodes"`
}

// connectorDefinition is the request a node sends, without its body. An unresolved one has only its
// kind and provider: its name and label are free text that cannot be checked for a Credential that was never read.
type connectorDefinition struct {
	Kind       string            `json:"kind,omitempty"`
	Unresolved bool              `json:"unresolved,omitempty"`
	Provider   string            `json:"provider,omitempty"`
	Name       string            `json:"name,omitempty"`
	Credential *credentialUsed   `json:"credential,omitempty"`
	APIMode    string            `json:"apiMode,omitempty"`
	APIVersion string            `json:"apiVersion,omitempty"`
	ModelID    string            `json:"modelId,omitempty"`
	Method     string            `json:"method,omitempty"`
	URL        string            `json:"url,omitempty"`
	Headers    map[string]string `json:"headers,omitempty"`
}

// credentialUsed says which Credential a Run used, never its value.
type credentialUsed struct {
	Label string    `json:"label"`
	SetAt time.Time `json:"setAt"`
}

type promptDefinition struct {
	VersionID string `json:"versionId"`
	Version   int    `json:"version"`
	Content   string `json:"content"`
}

// snapshotDefinitions returns the JSON a Run stores, built only from the values its nodes execute with.
// It refuses the whole record when any part of it may contain one of their Credentials.
func snapshotDefinitions(nodes []workflow.Node, resolved map[string]nodeResolution) ([]byte, error) {
	record := runDefinitions{
		FormatVersion: definitionsFormat,
		Graph:         definitionGraph{Nodes: nodes},
		Connectors:    map[string]connectorDefinition{},
		Prompts:       map[string]promptDefinition{},
	}
	var baseURLs, credentials []string
	for _, node := range nodes {
		switch node.Operation {
		case workflow.File, workflow.Dataset, workflow.Convert, workflow.Display:
			continue
		}
		id := strings.TrimSpace(node.ID)
		res := resolved[id]
		definition, baseURL, credential, err := defineConnector(res)
		if err != nil {
			return nil, err
		}
		record.Connectors[id] = definition
		baseURLs = append(baseURLs, baseURL)
		// A blank Credential is refused before any call, and would match every value.
		if strings.TrimSpace(credential) != "" {
			credentials = append(credentials, credential)
		}
		if res.llm != nil && res.llm.promptVersion != nil {
			prompt := res.llm.promptVersion
			record.Prompts[id] = promptDefinition{VersionID: prompt.ID, Version: prompt.Version, Content: prompt.Content}
		}
	}
	// Nodes that share a Connector share its Credential, which needs only one scan.
	slices.Sort(credentials)
	credentials = slices.Compact(credentials)
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	// JoinPath cleans a path, which would alter a Credential such as "a//b" but not remove it.
	inBaseURL := slices.ContainsFunc(baseURLs, func(baseURL string) bool { return mayContainAny(baseURL, credentials) })
	if inBaseURL || holdsCredential(raw, credentials) {
		return nil, refusedCredentialText
	}
	return raw, nil
}

var llmPaths = map[string][]string{
	llm.APIModeResponses: {"responses"},
	llm.APIModeChat:      {"chat", "completions"},
}

// defineConnector mirrors the request each provider client builds; TestSnapshotMatchesTheRequestSent holds them together.
func defineConnector(res nodeResolution) (def connectorDefinition, baseURL, credential string, err error) {
	if res.llm == nil && res.ocr == nil {
		return connectorDefinition{Kind: res.kind, Unresolved: true, Provider: res.connector.ProviderType}, "", "", nil
	}
	def = identifyConnector(res)
	var path []string
	switch {
	case res.llm != nil:
		cfg := res.llm.cfg
		baseURL, credential = cfg.BaseURL, cfg.Credential
		def.APIMode, def.ModelID = cfg.APIMode, cfg.Model
		path = llmPaths[cfg.APIMode]
	case res.ocr.provider == "azure_document_intelligence":
		cfg := res.ocr.azure
		baseURL, credential = cfg.BaseURL, cfg.Credential
		def.APIVersion, def.ModelID = cfg.APIVersion, "prebuilt-read"
		path = []string{"documentintelligence", "documentModels", "prebuilt-read:analyze"}
	case res.ocr.provider == "azure_foundry":
		cfg := res.ocr.foundry
		baseURL, credential = cfg.BaseURL, cfg.Credential
		def.ModelID = cfg.Model
		path = []string{"providers", "mistral", "azure", "ocr"}
	}
	if path == nil || res.connector.Kind() != res.kind {
		return connectorDefinition{}, "", "", errDefinitionRequest
	}
	// Every client applies these URL rules. A Credential in the URL is left to the scan, whose refusal explains it.
	endpoint, ok := llm.SafeURL(baseURL)
	if !ok {
		return connectorDefinition{}, "", "", errDefinitionURL
	}
	endpoint = endpoint.JoinPath(path...)
	def.Method = http.MethodPost
	def.Headers = map[string]string{"Authorization": "Bearer " + authPlaceholder, "Content-Type": "application/json"}
	if def.APIVersion != "" {
		query := endpoint.Query()
		query.Set("api-version", def.APIVersion)
		endpoint.RawQuery = query.Encode()
		// Content-Type is each Document's own type, so it is not part of the definition.
		def.Headers = map[string]string{"Ocp-Apim-Subscription-Key": authPlaceholder}
	}
	def.URL = endpoint.String()
	return def, baseURL, credential, nil
}

func identifyConnector(res nodeResolution) connectorDefinition {
	def := connectorDefinition{Kind: res.kind, Provider: res.connector.ProviderType, Name: res.connector.name}
	if setAt := res.connector.credentialSetAt; setAt != nil {
		def.Credential = &credentialUsed{Label: res.connector.credentialLabel, SetAt: *setAt}
	}
	return def
}

// holdsCredential checks every decoded JSON token, keys and numbers included, so JSON escapes cannot hide a Credential.
func holdsCredential(raw []byte, credentials []string) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	for {
		token, err := dec.Token()
		if err != nil {
			return !errors.Is(err, io.EOF) // Unread text cannot be shown to be clean.
		}
		if mayContainAny(fmt.Sprint(token), credentials) {
			return true
		}
	}
}

func mayContainAny(text string, credentials []string) bool {
	return slices.ContainsFunc(credentials, func(credential string) bool { return mayContain(text, credential) })
}

var percentEscape = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

// mayContain ignores case, since a host does, and looks under each layer of percent-encoding.
func mayContain(text, credential string) bool {
	fold := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "+", " ")) }
	for range maxPercentDecodes {
		if strings.Contains(fold(text), fold(credential)) {
			return true
		}
		decoded := percentEscape.ReplaceAllStringFunc(text, func(escape string) string {
			b, _ := hex.DecodeString(escape[1:])
			return string(b)
		})
		if decoded == text {
			return false
		}
		text = decoded
	}
	return true
}
