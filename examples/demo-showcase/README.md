# AgenticIM Demo Showcase

本目录提供一套开箱即用的演示素材，完整展示 AgenticIM 的核心能力：**纯 IM 群聊体验 + 零平台 AI（BYO-Bot）+ 双轨群应用（声明式 `AppSpec` 与沙箱 `external_web`）+ 互动 HTML 卡片**。

---

## 目录结构

```text
examples/demo-showcase/
├── appspecs/
│   ├── stock-picks.appspec.json       # 今日点股红黑榜（股票交流与复盘群）
│   └── dev-flags.appspec.json         # 研发立 Flag 墙（产品研发协作群）
├── external-web/
│   └── camp-map/
│       └── index.html                 # 露营营地地图与装备清单（纯静态 external_web）
└── README.md
```

---

## 1. 三个演示群与群应用配置

建议在 AgenticIM 中创建以下 3 个演示群，并把 `@创意工坊 Bot`（`mention_only`）同时拉入这 3 个群，让任意群内都能随时 `@创意工坊 Bot` 生成 `playable_html` 互动小工具/小游戏：

| 演示群名称 | 定位与亮点 | 建议导入的群应用 |
| :--- | :--- | :--- |
| **股票交流与复盘群** | 群员随口点股，Bot 查实时公开行情自动入榜；通过 `skills/agentic-im/scripts/refresh_quotes.py` 每分钟 **0 Token** 静默刷新涨跌幅 | `examples/demo-showcase/appspecs/stock-picks.appspec.json`（今日点股红黑榜）<br>`apps-registry/group-vote.appspec.json`（多空观点投票） |
| **产品研发协作群** | 追踪群待办，并用 Flag 墙记录上线承诺与赌注 | `apps-registry/team-tasks.appspec.json`（群待办清单）<br>`examples/demo-showcase/appspecs/dev-flags.appspec.json`（研发立 Flag 墙） |
| **周末露营与闲置群** | 群内 AA 记账 + 闲置流转 + 外部托管的露营营地地图与装备清单 | `apps-registry/camp-split.appspec.json`（露营 AA 记账）<br>`apps-registry/secondhand-board.appspec.json`（闲置清单）<br>`external_web` 挂载 `camp-map/index.html` |

> 提示：导入声明式 AppSpec 后，在群设置中将你的 Bot 加入对应应用的 `authorized_writer_bots`，并按需授予 `write_only` / `propose` / `manage` 权限。

---

## 2. 托管并挂载 `camp-map`（`external_web` 群应用）

`examples/demo-showcase/external-web/camp-map/index.html` 是一个零依赖的纯静态 HTML5 页面，底部会透明回显 AgenticIM 沙箱传入的最小只读上下文参数（`room_id`、`app_id`、`role`、`theme`），不接触任何 IM 宿主凭据。

### 本地快速托管

```bash
cd examples/demo-showcase/external-web/camp-map
python3 -m http.server 8787
```

生产环境建议托管到任意静态 HTTPS 站点（如 Nginx、Caddy、Cloudflare Pages、GitHub Pages）。

### 挂载为 `external_web` 群应用

在「周末露营与闲置群」中以群主身份安装 `external_web` 应用（本地联调时设置 `"allow_lan_http": true`，线上使用 HTTPS 则保持 `false`）：

```json
{
  "runtime": "external_web",
  "app_id": "camp-map",
  "name": "露营营地地图",
  "icon": "map",
  "description": "周末露营候选营地地图、天气窗口与装备核对清单。",
  "version": 1,
  "origin": "admin_manual",
  "external_web": {
    "url": "http://127.0.0.1:8787/index.html",
    "origin_label": "Local Camp Map",
    "display_mode": "drawer",
    "context_claims": ["room_id", "app_id", "role", "theme"],
    "allow_lan_http": true
  }
}
```

---

## 3. 安装顶层 `skills/` 到 Codex / OpenClaw

将仓库顶层 `skills/` 中的技能目录复制到本机 Agent 的 skills 目录，以便 Bot 掌握群聊回复礼仪、群应用写入与互动卡片生成规范：

### Codex CLI（`~/.codex/skills/`）

```bash
# macOS / Linux
mkdir -p ~/.codex/skills
cp -R skills/* ~/.codex/skills/
```

```powershell
# Windows PowerShell
New-Item -ItemType Directory -Force "$HOME\.codex\skills" | Out-Null
Copy-Item -Recurse -Force skills\* "$HOME\.codex\skills\"
```

### OpenClaw（`~/.openclaw/skills/`）

```bash
# macOS / Linux
mkdir -p ~/.openclaw/skills
cp -R skills/* ~/.openclaw/skills/
```

```powershell
# Windows PowerShell
New-Item -ItemType Directory -Force "$HOME\.openclaw\skills" | Out-Null
Copy-Item -Recurse -Force skills\* "$HOME\.openclaw\skills\"
```

---

## 4. 启动 `agentic-bridge daemon`

先按 `bridges/agentic-bridge/README.md` 编译 `agentic-bridge`，再设置你的 Bot Key（严禁将明文 Key 写入仓库）：

```bash
export OPENIM_BOT_KEY="<YOUR_BOT_KEY>"
```

### 连接 Codex CLI（开启全消息监听与技能注入）

若希望 Bot 在群主授予 `delivery_scope = all_messages` 的群里（例如「股票交流与复盘群」「周末露营与闲置群」）自动感知普通消息并更新群应用，启用 `--handle-all-messages` 并指定 `--skill-file`：

```bash
agentic-bridge daemon \
  --agent codex \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --handle-all-messages \
  --skill-file skills/agentic-im/SKILL.md
```

### 连接 OpenClaw

```bash
agentic-bridge daemon \
  --agent openclaw \
  --server http://127.0.0.1:8090 \
  --bot-id <YOUR_BOT_ID> \
  --handle-all-messages \
  --skill-file skills/agentic-im/SKILL.md
```

> 说明：默认情况下 AgenticIM 群聊对 Bot 采用 `mention_only`（仅 `@Bot` 投递）；仅在群主显式把该 Bot 的 `delivery_scope` 切为 `all_messages` 后，服务端才会下发非 `@` 消息。

---

## 5. 定时刷新股票红黑榜（`codex exec` + `agentic-bridge mcp`）

利用 `agentic-bridge mcp` 暴露的 `im_room_app` / `im_read_messages` / `im_send_message` 工具，可以配合本机定时任务（`cron` 或 Windows 任务计划程序）在交易时段或收盘后自动刷新「今日点股红黑榜」。

1. 先用 `agentic-bridge setup --client codex --bot-id <YOUR_BOT_ID>` 将 `agentic-bridge mcp` 写入 `~/.codex/config.toml`（确保环境变量中已提供 `OPENIM_BOT_KEY`）。
2. 执行单次非交互复盘刷新命令：

```bash
codex exec "使用 AgenticIM MCP 读取「股票交流与复盘群」（room_id=<STOCK_ROOM_ID>）中 stock-picks 应用的现有标的列表；查询各标的最新涨跌幅与相对提及价的涨跌幅，调用 im_room_app 更新 change_pct 与 since_pick，并按盈亏将状态流转至「红榜」或「绿榜」；若为收盘复盘，再向群内发送一条简洁的今日红黑榜汇总。"
```

3. 配合 `cron`（示例：工作日 11:35 午盘与 15:05 收盘各执行一次）：

```cron
35 11 * * 1-5 OPENIM_BOT_KEY="<YOUR_BOT_KEY>" codex exec "刷新 room_id=<STOCK_ROOM_ID> 的 stock-picks 今日涨跌与红黑榜状态"
5 15 * * 1-5  OPENIM_BOT_KEY="<YOUR_BOT_KEY>" codex exec "收盘刷新 room_id=<STOCK_ROOM_ID> 的 stock-picks 并发送今日复盘汇总"
```
