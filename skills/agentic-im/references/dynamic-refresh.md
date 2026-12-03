# Pattern: LLM Capture + Zero-Token Periodic Refresh

Declarative Room Apps (`AppSpec`) excel at structured group state with native 60/120fps rendering and 1-click "locate original message" (`source_seq`). When a field changes continuously over time (stock gains, crypto prices, sports scores, CI build status, shipment status), **never run an LLM every minute to refresh numbers**.

## Recommended Two-Layer Split

1. **Unstructured human chat -> LLM (once per pick/item)**:
   - Use `agentic-bridge daemon --handle-all-messages` so the LLM understands natural chat ("今天看看宁德时代，感觉企稳了"), resolves the canonical identifier (`sz300750`), fetches the initial public value, writes the entity with a **deterministic `entity_id`** (e.g. `pick-sz300750-20261202`) + `source_seq`, and outputs 1 concise confirmation line (auto-quoted via `reply_to_seq`; casual chatter outputs `[NO_REPLY]`).
2. **Numeric / status updates -> 0-Token External Script (every 1–5 min)**:
   - Run a tiny external script (see `scripts/refresh_quotes.py`) using only the Bot's `OPENIM_BOT_KEY` against the standard `v1` REST API:
     1. `GET /v1/rooms/{roomId}/apps/{appId}/entities` — list active items (`status == "交易中"` / `"进行中"`).
     2. Batch-fetch fresh data from the external public API in **one** HTTP call.
     3. Recompute derived template fields (e.g., `change_pct`, `since_pick`, per-member `pickers[].metric`, and `pickers_summary` such as `"林远"` / `"林远、苏晴"` / `"林远、苏晴 +2"` for pure A2UI `surface.item_template` rendering).
     4. **Diff-check before writing**: skip items whose rendered fields did not change (0 wasted IM events outside market hours or when idle).
     5. `POST /v1/rooms/{roomId}/apps/{appId}/entities` with `expected_version` (CAS) — completely silent `state_only` in-place update without posting any chat message.
     6. Transition `status` automatically when a terminal condition is met (e.g., market close -> `红榜`/`绿榜`).

## Why This Respects AgenticIM Architecture

- **Zero Platform AI & Zero Kernel Bloat**: `agentic-im-server` and `client` stay 100% business-agnostic — declarative `surface.item_template` uses only standard field types (`string`, `array`, `enum`) and whitelisted A2UI primitives (no client-side HTTP components).
- **Zero LLM Token Burn**: Continuous refreshes cost 0 tokens.
- **Bounded Event Log**: Diff-gating + `maxUndoStackPerRoom` prevent event or memory bloat.
- **When to use `external_web` instead**: If you need sub-second tick animations, rich candlesticks, or custom visual dashboards, mount an `external_web` sandboxed page that polls the data source directly from the browser.
