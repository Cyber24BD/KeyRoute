package providers

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestClassifyFailureQuotaVsRateLimit(t *testing.T) {
	h := http.Header{}
	h.Set("Retry-After", "20")
	quota := ClassifyFailure(429, h, []byte(`{"error":{"message":"You exceeded your current quota, insufficient_quota"}}`))
	if quota.Kind != ErrQuota {
		t.Fatalf("quota kind = %s, want quota", quota.Kind)
	}
	billing := ClassifyFailure(429, h, []byte(`{"error":{"code":"billing_hard_limit_reached"}}`))
	if billing.Kind != ErrQuota {
		t.Fatalf("billing kind = %s, want quota", billing.Kind)
	}
	rl := ClassifyFailure(429, h, []byte(`{"error":{"message":"Rate limit reached for tokens per min (TPM)"}}`))
	if rl.Kind != ErrRateLimit {
		t.Fatalf("rate limit kind = %s, want rate_limit", rl.Kind)
	}
	if rl.RetryAfter != 20*time.Second {
		t.Fatalf("retry-after not parsed: %v", rl.RetryAfter)
	}
	if ClassifyFailure(402, nil, []byte(`{"error":{"message":"payment required"}}`)).Kind != ErrQuota {
		t.Fatal("402 should classify as quota")
	}
	if ClassifyFailure(429, nil, nil).Kind != ErrRateLimit {
		t.Fatal("generic 429 should stay rate_limit")
	}
}

func TestDiscoverySupportedParametersDoNotDisableTools(t *testing.T) {
	// Incomplete supported_parameters (no "tools") must not mark a chat model
	// as unable to call tools; explicit tools/reasoning signals still apply.
	body := []byte(`{"data":[
		{"id":"deepseek-v4.1-flash-1214","supported_parameters":["temperature","max_tokens"]},
		{"id":"minimax-m4","supported_parameters":["tools","reasoning"]}
	]}`)
	models, err := parseModelList(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %d, want 2", len(models))
	}
	if models[0].Metadata.Tools != nil {
		t.Fatalf("absent tools signal should leave Tools unset, got %v", *models[0].Metadata.Tools)
	}
	if models[1].Metadata.Tools == nil || !*models[1].Metadata.Tools {
		t.Fatal("explicit tools signal should set Tools=true")
	}
	if models[1].Metadata.Thinking == nil || !*models[1].Metadata.Thinking {
		t.Fatal("explicit reasoning signal should set Thinking=true")
	}
}

func TestRetryAfterHeaderParsing(t *testing.T) {
	cases := map[string]time.Duration{
		"12":      12 * time.Second,
		"1s":      time.Second,
		"6m0s":    6 * time.Minute,
		"250ms":   250 * time.Millisecond,
		"not-set": 0,
	}
	for value, want := range cases {
		h := http.Header{}
		h.Set("x-ratelimit-reset-tokens", value)
		got := retryAfterFromHeaders(h)
		if got != want {
			t.Errorf("reset-tokens %q: got %v, want %v", value, got, want)
		}
	}
	// Retry-After HTTP-date
	h := http.Header{}
	h.Set("Retry-After", time.Now().Add(30*time.Second).UTC().Format(http.TimeFormat))
	got := retryAfterFromHeaders(h)
	if got < 20*time.Second || got > 31*time.Second {
		t.Errorf("retry-after date parsed to %v", got)
	}
	// Anthropic reset header
	h2 := http.Header{}
	h2.Set("anthropic-ratelimit-tokens-reset", "45")
	if got := retryAfterFromHeaders(h2); got != 45*time.Second {
		t.Errorf("anthropic reset parsed to %v", got)
	}
}

func TestTransportErrorClassification(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	err := wrapTransportError(parent, context.Background(), context.Canceled, time.Second)
	ue, ok := err.(*UpstreamError)
	if !ok || ue.Kind != ErrCanceled {
		t.Fatalf("canceled parent classified as %+v", err)
	}

	attemptCtx, attemptCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer attemptCancel()
	err = wrapTransportError(context.Background(), attemptCtx, context.DeadlineExceeded, time.Second)
	ue, ok = err.(*UpstreamError)
	if !ok || ue.Kind != ErrSlow {
		t.Fatalf("attempt timeout classified as %+v", err)
	}

	err = wrapTransportError(context.Background(), context.Background(), errors.New("connection refused"), time.Second)
	ue, ok = err.(*UpstreamError)
	if !ok || ue.Kind != ErrNetwork {
		t.Fatalf("transport error classified as %+v", err)
	}
}
