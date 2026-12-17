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
- [Cloud sync (Supabase)](#cloud-sync-supabase)
- [Cleaning & reset](#cleaning--reset)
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
| **Encrypted backup & restore** | Export selected data — including provider and local API keys — to a password-protected `.krbak` file (Argon2id + AES-256-GCM). Import decrypts, shows a full dry-run preview with duplicate detection, then applies atomically without overwriting existing data or settings. |
| **Cloud sync (optional)** | Sync providers, API keys, models, projects, credits, notifications, settings and token usage across your PCs through your own Supabase project. Client-side passphrase encryption, RLS isolation, named sync sessions with a PC limit and per-PC token breakdown. |
| **Cleaning & reset** | Delete selected data sections, reset settings, delete all data or factory-reset a PC. Live record counts, dependency handling, keychain cleanup, typed confirmation, and sync-aware deletes that remove the same records on your other PCs. |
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
7. **Back up or restore** — Settings → *Backup & restore* exports your setup to an encrypted `.krbak` file and restores from one with a dry-run preview.
8. **Sync across PCs (optional)** — Settings → *Supabase cloud sync* connects your own Supabase project; see [Cloud sync](#cloud-sync-supabase).
9. **Clean up or reset** — Settings → *Cleaning & reset* deletes selected sections, resets preferences, wipes all data or factory-resets this PC; see [Cleaning & reset](#cleaning--reset).

### Backup & restore

- **Export** — choose any combination of providers, models, provider credits, local API keys, projects, settings, usage history, request logs, routing attempts and notifications (all selected by default; dependent sections are enforced). Provider API keys and `kr_local_…` keys are included **inside the encrypted payload** when their sections are selected.
- **Password** — required on export and import, minimum 12 characters with a strength meter. The file is sealed with Argon2id (256 MiB, 3 iterations, 4 lanes) and AES-256-GCM using a random salt and nonce per file. There is **no password recovery**: a lost password means the backup cannot be restored. Wrong password or corruption produces the same generic error.
- **Import preview** — decrypting a file never touches the database. KeyRoute first shows per-section counts, skipped duplicates/unavailable items, warnings and a model placement choice (append new models after existing ones by default, or place them at the top). Nothing is written until you confirm.
- **Duplicate handling** — duplicates are soft warnings and are skipped, never overwriting existing data: providers match by API key value (fallback name + base URL + protocol), models by provider + upstream model ID, local API keys by key value, projects by normalized folder path, credits by provider + amount + currency + note + timestamp, usage/logs by `request_id`, attempts by request + attempt index, notifications by timestamp + kind + title + message. Child records of a skipped provider attach to the existing provider.
- **Settings** — exported for reference when selected, but **never applied** on import, so the current machine's port, theme and auto mode stay intact.
- **Atomic apply** — confirmed imports run in a single transaction, store imported secrets with new key references, clean up secrets if the transaction fails, keep new models in the chosen routing position, prune request logs to the newest 500 entries and remove orphaned routing attempts.

> Treat `.krbak` files like passwords: they contain your provider and local API keys. Store them somewhere safe and use a unique, strong passphrase. No encryption is literally unbreakable, so keep the file offline when you can.

---

## Cloud sync (Supabase)

KeyRoute can keep the same configuration and usage totals on several PCs through **your own** Supabase project. Sync is optional and off by default; without it KeyRoute remains fully local.

### One-time Supabase setup

1. Create a project at [supabase.com](https://supabase.com) (the free tier is enough).
2. In Supabase → **SQL Editor**, paste the schema from KeyRoute: Settings → *Supabase cloud sync* → **Supabase setup SQL** → **Copy SQL**, then run it. It creates private per-user tables (`keyroute_workspaces`, `keyroute_devices`, `keyroute_sessions`, `keyroute_session_members`, `keyroute_records`), Row Level Security policies and the sync RPC functions.
3. In Supabase → **Authentication → Providers**, make sure **Email** is enabled. Create your user account (Authentication → Users → Add user) and confirm it if email confirmation is on.
4. In Supabase → **Project Settings → API**, copy the **Project URL** and the **anon / publishable key**.

### Connecting a PC

Settings → *Supabase cloud sync*: enter the project URL, anon key, account email and password, and a **sync passphrase** (at least 8 characters).

- The same account email and the same sync passphrase must be used on every PC. The passphrase is checked against an encrypted verifier stored in your workspace, so a wrong passphrase is rejected before any data is written.
- The passphrase never leaves the PC. It is kept in the OS keychain (or the fallback secrets file) so automatic sync works on launch without asking again.
- Supabase Auth access/refresh tokens are also stored there via KeyRoute's secrets manager.

### What syncs

- **Configuration:** providers, models, provider credits, local API keys, projects, notifications and non-device settings.
- **History:** usage events (tokens/cost), request logs and routing attempts.
- **Secrets:** provider API keys and local API keys are encrypted **client-side** before upload (Argon2id 64 MiB / 4 iterations → AES-256-GCM, `krseal:v1:` format). Supabase stores only ciphertext.

Every record and config item carries a stable sync UUID, and references between records (for example a model's provider) are remapped to the local numeric IDs on each PC using those UUIDs. Deletes are soft tombstones that propagate; conflicting edits are resolved by last write (`updated_at` wins, tombstones win ties).

Device-specific values are never synced: the local port, sync credentials and the sync metadata/device identity.

### Sessions and per-PC token totals

A **sync session** is a named room with a PC limit, identified by a short join code:

- **Create a session (PC 1):** Settings → *Sync sessions* → name, PC limit (for example `1` for a solo session or `2` for a paired session) → **Create**. This PC joins automatically.
- **Join a session (PC 2):** enter the code shown on PC 1 → **Join**. Supabase enforces the PC limit atomically on the server; an extra PC is rejected.
- **Leave / close:** *Leave session* removes this PC (closing the session automatically when the last PC leaves). *Close for all PCs* ends the room for everyone.

While a session is active, each request is stamped with a globally unique event ID, the PC ID and the session ID. Usage events are append-only and upserted idempotently, so syncing repeatedly never double-counts tokens. The combined session totals appear in the normal lifetime totals, with a per-PC breakdown (requests, prompt/completion tokens, total tokens, cost) on the Dashboard and in Settings. Closing a session keeps all merged tokens in lifetime totals and per-PC history.

### Auto-sync behaviour

- Sync runs when the app opens, shortly after local changes (a few seconds), periodically while running, and flushes pending changes on app close / session end.
- The Dashboard shows sync state: connected/not set up, last sync and last error, pending local changes, active session and the Sync now button.
- If a sync attempt fails (offline, expired token, etc.) local changes stay queued and retry automatically; the last error is shown in the UI.

### Security model

- Supabase Row Level Security restricts every table and RPC to `auth.uid()` — only your logged-in user can read or write your rows.
- The anon key is safe to keep in the client (it is a public key); RLS is the access boundary.
- API keys are encrypted on the PC with the sync passphrase before upload. The passphrase itself is never sent to Supabase.
- The Supabase SQL is also available at `internal/sync/setup.sql` in the repository.

---

## Cleaning & reset

Settings → *Cleaning & reset* shows the current record count and database size, then lets you remove data with explicit confirmation:

- **Delete selected sections** — choose any combination of providers, models, provider credits, local API keys, OpenCode projects, notifications, usage history, request logs, routing attempts and synced settings. Selecting providers automatically includes their models and credits. Removing local API keys detaches projects from them instead of deleting the projects.
- **Reset settings** — deletes synced preferences (theme, auto mode and other synced settings) so they return to defaults. Providers, keys, models, projects, history, sync login and the local port are kept.
- **Delete all data** — removes every section above and resets synced settings, while keeping the cloud sync connection. If sync is connected, every record in your Supabase account is marked deleted and local tombstones are queued, so your other PCs clear the same data on their next sync.
- **Factory reset** — disconnects cloud sync and wipes all local data, API keys from the OS keychain, sync credentials and sync state, leaving this PC like a fresh install. Records already stored in Supabase are **not** deleted by a factory reset; use *Delete all data* while connected to erase cloud data too.

Deletions require typing `DELETE` (or `RESET` for a factory reset) into the confirmation dialog. They are permanent — export an encrypted backup first if you might need the data. Large cleanups run `VACUUM` afterwards to reclaim disk space, and API key secrets referenced by deleted rows are removed from the OS keychain (or fallback secrets file). Local port changes are applied after restarting KeyRoute.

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
- **If you enable cloud sync:** your KeyRoute config, encrypted API keys, usage/log records and sync session metadata are sent to the Supabase project you configure. Sync is off by default.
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
- When cloud sync is enabled, the sync account tokens and the sync passphrase are stored in the same OS keychain (or fallback secrets file); provider and local API keys uploaded to Supabase are encrypted client-side first.
- Cleaning a section removes the keychain entries for the provider and local API keys it deletes. A factory reset also removes the saved sync tokens and passphrase. There is no password recovery — a lost backup passphrase cannot be restored.

### Encrypted backups

Exports are written as `.krbak` files using `keyroute-backup` format v1: a `KRBK1` magic header with a JSON header (Argon2id parameters, random salt, GCM nonce) followed by AES-256-GCM ciphertext, with the header authenticated as additional data. The file is written atomically with `0600` permissions. Exported provider and local API keys are always inside the encrypted payload — they are never stored in plaintext in the backup. Import previews are held only in memory for up to 10 minutes and discarded on cancel, timeout or after apply.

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
├── appservice_backup.go      # Encrypted backup/restore backend
├── cmd/keyserver/            # Headless local API server
├── internal/
│   ├── app/                  # Runtime wiring + platform data paths
│   ├── backup/               # .krbak format, Argon2id/AES-GCM crypto, export/import planner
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
