package adapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/proc"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
)

// CodexConfig configures the first-class Codex CLI adapter (`codex exec` / `codex exec resume`).
type CodexConfig struct {
	Command    string
	PrefixArgs []string
	ExtraArgs  []string
	Sandbox    string
	Model      string
	Stateless  bool
	Timeout    time.Duration
	WaitDelay  time.Duration
}

type CodexAdapter struct {
	cfg CodexConfig
}

func NewCodexAdapter(cfg CodexConfig) *CodexAdapter {
	if strings.TrimSpace(cfg.Command) == "" {
		cfg.Command = "codex"
	}
	if strings.TrimSpace(cfg.Sandbox) == "" {
		cfg.Sandbox = "read-only"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 180 * time.Second
	}
	if cfg.WaitDelay <= 0 {
		cfg.WaitDelay = 3 * time.Second
	}
	return &CodexAdapter{cfg: cfg}
}

func (a *CodexAdapter) Name() string { return "codex" }

func (a *CodexAdapter) RunTurn(ctx context.Context, req RunRequest) (RunResult, error) {
	sessionID := strings.TrimSpace(req.SessionID)
	if req.ForceNewSession || a.cfg.Stateless {
		sessionID = ""
	}

	res, err := a.runOnce(ctx, req, sessionID)
	if err != nil && sessionID != "" && ctx.Err() == nil {
		// Auto-recover from stale/expired Codex thread_id with one clean fresh session.
		if req.OnStatus != nil {
			req.OnStatus("检测到旧会话已失效，正在新建 Codex 会话重试...")
		}
		freshRes, freshErr := a.runOnce(ctx, req, "")
		freshRes.RetriedFresh = true
		return freshRes, freshErr
	}
	return res, err
}

func (a *CodexAdapter) runOnce(ctx context.Context, req RunRequest, sessionID string) (RunResult, error) {
	tmpDir, err := os.MkdirTemp("", "openim-codex-*")
	if err != nil {
		return RunResult{}, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	lastMsgPath := filepath.Join(tmpDir, "last_message.txt")

	args := append([]string(nil), a.cfg.PrefixArgs...)
	if sessionID != "" {
		// Note: `codex exec resume` intentionally omits -s and -C (not supported by resume subcommand).
		args = append(args, "exec", "resume", "--json", "--skip-git-repo-check")
	} else {
		args = append(args, "exec", "--json", "--skip-git-repo-check", "-s", a.cfg.Sandbox)
		if req.WorkDir != "" {
			args = append(args, "-C", req.WorkDir)
		}
		if a.cfg.Stateless {
			args = append(args, "--ephemeral")
		}
	}
	if m := strings.TrimSpace(a.cfg.Model); m != "" {
		args = append(args, "-m", m)
	}
	for _, img := range req.ImagePaths {
		if strings.TrimSpace(img) != "" {
			args = append(args, "-i", img)
		}
	}
	args = append(args, "-o", lastMsgPath)
	args = append(args, a.cfg.ExtraArgs...)
	if sessionID != "" {
		args = append(args, sessionID)
	}
	args = append(args, "-")

	execCtx, cancelExec := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancelExec()

	cmd := exec.CommandContext(execCtx, a.cfg.Command, args...)
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	cmd.Stdin = strings.NewReader(req.Prompt)
	cmd.Env = protocol.FilterChildEnv(os.Environ(), req.ExtraEnv)
	cmd.WaitDelay = a.cfg.WaitDelay
	proc.ConfigureGroup(cmd)
	cmd.Cancel = func() error {
		proc.KillTree(cmd)
		return nil
	}

	var parseMu sync.Mutex
	capturedSession := sessionID
	var agentMessages []string
	var jsonError string
	var plainLines []string

	handleLine := func(line string) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			return
		}
		var ev codexJSONEvent
		if json.Unmarshal([]byte(trimmed), &ev) != nil || ev.Type == "" {
			parseMu.Lock()
			plainLines = append(plainLines, line)
			parseMu.Unlock()
			return
		}

		switch ev.Type {
		case "thread.started":
			if ev.ThreadID != "" {
				parseMu.Lock()
				capturedSession = ev.ThreadID
				parseMu.Unlock()
			}
		case "item.started":
			if ev.Item != nil && req.OnStatus != nil {
				switch ev.Item.Type {
				case "command_execution":
					req.OnStatus("Codex 正在执行命令...")
				case "mcp_tool_call":
					req.OnStatus("Codex 正在调用 MCP 工具...")
				case "file_change":
					req.OnStatus("Codex 正在检查/修改文件...")
				}
			}
		case "item.completed":
			if ev.Item == nil {
				return
			}
			switch ev.Item.Type {
			case "reasoning":
				if req.OnStatus != nil {
					summary := summarizeSingleLine(ev.Item.Text, 48)
					if summary != "" {
						req.OnStatus("Codex 正在思考：" + summary)
					} else {
						req.OnStatus("Codex 正在思考...")
					}
				}
			case "agent_message":
				if strings.TrimSpace(ev.Item.Text) != "" {
					parseMu.Lock()
					agentMessages = append(agentMessages, ev.Item.Text)
					full := strings.Join(agentMessages, "\n\n")
					parseMu.Unlock()
					if req.OnTextUpdate != nil {
						req.OnTextUpdate(full)
					}
				}
			}
		case "turn.failed", "error":
			msg := strings.TrimSpace(ev.Message)
			if msg == "" && ev.Error != nil {
				msg = strings.TrimSpace(ev.Error.Message)
			}
			if msg != "" {
				parseMu.Lock()
				jsonError = msg
				parseMu.Unlock()
			}
		}
	}

	stdoutWriter := newLineStreamWriter(4*1024*1024, handleLine)
	stderrWriter := proc.NewLimitedBuffer(1 * 1024 * 1024)
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter

	runErr := cmd.Run()
	stdoutWriter.Flush()

	if ctx.Err() != nil {
		return RunResult{
			SessionID: capturedSession,
			RawStdout: stdoutWriter.String(),
			RawStderr: stderrWriter.String(),
		}, ctx.Err()
	}

	parseMu.Lock()
	finalText := strings.TrimSpace(strings.Join(agentMessages, "\n\n"))
	plainFallback := strings.TrimSpace(strings.Join(plainLines, "\n"))
	errText := jsonError
	finalSession := capturedSession
	parseMu.Unlock()

	if finalText == "" {
		if rawLast, lErr := os.ReadFile(lastMsgPath); lErr == nil {
			finalText = strings.TrimSpace(string(rawLast))
		}
	}
	if finalText == "" {
		finalText = plainFallback
	}

	if errors.Is(runErr, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() && finalText != "" {
		runErr = nil
	}

	res := RunResult{
		SessionID: finalSession,
		RawStdout: stdoutWriter.String(),
		RawStderr: stderrWriter.String(),
		FinalText: finalText,
	}
	if runErr != nil {
		if errText != "" {
			return res, fmt.Errorf("%w: %s", runErr, errText)
		}
		if stderr := strings.TrimSpace(res.RawStderr); stderr != "" {
			return res, fmt.Errorf("%w: %s", runErr, stderr)
		}
		return res, runErr
	}
	return res, nil
}

type codexJSONEvent struct {
	Type     string          `json:"type"`
	ThreadID string          `json:"thread_id"`
	Message  string          `json:"message"`
	Error    *codexJSONError `json:"error"`
	Item     *codexJSONItem  `json:"item"`
}

type codexJSONError struct {
	Message string `json:"message"`
}

type codexJSONItem struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Text string `json:"text"`
}

func summarizeSingleLine(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.TrimSpace(strings.Trim(s, "*`# "))
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
}
