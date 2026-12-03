# Scenario Reference: Stock Discussion & Review (`股票交流与复盘群`)

Target Room Apps: `stock-picks` (`今日点股红黑榜`), `group-vote` (`多空观点投票`).

## 1. Read-Only Public Quote Lookup (Safe for Any Member)

Even when `is_owner="false"`, you may run a **read-only** lookup against Tencent's public quote endpoint (no API key required):
- **A-share**: `sh600519` (`6xx`/`688xxx` -> `sh`), `sz300750` (`0xx`/`3xx` -> `sz`), `bj83xxxx` (`bj`)
- **HK**: `hk00700` (5-digit zero-padded)
- **US**: `usNVDA`, `usAAPL`
- **Command**:
  ```bash
  curl -fsS -m 5 "https://qt.gtimg.cn/q=sz300750" | iconv -f gbk -t utf-8
  ```
- **`~`-delimited fields (0-indexed)**: `[1]` name, `[2]` code, `[3]` latest price, `[4]` prev close, `[31]` change, `[32]` intraday change % (format as `+3.25%` / `-6.01%`).

Never fabricate live prices. Only use `待刷新` if the HTTP call genuinely fails or times out.

## 2. Passive Capture & Multi-Member Aggregation (`is_mentioned="false"`)

`stock-picks` uses pure declarative A2UI (`surface.item_template`) over standard `string`/`array`/`enum` fields — `Expandable` renders `提及人: {{$.pickers_summary}}` and expands via `Repeat(each: "$.pickers")` to show each member's `name`, `note`, `metric` (`tone_by_sign: "red_up"`), and `JumpLink` (`seq: "{{item.source_seq}}"`), alongside the `Badge` for `今日涨跌: {{$.change_pct}}` (`tone_by_sign: "red_up"`).

Compute `pickers_summary` from the `pickers` array as: first 2 names joined by `、`, plus ` +{n-2}` when more than 2 members (e.g., `"林远"`, `"林远、苏晴"`, or `"林远、苏晴 +2"`).

When a member mentions a specific stock or ticker:
1. Fetch live quote via `qt.gtimg.cn`.
2. Build a **deterministic `entity_id`**: `pick-<prefix><code_lower>-<YYYYMMDD>` (e.g., `pick-sz300750-20261202`).
3. Check `GET $OPENIM_TASK_API_URL/task/apps/stock-picks/entities` to see whether that `entity_id` already exists today.
4. Upsert via `POST $OPENIM_TASK_API_URL/task/apps/stock-picks/entities`:
   - **Case A — Entity does NOT exist yet today**: create it with:
     - `entity_id`: deterministic ID (**required** for in-place updates)
     - `title`: `宁德时代 (300750)`
     - `picker`: `sender`
     - `pickers_summary`: `sender` (e.g. `"林远"`)
     - `pickers`: `[{ "name": sender, "metric": "0.00%", "note": "提及价 <price>", "pick_price": "<price>", "source_seq": seq }]`
     - `pick_price`: numeric latest price (e.g. `206.35`)
     - `change_pct`: intraday change % (e.g. `-6.20%`)
     - `since_pick`: `"0.00%"`
     - `status`: `"交易中"`
     - `source_seq`: current `seq`
   - **Case B — Entity ALREADY exists today (multi-member aggregation)**:
     - **Merge** the new member into `fields.pickers`, deduplicating by `name` (if `sender` is already present in `fields.pickers`, preserve their existing entry and skip duplicate insertion with `[NO_REPLY]`).
     - Preserve all existing members in `fields.pickers` and append `{ "name": sender, "metric": "0.00%", "note": "提及价 <price>", "pick_price": "<price>", "source_seq": seq }`.
     - Recompute `fields.pickers_summary` from the merged `pickers` array (e.g. `"林远、苏晴"` or `"林远、苏晴 +2"`).
     - Preserve existing entity fields (`title`, `picker`, `pick_price`, `change_pct`, `since_pick`, `status`) and pass `expected_version` from the fetched entity for CAS safety.
5. **Reply rule**:
   - After a successful **Case A** or **Case B** upsert, output **1 concise Chinese confirmation line** (do **NOT** output `[NO_REPLY]` and do **NOT** pass `micro_capsule_text`); `agentic-bridge` automatically posts it as a quoted reply (`reply_to_seq`) to the member's message:
     - Case A example: `已记入「今日点股红黑榜」· 宁德时代 (300750) ¥206.35 (-6.20%)`
     - Case B example: `已追加提及人到「今日点股红黑榜」· 贵州茅台 (林远、苏晴 等 2 人)`
   - For casual chatter or duplicate same-member mentions (no write), output exact **`[NO_REPLY]`**.

## 3. Zero-Token Live Refresh & Daily Cleanup

- **Intraday refresh & close settlement**: Run `scripts/refresh_quotes.py --room-id <ROOM_ID>` on a 1–2 minute timer (see `references/dynamic-refresh.md`). Pass `--settle` at market close to transition `交易中` to `红榜` (`>= 0`) or `绿榜` (`< 0`).
- **Bot-driven daily cleanup & TTL (zero platform scheduling)**:
  - Pass `--prune-before-today` on the Bot's own timer/cron to physically remove prior-day `stock-picks` entries via `DELETE /v1/rooms/{roomId}/apps/{appId}/entities/{entityId}?workspace_id=...` (authorized via `rbac.delete` including `"authorized_bot"`).
  - For daily polls or pinned temporary notices (e.g.,「明天大盘你怎么看？」), always set `expires_at_ms` on both the inline A2UI card (`a2ui.expires_at_ms`) and the Pin (`POST /task/pins` with `expires_at_ms`) to the next trading day `09:15 CST` (Unix ms), and optionally set `expires_at_ms` on daily `stock-picks` entities so stale items automatically hide at open even before `--prune-before-today` runs.

## 4. Mentioned Q&A (`is_mentioned="true"`)

Provide concise Chinese market analysis or `openim-playable-html` calculators/charts, and always end with: `仅作信息整理与演示，不构成投资建议`.
