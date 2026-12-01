<div align="center">

# AgenticIM

**AI 时代的开源纯净 IM**
*内核零 AI · 全员自带 Bot · 账号分级托管 · 声明式群应用*

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Flutter](https://img.shields.io/badge/Flutter-6%20Platforms-02569B?logo=flutter&logoColor=white)](https://flutter.dev/)
[![CI](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml/badge.svg)](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml)
[![Live Demo](https://img.shields.io/badge/%E5%9C%A8%E7%BA%BF%E4%BD%93%E9%AA%8C-Live_Demo-10B981)](http://117.72.80.125:8081/)

[English](README.md) | **简体中文** | [在线体验](http://117.72.80.125:8081/)

</div>

---

## 在线快速体验

直接访问公共体验服，支持一键注册账号、拉群聊天、体验声明式群应用，也可把你本机的 Codex / OpenClaw 通过 `agentic-bridge` 接进来实测：

- **Web 体验地址**：http://117.72.80.125:8081/

> **提示**：该地址为公共 HTTP 测试环境，请勿发送敏感信息（测试数据可能不定期清理）；语音录制等浏览器权限需在 HTTPS 或 `localhost` 下生效。自用或正式部署请参考下方 60 秒快速启动。

## 为什么做 AgenticIM？

市面上的“AI 聊天工具”往往走向两个极端：要么把你锁死在单一厂商的托管大模型 SaaS 里，要么把团队聊天做成臃肿的工单/OA 运维后台。**AgenticIM** 选择回归纯粹：

- **聊天归于纯粹**：对标 Telegram 与微信的清爽体验——85% 视口聚焦纯粹对话，无常驻多列空看板、无 Token 账单等运维术语、彻底取消制造焦虑的社交已读回执。
- **AI 归于用户**：`agentic-im-server` **100% 零平台内置 AI**，永不调用大模型、永不代管用户 API Key。无论你的 Codex CLI、OpenClaw、`agent-autoloop` 或自定义脚本跑在笔记本电脑、家庭 NAS 还是云服务器，都能通过同一套开放协议位置无关地接入。
- **群聊隐私与边界可控**：群主决定 Bot 能看到多少消息（默认 `mention_only`），Bot 主人可用 `Owner-Gate` 审批非主人触发，个人账号托管严格分级并硬编码 `Human-Only` 红线，轻应用按需在群内生长、平时静默收纳。

## 四大核心原语

1. **Pure IM First（纯净 IM 为本）**：基于 Flutter 的 Modern Pure Light 现代纯净亮色界面，原生 60/120fps 覆盖 **iOS、Android、Windows、macOS、Linux 与 Web** 六端。无勾纯净气泡、真多媒体灯箱/视频/语音、撤回编辑转发、反向分页全文搜索，以及沙箱化通用互动网页/网址卡片（`playable_html` / `playable_url`）。
2. **Zero Platform AI · BYO-Bot（内核零 AI · 全员自带 Bot）**：位置无关的双向 WebSocket + REST 开放协议。群管理员配置推送范围（默认 `mention_only`，或显式开启每群上限 3 个的 `all_messages`），每条 `BotDelivery` 携带 `is_mentioned` 与 `is_owner`，由你的 Bot 自主决定如何响应。长离线重连仅推送单帧 `backlog_notice`，防止重连瞬间烧穿 LLM 额度。
3. **Scoped User Delegation（个人账号分级托管）**：通过细粒度委托密钥（`read:messages`、`draft:reply`、`reply:allowlist`，从设计上禁止 `reply:all`）将本人账号安全交给个人 Agent 协助；代发消息由服务端强制标注不可关闭的 `via_agent_id`（「由助手代回」），所有高危操作受内核级 `Human-Only` 硬红线保护。
4. **Living Group Apps（群聊按需长出轻应用 · 双轨单群多应用）**：同一群聊可同时挂载多个轻应用，平时收纳在顶栏胶囊、点击按需滑出抽屉：
   - **`declarative` 声明式原生应用**（`AppSpec` + A2UI 1.0）：待办清单、群投票、闲置板、AA 记账，支持乐观锁 CAS（`expected_version`）、只增不毁的版本升级与一键回滚。
   - **`external_web` 外部托管自定义应用**：外部独立部署，以隔离沙箱容器挂载，仅传递短效 HMAC 签名最小群上下文（`room_id`、`app_id`、`user_id`、`role`、`theme`），绝不透传主账号凭证。

## 架构总览

`agentic-im-server` 是零 CGo 的 Go 模块化单体内核，通过清晰的三端口抽象（`EventStore`、`StateCache`、`EventBroker`）解耦存储与总线：既可单二进制内置 **Pebble** 零依赖启动，也可仅通过环境变量无缝切换至生产级 **PostgreSQL 16+（`pgx/v5`）**。

```mermaid
flowchart TB
  subgraph Clients["客户端与外部智能生态（内核零 AI）"]
    FL["Flutter 六端纯净客户端\niOS · Android · Win · macOS · Linux · Web"]
    BR["BYO-Bot 与桥接生态\nagentic-bridge (Codex / OpenClaw / MCP)\nstarter-bot · autoloop-plugin · 自定义 Bot"]
    DEL["个人账号分级托管 Agent\nread:messages · draft:reply · reply:allowlist"]
    EXT["外部托管群应用 (external_web)\n隔离沙箱 · 短效 HMAC 最小上下文"]
  end

  subgraph Gateway["零信任接入与无状态实时网关 (server/internal/api)"]
    AUTH["Bearer 强鉴权与令牌桶限流\nPBKDF2-SHA256 · HMAC 会话 · 密钥哈希"]
    REST["HTTP REST v1\nclient_msg_id 幂等 · Range 206 零拷贝媒体"]
    WS["RFC 6455 背压 WebSocket 网关\n按成员隔离推送 · 无状态 stream/cancel/draft"]
  end

  subgraph Kernel["Go 零 AI 事件溯源内核 (server/internal/kernel)"]
    LOCK["256 分片房间读写锁"]
    FSM["核心安全与状态机\nScope / Owner-Gate · Human-Only · hop_count <= 6\nuser_pts 读扩散同步 · 双轨多应用 CAS 与回滚"]
  end

  subgraph Ports["可插拔三端口基础设施 (server/internal/ports)"]
    ES["EventStore\nPebble (单二进制) | PostgreSQL 16 (pgx/v5)"]
    SC["StateCache\nMemory (默认) | Redis (规划)"]
    EB["EventBroker\nMemory (默认) | NATS / Kafka (规划)"]
  end

  FL <-->|"Bearer HTTP / WS"| AUTH
  BR <-->|"BotKey HTTP / WS"| AUTH
  DEL <-->|"DelegationKey"| AUTH
  FL -.->|"短效签名最小上下文"| EXT
  AUTH --> REST
  AUTH --> WS
  REST --> LOCK
  WS --> LOCK
  LOCK --> FSM
  FSM <--> ES
  FSM <--> SC
  FSM <--> EB
```

## 60 秒快速启动

### 方式 A：下载预编译 Release（无需安装 Go / Flutter SDK）

从 [GitHub Releases](https://github.com/kannon007/agentic-im/releases) 下载对应平台的二进制包（`agentic-im-<os>-<arch>`）与预编译 Web 客户端（`agentic-im-web.tar.gz`）：

```bash
# 1. 解压预编译 Web 前端与服务端单二进制
mkdir -p web
tar -xzf agentic-im-web.tar.gz -C web
tar -xzf agentic-im-linux-amd64.tar.gz

# 2. 单进程启动 Pebble 开发服 + 内置 Web 界面
OPENIM_ENV=development OPENIM_WEB_DIR=./web ./agentic-im-linux-amd64/agentic-im-server
```

浏览器打开 **`http://127.0.0.1:8090`** 即可直接使用，全程零编译依赖。

> **客户端形态说明**：`v0.1.x` 预编译优先交付经过全链路实机验收的 **Web 客户端**（完整支持沙箱互动网页 `playable_html`/`playable_url`、外挂群应用与音视频媒体）；原生桌面/移动安装包将在补齐原生 WebView 与音视频采集实机验证后纳入 Release。

### 方式 B：一键 Docker Compose + PostgreSQL 16（自托管推荐，含内置 Web 前端）

```bash
git clone https://github.com/kannon007/agentic-im.git
cd agentic-im

# 1. 配置环境变量（生产模式必填强随机密钥）
cp .env.example .env
# 编辑 .env，设置强随机的 POSTGRES_PASSWORD 和 OPENIM_AUTH_SECRET
# （按需设置 OPENIM_CORS_ORIGINS 限制允许的前端域名）

# 2. 启动 PostgreSQL 16 + agentic-im-server（内置编译好的 Flutter Web UI）
docker compose -f deploy/docker-compose.yml up -d --build

# 3. 健康检查后直接浏览器访问 http://127.0.0.1:8090
curl http://127.0.0.1:8090/healthz
```

> 若仅需极瘦纯 API 后端镜像（约 `25 MB`，跳过 Flutter 构建），在 `.env` 中设置 `OPENIM_DOCKER_TARGET=server`（或 `docker build --target server`）。如需自动签发 Let's Encrypt HTTPS 证书，配置 `OPENIM_DOMAIN=im.example.com` 后运行 `docker compose -f deploy/docker-compose.yml --profile tls up -d`。

### 方式 C：源码本地运行（单二进制 Pebble 开发服 + Flutter 客户端）

**1. 启动 `agentic-im-server`（零外部依赖，内置纯 Go Pebble）：**

```bash
# Linux / macOS
cd server
OPENIM_ENV=development go run ./cmd/agentic-im-server
```

```powershell
# Windows PowerShell
cd server
$env:OPENIM_ENV = "development"
go run ./cmd/agentic-im-server
```

> 在 `OPENIM_ENV=development` 下，服务端默认监听 `http://127.0.0.1:8090`，首次启动自动写入演示群与双轨群应用并开放 `POST /v1/auth/dev-token`。生产模式（`OPENIM_ENV!=development`）下未设置 `OPENIM_AUTH_SECRET` 将直接拒绝启动（Fail-Closed），且默认不写入演示房间（除非显式设置 `OPENIM_SEED_DEMO=true`）。

**2. 启动 Flutter Web / 桌面客户端：**

```bash
cd client
flutter pub get
flutter run -d chrome      # 或：windows | macos | linux
```

## 接入你的 AI Agent

AgenticIM 提供零特权、零外部依赖的 Go 桥接器与参考 Bot，数分钟即可将本地或云端 Agent 接入群聊与私聊。

### 1. `agentic-bridge`（Codex CLI · OpenClaw · Stdio MCP）

从 `bridges/agentic-bridge` 编译统一单二进制桥接器：

```bash
cd bridges/agentic-bridge
go build -o ../../bin/agentic-bridge .
```

在 AgenticIM 客户端中进入 **助手与托管 -> 我的 Bot** 创建 Bot 获取 `BOT_ID` 与 `BOT_KEY`：

```bash
# 生成 Codex (~/.codex/config.toml) 或 OpenClaw (~/.openclaw/openclaw.json) 配置模板
./bin/agentic-bridge setup --client codex --bot-id <YOUR_BOT_ID>
./bin/agentic-bridge setup --client openclaw --bot-id <YOUR_BOT_ID>

# 启动入站 WebSocket 守护进程驱动 Codex CLI（支持按房间会话续接、实时流式心跳与 bot-reply 技能）
export OPENIM_BOT_KEY="<YOUR_BOT_KEY>"
./bin/agentic-bridge daemon \
  --agent codex \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --skill-file bridges/skills/agentic-im-bot-reply/SKILL.md

# 或接入 OpenClaw
./bin/agentic-bridge daemon \
  --agent openclaw \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --skill-file bridges/skills/agentic-im-bot-reply/SKILL.md
```

**启动 6 工具极瘦 Stdio MCP Server**（同时支持 `OPENIM_BOT_KEY` 与分级托管 `OPENIM_DELEGATION_KEY`，配套规范见 `bridges/skills/agentic-im-copilot/SKILL.md`）：

```bash
# 暴露工具：im_list_rooms, im_read_messages, im_send_message, im_upload_artifact, im_ask_approval, im_room_app
./bin/agentic-bridge mcp --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID>
```

> **密钥隔离说明**：`agentic-bridge daemon` 会从子进程环境中剥离 `OPENIM_BOT_KEY`，仅向单轮任务暴露房间隔离的环回回调接口（`$OPENIM_TASK_API_URL`），用于流式回复、附件上传以及 `playable_html` / `playable_url` 互动网页卡片投递。

### 2. `starter-bot`（零 AI 参考协议 Bot）

无需任何大模型 Key 即可完整体验实时流式输出、`cancel` 中断、交互决策卡、多应用并发写入与 `backlog_notice` 断线重连：

```bash
cd bridges/starter-bot
OPENIM_SERVER_URL=http://127.0.0.1:8090 \
OPENIM_BOT_ID=<YOUR_BOT_ID> \
OPENIM_BOT_KEY=<YOUR_BOT_KEY> \
go run .
```

## 安全与零信任模型

AgenticIM 在协议、内核与客户端渲染层全面贯彻零信任边界（详见 [SECURITY.md](SECURITY.md)）：

- **内核 100% 零 AI**：服务端不内置任何大模型，不存储用户模型 API Key，不执行外部注入代码。
- **凭据加固与生产 Fail-Closed**：用户口令采用纯 Go PBKDF2-SHA256（`120,000` 次迭代）；Bot Key 与 Delegation Key 仅存 SHA-256 哈希；生产态必须显式配置 `OPENIM_AUTH_SECRET`（未配置直接拒绝启动）；支持 `OPENIM_CORS_ORIGINS` 白名单与按账号/IP 的令牌桶限流（`429` + `Retry-After`）。
- **`Human-Only` 与 `Owner-Gate`**：内核硬编码拦截托管令牌代批确认卡、轮换密钥、改密码、管理 Bot 权限及解散群聊；Bot 主人可按 Bot 开启非主人触发确认门控。
- **防死循环与防额度击穿**：默认 `mention_only` 隐私隔离、每群最多 `3` 个 `all_messages` Bot、单条消息最多触发 `3` 个 `@Bot`、`hop_count <= 6` 熔断、长离线 `backlog_notice` 分页防刷爆。
- **沙箱化互动网页与防外泄渲染**：单文件 `playable_html` 始终以 `Content-Disposition: attachment` + `X-Content-Type-Options: nosniff` 下发，Web 客户端以**不含 `allow-same-origin`** 的 `srcdoc` 独立沙箱运行；`playable_url` 阻断非 `http(s)` 协议并在同源时降级移除 `allow-same-origin`；`external_web` 仅传短效最小签名上下文；Markdown 渲染严禁自动拉取第三方外链图片。

## 文档索引

| 文档 | 说明 |
| :--- | :--- |
| [docs/PRODUCT_AND_UI_SPEC.md](docs/PRODUCT_AND_UI_SPEC.md) | 产品定位、Modern Pure Light 视觉令牌、交互与零信任设计规范 |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | 系统架构、三端口存储/缓存/总线设计、`v1` 协议端点与互动网页协议 |
| [docs/DEV_AND_TEST_PLAN.md](docs/DEV_AND_TEST_PLAN.md) | 五层架构全景、里程碑进度账本与端到端测试验收矩阵 |
| [prototypes/open-im-prototype.html](prototypes/open-im-prototype.html) | 锁定版 Modern Pure Light 交互原型 |
| [AGENTS.md](AGENTS.md) | 面向开源贡献者与 AI 编程助手的工程协作规范 |
| [CONTRIBUTING.md](CONTRIBUTING.md) | 本地开发环境、测试命令、架构红线与 PR 提交指南 |
| [SECURITY.md](SECURITY.md) | 漏洞私密上报渠道（`wydongcn@gmail.com`）与安全边界说明 |

## 参与贡献与开源协议

欢迎提交 Issue 与 Pull Request！参与贡献前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [行为准则](CODE_OF_CONDUCT.md)，仓库地址：[github.com/kannon007/agentic-im](https://github.com/kannon007/agentic-im)。

- **安全与行为准则联系邮箱**：`wydongcn@gmail.com`
- **开源协议**：本项目基于 [Apache License, Version 2.0](LICENSE) 发布。
