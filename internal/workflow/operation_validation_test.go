package workflow_test

import (
	"errors"
	"testing"

	"github.com/BasuruK/goldfin/internal/workflow"
)

func TestOperationSettingsAgreeOnSaveAndExecution(t *testing.T) {
	cases := []struct {
		name string
		edit func([]workflow.Node)
	}{
		{"connector port with no input", func(nodes []workflow.Node) {
			nodes[1].Ports = map[string]workflow.Ports{"ghost": {Source: "right", Target: "left"}}
		}},
		{"connector port with invalid source", func(nodes []workflow.Node) {
			nodes[1].Ports = map[string]workflow.Ports{"a": {Source: "middle", Target: "left"}}
		}},
		{"operation with connector", func(nodes []workflow.Node) { nodes[2].ConnectorID = "llm" }},
		{"operation with model", func(nodes []workflow.Node) { nodes[2].ModelID = "gpt-4o" }},
		{"operation with prompt", func(nodes []workflow.Node) { nodes[2].PromptID = "p1" }},
		{"operation with format", func(nodes []workflow.Node) { nodes[2].Format = "toon" }},
		{"operation with two inputs", func(nodes []workflow.Node) { nodes[2].InputNodeIDs = []string{"a", "b"} }},
		{"unknown operation", func(nodes []workflow.Node) { nodes[2].Operation = "unknown" }},
		{"unknown format", func(nodes []workflow.Node) { nodes[1].Format = "yaml" }},
		{"connector with Display ID", func(nodes []workflow.Node) { nodes[1].DisplayID = 1 }},
		{"connector with inactive flag", func(nodes []workflow.Node) { nodes[1].Inactive = true }},
		{"Display ID exceeds safe integer", func(nodes []workflow.Node) { nodes[2].DisplayID = 9007199254740992 }},
		{"missing upstream node", func(nodes []workflow.Node) { nodes[2].InputNodeIDs = []string{"missing"} }},
		{"Display used as an upstream node", func(nodes []workflow.Node) {
			nodes[2].InputNodeIDs = []string{"a"}
			nodes[1].InputNodeIDs = []string{"c"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			graph := validLinearGraph()
			graph.Nodes = append(graph.Nodes, workflow.Node{
				ID: "c", Name: "Result", Operation: workflow.Display, DisplayID: 1, InputNodeIDs: []string{"b"},
			})
			tc.edit(graph.Nodes)
			if _, _, err := workflow.Validate(graph, baseCatalog()); !errors.Is(err, workflow.ErrInvalid) {
				t.Fatalf("save accepted invalid graph: %v", err)
			}
			if _, err := workflow.ExecutionOrder(graph); !errors.Is(err, workflow.ErrInvalid) {
				t.Fatalf("execution accepted invalid graph: %v", err)
			}
		})
	}
}

func TestWorkflowAcceptsSupportedConnectorFormatsAndDisplayIDLimits(t *testing.T) {
	for _, format := range []string{"", "text", "toon", "json"} {
		for _, id := range []int{1, 9007199254740991} {
			graph := validLinearGraph()
			graph.Nodes[1].Format = format
			graph.Nodes[1].Ports = map[string]workflow.Ports{"a": {Source: "right", Target: "left"}}
			graph.Nodes = append(graph.Nodes, workflow.Node{
				ID: "c", Name: "Result", Operation: workflow.Display, DisplayID: id, InputNodeIDs: []string{"b"},
			})
			got, _, err := workflow.Validate(graph, baseCatalog())
			if err != nil || got.Nodes[1].Format != format || got.Nodes[2].DisplayID != id {
				t.Fatalf("format %q, Display ID %d: %v", format, id, err)
			}
		}
	}
}

func TestOperationsStillRequireValidNodeIdentityAndSource(t *testing.T) {
	catalog := baseCatalog()
	catalog.connectors["unsupported"] = workflow.ConnectorInfo{ProviderType: "unknown"}
	for _, edit := range []func([]workflow.Node){
		func(nodes []workflow.Node) { nodes[0].ID = "" },
		func(nodes []workflow.Node) { nodes[0].Name = "" },
		func(nodes []workflow.Node) { nodes[0].ConnectorID = "" },
		func(nodes []workflow.Node) { nodes[0].ConnectorID = "missing" },
		func(nodes []workflow.Node) { nodes[0].ConnectorID = "unsupported" },
		func(nodes []workflow.Node) { nodes[0].Format = "text" },
		func(nodes []workflow.Node) { nodes[2].InputNodeIDs = []string{"c"} },
	} {
		graph := validLinearGraph()
		graph.Nodes = append(graph.Nodes, workflow.Node{
			ID: "c", Name: "Result", Operation: workflow.Display, DisplayID: 1, InputNodeIDs: []string{"b"},
		})
		edit(graph.Nodes)
		if _, _, err := workflow.Validate(graph, catalog); !errors.Is(err, workflow.ErrInvalid) {
			t.Fatalf("accepted invalid nodes: %#v, %v", graph.Nodes, err)
		}
	}
}
