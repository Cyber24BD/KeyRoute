# Progress Tracker

Project: **KeyRoute — Local API Key & Response Manager**
Last updated: 2026-12-17

---

## Current Status

**Phase:** Planning complete — ready to begin M1 (Project skeleton)
**Development started:** Yes (2026-12-16)

---

## Milestones

### M0 — Planning & docs
- [x] Ask product/technical questions and confirm choices
- [x] Problem statement and goals captured in `docs/PLAN.md`
- [x] Architecture and tech stack selected
- [x] Data model drafted
- [x] Milestones documented
- [x] Progress tracker created
- [x] Initialise git repo with proper ignores and planning commit

### M1 — Project skeleton
- [x] Initialize Go module
- [x] Set up Wails v3 app shell
- [x] Set up Svelte 5 + TypeScript + Tailwind frontend
- [x] Create app config/data directory helper
- [x] SQLite (CGO) bootstrap + migration runner
- [x] Local HTTP server on fixed port 11435
- [x] `GET /health` endpoint
- [x] `GET /v1/models` returning enabled local models
- [x] Show local endpoint/port in UI

### M2 — Provider & model management
- [x] Provider repository + CRUD
- [x] Key storage (OS keychain + fallback)
- [x] Provider protocol type (OpenAI-compatible / Anthropic-compatible)
- [x] Provider connection test
- [x] Fetch models from provider
- [x] Model repository + list UI with search
- [x] Enable/disable models
- [x] Priority ordering
- [x] Per-model settings (vision, thinking, context, output, thinking level, pricing)
- [x] Auto-detect capabilities from metadata/catalog + manual override
- [x] Provider credit/top-up tracking

### M3 — Proxy & auto router
- [x] OpenAI-compatible provider adapter (non-stream)
- [x] OpenAI-compatible provider adapter (stream)
- [x] Anthropic-compatible provider adapter (non-stream + stream)
- [x] Local `POST /v1/chat/completions`
- [x] Virtual `auto` model with capability filtering + priority fallback
- [x] Failure classification (network, auth, rate limit, 5xx, model error, empty response)
- [x] Routing attempt logging
- [x] Tool-call passthrough (OpenAI passthrough; Anthropic conversion)
- [x] Reasoning/thinking parameter passthrough (OpenAI field passthrough)
- [x] Fallback before first streamed token/byte
- [ ] Follow-up local routes: `POST /v1/responses` and Anthropic `/v1/messages`
- [x] Local API keys with per-project attribution and OpenCode `opencode.json` generation (OpenCode screen)

### M4 — Usage analytics & provider value
- [x] Capture token usage (input/output/cache/reasoning)
- [x] Count messages and tool calls
- [x] Cost calculation from model pricing
- [x] Lifetime totals dashboard
- [x] Per-provider and per-model breakdown
- [x] Time-series charts (30-day bar chart)
- [x] Provider value comparison (credits vs spend, tokens per dollar)
- [x] Cache hit rate and savings

### M5 — UI polish
- [x] Dashboard screen
- [x] Providers screen
- [x] Models screen
- [x] Auto Routing (combined into Models & Auto screen; priority + fallback policy)
- [x] Usage screen
- [x] Value analysis screen (in Usage & Value)
- [x] Logs screen
- [x] Settings screen
- [x] Light-first theme with dark toggle
- [x] Loading / empty / error states

### M6 — Packaging & QA
- [x] Unit tests for router, pricing, usage parsing, store
- [x] Integration tests with mock upstream providers (OpenAI + Anthropic + streaming + fallback)
- [x] Windows portable `.exe` build (`bin/keyroute.exe`)
- [ ] Linux `.deb` build (WSL or CI)
- [x] README + user guide (README.md)
- [ ] Release checklist

### M7 — Encrypted backup & restore
- [x] Versioned `.krbak` container (`KRBK1`, JSON header authenticated as GCM AAD)
- [x] Argon2id (256 MiB, t=3, p=4) + AES-256-GCM with per-file random salt/nonce
- [x] Password policy: minimum 12 characters, strength meter, confirmation, unrecoverable-password warning
- [x] Selectable export sections (all on by default) with dependency checks
- [x] Include provider API keys and local `kr_local_` keys inside the encrypted payload
- [x] Native save/open file dialogs and atomic `0600` file writes
- [x] Dry-run import preview with short-lived in-memory token (no DB/keychain writes)
- [x] Duplicate detection/skipping by stable identities (API key value, provider + upstream model ID, folder path, request IDs, …)
- [x] Import section toggles, model placement choice (append default / top), settings never overwritten
- [x] Transactional apply with secret creation + rollback cleanup, model reorder, log pruning
- [x] Backend + frontend wiring (Settings → Backup & restore) and unit tests (crypto, tamper/wrong password, dedupe/idempotency, rollback, preview lifecycle)

---

## Decisions Log

| Date | Decision | Reason |
|---|---|---|
| 2026-12-16 | App name **KeyRoute** | User choice |
| 2026-12-16 | Backend in Go 1.27 | Installed, single binary, low footprint |
| 2026-12-16 | UI with Wails v3 + Svelte 5 + TypeScript + Tailwind | User requested Wails v3; fast modern UI |
| 2026-12-16 | Light-first UI with dark toggle | User choice |
| 2026-12-16 | SQLite via `mattn/go-sqlite3` (CGO driver) | User choice; mature driver; requires C compiler |
| 2026-12-16 | Fixed local port `11435`, bind `127.0.0.1` | Local-only, Ollama-like UX |
| 2026-12-16 | MVP exposes OpenAI-compatible routes first; `/v1/responses` + Anthropic `/v1/messages` follow | User choice; Claude Code/Codex supported in follow-up |
| 2026-12-16 | Support OpenAI-compatible + Anthropic-compatible providers | User choice |
| 2026-12-16 | Client agents: OpenCode, Claude Code, Codex CLI, Cursor/Cline/Roo, custom agents | User choice |
| 2026-12-16 | Virtual `auto` model with capability filtering + fallback on any failure before first byte | Core requirement |
| 2026-12-16 | Streaming fallback only before first token | Avoid duplicate partial output |
| 2026-12-16 | OS keychain with local fallback for API keys | Avoid plaintext keys where possible |
| 2026-12-16 | Manual credit top-ups + estimated spend | User choice |
| 2026-12-16 | Built-in catalog (models.dev) + manual overrides for pricing/capabilities | User choice |
| 2026-12-16 | Packaging: portable Windows `.exe` + Linux `.deb` | User choice |
| 2026-12-16 | Git initialised with planning commit; `opencode.json` ignored | User choice + keep secrets out of git |
| 2026-12-17 | Encrypted backups: Argon2id + AES-256-GCM in `.krbak` container, min-12 password with strength meter | Strong password-protected export/import including secrets |
| 2026-12-17 | Import matches providers by API key value, models by provider + upstream model ID; duplicates skipped with warning | Stable identity, never overwrite existing data |
| 2026-12-17 | Import requires dry-run preview + confirm; settings exported but not applied; new models append by default (or top) | User choice; safe and predictable restores |

---

## Next Action

Encrypted backup & restore is implemented end-to-end. Remaining release work: Linux `.deb` build (CI/WSL) and the release checklist.
