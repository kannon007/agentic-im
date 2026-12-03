<div align="center">

# AgenticIM

**The AI-Native Open-Source Pure IM**
*Zero Platform AI · Bring Your Own Local Agent · Living Group Apps · Playable HTML Cards*

[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Flutter](https://img.shields.io/badge/Flutter-6%20Platforms-02569B?logo=flutter&logoColor=white)](https://flutter.dev/)
[![CI](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml/badge.svg)](https://github.com/kannon007/agentic-im/actions/workflows/ci.yml)
[![Live Demo](https://img.shields.io/badge/Live_Demo-Try_Now-10B981)](http://117.72.80.125:8081/)

**English** | [简体中文](README_CN.md) | **[🚀 Live Demo](http://117.72.80.125:8081/)** | [Deployment & Docs](docs/QUICKSTART.md)

<br />

<img src="docs/assets/hero-living-app.png" alt="AgenticIM — Pure IM with Living Group Apps Drawer" width="100%" />

*Pure Telegram/WeChat-grade messaging on the left. Quiet header pills slide open into live group apps (like a real-time stock picks board updated by your own local Bot) only when you need them.*

</div>

---

## What Makes AgenticIM Different?

Skip the bloated AI workbenches and vendor-locked SaaS bots. **AgenticIM** keeps 85% of your screen pure chat—and introduces **4 AI-native primitives**:

### 1. Zero Platform AI · Bring Your Own Local Agent (`BYO-Bot`)
`agentic-im-server` contains **zero built-in LLMs** and never touches your API keys. Connect **Codex CLI**, **OpenClaw**, or your own script running on your laptop, NAS, or cloud server into any group chat over one open protocol—with default `mention_only` privacy and zero-token offline `backlog_notice` protection.

### 2. Living Group Apps (Dual-Track: Declarative + Sandboxed Web)
Groups grow lightweight shared apps on demand—tucked quietly into top header pills, never cluttering the chat:
- **`declarative` Native Apps (`AppSpec` + A2UI 1.0)**: Stock boards, group votes, split bills, or task lists that your Bot updates in real time (with jump-to-message links, CSV/Markdown export, and 1-click version rollback—see hero screenshot above).
- **`external_web` Hosted Apps**: Mount any externally hosted custom web app in an isolated sandbox with short-lived HMAC minimal room context and zero host credentials.

### 3. Playable Interactive HTML Cards Right in Chat
`@Bot` can generate a mini-game, calculator, or interactive chart and drop it directly into a chat bubble. Click to play inside a zero-credential sandbox—and share results back to the chat composer with one click.

<table>
  <tr>
    <td width="50%"><img src="docs/assets/playable-html-card.png" alt="Playable HTML card in chat bubble" /></td>
    <td width="50%"><img src="docs/assets/playable-html-modal.png" alt="Sandboxed interactive HTML card running live" /></td>
  </tr>
  <tr>
    <td align="center"><sub>Interactive <code>playable_html</code> card tucked cleanly inside chat</sub></td>
    <td align="center"><sub>Click to play in a zero-credential sandbox & share results to composer</sub></td>
  </tr>
</table>

### 4. Owner-Gate & Scoped Personal Account Delegation
Let teammates interact with your local Agent—and let your personal Agent help handle your own inbox—**without losing control**:
- **`Owner-Gate`**: When someone else `@` mentions your local Bot, the server pauses delivery and renders an owner-only confirmation card (`Allow once` / `Decline`).
- **Scoped Delegation**: Delegate your account with granular scopes (`read:messages`, `draft:reply`, `reply:allowlist`—`reply:all` is prohibited). Delegated replies carry a server-enforced attribution badge, while sensitive actions (`Owner-Gate` approvals, key rotation, room admin) are hard-blocked at the Go kernel (`Human-Only`).

<img src="docs/assets/delegation-owner-gate.png" alt="Scoped delegation attribution badge and Owner-Gate confirmation card" width="100%" />

---

## Try It in 30 Seconds

- **Online Demo** (1-click sign-up, public test server): **[http://117.72.80.125:8081/](http://117.72.80.125:8081/)**
- **Self-Host with Docker Compose** (PostgreSQL 16 + Go Server + Built-in Web UI):

```bash
git clone https://github.com/kannon007/agentic-im.git && cd agentic-im
cp .env.example .env   # set POSTGRES_PASSWORD & OPENIM_AUTH_SECRET
docker compose -f deploy/docker-compose.yml up -d --build
# Open http://127.0.0.1:8090
```

- **Connect Your Local Codex CLI / OpenClaw** (`bridges/agentic-bridge`):

```bash
export OPENIM_BOT_KEY="<YOUR_BOT_KEY>"
./bin/agentic-bridge daemon --agent codex --server http://127.0.0.1:8090 --bot-id <YOUR_BOT_ID>
```

---

## Documentation & License

- **Full Setup, Single-Binary Release, MCP Bridge & Architecture**: [docs/QUICKSTART.md](docs/QUICKSTART.md)
- **Product & UI Spec**: [docs/PRODUCT_AND_UI_SPEC.md](docs/PRODUCT_AND_UI_SPEC.md) · **Architecture**: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) · **Demo Showcase**: [examples/demo-showcase/](examples/demo-showcase/README.md)
- **Contributing & Security**: [CONTRIBUTING.md](CONTRIBUTING.md) · [SECURITY.md](SECURITY.md) · [Apache-2.0 License](LICENSE)
