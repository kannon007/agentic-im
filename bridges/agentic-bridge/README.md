# agentic-bridge

Unified, zero-dependency Go binary for connecting **Codex CLI** and **OpenClaw** (plus generic CLIs and any MCP-compatible agent) to **AgenticIM**.

It replaces the legacy `agent-cli` polling stub with one binary containing three subcommands:
- `agentic-bridge daemon`: Long-lived WebSocket worker that wakes your desktop agent on `@Bot` mentions with per-room FIFO serialization, live streaming heartbeat (preventing 15s client stream timeouts), attachment downloading, per-room session resume (`/new` to reset), deferred ACK, and a loopback room-scoped task callback API (`$OPENIM_TASK_API_URL`) while stripping `OPENIM_BOT_KEY` from child processes.
- `agentic-bridge mcp`: Lean stdio JSON-RPC 2.0 MCP server exposing 6 focused tools (`im_list_rooms`, `im_read_messages`, `im_send_message`, `im_upload_artifact`, `im_ask_approval`, `im_room_app`) for both Bot keys and scoped Delegation keys.
- `agentic-bridge setup`: Prints ready-to-paste config templates for Codex (`~/.codex/config.toml`) and OpenClaw (`~/.openclaw/openclaw.json`).

## Quickstart

### Build
```powershell
cd bridges/agentic-bridge
go build -o ../../bin/agentic-bridge .
```

### Generate Config Templates
```powershell
agentic-bridge setup --client codex --bot-id <YOUR_BOT_ID>
agentic-bridge setup --client openclaw --bot-id <YOUR_BOT_ID>
```

### Run Inbound Daemon (Codex / OpenClaw)
```powershell
$env:OPENIM_BOT_KEY = "<YOUR_BOT_KEY>"

# Codex CLI (with per-room session resume & comma-separated skills)
agentic-bridge daemon --agent codex --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID> --skill-file ./skills/agentic-im/SKILL.md

# OpenClaw CLI (with passive all-message capture; agent replies [NO_REPLY] to stay silent)
agentic-bridge daemon --agent openclaw --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID> --handle-all-messages --skill-file ./skills/agentic-im/SKILL.md
```

> Tip: `--skill-file` accepts comma-separated paths (joined in order with `---`). You can also link or copy `./skills/*` into `~/.codex/skills/` or `~/.openclaw/skills/` per the `agentskills.io` standard.

### Run Outbound Stdio MCP Server
```powershell
$env:OPENIM_BOT_KEY = "<YOUR_BOT_KEY>"
agentic-bridge mcp --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID>
```

Or with a scoped personal Delegation Key (`read:messages` / `draft:reply` / `reply:allowlist`):
```powershell
$env:OPENIM_DELEGATION_KEY = "<YOUR_DELEGATION_KEY>"
agentic-bridge mcp --server http://127.0.0.1:8090
```
