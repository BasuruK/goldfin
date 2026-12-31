package probe_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Each case breaks a saved row, so the Probe must stop before the provider is called.
func TestProbeRefusesBrokenConnectorsAndPrompts(t *testing.T) {
	const noCredential = `UPDATE connectors SET credential_ciphertext = ''`
	const badCredential = `UPDATE connectors SET credential_ciphertext = '\x00'`
	const gone = `DELETE FROM connectors`
	ocr, llm := createFoundryConnector, createOpenAIConnector
	for name, c := range map[string]struct {
		route  string
		create func(*testing.T, http.Handler) string
		sql    string
		status int
	}{
		"OCR on an LLM Connector": {"ocr", llm, "", 400},
		"OCR without Credential":  {"ocr", ocr, noCredential, 400},
		"OCR unreadable":          {"ocr", ocr, badCredential, 503},
		"OCR Connector gone":      {"ocr", ocr, gone, 400},
		"OCR models unreadable":   {"ocr", ocr, `DROP TABLE connector_models`, 503},
		"LLM without API mode":    {"llm", llm, `UPDATE connectors SET llm_api_mode = NULL`, 400},
		"LLM without Credential":  {"llm", llm, noCredential, 400},
		"LLM unreadable":          {"llm", llm, badCredential, 503},
		"LLM Connector gone":      {"llm", llm, gone, 400},
		"LLM empty promptId":      {"llm", llm, "", 400},
		"LLM Prompts unreadable":  {"llm", llm, `DROP TABLE prompts CASCADE`, 503},
		"LLM versions unreadable": {"llm", llm, `DROP TABLE prompt_versions CASCADE`, 503},
	} {
		t.Run(name, func(t *testing.T) {
			h, pool := newHandlerWithPool(t, roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Error("the provider was called")
				return response(http.StatusOK, nil), nil
			}))
			id := c.create(t, h)
			promptID, _ := createPrompt(t, h, "P", "body")
			if name == "LLM empty promptId" {
				promptID = ""
			}
			if _, err := pool.Exec(t.Context(), c.sql); err != nil {
				t.Fatal(err)
			}
			req := llmRequest(t, id, testLLMModel, "in", &promptID)
			if c.route == "ocr" {
				req = ocrRequest(t, id, syntheticPDFDocument(), "application/pdf", testFoundryModel)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != c.status {
				t.Fatalf("%d %s, want %d", rec.Code, rec.Body.String(), c.status)
			}
		})
	}
}
