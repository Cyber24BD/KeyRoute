package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"keyroute/internal/providers"
	"keyroute/internal/store"
)

func TestCanceledRequestAbortsWithoutRetryOrFallback(t *testing.T) {
	env := newEnv(t)
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer upstream.Close()
	defer close(release)

	pa, _ := env.managers.Create(providers.ProviderInput{Name: "Slow", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "a", Enabled: true})
	pb, _ := env.managers.Create(providers.ProviderInput{Name: "Backup", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "b", Enabled: true})
	_ = env.store.CreateModel(&store.Model{ProviderID: pa.ID, UpstreamModelID: "model-a", Enabled: true})
	_ = env.store.CreateModel(&store.Model{ProviderID: pb.ID, UpstreamModelID: "model-b", Enabled: true})

	ctx, cancel := context.WithCancel(context.Background())
	payload, _ := json.Marshal(map[string]any{
		"model":    "auto",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.server.BaseURL()+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	done := make(chan struct{})
	go func() {
		defer close(done)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream was never called")
	}
	cancel()
	<-done

	var events []store.UsageEvent
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		events, _ = env.store.ListUsageEvents(10)
		if len(events) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(events) != 1 {
		t.Fatalf("usage events = %d, want 1", len(events))
	}
	e := events[0]
	if e.Status != "error" || e.ErrorCode != "http_499" {
		t.Fatalf("canceled request logged as %+v", e)
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1 (no retry/fallback)", calls.Load())
	}
	attempts, _ := env.store.ListRoutingAttempts(e.RequestID)
	if len(attempts) != 1 {
		t.Fatalf("routing attempts = %d, want 1: %+v", len(attempts), attempts)
	}
	if attempts[0].Status != "error" || attempts[0].Action != "aborted" || attempts[0].ErrorKind != "canceled" {
		t.Fatalf("canceled attempt = %+v", attempts[0])
	}
	if notes, _ := env.store.ListNotifications(10); len(notes) != 0 {
		t.Fatalf("canceled request emitted notifications: %+v", notes)
	}
}

func TestEarlyModelNotFoundIsLogged(t *testing.T) {
	env := newEnv(t)
	resp, body := env.postJSON(t, "/v1/chat/completions", map[string]any{
		"model":    "missing-model",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 {
		t.Fatalf("usage events = %d, want 1", len(events))
	}
	if events[0].Status != "error" || events[0].ErrorCode != "http_400" || events[0].RequestedModel != "missing-model" {
		t.Fatalf("unexpected failure log: %+v", events[0])
	}
}

func TestCanceledStreamAbortsWithoutRetryOrFallback(t *testing.T) {
	env := newEnv(t)
	var calls atomic.Int32
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseUpstream := func() { releaseOnce.Do(func() { close(release) }) }
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] != true {
			t.Errorf("upstream request stream = %v, want true", body["stream"])
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write([]byte("data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hel\"}}]}\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer upstream.Close()
	defer releaseUpstream()

	pa, _ := env.managers.Create(providers.ProviderInput{Name: "A", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "a", Enabled: true})
	pb, _ := env.managers.Create(providers.ProviderInput{Name: "B", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "b", Enabled: true})
	_ = env.store.CreateModel(&store.Model{ProviderID: pa.ID, UpstreamModelID: "model-a", Enabled: true})
	_ = env.store.CreateModel(&store.Model{ProviderID: pb.ID, UpstreamModelID: "model-b", Enabled: true})

	ctx, cancel := context.WithCancel(context.Background())
	payload, _ := json.Marshal(map[string]any{
		"model":    "auto",
		"stream":   true,
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.server.BaseURL()+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("stream request failed before cancellation: %v", err)
	}
	reader := bufio.NewReader(resp.Body)
	gotFirst := false
	for i := 0; i < 20; i++ {
		line, readErr := reader.ReadString('\n')
		if readErr != nil {
			t.Fatalf("read first stream event: %v", readErr)
		}
		if strings.Contains(line, `"content":"Hel"`) {
			gotFirst = true
			break
		}
	}
	if !gotFirst {
		t.Fatal("did not receive first streamed event")
	}
	cancel()
	_ = resp.Body.Close()
	releaseUpstream()

	var events []store.UsageEvent
	var attempts []store.RoutingAttempt
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		events, _ = env.store.ListUsageEvents(10)
		if len(events) > 0 {
			attempts, _ = env.store.ListRoutingAttempts(events[0].RequestID)
			if len(attempts) > 0 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(events) != 1 {
		t.Fatalf("usage events = %d, want 1", len(events))
	}
	e := events[0]
	if e.Status != "error" || e.ErrorCode != "stream_interrupted" || !e.Aborted || !e.Stream {
		t.Fatalf("canceled stream usage event = %+v", e)
	}
	if calls.Load() != 1 {
		t.Fatalf("upstream calls = %d, want 1 (no retry/fallback)", calls.Load())
	}
	if len(attempts) != 1 {
		t.Fatalf("routing attempts = %d, want 1: %+v", len(attempts), attempts)
	}
	if attempts[0].Status != "error" || attempts[0].Action != "aborted" || attempts[0].ErrorKind != "canceled" {
		t.Fatalf("canceled stream attempt = %+v", attempts[0])
	}
	if notes, _ := env.store.ListNotifications(10); len(notes) != 0 {
		t.Fatalf("canceled stream emitted notifications: %+v", notes)
	}
}

func TestRejectedChatAuthIsLogged(t *testing.T) {
	env := newEnv(t)
	_ = env.secrets.Set("apikey_test", "kr_local_valid")
	if err := env.store.CreateAPIKey(&store.APIKey{Name: "Client", Prefix: "kr_local_valid…", KeyRef: "apikey_test", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"model":    "missing-model",
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
	})
	req, _ := http.NewRequest(http.MethodPost, env.server.BaseURL()+"/v1/chat/completions", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer wrong-key")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
	events, _ := env.store.ListUsageEvents(10)
	if len(events) != 1 || events[0].Status != "error" || events[0].ErrorCode != "http_401" {
		t.Fatalf("rejected auth log = %+v", events)
	}
}
