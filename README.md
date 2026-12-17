<div align="center">

# KeyRoute

### One local endpoint for every AI provider you use.

KeyRoute is a **local-first desktop app** that keeps your provider API keys, models and routing in one place and exposes a single **OpenAI-compatible endpoint** at `http://127.0.0.1:11435/v1` for OpenCode and any OpenAI-compatible client.

**Local-first** · **No telemetry** · **Keys in your OS keychain** · **Open source (MIT)**

**[Download Windows build (`keyroute.exe`)](bin/keyroute.exe)** · **[Download Linux package (`keyroute.deb`)](bin/keyroute.deb)**

</div>

<p align="center">
  <img src="docs/screenshots/dashboard.png" alt="KeyRoute Dashboard — local OpenAI-compatible endpoint, usage overview and auto-routing candidates" width="900" />
</p>

---

## Table of contents

- [Why KeyRoute](#why-keyroute)
- [Features](#features)
- [How auto routing works](#how-auto-routing-works)
- [Architecture](#architecture)
- [Quick start](#quick-start)
- [Using KeyRoute](#using-keyroute)
- [OpenCode integration](#opencode-integration)
- [Local API reference](#local-api-reference)
- [Privacy & your data](#privacy--your-data)
- [Project structure](#project-structure)
- [Development](#development)
- [Roadmap](#roadmap)
- [License](#license)

---

## Why KeyRoute

AI coding agents expect one provider and one model per config. In reality you juggle several providers, keys, base URLs, model IDs and priorities — and when a provider rate-limits or runs out of credit, your agent stops.

KeyRoute sits between your agents and your providers:

- **One endpoint** — agents talk only to `http://127.0.0.1:11435/v1`.
- **One model list** — every enabled model from every provider, plus a virtual `auto` model.
- **Automatic fallback** — `auto` tries your models in priority order and falls back only when a model actually fails.
- **Full visibility** — tokens, cache hits, tool calls, cost estimates and value per provider, all on your machine.

---

## Features

| Area | What you get |
|---|---|
| **Providers** | Unlimited OpenAI-compatible and Anthropic-compatible providers. Connection tests, model discovery, optional credit/top-up tracking. |
| **Models** | Auto-fetched from each provider with capability detection (vision, thinking, tools, context/output limits, pricing), per-model enable/disable, drag-free priority ordering, and manual overrides for every field. |
| **Auto routing** | Virtual model `auto` that follows your priority order, retries intelligently on rate limits/transient errors, and falls back before the first token on any failure. |
| **Streaming** | Streaming and non-streaming chat completions, with tool-call and reasoning passthrough (including Anthropic conversion). |
| **OpenCode wizard** | Creates per-project `opencode.json` files pointing at KeyRoute, with local API keys and per-project usage attribution. |
| **Usage analytics** | Lifetime and per-provider/per-model tokens (input, output, cache, reasoning), message counts, tool calls, estimated cost, cache savings, and provider value comparison. |
| **Request logs** | Every request with its routing attempts, selected model, status, timing and failure reason. |
| **Privacy** | Everything runs locally. No accounts, no cloud backend, no telemetry. |

---

## How auto routing works

Send `"model": "auto"` to KeyRoute and it builds the candidate list from your **enabled models of enabled providers, in your priority order**:

1. **Pick the next compatible candidate** — models explicitly marked as lacking a capability the request needs are skipped (for example, image input requires a vision-capable model, and requests carrying `tools` require a model marked tool-capable). Capabilities are auto-detected and can be overridden per model in the UI.
2. **Try it** — your #1 model is always tried first for every request. There is no load balancing, randomisation or silent preference for later models.
3. **Retry or fall back** — only when the selected model actually fails does KeyRoute move down the priority list:
   - **Rate limit (429):** retries the same model after 5s → 20s → 30s → 60s → 120s, then falls back.
   - **Transient errors (5xx / network / stream):** one quick retry after 1s, then falls back.
   - **Quota/billing exhausted:** retries up to 3 times (5s apart), then auto-disables the model and falls back.
   - **Slow model:** each attempt is bounded by a 5-minute timeout.
4. **Fallback boundary** — fallback happens only **before** the first byte/token is sent to the client. Once a stream has started, a failure stops the stream and is logged instead of silently duplicating output.

Explicitly requesting a model ID (for example `OpenDesign/deepseek-v4.1-flash-1214`) bypasses `auto` and goes straight to that model.

---

## Architecture

```mermaid
flowchart LR
    A["Coding agents<br/>OpenCode · custom apps"] -->|"OpenAI API<br/>127.0.0.1:11435/v1"| B["KeyRoute local server"]
    B --> C{"Requested model"}
    C -->|"auto"| D["Priority router<br/>#1 → #2 → #3 …<br/>retry · fallback"]
    C -->|"explicit ID"| E["Selected model"]
    D --> F["Provider adapters<br/>OpenAI-compatible · Anthropic-compatible"]
    E --> F
    F --> G["Upstream providers"]
    B --> H[("SQLite<br/>usage · logs · config")]
    B --> I["OS keychain<br/>API keys"]
```

**Stack:** Go (Wails v3 desktop shell + local HTTP server), SQLite via CGO (`mattn/go-sqlite3`), Svelte 5 + TypeScript + Tailwind CSS for the UI, `go-keyring` for OS credential storage.

---

## Quick start

### Download

Don't want to build from source? Grab a ready-to-run build for your platform:

**Windows** — portable, no installer required: **[`keyroute.exe`](bin/keyroute.exe)**

Download, double-click and KeyRoute starts on `http://127.0.0.1:11435`.

**Linux (Debian, Ubuntu, Zorin, Mint)** — Debian package: **[`keyroute.deb`](bin/keyroute.deb)**

```bash
sudo apt install ./keyroute.deb
```

Installs `/usr/bin/keyroute` plus a desktop launcher and icon. GTK3 and WebKit2GTK 4.1 (`libgtk-3-0`, `libwebkit2gtk-4.1-0`) are declared as package dependencies, so `apt` pulls them in automatically.

### Requirements

- **Go 1.26+**
- **GCC / MinGW-w64** (required for the CGO SQLite driver)
- **Node.js 20+ and npm**
- **Wails v3 CLI** — `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`
- **Task runner** — `go install github.com/go-task/task/v3/cmd/task@latest`
- **Linux only** — `pkg-config`, `libgtk-3-dev` and `libwebkit2gtk-4.1-dev` (`sudo apt install pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev`), and install the Wails CLI with `-tags gtk3`:
  `go install -tags gtk3 github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`

### Build & run the desktop app (Windows)

```powershell
$env:CGO_ENABLED = "1"
wails3 task build CGO_ENABLED=1
.\bin\keyroute.exe
```

The build generates frontend bindings, builds the Svelte UI, embeds it and produces a portable `bin\keyroute.exe`.

### Build & package the desktop app (Linux)

```bash
# one-time system dependencies (Debian/Ubuntu)
sudo apt install -y pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev

# build the desktop binary
wails3 task build EXTRA_TAGS=gtk3

# build the .deb (output: bin/keyroute.deb)
wails3 task linux:create:deb EXTRA_TAGS=gtk3

# or build every Linux package: AppImage, .deb, .rpm and AUR
wails3 task linux:package EXTRA_TAGS=gtk3
```

`EXTRA_TAGS=gtk3` is required when building against GTK3/WebKit2GTK 4.1 (the stack installed by the packages above). Without it, Wails v3 targets GTK4/WebKit 6.0. GTK3 builds run on Ubuntu 22.04+, Debian 12+ and their derivatives.

### Headless server (no GUI)

```powershell
# uses your normal data directory and port 11435
go run ./cmd/keyserver

# optional overrides
go run ./cmd/keyserver -port 11435 -data "C:\path\to\data"
```

### Development mode

```powershell
wails3 task dev
```

### Tests

```powershell
go test ./internal/... ./cmd/...
```

---

## Using KeyRoute

1. **Add a provider** — Providers → *Add provider*: choose OpenAI-compatible or Anthropic-compatible, paste your base URL and API key, test the connection. Keys are stored in your OS keychain.
2. **Import models** — fetch the provider's model list and select the models you want. KeyRoute auto-detects capabilities, context/output limits and pricing; adjust any of them on the Models screen if needed.
3. **Set priority** — order enabled models on the Models screen. Position #1 is what `auto` uses first for everything; #2, #3, … are only fallbacks.
4. **Pick a model for your agent** — either `auto` or a specific model ID from `GET /v1/models`.
5. **Create local API keys** (optional but recommended) — OpenCode screen → create a `kr_local_…` key per project for authentication and per-project usage attribution. If no keys exist, the local endpoint accepts requests without auth (still reachable only from your machine).
6. **Point your agent at KeyRoute** — base URL `http://127.0.0.1:11435/v1`, model `auto` (or an explicit model ID), API key = your local KeyRoute key.

---

## OpenCode integration

The **OpenCode** screen generates a ready-to-use `opencode.json` in any project folder, including the KeyRoute provider, your selected models, the local API key and the default model.

Example generated config (keys redacted):

```json
{
  "$schema": "https://opencode.ai/config.json",
  "model": "keyroute/auto",
  "providers": {
    "keyroute": {
      "name": "KeyRoute",
      "package": "@ai-sdk/openai-compatible",
      "settings": {
        "baseURL": "http://127.0.0.1:11435/v1",
        "apiKey": "kr_local_your_key_here"
      },
      "models": {
        "auto": {
          "name": "Auto (KeyRoute fallback)",
          "modelID": "auto"
        }
      }
    }
  }
}
```

> **Keep `opencode.json` out of git.** It contains a local API key in plaintext. The repository's `.gitignore` already ignores `opencode.json`, `opencode.jsonc` and `.opencode/`.

---

## Local API reference

Base URL: `http://127.0.0.1:11435` (binds to `127.0.0.1` only — never exposed to your LAN).

| Method | Path | Description |
|---|---|---|
| `GET` | `/health` | Server health, version and uptime. |
| `GET` | `/v1/models` | List enabled local models, including `auto`. |
| `GET` | `/v1/models/{id}` | Retrieve one model entry. |
| `POST` | `/v1/chat/completions` | OpenAI-compatible chat completions (streaming and non-streaming). |

**Authentication:** when at least one enabled local API key exists, `/v1/*` requires it via either header:

```http
Authorization: Bearer kr_local_…
```

or

```http
x-api-key: kr_local_…
```

**Routing header:** successful responses include `X-KeyRoute-Model` telling you which model actually served the request.

Example:

```powershell
curl.exe http://127.0.0.1:11435/v1/chat/completions `
  -H "Authorization: Bearer kr_local_your_key_here" `
  -H "Content-Type: application/json" `
  -d '{"model":"auto","messages":[{"role":"user","content":"Hello"}]}'
```

---

## Privacy & your data

KeyRoute is built to keep your data on your machine.

### What leaves your machine

- **Only the requests you make** to the provider endpoints you configure (chat completions and model discovery).
- A lightweight connectivity probe: `GET https://api.openai.com/v1/models` every 5 seconds. It sends **no API key, no prompt and no user data**; it only checks whether the internet is reachable so auto-routing can pause and retry after network failures.
- **Nothing else** — no telemetry, no analytics, no crash reporting, no update checks, no CDN assets (the UI is fully embedded in the app).

### Where your data is stored

| OS | Default data directory |
|---|---|
| Windows | `%APPDATA%\KeyRoute` |
| macOS | `~/Library/Application Support/KeyRoute` |
| Linux | `$XDG_DATA_HOME/keyroute` or `~/.local/share/keyroute` |

Override it with the `KEYROUTE_DATA_DIR` environment variable or `keyserver -data <dir>`.

Inside the data directory:

| File | Contents |
|---|---|
| `keyroute.db` | Providers, models, projects, settings, local API-key metadata, usage events, routing attempts and request logs (token counts, statuses, timings, error codes — **not** prompt or response bodies). |
| `logs/keyroute.log` | Application logs. Request bodies and headers are never logged. |
| `secrets.fallback` | Only created when the OS keychain is unavailable. Local API keys and provider keys are stored here in a local file with `0600` permissions — keep it private. |

### How secrets are stored

- Provider API keys and KeyRoute local API keys (`kr_local_…`) are stored in your **OS keychain** (Windows Credential Manager, macOS Keychain, Linux Secret Service) via `go-keyring`.
- If the keychain is unavailable, KeyRoute falls back to `secrets.fallback` in the data directory. The UI warns you when the fallback is in use.
- Keys are masked in the UI and never written to logs.

### Keeping data out of git

This repository's [`.gitignore`](.gitignore) excludes:

- **Secrets & credentials:** `opencode.json`, `opencode.jsonc`, `.opencode/`, `.env*`, `secrets.fallback*`, certificates and key files (`*.pem`, `*.key`, `*.p12`, `*.pfx`, …)
- **Runtime data:** `*.db`, `*.db-*` (WAL/SHM/journal), `*.sqlite*`, `*.log`, `/logs/`, `/data/`, `/tmp/`
- **Build output:** everything in `bin/` except the published `bin/keyroute.exe`, plus other `*.exe`, `*.syso`, `frontend/dist/`, `frontend/bindings/`, `frontend/node_modules/`
- **Caches, coverage, IDE/OS files and backups** (`.task/`, `.wails/`, `*.bak*`, `.idea/`, `.vscode/`, `.DS_Store`, …)

Before publishing or pushing, verify what will actually be tracked:

```powershell
# 1. Local secrets/data should show as ignored (!!), never as untracked (??)
git status --ignored --short

# 2. Nothing sensitive should appear in the tracked file list
git ls-files | Select-String -Pattern 'opencode\.json|\.env|secrets\.fallback|\.(db|db-|log|syso|pem|key)($|-)'
```

> If a real key is ever committed by accident, **rotate it immediately** — removing it in a later commit does not remove it from git history.

---

## Project structure

```text
keyroute/
├── main.go                   # Wails v3 desktop entry point (embeds frontend/dist)
├── appservice.go             # UI ↔ backend service bindings
├── appservice_opencode.go    # OpenCode project wizard backend
├── cmd/keyserver/            # Headless local API server
├── internal/
│   ├── app/                  # Runtime wiring + platform data paths
│   ├── discovery/            # Capability heuristics + model catalog
│   ├── network/              # Connectivity monitor
│   ├── opencode/             # opencode.json generation/merging
│   ├── providers/            # Provider manager, discovery, HTTP/stream clients
│   ├── router/               # Auto candidate selection, retry/fallback policy
│   ├── secrets/              # OS keychain + local fallback
│   ├── server/               # Local OpenAI-compatible HTTP server
│   ├── store/                # SQLite schema, migrations, repositories
│   └── usage/                # Token/message/tool-call extraction + costing
├── frontend/                 # Svelte 5 + TypeScript + Tailwind UI
│   ├── src/lib/screens/      # Dashboard, Providers, Models, Usage, Logs, OpenCode, Settings
│   └── src/lib/components/   # Shared UI components
├── build/                    # Wails v3 platform packaging assets
├── docs/                     # PLAN.md, PROGRESS.md and screenshots
├── .gitignore                # Hardened ignores for secrets, data and build output
└── LICENSE                   # MIT
```

---

## Development

### Common commands

```powershell
# headless local API server
go run ./cmd/keyserver

# desktop app in dev mode (hot reload)
wails3 task dev

# production build
$env:CGO_ENABLED = "1"
wails3 task build CGO_ENABLED=1

# Go tests
go test ./internal/... ./cmd/...

# frontend type check
cd frontend; npm run check
```

### Notes

- **CGO is required** for the SQLite driver. Set `CGO_ENABLED=1` and make sure `gcc` is on `PATH` (for example `$env:CC = "C:\mingw64\bin\gcc.exe"`).
- **MinGW manifest conflict on Windows:** if the linker reports `multiple non-default manifests` or `cannot find default-manifest.o`, remove/rename `default-manifest.o` in your MinGW toolchain directory (for example `C:\mingw64\x86_64-w64-mingw32\lib\default-manifest.o`). Wails supplies its own `.syso` manifest.
- **Data directory during development:** `go run ./cmd/keyserver` shares the same data directory as the desktop app unless you pass `-data` or set `KEYROUTE_DATA_DIR`. Use a separate directory if you want to experiment safely.

---

## Roadmap

- [ ] Anthropic-compatible local route `POST /v1/messages` (Claude Code support)
- [ ] OpenAI Responses API route `POST /v1/responses` (Codex support)
- [x] Linux `.deb` packaging
- [ ] CI builds for Windows and Linux
- [ ] Additional auto-routing policies beyond strict priority

See [`docs/PROGRESS.md`](docs/PROGRESS.md) for the current milestone status.

---

## License

[MIT](LICENSE) © Abid Shariar Sakib
