// Package providers implements provider CRUD plus discovery calls against
// OpenAI-compatible and Anthropic-compatible upstream APIs.
package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"keyroute/internal/discovery"
	"keyroute/internal/secrets"
	"keyroute/internal/store"
)

const (
	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"
)

// ProviderInput is the editable payload sent from the UI.
type ProviderInput struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	BaseURL  string `json:"baseUrl"`
	APIKey   string `json:"apiKey"`
	ClearKey bool   `json:"clearKey"`
	Account  string `json:"account"`
	Tag      string `json:"tag"`
	ManualRetry bool `json:"manualRetry"`
	Enabled  bool   `json:"enabled"`
	Notes    string `json:"notes"`
}

// ModelOption is a discovered model with detected defaults, shown in the
// model picker before the user chooses which ones to import.
type ModelOption struct {
	ID           string  `json:"id"`
	DisplayName  string  `json:"displayName"`
	Context      int     `json:"context"`
	Output       int     `json:"output"`
	Vision       bool    `json:"vision"`
	Thinking     bool    `json:"thinking"`
	Tools        bool    `json:"tools"`
	InputPrice   float64 `json:"inputPrice"`
	OutputPrice  float64 `json:"outputPrice"`
	Source       string  `json:"source"`
	AlreadyAdded bool    `json:"alreadyAdded"`
}

// Manager coordinates provider storage and secret handling.
type Manager struct {
	store   *store.Store
	secrets *secrets.Manager
}

// NewManager creates a provider manager.
func NewManager(st *store.Store, secretMgr *secrets.Manager) *Manager {
	return &Manager{store: st, secrets: secretMgr}
}

// List returns all providers enriched with counts and spend estimates.
func (m *Manager) List() ([]store.Provider, error) {
	list, err := m.store.ListProviders()
	if err != nil {
		return nil, err
	}
	counts, _ := m.store.ModelCounts()
	credits, _ := m.store.CreditTotals()
	spend, _ := m.store.SpendByProvider()
	for i := range list {
		if list[i].KeyRef != "" {
			list[i].HasKey = true
		}
		list[i].ModelCount = counts[list[i].ID]
		list[i].CreditTotal = credits[list[i].ID]
		list[i].SpentEstimate = spend[list[i].ID]
	}
	return list, nil
}

// Get returns a single provider.
func (m *Manager) Get(id int64) (store.Provider, error) {
	p, err := m.store.GetProvider(id)
	if err != nil {
		return p, err
	}
	p.HasKey = p.KeyRef != ""
	return p, nil
}

// APIKey resolves the stored API key for a provider.
func (m *Manager) APIKey(p store.Provider) (string, error) {
	if p.KeyRef == "" {
		return "", errors.New("provider has no API key")
	}
	return m.secrets.Get(p.KeyRef)
}

// Create validates and stores a new provider, saving its API key securely.
func (m *Manager) Create(in ProviderInput) (store.Provider, error) {
	name := strings.TrimSpace(in.Name)
	baseURL := strings.TrimSpace(in.BaseURL)
	if name == "" {
		return store.Provider{}, errors.New("provider name is required")
	}
	if baseURL == "" {
		return store.Provider{}, errors.New("base URL is required")
	}
	protocol := normalizeProtocol(in.Protocol)
	if protocol == "" {
		return store.Provider{}, fmt.Errorf("unsupported protocol %q", in.Protocol)
	}

	var keyRef string
	if strings.TrimSpace(in.APIKey) != "" {
		keyRef = secrets.NewRef()
		if err := m.secrets.Set(keyRef, strings.TrimSpace(in.APIKey)); err != nil {
			return store.Provider{}, fmt.Errorf("store API key: %w", err)
		}
	}

	p := store.Provider{
		Name:     name,
		Protocol: protocol,
		BaseURL:  baseURL,
		KeyRef:   keyRef,
		Account:  strings.TrimSpace(in.Account),
		Tag:      strings.TrimSpace(in.Tag),
		ManualRetry: in.ManualRetry,
		Enabled:  in.Enabled,
		Notes:    strings.TrimSpace(in.Notes),
	}
	if err := m.store.CreateProvider(&p); err != nil {
		if keyRef != "" {
			_ = m.secrets.Delete(keyRef)
		}
		return store.Provider{}, err
	}
	p.HasKey = keyRef != ""
	return p, nil
}

// Update edits an existing provider. An empty APIKey preserves the current key.
func (m *Manager) Update(in ProviderInput) (store.Provider, error) {
	existing, err := m.store.GetProvider(in.ID)
	if err != nil {
		return store.Provider{}, err
	}
	name := strings.TrimSpace(in.Name)
	baseURL := strings.TrimSpace(in.BaseURL)
	if name == "" {
		return store.Provider{}, errors.New("provider name is required")
	}
	if baseURL == "" {
		return store.Provider{}, errors.New("base URL is required")
	}
	protocol := normalizeProtocol(in.Protocol)
	if protocol == "" {
		return store.Provider{}, fmt.Errorf("unsupported protocol %q", in.Protocol)
	}

	keyRef := existing.KeyRef
	newKey := strings.TrimSpace(in.APIKey)
	if in.ClearKey {
		if keyRef != "" {
			_ = m.secrets.Delete(keyRef)
		}
		keyRef = ""
	} else if newKey != "" {
		if keyRef == "" {
			keyRef = secrets.NewRef()
		}
		if err := m.secrets.Set(keyRef, newKey); err != nil {
			return store.Provider{}, fmt.Errorf("store API key: %w", err)
		}
	}

	existing.Name = name
	existing.Protocol = protocol
	existing.BaseURL = baseURL
	existing.KeyRef = keyRef
	existing.Account = strings.TrimSpace(in.Account)
	existing.Tag = strings.TrimSpace(in.Tag)
	existing.ManualRetry = in.ManualRetry
	existing.Enabled = in.Enabled
	existing.Notes = strings.TrimSpace(in.Notes)
	if err := m.store.UpdateProvider(&existing); err != nil {
		return store.Provider{}, err
	}
	existing.HasKey = keyRef != ""
	return existing, nil
}

// Delete removes a provider and its stored API key.
func (m *Manager) Delete(id int64) error {
	p, err := m.store.GetProvider(id)
	if err != nil {
		return err
	}
	if p.KeyRef != "" {
		_ = m.secrets.Delete(p.KeyRef)
	}
	return m.store.DeleteProvider(id)
}

// DiscoveredModel describes a model returned by a provider's model listing.
type DiscoveredModel struct {
	ID          string           `json:"id"`
	DisplayName string           `json:"displayName,omitempty"`
	Metadata    discovery.Metadata `json:"-"`
}

// FetchModels calls the provider's model listing endpoint.
func FetchModels(ctx context.Context, protocol, baseURL, apiKey string) ([]DiscoveredModel, error) {
	protocol = normalizeProtocol(protocol)
	if protocol == "" {
		return nil, errors.New("unsupported protocol")
	}
	if strings.TrimSpace(baseURL) == "" {
		return nil, errors.New("base URL is required")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	url := EndpointURL(baseURL, "models")
	switch protocol {
	case ProtocolAnthropic:
		return fetchAnthropicModels(ctx, url, apiKey)
	default:
		return fetchOpenAIModels(ctx, url, apiKey)
	}
}

// TestConnection checks whether the provider answers a model listing call.
func TestConnection(ctx context.Context, protocol, baseURL, apiKey string) error {
	models, err := FetchModels(ctx, protocol, baseURL, apiKey)
	if err != nil {
		return err
	}
	if len(models) == 0 {
		return errors.New("provider returned no models")
	}
	return nil
}

// TestInput tests a provider configuration from the UI before saving.
func (m *Manager) TestInput(ctx context.Context, in ProviderInput) error {
	apiKey := strings.TrimSpace(in.APIKey)
	if apiKey == "" && in.ID > 0 {
		p, err := m.store.GetProvider(in.ID)
		if err == nil {
			apiKey, _ = m.APIKey(p)
		}
	}
	return TestConnection(ctx, in.Protocol, in.BaseURL, apiKey)
}

// TestSaved tests a saved provider by ID.
func (m *Manager) TestSaved(ctx context.Context, id int64) error {
	p, err := m.store.GetProvider(id)
	if err != nil {
		return err
	}
	apiKey, _ := m.APIKey(p)
	return TestConnection(ctx, p.Protocol, p.BaseURL, apiKey)
}

// SyncModels discovers remote models and inserts any new ones into the store.
// It returns the discovered list and how many new models were added.
func (m *Manager) SyncModels(ctx context.Context, id int64) ([]DiscoveredModel, int, error) {
	p, err := m.store.GetProvider(id)
	if err != nil {
		return nil, 0, err
	}
	apiKey, _ := m.APIKey(p)
	models, err := FetchModels(ctx, p.Protocol, p.BaseURL, apiKey)
	if err != nil {
		return nil, 0, err
	}
	added := 0
	for _, dm := range models {
		_, created, err := m.insertDetectedModel(p.ID, dm, false)
		if err != nil {
			return models, added, err
		}
		if created {
			added++
		}
	}
	return models, added, nil
}

func (m *Manager) insertDetectedModel(providerID int64, dm DiscoveredModel, enabled bool) (store.Model, bool, error) {
	name := dm.DisplayName
	if name == "" {
		name = dm.ID
	}
	det := discovery.Detect(dm.ID, dm.Metadata)
	return m.store.UpsertModel(&store.Model{
		ProviderID:       providerID,
		UpstreamModelID:  dm.ID,
		DisplayName:      name,
		Enabled:          enabled,
		SupportsVision:   det.Vision,
		SupportsThinking: det.Thinking,
		SupportsTools:    det.Tools,
		ContextLimit:     det.Context,
		OutputLimit:      det.Output,
		InputPrice:       det.InputPrice,
		OutputPrice:      det.OutputPrice,
		CacheReadPrice:   det.CacheRead,
		CacheWritePrice:  det.CacheWrite,
		Currency:         "USD",
		MetadataSource:   det.Source,
	})
}

// existingUpstreamIDs returns the upstream model IDs already stored for a provider.
func (m *Manager) existingUpstreamIDs(providerID int64) map[string]bool {
	out := map[string]bool{}
	rows, err := m.store.ListModels(providerID)
	if err != nil {
		return out
	}
	for _, row := range rows {
		out[row.UpstreamModelID] = true
	}
	return out
}

func toOptions(models []DiscoveredModel, existing map[string]bool) []ModelOption {
	out := make([]ModelOption, 0, len(models))
	for _, dm := range models {
		det := discovery.Detect(dm.ID, dm.Metadata)
		name := dm.DisplayName
		if name == "" {
			name = dm.ID
		}
		out = append(out, ModelOption{
			ID:           dm.ID,
			DisplayName:  name,
			Context:      det.Context,
			Output:       det.Output,
			Vision:       det.Vision,
			Thinking:     det.Thinking,
			Tools:        det.Tools,
			InputPrice:   det.InputPrice,
			OutputPrice:  det.OutputPrice,
			Source:       det.Source,
			AlreadyAdded: existing[dm.ID],
		})
	}
	return out
}

// PreviewModels fetches discoverable models for an unsaved provider form
// without storing anything. Used by the setup wizard's model picker step.
func (m *Manager) PreviewModels(ctx context.Context, in ProviderInput) ([]ModelOption, error) {
	apiKey := strings.TrimSpace(in.APIKey)
	if apiKey == "" && in.ID > 0 {
		if p, err := m.store.GetProvider(in.ID); err == nil {
			apiKey, _ = m.APIKey(p)
		}
	}
	models, err := FetchModels(ctx, in.Protocol, in.BaseURL, apiKey)
	if err != nil {
		return nil, err
	}
	var existing map[string]bool
	if in.ID > 0 {
		existing = m.existingUpstreamIDs(in.ID)
	}
	return toOptions(models, existing), nil
}

// PreviewSavedModels lists discovered options for an existing provider.
func (m *Manager) PreviewSavedModels(ctx context.Context, id int64) ([]ModelOption, error) {
	p, err := m.store.GetProvider(id)
	if err != nil {
		return nil, err
	}
	apiKey, _ := m.APIKey(p)
	models, err := FetchModels(ctx, p.Protocol, p.BaseURL, apiKey)
	if err != nil {
		return nil, err
	}
	return toOptions(models, m.existingUpstreamIDs(id)), nil
}

// ImportModels adds only the chosen discovered models to a provider. Models
// are imported enabled=false unless explicitly requested; capability defaults
// come from detection and remain editable on the Models screen.
func (m *Manager) ImportModels(ctx context.Context, providerID int64, ids []string, autoEnable bool) (int, error) {
	p, err := m.store.GetProvider(providerID)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	apiKey, _ := m.APIKey(p)
	models, fetchErr := FetchModels(ctx, p.Protocol, p.BaseURL, apiKey)
	byID := map[string]DiscoveredModel{}
	for _, dm := range models {
		byID[dm.ID] = dm
	}
	added := 0
	for _, id := range ids {
		dm, ok := byID[id]
		if !ok {
			// Provider listing unavailable or model no longer listed: still
			// allow importing by ID using heuristic/catalog detection.
			dm = DiscoveredModel{ID: id}
		}
		if _, created, err := m.insertDetectedModel(p.ID, dm, autoEnable); err != nil {
			return added, err
		} else if created {
			added++
		}
	}
	if fetchErr != nil && added == 0 {
		return 0, fetchErr
	}
	return added, nil
}

// ValidateResult reports the outcome of a lightweight model validation call.
type ValidateResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	LatencyMS int64 `json:"latencyMs"`
}

// ValidateModel sends a tiny chat completion to a saved provider/model to check
// that the model ID is accepted by the upstream endpoint.
func (m *Manager) ValidateModel(ctx context.Context, providerID int64, modelID string) ValidateResult {
	start := time.Now()
	p, err := m.store.GetProvider(providerID)
	if err != nil {
		return ValidateResult{Message: err.Error()}
	}
	apiKey, _ := m.APIKey(p)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	target := ChatTarget{
		Protocol:   p.Protocol,
		BaseURL:    p.BaseURL,
		APIKey:     apiKey,
		UpstreamID: modelID,
	}
	body := map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "Reply with the single word: ok"}},
		"max_tokens": 16,
	}
	result, err := DoChatNonStream(ctx, target, body)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return ValidateResult{Message: err.Error(), LatencyMS: latency}
	}
	text := ExtractResponseText(result.Body)
	msg := "model replied"
	if text != "" {
		msg = "replied: " + truncate(text, 80)
	}
	return ValidateResult{OK: true, Message: msg, LatencyMS: latency}
}

// EndpointURL joins a provider base URL with an API path segment such as
// "models" or "chat/completions". It tolerates base URLs with or without a
// trailing /v1.
func EndpointURL(baseURL, suffix string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	suffix = strings.TrimLeft(suffix, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/" + suffix
	}
	if strings.Contains(base, "/v1/") {
		return base + "/" + suffix
	}
	return base + "/v1/" + suffix
}

func normalizeProtocol(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "", "openai", "openai-compatible", "openai_compatible":
		return ProtocolOpenAI
	case "anthropic", "anthropic-compatible", "anthropic_compatible", "claude":
		return ProtocolAnthropic
	default:
		return ""
	}
}
