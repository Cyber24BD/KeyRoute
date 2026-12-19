package router

import (
	"context"
	"errors"
	"time"

	"keyroute/internal/providers"
)

// RateLimitWaitSchedule is the default per-attempt wait schedule for rate-limit
// (429) failures before moving on to the next candidate model:
// 5s → 20s → 30s → 60s → 120s.
var RateLimitWaitSchedule = []time.Duration{
	5 * time.Second,
	20 * time.Second,
	30 * time.Second,
	60 * time.Second,
	120 * time.Second,
}

// AttemptTimeout bounds a single upstream attempt (slow-model detection).
// Default is 5 minutes.
const DefaultAttemptTimeout = 5 * time.Minute

// DefaultQuotaRetries is how many times a quota-exhausted model is retried
// (each after DefaultQuotaRetryDelay) before it is auto-disabled.
const DefaultQuotaRetries = 3

// DefaultQuotaRetryDelay is the gap between quota retries.
const DefaultQuotaRetryDelay = 5 * time.Second

// Policy controls retry-then-fallback behaviour.
type Policy struct {
	// RateLimitWaits is the sequence of waits before re-trying the same model
	// on a rate-limit error. After the last wait fails, fall back to the next
	// candidate.
	RateLimitWaits []time.Duration
	// TransientRetryDelay is the short pause before one same-model retry on
	// transient server/network/stream errors. Zero disables the retry (falls
	// back immediately).
	TransientRetryDelay time.Duration
	// QuotaRetries is how many times a quota/billing-exhausted model is retried
	// before being auto-disabled. Zero disables the retry (disable at once).
	QuotaRetries int
	// QuotaRetryDelay is the wait between quota retries.
	QuotaRetryDelay time.Duration
	// AttemptTimeout bounds one call; exceeded => slow-model error.
	AttemptTimeout time.Duration
	// Sleep is injectable for tests.
	Sleep func(ctx context.Context, d time.Duration) error
}

// DefaultPolicy returns the standard retry-then-fallback policy.
func DefaultPolicy() Policy {
	return Policy{
		RateLimitWaits:      RateLimitWaitSchedule,
		TransientRetryDelay: time.Second,
		QuotaRetries:        DefaultQuotaRetries,
		QuotaRetryDelay:     DefaultQuotaRetryDelay,
		AttemptTimeout:      DefaultAttemptTimeout,
		Sleep:               sleepContext,
	}
}

// Action tells the router what to do after a failed attempt.
type Action int

const (
	// ActionFallback moves on to the next candidate model.
	ActionFallback Action = iota
	// ActionRetrySameModel retries the same candidate after Wait.
	ActionRetrySameModel
	// ActionWaitNetwork waits for internet connectivity to return, then
	// retries the same model (no extra wait beyond the network wait).
	ActionWaitNetwork
	// ActionAbort stops immediately because the caller cancelled the request.
	// No retries, fallback or alerts are performed.
	ActionAbort
)

// Decision is the outcome of classifying one failed attempt.
type Decision struct {
	Action Action
	Wait   time.Duration
	Reason string
	Kind   providers.ErrorKind
	// AutoDisable is set when the model should be disabled after this failure
	// (quota retries exhausted). The model's position is left untouched.
	AutoDisable bool
}

// Counts tracks same-model retries already performed for one candidate.
type Counts struct {
	RateLimitWaits   int
	TransientRetries int
	QuotaRetries     int
}

// NextFailure classifies err and decides what the router should do.
// rateLimitIndex counts how many rate-limit waits have already happened for
// this candidate; transientRetries counts same-model transient retries.
func (p Policy) NextFailure(err error, rateLimitIndex, transientRetries int) Decision {
	return p.NextFailureEx(err, Counts{RateLimitWaits: rateLimitIndex, TransientRetries: transientRetries})
}

// NextFailureEx classifies err and decides what the router should do, using
// the full set of same-model retry counters for this candidate.
func (p Policy) NextFailureEx(err error, c Counts) Decision {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return Decision{Action: ActionAbort, Kind: providers.ErrCanceled, Reason: "request canceled"}
	}
	var ue *providers.UpstreamError
	if !errors.As(err, &ue) {
		// Unknown error: treat as transient.
		if p.TransientRetryDelay > 0 && c.TransientRetries == 0 {
			return Decision{Action: ActionRetrySameModel, Wait: p.TransientRetryDelay, Kind: providers.ErrServer, Reason: "transient retry"}
		}
		return Decision{Action: ActionFallback, Kind: providers.ErrServer}
	}

	switch ue.Kind {
	case providers.ErrCanceled:
		return Decision{Action: ActionAbort, Kind: ue.Kind, Reason: "request canceled"}

	case providers.ErrRateLimit:
		schedule := p.RateLimitWaits
		if len(schedule) == 0 {
			return Decision{Action: ActionFallback, Kind: ue.Kind}
		}
		if c.RateLimitWaits >= len(schedule) {
			return Decision{Action: ActionFallback, Kind: ue.Kind, Reason: "rate limit wait schedule exhausted"}
		}
		return Decision{Action: ActionRetrySameModel, Wait: schedule[c.RateLimitWaits], Kind: ue.Kind, Reason: "rate limited"}

	case providers.ErrQuota:
		// Quota/billing exhaustion: retry the same model up to QuotaRetries
		// times with a short gap (a provider may have a short cooldown or the
		// message may be transient). If it still fails, auto-disable the model
		// (keeping its position) and fall back to the next candidate.
		if c.QuotaRetries < p.QuotaRetries {
			wait := p.QuotaRetryDelay
			if wait <= 0 {
				wait = DefaultQuotaRetryDelay
			}
			return Decision{Action: ActionRetrySameModel, Wait: wait, Kind: ue.Kind, Reason: "quota retry"}
		}
		return Decision{Action: ActionFallback, Kind: ue.Kind, Reason: "quota retries exhausted", AutoDisable: true}

	case providers.ErrAuth, providers.ErrBadRequest, providers.ErrNotFound:
		// Non-transient: waiting will not help. Fall back immediately.
		return Decision{Action: ActionFallback, Kind: ue.Kind}

	case providers.ErrNetwork:
		// Internet-level failure: wait for connectivity to come back, then
		// retry the same model once.
		if c.TransientRetries == 0 {
			return Decision{Action: ActionWaitNetwork, Kind: ue.Kind, Reason: "network unavailable"}
		}
		return Decision{Action: ActionFallback, Kind: ue.Kind}

	case providers.ErrSlow:
		// A model that produced nothing within the attempt timeout is treated
		// as unhealthy: move straight to the next candidate with the same
		// prompt.
		return Decision{Action: ActionFallback, Kind: ue.Kind, Reason: "slow model"}

	case providers.ErrServer, providers.ErrInvalid:
		if p.TransientRetryDelay > 0 && c.TransientRetries == 0 {
			return Decision{Action: ActionRetrySameModel, Wait: p.TransientRetryDelay, Kind: ue.Kind, Reason: "transient retry"}
		}
		return Decision{Action: ActionFallback, Kind: ue.Kind}

	default:
		if p.TransientRetryDelay > 0 && c.TransientRetries == 0 {
			return Decision{Action: ActionRetrySameModel, Wait: p.TransientRetryDelay, Kind: ue.Kind, Reason: "transient retry"}
		}
		return Decision{Action: ActionFallback, Kind: ue.Kind}
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
