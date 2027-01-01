package probe

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/foundryocr"
	"github.com/BasuruK/goldfin/internal/llm"
	"github.com/BasuruK/goldfin/internal/ratelimit"
)

// refuse answers 429 with an optional header, as in "Retry-After: 9". Its body must never reach a row.
func refuse(header string) *http.Response {
	res := answer(http.StatusTooManyRequests, `{"error":{"message":"private"}}`)
	if name, value, ok := strings.Cut(header, ": "); ok {
		res.Header.Set(name, value)
	}
	return res
}

func ocrAnswer(r *http.Request) *http.Response {
	switch {
	case strings.HasSuffix(r.URL.Path, "/ocr"):
		return answer(http.StatusOK, `{"pages":[{"markdown":"total 5"}]}`)
	case r.Method == http.MethodGet:
		return answer(http.StatusOK, `{"status":"succeeded","analyzeResult":{"content":"total 5","pages":[{}]}}`)
	}
	res := answer(http.StatusAccepted, "")
	res.Header.Set("Operation-Location", "https://ocr.example.test/operations/1")
	return res
}

// newOCRRun ends the graph at its OCR node, whose provider calls get answers from answerOCR.
func newOCRRun(t *testing.T, azure bool, answerOCR snapshotTransport) *runFixture {
	t.Helper()
	f := newRun(t, nil, "a")
	f.graph.Nodes = f.graph.Nodes[:2]
	f.ocr = ocrHandler{azureExecutor: azureocr.New(answerOCR), foundryExecutor: foundryocr.New(answerOCR)}
	if azure {
		f.resolved["ocr"] = azureResolution("https://ocr.example.test", "2024-11-30", "k")
	}
	return f
}

func TestRunDocumentSendsARateLimitedCallAgainUnchanged(t *testing.T) {
	for name, c := range map[string]struct {
		header        string
		least, atMost time.Duration // For two refusals in a row.
	}{
		"milliseconds": {"retry-after-ms: 1500", 3 * time.Second, 3 * time.Second},
		"not said":     {"", 2250 * time.Millisecond, 3 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sent []string
				f := newRun(t, func(r *http.Request) (*http.Response, error) {
					body, err := io.ReadAll(r.Body)
					sent = append(sent, r.URL.String()+string(body))
					if len(sent) < 3 {
						return refuse(c.header), err
					}
					return answer(http.StatusOK, llmBody("completed", "total: 5")), err
				}, "a")
				start := time.Now()
				f.wantError(t, "a", nil)
				f.wantRow(t, "a", "completed||"+savedAll)
				if took := time.Since(start); took < c.least || took > c.atMost {
					t.Fatalf("waited %v, want %v to %v", took, c.least, c.atMost)
				}
				if len(sent) != 3 || sent[0] != sent[1] || sent[1] != sent[2] {
					t.Fatalf("requests differ: %q", sent)
				}
			})
		})
	}
}

func TestRetryWaitBacksOffAndStaysInsideTheBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		next := newRetryWait()
		for _, most := range []time.Duration{1, 2, 4, 8, 16, 32, 60, 60} {
			most *= time.Second
			if got, err := next(t.Context(), ratelimit.Error{}); err != nil || got > most || got <= most*3/4 {
				t.Fatalf("waited %v, %v, want up to a quarter less than %v", got, err, most)
			}
		}
		next = newRetryWait()
		for _, asked := range []time.Duration{0, 0, time.Second} {
			if got, err := next(t.Context(), ratelimit.Error{Call: ratelimit.Poll, Wait: asked}); err != nil || got != 2*time.Second {
				t.Fatalf("a poll asked to wait %v waited %v, %v", asked, got, err)
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		for asked, want := range map[time.Duration]time.Duration{
			time.Millisecond:             time.Second,
			10*time.Second - 1:           10*time.Second - 1,
			10 * time.Second:             0,
			time.Duration(math.MaxInt64): 0,
		} {
			got, err := next(ctx, ratelimit.Error{Wait: asked})
			if got != want || errors.Is(err, errRateLimited) != (want == 0) {
				t.Fatalf("asked %v: waited %v, %v, want %v", asked, got, err, want)
			}
		}
	})
}

func TestRunDocumentFailsWhenTheBudgetRunsOut(t *testing.T) {
	for name, c := range map[string]struct {
		header        string
		reason        string
		least, atMost time.Duration
	}{
		"keeps refusing":             {"", "Rate limited.", 4 * time.Minute, llm.CompletionBudget},
		"asks for more than is left": {"Retry-After: 300", "Rate limited.", 0, 0},
		// The provider accepted this call, so the rate limit is not what ended it.
		"accepts the next call but never answers": {"Retry-After: 290", "LLM timed out.", llm.CompletionBudget, llm.CompletionBudget},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				refused := false
				f := newRun(t, func(r *http.Request) (*http.Response, error) {
					if refused && c.reason == "LLM timed out." {
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					refused = true
					return refuse(c.header), nil
				}, "a")
				start := time.Now()
				f.wantError(t, "a", nil)
				f.wantRow(t, "a", "failed|Extract: "+c.reason+"|"+savedRead+",llm:failed")
				if took := time.Since(start); took < c.least || took > c.atMost {
					t.Fatalf("took %v, want %v to %v", took, c.least, c.atMost)
				}
			})
		})
	}
}

func TestRunDocumentRetriesOnlyARateLimit(t *testing.T) {
	for name, c := range map[string]struct {
		status     int
		body, want string
	}{
		"malformed answer": {http.StatusOK, `{`, "failed|Extract: Could not complete the LLM request.|" + savedRead + ",llm:failed"},
		"cut-off answer":   {http.StatusOK, llmBody("incomplete", "x"), "completed||" + savedRead + ",llm:incomplete:x,json:incomplete:x,show:incomplete"},
		"unavailable":      {http.StatusServiceUnavailable, `{}`, "failed|Extract: LLM Connector returned HTTP 503.|" + savedRead + ",llm:failed"},
		"used-up quota": {http.StatusTooManyRequests, `{"error":{"type":"insufficient_quota"}}`,
			"failed|Extract: LLM Connector returned HTTP 429.|" + savedRead + ",llm:failed"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRun(t, func(*http.Request) (*http.Response, error) {
				res := answer(c.status, c.body)
				res.Header.Set("Retry-After", "1")
				return res, nil
			}, "a")
			f.wantError(t, "a", nil)
			f.wantRow(t, "a", c.want)
			if got := f.calls.Load() - 1; got != 1 {
				t.Fatalf("%d LLM calls", got)
			}
		})
	}
}

func TestRunDocumentRepeatsOnlyTheRefusedOCRCall(t *testing.T) {
	for name, c := range map[string]struct {
		refused     int // Which call is refused.
		azure, fail bool
		sent, want  string
	}{
		"submit":             {1, true, false, "POST,POST,GET", "completed||" + savedRead},
		"poll":               {2, true, false, "POST,GET,GET", "completed||" + savedRead},
		"Foundry":            {1, false, false, "POST,POST", "completed||" + savedRead},
		"submit, turned off": {1, true, true, "POST", "failed|Read: Rate limited.|s:completed,ocr:failed"},
		"poll, turned off":   {2, true, true, "POST,GET", "failed|Read: Rate limited.|s:completed,ocr:failed"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var sent []string
				var refused time.Time
				f := newOCRRun(t, c.azure, func(r *http.Request) (*http.Response, error) {
					sent = append(sent, r.Method)
					if len(sent) == c.refused {
						refused = time.Now()
						return refuse("Retry-After: 9"), nil
					}
					if len(sent) == c.refused+1 && time.Since(refused) != 9*time.Second {
						t.Errorf("waited %v", time.Since(refused))
					}
					return ocrAnswer(r), nil
				})
				f.graph.Nodes[0].FailOnRateLimit = c.fail
				f.wantError(t, "a", nil)
				f.wantRow(t, "a", c.want)
				if got := strings.Join(sent, ","); got != c.sent {
					t.Fatalf("sent %s, want %s", got, c.sent)
				}
			})
		})
	}
}

func TestProbeNeverRetriesEvenAfterARunThatDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRun(t, func(*http.Request) (*http.Response, error) { return refuse("Retry-After: 1"), nil }, "a")
		f.wantError(t, "a", nil) // Both share one handler.
		f.calls.Store(0)
		results, err := f.executeDocument(t.Context(), f.graph, f.resolved, []byte(runPDF), azureocr.PDFMIME, nil)
		if err != nil || results[2].Error != "LLM Connector returned HTTP 429." || f.calls.Load() != 2 {
			t.Fatalf("%+v, %v, %d calls", results, err, f.calls.Load())
		}
	})
}

// A cancelled Run and a shutdown both end ctx.
func TestRunDocumentStopEndsTheWaitAtOnce(t *testing.T) {
	for name, want := range map[string]string{"LLM call": savedRead, "Azure poll": "s:completed"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, stop := context.WithCancel(t.Context())
				defer stop()
				var stopped time.Time
				refusals := 0
				refuseThenStop := func(r *http.Request) (*http.Response, error) {
					if r.URL.Host == "ocr.example.test" && r.Method == http.MethodPost {
						return ocrAnswer(r), nil
					}
					refusals++
					time.AfterFunc(5*time.Second, func() { stopped = time.Now(); stop() })
					return refuse("Retry-After: 60"), nil
				}
				f := newRun(t, refuseThenStop, "a")
				if name == "Azure poll" {
					f = newOCRRun(t, true, refuseThenStop)
				}
				if err := f.execute(ctx, "a"); !errors.Is(err, errRunDocumentStopped) {
					t.Fatal(err)
				}
				if stopped.IsZero() || time.Since(stopped) != 0 || refusals != 1 {
					t.Fatalf("ended %v after the stop, with %d refusals", time.Since(stopped), refusals)
				}
				f.wantRow(t, "a", "running||"+want)
			})
		})
	}
}
