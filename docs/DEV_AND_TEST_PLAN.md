# AgenticIM 整体架构梳理与开发测试任务清单（Canonical Execution & Test Matrix）

> **定位**：本文档将 [ARCHITECTURE.md](ARCHITECTURE.md)、[PRODUCT_AND_UI_SPEC.md](PRODUCT_AND_UI_SPEC.md) 与 [open-im-prototype.html](../prototypes/open-im-prototype.html) 收敛为**可逐项勾选、带自动化验收门控**的工程开发与测试矩阵。
> **遵循纪律**：严格执行端到端真闭环验收纪律（真伪闭环透明登记，严禁占位符冒充完成）、零明文凭据与路径可移植红线，以及有界缓冲区与离线积压保护规范（杜绝孤儿协程与 API 额度击穿）。

---

## 1. 五层整体架构全景（5-Layer Architecture Map）

```mermaid
flowchart TB
  subgraph L4["Layer 4 · 客户端与外部智能生态（零平台内置 AI）"]
    FL["Flutter 六端纯净客户端\niOS · Android · Windows · macOS · Linux · Web\n微信极简无勾气泡 · 单群多应用顶置切换 · 零外泄渲染"]
    BOT["BYO-Bot 位置无关外部程序\nstarter-bot · agentic-bridge · agent-autoloop · OpenClaw\nBearer BotKey · 分页拉取 + ACK · backlog_notice 护额度"]
    DEL["个人账号分级托管 Agent\nread:messages · draft:reply · reply:allowlist\n强制 via_agent_id 角标 · Human-Only 红线拦截"]
    EXT["外部托管群应用 (external_web)\n隔离沙箱容器 · 短效 HMAC 最小群上下文 · 零主账号凭证"]
  end

  subgraph L3["Layer 3 · 零信任接入与无状态实时网关 (server/internal/api)"]
    AUTH["Bearer 强鉴权中间件\nHuman Session · BotKey Hash · DelegationKey Hash"]
    REST["REST v1 控制器\nclient_msg_id 幂等 · Range 文件 · 短效 web-context"]
    WS["RFC 6455 背压 WebSocket 网关\n严格按房间成员推送 · 有界环形队列 (溢出推 sync_required)\nstream / cancel / draft 100% 无状态透传（零落库）"]
  end

  subgraph L2["Layer 2 · Go 零 AI 领域内核 (server/internal/domain + kernel)"]
    LOCK["256 分片房间读写锁\nfnv32a(ws/room) & 255 · 消除全局锁瓶颈"]
    CORE["7 大核心支柱状态机\n① Scope 隐私门控(mention_only/all_messages, <=3/群, <=3 @/条)\n② Owner-Gate 机主确认卡 + expires_at_ms 超时失效\n③ hop_count <= 6 防互调死循环熔断\n④ user_pts 统一读扩散目录 + last_visible_seq 未读水位\n⑤ 双轨单群多应用 (declarative CAS/只增升级/回滚 + external_web)\n⑥ 主动推荐防打扰冷却 (24h 1次 / 拒后静默7天)"]
  end

  subgraph L1["Layer 1 · 可插拔 3 端口基础设施 (server/internal/ports + adapters)"]
    P1["EventStore 端口\n单机默认: 纯 Go Pebble (零 CGo)\n生产推荐: PostgreSQL 16+ (纯 Go pgx/v5)"]
    P2["StateCache 端口\nMVP 默认: memory (分片 TTL + 原子计数)\nPhase 2: Redis"]
    P3["EventBroker 端口\nMVP 默认: memory (静态流 + 分区键路由)\nPhase 2: NATS / Kafka / RabbitMQ"]
  end

  subgraph L0["Layer 0 · 开放协议与官方应用模板 (protocol/ + apps-registry/)"]
    S1["envelope.schema.json · ephemeral.schema.json"]
    S2["appspec.schema.json · bot-protocol.schema.json"]
    S3["team-tasks · secondhand-board · camp-split · group-vote"]
  end

  FL <-->|"Bearer + HTTP / WS"| AUTH
  BOT <-->|"Bearer BotKey + HTTP / WS"| AUTH
  DEL <-->|"Bearer DelegationKey"| AUTH
  FL -.->|"短效签名最小上下文"| EXT
  AUTH --> REST & WS
  REST & WS <--> LOCK --> CORE
  CORE <--> P1 & P2 & P3
  L0 -.->|"Schema 约束"| CORE & FL & BOT
```

### 关键架构边界与减法纪律
1. **单二进制零外部依赖默认态**：`OPENIM_STORE=pebble` + `OPENIM_CACHE=memory` + `OPENIM_BROKER=memory`，编译即跑（树莓派 / NAS / 云主机通用），无需预装数据库或消息队列。
2. **存储与总线职责正交**：`EventStore`（Pebble）是唯一持久化事实源（SSOT）；`EventBroker` 仅负责实时加速扇出（严禁动态每群建 Topic，固定 `im.room.events`、`im.bot.deliveries`、`im.gateway.dispatch.<node_id>` 三条静态流按 Key 分区）。
3. **单群多应用双轨共存**：每个 `Room.Apps` 为 `map[string]AppSpec`，同一群聊可并存多个声明式原生应用（`declarative`）与外部托管应用（`external_web`），桌面端顶栏直达 + 抽屉顶置切换标签条 + 手动收录自动剔除 `external_web`。
4. **微信级纯净视觉**：气泡内零勾零时间戳、彻底取消社交已读回执；仅按时间间隔在消息流正中显示极淡时间戳；`read_visible_seq` 仅用于本人多端未读数清零；`由助手代回` 轻置于气泡外下方且不可关闭。

---

## 2. 当前仓库真实进度快照（Anti-Illusion Ledger）

| 层级 | 已落地并验证（`[x]`） | 待外部环境实机验证（需要外部环境时停下由人工确认） |
| :--- | :--- | :--- |
| **L0 协议与规范** | `envelope` / `ephemeral` / `appspec` / `bot-protocol` 4 套 JSON Schema；`apps-registry` 4 款官方声明式多应用模板；`PRODUCT_AND_UI_SPEC.md` + `ARCHITECTURE.md` | CI 运行已配置（`protocol-and-hygiene` 待推送远端 GitHub Actions 触发） |
| **L0 交互原型** | `prototypes/open-im-prototype.html`（微信极简无勾气泡、单群多应用双轨混排、流式生成+停止、离线积压提示、外链图片防外泄） | — |
| **L1 存储与端口** | `ports` 三接口 + 注册表 + `porttest` 一致性套件；`memory` 三适配器 + 纯 Go `pebble` + 生产级纯 Go `postgres`（`pgx/v5` 15 表、咨询锁冷启动迁移、20 并发无死锁压测、真实 PostgreSQL 16.9 全套 `porttest` 通过） | — |
| **L2/L3 Go 服务端** | `domain` + `auth` + `kernel`（`ports` + `pebble` + `256` 分片房间锁）+ Bearer 强鉴权 + `client_msg_id` 幂等 + `GET /v1/users` / `POST /v1/dm` / `POST .../reactions` + 媒体 `Range 206` & SVG 防 XSS 隔离 + FSM `400/403` 分离；Round 4 隔离压测 7 项 0% 错误 | Phase B~F 成熟产品特性、流式零拷贝大文件、令牌桶限流及公网 TLS 部署 |
| **L4 外部桥接与 Bot** | 零特权 `starter-bot`（流式/中断/多应用自动收录/积压 `ACK`）；`bridges/agentic-bridge` 与 `autoloop-plugin` 对齐 Bearer；已通过真机 Chrome `@Codex 助手` 节流闭环（`25.65s` CLI / `29.62s` E2E） | Phase A：参考 Bot 触发自动建应用（`manage`/`propose`）与外部自定义交互问答卡实机闭环 |
| **L4 Flutter 客户端** | Modern Pure Light 1:1 界面 + 全量 Live 接线（A2UI、`user_pts`、好友私聊、Emoji 选择器、Persisted Reactions、PNG 预览与 MP4 `Range 206`、3-Tab 双轨抽屉、移动端 `390×844` 零溢出），`flutter analyze` 0 问题且 `15/15` 单测全绿 | Phase A~E：Bot 建应用审批同步、`external_web` 真沙箱 `<iframe>`、真实登录、真实文件选择器/灯箱/视频/语音、撤回编辑搜索分页与群治理 |

---

## 3. 分阶段开发与自动化测试任务清单（`M0` — `M5`）

### M0 · 架构与原型基线锁定（Baseline Checkpoint）
- [x] **T0.1 产品规范与交互原型定稿**：锁定微信极简纯净气泡、单群多应用顶置标签切换、分级托管外置角标与零外泄渲染（`docs/PRODUCT_AND_UI_SPEC.md`、`prototypes/open-im-prototype.html`）。
- [x] **T0.2 协议 Schema 与多应用模板对齐**：完成 `protocol/*.schema.json` 与 `apps-registry/{team-tasks,secondhand-board,camp-split,group-vote}.appspec.json`。
- [x] **T0.3 三端口抽象与纯 Go Pebble 适配器落地**：完成 `server/internal/ports`、`adapters/memory`、`adapters/pebble` 及 `porttest` 一致性测试。
- [x] **T0.4 基线 Git 提交与卫生门控**：通过 `go test ./...`、JSON 校验与密钥/路径卫生扫描后提交干净本地基线 Commit。

---

### M1 · Go 内核切换 Pebble + 256 分片锁 + 零信任鉴权与幂等
> **目标**：彻底退役临时 `events.wal.jsonl` 与全局大锁，让 `agentic-im-server` 真正运行在 `pebble + memory + memory` 三端口之上，并筑牢零信任身份与写操作幂等底座。

- [x] **T1.1 扩展 `ports.EventStore` 鉴权索引与快照能力**
  - **涉及文件**：`server/internal/ports/ports.go`、`ports/porttest/conformance.go`、`adapters/memory/store.go`、`adapters/pebble/store.go`
  - **开发内容**：
    1. 为 `BotAccount` / `UserDelegation` 增加密钥 SHA-256 哈希索引查询（`GetBotByKeyHash`、`GetDelegationByKeyHash`、`ListDelegationsByUser`）；
    2. 增加 `AppSpec` 版本历史快照存取（`SaveAppSnapshot` / `PopAppSnapshot`），支撑声明式群应用一键回滚；
    3. 修正 `AppendEvent` 中 `UserPtsEntry` 写入逻辑：**仅对 `Kind == ActorHuman` 成员生成 `pts/` 目录项**，避免为群内 Bot 写入无用读扩散索引。
  - **测试验收**：在 `porttest` 新增密钥哈希查找、快照压栈/弹出及“Bot 成员不产生 `UserPtsEntry`”一致性用例，`memory` 与 `pebble`（含 DB 重开）双驱动全绿。

- [x] **T1.2 重构 `Kernel` 接入 `ports.Drivers` 与 256 分片房间锁**
  - **涉及文件**：`server/internal/kernel/kernel.go`、`server/internal/kernel/striped_lock.go`、`server/cmd/agentic-im-server/main.go`
  - **开发内容**：
    1. 用 `ports.Drivers`（`Store`、`Cache`、`Broker`）替换 `Kernel` 内部 `rooms/events` 内存 map 与 `walFile`，`main.go` 默认调用 `ports.OpenFromEnv(ctx)` 并预置单群多应用演示种子数据；
    2. 实现 `256` 路分片 `sync.RWMutex`（按 `workspace_id + "/" + room_id` 哈希寻址），不同群聊并发写完全无锁竞争；
    3. 写事件落盘 `EventStore` 成功后，异步向 `EventBroker` 发布静态流事件（`im.room.events` / `im.bot.deliveries`）。
  - **测试验收**：`kernel_test.go` 全量迁移至 `memory` 与 `pebble` 双后端参数化运行；新增 **50 协程多房间 + 同房间并发压测**，开启 `go test -race ./...` 零竞态、序列号严格连续无跳号、进程重启后房间与多应用状态 100% 恢复。

- [x] **T1.3 落地零信任 Bearer 强鉴权与 `Human-Only` 硬红线**
  - **涉及文件**：`server/internal/auth/auth.go`、`server/internal/api/middleware.go`、`server/internal/api/server.go`
  - **开发内容**：
    1. 统一解析 `Authorization: Bearer <token>`（以及 WebSocket 握手鉴权），区分三类可信主体：`Human`（HMAC 签名会话令牌）、`Bot`（`BotKey` 哈希匹配且 `enabled == true`）、`DelegatedAgent`（`DelegationKey` 哈希匹配且 `enabled == true`）；
    2. 彻底忽略客户端请求体伪造的 `actor_id` / `actor_kind`；提供仅在 `OPENIM_ENV=development` 下启用的开发态登录换票接口 `POST /v1/auth/dev-token`（生产环境默认关闭）；
    3. 在内核与中间件双层拦截 `Human-Only` 操作（`DelegatedAgent` 调用批准确认卡、重置密钥、建删 Bot、拉踢群成员或改 Bot 权限一律返回 `403 ErrHumanOnlyAction`）。
  - **测试验收**：单元测试与 HTTP 测试覆盖：无 Token `401`、停用 BotKey `403`、篡改请求体 `actor_id` 越权失败、托管令牌尝试代批 `Owner-Gate` / 改权 `403` 拦截。

- [x] **T1.4 端到端 `client_msg_id` 写幂等闭环**
  - **涉及文件**：`server/internal/kernel/kernel.go`、`server/internal/api/server.go`
  - **开发内容**：在发消息、答复卡片、群应用实体写入链路接入 `StateCache` 热点去重 + `EventStore` `idem/` 持久索引；相同 `(ws, room, actor, client_msg_id)` 重试直接返回首次落盘的 `RoomEvent`（含原 `seq`），绝不重复触发外部 Bot 投递。
  - **测试验收**：并发重复提交同一 `client_msg_id` 10 次，断言仅产生 1 条 `seq`、Bot 投递队列仅收到 1 次推送。

---

### M2 · 读扩散同步、离线防烧穿、背压网关与双轨多应用全接口
> **目标**：补齐 `ARCHITECTURE.md` 第 5 节全部 `v1` 协议端点，解决长离线 API 额度烧穿、慢连接拖垮网关、单群多应用并发冲突等生产痛点。

- [x] **T2.1 统一读扩散 `user_pts` 与 `last_visible_seq` 未读水位线**
  - **涉及文件**：`server/internal/kernel/sync.go`、`server/internal/api/server.go`
  - **开发内容**：
    1. 实现 `GET /v1/me/sync?after_pts=0&limit=100`（返回变更房间摘要、`next_pts`、`has_more`）；
    2. 实现 `POST /v1/rooms/{roomId}/read` 单调推进 `read_visible_seq`，会话列表返回准确 `unread_count = max(0, last_visible_seq - read_visible_seq)`；
    3. 严格区分可见事件（`chat.message`、`a2ui.card_created`）与后台静默事件（`system.notice`、`app.state_patched`），后者不推进 `last_visible_seq`，杜绝幽灵未读红点。
  - **测试验收**：模拟多房间发消息 + 后台 Bot 静默更新群应用状态 + 标记已读，验证静默事件不涨未读数、`after_pts` 分页游标精确续传。

- [x] **T2.2 Bot 全生命周期管理与群内配额/权限治理**
  - **涉及文件**：`server/internal/kernel/bots.go`、`server/internal/api/server.go`
  - **开发内容**：
    1. 实现 `POST /v1/bots`（仅创建时一次性返回明文 `bot_key`，服务端只存哈希）、`GET /v1/bots`、`PATCH /v1/bots/{botId}`（启停与 `owner_approval_required` 开关）、`POST /v1/bots/{botId}/rotate-key`、`DELETE /v1/bots/{botId}`（自动从已入群清理并撤销 `authorized_writer_bots`）；
    2. 实现 `POST / PATCH / DELETE /v1/rooms/{roomId}/bots/{botId}`：群主拉入/移出 Bot，配置 `delivery_scope`（强制每群最多 `3` 个启用态 `all_messages` Bot，超限返回 `ErrAllMessagesBotCapReached`）与 4 级 `app_capability`（`none` / `write_only` / `propose` / `manage`），所有变更自动写入居中 `system.notice`；
    3. 单条聊天消息最多触发前 `3` 个被 `@` 的在线 Bot，超出部分忽略并附系统轻提示。
  - **测试验收**：测试第 4 个 `all_messages` Bot 开启被拒、单条消息 `@` 5 个 Bot 仅前 3 个入队、删除 Bot 后群内引用干净清理。

- [x] **T2.3 零丢消息分页 Bot 投递、`backlog_notice` 与隐私隔离**
  - **涉及文件**：`server/internal/kernel/delivery.go`、`server/internal/api/ws.go`、`server/internal/api/server.go`
  - **开发内容**：
    1. 实现 `GET /v1/bots/{botId}/deliveries?room_id=&after_seq=&limit=50`（返回 `deliveries`、`next_seq`、`has_more`，每帧含 `is_mentioned`、`is_owner`、最多 `5` 层 `reply_ancestors`）与 `POST /v1/bots/{botId}/ack`；
    2. Bot 建立 `/v1/ws` 连接时按未确认缺口智能分流：缺口 `<= 50` 推 1 帧 `delivery_batch`；缺口 `> 50` 仅推 1 帧轻量 `backlog_notice`（含 `from_seq`、`to_seq`、`total_missed`、`mentioned_seqs` 与最近尾部摘要），零丢消息且不瞬间灌爆 LLM 额度；
    3. 严禁 `mention_only` Bot 调用全量 `GET /v1/rooms/{roomId}/sync`（返回 `403`），但允许被授权 Bot 调用 `GET /v1/rooms/{roomId}/apps/{appId}/entities` 读取指定群应用快照。
  - **测试验收**：模拟群内离线积压 `120` 条消息（其中第 `35`、`98` 条 `@Bot`），验证重连仅收到 1 帧 `backlog_notice` 且 `mentioned_seqs == [35, 98]`；分页拉取全量 120 条无遗漏；`ACK` 后重连不再重复推送；`mention_only` Bot 调 `/sync` 被 `403` 拦截但可读已授权应用列表。

- [x] **T2.4 双轨单群多应用全生命周期、乐观锁 CAS 与安全沙箱令牌**
  - **涉及文件**：`server/internal/kernel/apps.go`、`server/internal/api/server.go`
  - **开发内容**：
    1. 支持同一群聊同时挂载、配置与卸载多个 `declarative` 与 `external_web` 应用（`PATCH / DELETE /v1/rooms/{roomId}/apps/{appId}`）；
    2. 群应用实体读写 `GET / POST /v1/rooms/{roomId}/apps/{appId}/entities` 强制校验 `expected_version`（版本不匹配返回 `409 ErrVersionConflict`）与 `ValidateFSMTransition`；
    3. 非群管理员尝试安装、提议或触发 `@Bot` 建应用一律返回 `403 ErrNonAdminAppCreate`；`propose` 档 Bot 调用 `POST .../apps/propose` 受 `StateCache` 冷却限流（每群每 Bot 24h 最多 1 次，被群主拒绝后静默 7 天）；
    4. `manage` 档 Bot 或群主调用 `POST .../apps/{appId}/upgrade` 强制校验“只增不毁”（禁止删除已有字段或状态）并自动保存上一版快照；`POST .../apps/{appId}/rollback` 一键回滚 Schema；
    5. `external_web` 安装强制校验 URL 协议（仅允许 `https://` 或开发态显式允许的 `http://`，硬拦截 `javascript:` / `data:` / `file:`），并实现 `POST .../apps/{appId}/web-context` 签发短效（5 分钟）HMAC 最小上下文（仅含 `room_id, app_id, user_id, role, theme`，绝不含主账号 Token）；
    6. A2UI 卡片答复强制检查 `expires_at_ms`（超时返回 `ErrCardExpired`）与 `allowed_responders`。
  - **测试验收**：覆盖单群同时挂载 3 个应用互不串扰、双 Bot 并发改同一实体触发 `409 CAS`、非管理员建应用 `403`、主动推荐 24h 限流与拒后 7d 静默、删字段升级被拒 + 合法升级后一键回滚、`javascript:alert(1)` 挂载被拒、过期确认卡点击被拒。

- [x] **T2.5 成员隔离背压 WebSocket 网关、无状态瞬态流与文件/托管接口**
  - **涉及文件**：`server/internal/api/ws.go`、`server/internal/api/ephemeral.go`、`server/internal/api/artifacts.go`
  - **开发内容**：
    1. 重写 `/v1/ws` 扇出：严格校验房间成员关系（非本群成员绝不收到该群事件）；每个连接独立写协程 + 有界环形发送队列（`128` 帧）+ 读写超时与心跳；慢消费者队列满时丢弃实时帧并发送 `{"type":"sync_required"}`，绝不阻塞其他在线成员；
    2. 实现 `ephemeral.schema.json` 无状态透传（零落库）：Bot 发送 `stream` 帧实时转发本群在线成员，最终 `chat.message` 携带 `closes_stream_id` 原位替换；请求方/机主/群主发送 `cancel` 帧精准转发目标 Bot；托管助手发送 `draft` 帧**仅单播给机主本人在线设备**；
    3. 实现 `POST / GET /v1/rooms/{roomId}/artifacts`（限制单文件体积、随机安全文件名、支持标准 HTTP `Range` 断点读取）与 `GET / PUT /v1/me/delegation` + `POST /v1/me/delegation/rotate-key`。
  - **测试验收**：测试非群成员 WS 零泄露、人为阻塞慢客户端读取触发 `sync_required` 且快客户端延迟不受影响、`draft` 帧群友不可见、`cancel` 越权用户被拒、文件 `Range: bytes=0-1023` 返回 `206 Partial Content`。

---

### M3 · 零特权参考 `starter-bot` 与外部 Agent 桥接器升级
> **目标**：无需配置任何大模型 API Key 即可开箱实机跑通完整 BYO-Bot 双向协议，同时升级现有外部桥接器对齐正式鉴权协议。

- [x] **T3.1 开发开源零特权参考 `bridges/starter-bot`**
  - **涉及文件**：`bridges/starter-bot/go.mod`、`bridges/starter-bot/main.go`、`bridges/starter-bot/bot_test.go`
  - **开发内容**：纯 Go 标准库实现，仅凭环境变量传入的 `BotKey` 连接 `/v1/ws` 与 `/v1/bots/{botId}/*`，完整演示：① 收到 `@` 时先推 `stream` 流式增量帧（监听并响应 `cancel` 中断），完成后提交带 `closes_stream_id` 的最终消息；② 在开启 `all_messages` 的群内按授权向 `team-tasks` / `secondhand-board` / `camp-split` 多应用自动写入结构化条目；③ 重连收到 `backlog_notice` 时仅提取 `mentioned_seqs` 处理并调用 `/ack` 安全推进游标。
  - **测试验收**：`starter-bot` 集成测试连入真实内存/Pebble 测试服，跑通流式回复、中途 `cancel` 停止、多应用自动收录与离线重连 `ACK`。

- [x] **T3.2 升级 `autoloop-plugin` 与 `agentic-bridge` 对齐 Bearer 协议**
  - **涉及文件**：`bridges/autoloop-plugin/channel.ts`、`bridges/agentic-bridge/main.go`
  - **开发内容**：补齐 `Authorization: Bearer <bot_key>` 请求头，切换至正式 `/v1/bots/{botId}/cards` 与 `/v1/bots/{botId}/tasks` 端点。
  - **测试验收**：`cd bridges/agentic-bridge && go test ./... && go build .`；验证参数化 `exec.Command` 零命令注入且未带有效 `BotKey` 时被服务端 `401` 拒绝。

---

### M4 · Flutter 六端纯净客户端 1:1 重建（Locked Prototype Parity）
> **目标**：严格按 `docs/PRODUCT_AND_UI_SPEC.md` 与 `prototypes/open-im-prototype.html` 1:1 重建客户端，对接真实 Go 服务端，零假数据硬编码。

- [x] **T4.1 视觉设计系统、线性矢量图标库与本地同步状态层**
  - **涉及文件**：`client/pubspec.yaml`、`client/lib/theme/`、`client/lib/icons/`、`client/lib/services/`、`client/lib/state/`
  - **开发内容**：定义 Modern Pure Light 主题令牌与单色线性矢量图标组件（禁用彩色 Emoji 充当 UI 图标）；实现带自动指数退避重连的 HTTP + WebSocket 客户端、`client_msg_id` 生成器、`user_pts` 增量同步、收到 `sync_required` 自动补拉以及 `read_visible_seq` 未读数计算。
  - **测试验收**：Dart 单元测试覆盖状态同步机、断线 `sync_required` 恢复、静默事件不涨未读角标与 `15s` 流式气泡静默自动消散。

- [x] **T4.2 响应式双一级导航壳与微信极简纯净聊天流**
  - **涉及文件**：`client/lib/ui/shell/`、`client/lib/ui/chat/`
  - **开发内容**：
    1. 桌面端（`>= 900px`）`60px` 窄轨双入口（`消息` / `助手与托管` + 左下角账号资料卡）+ `280px` 会话列表（搜索 + `全部 / 未读 / 我的 Bot` + 建群）；移动端（`< 900px`）底栏双标签并在进入聊天页时自动收起全屏显示；
    2. **微信极简气泡组件**：气泡内 100% 纯净（无任何已读勾勾、无气泡内时间戳）；按跨天或 `>= 5` 分钟间隔在流正中渲染极淡等宽 `tabular-nums` 时间分割；连续同人消息 `4px` 紧贴分组并收敛相邻圆角；
    3. **外置辅助信息与防外泄渲染**：不可关闭的 `由「…助手」代回` 胶囊、流式 `实时生成中 + 停止` 与 `已停止生成` 统一置于气泡外下方 `.bubble-subnote`；Markdown 外链第三方图片一律拦截自动网络请求并渲染为可点击安全链接胶囊；支持引用回复、点赞 Reaction、Bot 简洁引用回复（`reply_to_seq`）联动群应用抽屉查看与一键撤销、输入框 `@` 动态成员菜单与 `draft:reply` 悬浮起草条。
  - **测试验收**：Flutter Widget 测试在 `1280×800` 与 `390×844` 双视口断言：气泡子树内零勾图标与零时间戳、`由助手代回` 外置可见、5 分钟内连续消息不重复渲染时间条、外链 Markdown 图片零 `Image.network` 请求。

- [x] **T4.3 单群多应用顶栏、顶置切换抽屉与受控 A2UI 卡片**
  - **涉及文件**：`client/lib/ui/apps/`、`client/lib/ui/a2ui/`
  - **开发内容**：
    1. **多应用顶栏**：1 个应用显示单胶囊；2 个应用桌面端平铺双胶囊；`>= 3` 个应用桌面端展示前 2 颗胶囊 + `全部 N` 入口，移动端/窄屏自动折叠为 `应用 N`；
    2. **抽屉顶置多应用切换条**：置于具体应用标题栏正上方，清晰区分「切换应用」与下方「应用内状态过滤」，群主右侧显示 `+` 快捷管理入口，无重复关闭按钮；
    3. **双轨运行态与手动收录过滤**：`declarative` 原生渲染状态流转、编辑、记一条、一键撤销、定位高亮原消息与 `v2` 回滚；`external_web` 展示 `外部托管 · <域名>` 信任头与沙箱容器（Web `<iframe>`、移动端 `webview_flutter`、桌面端 MVP 外部浏览器打开短效签名链接）；手动「收录」弹窗自动过滤 `external_web`，仅在 `>= 2` 个声明式应用时弹出目标选择器；
    4. **A2UI 确认气泡**：渲染琥珀盾牌机主确认卡与群应用安装提案卡，超过 `expires_at_ms` 自动置灰显示「已过期」。
  - **测试验收**：Widget 测试覆盖 1/2/3+ 多应用顶栏响应式折叠、抽屉顶置 Tab 切换（含 `external_web` 切换）、手动收录弹窗不包含 `external_web`、非机主与已过期确认卡按钮禁用态。

- [x] **T4.4 `助手与托管` 中心及群设置 / Bot 资料抽屉**
  - **涉及文件**：`client/lib/ui/assistant/`、`client/lib/ui/settings/`
  - **开发内容**：实现「我的 Bot」（创建、在线/离线积压提示、脱敏密钥复制与二次确认重置、群友调用确认开关、停用与删除）、「账号托管」（总开关、级联权限开关、白名单会话开关、不可关闭的安全红线说明）以及群设置（群成员、每 Bot 接收范围与 4 级群应用权限、每应用写入授权与挂载新应用，普通群友只读透明可见）。
  - **测试验收**：`flutter analyze` 零警告 + Widget 测试验证级联开关逻辑、密钥二次确认重置与普通群友视角只读护栏。

---

### M5 · 全栈真闭环联调验收与 CI 门控（Zero-Mock E2E Gate）
> **目标**：以真实进程、真实 Pebble 落盘、真实 WebSocket 帧完成端到端闭环验证，兑现端到端真闭环验收标准。

- [x] **T5.1 全链路实机集成测试套件**
  - **涉及文件**：`server/e2e/e2e_closed_loop_test.go`
  - **验收剧本（全部在同一真实进程组跑通，零 Mock）**：
    1. 启动 `agentic-im-server`（Pebble 临时目录）+ `starter-bot`（凭真实创建的 `BotKey` 连入 `/v1/ws`）；
    2. 机主与 Alice 建立群聊，挂载 `闲置清单` + `露营 AA 记账` + `露营营地地图`（单群 3 应用双轨共存）；
    3. Alice `@Bot` 触发 `Owner-Gate` 确认卡 -> 托管令牌尝试代批被 `403` 拦截 -> 机主真人批准 -> `starter-bot` 推送 `stream` 帧并最终原位闭合为正式回复；
    4. 群内发布闲置与 AA 消息 -> `starter-bot` 分别写入对应群应用并发送简洁引用回复（`reply_to_seq`） -> 客户端在群应用抽屉完成查看、状态流转、一键撤销与 `v1 -> v2` 升级及回滚；
    5. 断开 `starter-bot` 后连续灌入 `80` 条群消息（含 2 条 `@`）-> 重连验证仅推 1 帧 `backlog_notice` -> 分页拉取并 `ACK` 归零；
    6. 重启 `agentic-im-server` 进程 -> 验证所有房间、事件序号、单群多应用数据与水位线从 Pebble 完整恢复。

- [x] **T5.2 CI 全量门控收口**
  - **涉及文件**：`.github/workflows/ci.yml`
  - **验收命令**：
    - `protocol` & `apps-registry` JSON Schema 校验通过；
    - `cd server && go test -race -count=1 ./... && go build ./cmd/agentic-im-server`；
    - `cd bridges/starter-bot && go test ./... && go build .` 与 `cd bridges/agentic-bridge && go test ./... && go build .`；
    - `cd client && flutter analyze && flutter test`；
    - 零明文密钥、零本机路径与零禁用工程术语扫描全绿。

---

## 4. 明确隔离的 Phase 2 演进项（MVP 严禁提前过度建设）

以下能力已在 `ports` 与协议层预留干净接口，但**必须在 `M0`~`M5` 单机真闭环稳定验收后**按真实负载需求开启：
1. **分布式存储与总线适配器**：`adapters/postgres`（`EventStore`）、`adapters/redis`（`StateCache`）、`adapters/nats` / `kafka` / `rabbitmq`（`EventBroker`）。
2. **多进程 Bot 抢占式协调**：`BotManifest` 能力声明与 `run.claim` 分布式租约（同一 `bot_id` 挂载多个 Worker 副本时的防重执行）。
3. **MCP 桥接能力**：统一收口至 `bridges/agentic-bridge`（`mcp` 子命令），将 `AgenticIM` 标准 Bot/托管协议包装为 Claude Desktop / Cursor / Codex / OpenClaw 即插即用 MCP Server。
4. **桌面端内置 WebView 容器**：Windows / macOS / Linux 客户端为 `external_web` 引入可选原生隔离 WebView（MVP 阶段采用系统浏览器打开短效签名链接，保持安装包轻量稳定）。

---

## 5. V1.0 成熟产品与 AI-Native 演进排期（Phase A — Phase F，永久不含社交已读回执）

> **推进纪律**：严格按 **Phase A → B → C → D → E → F** 顺序推进；**不实现已读回执**；每阶段必须完成「编码 + Go `-race` / Flutter 单测 + 隔离端口黑盒对抗 + 真实 Chrome (`1280×800` & `390×844`) 实机点击持久化验收 + 密钥与路径卫生扫描」全部全绿后，才勾选并做阶段本地提交。

### Phase A · AI-Native 最后一公里实机闭环（最高优先）
- [x] **TA.1 参考 Bot 自动建应用与交互式卡片协议补齐**（`bridges/starter-bot`）：支持群管理员通过 `@Bot 提议应用`（`propose` 发安装提案卡）、`@Bot 创建应用`（`manage` 免批直建）、`@Bot 发起确认卡`（`/v1/bots/{id}/cards` 问答卡）、`@Bot 慢速流式`（可演示中断 `cancel`），兼容带空格 `@Bot 昵称` 前缀解析，以及多 Bot 同开 `all_messages` 建实体 `ExpectedVersion == 0` 并发 `409` 去噪。
- [x] **TA.2 客户端 A2UI 提案审批与托管草稿 Live 对齐**（`client/lib/state/app_store.dart`）：修复 Live 模式审批 `app_install_proposal` 后交由服务端原子挂载并即时同步刷新顶栏胶囊与 `a2ui.card_answered` 状态持久化；打通 `draft` 悬浮起草条采用发送与丢弃。
- [x] **TA.3 `external_web` 真沙箱嵌入与 Bot 一键接入体验**（`client/lib/ui/apps/`、`client/lib/ui/assistant/`）：Web 抽屉实现真实受控沙箱 `<iframe>`（`sandbox="allow-scripts allow-forms allow-popups"` + `no-referrer` + URL fragment `#oim_ctx=` 短效上下文，严禁主账号 Token）；「助手与托管」提供一键复制接入命令与实时连通状态检查。
- [x] **TA.4 Phase A 全链路验收**：`server` & `starter-bot`（13/13）`-race` + `client`（23/23）单测 + 隔离 `18095` 黑盒 `37/37` + Chrome 实机跑通双人 `Owner-Gate` 批准回复、`propose` 审批长应用 + 拒后冷却 `429`、`manage` 直建、外部问答卡、流式点停止、托管 `draft` + `via_agent_id` 角标、以及真实沙箱 `<iframe>`。

### Phase B · 真实账号认证与个人资料
- [x] **TB.1 服务端真实账户与 Refresh 轮换**（`server/internal/auth` / `ports` / `adapters` / `kernel` / `api`）：基于纯 Go 1.24 零 CGo 密码哈希（`crypto/pbkdf2` 120,000 次迭代 SHA-256 + 随机盐）实现 `POST /v1/auth/register`（支持可选邀请码）、`login`、`refresh`（轮换与重放吊销）、`logout`，`GET/PATCH /v1/me/profile` 与 `POST /v1/me/password`（`Human-Only`，托管令牌 `403`）；`dev-token` 仅限 `OPENIM_ENV=development` 开放，生产态实测 `404`。
- [x] **TB.2 客户端登录/注册流程与资料编辑**（`client/lib/ui/auth/`、`shell/`）：登录注册页（Modern Pure Light）、`localStorage` Token 持久化与 `401 -> refresh` 自动续期、左下角头像浮层编辑昵称/头像/简介/密码与退出登录，Chrome 实机注册-强刷保活-改资料-改密-退出重登全链路验收通过。

### Phase C · 真多媒体交互（彻底去样本硬编码）
- [x] **TC.1 真实本地文件、拖拽与粘贴上传**（`server/internal/api/artifacts.go`、`client/`）：服务端放行 `audio/webm|ogg|mp4|mpeg|wav` 与 `video/webm` 安全内联 MIME（含 `;codecs=...` 参数归一）；客户端彻底移除 `sendSample*` 演示数据，接入 `<input type="file">` 选择器、窗口拖拽上传、剪贴板 `Ctrl+V` 贴图、上传进度条与失败一键重试。
- [x] **TC.2 图片灯箱、真视频播放、文件下载与语音消息**：图片全屏缩放（`InteractiveViewer`）+ `保存原图` 真下载、Web 原生 `<video controls>`（鉴权字节转 `blob:` URL，兼容 `Range 206`）真解码播放、PDF/文件真下载、Web `MediaRecorder` 语音录制与 `<audio controls>` 波形播放；隔离黑盒 `32/32`、Flutter `31/31` 与 Chrome `setInputFiles` 真机全链路验收通过。

### Phase D · 高频聊天操作与大数据量性能
- [x] **TD.1 撤回、编辑、转发与多选**：实现 `POST .../recall`（本人 2 分钟内或群主可撤回、服务端 `/sync` 与搜索同步脱敏不泄漏原内容）、`PATCH .../events/{seq}` 编辑、复制纯文本、单条转发与多选合并转发及多端状态同步。
- [x] **TD.2 反向历史分页、全文搜索与草稿保留**：Pebble 反向迭代器（`SeekLT`/`Last`/`Prev`）支持 `before_seq` + `limit=50` 首屏拉新与上滑懒加载（含跨窗口撤回/编辑叠加还原）；`GET /v1/search/messages` 严格按成员隔离全文检索并点击跳转高亮；底部 `回到底部 / N 条新消息` 锚点与切群本地 `[草稿]` 保留；隔离 `45/45`、Flutter `37/37` 与 Chrome 120 条分页/搜索实机全通过。

### Phase E · 社交关系、群成员治理与通知体验（不含已读回执）
- [x] **TE.1 好友搜索、申请、备注与拉黑**（`server/internal/kernel/social.go`、`client/`）：按用户名/ID 搜索用户、发好友申请、同意/拒绝、备注名与拉黑拦截 DM。
- [x] **TE.2 群成员全生命周期治理（`Human-Only`）**：拉人、踢人、主动退群、解散群、改群名/头像/公告、设管理员/转群主及加群邀请码。
- [x] **TE.3 会话置顶/免打扰、桌面通知与体验质感**：`PATCH /v1/rooms/{id}/preferences` 置顶与免打扰、浏览器桌面通知 + 提示音开关、WS 零落库 `typing` 临时提示、代码块一键复制、安全链接预览与群应用 CSV/Markdown 导出；Chrome 双账号实机验收通过。

### Phase F · 生产流式存储、风控限流与一键部署加固
- [x] **TF.1 零拷贝媒体服务与缩略图**（`server/internal/api/artifacts.go`）：下载改造为 `*os.File` + `http.ServeContent` 零拷贝分段传输（降低大视频内存峰值），支持图片缩略图与对象存储接口预留。
- [x] **TF.2 HTTP/WS 令牌桶限流与部署脚本**：按账号/IP 限流（`429` + `Retry-After`）、多阶段零 CGo `deploy/Dockerfile`、`docker-compose.yml`、`Caddyfile.example` 与 Pebble 热备份脚本。
- [x] **TF.3 终审回归与压测对比**：全模块 `-race` + Flutter 全绿 + 复跑隔离性能基准验证优化后吞吐/内存指标 + 密钥与路径卫生扫描零告警。

### Phase G · 通用互动网页与外部网址沙箱卡片（Chat Artifacts · `playable_html` / `playable_url`）
- [x] **PG.1 客户端双模沙箱（单文件网页 + 互动网址）与外部资源加载**（`client/lib/services/playable_html_sanitizer.dart`、`client/lib/ui/chat/playable_html_sandbox*.dart`、`media_viewer.dart`、`chat_stage.dart`、`app_store.dart`）：支持单文件 `.html`（上限 `2 MiB`，独立沙箱放行外部 CDN/媒体/API 资源且禁用 `allow-same-origin` 隔离主站凭证）与 `http(s)://` 互动网址（支持输入框 `+ -> 互动网址` 弹窗与 Bot 投递 `entry_url`，仅严格跨域时开放 `allow-same-origin`）；时间线统一以封面图或纯 Flutter 卡片呈现（零内联 iframe），点击后按需打开沙箱剧场弹窗运行；平台保持业务无关，不内置游戏或战绩回传接口。
- [x] **PG.2 服务端安全回归与零 AI 协议边界收口**（`server/internal/api/artifacts_test.go`、`bridges/starter-bot/`）：验证 `.html` 附件保持 `attachment` + `nosniff` 阻断同源 XSS 及 `javascript:` 等危险协议拦截；`starter-bot` 收敛为极简零 AI 参考协议 Bot（仅保留流式回复、多应用读写、交互卡片与积压 ACK 示范）。
- [x] **PG.3 外部 CLI Agent 桥接统一收口至 `bridges/agentic-bridge`**：CLI 助手驱动、密钥隔离（不向子进程暴露 `OPENIM_BOT_KEY`）以及 `playable_html` / `playable_url` 卡片投递能力全部统一沉淀于 `bridges/agentic-bridge` 与规范 Skills（见 Phase H）。

### Phase H · 统一桌面 Agent 桥接器、极瘦 MCP 与 Codex/OpenClaw 适配（`agentic-bridge`）
- [x] **PH.1 服务端 `decision_card` 实时回执与状态查询**（`server/internal/kernel/kernel.go`、`api/server.go`、`api/bot_cards_test.go`）：`AnswerCard` 为 `decision_card` 向归属 Bot 推送实时 `a2ui.card_answered`（`is_mentioned=false`），新增 `GET /v1/bots/{botId}/cards/{cardSeq}`（按 `authorizeBotAccess` 与房间归属隔离校验）。
- [x] **PH.2 统一零依赖 Go 单二进制 `bridges/agentic-bridge`（`daemon` + `mcp` + `setup`）**：落地 **Codex CLI**（`exec` / `exec resume` JSONL 流式、`-i` 图片、失效会话自动重试、`WaitDelay` + 进程树终止）与 **OpenClaw**（`agent --json`、`--session-id`/`--session-key`/`--new-session`、`--agent`/`--local`）一等适配器；实现分房间 FIFO 串行队列、全局并发信号量、`6s` 流式心跳保活、附件自动下载、任务完成后延迟 `ACK`、环回单轮房间隔离回调 `$OPENIM_TASK_API_URL`，以及 6 工具极瘦 stdio MCP Server（支持 BotKey 与 DelegationKey、`>64KB` 大载荷与 `--allowed-rooms`）。
- [x] **PH.3 规范 Skills 与旧桥清理**：收敛为 `agentic-im-bot-reply` 与 `agentic-im-copilot`（位于 `bridges/skills/`，后续已统一合并至根目录 `skills/agentic-im/`），退役并删除旧 `bridges/agent-cli/` 与重复的 `html-bot`，补齐双模块单测与 Pebble 真机 E2E（`server/e2e/agentic_bridge_e2e_test.go`）。

### Phase I · 生产级 PostgreSQL `EventStore` 适配器与容器化部署
- [x] **PI.1 纯 Go PostgreSQL `EventStore` 驱动**（`server/internal/adapters/postgres/schema.sql`、`store.go`、`register.go`、`postgres_unit_test.go`、`postgres_test.go`、`cmd/agentic-im-server/main.go`）：基于零 CGo `github.com/jackc/pgx/v5` 实现全部 42 个 `ports.EventStore` 方法；内置 15 表幂等 DDL（含局部/复合索引与 `pg_advisory_xact_lock` 多副本并发建表锁）、`OPENIM_STORE=postgres|postgresql|pgsql` 与 `OPENIM_POSTGRES_DSN`/`DATABASE_URL` 环境变量切换、`RedactDSN` 口令脱敏、`FOR UPDATE` 房间序列原子分配及字典序 `user_pts_counters` 防死锁更新。
- [x] **PI.2 容器编排、热备脚本与 CI 真实 PostgreSQL 门控**（`deploy/docker-compose.yml`、`.env.example`、`scripts/backup_postgres.sh`、`.github/workflows/ci.yml`）：`docker-compose.yml` 默认拉起 `postgres:16-alpine` + `agentic-im-server`（无硬编码口令），保留 `OPENIM_STORE=pebble` 单二进制零依赖默认态；新增 `backup_postgres.sh`（`pg_dump -Fc` + SHA-256 校验恢复）与 CI `go-server-postgres` 任务；已实机启动 PostgreSQL 16.9 跑通全量 `porttest.RunEventStoreConformance`、重连持久化、20 并发无死锁压测与 `Kernel` 闭环（`-race` 全部通过）。
