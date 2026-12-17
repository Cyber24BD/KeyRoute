package store

import (
	"database/sql"
	"errors"
	"strconv"
	"time"
)

// ---------------------------------------------------------------------------
// Settings
// ---------------------------------------------------------------------------

// Settings is the typed view of the settings table.
type Settings struct {
	Port     int
	Theme    string
	AutoMode string
}

// Settings returns current settings with defaults applied.
func (s *Store) Settings() Settings {
	out := Settings{Port: 11435, Theme: "light", AutoMode: "fallback"}
	if v, ok, _ := s.GetSetting("port"); ok && v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 && p < 65536 {
			out.Port = p
		}
	}
	if v, ok, _ := s.GetSetting("theme"); ok && v != "" {
		out.Theme = v
	}
	if v, ok, _ := s.GetSetting("auto_mode"); ok && v != "" {
		out.AutoMode = v
	}
	return out
}

// GetSetting returns a raw setting value.
func (s *Store) GetSetting(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetSetting upserts a setting and bumps its sync timestamp.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings(key, value, updated_at) VALUES(?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, now())
	return err
}

// ---------------------------------------------------------------------------
// Providers
// ---------------------------------------------------------------------------

// Provider is a configured upstream AI provider.
type Provider struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	BaseURL   string `json:"baseUrl"`
	KeyRef    string `json:"-"`
	Account   string `json:"account"`
	Tag       string `json:"tag"`
	ManualRetry bool `json:"manualRetry"`
	Enabled   bool   `json:"enabled"`
	Notes     string `json:"notes"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	// Runtime-only fields populated by the app layer.
	HasKey        bool    `json:"hasKey"`
	ModelCount    int     `json:"modelCount"`
	CreditTotal   float64 `json:"creditTotal"`
	SpentEstimate float64 `json:"spentEstimate"`
}

const providerCols = `id, name, protocol, base_url, key_ref, account, tag, manual_retry, enabled, notes, created_at, updated_at`

func scanProvider(sc interface{ Scan(...any) error }) (Provider, error) {
	var p Provider
	var enabled, manualRetry int
	err := sc.Scan(&p.ID, &p.Name, &p.Protocol, &p.BaseURL, &p.KeyRef, &p.Account, &p.Tag, &manualRetry, &enabled, &p.Notes, &p.CreatedAt, &p.UpdatedAt)
	p.Enabled = enabled != 0
	p.ManualRetry = manualRetry != 0
	p.HasKey = p.KeyRef != ""
	return p, err
}

// ListProviders returns all providers ordered by name.
func (s *Store) ListProviders() ([]Provider, error) {
	rows, err := s.db.Query(`SELECT ` + providerCols + ` FROM providers ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Provider
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProvider fetches one provider by ID.
func (s *Store) GetProvider(id int64) (Provider, error) {
	p, err := scanProvider(s.db.QueryRow(`SELECT `+providerCols+` FROM providers WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Provider{}, ErrNotFound
	}
	return p, err
}

// CreateProvider inserts a provider and fills its ID and timestamps.
func (s *Store) CreateProvider(p *Provider) error {
	if p.Protocol == "" {
		p.Protocol = "openai"
	}
	ts := now()
	p.CreatedAt, p.UpdatedAt = ts, ts
	res, err := s.db.Exec(`INSERT INTO providers(name, protocol, base_url, key_ref, account, tag, manual_retry, enabled, notes, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, p.Protocol, p.BaseURL, p.KeyRef, p.Account, p.Tag, boolInt(p.ManualRetry), boolInt(p.Enabled), p.Notes, ts, ts)
	if err != nil {
		return err
	}
	p.ID, err = res.LastInsertId()
	return err
}

// UpdateProvider updates mutable provider fields.
func (s *Store) UpdateProvider(p *Provider) error {
	p.UpdatedAt = now()
	_, err := s.db.Exec(`UPDATE providers SET name=?, protocol=?, base_url=?, key_ref=?, account=?, tag=?, manual_retry=?, enabled=?, notes=?, updated_at=? WHERE id=?`,
		p.Name, p.Protocol, p.BaseURL, p.KeyRef, p.Account, p.Tag, boolInt(p.ManualRetry), boolInt(p.Enabled), p.Notes, p.UpdatedAt, p.ID)
	return err
}

// DeleteProvider removes a provider (cascading its models/credits) and records
// sync tombstones so the deletion propagates to other PCs.
func (s *Store) DeleteProvider(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	ts := now()
	var providerSync string
	if err := tx.QueryRow(`SELECT COALESCE(sync_id, '') FROM providers WHERE id = ?`, id).Scan(&providerSync); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if providerSync != "" {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('provider', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, providerSync, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	rows, err := tx.Query(`SELECT sync_id FROM models WHERE provider_id = ? AND sync_id <> ''`, id)
	if err == nil {
		var childIDs []string
		for rows.Next() {
			var sid string
			if scanErr := rows.Scan(&sid); scanErr == nil {
				childIDs = append(childIDs, sid)
			}
		}
		_ = rows.Close()
		for _, sid := range childIDs {
			if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('model', ?, ?, 0)
				ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, ts); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
	}
	rows, err = tx.Query(`SELECT sync_id FROM provider_credits WHERE provider_id = ? AND sync_id <> ''`, id)
	if err == nil {
		var childIDs []string
		for rows.Next() {
			var sid string
			if scanErr := rows.Scan(&sid); scanErr == nil {
				childIDs = append(childIDs, sid)
			}
		}
		_ = rows.Close()
		for _, sid := range childIDs {
			if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('credit', ?, ?, 0)
				ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, ts); err != nil {
				_ = tx.Rollback()
				return err
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM providers WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ---------------------------------------------------------------------------
// Credits
// ---------------------------------------------------------------------------

// Credit is a manual top-up for a provider.
type Credit struct {
	ID         int64   `json:"id"`
	ProviderID int64   `json:"providerId"`
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Note       string  `json:"note"`
	CreatedAt  string  `json:"createdAt"`
}

// AddCredit records a top-up.
func (s *Store) AddCredit(c *Credit) error {
	if c.Currency == "" {
		c.Currency = "USD"
	}
	c.CreatedAt = now()
	res, err := s.db.Exec(`INSERT INTO provider_credits(provider_id, amount, currency, note, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)`,
		c.ProviderID, c.Amount, c.Currency, c.Note, c.CreatedAt, c.CreatedAt)
	if err != nil {
		return err
	}
	c.ID, err = res.LastInsertId()
	return err
}

// ListCredits returns credits for a provider (or all when providerID is 0).
func (s *Store) ListCredits(providerID int64) ([]Credit, error) {
	q := `SELECT id, provider_id, amount, currency, note, created_at FROM provider_credits`
	var args []any
	if providerID > 0 {
		q += ` WHERE provider_id = ?`
		args = append(args, providerID)
	}
	q += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Credit
	for rows.Next() {
		var c Credit
		if err := rows.Scan(&c.ID, &c.ProviderID, &c.Amount, &c.Currency, &c.Note, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// DeleteCredit removes a credit entry and queues a sync tombstone.
func (s *Store) DeleteCredit(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var sid string
	if err := tx.QueryRow(`SELECT COALESCE(sync_id, '') FROM provider_credits WHERE id = ?`, id).Scan(&sid); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if sid != "" {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('credit', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, now()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM provider_credits WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// CreditTotals maps provider ID -> total credits added.
func (s *Store) CreditTotals() (map[int64]float64, error) {
	rows, err := s.db.Query(`SELECT provider_id, COALESCE(SUM(amount), 0) FROM provider_credits GROUP BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var total float64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, err
		}
		out[id] = total
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Models
// ---------------------------------------------------------------------------

// Model is a configured upstream model row.
type Model struct {
	ID              int64   `json:"id"`
	ProviderID      int64   `json:"providerId"`
	ProviderName    string  `json:"providerName"`
	ProviderProtocol string `json:"providerProtocol"`
	UpstreamModelID string  `json:"upstreamModelId"`
	DisplayName     string  `json:"displayName"`
	Enabled         bool    `json:"enabled"`
	SortOrder       int     `json:"sortOrder"`
	SupportsVision  bool    `json:"supportsVision"`
	SupportsThinking bool   `json:"supportsThinking"`
	SupportsTools   bool    `json:"supportsTools"`
	ThinkingLevel   string  `json:"thinkingLevel"`
	ContextLimit    int     `json:"contextLimit"`
	OutputLimit     int     `json:"outputLimit"`
	InputPrice      float64 `json:"inputPrice"`
	OutputPrice     float64 `json:"outputPrice"`
	CacheReadPrice  float64 `json:"cacheReadPrice"`
	CacheWritePrice float64 `json:"cacheWritePrice"`
	Currency        string  `json:"currency"`
	MetadataSource  string  `json:"metadataSource"`
	ManualRetry     bool    `json:"manualRetry"`
	AutoDisabledAt  string  `json:"autoDisabledAt"`
	AutoDisableReason string `json:"autoDisableReason"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

const modelSelect = `SELECT m.id, m.provider_id, COALESCE(p.name, ''), COALESCE(p.protocol, 'openai'),
	m.upstream_model_id, m.display_name, m.enabled, m.sort_order,
	m.supports_vision, m.supports_thinking, m.supports_tools, m.thinking_level,
	m.context_limit, m.output_limit, m.input_price, m.output_price, m.cache_read_price, m.cache_write_price,
	m.currency, m.metadata_source, m.manual_retry, m.auto_disabled_at, m.auto_disable_reason, m.created_at, m.updated_at
FROM models m LEFT JOIN providers p ON p.id = m.provider_id`

func scanModel(sc interface{ Scan(...any) error }) (Model, error) {
	var m Model
	var enabled, vision, thinking, tools, manualRetry int
	err := sc.Scan(&m.ID, &m.ProviderID, &m.ProviderName, &m.ProviderProtocol,
		&m.UpstreamModelID, &m.DisplayName, &enabled, &m.SortOrder,
		&vision, &thinking, &tools, &m.ThinkingLevel,
		&m.ContextLimit, &m.OutputLimit, &m.InputPrice, &m.OutputPrice, &m.CacheReadPrice, &m.CacheWritePrice,
		&m.Currency, &m.MetadataSource, &manualRetry, &m.AutoDisabledAt, &m.AutoDisableReason, &m.CreatedAt, &m.UpdatedAt)
	m.Enabled = enabled != 0
	m.SupportsVision = vision != 0
	m.SupportsThinking = thinking != 0
	m.SupportsTools = tools != 0
	m.ManualRetry = manualRetry != 0
	return m, err
}

// ListModels returns models. When providerID > 0 only that provider's models
// are returned. Results are ordered by the global routing/display priority.
func (s *Store) ListModels(providerID int64) ([]Model, error) {
	q := modelSelect
	var args []any
	if providerID > 0 {
		q += ` WHERE m.provider_id = ?`
		args = append(args, providerID)
	}
	q += ` ORDER BY m.sort_order ASC, m.id ASC`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Model
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetModel fetches one model by ID.
func (s *Store) GetModel(id int64) (Model, error) {
	m, err := scanModel(s.db.QueryRow(modelSelect+` WHERE m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Model{}, ErrNotFound
	}
	return m, err
}

// CreateModel inserts a model row and assigns sort_order to the end.
func (s *Store) CreateModel(m *Model) error {
	if m.Currency == "" {
		m.Currency = "USD"
	}
	if m.MetadataSource == "" {
		m.MetadataSource = "manual"
	}
	if m.SortOrder == 0 {
		var maxOrder int
		_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM models`).Scan(&maxOrder)
		m.SortOrder = maxOrder + 1
	}
	ts := now()
	m.CreatedAt, m.UpdatedAt = ts, ts
	res, err := s.db.Exec(`INSERT INTO models(
		provider_id, upstream_model_id, display_name, enabled, sort_order,
		supports_vision, supports_thinking, supports_tools, thinking_level,
		context_limit, output_limit, input_price, output_price, cache_read_price, cache_write_price,
		currency, metadata_source, manual_retry, auto_disabled_at, auto_disable_reason, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ProviderID, m.UpstreamModelID, m.DisplayName, boolInt(m.Enabled), m.SortOrder,
		boolInt(m.SupportsVision), boolInt(m.SupportsThinking), boolInt(m.SupportsTools), m.ThinkingLevel,
		m.ContextLimit, m.OutputLimit, m.InputPrice, m.OutputPrice, m.CacheReadPrice, m.CacheWritePrice,
		m.Currency, m.MetadataSource, boolInt(m.ManualRetry), m.AutoDisabledAt, m.AutoDisableReason, ts, ts)
	if err != nil {
		return err
	}
	m.ID, err = res.LastInsertId()
	return err
}

// UpsertModel inserts a discovered model if missing and returns it. Existing
// models are left untouched so user overrides are preserved.
func (s *Store) UpsertModel(m *Model) (Model, bool, error) {
	existing, err := s.getModelByUpstream(m.ProviderID, m.UpstreamModelID)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Model{}, false, err
	}
	if m.DisplayName == "" {
		m.DisplayName = m.UpstreamModelID
	}
	m.Enabled = true
	if err := s.CreateModel(m); err != nil {
		return Model{}, false, err
	}
	return *m, true, nil
}

func (s *Store) getModelByUpstream(providerID int64, upstreamID string) (Model, error) {
	m, err := scanModel(s.db.QueryRow(modelSelect+` WHERE m.provider_id = ? AND m.upstream_model_id = ?`, providerID, upstreamID))
	if errors.Is(err, sql.ErrNoRows) {
		return Model{}, ErrNotFound
	}
	return m, err
}

// UpdateModel saves all editable model settings. Enabling a model clears any
// auto-disable marker (the user is overriding the automatic state).
func (s *Store) UpdateModel(m *Model) error {
	if m.Enabled {
		m.AutoDisabledAt = ""
		m.AutoDisableReason = ""
	}
	m.UpdatedAt = now()
	_, err := s.db.Exec(`UPDATE models SET
		display_name=?, enabled=?, sort_order=?,
		supports_vision=?, supports_thinking=?, supports_tools=?, thinking_level=?,
		context_limit=?, output_limit=?, input_price=?, output_price=?, cache_read_price=?, cache_write_price=?,
		currency=?, metadata_source=?, manual_retry=?, auto_disabled_at=?, auto_disable_reason=?, updated_at=?
		WHERE id=?`,
		m.DisplayName, boolInt(m.Enabled), m.SortOrder,
		boolInt(m.SupportsVision), boolInt(m.SupportsThinking), boolInt(m.SupportsTools), m.ThinkingLevel,
		m.ContextLimit, m.OutputLimit, m.InputPrice, m.OutputPrice, m.CacheReadPrice, m.CacheWritePrice,
		m.Currency, m.MetadataSource, boolInt(m.ManualRetry), m.AutoDisabledAt, m.AutoDisableReason, m.UpdatedAt, m.ID)
	return err
}

// AutoDisableModel disables a model without altering its position/order and
// records when and why it was disabled.
func (s *Store) AutoDisableModel(id int64, reason string) error {
	ts := now()
	_, err := s.db.Exec(`UPDATE models SET enabled = 0, auto_disabled_at = ?, auto_disable_reason = ?, updated_at = ? WHERE id = ?`,
		ts, reason, ts, id)
	return err
}

// ReEnableModel re-enables a model and clears its auto-disable markers without
// altering its position/order.
func (s *Store) ReEnableModel(id int64) error {
	ts := now()
	_, err := s.db.Exec(`UPDATE models SET enabled = 1, auto_disabled_at = '', auto_disable_reason = '', updated_at = ? WHERE id = ?`,
		ts, id)
	return err
}

// AutoDisabledModels returns models that were automatically disabled because
// of quota/billing exhaustion, ordered by auto-disabled time (oldest first).
func (s *Store) AutoDisabledModels() ([]Model, error) {
	rows, err := s.db.Query(modelSelect+`
		WHERE m.auto_disabled_at != ''
		ORDER BY m.auto_disabled_at ASC, m.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Model
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteModel removes a model row and queues a sync tombstone.
func (s *Store) DeleteModel(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var sid string
	if err := tx.QueryRow(`SELECT COALESCE(sync_id, '') FROM models WHERE id = ?`, id).Scan(&sid); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if sid != "" {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('model', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, now()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM models WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ReorderModels assigns sort_order based on the given ordered IDs.
func (s *Store) ReorderModels(ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE models SET sort_order = ?, updated_at = ? WHERE id = ?`, i+1, now(), id); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// MoveModel moves a model to a 1-based global position. The model currently at
// that position and everything after it shifts down by one; moving up shifts
// the crossed models up by one. Out-of-range positions are clamped.
func (s *Store) MoveModel(id int64, position int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT id FROM models ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	var order []int64
	found := false
	for rows.Next() {
		var mid int64
		if err := rows.Scan(&mid); err != nil {
			_ = rows.Close()
			_ = tx.Rollback()
			return err
		}
		if mid == id {
			found = true
		}
		order = append(order, mid)
	}
	if err := rows.Close(); err != nil {
		_ = tx.Rollback()
		return err
	}
	if !found {
		_ = tx.Rollback()
		return ErrNotFound
	}
	if position < 1 {
		position = 1
	}
	if position > len(order) {
		position = len(order)
	}
	from := -1
	for i, mid := range order {
		if mid == id {
			from = i
			break
		}
	}
	moved := order[from]
	rest := make([]int64, 0, len(order)-1)
	rest = append(rest, order[:from]...)
	rest = append(rest, order[from+1:]...)
	target := position - 1
	final := make([]int64, 0, len(order))
	final = append(final, rest[:target]...)
	final = append(final, moved)
	final = append(final, rest[target:]...)

	ts := now()
	for i, mid := range final {
		if _, err := tx.Exec(`UPDATE models SET sort_order = ?, updated_at = ? WHERE id = ?`, i+1, ts, mid); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// EnabledRoutingModels returns enabled models of enabled providers in priority
// order. This is the candidate list for the virtual "auto" model.
func (s *Store) EnabledRoutingModels() ([]Model, error) {
	rows, err := s.db.Query(modelSelect+`
		WHERE m.enabled = 1 AND p.enabled = 1
		ORDER BY m.sort_order ASC, m.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Model
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ModelCounts maps provider ID -> model count.
func (s *Store) ModelCounts() (map[int64]int, error) {
	rows, err := s.db.Query(`SELECT provider_id, COUNT(*) FROM models GROUP BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("not found")

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// TouchTime is exported for repositories that need consistent timestamps.
func TouchTime() string { return time.Now().UTC().Format(time.RFC3339) }
