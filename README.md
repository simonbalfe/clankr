# clankr

Durable AI agent runtime with SQLite-on-S3 state, built-in OpenTelemetry tracing, shared MCP tools and skills, and a native desktop app.

## Features

- **Per-actor SQLite isolation & idle sleep:** Each bot gets its own isolated SQLite database (`actors/<bot_id>.db` on S3/R2 or `actors/<bot_id>.sqlite` locally), wakes lazily on demand, and sleeps back to 0 goroutines and 0 open DB handles after idle timeout.
- **S3-agnostic SQLite VFS (`internal/objvfs`):** Zero-CGO SQLite VFS with lazy 4 KB page caching and parallel flush to any S3-compatible bucket (R2, S3, MinIO). Falls back to local SQLite when no S3 env vars are set.
- **Agnostic model & executor layer:** Direct HTTP streaming for OpenRouter, Gemini API, and OpenAI API, plus JSON-RPC 2.0 ACP executors (`pi-acp`, `agy acp`, `gemini --acp`).
- **Shared MCP servers & skills:** Streamable-HTTP MCP tools and Markdown skills injected across both direct LLM and ACP runs.
- **Webhooks & cron triggers:** Authenticated per-bot webhooks (`POST /api/webhooks/{id}` with `X-Webhook-Secret` / `Bearer`) and built-in cron schedules (`every 15m`, `0 9 * * 1-5`, `@daily`) with zero external deps.
- **Bot directory & group chats:** Every bot sees all other bots (via system prompt + `list_bots` tool) and can collaborate in multi-bot group chats (`/rooms/$roomId`) with `@mention` routing and hop limits.
- **Zero-credential per-bot sandboxes (`internal/sandbox`):** Pluggable `sandbox.Provider` interface supporting Stan's `sbx` Firecracker microVMs (`https://sbx.stannaz.uk/api`, auto-selected when `SBX_API_KEY` or a saved `sbx` login key is present) and local Docker (`python:3.12-slim` default, `--cap-drop ALL`, 512 MB / 1 CPU limit). Zero host secrets inside the sandbox; auto-stopped when the bot sleeps. Exposes `sandbox_exec` (with `background: true` for detached servers), `sandbox_read_file`, `sandbox_write_file`, `sandbox_list_files`, `sandbox_preview`, `sandbox_list_repos`, and `sandbox_clone_repo` (with short-lived repo-scoped Cloudflare Artifacts tokens).
- **Optional pluggable browser (`internal/browser`):** Uniform `browser.Provider` interface (`browser_open`, `browser_snapshot`, `browser_click`, `browser_type`, `browser_eval`) that runs headless Chromium inside each bot's Firecracker microVM by default (zero Chromium dependency in `clankr`) or connects to any remote CDP endpoint via `CLANKR_BROWSER_CDP_URL`.
- **Built-in MCP bridge for ACP (`POST /mcp/bots/{id}`):** Automatically exposes `clankr`'s Go tool registry (`sandbox_*`, `browser_*`, `send_message`, `list_bots`, `update_memory`, `load_skill`) to `pi-acp` and other ACP executors over authenticated local Streamable-HTTP MCP.
- **Built-in OpenTelemetry tracing:** Nested `gen_ai.*` spans (`invoke_agent`, `chat`, `execute_tool`, `acp.update`) stored in `telemetry.db` with a 3-column waterfall inspector.
- **Single-binary desktop app:** Native macOS `.app` via Wails v2 + React, Tailwind v4, shadcn/ui, TanStack Query, and TanStack Router.

## Quickstart

### Headless server

```bash
cd web && bun install && bun run build && cd ..
go run ./cmd/clankr
```

Open `http://127.0.0.1:8787`.

### Native desktop app (Wails)

```bash
cd desktop
wails build
open build/bin/clankr.app
```

## Configuration

All environment variables are optional; without S3 settings, `clankr` uses local SQLite under `data/`.

| Variable | Default | Purpose |
|---|---|---|
| `PORT` | `8787` | Local HTTP port |
| `CLANKR_DB` | `data/clankr.sqlite` | Local SQLite path (when S3 is unset) |
| `CLANKR_TRACE_DB` | `data/telemetry.sqlite` | Local OTel trace SQLite path |
| `CLANKR_DB_NAME` | `clankr.db` | Object key database filename on S3 |
| `S3_ENDPOINT` | — | S3-compatible endpoint URL (or set `R2_ACCOUNT_ID`) |
| `S3_BUCKET` | — | Bucket name |
| `S3_PREFIX` | `clankr` | Key prefix inside the bucket |
| `S3_REGION` | `auto` | Bucket region |
| `S3_ACCESS_KEY_ID` | — | S3 access key |
| `S3_SECRET_ACCESS_KEY` | — | S3 secret key |
| `OPENROUTER_API_KEY` | — | OpenRouter API key (or set in UI) |
| `GEMINI_API_KEY` | — | Gemini API key (or set in UI) |
| `OPENAI_API_KEY` | — | OpenAI API key (or set in UI) |
| `CLANKR_SANDBOX` | auto (`sbx` if key found, else `docker`) | Sandbox backend (`sbx` or `docker`) |
| `SBX_API_KEY` | `~/.config/sbx/key` or macOS App Support | API key for Stan's `sbx` Firecracker microVMs |
| `SBX_API_URL` | `https://sbx.stannaz.uk/api` | Override `sbx` API base URL |
| `CLANKR_SANDBOX_IMAGE` | `python:3.12-slim` (Docker) | Override sandbox container/VM image |
| `CLANKR_BROWSER_CDP_URL` | — | Optional remote CDP endpoint (`http://` or `ws://`); defaults to Chromium inside the bot's sandbox |

## Tests

```bash
go test -race ./...
cd web && bunx tsc --noEmit && bun run build
```
