// Package opencode generates and merges OpenCode (opencode.json) project
// configuration pointing at KeyRoute's local OpenAI-compatible endpoint.
package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keyroute/internal/store"
)

const (
	ProviderKey  = "keyroute"
	ProviderName = "KeyRoute"
	// OpenAICompatiblePackage is the runtime package OpenCode uses for generic
	// OpenAI-compatible gateways.
	OpenAICompatiblePackage = "@ai-sdk/openai-compatible"
	SchemaURL               = "https://opencode.ai/config.json"
	ConfigFileName          = "opencode.json"
	AutoModelID             = "auto"
)

// ModelRef describes one model entry to place in the generated config.
type ModelRef struct {
	// LocalID is the model id clients send to the local endpoint (the
	// opencode model key and modelID unless disambiguated).
	LocalID     string
	UpstreamID  string
	DisplayName string
	Context     int
	Output      int
}

// ConfigInput drives config generation.
type ConfigInput struct {
	BaseURL string // e.g. http://127.0.0.1:11435/v1
	APIKey  string
	Default string // local model id used for top-level "model"
	Models  []ModelRef
	// Existing is the parsed contents of an existing opencode.json, if any.
	Existing map[string]any
}

// BuildRefs converts selected models into ModelRefs. Selection is a list of
// local model identifiers: "auto" and/or store model IDs as strings. Models
// that would collide with another provider's upstream ID get the
// "providerName/upstreamID" form, which the local router understands.
func BuildRefs(selection []string, all []store.Model) []ModelRef {
	byID := map[int64]store.Model{}
	for _, m := range all {
		byID[m.ID] = m
	}
	byUpstream := map[string][]store.Model{}
	for _, m := range all {
		byUpstream[m.UpstreamModelID] = append(byUpstream[m.UpstreamModelID], m)
	}

	var refs []ModelRef
	seen := map[string]bool{}
	for _, sel := range selection {
		sel = strings.TrimSpace(sel)
		if sel == "" || seen[sel] {
			continue
		}
		if sel == AutoModelID {
			seen[sel] = true
			refs = append(refs, ModelRef{
				LocalID:     AutoModelID,
				UpstreamID:  AutoModelID,
				DisplayName: "Auto (KeyRoute fallback)",
			})
			continue
		}
		var m store.Model
		var ok bool
		if id, err := parseInt64(sel); err == nil {
			m, ok = byID[id]
		}
		if !ok {
			continue
		}
		seen[sel] = true
		local := m.UpstreamModelID
		upstream := m.UpstreamModelID
		if len(byUpstream[m.UpstreamModelID]) > 1 {
			// Duplicate upstream id across providers: use provider-prefixed
			// local id so the router can target the right provider.
			local = m.ProviderName + "/" + m.UpstreamModelID
			upstream = local
		}
		name := m.DisplayName
		if name == "" {
			name = m.UpstreamModelID
		}
		refs = append(refs, ModelRef{
			LocalID:     local,
			UpstreamID:  upstream,
			DisplayName: name,
			Context:     m.ContextLimit,
			Output:      m.OutputLimit,
		})
	}
	return refs
}

// EffectiveDefault resolves the requested default against the available
// model refs, matching Build's fallback order: chosen model, first model, auto.
func EffectiveDefault(requested string, refs []ModelRef) string {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		for _, r := range refs {
			if r.LocalID == requested {
				return r.LocalID
			}
		}
	}
	if len(refs) > 0 {
		return refs[0].LocalID
	}
	return AutoModelID
}

// Build merges the KeyRoute provider into the OpenCode config map and returns
// the config plus the default model reference ("keyroute/<default>").
func Build(in ConfigInput) (map[string]any, string) {
	cfg := map[string]any{}
	if in.Existing != nil {
		for k, v := range in.Existing {
			cfg[k] = v
		}
	}
	if _, ok := cfg["$schema"]; !ok {
		cfg["$schema"] = SchemaURL
	}

	// Default model: chosen local id, fallback to first model, fallback to auto.
	if len(in.Models) == 0 {
		in.Models = append(in.Models, ModelRef{LocalID: AutoModelID, UpstreamID: AutoModelID, DisplayName: "Auto (KeyRoute fallback)"})
	}
	defaultLocal := EffectiveDefault(in.Default, in.Models)

	models := map[string]any{}
	for _, r := range in.Models {
		entry := map[string]any{
			"name":    r.DisplayName,
			"modelID": r.UpstreamID,
		}
		limit := map[string]any{}
		if r.Context > 0 {
			limit["context"] = r.Context
		}
		if r.Output > 0 {
			limit["output"] = r.Output
		}
		if len(limit) > 0 {
			entry["limit"] = limit
		}
		models[r.LocalID] = entry
	}

	providers, _ := cfg["providers"].(map[string]any)
	if providers == nil {
		providers = map[string]any{}
	}
	providers[ProviderKey] = map[string]any{
		"name":    ProviderName,
		"package": OpenAICompatiblePackage,
		"settings": map[string]any{
			"baseURL": strings.TrimRight(in.BaseURL, "/"),
			"apiKey":  in.APIKey,
		},
		"models": models,
	}
	cfg["providers"] = providers
	cfg["model"] = ProviderKey + "/" + defaultLocal

	return cfg, cfg["model"].(string)
}

// NormalizeFolder cleans a user-supplied project folder path. It trims
// surrounding whitespace/quotes, expands a leading ~, accepts file:// URIs and
// cleans separators so paths pasted by hand match paths from the picker.
func NormalizeFolder(folder string) string {
	folder = strings.TrimSpace(folder)
	if len(folder) >= 2 {
		if (folder[0] == '"' && folder[len(folder)-1] == '"') ||
			(folder[0] == '\'' && folder[len(folder)-1] == '\'') {
			folder = strings.TrimSpace(folder[1 : len(folder)-1])
		}
	}
	if strings.HasPrefix(folder, "file://") {
		if u, err := url.Parse(folder); err == nil && u.Path != "" {
			if u.Host != "" && u.Host != "localhost" {
				folder = "//" + u.Host + u.Path
			} else {
				folder = u.Path
			}
		}
	}
	if folder == "~" || strings.HasPrefix(folder, "~/") || strings.HasPrefix(folder, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if folder == "~" {
				folder = home
			} else {
				folder = filepath.Join(home, folder[2:])
			}
		}
	}
	if folder == "" {
		return ""
	}
	return filepath.Clean(folder)
}

// ValidateFolder normalizes folder and verifies that it exists and is a
// directory, returning a precise error message.
func ValidateFolder(folder string) (string, error) {
	folder = NormalizeFolder(folder)
	if folder == "" {
		return "", errors.New("project folder is required")
	}
	st, err := os.Stat(folder)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("project folder does not exist: %s", folder)
		}
		return "", fmt.Errorf("cannot access project folder %s: %w", folder, err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("project path is not a folder: %s", folder)
	}
	return folder, nil
}

// WriteFile writes the config to <folder>/opencode.json. If an existing file
// is not valid JSON it is backed up first. Returns the backup path (if any).
func WriteFile(folder string, cfg map[string]any) (string, error) {
	folder, err := ValidateFolder(folder)
	if err != nil {
		return "", err
	}
	path := filepath.Join(folder, ConfigFileName)
	if data, err := os.ReadFile(path); err == nil {
		var probe any
		if json.Unmarshal(data, &probe) != nil {
			backup := path + ".bak-" + time.Now().Format("20060102-150405")
			if err := os.WriteFile(backup, data, 0o644); err != nil {
				return "", err
			}
			out, mErr := json.MarshalIndent(cfg, "", "  ")
			if mErr != nil {
				return "", mErr
			}
			return backup, os.WriteFile(path, append(out, '\n'), 0o644)
		}
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return "", os.WriteFile(path, append(out, '\n'), 0o644)
}

// ReadExisting parses an existing opencode.json in folder if present and valid.
func ReadExisting(folder string) map[string]any {
	folder = NormalizeFolder(folder)
	if folder == "" {
		return nil
	}
	path := filepath.Join(folder, ConfigFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return nil
	}
	return m
}

// ExistingKeyRouteAPIKey extracts the apiKey of the keyroute provider from an
// existing config, if present. Used to reuse the same key when regenerating.
func ExistingKeyRouteAPIKey(existing map[string]any) string {
	if existing == nil {
		return ""
	}
	providers, _ := existing["providers"].(map[string]any)
	p, _ := providers[ProviderKey].(map[string]any)
	settings, _ := p["settings"].(map[string]any)
	key, _ := settings["apiKey"].(string)
	return key
}

func parseInt64(s string) (int64, error) {
	var n int64
	if s == "" {
		return 0, errors.New("empty")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int64(r-'0')
	}
	return n, nil
}
