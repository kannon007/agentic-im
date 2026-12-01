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
		f.mu.Lock()
		f.postedMessages = append(f.postedMessages, fakeRoomMessage{
			RoomID:  roomID,
			Text:    req.Text,
			Payload: req.Payload,
		})
		f.mu.Unlock()
		seq := f.nextSeq.Add(1)
		_ = json.NewEncoder(w).Encode(imclient.PostMessageResponse{
			Events: []imclient.RoomEvent{{RoomID: roomID, Seq: seq, Kind: imclient.EventChatMessage}},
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
