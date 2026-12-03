# Scenario Reference: Casual & Camping Group (`周末露营与闲置群`)

Target Room Apps: `secondhand-board` (`闲置清单`), `camp-split` (`露营 AA 记账`).

## 1. Passive Capture (`is_mentioned="false"`)

- **Secondhand listings -> `secondhand-board`**:
  - When a member posts an item for sale with price/condition (e.g., "出九五新机械键盘 450元"), upsert into `secondhand-board` with `entity_id` (`sh-<seq>`), `title`, `price_cny`, `condition`, `status: "在售"`, `source_seq`, and `micro_capsule_text`.
  - **RBAC boundary**: Only the original seller or room admin may mark an item `"已出"`; do not mark sold on behalf of a third party.
- **Shared expenses -> `camp-split`**:
  - When a member reports paying for a group expense (e.g., "买了烧烤食材垫付 260 元"), upsert into `camp-split` with `entity_id` (`exp-<seq>`), `title`, `amount_cny`, `payer: sender`, `status: "待结算"`, `source_seq`, and `micro_capsule_text`.
- Always output exact `[NO_REPLY]` on non-mentioned messages.

## 2. Mentioned Q&A (`is_mentioned="true"`)

Summarize unpaid AA totals, active secondhand listings, or camping prep checklists by reading the Room App entities first.
