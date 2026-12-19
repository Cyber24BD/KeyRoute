package router

import (
	"context"
	"testing"
	"time"

	"keyroute/internal/providers"
)

func TestRateLimitSchedule(t *testing.T) {
	p := DefaultPolicy()
	want := []time.Duration{5 * time.Second, 20 * time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second}
	got := p.RateLimitWaits
	if len(got) != len(want) {
		t.Fatalf("schedule length = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("wait[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestNextFailureRateLimitUsesScheduleThenFallsBack(t *testing.T) {
	p := DefaultPolicy()
	rl := &providers.UpstreamError{Kind: providers.ErrRateLimit, HTTPStatus: 429, Message: "rate limited"}
	for i, want := range []time.Duration{5 * time.Second, 20 * time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second} {
		d := p.NextFailure(rl, i, 0)
		if d.Action != ActionRetrySameModel || d.Wait != want || d.Kind != providers.ErrRateLimit {
			t.Fatalf("index %d: got %+v, want retry wait %v", i, d, want)
		}
	}
	// After the last wait, fall back.
	d := p.NextFailure(rl, len(p.RateLimitWaits), 0)
	if d.Action != ActionFallback {
		t.Fatalf("expected fallback after schedule exhausted, got %+v", d)
	}
}

func TestNextFailureClasses(t *testing.T) {
	p := DefaultPolicy()
	cases := []struct {
		name            string
		err             error
		counts          Counts
		wantAction      Action
		wantAutoDisable bool
		maxWait         time.Duration
		minWait         time.Duration
	}{
		{"quota first retry", &providers.UpstreamError{Kind: providers.ErrQuota, HTTPStatus: 429}, Counts{}, ActionRetrySameModel, false, 5 * time.Second, 5 * time.Second},
		{"quota second retry", &providers.UpstreamError{Kind: providers.ErrQuota, HTTPStatus: 429}, Counts{QuotaRetries: 1}, ActionRetrySameModel, false, 5 * time.Second, 5 * time.Second},
		{"quota third retry", &providers.UpstreamError{Kind: providers.ErrQuota, HTTPStatus: 429}, Counts{QuotaRetries: 2}, ActionRetrySameModel, false, 5 * time.Second, 5 * time.Second},
		{"quota exhausted auto-disables", &providers.UpstreamError{Kind: providers.ErrQuota, HTTPStatus: 429}, Counts{QuotaRetries: 3}, ActionFallback, true, 0, 0},
		{"auth immediate fallback", &providers.UpstreamError{Kind: providers.ErrAuth, HTTPStatus: 401}, Counts{}, ActionFallback, false, 0, 0},
		{"bad request immediate fallback", &providers.UpstreamError{Kind: providers.ErrBadRequest, HTTPStatus: 400}, Counts{}, ActionFallback, false, 0, 0},
		{"not found immediate fallback", &providers.UpstreamError{Kind: providers.ErrNotFound, HTTPStatus: 404}, Counts{}, ActionFallback, false, 0, 0},
		{"slow skips to next model", &providers.UpstreamError{Kind: providers.ErrSlow}, Counts{}, ActionFallback, false, 0, 0},
		{"server first retry", &providers.UpstreamError{Kind: providers.ErrServer, HTTPStatus: 500}, Counts{}, ActionRetrySameModel, false, time.Second, time.Second},
		{"server second attempt fallback", &providers.UpstreamError{Kind: providers.ErrServer, HTTPStatus: 500}, Counts{TransientRetries: 1}, ActionFallback, false, 0, 0},
		{"network waits", &providers.UpstreamError{Kind: providers.ErrNetwork, Message: "dial failed"}, Counts{}, ActionWaitNetwork, false, 0, 0},
	}
	for _, c := range cases {
		d := p.NextFailureEx(c.err, c.counts)
		if d.Action != c.wantAction {
			t.Errorf("%s: action = %v, want %v (%+v)", c.name, d.Action, c.wantAction, d)
		}
		if d.AutoDisable != c.wantAutoDisable {
			t.Errorf("%s: autoDisable = %v, want %v", c.name, d.AutoDisable, c.wantAutoDisable)
		}
		if c.wantAction == ActionRetrySameModel && (d.Wait > c.maxWait || d.Wait < c.minWait) {
			t.Errorf("%s: wait = %v, want around %v", c.name, d.Wait, c.maxWait)
		}
	}
}

func TestCanceledFailureAborts(t *testing.T) {
	p := DefaultPolicy()
	for _, err := range []error{
		&providers.UpstreamError{Kind: providers.ErrCanceled, Message: "context canceled"},
		context.Canceled,
	} {
		d := p.NextFailureEx(err, Counts{})
		if d.Action != ActionAbort || d.Kind != providers.ErrCanceled {
			t.Fatalf("canceled %v: decision = %+v, want abort", err, d)
		}
	}
}
