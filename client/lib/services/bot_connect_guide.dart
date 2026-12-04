import '../models/im_models.dart';

/// Derives the Bot WebSocket endpoint (`ws://` or `wss://`) from [serverUrl].
String deriveBotWebSocketUrl(
  String serverUrl, {
  String workspaceId = 'ws_default',
}) {
  final trimmed = serverUrl.trim().replaceAll(RegExp(r'/+$'), '');
  final wsId = workspaceId.trim().isEmpty ? 'ws_default' : workspaceId.trim();
  final uri = Uri.tryParse(trimmed);
  if (uri == null || uri.host.isEmpty) {
    return '$trimmed/v1/ws?workspace_id=$wsId';
  }
  final scheme = switch (uri.scheme.toLowerCase()) {
    'https' || 'wss' => 'wss',
    _ => 'ws',
  };
  final basePath = uri.path.replaceAll(RegExp(r'/+$'), '');
  return uri
      .replace(
        scheme: scheme,
        path: '$basePath/v1/ws',
        queryParameters: {'workspace_id': wsId},
      )
      .toString();
}

/// Builds a self-contained Markdown onboarding guide that users can paste
/// directly into a desktop AI agent (Codex, OpenClaw, Claude Code, Cursor, etc.)
/// to connect an external Bot to AgenticIM.
String buildBotConnectGuideMarkdown({
  required BotAccount bot,
  required String serverUrl,
  String workspaceId = 'ws_default',
}) {
  final normalizedServer = serverUrl.trim().replaceAll(RegExp(r'/+$'), '');
  final wsId = workspaceId.trim().isEmpty ? 'ws_default' : workspaceId.trim();
  final wsUrl = deriveBotWebSocketUrl(normalizedServer, workspaceId: wsId);
  final hasKey = bot.botKey.trim().isNotEmpty;
  final keyToken = hasKey ? bot.botKey.trim() : '<YOUR_BOT_KEY>';
  final keyNotice = hasKey
      ? '> 已自动填入本次会话的 Bot Key；请通过环境变量 `OPENIM_BOT_KEY` 注入，切勿提交到 Git 仓库或发到聊天窗口。'
      : '> 当前会话未缓存明文 Bot Key：请让用户在 AgenticIM「管理密钥」弹窗中复制真实密钥并替换下方 `<YOUR_BOT_KEY>`（切勿写入 Git 或聊天窗口）。';

  return '''
# AgenticIM Bot 接入指南（${bot.name}）

请帮我将当前桌面 Agent（如 Codex / OpenClaw / Claude Code）或本地脚本接入到下面的 **AgenticIM Bot**，完成环境配置、启动连通并验证上线。

## 1. 连接参数

| 字段 | 值 |
| --- | --- |
| Server URL | `$normalizedServer` |
| WebSocket URL | `$wsUrl` |
| Workspace ID | `$wsId` |
| Bot Name | `${bot.name}` |
| Bot ID | `${bot.botId}` |
| Bot Key | `$keyToken` |

$keyNotice

---

## 2. 推荐接入方式 A：使用 `agentic-bridge` 桥接 Codex / OpenClaw / MCP

`agentic-bridge` 是官方零依赖 Go 桥接器，内置入站 WebSocket 守护进程（支持流式输出心跳、按群会话续接、附件下载）和出站 stdio MCP Server。

### 步骤 1：获取并编译 `agentic-bridge`

```bash
git clone https://github.com/kannon007/agentic-im.git
cd agentic-im/bridges/agentic-bridge
go build -o ../../bin/agentic-bridge .
```

> 若当前机器已在 `agentic-im` / `open-im` 仓库内，直接进入 `bridges/agentic-bridge` 编译即可。

### 步骤 2：启动入站 Daemon（以 Codex / OpenClaw 为例）

macOS / Linux:
```bash
export OPENIM_BOT_KEY="$keyToken"

# Codex CLI
./bin/agentic-bridge daemon \\
  --agent codex \\
  --server "$normalizedServer" \\
  --bot-id "${bot.botId}" \\
  --skill-file ./skills/agentic-im/SKILL.md

# OpenClaw CLI（如需监听全部群消息，可加 --handle-all-messages）
./bin/agentic-bridge daemon \\
  --agent openclaw \\
  --server "$normalizedServer" \\
  --bot-id "${bot.botId}" \\
  --skill-file ./skills/agentic-im/SKILL.md
```

Windows PowerShell:
```powershell
\$env:OPENIM_BOT_KEY = "$keyToken"
.\\bin\\agentic-bridge.exe daemon --agent codex --server "$normalizedServer" --bot-id "${bot.botId}" --skill-file .\\skills\\agentic-im\\SKILL.md
```

### 步骤 3（可选）：配置出站 MCP Server

可先生成对应客户端配置片段，再按需写入 `~/.codex/config.toml` 或 `~/.openclaw/openclaw.json`：

```bash
./bin/agentic-bridge setup --client codex --bot-id "${bot.botId}"
# 或直接以 stdio 方式运行 MCP：
./bin/agentic-bridge mcp --server "$normalizedServer" --bot-id "${bot.botId}"
```

---

## 3. 方式 B：直接按开放协议自写接入（Python / Node.js / Go 均可）

如果当前环境没有 Go，或你想直接编写轻量脚本接入，只需使用统一请求头 `Authorization: Bearer \$OPENIM_BOT_KEY`：

1. **连通性自检（拉取已加入房间）**
   ```bash
   curl -H "Authorization: Bearer $keyToken" \\
     "$normalizedServer/v1/rooms?workspace_id=$wsId"
   ```

2. **建立 WebSocket 长连接接收消息**
   - 连接地址：`$wsUrl`
   - 请求头：`Authorization: Bearer $keyToken`
   - 定时发送 WebSocket Ping（如每 25 秒）保活。
   - 收到 `frame_type: "delivery"`（或 `delivery_batch`）时，解析：
     - `room_id`、`is_mentioned`、`is_owner`
     - `event.seq`、`event.actor_id`、`event.hop_count`、`event.payload.text`
   - 收到 `frame_type: "backlog_notice"` 时，按需通过 `GET $normalizedServer/v1/bots/${bot.botId}/deliveries?workspace_id=$wsId` 拉取离线消息。

3. **回复消息**
   ```http
   POST $normalizedServer/v1/rooms/{roomId}/events
   Authorization: Bearer $keyToken
   Content-Type: application/json

   {
     "workspace_id": "$wsId",
     "text": "你好，我已成功接入 AgenticIM！",
     "reply_to_seq": 12,
     "hop_count": 1
   }
   ```
   > 自动化回复务必传递 `hop_count = event.hop_count + 1`（服务端超过 6 跳自动熔断，防止 Bot 死循环）。

4. **确认消费（ACK）**
   ```http
   POST $normalizedServer/v1/bots/${bot.botId}/ack
   Authorization: Bearer $keyToken
   Content-Type: application/json

   {
     "workspace_id": "$wsId",
     "room_id": "{roomId}",
     "to_seq": 12
   }
   ```

5. **可选：流式输出**
   通过 WebSocket 发送临时流帧：
   ```json
   {
     "plane": "ephemeral",
     "ephemeral_kind": "stream",
     "room_id": "{roomId}",
     "actor_id": "${bot.botId}",
     "stream_id": "stream-${bot.botId}-12",
     "reply_to_seq": 12,
     "payload": { "delta": "思考中...", "text": "思考中..." }
   }
   ```
   最终提交 `POST /v1/rooms/{roomId}/events` 时携带 `"closes_stream_id": "stream-${bot.botId}-12"` 即可平滑闭合流式气泡。

---

## 4. 安全边界与上线验收

- **零信任边界**：当投递事件中 `is_owner == false`（非主人群友触发）时，禁止执行破坏性本机命令或读取 `~/.ssh`、`.env`、密钥等私密文件。
- **验收步骤**：
  1. 启动进程后，在 AgenticIM 客户端点击该 Bot 的「连通诊断」，确认状态变为「在线 · 外部程序已连入」。
  2. 在与「${bot.name}」的 1v1 私聊中发送一条测试消息，确认能正常收到回复。
''';
}
