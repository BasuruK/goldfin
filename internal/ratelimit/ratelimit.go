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

// maxRetryAfter is the longest positive wait ParseRetryAfter returns.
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
	// Wait is the provider's requested delay when Retry-After was understood; otherwise zero.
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

// FromHeaders builds an Error for status 429 using Retry-After when present.
func FromHeaders(call Call, headers http.Header, now time.Time) Error {
	wait, ok := ParseRetryAfter(headers.Get("Retry-After"), now)
	if !ok {
		return Error{Call: call}
	}
	return Error{Call: call, Wait: wait}
}

// ParseRetryAfter interprets a Retry-After field as delay seconds or an HTTP-date (RFC 7231).
func ParseRetryAfter(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if isDecimalSeconds(value) {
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

func isDecimalSeconds(value string) bool {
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
