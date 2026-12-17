// Package backup implements KeyRoute's encrypted export/import format.
//
// A backup file is a small binary container:
//
//	"KRBK1" | 4-byte big-endian header length | JSON header | AES-256-GCM ciphertext
//
// The header only contains the Argon2id parameters, a random salt and the GCM
// nonce. Everything else (providers, keys, models, history) lives inside the
// encrypted payload. The header is authenticated as GCM additional data, so
// tampering with the KDF parameters or nonce makes decryption fail.
package backup

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// FormatName is the logical format identifier stored in the payload.
	FormatName = "keyroute-backup"
	// FormatVersion is the current payload/container version.
	FormatVersion = 1
	// FileExtension is the recommended file extension.
	FileExtension = ".krbak"
)

// SectionSelection controls which data an export contains and which parts of a
// backup are applied on import.
type SectionSelection struct {
	Providers     bool `json:"providers"`
	Models        bool `json:"models"`
	Credits       bool `json:"credits"`
	APIKeys       bool `json:"apiKeys"`
	Projects      bool `json:"projects"`
	Settings      bool `json:"settings"`
	Usage         bool `json:"usage"`
	Logs          bool `json:"logs"`
	Attempts      bool `json:"attempts"`
	Notifications bool `json:"notifications"`
}

// AllSections returns a selection with every section enabled.
func AllSections() SectionSelection {
	return SectionSelection{
		Providers:     true,
		Models:        true,
		Credits:       true,
		APIKeys:       true,
		Projects:      true,
		Settings:      true,
		Usage:         true,
		Logs:          true,
		Attempts:      true,
		Notifications: true,
	}
}

// Any reports whether at least one section is selected.
func (s SectionSelection) Any() bool {
	return s.Providers || s.Models || s.Credits || s.APIKeys || s.Projects ||
		s.Settings || s.Usage || s.Logs || s.Attempts || s.Notifications
}

// Keys returns the selected section keys in a stable order.
func (s SectionSelection) Keys() []string {
	out := make([]string, 0, 10)
	if s.Providers {
		out = append(out, "providers")
	}
	if s.Models {
		out = append(out, "models")
	}
	if s.Credits {
		out = append(out, "credits")
	}
	if s.APIKeys {
		out = append(out, "apiKeys")
	}
	if s.Projects {
		out = append(out, "projects")
	}
	if s.Settings {
		out = append(out, "settings")
	}
	if s.Usage {
		out = append(out, "usage")
	}
	if s.Logs {
		out = append(out, "logs")
	}
	if s.Attempts {
		out = append(out, "attempts")
	}
	if s.Notifications {
		out = append(out, "notifications")
	}
	return out
}

// ValidateDependencies rejects selections that would produce a backup whose
// child records cannot be attached to their parents on import.
func (s SectionSelection) ValidateDependencies() error {
	if s.Models && !s.Providers {
		return errors.New("models require providers to be exported")
	}
	if s.Credits && !s.Providers {
		return errors.New("credits require providers to be exported")
	}
	if (s.Usage || s.Logs || s.Attempts) && (!s.Providers || !s.Models) {
		return errors.New("usage, logs and routing attempts require providers and models to be exported")
	}
	return nil
}

// WithoutSettings returns a copy with the settings flag cleared. Settings are
// exported for reference but never overwrite the destination machine.
func (s SectionSelection) WithoutSettings() SectionSelection {
	s.Settings = false
	return s
}

// intersect keeps only sections that are present in the file.
func (s SectionSelection) intersect(present SectionSelection) SectionSelection {
	return SectionSelection{
		Providers:     s.Providers && present.Providers,
		Models:        s.Models && present.Models,
		Credits:       s.Credits && present.Credits,
		APIKeys:       s.APIKeys && present.APIKeys,
		Projects:      s.Projects && present.Projects,
		Settings:      s.Settings && present.Settings,
		Usage:         s.Usage && present.Usage,
		Logs:          s.Logs && present.Logs,
		Attempts:      s.Attempts && present.Attempts,
		Notifications: s.Notifications && present.Notifications,
	}
}

// ---------------------------------------------------------------------------
// Encrypted payload
// ---------------------------------------------------------------------------

// Payload is the plaintext document sealed inside a backup file.
type Payload struct {
	Format        string               `json:"format"`
	FormatVersion int                  `json:"formatVersion"`
	AppVersion    string               `json:"appVersion"`
	SchemaVersion int                  `json:"schemaVersion"`
	CreatedAt     string               `json:"createdAt"`
	Sections      SectionSelection     `json:"sections"`
	Providers     []ProviderRecord     `json:"providers,omitempty"`
	Models        []ModelRecord        `json:"models,omitempty"`
	Credits       []CreditRecord       `json:"credits,omitempty"`
	APIKeys       []APIKeyRecord       `json:"apiKeys,omitempty"`
	Projects      []ProjectRecord      `json:"projects,omitempty"`
	Settings      map[string]string    `json:"settings,omitempty"`
	Usage         []UsageRecord        `json:"usage,omitempty"`
	Logs          []UsageRecord        `json:"logs,omitempty"`
	Attempts      []AttemptRecord      `json:"attempts,omitempty"`
	Notifications []NotificationRecord `json:"notifications,omitempty"`
}

// ProviderRecord is one exported provider. SourceID links child records inside
// the file; it is remapped to a local ID on import.
type ProviderRecord struct {
	SourceID    int64  `json:"sourceId"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	BaseURL     string `json:"baseUrl"`
	Account     string `json:"account"`
	Tag         string `json:"tag"`
	ManualRetry bool   `json:"manualRetry"`
	Enabled     bool   `json:"enabled"`
	Notes       string `json:"notes"`
	APIKey      string `json:"apiKey,omitempty"`
	KeyIncluded bool   `json:"keyIncluded"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// ModelRecord is one exported model.
type ModelRecord struct {
	SourceID          int64   `json:"sourceId"`
	ProviderSourceID  int64   `json:"providerSourceId"`
	UpstreamModelID   string  `json:"upstreamModelId"`
	DisplayName       string  `json:"displayName"`
	Enabled           bool    `json:"enabled"`
	SortOrder         int     `json:"sortOrder"`
	SupportsVision    bool    `json:"supportsVision"`
	SupportsThinking  bool    `json:"supportsThinking"`
	SupportsTools     bool    `json:"supportsTools"`
	ThinkingLevel     string  `json:"thinkingLevel"`
	ContextLimit      int     `json:"contextLimit"`
	OutputLimit       int     `json:"outputLimit"`
	InputPrice        float64 `json:"inputPrice"`
	OutputPrice       float64 `json:"outputPrice"`
	CacheReadPrice    float64 `json:"cacheReadPrice"`
	CacheWritePrice   float64 `json:"cacheWritePrice"`
	Currency          string  `json:"currency"`
	MetadataSource    string  `json:"metadataSource"`
	ManualRetry       bool    `json:"manualRetry"`
	AutoDisabledAt    string  `json:"autoDisabledAt"`
	AutoDisableReason string  `json:"autoDisableReason"`
	CreatedAt         string  `json:"createdAt"`
	UpdatedAt         string  `json:"updatedAt"`
}

// Label returns a human-friendly name for reports.
func (m ModelRecord) Label() string {
	if strings.TrimSpace(m.DisplayName) != "" {
		return m.DisplayName
	}
	return m.UpstreamModelID
}

// CreditRecord is one exported provider top-up.
type CreditRecord struct {
	SourceID         int64   `json:"sourceId"`
	ProviderSourceID int64   `json:"providerSourceId"`
	Amount           float64 `json:"amount"`
	Currency         string  `json:"currency"`
	Note             string  `json:"note"`
	CreatedAt        string  `json:"createdAt"`
}

// APIKeyRecord is one exported local API key.
type APIKeyRecord struct {
	SourceID    int64  `json:"sourceId"`
	Name        string `json:"name"`
	Prefix      string `json:"prefix"`
	Key         string `json:"key,omitempty"`
	KeyIncluded bool   `json:"keyIncluded"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"createdAt"`
	LastUsedAt  string `json:"lastUsedAt"`
}

// ProjectRecord is one exported OpenCode project.
type ProjectRecord struct {
	SourceID       int64    `json:"sourceId"`
	Name           string   `json:"name"`
	Folder         string   `json:"folder"`
	APIKeySourceID int64    `json:"apiKeySourceId"`
	DefaultModel   string   `json:"defaultModel"`
	ModelIDs       []string `json:"modelIds"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

// UsageRecord is one usage/request-log row.
type UsageRecord struct {
	SourceID          int64   `json:"sourceId"`
	RequestID         string  `json:"requestId"`
	ProviderSourceID  int64   `json:"providerSourceId"`
	ModelSourceID     int64   `json:"modelSourceId"`
	RequestedModel    string  `json:"requestedModel"`
	Endpoint          string  `json:"endpoint"`
	Stream            bool    `json:"stream"`
	PromptTokens      int     `json:"promptTokens"`
	CompletionTokens  int     `json:"completionTokens"`
	CacheReadTokens   int     `json:"cacheReadTokens"`
	CacheWriteTokens  int     `json:"cacheWriteTokens"`
	ReasoningTokens   int     `json:"reasoningTokens"`
	TotalTokens       int     `json:"totalTokens"`
	UserMessages      int     `json:"userMessages"`
	AssistantMessages int     `json:"assistantMessages"`
	SystemMessages    int     `json:"systemMessages"`
	ToolCalls         int     `json:"toolCalls"`
	CostEstimate      float64 `json:"costEstimate"`
	Currency          string  `json:"currency"`
	Status            string  `json:"status"`
	ErrorCode         string  `json:"errorCode"`
	ErrorMessage      string  `json:"errorMessage"`
	StreamError       string  `json:"streamError"`
	Aborted           bool    `json:"aborted"`
	CacheSavings      float64 `json:"cacheSavings"`
	APIKeySourceID    int64   `json:"apiKeySourceId"`
	APIKeyName        string  `json:"apiKeyName"`
	DurationMS        int64   `json:"durationMs"`
	CreatedAt         string  `json:"createdAt"`
}

// AttemptRecord is one exported routing attempt.
type AttemptRecord struct {
	SourceID         int64  `json:"sourceId"`
	RequestID        string `json:"requestId"`
	AttemptIndex     int    `json:"attemptIndex"`
	ProviderSourceID int64  `json:"providerSourceId"`
	ModelSourceID    int64  `json:"modelSourceId"`
	Status           string `json:"status"`
	HTTPStatus       int    `json:"httpStatus"`
	Error            string `json:"error"`
	Action           string `json:"action"`
	ErrorKind        string `json:"errorKind"`
	WaitMS           int64  `json:"waitMs"`
	DurationMS       int64  `json:"durationMs"`
	CreatedAt        string `json:"createdAt"`
}

// NotificationRecord is one exported in-app notification.
type NotificationRecord struct {
	SourceID         int64  `json:"sourceId"`
	Kind             string `json:"kind"`
	Severity         string `json:"severity"`
	Title            string `json:"title"`
	Message          string `json:"message"`
	ProviderSourceID int64  `json:"providerSourceId"`
	ModelSourceID    int64  `json:"modelSourceId"`
	Read             bool   `json:"read"`
	CreatedAt        string `json:"createdAt"`
}

// ---------------------------------------------------------------------------
// UI-facing results
// ---------------------------------------------------------------------------

// Counts is the number of records of each kind.
type Counts struct {
	Providers     int `json:"providers"`
	Models        int `json:"models"`
	Credits       int `json:"credits"`
	APIKeys       int `json:"apiKeys"`
	Projects      int `json:"projects"`
	Settings      int `json:"settings"`
	Usage         int `json:"usage"`
	Logs          int `json:"logs"`
	Attempts      int `json:"attempts"`
	Notifications int `json:"notifications"`
}

// ExportResult describes a written backup file.
type ExportResult struct {
	Path     string   `json:"path"`
	Bytes    int64    `json:"bytes"`
	Counts   Counts   `json:"counts"`
	Sections []string `json:"sections"`
	Warnings []string `json:"warnings"`
}

// Metadata identifies the machine/version that produced a backup.
type Metadata struct {
	AppVersion    string `json:"appVersion"`
	SchemaVersion int    `json:"schemaVersion"`
	CreatedAt     string `json:"createdAt"`
	FormatVersion int    `json:"formatVersion"`
}

// SectionPlan is the import plan for one section.
type SectionPlan struct {
	Total     int `json:"total"`
	Add       int `json:"add"`
	Duplicate int `json:"duplicate"`
	Skipped   int `json:"skipped"`
}

// DuplicateInfo explains one skipped item.
type DuplicateInfo struct {
	Section string `json:"section"`
	Name    string `json:"name"`
	Reason  string `json:"reason"`
}

// ImportPreview is the dry-run result returned before applying a backup.
type ImportPreview struct {
	Token                 string           `json:"token"`
	FileSize              int64            `json:"fileSize"`
	Metadata              Metadata         `json:"metadata"`
	Present               SectionSelection `json:"present"`
	Providers             SectionPlan      `json:"providers"`
	Models                SectionPlan      `json:"models"`
	Credits               SectionPlan      `json:"credits"`
	APIKeys               SectionPlan      `json:"apiKeys"`
	Projects              SectionPlan      `json:"projects"`
	Usage                 SectionPlan      `json:"usage"`
	Logs                  SectionPlan      `json:"logs"`
	Attempts              SectionPlan      `json:"attempts"`
	Notifications         SectionPlan      `json:"notifications"`
	SettingsPresent       bool             `json:"settingsPresent"`
	SettingsNote          string           `json:"settingsNote,omitempty"`
	ModelPlacementDefault string           `json:"modelPlacementDefault"`
	Warnings              []string         `json:"warnings"`
	Duplicates            []DuplicateInfo  `json:"duplicates"`
}

// ImportOptions controls what is applied from a previewed backup.
type ImportOptions struct {
	Sections       SectionSelection `json:"sections"`
	ModelPlacement string           `json:"modelPlacement"` // "append" (default) or "top"
}

// ImportSummary is the number of records actually added.
type ImportSummary struct {
	Providers     int `json:"providers"`
	Models        int `json:"models"`
	Credits       int `json:"credits"`
	APIKeys       int `json:"apiKeys"`
	Projects      int `json:"projects"`
	Usage         int `json:"usage"`
	Logs          int `json:"logs"`
	Attempts      int `json:"attempts"`
	Notifications int `json:"notifications"`
	Skipped       int `json:"skipped"`
}

// ImportResult describes an applied import.
type ImportResult struct {
	Summary        ImportSummary   `json:"summary"`
	ModelPlacement string          `json:"modelPlacement"`
	Warnings       []string        `json:"warnings"`
	Duplicates     []DuplicateInfo `json:"duplicates"`
}

func (p *Payload) ensureSections() {
	if p.Sections.Any() {
		return
	}
	p.Sections = SectionSelection{
		Providers:     len(p.Providers) > 0,
		Models:        len(p.Models) > 0,
		Credits:       len(p.Credits) > 0,
		APIKeys:       len(p.APIKeys) > 0,
		Projects:      len(p.Projects) > 0,
		Settings:      len(p.Settings) > 0,
		Usage:         len(p.Usage) > 0,
		Logs:          len(p.Logs) > 0,
		Attempts:      len(p.Attempts) > 0,
		Notifications: len(p.Notifications) > 0,
	}
}

func validatePayload(p *Payload) error {
	if p == nil {
		return ErrNotBackup
	}
	if p.Format != FormatName {
		return ErrNotBackup
	}
	if p.FormatVersion != FormatVersion {
		return fmt.Errorf("%w: file version %d", ErrUnsupported, p.FormatVersion)
	}
	p.ensureSections()
	return nil
}
