package mcp_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/mcp"
)

type fakeMCPServer struct {
	ts            *httptest.Server
	mu            sync.Mutex
	drafts        []imclient.EphemeralFrame
	posts         []imclient.PostMessageRequest
	uploads       map[string][]byte
	cardStatus    map[int64]imclient.BotCardStatus
	entities      map[string][]imclient.AppEntity
	transitions   []string
	deletions     []string
	nextSeq       atomic.Int64
	mentionOnly403 bool
}

func newFakeMCPServer(t *testing.T) *fakeMCPServer {
	t.Helper()
	f := &fakeMCPServer{
		uploads:    make(map[string][]byte),
		cardStatus: make(map[int64]imclient.BotCardStatus),
		entities: map[string][]imclient.AppEntity{
			"team-tasks": {{EntityID: "t1", AppID: "team-tasks", Status: "待处理", Version: 2}},
		},
	}
	f.nextSeq.Store(50)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/rooms", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"summaries": []imclient.RoomSummary{
				{Room: imclient.Room{RoomID: "room_allowed", Name: "Allowed Room"}, UnreadCount: 2},
				{Room: imclient.Room{RoomID: "room_blocked", Name: "Secret Room"}, UnreadCount: 1},
			},
		})
	})
	mux.HandleFunc("GET /v1/rooms/{roomId}/sync", func(w http.ResponseWriter, r *http.Request) {
		if f.mentionOnly403 {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "mention_only bot cannot read full room sync"})
			return
		}
		_ = json.NewEncoder(w).Encode(imclient.RoomSyncResponse{
			Room: imclient.Room{RoomID: r.PathValue("roomId"), Name: "Allowed Room"},
			Events: []imclient.RoomEvent{
				{Seq: 1, Kind: imclient.EventChatMessage, ActorID: "u_me", ActorKind: imclient.ActorHuman, Payload: map[string]any{"text": "hi"}},
			},
		})
	})
	mux.HandleFunc("GET /v1/search/messages", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []imclient.SearchMessageResult{
				{RoomID: "room_allowed", Seq: 1, Text: "found hit"},
				{RoomID: "room_blocked", Seq: 2, Text: "should filter"},
			},
		})
	})
	mux.HandleFunc("POST /v1/rooms/{roomId}/events", func(w http.ResponseWriter, r *http.Request) {
		var req imclient.PostMessageRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.posts = append(f.posts, req)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(imclient.PostMessageResponse{
			Events: []imclient.RoomEvent{{RoomID: r.PathValue("roomId"), Seq: f.nextSeq.Add(1)}},
		})
	})
	mux.HandleFunc("POST /v1/rooms/{roomId}/artifacts", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		id := fmt.Sprintf("art_%d", f.nextSeq.Add(1))
		f.mu.Lock()
		f.uploads[id] = b
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(imclient.UploadedArtifact{
			ArtifactID:  id,
			RoomID:      r.PathValue("roomId"),
			Filename:    r.Header.Get("X-Filename"),
			ContentType: r.Header.Get("Content-Type"),
			Size:        int64(len(b)),
			URL:         "/v1/rooms/" + r.PathValue("roomId") + "/artifacts/" + id,
		})
	})
	mux.HandleFunc("POST /v1/bots/{botId}/cards", func(w http.ResponseWriter, r *http.Request) {
		var req imclient.CreateCardInput
		_ = json.NewDecoder(r.Body).Decode(&req)
		seq := f.nextSeq.Add(1)
		ev := imclient.RoomEvent{RoomID: req.RoomID, Seq: seq, Kind: imclient.EventA2UICardCreated}
		f.mu.Lock()
		f.cardStatus[seq] = imclient.BotCardStatus{Card: ev, Answered: false}
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"event": ev})
	})
	mux.HandleFunc("GET /v1/bots/{botId}/cards/{cardSeq}", func(w http.ResponseWriter, r *http.Request) {
		var seq int64
		_, _ = fmt.Sscanf(r.PathValue("cardSeq"), "%d", &seq)
		f.mu.Lock()
		st := f.cardStatus[seq]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(st)
	})
	mux.HandleFunc("GET /v1/rooms/{roomId}/apps/{appId}/entities", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		ents := append([]imclient.AppEntity(nil), f.entities[r.PathValue("appId")]...)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(imclient.EntitiesResponse{Entities: ents})
	})
	mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/entities", func(w http.ResponseWriter, r *http.Request) {
		var req imclient.UpsertEntityInput
		_ = json.NewDecoder(r.Body).Decode(&req)
		ent := req.Entity
		ent.Version++
		_ = json.NewEncoder(w).Encode(imclient.UpsertEntityResponse{Entity: ent})
	})
	mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/transition", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			EntityID        string `json:"entity_id"`
			NextStatus      string `json:"next_status"`
			ExpectedVersion *int   `json:"expected_version"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		ver := -1
		if req.ExpectedVersion != nil {
			ver = *req.ExpectedVersion
		}
		f.mu.Lock()
		f.transitions = append(f.transitions, fmt.Sprintf("%s->%s@v%d", req.EntityID, req.NextStatus, ver))
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"event": imclient.RoomEvent{Seq: f.nextSeq.Add(1)}})
	})
	mux.HandleFunc("DELETE /v1/rooms/{roomId}/apps/{appId}/entities/{entityId}", func(w http.ResponseWriter, r *http.Request) {
		key := fmt.Sprintf("%s/%s/%s?ws=%s", r.PathValue("roomId"), r.PathValue("appId"), r.PathValue("entityId"), r.URL.Query().Get("workspace_id"))
		f.mu.Lock()
		f.deletions = append(f.deletions, key)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": true, "entity_id": r.PathValue("entityId")})
	})
	mux.HandleFunc("GET /v1/ws", func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Sec-WebSocket-Key")
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		hj := w.(http.Hijacker)
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()
		for {
			b0, err := rw.ReadByte()
			if err != nil {
				return
			}
			b1, err := rw.ReadByte()
			if err != nil {
				return
			}
			op := b0 & 0x0f
			masked := (b1 & 0x80) != 0
			ln := int(b1 & 0x7f)
			if ln == 126 {
				var ext [2]byte
				_, _ = io.ReadFull(rw, ext[:])
				ln = int(binary.BigEndian.Uint16(ext[:]))
			}
			var mask [4]byte
			if masked {
				_, _ = io.ReadFull(rw, mask[:])
			}
			payload := make([]byte, ln)
			_, _ = io.ReadFull(rw, payload)
			if masked {
				for i := range payload {
					payload[i] ^= mask[i%4]
				}
			}
			if op == 0x8 {
				return
			}
			if op == 0x9 {
				_, _ = rw.Write([]byte{0x8A, 0x00})
				_ = rw.Flush()
			}
			if op == 0x1 {
				var ef imclient.EphemeralFrame
				if json.Unmarshal(payload, &ef) == nil {
					f.mu.Lock()
					f.drafts = append(f.drafts, ef)
					f.mu.Unlock()
				}
			}
		}
	})

	f.ts = httptest.NewServer(mux)
	t.Cleanup(f.ts.Close)
	return f
}

func rpcCall(t *testing.T, inW io.Writer, outR *bufio.Reader, id any, method string, params any) map[string]any {
	t.Helper()
	req := map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
	}
	if id != nil {
		req["id"] = id
	}
	if params != nil {
		req["params"] = params
	}
	raw, _ := json.Marshal(req)
	if _, err := inW.Write(append(raw, '\n')); err != nil {
		t.Fatalf("write rpc request %s: %v", method, err)
	}
	if id == nil {
		return nil
	}
	line, err := outR.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read rpc response %s: %v", method, err)
	}
	var resp map[string]any
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("invalid json response from stdout (%q): %v", string(line), err)
	}
	return resp
}

func TestMCPStdioAllToolsLargePayloadAndGuards(t *testing.T) {
	srv := newFakeMCPServer(t)
	var logBuf bytes.Buffer
	mcpSrv, err := mcp.NewOpenIMServer(mcp.Config{
		ServerURL:    srv.ts.URL,
		Token:        "oim_bot_test",
		BotID:        "bot_1",
		AllowedRooms: []string{"room_allowed"},
		Logger:       log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	serveDone := make(chan error, 1)
	go func() {
		serveDone <- mcpSrv.Serve(ctx, inR, outW)
		_ = outW.Close()
	}()
	br := bufio.NewReaderSize(outR, 256*1024)

	// 1. Initialize + notification (must emit zero responses!) + ping
	initResp := rpcCall(t, inW, br, 1, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	resMap := initResp["result"].(map[string]any)
	if resMap["protocolVersion"] != "2025-06-18" {
		t.Fatalf("unexpected protocolVersion: %v", resMap)
	}
	rpcCall(t, inW, br, nil, "notifications/initialized", map[string]any{})
	pingResp := rpcCall(t, inW, br, 2, "ping", nil)
	if pingResp["error"] != nil {
		t.Fatalf("ping failed: %v", pingResp)
	}

	// 2. tools/list returns exact 6 tools
	listResp := rpcCall(t, inW, br, 3, "tools/list", nil)
	tools := listResp["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 6 {
		t.Fatalf("expected 6 lean tools, got %d", len(tools))
	}

	// 3. im_list_rooms respects AllowedRooms
	rList := rpcCall(t, inW, br, 4, "tools/call", map[string]any{"name": "im_list_rooms"})
	txtList := rList["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(txtList, "room_allowed") || strings.Contains(txtList, "room_blocked") {
		t.Fatalf("AllowedRooms filtering failed: %s", txtList)
	}

	// 4. Disallowed room returns isError=true
	rDisallowed := rpcCall(t, inW, br, 5, "tools/call", map[string]any{
		"name":      "im_read_messages",
		"arguments": map[string]any{"room_id": "room_blocked"},
	})
	if rDisallowed["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError=true for disallowed room: %v", rDisallowed)
	}

	// 5. Large playable_html (> 70 KiB) passes cleanly without 64 KiB Scanner breakage!
	bigHTML := "<!doctype html><html><head><title>大图</title></head><body>" + strings.Repeat("<span>X</span>", 5500) + "</body></html>"
	if len(bigHTML) <= 65536 {
		t.Fatalf("expected > 64 KiB HTML, got %d", len(bigHTML))
	}
	rBig := rpcCall(t, inW, br, 6, "tools/call", map[string]any{
		"name": "im_send_message",
		"arguments": map[string]any{
			"room_id":      "room_allowed",
			"mode":         "playable_html",
			"html_content": bigHTML,
		},
	})
	if rBig["result"].(map[string]any)["isError"] == true {
		t.Fatalf("large playable_html failed: %v", rBig)
	}

	// 6. im_upload_artifact
	upPath := filepath.Join(t.TempDir(), "notes.txt")
	_ = os.WriteFile(upPath, []byte("hello artifact"), 0o600)
	rUp := rpcCall(t, inW, br, 7, "tools/call", map[string]any{
		"name": "im_upload_artifact",
		"arguments": map[string]any{
			"room_id":   "room_allowed",
			"file_path": upPath,
		},
	})
	if rUp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("im_upload_artifact failed: %v", rUp)
	}

	// 7. im_room_app auto-CAS transition (expects version 2)
	rApp := rpcCall(t, inW, br, 8, "tools/call", map[string]any{
		"name": "im_room_app",
		"arguments": map[string]any{
			"room_id":   "room_allowed",
			"app_id":    "team-tasks",
			"action":    "transition",
			"entity_id": "t1",
			"status":    "已完成",
		},
	})
	if rApp["result"].(map[string]any)["isError"] == true {
		t.Fatalf("im_room_app transition failed: %v", rApp)
	}
	srv.mu.Lock()
	tr := append([]string(nil), srv.transitions...)
	srv.mu.Unlock()
	if len(tr) != 1 || tr[0] != "t1->已完成@v2" {
		t.Fatalf("expected auto-CAS v2 transition, got %v", tr)
	}

	// 7b. im_room_app delete (missing entity_id -> isError=true, valid entity_id -> deleted)
	rDelMissing := rpcCall(t, inW, br, 81, "tools/call", map[string]any{
		"name": "im_room_app",
		"arguments": map[string]any{
			"room_id": "room_allowed",
			"app_id":  "team-tasks",
			"action":  "delete",
		},
	})
	if rDelMissing["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected isError=true when entity_id is missing for delete: %v", rDelMissing)
	}
	rDel := rpcCall(t, inW, br, 82, "tools/call", map[string]any{
		"name": "im_room_app",
		"arguments": map[string]any{
			"room_id":   "room_allowed",
			"app_id":    "team-tasks",
			"action":    "delete",
			"entity_id": "t1",
		},
	})
	if rDel["result"].(map[string]any)["isError"] == true {
		t.Fatalf("im_room_app delete failed: %v", rDel)
	}
	srv.mu.Lock()
	dels := append([]string(nil), srv.deletions...)
	srv.mu.Unlock()
	if len(dels) != 1 || dels[0] != "room_allowed/team-tasks/t1?ws=ws_default" {
		t.Fatalf("expected delete call recorded, got %v", dels)
	}

	// 8. im_ask_approval blocks until card answered
	go func() {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			srv.mu.Lock()
			for seq, st := range srv.cardStatus {
				if !st.Answered {
					st.Answered = true
					st.Answer = &imclient.RoomEvent{
						Seq:     seq + 1,
						ActorID: "u_me",
						Payload: map[string]any{"card_seq": seq, "choice": 0, "chosen_label": "批准"},
					}
					srv.cardStatus[seq] = st
					srv.mu.Unlock()
					return
				}
			}
			srv.mu.Unlock()
			time.Sleep(25 * time.Millisecond)
		}
	}()
	rAsk := rpcCall(t, inW, br, 9, "tools/call", map[string]any{
		"name": "im_ask_approval",
		"arguments": map[string]any{
			"room_id":         "room_allowed",
			"title":           "批准部署",
			"text":            "确认继续？",
			"timeout_seconds": 10,
		},
	})
	askTxt := rAsk["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(askTxt, `"answered": true`) {
		t.Fatalf("expected im_ask_approval answered=true, got: %s", askTxt)
	}

	_ = inW.Close()
	<-serveDone

	// 9. DelegationKey mode: draft works over WS, im_ask_approval returns isError=true
	delSrv, err := mcp.NewOpenIMServer(mcp.Config{
		ServerURL: srv.ts.URL,
		Token:     "oim_del_personal_tok",
		Logger:    log.New(&logBuf, "", 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	inR2, inW2 := io.Pipe()
	outR2, outW2 := io.Pipe()
	go func() {
		_ = delSrv.Serve(ctx, inR2, outW2)
		_ = outW2.Close()
	}()
	br2 := bufio.NewReaderSize(outR2, 64*1024)

	rDraft := rpcCall(t, inW2, br2, 10, "tools/call", map[string]any{
		"name": "im_send_message",
		"arguments": map[string]any{
			"room_id": "room_allowed",
			"mode":    "draft",
			"text":    "建议回复内容",
		},
	})
	if rDraft["result"].(map[string]any)["isError"] == true {
		t.Fatalf("delegation draft failed: %v", rDraft)
	}
	rDelAsk := rpcCall(t, inW2, br2, 11, "tools/call", map[string]any{
		"name": "im_ask_approval",
		"arguments": map[string]any{
			"room_id": "room_allowed",
			"title":   "x",
			"text":    "y",
		},
	})
	if rDelAsk["result"].(map[string]any)["isError"] != true {
		t.Fatalf("expected DelegationKey im_ask_approval to return isError=true: %v", rDelAsk)
	}
	_ = inW2.Close()
	srv.mu.Lock()
	draftCount := len(srv.drafts)
	srv.mu.Unlock()
	if draftCount != 1 {
		t.Fatalf("expected 1 WS draft frame, got %d", draftCount)
	}
}
