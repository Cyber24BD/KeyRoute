package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"keyroute/internal/providers"
	"keyroute/internal/store"
)

func TestPreviewAndImportSelectedModelsOnly(t *testing.T) {
	env := newEnv(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[
				{"id":"deepseek-reasoner","context_length":128000},
				{"id":"claude-sonnet-4-20250514"},
				{"id":"text-embedding-3-small"},
				{"id":"gpt-4o-mini"}
			]}`))
		case "/v1/chat/completions":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["model"] == "gpt-4o-mini" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"model not available on this account"}}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	// Preview for an unsaved form must not persist anything.
	options, err := env.managers.PreviewModels(t.Context(), providers.ProviderInput{
		Name: "OpenRouter", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "key", Enabled: true,
	})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(options) != 4 {
		t.Fatalf("expected 4 options, got %d", len(options))
	}
	byID := map[string]providers.ModelOption{}
	for _, o := range options {
		byID[o.ID] = o
	}
	if !byID["claude-sonnet-4-20250514"].Vision || !byID["claude-sonnet-4-20250514"].Thinking {
		t.Fatalf("claude detection missing: %+v", byID["claude-sonnet-4-20250514"])
	}
	if byID["text-embedding-3-small"].Tools {
		t.Fatalf("embedding model should not advertise tools")
	}
	all, _ := env.store.ListModels(0)
	if len(all) != 0 {
		t.Fatalf("preview persisted %d models", len(all))
	}

	// Save provider with account + tag metadata.
	p, err := env.managers.Create(providers.ProviderInput{
		Name: "OpenRouter", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKey: "key",
		Account: "personal", Tag: "free-tier", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := env.store.GetProvider(p.ID)
	if stored.Account != "personal" || stored.Tag != "free-tier" {
		t.Fatalf("account/tag not persisted: %+v", stored)
	}

	// Import only 2 of the 4 models.
	added, err := env.managers.ImportModels(t.Context(), p.ID, []string{"deepseek-reasoner", "claude-sonnet-4-20250514"}, true)
	if err != nil || added != 2 {
		t.Fatalf("import added=%d err=%v", added, err)
	}
	models, _ := env.store.ListModels(p.ID)
	if len(models) != 2 {
		t.Fatalf("expected exactly 2 stored models, got %d", len(models))
	}
	for _, m := range models {
		if !m.Enabled {
			t.Fatalf("imported model should be enabled: %+v", m)
		}
	}

	// Preview again must mark already-added models.
	again, err := env.managers.PreviewSavedModels(t.Context(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range again {
		want := o.ID == "deepseek-reasoner" || o.ID == "claude-sonnet-4-20250514"
		if o.AlreadyAdded != want {
			t.Fatalf("%s alreadyAdded=%v want %v", o.ID, o.AlreadyAdded, want)
		}
	}

	// Validation: working model succeeds, failing upstream model returns error.
	ok := env.managers.ValidateModel(t.Context(), p.ID, "deepseek-reasoner")
	if !ok.OK {
		t.Fatalf("expected validation success, got %+v", ok)
	}
	added2, _ := env.managers.ImportModels(t.Context(), p.ID, []string{"gpt-4o-mini"}, true)
	if added2 != 1 {
		t.Fatalf("expected gpt-4o-mini import, added=%d", added2)
	}
	bad := env.managers.ValidateModel(t.Context(), p.ID, "gpt-4o-mini")
	if bad.OK {
		t.Fatalf("expected validation failure, got %+v", bad)
	}
	_ = store.ErrNotFound
}
