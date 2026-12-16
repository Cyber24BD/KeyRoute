package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"keyroute/internal/providers"
	"keyroute/internal/secrets"
	"keyroute/internal/server"
	"keyroute/internal/store"
)

type testEnv struct {
	store  *store.Store
	server *server.Server
	secrets *secrets.Manager
	managers *providers.Manager
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	sm := secrets.NewManager(filepath.Join(t.TempDir(), "fallback.json"))
	pm := providers.NewManager(st, sm)
	srv := server.New(server.Options{Host: "127.0.0.1", Port: 0, Store: st, Keys: pm, Version: "test", Started: time.Now()})
	go func() { _ = srv.Start() }()
	t.Cleanup(func() { _ = srv.Shutdown(t.Context()) })
	// Wait until listening.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if srv.Port() != 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	return &testEnv{store: st, server: srv, secrets: sm, managers: pm}
}

func (e *testEnv) postJSON(t *testing.T, path string, body any) (*http.Response, []byte) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(e.server.BaseURL()+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("post %s: %v", path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, out
}

func (e *testEnv) get(t *testing.T, path string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(e.server.BaseURL() + path)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, out
}

func mockOpenAI(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body map[string]any)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		handler(w, r, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHealthAndModelsList(t *testing.T) {
	env := newEnv(t)
	resp, body := env.get(t, "/health")
	if resp.StatusCode != 200 {
		t.Fatalf("health status = %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("unexpected health body: %s", body)
	}

	upstream := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		t.Errorf("upstream should not be called")
	})
	_ = upstream
	p, err := env.managers.Create(providers.ProviderInput{Name: "Up", Protocol: "openai", BaseURL: "http://example.invalid/v1", APIKey: "k", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	m := &store.Model{ProviderID: p.ID, UpstreamModelID: "test-model", DisplayName: "Test", Enabled: true}
	if err := env.store.CreateModel(m); err != nil {
		t.Fatal(err)
	}
	resp, body = env.get(t, "/v1/models")
	if resp.StatusCode != 200 {
		t.Fatalf("models status = %d body=%s", resp.StatusCode, body)
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, d := range list.Data {
		ids[d.ID] = true
	}
	if !ids["auto"] || !ids["test-model"] {
		t.Fatalf("expected auto and test-model in list, got %v", ids)
	}
}

func TestAutoFallbackNonStream(t *testing.T) {
	env := newEnv(t)
	var firstCalled, secondCalled atomic.Int32

	failing := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		firstCalled.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	})
	working := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		secondCalled.Add(1)
		if body["model"] != "good-model" {
			t.Errorf("upstream model = %v, want good-model", body["model"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","object":"chat.completion","model":"good-model","choices":[{"index":0,"message":{"role":"assistant","content":"hello from fallback"},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"prompt_tokens_details":{"cached_tokens":40}}}`))
	})

	p1, _ := env.managers.Create(providers.ProviderInput{Name: "Bad", Protocol: "openai", BaseURL: failing.URL + "/v1", APIKey: "bad", Enabled: true})
	p2, _ := env.managers.Create(providers.ProviderInput{Name: "Good", Protocol: "openai", BaseURL: working.URL + "/v1", APIKey: "good", Enabled: true})
	badModel := &store.Model{ProviderID: p1.ID, UpstreamModelID: "bad-model", Enabled: true, SupportsTools: true, InputPrice: 1, OutputPrice: 2}
	goodModel := &store.Model{ProviderID: p2.ID, UpstreamModelID: "good-model", Enabled: true, SupportsTools: true, InputPrice: 1, OutputPrice: 2}
	_ = env.store.CreateModel(badModel)
	_ = env.store.CreateModel(goodModel)

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if !strings.Contains(string(body), "hello from fallback") {
		t.Fatalf("unexpected body: %s", body)
	}
	if firstCalled.Load() != 1 || secondCalled.Load() != 1 {
		t.Fatalf("calls: first=%d second=%d", firstCalled.Load(), secondCalled.Load())
	}
	if resp.Header.Get("X-KeyRoute-Model") != "good-model" {
		t.Fatalf("routed model header = %q", resp.Header.Get("X-KeyRoute-Model"))
	}

	// Usage should be recorded once, attributed to the successful model with
	// cache tokens and computed cost: non-cached prompt 60*1/1e6 + cache 40*1/1e6 + completion 20*2/1e6 = 0.00014
	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 {
		t.Fatalf("expected 1 usage event, got %d", len(events))
	}
	e := events[0]
	if e.ProviderID != p2.ID || e.ModelID != goodModel.ID {
		t.Fatalf("event attributed to wrong provider/model: %+v", e)
	}
	if e.PromptTokens != 100 || e.CompletionTokens != 20 || e.CacheReadTokens != 40 || e.TotalTokens != 120 {
		t.Fatalf("unexpected usage: %+v", e)
	}
	if e.CostEstimate < 0.000139 || e.CostEstimate > 0.000141 {
		t.Fatalf("cost = %v, want ~0.00014", e.CostEstimate)
	}
	// Cache savings: 40 cached tokens * (input $1 - cache $0) / 1M = 0.00004
	if e.CacheSavings < 0.000039 || e.CacheSavings > 0.000041 {
		t.Fatalf("cache savings = %v, want ~0.00004", e.CacheSavings)
	}
	if e.UserMessages != 1 {
		t.Fatalf("user messages = %d, want 1", e.UserMessages)
	}

	attempts, _ := env.store.ListRoutingAttempts(e.RequestID)
	if len(attempts) != 2 {
		t.Fatalf("expected 2 routing attempts, got %d", len(attempts))
	}
	if attempts[0].Status != "error" || attempts[0].HTTPStatus != 401 || attempts[1].Status != "success" {
		t.Fatalf("unexpected attempts: %+v", attempts)
	}
}

func TestAutoFallbackVisionFilterAndAllFail(t *testing.T) {
	env := newEnv(t)
	var visionCalled atomic.Int32
	upstream := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		visionCalled.Add(1)
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"message":"server exploded"}}`))
	})
	p, _ := env.managers.Create(providers.ProviderInput{Name: "P", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "k", Enabled: true})
	textOnly := &store.Model{ProviderID: p.ID, UpstreamModelID: "text-only", Enabled: true}
	vision := &store.Model{ProviderID: p.ID, UpstreamModelID: "vision-model", Enabled: true, SupportsVision: true}
	_ = env.store.CreateModel(textOnly)
	_ = env.store.CreateModel(vision)

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model": "auto",
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/x.png"}},
		}}},
	})
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	// Transient 502 gets one same-model retry before falling back; the
	// text-only model is never eligible because the request has an image.
	if visionCalled.Load() != 2 {
		t.Fatalf("expected vision model called twice (1 retry), got %d calls", visionCalled.Load())
	}
	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 || events[0].Status != "error" {
		t.Fatalf("expected recorded failure, got %+v", events)
	}
}

func TestStreamingFallbackBeforeFirstToken(t *testing.T) {
	env := newEnv(t)
	// First upstream returns 500, second streams successfully.
	failing := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"down"}}`))
	})
	working := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		if body["stream"] != true {
			t.Errorf("expected stream=true, got %v", body["stream"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"Hel"}}]}`,
			`{"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"lo"}}]}`,
			`{"id":"c1","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":50,"completion_tokens":5,"total_tokens":55}}`,
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
			flusher.Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	})
	p1, _ := env.managers.Create(providers.ProviderInput{Name: "Bad", Protocol: "openai", BaseURL: failing.URL + "/v1", APIKey: "bad", Enabled: true})
	p2, _ := env.managers.Create(providers.ProviderInput{Name: "Good", Protocol: "openai", BaseURL: working.URL + "/v1", APIKey: "good", Enabled: true})
	_ = env.store.CreateModel(&store.Model{ProviderID: p1.ID, UpstreamModelID: "bad", Enabled: true})
	good := &store.Model{ProviderID: p2.ID, UpstreamModelID: "good", Enabled: true}
	_ = env.store.CreateModel(good)

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "auto",
		"stream":   true,
		"messages": []any{map[string]any{"role": "user", "content": "say hello"}},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	text := string(body)
	if !strings.Contains(text, `"content":"Hel"`) || !strings.Contains(text, `"content":"lo"`) {
		t.Fatalf("expected streamed content, got: %s", text)
	}
	if !strings.HasSuffix(strings.TrimSpace(text), "data: [DONE]") {
		t.Fatalf("expected [DONE] terminator, got: %s", text)
	}

	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 {
		t.Fatalf("expected 1 usage event, got %d", len(events))
	}
	e := events[0]
	if e.PromptTokens != 50 || e.CompletionTokens != 5 || e.TotalTokens != 55 || !e.Stream {
		t.Fatalf("unexpected stream usage: %+v", e)
	}
}

func TestAnthropicProviderAdapter(t *testing.T) {
	env := newEnv(t)
	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Header.Get("x-api-key") != "ant-key" {
			t.Errorf("missing x-api-key header, got %q", r.Header.Get("x-api-key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"Claude says hi"}],"stop_reason":"end_turn","usage":{"input_tokens":30,"output_tokens":7,"cache_read_input_tokens":10}}`))
	}))
	defer upstream.Close()

	p, err := env.managers.Create(providers.ProviderInput{Name: "Claude", Protocol: "anthropic", BaseURL: upstream.URL + "/v1", APIKey: "ant-key", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	m := &store.Model{ProviderID: p.ID, UpstreamModelID: "claude-x", Enabled: true, SupportsTools: true}
	if err := env.store.CreateModel(m); err != nil {
		t.Fatal(err)
	}

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model": "claude-x",
		"messages": []any{
			map[string]any{"role": "system", "content": "be brief"},
			map[string]any{"role": "user", "content": "hi"},
		},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	if gotPath != "/v1/messages" {
		t.Fatalf("upstream path = %q, want /v1/messages", gotPath)
	}
	if !strings.Contains(string(body), "Claude says hi") {
		t.Fatalf("unexpected converted body: %s", body)
	}
	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 || events[0].PromptTokens != 30 || events[0].CompletionTokens != 7 || events[0].CacheReadTokens != 10 {
		t.Fatalf("unexpected anthropic usage: %+v", events)
	}
}

func TestExplicitModelAndDisabledModel(t *testing.T) {
	env := newEnv(t)
	upstream := mockOpenAI(t, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		_, _ = w.Write([]byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"specific"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	})
	p, _ := env.managers.Create(providers.ProviderInput{Name: "P", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "k", Enabled: true})
	m := &store.Model{ProviderID: p.ID, UpstreamModelID: "specific-model", Enabled: true}
	_ = env.store.CreateModel(m)

	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "specific-model",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != 200 || !strings.Contains(string(body), "specific") {
		t.Fatalf("explicit request failed: %d %s", resp.StatusCode, body)
	}

	m.Enabled = false
	_ = env.store.UpdateModel(m)
	resp, _ = env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "specific-model",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for disabled model, got %d", resp.StatusCode)
	}

	resp, _ = env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "does-not-exist",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown model, got %d", resp.StatusCode)
	}
}

func TestProviderKeyStorageRoundtrip(t *testing.T) {
	env := newEnv(t)
	p, err := env.managers.Create(providers.ProviderInput{Name: "Secure", Protocol: "openai", BaseURL: "http://localhost/v1", APIKey: "secret-123", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasKey || p.KeyRef == "" {
		t.Fatal("expected key reference stored")
	}
	// Key must not be stored in the database row.
	if strings.Contains(p.KeyRef, "secret-123") {
		t.Fatal("key reference leaked raw secret")
	}
	key, err := env.managers.APIKey(p)
	if err != nil || key != "secret-123" {
		t.Fatalf("resolved key = %q, err=%v", key, err)
	}
	// Update with empty key keeps the old key.
	updated, err := env.managers.Update(providers.ProviderInput{ID: p.ID, Name: "Secure 2", Protocol: "openai", BaseURL: "http://localhost/v1", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if !updated.HasKey {
		t.Fatal("expected key preserved on update")
	}
	// Clear key removes it.
	updated, err = env.managers.Update(providers.ProviderInput{ID: p.ID, Name: "Secure 2", Protocol: "openai", BaseURL: "http://localhost/v1", Enabled: true, ClearKey: true})
	if err != nil {
		t.Fatal(err)
	}
	if updated.HasKey || updated.KeyRef != "" {
		t.Fatal("expected key cleared")
	}
}

func TestDiscoveryParse(t *testing.T) {
	// Covered via provider manager against a mock /v1/models endpoint.
	env := newEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer discover-key" {
			t.Errorf("auth header = %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"model-a"},{"id":"model-b"},{"id":"model-a"}]}`))
	}))
	defer upstream.Close()

	p, err := env.managers.Create(providers.ProviderInput{Name: "Discover", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "discover-key", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	found, added, err := env.managers.SyncModels(t.Context(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 || added != 2 {
		t.Fatalf("discovered=%d added=%d", len(found), added)
	}
	// Second sync adds nothing new.
	_, added, err = env.managers.SyncModels(t.Context(), p.ID)
	if err != nil || added != 0 {
		t.Fatalf("second sync added=%d err=%v", added, err)
	}
	models, _ := env.store.ListModels(p.ID)
	if len(models) != 2 {
		t.Fatalf("expected 2 stored models, got %d", len(models))
	}
}

func TestDiscoveryAutoDetectsCapabilities(t *testing.T) {
	env := newEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{
			"object": "list",
			"data": [
				{"id": "deepseek-reasoner", "context_length": 131072, "top_provider": {"max_completion_tokens": 64000}},
				{"id": "claude-sonnet-4-20250514"},
				{"id": "text-embedding-3-small"},
				{
					"id": "openrouter/custom-vision",
					"context_length": 200000,
					"architecture": {"input_modalities": ["text", "image"]},
					"supported_parameters": ["tools", "reasoning"],
					"pricing": {"prompt": "0.000001", "completion": "0.000004"}
				}
			]
		}`))
	}))
	defer upstream.Close()

	p, err := env.managers.Create(providers.ProviderInput{Name: "Detect", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "k", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.managers.SyncModels(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	models, _ := env.store.ListModels(p.ID)
	byID := map[string]store.Model{}
	for _, m := range models {
		byID[m.UpstreamModelID] = m
	}
	reasoner := byID["deepseek-reasoner"]
	if !reasoner.SupportsThinking || reasoner.ContextLimit != 131072 || reasoner.OutputLimit != 64000 {
		t.Fatalf("reasoner detection failed: %+v", reasoner)
	}
	if reasoner.InputPrice <= 0 || reasoner.OutputPrice <= 0 {
		t.Fatalf("reasoner should have catalog pricing: %+v", reasoner)
	}
	claude := byID["claude-sonnet-4-20250514"]
	if !claude.SupportsVision || !claude.SupportsThinking || claude.ContextLimit != 200000 {
		t.Fatalf("claude detection failed: %+v", claude)
	}
	embed := byID["text-embedding-3-small"]
	if embed.SupportsTools {
		t.Fatalf("embedding model should have tools disabled: %+v", embed)
	}
	custom := byID["openrouter/custom-vision"]
	if !custom.SupportsVision || !custom.SupportsThinking || !custom.SupportsTools || custom.ContextLimit != 200000 {
		t.Fatalf("provider metadata detection failed: %+v", custom)
	}
	if custom.InputPrice < 0.99 || custom.InputPrice > 1.01 || custom.OutputPrice < 3.99 || custom.OutputPrice > 4.01 {
		t.Fatalf("openrouter pricing conversion failed: %+v", custom)
	}
	if custom.MetadataSource != "provider_metadata" {
		t.Fatalf("metadata source = %q", custom.MetadataSource)
	}
}
