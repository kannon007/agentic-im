package adapter_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/adapter"
)

// TestHelperCLIProcess acts as a cross-platform mock CLI binary for Codex, OpenClaw, and Generic adapters.
func TestHelperCLIProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	idx := slices.Index(args, "--")
	if idx < 0 || idx+1 >= len(args) {
		os.Exit(2)
	}
	cmdArgs := args[idx+1:]
	mode := os.Getenv("HELPER_MODE")

	// Verify secrets were stripped by FilterChildEnv!
	if os.Getenv("OPENIM_BOT_KEY") != "" || os.Getenv("OPENIM_DELEGATION_KEY") != "" || os.Getenv("OPENIM_TOKEN") != "" {
		fmt.Fprintln(os.Stderr, "SECURITY_VIOLATION: secret env leaked")
		os.Exit(99)
	}

	stdinBytes, _ := io.ReadAll(os.Stdin)
	_ = os.WriteFile(os.Getenv("HELPER_ARGS_FILE"), []byte(strings.Join(cmdArgs, "\n")), 0o600)
	if p := os.Getenv("HELPER_STDIN_FILE"); p != "" {
		_ = os.WriteFile(p, stdinBytes, 0o600)
	}

	switch mode {
	case "codex_first":
		fmt.Println(`{"type":"thread.started","thread_id":"thr_first_123"}`)
		fmt.Println(`{"type":"turn.started"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"i0","type":"reasoning","text":"Analyzing prompt"}}`)
		time.Sleep(30 * time.Millisecond)
		fmt.Println(`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"Codex first reply ok"}}`)
		fmt.Println(`{"type":"turn.completed"}`)
		os.Exit(0)

	case "codex_resume":
		// Explicitly reject forbidden resume flags -s or -C.
		for _, a := range cmdArgs {
			if a == "-s" || a == "-C" || a == "--sandbox" || a == "--cd" {
				fmt.Fprintf(os.Stderr, "unexpected resume flag: %s\n", a)
				os.Exit(2)
			}
		}
		fmt.Println(`{"type":"thread.started","thread_id":"thr_first_123"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"Codex resumed reply"}}`)
		os.Exit(0)

	case "codex_stale_then_fresh":
		if slices.Contains(cmdArgs, "resume") {
			fmt.Fprintln(os.Stderr, "thread not found")
			os.Exit(1)
		}
		fmt.Println(`{"type":"thread.started","thread_id":"thr_fresh_999"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"Recovered fresh session"}}`)
		os.Exit(0)

	case "codex_grandchild_hold_pipe":
		// Spawn a sleeping child that inherits stdout/stderr and outlives parent exit.
		// Run child in os.TempDir() so Windows never locks the test's t.TempDir() on cleanup.
		child := exec.Command(os.Args[0], "-test.run=TestHelperCLIProcess", "--", "sleep_child")
		child.Dir = os.TempDir()
		child.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE=sleep_child")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err == nil && child.Process != nil {
			if pidFile := os.Getenv("HELPER_CHILD_PID_FILE"); pidFile != "" {
				_ = os.WriteFile(pidFile, []byte(fmt.Sprintf("%d", child.Process.Pid)), 0o600)
			}
		}
		fmt.Println(`{"type":"thread.started","thread_id":"thr_pipe_1"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"Grandchild pipe ok"}}`)
		os.Exit(0)

	case "sleep_child":
		time.Sleep(800 * time.Millisecond)
		os.Exit(0)

	case "codex_block_until_killed":
		fmt.Println(`{"type":"thread.started","thread_id":"thr_cancel_1"}`)
		fmt.Println(`{"type":"item.completed","item":{"id":"i0","type":"reasoning","text":"Working..."}}`)
		time.Sleep(10 * time.Second)
		os.Exit(0)

	case "openclaw_flat":
		fmt.Println(`{"sessionId":"oc_flat_1","text":"OpenClaw flat reply"}`)
		os.Exit(0)

	case "openclaw_nested":
		fmt.Println(`{"result":{"payloads":[{"text":"Part A"},{"text":"Part B"}],"meta":{"agentMeta":{"sessionId":"oc_nested_2"}}}}`)
		os.Exit(0)

	case "openclaw_stale_then_fresh":
		if slices.Contains(cmdArgs, "--session-id") {
			fmt.Fprintln(os.Stderr, "unknown sessionId")
			os.Exit(1)
		}
		fmt.Println(`{"sessionId":"oc_fresh_3","text":"OpenClaw fresh ok"}`)
		os.Exit(0)

	case "generic_echo":
		fmt.Printf("echo:%s\n", strings.TrimSpace(string(stdinBytes)))
		os.Exit(0)

	case "generic_argv":
		fmt.Printf("argv:%s\n", cmdArgs[len(cmdArgs)-1])
		os.Exit(0)
	}
	os.Exit(1)
}

func runWithSecretPollutedEnv(t *testing.T, fn func()) {
	t.Helper()
	t.Setenv("OPENIM_BOT_KEY", "oim_bot_should_be_stripped")
	t.Setenv("OPENIM_DELEGATION_KEY", "oim_del_should_be_stripped")
	t.Setenv("OPENIM_TOKEN", "oim_tok_should_be_stripped")
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	fn()
}

func TestCodexAdapterFirstResumeRetryWaitDelayAndCancel(t *testing.T) {
	tmp := t.TempDir()
	argsFile := filepath.Join(tmp, "args.txt")
	stdinFile := filepath.Join(tmp, "stdin.txt")
	childPidFile := filepath.Join(tmp, "child.pid")
	t.Setenv("HELPER_ARGS_FILE", argsFile)
	t.Setenv("HELPER_STDIN_FILE", stdinFile)
	t.Setenv("HELPER_CHILD_PID_FILE", childPidFile)
	t.Cleanup(func() {
		if rawPid, err := os.ReadFile(childPidFile); err == nil {
			var pid int
			if _, sErr := fmt.Sscanf(strings.TrimSpace(string(rawPid)), "%d", &pid); sErr == nil && pid > 0 {
				if p, fErr := os.FindProcess(pid); fErr == nil {
					_ = p.Kill()
				}
			}
		}
	})

	runWithSecretPollutedEnv(t, func() {
		// 1. First turn: JSONL streaming, -s, -C, -i, session capture.
		t.Setenv("HELPER_MODE", "codex_first")
		ad := adapter.NewCodexAdapter(adapter.CodexConfig{
			Command:    os.Args[0],
			PrefixArgs: []string{"-test.run=TestHelperCLIProcess", "--"},
			Sandbox:    "read-only",
			Model:      "gpt-5",
			Timeout:    5 * time.Second,
			WaitDelay:  200 * time.Millisecond,
		})

		var mu sync.Mutex
		var statuses []string
		var updates []string
		res, err := ad.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:     "hello codex",
			WorkDir:    tmp,
			ImagePaths: []string{filepath.Join(tmp, "img.png")},
			OnStatus: func(s string) {
				mu.Lock()
				statuses = append(statuses, s)
				mu.Unlock()
			},
			OnTextUpdate: func(txt string) {
				mu.Lock()
				updates = append(updates, txt)
				mu.Unlock()
			},
		})
		if err != nil {
			t.Fatalf("codex first turn failed: %v", err)
		}
		if res.SessionID != "thr_first_123" || res.FinalText != "Codex first reply ok" {
			t.Fatalf("unexpected codex first result: %+v", res)
		}
		if len(statuses) == 0 || len(updates) == 0 {
			t.Fatalf("expected live status and text updates, got statuses=%v updates=%v", statuses, updates)
		}
		rawArgs, _ := os.ReadFile(argsFile)
		argsStr := string(rawArgs)
		for _, want := range []string{"exec", "--json", "-s", "read-only", "-C", "-m", "gpt-5", "-i", "img.png"} {
			if !strings.Contains(argsStr, want) {
				t.Fatalf("first turn missing arg %q in:\n%s", want, argsStr)
			}
		}
		rawStdin, _ := os.ReadFile(stdinFile)
		if string(rawStdin) != "hello codex" {
			t.Fatalf("unexpected stdin: %q", string(rawStdin))
		}

		// 2. Resume turn: MUST omit -s and -C!
		t.Setenv("HELPER_MODE", "codex_resume")
		res2, err := ad.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:    "follow up",
			WorkDir:   tmp,
			SessionID: "thr_first_123",
		})
		if err != nil {
			t.Fatalf("codex resume failed: %v", err)
		}
		if res2.FinalText != "Codex resumed reply" {
			t.Fatalf("unexpected resume reply: %+v", res2)
		}
		rawArgs2, _ := os.ReadFile(argsFile)
		if !strings.Contains(string(rawArgs2), "resume") || !strings.Contains(string(rawArgs2), "thr_first_123") {
			t.Fatalf("resume args missing resume/session: %s", string(rawArgs2))
		}

		// 3. Stale session auto-recovery
		t.Setenv("HELPER_MODE", "codex_stale_then_fresh")
		res3, err := ad.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:    "retry me",
			WorkDir:   tmp,
			SessionID: "thr_dead_000",
		})
		if err != nil {
			t.Fatalf("expected stale session auto-retry to succeed, got: %v", err)
		}
		if !res3.RetriedFresh || res3.SessionID != "thr_fresh_999" || res3.FinalText != "Recovered fresh session" {
			t.Fatalf("unexpected stale retry result: %+v", res3)
		}

		// 4. Detached grandchild holding stdout open recovers swiftly via WaitDelay
		t.Setenv("HELPER_MODE", "codex_grandchild_hold_pipe")
		start := time.Now()
		res4, err := ad.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:  "pipe test",
			WorkDir: tmp,
		})
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("WaitDelay grandchild test failed: %v", err)
		}
		if res4.FinalText != "Grandchild pipe ok" || elapsed > 1500*time.Millisecond {
			t.Fatalf("unexpected grandchild result (%s): %+v", elapsed, res4)
		}

		// 5. Cancel aborts blocked process cleanly
		t.Setenv("HELPER_MODE", "codex_block_until_killed")
		cctx, cancel := context.WithTimeout(context.Background(), 180*time.Millisecond)
		defer cancel()
		startC := time.Now()
		_, err = ad.RunTurn(cctx, adapter.RunRequest{Prompt: "hang", WorkDir: tmp})
		if err == nil || time.Since(startC) > 2*time.Second {
			t.Fatalf("expected prompt cancellation error, got err=%v elapsed=%s", err, time.Since(startC))
		}
	})
}

func TestOpenClawAndGenericAdapters(t *testing.T) {
	tmp := t.TempDir()
	argsFile := filepath.Join(tmp, "oc_args.txt")
	stdinFile := filepath.Join(tmp, "oc_stdin.txt")
	t.Setenv("HELPER_ARGS_FILE", argsFile)
	t.Setenv("HELPER_STDIN_FILE", stdinFile)

	runWithSecretPollutedEnv(t, func() {
		// 1. OpenClaw flat JSON + --agent + --local + --session-key
		t.Setenv("HELPER_MODE", "openclaw_flat")
		oc := adapter.NewOpenClawAdapter(adapter.OpenClawConfig{
			Command:    os.Args[0],
			PrefixArgs: []string{"-test.run=TestHelperCLIProcess", "--"},
			AgentID:    "work",
			Local:      true,
			Timeout:    5 * time.Second,
			WaitDelay:  200 * time.Millisecond,
		})
		res1, err := oc.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:  "hello openclaw",
			WorkDir: tmp,
			BotID:   "bot_1",
			RoomID:  "room_1",
		})
		if err != nil {
			t.Fatalf("openclaw flat failed: %v", err)
		}
		if res1.SessionID != "oc_flat_1" || res1.FinalText != "OpenClaw flat reply" {
			t.Fatalf("unexpected openclaw flat result: %+v", res1)
		}
		rawArgs, _ := os.ReadFile(argsFile)
		for _, want := range []string{"agent", "--agent", "work", "--local", "--session-key", "openim:bot_1:room_1", "--message", "hello openclaw", "--json"} {
			if !strings.Contains(string(rawArgs), want) {
				t.Fatalf("openclaw missing flag %q in:\n%s", want, string(rawArgs))
			}
		}

		// 2. OpenClaw nested payload JSON + --session-id resume
		t.Setenv("HELPER_MODE", "openclaw_nested")
		res2, err := oc.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:    "follow up",
			WorkDir:   tmp,
			SessionID: "oc_flat_1",
		})
		if err != nil || res2.SessionID != "oc_nested_2" || res2.FinalText != "Part A\n\nPart B" {
			t.Fatalf("unexpected openclaw nested result err=%v res=%+v", err, res2)
		}
		rawArgs2, _ := os.ReadFile(argsFile)
		if !strings.Contains(string(rawArgs2), "--session-id\noc_flat_1") {
			t.Fatalf("expected --session-id oc_flat_1 in:\n%s", string(rawArgs2))
		}

		// 3. ForceNewSession passes --new-session
		_, err = oc.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:          "reset",
			WorkDir:         tmp,
			SessionID:       "oc_nested_2",
			ForceNewSession: true,
		})
		if err != nil {
			t.Fatalf("openclaw ForceNewSession failed: %v", err)
		}
		rawArgs3, _ := os.ReadFile(argsFile)
		if !strings.Contains(string(rawArgs3), "--new-session") {
			t.Fatalf("expected --new-session in:\n%s", string(rawArgs3))
		}

		// 4. Stale session auto-retry
		t.Setenv("HELPER_MODE", "openclaw_stale_then_fresh")
		res4, err := oc.RunTurn(context.Background(), adapter.RunRequest{
			Prompt:    "retry",
			WorkDir:   tmp,
			SessionID: "dead_oc_sid",
		})
		if err != nil || !res4.RetriedFresh || res4.SessionID != "oc_fresh_3" {
			t.Fatalf("unexpected openclaw stale retry err=%v res=%+v", err, res4)
		}

		// 5. Generic CLI stdin '-' and argv modes
		t.Setenv("HELPER_MODE", "generic_echo")
		gStdin, err := adapter.NewGenericAdapter(adapter.GenericConfig{
			Command:    os.Args[0],
			PrefixArgs: []string{"-test.run=TestHelperCLIProcess", "--"},
			ExtraArgs:  []string{"-"},
			Timeout:    5 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		gres1, err := gStdin.RunTurn(context.Background(), adapter.RunRequest{Prompt: "ping stdin", WorkDir: tmp})
		if err != nil || gres1.FinalText != "echo:ping stdin" {
			t.Fatalf("unexpected generic stdin result err=%v res=%+v", err, gres1)
		}

		t.Setenv("HELPER_MODE", "generic_argv")
		gArgv, err := adapter.NewGenericAdapter(adapter.GenericConfig{
			Command:    os.Args[0],
			PrefixArgs: []string{"-test.run=TestHelperCLIProcess", "--"},
			Timeout:    5 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		gres2, err := gArgv.RunTurn(context.Background(), adapter.RunRequest{Prompt: "ping argv", WorkDir: tmp})
		if err != nil || gres2.FinalText != "argv:ping argv" {
			t.Fatalf("unexpected generic argv result err=%v res=%+v", err, gres2)
		}
	})
}
