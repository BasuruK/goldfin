package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTOONRestoresNumericLexemesWithinBounds(t *testing.T) {
	for _, value := range []struct {
		name   string
		shadow any
	}{
		{"missing", nil}, {"unmarked", "1.00"}, {"invalid", "~word"}, {"unequal", "~2.00"},
	} {
		t.Run(value.name, func(t *testing.T) {
			budget := 12
			if _, err := exactValue(float64(1), value.shadow, 0, &budget); err == nil {
				t.Fatal("accepted missing or inconsistent numeric text")
			}
		})
	}
	value := map[string]any{"qty": float64(1)}
	budget := len("qty")
	shadow := map[string]any{"qty": "~1.00"}
	if err := restoreNumbers(value, shadow, 64, &budget); err != nil || budget != 0 || value["qty"] != json.Number("1.00") {
		t.Fatalf("restore at exact limits: %v, budget %d, value %v", err, budget, value)
	}
	if err := restoreNumbers(value, shadow, 65, &budget); err == nil || !strings.Contains(err.Error(), "64 levels") {
		t.Fatalf("deep restore: %v", err)
	}
	if err := restoreNumbers(value, shadow, 0, &budget); err == nil || !strings.Contains(err.Error(), "8 MiB") {
		t.Fatalf("restore beyond field budget: %v", err)
	}
}

func TestTOONRestorationReportsLocationOfMissingNumbers(t *testing.T) {
	for _, tc := range []struct {
		value any
		part  string
	}{
		{map[string]any{"qty": float64(1)}, `field "qty"`},
		{[]any{float64(1)}, "item 1"},
	} {
		budget := 12
		if err := restoreNumbers(tc.value, nil, 0, &budget); err == nil || !strings.Contains(err.Error(), tc.part) {
			t.Fatalf("want %s in %v", tc.part, err)
		}
	}
}
