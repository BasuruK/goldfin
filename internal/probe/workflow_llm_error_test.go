package probe

import (
	"errors"
	"net/http"
	"testing"

	"github.com/BasuruK/goldfin/internal/llm"
)

func TestWorkflowNodeLLMErrorMapsExpiredAPIKey(t *testing.T) {
	err := llm.HTTPStatusError{Status: http.StatusUnauthorized, Code: "expired_secret_key"}
	got := workflowNodeLLMError(err)
	want := "LLM Connector API key has expired. Update it in Connectors."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestWorkflowNodeLLMErrorFallsBackForUnknown401(t *testing.T) {
	err := llm.HTTPStatusError{Status: http.StatusUnauthorized, Code: "account_deactivated"}
	got := workflowNodeLLMError(err)
	if got != "LLM Connector returned HTTP 401." {
		t.Fatalf("got %q", got)
	}
}

func TestWorkflowNodeLLMErrorWrapsHTTPStatusError(t *testing.T) {
	wrapped := errors.Join(errors.New("upstream"), llm.HTTPStatusError{Status: http.StatusUnauthorized, Code: "invalid_api_key"})
	got := workflowNodeLLMError(wrapped)
	want := "LLM Connector API key is invalid. Update it in Connectors."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
