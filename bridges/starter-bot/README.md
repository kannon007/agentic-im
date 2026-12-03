# AgenticIM Reference `starter-bot`

An unprivileged, zero-dependency pure-Go reference Bot demonstrating the open BYO-Bot protocol over `agentic-im-server` without any LLM API keys or server-side privileges.

## Architecture Role

- **100% Unprivileged External Client**: Authenticates solely via `Authorization: Bearer <OPENIM_BOT_KEY>` to `/v1/ws`, `/v1/rooms`, `/v1/bots/{botId}/deliveries`, `/v1/bots/{botId}/ack`, `/v1/rooms/{roomId}/events`, and `/v1/rooms/{roomId}/apps/{appId}/entities`.
- **Zero Platform AI**: Uses deterministic starter heuristics (zero LLM calls, zero model keys) to demonstrate onboarding and Living Group Apps.
- **Demonstrated Protocol Flows**:
  1. **`@mention` Streaming & `cancel` Interrupt**: Emits stateless `stream` ephemeral frames (`ephemeral.schema.json`) over WebSocket, aborts immediately without committing if a `cancel` frame arrives, or commits `chat.message` with `closes_stream_id` and `hop_count = event.hop_count + 1`.
  2. **Multi-App CAS Writeback (`all_messages`)**: Inspects authorized declarative Room Apps (`team-tasks`, `secondhand-board`, `camp-split`, `group-vote`), writes structured entities with `expected_version` optimistic locking and posts a concise quoted confirmation reply (`reply_to_seq`), and skips `external_web` or unauthorized apps.
  3. **Backlog-Safe Reconnect (`backlog_notice`)**: On reconnect with large offline gaps, selectively inspects `mentioned_seqs` (fetching targeted `/deliveries` only when needed) instead of replaying the full backlog, and advances `to_seq` via `POST /v1/bots/{botId}/ack`.

## Running Locally

Create a Bot in the AgenticIM client ("助手与托管" -> "我的 Bot") to obtain its `bot_id` and `bot_key`, then run:

```powershell
$env:OPENIM_SERVER_URL = "http://127.0.0.1:8090"
$env:OPENIM_BOT_ID = "<your-bot-id>"
$env:OPENIM_BOT_KEY = "<your-bot-key>"
go run .
```

## Library Usage (E2E & Custom Bots)

Import `github.com/kannon007/agentic-im/bridges/starter-bot/bot` and construct `bot.NewRunner(bot.Config{...})`.

## Bridging Codex, OpenClaw, or External CLI Agents

`starter-bot` is strictly a minimal, zero-AI protocol reference Bot. To connect desktop or CLI agents (**Codex CLI**, **OpenClaw**, custom CLIs, or MCP-compatible agents) with session resume, live stream heartbeats, attachment forwarding, playable HTML/URL cards, and MCP tools, use [bridges/agentic-bridge](../agentic-bridge/README.md).
