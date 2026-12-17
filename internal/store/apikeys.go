package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// APIKey is a local API key used by clients (e.g. OpenCode) to call KeyRoute's
// OpenAI-compatible endpoint. The raw key is stored in the secrets manager;
// the database only keeps a reference and a display prefix.
type APIKey struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Prefix     string `json:"prefix"`
	KeyRef     string `json:"-"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt"`
	// Usage stats (populated on list).
	Requests         int64   `json:"requests"`
	TotalTokens      int64   `json:"totalTokens"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CostEstimate     float64 `json:"costEstimate"`
	ProjectCount     int     `json:"projectCount"`
}

const apiKeyCols = `id, name, prefix, key_ref, enabled, created_at, last_used_at`

func scanAPIKey(sc interface{ Scan(...any) error }) (APIKey, error) {
	var k APIKey
	var enabled int
	err := sc.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyRef, &enabled, &k.CreatedAt, &k.LastUsedAt)
	k.Enabled = enabled != 0
	return k, err
}

// CreateAPIKey inserts a key row and fills its ID.
func (s *Store) CreateAPIKey(k *APIKey) error {
	ts := now()
	k.CreatedAt = ts
	res, err := s.db.Exec(`INSERT INTO api_keys(name, prefix, key_ref, enabled, created_at, last_used_at, updated_at) VALUES(?, ?, ?, ?, ?, '', ?)`,
		k.Name, k.Prefix, k.KeyRef, boolInt(k.Enabled), ts, ts)
	if err != nil {
		return err
	}
	k.ID, err = res.LastInsertId()
	return err
}

// ListAPIKeys returns all keys newest first, enriched with usage stats.
func (s *Store) ListAPIKeys() ([]APIKey, error) {
	rows, err := s.db.Query(`SELECT k.id, k.name, k.prefix, k.key_ref, k.enabled, k.created_at, k.last_used_at,
		COALESCE(u.requests, 0), COALESCE(u.total_tokens, 0), COALESCE(u.prompt_tokens, 0),
		COALESCE(u.completion_tokens, 0), COALESCE(u.cost, 0), COALESCE(pr.project_count, 0)
		FROM api_keys k
		LEFT JOIN (
			SELECT api_key_id, COUNT(*) requests, SUM(total_tokens) total_tokens, SUM(prompt_tokens) prompt_tokens,
				SUM(completion_tokens) completion_tokens, SUM(cost_estimate) cost
			FROM usage_events WHERE api_key_id IS NOT NULL GROUP BY api_key_id
		) u ON u.api_key_id = k.id
		LEFT JOIN (
			SELECT api_key_id, COUNT(*) project_count FROM projects GROUP BY api_key_id
		) pr ON pr.api_key_id = k.id
		ORDER BY k.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		var enabled int
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyRef, &enabled, &k.CreatedAt, &k.LastUsedAt,
			&k.Requests, &k.TotalTokens, &k.PromptTokens, &k.CompletionTokens, &k.CostEstimate, &k.ProjectCount); err != nil {
			return nil, err
		}
		k.Enabled = enabled != 0
		out = append(out, k)
	}
	return out, rows.Err()
}

// GetAPIKey fetches one key by ID.
func (s *Store) GetAPIKey(id int64) (APIKey, error) {
	k, err := scanAPIKey(s.db.QueryRow(`SELECT `+apiKeyCols+` FROM api_keys WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return APIKey{}, ErrNotFound
	}
	return k, err
}

// EnabledAPIKeys returns all enabled keys (used for request authentication).
func (s *Store) EnabledAPIKeys() ([]APIKey, error) {
	rows, err := s.db.Query(`SELECT ` + apiKeyCols + ` FROM api_keys WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		k, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// TouchAPIKey records the last time a key was used.
func (s *Store) TouchAPIKey(id int64) error {
	_, err := s.db.Exec(`UPDATE api_keys SET last_used_at = ? WHERE id = ?`, now(), id)
	return err
}

// DeleteAPIKey removes a key record. Usage events and request logs keep their
// api_key_name snapshot so analytics survive key deletion.
func (s *Store) DeleteAPIKey(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var sid string
	if err := tx.QueryRow(`SELECT COALESCE(sync_id, '') FROM api_keys WHERE id = ?`, id).Scan(&sid); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	ts := now()
	if sid != "" {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('api_key', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, ts); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE projects SET api_key_id = NULL, updated_at = ? WHERE api_key_id = ?`, ts, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`DELETE FROM api_keys WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ---------------------------------------------------------------------------
// Projects (OpenCode opencode.json configs)
// ---------------------------------------------------------------------------

// Project is a folder configured with an opencode.json pointing at KeyRoute.
type Project struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	Folder         string   `json:"folder"`
	APIKeyID       int64    `json:"apiKeyId"`
	APIKeyName     string   `json:"apiKeyName"`
	DefaultModel   string   `json:"defaultModel"`
	ModelIDs       []string `json:"modelIds"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

// CreateProject inserts a project record.
func (s *Store) CreateProject(p *Project) error {
	ts := now()
	ids, _ := json.Marshal(p.ModelIDs)
	if p.ModelIDs == nil {
		ids = []byte("[]")
	}
	if p.DefaultModel == "" {
		p.DefaultModel = "auto"
	}
	var keyRef any
	if p.APIKeyID > 0 {
		keyRef = p.APIKeyID
	}
	res, err := s.db.Exec(`INSERT INTO projects(name, folder, api_key_id, default_model, model_ids, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`, p.Name, p.Folder, keyRef, p.DefaultModel, string(ids), ts, ts)
	if err != nil {
		return err
	}
	p.ID, err = res.LastInsertId()
	p.CreatedAt, p.UpdatedAt = ts, ts
	return err
}

// UpdateProject saves a project record.
func (s *Store) UpdateProject(p *Project) error {
	ts := now()
	ids, _ := json.Marshal(p.ModelIDs)
	if p.ModelIDs == nil {
		ids = []byte("[]")
	}
	var keyRef any
	if p.APIKeyID > 0 {
		keyRef = p.APIKeyID
	}
	p.UpdatedAt = ts
	_, err := s.db.Exec(`UPDATE projects SET name=?, folder=?, api_key_id=?, default_model=?, model_ids=?, updated_at=? WHERE id=?`,
		p.Name, p.Folder, keyRef, p.DefaultModel, string(ids), ts, p.ID)
	return err
}

// ListProjects returns all configured projects newest first.
func (s *Store) ListProjects() ([]Project, error) {
	rows, err := s.db.Query(`SELECT pr.id, pr.name, pr.folder, COALESCE(pr.api_key_id, 0), COALESCE(k.name, ''),
		pr.default_model, pr.model_ids, pr.created_at, pr.updated_at
		FROM projects pr LEFT JOIN api_keys k ON k.id = pr.api_key_id
		ORDER BY pr.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		var raw string
		if err := rows.Scan(&p.ID, &p.Name, &p.Folder, &p.APIKeyID, &p.APIKeyName, &p.DefaultModel, &raw, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(raw), &p.ModelIDs)
		if p.ModelIDs == nil {
			p.ModelIDs = []string{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProject fetches one project by ID.
func (s *Store) GetProject(id int64) (Project, error) {
	var p Project
	var raw string
	err := s.db.QueryRow(`SELECT pr.id, pr.name, pr.folder, COALESCE(pr.api_key_id, 0), COALESCE(k.name, ''),
		pr.default_model, pr.model_ids, pr.created_at, pr.updated_at
		FROM projects pr LEFT JOIN api_keys k ON k.id = pr.api_key_id WHERE pr.id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Folder, &p.APIKeyID, &p.APIKeyName, &p.DefaultModel, &raw, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	_ = json.Unmarshal([]byte(raw), &p.ModelIDs)
	if p.ModelIDs == nil {
		p.ModelIDs = []string{}
	}
	return p, nil
}

// DeleteProject removes a project record and queues a sync tombstone (the
// opencode.json file is left as-is).
func (s *Store) DeleteProject(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	var sid string
	if err := tx.QueryRow(`SELECT COALESCE(sync_id, '') FROM projects WHERE id = ?`, id).Scan(&sid); err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if sid != "" {
		if _, err := tx.Exec(`INSERT INTO sync_tombstones(collection, record_id, updated_at, pushed) VALUES('project', ?, ?, 0)
			ON CONFLICT(collection, record_id) DO UPDATE SET updated_at = excluded.updated_at, pushed = 0`, sid, now()); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM projects WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// APIKeyUsage is a per-key analytics row.
type APIKeyUsage struct {
	APIKeyID         int64   `json:"apiKeyId"`
	APIKeyName       string  `json:"apiKeyName"`
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	CacheReadTokens  int64   `json:"cacheReadTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	CostEstimate     float64 `json:"costEstimate"`
}

// UsageByAPIKey returns lifetime usage grouped by local API key.
func (s *Store) UsageByAPIKey() ([]APIKeyUsage, error) {
	rows, err := s.db.Query(`SELECT COALESCE(api_key_id, 0), api_key_name,
		COUNT(*), COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0),
		COALESCE(SUM(cache_read_tokens), 0), COALESCE(SUM(total_tokens), 0), COALESCE(SUM(cost_estimate), 0)
		FROM usage_events WHERE api_key_id IS NOT NULL
		GROUP BY api_key_id, api_key_name ORDER BY SUM(total_tokens) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKeyUsage
	for rows.Next() {
		var u APIKeyUsage
		if err := rows.Scan(&u.APIKeyID, &u.APIKeyName, &u.Requests, &u.PromptTokens, &u.CompletionTokens,
			&u.CacheReadTokens, &u.TotalTokens, &u.CostEstimate); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
