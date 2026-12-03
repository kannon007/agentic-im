package setup

import (
	"fmt"
	"strings"
)

type Options struct {
	Client    string
	ServerURL string
	BotID     string
	WorkDir   string
	SkillFile string
	Binary    string
}

// Render builds ready-to-paste MCP, Skill, and Daemon setup snippets for codex or openclaw.
// It uses strictly placeholder tokens (<YOUR_BOT_KEY> / <YOUR_DELEGATION_KEY>) and never real credentials.
func Render(opts Options) (string, error) {
	client := strings.ToLower(strings.TrimSpace(opts.Client))
	serverURL := strings.TrimSpace(opts.ServerURL)
	if serverURL == "" {
		serverURL = "http://127.0.0.1:8090"
	}
	botID := strings.TrimSpace(opts.BotID)
	if botID == "" {
		botID = "<YOUR_BOT_ID>"
	}
	workDir := strings.TrimSpace(opts.WorkDir)
	if workDir == "" {
		workDir = "."
	}
	skillFile := strings.TrimSpace(opts.SkillFile)
	if skillFile == "" {
		skillFile = "./skills/agentic-im/SKILL.md"
	}
	bin := strings.TrimSpace(opts.Binary)
	if bin == "" {
		bin = "agentic-bridge"
	}

	switch client {
	case "codex":
		return fmt.Sprintf(`# AgenticIM Setup Guide for Codex CLI

## 1. Outbound MCP (Codex -> AgenticIM)
Add to ~/.codex/config.toml (or run the CLI command below):

[mcp_servers.agenticim]
command = %q
args = ["mcp", "--server", %q, "--bot-id", %q]

[mcp_servers.agenticim.env]
OPENIM_BOT_KEY = "<YOUR_BOT_KEY>"
# Or for personal account delegation (draft/read/allowlist):
# OPENIM_DELEGATION_KEY = "<YOUR_DELEGATION_KEY>"

# Equivalent Codex CLI registration:
# codex mcp add agenticim --env OPENIM_BOT_KEY=<YOUR_BOT_KEY> -- %s mcp --server %s --bot-id %s

## 2. Inbound Daemon (AgenticIM @mention -> Codex CLI)
%s daemon --agent codex --server %s --bot-id %s --workdir %q --skill-file %q

# Set OPENIM_BOT_KEY=<YOUR_BOT_KEY> in your shell before running daemon.
# On Windows / non-standard installs using node codex.js:
#   OPENIM_AGENT_CMD=node OPENIM_AGENT_ARGS_JSON='["<PATH_TO_CODEX_JS>"]' %s daemon --agent codex ...

## 3. Canonical Skills (agentskills.io standard)
- Unified AgenticIM skill: ./skills/agentic-im/SKILL.md (with references/ & scripts/)
- Custom overlays:         pass comma-separated paths to --skill-file if needed
- Auto-discovery:      link or copy ./skills/* into ~/.codex/skills/ (or ~/.openclaw/skills/) per the agentskills.io standard.
`, bin, serverURL, botID, bin, serverURL, botID, bin, serverURL, botID, workDir, skillFile, bin), nil

	case "openclaw":
		return fmt.Sprintf(`# AgenticIM Setup Guide for OpenClaw

## 1. Outbound MCP (OpenClaw -> AgenticIM)
Merge into ~/.openclaw/openclaw.json (or run the CLI command below):

{
  "mcp": {
    "servers": {
      "agenticim": {
        "command": %q,
        "args": ["mcp", "--server", %q, "--bot-id", %q],
        "env": {
          "OPENIM_BOT_KEY": "<YOUR_BOT_KEY>"
        },
        "enabled": true
      }
    }
  }
}

# Equivalent OpenClaw CLI registration:
# openclaw mcp add agenticim --command %s --arg mcp --arg --server --arg %s --arg --bot-id --arg %s

## 2. Inbound Daemon (AgenticIM @mention -> OpenClaw CLI)
%s daemon --agent openclaw --server %s --bot-id %s --workdir %q --skill-file %q

# Optional OpenClaw flags:
#   --openclaw-agent main      (target configured agent partition)
#   --openclaw-local           (execute locally via --local)
# Set OPENIM_BOT_KEY=<YOUR_BOT_KEY> in your shell before running daemon.

## 3. Canonical Skills (agentskills.io standard)
- Unified AgenticIM skill: ./skills/agentic-im/SKILL.md (with references/ & scripts/)
- Custom overlays:         pass comma-separated paths to --skill-file if needed
- Auto-discovery:      link or copy ./skills/* into ~/.openclaw/skills/ (or ~/.codex/skills/) per the agentskills.io standard.
`, bin, serverURL, botID, bin, serverURL, botID, bin, serverURL, botID, workDir, skillFile), nil

	default:
		return "", fmt.Errorf("unsupported --client %q (expected codex or openclaw)", opts.Client)
	}
}
