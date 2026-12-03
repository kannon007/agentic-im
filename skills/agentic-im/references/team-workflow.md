# Scenario Reference: Product & Engineering Group (`产品研发协作群`)

Target Room Apps: `team-tasks` (`群待办清单`), `dev-flags` (`研发立 Flag 墙`).

## 1. Passive Capture (`is_mentioned="false"`)

- **Tasks & Bugs -> `team-tasks`**:
  - When a member raises an actionable bug, follow-up, or work item, check `GET $OPENIM_TASK_API_URL/task/apps/team-tasks/entities` and upsert with deterministic `entity_id` (`task-<slug>-<seq>`), `title`, `assignee`, `note`, `status: "待处理"`, and `source_seq` (do **NOT** pass `micro_capsule_text`).
- **Commitments / Flags -> `dev-flags`**:
  - When a member makes a deadline promise or fun wager (e.g., "今晚十点前搞定压测，搞不定请喝咖啡"), upsert into `dev-flags` with `entity_id` (`flag-<seq>`), `title`, `owner: sender`, `stake`, `status: "进行中"`, and `source_seq`.
  - When the same owner announces success/failure, transition `status` to `"已兑现"` or `"Flag 倒了"`.
- **Reply rule**:
  - After successfully capturing or updating a task/flag, output **1 concise Chinese confirmation line** (e.g., `已收录到「群待办清单」· <title>` or `已立下 Flag · <title>`); `agentic-bridge` automatically posts it as a quoted reply (`reply_to_seq`).
  - For casual chatter with no app write, output exact **`[NO_REPLY]`**.

## 2. Mentioned Q&A (`is_mentioned="true"`)

Answer architecture, debugging, code review, or sprint summary questions concisely in Chinese without exposing host secrets or running unsafe local commands for non-owners.
