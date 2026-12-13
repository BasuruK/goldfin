// Package workflow validates saved Workflow graphs before persistence.
package workflow

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// ErrInvalid marks a structurally invalid Workflow or node wiring.
var ErrInvalid = errors.New("invalid workflow")

// ErrMissingReference marks a Connector or Prompt id that does not exist.
var ErrMissingReference = errors.New("missing workflow reference")

// Position is where a node sits on the editor canvas. A node saved before
// positions existed has none.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// UnmarshalJSON requires both coordinates as numbers and refuses any other key.
// A null coordinate is refused: encoding/json leaves a float64 untouched for null.
func (p *Position) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return ErrInvalid
	}
	x, hasX := fields["x"]
	y, hasY := fields["y"]
	if !hasX || !hasY || len(fields) != 2 {
		return ErrInvalid
	}
	if err := decodeCoordinate(x, &p.X); err != nil {
		return ErrInvalid
	}
	return decodeCoordinate(y, &p.Y)
}

func decodeCoordinate(raw json.RawMessage, into *float64) error {
	var value *float64
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return ErrInvalid
	}
	*into = *value
	return nil
}

type Ports struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

const (
	Convert = "toon-json"
	Display = "display"
)

// Node runs a Connector or a built-in operation.
type Node struct {
	Operation    string           `json:"operation,omitempty"`
	Format       string           `json:"format,omitempty"`
	DisplayID    int              `json:"displayId,omitempty"`
	Inactive     bool             `json:"inactive,omitempty"`
	Ports        map[string]Ports `json:"ports,omitempty"`
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	ConnectorID  string           `json:"connectorId"`
	ModelID      string           `json:"modelId,omitempty"`
	PromptID     string           `json:"promptId,omitempty"`
	InputNodeIDs []string         `json:"inputNodeIds"`
	Position     *Position        `json:"position,omitempty"`
}

// MarshalJSON always emits inputNodeIds as a JSON array, never null.
func (n Node) MarshalJSON() ([]byte, error) {
	type nodeAlias Node
	copy := nodeAlias(n)
	if copy.InputNodeIDs == nil {
		copy.InputNodeIDs = []string{}
	}
	return json.Marshal(copy)
}

// Graph is the mutable graph fields of a Workflow.
type Graph struct {
	Name  string
	Nodes []Node
}

const maxNameRunes = 80

// ConnectorInfo is the provider kind a persisted Connector needs for node rules.
type ConnectorInfo struct {
	ProviderType string
	LLMApiMode   string
}

const (
	KindOCR = "ocr"
	KindLLM = "llm"
)

// Kind identifies the Stage a provider-backed Connector can run.
func (c ConnectorInfo) Kind() string {
	switch c.ProviderType {
	case "azure_foundry":
		if c.LLMApiMode != "" {
			return KindLLM
		}
		return KindOCR
	case "azure_document_intelligence":
		return KindOCR
	case "openai", "openai_compatible":
		return KindLLM
	default:
		return ""
	}
}

// Catalog answers existence and provider-type questions for referenced ids.
type Catalog interface {
	Connector(id string) (ConnectorInfo, error)
	ModelEnabled(connectorID, modelID string) (bool, error)
	PromptExists(id string) (bool, error)
}

// TopologicalOrder validates g and returns node ids in deterministic execution order.
func TopologicalOrder(g Graph, catalog Catalog) ([]string, error) {
	_, order, err := validate(g, catalog)
	return order, err
}

// Validate checks the graph, returns a normalized graph, and a deterministic topological order of node ids.
func Validate(g Graph, catalog Catalog) (Graph, []string, error) {
	return validate(g, catalog)
}

// ExecutionOrder returns node ids in deterministic topological order for a persisted graph.
// It checks wiring only and does not re-validate Connectors.
func ExecutionOrder(g Graph) ([]string, error) {
	if len(g.Nodes) == 0 {
		return nil, ErrInvalid
	}
	byID := make(map[string]int, len(g.Nodes))
	normalized := make([]Node, len(g.Nodes))
	for i, node := range g.Nodes {
		normalizedNode, err := normalizeNode(node)
		if err != nil {
			return nil, err
		}
		if normalizedNode.ID == "" {
			return nil, ErrInvalid
		}
		if _, ok := byID[normalizedNode.ID]; ok {
			return nil, ErrInvalid
		}
		byID[normalizedNode.ID] = i
		normalized[i] = normalizedNode
	}
	if err := validateSettings(normalized, byID); err != nil {
		return nil, err
	}
	inDegree, edges, err := wireDAG(normalized, byID)
	if err != nil {
		return nil, err
	}
	order, err := topologicalOrder(inDegree, edges)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(order))
	for i, idx := range order {
		out[i] = normalized[idx].ID
	}
	return out, nil
}

func wireDAG(normalized []Node, byID map[string]int) ([]int, [][]int, error) {
	inDegree := make([]int, len(normalized))
	edges := make([][]int, len(normalized))
	for i, node := range normalized {
		seen := make(map[string]struct{}, len(node.InputNodeIDs))
		for _, fromID := range node.InputNodeIDs {
			if fromID == node.ID {
				return nil, nil, ErrInvalid
			}
			if _, dup := seen[fromID]; dup {
				return nil, nil, ErrInvalid
			}
			seen[fromID] = struct{}{}
			fromIdx, ok := byID[fromID]
			if !ok {
				return nil, nil, ErrInvalid
			}
			inDegree[i]++
			edges[fromIdx] = append(edges[fromIdx], i)
		}
	}
	return inDegree, edges, nil
}

// NormalizeName applies the same name rules to a Workflow save and a rename.
func NormalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	return name, rejectText(name, maxNameRunes)
}

func validate(g Graph, catalog Catalog) (Graph, []string, error) {
	name, err := NormalizeName(g.Name)
	if err != nil {
		return Graph{}, nil, err
	}
	byID := make(map[string]int, len(g.Nodes))
	byName := make(map[string]struct{}, len(g.Nodes))
	normalized := make([]Node, len(g.Nodes))
	for i, node := range g.Nodes {
		normalizedNode, err := normalizeNode(node)
		if err != nil {
			return Graph{}, nil, err
		}
		if normalizedNode.ID == "" || normalizedNode.Name == "" || (normalizedNode.Operation == "" && normalizedNode.ConnectorID == "") {
			return Graph{}, nil, ErrInvalid
		}
		if _, ok := byID[normalizedNode.ID]; ok {
			return Graph{}, nil, ErrInvalid
		}
		if _, ok := byName[normalizedNode.Name]; ok {
			return Graph{}, nil, ErrInvalid
		}
		byID[normalizedNode.ID] = i
		byName[normalizedNode.Name] = struct{}{}
		normalized[i] = normalizedNode
	}
	inDegree := make([]int, len(normalized))
	edges := make([][]int, len(normalized))
	if err := validateSettings(normalized, byID); err != nil {
		return Graph{}, nil, err
	}
	for i, node := range normalized {
		if err := validateNode(node, catalog, byID, &inDegree, &edges, i); err != nil {
			return Graph{}, nil, err
		}
	}
	order, err := topologicalOrder(inDegree, edges)
	if err != nil {
		return Graph{}, nil, err
	}
	out := make([]string, len(order))
	for i, idx := range order {
		out[i] = normalized[idx].ID
	}
	return Graph{Name: name, Nodes: normalized}, out, nil
}

func validateNode(node Node, catalog Catalog, byID map[string]int, inDegree *[]int, edges *[][]int, index int) error {
	if node.Operation != "" {
		return validateInputs(roleLLM, node.ID, node.InputNodeIDs, byID, inDegree, edges, index)
	}
	info, err := catalog.Connector(node.ConnectorID)
	if errors.Is(err, ErrMissingReference) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	role := connectorRole(info)
	if role == roleUnknown || (role != roleLLM && node.Format != "") {
		return ErrInvalid
	}
	if err := validateConnectorFields(role, info.ProviderType, node.ModelID, node.PromptID, node.ConnectorID, catalog); err != nil {
		return err
	}
	return validateInputs(role, node.ID, node.InputNodeIDs, byID, inDegree, edges, index)
}

func normalizeNode(node Node) (Node, error) {
	for _, raw := range []string{node.ID, node.Name, node.ConnectorID, node.ModelID, node.PromptID} {
		if strings.ContainsRune(raw, 0) {
			return Node{}, ErrInvalid
		}
	}
	inputs := []string{}
	for _, raw := range node.InputNodeIDs {
		if strings.ContainsRune(raw, 0) {
			return Node{}, ErrInvalid
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return Node{}, ErrInvalid
		}
		inputs = append(inputs, trimmed)
	}
	return Node{
		Operation: node.Operation, Format: node.Format, DisplayID: node.DisplayID, Inactive: node.Inactive, Ports: node.Ports,
		ID:           strings.TrimSpace(node.ID),
		Name:         strings.TrimSpace(node.Name),
		ConnectorID:  strings.TrimSpace(node.ConnectorID),
		ModelID:      strings.TrimSpace(node.ModelID),
		PromptID:     strings.TrimSpace(node.PromptID),
		InputNodeIDs: inputs,
		Position:     node.Position,
	}, nil
}

func rejectText(text string, maxRunes int) error {
	if text == "" || utf8.RuneCountInString(text) > maxRunes || strings.ContainsRune(text, 0) {
		return ErrInvalid
	}
	return nil
}

type nodeRole int

const (
	roleUnknown nodeRole = iota
	roleDocument
	roleLLM
)

func connectorRole(connector ConnectorInfo) nodeRole {
	if connector.ProviderType == "web_request" {
		return roleDocument
	}
	switch connector.Kind() {
	case KindOCR:
		return roleDocument
	case KindLLM:
		return roleLLM
	default:
		return roleUnknown
	}
}

func connectorHasModels(providerType string) bool {
	switch providerType {
	case "openai", "openai_compatible", "azure_foundry":
		return true
	default:
		return false
	}
}

func validateConnectorFields(role nodeRole, providerType, modelID, promptID, connectorID string, catalog Catalog) error {
	hasModels := connectorHasModels(providerType)
	switch role {
	case roleDocument:
		if promptID != "" {
			return ErrInvalid
		}
		if hasModels {
			if modelID == "" {
				return ErrInvalid
			}
			enabled, err := catalog.ModelEnabled(connectorID, modelID)
			if err != nil {
				return err
			}
			if !enabled {
				return ErrInvalid
			}
		} else if modelID != "" {
			return ErrInvalid
		}
	case roleLLM:
		if promptID == "" {
			return ErrInvalid
		}
		exists, err := catalog.PromptExists(promptID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrInvalid
		}
		if !hasModels || modelID == "" {
			return ErrInvalid
		}
		enabled, err := catalog.ModelEnabled(connectorID, modelID)
		if err != nil {
			return err
		}
		if !enabled {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	return nil
}

func validateInputs(role nodeRole, selfID string, inputs []string, byID map[string]int, inDegree *[]int, edges *[][]int, target int) error {
	switch role {
	case roleDocument:
		if len(inputs) != 0 {
			return ErrInvalid
		}
	case roleLLM:
		if len(inputs) == 0 {
			return ErrInvalid
		}
	}
	seen := make(map[string]struct{}, len(inputs))
	for _, fromID := range inputs {
		if fromID == selfID {
			return ErrInvalid
		}
		if _, dup := seen[fromID]; dup {
			return ErrInvalid
		}
		seen[fromID] = struct{}{}
		fromIdx, ok := byID[fromID]
		if !ok {
			return ErrInvalid
		}
		(*inDegree)[target]++
		(*edges)[fromIdx] = append((*edges)[fromIdx], target)
	}
	return nil
}

func topologicalOrder(inDegree []int, edges [][]int) ([]int, error) {
	n := len(inDegree)
	deg := append([]int(nil), inDegree...)
	ready := make([]int, 0, n)
	for i, d := range deg {
		if d == 0 {
			ready = append(ready, i)
		}
	}
	order := make([]int, 0, n)
	for len(order) < n {
		if len(ready) == 0 {
			return nil, ErrInvalid
		}
		bestPos := 0
		for j := 1; j < len(ready); j++ {
			if ready[j] < ready[bestPos] {
				bestPos = j
			}
		}
		i := ready[bestPos]
		ready = append(ready[:bestPos], ready[bestPos+1:]...)
		order = append(order, i)
		for _, to := range edges[i] {
			deg[to]--
			if deg[to] == 0 {
				ready = append(ready, to)
			}
		}
	}
	return order, nil
}
