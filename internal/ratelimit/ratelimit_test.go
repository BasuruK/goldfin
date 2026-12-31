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
	const longest = time.Duration(math.MaxInt64)
	for _, tc := range []struct {
		name, millis, retryAfter string
		wait                     time.Duration
	}{
		{name: "no headers"},
		{name: "seconds", retryAfter: "3", wait: 3 * time.Second},
		{name: "milliseconds", millis: "2500", wait: 2500 * time.Millisecond},
		{name: "milliseconds win", millis: "1500", retryAfter: "2", wait: 1500 * time.Millisecond},
		{name: "zero milliseconds win", millis: "0", retryAfter: "2"},
		{name: "word falls back", millis: "soon", retryAfter: "2", wait: 2 * time.Second},
		{name: "negative", millis: "-1"},
		{name: "signed", millis: "+2500"},
		{name: "no whole part", millis: ".5"},
		{name: "no fraction digits", millis: "5."},
		{name: "bad fraction", millis: "5.x"},
		{name: "fraction rounds up", millis: "1500.0001", wait: 1501 * time.Millisecond},
		{name: "zero fraction", millis: "1500.000", wait: 1500 * time.Millisecond},
		{name: "largest uncapped", millis: "9223372036853", wait: 9223372036853 * time.Millisecond},
		{name: "cap", millis: "9223372036854", wait: longest},
		{name: "would turn negative", millis: "9223372036855", wait: longest},
		{name: "would wrap small", millis: "18446744073710", wait: longest},
		{name: "beyond int64", millis: "99999999999999999999", wait: longest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := make(http.Header)
			header.Set("retry-after-ms", tc.millis)
			header.Set("Retry-After", tc.retryAfter)
			got := ratelimit.FromHeaders(ratelimit.Poll, header, time.Now())
			if want := (ratelimit.Error{Call: ratelimit.Poll, Wait: tc.wait}); got != want {
				t.Fatalf("FromHeaders = %#v, want %#v", got, want)
			}
		})
	}
}
