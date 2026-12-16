package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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

func parseModelList(body []byte) ([]DiscoveredModel, error) {
	type modelEntry struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		DisplayName2 string `json:"displayName"`
	}
	normalize := func(entries []modelEntry) []DiscoveredModel {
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
			out = append(out, DiscoveredModel{ID: id, DisplayName: display})
		}
		return out
	}

	// Common shape: {"data":[{...}]} (OpenAI, Anthropic, many gateways)
	var withData struct {
		Data []modelEntry `json:"data"`
	}
	if err := json.Unmarshal(body, &withData); err == nil && len(withData.Data) > 0 {
		return normalize(withData.Data), nil
	}

	// Alternate shape: {"models":[{...}]}
	var withModels struct {
		Models []modelEntry `json:"models"`
	}
	if err := json.Unmarshal(body, &withModels); err == nil && len(withModels.Models) > 0 {
		return normalize(withModels.Models), nil
	}

	// Raw array shape: [{...}]
	var arr []modelEntry
	if err := json.Unmarshal(body, &arr); err == nil && len(arr) > 0 {
		return normalize(arr), nil
	}

	// Some gateways return {"data":{"models":[...]}}
	var nested struct {
		Data struct {
			Models []modelEntry `json:"models"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &nested); err == nil && len(nested.Data.Models) > 0 {
		return normalize(nested.Data.Models), nil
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
