package workflow_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/BasuruK/goldfin/internal/workflow"
)

func FuzzValidateWorkflow(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0, 1, 2})
	f.Add([]byte{0, 0, 0x31})

	catalog := baseCatalog()
	f.Fuzz(func(t *testing.T, wiring []byte) {
		graph := validLinearGraph()
		for _, inputs := range wiring[:min(len(wiring), 8)] {
			node := graph.Nodes[1]
			count := len(graph.Nodes)
			node.ID = strconv.Itoa(count)
			node.Name = "Extract " + node.ID
			parent := 1 + int(inputs&0x0f)%(count-1)
			secondParent := int(inputs>>4) % count
			node.InputNodeIDs = []string{graph.Nodes[parent].ID}
			if secondParent != parent {
				node.InputNodeIDs = append(node.InputNodeIDs, graph.Nodes[secondParent].ID)
			}
			graph.Nodes = append(graph.Nodes, node)
		}

		reversed := workflow.Graph{Name: graph.Name, Nodes: slices.Clone(graph.Nodes)}
		slices.Reverse(reversed.Nodes)
		_, order, err := workflow.Validate(reversed, catalog)
		if err != nil || len(order) != len(graph.Nodes) {
			t.Fatalf("DAG with %d nodes: order %v, error %v", len(graph.Nodes), order, err)
		}
		positions := make(map[string]int, len(order))
		for i, id := range order {
			positions[id] = i
		}
		for _, node := range graph.Nodes {
			position, ok := positions[node.ID]
			if !ok {
				t.Fatalf("node %q missing from order %v", node.ID, order)
			}
			for _, input := range node.InputNodeIDs {
				if positions[input] >= position {
					t.Fatalf("input %q must precede node %q in order %v", input, node.ID, order)
				}
			}
		}

		if len(wiring) == 0 {
			return
		}
		// Every added LLM depends on the first LLM, so this edge closes a cycle.
		last := graph.Nodes[len(graph.Nodes)-1].ID
		graph.Nodes[1].InputNodeIDs = append(graph.Nodes[1].InputNodeIDs, last)
		if _, _, err := workflow.Validate(graph, catalog); !errors.Is(err, workflow.ErrInvalid) {
			t.Fatalf("cycle: want %v, got %v", workflow.ErrInvalid, err)
		}
	})
}
