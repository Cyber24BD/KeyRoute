# Progress Tracker

Project: **KeyRoute — Local API Key & Response Manager**
Last updated: 2026-12-16

---

## Current Status

**Phase:** Planning complete — ready to begin M1 (Project skeleton)
**Development started:** No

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
- [ ] Initialize Go module
- [ ] Set up Wails v3 app shell
- [ ] Set up Svelte 5 + TypeScript + Tailwind frontend
- [ ] Create app config/data directory helper
- [ ] SQLite (CGO) bootstrap + migration runner
- [ ] Local HTTP server on fixed port 11435
- [ ] `GET /health` endpoint
- [ ] `GET /v1/models` returning enabled local models
- [ ] Show local endpoint/port in UI

### M2 — Provider & model management
- [ ] Provider repository + CRUD
- [ ] Key storage (OS keychain + fallback)
- [ ] Provider protocol type (OpenAI-compatible / Anthropic-compatible)
- [ ] Provider connection test
- [ ] Fetch models from provider
- [ ] Model repository + list UI with search
- [ ] Enable/disable models
- [ ] Priority ordering
- [ ] Per-model settings (vision, thinking, context, output, thinking level, pricing)
- [ ] Auto-detect capabilities from metadata/catalog + manual override
- [ ] Provider credit/top-up tracking

### M3 — Proxy & auto router
- [ ] OpenAI-compatible provider adapter (non-stream)
- [ ] OpenAI-compatible provider adapter (stream)
- [ ] Anthropic-compatible provider adapter
- [ ] Local `POST /v1/chat/completions`
- [ ] Virtual `auto` model with capability filtering + priority fallback
- [ ] Failure classification (network, auth, rate limit, 5xx, model error, empty response)
- [ ] Routing attempt logging
- [ ] Tool-call passthrough
- [ ] Reasoning/thinking parameter passthrough
- [ ] Fallback before first streamed token/byte
- [ ] Follow-up local routes: `POST /v1/responses` and Anthropic `/v1/messages`

### M4 — Usage analytics & provider value
- [ ] Capture token usage (input/output/cache/reasoning)
- [ ] Count messages and tool calls
- [ ] Cost calculation from model pricing
- [ ] Lifetime totals dashboard
- [ ] Per-provider and per-model breakdown
- [ ] Time-series charts
- [ ] Provider value comparison (credits vs spend, tokens per dollar)
- [ ] Cache hit rate and savings

### M5 — UI polish
- [ ] Dashboard screen
- [ ] Providers screen
- [ ] Models screen
- [ ] Auto Routing screen
- [ ] Usage screen
- [ ] Value analysis screen
- [ ] Logs screen
- [ ] Settings screen
- [ ] Light-first theme with dark toggle
- [ ] Loading / empty / error states

### M6 — Packaging & QA
- [ ] Unit tests for router, pricing, usage parsing
- [ ] Integration tests with mock upstream providers
- [ ] Windows portable `.exe` build
- [ ] Linux `.deb` build (WSL or CI)
- [ ] README + user guide
- [ ] Release checklist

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

---

## Next Action

Start **M1 — Project skeleton**: initialise Go module, Wails v3 app, Svelte frontend, and local HTTP server with `/health` and `/v1/models`.
