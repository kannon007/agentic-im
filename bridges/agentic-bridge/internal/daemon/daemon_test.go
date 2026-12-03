package daemon_test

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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/adapter"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/daemon"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/state"
)

type fakeRoomMessage struct {
	RoomID  string         `json:"room_id"`
	Text    string         `json:"text"`
	Payload map[string]any `json:"payload"`
	A2UI    map[string]any `json:"a2ui,omitempty"`
}

type fakeA2UIPatch struct {
	RoomID          string         `json:"room_id"`
	Seq             int64          `json:"seq"`
	WorkspaceID     string         `json:"workspace_id"`
	ExpectedVersion *int           `json:"expected_version"`
	Data            map[string]any `json:"data"`
	Template        map[string]any `json:"template"`
}

type fakeDaemonServer struct {
	t      *testing.T
	ts     *httptest.Server
	mu     sync.Mutex
	wsConn *wsServerConn

	rooms           []imclient.Room
	artifacts       map[string][]byte
	cardStatus      map[int64]imclient.BotCardStatus
	nextSeq         atomic.Int64
	ackedSeqs       []int64
	postedMessages  []fakeRoomMessage
	a2uiPatches     []fakeA2UIPatch
	a2uiVersions    map[int64]int
	streamFrames    []imclient.EphemeralFrame
	uploadedBlobs   map[string][]byte
	cardCreatedRoom string
	wsConnected     chan struct{}
}

type wsServerConn struct {
	wmu  sync.Mutex
	conn io.ReadWriteCloser
	br   *bufio.Reader
}

func (c *wsServerConn) writeText(b []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	hdr := []byte{0x81}
	n := len(b)
	switch {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n <= 65535:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		hdr = append(hdr, 127)
		hdr = append(hdr, ext[:]...)
	}
	if _, err := c.conn.Write(hdr); err != nil {
		return err
	}
	_, err := c.conn.Write(b)
	return err
}

func newFakeDaemonServer(t *testing.T) *fakeDaemonServer {
	t.Helper()
	f := &fakeDaemonServer{
		t:             t,
		artifacts:     map[string][]byte{"art_img_1": {0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}},
		cardStatus:    make(map[int64]imclient.BotCardStatus),
		a2uiVersions:  make(map[int64]int),
		uploadedBlobs: make(map[string][]byte),
		wsConnected:   make(chan struct{}, 4),
		rooms: []imclient.Room{
			{
				WorkspaceID: "ws_default",
				RoomID:      "room_1",
				Name:        "测试群",
				Members: []imclient.RoomMember{
					{ID: "u_me", Name: "Me", Kind: imclient.ActorHuman, IsAdmin: true},
					{ID: "bot_1", Name: "我的助手", Kind: imclient.ActorBot, OwnerUserID: "u_me"},
				},
			},
		},
	}
	f.nextSeq.Store(100)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/rooms", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		rms := append([]imclient.Room(nil), f.rooms...)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"rooms": rms})
	})
	mux.HandleFunc("POST /v1/bots/{botId}/ack", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ToSeq int64 `json:"to_seq"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		f.ackedSeqs = append(f.ackedSeqs, req.ToSeq)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"acked_seq": req.ToSeq})
	})
	mux.HandleFunc("POST /v1/rooms/{roomId}/events", func(w http.ResponseWriter, r *http.Request) {
		roomID := r.PathValue("roomId")
		var req imclient.PostMessageRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		seq := f.nextSeq.Add(1)
		f.mu.Lock()
		f.postedMessages = append(f.postedMessages, fakeRoomMessage{
			RoomID:  roomID,
			Text:    req.Text,
			Payload: req.Payload,
			A2UI:    req.A2UI,
		})
		if req.A2UI != nil {
			f.a2uiVersions[seq] = 1
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(imclient.PostMessageResponse{
			Events: []imclient.RoomEvent{{RoomID: roomID, Seq: seq, Kind: imclient.EventChatMessage}},
		})
	})
	mux.HandleFunc("PATCH /v1/rooms/{roomId}/events/{seq}/a2ui-data", func(w http.ResponseWriter, r *http.Request) {
		roomID := r.PathValue("roomId")
		seq, _ := strconv.ParseInt(r.PathValue("seq"), 10, 64)
		var req struct {
			WorkspaceID     string         `json:"workspace_id"`
			ExpectedVersion *int           `json:"expected_version"`
			Data            map[string]any `json:"data"`
			Template        map[string]any `json:"template"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		curVer := f.a2uiVersions[seq]
		if curVer == 0 {
			curVer = 1
		}
		if req.ExpectedVersion != nil && *req.ExpectedVersion != curVer {
			f.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "version conflict", "current_version": curVer})
			return
		}
		nextVer := curVer + 1
		f.a2uiVersions[seq] = nextVer
		f.a2uiPatches = append(f.a2uiPatches, fakeA2UIPatch{
			RoomID:          roomID,
			Seq:             seq,
			WorkspaceID:     req.WorkspaceID,
			ExpectedVersion: req.ExpectedVersion,
			Data:            req.Data,
			Template:        req.Template,
		})
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"target_seq":   seq,
			"a2ui_version": nextVer,
			"data":         req.Data,
		})
	})
	mux.HandleFunc("POST /v1/rooms/{roomId}/artifacts", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		id := fmt.Sprintf("art_up_%d", f.nextSeq.Add(1))
		f.mu.Lock()
		f.uploadedBlobs[id] = b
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
	mux.HandleFunc("GET /v1/rooms/{roomId}/artifacts/{artifactId}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("artifactId")
		f.mu.Lock()
		data, ok := f.artifacts[id]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Disposition", `inline; filename="screen.png"`)
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /v1/bots/{botId}/cards", func(w http.ResponseWriter, r *http.Request) {
		var req imclient.CreateCardInput
		_ = json.NewDecoder(r.Body).Decode(&req)
		seq := f.nextSeq.Add(1)
		cardEv := imclient.RoomEvent{
			RoomID: req.RoomID,
			Seq:    seq,
			Kind:   imclient.EventA2UICardCreated,
		}
		f.mu.Lock()
		f.cardCreatedRoom = req.RoomID
		f.cardStatus[seq] = imclient.BotCardStatus{Card: cardEv}
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"event": cardEv})
	})
	mux.HandleFunc("GET /v1/bots/{botId}/cards/{cardSeq}", func(w http.ResponseWriter, r *http.Request) {
		seq, _ := strconv.ParseInt(r.PathValue("cardSeq"), 10, 64)
		f.mu.Lock()
		st := f.cardStatus[seq]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(st)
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
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()
		sc := &wsServerConn{conn: conn, br: rw.Reader}
		f.mu.Lock()
		f.wsConn = sc
		f.mu.Unlock()
		select {
		case f.wsConnected <- struct{}{}:
		default:
		}
		for {
			b0, err := sc.br.ReadByte()
			if err != nil {
				return
			}
			b1, err := sc.br.ReadByte()
			if err != nil {
				return
			}
			op := b0 & 0x0f
			masked := (b1 & 0x80) != 0
			ln := int(b1 & 0x7f)
			if ln == 126 {
				var ext [2]byte
				_, _ = io.ReadFull(sc.br, ext[:])
				ln = int(binary.BigEndian.Uint16(ext[:]))
			}
			var mask [4]byte
			if masked {
				_, _ = io.ReadFull(sc.br, mask[:])
			}
			payload := make([]byte, ln)
			_, _ = io.ReadFull(sc.br, payload)
			if masked {
				for i := range payload {
					payload[i] ^= mask[i%4]
				}
			}
			if op == 0x8 {
				return
			}
			if op == 0x1 {
				var ef imclient.EphemeralFrame
				if json.Unmarshal(payload, &ef) == nil {
					f.mu.Lock()
					f.streamFrames = append(f.streamFrames, ef)
					f.mu.Unlock()
				}
			}
		}
	})

	f.ts = httptest.NewServer(mux)
	t.Cleanup(f.ts.Close)
	return f
}

func (f *fakeDaemonServer) pushDelivery(deliv imclient.BotDelivery) {
	f.mu.Lock()
	ws := f.wsConn
	f.mu.Unlock()
	if ws == nil {
		f.t.Fatalf("wsConn not connected")
	}
	raw, _ := json.Marshal(map[string]any{
		"mode":       "bot",
		"frame_type": "delivery",
		"room_id":    deliv.RoomID,
		"bot_id":     deliv.BotID,
		"payload":    deliv,
	})
	if err := ws.writeText(raw); err != nil {
		f.t.Fatalf("pushDelivery failed: %v", err)
	}
}

func (f *fakeDaemonServer) pushCancel(roomID string, replySeq int64) {
	f.mu.Lock()
	ws := f.wsConn
	f.mu.Unlock()
	raw, _ := json.Marshal(imclient.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "cancel",
		RoomID:        roomID,
		TargetBotID:   "bot_1",
		ReplyToSeq:    &replySeq,
	})
	_ = ws.writeText(raw)
}

type scriptAdapter struct {
	name string
	fn   func(ctx context.Context, req adapter.RunRequest) (adapter.RunResult, error)
}

func (s *scriptAdapter) Name() string { return s.name }
func (s *scriptAdapter) RunTurn(ctx context.Context, req adapter.RunRequest) (adapter.RunResult, error) {
	return s.fn(ctx, req)
}

func TestDaemonSerializationHeartbeatResetAttachmentsDeferredAckAndTaskAPI(t *testing.T) {
	srv := newFakeDaemonServer(t)
	tmp := t.TempDir()
	sessFile := filepath.Join(tmp, "sessions.json")

	var activeInRoom atomic.Int32
	var maxOverlap atomic.Int32
	var cliCalls atomic.Int32
	var seenAttachmentPath string
	var seenTaskRespBody string
	var mu sync.Mutex

	ad := &scriptAdapter{
		name: "codex",
		fn: func(ctx context.Context, req adapter.RunRequest) (adapter.RunResult, error) {
			cur := activeInRoom.Add(1)
			for {
				prev := maxOverlap.Load()
				if cur <= prev || maxOverlap.CompareAndSwap(prev, cur) {
					break
				}
			}
			defer activeInRoom.Add(-1)

			callNum := cliCalls.Add(1)

			// Ensure ACK for current turn has NOT been sent prematurely before CLI finishes.
			srv.mu.Lock()
			acksNow := slices.Clone(srv.ackedSeqs)
			srv.mu.Unlock()

			switch callNum {
			case 1:
				// Verify attachment downloaded locally and passed via ImagePaths.
				if len(req.ImagePaths) != 1 {
					return adapter.RunResult{}, fmt.Errorf("expected 1 downloaded image path, got %v", req.ImagePaths)
				}
				mu.Lock()
				seenAttachmentPath = req.ImagePaths[0]
				mu.Unlock()
				if _, err := os.Stat(req.ImagePaths[0]); err != nil {
					return adapter.RunResult{}, fmt.Errorf("downloaded image missing: %v", err)
				}
				if slices.Contains(acksNow, 1) {
					return adapter.RunResult{}, fmt.Errorf("premature ACK for seq 1 before execution completed")
				}
				// Sleep past multiple heartbeats (HeartbeatInterval=70ms).
				time.Sleep(240 * time.Millisecond)
				return adapter.RunResult{SessionID: "thr_s1", FinalText: "第一轮完成"}, nil

			case 2:
				// Exercise loopback task API with spoofed room_id (must still bind strictly to room_1!).
				taskURL := req.ExtraEnv["OPENIM_TASK_API_URL"]
				taskTok := req.ExtraEnv["OPENIM_TASK_TOKEN"]
				askBody, _ := json.Marshal(map[string]any{
					"room_id":         "room_forbidden_other",
					"title":           "确认操作",
					"text":            "是否继续",
					"timeout_seconds": 10,
				})
				hreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, taskURL+"/task/ask-approval", bytes.NewReader(askBody))
				hreq.Header.Set("Authorization", "Bearer "+taskTok)
				hreq.Header.Set("Content-Type", "application/json")
				hresp, err := http.DefaultClient.Do(hreq)
				if err != nil {
					return adapter.RunResult{}, err
				}
				b, _ := io.ReadAll(hresp.Body)
				_ = hresp.Body.Close()
				mu.Lock()
				seenTaskRespBody = string(b)
				mu.Unlock()

				// Also upload a local file via /task/upload
				upFile := filepath.Join(tmp, "report.txt")
				_ = os.WriteFile(upFile, []byte("report-data"), 0o600)
				upBody, _ := json.Marshal(map[string]any{
					"file_path": upFile,
					"caption":   "测试附件上传",
				})
				ureq, _ := http.NewRequestWithContext(ctx, http.MethodPost, taskURL+"/task/upload", bytes.NewReader(upBody))
				ureq.Header.Set("Authorization", "Bearer "+taskTok)
				ureq.Header.Set("Content-Type", "application/json")
				uresp, err := http.DefaultClient.Do(ureq)
				if err != nil {
					return adapter.RunResult{}, err
				}
				_ = uresp.Body.Close()
				return adapter.RunResult{SessionID: "thr_s1", FinalText: "第二轮审批通过"}, nil

			default:
				// Slow turn meant to be canceled via WS ephemeral.cancel.
				select {
				case <-ctx.Done():
					return adapter.RunResult{}, ctx.Err()
				case <-time.After(5 * time.Second):
					return adapter.RunResult{FinalText: "should not commit"}, nil
				}
			}
		},
	}

	turnDone := make(chan int64, 8)
	d, err := daemon.New(daemon.Config{
		ServerURL:         srv.ts.URL,
		BotID:             "bot_1",
		BotKey:            "oim_bot_test_key",
		Adapter:           ad,
		WorkDir:           tmp,
		SessionFile:       sessFile,
		MaxConcurrency:    2,
		HeartbeatInterval: 70 * time.Millisecond,
		StreamThrottle:    20 * time.Millisecond,
		OnTurnDone: func(_ string, seq int64, _ error) {
			turnDone <- seq
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- d.Run(ctx) }()

	select {
	case <-srv.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon did not connect WS in time")
	}

	// Push 2 same-room messages back-to-back -> must execute strictly serially!
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:   "room_1",
			Seq:      1,
			Kind:     imclient.EventChatMessage,
			ActorID:  "u_me",
			HopCount: 0,
			Payload: map[string]any{
				"text": "@bot_1 看图",
				"attachment": map[string]any{
					"artifact_id": "art_img_1",
					"media_kind":  "image",
					"filename":    "screen.png",
				},
			},
		},
	})
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:   "room_1",
			Seq:      2,
			Kind:     imclient.EventChatMessage,
			ActorID:  "u_me",
			HopCount: 0,
			Payload:  map[string]any{"text": "@bot_1 发起审批"},
		},
	})

	// Wait for turn 1 to finish.
	select {
	case s := <-turnDone:
		if s != 1 {
			t.Fatalf("expected turn 1 first, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for turn 1")
	}

	// Answer turn 2's decision card over WS!
	deadline := time.Now().Add(3 * time.Second)
	var cardSeq int64
	for time.Now().Before(deadline) {
		srv.mu.Lock()
		for seq := range srv.cardStatus {
			cardSeq = seq
		}
		srv.mu.Unlock()
		if cardSeq > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if cardSeq == 0 {
		t.Fatalf("turn 2 did not create decision card via taskapi")
	}
	ansSeq := srv.nextSeq.Add(1)
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:     "room_1",
			Seq:        ansSeq,
			Kind:       imclient.EventA2UICardAnswered,
			ActorID:    "u_me",
			ReplyToSeq: &cardSeq,
			Payload: map[string]any{
				"card_seq":     cardSeq,
				"choice":       0,
				"chosen_label": "批准",
			},
		},
	})

	select {
	case s := <-turnDone:
		if s != 2 {
			t.Fatalf("expected turn 2 second, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for turn 2")
	}

	// Verify per-room serialization, heartbeat frames, deferred ACKs, taskapi room isolation, and attachment cleanup.
	if maxOverlap.Load() != 1 {
		t.Fatalf("expected strict FIFO serialization (maxOverlap=1), got %d", maxOverlap.Load())
	}
	mu.Lock()
	attPath := seenAttachmentPath
	taskResp := seenTaskRespBody
	mu.Unlock()
	if _, err := os.Stat(attPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp downloaded attachment dir to be cleaned up, still exists: %s", attPath)
	}
	if !strings.Contains(taskResp, `"choice":0`) {
		t.Fatalf("expected taskapi ask-approval response with choice=0, got %s", taskResp)
	}

	srv.mu.Lock()
	cardRoom := srv.cardCreatedRoom
	hbCount := len(srv.streamFrames)
	acks := slices.Clone(srv.ackedSeqs)
	srv.mu.Unlock()
	if cardRoom != "room_1" {
		t.Fatalf("taskapi failed room isolation: expected room_1, got %q", cardRoom)
	}
	if hbCount < 3 {
		t.Fatalf("expected >= 3 stream/heartbeat frames across turns, got %d", hbCount)
	}
	if !slices.Contains(acks, 1) || !slices.Contains(acks, 2) {
		t.Fatalf("expected deferred ACKs for seq 1 & 2, got %v", acks)
	}

	// Verify /new clears persisted session without invoking CLI.
	stStore, err := state.NewSessionStore(sessFile)
	if err != nil {
		t.Fatal(err)
	}
	if sess, ok := stStore.Get("bot_1", "room_1"); !ok || sess.SessionID != "thr_s1" {
		t.Fatalf("expected persisted session thr_s1 before /new, got ok=%v sess=%+v", ok, sess)
	}
	callsBeforeReset := cliCalls.Load()
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:  "room_1",
			Seq:     3,
			Kind:    imclient.EventChatMessage,
			ActorID: "u_me",
			Payload: map[string]any{"text": "@我的助手 /new"},
		},
	})
	select {
	case s := <-turnDone:
		if s != 3 {
			t.Fatalf("expected turn 3 reset, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for /new turn")
	}
	if cliCalls.Load() != callsBeforeReset {
		t.Fatalf("/new should not invoke external CLI")
	}
	stStore2, _ := state.NewSessionStore(sessFile)
	if _, ok := stStore2.Get("bot_1", "room_1"); ok {
		t.Fatalf("expected /new to clear persisted session in sessions.json")
	}

	// Verify ephemeral.cancel aborts turn 4 without committing a message.
	srv.mu.Lock()
	msgsBeforeCancel := len(srv.postedMessages)
	srv.mu.Unlock()
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:  "room_1",
			Seq:     4,
			Kind:    imclient.EventChatMessage,
			ActorID: "u_me",
			Payload: map[string]any{"text": "@bot_1 hang forever"},
		},
	})
	// Wait until CLI call 3 starts, then send cancel.
	waitStart := time.Now()
	for cliCalls.Load() < 3 && time.Since(waitStart) < 2*time.Second {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	srv.pushCancel("room_1", 4)
	select {
	case s := <-turnDone:
		if s != 4 {
			t.Fatalf("expected canceled turn 4, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for canceled turn 4")
	}
	srv.mu.Lock()
	msgsAfterCancel := len(srv.postedMessages)
	srv.mu.Unlock()
	if msgsAfterCancel != msgsBeforeCancel {
		t.Fatalf("canceled turn must not commit a chat message")
	}

	cancel()
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon Run did not exit cleanly after cancel")
	}
}

func TestDaemonMultiSkillHandleAllMessagesAndSilentNoReply(t *testing.T) {
	srv := newFakeDaemonServer(t)
	srv.mu.Lock()
	srv.rooms[0].Members = append(srv.rooms[0].Members, imclient.RoomMember{
		ID:   "bot_other",
		Name: "其他机器人",
		Kind: imclient.ActorBot,
	})
	srv.mu.Unlock()

	tmp := t.TempDir()
	skill1 := filepath.Join(tmp, "skill1.md")
	skill2 := filepath.Join(tmp, "skill2.md")
	if err := os.WriteFile(skill1, []byte("# Skill One\nReply with [NO_REPLY] when silent."), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill2, []byte("# Skill Two\nCapture stock notes silently."), 0o600); err != nil {
		t.Fatal(err)
	}
	multiSkill := skill1 + " , , " + skill2

	var mu sync.Mutex
	var seenPrompts []string
	var seenMentionEnv []string
	var callCount atomic.Int32

	ad := &scriptAdapter{
		name: "codex",
		fn: func(ctx context.Context, req adapter.RunRequest) (adapter.RunResult, error) {
			n := callCount.Add(1)
			mu.Lock()
			seenPrompts = append(seenPrompts, req.Prompt)
			seenMentionEnv = append(seenMentionEnv, req.ExtraEnv["OPENIM_IS_MENTIONED"])
			mu.Unlock()

			switch n {
			case 1:
				// Passive non-mentioned turn -> returns [NO_REPLY]
				return adapter.RunResult{FinalText: "  [NO_REPLY] \n"}, nil
			case 2:
				// Passive non-mentioned turn -> returns empty string (silent)
				return adapter.RunResult{FinalText: "   "}, nil
			case 3:
				// Passive non-mentioned turn -> returns real reply text
				return adapter.RunResult{FinalText: "已为你记录这条群聊要点"}, nil
			default:
				// Mentioned turn -> returns [NO_REPLY]
				return adapter.RunResult{FinalText: "[NO_REPLY]"}, nil
			}
		},
	}

	turnDone := make(chan int64, 8)
	d, err := daemon.New(daemon.Config{
		ServerURL:         srv.ts.URL,
		BotID:             "bot_1",
		BotKey:            "oim_bot_test_key",
		Adapter:           ad,
		SkillFile:         multiSkill,
		HandleAllMessages: true,
		WorkDir:           tmp,
		SessionFile:       filepath.Join(tmp, "sessions.json"),
		HeartbeatInterval: 60 * time.Millisecond,
		StreamThrottle:    20 * time.Millisecond,
		DisableTaskAPI:    true,
		OnTurnDone: func(_ string, seq int64, _ error) {
			turnDone <- seq
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- d.Run(ctx) }()

	select {
	case <-srv.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon did not connect WS in time")
	}

	// 1. Self message -> ignored
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       10,
			Kind:      imclient.EventChatMessage,
			ActorID:   "bot_1",
			ActorKind: imclient.ActorBot,
			Payload:   map[string]any{"text": "self echo"},
		},
	})

	// 2. Other bot message (explicit ActorKind=bot) -> skipped & ACKed, never invokes adapter
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       11,
			Kind:      imclient.EventChatMessage,
			ActorID:   "bot_other",
			ActorKind: imclient.ActorBot,
			Payload:   map[string]any{"text": "other bot chatter"},
		},
	})

	// 3. Non-mentioned human message -> handled, returns [NO_REPLY] (silent + ACKed + no stream frame)
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       12,
			Kind:      imclient.EventChatMessage,
			ActorID:   "u_me",
			ActorKind: imclient.ActorHuman,
			Payload:   map[string]any{"text": "今天天气不错"},
		},
	})
	select {
	case s := <-turnDone:
		if s != 12 {
			t.Fatalf("expected seq 12, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for seq 12")
	}

	// 4. Non-mentioned human message -> handled, returns empty text (silent + ACKed + no stream frame)
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       13,
			Kind:      imclient.EventChatMessage,
			ActorID:   "u_me",
			ActorKind: imclient.ActorHuman,
			Payload:   map[string]any{"text": "再聊一句"},
		},
	})
	select {
	case s := <-turnDone:
		if s != 13 {
			t.Fatalf("expected seq 13, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for seq 13")
	}

	// Verify 0 stream frames and 0 posted messages so far!
	srv.mu.Lock()
	streamsBeforeMention := len(srv.streamFrames)
	msgsAfterSilent := len(srv.postedMessages)
	srv.mu.Unlock()
	if streamsBeforeMention != 0 {
		t.Fatalf("expected 0 stream frames for non-mentioned turns, got %d", streamsBeforeMention)
	}
	if msgsAfterSilent != 0 {
		t.Fatalf("expected 0 posted messages after [NO_REPLY] & empty passive turns, got %d", msgsAfterSilent)
	}

	// 5. Non-mentioned human message -> returns real reply text (posts bubble, still no stream frames)
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       14,
			Kind:      imclient.EventChatMessage,
			ActorID:   "u_me",
			ActorKind: imclient.ActorHuman,
			Payload:   map[string]any{"text": "帮记一下明天开会"},
		},
	})
	select {
	case s := <-turnDone:
		if s != 14 {
			t.Fatalf("expected seq 14, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for seq 14")
	}

	// 6. Mentioned human message -> returns [NO_REPLY] (skips posting bubble, still ACKs)
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       15,
			Kind:      imclient.EventChatMessage,
			ActorID:   "u_me",
			ActorKind: imclient.ActorHuman,
			Payload:   map[string]any{"text": "@bot_1 静默处理"},
		},
	})
	select {
	case s := <-turnDone:
		if s != 15 {
			t.Fatalf("expected seq 15, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for seq 15")
	}

	if got := callCount.Load(); got != 4 {
		t.Fatalf("expected exactly 4 adapter calls (seqs 12,13,14,15), got %d", got)
	}

	mu.Lock()
	p0 := seenPrompts[0]
	p3 := seenPrompts[3]
	env0 := seenMentionEnv[0]
	env3 := seenMentionEnv[3]
	mu.Unlock()

	expectedSkillJoined := "# Skill One\nReply with [NO_REPLY] when silent.\n\n---\n\n# Skill Two\nCapture stock notes silently."
	if !strings.Contains(p0, expectedSkillJoined) {
		t.Fatalf("expected joined multi-file skill content in prompt, got:\n%s", p0)
	}
	if !strings.Contains(p0, `is_mentioned="false"`) || env0 != "false" {
		t.Fatalf("expected is_mentioned=\"false\" for seq 12, env=%q prompt:\n%s", env0, p0)
	}
	if !strings.Contains(p3, `is_mentioned="true"`) || env3 != "true" {
		t.Fatalf("expected is_mentioned=\"true\" for seq 15, env=%q prompt:\n%s", env3, p3)
	}

	srv.mu.Lock()
	msgs := slices.Clone(srv.postedMessages)
	acks := slices.Clone(srv.ackedSeqs)
	srv.mu.Unlock()

	if len(msgs) != 1 || msgs[0].Text != "已为你记录这条群聊要点" {
		t.Fatalf("expected exactly 1 posted message (for seq 14), got %+v", msgs)
	}
	for _, wantAck := range []int64{11, 12, 13, 14, 15} {
		if !slices.Contains(acks, wantAck) {
			t.Fatalf("expected ACK for seq %d, got acks=%v", wantAck, acks)
		}
	}

	cancel()
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon Run did not exit cleanly after cancel")
	}
}

func TestDaemonInlineA2UIFenceAndMessageActionHandling(t *testing.T) {
	srv := newFakeDaemonServer(t)
	tmp := t.TempDir()

	var mu sync.Mutex
	var seenPrompts []string
	var seenEventKinds []string
	var patchStatuses []int
	var callCount atomic.Int32

	ad := &scriptAdapter{
		name: "codex",
		fn: func(ctx context.Context, req adapter.RunRequest) (adapter.RunResult, error) {
			n := callCount.Add(1)
			mu.Lock()
			seenPrompts = append(seenPrompts, req.Prompt)
			seenEventKinds = append(seenEventKinds, req.ExtraEnv["OPENIM_EVENT_KIND"])
			mu.Unlock()

			switch n {
			case 1:
				// Mention turn emits prose + openim-a2ui fenced block.
				return adapter.RunResult{
					FinalText: "请使用下方交互卡片：\n```openim-a2ui\n{\"template\":{\"type\":\"Column\",\"children\":[{\"type\":\"Text\",\"text\":\"计数：{{$.count}}\"},{\"type\":\"Button\",\"label\":\"+1\",\"action\":{\"type\":\"bot_action\",\"name\":\"increment\",\"payload\":{\"delta\":1}}}]},\"data\":{\"count\":0}}\n```",
				}, nil
			case 2:
				// a2ui.message_action turn (IsMentioned=false, HandleAllMessages=false):
				// Sleep past heartbeat interval to verify ZERO stream frames are emitted,
				// call taskapi PATCH with spoofed room_id (must lock to room_1), and output [NO_REPLY].
				time.Sleep(110 * time.Millisecond)
				taskURL := req.ExtraEnv["OPENIM_TASK_API_URL"]
				taskTok := req.ExtraEnv["OPENIM_TASK_TOKEN"]

				// First verify 409 Conflict propagates cleanly when expected_version is stale.
				staleBody, _ := json.Marshal(map[string]any{
					"room_id":          "room_forbidden_other",
					"expected_version": 99,
					"data":             map[string]any{"count": 1},
				})
				sreq, _ := http.NewRequestWithContext(ctx, http.MethodPatch, taskURL+"/task/events/101/a2ui-data", bytes.NewReader(staleBody))
				sreq.Header.Set("Authorization", "Bearer "+taskTok)
				sreq.Header.Set("Content-Type", "application/json")
				sresp, err := http.DefaultClient.Do(sreq)
				if err != nil {
					return adapter.RunResult{}, err
				}
				_ = sresp.Body.Close()

				// Now send valid expected_version=1 (still with spoofed room_id).
				okBody, _ := json.Marshal(map[string]any{
					"room_id":          "room_forbidden_other",
					"expected_version": 1,
					"data":             map[string]any{"count": 1},
				})
				preq, _ := http.NewRequestWithContext(ctx, http.MethodPatch, taskURL+"/task/events/101/a2ui-data", bytes.NewReader(okBody))
				preq.Header.Set("Authorization", "Bearer "+taskTok)
				preq.Header.Set("Content-Type", "application/json")
				presp, err := http.DefaultClient.Do(preq)
				if err != nil {
					return adapter.RunResult{}, err
				}
				_ = presp.Body.Close()

				mu.Lock()
				patchStatuses = append(patchStatuses, sresp.StatusCode, presp.StatusCode)
				mu.Unlock()
				return adapter.RunResult{FinalText: "[NO_REPLY]"}, nil
			default:
				// Second click on same target_seq (even with IsMentioned=true):
				// sleep past heartbeat interval and return empty stdout -> must stay silent with 0 stream frames!
				time.Sleep(110 * time.Millisecond)
				return adapter.RunResult{FinalText: ""}, nil
			}
		},
	}

	turnDone := make(chan int64, 8)
	d, err := daemon.New(daemon.Config{
		ServerURL:         srv.ts.URL,
		BotID:             "bot_1",
		BotKey:            "oim_bot_test_key",
		Adapter:           ad,
		HandleAllMessages: false,
		WorkDir:           tmp,
		SessionFile:       filepath.Join(tmp, "sessions.json"),
		HeartbeatInterval: 40 * time.Millisecond,
		StreamThrottle:    15 * time.Millisecond,
		OnTurnDone: func(_ string, seq int64, _ error) {
			turnDone <- seq
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- d.Run(ctx) }()

	select {
	case <-srv.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon did not connect WS in time")
	}

	// 1. Mention turn posts chat.message with text + a2ui (server assigns seq 101).
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:    "room_1",
			Seq:       20,
			Kind:      imclient.EventChatMessage,
			ActorID:   "u_me",
			ActorName: "Me",
			ActorKind: imclient.ActorHuman,
			Payload:   map[string]any{"text": "@bot_1 给我一个计数器卡片"},
		},
	})
	select {
	case s := <-turnDone:
		if s != 20 {
			t.Fatalf("expected turn 20, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for turn 20")
	}

	srv.mu.Lock()
	streamsAfterMention := len(srv.streamFrames)
	msgsAfterMention := slices.Clone(srv.postedMessages)
	srv.mu.Unlock()
	if len(msgsAfterMention) != 1 {
		t.Fatalf("expected 1 posted message, got %+v", msgsAfterMention)
	}
	if msgsAfterMention[0].Text != "请使用下方交互卡片：" {
		t.Fatalf("unexpected prose text: %q", msgsAfterMention[0].Text)
	}
	if msgsAfterMention[0].A2UI == nil {
		t.Fatalf("expected posted message to carry top-level a2ui")
	}
	if tpl, _ := msgsAfterMention[0].A2UI["template"].(map[string]any); tpl["type"] != "Column" {
		t.Fatalf("unexpected posted a2ui template: %+v", msgsAfterMention[0].A2UI)
	}

	// 2. Push a2ui.message_action with IsMentioned=false (and HandleAllMessages=false!).
	targetSeq := int64(101)
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: false,
		IsOwner:     false,
		Event: imclient.RoomEvent{
			RoomID:     "room_1",
			Seq:        21,
			Kind:       imclient.EventA2UIMessageAction,
			ActorID:    "u_alice",
			ActorName:  "Alice",
			ActorKind:  imclient.ActorHuman,
			ReplyToSeq: &targetSeq,
			Payload: map[string]any{
				"target_seq":   101,
				"action":       "increment",
				"a2ui_version": 1,
				"payload":      map[string]any{"delta": 1},
			},
		},
	})
	select {
	case s := <-turnDone:
		if s != 21 {
			t.Fatalf("expected turn 21, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for a2ui.message_action turn 21")
	}

	// 3. Push a second a2ui.message_action on the SAME target_seq=101 using the exact
	// server state-only wire format (Seq=0, IsMentioned=true, action_payload) to confirm
	// DecodeWSMessage does not drop Seq=0 deliveries, repeated clicks are not deduplicated,
	// and live stream frames stay suppressed.
	srv.pushDelivery(imclient.BotDelivery{
		BotID:       "bot_1",
		RoomID:      "room_1",
		IsMentioned: true,
		IsOwner:     true,
		Event: imclient.RoomEvent{
			RoomID:     "room_1",
			Seq:        0,
			Kind:       imclient.EventA2UIMessageAction,
			ActorID:    "u_me",
			ActorName:  "Me",
			ActorKind:  imclient.ActorHuman,
			ReplyToSeq: &targetSeq,
			Payload: map[string]any{
				"target_seq":     101,
				"action":         "increment",
				"a2ui_version":   2,
				"action_payload": map[string]any{"delta": 2},
			},
		},
	})
	select {
	case s := <-turnDone:
		if s != 0 {
			t.Fatalf("expected state-only action turn seq 0, got %d", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for state-only a2ui.message_action turn")
	}

	if got := callCount.Load(); got != 3 {
		t.Fatalf("expected 3 adapter calls (mention + 2 a2ui actions), got %d", got)
	}

	mu.Lock()
	p1 := seenPrompts[1]
	p2 := seenPrompts[2]
	kinds := slices.Clone(seenEventKinds)
	statuses := slices.Clone(patchStatuses)
	mu.Unlock()

	if !strings.Contains(p1, `<open_im_a2ui_action target_seq="101" action="increment" actor_id="u_alice" actor="Alice" a2ui_version="1"`) {
		t.Fatalf("unexpected a2ui action prompt:\n%s", p1)
	}
	if !strings.Contains(p1, `{"delta":1}`) {
		t.Fatalf("a2ui action prompt missing payload JSON:\n%s", p1)
	}
	if !strings.Contains(p2, `<open_im_a2ui_action target_seq="101" action="increment" actor_id="u_me" actor="Me" a2ui_version="2"`) || !strings.Contains(p2, `{"delta":2}`) {
		t.Fatalf("unexpected seq=0 a2ui action prompt:\n%s", p2)
	}
	if kinds[1] != string(imclient.EventA2UIMessageAction) || kinds[2] != string(imclient.EventA2UIMessageAction) {
		t.Fatalf("unexpected OPENIM_EVENT_KIND values: %v", kinds)
	}
	if !slices.Equal(statuses, []int{http.StatusConflict, http.StatusOK}) {
		t.Fatalf("expected taskapi PATCH statuses [409 200], got %v", statuses)
	}

	srv.mu.Lock()
	streamsFinal := len(srv.streamFrames)
	msgsFinal := slices.Clone(srv.postedMessages)
	patches := slices.Clone(srv.a2uiPatches)
	acks := slices.Clone(srv.ackedSeqs)
	srv.mu.Unlock()

	if streamsFinal != streamsAfterMention {
		t.Fatalf("expected 0 stream placeholder frames during a2ui.message_action turns (before=%d after=%d)", streamsAfterMention, streamsFinal)
	}
	if len(msgsFinal) != 1 {
		t.Fatalf("expected no extra chat bubble posted during silent a2ui.message_action turns, got %d messages", len(msgsFinal))
	}
	if len(patches) != 1 || patches[0].RoomID != "room_1" || patches[0].Seq != 101 {
		t.Fatalf("expected 1 room-locked a2ui patch for room_1 seq 101, got %+v", patches)
	}
	if patches[0].ExpectedVersion == nil || *patches[0].ExpectedVersion != 1 {
		t.Fatalf("expected expected_version=1 in patch, got %+v", patches[0].ExpectedVersion)
	}
	for _, wantAck := range []int64{20, 21} {
		if !slices.Contains(acks, wantAck) {
			t.Fatalf("expected ACK for seq %d, got acks=%v", wantAck, acks)
		}
	}

	cancel()
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("daemon Run did not exit cleanly after cancel")
	}
}
