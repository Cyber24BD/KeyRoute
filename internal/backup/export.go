package backup

import (
	"encoding/json"
	"fmt"
	"time"
)

// buildPayload reads the selected sections from the local database and secrets
// store. Nothing is written to disk here.
func (m *Manager) buildPayload(sections SectionSelection) (*Payload, Counts, []string, error) {
	schema, err := m.store.SchemaVersion()
	if err != nil {
		return nil, Counts{}, nil, err
	}
	payload := &Payload{
		Format:        FormatName,
		FormatVersion: FormatVersion,
		AppVersion:    m.appVersion,
		SchemaVersion: schema,
		CreatedAt:     time.Now().UTC().Format(time.RFC3339),
		Sections:      sections,
	}
	var counts Counts
	var warnings []string

	if sections.Providers {
		records, warns, err := m.exportProviders()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Providers = records
		counts.Providers = len(records)
		warnings = append(warnings, warns...)
	}
	if sections.Models {
		records, err := m.exportModels()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Models = records
		counts.Models = len(records)
	}
	if sections.Credits {
		records, err := m.exportCredits()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Credits = records
		counts.Credits = len(records)
	}
	if sections.APIKeys {
		records, warns, err := m.exportAPIKeys()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.APIKeys = records
		counts.APIKeys = len(records)
		warnings = append(warnings, warns...)
	}
	if sections.Projects {
		records, err := m.exportProjects()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Projects = records
		counts.Projects = len(records)
	}
	if sections.Settings {
		settings, err := m.exportSettings()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Settings = settings
		counts.Settings = len(settings)
	}
	if sections.Usage {
		records, err := m.exportUsage("usage_events")
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Usage = records
		counts.Usage = len(records)
	}
	if sections.Logs {
		records, err := m.exportUsage("request_logs")
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Logs = records
		counts.Logs = len(records)
	}
	if sections.Attempts {
		records, err := m.exportAttempts()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Attempts = records
		counts.Attempts = len(records)
	}
	if sections.Notifications {
		records, err := m.exportNotifications()
		if err != nil {
			return nil, counts, nil, err
		}
		payload.Notifications = records
		counts.Notifications = len(records)
	}
	return payload, counts, warnings, nil
}

func (m *Manager) exportProviders() ([]ProviderRecord, []string, error) {
	rows, err := m.store.DB().Query(`SELECT id, name, protocol, base_url, key_ref, account, tag,
		manual_retry, enabled, notes, created_at, updated_at FROM providers ORDER BY id ASC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []ProviderRecord
	var warnings []string
	for rows.Next() {
		var rec ProviderRecord
		var keyRef string
		var manualRetry, enabled int
		if err := rows.Scan(&rec.SourceID, &rec.Name, &rec.Protocol, &rec.BaseURL, &keyRef,
			&rec.Account, &rec.Tag, &manualRetry, &enabled, &rec.Notes, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, nil, err
		}
		rec.ManualRetry = manualRetry != 0
		rec.Enabled = enabled != 0
		if keyRef != "" {
			secret, getErr := m.secrets.Get(keyRef)
			if getErr != nil || secret == "" {
				warnings = append(warnings, fmt.Sprintf("Provider %q: its API key is missing from the secret store; exported without the key.", rec.Name))
			} else {
				rec.APIKey = secret
				rec.KeyIncluded = true
			}
		}
		out = append(out, rec)
	}
	return out, warnings, rows.Err()
}

func (m *Manager) exportModels() ([]ModelRecord, error) {
	rows, err := m.store.DB().Query(`SELECT id, provider_id, upstream_model_id, display_name, enabled, sort_order,
		supports_vision, supports_thinking, supports_tools, thinking_level,
		context_limit, output_limit, input_price, output_price, cache_read_price, cache_write_price,
		currency, metadata_source, manual_retry, auto_disabled_at, auto_disable_reason, created_at, updated_at
		FROM models ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelRecord
	for rows.Next() {
		var rec ModelRecord
		var enabled, vision, thinking, tools, manualRetry int
		if err := rows.Scan(&rec.SourceID, &rec.ProviderSourceID, &rec.UpstreamModelID, &rec.DisplayName, &enabled, &rec.SortOrder,
			&vision, &thinking, &tools, &rec.ThinkingLevel,
			&rec.ContextLimit, &rec.OutputLimit, &rec.InputPrice, &rec.OutputPrice, &rec.CacheReadPrice, &rec.CacheWritePrice,
			&rec.Currency, &rec.MetadataSource, &manualRetry, &rec.AutoDisabledAt, &rec.AutoDisableReason, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		rec.Enabled = enabled != 0
		rec.SupportsVision = vision != 0
		rec.SupportsThinking = thinking != 0
		rec.SupportsTools = tools != 0
		rec.ManualRetry = manualRetry != 0
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (m *Manager) exportCredits() ([]CreditRecord, error) {
	rows, err := m.store.DB().Query(`SELECT id, provider_id, amount, currency, note, created_at
		FROM provider_credits ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CreditRecord
	for rows.Next() {
		var rec CreditRecord
		if err := rows.Scan(&rec.SourceID, &rec.ProviderSourceID, &rec.Amount, &rec.Currency, &rec.Note, &rec.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (m *Manager) exportAPIKeys() ([]APIKeyRecord, []string, error) {
	rows, err := m.store.DB().Query(`SELECT id, name, prefix, key_ref, enabled, created_at, last_used_at
		FROM api_keys ORDER BY id ASC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []APIKeyRecord
	var warnings []string
	for rows.Next() {
		var rec APIKeyRecord
		var keyRef string
		var enabled int
		if err := rows.Scan(&rec.SourceID, &rec.Name, &rec.Prefix, &keyRef, &enabled, &rec.CreatedAt, &rec.LastUsedAt); err != nil {
			return nil, nil, err
		}
		rec.Enabled = enabled != 0
		if keyRef != "" {
			secret, getErr := m.secrets.Get(keyRef)
			if getErr != nil || secret == "" {
				warnings = append(warnings, fmt.Sprintf("Local API key %q: its secret is missing from the secret store; exported without the key.", rec.Name))
			} else {
				rec.Key = secret
				rec.KeyIncluded = true
			}
		}
		out = append(out, rec)
	}
	return out, warnings, rows.Err()
}

func (m *Manager) exportProjects() ([]ProjectRecord, error) {
	rows, err := m.store.DB().Query(`SELECT id, name, folder, COALESCE(api_key_id, 0), default_model, model_ids, created_at, updated_at
		FROM projects ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectRecord
	for rows.Next() {
		var rec ProjectRecord
		var raw string
		if err := rows.Scan(&rec.SourceID, &rec.Name, &rec.Folder, &rec.APIKeySourceID, &rec.DefaultModel, &raw, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &rec.ModelIDs)
		if rec.ModelIDs == nil {
			rec.ModelIDs = []string{}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (m *Manager) exportSettings() (map[string]string, error) {
	rows, err := m.store.DB().Query(`SELECT key, value FROM settings ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

const usageRecordSelect = `SELECT id, request_id, COALESCE(provider_id, 0), COALESCE(model_id, 0),
	requested_model, endpoint, stream,
	prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
	user_messages, assistant_messages, system_messages, tool_calls,
	cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
	COALESCE(api_key_id, 0), api_key_name, duration_ms, created_at`

func (m *Manager) exportUsage(table string) ([]UsageRecord, error) {
	// table is a constant chosen by the caller, never user input.
	rows, err := m.store.DB().Query(usageRecordSelect + ` FROM ` + table + ` ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageRecord
	for rows.Next() {
		var rec UsageRecord
		var stream, aborted int
		if err := rows.Scan(&rec.SourceID, &rec.RequestID, &rec.ProviderSourceID, &rec.ModelSourceID,
			&rec.RequestedModel, &rec.Endpoint, &stream,
			&rec.PromptTokens, &rec.CompletionTokens, &rec.CacheReadTokens, &rec.CacheWriteTokens, &rec.ReasoningTokens, &rec.TotalTokens,
			&rec.UserMessages, &rec.AssistantMessages, &rec.SystemMessages, &rec.ToolCalls,
			&rec.CostEstimate, &rec.Currency, &rec.Status, &rec.ErrorCode, &rec.ErrorMessage, &rec.StreamError, &aborted, &rec.CacheSavings,
			&rec.APIKeySourceID, &rec.APIKeyName, &rec.DurationMS, &rec.CreatedAt); err != nil {
			return nil, err
		}
		rec.Stream = stream != 0
		rec.Aborted = aborted != 0
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (m *Manager) exportAttempts() ([]AttemptRecord, error) {
	rows, err := m.store.DB().Query(`SELECT id, request_id, attempt_index, COALESCE(provider_id, 0), COALESCE(model_id, 0),
		status, http_status, error, action, error_kind, wait_ms, duration_ms, created_at
		FROM routing_attempts ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AttemptRecord
	for rows.Next() {
		var rec AttemptRecord
		if err := rows.Scan(&rec.SourceID, &rec.RequestID, &rec.AttemptIndex, &rec.ProviderSourceID, &rec.ModelSourceID,
			&rec.Status, &rec.HTTPStatus, &rec.Error, &rec.Action, &rec.ErrorKind, &rec.WaitMS, &rec.DurationMS, &rec.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (m *Manager) exportNotifications() ([]NotificationRecord, error) {
	rows, err := m.store.DB().Query(`SELECT id, kind, severity, title, message,
		COALESCE(provider_id, 0), COALESCE(model_id, 0), read, created_at
		FROM notifications ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NotificationRecord
	for rows.Next() {
		var rec NotificationRecord
		var read int
		if err := rows.Scan(&rec.SourceID, &rec.Kind, &rec.Severity, &rec.Title, &rec.Message,
			&rec.ProviderSourceID, &rec.ModelSourceID, &read, &rec.CreatedAt); err != nil {
			return nil, err
		}
		rec.Read = read != 0
		out = append(out, rec)
	}
	return out, rows.Err()
}
