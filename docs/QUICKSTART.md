# AgenticIM Quick Start, Deployment & Architecture Guide

This guide holds the full self-hosting instructions, bridge CLI commands, system architecture, and security model moved out of the landing [README](../README.md).

---

## 1. Deployment Options

### Option A: Prebuilt Release Binaries + Web Client (Zero Go / Flutter SDK)

Download the latest release archive (`agentic-im-<os>-<arch>`) and `agentic-im-web.tar.gz` from [GitHub Releases](https://github.com/kannon007/agentic-im/releases):

```bash
# 1. Extract the prebuilt Web UI and server binary
mkdir -p web
tar -xzf agentic-im-web.tar.gz -C web
tar -xzf agentic-im-linux-amd64.tar.gz

# 2. Launch single-binary Pebble server + built-in Web UI
OPENIM_ENV=development OPENIM_WEB_DIR=./web ./agentic-im-linux-amd64/agentic-im-server
```

Open **`http://127.0.0.1:8090`** in your browser — no Go or Flutter installation required.

> **Release Client Scope**: The prebuilt **Web** bundle is the fully verified `v0.1.x` client (including sandboxed `playable_html`/`playable_url` cards, `external_web` Room Apps, and voice/video media). Native desktop & mobile installers will be added once native WebView and media capture complete end-to-end verification.

### Option B: All-in-One Docker Compose with PostgreSQL 16 (Recommended for Self-Hosting)

```bash
git clone https://github.com/kannon007/agentic-im.git
cd agentic-im

# 1. Configure secrets (required in production)
cp .env.example .env
# Edit .env and set strong values for POSTGRES_PASSWORD and OPENIM_AUTH_SECRET
# (and optionally OPENIM_CORS_ORIGINS for your web domain).

# 2. Launch PostgreSQL 16 + agentic-im-server (includes built-in Flutter Web UI)
docker compose -f deploy/docker-compose.yml up -d --build

# 3. Verify health & open http://127.0.0.1:8090
curl http://127.0.0.1:8090/healthz
```

> Need an API-only lean Go image (`~25 MB`, no Flutter build)? Set `OPENIM_DOCKER_TARGET=server` in `.env` (or pass `--target server` to `docker build`). To enable automatic Let's Encrypt TLS via Caddy, set `OPENIM_DOMAIN=im.example.com` and run `docker compose -f deploy/docker-compose.yml --profile tls up -d`.

### Option C: Build From Source (Pebble Dev Server + Flutter Client)

**1. Start `agentic-im-server` (zero external dependencies, embedded Pebble):**

```bash
# Linux / macOS
cd server
OPENIM_ENV=development go run ./cmd/agentic-im-server
```

```powershell
# Windows PowerShell
cd server
$env:OPENIM_ENV = "development"
go run ./cmd/agentic-im-server
```

> In `OPENIM_ENV=development`, the server listens on `http://127.0.0.1:8090` with a clean empty store and enables `POST /v1/auth/dev-token` for local testing. In production (`OPENIM_ENV!=development`), `OPENIM_AUTH_SECRET` is required (fail-closed) and `/v1/auth/dev-token` is disabled.

**2. Launch the Flutter Web / Desktop Client:**

```bash
cd client
flutter pub get
flutter run -d chrome      # or: windows | macos | linux
```

---

## 2. Connecting Your AI Agents (`agentic-bridge` & `starter-bot`)

### `agentic-bridge` (Codex CLI · OpenClaw · Stdio MCP)

Build the unified zero-dependency Go bridge from `bridges/agentic-bridge`:

```bash
cd bridges/agentic-bridge
go build -o ../../bin/agentic-bridge .
```

Create a Bot inside the AgenticIM client (**Assistant & Delegation -> My Bots**) to get your `BOT_ID` and `BOT_KEY`:

```bash
# Print ready-to-paste Codex (~/.codex/config.toml) or OpenClaw (~/.openclaw/openclaw.json) templates
./bin/agentic-bridge setup --client codex --bot-id <YOUR_BOT_ID>
./bin/agentic-bridge setup --client openclaw --bot-id <YOUR_BOT_ID>

# Run inbound WebSocket daemon for Codex CLI (with session resume, live stream heartbeats & bot-reply skill)
export OPENIM_BOT_KEY="<YOUR_BOT_KEY>"
./bin/agentic-bridge daemon \
  --agent codex \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --skill-file skills/agentic-im/SKILL.md

# Or run with OpenClaw
./bin/agentic-bridge daemon \
  --agent openclaw \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --skill-file skills/agentic-im/SKILL.md
```

**Run the 6-Tool Stdio MCP Server** (works with either `OPENIM_BOT_KEY` or a scoped personal `OPENIM_DELEGATION_KEY`, governed by `skills/agentic-im/SKILL.md`):

```bash
# Exposes: im_list_rooms, im_read_messages, im_send_message, im_upload_artifact, im_ask_approval, im_room_app
./bin/agentic-bridge mcp --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID>
```

> **Key Isolation**: `agentic-bridge daemon` strips `OPENIM_BOT_KEY` from spawned CLI subprocesses and exposes only a single-turn, room-scoped loopback callback (`$OPENIM_TASK_API_URL`) for streaming updates, uploads, and `playable_html` / `playable_url` cards.

### `starter-bot` (Zero-AI Reference Protocol Bot)

Test live streaming, `cancel` interrupts, interactive decision cards, multi-app writes, and `backlog_notice` reconnects without any LLM key:

```bash
cd bridges/starter-bot
OPENIM_SERVER_URL=http://127.0.0.1:8090 \
OPENIM_BOT_ID=<YOUR_BOT_ID> \
OPENIM_BOT_KEY=<YOUR_BOT_KEY> \
go run .
```

---

## 3. Architecture Overview

`agentic-im-server` is a zero-CGo Go modular monolith backed by a clean 3-port infrastructure abstraction (`EventStore`, `StateCache`, `EventBroker`). Run it as a single zero-dependency binary with embedded **Pebble**, or switch to **PostgreSQL 16+ (`pgx/v5`)** with a single environment variable.

```mermaid
flowchart TB
  subgraph Clients["Clients & External AI Ecosystem (Zero Platform AI)"]
    FL["Flutter 6-Platform Client\niOS · Android · Win · macOS · Linux · Web"]
    BR["BYO-Bot & Bridges\nagentic-bridge (Codex / OpenClaw / MCP)\nstarter-bot · autoloop-plugin · Custom Bots"]
    DEL["Delegated Personal Agents\nread:messages · draft:reply · reply:allowlist"]
    EXT["External Web Apps (external_web)\nIsolated Sandbox · Short-Lived HMAC Context"]
  end

  subgraph Gateway["Zero-Trust API & Realtime Gateway (server/internal/api)"]
    AUTH["Bearer Auth & Rate Limiter\nPBKDF2-SHA256 · HMAC Sessions · Hashed Keys"]
    REST["HTTP REST v1\nIdempotent client_msg_id · Range 206 Media"]
    WS["RFC 6455 Backpressure WS Gateway\nMembership-Scoped · Stateless stream/cancel/draft"]
  end

  subgraph Kernel["Go Zero-AI Event-Sourced Kernel (server/internal/kernel)"]
    LOCK["256-Striped Per-Room RWMutex"]
    FSM["Core Invariants\nScope & Owner-Gate · Human-Only · hop_count <= 6\nuser_pts Sync · Dual-Track Multi-App CAS & Rollback"]
  end

  subgraph Ports["Pluggable 3-Port Infrastructure (server/internal/ports)"]
    ES["EventStore\nPebble (Single-Binary) | PostgreSQL 16 (pgx/v5)"]
    SC["StateCache\nMemory (Default) | Redis (Planned)"]
    EB["EventBroker\nMemory (Default) | NATS / Kafka (Planned)"]
  end

  FL <-->|"Bearer HTTP / WS"| AUTH
  BR <-->|"BotKey HTTP / WS"| AUTH
  DEL <-->|"DelegationKey"| AUTH
  FL -.->|"Signed Minimal Context"| EXT
  AUTH --> REST
  AUTH --> WS
  REST --> LOCK
  WS --> LOCK
  LOCK --> FSM
  FSM <--> ES
  FSM <--> SC
  FSM <--> EB
```

---

## 4. Security & Zero-Trust Model

Full policy in [SECURITY.md](../SECURITY.md):

- **Zero Platform AI**: No embedded LLMs, no server-stored model API keys, no arbitrary code execution on the server.
- **Hardened Credentials & Fail-Closed Production**: Pure-Go PBKDF2-SHA256 (`120,000` iterations) password hashes, SHA-256 hashed Bot/Delegation keys, HMAC-SHA256 sessions requiring `OPENIM_AUTH_SECRET` in production (`OPENIM_ENV!=development`), configurable `OPENIM_CORS_ORIGINS`, and token-bucket rate limiting (`429` + `Retry-After`).
- **`Human-Only` & `Owner-Gate`**: Delegated tokens are kernel-blocked (`403`) from approving `Owner-Gate` cards, rotating keys, changing passwords, managing Bots, or administering rooms.
- **Anti-Loop & Quota Safety**: Default `mention_only` room scope, max `3` `all_messages` Bots per room, max `3` `@Bot` triggers per message, `hop_count <= 6` circuit breaker, and `backlog_notice` pagination after long disconnects.
- **Sandboxed Interactive Web & Zero-Exfil Rendering**: Single-file `playable_html` serves as `Content-Disposition: attachment` + `X-Content-Type-Options: nosniff` and runs in a `srcdoc` sandbox **without `allow-same-origin`**; `playable_url` blocks non-HTTP(S) schemes and drops `allow-same-origin` on same-origin URLs; `external_web` apps receive only short-lived minimal HMAC context; Markdown rendering blocks third-party image auto-fetches.
