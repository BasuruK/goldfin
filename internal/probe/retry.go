package probe

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/BasuruK/goldfin/internal/azureocr"
	"github.com/BasuruK/goldfin/internal/ratelimit"
	"github.com/BasuruK/goldfin/internal/workflow"
)

const (
	// Used when the provider does not say how long to wait. Azure OpenAI's own samples start at 1 s, double and stop at 60 s
	// (https://learn.microsoft.com/en-us/azure/foundry/openai/how-to/quota).
	firstBackoff = time.Second
	maxBackoff   = time.Minute
	// minRetryWait stops a provider that keeps asking for a few milliseconds from being sent thousands of calls.
	minRetryWait = time.Second
)

// errRateLimited replaces the provider's error, so nothing from its reply reaches the failure reason.
var errRateLimited = errors.New("rate limited")

// rateLimits is what a node does when the provider refuses a call with a rate limit.
type rateLimits int

const (
	// reportRateLimits is a Probe's: the refusal is reported like any other provider error.
	reportRateLimits rateLimits = iota
	failOnRateLimits
	retryRateLimits
)

// runRateLimits reads the choice on the Dataset node, the only node that can hold it.
func runRateLimits(graph workflow.Graph) rateLimits {
	if slices.ContainsFunc(graph.Nodes, func(node workflow.Node) bool { return node.FailOnRateLimit }) {
		return failOnRateLimits
	}
	return retryRateLimits
}

// retryWait returns how long to wait before repeating a refused call, or errRateLimited when ctx has too little time left.
type retryWait func(ctx context.Context, limit ratelimit.Error) (time.Duration, error)

func newRetryWait() retryWait {
	backoff := firstBackoff
	return func(ctx context.Context, limit ratelimit.Error) (time.Duration, error) {
		wait := max(limit.Wait, minRetryWait)
		if limit.Wait == 0 {
			wait = backoff - rand.N(backoff/4) //nolint:gosec // G404: spreading out retries needs no secrecy.
			backoff = min(2*backoff, maxBackoff)
		}
		if limit.Call == ratelimit.Poll {
			wait = max(wait, azureocr.MinPollInterval)
		}
		if deadline, ok := ctx.Deadline(); ok && wait >= time.Until(deadline) {
			return 0, errRateLimited
		}
		return wait, nil
	}
}

// send makes one node's provider call, and repeats it unchanged after a rate limit when that is allowed. ctx carries the
// node's time budget. call gets the same wait, nil when not retrying, for a refusal it must repeat part-way itself.
func (r rateLimits) send(ctx context.Context, call func(retryWait) error) error {
	var next retryWait
	if r == retryRateLimits {
		next = newRetryWait()
	}
	for {
		err := call(next)
		var limit ratelimit.Error
		if r == reportRateLimits || !errors.As(err, &limit) {
			return err
		}
		if next == nil {
			return errRateLimited
		}
		wait, err := next(ctx, limit)
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return errRateLimited
		case <-time.After(wait):
		}
	}
}
