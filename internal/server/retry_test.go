package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"keyroute/internal/providers"
	"keyroute/internal/router"
	"keyroute/internal/secrets"
	"keyroute/internal/server"
	"keyroute/internal/store"
)

func TestRateLimitWaitsThenSameModelSucceeds(t *testing.T) {
	var modelACalls, modelBCalls atomic.Int32
	var waitLog []time.Duration
	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		n := modelACalls.Add(1)
		if n <= 2 {
			// First two calls: TPM rate limit with Retry-After header.
			w.Header().Set("Retry-After", "5")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached for tokens per min (TPM)"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"a","choices":[{"index":0,"message":{"role":"assistant","content":"from A after waits"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110}}`))
	}))
	defer upstreamA.Close()
	upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modelBCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"b","choices":[{"index":0,"message":{"role":"assistant","content":"from B"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstreamB.Close()

	// Fresh environment with a recording sleep that skips real waiting.
	st, _ := store.Open(filepath.Join(t.TempDir(), "rt.db"))
	t.Cleanup(func() { _ = st.Close() })
	_ = st.Migrate()
	sm := secrets.NewManager(filepath.Join(t.TempDir(), "f.json"))
	pm := providers.NewManager(st, sm)
	policy := router.DefaultPolicy()
	policy.RateLimitWaits = router.RateLimitWaitSchedule
	srv := server.New(server.Options{
		Host: "127.0.0.1", Port: 0, Store: st, Keys: pm, Version: "test", Started: time.Now(),
		Policy: &policy,
		PolicySleep: func(ctx context.Context, d time.Duration) error {
			waitLog = append(waitLog, d)
			return nil
		},
	})
	go func() { _ = srv.Start() }()
	t.Cleanup(func() { _ = srv.Shutdown(t.Context()) })
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && srv.Port() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	rtEnv := &testEnv{store: st, server: srv, secrets: sm, managers: pm}

	pa, _ := pm.Create(providers.ProviderInput{Name: "A", Protocol: "openai", BaseURL: upstreamA.URL + "/v1", APIKey: "a", Enabled: true})
	pb, _ := pm.Create(providers.ProviderInput{Name: "B", Protocol: "openai", BaseURL: upstreamB.URL + "/v1", APIKey: "b", Enabled: true})
	_ = st.CreateModel(&store.Model{ProviderID: pa.ID, UpstreamModelID: "model-a", Enabled: true})
	_ = st.CreateModel(&store.Model{ProviderID: pb.ID, UpstreamModelID: "model-b", Enabled: true})

	resp, body := rtEnv.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !containsJSON(body, "from A after waits") {
		t.Fatalf("expected model A success, got %s", body)
	}
	if modelACalls.Load() != 3 {
		t.Fatalf("model A calls = %d, want 3 (2 rate limits + success)", modelACalls.Load())
	}
	if modelBCalls.Load() != 0 {
		t.Fatalf("model B must not be called, got %d", modelBCalls.Load())
	}
	if len(waitLog) != 2 || waitLog[0] != 5*time.Second || waitLog[1] != 20*time.Second {
		t.Fatalf("waits = %v, want [5s 20s]", waitLog)
	}

	// Routing attempts: two retry_same errors then success, all on model A.
	events, _ := st.ListUsageEvents(10)
	if len(events) != 1 {
		t.Fatalf("usage events = %d, want 1", len(events))
	}
	attempts, _ := st.ListRoutingAttempts(events[0].RequestID)
	if len(attempts) != 3 {
		t.Fatalf("attempts = %d, want 3: %+v", len(attempts), attempts)
	}
	for i := 0; i < 2; i++ {
		if attempts[i].Status != "error" || attempts[i].Action != "retry_same" || attempts[i].ErrorKind != "rate_limit" {
			t.Fatalf("attempt %d unexpected: %+v", i, attempts[i])
		}
	}
	if attempts[0].WaitMS != 5000 || attempts[1].WaitMS != 20000 {
		t.Fatalf("recorded wait_ms = %d, %d", attempts[0].WaitMS, attempts[1].WaitMS)
	}
	if attempts[2].Status != "success" {
		t.Fatalf("final attempt not success: %+v", attempts[2])
	}
}

func TestQuotaFallsBackImmediatelyWithNotification(t *testing.T) {
	var bCalls atomic.Int32
	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"You exceeded your current quota, insufficient_quota"}}`))
	}))
	defer upstreamA.Close()
	upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"b","choices":[{"index":0,"message":{"role":"assistant","content":"from B"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstreamB.Close()

	st, _ := store.Open(filepath.Join(t.TempDir(), "quota.db"))
	t.Cleanup(func() { _ = st.Close() })
	_ = st.Migrate()
	sm := secrets.NewManager(filepath.Join(t.TempDir(), "f.json"))
	pm := providers.NewManager(st, sm)
	policy := router.DefaultPolicy()
	var waitLog []time.Duration
	srv := server.New(server.Options{
		Host: "127.0.0.1", Port: 0, Store: st, Keys: pm, Version: "test", Started: time.Now(),
		Policy: &policy,
		PolicySleep: func(ctx context.Context, d time.Duration) error { waitLog = append(waitLog, d); return nil },
	})
	go func() { _ = srv.Start() }()
	t.Cleanup(func() { _ = srv.Shutdown(t.Context()) })
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && srv.Port() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	env := &testEnv{store: st, server: srv, secrets: sm, managers: pm}

	pa, _ := pm.Create(providers.ProviderInput{Name: "QuotaProvider", Protocol: "openai", BaseURL: upstreamA.URL + "/v1", APIKey: "a", Enabled: true})
	pb, _ := pm.Create(providers.ProviderInput{Name: "Backup", Protocol: "openai", BaseURL: upstreamB.URL + "/v1", APIKey: "b", Enabled: true})
	_ = st.CreateModel(&store.Model{ProviderID: pa.ID, UpstreamModelID: "quota-model", Enabled: true})
	_ = st.CreateModel(&store.Model{ProviderID: pb.ID, UpstreamModelID: "backup-model", Enabled: true})

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != 200 || !containsJSON(body, "from B") {
		t.Fatalf("expected immediate fallback to B: %d %s", resp.StatusCode, body)
	}
	if len(waitLog) != 0 {
		t.Fatalf("quota failure must not wait, got waits %v", waitLog)
	}
	notes, _ := st.ListNotifications(10)
	found := false
	for _, n := range notes {
		if n.Kind == "quota" && n.ProviderID == pa.ID && n.ModelID > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected quota notification for quota-model, got %+v", notes)
	}
}

func TestSlowModelSkipsToNextModelWithoutRetry(t *testing.T) {
	var aCalls, bCalls atomic.Int32
	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aCalls.Add(1)
		// Sleep far longer than the per-attempt timeout so the client aborts.
		select {
		case <-r.Context().Done():
		case <-time.After(1200 * time.Millisecond):
		}
	}))
	defer func() {
		upstreamA.CloseClientConnections()
		upstreamA.Close()
	}()
	upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"b","choices":[{"index":0,"message":{"role":"assistant","content":"fast backup"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstreamB.Close()

	st, _ := store.Open(filepath.Join(t.TempDir(), "slow.db"))
	t.Cleanup(func() { _ = st.Close() })
	_ = st.Migrate()
	sm := secrets.NewManager(filepath.Join(t.TempDir(), "f.json"))
	pm := providers.NewManager(st, sm)
	policy := router.DefaultPolicy()
	policy.AttemptTimeout = 300 * time.Millisecond
	srv := server.New(server.Options{
		Host: "127.0.0.1", Port: 0, Store: st, Keys: pm, Version: "test", Started: time.Now(),
		Policy:      &policy,
		PolicySleep: func(ctx context.Context, d time.Duration) error { return nil },
	})
	go func() { _ = srv.Start() }()
	t.Cleanup(func() { _ = srv.Shutdown(t.Context()) })
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && srv.Port() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	env := &testEnv{store: st, server: srv, secrets: sm, managers: pm}

	pa, _ := pm.Create(providers.ProviderInput{Name: "Slow", Protocol: "openai", BaseURL: upstreamA.URL + "/v1", APIKey: "a", Enabled: true})
	pb, _ := pm.Create(providers.ProviderInput{Name: "Fast", Protocol: "openai", BaseURL: upstreamB.URL + "/v1", APIKey: "b", Enabled: true})
	_ = st.CreateModel(&store.Model{ProviderID: pa.ID, UpstreamModelID: "slow-model", Enabled: true})
	_ = st.CreateModel(&store.Model{ProviderID: pb.ID, UpstreamModelID: "fast-model", Enabled: true})

	start := time.Now()
	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	elapsed := time.Since(start)
	if resp.StatusCode != 200 || !containsJSON(body, "fast backup") {
		t.Fatalf("expected fast backup: %d %s", resp.StatusCode, body)
	}
	if aCalls.Load() != 1 {
		t.Fatalf("slow model must be attempted once (no same-model retry), got %d", aCalls.Load())
	}
	if bCalls.Load() != 1 {
		t.Fatalf("backup model calls = %d, want 1", bCalls.Load())
	}
	if elapsed > 3*time.Second {
		t.Fatalf("slow-model failover took too long: %v", elapsed)
	}
	events, _ := st.ListUsageEvents(10)
	attempts, _ := st.ListRoutingAttempts(events[0].RequestID)
	if len(attempts) != 2 || attempts[0].ErrorKind != "slow" || attempts[0].Action != "fallback" {
		t.Fatalf("unexpected attempts: %+v", attempts)
	}
	notes, _ := st.ListNotifications(10)
	slowNote := false
	for _, n := range notes {
		if n.Kind == "slow" {
			slowNote = true
		}
	}
	if !slowNote {
		t.Fatalf("expected slow-model notification, got %+v", notes)
	}
}

func TestManualRetryPinsToSameModel(t *testing.T) {
	var bCalls atomic.Int32
	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"down"}}`))
	}))
	defer upstreamA.Close()
	upstreamB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"b","choices":[{"index":0,"message":{"role":"assistant","content":"from B"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstreamB.Close()

	st, _ := store.Open(filepath.Join(t.TempDir(), "pin.db"))
	t.Cleanup(func() { _ = st.Close() })
	_ = st.Migrate()
	sm := secrets.NewManager(filepath.Join(t.TempDir(), "f.json"))
	pm := providers.NewManager(st, sm)
	policy := router.DefaultPolicy()
	var waitLog []time.Duration
	srv := server.New(server.Options{
		Host: "127.0.0.1", Port: 0, Store: st, Keys: pm, Version: "test", Started: time.Now(),
		Policy:      &policy,
		PolicySleep: func(ctx context.Context, d time.Duration) error { waitLog = append(waitLog, d); return nil },
	})
	go func() { _ = srv.Start() }()
	t.Cleanup(func() { _ = srv.Shutdown(t.Context()) })
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && srv.Port() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	env := &testEnv{store: st, server: srv, secrets: sm, managers: pm}

	pa, _ := pm.Create(providers.ProviderInput{Name: "A", Protocol: "openai", BaseURL: upstreamA.URL + "/v1", APIKey: "a", Enabled: true})
	pb, _ := pm.Create(providers.ProviderInput{Name: "B", Protocol: "openai", BaseURL: upstreamB.URL + "/v1", APIKey: "b", Enabled: true})
	// Pin model-a to itself: manual retry means never fall back to another model.
	_ = st.CreateModel(&store.Model{ProviderID: pa.ID, UpstreamModelID: "model-a", Enabled: true, ManualRetry: true})
	_ = st.CreateModel(&store.Model{ProviderID: pb.ID, UpstreamModelID: "model-b", Enabled: true})

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected failure when pinned model fails: %d %s", resp.StatusCode, body)
	}
	if bCalls.Load() != 0 {
		t.Fatalf("manual-retry pinned model must not fall back to model B, got %d calls", bCalls.Load())
	}
	// It still got one transient same-model retry before giving up.
	if len(waitLog) != 1 {
		t.Fatalf("expected one transient retry wait, got %v", waitLog)
	}
}

func containsJSON(body []byte, sub string) bool {
	var probe map[string]any
	_ = json.Unmarshal(body, &probe)
	return len(body) > 0 && len(sub) > 0 && stringContains(string(body), sub)
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
