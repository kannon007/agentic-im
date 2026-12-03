# AGENTS.md — AgenticIM Contributor & Agent Guidelines

> **Product Positioning**: **AgenticIM** is an **AI-Native Open-Source Pure IM** (Telegram / WeChat-grade simplicity): **100% Zero Platform AI** in the server kernel, built around crisp messaging and an event-sourced room bus; every user brings their own location-agnostic Bots (`BYO-Bot`, whether on a laptop or in the cloud), optionally delegates their account with scoped tokens, and mounts controlled dual-track Room Apps (`AppSpec` + A2UI 1.0 and sandboxed `external_web`).
> **Stack**: Go 1.24+ (`server/`, `bridges/`) · Flutter / Dart (`client/`) · PostgreSQL 16 / Pebble · JSON Schema (`protocol/`, `apps-registry/`)

---

## 1. Core Product & Zero-AI Kernel Constitution (Non-Negotiable)

1. **Core Primitives (Never Drift Into an "AI Workbench / ERP Dashboard")**:
   - **Pure IM First**: 85% of the viewport must remain pure IM conversation (conversation list + crisp left/right bubbles). Never add persistent multi-column empty dashboards, DevOps/telemetry jargon (e.g., token billing, kernel connection banners), debug dropdowns in user-facing UI, or social read receipts.
   - **BYO-Bot & Scoped Delegation**:
     - **Zero Platform AI**: `agentic-im-server` must **never** call LLMs, store user model API keys, or care where an external Bot runs (Codex CLI, OpenClaw, `agent-autoloop`, or custom scripts on a laptop, home NAS, or cloud server). Onboarding experience is delivered solely via the unprivileged open-source reference Bot (`bridges/starter-bot`).
     - **Mode 1 · Standalone Bot Contacts**: Each user creates and manages their own Bots for 1:1 chats or group rooms. The server defaults to `delivery_scope = mention_only` (protecting group privacy and preventing fan-out storms), while room admins may explicitly grant `all_messages` (capped at `3` per room). Every pushed `BotDelivery` includes `is_mentioned: bool` and `is_owner: bool`; deciding what to reply to is 100% up to the user's Bot.
     - **Mode 2 · Scoped Personal Account Delegation**: Users may issue scoped delegation tokens (`read:messages` / `draft:reply` / `reply:allowlist`; `reply:all` is prohibited by design) for their personal Agent. Delegated messages carry a server-enforced, non-disableable `via_agent_id` attribution badge (`由助手代回` / assistant-replied) to protect social trust.
   - **Living Group Apps (Dual-Track: Declarative Native + Sandboxed External Web)**:
     - Room Apps stay quietly tucked in header pills and open on demand in a slide-over drawer/sheet (rendering only populated states, never empty Kanban columns). Two complementary runtimes coexist per room: **① `declarative`** (`AppSpec` + A2UI 1.0 with additive-only schema evolution and 1-click rollback) and **② `external_web`** (externally hosted custom apps; never inject executable code into the IM runtime—pass only a short-lived HMAC-signed minimal room context and never host session tokens).
     - Room admins assign each Bot a 4-tier `app_capability` (`none` / `write_only` / `propose` / `manage`). High-trust `manage` permits autonomous app creation and evolution with system notices and rollback snapshots. **Regular non-admin members cannot trigger app creation or proposals via `@Bot`**; creation entry points are restricted to room admins or cooldown-gated proactive proposals by authorized Bots.
2. **Document-First Single Source of Truth (SSOT)**:
   - Authoritative design references: [docs/PRODUCT_AND_UI_SPEC.md](docs/PRODUCT_AND_UI_SPEC.md), [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md), [docs/DEV_AND_TEST_PLAN.md](docs/DEV_AND_TEST_PLAN.md), and [prototypes/open-im-prototype.html](prototypes/open-im-prototype.html).
   - For positioning, protocol, or major UI/UX changes, update the authoritative docs/prototype first and align before modifying implementation code.
3. **Zero-Interference Hygiene (Clean Up Obsolete Artifacts Immediately)**:
   - Whenever architecture, protocol, or UI converges or refactors, **delete obsolete docs, dead UI/code, legacy stubs, and stray background processes in the same change** so no dual mental models or dead code linger in the repository.

---

## 2. Engineering Discipline & Quality Guardrails

- **Subtraction & Style-First UI Discipline**: Challenge unnecessary scope before coding; prefer lean, maintainable solutions. For major UI changes, align with the locked Modern Pure Light visual tokens and prototype rather than bolting on ad-hoc patches.
- **Modular Design & File Size Iron Law (No God Files)**: Production source files (`.go`, `.dart`, `.py`) should target `<= 500` lines and **must never exceed `800` lines** (excluding generated code, static vector/icon tables, and `*_test.*` suites). Any feature or edit that would push a production file above `800` lines must decompose it into cohesive, pattern-driven modules (Go domain/handler/repository files, Dart bounded-context slices / composite widgets / strategy helpers) in the same change.
- **End-to-End Verification Discipline (No Fake Closed Loops)**: Never substitute keyword regexes or hardcoded mock responses for real end-to-end flows. Clearly mark any capability not yet verified against real WebSocket, Pebble/PostgreSQL storage, and real external Bots as pending until proven end-to-end.
- **Zero Plaintext Secrets & Portable Paths**: Never commit passwords, private keys, API tokens, or machine-specific local home-directory paths in code, comments, config examples, or docs. Keep production auth fail-closed (`OPENIM_AUTH_SECRET` required when `OPENIM_ENV!=development`).
- **Resource & Quota Hygiene**: Clean up local test processes after debugging; preserve bounded WebSocket buffers, rate limiters, and `backlog_notice` offline pagination so reconnects never cause runaway resource or LLM quota burn.

---

## 3. Security & Architecture Invariants (Zero-Trust)

1. **Root-Cause Fixes & Git History Awareness**: Fix bugs by tracing state machines and data flows to their root cause—never swallow errors with empty `try/catch` blocks. Check `git log` before large refactors to understand existing defensive invariants.
2. **Zero-Context Maintainability**: Keep modules cohesive, clearly named, and free of hidden global state so any new contributor can understand a package quickly without prior conversation history.
3. **`Owner-Gate` & `Human-Only` Unproxyable Boundary**:
   - Each Bot has an owner-controlled `owner_approval_required` flag: when enabled, non-owner `@Bot` triggers are converted by the server into owner-only interactive confirmation cards (`expires_at_ms` enforced) and delivered only after human owner approval.
   - **`Human-Only` Boundary (Hard-Coded in Go Kernel & Middleware)**: Delegated Agent tokens are **never permitted** to approve `Owner-Gate` cards, change passwords or rotate keys, kick members / dissolve rooms, or grant/modify Bot permissions.
4. **Anti-Loop, Anti-Spam & HTML/Web Sandbox Isolation**:
   - Automated room events carry a monotonically increasing `hop_count` (circuit-broken at `> 6`), and a single message triggers at most `3` `@Bot` mentions. Proactive Bot app proposals are server-side cooldown-gated (1 per Bot per room per 24h; 7d mute if declined).
   - Declarative Room Apps allow only Schema-validated `AppSpec` and controlled A2UI components—external Bots may never inject arbitrary executable HTML/JS into the IM runtime.
   - Chat messages may carry generic interactive HTML (`playable_html`, `<= 2 MiB`) or interactive URL (`playable_url`, `http://`/`https://` only) cards with external CDN/media/API resource loading allowed. AgenticIM acts strictly as a business-agnostic message carrier (pages communicate directly with the Bot owner's own service rather than through any injected IM SDK) and strictly isolates host credentials:
     - Single-file `playable_html` runs in a `srcdoc` sandbox **without `allow-same-origin`**, and the server always serves `.html` downloads with `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff`.
     - `playable_url` grants `allow-same-origin` only when strictly cross-origin (dropping `allow-same-origin` if same-origin) and blocks `javascript:`, `data:`, and `file:` schemes.
     - `external_web` Room Apps run in isolated containers with only short-lived HMAC-signed minimal room context and block dangerous URL schemes.
   - Markdown rendering must never auto-fetch third-party external images (degrade to clickable links to block pixel exfiltration).
5. **Workspace Isolation**: Keep temporary exploration scripts and local test data inside `scratch/` or `data/` (both `.gitignore`d)—never pollute tracked source trees.
