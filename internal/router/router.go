// Package router implements candidate selection and the virtual "auto" model
// fallback logic.
package router

import (
	"encoding/json"
	"fmt"
	"strings"

	"keyroute/internal/providers"
	"keyroute/internal/store"
)

// Needs describes capabilities required by an incoming request.
type Needs struct {
	Vision bool
	Tools  bool
	Stream bool
}

// AnalyzeRequest derives required capabilities from an OpenAI chat request.
func AnalyzeRequest(body map[string]any) Needs {
	var n Needs
	if stream, _ := body["stream"].(bool); stream {
		n.Stream = true
	}
	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		n.Tools = true
	}
	if messages, ok := body["messages"].([]any); ok {
		for _, rm := range messages {
			m, ok := rm.(map[string]any)
			if !ok {
				continue
			}
			raw, _ := json.Marshal(m["content"])
			if providers.ContentHasImage(raw) {
				n.Vision = true
				break
			}
		}
	}
	return n
}

// Compatible reports whether model m can serve a request with needs n.
func Compatible(m store.Model, n Needs) bool {
	if n.Vision && !m.SupportsVision {
		return false
	}
	if n.Tools && !m.SupportsTools {
		return false
	}
	return true
}

// Candidate pairs a stored model row with its provider.
type Candidate struct {
	Model    store.Model
	Provider store.Provider
}

// Target converts a candidate into an upstream ChatTarget.
func (c Candidate) Target(apiKey string) providers.ChatTarget {
	return providers.ChatTarget{
		Protocol:   c.Provider.Protocol,
		BaseURL:    c.Provider.BaseURL,
		APIKey:     apiKey,
		UpstreamID: c.Model.UpstreamModelID,
	}
}

// BuildCandidates returns enabled models from enabled providers in priority
// order, filtered by request needs.
func BuildCandidates(models []store.Model, providersByID map[int64]store.Provider, needs Needs) []Candidate {
	var out []Candidate
	for _, m := range models {
		if !m.Enabled {
			continue
		}
		p, ok := providersByID[m.ProviderID]
		if !ok || !p.Enabled {
			continue
		}
		if !Compatible(m, needs) {
			continue
		}
		out = append(out, Candidate{Model: m, Provider: p})
	}
	return out
}

// SelectExplicit finds the stored model row for an explicitly requested model.
// It matches by "upstreamModelID" and, when ambiguous, prefers a model whose
// provider is enabled. It also accepts "provider/model" style IDs.
func SelectExplicit(requested string, models []store.Model, providersByID map[int64]store.Provider) (*Candidate, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" {
		return nil, fmt.Errorf("model is required")
	}
	// Direct match on upstream ID.
	var matches []store.Model
	for _, m := range models {
		if m.UpstreamModelID == requested {
			matches = append(matches, m)
		}
	}
	if len(matches) == 0 {
		// Try provider-prefixed: providerName/upstreamID or providerID/upstreamID.
		if idx := strings.Index(requested, "/"); idx > 0 {
			prefix := requested[:idx]
			rest := requested[idx+1:]
			for _, m := range models {
				if m.UpstreamModelID != rest {
					continue
				}
				if p, ok := providersByID[m.ProviderID]; ok &&
					(strings.EqualFold(p.Name, prefix) || fmt.Sprintf("%d", p.ID) == prefix) {
					matches = append(matches, m)
				}
			}
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("model %q not found", requested)
	}
	// Prefer enabled model + enabled provider.
	pick := matches[0]
	foundEnabled := false
	for _, m := range matches {
		p, ok := providersByID[m.ProviderID]
		if m.Enabled && ok && p.Enabled {
			pick = m
			foundEnabled = true
			break
		}
	}
	if !foundEnabled && !pick.Enabled {
		return nil, fmt.Errorf("model %q is disabled", requested)
	}
	p, ok := providersByID[pick.ProviderID]
	if !ok {
		return nil, fmt.Errorf("provider for model %q not found", requested)
	}
	if !p.Enabled {
		return nil, fmt.Errorf("provider %q is disabled", p.Name)
	}
	return &Candidate{Model: pick, Provider: p}, nil
}
