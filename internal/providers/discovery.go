package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func fetchOpenAIModels(ctx context.Context, url, apiKey string) ([]DiscoveredModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	return doModelRequest(req)
}

func fetchAnthropicModels(ctx context.Context, url, apiKey string) ([]DiscoveredModel, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"?limit=1000", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if apiKey != "" {
		req.Header.Set("x-api-key", apiKey)
	}
	return doModelRequest(req)
}

func doModelRequest(req *http.Request) ([]DiscoveredModel, error) {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	return parseModelList(body)
}

type modelEntry struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	DisplayName2 string `json:"displayName"`

	// Rich metadata fields (OpenRouter, some gateways)
	ContextLength int `json:"context_length"`
	TopProvider   *struct {
		ContextLength       int `json:"context_length"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Architecture *struct {
		Modality        string   `json:"modality"`
		InputModalities []string `json:"input_modalities"`
	} `json:"architecture"`
	SupportedParameters []string    `json:"supported_parameters"`
	Pricing             *pricingRaw `json:"pricing"`
}

type pricingRaw struct {
	Prompt         floatOrString `json:"prompt"`
	Completion     floatOrString `json:"completion"`
	CacheRead      floatOrString `json:"input_cache_read"`
	CacheWrite     floatOrString `json:"input_cache_write"`
}

// floatOrString accepts either JSON numbers or numeric strings (OpenRouter
// returns pricing as strings).
type floatOrString float64

func (f *floatOrString) UnmarshalJSON(data []byte) error {
	s := strings.Trim(string(data), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = floatOrString(v)
	return nil
}

func normalizeEntries(entries []modelEntry) []DiscoveredModel {
	seen := map[string]bool{}
	var out []DiscoveredModel
	for _, e := range entries {
		id := strings.TrimSpace(e.ID)
		if id == "" {
			id = strings.TrimSpace(e.Name)
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		display := e.DisplayName
		if display == "" {
			display = e.DisplayName2
		}
		if display == "" {
			display = e.Name
		}
		if display == id {
			display = ""
		}
		dm := DiscoveredModel{ID: id, DisplayName: display}
		meta := &dm.Metadata
		if e.ContextLength > 0 {
			meta.ContextLength = e.ContextLength
		}
		if e.TopProvider != nil {
			if e.TopProvider.ContextLength > 0 {
				meta.ContextLength = e.TopProvider.ContextLength
			}
			if e.TopProvider.MaxCompletionTokens > 0 {
				meta.OutputLength = e.TopProvider.MaxCompletionTokens
			}
		}
		if e.Architecture != nil {
			if strings.Contains(e.Architecture.Modality, "image") {
				v := true
				meta.Vision = &v
			}
			for _, m := range e.Architecture.InputModalities {
				if m == "image" {
					v := true
					meta.Vision = &v
				}
			}
		}
		if len(e.SupportedParameters) > 0 {
			// Gateways often publish an incomplete supported_parameters list, so
			// only honour positive capability signals here. Absence of "tools"
			// is not proof that a chat model cannot call tools; the heuristic
			// default stands unless explicit metadata says otherwise.
			hasTools := false
			hasReasoning := false
			for _, p := range e.SupportedParameters {
				switch p {
				case "tools", "tool_choice", "function_call":
					hasTools = true
				case "reasoning", "include_reasoning":
					hasReasoning = true
				}
			}
			if hasTools {
				t := true
				meta.Tools = &t
			}
			if hasReasoning {
				r := true
				meta.Thinking = &r
			}
		}
		if e.Pricing != nil {
			// OpenRouter-style pricing is USD per token; convert to per 1M.
			if e.Pricing.Prompt > 0 {
				meta.InputPrice = float64(e.Pricing.Prompt) * 1_000_000
			}
			if e.Pricing.Completion > 0 {
				meta.OutputPrice = float64(e.Pricing.Completion) * 1_000_000
			}
			if e.Pricing.CacheRead > 0 {
				meta.CacheReadPrice = float64(e.Pricing.CacheRead) * 1_000_000
			}
			if e.Pricing.CacheWrite > 0 {
				meta.CacheWritePrice = float64(e.Pricing.CacheWrite) * 1_000_000
			}
		}
		out = append(out, dm)
	}
	return out
}

func parseModelList(body []byte) ([]DiscoveredModel, error) {
	// Common shape: {"data":[{...}]} (OpenAI, Anthropic, many gateways)
	var withData struct {
		Data []modelEntry `json:"data"`
	}
	if err := json.Unmarshal(body, &withData); err == nil && len(withData.Data) > 0 {
		return normalizeEntries(withData.Data), nil
	}

	// Alternate shape: {"models":[{...}]}
	var withModels struct {
		Models []modelEntry `json:"models"`
	}
	if err := json.Unmarshal(body, &withModels); err == nil && len(withModels.Models) > 0 {
		return normalizeEntries(withModels.Models), nil
	}

	// Raw array shape: [{...}]
	var arr []modelEntry
	if err := json.Unmarshal(body, &arr); err == nil && len(arr) > 0 {
		return normalizeEntries(arr), nil
	}

	// Some gateways return {"data":{"models":[...]}}
	var nested struct {
		Data struct {
			Models []modelEntry `json:"models"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &nested); err == nil && len(nested.Data.Models) > 0 {
		return normalizeEntries(nested.Data.Models), nil
	}

	// Empty but valid list response.
	if strings.Contains(string(body), `"data"`) || strings.Contains(string(body), `"models"`) {
		return nil, nil
	}
	return nil, fmt.Errorf("unrecognised model list response: %s", truncate(string(body), 200))
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
