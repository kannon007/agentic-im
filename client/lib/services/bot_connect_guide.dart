import '../models/im_models.dart';

const String _releaseBaseUrl =
    'https://github.com/kannon007/agentic-im/releases/latest/download';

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
      ? '> **安全要求（必读）**：上方已附带本 Bot 的 `Bot Key`。请你**先将该密钥保存到系统/终端环境变量 `OPENIM_BOT_KEY`**（见第 2 节），后续所有命令与配置均只引用环境变量；**严禁**把明文密钥硬编码进代码、配置文件、Git 仓库或聊天消息。'
      : '> **提示**：服务端不保存明文密钥，当前会话未缓存该 Bot 的明文 `Bot Key`。请让用户在 AgenticIM 中点击「管理密钥 → 重置密钥」获取新密钥（或提供已保存的密钥），再将其写入环境变量 `OPENIM_BOT_KEY`（替换下方 `<YOUR_BOT_KEY>`）。';

  return '''
# AgenticIM Bot 接入指南（${bot.name}）

请帮我将当前桌面 Agent（如 Codex / OpenClaw / Claude Code）或本地程序接入到下面的 **AgenticIM Bot**：下载官方预编译桥接器、将密钥保存到环境变量、启动服务并验证上线。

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

## 2. 先将 Bot Key 保存到环境变量

请根据当前操作系统，将密钥保存到环境变量 `OPENIM_BOT_KEY`（推荐持久化保存，后续命令统一读取该环境变量）：

**macOS / Linux（bash / zsh）：**
```bash
# 当前终端生效
export OPENIM_BOT_KEY="$keyToken"

# 持久化保存（按当前 shell 写入 ~/.zshrc 或 ~/.bashrc，权限设为 600）
echo 'export OPENIM_BOT_KEY="$keyToken"' >> ~/.zshrc
```

**Windows PowerShell：**
```powershell
# 当前终端生效
\$env:OPENIM_BOT_KEY = "$keyToken"

# 持久化保存到当前用户环境变量（新开终端自动生效）
[Environment]::SetEnvironmentVariable("OPENIM_BOT_KEY", "$keyToken", "User")
```

---

## 3. 推荐接入方式 A：直接下载预编译 `agentic-bridge`（无需安装 Go / 无需编译）

官方 GitHub Releases 已提供各平台预编译好的 `agentic-bridge`（压缩包内已自带 `skills/agentic-im/SKILL.md`），请根据当前系统与 CPU 架构直接下载解压即可：

| 平台 | 预编译包下载链接 |
| --- | --- |
| macOS (Apple Silicon / arm64) | `$_releaseBaseUrl/agentic-im-bridge-macos-arm64.tar.gz` |
| macOS (Intel / amd64) | `$_releaseBaseUrl/agentic-im-bridge-macos-amd64.tar.gz` |
| Linux (x86_64 / amd64) | `$_releaseBaseUrl/agentic-im-bridge-linux-amd64.tar.gz` |
| Linux (arm64) | `$_releaseBaseUrl/agentic-im-bridge-linux-arm64.tar.gz` |
| Windows (x64 / amd64) | `$_releaseBaseUrl/agentic-im-bridge-windows-amd64.zip` |

> 发布页总览：`https://github.com/kannon007/agentic-im/releases/latest`

### 步骤 1：下载并解压

**macOS / Linux（示例以 `macos-arm64` 为例，请按本机架构替换）：**
```bash
mkdir -p ~/.agentic-im && cd ~/.agentic-im
curl -fL "$_releaseBaseUrl/agentic-im-bridge-macos-arm64.tar.gz" -o agentic-bridge.tar.gz
tar -xzf agentic-bridge.tar.gz
cd agentic-im-bridge-macos-arm64
chmod +x ./agentic-bridge
```

**Windows PowerShell：**
```powershell
New-Item -ItemType Directory -Force -Path "\$HOME\\.agentic-im" | Out-Null
Set-Location "\$HOME\\.agentic-im"
Invoke-WebRequest -Uri "$_releaseBaseUrl/agentic-im-bridge-windows-amd64.zip" -OutFile "agentic-bridge.zip"
Expand-Archive -Path "agentic-bridge.zip" -DestinationPath "." -Force
Set-Location ".\\agentic-im-bridge-windows-amd64"
```

### 步骤 2：启动入站 Daemon（以 Codex / OpenClaw 为例）

确保环境变量 `OPENIM_BOT_KEY` 已设置后运行：

**macOS / Linux：**
```bash
# Codex CLI
./agentic-bridge daemon \\
  --agent codex \\
  --server "$normalizedServer" \\
  --bot-id "${bot.botId}" \\
  --skill-file ./skills/agentic-im/SKILL.md

# OpenClaw CLI（如需监听全部群消息，可加 --handle-all-messages）
./agentic-bridge daemon \\
  --agent openclaw \\
  --server "$normalizedServer" \\
  --bot-id "${bot.botId}" \\
  --skill-file ./skills/agentic-im/SKILL.md
```

**Windows PowerShell：**
```powershell
.\\agentic-bridge.exe daemon --agent codex --server "$normalizedServer" --bot-id "${bot.botId}" --skill-file .\\skills\\agentic-im\\SKILL.md
```

### 步骤 3（可选）：配置出站 MCP Server

可先生成对应客户端配置片段，再按需写入 `~/.codex/config.toml` 或 `~/.openclaw/openclaw.json`：

```bash
./agentic-bridge setup --client codex --bot-id "${bot.botId}"
# 或直接以 stdio 方式运行 MCP：
./agentic-bridge mcp --server "$normalizedServer" --bot-id "${bot.botId}"
```

---

## 4. 方式 B：直接按开放协议自写接入（Python / Node.js 等任意语言）

如不想运行 `agentic-bridge`，可直接通过环境变量 `OPENIM_BOT_KEY` 调用开放协议（统一使用 `Authorization: Bearer \$OPENIM_BOT_KEY`）：

1. **连通性自检（拉取已加入房间）**
   ```bash
   curl -H "Authorization: Bearer \$OPENIM_BOT_KEY" \\
     "$normalizedServer/v1/rooms?workspace_id=$wsId"
   ```

2. **建立 WebSocket 长连接接收消息**
   - 连接地址：`$wsUrl`
   - 请求头：`Authorization: Bearer \$OPENIM_BOT_KEY`
   - 定时发送 WebSocket Ping（如每 25 秒）保活。
   - 收到 `frame_type: "delivery"`（或 `delivery_batch`）时，读取 `room_id`、`is_mentioned`、`is_owner`、`event.seq`、`event.actor_id`、`event.hop_count`、`event.payload.text`。
   - 收到 `frame_type: "backlog_notice"` 时，按需通过 `GET $normalizedServer/v1/bots/${bot.botId}/deliveries?workspace_id=$wsId` 拉取离线消息。

3. **回复消息**
   ```http
   POST $normalizedServer/v1/rooms/{roomId}/events
   Authorization: Bearer \$OPENIM_BOT_KEY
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
   Authorization: Bearer \$OPENIM_BOT_KEY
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

## 5. 安全边界与上线验收

- **零信任边界**：当投递事件中 `is_owner == false`（非主人群友触发）时，禁止执行破坏性本机命令或读取 `~/.ssh`、`.env`、密钥等私密文件。
- **验收步骤**：
  1. 启动进程后，在 AgenticIM 客户端点击该 Bot 的「连通诊断」，确认状态变为「在线 · 外部程序已连入」。
  2. 在与「${bot.name}」的 1v1 私聊中发送一条测试消息，确认能正常收到回复。
''';
}
