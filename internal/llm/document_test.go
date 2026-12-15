package llm_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/BasuruK/goldfin/internal/llm"
)

func TestNativeDocumentRequests(t *testing.T) {
	for _, tc := range []struct {
		mode, mime, text, want string
	}{
		{llm.APIModeResponses, "application/pdf", "", `{"model":"gpt-test","instructions":"Extract fields as JSON.","store":false,"input":[{"role":"user","content":[{"type":"input_file","filename":"document.pdf","file_data":"data:application/pdf;base64,YWJj"}]}]}`},
		{llm.APIModeResponses, "image/png", "upstream", `{"model":"gpt-test","instructions":"Extract fields as JSON.","store":false,"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,YWJj"},{"type":"input_text","text":"upstream"}]}]}`},
		{llm.APIModeChat, "application/pdf", "upstream", `{"model":"gpt-test","messages":[{"role":"system","content":"Extract fields as JSON."},{"role":"user","content":[{"type":"file","file":{"filename":"document.pdf","file_data":"data:application/pdf;base64,YWJj"}},{"type":"text","text":"upstream"}]}]}`},
		{llm.APIModeChat, "image/jpeg", "", `{"model":"gpt-test","messages":[{"role":"system","content":"Extract fields as JSON."},{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,YWJj"}}]}]}`},
	} {
		t.Run(tc.mode+"/"+tc.mime, func(t *testing.T) {
			settings := cfg(tc.mode)
			settings.Document = llm.Document{Bytes: []byte("abc"), MIMEType: tc.mime}
			executor := llm.New(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var got, want any
				if json.NewDecoder(r.Body).Decode(&got) != nil || json.Unmarshal([]byte(tc.want), &want) != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("request = %#v, want %s", got, tc.want)
				}
				return response(http.StatusOK, []byte(`{"output":[],"choices":[]}`)), nil
			}))
			if _, err := executor.Complete(t.Context(), settings, tc.text); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvalidDocumentNeverReachesProvider(t *testing.T) {
	executor := llm.New(roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("unexpected provider request")
		return nil, nil
	}))
	for _, doc := range []llm.Document{
		{MIMEType: "application/pdf"},
		{Bytes: []byte("abc")},
		{Bytes: []byte("abc"), MIMEType: "application/zip"},
	} {
		settings := cfg(llm.APIModeChat)
		settings.Document = doc
		if _, err := executor.Complete(t.Context(), settings, ""); !errors.Is(err, llm.ErrInvalidInput) {
			t.Errorf("error = %v", err)
		}
	}
}
