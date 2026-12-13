package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/toon-format/toon-go"
)

// ToJSON requires a structured response so plain model prose cannot pass as TOON.
func ToJSON(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("the TOON response is empty")
	}
	value, err := toon.DecodeString(raw)
	if err != nil {
		return "", err
	}
	switch v := value.(type) {
	case map[string]any:
		if len(v) == 0 {
			return "", errors.New("the TOON object has no fields")
		}
	case []any:
	default:
		return "", fmt.Errorf("expected a TOON object or array, got %T", value)
	}

	// Decode a marked copy to recover the exact digits where toon-go returns float64.
	marked := numericField.ReplaceAllStringFunc(raw, func(token string) string {
		if token[0] == '"' {
			return token
		}
		return token[:1] + "~" + token[1:]
	})
	var shadow any
	if marked != raw {
		shadow, err = toon.DecodeString(marked)
		if err != nil {
			return "", fmt.Errorf("while preserving numeric precision: %w", err)
		}
	}
	budget := 8 << 20
	if err := restoreNumbers(value, shadow, 0, &budget); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	return string(data), err
}

// Skip quoted keys and strings, and leave array counts following '[' intact.
var numericField = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[ :\t,|]-?[0-9]`)

func exactValue(value, shadow any, depth int, budget *int) (any, error) {
	number, ok := value.(float64)
	if !ok {
		return value, restoreNumbers(value, shadow, depth, budget)
	}
	token, ok := shadow.(string)
	if !ok || !strings.HasPrefix(token, "~") {
		return nil, errors.New("could not locate the original TOON number")
	}
	lexeme := token[1:]
	parsed, err := strconv.ParseFloat(lexeme, 64)
	if err != nil || parsed != number {
		return nil, errors.New("the original TOON number does not match the decoded value")
	}
	return json.Number(lexeme), nil
}

// Bound recursive nesting and repeated table keys before expanding to JSON.
func restoreNumbers(value, shadow any, depth int, budget *int) error {
	if depth > 64 {
		return errors.New("TOON nesting exceeds the limit of 64 levels")
	}
	switch v := value.(type) {
	case map[string]any:
		fields, _ := shadow.(map[string]any)
		for k, item := range v {
			*budget -= len(k)
			if *budget < 0 {
				return errors.New("expanded TOON field names exceed the 8 MiB limit")
			}
			restored, err := exactValue(item, fields[k], depth+1, budget)
			if err != nil {
				return fmt.Errorf("field %q: %w", k, err)
			}
			v[k] = restored
		}
	case []any:
		items, _ := shadow.([]any)
		for i, item := range v {
			var other any
			if i < len(items) {
				other = items[i]
			}
			restored, err := exactValue(item, other, depth+1, budget)
			if err != nil {
				return fmt.Errorf("item %d: %w", i+1, err)
			}
			v[i] = restored
		}
	}
	return nil
}
