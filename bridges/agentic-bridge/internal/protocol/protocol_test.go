package protocol_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
)

func TestFilterChildEnvStripsAllSecrets(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"OPENIM_BOT_KEY=secret_bot",
		"openim_delegation_key=secret_del",
		"OPENIM_TOKEN=secret_tok",
		"OPENIM_AUTH_SECRET=secret_auth",
		"HOME=/tmp/home",
	}
	filtered := protocol.FilterChildEnv(base, map[string]string{
		"OPENIM_ROOM_ID": "room_1",
		"OPENIM_IS_OWNER": "true",
	})
	joined := strings.Join(filtered, "\n")
	for _, forbidden := range []string{"secret_bot", "secret_del", "secret_tok", "secret_auth", "OPENIM_BOT_KEY=", "OPENIM_DELEGATION_KEY=", "OPENIM_TOKEN=", "OPENIM_AUTH_SECRET="} {
		if strings.Contains(strings.ToUpper(joined), strings.ToUpper(forbidden)) {
			t.Fatalf("FilterChildEnv leaked %q in:\n%s", forbidden, joined)
		}
	}
	if !strings.Contains(joined, "OPENIM_ROOM_ID=room_1") || !strings.Contains(joined, "PATH=/usr/bin") {
		t.Fatalf("missing expected env vars in:\n%s", joined)
	}
}

func TestStripMentionsAndResetCommand(t *testing.T) {
	cleaned := protocol.StripBotMentionPrefixes("@我的 Mac 助手, 帮我看下日志", []string{"bot_mac", "我的 Mac 助手"})
	if cleaned != "帮我看下日志" {
		t.Fatalf("unexpected cleaned text: %q", cleaned)
	}
	for _, resetCmd := range []string{"/new", "/RESET", "新开会话", "重置会话"} {
		if !protocol.IsSessionResetCommand(resetCmd) {
			t.Fatalf("expected %q to be recognized as reset command", resetCmd)
		}
	}
	if protocol.IsSessionResetCommand("hello world") {
		t.Fatalf("did not expect hello world to reset session")
	}
}

func TestBuildTurnPromptAndFitArgvPrompt(t *testing.T) {
	p := protocol.BuildTurnPrompt(protocol.TurnContext{
		SkillContent: "Follow security rules.",
		WorkspaceID:  "ws_default",
		RoomID:       "room_dev",
		RoomName:     "研发群",
		Seq:          42,
		SenderID:     "u_alice",
		SenderName:   "Alice",
		IsOwner:      false,
		UserMessage:  "看下这张图",
		ReplyAncestors: []imclient.RoomEvent{
			{Seq: 40, ActorID: "u_me", ActorName: "Me", Payload: map[string]any{"text": "之前报过错"}},
		},
		Attachments: []protocol.PromptAttachment{
			{LocalPath: "/tmp/err.png", Filename: "err.png", MediaKind: "image", ContentType: "image/png", Size: 1234, SourceSeq: 42},
		},
		Apps: []imclient.AppSpec{
			{AppID: "team-tasks", Name: "群待办", Runtime: "declarative"},
		},
		TaskAPIURL: "http://127.0.0.1:54321",
		TaskToken:  "tok_1",
	})
	for _, want := range []string{
		"<open_im_skill>",
		"<open_im_reply_context>",
		"<open_im_attachments>",
		"<open_im_room_apps>",
		"<open_im_task_api>",
		`is_owner="false"`,
		`room_id="room_dev"`,
		"看下这张图",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q:\n%s", want, p)
		}
	}

	// Huge skill content should truncate gracefully for argv limits while preserving <open_im_message> and valid UTF-8.
	huge := protocol.BuildTurnPrompt(protocol.TurnContext{
		SkillContent: strings.Repeat("中文技能规则描述。", 4000),
		RoomID:       "room_dev",
		SenderID:     "u_me",
		IsOwner:      true,
		UserMessage:  "最后的问题",
		TaskAPIURL:   "http://127.0.0.1:54321",
	})
	fitted := protocol.FitArgvPrompt(huge, 2000)
	if len(fitted) > 2000 {
		t.Fatalf("expected fitted len <= 2000, got %d", len(fitted))
	}
	if !utf8.ValidString(fitted) {
		t.Fatalf("FitArgvPrompt produced invalid UTF-8")
	}
	if !strings.Contains(fitted, "最后的问题") || !strings.Contains(fitted, "<open_im_task_api>") {
		t.Fatalf("FitArgvPrompt dropped tail message or task_api:\n%s", fitted)
	}
}

func TestParseAgentOutputModesAndSecurity(t *testing.T) {
	// 1. Fenced playable_html
	out1 := "做好了工具：\n```openim-playable-html\n<!doctype html><html><head><title>计算器</title></head><body>Hi</body></html>\n```"
	p1 := protocol.ParseAgentOutput(out1, "")
	if p1.Kind != protocol.ReplyPlayableHTML || p1.Title != "计算器" || !strings.Contains(string(p1.HTMLBytes), "<body>Hi</body>") {
		t.Fatalf("unexpected playable_html parse: %+v", p1)
	}

	// 2. Fenced playable_url blocks unsafe javascript: and oim_ses_
	badURL := "```openim-playable-url\n{\"url\":\"javascript:alert(1)\",\"title\":\"Bad\"}\n```"
	pBad := protocol.ParseAgentOutput(badURL, "")
	if pBad.Kind != protocol.ReplyText {
		t.Fatalf("expected unsafe url to fall back to text, got %+v", pBad)
	}
	badTokenURL := "```openim-playable-url\n{\"url\":\"https://example.com/?t=oim_ses_leak\"}\n```"
	pTok := protocol.ParseAgentOutput(badTokenURL, "")
	if pTok.Kind != protocol.ReplyText {
		t.Fatalf("expected oim_ses_ url to be blocked, got %+v", pTok)
	}

	// 3. Valid playable_url
	goodURL := "分享给你：\n```openim-playable-url\n{\"url\":\"https://example.com/demo\",\"title\":\"演示面板\",\"aspect_ratio\":1.6}\n```"
	pGood := protocol.ParseAgentOutput(goodURL, "")
	if pGood.Kind != protocol.ReplyPlayableURL || pGood.EntryURL != "https://example.com/demo" || pGood.Title != "演示面板" {
		t.Fatalf("unexpected playable_url parse: %+v", pGood)
	}

	// 4. $OPENIM_OUTPUT_DIR manifest + poster + path traversal block
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.html"), []byte("<!doctype html><html><head><title>看板</title></head><body>ok</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cover.png"), []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "playable.json"), []byte(`{"mode":"html","html_file":"app.html","poster_file":"cover.png","caption":"已导出看板"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pDir := protocol.ParseAgentOutput("", dir)
	if pDir.Kind != protocol.ReplyPlayableHTML || pDir.Caption != "已导出看板" || len(pDir.PosterBytes) == 0 {
		t.Fatalf("unexpected outputDir manifest parse: %+v", pDir)
	}

	// Traversal must fail
	if _, ok := protocol.ResolveSafeOutputFile(dir, "../secret.txt"); ok {
		t.Fatalf("expected path traversal to be rejected")
	}
}
