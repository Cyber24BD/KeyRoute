package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"keyroute/internal/opencode"
	"keyroute/internal/store"
)

// folderPicker is implemented in main() with the Wails dialog. It returns the
// chosen directory or "" when the user cancels.
var folderPicker func() (string, error)

// openFolder reveals a folder in the OS file manager (set by main()).
var openFolder = func(folder string) error {
	return errors.New("file manager is not available in headless mode")
}

// ---------------------------------------------------------------------------
// Local API keys
// ---------------------------------------------------------------------------

// CreateAPIKey creates a named local API key. The raw key is returned once;
// only a prefix is kept for display.
func (s *AppService) CreateAPIKey(name string) (store.APIKey, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "KeyRoute client"
	}
	raw := generateLocalKey()
	prefix := raw[:min(len(raw), 17)] + "…"
	ref := "apikey_" + randomHex(12)
	if err := s.runtime.Secrets.Set(ref, raw); err != nil {
		return store.APIKey{}, "", err
	}
	k := &store.APIKey{Name: name, Prefix: prefix, KeyRef: ref, Enabled: true}
	if err := s.runtime.Store.CreateAPIKey(k); err != nil {
		_ = s.runtime.Secrets.Delete(ref)
		return store.APIKey{}, "", err
	}
	return *k, raw, nil
}

func (s *AppService) ListAPIKeys() ([]store.APIKey, error) {
	list, err := s.runtime.Store.ListAPIKeys()
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []store.APIKey{}
	}
	return list, nil
}

// RevealAPIKey returns the raw value of a stored local API key.
func (s *AppService) RevealAPIKey(id int64) (string, error) {
	k, err := s.runtime.Store.GetAPIKey(id)
	if err != nil {
		return "", err
	}
	return s.runtime.Secrets.Get(k.KeyRef)
}

// DeleteAPIKey removes a key (and its secret). Usage history is preserved.
func (s *AppService) DeleteAPIKey(id int64) error {
	k, err := s.runtime.Store.GetAPIKey(id)
	if err != nil {
		return err
	}
	if err := s.runtime.Store.DeleteAPIKey(id); err != nil {
		return err
	}
	if k.KeyRef != "" {
		_ = s.runtime.Secrets.Delete(k.KeyRef)
	}
	return nil
}

// ---------------------------------------------------------------------------
// OpenCode project configs
// ---------------------------------------------------------------------------

// PickProjectFolder opens a native directory chooser and returns the selected
// path (empty when cancelled).
func (s *AppService) PickProjectFolder() (string, error) {
	if folderPicker == nil {
		return "", errors.New("folder picker is not available (headless mode)")
	}
	dir, err := folderPicker()
	if err != nil {
		return "", err
	}
	return dir, nil
}

// OpenCodePreview is the payload shown in the wizard before writing the file.
type OpenCodePreview struct {
	ConfigJSON string `json:"configJson"`
	DefaultRef string `json:"defaultRef"`
	FileExists bool   `json:"fileExists"`
	UsedKey    string `json:"usedKey"` // masked source info: "reused" | "selected" | "new"
}

// PreviewOpenCodeConfig builds the merged opencode.json preview for a folder.
func (s *AppService) PreviewOpenCodeConfig(folder string, apiKeyId int64, apiKeyOverride string, defaultModel string, modelIds []string) (OpenCodePreview, error) {
	folder, err := opencode.ValidateFolder(folder)
	if err != nil {
		return OpenCodePreview{}, err
	}
	existing := opencode.ReadExisting(folder)
	models := s.collectModelsForConfig(modelIds)
	refs := opencode.BuildRefs(modelIds, models)

	apiKey := strings.TrimSpace(apiKeyOverride)
	usedKey := "provided"
	if apiKey == "" {
		if apiKeyId > 0 {
			k, err := s.runtime.Store.GetAPIKey(apiKeyId)
			if err != nil {
				return OpenCodePreview{}, err
			}
			raw, err := s.runtime.Secrets.Get(k.KeyRef)
			if err != nil {
				return OpenCodePreview{}, err
			}
			apiKey = raw
			usedKey = "selected"
		} else if reused := opencode.ExistingKeyRouteAPIKey(existing); reused != "" {
			apiKey = reused
			usedKey = "reused"
		}
	}
	cfg, defaultRef := opencode.Build(opencode.ConfigInput{
		BaseURL:  s.runtime.Server.BaseURL() + "/v1",
		APIKey:   apiKey,
		Default:  defaultModel,
		Models:   refs,
		Existing: existing,
	})
	b, _ := json.MarshalIndent(maskPreview(cfg, apiKey), "", "  ")
	return OpenCodePreview{
		ConfigJSON: string(b),
		DefaultRef: defaultRef,
		FileExists: existing != nil || fileExists(filepath.Join(folder, opencode.ConfigFileName)),
		UsedKey:    usedKey,
	}, nil
}

func maskPreview(cfg map[string]any, apiKey string) map[string]any {
	out, _ := json.Marshal(cfg)
	var clone map[string]any
	_ = json.Unmarshal(out, &clone)
	if apiKey != "" {
		providers, _ := clone["providers"].(map[string]any)
		if kp, ok := providers[opencode.ProviderKey].(map[string]any); ok {
			if settings, ok := kp["settings"].(map[string]any); ok {
				settings["apiKey"] = maskKey(apiKey)
			}
		}
	}
	return clone
}

func maskKey(raw string) string {
	if len(raw) <= 12 {
		return "••••••••"
	}
	return raw[:10] + "…" + raw[len(raw)-4:]
}

// WriteOpenCodeProject writes/merges <folder>/opencode.json and stores the
// project record. If a new key was generated, it is returned via NewKey.
type OpenCodeWriteResult struct {
	Project   store.Project `json:"project"`
	FilePath  string        `json:"filePath"`
	Backup    string        `json:"backup"`
	NewAPIKey string        `json:"newApiKey"`
	ReusedKey bool          `json:"reusedKey"`
}

func (s *AppService) WriteOpenCodeProject(name, folder string, apiKeyId int64, createNewKey bool, newKeyName, apiKeyOverride, defaultModel string, modelIds []string) (OpenCodeWriteResult, error) {
	folder, err := opencode.ValidateFolder(folder)
	if err != nil {
		return OpenCodeWriteResult{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(folder)
	}
	existing := opencode.ReadExisting(folder)
	apiKey := strings.TrimSpace(apiKeyOverride)
	if apiKey == "" && apiKeyId > 0 {
		k, err := s.runtime.Store.GetAPIKey(apiKeyId)
		if err != nil {
			return OpenCodeWriteResult{}, err
		}
		apiKey, err = s.runtime.Secrets.Get(k.KeyRef)
		if err != nil {
			return OpenCodeWriteResult{}, err
		}
	}
	if apiKey == "" {
		if reused := opencode.ExistingKeyRouteAPIKey(existing); reused != "" {
			apiKey = reused
		}
	}

	result := OpenCodeWriteResult{}
	if apiKey == "" {
		// Create a project-specific key automatically.
		keyName := strings.TrimSpace(newKeyName)
		if keyName == "" {
			keyName = name
		}
		k, raw, err := s.CreateAPIKey(keyName)
		if err != nil {
			return OpenCodeWriteResult{}, err
		}
		apiKeyId = k.ID
		apiKey = raw
		result.NewAPIKey = raw
	}
	_ = createNewKey

	models := s.collectModelsForConfig(modelIds)
	refs := opencode.BuildRefs(modelIds, models)
	if len(refs) == 0 {
		return OpenCodeWriteResult{}, errors.New("select at least one model")
	}
	effectiveDefault := opencode.EffectiveDefault(defaultModel, refs)
	cfg, _ := opencode.Build(opencode.ConfigInput{
		BaseURL:  s.runtime.Server.BaseURL() + "/v1",
		APIKey:   apiKey,
		Default:  effectiveDefault,
		Models:   refs,
		Existing: existing,
	})
	backup, err := opencode.WriteFile(folder, cfg)
	if err != nil {
		return OpenCodeWriteResult{}, err
	}
	result.FilePath = filepath.Join(folder, opencode.ConfigFileName)
	result.Backup = backup

	project := store.Project{
		Name:         name,
		Folder:       folder,
		APIKeyID:     apiKeyId,
		DefaultModel: effectiveDefault,
		ModelIDs:     modelIds,
	}
	if err := s.runtime.Store.CreateProject(&project); err != nil {
		return OpenCodeWriteResult{}, err
	}
	result.Project = project
	return result, nil
}

// ListProjects returns all configured projects.
func (s *AppService) ListProjects() ([]store.Project, error) {
	list, err := s.runtime.Store.ListProjects()
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []store.Project{}
	}
	models, _ := s.runtime.Store.ListModels(0)
	for i := range list {
		refs := opencode.BuildRefs(list[i].ModelIDs, models)
		list[i].DefaultModel = opencode.EffectiveDefault(list[i].DefaultModel, refs)
	}
	return list, nil
}

// DeleteProject removes a project record (opencode.json stays in the folder).
func (s *AppService) DeleteProject(id int64) error {
	return s.runtime.Store.DeleteProject(id)
}

// RegenerateProject rewrites opencode.json from the stored project settings.
func (s *AppService) RegenerateProject(id int64) (OpenCodeWriteResult, error) {
	p, err := s.runtime.Store.GetProject(id)
	if err != nil {
		return OpenCodeWriteResult{}, err
	}
	folder, err := opencode.ValidateFolder(p.Folder)
	if err != nil {
		return OpenCodeWriteResult{}, err
	}
	existing := opencode.ReadExisting(folder)
	apiKey := opencode.ExistingKeyRouteAPIKey(existing)
	if apiKey == "" && p.APIKeyID > 0 {
		if k, kErr := s.runtime.Store.GetAPIKey(p.APIKeyID); kErr == nil {
			apiKey, _ = s.runtime.Secrets.Get(k.KeyRef)
		}
	}
	if apiKey == "" {
		return OpenCodeWriteResult{}, errors.New("project has no API key; edit the project to recreate it")
	}
	models := s.collectModelsForConfig(p.ModelIDs)
	refs := opencode.BuildRefs(p.ModelIDs, models)
	effectiveDefault := opencode.EffectiveDefault(p.DefaultModel, refs)
	cfg, _ := opencode.Build(opencode.ConfigInput{
		BaseURL:  s.runtime.Server.BaseURL() + "/v1",
		APIKey:   apiKey,
		Default:  effectiveDefault,
		Models:   refs,
		Existing: existing,
	})
	backup, err := opencode.WriteFile(folder, cfg)
	if err != nil {
		return OpenCodeWriteResult{}, err
	}
	if p.Folder != folder || p.DefaultModel != effectiveDefault {
		p.Folder = folder
		p.DefaultModel = effectiveDefault
		if err := s.runtime.Store.UpdateProject(&p); err != nil {
			return OpenCodeWriteResult{}, err
		}
	}
	return OpenCodeWriteResult{Project: p, FilePath: filepath.Join(folder, opencode.ConfigFileName), Backup: backup}, nil
}

// OpenProjectFolder reveals the project folder in the OS file manager.
func (s *AppService) OpenProjectFolder(folder string) error {
	folder, err := opencode.ValidateFolder(folder)
	if err != nil {
		return err
	}
	return openFolder(folder)
}

func (s *AppService) collectModelsForConfig(modelIds []string) []store.Model {
	all, err := s.runtime.Store.ListModels(0)
	if err != nil {
		return nil
	}
	_ = modelIds
	return all
}

// canonical selection helpers -------------------------------------------------

func generateLocalKey() string {
	return "kr_local_" + randomHex(20)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "000000000000000000000000"
	}
	return hex.EncodeToString(b)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

var _ = application.Get
