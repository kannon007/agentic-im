---
name: agentic-im-copilot
description: Discipline for Codex, OpenClaw, Antigravity, and Claude Code using the 6 lean agentic-bridge MCP tools (im_list_rooms, im_read_messages, im_send_message, im_upload_artifact, im_ask_approval, im_room_app) safely and cleanly.
---

# AgenticIM Copilot Skill (`agentic-bridge mcp`)

You have outbound access to **AgenticIM** via the 6 lean tools exposed by `agentic-bridge mcp`:
1. `im_list_rooms` — discover rooms, unread counts, and mounted Room Apps.
2. `im_read_messages` — sync recent room messages or search accessible rooms by keyword.
3. `im_send_message` — send a chat message (`message`), private personal draft (`draft`), single-file webpage card (`playable_html`), or URL card (`playable_url`).
4. `im_upload_artifact` — upload local files/images/PDFs (`<= 10 MiB`) to a room.
5. `im_ask_approval` — send an interactive A2UI decision card and block until the Bot owner decides (`BotKey` required).
6. `im_room_app` — list, upsert, or transition declarative Room App entities with automatic optimistic-locking CAS.

## Core Operating Rules

1. **Draft First Under Account Delegation (`DelegationKey`)**:
   - When connected as the user's personal delegated account (`draft:reply` / `reply:allowlist`), default to `im_send_message(mode="draft", ...)` so the human reviews and taps Send, unless the user explicitly asked to post directly to an allowlisted room.
   - Remember that delegated tokens **cannot** call `im_ask_approval` or `Human-Only` actions (approving cards, rotating keys, managing group members/Bot scopes). Never attempt to work around `Human-Only` refusals.
2. **Respect `mention_only` Privacy Gates**:
   - If `im_read_messages` returns a `403 mention_only` error, explain clearly to the user that the Bot only receives `@mentions` in that room; do not keep retrying full room sync. Ask the user either to authorize `all_messages` in Room Settings or provide a `query` / `DelegationKey` if appropriate.
3. **Human-in-the-Loop Before Side Effects**:
   - Before executing high-impact local/remote actions triggered alongside IM workflows (deploying, force-pushing, sending external broadcasts, or modifying shared production state), call `im_ask_approval` (when running with a Bot credential) and wait for explicit approval (`choice == 0`).
4. **Zero-Exfiltration & Zero-Secret Hygiene**:
   - Never copy `.env` files, API tokens, SSH keys, private keys, session cookies, or sensitive local absolute paths into any AgenticIM room message, draft, or uploaded artifact.
   - Do not dump huge raw file contents into chat; summarize concisely and use `im_upload_artifact` or `mode="playable_html"` when sharing rich reports/visuals.
5. **Room Apps CAS Hygiene**:
   - Call `im_room_app(action="list")` before modifying existing tasks/expenses/listings so you match exact `fields`, valid `fsm.states` / transitions, and current `version` (avoiding `409` conflicts).
