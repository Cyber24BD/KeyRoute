package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keyroute/internal/store"
)

func sampleModels() []store.Model {
	return []store.Model{
		{ID: 1, ProviderID: 1, ProviderName: "Alpha", UpstreamModelID: "gpt-4o-mini", DisplayName: "GPT-4o mini", ContextLimit: 128000, OutputLimit: 16384},
		{ID: 2, ProviderID: 2, ProviderName: "Beta", UpstreamModelID: "gpt-4o-mini", DisplayName: "Duplicate from Beta", ContextLimit: 64000},
		{ID: 3, ProviderID: 1, ProviderName: "Alpha", UpstreamModelID: "claude-sonnet-4", DisplayName: "Claude Sonnet 4", ContextLimit: 200000},
	}
}

func TestBuildRefsSelectsAutoAndModels(t *testing.T) {
	models := sampleModels()
	refs := BuildRefs([]string{"auto", "3"}, models)
	if len(refs) != 2 {
		t.Fatalf("refs = %d, want 2: %+v", len(refs), refs)
	}
	if refs[0].LocalID != "auto" || refs[1].LocalID != "claude-sonnet-4" {
		t.Fatalf("unexpected refs: %+v", refs)
	}

	// Duplicate upstream IDs are disambiguated with provider prefix.
	refs = BuildRefs([]string{"1", "2"}, models)
	if len(refs) != 2 || refs[0].LocalID != "Alpha/gpt-4o-mini" || refs[1].LocalID != "Beta/gpt-4o-mini" {
		t.Fatalf("duplicate handling failed: %+v", refs)
	}
}

func TestBuildConfigShape(t *testing.T) {
	models := sampleModels()
	refs := BuildRefs([]string{"auto", "3"}, models)
	cfg, defaultRef := Build(ConfigInput{
		BaseURL: "http://127.0.0.1:11435/v1",
		APIKey:  "kr_local_test",
		Default: "auto",
		Models:  refs,
	})
	if defaultRef != "keyroute/auto" {
		t.Fatalf("defaultRef = %q, want keyroute/auto", defaultRef)
	}
	if cfg["$schema"] != SchemaURL {
		t.Fatalf("missing schema: %v", cfg["$schema"])
	}
	b, _ := json.Marshal(cfg)
	var parsed map[string]any
	if err := json.Unmarshal(b, &parsed); err != nil {
		t.Fatal(err)
	}
	providers := parsed["providers"].(map[string]any)
	kr := providers["keyroute"].(map[string]any)
	if kr["package"] != OpenAICompatiblePackage {
		t.Fatalf("package = %v", kr["package"])
	}
	settings := kr["settings"].(map[string]any)
	if settings["baseURL"] != "http://127.0.0.1:11435/v1" || settings["apiKey"] != "kr_local_test" {
		t.Fatalf("settings = %v", settings)
	}
	modelsMap := kr["models"].(map[string]any)
	if _, ok := modelsMap["auto"]; !ok {
		t.Fatal("auto model missing")
	}
	claude := modelsMap["claude-sonnet-4"].(map[string]any)
	limit := claude["limit"].(map[string]any)
	if limit["context"].(float64) != 200000 {
		t.Fatalf("limit = %v", limit)
	}
	if parsed["model"] != "keyroute/auto" {
		t.Fatalf("default model = %v", parsed["model"])
	}
}

func TestMergePreservesExistingProviders(t *testing.T) {
	existing := map[string]any{
		"$schema": SchemaURL,
		"model":   "other/something",
		"providers": map[string]any{
			"other": map[string]any{"name": "Other"},
		},
	}
	refs := BuildRefs([]string{"3"}, sampleModels())
	cfg, defaultRef := Build(ConfigInput{
		BaseURL:  "http://127.0.0.1:11435/v1",
		APIKey:   "k",
		Default:  "claude-sonnet-4",
		Models:   refs,
		Existing: existing,
	})
	providers := cfg["providers"].(map[string]any)
	if _, ok := providers["other"]; !ok {
		t.Fatal("existing provider lost during merge")
	}
	if _, ok := providers["keyroute"]; !ok {
		t.Fatal("keyroute provider not added")
	}
	if defaultRef != "keyroute/claude-sonnet-4" {
		t.Fatalf("defaultRef = %q", defaultRef)
	}
}

func TestWriteFileBacksUpInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)
	if err := os.WriteFile(path, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := map[string]any{"$schema": SchemaURL}
	backup, err := WriteFile(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" {
		t.Fatal("expected backup for invalid JSON")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatal("backup missing")
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), SchemaURL) {
		t.Fatalf("file not rewritten: %s", data)
	}
}

func TestReadExistingAndExtractKey(t *testing.T) {
	dir := t.TempDir()
	content := `{"providers":{"keyroute":{"settings":{"apiKey":"kr_local_abc"}}}}`
	_ = os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(content), 0o644)
	existing := ReadExisting(dir)
	if got := ExistingKeyRouteAPIKey(existing); got != "kr_local_abc" {
		t.Fatalf("extracted key = %q", got)
	}
}
