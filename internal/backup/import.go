package backup

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"keyroute/internal/secrets"
	"keyroute/internal/store"
)

const maxReportedDuplicates = 200

type importer struct {
	tx      *sql.Tx
	secrets SecretStore
	payload *Payload
	opts    ImportOptions
	dry     bool

	// Local indexes used for duplicate detection and ID remapping.
	providerByKey      map[string]int64
	providerByFallback map[string]int64
	apiKeyByKey        map[string]int64
	projectFolders     map[string]int64
	modelByKey         map[string]int64
	creditKeys         map[string]bool
	usageRequestIDs    map[string]bool
	logRequestIDs      map[string]bool
	attemptKeys        map[string]bool
	notificationKeys   map[string]bool
	existingModelOrder []int64

	// Source IDs in the backup -> local IDs.
	providerMap map[int64]int64
	modelMap    map[int64]int64
	apiKeyMap   map[int64]int64

	nextSynthetic int64
	newModels     []int64
	storedSecrets []string

	providersPlan     SectionPlan
	modelsPlan        SectionPlan
	creditsPlan       SectionPlan
	apiKeysPlan       SectionPlan
	projectsPlan      SectionPlan
	usagePlan         SectionPlan
	logsPlan          SectionPlan
	attemptsPlan      SectionPlan
	notificationsPlan SectionPlan

	warnings   []string
	duplicates []DuplicateInfo
	dupCount   int
	skipCount  int
}

func newImporter(tx *sql.Tx, sec SecretStore, payload *Payload, opts ImportOptions, dry bool) *importer {
	return &importer{
		tx:                 tx,
		secrets:            sec,
		payload:            payload,
		opts:               opts,
		dry:                dry,
		providerByKey:      map[string]int64{},
		providerByFallback: map[string]int64{},
		apiKeyByKey:        map[string]int64{},
		projectFolders:     map[string]int64{},
		modelByKey:         map[string]int64{},
		creditKeys:         map[string]bool{},
		usageRequestIDs:    map[string]bool{},
		logRequestIDs:      map[string]bool{},
		attemptKeys:        map[string]bool{},
		notificationKeys:   map[string]bool{},
		providerMap:        map[int64]int64{},
		modelMap:           map[int64]int64{},
		apiKeyMap:          map[int64]int64{},
	}
}

func (im *importer) syntheticID() int64 {
	im.nextSynthetic--
	return im.nextSynthetic
}

func (im *importer) loadLocalIndexes() error {
	if err := im.loadProviders(); err != nil {
		return err
	}
	if err := im.loadAPIKeys(); err != nil {
		return err
	}
	if err := im.loadModels(); err != nil {
		return err
	}
	if err := im.loadCredits(); err != nil {
		return err
	}
	if err := im.loadProjects(); err != nil {
		return err
	}
	if err := im.loadUsageRequestIDs(); err != nil {
		return err
	}
	if err := im.loadLogRequestIDs(); err != nil {
		return err
	}
	if err := im.loadAttemptKeys(); err != nil {
		return err
	}
	if err := im.loadNotificationKeys(); err != nil {
		return err
	}
	return im.loadModelOrder()
}

func (im *importer) loadProviders() error {
	rows, err := im.tx.Query(`SELECT id, name, base_url, protocol, key_ref FROM providers`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, baseURL, protocol, keyRef string
		if err := rows.Scan(&id, &name, &baseURL, &protocol, &keyRef); err != nil {
			return err
		}
		if keyRef != "" {
			if secret, getErr := im.secrets.Get(keyRef); getErr == nil && secret != "" {
				im.providerByKey[secret] = id
			}
		}
		im.providerByFallback[providerFallbackKey(name, baseURL, protocol)] = id
	}
	return rows.Err()
}

func (im *importer) loadAPIKeys() error {
	rows, err := im.tx.Query(`SELECT id, key_ref FROM api_keys`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var keyRef string
		if err := rows.Scan(&id, &keyRef); err != nil {
			return err
		}
		if keyRef == "" {
			continue
		}
		if secret, getErr := im.secrets.Get(keyRef); getErr == nil && secret != "" {
			im.apiKeyByKey[secret] = id
		}
	}
	return rows.Err()
}

func (im *importer) loadModels() error {
	rows, err := im.tx.Query(`SELECT id, provider_id, upstream_model_id FROM models`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, providerID int64
		var upstream string
		if err := rows.Scan(&id, &providerID, &upstream); err != nil {
			return err
		}
		im.modelByKey[modelKey(providerID, upstream)] = id
	}
	return rows.Err()
}

func (im *importer) loadModelOrder() error {
	rows, err := im.tx.Query(`SELECT id FROM models ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		im.existingModelOrder = append(im.existingModelOrder, id)
	}
	return rows.Err()
}

func (im *importer) loadCredits() error {
	rows, err := im.tx.Query(`SELECT provider_id, amount, currency, note, created_at FROM provider_credits`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var providerID int64
		var amount float64
		var currency, note, createdAt string
		if err := rows.Scan(&providerID, &amount, &currency, &note, &createdAt); err != nil {
			return err
		}
		im.creditKeys[creditKey(providerID, amount, currency, note, createdAt)] = true
	}
	return rows.Err()
}

func (im *importer) loadProjects() error {
	rows, err := im.tx.Query(`SELECT id, folder FROM projects`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var folder string
		if err := rows.Scan(&id, &folder); err != nil {
			return err
		}
		im.projectFolders[normalizeFolder(folder)] = id
	}
	return rows.Err()
}

func (im *importer) loadUsageRequestIDs() error {
	rows, err := im.tx.Query(`SELECT DISTINCT request_id FROM usage_events WHERE request_id != ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var requestID string
		if err := rows.Scan(&requestID); err != nil {
			return err
		}
		im.usageRequestIDs[requestID] = true
	}
	return rows.Err()
}

func (im *importer) loadLogRequestIDs() error {
	rows, err := im.tx.Query(`SELECT DISTINCT request_id FROM request_logs WHERE request_id != ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var requestID string
		if err := rows.Scan(&requestID); err != nil {
			return err
		}
		im.logRequestIDs[requestID] = true
	}
	return rows.Err()
}

func (im *importer) loadAttemptKeys() error {
	rows, err := im.tx.Query(`SELECT request_id, attempt_index FROM routing_attempts`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var requestID string
		var attemptIndex int
		if err := rows.Scan(&requestID, &attemptIndex); err != nil {
			return err
		}
		im.attemptKeys[attemptKey(requestID, attemptIndex)] = true
	}
	return rows.Err()
}

func (im *importer) loadNotificationKeys() error {
	rows, err := im.tx.Query(`SELECT created_at, kind, title, message FROM notifications`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var createdAt, kind, title, message string
		if err := rows.Scan(&createdAt, &kind, &title, &message); err != nil {
			return err
		}
		im.notificationKeys[notificationKey(createdAt, kind, title, message)] = true
	}
	return rows.Err()
}

func (im *importer) run() error {
	if im.opts.Sections.Providers {
		if err := im.importProviders(); err != nil {
			return err
		}
	}
	if im.opts.Sections.APIKeys {
		if err := im.importAPIKeys(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Models {
		if err := im.importModels(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Credits {
		if err := im.importCredits(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Projects {
		if err := im.importProjects(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Usage {
		if err := im.importUsage(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Logs {
		if err := im.importLogs(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Attempts {
		if err := im.importAttempts(); err != nil {
			return err
		}
	}
	if im.opts.Sections.Notifications {
		if err := im.importNotifications(); err != nil {
			return err
		}
	}
	if !im.dry && im.logsPlan.Add > 0 {
		if err := im.pruneRequestLogs(); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) importProviders() error {
	for _, rec := range im.payload.Providers {
		secret := strings.TrimSpace(rec.APIKey)
		fallback := providerFallbackKey(rec.Name, rec.BaseURL, rec.Protocol)
		var existingID int64
		if secret != "" {
			existingID = im.providerByKey[secret]
		} else {
			existingID = im.providerByFallback[fallback]
		}
		if existingID != 0 {
			im.providerMap[rec.SourceID] = existingID
			im.recordDuplicate(&im.providersPlan, "providers", rec.Name, "a provider with the same API key already exists")
			continue
		}

		if im.dry {
			id := im.syntheticID()
			im.providerMap[rec.SourceID] = id
			if secret != "" {
				im.providerByKey[secret] = id
			} else {
				im.providerByFallback[fallback] = id
				im.warn(fmt.Sprintf("Provider %q was exported without an API key; re-enter the key after import.", rec.Name))
			}
			im.recordAdded(&im.providersPlan)
			continue
		}

		ref := ""
		if secret != "" {
			ref = secrets.NewRef()
			if err := im.secrets.Set(ref, secret); err != nil {
				return fmt.Errorf("store API key for provider %q: %w", rec.Name, err)
			}
			im.storedSecrets = append(im.storedSecrets, ref)
		}
		protocol := rec.Protocol
		if protocol == "" {
			protocol = "openai"
		}
		ts := nowRFC3339()
		createdAt := rec.CreatedAt
		if createdAt == "" {
			createdAt = ts
		}
		updatedAt := rec.UpdatedAt
		if updatedAt == "" {
			updatedAt = ts
		}
		res, err := im.tx.Exec(`INSERT INTO providers(name, protocol, base_url, key_ref, account, tag, manual_retry, enabled, notes, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.Name, protocol, rec.BaseURL, ref, rec.Account, rec.Tag,
			boolInt(rec.ManualRetry), boolInt(rec.Enabled), rec.Notes, createdAt, updatedAt)
		if err != nil {
			return fmt.Errorf("insert provider %q: %w", rec.Name, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		im.providerMap[rec.SourceID] = id
		if secret != "" {
			im.providerByKey[secret] = id
		} else {
			im.providerByFallback[fallback] = id
			im.warn(fmt.Sprintf("Provider %q was exported without an API key; re-enter the key after import.", rec.Name))
		}
		im.recordAdded(&im.providersPlan)
	}
	return nil
}

func (im *importer) importAPIKeys() error {
	for _, rec := range im.payload.APIKeys {
		key := strings.TrimSpace(rec.Key)
		if key == "" {
			im.recordSkip(&im.apiKeysPlan, "apiKeys", rec.Name, "the key secret is not included in this backup")
			continue
		}
		if existingID := im.apiKeyByKey[key]; existingID != 0 {
			im.apiKeyMap[rec.SourceID] = existingID
			im.recordDuplicate(&im.apiKeysPlan, "apiKeys", rec.Name, "a local API key with the same value already exists")
			continue
		}
		prefix := rec.Prefix
		if prefix == "" {
			prefix = maskPrefix(key)
		}
		if im.dry {
			id := im.syntheticID()
			im.apiKeyMap[rec.SourceID] = id
			im.apiKeyByKey[key] = id
			im.recordAdded(&im.apiKeysPlan)
			continue
		}
		ref := secrets.NewRef()
		if err := im.secrets.Set(ref, key); err != nil {
			return fmt.Errorf("store local API key %q: %w", rec.Name, err)
		}
		im.storedSecrets = append(im.storedSecrets, ref)
		createdAt := rec.CreatedAt
		if createdAt == "" {
			createdAt = nowRFC3339()
		}
		res, err := im.tx.Exec(`INSERT INTO api_keys(name, prefix, key_ref, enabled, created_at, last_used_at)
			VALUES(?, ?, ?, ?, ?, ?)`, rec.Name, prefix, ref, boolInt(rec.Enabled), createdAt, rec.LastUsedAt)
		if err != nil {
			return fmt.Errorf("insert local API key %q: %w", rec.Name, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		im.apiKeyMap[rec.SourceID] = id
		im.apiKeyByKey[key] = id
		im.recordAdded(&im.apiKeysPlan)
	}
	return nil
}

func (im *importer) importModels() error {
	models := append([]ModelRecord(nil), im.payload.Models...)
	sort.SliceStable(models, func(i, j int) bool {
		if models[i].SortOrder != models[j].SortOrder {
			return models[i].SortOrder < models[j].SortOrder
		}
		return models[i].SourceID < models[j].SourceID
	})
	for _, rec := range models {
		providerID, ok := im.providerMap[rec.ProviderSourceID]
		if !ok || providerID == 0 {
			im.recordSkip(&im.modelsPlan, "models", rec.Label(), "its provider is not included in this import")
			continue
		}
		if strings.TrimSpace(rec.UpstreamModelID) == "" {
			im.recordSkip(&im.modelsPlan, "models", rec.Label(), "the model has no upstream model ID")
			continue
		}
		key := modelKey(providerID, rec.UpstreamModelID)
		if existingID, exists := im.modelByKey[key]; exists {
			im.modelMap[rec.SourceID] = existingID
			im.recordDuplicate(&im.modelsPlan, "models", rec.Label(), "this model already exists for the provider (matched by upstream model ID)")
			continue
		}

		displayName := rec.DisplayName
		if strings.TrimSpace(displayName) == "" {
			displayName = rec.UpstreamModelID
		}
		currency := rec.Currency
		if currency == "" {
			currency = "USD"
		}
		metadataSource := rec.MetadataSource
		if metadataSource == "" {
			metadataSource = "manual"
		}
		autoDisabledAt := rec.AutoDisabledAt
		autoReason := rec.AutoDisableReason
		if rec.Enabled {
			// An enabled model cannot carry a stale auto-disable marker.
			autoDisabledAt = ""
			autoReason = ""
		}

		var id int64
		if im.dry {
			id = im.syntheticID()
		} else {
			ts := nowRFC3339()
			createdAt := rec.CreatedAt
			if createdAt == "" {
				createdAt = ts
			}
			updatedAt := rec.UpdatedAt
			if updatedAt == "" {
				updatedAt = ts
			}
			res, err := im.tx.Exec(`INSERT INTO models(
				provider_id, upstream_model_id, display_name, enabled, sort_order,
				supports_vision, supports_thinking, supports_tools, thinking_level,
				context_limit, output_limit, input_price, output_price, cache_read_price, cache_write_price,
				currency, metadata_source, manual_retry, auto_disabled_at, auto_disable_reason, created_at, updated_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				providerID, rec.UpstreamModelID, displayName, boolInt(rec.Enabled), 0,
				boolInt(rec.SupportsVision), boolInt(rec.SupportsThinking), boolInt(rec.SupportsTools), rec.ThinkingLevel,
				rec.ContextLimit, rec.OutputLimit, rec.InputPrice, rec.OutputPrice, rec.CacheReadPrice, rec.CacheWritePrice,
				currency, metadataSource, boolInt(rec.ManualRetry), autoDisabledAt, autoReason, createdAt, updatedAt)
			if err != nil {
				return fmt.Errorf("insert model %q: %w", rec.UpstreamModelID, err)
			}
			id, err = res.LastInsertId()
			if err != nil {
				return err
			}
		}
		im.modelByKey[key] = id
		im.modelMap[rec.SourceID] = id
		im.newModels = append(im.newModels, id)
		im.recordAdded(&im.modelsPlan)
	}
	if len(im.newModels) > 0 && !im.dry {
		if err := im.reorderModels(); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) reorderModels() error {
	final := make([]int64, 0, len(im.existingModelOrder)+len(im.newModels))
	if im.opts.ModelPlacement == "top" {
		final = append(final, im.newModels...)
		final = append(final, im.existingModelOrder...)
	} else {
		final = append(final, im.existingModelOrder...)
		final = append(final, im.newModels...)
	}
	stmt, err := im.tx.Prepare(`UPDATE models SET sort_order = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, id := range final {
		if _, err := stmt.Exec(i+1, id); err != nil {
			return err
		}
	}
	return nil
}

func (im *importer) importCredits() error {
	for _, rec := range im.payload.Credits {
		providerID, ok := im.providerMap[rec.ProviderSourceID]
		if !ok || providerID == 0 {
			im.recordSkip(&im.creditsPlan, "credits", fmt.Sprintf("%.2f %s", rec.Amount, rec.Currency), "its provider is not included in this import")
			continue
		}
		currency := rec.Currency
		if currency == "" {
			currency = "USD"
		}
		createdAt := rec.CreatedAt
		if createdAt == "" {
			createdAt = nowRFC3339()
		}
		key := creditKey(providerID, rec.Amount, currency, rec.Note, createdAt)
		if im.creditKeys[key] {
			im.recordDuplicate(&im.creditsPlan, "credits", fmt.Sprintf("%.2f %s", rec.Amount, currency), "an identical credit entry already exists")
			continue
		}
		im.creditKeys[key] = true
		if !im.dry {
			if _, err := im.tx.Exec(`INSERT INTO provider_credits(provider_id, amount, currency, note, created_at)
				VALUES(?, ?, ?, ?, ?)`, providerID, rec.Amount, currency, rec.Note, createdAt); err != nil {
				return fmt.Errorf("insert credit: %w", err)
			}
		}
		im.recordAdded(&im.creditsPlan)
	}
	return nil
}

func (im *importer) importProjects() error {
	for _, rec := range im.payload.Projects {
		folder := normalizeFolder(rec.Folder)
		if folder == "" {
			im.recordSkip(&im.projectsPlan, "projects", rec.Name, "the project has no folder")
			continue
		}
		if _, exists := im.projectFolders[folder]; exists {
			im.recordDuplicate(&im.projectsPlan, "projects", rec.Name, "a project for this folder already exists")
			continue
		}
		defaultModel := rec.DefaultModel
		if defaultModel == "" {
			defaultModel = "auto"
		}
		modelIDs := rec.ModelIDs
		if modelIDs == nil {
			modelIDs = []string{}
		}
		rawModels, _ := json.Marshal(modelIDs)
		apiKeyID := im.apiKeyMap[rec.APIKeySourceID]
		var keyArg any
		if apiKeyID > 0 {
			keyArg = apiKeyID
		}

		if im.dry {
			im.projectFolders[folder] = im.syntheticID()
			im.recordAdded(&im.projectsPlan)
			continue
		}
		ts := nowRFC3339()
		createdAt := rec.CreatedAt
		if createdAt == "" {
			createdAt = ts
		}
		updatedAt := rec.UpdatedAt
		if updatedAt == "" {
			updatedAt = ts
		}
		res, err := im.tx.Exec(`INSERT INTO projects(name, folder, api_key_id, default_model, model_ids, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?)`, rec.Name, rec.Folder, keyArg, defaultModel, string(rawModels), createdAt, updatedAt)
		if err != nil {
			return fmt.Errorf("insert project %q: %w", rec.Name, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		im.projectFolders[folder] = id
		im.recordAdded(&im.projectsPlan)
	}
	return nil
}

func (im *importer) importUsage() error {
	for _, rec := range im.payload.Usage {
		if rec.RequestID != "" {
			if im.usageRequestIDs[rec.RequestID] {
				im.recordDuplicate(&im.usagePlan, "usage", rec.RequestID, "usage for this request ID already exists")
				continue
			}
			im.usageRequestIDs[rec.RequestID] = true
		}
		if !im.dry {
			providerID := im.providerMap[rec.ProviderSourceID]
			modelID := im.modelMap[rec.ModelSourceID]
			apiKeyID := im.apiKeyMap[rec.APIKeySourceID]
			if _, err := im.tx.Exec(`INSERT INTO usage_events(
				request_id, provider_id, model_id, requested_model, endpoint, stream,
				prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
				user_messages, assistant_messages, system_messages, tool_calls,
				cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
				api_key_id, api_key_name, duration_ms, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				rec.RequestID, nullableID(providerID), nullableID(modelID), rec.RequestedModel, rec.Endpoint, boolInt(rec.Stream),
				rec.PromptTokens, rec.CompletionTokens, rec.CacheReadTokens, rec.CacheWriteTokens, rec.ReasoningTokens, rec.TotalTokens,
				rec.UserMessages, rec.AssistantMessages, rec.SystemMessages, rec.ToolCalls,
				rec.CostEstimate, currencyOrDefault(rec.Currency), rec.Status, rec.ErrorCode, rec.ErrorMessage, rec.StreamError,
				boolInt(rec.Aborted), rec.CacheSavings,
				nullableID(apiKeyID), rec.APIKeyName, rec.DurationMS, createdAtOrNow(rec.CreatedAt)); err != nil {
				return fmt.Errorf("insert usage event %q: %w", rec.RequestID, err)
			}
		}
		im.recordAdded(&im.usagePlan)
	}
	return nil
}

func (im *importer) importLogs() error {
	for _, rec := range im.payload.Logs {
		if rec.RequestID != "" {
			if im.logRequestIDs[rec.RequestID] {
				im.recordDuplicate(&im.logsPlan, "logs", rec.RequestID, "a request log for this request ID already exists")
				continue
			}
			im.logRequestIDs[rec.RequestID] = true
		}
		if !im.dry {
			providerID := im.providerMap[rec.ProviderSourceID]
			modelID := im.modelMap[rec.ModelSourceID]
			apiKeyID := im.apiKeyMap[rec.APIKeySourceID]
			if _, err := im.tx.Exec(`INSERT INTO request_logs(
				request_id, provider_id, model_id, requested_model, endpoint, stream,
				prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
				user_messages, assistant_messages, system_messages, tool_calls,
				cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
				api_key_id, api_key_name, duration_ms, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				rec.RequestID, nullableID(providerID), nullableID(modelID), rec.RequestedModel, rec.Endpoint, boolInt(rec.Stream),
				rec.PromptTokens, rec.CompletionTokens, rec.CacheReadTokens, rec.CacheWriteTokens, rec.ReasoningTokens, rec.TotalTokens,
				rec.UserMessages, rec.AssistantMessages, rec.SystemMessages, rec.ToolCalls,
				rec.CostEstimate, currencyOrDefault(rec.Currency), rec.Status, rec.ErrorCode, rec.ErrorMessage, rec.StreamError,
				boolInt(rec.Aborted), rec.CacheSavings,
				nullableID(apiKeyID), rec.APIKeyName, rec.DurationMS, createdAtOrNow(rec.CreatedAt)); err != nil {
				return fmt.Errorf("insert request log %q: %w", rec.RequestID, err)
			}
		}
		im.recordAdded(&im.logsPlan)
	}
	return nil
}

func (im *importer) importAttempts() error {
	for _, rec := range im.payload.Attempts {
		key := attemptKey(rec.RequestID, rec.AttemptIndex)
		if im.attemptKeys[key] {
			im.recordDuplicate(&im.attemptsPlan, "attempts", fmt.Sprintf("%s #%d", rec.RequestID, rec.AttemptIndex), "this routing attempt already exists")
			continue
		}
		im.attemptKeys[key] = true
		if !im.dry {
			providerID := im.providerMap[rec.ProviderSourceID]
			modelID := im.modelMap[rec.ModelSourceID]
			if _, err := im.tx.Exec(`INSERT INTO routing_attempts(
				request_id, attempt_index, provider_id, model_id, status, http_status, error, action, error_kind, wait_ms, duration_ms, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				rec.RequestID, rec.AttemptIndex, nullableID(providerID), nullableID(modelID),
				rec.Status, rec.HTTPStatus, rec.Error, rec.Action, rec.ErrorKind, rec.WaitMS, rec.DurationMS,
				createdAtOrNow(rec.CreatedAt)); err != nil {
				return fmt.Errorf("insert routing attempt: %w", err)
			}
		}
		im.recordAdded(&im.attemptsPlan)
	}
	return nil
}

func (im *importer) importNotifications() error {
	for _, rec := range im.payload.Notifications {
		createdAt := createdAtOrNow(rec.CreatedAt)
		key := notificationKey(createdAt, rec.Kind, rec.Title, rec.Message)
		if im.notificationKeys[key] {
			im.recordDuplicate(&im.notificationsPlan, "notifications", rec.Title, "an identical notification already exists")
			continue
		}
		im.notificationKeys[key] = true
		if !im.dry {
			providerID := im.providerMap[rec.ProviderSourceID]
			modelID := im.modelMap[rec.ModelSourceID]
			severity := rec.Severity
			if severity == "" {
				severity = "warning"
			}
			if _, err := im.tx.Exec(`INSERT INTO notifications(kind, severity, title, message, provider_id, model_id, read, created_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
				rec.Kind, severity, rec.Title, rec.Message, nullableID(providerID), nullableID(modelID),
				boolInt(rec.Read), createdAt); err != nil {
				return fmt.Errorf("insert notification: %w", err)
			}
		}
		im.recordAdded(&im.notificationsPlan)
	}
	return nil
}

// pruneRequestLogs keeps the rolling request-log table at the same cap the app
// enforces and removes routing attempts belonging to pruned requests.
func (im *importer) pruneRequestLogs() error {
	var count int
	if err := im.tx.QueryRow(`SELECT COUNT(*) FROM request_logs`).Scan(&count); err != nil {
		return err
	}
	if count <= store.MaxRequestLogs {
		return nil
	}
	if _, err := im.tx.Exec(`DELETE FROM routing_attempts WHERE request_id IN (
		SELECT request_id FROM request_logs
		WHERE id NOT IN (SELECT id FROM request_logs ORDER BY created_at DESC, id DESC LIMIT ?)
	)`, store.MaxRequestLogs); err != nil {
		return err
	}
	_, err := im.tx.Exec(`DELETE FROM request_logs WHERE id NOT IN (
		SELECT id FROM request_logs ORDER BY created_at DESC, id DESC LIMIT ?
	)`, store.MaxRequestLogs)
	return err
}

func (im *importer) recordAdded(plan *SectionPlan) {
	plan.Total++
	plan.Add++
}

func (im *importer) recordDuplicate(plan *SectionPlan, section, name, reason string) {
	plan.Total++
	plan.Duplicate++
	im.dupCount++
	if len(im.duplicates) < maxReportedDuplicates {
		im.duplicates = append(im.duplicates, DuplicateInfo{Section: section, Name: name, Reason: reason})
	}
}

func (im *importer) recordSkip(plan *SectionPlan, section, name, reason string) {
	plan.Total++
	plan.Skipped++
	im.skipCount++
	if len(im.duplicates) < maxReportedDuplicates {
		im.duplicates = append(im.duplicates, DuplicateInfo{Section: section, Name: name, Reason: reason})
	}
}

func (im *importer) warn(message string) {
	im.warnings = append(im.warnings, message)
}

func (im *importer) cleanupSecrets() {
	for _, ref := range im.storedSecrets {
		_ = im.secrets.Delete(ref)
	}
	im.storedSecrets = nil
}

func (im *importer) preview() ImportPreview {
	return ImportPreview{
		Present:               im.payload.Sections,
		Providers:             im.providersPlan,
		Models:                im.modelsPlan,
		Credits:               im.creditsPlan,
		APIKeys:               im.apiKeysPlan,
		Projects:              im.projectsPlan,
		Usage:                 im.usagePlan,
		Logs:                  im.logsPlan,
		Attempts:              im.attemptsPlan,
		Notifications:         im.notificationsPlan,
		ModelPlacementDefault: "append",
		Warnings:              nonNilStrings(im.warnings),
		Duplicates:            nonNilDuplicates(im.duplicates),
	}
}

func (im *importer) result() ImportResult {
	return ImportResult{
		Summary: ImportSummary{
			Providers:     im.providersPlan.Add,
			Models:        im.modelsPlan.Add,
			Credits:       im.creditsPlan.Add,
			APIKeys:       im.apiKeysPlan.Add,
			Projects:      im.projectsPlan.Add,
			Usage:         im.usagePlan.Add,
			Logs:          im.logsPlan.Add,
			Attempts:      im.attemptsPlan.Add,
			Notifications: im.notificationsPlan.Add,
			Skipped:       im.dupCount + im.skipCount,
		},
		ModelPlacement: im.opts.ModelPlacement,
		Warnings:       nonNilStrings(im.warnings),
		Duplicates:     nonNilDuplicates(im.duplicates),
	}
}

// ---------------------------------------------------------------------------
// Identity helpers
// ---------------------------------------------------------------------------

func providerFallbackKey(name, baseURL, protocol string) string {
	return strings.ToLower(strings.TrimSpace(name)) + "\x00" +
		strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/")) + "\x00" +
		strings.ToLower(strings.TrimSpace(protocol))
}

func modelKey(providerID int64, upstream string) string {
	return strconv.FormatInt(providerID, 10) + "\x00" + strings.TrimSpace(upstream)
}

func creditKey(providerID int64, amount float64, currency, note, createdAt string) string {
	return strconv.FormatInt(providerID, 10) + "\x00" +
		strconv.FormatFloat(amount, 'g', -1, 64) + "\x00" +
		strings.ToUpper(strings.TrimSpace(currency)) + "\x00" +
		strings.TrimSpace(note) + "\x00" + createdAt
}

func attemptKey(requestID string, attemptIndex int) string {
	return requestID + "\x00" + strconv.Itoa(attemptIndex)
}

func notificationKey(createdAt, kind, title, message string) string {
	return createdAt + "\x00" + kind + "\x00" + title + "\x00" + message
}

func normalizeFolder(folder string) string {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return ""
	}
	cleaned := filepath.Clean(folder)
	if runtime.GOOS == "windows" {
		cleaned = strings.ToLower(cleaned)
	}
	return cleaned
}

func maskPrefix(key string) string {
	if len(key) <= 17 {
		return key + "…"
	}
	return key[:17] + "…"
}

func createdAtOrNow(value string) string {
	if value == "" {
		return nowRFC3339()
	}
	return value
}

func currencyOrDefault(currency string) string {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		return "USD"
	}
	return currency
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullableID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilDuplicates(in []DuplicateInfo) []DuplicateInfo {
	if in == nil {
		return []DuplicateInfo{}
	}
	return in
}
