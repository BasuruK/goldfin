package ratelimit_test

import (
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/BasuruK/goldfin/internal/ratelimit"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2015, 10, 21, 7, 28, 0, 0, time.UTC)
	maxWait := time.Duration(math.MaxInt64)

	for _, tc := range []struct {
		name  string
		value string
		ok    bool
		wait  time.Duration
	}{
		{"seconds", "9", true, 9 * time.Second},
		{"zero", "0", true, 0},
		{"http date", "Wed, 21 Oct 2015 07:28:09 GMT", true, 9 * time.Second},
		{"past http date", "Wed, 21 Oct 2015 07:27:00 GMT", false, 0},
		{"negative", "-1", false, 0},
		{"negative overflow", "-999999999999999999999999", false, 0},
		{"whitespace", "  9  ", true, 9 * time.Second},
		{"invalid", "2seconds", false, 0},
		{"suffix after digits", "9x", false, 0},
		{"overflow with suffix", "92233720368547758070x", false, 0},
		{"missing", "", false, 0},
		{"max int64 seconds capped", "9223372036854775807", true, maxWait},
		{"overflow seconds capped", "92233720368547758070", true, maxWait},
		{"seconds above maxSeconds", "9223372037", true, maxWait},
		{"seconds wrap without cap", "18446744074", true, maxWait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wait, ok := ratelimit.ParseRetryAfter(tc.value, now)
			if ok != tc.ok || wait != tc.wait {
				t.Fatalf("ParseRetryAfter(%q) = %v, %v; want %v, %v", tc.value, wait, ok, tc.wait, tc.ok)
			}
			if ok && wait < 0 {
				t.Fatalf("negative wait %v", wait)
			}
		})
	}
}

func TestErrorNamesRefusedCall(t *testing.T) {
	for _, tc := range []struct {
		call ratelimit.Call
		want string
	}{
		{ratelimit.Submit, "analyze submit"},
		{ratelimit.Poll, "operation poll"},
	} {
		t.Run(string(tc.call), func(t *testing.T) {
			msg := ratelimit.Error{Call: tc.call}.Error()
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("Error() = %q, want substring %q", msg, tc.want)
			}
		})
	}
}

func TestFromHeaders(t *testing.T) {
	for _, tc := range []struct {
		name   string
		set    func(http.Header)
		call   ratelimit.Call
		wantOK bool
		wait   time.Duration
	}{
		{
			name: "with retry-after",
			set:  func(h http.Header) { h.Set("Retry-After", "3") },
			call: ratelimit.Poll, wantOK: true, wait: 3 * time.Second,
		},
		{
			name:   "without header",
			set:    func(http.Header) {},
			call:   ratelimit.Submit,
			wantOK: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := make(http.Header)
			tc.set(header)
			got := ratelimit.FromHeaders(tc.call, header, time.Now())
			if got.Call != tc.call {
				t.Fatalf("call %+v", got)
			}
			if tc.wantOK {
				if got.Wait != tc.wait {
					t.Fatalf("wait %v, want %v", got.Wait, tc.wait)
				}
			} else if got.Wait != 0 {
				t.Fatalf("expected no wait, got %v", got.Wait)
			}
		})
	}
}
