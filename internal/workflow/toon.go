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
	raw = unwrapTOONFence(raw)
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("the TOON response is empty")
	}
	value, err := toon.DecodeString(raw)
	if err != nil {
		return "", err
	}
	if err := validateDecodedTOON(value); err != nil {
		return "", err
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

func unwrapTOONFence(raw string) string {
	opening, body, _ := strings.Cut(strings.TrimSpace(raw), "\n")
	content, closed := strings.CutSuffix(body, "\n```")
	if closed && strings.TrimSpace(opening) == "```toon" {
		return content
	}
	return raw
}

func validateDecodedTOON(value any) error {
	switch decoded := value.(type) {
	case map[string]any:
		if len(decoded) == 0 {
			return errors.New("the TOON object has no fields")
		}
	case []any:
	default:
		return fmt.Errorf("expected a TOON object or array, got %T", value)
	}
	return nil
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
		return restoreObjectNumbers(v, shadow, depth, budget)
	case []any:
		return restoreArrayNumbers(v, shadow, depth, budget)
	}
	return nil
}

func restoreObjectNumbers(value map[string]any, shadow any, depth int, budget *int) error {
	fields, _ := shadow.(map[string]any)
	for key, item := range value {
		*budget -= len(key)
		if *budget < 0 {
			return errors.New("expanded TOON field names exceed the 8 MiB limit")
		}
		restored, err := exactValue(item, fields[key], depth+1, budget)
		if err != nil {
			return fmt.Errorf("field %q: %w", key, err)
		}
		value[key] = restored
	}
	return nil
}

func restoreArrayNumbers(value []any, shadow any, depth int, budget *int) error {
	items, _ := shadow.([]any)
	for i, item := range value {
		var other any
		if i < len(items) {
			other = items[i]
		}
		restored, err := exactValue(item, other, depth+1, budget)
		if err != nil {
			return fmt.Errorf("item %d: %w", i+1, err)
		}
		value[i] = restored
	}
	return nil
}
