package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func buildAgenticBridgeBinary(t *testing.T, repoRoot string) string {
	t.Helper()
	binName := "agentic-bridge"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	bridgeDir := filepath.Join(repoRoot, "bridges", "agentic-bridge")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	cmd.Dir = bridgeDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build agentic-bridge failed: %v\n%s", err, string(out))
	}
	return binPath
}

func buildCodexStubBinary(t *testing.T) string {
	t.Helper()
	srcDir := t.TempDir()
	src := `package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
)

func main() {
	if os.Getenv("OPENIM_BOT_KEY") != "" || os.Getenv("OPENIM_DELEGATION_KEY") != "" {
		fmt.Fprintln(os.Stderr, "SECURITY_VIOLATION: secret env leaked")
		os.Exit(99)
	}
	_, _ = io.ReadAll(os.Stdin)

	if slices.Contains(os.Args[1:], "resume") {
		if !slices.Contains(os.Args[1:], "thr_e2e_1") {
			fmt.Fprintln(os.Stderr, "expected resumed thread thr_e2e_1")
			os.Exit(2)
		}
		fmt.Println(` + "`" + `{"type":"thread.started","thread_id":"thr_e2e_1"}` + "`" + `)
		fmt.Println(` + "`" + `{"type":"item.completed","item":{"id":"i2","type":"agent_message","text":"已接续会话回复：收到第二条指令"}}` + "`" + `)
		return
	}

	var imgPath string
	for i := 1; i < len(os.Args)-1; i++ {
		if os.Args[i] == "-i" {
			imgPath = os.Args[i+1]
			break
		}
	}
	if imgPath == "" {
		fmt.Fprintln(os.Stderr, "missing -i downloaded image path")
		os.Exit(3)
	}
	if data, err := os.ReadFile(imgPath); err != nil || len(data) == 0 {
		fmt.Fprintf(os.Stderr, "failed reading image %q: %v\n", imgPath, err)
		os.Exit(4)
	}

	fmt.Println(` + "`" + `{"type":"thread.started","thread_id":"thr_e2e_1"}` + "`" + `)
	fmt.Println(` + "`" + `{"type":"item.completed","item":{"id":"i0","type":"reasoning","text":"Asking owner approval"}}` + "`" + `)

	taskURL := os.Getenv("OPENIM_TASK_API_URL")
	taskTok := os.Getenv("OPENIM_TASK_TOKEN")
	if taskURL == "" || taskTok == "" {
		fmt.Fprintln(os.Stderr, "missing task API env")
		os.Exit(5)
	}
	body, _ := json.Marshal(map[string]any{
		"title":           "批准继续执行",
		"text":            "请确认继续处理附件任务",
		"options":         []string{"批准", "拒绝"},
		"timeout_seconds": 30,
	})
	req, _ := http.NewRequest(http.MethodPost, taskURL+"/task/ask-approval", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+taskTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ask-approval failed: %v\n", err)
		os.Exit(6)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(raw), "\"choice\":0") {
		fmt.Fprintf(os.Stderr, "unexpected ask-approval response: %s\n", string(raw))
		os.Exit(7)
	}
	fmt.Println(` + "`" + `{"type":"item.completed","item":{"id":"i1","type":"agent_message","text":"已收到图片并获批执行！"}}` + "`" + `)
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "go.mod"), []byte("module codexstub\n\ngo 1.24\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	binName := "codex-stub"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(srcDir, binName)
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	cmd.Dir = srcDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build codex stub failed: %v\n%s", err, string(out))
	}
	return binPath
}

func mcpStdioCall(t *testing.T, in io.Writer, out *bufio.Reader, id int, method string, params any) map[string]any {
	t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "method": method}
	if id > 0 {
		req["id"] = id
	}
	if params != nil {
		req["params"] = params
	}
	raw, _ := json.Marshal(req)
	if _, err := in.Write(append(raw, '\n')); err != nil {
		t.Fatalf("mcp write %s: %v", method, err)
	}
	if id <= 0 {
		return nil
	}
	line, err := out.ReadBytes('\n')
	if err != nil {
		t.Fatalf("mcp read %s: %v", method, err)
	}
	var resp map[string]any
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("mcp invalid json %q: %v", string(line), err)
	}
	return resp
}

func TestAgenticBridgeMCPAndDaemonE2EWithRealPebble(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
	bridgeBin := buildAgenticBridgeBinary(t, repoRoot)
	codexStubBin := buildCodexStubBinary(t)

	pebbleDir := filepath.Join(t.TempDir(), "pebble")
	artifactDir := filepath.Join(t.TempDir(), "artifacts")
	srv := startPebbleServer(t, pebbleDir, artifactDir)
	defer srv.Close()

	meTok := issueDevToken(t, srv.baseURL, "u_me", "Me")

	// Create Bot & Room with team-tasks app.
	code, body := doJSON(t, srv.baseURL, http.MethodPost, "/v1/bots", meTok, map[string]any{
		"name":                    "CodexBridgeBot",
		"owner_approval_required": false,
	})
	if code != http.StatusCreated {
		t.Fatalf("create bot failed: %d %s", code, body)
	}
	var botResp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(body, &botResp)
	botID := botResp.Bot.BotID
	botKey := botResp.BotKey

	roomID := "room_bridge_e2e"
	code, body = doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: roomID,
		Name:   "Bridge E2E Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", code, body)
	}
	code, body = doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/bots/"+botID, meTok, map[string]any{
		"delivery_scope": "mention_only",
		"app_capability": "write_only",
	})
	if code != http.StatusOK {
		t.Fatalf("invite bot failed: %d %s", code, body)
	}
	teamTasks := loadAppSpecFromRegistry(t, repoRoot, "team-tasks.appspec.json", botID)
	code, body = doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps", meTok, map[string]any{"spec": teamTasks})
	if code != http.StatusCreated {
		t.Fatalf("mount team-tasks failed: %d %s", code, body)
	}

	// Setup DelegationKey for u_me.
	code, body = doJSON(t, srv.baseURL, http.MethodPut, "/v1/me/delegation", meTok, map[string]any{
		"agent_id":         "codex-copilot",
		"enabled":          true,
		"scopes":           []string{"read:messages", "draft:reply", "reply:allowlist"},
		"allowed_room_ids": []string{roomID},
	})
	if code != http.StatusOK {
		t.Fatalf("setup delegation failed: %d %s", code, body)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(body, &delResp)

	// =========================================================================
	// Part 1: Real `agentic-bridge mcp` subprocess over stdin/stdout pipes
	// =========================================================================
	mcpCtx, cancelMCP := context.WithCancel(context.Background())
	defer cancelMCP()
	mcpCmd := exec.CommandContext(mcpCtx, bridgeBin, "mcp", "--server", srv.baseURL, "--bot-id", botID)
	mcpCmd.Env = append(os.Environ(), "OPENIM_BOT_KEY="+botKey)
	mcpIn, _ := mcpCmd.StdinPipe()
	mcpOut, _ := mcpCmd.StdoutPipe()
	var mcpErrBuf syncBuffer
	mcpCmd.Stderr = &mcpErrBuf
	if err := mcpCmd.Start(); err != nil {
		t.Fatalf("start mcp subprocess: %v", err)
	}
	mcpReader := bufio.NewReaderSize(mcpOut, 128*1024)

	initR := mcpStdioCall(t, mcpIn, mcpReader, 1, "initialize", map[string]any{"protocolVersion": "2025-03-26"})
	if initR["error"] != nil {
		t.Fatalf("mcp initialize failed: %v", initR)
	}
	mcpStdioCall(t, mcpIn, mcpReader, 0, "notifications/initialized", map[string]any{})
	toolsR := mcpStdioCall(t, mcpIn, mcpReader, 2, "tools/list", nil)
	toolArr := toolsR["result"].(map[string]any)["tools"].([]any)
	if len(toolArr) != 6 {
		t.Fatalf("expected 6 mcp tools, got %d", len(toolArr))
	}

	roomsR := mcpStdioCall(t, mcpIn, mcpReader, 3, "tools/call", map[string]any{"name": "im_list_rooms"})
	roomsText := roomsR["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(roomsText, roomID) {
		t.Fatalf("im_list_rooms missing %s: %s", roomID, roomsText)
	}

	// Send plain message, playable_html, and playable_url via MCP
	for idx, callArgs := range []map[string]any{
		{"room_id": roomID, "mode": "message", "text": "MCP hello"},
		{"room_id": roomID, "mode": "playable_html", "html_content": "<!doctype html><html><head><title>E2EPage</title></head><body>ok</body></html>"},
		{"room_id": roomID, "mode": "playable_url", "url": "https://example.com/e2e", "title": "E2ELink"},
	} {
		r := mcpStdioCall(t, mcpIn, mcpReader, 10+idx, "tools/call", map[string]any{
			"name":      "im_send_message",
			"arguments": callArgs,
		})
		if r["result"].(map[string]any)["isError"] == true {
			t.Fatalf("im_send_message %d failed: %v", idx, r)
		}
	}

	// Upload artifact via MCP
	artFile := filepath.Join(t.TempDir(), "e2e.txt")
	_ = os.WriteFile(artFile, []byte("e2e-artifact-body"), 0o600)
	upR := mcpStdioCall(t, mcpIn, mcpReader, 20, "tools/call", map[string]any{
		"name":      "im_upload_artifact",
		"arguments": map[string]any{"room_id": roomID, "file_path": artFile},
	})
	if upR["result"].(map[string]any)["isError"] == true {
		t.Fatalf("im_upload_artifact failed: %v", upR)
	}

	// Upsert + list + transition Room App via MCP
	appUp := mcpStdioCall(t, mcpIn, mcpReader, 21, "tools/call", map[string]any{
		"name": "im_room_app",
		"arguments": map[string]any{
			"room_id":   roomID,
			"app_id":    "team-tasks",
			"action":    "upsert",
			"entity_id": "mcp-task-1",
			"status":    "待处理",
			"fields":    map[string]any{"title": "E2E MCP 任务"},
		},
	})
	if appUp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("im_room_app upsert failed: %v", appUp)
	}
	appTr := mcpStdioCall(t, mcpIn, mcpReader, 22, "tools/call", map[string]any{
		"name": "im_room_app",
		"arguments": map[string]any{
			"room_id":   roomID,
			"app_id":    "team-tasks",
			"action":    "transition",
			"entity_id": "mcp-task-1",
			"status":    "进行中",
		},
	})
	if appTr["result"].(map[string]any)["isError"] == true {
		t.Fatalf("im_room_app transition failed: %v", appTr)
	}

	// im_ask_approval while human answers concurrently!
	go func() {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			c, b := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
			if c == http.StatusOK {
				var sr domain.RoomSyncResponse
				if json.Unmarshal(b, &sr) == nil {
					for _, ev := range sr.Events {
						if ev.Kind == domain.EventA2UICardCreated {
							if title, _ := ev.Payload["title"].(string); title == "MCP批准测试" {
								doJSON(t, srv.baseURL, http.MethodPost, fmt.Sprintf("/v1/rooms/%s/cards/%d/answer", roomID, ev.Seq), meTok, map[string]any{"choice": 0})
								return
							}
						}
					}
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	askR := mcpStdioCall(t, mcpIn, mcpReader, 23, "tools/call", map[string]any{
		"name": "im_ask_approval",
		"arguments": map[string]any{
			"room_id":         roomID,
			"title":           "MCP批准测试",
			"text":            "确认通过？",
			"timeout_seconds": 15,
		},
	})
	askTxt := askR["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(askTxt, `"answered": true`) || !strings.Contains(askTxt, `"choice": 0`) {
		t.Fatalf("MCP im_ask_approval failed: %s (stderr=%s)", askTxt, mcpErrBuf.String())
	}
	_ = mcpIn.Close()
	_ = mcpCmd.Wait()

	// DelegationKey MCP draft test -> human WS observer receives draft frame!
	humanWS := dialWS(t, srv.baseURL, meTok)
	defer humanWS.Close()

	delCtx, cancelDel := context.WithCancel(context.Background())
	defer cancelDel()
	delCmd := exec.CommandContext(delCtx, bridgeBin, "mcp", "--server", srv.baseURL)
	delCmd.Env = append(os.Environ(), "OPENIM_DELEGATION_KEY="+delResp.DelegationKey)
	delIn, _ := delCmd.StdinPipe()
	delOut, _ := delCmd.StdoutPipe()
	if err := delCmd.Start(); err != nil {
		t.Fatal(err)
	}
	delReader := bufio.NewReader(delOut)
	_ = mcpStdioCall(t, delIn, delReader, 1, "initialize", map[string]any{})
	draftR := mcpStdioCall(t, delIn, delReader, 2, "tools/call", map[string]any{
		"name":      "im_send_message",
		"arguments": map[string]any{"room_id": roomID, "mode": "draft", "text": "托管草稿建议"},
	})
	if draftR["result"].(map[string]any)["isError"] == true {
		t.Fatalf("delegation draft call failed: %v", draftR)
	}
	_ = delIn.Close()
	_ = delCmd.Wait()

	draftSeen := false
	dl := time.Now().Add(3 * time.Second)
	for time.Now().Before(dl) {
		raw, err := humanWS.ReadText(time.Until(dl))
		if err != nil {
			break
		}
		if strings.Contains(string(raw), `"ephemeral_kind":"draft"`) && strings.Contains(string(raw), "托管草稿建议") {
			draftSeen = true
			break
		}
	}
	if !draftSeen {
		t.Fatalf("expected human WS to receive ephemeral draft from DelegationKey MCP")
	}

	// =========================================================================
	// Part 2: Real `agentic-bridge daemon --agent codex` against Pebble server
	// =========================================================================
	sessFile := filepath.Join(t.TempDir(), "sessions.json")
	daemonCtx, cancelDaemon := context.WithCancel(context.Background())
	defer cancelDaemon()
	daemonCmd := exec.CommandContext(daemonCtx, bridgeBin,
		"daemon",
		"--agent", "codex",
		"--server", srv.baseURL,
		"--bot-id", botID,
		"--agent-cmd", codexStubBin,
		"--workdir", t.TempDir(),
		"--session-file", sessFile,
	)
	daemonCmd.Env = append(os.Environ(), "OPENIM_BOT_KEY="+botKey)
	var daemonLogs syncBuffer
	daemonCmd.Stdout = &daemonLogs
	daemonCmd.Stderr = &daemonLogs
	if err := daemonCmd.Start(); err != nil {
		t.Fatalf("start daemon subprocess: %v", err)
	}
	defer func() {
		cancelDaemon()
		_ = daemonCmd.Wait()
	}()

	waitForBotOnline(t, srv.baseURL, meTok, botID, true)

	// Upload a PNG artifact and send @Bot mention with attachment.
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}
	reqUp, _ := http.NewRequest(http.MethodPost, srv.baseURL+"/v1/rooms/"+roomID+"/artifacts?workspace_id=ws_default", bytes.NewReader(pngBytes))
	reqUp.Header.Set("Authorization", "Bearer "+meTok)
	reqUp.Header.Set("Content-Type", "image/png")
	reqUp.Header.Set("X-Filename", "ui.png")
	respUp, err := http.DefaultClient.Do(reqUp)
	if err != nil {
		t.Fatalf("upload image artifact failed: %v", err)
	}
	upBody, _ := io.ReadAll(respUp.Body)
	_ = respUp.Body.Close()
	if respUp.StatusCode != http.StatusCreated {
		t.Fatalf("upload image artifact status %d %s", respUp.StatusCode, upBody)
	}
	var upArt struct {
		ArtifactID string `json:"artifact_id"`
		URL        string `json:"url"`
	}
	_ = json.Unmarshal(upBody, &upArt)

	c1, b1 := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", meTok, map[string]any{
		"text": "@" + botID + " 看图并执行任务",
		"payload": map[string]any{
			"attachment": map[string]any{
				"artifact_id":  upArt.ArtifactID,
				"media_kind":   "image",
				"filename":     "ui.png",
				"content_type": "image/png",
				"url":          upArt.URL,
			},
		},
	})
	if c1 != http.StatusOK {
		t.Fatalf("post turn 1 message failed: %d %s", c1, b1)
	}
	var p1Resp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(b1, &p1Resp)
	turn1Seq := p1Resp.Events[0].Seq

	// Human owner approves mid-turn decision card spawned by codex-stub via $OPENIM_TASK_API_URL.
	var midCardSeq int64
	waitForCondition(t, 8*time.Second, "codex-stub mid-turn approval card appears", func() bool {
		c, b := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
		if c != http.StatusOK {
			return false
		}
		var sr domain.RoomSyncResponse
		if json.Unmarshal(b, &sr) != nil {
			return false
		}
		for _, ev := range sr.Events {
			if ev.Kind == domain.EventA2UICardCreated {
				if title, _ := ev.Payload["title"].(string); title == "批准继续执行" {
					midCardSeq = ev.Seq
					return true
				}
			}
		}
		return false
	})
	if cAns, bAns := doJSON(t, srv.baseURL, http.MethodPost, fmt.Sprintf("/v1/rooms/%s/cards/%d/answer", roomID, midCardSeq), meTok, map[string]any{"choice": 0}); cAns != http.StatusOK {
		t.Fatalf("answer mid-turn card failed: %d %s", cAns, bAns)
	}

	// Wait for final turn 1 reply & Pebble ACK advancement.
	waitForCondition(t, 8*time.Second, "daemon turn 1 reply committed and ACKed", func() bool {
		c, b := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
		if c != http.StatusOK {
			return false
		}
		var sr domain.RoomSyncResponse
		if json.Unmarshal(b, &sr) != nil {
			return false
		}
		foundReply := false
		for _, ev := range sr.Events {
			if ev.ActorID == botID && strings.Contains(fmt.Sprint(ev.Payload["text"]), "已收到图片并获批执行！") {
				foundReply = true
			}
		}
		if !foundReply {
			return false
		}
		ack, err := srv.drivers.Store.GetBotAckSeq(context.Background(), "ws_default", roomID, botID)
		return err == nil && ack >= turn1Seq
	})

	// Turn 2: Resumes captured thread_id thr_e2e_1!
	if c2, b2 := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", meTok, map[string]any{
		"text": "@" + botID + " 继续跟进",
	}); c2 != http.StatusOK {
		t.Fatalf("post turn 2 failed: %d %s", c2, b2)
	}
	waitForCondition(t, 8*time.Second, "daemon resumed session thr_e2e_1", func() bool {
		c, b := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
		if c != http.StatusOK {
			return false
		}
		var sr domain.RoomSyncResponse
		if json.Unmarshal(b, &sr) != nil {
			return false
		}
		for _, ev := range sr.Events {
			if ev.ActorID == botID && strings.Contains(fmt.Sprint(ev.Payload["text"]), "已接续会话回复：收到第二条指令") {
				return true
			}
		}
		return false
	})

	// Turn 3: @Bot /new clears persisted session!
	if c3, b3 := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", meTok, map[string]any{
		"text": "@" + botID + " /new",
	}); c3 != http.StatusOK {
		t.Fatalf("post /new failed: %d %s", c3, b3)
	}
	waitForCondition(t, 8*time.Second, "daemon /new reset notice committed and session cleared", func() bool {
		c, b := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
		if c != http.StatusOK {
			return false
		}
		var sr domain.RoomSyncResponse
		if json.Unmarshal(b, &sr) != nil {
			return false
		}
		foundNotice := false
		for _, ev := range sr.Events {
			if ev.ActorID == botID && strings.Contains(fmt.Sprint(ev.Payload["text"]), "已重置本群会话上下文") {
				foundNotice = true
			}
		}
		if !foundNotice {
			return false
		}
		rawSess, err := os.ReadFile(sessFile)
		if err != nil {
			return false
		}
		return !strings.Contains(string(rawSess), roomID)
	})
}
