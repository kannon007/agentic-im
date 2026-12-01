package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/proc"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
)

// OpenClawConfig configures the first-class OpenClaw CLI adapter (`openclaw agent --json`).
type OpenClawConfig struct {
	Command    string
	PrefixArgs []string
	ExtraArgs  []string
	AgentID    string
	Local      bool
	Stateless  bool
	Timeout    time.Duration
	WaitDelay  time.Duration
}

type OpenClawAdapter struct {
	cfg OpenClawConfig
}

func NewOpenClawAdapter(cfg OpenClawConfig) *OpenClawAdapter {
	if strings.TrimSpace(cfg.Command) == "" {
		cfg.Command = "openclaw"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 180 * time.Second
	}
	if cfg.WaitDelay <= 0 {
		cfg.WaitDelay = 3 * time.Second
	}
	return &OpenClawAdapter{cfg: cfg}
}

func (a *OpenClawAdapter) Name() string { return "openclaw" }

func (a *OpenClawAdapter) RunTurn(ctx context.Context, req RunRequest) (RunResult, error) {
	sessionID := strings.TrimSpace(req.SessionID)
	forceNew := req.ForceNewSession || a.cfg.Stateless
	if forceNew {
		sessionID = ""
	}

	res, err := a.runOnce(ctx, req, sessionID, forceNew)
	if err != nil && sessionID != "" && ctx.Err() == nil {
		if req.OnStatus != nil {
			req.OnStatus("检测到旧会话已失效，正在新建 OpenClaw 会话重试...")
		}
		freshRes, freshErr := a.runOnce(ctx, req, "", true)
		freshRes.RetriedFresh = true
		return freshRes, freshErr
	}
	return res, err
}

func (a *OpenClawAdapter) runOnce(ctx context.Context, req RunRequest, sessionID string, forceNew bool) (RunResult, error) {
	args := append([]string(nil), a.cfg.PrefixArgs...)
	args = append(args, "agent")
	if agentID := strings.TrimSpace(a.cfg.AgentID); agentID != "" {
		args = append(args, "--agent", agentID)
	}
	if a.cfg.Local {
		args = append(args, "--local")
	}
	if forceNew {
		args = append(args, "--new-session")
	} else if sessionID != "" {
		args = append(args, "--session-id", sessionID)
	} else if req.BotID != "" && req.RoomID != "" {
		args = append(args, "--session-key", fmt.Sprintf("openim:%s:%s", req.BotID, req.RoomID))
	}

	argvPrompt := protocol.FitArgvPrompt(req.Prompt, 24000)
	args = append(args, "--message", argvPrompt, "--json")
	args = append(args, a.cfg.ExtraArgs...)

	execCtx, cancelExec := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancelExec()

	cmd := exec.CommandContext(execCtx, a.cfg.Command, args...)
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	cmd.Stdin = bytes.NewReader(nil)
	cmd.Env = protocol.FilterChildEnv(os.Environ(), req.ExtraEnv)
	cmd.WaitDelay = a.cfg.WaitDelay
	proc.ConfigureGroup(cmd)
	cmd.Cancel = func() error {
		proc.KillTree(cmd)
		return nil
	}

	stdoutBuf := proc.NewLimitedBuffer(4 * 1024 * 1024)
	stderrBuf := proc.NewLimitedBuffer(1 * 1024 * 1024)
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	runErr := cmd.Run()
	if ctx.Err() != nil {
		return RunResult{
			SessionID: sessionID,
			RawStdout: stdoutBuf.String(),
			RawStderr: stderrBuf.String(),
		}, ctx.Err()
	}

	rawOut := strings.TrimSpace(stdoutBuf.String())
	parsedSession, finalText, parsedErr := parseOpenClawJSONOutput(rawOut)
	if parsedSession == "" {
		parsedSession = sessionID
	}
	if finalText == "" && parsedErr == "" {
		finalText = rawOut
	}

	if errors.Is(runErr, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() && finalText != "" {
		runErr = nil
	}

	res := RunResult{
		SessionID: parsedSession,
		RawStdout: stdoutBuf.String(),
		RawStderr: stderrBuf.String(),
		FinalText: finalText,
	}
	if runErr != nil {
		if parsedErr != "" {
			return res, fmt.Errorf("%w: %s", runErr, parsedErr)
		}
		if stderr := strings.TrimSpace(res.RawStderr); stderr != "" {
			return res, fmt.Errorf("%w: %s", runErr, stderr)
		}
		return res, runErr
	}
	return res, nil
}

func parseOpenClawJSONOutput(raw string) (sessionID, text, errMsg string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", ""
	}
	if sid, txt, em, ok := extractOpenClawObject([]byte(trimmed)); ok {
		return sid, txt, em
	}

	// Fallback: inspect last/all non-empty JSON lines if OpenClaw logged extra lines before JSON.
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	var texts []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		if sid, txt, em, ok := extractOpenClawObject([]byte(line)); ok {
			if sid != "" {
				sessionID = sid
			}
			if txt != "" {
				texts = append(texts, txt)
			}
			if em != "" {
				errMsg = em
			}
		}
	}
	if len(texts) > 0 {
		text = strings.Join(texts, "\n\n")
	}
	return sessionID, text, errMsg
}

func extractOpenClawObject(raw []byte) (sessionID, text, errMsg string, ok bool) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", "", false
	}

	sessionID = firstNonEmptyString(
		strField(m, "sessionId"),
		strField(m, "session_id"),
		nestedStr(m, "meta", "sessionId"),
		nestedStr(m, "meta", "agentMeta", "sessionId"),
		nestedStr(m, "result", "meta", "sessionId"),
		nestedStr(m, "result", "meta", "agentMeta", "sessionId"),
	)

	text = firstNonEmptyString(
		strField(m, "text"),
		strField(m, "reply"),
		strField(m, "output"),
		strField(m, "message"),
		strField(m, "content"),
	)
	if text == "" {
		text = extractPayloadsText(m["payloads"])
	}
	if text == "" {
		if resMap, isMap := m["result"].(map[string]any); isMap {
			text = firstNonEmptyString(
				strField(resMap, "text"),
				strField(resMap, "reply"),
				strField(resMap, "output"),
				extractPayloadsText(resMap["payloads"]),
			)
		}
	}
	errMsg = firstNonEmptyString(strField(m, "error"), nestedStr(m, "error", "message"))
	return sessionID, strings.TrimSpace(text), strings.TrimSpace(errMsg), true
}

func extractPayloadsText(v any) string {
	arr, ok := v.([]any)
	if !ok {
		return ""
	}
	var parts []string
	for _, item := range arr {
		if obj, isObj := item.(map[string]any); isObj {
			if t := strings.TrimSpace(strField(obj, "text")); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func nestedStr(m map[string]any, keys ...string) string {
	cur := m
	for i, k := range keys {
		if cur == nil {
			return ""
		}
		if i == len(keys)-1 {
			return strField(cur, k)
		}
		next, ok := cur[k].(map[string]any)
		if !ok {
			return ""
		}
		cur = next
	}
	return ""
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
