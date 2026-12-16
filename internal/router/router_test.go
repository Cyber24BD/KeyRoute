package router

import (
	"testing"

	"keyroute/internal/store"
)

func TestAnalyzeAndFilter(t *testing.T) {
	body := map[string]any{
		"stream": true,
		"tools":  []any{map[string]any{"type": "function"}},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "https://example.com/a.png"}},
			}},
		},
	}
	needs := AnalyzeRequest(body)
	if !needs.Vision || !needs.Tools || !needs.Stream {
		t.Fatalf("unexpected needs: %+v", needs)
	}

	textOnly := store.Model{ID: 1, ProviderID: 1, UpstreamModelID: "text", Enabled: true, SupportsTools: true}
	vision := store.Model{ID: 2, ProviderID: 1, UpstreamModelID: "vision", Enabled: true, SupportsTools: true, SupportsVision: true}
	noTools := store.Model{ID: 3, ProviderID: 1, UpstreamModelID: "notools", Enabled: true}
	provs := map[int64]store.Provider{1: {ID: 1, Name: "P", Enabled: true}}

	cands := BuildCandidates([]store.Model{textOnly, vision, noTools}, provs, needs)
	if len(cands) != 1 || cands[0].Model.UpstreamModelID != "vision" {
		t.Fatalf("expected only vision model, got %+v", cands)
	}

	textNeeds := Needs{}
	cands = BuildCandidates([]store.Model{textOnly, vision, noTools}, provs, textNeeds)
	if len(cands) != 3 {
		t.Fatalf("expected all 3 text candidates, got %d", len(cands))
	}
	if cands[0].Model.UpstreamModelID != "text" || cands[1].Model.UpstreamModelID != "vision" {
		t.Fatalf("priority order not preserved: %+v", cands)
	}
}

func TestSelectExplicit(t *testing.T) {
	provs := map[int64]store.Provider{
		1: {ID: 1, Name: "DeepSeek", Enabled: true},
		2: {ID: 2, Name: "OpenRouter", Enabled: true},
	}
	models := []store.Model{
		{ID: 10, ProviderID: 1, UpstreamModelID: "shared-model", Enabled: true},
		{ID: 11, ProviderID: 2, UpstreamModelID: "shared-model", Enabled: false},
		{ID: 12, ProviderID: 2, UpstreamModelID: "other-model", Enabled: false},
	}
	// Direct match prefers the enabled row.
	c, err := SelectExplicit("shared-model", models, provs)
	if err != nil || c.Model.ID != 10 || c.Provider.ID != 1 {
		t.Fatalf("direct select: %+v, %v", c, err)
	}
	// Provider-prefixed match works even for a disabled row candidate selection;
	// disabled model should be rejected because no enabled match exists.
	if _, err := SelectExplicit("openrouter/other-model", models, provs); err == nil {
		t.Fatal("expected disabled model error")
	}
	// Unknown model.
	if _, err := SelectExplicit("nope", models, provs); err == nil {
		t.Fatal("expected not found error")
	}
	// Prefixed selection resolves the right provider when model is enabled.
	models[1].Enabled = true
	c, err = SelectExplicit("openrouter/shared-model", models, provs)
	if err != nil || c.Provider.ID != 2 {
		t.Fatalf("prefixed select: %+v, %v", c, err)
	}
}
