# KeyRoute — Local API Key & Response Manager

Working name: **KeyRoute** (project folder: `api-optimised`)

Status: **Planning complete** — ready to begin M1 (Project skeleton). Development has not started yet.

---

## 1. Problem

An AI coding agency uses many AI providers (DeepSeek, OpenRouter, direct OpenAI-compatible and Anthropic-compatible APIs). Managing keys, base URLs, available models, and model settings across different coding agents is painful. It is also hard to answer:

- Which provider/key am I actually using?
- How many requests, input tokens, output tokens, and cache tokens have I used?
- How many user messages, assistant messages, and tool calls have I made?
- Which provider gives the best value for the same amount of credit?

## 2. Goal

Build a **local-first desktop application** named **KeyRoute** (Windows portable `.exe`, Linux `.deb`) that:

1. Stores API keys, base URLs, and provider/model configuration in one place.
2. Runs a **fixed local port** and exposes an **OpenAI-compatible local endpoint** first (plus Anthropic-compatible routes later) for coding agents and custom agents — similar to how Ollama runs locally.
3. Auto-discovers models from each provider, lets the user enable/disable/reorder them, and override model capabilities.
4. Provides a **virtual `auto` model** that tries enabled models in priority order and automatically falls back when a model/provider fails.
5. Records detailed usage and gives lifetime and per-provider analytics, including cost/value comparison.

Everything stays local on the machine. No cloud backend is required.

---

## 3. Confirmed Decisions

| Decision | Choice |
|---|---|
| App name | **KeyRoute** |
| Fixed local port | **11435** (bind `127.0.0.1`) |
| MVP local API routes | **OpenAI-compatible first**: `/v1/models`, `/v1/chat/completions`; later `/v1/responses` + Anthropic `/v1/messages` |
| Client agents to support | OpenCode, Claude Code, OpenAI Codex CLI, Cursor / Cline / Roo Code, plus custom agents (AI chat / AI support agents) |
| Provider API formats | **OpenAI-compatible + Anthropic-compatible** |
| Key storage | **OS keychain with local fallback** (Windows Credential Manager / Linux Secret Service; protected local file fallback with warning) |
| Credits | **Manual top-ups + estimated spend** |
| Pricing/capabilities | **Built-in catalog (models.dev) + manual override** |
| Database | **SQLite with CGO driver** (`github.com/mattn/go-sqlite3`) |
| Frontend | **Svelte 5 + TypeScript + Tailwind CSS** |
| UI theme | **Light-first with dark toggle** |
| Auto model ID | **`auto`** |
| Fallback policy | **Any failure before first byte** |
| Streaming fallback | **Fallback before first token**; after partial output, stop stream and log error |
| Capability filter | **Auto-filter** candidates by request needs (e.g. vision for image inputs) |
| Packaging | **Portable Windows `.exe` + Linux `.deb`** |
| Git | Initialised now with planning commit; `opencode.json` stays ignored |

### Notes from decisions
- Claude Code requires Anthropic-compatible `/v1/messages`; Codex may favour OpenAI Responses API. Both are planned as follow-up local routes after the OpenAI Chat Completions MVP.
- The CGO SQLite driver requires a C compiler at build time (`gcc` / MinGW-w64 for Windows cross-builds, `CGO_ENABLED=1`). Linux `.deb` builds need GCC on the Linux build machine.

---

## 4. Core Requirements

### 4.1 Platform & packaging
- Cross-platform: **Windows portable `.exe`** and **Linux `.deb`**.
- Desktop UI built with **Wails v3**.
- Local data stored in the OS user config/data directory.
- Windows build produced on Windows; Linux `.deb` produced on Linux (WSL or CI).

### 4.2 Local endpoint
- Fixed local port: **`11435`**.
- Endpoint shown clearly in the UI, tray/menu, logs, and startup output, e.g. `http://127.0.0.1:11435/v1`.
- Bind to `127.0.0.1` by default (not exposed to LAN).
- Routes:
  - **MVP:** `GET /v1/models`, `POST /v1/chat/completions` (streaming + non-streaming)
  - **Follow-up:** `POST /v1/responses` (OpenAI Responses API), `POST /v1/messages` (Anthropic-compatible)
- Port conflict: show a clear error with the conflicting process/port and allow changing port in settings.

### 4.3 Providers
- Add unlimited providers with:
  - Display name
  - Protocol type: OpenAI-compatible or Anthropic-compatible
  - Base URL
  - API key
  - Optional custom headers / organization / extra settings
  - Optional credit/top-up tracking (amount + currency)
- Test connection and fetch models.
- API keys are masked in UI and never written to logs.
- Keys stored in the OS keychain when available; fallback to a local protected file with a warning.

### 4.4 Models
- Auto-fetch model list from provider (`GET /models` where supported).
- Search models and toggle each model **enabled / disabled**.
- Per-model settings:
  - Display name
  - Vision support (auto-detect + manual override)
  - Thinking/reasoning support (auto-detect + manual override)
  - Context length (auto-detect from catalog/metadata + manual override)
  - Output length (auto-detect + manual override)
  - Default thinking/reasoning level
  - Tool calling support
  - Pricing overrides (input, output, cache read, cache write, per 1M tokens)
  - Disable model completely
- Priority ordering (drag/drop or up/down): controls display order and `auto` routing order.
- Capability auto-detection sources:
  1. Provider `/models` response metadata when available.
  2. Built-in model catalog (models.dev) matched by model ID.
  3. Conservative defaults + manual override when unknown.

### 4.5 Auto model routing
- Virtual model ID: **`auto`** (example request: `"model": "auto"`).
- Candidate list = enabled models in user-defined priority order, filtered by required capabilities derived from the request (e.g. image input requires vision; tool definitions require tool support).
- For each request:
  1. Pick the next compatible candidate.
  2. Send request to the provider.
  3. On any failure before first byte (network error, timeout, 401/403 key error, 429 rate limit, 5xx, model-not-found, invalid/empty response), log the attempt and try the next candidate.
  4. Return the first successful response to the client as a normal local response.
- Streaming:
  - Fallback happens before the first token/byte is sent to the client.
  - After partial output is sent, the stream stops with an error and the failure is logged (no silent duplicate output).
- Track per-request routing attempts and expose them in request logs.

### 4.6 Usage & analytics
Record for every request:
- Provider, model, endpoint, timestamps, duration, HTTP status, error
- Token usage: input, output, cache read, cache write, reasoning (when provider reports it), total
- Message counts: user messages, assistant messages, system messages, tool calls, tool results
- Streaming flag, retry/fallback attempt count, final routed model
- Computed cost based on model pricing

Dashboards:
- Lifetime totals: requests, tokens, messages, tool calls, estimated cost, cache savings
- Breakdown by provider and model
- Time series (daily/weekly)
- Provider value analysis:
  - Credit entered vs estimated spend vs remaining
  - Tokens per dollar, effective cost per 1M tokens, cost mix
  - Comparison between providers for similar models/workloads
  - Cache hit rate and estimated savings

### 4.7 UI (Wails v3)
Frontend: Svelte 5 + TypeScript + Vite + Tailwind CSS. **Light-first** polished desktop UI with a dark theme toggle.

Screens:
1. **Dashboard** — local endpoint/port, service status, lifetime stats, value comparison summary.
2. **Providers** — list, add/edit/delete, test connection, credits/top-ups, masked keys.
3. **Models** — search, enable/disable, priority ordering, capability and limit settings.
4. **Auto Routing** — priority candidates, failure policy, recent route results.
5. **Usage** — detailed token/message/tool-call analytics and charts.
6. **Value** — provider credit and value analysis.
7. **Logs** — request and error history with fallback attempts.
8. **Settings** — port, startup behavior, data location, export/backup, theme.

---

## 5. Architecture

```
api-optimised/
├─ docs/
│  ├─ PLAN.md
│  └─ PROGRESS.md
├─ cmd/
│  └─ keyroute/             # app entrypoint (Wails v3 shell + local server)
├─ internal/
│  ├─ app/                  # app lifecycle, config paths, wiring
│  ├─ store/                # SQLite schema, migrations, repositories
│  ├─ secrets/              # OS keychain + fallback storage
│  ├─ providers/            # OpenAI-compatible & Anthropic-compatible adapters
│  ├─ discovery/            # model fetching + catalog/capability detection
│  ├─ router/               # priority + auto fallback logic
│  ├─ usage/                # usage extraction, message/tool-call counting, pricing
│  ├─ analytics/            # aggregations and value calculations
│  ├─ server/               # local HTTP API (OpenAI/Anthropic-compatible)
│  └─ logging/              # structured local logs
├─ frontend/                # Svelte 5 + TS + Tailwind UI
├─ build/                   # icons, packaging assets
└─ tests/                   # integration tests / fixtures
```

### Tech stack
| Concern | Choice | Reason |
|---|---|---|
| Language | Go 1.27 | Installed; fast single-binary backend |
| Desktop shell | Wails v3 | Chosen by user; native webview, small footprint |
| Frontend | Svelte 5 + TypeScript + Tailwind CSS | Fast, clean UI, good Wails integration |
| Database | SQLite via `mattn/go-sqlite3` | Chosen by user; mature CGO driver, strong SQL analytics; requires C compiler |
| HTTP server | Go `net/http` + lightweight router | Stable, streaming-friendly |
| Provider calls | Custom HTTP adapters | Control over streaming, usage fields, fallback |
| Migrations | Embedded SQL migrations | Simple, single binary |
| Charts | Lightweight JS chart library (e.g. Chart.js) | Enough for analytics dashboards |
| Key storage | OS keychain (`go-keyring`) + local fallback | Avoid plaintext keys where possible |

---

## 6. Data Model (initial)

- `providers`
  - id, name, protocol, base_url, key_ref, enabled, notes, created_at, updated_at
- `provider_credits`
  - id, provider_id, amount, currency, note, created_at
- `models`
  - id, provider_id, upstream_model_id, display_name, enabled, priority/sort_order
  - supports_vision, supports_thinking, supports_tools, thinking_level
  - context_limit, output_limit
  - input_price, output_price, cache_read_price, cache_write_price, currency
  - metadata_source, created_at, updated_at
- `usage_events`
  - id, request_id, provider_id, model_id, endpoint, stream
  - prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens
  - user_messages, assistant_messages, system_messages, tool_calls
  - cost_estimate, currency, status, error_code, error_message, duration_ms, created_at
- `routing_attempts`
  - id, request_id, attempt_index, provider_id, model_id, status, error, duration_ms, created_at
- `settings`
  - key, value (port, UI preferences, auto-model policy, etc.)

---

## 7. Development Milestones

### M0 — Planning & docs (done)
- [x] Ask user product/technical questions and confirm choices
- [x] Write project plan
- [x] Create progress tracker
- [x] Initialise git repo with proper ignores and planning commit

### M1 — Project skeleton
- Initialize Go module, Wails v3 app, Svelte frontend
- Local HTTP server with fixed port 11435, `/health`, `/v1/models`
- App data directory + SQLite bootstrap/migrations
- Show endpoint/port in UI

### M2 — Provider & model management
- Provider CRUD with OS keychain + fallback key storage
- Connection test + model auto-discovery
- Model enable/disable, search, priority order, capability/limit/pricing overrides
- Model catalog enrichment + auto-detect heuristics
- Provider credit/top-up tracking

### M3 — Proxy & auto router
- OpenAI-compatible provider adapter
- Anthropic-compatible provider adapter
- Local `/v1/chat/completions` (stream + non-stream)
- `auto` model capability filtering + priority fallback + routing logs
- Tool-call and thinking/reasoning passthrough
- Local `/v1/responses` and Anthropic-compatible `/v1/messages` follow-up routes

### M4 — Usage analytics & provider value
- Usage extraction and cost calculation
- Message/tool-call counters
- Dashboard aggregations, charts, provider value comparison

### M5 — UI polish
- All screens implemented and connected to backend
- Port/service status display
- Light-first theme with dark toggle
- Keyboard-friendly desktop UX, empty/error/loading states

### M6 — Packaging & QA
- Windows portable `.exe` build
- Linux `.deb` build (WSL or CI)
- Unit/integration tests
- README, usage guide, release checklist
