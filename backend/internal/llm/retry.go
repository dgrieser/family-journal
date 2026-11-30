package llm

import (
	"context"
	"math/rand/v2"
	"net/http"
	"time"

	"familyjournal/backend/internal/retryafter"
)

// DefaultMaxAttempts includes the initial call and four retries. Each retry
// mechanism has its own budget; nested mechanisms do not share a counter.
const DefaultMaxAttempts = 5

// Retrier decides whether and how long to wait before retrying a failed
// provider call.
//
// Rate limits (429) are waited out apart from other failures: until the
// reset time the provider names, when it names one. Each category gets its
// own MaxRetries budget; MaxRateLimitWait also bounds total rate-limit waits.
type Retrier struct {
	MaxRetries int
	// MaxRateLimitRetries gives quota waits their own attempt budget. Zero uses MaxRetries.
	MaxRateLimitRetries int
	InitialBackoff      time.Duration
	MaxBackoff          time.Duration
	// MaxRetryAfter caps one server-instructed wait: a Retry-After header,
	// or a reset time a 429's message names (a later one is not waited for).
	MaxRetryAfter time.Duration
	// MaxRateLimitWait caps how long one call waits out rate limits in all;
	// zero disables the time cap, but MaxRetries still bounds their count.
	MaxRateLimitWait time.Duration
	now              func() time.Time
}

// DefaultRetrier allows five attempts for provider failures and, separately,
// eight retries for rate limits, with at most two minutes of rate-limit
// waits. The limits suit calls made while a web request waits; the
// request's context ends a wait sooner when the client gives up.
func DefaultRetrier() *Retrier {
	return &Retrier{MaxRetries: DefaultMaxAttempts - 1, InitialBackoff: time.Second, MaxBackoff: 10 * time.Second,
		MaxRetryAfter: time.Minute, MaxRateLimitWait: 2 * time.Minute, MaxRateLimitRetries: 8}
}

// Retryable reports whether an HTTP status is worth retrying.
func Retryable(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout, 529: // 529: Anthropic "overloaded"
		return true
	}
	return false
}

// Backoff returns the wait before retry number attempt (0-based), honouring
// a Retry-After or rate-limit reset header when the response carries one.
func (r *Retrier) Backoff(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if d, ok := retryafter.Header(resp.Header, r.timeNow()); ok {
			return min(max(d, r.InitialBackoff), r.MaxRetryAfter)
		}
	}
	backoff := r.InitialBackoff
	for i := 0; i < attempt && backoff < r.MaxBackoff; i++ {
		backoff *= 2
	}
	backoff = min(backoff, r.MaxBackoff)
	// ±20% jitter so concurrent calls do not retry in lockstep
	return time.Duration(float64(backoff) * (0.8 + 0.4*rand.Float64()))
}

// RateLimitBackoff returns the wait before retrying a call rate limited for
// the attempt-th time in a row (0-based): until the soonest reset time the
// provider's message names ("Try again at 2026-05-18 18:18:30 UTC", "Please
// try again in 20s") when it is within MaxRetryAfter, else as Backoff.
func (r *Retrier) RateLimitBackoff(attempt int, e *Error) time.Duration {
	if d, ok := resetIn(e.Message, r.timeNow(), r.MaxRetryAfter); ok {
		return max(d, r.InitialBackoff)
	}
	return r.Backoff(attempt, e.Response())
}

// KeepWaiting reports whether a call that has been rate limited attempts
// times, and has waited for waited, may wait next more.
func (r *Retrier) KeepWaiting(attempts int, waited, next time.Duration) bool {
	attemptLimit := r.MaxRateLimitRetries
	if attemptLimit <= 0 {
		attemptLimit = r.MaxRetries
	}
	if attempts >= attemptLimit {
		return false
	}
	if r.MaxRateLimitWait > 0 {
		return waited+next <= r.MaxRateLimitWait
	}
	return true
}

// Wait sleeps for d or until ctx ends.
func Wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// RateLimit is a call waiting out a provider's rate limit before it tries
// again.
type RateLimit struct {
	Provider string
	Wait     time.Duration
}

type rateLimitKey struct{}

// OnRateLimit returns a context whose calls tell wait when they start
// waiting out a rate limit; they call the function it returns when the wait
// is over.
func OnRateLimit(ctx context.Context, wait func(RateLimit) (done func())) context.Context {
	return context.WithValue(ctx, rateLimitKey{}, wait)
}

// WaitRateLimit waits out a rate limit, telling the context's OnRateLimit
// function before and after.
func WaitRateLimit(ctx context.Context, rl RateLimit) error {
	if wait, ok := ctx.Value(rateLimitKey{}).(func(RateLimit) func()); ok {
		done := wait(rl)
		defer done()
	}
	return Wait(ctx, rl.Wait)
}

func (r *Retrier) timeNow() time.Time {
	if r.now != nil {
		return r.now()
	}
	return time.Now()
}

// resetIn returns the soonest wait, at most limit, until a time a rate
// limit's message says to try again at, or in.
func resetIn(msg string, now time.Time, limit time.Duration) (time.Duration, bool) {
	return retryafter.Text(msg, now, limit)
}
