package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

// SyncContext identifies the current PC and active sync session for records
// created locally. It is stamped onto usage events, logs and routing attempts.
type SyncContext struct {
	DeviceID   string
	DeviceName string
	SessionID  string
}

// NewUUID returns a random RFC 4122 version 4 UUID string.
func NewUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "00000000-0000-4000-8000-000000000000"
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]))
}

// syncCtx is guarded by syncCtxMu so request handlers can stamp records while
// the sync manager changes sessions.
var (
	syncCtxMu sync.RWMutex
)

func (s *Store) syncContext() SyncContext {
	syncCtxMu.RLock()
	defer syncCtxMu.RUnlock()
	return s.syncCtx
}

// SetSyncContext updates the device/session stamp used for new local records.
func (s *Store) SetSyncContext(ctx SyncContext) {
	syncCtxMu.Lock()
	s.syncCtx = ctx
	syncCtxMu.Unlock()
}

// GetSyncContext returns the current device/session stamp.
func (s *Store) GetSyncContext() SyncContext {
	return s.syncContext()
}

// GetSyncMeta reads an internal sync state value.
func (s *Store) GetSyncMeta(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM sync_meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetSyncMeta upserts an internal sync state value.
func (s *Store) SetSyncMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO sync_meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// RecordTombstone records a local delete for sync propagation. The tombstone
// keeps the last known updated_at so newer remote edits can win on merge.
func (s *Store) RecordTombstone(collection, recordID, updatedAt string) error {
	if recordID == "" {
		return nil
	}
	if updatedAt == "" {
		updatedAt = now()
	}
	_, err := s.db.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed)
		VALUES(?, ?, ?, 0)
		ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`,
		collection, recordID, updatedAt)
	return err
}

// LocalStoreTombstone records a tombstone that came from the remote so it is
// not pushed back to Supabase.
func (s *Store) LocalStoreTombstone(collection, recordID, updatedAt string) error {
	if recordID == "" {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed)
		VALUES(?, ?, ?, 1)
		ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 1`,
		collection, recordID, updatedAt)
	return err
}

// JournalCount returns how many local mutations have been queued for sync.
func (s *Store) JournalCount() int {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sync_journal`).Scan(&n)
	return n
}

// JournalMaxSeq returns the highest journal sequence currently queued.
func (s *Store) JournalMaxSeq() int64 {
	var n int64
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM sync_journal`).Scan(&n)
	return n
}

// ClearJournalUpTo removes queued journal entries that have been synced.
func (s *Store) ClearJournalUpTo(seq int64) error {
	if seq <= 0 {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM sync_journal WHERE seq <= ?`, seq)
	return err
}

// SyncPendingCount estimates how many local changes are waiting to sync:
// journal entries, unpushed tombstones and unsynced append-only records.
func (s *Store) SyncPendingCount() int {
	var journal, tombstones, usage, logs, attempts int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sync_journal`).Scan(&journal)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM sync_tombstones WHERE pushed = 0`).Scan(&tombstones)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM usage_events WHERE synced_at = ''`).Scan(&usage)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM request_logs WHERE synced_at = ''`).Scan(&logs)
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM routing_attempts WHERE synced_at = ''`).Scan(&attempts)
	return journal + tombstones + usage + logs + attempts
}

// DeviceUsage aggregates usage for one PC (and optionally one session).
type DeviceUsage struct {
	DeviceID         string  `json:"deviceId"`
	DeviceName       string  `json:"deviceName"`
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	CostEstimate     float64 `json:"costEstimate"`
}

// UsageByDevice returns token usage grouped by originating PC. Pass an empty
// sessionID for lifetime totals or a session ID to isolate one sync session.
func (s *Store) UsageByDevice(sessionID string) ([]DeviceUsage, error) {
	q := `SELECT COALESCE(device_id, ''), COALESCE(MAX(device_name), ''),
		COUNT(*), COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0),
		COALESCE(SUM(total_tokens), 0), COALESCE(SUM(cost_estimate), 0)
		FROM usage_events`
	var args []any
	if sessionID != "" {
		q += ` WHERE session_id = ?`
		args = append(args, sessionID)
	}
	q += ` GROUP BY COALESCE(device_id, '') ORDER BY SUM(total_tokens) DESC, device_id ASC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeviceUsage{}
	for rows.Next() {
		var d DeviceUsage
		if err := rows.Scan(&d.DeviceID, &d.DeviceName, &d.Requests, &d.PromptTokens, &d.CompletionTokens, &d.TotalTokens, &d.CostEstimate); err != nil {
			return nil, err
		}
		if d.DeviceName == "" {
			if d.DeviceID == "" {
				d.DeviceName = "Unknown / imported"
			} else {
				d.DeviceName = d.DeviceID
			}
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
