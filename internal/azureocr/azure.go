// Package azureocr extracts one Document through Azure Document Intelligence, without persistence.
package azureocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/BasuruK/goldfin/internal/ratelimit"
)

// Config contains resolved Connector settings and a transient Credential.
type Config struct {
	BaseURL    string
	APIVersion string
	Credential string
	// RetryPoll returns the wait before repeating a rate-limited poll, or the error to end with. Nil fails at once.
	// It is used as given, so the caller keeps it at MinPollInterval or more.
	RetryPoll func(context.Context, ratelimit.Error) (time.Duration, error)
}

// Document carries the original bytes and MIME type, without storing them.
type Document struct {
	Bytes    []byte
	MIMEType string
}

// Extraction is ephemeral text and the provider's page count.
type Extraction struct {
	Content string
	Pages   int
}

// Executor owns an HTTP client and retains no per-execution settings or Documents.
type Executor struct{ client http.Client }

const (
	// ProcessingBudget bounds one whole OCR execution, polls included.
	ProcessingBudget = 5 * time.Minute
	// MinPollInterval is how often Azure asks to be polled at most
	// (https://learn.microsoft.com/en-us/azure/ai-services/document-intelligence/service-limits).
	MinPollInterval  = 2 * time.Second
	maxResponseBytes = 8 << 20
)

// Document MIME types Azure prebuilt-read accepts.
const (
	PDFMIME  = "application/pdf"
	JPEGMIME = "image/jpeg"
	PNGMIME  = "image/png"
	DOCXMIME = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

// SupportedMIME reports whether mime is a Document type prebuilt-read accepts.
func SupportedMIME(mime string) bool {
	return mime == PDFMIME || mime == JPEGMIME || mime == PNGMIME || mime == DOCXMIME
}

// New uses the supplied transport, or http.DefaultTransport when nil.
func New(transport http.RoundTripper) *Executor {
	return &Executor{client: http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
		// Azure's custom Credential header is not protected by Go's default redirect policy.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

var errFailed = errors.New("could not extract the Document")

// ErrInvalidInput means the Connector settings or Document were rejected before any provider call.
var ErrInvalidInput = errors.New("invalid OCR settings or Document")
var errResponseTooLarge = errors.New("OCR response exceeded the size limit")

// Extract submits once and polls synchronously for at most five minutes, with 30-second requests
// and an 8 MiB cap per response. A cancelled Azure operation may continue remotely.
func (e *Executor) Extract(ctx context.Context, config Config, document Document) (Extraction, error) {
	ctx, cancel := context.WithTimeout(ctx, ProcessingBudget)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return Extraction{}, err
	}
	endpoint, ok := safeURL(config.BaseURL, config.Credential)
	if !ok || strings.TrimSpace(config.Credential) == "" || strings.ContainsFunc(config.Credential, unicode.IsControl) ||
		strings.TrimSpace(config.APIVersion) == "" || strings.Contains(config.APIVersion, config.Credential) || !SupportedMIME(document.MIMEType) || len(document.Bytes) == 0 {
		return Extraction{}, ErrInvalidInput
	}
	origin := endpoint
	endpoint = endpoint.JoinPath("documentintelligence", "documentModels", "prebuilt-read:analyze")
	query := endpoint.Query()
	query.Set("api-version", config.APIVersion)
	endpoint.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(document.Bytes))
	if err != nil {
		return Extraction{}, errFailed
	}
	req.Header.Set("Content-Type", document.MIMEType)
	req.Header.Set("Ocp-Apim-Subscription-Key", config.Credential)
	res, err := e.client.Do(req)
	if err != nil {
		return Extraction{}, requestFailure(ctx, err)
	}
	if _, err = readResponse(ctx, res, ratelimit.Submit, http.StatusAccepted); err != nil {
		return Extraction{}, err
	}
	location, ok := safeURL(res.Header.Get("Operation-Location"), config.Credential)
	if !ok || !strings.EqualFold(location.Hostname(), origin.Hostname()) || effectivePort(location) != effectivePort(origin) {
		return Extraction{}, errFailed
	}
	interval := MinPollInterval
	for {
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Extraction{}, ctx.Err()
		case <-timer.C:
		}
		if err := ctx.Err(); err != nil {
			return Extraction{}, err
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
		if err != nil {
			return Extraction{}, errFailed
		}
		req.Header.Set("Ocp-Apim-Subscription-Key", config.Credential)
		res, err = e.client.Do(req)
		if err != nil {
			return Extraction{}, requestFailure(ctx, err)
		}
		body, err := readResponse(ctx, res, ratelimit.Poll, http.StatusOK)
		var limit ratelimit.Error
		if config.RetryPoll != nil && errors.As(err, &limit) {
			if interval, err = config.RetryPoll(ctx, limit); err == nil {
				continue
			}
		}
		if err != nil {
			return Extraction{}, err
		}
		adv, pollErr := advancePoll(body, res.Header, config.Credential)
		if pollErr != nil {
			return Extraction{}, pollErr
		}
		if adv.interval > 0 {
			interval = adv.interval
			continue
		}
		if err := ctx.Err(); err != nil {
			return Extraction{}, err
		}
		return adv.extraction, nil
	}
}

type pollAdvance struct {
	interval   time.Duration
	extraction Extraction
}

type pollEnvelope struct {
	Status        string `json:"status"`
	AnalyzeResult *struct {
		Content *string           `json:"content"`
		Pages   []json.RawMessage `json:"pages"`
	} `json:"analyzeResult"`
}

func advancePoll(body []byte, header http.Header, credential string) (pollAdvance, error) {
	var envelope pollEnvelope
	if json.Unmarshal(body, &envelope) != nil {
		return pollAdvance{}, errFailed
	}
	switch envelope.Status {
	case "notStarted", "running":
		return pollAdvance{interval: pollInterval(header)}, nil
	case "succeeded":
		result := envelope.AnalyzeResult
		if result == nil || result.Content == nil || result.Pages == nil || strings.Contains(*result.Content, credential) {
			return pollAdvance{}, errFailed
		}
		return pollAdvance{extraction: Extraction{Content: *result.Content, Pages: len(result.Pages)}}, nil
	default:
		return pollAdvance{}, errFailed
	}
}

func pollInterval(header http.Header) time.Duration {
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return MinPollInterval
	}
	if _, err := strconv.ParseInt(raw, 10, 64); err != nil && !errors.Is(err, strconv.ErrRange) {
		return MinPollInterval
	}
	wait, ok := ratelimit.ParseRetryAfter(raw, time.Now())
	if !ok || wait <= MinPollInterval {
		return MinPollInterval
	}
	if wait > ProcessingBudget {
		return ProcessingBudget
	}
	return wait
}

// readResponse closes the body and returns it only when it is readable and has the wanted status.
func readResponse(ctx context.Context, res *http.Response, call ratelimit.Call, want int) ([]byte, error) {
	body, readErr := readBody(res.Body)
	_ = res.Body.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A 429 is a rate limit even when its body is truncated or oversized.
	if res.StatusCode == http.StatusTooManyRequests {
		return nil, ratelimit.FromHeaders(call, res.Header, time.Now())
	}
	if readErr != nil {
		return nil, requestFailure(ctx, readErr)
	}
	if res.StatusCode != want {
		return nil, errFailed
	}
	return body, nil
}

func readBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxResponseBytes+1))
	if len(data) > maxResponseBytes {
		return nil, errResponseTooLarge
	}
	return data, err
}

func requestFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errResponseTooLarge) {
		return errResponseTooLarge
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return context.DeadlineExceeded
	}
	return errFailed
}

func effectivePort(endpoint *url.URL) int {
	if port := endpoint.Port(); port != "" {
		n, _ := strconv.Atoi(port) // safeURL already validated the port.
		return n
	}
	return 443
}

func safeURL(raw, credential string) (*url.URL, bool) {
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" {
		return nil, false
	}
	if port := endpoint.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, false
		}
	}
	query, err := url.ParseQuery(endpoint.RawQuery)
	if err != nil || (credential != "" && (strings.Contains(endpoint.Path, credential) || strings.Contains(strings.ToLower(endpoint.Host), strings.ToLower(credential)))) {
		return nil, false
	}
	for key, values := range query {
		switch strings.ToLower(key) {
		case "api_key", "token", "access_token", "sig", "key", "subscription-key", "x-amz-signature":
			return nil, false
		}
		for _, value := range append(values, key) {
			if credential != "" && strings.Contains(value, credential) {
				return nil, false
			}
		}
	}
	return endpoint, true
}
