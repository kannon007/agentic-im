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
		IsMentioned:  true,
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
		`is_mentioned="true"`,
		`room_id="room_dev"`,
		"看下这张图",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q:\n%s", want, p)
		}
	}

	unmentioned := protocol.BuildTurnPrompt(protocol.TurnContext{
		WorkspaceID: "ws_default",
		RoomID:      "room_dev",
		Seq:         43,
		SenderID:    "u_bob",
		IsOwner:     false,
		IsMentioned: false,
		UserMessage: "随便聊聊",
	})
	if !strings.Contains(unmentioned, `is_mentioned="false"`) {
		t.Fatalf("expected is_mentioned=\"false\" in prompt:\n%s", unmentioned)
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

func TestParseAgentOutputOpenIMA2UI(t *testing.T) {
	// 1. Valid openim-a2ui block with surrounding prose
	out := "请点击下方按钮更新状态：\n```openim-a2ui\n{\"template\":{\"type\":\"Column\",\"children\":[{\"type\":\"Text\",\"text\":\"{{$.summary}}\"},{\"type\":\"Button\",\"label\":\"确认\",\"action\":{\"type\":\"bot_action\",\"name\":\"confirm\",\"payload\":{\"step\":1}}}]},\"data\":{\"summary\":\"待确认\"}}\n```\n如需修改可随时再次点击。"
	parsed := protocol.ParseAgentOutput(out, "")
	if parsed.Kind != protocol.ReplyA2UI {
		t.Fatalf("expected ReplyA2UI, got %+v", parsed)
	}
	wantCaption := "请点击下方按钮更新状态：\n\n如需修改可随时再次点击。"
	if parsed.Caption != wantCaption {
		t.Fatalf("unexpected caption: got %q, want %q", parsed.Caption, wantCaption)
	}
	tpl, ok := parsed.A2UI["template"].(map[string]any)
	if !ok || tpl["type"] != "Column" {
		t.Fatalf("unexpected a2ui template: %+v", parsed.A2UI)
	}
	data, ok := parsed.A2UI["data"].(map[string]any)
	if !ok || data["summary"] != "待确认" {
		t.Fatalf("unexpected a2ui data: %+v", parsed.A2UI)
	}

	// 2. Valid openim-a2ui block without prose or data (data defaults to empty object)
	bare := "```openim-a2ui\n{\"template\":{\"type\":\"Text\",\"text\":\"hello\"}}\n```"
	pBare := protocol.ParseAgentOutput(bare, "")
	if pBare.Kind != protocol.ReplyA2UI || pBare.Caption != "" {
		t.Fatalf("unexpected bare openim-a2ui parse: %+v", pBare)
	}
	bareData, ok := pBare.A2UI["data"].(map[string]any)
	if !ok || len(bareData) != 0 {
		t.Fatalf("expected empty data map, got %+v", pBare.A2UI["data"])
	}

	// 3. Malformed JSON, missing template, or non-object data fall back safely to plain text
	for _, bad := range []string{
		"```openim-a2ui\n{not-json\n```",
		"```openim-a2ui\n{\"data\":{\"a\":1}}\n```",
		"```openim-a2ui\n{\"template\":{},\"data\":{}}\n```",
		"```openim-a2ui\n{\"template\":{\"type\":\"Text\"},\"data\":[\"bad\"]}\n```",
	} {
		pBad := protocol.ParseAgentOutput(bad, "")
		if pBad.Kind != protocol.ReplyText {
			t.Fatalf("expected invalid openim-a2ui %q to fall back to ReplyText, got %+v", bad, pBad)
		}
	}
}

func TestBuildTurnPromptA2UIAction(t *testing.T) {
	targetSeq := int64(42)
	p := protocol.BuildTurnPrompt(protocol.TurnContext{
		SkillContent: "Follow zero-trust rules.",
		WorkspaceID:  "ws_default",
		RoomID:       "room_dev",
		RoomName:     "研发群",
		Seq:          45,
		EventKind:    imclient.EventA2UIMessageAction,
		ReplyToSeq:   &targetSeq,
		SenderID:     "u_alice",
		SenderName:   "Alice",
		IsOwner:      false,
		IsMentioned:  false,
		EventPayload: map[string]any{
			"target_seq":   float64(42),
			"action":       "toggle_item",
			"a2ui_version": float64(3),
			"payload":      map[string]any{"item_id": "item_a"},
			"current_data": map[string]any{"count": 2},
		},
		TaskAPIURL: "http://127.0.0.1:54321",
		TaskToken:  "tok_1",
	})

	for _, want := range []string{
		`<open_im_a2ui_current_data target_seq="42" a2ui_version="3">`,
		`{"count":2}`,
		`<open_im_a2ui_action target_seq="42" action="toggle_item" actor_id="u_alice" actor="Alice" a2ui_version="3"`,
		`is_owner="false"`,
		`{"item_id":"item_a"}`,
		"</open_im_a2ui_action>",
		"POST http://127.0.0.1:54321/task/send-a2ui",
		"PATCH http://127.0.0.1:54321/task/events/42/a2ui-data",
		"[NO_REPLY]",
	} {
		if !strings.Contains(p, want) {
			t.Fatalf("a2ui action prompt missing %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "<open_im_message ") {
		t.Fatalf("did not expect <open_im_message> for a2ui.message_action:\n%s", p)
	}

	// ReplyToSeq fallback + FitArgvPrompt preservation when skill content is huge and TaskAPIURL is empty.
	huge := protocol.BuildTurnPrompt(protocol.TurnContext{
		SkillContent: strings.Repeat("长技能文档内容。", 3000),
		RoomID:       "room_dev",
		Seq:          46,
		EventKind:    imclient.EventA2UIMessageAction,
		ReplyToSeq:   &targetSeq,
		SenderID:     "u_bob",
		EventPayload: map[string]any{
			"action":  "refresh",
			"version": 1,
		},
	})
	fitted := protocol.FitArgvPrompt(huge, 1200)
	if len(fitted) > 1200 || !utf8.ValidString(fitted) {
		t.Fatalf("FitArgvPrompt produced invalid or oversized output: len=%d", len(fitted))
	}
	if !strings.Contains(fitted, `<open_im_a2ui_action target_seq="42" action="refresh" actor_id="u_bob" actor="u_bob" a2ui_version="1"`) {
		t.Fatalf("FitArgvPrompt dropped <open_im_a2ui_action>:\n%s", fitted)
	}
}
