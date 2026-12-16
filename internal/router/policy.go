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
)

// Decision is the outcome of classifying one failed attempt.
type Decision struct {
	Action Action
	Wait   time.Duration
	Reason string
	Kind   providers.ErrorKind
}

// NextFailure classifies err and decides what the router should do.
// rateLimitIndex counts how many rate-limit waits have already happened for
// this candidate; transientRetries counts same-model transient retries.
func (p Policy) NextFailure(err error, rateLimitIndex, transientRetries int) Decision {
	var ue *providers.UpstreamError
	if !errors.As(err, &ue) {
		// Unknown error: treat as transient.
		if p.TransientRetryDelay > 0 && transientRetries == 0 {
			return Decision{Action: ActionRetrySameModel, Wait: p.TransientRetryDelay, Kind: providers.ErrServer, Reason: "transient retry"}
		}
		return Decision{Action: ActionFallback, Kind: providers.ErrServer}
	}

	switch ue.Kind {
	case providers.ErrRateLimit:
		schedule := p.RateLimitWaits
		if len(schedule) == 0 {
			return Decision{Action: ActionFallback, Kind: ue.Kind}
		}
		idx := rateLimitIndex
		if idx >= len(schedule) {
			return Decision{Action: ActionFallback, Kind: ue.Kind, Reason: "rate limit wait schedule exhausted"}
		}
		wait := schedule[idx]
		return Decision{Action: ActionRetrySameModel, Wait: wait, Kind: ue.Kind, Reason: "rate limited"}

	case providers.ErrQuota, providers.ErrAuth, providers.ErrBadRequest, providers.ErrNotFound:
		// Non-transient: waiting will not help. Fall back immediately.
		return Decision{Action: ActionFallback, Kind: ue.Kind}

	case providers.ErrNetwork:
		// Internet-level failure: wait for connectivity to come back, then
		// retry the same model once.
		if transientRetries == 0 {
			return Decision{Action: ActionWaitNetwork, Kind: ue.Kind, Reason: "network unavailable"}
		}
		return Decision{Action: ActionFallback, Kind: ue.Kind}

	case providers.ErrSlow:
		// A model that produced nothing within the attempt timeout is treated
		// as unhealthy: move straight to the next candidate with the same
		// prompt.
		return Decision{Action: ActionFallback, Kind: ue.Kind, Reason: "slow model"}

	case providers.ErrServer, providers.ErrInvalid:
		if p.TransientRetryDelay > 0 && transientRetries == 0 {
			return Decision{Action: ActionRetrySameModel, Wait: p.TransientRetryDelay, Kind: ue.Kind, Reason: "transient retry"}
		}
		return Decision{Action: ActionFallback, Kind: ue.Kind}

	default:
		if p.TransientRetryDelay > 0 && transientRetries == 0 {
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
