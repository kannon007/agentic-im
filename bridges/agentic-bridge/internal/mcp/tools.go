package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
)

const maxArtifactUploadBytes = 10 << 20 // 10 MiB

type Config struct {
	ServerURL    string
	Token        string
	WorkspaceID  string
	BotID        string
	AllowedRooms []string
	HTTPClient   *http.Client
	Logger       *log.Logger
}

type Toolset struct {
	cfg          Config
	client       *imclient.Client
	allowedRooms map[string]struct{}
	isDelegation bool
}

func NewOpenIMServer(cfg Config) (*Server, error) {
	cfg.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	cfg.Token = strings.TrimSpace(cfg.Token)
	cfg.BotID = strings.TrimSpace(cfg.BotID)
	if cfg.ServerURL == "" {
		return nil, errors.New("server URL is required")
	}
	if cfg.Token == "" {
		return nil, errors.New("credential token is required (OPENIM_TOKEN, OPENIM_BOT_KEY, or OPENIM_DELEGATION_KEY)")
	}
	if cfg.WorkspaceID == "" {
		cfg.WorkspaceID = "ws_default"
	}
	if cfg.Logger == nil {
		cfg.Logger = log.New(io.Discard, "", 0)
	}

	allowed := make(map[string]struct{})
	for _, r := range cfg.AllowedRooms {
		r = strings.TrimSpace(r)
		if r != "" {
			allowed[r] = struct{}{}
		}
	}

	ts := &Toolset{
		cfg:          cfg,
		client:       imclient.NewClient(cfg.ServerURL, cfg.Token, cfg.WorkspaceID, cfg.BotID, cfg.HTTPClient),
		allowedRooms: allowed,
		isDelegation: strings.HasPrefix(cfg.Token, "oim_del_"),
	}
	return NewServer(ts.Entries(), cfg.Logger), nil
}

func (ts *Toolset) checkRoomAllowed(roomID string) error {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return NewToolError("room_id is required")
	}
	if len(ts.allowedRooms) > 0 {
		if _, ok := ts.allowedRooms[roomID]; !ok {
			return NewToolError("room %q is outside OPENIM_MCP_ALLOWED_ROOMS allowlist", roomID)
		}
	}
	return nil
}

func (ts *Toolset) Entries() []ToolEntry {
	return []ToolEntry{
		{
			Definition: ToolDefinition{
				Name:        "im_list_rooms",
				Description: "List accessible AgenticIM rooms, unread counts, and mounted Room Apps.",
				InputSchema: map[string]any{
					"type":                 "object",
					"properties":           map[string]any{},
					"additionalProperties": false,
				},
			},
			Handler: ts.handleListRooms,
		},
		{
			Definition: ToolDefinition{
				Name:        "im_read_messages",
				Description: "Read recent messages from a room or search accessible messages by keyword.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"room_id":    map[string]any{"type": "string", "description": "Target room ID (required unless query is set)."},
						"query":      map[string]any{"type": "string", "description": "Optional full-text keyword search query."},
						"limit":      map[string]any{"type": "integer", "description": "Max messages to return (default 20, max 100)."},
						"before_seq": map[string]any{"type": "integer", "description": "Load messages strictly older than this seq."},
						"after_seq":  map[string]any{"type": "integer", "description": "Load messages newer than this seq."},
					},
				},
			},
			Handler: ts.handleReadMessages,
		},
		{
			Definition: ToolDefinition{
				Name:        "im_send_message",
				Description: "Send a chat message, private delegation draft, single-file playable HTML card, or playable URL card to a room.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"room_id"},
					"properties": map[string]any{
						"room_id":      map[string]any{"type": "string"},
						"text":         map[string]any{"type": "string", "description": "Message text or caption."},
						"mode":         map[string]any{"type": "string", "enum": []string{"message", "draft", "playable_html", "playable_url"}, "description": "Delivery mode (defaults to message)."},
						"reply_to_seq": map[string]any{"type": "integer"},
						"html_content": map[string]any{"type": "string", "description": "Complete HTML5 document when mode=playable_html (<= 2 MiB)."},
						"html_file":    map[string]any{"type": "string", "description": "Local .html file path when mode=playable_html (<= 2 MiB)."},
						"url":          map[string]any{"type": "string", "description": "http(s) URL when mode=playable_url."},
						"title":        map[string]any{"type": "string", "description": "Card title for playable_html or playable_url."},
						"aspect_ratio": map[string]any{"type": "number", "description": "Preview aspect ratio (default 1.6)."},
					},
				},
			},
			Handler: ts.handleSendMessage,
		},
		{
			Definition: ToolDefinition{
				Name:        "im_upload_artifact",
				Description: "Upload a local file (<= 10 MiB) to a room and optionally attach it to a chat message.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"room_id", "file_path"},
					"properties": map[string]any{
						"room_id":      map[string]any{"type": "string"},
						"file_path":    map[string]any{"type": "string"},
						"filename":     map[string]any{"type": "string"},
						"content_type": map[string]any{"type": "string"},
						"caption":      map[string]any{"type": "string"},
						"send_message": map[string]any{"type": "boolean", "description": "Post chat message with uploaded attachment (default true)."},
					},
				},
			},
			Handler: ts.handleUploadArtifact,
		},
		{
			Definition: ToolDefinition{
				Name:        "im_ask_approval",
				Description: "Send an A2UI decision card to a room and optionally block until the Bot owner answers or it expires (Bot credential required).",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"room_id", "title", "text"},
					"properties": map[string]any{
						"room_id":         map[string]any{"type": "string"},
						"title":           map[string]any{"type": "string"},
						"text":            map[string]any{"type": "string"},
						"options":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"recommend":       map[string]any{"type": "integer"},
						"timeout_seconds": map[string]any{"type": "integer", "description": "Expiry and wait timeout in seconds (default 120, max 600)."},
						"wait":            map[string]any{"type": "boolean", "description": "Wait for human decision (default true)."},
					},
				},
			},
			Handler: ts.handleAskApproval,
		},
		{
			Definition: ToolDefinition{
				Name:        "im_room_app",
				Description: "List, create/upsert, transition, or delete entities in a declarative Room App with optimistic locking.",
				InputSchema: map[string]any{
					"type":     "object",
					"required": []string{"room_id", "app_id", "action"},
					"properties": map[string]any{
						"room_id":            map[string]any{"type": "string"},
						"app_id":             map[string]any{"type": "string"},
						"action":             map[string]any{"type": "string", "enum": []string{"list", "upsert", "transition", "delete"}},
						"entity_id":          map[string]any{"type": "string"},
						"status":             map[string]any{"type": "string", "description": "Initial status on upsert or next_status on transition."},
						"fields":             map[string]any{"type": "object"},
						"expected_version":   map[string]any{"type": "integer"},
						"micro_capsule_text": map[string]any{"type": "string"},
						"source_seq":         map[string]any{"type": "integer"},
					},
				},
			},
			Handler: ts.handleRoomApp,
		},
	}
}

func (ts *Toolset) handleListRooms(ctx context.Context, _ json.RawMessage) (any, error) {
	summaries, err := ts.client.ListRooms(ctx)
	if err != nil {
		return nil, NewToolError("list rooms failed: %v", err)
	}
	type appSummary struct {
		AppID   string `json:"app_id"`
		Name    string `json:"name"`
		Runtime string `json:"runtime"`
	}
	type roomItem struct {
		RoomID      string       `json:"room_id"`
		Name        string       `json:"name"`
		IsDM        bool         `json:"is_dm"`
		UnreadCount int64        `json:"unread_count"`
		MemberCount int          `json:"member_count"`
		LastSeq     int64        `json:"last_seq"`
		Apps        []appSummary `json:"apps,omitempty"`
	}
	out := make([]roomItem, 0, len(summaries))
	for _, s := range summaries {
		if len(ts.allowedRooms) > 0 {
			if _, ok := ts.allowedRooms[s.Room.RoomID]; !ok {
				continue
			}
		}
		var apps []appSummary
		for _, sp := range s.Room.Apps {
			rt := sp.Runtime
			if rt == "" {
				rt = "declarative"
			}
			apps = append(apps, appSummary{AppID: sp.AppID, Name: sp.Name, Runtime: rt})
		}
		out = append(out, roomItem{
			RoomID:      s.Room.RoomID,
			Name:        s.Room.Name,
			IsDM:        s.Room.IsDM || strings.HasPrefix(s.Room.RoomID, "dm_"),
			UnreadCount: s.UnreadCount,
			MemberCount: len(s.Room.Members),
			LastSeq:     s.Room.LastSeq,
			Apps:        apps,
		})
	}
	return map[string]any{"rooms": out}, nil
}

func (ts *Toolset) handleReadMessages(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		RoomID    string `json:"room_id"`
		Query     string `json:"query"`
		Limit     int    `json:"limit"`
		BeforeSeq int64  `json:"before_seq"`
		AfterSeq  int64  `json:"after_seq"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, NewToolError("invalid arguments: %v", err)
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	if strings.TrimSpace(args.Query) != "" {
		if strings.TrimSpace(args.RoomID) != "" {
			if err := ts.checkRoomAllowed(args.RoomID); err != nil {
				return nil, err
			}
		}
		results, err := ts.client.SearchMessages(ctx, strings.TrimSpace(args.RoomID), strings.TrimSpace(args.Query), "", "", limit)
		if err != nil {
			if imclient.IsStatusErr(err, http.StatusForbidden) && strings.Contains(err.Error(), "mention_only") {
				return nil, NewToolError("403 mention_only: Bot is configured with delivery_scope=mention_only and cannot read full room history; switch Bot delivery_scope to all_messages or use a DelegationKey with read:messages")
			}
			return nil, NewToolError("search messages failed: %v", err)
		}
		var filtered []imclient.SearchMessageResult
		for _, r := range results {
			if len(ts.allowedRooms) > 0 {
				if _, ok := ts.allowedRooms[r.RoomID]; !ok {
					continue
				}
			}
			filtered = append(filtered, r)
		}
		return map[string]any{"mode": "search", "results": filtered}, nil
	}

	if err := ts.checkRoomAllowed(args.RoomID); err != nil {
		return nil, err
	}
	syncResp, err := ts.client.SyncRoom(ctx, args.RoomID, args.AfterSeq, args.BeforeSeq, limit)
	if err != nil {
		if imclient.IsStatusErr(err, http.StatusForbidden) && strings.Contains(err.Error(), "mention_only") {
			return nil, NewToolError("403 mention_only: Bot is configured with delivery_scope=mention_only in %s; room admin must grant all_messages or use a DelegationKey", args.RoomID)
		}
		return nil, NewToolError("sync room failed: %v", err)
	}
	type msgSummary struct {
		Seq         int64               `json:"seq"`
		Kind        imclient.EventKind  `json:"kind"`
		ActorID     string              `json:"actor_id"`
		ActorName   string              `json:"actor_name,omitempty"`
		ActorKind   imclient.ActorKind  `json:"actor_kind"`
		ViaAgentID  string              `json:"via_agent_id,omitempty"`
		CreatedAtMs int64               `json:"created_at_ms"`
		ReplyToSeq  *int64              `json:"reply_to_seq,omitempty"`
		Text        string              `json:"text"`
		Attachment  *imclient.Attachment `json:"attachment,omitempty"`
	}
	msgs := make([]msgSummary, 0, len(syncResp.Events))
	for _, ev := range syncResp.Events {
		item := msgSummary{
			Seq:         ev.Seq,
			Kind:        ev.Kind,
			ActorID:     ev.ActorID,
			ActorName:   ev.ActorName,
			ActorKind:   ev.ActorKind,
			ViaAgentID:  ev.ViaAgentID,
			CreatedAtMs: ev.CreatedAtMs,
			ReplyToSeq:  ev.ReplyToSeq,
			Text:        ev.Text(),
		}
		if att, ok := ev.Attachment(); ok {
			item.Attachment = &att
		}
		msgs = append(msgs, item)
	}
	return map[string]any{
		"mode":       "sync",
		"room_id":    syncResp.Room.RoomID,
		"room_name":  syncResp.Room.Name,
		"has_more":   syncResp.HasMore,
		"oldest_seq": syncResp.OldestSeq,
		"messages":   msgs,
	}, nil
}

func (ts *Toolset) handleSendMessage(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		RoomID      string  `json:"room_id"`
		Text        string  `json:"text"`
		Mode        string  `json:"mode"`
		ReplyToSeq  *int64  `json:"reply_to_seq"`
		HTMLContent string  `json:"html_content"`
		HTMLFile    string  `json:"html_file"`
		URL         string  `json:"url"`
		Title       string  `json:"title"`
		AspectRatio float64 `json:"aspect_ratio"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, NewToolError("invalid arguments: %v", err)
	}
	if err := ts.checkRoomAllowed(args.RoomID); err != nil {
		return nil, err
	}
	mode := strings.ToLower(strings.TrimSpace(args.Mode))
	if mode == "" {
		mode = "message"
	}

	switch mode {
	case "draft":
		if strings.TrimSpace(args.Text) == "" {
			return nil, NewToolError("text is required for mode=draft")
		}
		if err := ts.client.SendEphemeralDraft(ctx, args.RoomID, args.Text, args.ReplyToSeq); err != nil {
			return nil, NewToolError("send draft failed: %v", err)
		}
		return map[string]any{"status": "draft_sent", "room_id": args.RoomID}, nil

	case "message":
		if strings.TrimSpace(args.Text) == "" {
			return nil, NewToolError("text is required for mode=message")
		}
		resp, err := ts.client.PostMessage(ctx, args.RoomID, imclient.PostMessageRequest{
			Text:       args.Text,
			ReplyToSeq: args.ReplyToSeq,
			HopCount:   1,
		})
		if err != nil {
			return nil, NewToolError("send message failed: %v", err)
		}
		return map[string]any{"status": "sent", "events": resp.Events}, nil

	case "playable_html":
		var htmlBytes []byte
		filename := "page.html"
		if strings.TrimSpace(args.HTMLContent) != "" {
			htmlBytes = []byte(args.HTMLContent)
		} else if p := strings.TrimSpace(args.HTMLFile); p != "" {
			clean := filepath.Clean(p)
			info, err := os.Stat(clean)
			if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > protocol.MaxPlayableHTMLBytes {
				return nil, NewToolError("html_file must be a valid regular file <= 2 MiB")
			}
			b, err := os.ReadFile(clean)
			if err != nil {
				return nil, NewToolError("read html_file: %v", err)
			}
			htmlBytes = b
			filename = filepath.Base(clean)
		} else {
			return nil, NewToolError("html_content or html_file is required for mode=playable_html")
		}
		if len(htmlBytes) > protocol.MaxPlayableHTMLBytes {
			return nil, NewToolError("html_content exceeds 2 MiB limit (%d bytes)", len(htmlBytes))
		}
		title := strings.TrimSpace(args.Title)
		if title == "" {
			title = protocol.ExtractHTMLTitle(string(htmlBytes), "互动网页")
		}
		up, err := ts.client.UploadArtifact(ctx, args.RoomID, filename, "text/html; charset=utf-8", htmlBytes)
		if err != nil {
			return nil, NewToolError("upload playable_html failed: %v", err)
		}
		caption := strings.TrimSpace(args.Text)
		if caption == "" {
			caption = fmt.Sprintf("已生成互动网页《%s》，点击下方卡片即可在安全沙箱中打开。", title)
		}
		resp, err := ts.client.PostMessage(ctx, args.RoomID, imclient.PostMessageRequest{
			Text:       caption,
			ReplyToSeq: args.ReplyToSeq,
			HopCount:   1,
			Payload: map[string]any{
				"attachment": map[string]any{
					"artifact_id":  up.ArtifactID,
					"media_kind":   "playable_html",
					"filename":     up.Filename,
					"content_type": up.ContentType,
					"size":         up.Size,
					"url":          up.URL,
					"title":        title,
					"aspect_ratio": protocol.NormalizeAspectRatio(args.AspectRatio),
				},
			},
		})
		if err != nil {
			return nil, NewToolError("post playable_html card failed: %v", err)
		}
		return map[string]any{"status": "sent", "artifact": up, "events": resp.Events}, nil

	case "playable_url":
		safeURL, host, ok := protocol.ValidatePlayableHTTPURL(args.URL)
		if !ok {
			return nil, NewToolError("url must be a valid http:// or https:// URL without session tokens")
		}
		title := strings.TrimSpace(args.Title)
		if title == "" {
			title = host
		}
		caption := strings.TrimSpace(args.Text)
		if caption == "" {
			caption = fmt.Sprintf("已分享互动网址《%s》（%s），点击卡片即可在安全沙箱中打开。", title, host)
		}
		resp, err := ts.client.PostMessage(ctx, args.RoomID, imclient.PostMessageRequest{
			Text:       caption,
			ReplyToSeq: args.ReplyToSeq,
			HopCount:   1,
			Payload: map[string]any{
				"attachment": map[string]any{
					"media_kind":   "playable_url",
					"filename":     host,
					"content_type": "text/uri-list",
					"size":         0,
					"url":          safeURL,
					"entry_url":    safeURL,
					"title":        title,
					"aspect_ratio": protocol.NormalizeAspectRatio(args.AspectRatio),
				},
			},
		})
		if err != nil {
			return nil, NewToolError("post playable_url card failed: %v", err)
		}
		return map[string]any{"status": "sent", "events": resp.Events}, nil

	default:
		return nil, NewToolError("unsupported mode %q", mode)
	}
}

func (ts *Toolset) handleUploadArtifact(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		RoomID      string `json:"room_id"`
		FilePath    string `json:"file_path"`
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Caption     string `json:"caption"`
		SendMessage *bool  `json:"send_message"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, NewToolError("invalid arguments: %v", err)
	}
	if err := ts.checkRoomAllowed(args.RoomID); err != nil {
		return nil, err
	}
	cleanPath := filepath.Clean(strings.TrimSpace(args.FilePath))
	if cleanPath == "" || cleanPath == "." {
		return nil, NewToolError("file_path is required")
	}
	info, err := os.Stat(cleanPath)
	if err != nil || info.IsDir() {
		return nil, NewToolError("file_path must point to an existing regular file")
	}
	if info.Size() <= 0 || info.Size() > maxArtifactUploadBytes {
		return nil, NewToolError("file size must be between 1 byte and %d bytes", maxArtifactUploadBytes)
	}
	f, err := os.Open(cleanPath)
	if err != nil {
		return nil, NewToolError("open file: %v", err)
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxArtifactUploadBytes+1))
	_ = f.Close()
	if readErr != nil || int64(len(data)) > maxArtifactUploadBytes {
		return nil, NewToolError("read file failed or exceeded 10 MiB limit")
	}

	filename := strings.TrimSpace(args.Filename)
	if filename == "" {
		filename = filepath.Base(cleanPath)
	}
	ct := strings.TrimSpace(args.ContentType)
	if ct == "" {
		ct = mime.TypeByExtension(strings.ToLower(filepath.Ext(filename)))
	}
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	up, err := ts.client.UploadArtifact(ctx, args.RoomID, filename, ct, data)
	if err != nil {
		return nil, NewToolError("upload artifact failed: %v", err)
	}

	sendMsg := true
	if args.SendMessage != nil {
		sendMsg = *args.SendMessage
	}
	var events []imclient.RoomEvent
	if sendMsg {
		caption := strings.TrimSpace(args.Caption)
		if caption == "" {
			caption = fmt.Sprintf("已上传文件：%s", up.Filename)
		}
		mediaKind := inferMCPMediaKind(ct, up.Filename)
		att := map[string]any{
			"artifact_id":  up.ArtifactID,
			"media_kind":   mediaKind,
			"filename":     up.Filename,
			"content_type": up.ContentType,
			"size":         up.Size,
			"url":          up.URL,
		}
		if mediaKind == "playable_html" {
			att["title"] = up.Filename
			att["aspect_ratio"] = 1.6
		}
		resp, err := ts.client.PostMessage(ctx, args.RoomID, imclient.PostMessageRequest{
			Text:     caption,
			HopCount: 1,
			Payload:  map[string]any{"attachment": att},
		})
		if err != nil {
			return nil, NewToolError("uploaded artifact %s, but posting message failed: %v", up.ArtifactID, err)
		}
		events = resp.Events
	}
	return map[string]any{
		"artifact": up,
		"sent":     sendMsg,
		"events":   events,
	}, nil
}

func (ts *Toolset) handleAskApproval(ctx context.Context, raw json.RawMessage) (any, error) {
	if ts.isDelegation {
		return nil, NewToolError("im_ask_approval requires a Bot credential (OPENIM_BOT_KEY + OPENIM_BOT_ID); delegated personal tokens cannot impersonate a Bot or bypass Human-Only approval boundaries")
	}
	if ts.client.BotID == "" {
		return nil, NewToolError("OPENIM_BOT_ID (or --bot-id) is required for im_ask_approval")
	}

	var args struct {
		RoomID         string   `json:"room_id"`
		Title          string   `json:"title"`
		Text           string   `json:"text"`
		Options        []string `json:"options"`
		Recommend      int      `json:"recommend"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		Wait           *bool    `json:"wait"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, NewToolError("invalid arguments: %v", err)
	}
	if err := ts.checkRoomAllowed(args.RoomID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Title) == "" || strings.TrimSpace(args.Text) == "" {
		return nil, NewToolError("title and text are required")
	}
	if len(args.Options) == 0 {
		args.Options = []string{"批准", "拒绝"}
	}
	timeoutSec := args.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if timeoutSec > 600 {
		timeoutSec = 600
	}
	wait := true
	if args.Wait != nil {
		wait = *args.Wait
	}

	expiresAt := time.Now().Add(time.Duration(timeoutSec) * time.Second).UnixMilli()
	cardEv, err := ts.client.CreateBotCard(ctx, ts.client.BotID, imclient.CreateCardInput{
		RoomID:      args.RoomID,
		Title:       args.Title,
		Text:        args.Text,
		Options:     args.Options,
		Recommend:   args.Recommend,
		ExpiresAtMs: expiresAt,
	})
	if err != nil {
		return nil, NewToolError("create approval card failed: %v", err)
	}
	if !wait {
		return map[string]any{
			"room_id":  args.RoomID,
			"card_seq": cardEv.Seq,
			"status":   "pending",
		}, nil
	}

	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec+5)*time.Second)
	defer cancel()
	st, err := ts.client.WaitForCardAnswer(waitCtx, ts.client.BotID, args.RoomID, cardEv.Seq, nil, 2*time.Second)
	if err != nil {
		return nil, NewToolError("waiting for card #%d approval failed: %v", cardEv.Seq, err)
	}
	if st.Expired && !st.Answered {
		return map[string]any{
			"room_id":  args.RoomID,
			"card_seq": cardEv.Seq,
			"status":   "expired",
			"answered": false,
			"expired":  true,
		}, nil
	}

	out := map[string]any{
		"room_id":  args.RoomID,
		"card_seq": cardEv.Seq,
		"status":   "answered",
		"answered": true,
		"expired":  false,
	}
	if st.Answer != nil {
		out["answered_by"] = st.Answer.ActorID
		if st.Answer.Payload != nil {
			out["choice"] = st.Answer.Payload["choice"]
			out["chosen_label"] = st.Answer.Payload["chosen_label"]
			out["note"] = st.Answer.Payload["note"]
		}
	}
	return out, nil
}

func (ts *Toolset) handleRoomApp(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		RoomID           string         `json:"room_id"`
		AppID            string         `json:"app_id"`
		Action           string         `json:"action"`
		EntityID         string         `json:"entity_id"`
		Status           string         `json:"status"`
		Fields           map[string]any `json:"fields"`
		ExpectedVersion  *int           `json:"expected_version"`
		MicroCapsuleText string         `json:"micro_capsule_text"`
		SourceSeq        int64          `json:"source_seq"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, NewToolError("invalid arguments: %v", err)
	}
	if err := ts.checkRoomAllowed(args.RoomID); err != nil {
		return nil, err
	}
	appID := strings.TrimSpace(args.AppID)
	if appID == "" {
		return nil, NewToolError("app_id is required")
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "list":
		res, err := ts.client.GetAppEntities(ctx, args.RoomID, appID)
		if err != nil {
			return nil, NewToolError("list room app entities failed: %v", err)
		}
		return res, nil

	case "upsert":
		if strings.TrimSpace(args.EntityID) == "" {
			return nil, NewToolError("entity_id is required for action=upsert")
		}
		expectedVer := args.ExpectedVersion
		if expectedVer == nil {
			if snap, err := ts.client.GetAppEntities(ctx, args.RoomID, appID); err == nil {
				v := 0
				for _, ent := range snap.Entities {
					if ent.EntityID == args.EntityID {
						v = ent.Version
						break
					}
				}
				expectedVer = &v
			}
		}
		resp, err := ts.client.UpsertAppEntity(ctx, args.RoomID, appID, imclient.UpsertEntityInput{
			ExpectedVersion: expectedVer,
			Entity: imclient.AppEntity{
				EntityID:  args.EntityID,
				AppID:     appID,
				Status:    args.Status,
				Fields:    args.Fields,
				SourceSeq: args.SourceSeq,
			},
			MicroCapsuleText: args.MicroCapsuleText,
		})
		if err != nil {
			return nil, NewToolError("upsert entity failed: %v", err)
		}
		return resp, nil

	case "transition":
		if strings.TrimSpace(args.EntityID) == "" || strings.TrimSpace(args.Status) == "" {
			return nil, NewToolError("entity_id and status (next_status) are required for action=transition")
		}
		expectedVer := args.ExpectedVersion
		if expectedVer == nil {
			if snap, err := ts.client.GetAppEntities(ctx, args.RoomID, appID); err == nil {
				for _, ent := range snap.Entities {
					if ent.EntityID == args.EntityID {
						v := ent.Version
						expectedVer = &v
						break
					}
				}
			}
		}
		ev, err := ts.client.TransitionAppEntity(ctx, args.RoomID, appID, args.EntityID, args.Status, expectedVer)
		if err != nil {
			return nil, NewToolError("transition entity failed: %v", err)
		}
		return map[string]any{"event": ev}, nil

	case "delete":
		entityID := strings.TrimSpace(args.EntityID)
		if entityID == "" {
			return nil, NewToolError("entity_id is required for action=delete")
		}
		if err := ts.client.DeleteAppEntity(ctx, ts.cfg.WorkspaceID, args.RoomID, appID, entityID); err != nil {
			return nil, NewToolError("delete entity failed: %v", err)
		}
		return map[string]any{
			"deleted":   true,
			"room_id":   args.RoomID,
			"app_id":    appID,
			"entity_id": entityID,
		}, nil

	default:
		return nil, NewToolError("unsupported action %q (must be list, upsert, transition, or delete)", action)
	}
}

func inferMCPMediaKind(contentType, filename string) string {
	base := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	ext := strings.ToLower(filepath.Ext(filename))
	switch {
	case strings.HasPrefix(base, "image/"):
		return "image"
	case strings.HasPrefix(base, "video/"):
		return "video"
	case strings.HasPrefix(base, "audio/"):
		return "audio"
	case base == "text/html" || ext == ".html" || ext == ".htm":
		return "playable_html"
	default:
		return "file"
	}
}
