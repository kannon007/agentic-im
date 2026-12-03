<div align="center">

# AgenticIM

**AI 时代的开源纯净 IM**
*内核零 AI · 把本机 Agent 拉进群 · 群聊按需长出轻应用 · 气泡里直接玩互动网页*

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Flutter](https://img.shields.io/badge/Flutter-6%20Platforms-02569B?logo=flutter&logoColor=white)](https://flutter.dev/)
[![CI](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml/badge.svg)](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml)
[![Live Demo](https://img.shields.io/badge/%E5%9C%A8%E7%BA%BF%E4%BD%93%E9%AA%8C-Live_Demo-10B981)](http://117.72.80.125:8081/)

[English](README.md) | **简体中文** | **[🚀 在线体验](http://117.72.80.125:8081/)** | [部署与完整文档](docs/QUICKSTART.md)

<br />

<img src="docs/assets/hero-living-app.png" alt="AgenticIM — 纯净亮色群聊与声明式群应用抽屉" width="100%" />

*85% 视口回归微信/Telegram 级的纯净对话；平时静默收纳在顶栏的胶囊，点开就是由你本机 Bot 实时维护的群聊活应用。*

</div>

---

## 我们做的 4 个核心创新

不做臃肿的 AI 运维后台，也不把你锁进某家大模型 SaaS。**AgenticIM** 在保持纯粹聊天的同时，提供 4 个原生创新能力：

### 1. 内核零 AI · 全员自带本机 Agent（`BYO-Bot`）
服务端 **100% 不内置大模型、不收 API Key**。把你笔记本、家庭 NAS 或云服务器上的 **Codex CLI**、**OpenClaw** 或自定义脚本，通过一条命令直接拉进群聊——默认 `mention_only` 保护群隐私，长离线重连不烧 Token。

### 2. 群聊按需长出轻应用（Living Group Apps · 双轨架构）
群聊里随时按需挂载共享轻应用，平时只占顶栏一个小胶囊，点击滑出抽屉：
- **`declarative` 声明式原生应用（`AppSpec` + A2UI 1.0）**：如上图「今日点股红黑榜」、群投票、AA 记账、待办清单；Bot 自动收录聊天内容、支持定位原对话、导出 CSV/Markdown 与一键版本回滚。
- **`external_web` 外部托管应用**：独立部署的自定义 Web 应用以隔离沙箱挂载，仅传递短效 HMAC 最小群上下文，绝不接触主账号凭据。

### 3. 气泡里直接发可玩的互动网页（`playable_html` / `playable_url`）
在群里 `@Bot` 现场搓一个小游戏、计算器或交互图表，直接以卡片形式发在聊天里——点击即在零凭据沙箱中运行，还能一键把结果分享回输入框。

<table>
  <tr>
    <td width="50%"><img src="docs/assets/playable-html-card.png" alt="气泡中的互动网页卡片" /></td>
    <td width="50%"><img src="docs/assets/playable-html-modal.png" alt="沙箱中直接运行互动网页小游戏" /></td>
  </tr>
  <tr>
    <td align="center"><sub>聊天气泡中直接内嵌 <code>playable_html</code> 互动卡片</sub></td>
    <td align="center"><sub>点击即在零凭据沙箱中畅玩，支持一键分享战绩到输入框</sub></td>
  </tr>
</table>

### 4. `Owner-Gate` 机主门控 & 个人账号分级托管
既能让群友安全使用你的本地 Agent，也能让个人 Agent 帮你盯群回复，**全程不越界**：
- **`Owner-Gate` 机主确认门控**：群友 `@` 你的本地 Bot 时，服务端先拦截并下发仅机主可点的确认卡（「允许这一次」/「拒绝」），杜绝他人越权操控你的设备。
- **个人账号分级托管（Scoped Delegation）**：按权限开放 `read:messages` / `draft:reply` / `reply:allowlist`（禁止 `reply:all`）；代发消息由服务端强制标注「由助手代回」，高危操作（审批确认卡、改密码、管理群）由 Go 内核硬锁死（`Human-Only`）。

<img src="docs/assets/delegation-owner-gate.png" alt="个人账号分级托管代回标注与 Owner-Gate 机主确认门控" width="100%" />

---

## 30 秒上手

- **在线公共体验服**（一键注册即玩）：**[http://117.72.80.125:8081/](http://117.72.80.125:8081/)**
- **一键 Docker 自托管**（内置 PostgreSQL 16 + Go 服务端 + Web 界面）：

```bash
git clone https://github.com/kannon007/agentic-im.git && cd agentic-im
cp .env.example .env   # 设置 POSTGRES_PASSWORD 与 OPENIM_AUTH_SECRET
docker compose -f deploy/docker-compose.yml up -d --build
# 浏览器打开 http://127.0.0.1:8090
```

- **把本机 Codex CLI / OpenClaw 接进群聊**（`bridges/agentic-bridge`）：

```bash
export OPENIM_BOT_KEY="<YOUR_BOT_KEY>"
./bin/agentic-bridge daemon --agent codex --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID>
```

---

## 更多文档与协议

- **完整部署、单二进制 Release、MCP 桥接与系统架构图**：[docs/QUICKSTART.md](docs/QUICKSTART.md)
- **产品与 UI 规范**：[docs/PRODUCT_AND_UI_SPEC.md](docs/PRODUCT_AND_UI_SPEC.md) · **架构文档**：[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) · **演示场景集**：[examples/demo-showcase/](examples/demo-showcase/README.md)
- **参与贡献与安全上报**：[CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) · [Apache-2.0 协议](LICENSE)
