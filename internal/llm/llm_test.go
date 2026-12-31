package llm_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/ratelimit"
)

const credential = "synthetic-llm-Credential" // #nosec G101 -- Public synthetic test Credential, with no provider access.
const baseURL = "https://llm.example.test/v1"
const sentinelBody = "SENTINEL_PROVIDER_DETAIL_DO_NOT_LEAK"

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body))}
}

func cfg(mode string) llm.Config {
	return llm.Config{
		BaseURL:    baseURL,
		APIMode:    mode,
		Model:      "gpt-test",
		Credential: credential,
		Prompt:     "Extract fields as JSON.",
	}
}

func TestAResponsesCallSendsThePromptVerbatimAsInstructionsAndNoSchemaShapedKeys(t *testing.T) {
	executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" {
			t.Errorf("path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+credential {
			t.Error("Authorization header")
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Error("Content-Type")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload map[string]json.RawMessage
		if json.Unmarshal(body, &payload) != nil {
			t.Fatal("request body JSON")
		}
		for _, forbidden := range []string{
			"response_format", "json_schema", "schema", "temperature", "max_tokens",
			"max_output_tokens", "top_p", "messages", "format",
		} {
			if _, ok := payload[forbidden]; ok {
				t.Errorf("forbidden key %q in request", forbidden)
			}
		}
		var instructions string
		if json.Unmarshal(payload["instructions"], &instructions) != nil || instructions != "Extract fields as JSON." {
			t.Errorf("instructions: %v", payload["instructions"])
		}
		var input string
		if json.Unmarshal(payload["input"], &input) != nil || input != "document text" {
			t.Error("input")
		}
		var store bool
		if json.Unmarshal(payload["store"], &store) != nil || store {
			t.Error("store")
		}
		return response(http.StatusOK, []byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`)), nil
	}))
	got, err := executor.Complete(t.Context(), cfg(llm.APIModeResponses), "document text")
	if err != nil || got.Content != "ok" {
		t.Fatalf("Complete: %v, %+v", err, got)
	}
}

func TestAChatCallSendsThePromptAsTheSystemMessageAndTheInputAsTheUserMessage(t *testing.T) {
	executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path: %s", r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.Unmarshal(body, &payload) != nil {
			t.Fatal("request body JSON")
		}
		if len(payload.Messages) != 2 || payload.Messages[0].Role != "system" ||
			payload.Messages[0].Content != "Extract fields as JSON." ||
			payload.Messages[1].Role != "user" || payload.Messages[1].Content != "document text" {
			t.Fatalf("messages: %+v", payload.Messages)
		}
		return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)), nil
	}))
	got, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "document text")
	if err != nil || got.Content != "ok" {
		t.Fatalf("Complete: %v, %+v", err, got)
	}
}

func TestChatCallOmitsSystemMessageWhenPromptEmpty(t *testing.T) {
	settings := cfg(llm.APIModeChat)
	settings.Prompt = ""
	executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		if json.Unmarshal(body, &payload) != nil {
			t.Fatal(err)
		}
		if len(payload.Messages) != 1 || payload.Messages[0].Role != "user" {
			t.Fatalf("messages: %+v", payload.Messages)
		}
		return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)), nil
	}))
	if _, err := executor.Complete(t.Context(), settings, "in"); err != nil {
		t.Fatal(err)
	}
}

func TestAnIncompleteResponsesReplyReturnsItsTextWithTheVerbatimStopReason(t *testing.T) {
	body := `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"partial"}]}]}`
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, []byte(body)), nil
	}))
	got, err := executor.Complete(t.Context(), cfg(llm.APIModeResponses), "in")
	if err != nil || got.Content != "partial" || got.Stopped != "max_output_tokens" {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestAChatReplyWithFinishReasonLengthReturnsItsTextWithStoppedLength(t *testing.T) {
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"cut"},"finish_reason":"length"}]}`)), nil
	}))
	got, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
	if err != nil || got.Content != "cut" || got.Stopped != "length" {
		t.Fatalf("got %+v, err %v", got, err)
	}
}

func TestAWellFormedReplyWithNoExtractableTextReturnsAnEmptyResultNotAnError(t *testing.T) {
	for name, body := range map[string]string{
		"responses": `{"output":[{"type":"message","role":"assistant","content":[{"type":"refusal","text":"no"}]}]}`,
		"chat":      `{"choices":[{"message":{"content":null},"finish_reason":"stop"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			mode := llm.APIModeResponses
			if name == "chat" {
				mode = llm.APIModeChat
			}
			executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
				return response(http.StatusOK, []byte(body)), nil
			}))
			got, err := executor.Complete(t.Context(), cfg(mode), "in")
			if err != nil {
				t.Fatal(err)
			}
			if got.Content != "" || got.Stopped != "" {
				t.Fatalf("expected empty Result, got %+v", got)
			}
		})
	}
}

func TestConnectorHTTPMessageMapsKnown401CodesAndFallsBack(t *testing.T) {
	cases := []struct {
		code string
		want string
	}{
		{"expired_secret_key", "LLM Connector API key has expired. Update it in Connectors."},
		{"invalid_api_key", "LLM Connector API key is invalid. Update it in Connectors."},
		{"", "LLM Connector returned HTTP 401."},
		{"other", "LLM Connector returned HTTP 401."},
	}
	for _, tc := range cases {
		got := llm.ConnectorHTTPMessage(llm.HTTPStatusError{Status: http.StatusUnauthorized, Code: tc.code})
		if got != tc.want {
			t.Fatalf("code %q: got %q want %q", tc.code, got, tc.want)
		}
	}
}

func TestA401WithExpiredSecretKeyCodeDoesNotLeakProviderMessage(t *testing.T) {
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusUnauthorized, []byte(`{"error":{"message":"`+sentinelBody+`","code":"expired_secret_key"}}`)), nil
	}))
	_, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), sentinelBody) {
		t.Fatal("provider message leaked")
	}
	var statusErr llm.HTTPStatusError
	if !errors.As(err, &statusErr) || statusErr.Status != http.StatusUnauthorized || statusErr.Code != "expired_secret_key" {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := llm.ConnectorHTTPMessage(statusErr); got != "LLM Connector API key has expired. Update it in Connectors." {
		t.Fatalf("message: %q", got)
	}
}

func TestAReplyEchoingTheCredentialIsRefusedInBothProtocols(t *testing.T) {
	bodies := map[string]string{
		llm.APIModeChat:      `{"choices":[{"message":{"content":"key TEXT"},"finish_reason":"stop"}]}`,
		llm.APIModeResponses: `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"key TEXT"}]}]}`,
	}
	complete := func(mode, body string) (llm.Result, error) {
		executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
			return response(http.StatusOK, []byte(body)), nil
		}))
		return executor.Complete(t.Context(), cfg(mode), "in")
	}
	for mode, body := range bodies {
		if got, err := complete(mode, strings.Replace(body, "TEXT", "plain", 1)); err != nil || got.Content != "key plain" {
			t.Fatalf("%s clean reply: got %+v, err %v", mode, got, err)
		}
		got, err := complete(mode, strings.Replace(body, "TEXT", credential, 1))
		if err == nil || got != (llm.Result{}) || strings.Contains(err.Error(), credential) {
			t.Fatalf("%s echoed Credential: got %+v, err %v", mode, got, err)
		}
		// A \u-escaped copy in metadata, outside the extracted text, is caught too.
		escaped := strings.Replace(body, "{", `{"meta":"\u00`+fmt.Sprintf("%x", credential[0])+credential[1:]+`",`, 1)
		if got, err := complete(mode, strings.Replace(escaped, "TEXT", "plain", 1)); err == nil || got != (llm.Result{}) {
			t.Fatalf("%s escaped Credential: got %+v, err %v", mode, got, err)
		}
		// A duplicate key keeps only its last value when decoded, but FullOutput keeps both.
		duplicate := strings.Replace(escaped, `",`, `","meta":"clean",`, 1)
		if got, err := complete(mode, strings.Replace(duplicate, "TEXT", "plain", 1)); err == nil || got != (llm.Result{}) {
			t.Fatalf("%s duplicate-key Credential: got %+v, err %v", mode, got, err)
		}
	}
}

func TestComplete429IsARateLimitUnlessTheQuotaIsExhausted(t *testing.T) {
	for _, tc := range []struct {
		name, error, code string
		quota             bool
	}{
		{name: "rate limit", error: `{"code":"rate_limit_exceeded"}`, code: "rate_limit_exceeded"},
		{name: "token limit mentioning quota", error: `{"code":"429","message":"Token rate limit exceeded; request a quota increase."}`, code: "429"},
		{name: "numeric code", error: `{"code":429}`},
		{name: "numeric type keeps the code", error: `{"code":"insufficient_quota","type":429}`, code: "insufficient_quota", quota: true},
		{name: "insufficient_quota type", error: `{"type":"insufficient_quota"}`, quota: true},
		{name: "numeric code keeps the type", error: `{"code":429,"type":"insufficient_quota"}`, quota: true},
		{error: `{"code":"insufficient_quota"}`, code: "insufficient_quota", quota: true},
		{error: `{"code":"credit_balance_exhausted"}`, code: "credit_balance_exhausted", quota: true},
		{error: `{"code":"billing_not_active"}`, code: "billing_not_active", quota: true},
		{error: `{"code":"organization_spend_limit_exceeded"}`, code: "organization_spend_limit_exceeded", quota: true},
		{error: `{"code":"project_spend_limit_exceeded"}`, code: "project_spend_limit_exceeded", quota: true},
		{error: `{"code":"api_key_spend_limit_exceeded"}`, code: "api_key_spend_limit_exceeded", quota: true},
		{error: `{"code":"organization_usage_limit_exceeded"}`, code: "organization_usage_limit_exceeded", quota: true},
	} {
		t.Run(cmp.Or(tc.name, tc.code), func(t *testing.T) {
			executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
				res := response(http.StatusTooManyRequests, []byte(`{"error":`+tc.error+`}`))
				res.Header.Set("retry-after-ms", "1500")
				return res, nil
			}))
			got, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
			var statusErr llm.HTTPStatusError
			if !errors.As(err, &statusErr) || statusErr != (llm.HTTPStatusError{Status: http.StatusTooManyRequests, Code: tc.code}) {
				t.Fatalf("probe status: %v (%#v)", err, statusErr)
			}
			if got != (llm.Result{}) || err.Error() != statusErr.Error() {
				t.Fatalf("result %#v, error %q", got, err)
			}
			want := ratelimit.Error{Call: ratelimit.Submit, Wait: 1500 * time.Millisecond}
			if tc.quota {
				want = ratelimit.Error{}
			}
			var rateErr ratelimit.Error
			if errors.As(err, &rateErr) == tc.quota || rateErr != want {
				t.Fatalf("rate limit %#v, want %#v", rateErr, want)
			}
		})
	}
}

// An unreadable body cannot show a quota refusal, so it keeps the fixed failure.
func TestCompleteUnreadable429BodyIsNotARateLimit(t *testing.T) {
	for name, body := range map[string]io.Reader{
		"truncated": iotest.ErrReader(io.ErrUnexpectedEOF),
		"oversized": strings.NewReader(strings.Repeat("x", 9<<20)),
	} {
		t.Run(name, func(t *testing.T) {
			executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
				res := response(http.StatusTooManyRequests, nil)
				res.Body = io.NopCloser(body)
				return res, nil
			}))
			_, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
			var rateErr ratelimit.Error
			var statusErr llm.HTTPStatusError
			if err == nil || errors.As(err, &rateErr) || errors.As(err, &statusErr) {
				t.Fatalf("unreadable 429: %v", err)
			}
		})
	}
}

func TestAProviderErrorBodyNeverAppearsInTheReturnedError(t *testing.T) {
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, []byte(`{"error":{"message":"`+sentinelBody+`"}}`)), nil
	}))
	_, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), sentinelBody) || strings.Contains(err.Error(), credential) {
		t.Fatalf("error leaked detail: %v", err)
	}
	var statusErr llm.HTTPStatusError
	if !errors.As(err, &statusErr) || statusErr.Status != http.StatusBadRequest {
		t.Fatalf("status not exposed: %v", err)
	}
}

func TestUsageCountsMapFromBothProtocolsAndStayNilWhenAbsent(t *testing.T) {
	t.Run("responses", func(t *testing.T) {
		executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
			return response(http.StatusOK, []byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x"}]}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`)), nil
		}))
		got, err := executor.Complete(t.Context(), cfg(llm.APIModeResponses), "in")
		if err != nil || got.Usage == nil || got.Usage.InputTokens == nil || *got.Usage.InputTokens != 10 ||
			got.Usage.OutputTokens == nil || *got.Usage.OutputTokens != 5 ||
			got.Usage.TotalTokens == nil || *got.Usage.TotalTokens != 15 {
			t.Fatalf("got %+v, err %v", got, err)
		}
	})
	t.Run("chat", func(t *testing.T) {
		executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
			return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"x"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":7,"total_tokens":10}}`)), nil
		}))
		got, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
		if err != nil || got.Usage == nil || got.Usage.InputTokens == nil || *got.Usage.InputTokens != 3 ||
			got.Usage.OutputTokens == nil || *got.Usage.OutputTokens != 7 ||
			got.Usage.TotalTokens == nil || *got.Usage.TotalTokens != 10 {
			t.Fatalf("got %+v, err %v", got, err)
		}
	})
	t.Run("absent", func(t *testing.T) {
		executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
			return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"x"},"finish_reason":"stop"}]}`)), nil
		}))
		got, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
		if err != nil || got.Usage != nil {
			t.Fatalf("got %+v, err %v", got, err)
		}
	})
}

func TestInvalidConfigFailsBeforeAnyRequest(t *testing.T) {
	calls := 0
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("transport")
	}))
	for _, settings := range []llm.Config{
		{BaseURL: "http://llm.example.test", APIMode: llm.APIModeChat, Model: "m", Credential: credential},
		{BaseURL: baseURL, APIMode: llm.APIModeChat, Model: "m", Credential: ""},
		{BaseURL: baseURL, APIMode: "unknown", Model: "m", Credential: credential},
	} {
		_, err := executor.Complete(t.Context(), settings, "in")
		if !errors.Is(err, llm.ErrInvalidInput) {
			t.Fatalf("settings %+v: %v", settings, err)
		}
	}
	if calls != 0 {
		t.Fatalf("transport calls: %d", calls)
	}
}

func TestCompletePropagatesContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}))
	_, err := executor.Complete(ctx, cfg(llm.APIModeChat), "in")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestCompleteReturnsFullOutputOnSuccess(t *testing.T) {
	raw := `{"choices":[{"message":{"content":"hi"},"finish_reason":"stop"}]}`
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, []byte(raw)), nil
	}))
	got, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
	if err != nil {
		t.Fatal(err)
	}
	var fromRaw, fromFull any
	if json.Unmarshal([]byte(raw), &fromRaw) != nil || json.Unmarshal([]byte(got.FullOutput), &fromFull) != nil {
		t.Fatal("JSON")
	}
	eq, _ := json.Marshal(fromRaw)
	eqFull, _ := json.Marshal(fromFull)
	if string(eq) != string(eqFull) {
		t.Fatalf("FullOutput JSON mismatch:\n%s", got.FullOutput)
	}
	if !strings.Contains(got.FullOutput, "\n") {
		t.Fatal("FullOutput should be indented")
	}
}

func TestCompleteFollowsSameHostRedirectAndKeepsAuthorization(t *testing.T) {
	calls := 0
	executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer "+credential {
			t.Errorf("call %d: Authorization header", calls)
		}
		if calls == 1 {
			resp := response(http.StatusFound, nil)
			resp.Header.Set("Location", baseURL+"/responses")
			return resp, nil
		}
		return response(http.StatusOK, []byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`)), nil
	}))
	got, err := executor.Complete(t.Context(), cfg(llm.APIModeResponses), "in")
	if err != nil || got.Content != "ok" || calls != 2 {
		t.Fatalf("Complete: %v, %+v, calls %d", err, got, calls)
	}
}

func TestWhitespaceOnlyPromptSentVerbatim(t *testing.T) {
	spacePrompt := "  "
	t.Run("responses", func(t *testing.T) {
		settings := cfg(llm.APIModeResponses)
		settings.Prompt = spacePrompt
		executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			var payload map[string]json.RawMessage
			if json.Unmarshal(body, &payload) != nil {
				t.Fatal("request body JSON")
			}
			var instructions string
			if json.Unmarshal(payload["instructions"], &instructions) != nil || instructions != spacePrompt {
				t.Errorf("instructions: %q", instructions)
			}
			return response(http.StatusOK, []byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`)), nil
		}))
		if _, err := executor.Complete(t.Context(), settings, "in"); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("chat", func(t *testing.T) {
		settings := cfg(llm.APIModeChat)
		settings.Prompt = spacePrompt
		executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if json.Unmarshal(body, &payload) != nil {
				t.Fatal(err)
			}
			if len(payload.Messages) != 2 || payload.Messages[0].Role != "system" || payload.Messages[0].Content != spacePrompt {
				t.Fatalf("messages: %+v", payload.Messages)
			}
			return response(http.StatusOK, []byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)), nil
		}))
		if _, err := executor.Complete(t.Context(), settings, "in"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestResponsesStatusFailedWithoutTopLevelErrorReturnsProviderErrorWithoutBodyLeak(t *testing.T) {
	body := `{"status":"failed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + sentinelBody + `"}]}]}`
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusOK, []byte(body)), nil
	}))
	_, err := executor.Complete(t.Context(), cfg(llm.APIModeResponses), "in")
	if err == nil {
		t.Fatal("expected error")
	}
	if err.Error() != "LLM returned an error response" {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(err.Error(), sentinelBody) {
		t.Fatalf("error leaked detail: %v", err)
	}
}

func TestBaseURLTrailingSlash(t *testing.T) {
	settings := cfg(llm.APIModeResponses)
	settings.BaseURL = baseURL + "/"
	executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("path: %s", r.URL.Path)
		}
		return response(http.StatusOK, []byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}]}`)), nil
	}))
	if _, err := executor.Complete(t.Context(), settings, "in"); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteNon429DoesNotReturnRateLimitError(t *testing.T) {
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusBadRequest, []byte(`{"error":{"code":"bad_request"}}`)), nil
	}))
	_, err := executor.Complete(t.Context(), cfg(llm.APIModeChat), "in")
	var rateErr ratelimit.Error
	var statusErr llm.HTTPStatusError
	if errors.As(err, &rateErr) || !errors.As(err, &statusErr) || statusErr.Code != "bad_request" {
		t.Fatalf("400: %v (%#v)", err, rateErr)
	}
}
