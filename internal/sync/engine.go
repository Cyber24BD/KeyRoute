package sync

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"keyroute/internal/secrets"
	"keyroute/internal/store"
)

type remoteRecord struct {
	Seq          int64           `json:"seq"`
	Collection   string          `json:"collection"`
	RecordID     string          `json:"record_id"`
	Payload      json.RawMessage `json:"payload"`
	UpdatedAt    string          `json:"updated_at"`
	Deleted      bool            `json:"deleted"`
	OriginDevice string          `json:"origin_device"`
}

type pushRecord struct {
	Collection   string `json:"collection"`
	RecordID     string `json:"record_id"`
	Payload      any    `json:"payload"`
	UpdatedAt    string `json:"updated_at"`
	Deleted      bool   `json:"deleted"`
	OriginDevice string `json:"origin_device,omitempty"`
}

// SyncNow runs one pull-merge-push cycle. It is safe to call concurrently;
// calls are serialized.
func (m *Manager) SyncNow() (SyncResult, error) {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()

	if !m.Configured() {
		return SyncResult{}, errors.New("Supabase sync is not connected")
	}
	attempt := nowStored()
	m.mu.Lock()
	m.syncing = true
	m.lastAttemptAt = attempt
	m.mu.Unlock()
	_ = m.st.SetSyncMeta(metaLastAttempt, attempt)

	m.mu.RLock()
	client := m.client
	key := append([]byte(nil), m.key...)
	userID := m.userID
	deviceID := m.deviceID
	m.mu.RUnlock()
	if client == nil || len(key) == 0 {
		err := errors.New("Supabase sync is not connected")
		m.finishSync(SyncResult{}, err, attempt)
		return SyncResult{}, err
	}

	var res SyncResult
	pulled, applied, err := m.pullRemote(client, userID, key, deviceID)
	res.Pulled = pulled
	res.Applied = applied
	if err == nil {
		var pushed int
		pushed, err = m.pushLocal(client, key, deviceID)
		res.Pushed = pushed
	}
	if err == nil {
		m.refreshSessionState()
	}
	if err != nil {
		m.finishSync(res, err, attempt)
		return res, err
	}
	done := nowStored()
	res.LastSync = done
	m.mu.Lock()
	m.lastSyncAt = done
	m.lastError = ""
	m.syncing = false
	m.mu.Unlock()
	_ = m.st.SetSyncMeta(metaLastError, "")
	_ = m.st.SetSyncMeta(metaLastSync, done)
	return res, nil
}

func (m *Manager) finishSync(res SyncResult, err error, attempt string) {
	msg := err.Error()
	m.mu.Lock()
	m.syncing = false
	m.lastError = msg
	if m.lastAttemptAt == "" {
		m.lastAttemptAt = attempt
	}
	m.mu.Unlock()
	_ = m.st.SetSyncMeta(metaLastError, msg)
	_ = m.st.SetSyncMeta(metaLastAttempt, attempt)
}

// ---------------------------------------------------------------------------
// Pull / apply
// ---------------------------------------------------------------------------

func collectionPriority(c string) int {
	switch c {
	case cProvider:
		return 1
	case cAPIKey:
		return 2
	case cModel:
		return 3
	case cCredit:
		return 4
	case cProject:
		return 5
	case cNotification:
		return 6
	case cSetting:
		return 7
	case cUsageEvent:
		return 10
	case cRequestLog:
		return 11
	case cRoutingAttempt:
		return 12
	}
	return 50
}

func (m *Manager) pullRemote(client *apiClient, userID string, key []byte, deviceID string) (int, int, error) {
	lastSeqStr, _, _ := m.st.GetSyncMeta(metaLastSeq)
	lastSeq, _ := parseInt64(lastSeqStr)
	cursor := lastSeq
	var records []remoteRecord
	for {
		q := url.Values{}
		q.Set("user_id", "eq."+userID)
		q.Set("select", "seq,collection,record_id,payload,updated_at,deleted,origin_device")
		q.Set("order", "seq.asc")
		q.Set("limit", "500")
		if cursor > 0 {
			q.Set("seq", fmt.Sprintf("gt.%d", cursor))
		}
		data, err := client.rest("GET", "/rest/v1/keyroute_records", q, nil, "")
		if err != nil {
			return 0, 0, err
		}
		var page []remoteRecord
		if err := json.Unmarshal(data, &page); err != nil {
			return 0, 0, fmt.Errorf("parse Supabase records: %w", err)
		}
		if len(page) == 0 {
			break
		}
		records = append(records, page...)
		cursor = page[len(page)-1].Seq
		if len(page) < 500 {
			break
		}
	}
	if len(records) == 0 {
		return 0, 0, nil
	}
	sort.SliceStable(records, func(i, j int) bool {
		pi, pj := collectionPriority(records[i].Collection), collectionPriority(records[j].Collection)
		if pi != pj {
			return pi < pj
		}
		return records[i].Seq < records[j].Seq
	})

	tx, err := m.st.DB().Begin()
	if err != nil {
		return len(records), 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT INTO sync_meta(key, value) VALUES('applying_remote', '1')
		ON CONFLICT(key) DO UPDATE SET value = '1'`); err != nil {
		return len(records), 0, err
	}
	applied := 0
	for _, rec := range records {
		ok, applyErr := m.applyRemoteRecord(tx, rec, key, deviceID)
		if applyErr != nil {
			return len(records), applied, fmt.Errorf("apply remote %s/%s: %w", rec.Collection, rec.RecordID, applyErr)
		}
		if ok {
			applied++
		}
	}
	if _, err := tx.Exec(`UPDATE sync_meta SET value = '0' WHERE key = 'applying_remote'`); err != nil {
		return len(records), applied, err
	}
	if err := tx.Commit(); err != nil {
		return len(records), applied, err
	}
	if cursor > lastSeq {
		if err := m.st.SetSyncMeta(metaLastSeq, fmt.Sprintf("%d", cursor)); err != nil {
			return len(records), applied, err
		}
	}
	return len(records), applied, nil
}

func (m *Manager) applyRemoteRecord(tx *sql.Tx, rec remoteRecord, key []byte, deviceID string) (bool, error) {
	ts := normalizeTime(rec.UpdatedAt)
	if ts == "" {
		ts = nowStored()
	}
	if isConfigCollection(rec.Collection) {
		return m.applyRemoteConfig(tx, rec.Collection, rec.RecordID, rec.Payload, ts, rec.Deleted, key)
	}
	if isAppendOnlyCollection(rec.Collection) {
		if rec.Deleted {
			return applyRemoteAppendDelete(tx, rec.Collection, rec.RecordID, ts)
		}
		return m.applyRemoteAppend(tx, rec.Collection, rec.RecordID, rec.Payload, ts, rec.OriginDevice, deviceID)
	}
	return false, nil
}

func appendCollectionTable(collection string) string {
	switch collection {
	case cUsageEvent:
		return "usage_events"
	case cRequestLog:
		return "request_logs"
	case cRoutingAttempt:
		return "routing_attempts"
	}
	return ""
}

// applyRemoteAppendDelete removes a locally stored history row when another
// PC cleaned it up. Append-only rows have no local edits, so the newest
// tombstone wins.
func applyRemoteAppendDelete(tx *sql.Tx, collection, recordID, ts string) (bool, error) {
	table := appendCollectionTable(collection)
	if table == "" {
		return false, nil
	}
	if tombTS, hasTomb, err := lookupTombstone(tx, collection, recordID); err != nil {
		return false, err
	} else if hasTomb && remoteNewer(tombTS, ts) {
		return false, nil
	}
	res, err := tx.Exec(fmt.Sprintf(`DELETE FROM %s WHERE sync_id = ?`, table), recordID)
	if err != nil {
		return false, err
	}
	affected, _ := res.RowsAffected()
	if err := putTombstone(tx, collection, recordID, ts, true); err != nil {
		return false, err
	}
	return affected > 0, nil
}

type localRef struct {
	RowID     int64
	UpdatedAt string
	Exists    bool
}

func configTable(collection string) string {
	switch collection {
	case cProvider:
		return "providers"
	case cModel:
		return "models"
	case cCredit:
		return "provider_credits"
	case cAPIKey:
		return "api_keys"
	case cProject:
		return "projects"
	case cNotification:
		return "notifications"
	case cSetting:
		return "settings"
	}
	return ""
}

func lookupLocalConfig(tx *sql.Tx, collection, recordID string) (localRef, error) {
	var ref localRef
	switch collection {
	case cSetting:
		err := tx.QueryRow(`SELECT updated_at FROM settings WHERE key = ?`, recordID).Scan(&ref.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ref, nil
		}
		if err != nil {
			return ref, err
		}
		ref.Exists = true
		return ref, nil
	default:
		table := configTable(collection)
		if table == "" {
			return ref, nil
		}
		err := tx.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(updated_at, '') FROM %s WHERE sync_id = ?`, table), recordID).
			Scan(&ref.RowID, &ref.UpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return ref, nil
		}
		if err != nil {
			return ref, err
		}
		ref.Exists = true
		return ref, nil
	}
}

func lookupTombstone(tx *sql.Tx, collection, recordID string) (string, bool, error) {
	var ts string
	err := tx.QueryRow(`SELECT updated_at FROM sync_tombstones WHERE collection = ? AND record_id = ?`, collection, recordID).Scan(&ts)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return ts, true, nil
}

func putTombstone(tx *sql.Tx, collection, recordID, ts string, pushed bool) error {
	p := 0
	if pushed {
		p = 1
	}
	_, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES(?, ?, ?, ?)
		ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = excluded.pushed`,
		collection, recordID, ts, p)
	return err
}

func deleteLocalConfig(tx *sql.Tx, collection, recordID string, ref localRef, secretsMgr *secrets.Manager) error {
	switch collection {
	case cSetting:
		_, err := tx.Exec(`DELETE FROM settings WHERE key = ?`, recordID)
		return err
	case cProvider:
		if ref.Exists && secretsMgr != nil {
			var keyRef string
			if err := tx.QueryRow(`SELECT COALESCE(key_ref, '') FROM providers WHERE id = ?`, ref.RowID).Scan(&keyRef); err == nil && keyRef != "" {
				_ = secretsMgr.Delete(keyRef)
			}
		}
		_, err := tx.Exec(`DELETE FROM providers WHERE id = ?`, ref.RowID)
		return err
	case cAPIKey:
		if ref.Exists && secretsMgr != nil {
			var keyRef string
			if err := tx.QueryRow(`SELECT COALESCE(key_ref, '') FROM api_keys WHERE id = ?`, ref.RowID).Scan(&keyRef); err == nil && keyRef != "" {
				_ = secretsMgr.Delete(keyRef)
			}
		}
		_, err := tx.Exec(`DELETE FROM api_keys WHERE id = ?`, ref.RowID)
		return err
	default:
		table := configTable(collection)
		if table == "" {
			return nil
		}
		_, err := tx.Exec(fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, table), ref.RowID)
		return err
	}
}

func isSyncableSetting(column string) bool {
	return !strings.HasPrefix(strings.ToLower(strings.TrimSpace(column)), "sync_") && column != "port"
}

func (m *Manager) applyRemoteConfig(tx *sql.Tx, collection, recordID string, raw json.RawMessage, ts string, deleted bool, key []byte) (bool, error) {
	if collection == cSetting && !isSyncableSetting(recordID) {
		return false, nil
	}
	local, err := lookupLocalConfig(tx, collection, recordID)
	if err != nil {
		return false, err
	}
	tombTS, hasTomb, err := lookupTombstone(tx, collection, recordID)
	if err != nil {
		return false, err
	}

	if deleted {
		if local.Exists {
			if remoteNewer(local.UpdatedAt, ts) {
				// Local edit is newer than the remote deletion; keep it and let
				// the push phase restore/update the remote row.
				return false, nil
			}
			if err := deleteLocalConfig(tx, collection, recordID, local, m.secrets); err != nil {
				return false, err
			}
		} else if hasTomb && remoteNewer(tombTS, ts) {
			return false, nil
		}
		if err := putTombstone(tx, collection, recordID, ts, true); err != nil {
			return false, err
		}
		return true, nil
	}

	if local.Exists {
		if !remoteNewer(ts, local.UpdatedAt) {
			return false, nil
		}
		if err := m.writeRemoteConfig(tx, collection, recordID, raw, ts, local, key); err != nil {
			return false, err
		}
		if hasTomb {
			if _, err := tx.Exec(`DELETE FROM sync_tombstones WHERE collection = ? AND record_id = ?`, collection, recordID); err != nil {
				return false, err
			}
		}
		return true, nil
	}

	// Local row is absent: a newer-or-equal local tombstone wins so deletions
	// are not resurrected by stale remote rows.
	if hasTomb && !remoteNewer(ts, tombTS) {
		return false, nil
	}
	if err := m.writeRemoteConfig(tx, collection, recordID, raw, ts, local, key); err != nil {
		return false, err
	}
	if hasTomb {
		if _, err := tx.Exec(`DELETE FROM sync_tombstones WHERE collection = ? AND record_id = ?`, collection, recordID); err != nil {
			return false, err
		}
	}
	return true, nil
}

func decodeSealedSecret(key []byte, sealed, what string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	plain, err := openString(key, sealed)
	if err != nil {
		return "", fmt.Errorf("decrypt synced %s: %w", what, err)
	}
	return plain, nil
}

func boolIntForSync(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (m *Manager) writeRemoteConfig(tx *sql.Tx, collection, recordID string, raw json.RawMessage, ts string, local localRef, key []byte) error {
	switch collection {
	case cProvider:
		var p ProviderPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		keyRef := ""
		if local.Exists {
			_ = tx.QueryRow(`SELECT COALESCE(key_ref, '') FROM providers WHERE id = ?`, local.RowID).Scan(&keyRef)
		}
		plain, err := decodeSealedSecret(key, p.APIKeySealed, "provider API key")
		if err != nil {
			return err
		}
		if p.APIKeySealed != "" {
			if keyRef == "" {
				keyRef = secrets.NewRef()
			}
			if m.secrets != nil {
				if err := m.secrets.Set(keyRef, plain); err != nil {
					return err
				}
			}
		} else if !p.HasKey && keyRef != "" && local.Exists {
			if m.secrets != nil {
				_ = m.secrets.Delete(keyRef)
			}
			keyRef = ""
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		if p.Protocol == "" {
			p.Protocol = "openai"
		}
		if local.Exists {
			_, err = tx.Exec(`UPDATE providers SET sync_id = ?, name = ?, protocol = ?, base_url = ?, key_ref = ?, account = ?, tag = ?,
				manual_retry = ?, enabled = ?, notes = ?, created_at = ?, updated_at = ? WHERE id = ?`,
				recordID, p.Name, p.Protocol, p.BaseURL, keyRef, p.Account, p.Tag,
				boolIntForSync(p.ManualRetry), boolIntForSync(p.Enabled), p.Notes, created, ts, local.RowID)
			return err
		}
		_, err = tx.Exec(`INSERT INTO providers(sync_id, name, protocol, base_url, key_ref, account, tag, manual_retry, enabled, notes, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			recordID, p.Name, p.Protocol, p.BaseURL, keyRef, p.Account, p.Tag,
			boolIntForSync(p.ManualRetry), boolIntForSync(p.Enabled), p.Notes, created, ts)
		return err

	case cModel:
		var p ModelPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		var providerID int64
		err := tx.QueryRow(`SELECT id FROM providers WHERE sync_id = ?`, p.ProviderSyncID).Scan(&providerID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		if p.Currency == "" {
			p.Currency = "USD"
		}
		if p.MetadataSource == "" {
			p.MetadataSource = "manual"
		}
		rowID := local.RowID
		if !local.Exists {
			// Resolve on the natural key so the same discovered model from two
			// PCs doesn't violate the unique constraint.
			var otherSync, otherUpdated string
			err := tx.QueryRow(`SELECT id, COALESCE(sync_id, ''), COALESCE(updated_at, '') FROM models WHERE provider_id = ? AND upstream_model_id = ?`,
				providerID, p.UpstreamModelID).Scan(&rowID, &otherSync, &otherUpdated)
			if err == nil {
				if !remoteNewer(ts, otherUpdated) {
					return nil
				}
				local.Exists = true
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if local.Exists {
			_, err = tx.Exec(`UPDATE models SET sync_id = ?, provider_id = ?, upstream_model_id = ?, display_name = ?, enabled = ?, sort_order = ?,
				supports_vision = ?, supports_thinking = ?, supports_tools = ?, thinking_level = ?,
				context_limit = ?, output_limit = ?, input_price = ?, output_price = ?, cache_read_price = ?, cache_write_price = ?,
				currency = ?, metadata_source = ?, manual_retry = ?, auto_disabled_at = ?, auto_disable_reason = ?, created_at = ?, updated_at = ?
				WHERE id = ?`,
				recordID, providerID, p.UpstreamModelID, p.DisplayName, boolIntForSync(p.Enabled), p.SortOrder,
				boolIntForSync(p.SupportsVision), boolIntForSync(p.SupportsThinking), boolIntForSync(p.SupportsTools), p.ThinkingLevel,
				p.ContextLimit, p.OutputLimit, p.InputPrice, p.OutputPrice, p.CacheReadPrice, p.CacheWritePrice,
				p.Currency, p.MetadataSource, boolIntForSync(p.ManualRetry), p.AutoDisabledAt, p.AutoDisableReason, created, ts, rowID)
			return err
		}
		_, err = tx.Exec(`INSERT INTO models(sync_id, provider_id, upstream_model_id, display_name, enabled, sort_order,
			supports_vision, supports_thinking, supports_tools, thinking_level,
			context_limit, output_limit, input_price, output_price, cache_read_price, cache_write_price,
			currency, metadata_source, manual_retry, auto_disabled_at, auto_disable_reason, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			recordID, providerID, p.UpstreamModelID, p.DisplayName, boolIntForSync(p.Enabled), p.SortOrder,
			boolIntForSync(p.SupportsVision), boolIntForSync(p.SupportsThinking), boolIntForSync(p.SupportsTools), p.ThinkingLevel,
			p.ContextLimit, p.OutputLimit, p.InputPrice, p.OutputPrice, p.CacheReadPrice, p.CacheWritePrice,
			p.Currency, p.MetadataSource, boolIntForSync(p.ManualRetry), p.AutoDisabledAt, p.AutoDisableReason, created, ts)
		return err

	case cCredit:
		var p CreditPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		var providerID int64
		err := tx.QueryRow(`SELECT id FROM providers WHERE sync_id = ?`, p.ProviderSyncID).Scan(&providerID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		if p.Currency == "" {
			p.Currency = "USD"
		}
		if local.Exists {
			_, err = tx.Exec(`UPDATE provider_credits SET sync_id = ?, provider_id = ?, amount = ?, currency = ?, note = ?, created_at = ?, updated_at = ? WHERE id = ?`,
				recordID, providerID, p.Amount, p.Currency, p.Note, created, ts, local.RowID)
			return err
		}
		_, err = tx.Exec(`INSERT INTO provider_credits(sync_id, provider_id, amount, currency, note, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
			recordID, providerID, p.Amount, p.Currency, p.Note, created, ts)
		return err

	case cAPIKey:
		var p APIKeyPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		keyRef := ""
		if local.Exists {
			_ = tx.QueryRow(`SELECT COALESCE(key_ref, '') FROM api_keys WHERE id = ?`, local.RowID).Scan(&keyRef)
		}
		plain, err := decodeSealedSecret(key, p.KeySealed, "local API key")
		if err != nil {
			return err
		}
		if p.KeySealed != "" {
			if keyRef == "" {
				keyRef = secrets.NewRef()
			}
			if m.secrets != nil {
				if err := m.secrets.Set(keyRef, plain); err != nil {
					return err
				}
			}
		} else if !p.HasKey && local.Exists {
			if keyRef != "" && m.secrets != nil {
				_ = m.secrets.Delete(keyRef)
			}
			keyRef = ""
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		if local.Exists {
			_, err = tx.Exec(`UPDATE api_keys SET sync_id = ?, name = ?, prefix = ?, key_ref = ?, enabled = ?, created_at = ?, last_used_at = ?, updated_at = ? WHERE id = ?`,
				recordID, p.Name, p.Prefix, keyRef, boolIntForSync(p.Enabled), created, p.LastUsedAt, ts, local.RowID)
			return err
		}
		_, err = tx.Exec(`INSERT INTO api_keys(sync_id, name, prefix, key_ref, enabled, created_at, last_used_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			recordID, p.Name, p.Prefix, keyRef, boolIntForSync(p.Enabled), created, p.LastUsedAt, ts)
		return err

	case cProject:
		var p ProjectPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		var apiKeyID any
		if p.APIKeySyncID != "" {
			var id int64
			err := tx.QueryRow(`SELECT id FROM api_keys WHERE sync_id = ?`, p.APIKeySyncID).Scan(&id)
			if err == nil {
				apiKeyID = id
			} else if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		ids, _ := json.Marshal(p.ModelIDs)
		if p.ModelIDs == nil {
			ids = []byte("[]")
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		if p.DefaultModel == "" {
			p.DefaultModel = "auto"
		}
		if local.Exists {
			_, err := tx.Exec(`UPDATE projects SET sync_id = ?, name = ?, folder = ?, api_key_id = ?, default_model = ?, model_ids = ?, created_at = ?, updated_at = ? WHERE id = ?`,
				recordID, p.Name, p.Folder, apiKeyID, p.DefaultModel, string(ids), created, ts, local.RowID)
			return err
		}
		_, err := tx.Exec(`INSERT INTO projects(sync_id, name, folder, api_key_id, default_model, model_ids, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
			recordID, p.Name, p.Folder, apiKeyID, p.DefaultModel, string(ids), created, ts)
		return err

	case cSetting:
		var p SettingPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		value := p.Value
		_, err := tx.Exec(`INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, recordID, value, ts)
		return err

	case cNotification:
		var p NotificationPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		var providerID, modelID any
		if p.ProviderSyncID != "" {
			var id int64
			if err := tx.QueryRow(`SELECT id FROM providers WHERE sync_id = ?`, p.ProviderSyncID).Scan(&id); err == nil {
				providerID = id
			}
		}
		if p.ModelSyncID != "" {
			var id int64
			if err := tx.QueryRow(`SELECT id FROM models WHERE sync_id = ?`, p.ModelSyncID).Scan(&id); err == nil {
				modelID = id
			}
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		severity := p.Severity
		if severity == "" {
			severity = "warning"
		}
		if local.Exists {
			_, err := tx.Exec(`UPDATE notifications SET sync_id = ?, kind = ?, severity = ?, title = ?, message = ?, provider_id = ?, model_id = ?, read = ?, created_at = ?, updated_at = ? WHERE id = ?`,
				recordID, p.Kind, severity, p.Title, p.Message, providerID, modelID, boolIntForSync(p.Read), created, ts, local.RowID)
			return err
		}
		_, err := tx.Exec(`INSERT INTO notifications(sync_id, kind, severity, title, message, provider_id, model_id, read, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			recordID, p.Kind, severity, p.Title, p.Message, providerID, modelID, boolIntForSync(p.Read), created, ts)
		return err
	}
	return nil
}

func lookupIDBySync(tx *sql.Tx, table, syncID string) (any, error) {
	if syncID == "" {
		return nil, nil
	}
	var id int64
	err := tx.QueryRow(fmt.Sprintf(`SELECT id FROM %s WHERE sync_id = ?`, table), syncID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return id, nil
}

func syncIDExists(tx *sql.Tx, table, recordID string) (bool, error) {
	var one int
	err := tx.QueryRow(fmt.Sprintf(`SELECT 1 FROM %s WHERE sync_id = ?`, table), recordID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (m *Manager) applyRemoteAppend(tx *sql.Tx, collection, recordID string, raw json.RawMessage, ts, originDevice, deviceID string) (bool, error) {
	if tombTS, hasTomb, err := lookupTombstone(tx, collection, recordID); err != nil {
		return false, err
	} else if hasTomb && !remoteNewer(ts, tombTS) {
		return false, nil
	}
	switch collection {
	case cUsageEvent:
		var p UsagePayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return false, err
		}
		sid := recordID
		if exists, err := syncIDExists(tx, "usage_events", sid); err != nil || exists {
			return false, err
		}
		providerID, err := lookupIDBySync(tx, "providers", p.ProviderSyncID)
		if err != nil {
			return false, err
		}
		modelID, err := lookupIDBySync(tx, "models", p.ModelSyncID)
		if err != nil {
			return false, err
		}
		apiKeyID, err := lookupIDBySync(tx, "api_keys", p.APIKeySyncID)
		if err != nil {
			return false, err
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		dev := p.DeviceID
		if dev == "" {
			dev = originDevice
		}
		if dev == "" {
			dev = deviceID
		}
		currency := p.Currency
		if currency == "" {
			currency = "USD"
		}
		_, err = tx.Exec(`INSERT INTO usage_events(
			request_id, provider_id, model_id, requested_model, endpoint, stream,
			prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
			user_messages, assistant_messages, system_messages, tool_calls,
			cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
			api_key_id, api_key_name, duration_ms, created_at,
			sync_id, device_id, device_name, session_id, synced_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.RequestID, providerID, modelID, p.RequestedModel, p.Endpoint, boolIntForSync(p.Stream),
			p.PromptTokens, p.CompletionTokens, p.CacheReadTokens, p.CacheWriteTokens, p.ReasoningTokens, p.TotalTokens,
			p.UserMessages, p.AssistantMessages, p.SystemMessages, p.ToolCalls,
			p.CostEstimate, currency, p.Status, p.ErrorCode, p.ErrorMessage, p.StreamError, boolIntForSync(p.Aborted), p.CacheSavings,
			apiKeyID, p.APIKeyName, p.DurationMS, created,
			sid, dev, p.DeviceName, p.SessionID, nowStored())
		return err == nil, err

	case cRequestLog:
		var p UsagePayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return false, err
		}
		sid := recordID
		if exists, err := syncIDExists(tx, "request_logs", sid); err != nil || exists {
			return false, err
		}
		providerID, err := lookupIDBySync(tx, "providers", p.ProviderSyncID)
		if err != nil {
			return false, err
		}
		modelID, err := lookupIDBySync(tx, "models", p.ModelSyncID)
		if err != nil {
			return false, err
		}
		apiKeyID, err := lookupIDBySync(tx, "api_keys", p.APIKeySyncID)
		if err != nil {
			return false, err
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		dev := p.DeviceID
		if dev == "" {
			dev = originDevice
		}
		currency := p.Currency
		if currency == "" {
			currency = "USD"
		}
		_, err = tx.Exec(`INSERT INTO request_logs(
			request_id, provider_id, model_id, requested_model, endpoint, stream,
			prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
			user_messages, assistant_messages, system_messages, tool_calls,
			cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
			api_key_id, api_key_name, duration_ms, created_at,
			sync_id, device_id, device_name, session_id, synced_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.RequestID, providerID, modelID, p.RequestedModel, p.Endpoint, boolIntForSync(p.Stream),
			p.PromptTokens, p.CompletionTokens, p.CacheReadTokens, p.CacheWriteTokens, p.ReasoningTokens, p.TotalTokens,
			p.UserMessages, p.AssistantMessages, p.SystemMessages, p.ToolCalls,
			p.CostEstimate, currency, p.Status, p.ErrorCode, p.ErrorMessage, p.StreamError, boolIntForSync(p.Aborted), p.CacheSavings,
			apiKeyID, p.APIKeyName, p.DurationMS, created,
			sid, dev, p.DeviceName, p.SessionID, nowStored())
		return err == nil, err

	case cRoutingAttempt:
		var p RoutingAttemptPayload
		if err := json.Unmarshal(raw, &p); err != nil {
			return false, err
		}
		sid := recordID
		if exists, err := syncIDExists(tx, "routing_attempts", sid); err != nil || exists {
			return false, err
		}
		providerID, err := lookupIDBySync(tx, "providers", p.ProviderSyncID)
		if err != nil {
			return false, err
		}
		modelID, err := lookupIDBySync(tx, "models", p.ModelSyncID)
		if err != nil {
			return false, err
		}
		created := p.CreatedAt
		if created == "" {
			created = ts
		}
		dev := p.DeviceID
		if dev == "" {
			dev = originDevice
		}
		_, err = tx.Exec(`INSERT INTO routing_attempts(
			request_id, attempt_index, provider_id, model_id, status, http_status, error, action, error_kind, wait_ms, duration_ms, created_at,
			sync_id, device_id, device_name, session_id, synced_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.RequestID, p.AttemptIndex, providerID, modelID, p.Status, p.HTTPStatus, p.Error, p.Action, p.ErrorKind, p.WaitMS, p.DurationMS, created,
			sid, dev, p.DeviceName, p.SessionID, nowStored())
		return err == nil, err
	}
	return false, nil
}

// ---------------------------------------------------------------------------
// Push
// ---------------------------------------------------------------------------

func (m *Manager) pushLocal(client *apiClient, key []byte, deviceID string) (int, error) {
	seqBefore := m.st.JournalMaxSeq()
	records, err := m.collectLocalConfig(key, deviceID)
	if err != nil {
		return 0, err
	}
	if err := m.pushRecords(client, records); err != nil {
		return 0, err
	}
	// Mark local tombstones as pushed.
	if _, err := m.st.DB().Exec(`UPDATE sync_tombstones SET pushed = 1 WHERE pushed = 0`); err != nil {
		return 0, err
	}
	pushed := len(records)
	usageCount, err := m.pushLocalAppend(client, deviceID)
	pushed += usageCount
	if err != nil {
		return pushed, err
	}
	_ = m.st.ClearJournalUpTo(seqBefore)
	return pushed, nil
}

func (m *Manager) pushRecords(client *apiClient, records []pushRecord) error {
	const batchSize = 100
	for start := 0; start < len(records); start += batchSize {
		end := start + batchSize
		if end > len(records) {
			end = len(records)
		}
		body := map[string]any{"p_records": records[start:end]}
		if _, err := client.rest("POST", "/rest/v1/rpc/keyroute_push_records", nil, body, ""); err != nil {
			return err
		}
	}
	return nil
}

func effectiveTS(ts, fallback string) string {
	if strings.TrimSpace(ts) != "" {
		return normalizeTime(ts)
	}
	if strings.TrimSpace(fallback) != "" {
		return normalizeTime(fallback)
	}
	return nowStored()
}

func (m *Manager) collectLocalConfig(key []byte, deviceID string) ([]pushRecord, error) {
	db := m.st.DB()
	out := []pushRecord{}

	// Settings (non-device configuration only).
	rows, err := db.Query(`SELECT key, value, COALESCE(updated_at, '') FROM settings WHERE key NOT LIKE 'sync\_%' ESCAPE '\'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var p SettingPayload
		if err := rows.Scan(&p.Key, &p.Value, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		k = p.Key
		if !isSyncableSetting(k) {
			continue
		}
		// Device-local settings such as the port and sync credentials are not
		// uploaded.
		out = append(out, pushRecord{Collection: cSetting, RecordID: k, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, ""), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Providers.
	rows, err = db.Query(`SELECT sync_id, name, protocol, base_url, key_ref, account, tag, manual_retry, enabled, notes, created_at, updated_at FROM providers WHERE sync_id <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, keyRef string
		var p ProviderPayload
		var manual, enabled int
		if err := rows.Scan(&id, &p.Name, &p.Protocol, &p.BaseURL, &keyRef, &p.Account, &p.Tag, &manual, &enabled, &p.Notes, &p.CreatedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p.ManualRetry = manual != 0
		p.Enabled = enabled != 0
		p.HasKey = keyRef != ""
		if keyRef != "" && m.secrets != nil {
			if plain, err := m.secrets.Get(keyRef); err == nil && plain != "" {
				sealed, err := sealString(key, plain)
				if err != nil {
					rows.Close()
					return nil, sealErr("provider API key", err)
				}
				p.APIKeySealed = sealed
			}
		}
		out = append(out, pushRecord{Collection: cProvider, RecordID: id, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, p.CreatedAt), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// API keys.
	rows, err = db.Query(`SELECT sync_id, name, prefix, key_ref, enabled, created_at, last_used_at, COALESCE(updated_at, '') FROM api_keys WHERE sync_id <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, keyRef string
		var p APIKeyPayload
		var enabled int
		if err := rows.Scan(&id, &p.Name, &p.Prefix, &keyRef, &enabled, &p.CreatedAt, &p.LastUsedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p.Enabled = enabled != 0
		p.HasKey = keyRef != ""
		if keyRef != "" && m.secrets != nil {
			if plain, err := m.secrets.Get(keyRef); err == nil && plain != "" {
				sealed, err := sealString(key, plain)
				if err != nil {
					rows.Close()
					return nil, sealErr("local API key", err)
				}
				p.KeySealed = sealed
			}
		}
		out = append(out, pushRecord{Collection: cAPIKey, RecordID: id, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, p.CreatedAt), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Models (provider mapped to sync id).
	rows, err = db.Query(`SELECT m.sync_id, COALESCE(p.sync_id, ''), m.upstream_model_id, m.display_name, m.enabled, m.sort_order,
		m.supports_vision, m.supports_thinking, m.supports_tools, m.thinking_level,
		m.context_limit, m.output_limit, m.input_price, m.output_price, m.cache_read_price, m.cache_write_price,
		m.currency, m.metadata_source, m.manual_retry, m.auto_disabled_at, m.auto_disable_reason, m.created_at, m.updated_at
		FROM models m LEFT JOIN providers p ON p.id = m.provider_id WHERE m.sync_id <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var p ModelPayload
		var enabled, vision, thinking, tools, manual int
		if err := rows.Scan(&id, &p.ProviderSyncID, &p.UpstreamModelID, &p.DisplayName, &enabled, &p.SortOrder,
			&vision, &thinking, &tools, &p.ThinkingLevel,
			&p.ContextLimit, &p.OutputLimit, &p.InputPrice, &p.OutputPrice, &p.CacheReadPrice, &p.CacheWritePrice,
			&p.Currency, &p.MetadataSource, &manual, &p.AutoDisabledAt, &p.AutoDisableReason, &p.CreatedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p.Enabled, p.SupportsVision, p.SupportsThinking, p.SupportsTools, p.ManualRetry = enabled != 0, vision != 0, thinking != 0, tools != 0, manual != 0
		if p.ProviderSyncID == "" {
			continue
		}
		out = append(out, pushRecord{Collection: cModel, RecordID: id, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, p.CreatedAt), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Credits.
	rows, err = db.Query(`SELECT c.sync_id, COALESCE(p.sync_id, ''), c.amount, c.currency, c.note, c.created_at, COALESCE(c.updated_at, '')
		FROM provider_credits c LEFT JOIN providers p ON p.id = c.provider_id WHERE c.sync_id <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var p CreditPayload
		if err := rows.Scan(&id, &p.ProviderSyncID, &p.Amount, &p.Currency, &p.Note, &p.CreatedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if p.ProviderSyncID == "" {
			continue
		}
		out = append(out, pushRecord{Collection: cCredit, RecordID: id, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, p.CreatedAt), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Projects.
	rows, err = db.Query(`SELECT pr.sync_id, pr.name, pr.folder, COALESCE(k.sync_id, ''), pr.default_model, pr.model_ids, pr.created_at, pr.updated_at
		FROM projects pr LEFT JOIN api_keys k ON k.id = pr.api_key_id WHERE pr.sync_id <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, rawIDs string
		var p ProjectPayload
		if err := rows.Scan(&id, &p.Name, &p.Folder, &p.APIKeySyncID, &p.DefaultModel, &rawIDs, &p.CreatedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal([]byte(rawIDs), &p.ModelIDs)
		if p.ModelIDs == nil {
			p.ModelIDs = []string{}
		}
		out = append(out, pushRecord{Collection: cProject, RecordID: id, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, p.CreatedAt), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Notifications.
	rows, err = db.Query(`SELECT n.sync_id, n.kind, n.severity, n.title, n.message, COALESCE(p.sync_id, ''), COALESCE(m.sync_id, ''), n.read, n.created_at, COALESCE(n.updated_at, '')
		FROM notifications n LEFT JOIN providers p ON p.id = n.provider_id LEFT JOIN models m ON m.id = n.model_id WHERE n.sync_id <> ''`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		var p NotificationPayload
		var read int
		if err := rows.Scan(&id, &p.Kind, &p.Severity, &p.Title, &p.Message, &p.ProviderSyncID, &p.ModelSyncID, &read, &p.CreatedAt, &p.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p.Read = read != 0
		out = append(out, pushRecord{Collection: cNotification, RecordID: id, Payload: p, UpdatedAt: effectiveTS(p.UpdatedAt, p.CreatedAt), OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	// Config tombstones.
	rows, err = db.Query(`SELECT collection, record_id, updated_at FROM sync_tombstones WHERE pushed = 0`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var coll, id, ts string
		if err := rows.Scan(&coll, &id, &ts); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, pushRecord{Collection: coll, RecordID: id, Payload: map[string]any{}, UpdatedAt: effectiveTS(ts, ""), Deleted: true, OriginDevice: deviceID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	return out, nil
}

func (m *Manager) pushLocalAppend(client *apiClient, deviceID string) (int, error) {
	db := m.st.DB()
	const batchSize = 200
	total := 0

	// Usage events.
	for {
		rows, err := db.Query(`SELECT u.id, u.sync_id, u.request_id, COALESCE(p.sync_id, ''), COALESCE(mo.sync_id, ''), COALESCE(k.sync_id, ''),
			u.requested_model, u.endpoint, u.stream, u.prompt_tokens, u.completion_tokens, u.cache_read_tokens, u.cache_write_tokens,
			u.reasoning_tokens, u.total_tokens, u.user_messages, u.assistant_messages, u.system_messages, u.tool_calls,
			u.cost_estimate, u.currency, u.status, u.error_code, u.error_message, u.stream_error, u.aborted, u.cache_savings,
			u.api_key_name, u.duration_ms, u.created_at, u.device_id, u.device_name, u.session_id
			FROM usage_events u
			LEFT JOIN providers p ON p.id = u.provider_id
			LEFT JOIN models mo ON mo.id = u.model_id
			LEFT JOIN api_keys k ON k.id = u.api_key_id
			WHERE u.synced_at = '' ORDER BY u.id ASC LIMIT ?`, batchSize)
		if err != nil {
			return total, err
		}
		var records []pushRecord
		var ids []int64
		for rows.Next() {
			var rowID int64
			var sid string
			var p UsagePayload
			var stream, aborted int
			if err := rows.Scan(&rowID, &sid, &p.RequestID, &p.ProviderSyncID, &p.ModelSyncID, &p.APIKeySyncID,
				&p.RequestedModel, &p.Endpoint, &stream, &p.PromptTokens, &p.CompletionTokens, &p.CacheReadTokens, &p.CacheWriteTokens,
				&p.ReasoningTokens, &p.TotalTokens, &p.UserMessages, &p.AssistantMessages, &p.SystemMessages, &p.ToolCalls,
				&p.CostEstimate, &p.Currency, &p.Status, &p.ErrorCode, &p.ErrorMessage, &p.StreamError, &aborted, &p.CacheSavings,
				&p.APIKeyName, &p.DurationMS, &p.CreatedAt, &p.DeviceID, &p.DeviceName, &p.SessionID); err != nil {
				rows.Close()
				return total, err
			}
			p.Stream, p.Aborted = stream != 0, aborted != 0
			if p.DeviceID == "" {
				p.DeviceID = deviceID
			}
			ids = append(ids, rowID)
			records = append(records, pushRecord{Collection: cUsageEvent, RecordID: sid, Payload: p, UpdatedAt: effectiveTS(p.CreatedAt, ""), OriginDevice: deviceID})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, err
		}
		rows.Close()
		if len(records) == 0 {
			break
		}
		if err := m.pushRecords(client, records); err != nil {
			return total, err
		}
		if err := markSynced(db, "usage_events", ids); err != nil {
			return total, err
		}
		total += len(records)
		if len(records) < batchSize {
			break
		}
	}

	// Request logs.
	for {
		rows, err := db.Query(`SELECT l.id, l.sync_id, l.request_id, COALESCE(p.sync_id, ''), COALESCE(mo.sync_id, ''), COALESCE(k.sync_id, ''),
			l.requested_model, l.endpoint, l.stream, l.prompt_tokens, l.completion_tokens, l.cache_read_tokens, l.cache_write_tokens,
			l.reasoning_tokens, l.total_tokens, l.user_messages, l.assistant_messages, l.system_messages, l.tool_calls,
			l.cost_estimate, l.currency, l.status, l.error_code, l.error_message, l.stream_error, l.aborted, l.cache_savings,
			l.api_key_name, l.duration_ms, l.created_at, l.device_id, l.device_name, l.session_id
			FROM request_logs l
			LEFT JOIN providers p ON p.id = l.provider_id
			LEFT JOIN models mo ON mo.id = l.model_id
			LEFT JOIN api_keys k ON k.id = l.api_key_id
			WHERE l.synced_at = '' ORDER BY l.id ASC LIMIT ?`, batchSize)
		if err != nil {
			return total, err
		}
		var records []pushRecord
		var ids []int64
		for rows.Next() {
			var rowID int64
			var sid string
			var p UsagePayload
			var stream, aborted int
			if err := rows.Scan(&rowID, &sid, &p.RequestID, &p.ProviderSyncID, &p.ModelSyncID, &p.APIKeySyncID,
				&p.RequestedModel, &p.Endpoint, &stream, &p.PromptTokens, &p.CompletionTokens, &p.CacheReadTokens, &p.CacheWriteTokens,
				&p.ReasoningTokens, &p.TotalTokens, &p.UserMessages, &p.AssistantMessages, &p.SystemMessages, &p.ToolCalls,
				&p.CostEstimate, &p.Currency, &p.Status, &p.ErrorCode, &p.ErrorMessage, &p.StreamError, &aborted, &p.CacheSavings,
				&p.APIKeyName, &p.DurationMS, &p.CreatedAt, &p.DeviceID, &p.DeviceName, &p.SessionID); err != nil {
				rows.Close()
				return total, err
			}
			p.Stream, p.Aborted = stream != 0, aborted != 0
			if p.DeviceID == "" {
				p.DeviceID = deviceID
			}
			ids = append(ids, rowID)
			records = append(records, pushRecord{Collection: cRequestLog, RecordID: sid, Payload: p, UpdatedAt: effectiveTS(p.CreatedAt, ""), OriginDevice: deviceID})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, err
		}
		rows.Close()
		if len(records) == 0 {
			break
		}
		if err := m.pushRecords(client, records); err != nil {
			return total, err
		}
		if err := markSynced(db, "request_logs", ids); err != nil {
			return total, err
		}
		total += len(records)
		if len(records) < batchSize {
			break
		}
	}

	// Routing attempts.
	for {
		rows, err := db.Query(`SELECT a.id, a.sync_id, a.request_id, a.attempt_index, COALESCE(p.sync_id, ''), COALESCE(mo.sync_id, ''),
			a.status, a.http_status, a.error, a.action, a.error_kind, a.wait_ms, a.duration_ms, a.created_at, a.device_id, a.device_name, a.session_id
			FROM routing_attempts a
			LEFT JOIN providers p ON p.id = a.provider_id
			LEFT JOIN models mo ON mo.id = a.model_id
			WHERE a.synced_at = '' ORDER BY a.id ASC LIMIT ?`, batchSize)
		if err != nil {
			return total, err
		}
		var records []pushRecord
		var ids []int64
		for rows.Next() {
			var rowID int64
			var sid string
			var p RoutingAttemptPayload
			if err := rows.Scan(&rowID, &sid, &p.RequestID, &p.AttemptIndex, &p.ProviderSyncID, &p.ModelSyncID,
				&p.Status, &p.HTTPStatus, &p.Error, &p.Action, &p.ErrorKind, &p.WaitMS, &p.DurationMS, &p.CreatedAt,
				&p.DeviceID, &p.DeviceName, &p.SessionID); err != nil {
				rows.Close()
				return total, err
			}
			if p.DeviceID == "" {
				p.DeviceID = deviceID
			}
			ids = append(ids, rowID)
			records = append(records, pushRecord{Collection: cRoutingAttempt, RecordID: sid, Payload: p, UpdatedAt: effectiveTS(p.CreatedAt, ""), OriginDevice: deviceID})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return total, err
		}
		rows.Close()
		if len(records) == 0 {
			break
		}
		if err := m.pushRecords(client, records); err != nil {
			return total, err
		}
		if err := markSynced(db, "routing_attempts", ids); err != nil {
			return total, err
		}
		total += len(records)
		if len(records) < batchSize {
			break
		}
	}
	return total, nil
}

func markSynced(db *sql.DB, table string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	ts := nowStored()
	// Chunk ids to stay below SQLite's variable limit.
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		end := start + chunk
		if end > len(ids) {
			end = len(ids)
		}
		part := ids[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, 0, len(part)+1)
		args = append(args, ts)
		for _, id := range part {
			args = append(args, id)
		}
		if _, err := db.Exec(fmt.Sprintf(`UPDATE %s SET synced_at = ? WHERE id IN (%s)`, table, placeholders), args...); err != nil {
			return err
		}
	}
	return nil
}

// ensure store import is used for DeviceUsage types elsewhere in package.
var _ = store.NewUUID
var _ = time.RFC3339
