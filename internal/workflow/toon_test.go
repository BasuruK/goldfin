package workflow_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/BasuruK/goldfin/internal/workflow"
)

func TestToJSON(t *testing.T) {
	input := `invoice:
  total: 12345678901234567890.10
  paid: false
  tags[2]: "one,two",three
  items[1]{sku,qty}:
    "001",3`
	got, err := workflow.ToJSON(input)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, []byte(got)) != nil || compact.String() != `{"invoice":{"items":[{"qty":3,"sku":"001"}],"paid":false,"tags":["one,two","three"],"total":12345678901234567890.10}}` {
		t.Fatalf("%v %s", err, got)
	}
	for _, bad := range []string{"", "not structured", "a: 1\na: 2", "a[1]: 1,2", "a[2]{a,b}:\n  1,2", "a[1]{a,a}:\n  1,2", "a: \"open", "a:\n   b: 1", "a: 3\n  b: 4"} {
		if _, err := workflow.ToJSON(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestToJSONStructuredForms(t *testing.T) {
	const invoice = "header:\n  total: -158.26\nitems[1]{id,qty}:\n  1,2"
	const expected = `{"header":{"total":-158.26},"items":[{"id":1,"qty":2}]}`
	for _, tc := range []struct{ input, want string }{
		{invoice, expected},
		{"```toon\n" + invoice + "\n```", expected},
		{"\r\n```toon\r\ntotal: 12.00\r\n```\r\n", `{"total":12.00}`},
		{`[2|]{sku|amount}:
  "A|B"|9007199254740992
  "001"|9007199254740993`, `[{"amount":9007199254740992,"sku":"A|B"},{"amount":9007199254740993,"sku":"001"}]`},
		{`lines[2]:
  - label: "Invoice \"A\""
    amount: 4.50
  - label: "Part 2"
    amount: -3.10`, `{"lines":[{"amount":4.50,"label":"Invoice \"A\""},{"amount":-3.10,"label":"Part 2"}]}`},
		{`"Invoice 2026": 12.00`, `{"Invoice 2026":12.00}`},
		{"values[2\t]: 1.25\t-2.0", `{"values":[1.25,-2.0]}`},
	} {
		got, err := workflow.ToJSON(tc.input)
		var compact bytes.Buffer
		if err != nil || json.Compact(&compact, []byte(got)) != nil || compact.String() != tc.want {
			t.Errorf("%q: %v got %s, want %s", tc.input, err, got, tc.want)
		}
	}
}

func TestToJSONDiagnostics(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"  \n", "the TOON response is empty"},
		{"```toon\n```", "the TOON response is empty"},
		{"```toon\r\n```\r\n", "the TOON response is empty"},
		{"```toon\ninvoice: A\nitems[3]: 1,2\n```", "line 2: inline array declares 3 values but carries 2"},
		{"```toon\ninvoice: A", "line 1: expected a key-value line"},
		{"```json\ninvoice: A\n```", "line 1: expected a key-value line"},
		{"invoice: A\nitems[3]: 1,2", "line 2: inline array declares 3 values but carries 2"},
		{"invoice: A\ninvoice: B", `line 2: duplicate sibling key "invoice"`},
	} {
		if _, err := workflow.ToJSON(tc.input); err == nil || err.Error() != tc.want {
			t.Errorf("got %v, want %s", err, tc.want)
		}
	}
}
