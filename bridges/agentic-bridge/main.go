package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/adapter"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/daemon"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/mcp"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/setup"
)

const bridgeVersion = "1.0.0"

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(2)
	}
	sub := strings.ToLower(strings.TrimSpace(os.Args[1]))
	switch sub {
	case "daemon":
		if err := runDaemonCmd(os.Args[2:]); err != nil {
			log.New(os.Stderr, "[agentic-bridge] ", log.LstdFlags).Fatal(err)
		}
	case "mcp":
		if err := runMCPCmd(os.Args[2:]); err != nil {
			log.New(os.Stderr, "[agentic-bridge mcp] ", log.LstdFlags).Fatal(err)
		}
	case "setup":
		if err := runSetupCmd(os.Args[2:]); err != nil {
			log.New(os.Stderr, "[agentic-bridge setup] ", log.LstdFlags).Fatal(err)
		}
	case "version", "--version", "-v":
		fmt.Printf("agentic-bridge %s\n", bridgeVersion)
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", sub)
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `agentic-bridge — Unified Zero-Dep Bridge & MCP Server for AgenticIM

Usage:
  agentic-bridge daemon [flags]   Run WS daemon connecting AgenticIM @mentions to Codex / OpenClaw / generic CLI
  agentic-bridge mcp    [flags]   Run stdio JSON-RPC 2.0 MCP server (6 lean IM tools)
  agentic-bridge setup  [flags]   Print ready-to-paste Codex or OpenClaw MCP/Daemon configuration
  agentic-bridge version          Print version`)
}

func runDaemonCmd(args []string) error {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	serverURL := fs.String("server", getenv("OPENIM_SERVER_URL", "http://127.0.0.1:8090"), "agentic-im-server base URL")
	botID := fs.String("bot-id", getenv("OPENIM_BOT_ID", ""), "Bound Bot ID")
	botKey := fs.String("bot-key", "", "Bot Key (defaults to OPENIM_BOT_KEY env)")
	workspaceID := fs.String("workspace", getenv("OPENIM_WORKSPACE_ID", "ws_default"), "Workspace ID")
	agentKind := fs.String("agent", getenv("OPENIM_AGENT", "codex"), "Desktop agent adapter: codex | openclaw | generic")
	agentCmd := fs.String("agent-cmd", getenv("OPENIM_AGENT_CMD", ""), "Override agent CLI executable")
	agentArgsRaw := fs.String("agent-args", getenv("OPENIM_AGENT_ARGS", ""), "Optional space-separated prefix args (or use OPENIM_AGENT_ARGS_JSON)")
	codexSandbox := fs.String("codex-sandbox", getenv("OPENIM_CODEX_SANDBOX", "read-only"), "Codex sandbox mode (read-only|workspace-write|danger-full-access)")
	model := fs.String("model", getenv("OPENIM_AGENT_MODEL", ""), "Optional model override for Codex")
	openclawAgent := fs.String("openclaw-agent", getenv("OPENIM_OPENCLAW_AGENT", ""), "OpenClaw --agent partition ID")
	openclawLocal := fs.Bool("openclaw-local", parseEnvBool("OPENIM_OPENCLAW_LOCAL", false), "Pass --local to openclaw agent")
	stateless := fs.Bool("stateless", parseEnvBool("OPENIM_STATELESS", false), "Disable per-room session resume")
	workDir := fs.String("workdir", getenv("OPENIM_WORKDIR", ""), "Working directory for spawned desktop agent")
	skillFile := fs.String("skill-file", getenv("OPENIM_BOT_SKILL_FILE", ""), "Optional SKILL.md path(s) injected into turns (comma-separated)")
	handleAllMessages := fs.Bool("handle-all-messages", parseEnvBool("OPENIM_HANDLE_ALL_MESSAGES", false), "Handle non-mentioned human chat.message events (for passive group-app capture)")
	sessionFile := fs.String("session-file", getenv("OPENIM_SESSION_FILE", defaultSessionPath()), "JSON path persisting per-room session IDs")
	maxConc := fs.Int("max-concurrency", parseEnvInt("OPENIM_MAX_CONCURRENCY", 2), "Max concurrent agent turns across rooms")
	execTimeoutRaw := fs.String("exec-timeout", getenv("OPENIM_EXEC_TIMEOUT", "180s"), "Agent turn execution timeout")
	waitDelayRaw := fs.String("exec-wait-delay", getenv("OPENIM_EXEC_WAIT_DELAY", "3s"), "WaitDelay after exit before closing inherited pipes")
	disableTaskAPI := fs.Bool("disable-task-api", false, "Disable loopback single-turn task callback API")
	if err := fs.Parse(args); err != nil {
		return err
	}

	resolvedKey := strings.TrimSpace(*botKey)
	if resolvedKey == "" {
		resolvedKey = strings.TrimSpace(os.Getenv("OPENIM_BOT_KEY"))
	}
	execTimeout, err := time.ParseDuration(strings.TrimSpace(*execTimeoutRaw))
	if err != nil {
		return fmt.Errorf("invalid --exec-timeout: %w", err)
	}
	waitDelay, err := time.ParseDuration(strings.TrimSpace(*waitDelayRaw))
	if err != nil {
		return fmt.Errorf("invalid --exec-wait-delay: %w", err)
	}

	prefixArgs, err := parseArgsList(*agentArgsRaw, os.Getenv("OPENIM_AGENT_ARGS_JSON"))
	if err != nil {
		return err
	}
	extraArgs := fs.Args()

	var ag adapter.AgentAdapter
	switch strings.ToLower(strings.TrimSpace(*agentKind)) {
	case "codex":
		ag = adapter.NewCodexAdapter(adapter.CodexConfig{
			Command:    *agentCmd,
			PrefixArgs: prefixArgs,
			ExtraArgs:  extraArgs,
			Sandbox:    *codexSandbox,
			Model:      *model,
			Stateless:  *stateless,
			Timeout:    execTimeout,
			WaitDelay:  waitDelay,
		})
	case "openclaw":
		ag = adapter.NewOpenClawAdapter(adapter.OpenClawConfig{
			Command:    *agentCmd,
			PrefixArgs: prefixArgs,
			ExtraArgs:  extraArgs,
			AgentID:    *openclawAgent,
			Local:      *openclawLocal,
			Stateless:  *stateless,
			Timeout:    execTimeout,
			WaitDelay:  waitDelay,
		})
	case "generic":
		ag, err = adapter.NewGenericAdapter(adapter.GenericConfig{
			Command:    *agentCmd,
			PrefixArgs: prefixArgs,
			ExtraArgs:  extraArgs,
			Timeout:    execTimeout,
			WaitDelay:  waitDelay,
		})
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported --agent %q (expected codex, openclaw, or generic)", *agentKind)
	}

	logger := log.New(os.Stdout, "[agentic-bridge] ", log.LstdFlags)
	d, err := daemon.New(daemon.Config{
		ServerURL:         *serverURL,
		BotID:             *botID,
		BotKey:            resolvedKey,
		WorkspaceID:       *workspaceID,
		Adapter:           ag,
		SkillFile:         strings.TrimSpace(*skillFile),
		HandleAllMessages: *handleAllMessages,
		WorkDir:           strings.TrimSpace(*workDir),
		SessionFile:       strings.TrimSpace(*sessionFile),
		MaxConcurrency:    *maxConc,
		DisableTaskAPI:    *disableTaskAPI,
		Logger:            logger,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Printf("daemon starting bot=%s adapter=%s server=%s", *botID, ag.Name(), *serverURL)
	return d.Run(ctx)
}

func runMCPCmd(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	serverURL := fs.String("server", getenv("OPENIM_SERVER_URL", "http://127.0.0.1:8090"), "agentic-im-server base URL")
	workspaceID := fs.String("workspace", getenv("OPENIM_WORKSPACE_ID", "ws_default"), "Workspace ID")
	botID := fs.String("bot-id", getenv("OPENIM_BOT_ID", ""), "Bound Bot ID (required for im_ask_approval)")
	tokenFlag := fs.String("token", "", "Bearer token (defaults to OPENIM_TOKEN, OPENIM_BOT_KEY, or OPENIM_DELEGATION_KEY)")
	allowedRoomsRaw := fs.String("allowed-rooms", getenv("OPENIM_MCP_ALLOWED_ROOMS", ""), "Optional comma-separated room allowlist")
	if err := fs.Parse(args); err != nil {
		return err
	}

	tok := firstNonEmpty(
		*tokenFlag,
		os.Getenv("OPENIM_TOKEN"),
		os.Getenv("OPENIM_BOT_KEY"),
		os.Getenv("OPENIM_DELEGATION_KEY"),
	)
	var allowed []string
	for _, part := range strings.Split(*allowedRoomsRaw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			allowed = append(allowed, p)
		}
	}

	// CRITICAL: Never write logs to os.Stdout in stdio MCP mode.
	logger := log.New(os.Stderr, "[agentic-bridge mcp] ", log.LstdFlags)
	srv, err := mcp.NewOpenIMServer(mcp.Config{
		ServerURL:    *serverURL,
		Token:        tok,
		WorkspaceID:  *workspaceID,
		BotID:        *botID,
		AllowedRooms: allowed,
		Logger:       logger,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return srv.Serve(ctx, os.Stdin, os.Stdout)
}

func runSetupCmd(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	client := fs.String("client", "codex", "Target client: codex | openclaw")
	serverURL := fs.String("server", getenv("OPENIM_SERVER_URL", "http://127.0.0.1:8090"), "agentic-im-server base URL")
	botID := fs.String("bot-id", getenv("OPENIM_BOT_ID", ""), "Bot ID")
	workDir := fs.String("workdir", ".", "Target workspace directory for daemon")
	skillFile := fs.String("skill-file", "./skills/agentic-im/SKILL.md", "Skill markdown file path(s) (comma-separated)")
	binary := fs.String("binary", "agentic-bridge", "agentic-bridge executable name or path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	text, err := setup.Render(setup.Options{
		Client:    *client,
		ServerURL: *serverURL,
		BotID:     *botID,
		WorkDir:   *workDir,
		SkillFile: *skillFile,
		Binary:    *binary,
	})
	if err != nil {
		return err
	}
	fmt.Print(text)
	return nil
}

func parseArgsList(rawFields, rawJSON string) ([]string, error) {
	if trimmed := strings.TrimSpace(rawJSON); trimmed != "" {
		var out []string
		if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
			return nil, fmt.Errorf("invalid OPENIM_AGENT_ARGS_JSON: %w", err)
		}
		return out, nil
	}
	if strings.TrimSpace(rawFields) != "" {
		return strings.Fields(rawFields), nil
	}
	return nil, nil
}

func defaultSessionPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return "./.agentic-bridge-sessions.json"
	}
	return filepath.Join(dir, "agentic-bridge", "sessions.json")
}

func getenv(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseEnvInt(k string, def int) int {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func parseEnvBool(k string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(k)))
	switch v {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return def
	}
}
