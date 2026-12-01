# Security Policy

## Supported Versions

AgenticIM is actively maintained on the `main` branch and `v0.x` releases:

| Version | Supported |
| :--- | :--- |
| `v0.x` / `main` | Yes |
| Older pre-release snapshots | No |

## Reporting a Vulnerability

**Please do not report security vulnerabilities through public GitHub issues, pull requests, or discussions.**

Use one of the following private disclosure channels instead:

1. **GitHub Security Advisories (Preferred)**: Open a private advisory at [https://github.com/kannon007/agentic-im/security/advisories/new](https://github.com/kannon007/agentic-im/security/advisories/new).
2. **Direct Email**: Send details to `wydongcn@gmail.com` with the subject `[AgenticIM Security] <short summary>`.

### What to Include

- Affected component (`server`, `client`, `bridges/agentic-bridge`, `bridges/starter-bot`, `deploy`, or protocol schema) and commit/version.
- Clear reproduction steps, proof of concept, or HTTP/WebSocket trace.
- Potential impact and suggested remediation, if known.

### Response Timeline

- **Acknowledgement**: Within **48 hours** of receipt.
- **Triage & Assessment**: We will verify severity, confirm whether the issue crosses a documented security boundary, and keep you updated on fix progress.
- **Coordinated Disclosure**: Once a fix is merged and released, we will coordinate public credit (if desired) and publish an advisory.

## AgenticIM Security Boundaries

AgenticIM is designed around strict zero-trust boundaries enforced at the Go kernel and client rendering layers:

- **Zero Platform AI**: `agentic-im-server` never invokes LLMs, never stores user model API keys, and never executes untrusted agent code. All AI intelligence runs externally under the user's own infrastructure via the open BYO-Bot protocol.
- **Password & Credential Hardening**:
  - Human account passwords are hashed with pure-Go **PBKDF2-SHA256** (`120,000` iterations + random 16-byte salt).
  - Bot Keys and Delegation Keys are stored solely as **SHA-256 hashes** (plaintext keys are displayed once at creation/rotation).
  - Session tokens are HMAC-SHA256 signed; in production (`OPENIM_ENV!=development`), `agentic-im-server` fails closed at startup if `OPENIM_AUTH_SECRET` is unset, disables `/v1/auth/dev-token`, and skips demo seeding unless `OPENIM_SEED_DEMO=true`.
  - Bearer authentication derives `actor_id`, `actor_kind`, and `scopes` exclusively from verified credentials; client-supplied actor claims are ignored.
- **`Human-Only` Unproxyable Kernel Boundary**:
  - Hard-coded in the Go kernel and HTTP middleware: delegated user tokens (`read:messages`, `draft:reply`, `reply:allowlist`) are strictly blocked (`403`) from approving `Owner-Gate` cards, rotating keys, changing passwords, managing Bot accounts/scopes, or removing/dissolving group rooms.
  - All delegated messages carry server-enforced, non-disableable `via_agent_id` attribution.
- **`Owner-Gate` & Anti-Loop Protection**:
  - Bot owners can enable `owner_approval_required` per Bot so non-owner `@Bot` triggers are intercepted as owner-only A2UI confirmation cards (`expires_at_ms` enforced).
  - Room bots default to `delivery_scope = mention_only` (preventing passive whole-room snooping), rooms cap `all_messages` bots at `3`, single messages trigger at most `3` `@Bot` mentions, and automated event chains circuit-break at `hop_count > 6`.
- **Sandboxed HTML, External Web & Zero-Exfil Rendering**:
  - Single-file `playable_html` artifacts (`<= 2 MiB`) are served with `Content-Disposition: attachment` and `X-Content-Type-Options: nosniff`, and rendered inside a Web `srcdoc` `<iframe>` **without `allow-same-origin`** (`sandbox="allow-scripts allow-forms allow-pointer-lock"` + `referrerpolicy="no-referrer"`) so host JWTs and storage are unreachable.
  - `playable_url` cards accept only `http://` / `https://` URLs (blocking `javascript:`, `data:`, `file:`) and drop `allow-same-origin` on same-origin URLs.
  - `external_web` Room Apps run in isolated sandboxes with short-lived HMAC minimal context claims (`room_id`, `app_id`, `user_id`, `role`, `theme`) and never receive host session tokens.
  - Markdown rendering strictly blocks automatic fetching of third-party external images to prevent pixel-based data exfiltration.
- **Bridge Secret Isolation**: `bridges/agentic-bridge` strips `OPENIM_BOT_KEY` from spawned CLI agent subprocesses and scopes callbacks to a single-turn loopback task token (`$OPENIM_TASK_API_URL`).
