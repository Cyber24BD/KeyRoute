# KeyRoute — Local API Key & Response Manager

KeyRoute is a local-first desktop application that manages AI provider API keys, models and routing, and exposes a local OpenAI-compatible endpoint (default `http://127.0.0.1:11435/v1`) for coding agents and custom agents.

- **Providers:** OpenAI-compatible and Anthropic-compatible endpoints, keys stored in the OS keychain with a local fallback.
- **Models:** auto-discovered from providers, per-model enable/disable, priority ordering, capability/limit/pricing overrides.
- **Auto model:** send `"model": "auto"` and KeyRoute tries enabled models by priority, skipping ones that cannot satisfy the request (e.g. vision), and falls back on any failure before the first token.
- **Usage & value analytics:** tokens (input/output/cache/reasoning), message counts, tool calls, estimated cost, and provider value comparison using manual credits.

See `docs/PLAN.md` for the full plan and `docs/PROGRESS.md` for milestone status.

## Development

Requirements on Windows: Go 1.27, GCC (MinGW-w64) for the CGO SQLite driver, Node.js/npm, and the Wails v3 CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0`).

```powershell
# headless local API server
go run ./cmd/keyserver

# desktop app (dev)
wails3 task dev

# build portable Windows exe
$env:CGO_ENABLED = "1"
wails3 task build CGO_ENABLED=1

# tests
go test ./internal/...
```

> Note: On Windows with MinGW-w64, the Wails resource `.syso` manifest conflicts with MinGW's default manifest. Renaming/removing `default-manifest.o` from the MinGW toolchain directory resolves the linker error (`multiple non-default manifests`).
