package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"keyroute/internal/app"
	"keyroute/internal/providers"
	"keyroute/internal/store"
)

// AppService exposes KeyRoute's backend operations to the Wails frontend.
type AppService struct {
	runtime *app.Runtime
}

func NewAppService(rt *app.Runtime) *AppService {
	return &AppService{runtime: rt}
}

// Status is the dashboard payload.
type Status struct {
	AppName       string         `json:"appName"`
	Version       string         `json:"version"`
	BaseURL       string         `json:"baseUrl"`
	OpenAIBaseURL string         `json:"openaiBaseUrl"`
	Host          string         `json:"host"`
	Port          int            `json:"port"`
	DataDir       string         `json:"dataDir"`
	Database      string         `json:"database"`
	SchemaVersion int            `json:"schemaVersion"`
	UsingFallback bool           `json:"usingFallbackSecrets"`
	Settings      store.Settings `json:"settings"`
	Totals        store.Totals   `json:"totals"`
	AutoCandidates int           `json:"autoCandidates"`
}

func (s *AppService) GetStatus() (Status, error) {
	st := s.runtime
	schema, _ := st.Store.SchemaVersion()
	models, _ := st.Store.EnabledRoutingModels()
	return Status{
		AppName:       "KeyRoute",
		Version:       app.Version,
		BaseURL:       st.Server.BaseURL(),
		OpenAIBaseURL: st.Server.BaseURL() + "/v1",
		Host:          st.Server.Host(),
		Port:          st.Server.Port(),
		DataDir:       st.Paths.DataDir,
		Database:      st.Paths.Database,
		SchemaVersion: schema,
		UsingFallback: st.Secrets.UsingFallback(),
		Settings:      st.Store.Settings(),
		Totals:        mustTotals(st.Store),
		AutoCandidates: len(models),
	}, nil
}

func mustTotals(st *store.Store) store.Totals {
	t, err := st.Totals()
	if err != nil {
		return store.Totals{}
	}
	return t
}

// ---------------------------------------------------------------------------
// Providers
// ---------------------------------------------------------------------------

func (s *AppService) ListProviders() ([]store.Provider, error) {
	return s.runtime.Providers.List()
}

func (s *AppService) CreateProvider(input providers.ProviderInput) (store.Provider, error) {
	return s.runtime.Providers.Create(input)
}

func (s *AppService) UpdateProvider(input providers.ProviderInput) (store.Provider, error) {
	return s.runtime.Providers.Update(input)
}

func (s *AppService) DeleteProvider(id int64) error {
	return s.runtime.Providers.Delete(id)
}

func (s *AppService) TestProviderInput(input providers.ProviderInput) error {
	ctx, cancel := context.WithTimeout(context.Background(), 35_000_000_000)
	defer cancel()
	return s.runtime.Providers.TestInput(ctx, input)
}

func (s *AppService) TestProvider(id int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 35_000_000_000)
	defer cancel()
	return s.runtime.Providers.TestSaved(ctx, id)
}

// SyncResult describes a model discovery sync.
type SyncResult struct {
	Discovered int `json:"discovered"`
	Added      int `json:"added"`
}

func (s *AppService) SyncProviderModels(id int64) (SyncResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60_000_000_000)
	defer cancel()
	models, added, err := s.runtime.Providers.SyncModels(ctx, id)
	if err != nil {
		return SyncResult{}, err
	}
	return SyncResult{Discovered: len(models), Added: added}, nil
}

func (s *AppService) AddCredit(providerID int64, amount float64, currency, note string) (store.Credit, error) {
	c := store.Credit{ProviderID: providerID, Amount: amount, Currency: currency, Note: note}
	if amount <= 0 {
		return c, errors.New("credit amount must be positive")
	}
	err := s.runtime.Store.AddCredit(&c)
	return c, err
}

func (s *AppService) ListCredits(providerID int64) ([]store.Credit, error) {
	return s.runtime.Store.ListCredits(providerID)
}

func (s *AppService) DeleteCredit(id int64) error {
	return s.runtime.Store.DeleteCredit(id)
}

// ---------------------------------------------------------------------------
// Models
// ---------------------------------------------------------------------------

func (s *AppService) ListModels() ([]store.Model, error) {
	return s.runtime.Store.ListModels(0)
}

func (s *AppService) UpdateModel(m store.Model) (store.Model, error) {
	if m.ID <= 0 {
		return m, errors.New("model id required")
	}
	if m.DisplayName == "" {
		m.DisplayName = m.UpstreamModelID
	}
	if m.Currency == "" {
		m.Currency = "USD"
	}
	if err := s.runtime.Store.UpdateModel(&m); err != nil {
		return m, err
	}
	return s.runtime.Store.GetModel(m.ID)
}

func (s *AppService) DeleteModel(id int64) error {
	return s.runtime.Store.DeleteModel(id)
}

func (s *AppService) ReorderModels(ids []int64) error {
	return s.runtime.Store.ReorderModels(ids)
}

// ---------------------------------------------------------------------------
// Usage & analytics
// ---------------------------------------------------------------------------

// UsageSummary aggregates analytics for the Usage and Value screens.
type UsageSummary struct {
	Totals      store.Totals          `json:"totals"`
	ByProvider  []store.ProviderUsage `json:"byProvider"`
	ByModel     []store.ModelUsage    `json:"byModel"`
	ByDay       []store.DailyUsage    `json:"byDay"`
	Recent      []store.UsageEvent    `json:"recent"`
}

func (s *AppService) GetUsageSummary() (UsageSummary, error) {
	st := s.runtime.Store
	totals, err := st.Totals()
	if err != nil {
		return UsageSummary{}, err
	}
	byProv, err := st.UsageByProvider()
	if err != nil {
		return UsageSummary{}, err
	}
	byModel, err := st.UsageByModel()
	if err != nil {
		return UsageSummary{}, err
	}
	byDay, err := st.UsageByDay(30)
	if err != nil {
		return UsageSummary{}, err
	}
	recent, err := st.ListUsageEvents(100)
	if err != nil {
		return UsageSummary{}, err
	}
	return UsageSummary{Totals: totals, ByProvider: byProv, ByModel: byModel, ByDay: byDay, Recent: recent}, nil
}

func (s *AppService) ListUsageEvents(limit int) ([]store.UsageEvent, error) {
	return s.runtime.Store.ListUsageEvents(limit)
}

func (s *AppService) GetRoutingAttempts(requestID string) ([]store.RoutingAttempt, error) {
	return s.runtime.Store.ListRoutingAttempts(requestID)
}

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

func (s *AppService) SetSetting(key, value string) error {
	if key == "port" {
		p, err := strconv.Atoi(value)
		if err != nil || p < 1024 || p > 65535 {
			return errors.New("port must be a number between 1024 and 65535")
		}
	}
	if err := s.runtime.Store.SetSetting(key, value); err != nil {
		return err
	}
	return nil
}

func (s *AppService) GetSetting(key string) (string, error) {
	v, ok, err := s.runtime.Store.GetSetting(key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("setting %q not set", key)
	}
	return v, nil
}
