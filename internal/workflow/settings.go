package workflow

import "slices"

func validSide(s string) bool {
	return s == "left" || s == "right" || s == "top" || s == "bottom"
}

func validateSettings(nodes []Node, byID map[string]int) error {
	displays := make(map[int]bool)
	for _, n := range nodes {
		if n.Operation != Display && (n.DisplayID != 0 || n.Inactive) {
			return ErrInvalid
		}
		if n.Operation != "" && (n.ConnectorID != "" || n.ModelID != "" || n.PromptID != "" || n.Format != "" || len(n.InputNodeIDs) != 1) {
			return ErrInvalid
		}
		switch n.Operation {
		case Display:
			if n.DisplayID < 1 || n.DisplayID > 9007199254740991 || displays[n.DisplayID] {
				return ErrInvalid
			}
			displays[n.DisplayID] = true
		case Convert:
		case "":
			if n.Format != "" && n.Format != "text" && n.Format != "toon" && n.Format != "json" {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
		for id, p := range n.Ports {
			if !slices.Contains(n.InputNodeIDs, id) || !validSide(p.Source) || !validSide(p.Target) {
				return ErrInvalid
			}
		}
		for _, id := range n.InputNodeIDs {
			i, ok := byID[id]
			if !ok || nodes[i].Operation == Display {
				return ErrInvalid
			}
			if n.Operation == Convert && nodes[i].Format != "toon" {
				return ErrInvalid
			}
		}
	}
	return nil
}
