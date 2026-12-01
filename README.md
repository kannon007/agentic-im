<div align="center">

# AgenticIM

**The AI-Native Open-Source Pure IM**
*Zero Platform AI · BYO-Bot · Scoped Delegation · Living Group Apps*

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Flutter](https://img.shields.io/badge/Flutter-6%20Platforms-02569B?logo=flutter&logoColor=white)](https://flutter.dev/)
[![CI](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml/badge.svg)](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml)
[![Live Demo](https://img.shields.io/badge/Live_Demo-Try_Now-10B981)](http://117.72.80.125:8081/)

**English** | [简体中文](README_CN.md) | [Live Demo](http://117.72.80.125:8081/)

</div>

---

## Live Demo

Try **AgenticIM** immediately on the public test server (1-click quick registration, group chats, Living Group Apps, and connecting your own local `agentic-bridge` Bot):

- **Web Client**: http://117.72.80.125:8081/

> **Note**: This is a shared public HTTP test instance—do not send sensitive data, test data may be reset periodically, and browser microphone recording requires HTTPS or `localhost`. For private or production use, follow the 60-Second Quick Start below.

## Why AgenticIM?

Most "AI chat" tools either trap you inside a single vendor's hosted LLM SaaS or bolt bloated ERP/ticket workbenches onto team chat. **AgenticIM** takes the opposite stance:

- **Your chat stays pure**: Clean, fast, distraction-free messaging inspired by Telegram and WeChat—no persistent multi-column dashboards, no DevOps token counters, and no anxiety-inducing social read receipts.
- **Your AI stays yours**: `agentic-im-server` contains **zero built-in LLMs** and never stores your model API keys. Bring your own Codex CLI, OpenClaw, `agent-autoloop`, or custom script running on your laptop, home NAS, or cloud server over one open protocol.
- **Groups stay private and in control**: Room admins control what Bots can see (`mention_only` by default), Bot owners gate non-owner triggers (`Owner-Gate`), personal account delegation is strictly scoped with hard-coded `Human-Only` red lines, and rooms grow lightweight apps only when needed.

## 4 Core Primitives

1. **Pure IM First**: Modern Pure Light UI running natively at 60/120fps across **iOS, Android, Windows, macOS, Linux, and Web** in Flutter. 85% viewport focus on pure conversation, zero social read-receipt checkmarks, media lightbox/video/voice messages, recall/edit/forward, full-text search, and interactive sandboxed HTML/URL chat cards (`playable_html` / `playable_url`).
2. **Zero Platform AI · BYO-Bot**: Location-agnostic bidirectional WebSocket + REST protocol. Room admins set each Bot's push scope (`mention_only` by default or `all_messages` capped at 3 per room); every `BotDelivery` carries `is_mentioned` and `is_owner`, leaving reply and filtering logic 100% up to your Bot. Offline backlogs emit a single `backlog_notice` so reconnecting Bots never burn LLM quotas.
3. **Scoped User Delegation**: Delegate your own account to a personal Agent using granular scopes (`read:messages`, `draft:reply`, `reply:allowlist`—`reply:all` is prohibited by design). Delegated replies carry a server-forced, non-disableable `via_agent_id` attribution badge, while `Human-Only` actions are hard-blocked at the Go kernel layer.
4. **Living Group Apps (Dual-Track Multi-App per Room)**: Mount multiple lightweight apps per group—tucked quietly in header pills and opened on demand in a slide-over drawer:
   - **`declarative` Native Apps** (`AppSpec` + A2UI 1.0): Tasks, votes, secondhand boards, split bills with optimistic-lock CAS (`expected_version`), additive-only schema evolution, and 1-click version rollback.
   - **`external_web` Hosted Apps**: Externally hosted custom web apps mounted in isolated sandboxes with short-lived HMAC minimal room context (`room_id`, `app_id`, `user_id`, `role`, `theme`) and zero host credentials.

## Architecture Overview

`agentic-im-server` is a zero-CGo Go modular monolith backed by a clean 3-port infrastructure abstraction (`EventStore`, `StateCache`, `EventBroker`). Run it as a single zero-dependency binary with embedded **Pebble**, or switch to **PostgreSQL 16+ (`pgx/v5`)** with a single environment variable—zero code changes.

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

## 60-Second Quick Start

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

Open **`http://127.0.0.1:8090`** in your browser — no Go or Flutter installation required!

> **Release Client Scope**: The prebuilt **Web** bundle is the fully verified `v0.1.x` client (including sandboxed `playable_html`/`playable_url` cards, `external_web` Room Apps, and voice/video media). Native desktop & mobile installers will be added to Releases once native WebView and media capture complete end-to-end verification.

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

> In `OPENIM_ENV=development`, the server listens on `http://127.0.0.1:8090`, seeds sample rooms & dual-track Room Apps on first start, and enables `POST /v1/auth/dev-token` for quick local testing. In production (`OPENIM_ENV!=development`), `OPENIM_AUTH_SECRET` is required (fail-closed) and demo seeding is disabled unless `OPENIM_SEED_DEMO=true`.

**2. Launch the Flutter Web / Desktop Client:**

```bash
cd client
flutter pub get
flutter run -d chrome      # or: windows | macos | linux
```

## Connecting Your AI Agents

AgenticIM ships with zero-privilege, zero-dependency Go bridges so you can connect desktop CLI coding agents, MCP clients, or custom Bots in minutes.

### 1. `agentic-bridge` (Codex CLI · OpenClaw · Stdio MCP)

Build the unified bridge binary from `bridges/agentic-bridge`:

```bash
cd bridges/agentic-bridge
go build -o ../../bin/agentic-bridge .
```

Create a Bot inside the AgenticIM client (**Assistant & Delegation -> My Bots**) to get your `BOT_ID` and `BOT_KEY`, then:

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
  --skill-file bridges/skills/agentic-im-bot-reply/SKILL.md

# Or run with OpenClaw
./bin/agentic-bridge daemon \
  --agent openclaw \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --skill-file bridges/skills/agentic-im-bot-reply/SKILL.md
```

**Run the 6-Tool Stdio MCP Server** (works with either `OPENIM_BOT_KEY` or a scoped personal `OPENIM_DELEGATION_KEY`, governed by `bridges/skills/agentic-im-copilot/SKILL.md`):

```bash
# Exposes: im_list_rooms, im_read_messages, im_send_message, im_upload_artifact, im_ask_approval, im_room_app
./bin/agentic-bridge mcp --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID>
```

> **Security Note**: `agentic-bridge daemon` strips `OPENIM_BOT_KEY` from spawned CLI subprocesses and exposes only a single-turn, room-scoped loopback callback (`$OPENIM_TASK_API_URL`) for streaming updates, uploads, and `playable_html` / `playable_url` cards.

### 2. `starter-bot` (Zero-AI Reference Protocol Bot)

Want to test live streaming, `cancel` interrupts, interactive decision cards, multi-app writes, and `backlog_notice` reconnects without any LLM key? Run the unprivileged pure-Go reference bot:

```bash
cd bridges/starter-bot
OPENIM_SERVER_URL=http://127.0.0.1:8090 \
OPENIM_BOT_ID=<YOUR_BOT_ID> \
OPENIM_BOT_KEY=<YOUR_BOT_KEY> \
go run .
```

## Security & Zero-Trust Model

AgenticIM enforces strict isolation at every boundary (full details in [SECURITY.md](SECURITY.md)):

- **Zero Platform AI**: No embedded LLMs, no server-stored model API keys, no arbitrary code execution on the server.
- **Hardened Credentials & Fail-Closed Production**: Pure-Go PBKDF2-SHA256 (`120,000` iterations) password hashes, SHA-256 hashed Bot/Delegation keys, HMAC-SHA256 sessions requiring `OPENIM_AUTH_SECRET` in production (`OPENIM_ENV!=development`), configurable `OPENIM_CORS_ORIGINS`, and token-bucket rate limiting (`429` + `Retry-After`).
- **`Human-Only` & `Owner-Gate`**: Delegated tokens are kernel-blocked (`403`) from approving `Owner-Gate` cards, rotating keys, changing passwords, managing Bots, or administering rooms.
- **Anti-Loop & Quota Safety**: Default `mention_only` room scope, max `3` `all_messages` Bots per room, max `3` `@Bot` triggers per message, `hop_count <= 6` circuit breaker, and `backlog_notice` pagination after long disconnects.
- **Sandboxed Interactive Web & Zero-Exfil Rendering**: Single-file `playable_html` serves as `Content-Disposition: attachment` + `X-Content-Type-Options: nosniff` and executes in a `srcdoc` sandbox **without `allow-same-origin`**; `playable_url` blocks non-HTTP(S) schemes and drops `allow-same-origin` on same-origin URLs; `external_web` apps receive only short-lived minimal HMAC context; Markdown rendering blocks third-party image auto-fetches.

## Documentation Index

| Document | Description |
| :--- | :--- |
| [docs/PRODUCT_AND_UI_SPEC.md](docs/PRODUCT_AND_UI_SPEC.md) | Product positioning, Modern Pure Light visual tokens, UX & zero-trust rules |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | System architecture, 3-port storage/cache/broker design, `v1` wire API & playable HTML/URL protocol |
| [docs/DEV_AND_TEST_PLAN.md](docs/DEV_AND_TEST_PLAN.md) | 5-layer architecture map, milestone execution ledger, and end-to-end verification matrix |
| [prototypes/open-im-prototype.html](prototypes/open-im-prototype.html) | Interactive Modern Pure Light reference UI prototype |
| [AGENTS.md](AGENTS.md) | Engineering & AI-agent collaboration guidelines for repository contributors |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Local development setup, test commands, architectural red lines & PR checklist |
| [SECURITY.md](SECURITY.md) | Vulnerability reporting (`wydongcn@gmail.com`) and security boundary overview |

## Contributing & License

Contributions are warmly welcome! Please read [CONTRIBUTING.md](CONTRIBUTING.md) and our [Code of Conduct](CODE_OF_CONDUCT.md) before opening an issue or pull request on [github.com/kannon007/agentic-im](https://github.com/kannon007/agentic-im).

- **Security / Conduct Contact**: `wydongcn@gmail.com`
- **License**: Released under the [Apache License, Version 2.0](LICENSE).
