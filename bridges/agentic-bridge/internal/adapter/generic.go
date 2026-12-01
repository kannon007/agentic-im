package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/proc"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
)

// GenericConfig configures any external CLI agent invoked directly with argv or trailing '-' stdin.
type GenericConfig struct {
	Command    string
	PrefixArgs []string
	ExtraArgs  []string
	Timeout    time.Duration
	WaitDelay  time.Duration
}

type GenericAdapter struct {
	cfg GenericConfig
}

func NewGenericAdapter(cfg GenericConfig) (*GenericAdapter, error) {
	if strings.TrimSpace(cfg.Command) == "" {
		return nil, errors.New("agent command is required for generic adapter")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 180 * time.Second
	}
	if cfg.WaitDelay <= 0 {
		cfg.WaitDelay = 3 * time.Second
	}
	return &GenericAdapter{cfg: cfg}, nil
}

func (a *GenericAdapter) Name() string { return "generic" }

func (a *GenericAdapter) RunTurn(ctx context.Context, req RunRequest) (RunResult, error) {
	combined := make([]string, 0, len(a.cfg.PrefixArgs)+len(a.cfg.ExtraArgs)+1)
	combined = append(combined, a.cfg.PrefixArgs...)
	combined = append(combined, a.cfg.ExtraArgs...)

	useStdin := len(combined) > 0 && combined[len(combined)-1] == "-"
	if !useStdin {
		combined = append(combined, protocol.FitArgvPrompt(req.Prompt, 24000))
	}

	execCtx, cancelExec := context.WithTimeout(ctx, a.cfg.Timeout)
	defer cancelExec()

	cmd := exec.CommandContext(execCtx, a.cfg.Command, combined...)
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	if useStdin {
		cmd.Stdin = strings.NewReader(req.Prompt)
	} else {
		cmd.Stdin = bytes.NewReader(nil)
	}
	cmd.Env = protocol.FilterChildEnv(os.Environ(), req.ExtraEnv)
	cmd.WaitDelay = a.cfg.WaitDelay
	proc.ConfigureGroup(cmd)
	cmd.Cancel = func() error {
		proc.KillTree(cmd)
		return nil
	}

	var mu sync.Mutex
	var lines []string
	stdoutWriter := newLineStreamWriter(4*1024*1024, func(line string) {
		mu.Lock()
		lines = append(lines, line)
		full := strings.Join(lines, "\n")
		mu.Unlock()
		if req.OnTextUpdate != nil && strings.TrimSpace(full) != "" {
			req.OnTextUpdate(full)
		}
	})
	stderrWriter := proc.NewLimitedBuffer(1 * 1024 * 1024)
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter

	runErr := cmd.Run()
	stdoutWriter.Flush()

	if ctx.Err() != nil {
		return RunResult{
			RawStdout: stdoutWriter.String(),
			RawStderr: stderrWriter.String(),
		}, ctx.Err()
	}

	finalText := strings.TrimSpace(stdoutWriter.String())
	if errors.Is(runErr, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() && finalText != "" {
		runErr = nil
	}
	res := RunResult{
		RawStdout: stdoutWriter.String(),
		RawStderr: stderrWriter.String(),
		FinalText: finalText,
	}
	if runErr != nil {
		if stderr := strings.TrimSpace(res.RawStderr); stderr != "" {
			return res, fmt.Errorf("%w: %s", runErr, stderr)
		}
		return res, runErr
	}
	return res, nil
}
