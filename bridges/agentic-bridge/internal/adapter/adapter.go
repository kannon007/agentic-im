package adapter

import (
	"bytes"
	"context"
	"strings"
	"sync"
)

// RunRequest holds inputs and streaming callbacks for a single desktop agent turn.
type RunRequest struct {
	Prompt          string
	WorkDir         string
	OutputDir       string
	SessionID       string
	ForceNewSession bool
	BotID           string
	RoomID          string
	ImagePaths      []string
	ExtraEnv        map[string]string
	OnStatus        func(status string)
	OnTextUpdate    func(fullText string)
}

// RunResult contains the final agent response and any captured session ID for future turns.
type RunResult struct {
	SessionID   string
	RawStdout   string
	RawStderr   string
	FinalText   string
	RetriedFresh bool
}

// AgentAdapter drives an external desktop agent CLI (Codex, OpenClaw, or generic CLI).
type AgentAdapter interface {
	Name() string
	RunTurn(ctx context.Context, req RunRequest) (RunResult, error)
}

// lineStreamWriter is a thread-safe bounded io.Writer passed to exec.Cmd.Stdout.
// Using an io.Writer instead of StdoutPipe preserves Go's native cmd.WaitDelay protection
// when detached grandchild processes inherit stdout handles, while still streaming lines live.
type lineStreamWriter struct {
	mu        sync.Mutex
	maxBytes  int
	total     int
	truncated bool
	all       bytes.Buffer
	partial   bytes.Buffer
	onLine    func(line string)
}

func newLineStreamWriter(maxBytes int, onLine func(line string)) *lineStreamWriter {
	if maxBytes <= 0 {
		maxBytes = 4 * 1024 * 1024
	}
	return &lineStreamWriter{
		maxBytes: maxBytes,
		onLine:   onLine,
	}
}

func (w *lineStreamWriter) Write(p []byte) (int, error) {
	var lines []string

	w.mu.Lock()
	rem := w.maxBytes - w.total
	slice := p
	if rem <= 0 {
		w.truncated = true
		w.mu.Unlock()
		return len(p), nil
	}
	if len(slice) > rem {
		slice = slice[:rem]
		w.truncated = true
	}
	w.total += len(slice)
	_, _ = w.all.Write(slice)

	if w.onLine != nil {
		for _, b := range slice {
			if b == '\n' {
				line := strings.TrimRight(w.partial.String(), "\r")
				w.partial.Reset()
				lines = append(lines, line)
			} else {
				_ = w.partial.WriteByte(b)
			}
		}
	}
	w.mu.Unlock()

	for _, line := range lines {
		w.onLine(line)
	}
	return len(p), nil
}

func (w *lineStreamWriter) Flush() {
	var leftover string
	w.mu.Lock()
	if w.onLine != nil && w.partial.Len() > 0 {
		leftover = strings.TrimRight(w.partial.String(), "\r")
		w.partial.Reset()
	}
	w.mu.Unlock()
	if leftover != "" {
		w.onLine(leftover)
	}
}

func (w *lineStreamWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.all.String()
}
