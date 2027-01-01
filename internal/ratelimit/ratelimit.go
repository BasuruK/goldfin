// Package ratelimit models a provider refusal with HTTP 429 and an optional Retry-After wait.
package ratelimit

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// maxRetryAfter is the longest positive wait a retry header can ask for.
const maxRetryAfter = time.Duration(math.MaxInt64)

// Call identifies which request in a submit-then-poll flow was rate limited.
type Call string

const (
	// Submit is the analyze request that starts processing.
	Submit Call = "submit"
	// Poll is a GET on the operation status URL.
	Poll Call = "poll"
)

// Error is returned when a provider responds with HTTP 429 (Too Many Requests).
type Error struct {
	Call Call
	// Wait is the provider's requested delay when a retry header was understood; otherwise zero.
	Wait time.Duration
}

func (e Error) Error() string {
	switch e.Call {
	case Submit:
		return "provider rate limited the analyze submit"
	case Poll:
		return "provider rate limited the operation poll"
	default:
		return "provider rate limited the request"
	}
}

// FromHeaders builds an Error for status 429. A valid retry-after-ms wins over Retry-After
// (https://developers.openai.com/api/docs/guides/rate-limits).
func FromHeaders(call Call, headers http.Header, now time.Time) Error {
	if wait, ok := parseRetryAfterMS(headers.Get("retry-after-ms")); ok {
		return Error{Call: call, Wait: wait}
	}
	// An unreadable Retry-After yields zero.
	wait, _ := ParseRetryAfter(headers.Get("Retry-After"), now)
	return Error{Call: call, Wait: wait}
}

// parseRetryAfterMS reads decimal milliseconds, rounding a fraction up to a whole one.
func parseRetryAfterMS(value string) (time.Duration, bool) {
	whole, fraction, dotted := strings.Cut(strings.TrimSpace(value), ".")
	if !isDecimal(whole) || (dotted && !isDecimal(fraction)) {
		return 0, false
	}
	millis, err := strconv.ParseInt(whole, 10, 64)
	// Capping before rounding up keeps the increment from wrapping.
	if errors.Is(err, strconv.ErrRange) || millis >= int64(maxRetryAfter/time.Millisecond) {
		return maxRetryAfter, true
	}
	if strings.Trim(fraction, "0") != "" {
		millis++
	}
	return time.Duration(millis) * time.Millisecond, true
}

// ParseRetryAfter interprets a Retry-After field as delay seconds or an HTTP-date (RFC 7231).
func ParseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if isDecimal(value) {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err == nil || errors.Is(err, strconv.ErrRange) {
			return waitFromSeconds(seconds)
		}
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	wait := when.Sub(now)
	if wait < 0 {
		return 0, false
	}
	return wait, true
}

func isDecimal(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func waitFromSeconds(seconds int64) (time.Duration, bool) {
	if seconds < 0 {
		return 0, false
	}
	maxSeconds := int64(maxRetryAfter / time.Second)
	if seconds > maxSeconds {
		return maxRetryAfter, true
	}
	return time.Duration(seconds) * time.Second, true
}
