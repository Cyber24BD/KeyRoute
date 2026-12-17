package store

import (
	"fmt"
	"strings"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial schema",
		sql: `
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS providers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	protocol TEXT NOT NULL DEFAULT 'openai',
	base_url TEXT NOT NULL,
	key_ref TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS provider_credits (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
	amount REAL NOT NULL,
	currency TEXT NOT NULL DEFAULT 'USD',
	note TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS models (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
	upstream_model_id TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	sort_order INTEGER NOT NULL DEFAULT 0,
	supports_vision INTEGER NOT NULL DEFAULT 0,
	supports_thinking INTEGER NOT NULL DEFAULT 0,
	supports_tools INTEGER NOT NULL DEFAULT 1,
	thinking_level TEXT NOT NULL DEFAULT '',
	context_limit INTEGER NOT NULL DEFAULT 0,
	output_limit INTEGER NOT NULL DEFAULT 0,
	input_price REAL NOT NULL DEFAULT 0,
	output_price REAL NOT NULL DEFAULT 0,
	cache_read_price REAL NOT NULL DEFAULT 0,
	cache_write_price REAL NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'USD',
	metadata_source TEXT NOT NULL DEFAULT 'manual',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(provider_id, upstream_model_id)
);

CREATE INDEX IF NOT EXISTS idx_models_provider ON models(provider_id, sort_order);

CREATE TABLE IF NOT EXISTS usage_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	request_id TEXT NOT NULL,
	provider_id INTEGER,
	model_id INTEGER,
	requested_model TEXT NOT NULL DEFAULT '',
	endpoint TEXT NOT NULL DEFAULT '',
	stream INTEGER NOT NULL DEFAULT 0,
	prompt_tokens INTEGER NOT NULL DEFAULT 0,
	completion_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens INTEGER NOT NULL DEFAULT 0,
	cache_write_tokens INTEGER NOT NULL DEFAULT 0,
	reasoning_tokens INTEGER NOT NULL DEFAULT 0,
	total_tokens INTEGER NOT NULL DEFAULT 0,
	user_messages INTEGER NOT NULL DEFAULT 0,
	assistant_messages INTEGER NOT NULL DEFAULT 0,
	system_messages INTEGER NOT NULL DEFAULT 0,
	tool_calls INTEGER NOT NULL DEFAULT 0,
	cost_estimate REAL NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'USD',
	status TEXT NOT NULL DEFAULT '',
	error_code TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_usage_created ON usage_events(created_at);
CREATE INDEX IF NOT EXISTS idx_usage_provider ON usage_events(provider_id);

CREATE TABLE IF NOT EXISTS routing_attempts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	request_id TEXT NOT NULL,
	attempt_index INTEGER NOT NULL,
	provider_id INTEGER,
	model_id INTEGER,
	status TEXT NOT NULL DEFAULT '',
	http_status INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_attempts_request ON routing_attempts(request_id);
`,
	},
	{
		version: 2,
		name:    "pre-first-token stream errors",
		sql: `
ALTER TABLE usage_events ADD COLUMN stream_error TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_events ADD COLUMN aborted INTEGER NOT NULL DEFAULT 0;
`,
	},
	{
		version: 3,
		name:    "cache savings",
		sql: `
ALTER TABLE usage_events ADD COLUMN cache_savings REAL NOT NULL DEFAULT 0;
`,
	},
	{
		version: 4,
		name:    "provider account and tag",
		sql: `
ALTER TABLE providers ADD COLUMN account TEXT NOT NULL DEFAULT '';
ALTER TABLE providers ADD COLUMN tag TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 5,
		name:    "retry policy, notifications, manual retry flags",
		sql: `
ALTER TABLE routing_attempts ADD COLUMN action TEXT NOT NULL DEFAULT '';
ALTER TABLE routing_attempts ADD COLUMN error_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE routing_attempts ADD COLUMN wait_ms INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS notifications (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT 'warning',
	title TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	provider_id INTEGER,
	model_id INTEGER,
	read INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_notifications_read ON notifications(read);

ALTER TABLE providers ADD COLUMN manual_retry INTEGER NOT NULL DEFAULT 0;
ALTER TABLE models ADD COLUMN manual_retry INTEGER NOT NULL DEFAULT 0;
`,
	},
	{
		version: 6,
		name:    "rolling request_logs table for cursor pagination",
		sql: `
CREATE TABLE IF NOT EXISTS request_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	request_id TEXT NOT NULL,
	provider_id INTEGER,
	model_id INTEGER,
	requested_model TEXT NOT NULL DEFAULT '',
	endpoint TEXT NOT NULL DEFAULT '',
	stream INTEGER NOT NULL DEFAULT 0,
	prompt_tokens INTEGER NOT NULL DEFAULT 0,
	completion_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_tokens INTEGER NOT NULL DEFAULT 0,
	cache_write_tokens INTEGER NOT NULL DEFAULT 0,
	reasoning_tokens INTEGER NOT NULL DEFAULT 0,
	total_tokens INTEGER NOT NULL DEFAULT 0,
	user_messages INTEGER NOT NULL DEFAULT 0,
	assistant_messages INTEGER NOT NULL DEFAULT 0,
	system_messages INTEGER NOT NULL DEFAULT 0,
	tool_calls INTEGER NOT NULL DEFAULT 0,
	cost_estimate REAL NOT NULL DEFAULT 0,
	currency TEXT NOT NULL DEFAULT 'USD',
	status TEXT NOT NULL DEFAULT '',
	error_code TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	stream_error TEXT NOT NULL DEFAULT '',
	aborted INTEGER NOT NULL DEFAULT 0,
	cache_savings REAL NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_request_logs_id ON request_logs(id DESC);

INSERT INTO request_logs(
	request_id, provider_id, model_id, requested_model, endpoint, stream,
	prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
	user_messages, assistant_messages, system_messages, tool_calls,
	cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings, duration_ms, created_at)
SELECT request_id, provider_id, model_id, requested_model, endpoint, stream,
	prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
	user_messages, assistant_messages, system_messages, tool_calls,
	cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings, duration_ms, created_at
FROM usage_events
ORDER BY id DESC
LIMIT 500;
`,
	},
	{
		version: 7,
		name:    "model auto-disable tracking",
		sql: `
ALTER TABLE models ADD COLUMN auto_disabled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE models ADD COLUMN auto_disable_reason TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 8,
		name:    "local api keys, projects and per-key attribution",
		sql: `
CREATE TABLE IF NOT EXISTS api_keys (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	prefix TEXT NOT NULL DEFAULT '',
	key_ref TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	last_used_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS projects (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	folder TEXT NOT NULL,
	api_key_id INTEGER,
	default_model TEXT NOT NULL DEFAULT 'auto',
	model_ids TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

ALTER TABLE usage_events ADD COLUMN api_key_id INTEGER;
ALTER TABLE usage_events ADD COLUMN api_key_name TEXT NOT NULL DEFAULT '';
ALTER TABLE request_logs ADD COLUMN api_key_id INTEGER;
ALTER TABLE request_logs ADD COLUMN api_key_name TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 9,
		name:    "repair false-negative tool capability detection",
		sql: `
UPDATE models SET supports_tools = 1
WHERE supports_tools = 0
	AND metadata_source = 'provider_metadata'
	AND LOWER(upstream_model_id) NOT LIKE '%embed%'
	AND LOWER(upstream_model_id) NOT LIKE '%rerank%'
	AND LOWER(upstream_model_id) NOT LIKE '%whisper%'
	AND LOWER(upstream_model_id) NOT LIKE '%tts-%'
	AND LOWER(upstream_model_id) NOT LIKE '%dall-e%'
	AND LOWER(upstream_model_id) NOT LIKE '%image%'
	AND LOWER(upstream_model_id) NOT LIKE '%moderation%'
	AND LOWER(upstream_model_id) NOT LIKE '%transcribe%'
	AND LOWER(upstream_model_id) NOT LIKE '%audio%';
`,
	},
}

// Migrate applies any pending migrations tracked via PRAGMA user_version.
func (s *Store) Migrate() error {
	var current int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&current); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion returns the current PRAGMA user_version.
func (s *Store) SchemaVersion() (int, error) {
	var v int
	// SQLite pragma names cannot be bound; the statement is constant.
	row := s.db.QueryRow(strings.TrimSpace(`PRAGMA user_version`))
	err := row.Scan(&v)
	return v, err
}
