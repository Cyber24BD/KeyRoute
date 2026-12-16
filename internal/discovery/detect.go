// Package discovery provides model capability/limit auto-detection from
// provider listing metadata plus heuristic matching against a built-in
// catalog. Manual user overrides always win because detection only fills in
// defaults when a model is first added.
package discovery

import (
	"strings"
)

// Detection holds auto-detected capability and limit values for a model.
type Detection struct {
	Vision      bool
	Thinking    bool
	Tools       bool
	Context     int
	Output      int
	InputPrice  float64 // per 1M tokens
	OutputPrice float64
	CacheRead   float64
	CacheWrite  float64
	Source      string // "provider_metadata" | "catalog" | "heuristic" | "default"
}

// Metadata is optional extra data a provider returns in its model listing
// (e.g. OpenRouter includes pricing/architecture; some gateways include
// context_length).
type Metadata struct {
	ContextLength   int
	OutputLength    int
	Vision          *bool
	Thinking        *bool
	Tools           *bool
	InputPrice      float64 // already per 1M tokens
	OutputPrice     float64
	CacheReadPrice  float64
	CacheWritePrice float64
}

// Detect computes a Detection for a model ID, preferring explicit provider
// metadata over catalog matches over name heuristics.
func Detect(modelID string, meta Metadata) Detection {
	d := heuristic(strings.ToLower(modelID))
	d.Source = "heuristic"
	applyCatalog(&d, strings.ToLower(modelID))
	mergeMetadata(&d, meta)
	return d
}

func mergeMetadata(d *Detection, m Metadata) {
	changed := false
	if m.ContextLength > 0 {
		d.Context = m.ContextLength
		changed = true
	}
	if m.OutputLength > 0 {
		d.Output = m.OutputLength
		changed = true
	}
	if m.Vision != nil {
		d.Vision = *m.Vision
		changed = true
	}
	if m.Thinking != nil {
		d.Thinking = *m.Thinking
		changed = true
	}
	if m.Tools != nil {
		d.Tools = *m.Tools
		changed = true
	}
	if m.InputPrice > 0 {
		d.InputPrice = m.InputPrice
		changed = true
	}
	if m.OutputPrice > 0 {
		d.OutputPrice = m.OutputPrice
		changed = true
	}
	if m.CacheReadPrice > 0 {
		d.CacheRead = m.CacheReadPrice
		changed = true
	}
	if m.CacheWritePrice > 0 {
		d.CacheWrite = m.CacheWritePrice
		changed = true
	}
	if changed && (d.Source == "heuristic" || d.Source == "catalog" || d.Source == "default") {
		d.Source = "provider_metadata"
	}
}

func heuristic(id string) Detection {
	d := Detection{Tools: true, Context: 0, Output: 0}
	contains := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(id, s) {
				return true
			}
		}
		return false
	}

	// Vision heuristics.
	if contains("vision", "gpt-4o", "gpt-4.1", "gpt-4.5", "gpt-5", "o1", "o3", "o4", "claude-3", "claude-4", "claude-sonnet", "claude-opus", "claude-haiku", "gemini", "llama-3.2", "llama-4", "qwen-vl", "qwen2-vl", "qwen2.5-vl", "qwen3-vl", "pixtral", "llava", "internvl", "minicpm-v", "glm-4v", "grok-2-vision", "grok-4", "kimi-vl", "step-1v") {
		d.Vision = true
	}

	// Thinking / reasoning heuristics.
	if contains("thinking", "reasoner", "reasoning", "-r1", "deepseek-r1", "deepseek-reasoner", "o1", "o3", "o4", "gpt-5", "claude-3-7", "claude-4", "claude-sonnet-4", "claude-opus-4", "gemini-2.5", "gemini-3", "qwq", "qwen3", "magistral", "kimi-k2-thinking", "glm-4.5", "glm-4.6", "glm-4.7", "grok-3-mini", "grok-4", "minimax-m2", "ernie-4.5-thinking", "deepseek-v3.1", "deepseek-v3.2", "deepseek-v4") {
		d.Thinking = true
	}

	// Context length heuristics (tokens).
	switch {
	case contains("gemini-1.5", "gemini-2.0", "gemini-2.5", "gemini-3"):
		d.Context = 1_000_000
	case contains("claude"):
		d.Context = 200_000
	case contains("gpt-4o", "gpt-4.1", "gpt-4.5", "gpt-5"):
		d.Context = 128_000
	case contains("o1", "o3", "o4", "o4-mini"):
		d.Context = 200_000
	case contains("deepseek"):
		d.Context = 128_000
	case contains("qwen3", "qwen-3"):
		d.Context = 128_000
	case contains("qwen"):
		d.Context = 32_768
	case contains("llama-4"):
		d.Context = 1_000_000
	case contains("llama-3.1", "llama-3.2", "llama-3.3"):
		d.Context = 128_000
	case contains("llama"):
		d.Context = 8_192
	case contains("mistral-large", "mistral-small", "mistral-medium"):
		d.Context = 128_000
	case contains("codestral"):
		d.Context = 256_000
	case contains("grok"):
		d.Context = 256_000
	case contains("kimi"):
		d.Context = 256_000
	case contains("glm-4"):
		d.Context = 128_000
	case contains("gemma"):
		d.Context = 128_000
	}

	// Output length heuristics.
	switch {
	case contains("claude"):
		d.Output = 64_000
	case contains("gpt-4o", "gpt-4.1"):
		d.Output = 16_384
	case contains("gpt-5"):
		d.Output = 128_000
	case contains("o1", "o3", "o4"):
		d.Output = 100_000
	case contains("gemini"):
		d.Output = 65_536
	case contains("deepseek"):
		d.Output = 32_768
	case contains("qwen"):
		d.Output = 32_768
	case contains("llama"):
		d.Output = 8_192
	case contains("grok"):
		d.Output = 32_768
	case contains("kimi"):
		d.Output = 32_768
	}

	// Embeds/rerankers/image/tts models are not chat/tool models.
	if contains("embed", "rerank", "whisper", "tts-", "dall-e", "image", "moderation", "transcribe", "audio") {
		d.Tools = false
		d.Context = 0
		d.Output = 0
		d.Vision = false
		d.Thinking = false
		d.Source = "default"
	}
	return d
}

// catalogEntries are well-known model families with documented pricing and
// limits. Prices are USD per 1M tokens and are only defaults: users can edit
// every value on the Models screen.
type catalogEntry struct {
	match       []string
	context     int
	output      int
	vision      bool
	thinking    bool
	inputPrice  float64
	outputPrice float64
	cacheRead   float64
}

var catalog = []catalogEntry{
	// DeepSeek
	{match: []string{"deepseek-chat"}, context: 128_000, output: 8_192, vision: false, thinking: false, inputPrice: 0.27, outputPrice: 1.10, cacheRead: 0.07},
	{match: []string{"deepseek-reasoner"}, context: 128_000, output: 64_000, vision: false, thinking: true, inputPrice: 0.55, outputPrice: 2.19, cacheRead: 0.14},
	{match: []string{"deepseek-v3", "deepseek-v4"}, context: 128_000, output: 32_768, vision: false, thinking: true, inputPrice: 0.27, outputPrice: 1.10},
	// OpenAI
	{match: []string{"gpt-4o-mini"}, context: 128_000, output: 16_384, vision: true, inputPrice: 0.15, outputPrice: 0.60, cacheRead: 0.075},
	{match: []string{"gpt-4o"}, context: 128_000, output: 16_384, vision: true, inputPrice: 2.50, outputPrice: 10.00, cacheRead: 1.25},
	{match: []string{"gpt-4.1-mini"}, context: 1_000_000, output: 32_768, vision: true, inputPrice: 0.40, outputPrice: 1.60, cacheRead: 0.10},
	{match: []string{"gpt-4.1-nano"}, context: 1_000_000, output: 32_768, vision: true, inputPrice: 0.10, outputPrice: 0.40, cacheRead: 0.025},
	{match: []string{"gpt-4.1"}, context: 1_000_000, output: 32_768, vision: true, inputPrice: 2.00, outputPrice: 8.00, cacheRead: 0.50},
	{match: []string{"gpt-5-mini"}, context: 400_000, output: 128_000, vision: true, thinking: true, inputPrice: 0.25, outputPrice: 2.00, cacheRead: 0.025},
	{match: []string{"gpt-5"}, context: 400_000, output: 128_000, vision: true, thinking: true, inputPrice: 1.25, outputPrice: 10.00, cacheRead: 0.125},
	{match: []string{"o4-mini"}, context: 200_000, output: 100_000, vision: true, thinking: true, inputPrice: 1.10, outputPrice: 4.40, cacheRead: 0.275},
	{match: []string{"o3-mini"}, context: 200_000, output: 100_000, vision: false, thinking: true, inputPrice: 1.10, outputPrice: 4.40, cacheRead: 0.55},
	{match: []string{"o3"}, context: 200_000, output: 100_000, vision: true, thinking: true, inputPrice: 2.00, outputPrice: 8.00, cacheRead: 0.50},
	// Anthropic
	{match: []string{"claude-sonnet-4", "claude-4-sonnet"}, context: 200_000, output: 64_000, vision: true, thinking: true, inputPrice: 3.00, outputPrice: 15.00, cacheRead: 0.30},
	{match: []string{"claude-opus-4"}, context: 200_000, output: 32_000, vision: true, thinking: true, inputPrice: 15.00, outputPrice: 75.00, cacheRead: 1.50},
	{match: []string{"claude-3-7-sonnet"}, context: 200_000, output: 64_000, vision: true, thinking: true, inputPrice: 3.00, outputPrice: 15.00, cacheRead: 0.30},
	{match: []string{"claude-3-5-haiku", "claude-haiku"}, context: 200_000, output: 8_192, vision: true, inputPrice: 0.80, outputPrice: 4.00, cacheRead: 0.08},
	{match: []string{"claude-3-5-sonnet", "claude-sonnet"}, context: 200_000, output: 8_192, vision: true, inputPrice: 3.00, outputPrice: 15.00, cacheRead: 0.30},
	// Google
	{match: []string{"gemini-2.5-pro"}, context: 1_048_576, output: 65_536, vision: true, thinking: true, inputPrice: 1.25, outputPrice: 10.00},
	{match: []string{"gemini-2.5-flash"}, context: 1_048_576, output: 65_536, vision: true, thinking: true, inputPrice: 0.30, outputPrice: 2.50},
	{match: []string{"gemini-2.0-flash"}, context: 1_048_576, output: 8_192, vision: true, inputPrice: 0.10, outputPrice: 0.40},
	{match: []string{"gemini-1.5-pro"}, context: 2_000_000, output: 8_192, vision: true, inputPrice: 1.25, outputPrice: 5.00},
	// Common open models
	{match: []string{"qwen3-coder"}, context: 262_144, output: 65_536, vision: false, thinking: true, inputPrice: 0.30, outputPrice: 1.20},
	{match: []string{"qwen3"}, context: 131_072, output: 32_768, thinking: true, inputPrice: 0.20, outputPrice: 0.60},
	{match: []string{"llama-4-scout"}, context: 10_000_000, output: 32_768, vision: true},
	{match: []string{"llama-4-maverick"}, context: 1_000_000, output: 32_768, vision: true},
	{match: []string{"grok-4"}, context: 256_000, output: 32_768, vision: true, thinking: true, inputPrice: 3.00, outputPrice: 15.00},
	{match: []string{"grok-3-mini"}, context: 131_072, output: 32_768, thinking: true, inputPrice: 0.30, outputPrice: 0.50},
}

func applyCatalog(d *Detection, id string) {
	for _, e := range catalog {
		for _, m := range e.match {
			if strings.Contains(id, m) {
				d.Context = e.context
				d.Output = e.output
				if e.vision {
					d.Vision = true
				}
				if e.thinking {
					d.Thinking = true
				}
				if e.inputPrice > 0 {
					d.InputPrice = e.inputPrice
					d.OutputPrice = e.outputPrice
					d.CacheRead = e.cacheRead
				}
				d.Source = "catalog"
				return
			}
		}
	}
}
