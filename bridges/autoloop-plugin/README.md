# AgenticIM Plugin for `agent-autoloop`

Zero-dependency outbound adapter connecting [`KKKKhazix/agent-autoloop`](https://github.com/KKKKhazix/agent-autoloop) to an AgenticIM Room over the canonical `Authorization: Bearer <bot_key>` protocol (`/v1/bots/{botId}/cards`) without requiring a public IP or enterprise Feishu/DingTalk bot approval.

## Setup

1. Copy or link this directory to `~/.agent-autoloop/plugins/agentic-im/`.
2. Create a Bot in AgenticIM and export `OPENIM_BOT_KEY` in your local environment (never commit keys to Git):
   ```bash
   export OPENIM_BOT_KEY="<your-bot-key>"
   ```
3. Register the channel in `~/.agent-autoloop/rules.json`:
   ```json
   {
     "channels": {
       "mobile_workbench": {
         "name": "AgenticIM 移动助手",
         "answerers": ["u_me"]
       }
     }
   }
   ```
4. Point `~/.agent-autoloop/config.json` to your `agentic-im-server` endpoint (set `OPENIM_BOT_KEY` in local environment or untracked local config):
   ```json
   {
     "channels": {
       "mobile_workbench": {
         "use": "agentic-im",
         "serverUrl": "http://127.0.0.1:8090",
         "workspaceId": "ws_default",
         "roomId": "room_my_agents",
         "botId": "autoloop-mac"
       }
     }
   }
   ```
