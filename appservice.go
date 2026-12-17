package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"keyroute/internal/app"
	"keyroute/internal/providers"
	"keyroute/internal/store"
	syncpkg "keyroute/internal/sync"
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
	AppName        string         `json:"appName"`
	Version        string         `json:"version"`
	BaseURL        string         `json:"baseUrl"`
	OpenAIBaseURL  string         `json:"openaiBaseUrl"`
	Host           string         `json:"host"`
	Port           int            `json:"port"`
	DataDir        string         `json:"dataDir"`
	Database       string         `json:"database"`
	SchemaVersion  int            `json:"schemaVersion"`
	UsingFallback  bool           `json:"usingFallbackSecrets"`
	Settings       store.Settings `json:"settings"`
	Totals         store.Totals   `json:"totals"`
	AutoCandidates int            `json:"autoCandidates"`
}

func (s *AppService) GetStatus() (Status, error) {
	st := s.runtime
	schema, _ := st.Store.SchemaVersion()
	models, _ := st.Store.EnabledRoutingModels()
	return Status{
		AppName:        "KeyRoute",
		Version:        app.Version,
		BaseURL:        st.Server.BaseURL(),
		OpenAIBaseURL:  st.Server.BaseURL() + "/v1",
		Host:           st.Server.Host(),
		Port:           st.Server.Port(),
		DataDir:        st.Paths.DataDir,
		Database:       st.Paths.Database,
		SchemaVersion:  schema,
		UsingFallback:  st.Secrets.UsingFallback(),
		Settings:       st.Store.Settings(),
		Totals:         mustTotals(st.Store),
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

// PreviewModels fetches the discoverable model catalog for an unsaved provider
// form without saving anything. Used by the setup wizard's pick step.
func (s *AppService) PreviewModels(input providers.ProviderInput) ([]providers.ModelOption, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45_000_000_000)
	defer cancel()
	options, err := s.runtime.Providers.PreviewModels(ctx, input)
	if err != nil {
		return nil, err
	}
	if options == nil {
		options = []providers.ModelOption{}
	}
	return options, nil
}

// PreviewProviderModels lists discoverable models for an already saved provider.
func (s *AppService) PreviewProviderModels(id int64) ([]providers.ModelOption, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45_000_000_000)
	defer cancel()
	options, err := s.runtime.Providers.PreviewSavedModels(ctx, id)
	if err != nil {
		return nil, err
	}
	if options == nil {
		options = []providers.ModelOption{}
	}
	return options, nil
}

// ImportModels adds only the selected discovered models to a provider.
func (s *AppService) ImportModels(providerId int64, ids []string, autoEnable bool) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60_000_000_000)
	defer cancel()
	return s.runtime.Providers.ImportModels(ctx, providerId, ids, autoEnable)
}

// ValidateModel sends a tiny completion request to a saved model.
func (s *AppService) ValidateModel(providerId int64, modelId string) providers.ValidateResult {
	ctx, cancel := context.WithTimeout(context.Background(), 50_000_000_000)
	defer cancel()
	return s.runtime.Providers.ValidateModel(ctx, providerId, modelId)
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

// MoveModel moves a model to a 1-based global position, shifting others.
func (s *AppService) MoveModel(id int64, position int) error {
	return s.runtime.Store.MoveModel(id, position)
}

// AutoDisabledModels lists models automatically disabled due to quota
// exhaustion, including when they were disabled.
func (s *AppService) AutoDisabledModels() ([]store.Model, error) {
	list, err := s.runtime.Store.AutoDisabledModels()
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []store.Model{}
	}
	return list, nil
}

// ModelHealthResult is the outcome of checking one model with a tiny request.
type ModelHealthResult struct {
	ModelID         int64  `json:"modelId"`
	UpstreamModelID string `json:"upstreamModelId"`
	ProviderName    string `json:"providerName"`
	OK              bool   `json:"ok"`
	Message         string `json:"message"`
	LatencyMS       int64  `json:"latencyMs"`
	ReEnabled       bool   `json:"reEnabled"`
}

// CheckAutoDisabledModels sends a tiny request to each auto-disabled model to
// see whether it is working again. When reEnableWorking is true, every working
// model is re-enabled in the same call (keeping its position).
func (s *AppService) CheckAutoDisabledModels(reEnableWorking bool) ([]ModelHealthResult, error) {
	list, err := s.runtime.Store.AutoDisabledModels()
	if err != nil {
		return nil, err
	}
	out := make([]ModelHealthResult, 0, len(list))
	for _, m := range list {
		ctx, cancel := context.WithTimeout(context.Background(), 50_000_000_000)
		res := s.runtime.Providers.ValidateModel(ctx, m.ProviderID, m.UpstreamModelID)
		cancel()
		item := ModelHealthResult{
			ModelID:         m.ID,
			UpstreamModelID: m.UpstreamModelID,
			ProviderName:    m.ProviderName,
			OK:              res.OK,
			Message:         res.Message,
			LatencyMS:       res.LatencyMS,
		}
		if res.OK && reEnableWorking {
			if err := s.runtime.Store.ReEnableModel(m.ID); err == nil {
				item.ReEnabled = true
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// ReEnableModel re-enables a single auto-disabled model, keeping its position.
func (s *AppService) ReEnableModel(id int64) error {
	return s.runtime.Store.ReEnableModel(id)
}

// ---------------------------------------------------------------------------
// Usage & analytics
// ---------------------------------------------------------------------------

// UsageSummary aggregates analytics for the Usage and Value screens.
type UsageSummary struct {
	Totals     store.Totals          `json:"totals"`
	ByProvider []store.ProviderUsage `json:"byProvider"`
	ByModel    []store.ModelUsage    `json:"byModel"`
	ByDay      []store.DailyUsage    `json:"byDay"`
	Recent     []store.UsageEvent    `json:"recent"`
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

// RequestLogCap returns the rolling maximum number of request logs retained.
func (s *AppService) RequestLogCap() int {
	return store.MaxRequestLogs
}

// APIKeyUsageRow is a per-local-API-key analytics row for the Usage screen.
type APIKeyUsageRow struct {
	APIKeyID         int64   `json:"apiKeyId"`
	APIKeyName       string  `json:"apiKeyName"`
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CacheReadTokens  int64   `json:"cacheReadTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	CostEstimate     float64 `json:"costEstimate"`
}

// GetAPIKeyUsage returns lifetime usage grouped by local API key (name is a
// snapshot, so deleted keys keep their history).
func (s *AppService) GetAPIKeyUsage() ([]APIKeyUsageRow, error) {
	rows, err := s.runtime.Store.UsageByAPIKey()
	if err != nil {
		return nil, err
	}
	out := make([]APIKeyUsageRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, APIKeyUsageRow{
			APIKeyID: r.APIKeyID, APIKeyName: r.APIKeyName, Requests: r.Requests,
			PromptTokens: r.PromptTokens, CompletionTokens: r.CompletionTokens,
			CacheReadTokens: r.CacheReadTokens, TotalTokens: r.TotalTokens, CostEstimate: r.CostEstimate,
		})
	}
	return out, nil
}

// ListRequestLogs returns a newest-first page of the rolling request logs.
// Pass cursor 0 for the first page, then the previous page's nextCursor.
func (s *AppService) ListRequestLogs(cursor int64, limit int) (store.RequestLogPage, error) {
	return s.runtime.Store.ListRequestLogs(cursor, limit)
}

func (s *AppService) GetRoutingAttempts(requestID string) ([]store.RoutingAttempt, error) {
	return s.runtime.Store.ListRoutingAttempts(requestID)
}

// ---------------------------------------------------------------------------
// Notifications
// ---------------------------------------------------------------------------

func (s *AppService) ListNotifications(limit int) ([]store.Notification, error) {
	list, err := s.runtime.Store.ListNotifications(limit)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []store.Notification{}
	}
	return list, nil
}

func (s *AppService) UnreadNotificationCount() (int, error) {
	return s.runtime.Store.UnreadNotificationCount()
}

func (s *AppService) MarkNotificationRead(id int64) error {
	return s.runtime.Store.MarkNotificationRead(id)
}

func (s *AppService) MarkAllNotificationsRead() error {
	return s.runtime.Store.MarkAllNotificationsRead()
}

func (s *AppService) DeleteNotification(id int64) error {
	return s.runtime.Store.DeleteNotification(id)
}

func (s *AppService) ClearNotifications() error {
	return s.runtime.Store.ClearNotifications()
}

// NetworkOnline reports the last known internet connectivity state.
func (s *AppService) NetworkOnline() bool {
	if s.runtime.Network == nil {
		return true
	}
	return s.runtime.Network.Online()
}

// ---------------------------------------------------------------------------
// Retry mode (manual retry / pin)
// ---------------------------------------------------------------------------

func (s *AppService) SetProviderManualRetry(id int64, enabled bool) error {
	p, err := s.runtime.Store.GetProvider(id)
	if err != nil {
		return err
	}
	p.ManualRetry = enabled
	return s.runtime.Store.UpdateProvider(&p)
}

func (s *AppService) SetModelManualRetry(id int64, enabled bool) error {
	m, err := s.runtime.Store.GetModel(id)
	if err != nil {
		return err
	}
	m.ManualRetry = enabled
	return s.runtime.Store.UpdateModel(&m)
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

// ---------------------------------------------------------------------------
// Supabase cloud sync
// ---------------------------------------------------------------------------

// GetSyncStatus returns connection, session and per-PC usage state.
func (s *AppService) GetSyncStatus() syncpkg.SyncStatus {
	return s.runtime.Sync.Status()
}

// ConnectSync signs in to Supabase and enables encrypted auto-sync.
func (s *AppService) ConnectSync(input syncpkg.ConnectInput) (syncpkg.SyncStatus, error) {
	return s.runtime.Sync.Connect(input)
}

// DisconnectSync stops sync and removes saved cloud credentials from this PC.
func (s *AppService) DisconnectSync() error {
	return s.runtime.Sync.Disconnect()
}

// SyncNow runs a manual pull-merge-push cycle.
func (s *AppService) SyncNow() (syncpkg.SyncResult, error) {
	return s.runtime.Sync.SyncNow()
}

// CreateSyncSession creates a named session room with a PC capacity limit.
func (s *AppService) CreateSyncSession(name string, maxDevices int) (syncpkg.SessionInfo, error) {
	return s.runtime.Sync.CreateSession(name, maxDevices)
}

// JoinSyncSession joins an existing session room by code.
func (s *AppService) JoinSyncSession(code string) (syncpkg.SessionInfo, error) {
	return s.runtime.Sync.JoinSession(code)
}

// LeaveSyncSession releases this PC's slot in the active session.
func (s *AppService) LeaveSyncSession() error {
	return s.runtime.Sync.LeaveSession()
}

// CloseSyncSession closes the active session for all member PCs.
func (s *AppService) CloseSyncSession() error {
	return s.runtime.Sync.CloseSession()
}

// GetSyncSessionMembers lists PCs that joined the active session.
func (s *AppService) GetSyncSessionMembers() ([]syncpkg.SessionMember, error) {
	return s.runtime.Sync.SessionMembers()
}

// SetSyncDeviceName renames this PC in sync attribution and session lists.
func (s *AppService) SetSyncDeviceName(name string) (syncpkg.SyncStatus, error) {
	if err := s.runtime.Sync.SetDeviceName(name); err != nil {
		return syncpkg.SyncStatus{}, err
	}
	return s.runtime.Sync.Status(), nil
}

// GetSyncSetupSQL returns the Supabase schema/policies SQL to paste into the
// Supabase SQL editor during one-time setup.
func (s *AppService) GetSyncSetupSQL() string {
	return syncpkg.SetupSQL
}

// ---------------------------------------------------------------------------
// Cleaning & reset
// ---------------------------------------------------------------------------

// CleanupPreview describes how much local data exists in each section.
type CleanupPreview struct {
	Counts         store.CleanupCounts `json:"counts"`
	DatabaseBytes  int64               `json:"databaseBytes"`
	SyncConfigured bool                `json:"syncConfigured"`
}

// GetCleanupPreview returns section counts and database size for the Cleaning
// panel.
func (s *AppService) GetCleanupPreview() (CleanupPreview, error) {
	counts, err := s.runtime.Store.CleanupCounts()
	if err != nil {
		return CleanupPreview{}, err
	}
	var size int64
	if fi, statErr := os.Stat(s.runtime.Paths.Database); statErr == nil {
		size = fi.Size()
	}
	return CleanupPreview{
		Counts:         counts,
		DatabaseBytes:  size,
		SyncConfigured: s.runtime.Sync != nil && s.runtime.Sync.Configured(),
	}, nil
}

func (s *AppService) removeSecretRefs(refs []string) {
	for _, ref := range refs {
		_ = s.runtime.Secrets.Delete(ref)
	}
}

// CleanupData deletes the selected sections. API keys stored in the OS keychain
// are removed too, and connected sync accounts queue the deletions for other
// PCs.
func (s *AppService) CleanupData(selection store.CleanupSelection) (store.CleanupResult, error) {
	res, err := s.runtime.Store.Cleanup(selection)
	if err != nil {
		return res, err
	}
	s.removeSecretRefs(res.SecretRefs)
	_ = s.runtime.Store.Compact()
	if s.runtime.Sync != nil {
		s.runtime.Sync.TriggerSync()
	}
	return res, nil
}

// DeleteAllData removes every cleanable section and resets non-sync settings.
// When cloud sync is connected, remote records are tombstoned so other PCs
// clear them on their next sync.
func (s *AppService) DeleteAllData() (store.CleanupResult, error) {
	res, err := s.runtime.Store.Cleanup(store.AllCleanupSections())
	if err != nil {
		return res, err
	}
	s.removeSecretRefs(res.SecretRefs)
	if s.runtime.Sync != nil && s.runtime.Sync.Configured() {
		// Wipe the cloud copy after the local transaction commits. If this
		// fails, local tombstones still propagate on the next sync and the
		// returned warning tells the user to retry.
		if err := s.runtime.Sync.WipeCloudRecords(); err != nil {
			res.Warnings = append(res.Warnings, "Cloud sync records could not be wiped immediately ("+err.Error()+"). Local deletions were still recorded and will be pushed on the next sync.")
		}
	}
	_ = s.runtime.Store.Compact()
	if s.runtime.Sync != nil {
		s.runtime.Sync.TriggerSync()
	}
	return res, nil
}

// ResetSettings deletes synced preference settings (theme, auto mode, etc.) so
// KeyRoute returns to its defaults. Sync credentials, the local port and app
// data stay intact.
func (s *AppService) ResetSettings() (store.CleanupResult, error) {
	return s.CleanupData(store.CleanupSelection{Settings: true})
}

// FactoryReset disconnects cloud sync and wipes all local data, secrets and
// sync state, leaving this PC like a fresh install. Cloud records are not
// deleted by a factory reset; use DeleteAllData for that.
func (s *AppService) FactoryReset() (store.CleanupResult, error) {
	if s.runtime.Sync != nil {
		_ = s.runtime.Sync.Disconnect()
	}
	res, err := s.runtime.Store.FactoryReset()
	if err != nil {
		return res, err
	}
	s.removeSecretRefs(res.SecretRefs)
	_ = s.runtime.Store.Compact()
	if s.runtime.Sync != nil {
		s.runtime.Sync.Reload()
	}
	return res, nil
}
