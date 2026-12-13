package workflow

import "slices"

func validSide(s string) bool {
	return s == "left" || s == "right" || s == "top" || s == "bottom"
}

func validateSettings(nodes []Node, byID map[string]int) error {
	displays := make(map[int]bool)
	for _, n := range nodes {
		if err := validateNodeSettings(n, displays); err != nil {
			return err
		}
		if err := validateNodeReferences(n, nodes, byID); err != nil {
			return err
		}
	}
	return nil
}

func validateNodeSettings(n Node, displays map[int]bool) error {
	if err := validateDisplaySettings(n, displays); err != nil {
		return err
	}
	if err := validateOperationFields(n); err != nil {
		return err
	}
	switch n.Operation {
	case Display, Convert:
	case "":
		if err := validateFormat(n.Format); err != nil {
			return err
		}
	default:
		return ErrInvalid
	}
	return validatePorts(n)
}

func validateDisplaySettings(n Node, displays map[int]bool) error {
	if n.Operation != Display {
		if n.DisplayID != 0 || n.Inactive {
			return ErrInvalid
		}
		return nil
	}
	if n.DisplayID < 1 || n.DisplayID > 9007199254740991 || displays[n.DisplayID] {
		return ErrInvalid
	}
	displays[n.DisplayID] = true
	return nil
}

func validateOperationFields(n Node) error {
	if n.Operation == "" {
		return nil
	}
	if n.ConnectorID != "" || n.ModelID != "" || n.PromptID != "" || n.Format != "" || len(n.InputNodeIDs) != 1 {
		return ErrInvalid
	}
	return nil
}

func validateFormat(format string) error {
	if format == "" || format == "text" || format == "toon" || format == "json" {
		return nil
	}
	return ErrInvalid
}

func validatePorts(n Node) error {
	for id, p := range n.Ports {
		if !slices.Contains(n.InputNodeIDs, id) || !validSide(p.Source) || !validSide(p.Target) {
			return ErrInvalid
		}
	}
	return nil
}

func validateNodeReferences(n Node, nodes []Node, byID map[string]int) error {
	for _, id := range n.InputNodeIDs {
		i, ok := byID[id]
		if !ok || nodes[i].Operation == Display {
			return ErrInvalid
		}
		if n.Operation == Convert && nodes[i].Format != "toon" {
			return ErrInvalid
		}
	}
	return nil
}
