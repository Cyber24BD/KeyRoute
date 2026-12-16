package usage

import (
	"testing"

	"keyroute/internal/providers"
	"keyroute/internal/store"
)

func TestCountMessages(t *testing.T) {
	body := map[string]any{
		"stream": true,
		"tools":  []any{map[string]any{"type": "function"}},
		"messages": []any{
			map[string]any{"role": "system", "content": "You are helpful."},
			map[string]any{"role": "user", "content": "Hi"},
			map[string]any{"role": "assistant", "content": "Hello", "tool_calls": []any{
				map[string]any{"id": "1"}, map[string]any{"id": "2"},
			}},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "look"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,AAAA"}},
			}},
		},
	}
	c := CountMessages(body)
	if c.System != 1 || c.User != 2 || c.Assistant != 1 || c.ToolCalls != 2 {
		t.Fatalf("unexpected counts: %+v", c)
	}
	if !c.HasImage || !c.HasTools || !c.Stream {
		t.Fatalf("expected image/tools/stream flags: %+v", c)
	}
}

func TestCostCalculation(t *testing.T) {
	m := store.Model{
		InputPrice:      2.0,  // $2 per 1M
		OutputPrice:     10.0, // $10 per 1M
		CacheReadPrice:  0.5,
		CacheWritePrice: 1.0,
	}
	u := providers.Usage{
		PromptTokens:     1_000_000, // includes 400k cache read
		CacheReadTokens:  400_000,
		CacheWriteTokens: 100_000,
		CompletionTokens: 100_000,
	}
	// billable prompt = 600k * 2 / 1M = 1.2
	// cache read = 400k * 0.5 / 1M = 0.2
	// cache write = 100k * 1.0 / 1M = 0.1
	// completion = 100k * 10 / 1M = 1.0
	// total = 2.5
	got := Cost(m, u)
	if diff := got - 2.5; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("cost = %v, want 2.5", got)
	}
}

func TestCacheSavings(t *testing.T) {
	m := store.Model{InputPrice: 2.0, CacheReadPrice: 0.5}
	u := providers.Usage{PromptTokens: 1_000_000, CacheReadTokens: 400_000}
	// Saved = 400k * (2.0 - 0.5) / 1M = 0.6
	got := CacheSavings(m, u)
	if diff := got - 0.6; diff > 1e-9 || diff < -1e-9 {
		t.Fatalf("savings = %v, want 0.6", got)
	}
	if CacheSavings(store.Model{InputPrice: 2.0, CacheReadPrice: 2.0}, u) != 0 {
		t.Fatal("expected zero savings when cache price equals input price")
	}
	if CacheSavings(m, providers.Usage{}) != 0 {
		t.Fatal("expected zero savings without cache tokens")
	}
}

func TestStreamAccumulator(t *testing.T) {
	acc := &StreamAccumulator{}
	acc.Add([]byte(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"get_weather","arguments":""}}]}}]}`))
	acc.Add([]byte(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":"}}]}}]}`))
	acc.Add([]byte(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Paris\"}"}}]}}]}`))
	acc.Add([]byte(`{"choices":[],"usage":{"prompt_tokens":120,"completion_tokens":30,"total_tokens":150}}`))
	u := acc.Finalize()
	if u.PromptTokens != 120 || u.CompletionTokens != 30 || u.TotalTokens != 150 {
		t.Fatalf("unexpected stream usage: %+v", u)
	}
	if acc.ToolCalls != 1 {
		t.Fatalf("tool calls = %d, want 1", acc.ToolCalls)
	}
}
