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
	{
		version: 10,
		name:    "supabase sync identity, tombstones, journal and usage attribution",
		sql: `
ALTER TABLE providers ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE models ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_credits ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_credits ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
ALTER TABLE api_keys ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE api_keys ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';

ALTER TABLE usage_events ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_events ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_events ADD COLUMN device_name TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_events ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_events ADD COLUMN synced_at TEXT NOT NULL DEFAULT '';

ALTER TABLE request_logs ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE request_logs ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
ALTER TABLE request_logs ADD COLUMN device_name TEXT NOT NULL DEFAULT '';
ALTER TABLE request_logs ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE request_logs ADD COLUMN synced_at TEXT NOT NULL DEFAULT '';

ALTER TABLE routing_attempts ADD COLUMN sync_id TEXT NOT NULL DEFAULT '';
ALTER TABLE routing_attempts ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
ALTER TABLE routing_attempts ADD COLUMN device_name TEXT NOT NULL DEFAULT '';
ALTER TABLE routing_attempts ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE routing_attempts ADD COLUMN synced_at TEXT NOT NULL DEFAULT '';

UPDATE settings SET updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE updated_at = '';
UPDATE providers SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE models SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE provider_credits SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE api_keys SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE projects SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE notifications SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';

UPDATE provider_credits SET updated_at = COALESCE(NULLIF(created_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) WHERE updated_at = '';
UPDATE api_keys SET updated_at = COALESCE(NULLIF(created_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) WHERE updated_at = '';
UPDATE notifications SET updated_at = COALESCE(NULLIF(created_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) WHERE updated_at = '';

UPDATE usage_events SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE request_logs SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';
UPDATE routing_attempts SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE sync_id = '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_providers_sync_id ON providers(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_models_sync_id ON models(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_credits_sync_id ON provider_credits(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_api_keys_sync_id ON api_keys(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_projects_sync_id ON projects(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_notifications_sync_id ON notifications(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_usage_sync_id ON usage_events(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_request_logs_sync_id ON request_logs(sync_id) WHERE sync_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_attempts_sync_id ON routing_attempts(sync_id) WHERE sync_id <> '';
CREATE INDEX IF NOT EXISTS idx_usage_pending_sync ON usage_events(synced_at);
CREATE INDEX IF NOT EXISTS idx_request_logs_pending_sync ON request_logs(synced_at);
CREATE INDEX IF NOT EXISTS idx_attempts_pending_sync ON routing_attempts(synced_at);

CREATE TABLE IF NOT EXISTS sync_tombstones (
	collection TEXT NOT NULL,
	record_id TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	pushed INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (collection, record_id)
);

CREATE TABLE IF NOT EXISTS sync_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_journal (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sync_config_cache (
	collection TEXT NOT NULL,
	record_id TEXT NOT NULL,
	hash TEXT NOT NULL,
	PRIMARY KEY (collection, record_id)
);

CREATE TRIGGER IF NOT EXISTS trg_providers_sync_id AFTER INSERT ON providers
WHEN NEW.sync_id = ''
BEGIN
	UPDATE providers SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE id = NEW.id;
END;
CREATE TRIGGER IF NOT EXISTS trg_models_sync_id AFTER INSERT ON models
WHEN NEW.sync_id = ''
BEGIN
	UPDATE models SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE id = NEW.id;
END;
CREATE TRIGGER IF NOT EXISTS trg_credits_sync_id AFTER INSERT ON provider_credits
BEGIN
	UPDATE provider_credits SET
		sync_id = CASE WHEN NEW.sync_id <> '' THEN NEW.sync_id ELSE lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) END,
		updated_at = CASE WHEN NEW.updated_at <> '' THEN NEW.updated_at ELSE COALESCE(NULLIF(NEW.created_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) END
	WHERE id = NEW.id AND (NEW.sync_id = '' OR NEW.updated_at = '');
END;
CREATE TRIGGER IF NOT EXISTS trg_api_keys_sync_id AFTER INSERT ON api_keys
BEGIN
	UPDATE api_keys SET
		sync_id = CASE WHEN NEW.sync_id <> '' THEN NEW.sync_id ELSE lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) END,
		updated_at = CASE WHEN NEW.updated_at <> '' THEN NEW.updated_at ELSE COALESCE(NULLIF(NEW.created_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) END
	WHERE id = NEW.id AND (NEW.sync_id = '' OR NEW.updated_at = '');
END;
CREATE TRIGGER IF NOT EXISTS trg_projects_sync_id AFTER INSERT ON projects
WHEN NEW.sync_id = ''
BEGIN
	UPDATE projects SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE id = NEW.id;
END;
CREATE TRIGGER IF NOT EXISTS trg_notifications_sync_id AFTER INSERT ON notifications
BEGIN
	UPDATE notifications SET
		sync_id = CASE WHEN NEW.sync_id <> '' THEN NEW.sync_id ELSE lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) END,
		updated_at = CASE WHEN NEW.updated_at <> '' THEN NEW.updated_at ELSE COALESCE(NULLIF(NEW.created_at, ''), strftime('%Y-%m-%dT%H:%M:%SZ', 'now')) END
	WHERE id = NEW.id AND (NEW.sync_id = '' OR NEW.updated_at = '');
END;
CREATE TRIGGER IF NOT EXISTS trg_settings_updated_at AFTER INSERT ON settings
WHEN NEW.updated_at = ''
BEGIN
	UPDATE settings SET updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE key = NEW.key;
END;
CREATE TRIGGER IF NOT EXISTS trg_usage_sync_id AFTER INSERT ON usage_events
BEGIN
	UPDATE usage_events SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE id = NEW.id AND NEW.sync_id = '';
END;
CREATE TRIGGER IF NOT EXISTS trg_request_logs_sync_id AFTER INSERT ON request_logs
BEGIN
	UPDATE request_logs SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE id = NEW.id AND NEW.sync_id = '';
END;
CREATE TRIGGER IF NOT EXISTS trg_attempts_sync_id AFTER INSERT ON routing_attempts
BEGIN
	UPDATE routing_attempts SET sync_id = lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', (abs(random()) % 4) + 1, 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6))) WHERE id = NEW.id AND NEW.sync_id = '';
END;

CREATE TRIGGER IF NOT EXISTS trg_journal_providers_ai AFTER INSERT ON providers WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_providers_au AFTER UPDATE ON providers WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_providers_ad AFTER DELETE ON providers WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_models_ai AFTER INSERT ON models WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_models_au AFTER UPDATE ON models WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_models_ad AFTER DELETE ON models WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_credits_ai AFTER INSERT ON provider_credits WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_credits_au AFTER UPDATE ON provider_credits WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_credits_ad AFTER DELETE ON provider_credits WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_api_keys_ai AFTER INSERT ON api_keys WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_api_keys_au AFTER UPDATE ON api_keys WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_api_keys_ad AFTER DELETE ON api_keys WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_projects_ai AFTER INSERT ON projects WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_projects_au AFTER UPDATE ON projects WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_projects_ad AFTER DELETE ON projects WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_notifications_ai AFTER INSERT ON notifications WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_notifications_au AFTER UPDATE ON notifications WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_notifications_ad AFTER DELETE ON notifications WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_settings_ai AFTER INSERT ON settings WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_settings_au AFTER UPDATE ON settings WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_settings_ad AFTER DELETE ON settings WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_usage_ai AFTER INSERT ON usage_events WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_request_logs_ai AFTER INSERT ON request_logs WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
CREATE TRIGGER IF NOT EXISTS trg_journal_attempts_ai AFTER INSERT ON routing_attempts WHEN COALESCE((SELECT value FROM sync_meta WHERE key = 'applying_remote'), '0') <> '1' BEGIN INSERT INTO sync_journal(created_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')); END;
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
		if m.version == 10 {
			var hasSyncID int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('providers') WHERE name = 'sync_id'`).Scan(&hasSyncID); err == nil && hasSyncID > 0 {
				// Replay on an already-upgraded schema (e.g. after manually
				// resetting user_version): bump the version without re-adding
				// columns.
				if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
					_ = tx.Rollback()
					return err
				}
				if err := tx.Commit(); err != nil {
					return err
				}
				continue
			}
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
