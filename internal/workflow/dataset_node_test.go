package workflow_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/BasuruK/goldfin/internal/workflow"
)

// datasetGraph feeds one Dataset node to an OCR node, and both to an LLM node.
func datasetGraph() workflow.Graph {
	graph := validLinearGraph()
	graph.Nodes[0].InputNodeIDs = []string{"s"}
	graph.Nodes[1].InputNodeIDs = []string{"s", "a"}
	graph.Nodes = append(graph.Nodes, workflow.Node{ID: "s", Name: "Invoices", Operation: "dataset", DatasetID: "d1"})
	return graph
}

func TestDatasetNodeIsTheDocumentSourceAndKeepsItsSettings(t *testing.T) {
	for stored, fail := range map[string]bool{
		`{"id":"s","name":"Invoices","operation":"dataset","datasetId":"d1","inputNodeIds":[]}`:                        false,
		`{"id":"s","name":"Invoices","operation":"dataset","datasetId":"d1","failOnRateLimit":true,"inputNodeIds":[]}`: true,
		// A new node is saved before a Dataset is chosen.
		`{"id":"s","name":"Invoices","operation":"dataset","inputNodeIds":[]}`: false,
	} {
		graph := datasetGraph()
		graph.Nodes[2] = workflow.Node{}
		if err := json.Unmarshal([]byte(stored), &graph.Nodes[2]); err != nil {
			t.Fatal(err)
		}
		saved, order, err := workflow.Validate(graph, baseCatalog())
		if err != nil || !slices.Equal(order, []string{"s", "a", "b"}) {
			t.Fatalf("%s: save order %v, error %v", stored, order, err)
		}
		if actual, err := workflow.ExecutionOrder(saved); err != nil || !slices.Equal(actual, order) {
			t.Fatalf("%s: execution order %v, error %v", stored, actual, err)
		}
		// A missing rate limit setting means retry, and retry is never written.
		written, err := json.Marshal(saved.Nodes[2])
		if err != nil || saved.Nodes[2].FailOnRateLimit != fail || strings.Contains(string(written), "failOnRateLimit") != fail {
			t.Fatalf("%s: rate limit setting written as %s, %v", stored, written, err)
		}
		if strings.Contains(stored, "datasetId") != strings.Contains(string(written), `"datasetId":"d1"`) {
			t.Fatalf("%s: Dataset ID written as %s", stored, written)
		}
	}
}

func TestAGraphHasOneDocumentSource(t *testing.T) {
	for name, second := range map[string]workflow.Node{
		"a File node beside the Dataset node": {ID: "g", Name: "Document", Operation: "file"},
		"two Dataset nodes":                   {ID: "g", Name: "Receipts", Operation: "dataset", DatasetID: "d2"},
	} {
		t.Run(name, func(t *testing.T) {
			graph := datasetGraph()
			graph.Nodes = append(graph.Nodes, second)
			assertRefused(t, graph)
			// Which source comes first in the saved list makes no difference.
			slices.Reverse(graph.Nodes)
			assertRefused(t, graph)
		})
	}
}

func TestADatasetNodeTakesNoInputsConnectorModelOrPrompt(t *testing.T) {
	for name, edit := range map[string]func(*workflow.Node){
		"input":        func(n *workflow.Node) { n.InputNodeIDs = []string{"a"} },
		"Connector":    func(n *workflow.Node) { n.ConnectorID = "ocr" },
		"model":        func(n *workflow.Node) { n.ModelID = "gpt-4o" },
		"Prompt":       func(n *workflow.Node) { n.PromptID = "p1" },
		"format":       func(n *workflow.Node) { n.Format = "text" },
		"Display ID":   func(n *workflow.Node) { n.DisplayID = 1 },
		"Display flag": func(n *workflow.Node) { n.Inactive = true },
	} {
		t.Run(name, func(t *testing.T) {
			graph := datasetGraph()
			edit(&graph.Nodes[2])
			assertRefused(t, graph)
		})
	}
}

func TestOnlyADatasetNodeHasDatasetSettings(t *testing.T) {
	for name, edit := range map[string]func([]workflow.Node){
		"Connector node with a Dataset":            func(n []workflow.Node) { n[0].DatasetID = "d1" },
		"Connector node with a rate limit setting": func(n []workflow.Node) { n[0].FailOnRateLimit = true },
		"File node with a Dataset":                 func(n []workflow.Node) { n[2].Operation = "file" },
		"File node with a rate limit setting": func(n []workflow.Node) {
			n[2].Operation, n[2].DatasetID, n[2].FailOnRateLimit = "file", "", true
		},
	} {
		t.Run(name, func(t *testing.T) {
			graph := datasetGraph()
			edit(graph.Nodes)
			assertRefused(t, graph)
		})
	}
}

// assertRefused checks that neither the save nor the execution path accepts the graph.
func assertRefused(t *testing.T, graph workflow.Graph) {
	t.Helper()
	if _, _, err := workflow.Validate(graph, baseCatalog()); !errors.Is(err, workflow.ErrInvalid) {
		t.Errorf("save accepted invalid graph: %v", err)
	}
	if _, err := workflow.ExecutionOrder(graph); !errors.Is(err, workflow.ErrInvalid) {
		t.Errorf("execution accepted invalid graph: %v", err)
	}
}

func TestADatasetIDIsCleanedLikeOtherReferences(t *testing.T) {
	graph := datasetGraph()
	graph.Nodes[2].DatasetID = " d1 "
	saved, _, err := workflow.Validate(graph, baseCatalog())
	if err != nil || saved.Nodes[2].DatasetID != "d1" {
		t.Fatalf("saved Dataset ID %q, %v", saved.Nodes[2].DatasetID, err)
	}
	// Postgres refuses a NUL in jsonb, which would turn a bad request into an outage message.
	graph.Nodes[2].DatasetID = "d\x001"
	assertRefused(t, graph)
}

func TestADatasetNodeCannotFeedOperations(t *testing.T) {
	for name, node := range map[string]workflow.Node{
		"Display":     {ID: "v", Name: "View", Operation: "display", DisplayID: 1, InputNodeIDs: []string{"s"}},
		"TOON → JSON": {ID: "v", Name: "Convert", Operation: "toon-json", InputNodeIDs: []string{"s"}},
	} {
		t.Run(name, func(t *testing.T) {
			graph := datasetGraph()
			graph.Nodes = append(graph.Nodes, node)
			assertRefused(t, graph)
		})
	}
}
