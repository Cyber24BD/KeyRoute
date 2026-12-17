package store

import (
	"fmt"
	"sort"
	"strings"
)

// CleanupSelection chooses data sections to delete in the Cleaning screen.
// Providers imply their child models and credits because those rows cannot
// exist without a provider.
type CleanupSelection struct {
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

// AllCleanupSections selects every cleanable section (except sync account
// credentials, which are only removed by FactoryReset).
func AllCleanupSections() CleanupSelection {
	return CleanupSelection{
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
func (s CleanupSelection) Any() bool {
	return s.Providers || s.Models || s.Credits || s.APIKeys || s.Projects ||
		s.Settings || s.Usage || s.Logs || s.Attempts || s.Notifications
}

// Keys returns selected section keys in a stable order.
func (s CleanupSelection) Keys() []string {
	out := make([]string, 0, 10)
	add := func(on bool, key string) {
		if on {
			out = append(out, key)
		}
	}
	add(s.Providers, "providers")
	add(s.Models, "models")
	add(s.Credits, "credits")
	add(s.APIKeys, "apiKeys")
	add(s.Projects, "projects")
	add(s.Settings, "settings")
	add(s.Usage, "usage")
	add(s.Logs, "logs")
	add(s.Attempts, "attempts")
	add(s.Notifications, "notifications")
	return out
}

// CleanupCounts is the number of records in each cleanable section.
type CleanupCounts struct {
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

// Total returns the sum of all section counts.
func (c CleanupCounts) Total() int {
	return c.Providers + c.Models + c.Credits + c.APIKeys + c.Projects +
		c.Settings + c.Usage + c.Logs + c.Attempts + c.Notifications
}

// CleanupResult reports what was removed by a cleanup operation.
type CleanupResult struct {
	Deleted    CleanupCounts `json:"deleted"`
	SecretRefs []string      `json:"-"`
	Warnings   []string      `json:"warnings,omitempty"`
}

// CleanupCounts returns the current number of records in each section.
func (s *Store) CleanupCounts() (CleanupCounts, error) {
	var c CleanupCounts
	queries := []struct {
		query string
		dst   *int
	}{
		{`SELECT COUNT(*) FROM providers`, &c.Providers},
		{`SELECT COUNT(*) FROM models`, &c.Models},
		{`SELECT COUNT(*) FROM provider_credits`, &c.Credits},
		{`SELECT COUNT(*) FROM api_keys`, &c.APIKeys},
		{`SELECT COUNT(*) FROM projects`, &c.Projects},
		{`SELECT COUNT(*) FROM settings WHERE key NOT LIKE 'sync\_%' ESCAPE '\' AND key <> 'port'`, &c.Settings},
		{`SELECT COUNT(*) FROM usage_events`, &c.Usage},
		{`SELECT COUNT(*) FROM request_logs`, &c.Logs},
		{`SELECT COUNT(*) FROM routing_attempts`, &c.Attempts},
		{`SELECT COUNT(*) FROM notifications`, &c.Notifications},
	}
	for _, q := range queries {
		if err := s.db.QueryRow(q.query).Scan(q.dst); err != nil {
			return CleanupCounts{}, err
		}
	}
	return c, nil
}

// Compact reclaims free pages left behind by large deletes.
func (s *Store) Compact() error {
	_, err := s.db.Exec(`VACUUM`)
	return err
}

// Cleanup deletes the selected data sections atomically and records sync
// tombstones so connected PCs remove the same rows on their next sync.
func (s *Store) Cleanup(sel CleanupSelection) (CleanupResult, error) {
	var res CleanupResult
	if !sel.Any() {
		return res, fmt.Errorf("select at least one section to delete")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	ts := now()
	refs := map[string]bool{}
	addRefs := func(query string) error {
		rows, err := tx.Query(query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ref string
			if err := rows.Scan(&ref); err != nil {
				return err
			}
			ref = strings.TrimSpace(ref)
			if ref != "" {
				refs[ref] = true
			}
		}
		return rows.Err()
	}
	execCount := func(query string, args ...any) (int, error) {
		r, err := tx.Exec(query, args...)
		if err != nil {
			return 0, err
		}
		n, _ := r.RowsAffected()
		return int(n), nil
	}
	tombstoneTable := func(table, collection string) error {
		_, err := tx.Exec(fmt.Sprintf(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed)
			SELECT ?, sync_id, ?, 0 FROM %s WHERE sync_id <> ''
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`,
			table), collection, ts)
		return err
	}

	if sel.Providers || sel.Models {
		if err := tombstoneTable("models", "model"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM models`)
		if err != nil {
			return res, err
		}
		res.Deleted.Models = n
	}
	if sel.Providers || sel.Credits {
		if err := tombstoneTable("provider_credits", "credit"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM provider_credits`)
		if err != nil {
			return res, err
		}
		res.Deleted.Credits = n
	}
	if sel.Providers {
		if err := addRefs(`SELECT key_ref FROM providers WHERE key_ref <> ''`); err != nil {
			return res, err
		}
		if err := tombstoneTable("providers", "provider"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM providers`)
		if err != nil {
			return res, err
		}
		res.Deleted.Providers = n
	}
	if sel.APIKeys {
		if err := addRefs(`SELECT key_ref FROM api_keys WHERE key_ref <> ''`); err != nil {
			return res, err
		}
		if !sel.Projects {
			// Detach projects from the deleted local keys so OpenCode configs
			// no longer point at a missing key.
			if _, err := tx.Exec(`UPDATE projects SET api_key_id = NULL, updated_at = ? WHERE api_key_id IS NOT NULL`, ts); err != nil {
				return res, err
			}
		}
		if err := tombstoneTable("api_keys", "api_key"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM api_keys`)
		if err != nil {
			return res, err
		}
		res.Deleted.APIKeys = n
	}
	if sel.Projects {
		if err := tombstoneTable("projects", "project"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM projects`)
		if err != nil {
			return res, err
		}
		res.Deleted.Projects = n
	}
	if sel.Notifications {
		if err := tombstoneTable("notifications", "notification"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM notifications`)
		if err != nil {
			return res, err
		}
		res.Deleted.Notifications = n
	}
	if sel.Usage {
		if err := tombstoneTable("usage_events", "usage_event"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM usage_events`)
		if err != nil {
			return res, err
		}
		res.Deleted.Usage = n
	}
	if sel.Logs {
		if err := tombstoneTable("request_logs", "request_log"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM request_logs`)
		if err != nil {
			return res, err
		}
		res.Deleted.Logs = n
	}
	if sel.Attempts {
		if err := tombstoneTable("routing_attempts", "routing_attempt"); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM routing_attempts`)
		if err != nil {
			return res, err
		}
		res.Deleted.Attempts = n
	}
	if sel.Settings {
		// Device-local sync credentials/device identity and the local port are
		// kept; preferences such as theme and auto mode reset to defaults and
		// propagate to other PCs as tombstones.
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed)
			SELECT 'setting', key, ?, 0 FROM settings
			WHERE key NOT LIKE 'sync\_%' ESCAPE '\' AND key <> 'port'
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, ts); err != nil {
			return res, err
		}
		n, err := execCount(`DELETE FROM settings WHERE key NOT LIKE 'sync\_%' ESCAPE '\' AND key <> 'port'`)
		if err != nil {
			return res, err
		}
		res.Deleted.Settings = n
	}

	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.SecretRefs = sortedKeys(refs)
	return res, nil
}

// FactoryReset wipes every local table including sync metadata and settings.
// Cloud sync must be disconnected by the caller first.
func (s *Store) FactoryReset() (CleanupResult, error) {
	var res CleanupResult
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer func() { _ = tx.Rollback() }()

	refs := map[string]bool{}
	collect := func(query string) error {
		rows, err := tx.Query(query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ref string
			if err := rows.Scan(&ref); err != nil {
				return err
			}
			ref = strings.TrimSpace(ref)
			if ref != "" {
				refs[ref] = true
			}
		}
		return rows.Err()
	}
	if err := collect(`SELECT key_ref FROM providers WHERE key_ref <> ''`); err != nil {
		return res, err
	}
	if err := collect(`SELECT key_ref FROM api_keys WHERE key_ref <> ''`); err != nil {
		return res, err
	}

	count := func(table, where string) (int, error) {
		q := `SELECT COUNT(*) FROM ` + table
		if where != "" {
			q += " WHERE " + where
		}
		var n int
		err := tx.QueryRow(q).Scan(&n)
		return n, err
	}
	type counted struct {
		table string
		where string
		dst   *int
	}
	sections := []counted{
		{"providers", "", &res.Deleted.Providers},
		{"models", "", &res.Deleted.Models},
		{"provider_credits", "", &res.Deleted.Credits},
		{"api_keys", "", &res.Deleted.APIKeys},
		{"projects", "", &res.Deleted.Projects},
		{"settings", "", &res.Deleted.Settings},
		{"usage_events", "", &res.Deleted.Usage},
		{"request_logs", "", &res.Deleted.Logs},
		{"routing_attempts", "", &res.Deleted.Attempts},
		{"notifications", "", &res.Deleted.Notifications},
	}
	for _, sec := range sections {
		n, err := count(sec.table, sec.where)
		if err != nil {
			return res, err
		}
		*sec.dst = n
	}

	for _, table := range []string{
		"usage_events", "request_logs", "routing_attempts", "notifications",
		"projects", "api_keys", "models", "provider_credits", "providers",
		"settings", "sync_tombstones", "sync_meta", "sync_journal", "sync_config_cache",
	} {
		if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
			return res, err
		}
	}
	// Reset AUTOINCREMENT counters so the fresh install starts from 1 again.
	_, _ = tx.Exec(`DELETE FROM sqlite_sequence`)

	if err := tx.Commit(); err != nil {
		return res, err
	}
	res.SecretRefs = sortedKeys(refs)
	return res, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
