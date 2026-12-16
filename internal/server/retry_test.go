package server_test

import (
	"bytes"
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

func TestQuotaRetriesThreeTimesThenAutoDisablesAndFallsBack(t *testing.T) {
	var aCalls, bCalls atomic.Int32
	upstreamA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aCalls.Add(1)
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
		t.Fatalf("expected fallback to B: %d %s", resp.StatusCode, body)
	}
	// Quota model is retried 3 times (5s gaps), then auto-disabled and B serves the request.
	if aCalls.Load() != 4 {
		t.Fatalf("quota model calls = %d, want 4 (1 initial + 3 retries)", aCalls.Load())
	}
	if bCalls.Load() != 1 {
		t.Fatalf("backup model calls = %d, want 1", bCalls.Load())
	}
	if len(waitLog) != 3 {
		t.Fatalf("expected 3 quota waits, got %v", waitLog)
	}
	for i, w := range waitLog {
		if w != 5*time.Second {
			t.Fatalf("wait[%d] = %v, want 5s", i, w)
		}
	}

	// Model auto-disabled, marker stored, position preserved.
	models, _ := st.ListModels(0)
	var quotaModel store.Model
	for _, m := range models {
		if m.UpstreamModelID == "quota-model" {
			quotaModel = m
		}
	}
	if quotaModel.Enabled {
		t.Fatal("quota-model should be disabled after failing quota retries")
	}
	if quotaModel.AutoDisabledAt == "" {
		t.Fatal("auto_disabled_at not recorded")
	}
	if quotaModel.SortOrder != models[0].SortOrder {
		// It was created first, so it must still be first in order.
		t.Fatalf("position changed: sortOrder=%d", quotaModel.SortOrder)
	}

	autoList, _ := st.AutoDisabledModels()
	if len(autoList) != 1 || autoList[0].UpstreamModelID != "quota-model" {
		t.Fatalf("auto disabled list = %+v", autoList)
	}

	notes, _ := st.ListNotifications(10)
	foundDisable := false
	for _, n := range notes {
		if n.Kind == "auto_disable" && n.ProviderID == pa.ID && n.ModelID > 0 {
			foundDisable = true
		}
	}
	if !foundDisable {
		t.Fatalf("expected auto_disable notification, got %+v", notes)
	}

	// A second request must skip the disabled model entirely and go straight to B.
	aCallsBefore := aCalls.Load()
	resp2, body2 := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "again"}},
	})
	if resp2.StatusCode != 200 || !containsJSON(body2, "from B") {
		t.Fatalf("second request should go to B: %d %s", resp2.StatusCode, body2)
	}
	if aCalls.Load() != aCallsBefore {
		t.Fatalf("auto-disabled model was called again: %d -> %d", aCallsBefore, aCalls.Load())
	}

	// Quota recovery: once the upstream starts working, check + re-enable restores it.
	recovering := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"ok","choices":[{"index":0,"message":{"role":"assistant","content":"back in business"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
	}))
	defer recovering.Close()
	// Point provider A at the now-working upstream and validate the model directly.
	pa2, _ := st.GetProvider(pa.ID)
	_ = pa2
	res := pm.ValidateModel(t.Context(), pa.ID, "quota-model")
	// provider A still points to the failing server: validation must fail.
	if res.OK {
		t.Fatal("validate against failing upstream should not be ok")
	}
	// Re-point the provider to the working server.
	paRec, _ := st.GetProvider(pa.ID)
	paRec.BaseURL = recovering.URL + "/v1"
	_ = st.UpdateProvider(&paRec)
	res = pm.ValidateModel(t.Context(), pa.ID, "quota-model")
	if !res.OK {
		t.Fatalf("expected validation success against working upstream: %+v", res)
	}
	if err := st.ReEnableModel(quotaModel.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := st.GetModel(quotaModel.ID)
	if !after.Enabled || after.AutoDisabledAt != "" {
		t.Fatalf("model not re-enabled cleanly: %+v", after)
	}
	if after.SortOrder != quotaModel.SortOrder {
		t.Fatalf("re-enable changed position: %d -> %d", quotaModel.SortOrder, after.SortOrder)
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

func TestLocalAPIKeyAuthAndAttribution(t *testing.T) {
	env := newEnv(t)
	upstream := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	})
	p, _ := env.managers.Create(providers.ProviderInput{Name: "P", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "k", Enabled: true})
	_ = env.store.CreateModel(&store.Model{ProviderID: p.ID, UpstreamModelID: "m", Enabled: true})

	// No keys configured: endpoint is open (backward compatible).
	resp, _ := env.get(t, "/v1/models")
	if resp.StatusCode != 200 {
		t.Fatalf("open endpoint status = %d", resp.StatusCode)
	}

	// Create a key.
	raw := "kr_local_testkey123"
	ref := "apikey_testref"
	_ = env.secrets.Set(ref, raw)
	k := &store.APIKey{Name: "School Management", Prefix: raw[:17] + "…", KeyRef: ref, Enabled: true}
	if err := env.store.CreateAPIKey(k); err != nil {
		t.Fatal(err)
	}

	// Missing key -> 401.
	resp, _ = env.get(t, "/v1/models")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without key, got %d", resp.StatusCode)
	}
	// Wrong key -> 401.
	req, _ := http.NewRequest(http.MethodGet, env.server.BaseURL()+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	r2, _ := http.DefaultClient.Do(req)
	if r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong key, got %d", r2.StatusCode)
	}
	// Valid key -> 200 and last_used_at set.
	req, _ = http.NewRequest(http.MethodGet, env.server.BaseURL()+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	r3, _ := http.DefaultClient.Do(req)
	if r3.StatusCode != 200 {
		t.Fatalf("expected 200 with valid key, got %d", r3.StatusCode)
	}
	stored, _ := env.store.GetAPIKey(k.ID)
	if stored.LastUsedAt == "" {
		t.Fatal("last_used_at not updated")
	}

	// Chat with key -> usage attributed to the key.
	body, _ := json.Marshal(map[string]any{"model": "m", "messages": []any{map[string]any{"role": "user", "content": "hi"}}})
	chatReq, _ := http.NewRequest(http.MethodPost, env.server.BaseURL()+"/v1/chat/completions", bytes.NewReader(body))
	chatReq.Header.Set("Content-Type", "application/json")
	chatReq.Header.Set("Authorization", "Bearer "+raw)
	cResp, err := http.DefaultClient.Do(chatReq)
	if err != nil || cResp.StatusCode != 200 {
		t.Fatalf("chat with key failed: %v %v", err, cResp)
	}
	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 || events[0].APIKeyID != k.ID || events[0].APIKeyName != "School Management" {
		t.Fatalf("usage not attributed: %+v", events)
	}
	// x-api-key header also accepted.
	req, _ = http.NewRequest(http.MethodGet, env.server.BaseURL()+"/v1/models", nil)
	req.Header.Set("x-api-key", raw)
	r4, _ := http.DefaultClient.Do(req)
	if r4.StatusCode != 200 {
		t.Fatalf("x-api-key auth failed: %d", r4.StatusCode)
	}

	// Delete the key: usage attribution survives, key no longer works and the
	// endpoint becomes open again (no keys left).
	if err := env.store.DeleteAPIKey(k.ID); err != nil {
		t.Fatal(err)
	}
	events, _ = env.store.ListUsageEvents(10)
	if len(events) != 1 || events[0].APIKeyName != "School Management" {
		t.Fatalf("usage attribution lost after key delete: %+v", events)
	}
	resp, _ = env.get(t, "/v1/models")
	if resp.StatusCode != 200 {
		t.Fatalf("expected open endpoint after deleting all keys, got %d", resp.StatusCode)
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
