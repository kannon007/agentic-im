# AgenticIM Architecture & Protocol Blueprint

> **One-Sentence Architecture**: A **100% Zero-AI**, event-sourced pure **IM** kernel in **Go** (zero-dependency **pure-Go Pebble** or production **PostgreSQL 16+ (`pgx/v5`)** `EventStore`, with clean 3-port interfaces for future **Redis + NATS/Kafka/RabbitMQ** scaling) where every user brings their own location-agnostic Bots (`BYO-Bot`), optionally delegates their own account with scoped tokens, and mounts dual-track Room Apps (`declarative` AppSpec + sandboxed `external_web`) rendered natively at 60/120fps across iOS, Android, Windows, macOS, Linux, and Web in **Flutter**.

## 1. Core Architectural Invariants (Day-1 Non-Negotiables)

1. **Zero Platform AI & Location-Agnostic Bot Protocol**:
   `agentic-im-server` never runs LLMs, never stores user model keys, and never cares whether an external Bot (OpenClaw, Codex, Claude Code, `agent-autoloop`, or a custom script) runs on a laptop, home NAS, or cloud server. An optional, unprivileged open-source `starter-bot` uses the exact same public protocol for out-of-the-box onboarding.
2. **Push Scope vs. Bot Autonomy (`delivery_scope` + `is_mentioned`)**:
   - **Privacy & Bandwidth Gate (Server)**: Room admins configure each Bot's `delivery_scope`: `mention_only` (safe default — prevents silent whole-room data exfiltration and fan-out storms) or `all_messages` (explicitly authorized room-wide stream).
   - **Reply & Filter Autonomy (User Bot)**: Every pushed `BotDelivery` frame carries `is_mentioned: bool`. Once authorized to receive the stream, the user's Bot/plugin decides freely whether to reply only to `@` mentions, silently compile Group App entries, or ignore chatter.
3. **Scoped User Account Delegation + `Human-Only` Boundary**:
   Users can issue scoped delegation tokens (`read:messages`, `draft:reply`, `reply:allowlist`) so their personal Agent can summarize, draft, or reply on their behalf. Attribution (`via_agent_id`) is **server-forced and non-disableable**, and `reply:all` is explicitly prohibited by design to prevent uncontrolled account-wide auto-replies. **Human-Only** actions — approving `Owner-Gate` prompts, rotating keys, removing members, or granting Bot scopes — are hard-blocked for delegated tokens at the Go kernel layer.
4. **Per-Bot `Owner-Gate`, `hop_count` & Fan-Out Circuit Breaker**:
   Bot owners toggle `owner_approval_required` per Bot. When enabled, non-owner requests targeting that Bot become `pending_owner_approval` A2UI cards until the owner approves. Automated messages increment `hop_count` and halt at `> 6` (`system.circuit_broken`), and a single message may trigger at most `3` `@Bot` mentions to prevent branching fan-out storms.
5. **Multi-Tenant Append-Only Event Stream (`workspace_id`, `room_id`, `seq`)**:
   All streams and projections are scoped by `(workspace_id, room_id)` with strictly monotonic `seq` cursors (`GET /v1/rooms/{roomId}/sync?after={seq}`), enabling Local-First mobile/desktop sync and 1-click Undo on Room App state patches.
6. **Dual-Track Multi-App Living Group Apps (`declarative` + `external_web`)**:
   - **Multi-App Coexistence per Room**: Every room maintains `Apps: map[string]AppSpec`, allowing multiple `declarative` apps (e.g., tasks, split bills, polls) and `external_web` apps to coexist simultaneously with independent writer-Bot ACLs and top-of-drawer tab switching.
   - **4-Tier Room-Admin `app_capability`**: Room admins assign each in-room Bot one of four scopes: `none` (default), `write_only` (patch entities in admin-selected apps), `propose` (proactively recommend/develop `AppSpec` or external mounts via admin-approved cards, subject to server anti-spam cooldown — 1 proactive proposal per Bot per room per 24h, 7d mute if declined), or `manage` (high-trust autonomous create & maintain, off by default, emitting system notices + server-stored snapshots for 1-click version rollback).
   - **Strict Admin-Only Creation Trigger**: Non-admin members cannot trigger `@Bot` app creation or proposals; the four unified creation entry points (proactive Bot proposal, admin `@Bot` chat request, admin manual create/URL mount, admin JSON import) all converge on the same `AppSpec` contract (`protocol/appspec.schema.json`).
   - **Additive-Only Evolution & Rollback**: Bot-maintained `declarative` upgrades (`v(n) -> v(n+1)`) may only add fields/states or adjust surface layout; deleting existing active fields/states is blocked to preserve historical data integrity.
   - **Zero-Trust `external_web` Sandbox & 6-Platform Rollout**: Custom hosted web apps run in isolated containers with an explicit `🔗 外部托管 · <域名>` trust header and receive only a short-lived HMAC-signed minimal context (`room_id`, `app_id`, `user_id`, `role`, `theme`; never host session tokens). Writebacks require either the linked Bot's Bot Key or a human-confirmed `postMessage` prompt. Rollout strategy: Web uses sandboxed `<iframe>`, iOS/Android use `webview_flutter` drawers, and Desktop MVP opens a signed context URL in the system browser/isolated window to avoid native WebView packaging drag.

## 2. Lean Core IM & AI-Native Runtime (7 Foundational Pillars)

1. **Zero-Trust Bearer Auth & Production Fail-Closed Defaults**:
   Every HTTP and WebSocket request authenticates via Bearer credentials (Human Session JWT, Bot Key, or Delegation Key). The server derives trusted `actor_id`, `actor_kind`, and `scopes` exclusively from the credential; client-supplied `actor_id` fields are ignored/rejected. In production mode (`OPENIM_ENV!=development`), `agentic-im-server` **fails closed at startup** if `OPENIM_AUTH_SECRET` is unset, disables `/v1/auth/dev-token`, and supports configurable CORS allowlists via `OPENIM_CORS_ORIGINS` (default `*`).
2. **End-to-End Idempotency (`client_msg_id`)**:
   Write requests (messages, card answers, app entity writes) carry a client-generated ULID/UUIDv7 `client_msg_id`, deduplicated per `(room_id, actor_id, client_msg_id) -> seq` via `StateCache` + `EventStore` index so network retries return the original `seq` without duplicate messages or double Bot executions.
3. **256-Striped Per-Room Locking + Sequential Pebble Storage**:
   Replacing any global mutex, room writes synchronize on a 256-way striped `sync.RWMutex` keyed by `room_id` (clean single-binary concurrency without premature cluster Actor lease engines). Pebble stores room events directly under sequential keys `msg/{ws}/{room}/{seq:016d}` (no manual `seq/10000` bucketing).
4. **Unified Read Diffusion + Lightweight `user_pts` Directory + `last_visible_seq` Watermark**:
   One unified storage path serves 2-person DMs through 5,000-member groups (no fragile 200-member split switching). The per-user `user_pts` log records only lightweight room-change pointers (`room_id`, `last_visible_seq`) and personal metadata—never duplicating message bodies. Clients reconnect in a single call (`GET /v1/me/sync?after_pts=N&limit=100` returning `next_pts` and `has_more`), pull active rooms by `(room_id, seq)` with client gap detection, and compute `unread = max(0, room.last_visible_seq - member.read_visible_seq)` (background patches/status updates never advance `last_visible_seq`, eliminating ghost unread badges).
5. **Membership-Scoped Backpressure WS Gateway + Stateless Ephemeral Pass-Through**:
   WebSocket dispatch is strictly scoped to verified room members (never workspace-wide broadcast), with per-connection read/write deadlines and a bounded send ring buffer (overflow drops live frames and emits `sync_required` so clients recover via `sync`). Ephemeral runtime frames (`stream`, `cancel`, `draft`) are 100% stateless pass-through (never written to `EventStore`, no server-side run lease table; clients auto-dismiss stale streaming bubbles after 15s of silence):
   - `stream`: live text delta/replace keyed by `stream_id`, atomically replaced when the final `chat.message` commits with `closes_stream_id`;
   - `cancel`: stops active generation (forwarded to the target Bot; authorized for requester, Bot owner, or room admin);
   - `draft`: `draft:reply` suggestions unicast strictly to the owning user's online devices (never broadcast to the room).
6. **Zero-Loss Paginated Bot Delivery + `backlog_notice` + `is_owner` + Zero-Exfil Rendering**:
   `EventStore` commit is the sole durability SSOT while `EventBroker` is a best-effort real-time accelerator. All authorized events remain durably stored regardless of Bot offline duration:
   - Short disconnects (`gap <= 50` / `max_replay_batch`): push 1 `delivery_batch` frame on reconnect.
   - Long offline backlogs (`gap > max_replay_batch`, e.g., laptop asleep for 2 days): push 1 lightweight `backlog_notice` (`from_seq`, `to_seq`, `total_missed`, `mentioned_seqs`, recent tail) so strict/audit Bots paginate every page via `GET /v1/bots/{botId}/deliveries?after_seq=...&limit=50` + `has_more` + `POST /v1/bots/{botId}/ack` (0 loss), while personal AI Bots can selectively inspect `mentioned_seqs` and fast-forward `ACK` without burning LLM quotas.
   - `mention_only` Bots cannot call full room `/sync`; when triggered by a reply `@mention`, `BotDelivery` attaches up to 5 direct reply-chain ancestors. Every `BotDelivery` includes a single deterministic `is_owner: bool` (`actor_id == bot.owner_user_id`), rooms cap `all_messages` Bots at `3` by default, and clients strictly block auto-fetching third-party external Markdown image URLs (degrading them to clickable links to prevent pixel exfiltration).
7. **Lean HITL Cards & Shared Group App State**:
   A2UI cards enforce `expires_at_ms` (rejecting stale approvals), `allowed_responders`, and static action buttons (no embedded mini-forms or temporary approval lease subsystems). Room Apps expose read access (`GET /v1/rooms/{roomId}/apps/{appId}/entities`) for authorized Bots even in `mention_only` mode, and enforce `expected_version` optimistic locking (CAS) on entity updates.

## 3. Pluggable 3-Port Infrastructure & MVP vs. Phase 2 Boundary

Infrastructure dependencies live behind three Go interfaces in `server/internal/ports/` verified by a single Conformance Test Suite:

| Port | Responsibility | Single-Binary Default (Zero-Dep) | Production & Distributed Drivers |
| :--- | :--- | :--- | :--- |
| **`EventStore`** | Durable `RoomEvent` & `user_pts` log, idempotency index, `AppSpec` snapshots, Bot keys, delegation & `read_seq` / `bot_acked_seq` watermarks | **`pebble`** (pure-Go LSM-Tree, zero CGo, sequential `msg/{ws}/{room}/{seq:016d}` keys) | **`postgres`** (**Implemented**: pure-Go `pgx/v5`, 15 tables + `FOR UPDATE` per-room tx + `user_pts` ordering, default in `deploy/docker-compose.yml`) |
| **`StateCache`** | Online gateway routing (`actor -> node_id`), `client_msg_id` hot dedup, `IncrWithTTL` rate limits & proactive Bot cooldowns | **`memory`** (in-process sharded map + TTL) | **`redis`** *(Phase 2 planned)* |
| **`EventBroker`** | Partition-keyed async pub/sub (`im.room.events` keyed by `room_id`, `im.bot.deliveries` keyed by `bot_id`, `im.gateway.dispatch.<node_id>` keyed by node ID — **never** per-room dynamic topics) | **`memory`** (in-process bounded Go channels) | **`nats`** / **`kafka`** / **`rabbitmq`** *(Phase 2 planned)* |

```text
# Single-binary local default (personal NAS / zero-dep dev):
OPENIM_STORE=pebble   OPENIM_CACHE=memory   OPENIM_BROKER=memory

# Production PostgreSQL deployment (default in deploy/docker-compose.yml, zero CGo):
OPENIM_STORE=postgres OPENIM_POSTGRES_DSN=postgres://openim:<PW>@postgres:5432/openim?sslmode=disable

# Future multi-node horizontal scale-out:
OPENIM_STORE=postgres OPENIM_CACHE=redis    OPENIM_BROKER=nats   # or kafka / rabbitmq
```

- **Storage Switchability**: Switching between `pebble` and `postgres` (`postgres` / `postgresql` / `pgsql`) requires zero application code changes—only `OPENIM_STORE` and `OPENIM_POSTGRES_DSN` (`DATABASE_URL` fallback). Distributed multi-node cache/broker adapters (`redis`, `nats`, `kafka`, `rabbitmq`), `BotManifest` / `run.claim` lease coordination remain reserved for multi-replica cluster scale-out.

## 4. Repository Layout

```text
agentic-im/
├── docs/                  # SSOT: PRODUCT_AND_UI_SPEC.md, ARCHITECTURE.md, DEV_AND_TEST_PLAN.md
├── protocol/              # JSON Schemas: Envelope, Ephemeral, Dual-Track AppSpec, Bot & Delegation
├── server/                # Go Zero-AI modular monolith (event-sourced Room kernel & gateways)
│   ├── cmd/agentic-im-server # Entrypoint for self-hosted & cloud nodes
│   └── internal/
│       ├── domain/        # Pure types, Scoped Delegation, BotDelivery, FSM/RBAC, Owner-Gate
│       ├── ports/         # EventStore, StateCache, EventBroker interfaces, registry & porttest suite
│       ├── adapters/      # Implemented: pebble, postgres (pgx/v5), memory; Planned cluster cache/broker: redis, nats/kafka/rabbitmq
│       ├── kernel/        # 256-striped Room lock, event log, projections, Undo, Hop TTL, sync/backlog
│       └── api/           # HTTP REST + RFC 6455 WebSocket Gateway (Bearer Auth, Backpressure, Ephemeral Pass-Through)
├── deploy/                # Zero-CGo Dockerfile, Postgres+Server docker-compose.yml & Caddyfile
├── scripts/               # Backup & restore helpers (backup_pebble.*, backup_postgres.sh)
├── client/                # Flutter multi-platform client (iOS, Android, Windows, macOS, Linux, Web)
├── bridges/
│   ├── agentic-bridge/    # Unified zero-dep Go daemon + stdio MCP + setup (Codex & OpenClaw)
│   ├── starter-bot/       # Unprivileged zero-dep reference Bot over public BotKey protocol
│   └── autoloop-plugin/   # Zero-dep channel plugin for KKKKhazix/agent-autoloop
├── skills/
│   └── agentic-im/        # Unified AgentSkills standard skill & 0-token refresh scripts
├── apps-registry/         # Official declarative Room App templates (team-tasks, secondhand-board, camp-split, group-vote)
└── prototypes/            # Locked interactive Modern Pure Light HTML prototype (SSOT)
```

## 5. Wire Endpoints (`v1`)

| Endpoint | Role | Description | Status |
| :--- | :--- | :--- | :--- |
| `GET /healthz` | Ops | Liveness & service check | Implemented |
| `POST /v1/auth/dev-token` | Dev Auth | Issue HMAC Bearer session tokens when `OPENIM_ENV=development` | Implemented |
| `GET /v1/rooms?workspace_id=...` | Client | List accessible rooms and mounted Room Apps | Implemented |
| `POST /v1/rooms` | Client | Create a direct Bot chat or group room | Implemented |
| `GET /v1/rooms/{roomId}/sync?after=0` | Client | Pull incremental `RoomEvent` stream + `RoomApp` projections (`mention_only` Bots blocked) | Implemented |
| `POST /v1/rooms/{roomId}/events` | Client / Delegated | Post chat message (`via_agent_id`, allowlist, `client_msg_id` idempotency, `closes_stream_id`) | Implemented |
| `POST /v1/rooms/{roomId}/cards/{cardSeq}/answer` | Human Owner | Approve/reject A2UI card (`Human-Only` blocks delegated agents, `expires_at_ms`, `allowed_responders`, post-approval Bot WS delivery) | Implemented |
| `POST /v1/rooms/{roomId}/apps` | Admin | Install or update a declarative or `external_web` `AppSpec` for the room | Implemented |
| `GET/POST /v1/rooms/{roomId}/apps/{appId}/entities` | Authorized Bot / Room Member | Read snapshot or write/patch Room App entity (`expected_version` CAS, FSM/RBAC) | Implemented |
| `POST /v1/rooms/{roomId}/apps/{appId}/undo` | Member | Revert target Room App state patch | Implemented |
| `GET /v1/bots/{botId}/deliveries` | External Bot | Pull scoped `BotDelivery` frames (`after_seq`/`limit`/`has_more`, `is_mentioned`, `is_owner`, `reply_ancestors`, Owner-Gate filtered) | Implemented |
| `GET /v1/ws` | Client / Bot | Multiplexed WebSocket (Bearer auth, membership-scoped fan-out, 128-frame backpressure -> `sync_required`, `delivery_batch`/`backlog_notice`, stateless `stream`/`cancel`/`draft`) | Implemented |
| `GET /v1/me/sync?after_pts=0&limit=100` | Client | Global user-level sync (`user_pts` + `has_more`, unified read diffusion directory) | Implemented |
| `POST /v1/rooms/{roomId}/read` | Client | Advance monotonic `read_visible_seq` watermark for O(1) unread sync | Implemented |
| `POST /v1/rooms/{roomId}/artifacts` · `GET /v1/rooms/{roomId}/artifacts/{artifactId}` | Client / Bot | Binary/file upload and standard HTTP `Range` download | Implemented |
| `POST /v1/bots/{botId}/ack` | External Bot | Advance persisted `bot_acked_seq` cursor after processing or fast-forwarding backlog | Implemented |
| `POST /v1/bots/{botId}/cards` · `GET /v1/bots/{botId}/cards/{cardSeq}` | External Bot | Ingest Bot `ask`/`notice`/`app_install` A2UI cards into target room and query answer/expiry status (`decision_card` answers also push over WS) | Implemented |
| `GET /v1/bots/{botId}/tasks` | External Bot | Claim owner-verified tasks queued for a Bot | Implemented |
| `POST/GET /v1/bots` · `PATCH/DELETE /v1/bots/{botId}` | Human Owner | Create, list, configure `owner_approval_required`, enable/disable, or delete user-managed Bots | Implemented |
| `POST /v1/bots/{botId}/rotate-key` | Human Owner | Rotate a Bot Key (`Human-Only`) | Implemented |
| `POST/PATCH/DELETE /v1/rooms/{roomId}/bots/{botId}` | Room Admin | Invite/remove Bot and configure room `delivery_scope` (`<=3` `all_messages`) & `app_capability` | Implemented |
| `POST /v1/rooms/{roomId}/apps/propose` | Propose Bot | Submit proactive or admin-triggered `AppSpec` install/upgrade proposal card (cooldown-gated) | Implemented |
| `POST /v1/rooms/{roomId}/apps/{appId}/upgrade` | Manage Bot / Admin | Apply additive-only `AppSpec` version bump (`v1 -> v2`) with snapshot | Implemented |
| `POST /v1/rooms/{roomId}/apps/{appId}/rollback` | Room Admin | Roll back `AppSpec` schema to previous snapshot version | Implemented |
| `POST /v1/rooms/{roomId}/apps/{appId}/web-context` | Client Member | Mint short-lived HMAC minimal room context for `external_web` container | Implemented |
| `PATCH/DELETE /v1/rooms/{roomId}/apps/{appId}` | Room Admin | Configure `authorized_writer_bots` or unmount Room App | Implemented |
| `GET/PUT /v1/me/delegation` · `POST /v1/me/delegation/rotate-key` | Human Owner | Manage personal scoped delegation switches, room allowlist, and Delegation Key | Implemented |
| `DELETE /v1/rooms/{roomId}/apps/{appId}/entities/{entityId}` | Authorized Bot / Creator / Admin | Delete a declarative Room App entity (`rbac.delete`, `seq=0` state-only broadcast) | Implemented |
| `POST /v1/rooms/{roomId}/events/{seq}/action` · `PATCH /v1/rooms/{roomId}/events/{seq}/a2ui-data` | Member / Author Bot | Dispatch inline A2UI button action (`expires_at_ms` enforced) and patch inline A2UI `data`/`template` in place (CAS, `seq=0` state-only) | Implemented |
| `POST /v1/rooms/{roomId}/pins` · `DELETE /v1/rooms/{roomId}/pins/{seq}` | Admin / Author Bot | Pin/unpin room messages (max 3, optional `expires_at_ms` lazy TTL, `seq=0` state-only) | Implemented |

> **Lazy TTL (`expires_at_ms`)**: Pins, declarative Room App entities (`AppEntity`), and inline A2UI cards support an optional `expires_at_ms` epoch-millisecond timestamp enforced lazily on read/sync/action without background sweepers.

> Note: `bridges/autoloop-plugin` is a reference adapter over the same open Bot protocol using the canonical `/v1/bots/{botId}/cards` and `/v1/bots/{botId}/tasks` endpoints (the legacy `/v1/bridge/autoloop/*` aliases have been removed). In `OPENIM_ENV=development`, `POST /v1/auth/dev-token` issues local Bearer session tokens for testing without hardcoded credentials (the server always starts with a clean empty store; demo rooms/apps can be set up via `examples/demo-showcase/` + `skills/agentic-im/`). In production mode (`OPENIM_ENV!=development`), startup fails closed if `OPENIM_AUTH_SECRET` is unset, `/v1/auth/dev-token` is disabled, and CORS origin allowlists are configured via `OPENIM_CORS_ORIGINS`. See [DEV_AND_TEST_PLAN.md](DEV_AND_TEST_PLAN.md) for the milestone-by-milestone engineering & test verification matrix.

## 6. Playable Web & URL Card (`playable_html` / `playable_url`) External Bot Protocol

External Bots (including desktop CLI AI agents connected via `bridges/agentic-bridge`, data visualization generators, mini-apps, and web games) can publish interactive HTML pages into any room as `playable_html` or `playable_url` cards using **either a single `.html` file or a hosted/local `http(s)://` URL**, with external CDN, media, font, and API/WebSocket resource loading enabled while host credentials stay strictly isolated.

### Mode A — Single HTML File (`playable_html`)
1. **Upload the `.html` artifact** (`<= 2 MiB`; external CDN scripts/styles/assets are permitted by the sandbox CSP):
   - `POST /v1/rooms/{roomId}/artifacts?workspace_id=ws_default`
   - Headers: `Authorization: Bearer <BotKey>`, `Content-Type: text/html; charset=utf-8`, `X-Filename: page.html`
   - Optional: upload a `16:10` preview cover image (`image/png`) to obtain `poster_artifact_id` for zero-iframe timeline rendering.
2. **Post `chat.message`** with `payload.attachment` (`media_kind: "playable_html"`, `artifact_id`, `title`, optional `poster_artifact_id`, `aspect_ratio`).
- **Sandbox & Isolation**: `agentic-im-server` always serves `text/html` with `Content-Disposition: attachment` + `X-Content-Type-Options: nosniff`. The Web client injects an isolated sandbox CSP allowing external `https:`/`http:`/`ws:`/`wss:`/`data:`/`blob:` resources (`object-src 'none'; base-uri 'none';`), adds an ephemeral in-memory `localStorage`/`sessionStorage` shim, and mounts `<iframe sandbox="allow-scripts allow-forms allow-pointer-lock" referrerpolicy="no-referrer" srcdoc="...">` (strictly omitting `allow-same-origin` so host JWTs and storage remain unreachable).

### Mode B — Live Web URL (`playable_url`)
No artifact upload is needed when a webpage or Vite/Three.js app is served at a local or public `http(s)://` URL. Post `POST /v1/rooms/{roomId}/events` directly with `payload.attachment`:

```json
{
  "workspace_id": "ws_default",
  "client_msg_id": "bot-url-001",
  "hop_count": 1,
  "text": "已生成互动网页《互动数据看板》，点击即可打开。",
  "payload": {
    "attachment": {
      "media_kind": "playable_url",
      "filename": "app.example.com",
      "content_type": "text/uri-list",
      "size": 0,
      "url": "https://app.example.com/demo/",
      "entry_url": "https://app.example.com/demo/",
      "title": "互动数据看板",
      "poster_artifact_id": "art_poster_optional",
      "aspect_ratio": 1.6
    }
  }
}
```

- **Cross-Origin Isolation**: Only `https://` and `http://` URLs (without `oim_ses_` session tokens) are accepted. Cross-origin URLs mount with `sandbox="allow-scripts allow-same-origin allow-forms allow-pointer-lock"` so multi-file ES modules, relative assets, and the webpage's own origin storage work normally while Browser Same-Origin Policy isolates `AgenticIM`; same-origin URLs drop `allow-same-origin`.
- **Business-Agnostic Platform Boundary**: `AgenticIM` strictly provides the generic HTML/URL message carrier and injects no `window.AgenticIM` SDK, game score, or business callback API into sandboxed pages. When an HTML page (such as a game with leaderboards or a multi-user web tool) wants to report state or publish results back into the group chat, it communicates directly over normal `https:`/`http:`/`ws:`/`wss:` requests with the Bot owner's own endpoint/service, and the Bot posts regular room messages via `POST /v1/rooms/{roomId}/events`.
- **Generic Draft Sharing (`openim:draft`)**: Sandboxed `playable_html` / `playable_url` pages may optionally emit a generic `{ type: "openim:draft", text: "..." }` `window.postMessage` to pre-fill the host chat composer with user-editable text (never auto-sent without explicit human confirmation).

### Mode C — Unified Desktop Bridge (`agentic-bridge`) + Skills (`agentic-im-bot-reply` & `agentic-im-copilot`)
External desktop coding agents (such as **Codex CLI** and **OpenClaw**) connect through the single zero-dependency Go binary `bridges/agentic-bridge` without ever receiving `OPENIM_BOT_KEY`:
- **`agentic-bridge daemon`** drives `codex exec` / `exec resume` and `openclaw agent --json` with per-room FIFO serialization, live WS streaming heartbeats, attachment downloads, deferred sequential ACK, `is_owner` + `reply_ancestors` context injection, and a loopback room-scoped callback (`$OPENIM_TASK_API_URL`) governed by [skills/agentic-im/SKILL.md](../skills/agentic-im/SKILL.md) (converting stdout directives or `$OPENIM_OUTPUT_DIR/{playable.json,index.html}` into `playable_html` / `playable_url` cards).
- **`agentic-bridge mcp`** exposes 6 lean stdio JSON-RPC 2.0 tools (`im_list_rooms`, `im_read_messages`, `im_send_message`, `im_upload_artifact`, `im_ask_approval`, `im_room_app`) for active Codex/OpenClaw/IDE sessions using Bot Keys or scoped Delegation Keys, governed by [skills/agentic-im/SKILL.md](../skills/agentic-im/SKILL.md).
