// Package usage extracts token usage, counts messages and tool calls, and
// computes cost estimates from model pricing.
package usage

import (
	"encoding/json"

	"keyroute/internal/providers"
	"keyroute/internal/store"
)

// MessageCounts summarizes the shape of a chat request.
type MessageCounts struct {
	User      int
	Assistant int
	System    int
	ToolCalls int
	HasImage  bool
	HasTools  bool
	Stream    bool
}

// CountMessages inspects OpenAI-style request messages.
func CountMessages(body map[string]any) MessageCounts {
	var c MessageCounts
	if stream, _ := body["stream"].(bool); stream {
		c.Stream = true
	}
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		c.HasTools = true
	}
	messages, _ := body["messages"].([]any)
	for _, rm := range messages {
		m, ok := rm.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		switch role {
		case "user":
			c.User++
		case "assistant":
			c.Assistant++
		case "system", "developer":
			c.System++
		}
		if tcs, ok := m["tool_calls"].([]any); ok {
			c.ToolCalls += len(tcs)
		}
		raw, _ := json.Marshal(m["content"])
		if providers.ContentHasImage(raw) {
			c.HasImage = true
		}
	}
	return c
}

// Cost computes the estimated USD cost of a request given prices per million
// tokens. Cache read tokens are billed at cacheReadPrice when set, otherwise
// at the input price. Cache write tokens use cacheWritePrice when set,
// otherwise input price.
func Cost(m store.Model, u providers.Usage) float64 {
	const perMillion = 1_000_000.0
	prompt := float64(u.PromptTokens)
	cacheRead := float64(u.CacheReadTokens)
	cacheWrite := float64(u.CacheWriteTokens)
	completion := float64(u.CompletionTokens)

	inputPrice := m.InputPrice
	cacheReadPrice := m.CacheReadPrice
	if cacheReadPrice <= 0 {
		cacheReadPrice = inputPrice
	}
	cacheWritePrice := m.CacheWritePrice
	if cacheWritePrice <= 0 {
		cacheWritePrice = inputPrice
	}

	// Prompt tokens typically include cached tokens on OpenAI-compatible APIs;
	// avoid double-billing by charging non-cached prompt tokens at input price.
	billablePrompt := prompt
	if cacheRead > 0 && cacheRead <= prompt {
		billablePrompt = prompt - cacheRead
	}
	cost := (billablePrompt*inputPrice +
		cacheRead*cacheReadPrice +
		cacheWrite*cacheWritePrice +
		completion*m.OutputPrice) / perMillion
	if cost < 0 {
		return 0
	}
	return cost
}

// CacheSavings computes how much money cached prompt tokens saved compared
// with paying the full input price for them. It is zero when cache-read
// tokens were not reported or no discount applies.
func CacheSavings(m store.Model, u providers.Usage) float64 {
	const perMillion = 1_000_000.0
	if u.CacheReadTokens <= 0 || m.InputPrice <= 0 {
		return 0
	}
	discount := m.InputPrice - m.CacheReadPrice
	if m.CacheReadPrice <= 0 {
		discount = m.InputPrice
	}
	if discount <= 0 {
		return 0
	}
	return float64(u.CacheReadTokens) * discount / perMillion
}

// ExtractUsage parses token usage from a non-streaming OpenAI response body.
func ExtractUsage(body []byte) providers.Usage {
	var probe struct {
		Usage *struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			TotalTokens         int `json:"total_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionTokensDetails *struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
			PromptCacheHitTokens  int `json:"prompt_cache_hit_tokens"`
			PromptCacheMissTokens int `json:"prompt_cache_miss_tokens"`
		} `json:"usage"`
	}
	var u providers.Usage
	if err := json.Unmarshal(body, &probe); err != nil || probe.Usage == nil {
		return u
	}
	u.PromptTokens = probe.Usage.PromptTokens
	u.CompletionTokens = probe.Usage.CompletionTokens
	u.TotalTokens = probe.Usage.TotalTokens
	if probe.Usage.PromptTokensDetails != nil {
		u.CacheReadTokens = probe.Usage.PromptTokensDetails.CachedTokens
	}
	if probe.Usage.CompletionTokensDetails != nil {
		u.ReasoningTokens = probe.Usage.CompletionTokensDetails.ReasoningTokens
	}
	if probe.Usage.PromptCacheHitTokens > 0 {
		u.CacheReadTokens = probe.Usage.PromptCacheHitTokens
	}
	u.CacheWriteTokens = probe.Usage.PromptCacheMissTokens
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
	return u
}

// StreamAccumulator collects usage and generated tool calls from streamed
// OpenAI-compatible chunks.
type StreamAccumulator struct {
	Usage     providers.Usage
	ToolCalls int
}

// Add ingests one streamed chunk payload (the JSON after "data:").
func (a *StreamAccumulator) Add(chunk []byte) {
	u := ExtractUsage(chunk)
	if u.TotalTokens > 0 || u.PromptTokens > 0 || u.CompletionTokens > 0 {
		if u.PromptTokens > 0 {
			a.Usage.PromptTokens = u.PromptTokens
		}
		if u.CompletionTokens > 0 {
			a.Usage.CompletionTokens = u.CompletionTokens
		}
		if u.TotalTokens > 0 {
			a.Usage.TotalTokens = u.TotalTokens
		}
		if u.CacheReadTokens > 0 {
			a.Usage.CacheReadTokens = u.CacheReadTokens
		}
		if u.CacheWriteTokens > 0 {
			a.Usage.CacheWriteTokens = u.CacheWriteTokens
		}
		if u.ReasoningTokens > 0 {
			a.Usage.ReasoningTokens = u.ReasoningTokens
		}
	}
	var probe struct {
		Choices []struct {
			Delta struct {
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name string `json:"name"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(chunk, &probe); err == nil {
		for _, c := range probe.Choices {
			for _, tc := range c.Delta.ToolCalls {
				// Count a tool call once, at the chunk carrying its ID/name.
				if tc.ID != "" || tc.Function.Name != "" {
					a.ToolCalls++
				}
			}
		}
	}
}

// Finalize fills total tokens if only prompt/completion were reported.
func (a *StreamAccumulator) Finalize() providers.Usage {
	u := a.Usage
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
	return u
}

// CountResponseToolCalls counts tool calls in a non-streaming response body.
func CountResponseToolCalls(body []byte) int {
	var probe struct {
		Choices []struct {
			Message struct {
				ToolCalls []json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return 0
	}
	n := 0
	for _, c := range probe.Choices {
		n += len(c.Message.ToolCalls)
	}
	return n
}
