package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/bridges/starter-bot/bot"
)

const testBotID = "starter-bot-1"
const testBotKey = "bk_test_starter_key"

type mockWSServerConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
}

func upgradeTestWS(w http.ResponseWriter, r *http.Request) (*mockWSServerConn, error) {
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	hj := w.(http.Hijacker)
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	accept := base64.StdEncoding.EncodeToString(sum[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
	_, _ = rw.WriteString(resp)
	_ = rw.Flush()
	return &mockWSServerConn{conn: conn, br: rw.Reader}, nil
}

func (c *mockWSServerConn) WriteText(payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	header := []byte{0x81}
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(n))
	case n <= 65535:
		header = append(header, 126, byte(n>>8), byte(n))
	default:
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		header = append(header, 127)
		header = append(header, ext[:]...)
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	_, err := c.conn.Write(payload)
	return err
}

func (c *mockWSServerConn) ReadFrame() (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c.br, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode := hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	length := uint64(hdr[1] & 0x7f)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(c.br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(c.br, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(c.br, buf); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := range buf {
			buf[i] ^= mask[i%4]
		}
	}
	return opcode, buf, nil
}

func (c *mockWSServerConn) Close() error {
	return c.conn.Close()
}

type postedMessage struct {
	RoomID         string `json:"room_id"`
	ClientMsgID    string `json:"client_msg_id"`
	ClosesStreamID string `json:"closes_stream_id"`
	HopCount       int    `json:"hop_count"`
	ReplyToSeq     int64  `json:"reply_to_seq"`
	Text           string `json:"text"`
}

type postedEntity struct {
	AppID           string        `json:"app_id"`
	ExpectedVersion int           `json:"expected_version"`
	ClientMsgID     string        `json:"client_msg_id"`
	Entity          bot.AppEntity `json:"entity"`
}

type ackCall struct {
	WorkspaceID string `json:"workspace_id"`
	RoomID      string `json:"room_id"`
	ToSeq       int64  `json:"to_seq"`
}

type postedAppReq struct {
	WorkspaceID string      `json:"workspace_id"`
	Spec        bot.AppSpec `json:"spec"`
	Note        string      `json:"note,omitempty"`
}

type postedCardReq struct {
	WorkspaceID       string   `json:"workspace_id"`
	RoomID            string   `json:"room_id"`
	Title             string   `json:"title"`
	Text              string   `json:"text"`
	Options           []string `json:"options"`
	Recommend         int      `json:"recommend"`
	AllowedResponders []string `json:"allowed_responders,omitempty"`
}

type harnessServer struct {
	srv                *httptest.Server
	mu                 sync.Mutex
	wsConn             *mockWSServerConn
	wsConnected        chan struct{}
	streamFrames       []bot.EphemeralFrame
	streamCh           chan bot.EphemeralFrame
	postedMessages     []postedMessage
	msgCh              chan postedMessage
	postedEntities     []postedEntity
	entityCh           chan postedEntity
	postedProposals    []postedAppReq
	proposeCh          chan postedAppReq
	postedInstalls     []postedAppReq
	installCh          chan postedAppReq
	postedCards        []postedCardReq
	cardCh             chan postedCardReq
	proposeStatusCode  int
	installStatusCode  int
	acks               []ackCall
	ackCh              chan ackCall
	deliveryCalls      []int64
	authFailures       int
	rooms              []bot.Room
	entitiesByApp      map[string][]bot.AppEntity
	conflictOnce       bool
	conflictCreateSeqs map[int64]bool
	createConflictSeen chan int64
	deliveriesPage     map[int64]bot.DeliveriesResponse
}

func newHarnessServer(t *testing.T) *harnessServer {
	t.Helper()
	h := &harnessServer{
		wsConnected:        make(chan struct{}, 4),
		streamCh:           make(chan bot.EphemeralFrame, 64),
		msgCh:              make(chan postedMessage, 16),
		entityCh:           make(chan postedEntity, 16),
		proposeCh:          make(chan postedAppReq, 8),
		installCh:          make(chan postedAppReq, 8),
		cardCh:             make(chan postedCardReq, 8),
		ackCh:              make(chan ackCall, 16),
		entitiesByApp:      make(map[string][]bot.AppEntity),
		conflictCreateSeqs: make(map[int64]bool),
		createConflictSeen: make(chan int64, 8),
		deliveriesPage:     make(map[int64]bot.DeliveriesResponse),
		rooms: []bot.Room{
			{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Name:        "Multi-App Room",
				Apps: map[string]bot.AppSpec{
					"secondhand-board": {
						Runtime:              "declarative",
						AppID:                "secondhand-board",
						Name:                 "闲置清单",
						Version:              1,
						FSM:                  bot.AppFSM{Initial: "在售", States: []string{"在售", "已预订", "已出"}},
						AuthorizedWriterBots: []string{testBotID},
					},
					"camp-split": {
						Runtime:              "declarative",
						AppID:                "camp-split",
						Name:                 "露营 AA 记账",
						Version:              1,
						FSM:                  bot.AppFSM{Initial: "待结算", States: []string{"待结算", "已结清"}},
						AuthorizedWriterBots: []string{testBotID},
					},
					"team-tasks": {
						Runtime:              "declarative",
						AppID:                "team-tasks",
						Name:                 "群待办清单",
						Version:              1,
						FSM:                  bot.AppFSM{Initial: "待处理", States: []string{"待处理", "进行中", "已完成"}},
						AuthorizedWriterBots: []string{testBotID},
					},
					"group-vote": {
						Runtime:              "declarative",
						AppID:                "group-vote",
						Name:                 "群投票",
						Version:              1,
						FSM:                  bot.AppFSM{Initial: "进行中", States: []string{"进行中", "已截止"}},
						AuthorizedWriterBots: []string{testBotID},
					},
					"ext-camp-map": {
						Runtime:              "external_web",
						AppID:                "ext-camp-map",
						Name:                 "营地地图",
						Version:              1,
						AuthorizedWriterBots: []string{testBotID},
					},
					"unauth-app": {
						Runtime:              "declarative",
						AppID:                "unauth-app",
						Name:                 "未授权应用",
						Version:              1,
						AuthorizedWriterBots: []string{"other-bot"},
					},
				},
			},
		},
	}

	mux := http.NewServeMux()
	checkAuth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+testBotKey {
			h.mu.Lock()
			h.authFailures++
			h.mu.Unlock()
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return false
		}
		return true
	}

	mux.HandleFunc("GET /v1/ws", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		conn, err := upgradeTestWS(w, r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		h.wsConn = conn
		h.mu.Unlock()
		h.wsConnected <- struct{}{}

		go func() {
			defer func() { _ = conn.Close() }()
			for {
				op, payload, err := conn.ReadFrame()
				if err != nil {
					return
				}
				if op == 0x8 {
					return
				}
				if op == 0x9 {
					conn.wmu.Lock()
					_, _ = conn.conn.Write([]byte{0x8A, 0x00})
					conn.wmu.Unlock()
					continue
				}
				if op == 0x1 {
					var ef bot.EphemeralFrame
					if err := json.Unmarshal(payload, &ef); err == nil && ef.Plane == "ephemeral" {
						h.mu.Lock()
						h.streamFrames = append(h.streamFrames, ef)
						h.mu.Unlock()
						h.streamCh <- ef
					}
				}
			}
		}()
	})

	mux.HandleFunc("GET /v1/rooms", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		h.mu.Lock()
		rooms := append([]bot.Room(nil), h.rooms...)
		h.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"rooms": rooms})
	})

	mux.HandleFunc("GET /v1/rooms/{roomId}/apps/{appId}/entities", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		appID := r.PathValue("appId")
		h.mu.Lock()
		ents := append([]bot.AppEntity(nil), h.entitiesByApp[appID]...)
		h.mu.Unlock()
		_ = json.NewEncoder(w).Encode(bot.EntitiesResponse{Entities: ents})
	})

	mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/entities", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		appID := r.PathValue("appId")
		var req struct {
			ClientMsgID     string        `json:"client_msg_id"`
			ExpectedVersion int           `json:"expected_version"`
			Entity          bot.AppEntity `json:"entity"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		if h.conflictCreateSeqs[req.Entity.SourceSeq] && req.ExpectedVersion == 0 {
			h.mu.Unlock()
			h.createConflictSeen <- req.Entity.SourceSeq
			http.Error(w, `{"error":"entity version conflict"}`, http.StatusConflict)
			return
		}
		if h.conflictOnce && req.Entity.EntityID == "cs-5" && req.ExpectedVersion == 1 {
			h.conflictOnce = false
			// Bump stored version so retry succeeds.
			for i := range h.entitiesByApp[appID] {
				if h.entitiesByApp[appID][i].EntityID == req.Entity.EntityID {
					h.entitiesByApp[appID][i].Version++
				}
			}
			h.mu.Unlock()
			http.Error(w, `{"error":"entity version conflict"}`, http.StatusConflict)
			return
		}
		pe := postedEntity{
			AppID:           appID,
			ExpectedVersion: req.ExpectedVersion,
			ClientMsgID:     req.ClientMsgID,
			Entity:          req.Entity,
		}
		h.postedEntities = append(h.postedEntities, pe)
		h.mu.Unlock()
		h.entityCh <- pe
		_ = json.NewEncoder(w).Encode(map[string]any{"entity": req.Entity})
	})

	mux.HandleFunc("POST /v1/rooms/{roomId}/events", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		roomID := r.PathValue("roomId")
		var req postedMessage
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req.RoomID = roomID
		h.mu.Lock()
		h.postedMessages = append(h.postedMessages, req)
		h.mu.Unlock()
		h.msgCh <- req
		_ = json.NewEncoder(w).Encode(map[string]any{"events": []any{}})
	})

	mux.HandleFunc("GET /v1/bots/{botId}/deliveries", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		afterSeq, _ := strconv.ParseInt(r.URL.Query().Get("after_seq"), 10, 64)
		h.mu.Lock()
		h.deliveryCalls = append(h.deliveryCalls, afterSeq)
		resp, ok := h.deliveriesPage[afterSeq]
		h.mu.Unlock()
		if !ok {
			resp = bot.DeliveriesResponse{}
		}
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("POST /v1/bots/{botId}/ack", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		var req ackCall
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		h.acks = append(h.acks, req)
		h.mu.Unlock()
		h.ackCh <- req
		_ = json.NewEncoder(w).Encode(map[string]any{"acked_seq": req.ToSeq})
	})

	mux.HandleFunc("POST /v1/rooms/{roomId}/apps/propose", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		var req postedAppReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		code := h.proposeStatusCode
		h.postedProposals = append(h.postedProposals, req)
		h.mu.Unlock()
		h.proposeCh <- req
		if code != 0 && code != http.StatusOK && code != http.StatusCreated {
			http.Error(w, `{"error":"propose error"}`, code)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"event": map[string]any{"seq": 900}})
	})

	mux.HandleFunc("POST /v1/rooms/{roomId}/apps", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		roomID := r.PathValue("roomId")
		var req postedAppReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		code := h.installStatusCode
		h.postedInstalls = append(h.postedInstalls, req)
		if code == 0 || code == http.StatusOK || code == http.StatusCreated {
			for i := range h.rooms {
				if h.rooms[i].RoomID == roomID {
					if h.rooms[i].Apps == nil {
						h.rooms[i].Apps = make(map[string]bot.AppSpec)
					}
					h.rooms[i].Apps[req.Spec.AppID] = req.Spec
				}
			}
		}
		h.mu.Unlock()
		h.installCh <- req
		if code != 0 && code != http.StatusOK && code != http.StatusCreated {
			http.Error(w, `{"error":"install error"}`, code)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"spec": req.Spec})
	})

	mux.HandleFunc("POST /v1/bots/{botId}/cards", func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		var req postedCardReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		h.mu.Lock()
		h.postedCards = append(h.postedCards, req)
		h.mu.Unlock()
		h.cardCh <- req
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"event": map[string]any{"seq": 901}})
	})

	h.srv = httptest.NewServer(mux)
	t.Cleanup(h.srv.Close)
	return h
}

func (h *harnessServer) pushWSJSON(t *testing.T, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal ws frame: %v", err)
	}
	h.mu.Lock()
	conn := h.wsConn
	h.mu.Unlock()
	if conn == nil {
		t.Fatalf("wsConn is nil")
	}
	if err := conn.WriteText(raw); err != nil {
		t.Fatalf("write ws frame: %v", err)
	}
}

func startTestRunner(t *testing.T, srvURL string, chunkDelay time.Duration) (*bot.Runner, context.CancelFunc) {
	t.Helper()
	r, err := bot.NewRunner(bot.Config{
		ServerURL:        srvURL,
		BotID:            testBotID,
		BotKey:           testBotKey,
		WorkspaceID:      "ws_default",
		StreamChunkDelay: chunkDelay,
		ReconnectDelay:   50 * time.Millisecond,
		AckLimit:         50,
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- r.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Errorf("runner did not exit cleanly")
		}
	})
	return r, cancel
}

func TestStarterBotMentionStreamingAndClosesStreamID(t *testing.T) {
	h := newHarnessServer(t)
	_, _ = startTestRunner(t, h.srv.URL, 15*time.Millisecond)

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	h.pushWSJSON(t, map[string]any{
		"mode":          "bot",
		"frame_type":    "delivery",
		"owner_user_id": "u_me",
		"room_id":       "room_multi",
		"bot_id":        testBotID,
		"is_mentioned":  true,
		"is_owner":      false,
		"hop_count":     2,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: true,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         10,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   bot.ActorHuman,
				HopCount:    2,
				Payload:     map[string]any{"text": "@starter-bot-1 帮我确认下群应用状态"},
			},
		},
	})

	var msg postedMessage
	select {
	case msg = <-h.msgCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for committed chat.message")
	}

	if msg.ClosesStreamID == "" {
		t.Fatal("expected non-empty closes_stream_id")
	}
	if msg.HopCount != 3 {
		t.Fatalf("expected hop_count=3 (event.HopCount+1), got %d", msg.HopCount)
	}
	if msg.ReplyToSeq != 10 {
		t.Fatalf("expected reply_to_seq=10, got %d", msg.ReplyToSeq)
	}
	if msg.ClientMsgID == "" {
		t.Fatal("expected non-empty client_msg_id")
	}

	// Verify stream frames preceded commit with matching stream_id.
	h.mu.Lock()
	frames := append([]bot.EphemeralFrame(nil), h.streamFrames...)
	authFailures := h.authFailures
	h.mu.Unlock()

	if authFailures != 0 {
		t.Fatalf("unexpected auth failures: %d", authFailures)
	}
	if len(frames) < 2 {
		t.Fatalf("expected >= 2 stream frames, got %d", len(frames))
	}
	for _, f := range frames {
		if f.Plane != "ephemeral" || f.EphemeralKind != "stream" {
			t.Fatalf("unexpected ephemeral frame: %+v", f)
		}
		if f.StreamID != msg.ClosesStreamID {
			t.Fatalf("stream_id mismatch: frame=%q commit=%q", f.StreamID, msg.ClosesStreamID)
		}
	}

	select {
	case ack := <-h.ackCh:
		if ack.RoomID != "room_multi" || ack.ToSeq != 10 {
			t.Fatalf("unexpected ack: %+v", ack)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ack")
	}
}

func TestStarterBotCancelAbortsStreamWithoutCommit(t *testing.T) {
	h := newHarnessServer(t)
	_, _ = startTestRunner(t, h.srv.URL, 60*time.Millisecond)

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	h.pushWSJSON(t, map[string]any{
		"mode":          "bot",
		"frame_type":    "delivery",
		"owner_user_id": "u_me",
		"room_id":       "room_multi",
		"bot_id":        testBotID,
		"is_mentioned":  true,
		"hop_count":     0,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: true,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         11,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_me",
				ActorName:   "我",
				ActorKind:   bot.ActorHuman,
				HopCount:    0,
				Payload:     map[string]any{"text": "@starter-bot-1 生成一份较长的回复"},
			},
		},
	})

	// Wait for first stream chunk, then immediately send cancel ephemeral frame.
	var first bot.EphemeralFrame
	select {
	case first = <-h.streamCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first stream frame")
	}

	h.pushWSJSON(t, bot.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "cancel",
		RoomID:        "room_multi",
		ActorID:       "u_me",
		StreamID:      first.StreamID,
		TargetBotID:   testBotID,
	})

	// Ensure no message is committed after cancel.
	select {
	case m := <-h.msgCh:
		t.Fatalf("expected cancel to abort commit, but got message: %+v", m)
	case <-time.After(350 * time.Millisecond):
	}
}

func TestStarterBotAllMessagesMultiAppWritebackAndCASRetry(t *testing.T) {
	h := newHarnessServer(t)
	h.entitiesByApp["camp-split"] = []bot.AppEntity{
		{
			EntityID:    "cs-5",
			AppID:       "camp-split",
			CreatorID:   "u_alice",
			CreatorName: "Alice",
			Status:      "待结算",
			Fields:      map[string]any{"title": "露营食材垫付", "amount_cny": "¥240", "payer": "Alice", "status": "待结算"},
			SourceSeq:   5,
			Version:     1,
		},
	}
	h.conflictOnce = true

	_, _ = startTestRunner(t, h.srv.URL, 10*time.Millisecond)

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	samples := []struct {
		seq     int64
		text    string
		wantApp string
	}{
		{20, "出九五新 HHKB 双模静音版 1350元 箱说全", "secondhand-board"},
		{21, "露营木炭和矿泉水我垫付了 120元 大家AA", "camp-split"},
		{22, "刚刚测试发现弱网重连登录态偶尔超时，大家记得今天排查跟进", "team-tasks"},
		{23, "周六去露营还是去徒步？大家投票选哪个", "group-vote"},
		{24, "露营食材 AA 已结清 cs-5", "camp-split"},
	}

	for _, s := range samples {
		h.pushWSJSON(t, map[string]any{
			"mode":          "bot",
			"frame_type":    "delivery",
			"owner_user_id": "u_me",
			"room_id":       "room_multi",
			"bot_id":        testBotID,
			"is_mentioned":  false,
			"hop_count":     0,
			"payload": bot.BotDelivery{
				BotID:       testBotID,
				RoomID:      "room_multi",
				IsMentioned: false,
				Event: bot.RoomEvent{
					WorkspaceID: "ws_default",
					RoomID:      "room_multi",
					Seq:         s.seq,
					Kind:        bot.EventChatMessage,
					ActorID:     "u_alice",
					ActorName:   "Alice",
					ActorKind:   bot.ActorHuman,
					HopCount:    0,
					Payload:     map[string]any{"text": s.text},
				},
			},
		})
	}

	gotApps := make([]string, 0, len(samples))
	var casUpdate postedEntity
	for range samples {
		select {
		case pe := <-h.entityCh:
			gotApps = append(gotApps, pe.AppID)
			if pe.Entity.EntityID == "cs-5" {
				casUpdate = pe
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for entity writebacks; got %v", gotApps)
		}
	}

	for i, s := range samples {
		if gotApps[i] != s.wantApp {
			t.Fatalf("sample %d: want app=%s got=%s", i, s.wantApp, gotApps[i])
		}
	}
	if casUpdate.Entity.Status != "已结清" || casUpdate.ExpectedVersion != 2 {
		t.Fatalf("expected CAS retry to succeed at version=2 with 已结清, got %+v", casUpdate)
	}

	// Each successful writeback emits a concise quoted confirmation reply (reply_to_seq).
	gotReplies := make(map[int64]postedMessage, len(samples))
	for range samples {
		select {
		case m := <-h.msgCh:
			if m.ReplyToSeq == 0 || m.HopCount != 1 || m.Text == "" {
				t.Fatalf("expected quoted confirmation reply with reply_to_seq and hop_count=1, got %+v", m)
			}
			if m.ClosesStreamID != "" {
				t.Fatalf("expected non-streamed quoted reply for passive writeback, got closes_stream_id=%q", m.ClosesStreamID)
			}
			gotReplies[m.ReplyToSeq] = m
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for quoted confirmation replies; got %d/%d", len(gotReplies), len(samples))
		}
	}
	for _, s := range samples {
		if _, ok := gotReplies[s.seq]; !ok {
			t.Fatalf("expected quoted confirmation reply for seq=%d (app=%s)", s.seq, s.wantApp)
		}
	}

	// Casual chatter with is_mentioned=false and no app match must stay completely silent.
	h.pushWSJSON(t, map[string]any{
		"mode":          "bot",
		"frame_type":    "delivery",
		"owner_user_id": "u_me",
		"room_id":       "room_multi",
		"bot_id":        testBotID,
		"is_mentioned":  false,
		"hop_count":     0,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: false,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         25,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   bot.ActorHuman,
				HopCount:    0,
				Payload:     map[string]any{"text": "哈哈哈周末天气真不错"},
			},
		},
	})
	select {
	case m := <-h.msgCh:
		t.Fatalf("did not expect chat reply for casual chatter, got %+v", m)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestStarterBotBacklogNoticeSelectiveMentionsAndAck(t *testing.T) {
	h := newHarnessServer(t)
	// Configure targeted paginated deliveries starting around mentioned_seqs [35, 98].
	// Notice page 1 includes seq 35 (mentioned) and seq 36 (unmentioned chatter).
	// Page 2 includes seq 98 (mentioned) and seq 99 (unmentioned chatter).
	h.deliveriesPage[34] = bot.DeliveriesResponse{
		Deliveries: []bot.BotDelivery{
			{
				BotID:       testBotID,
				RoomID:      "room_multi",
				IsMentioned: true,
				Event: bot.RoomEvent{
					WorkspaceID: "ws_default",
					RoomID:      "room_multi",
					Seq:         35,
					Kind:        bot.EventChatMessage,
					ActorID:     "u_alice",
					ActorName:   "Alice",
					ActorKind:   bot.ActorHuman,
					Payload:     map[string]any{"text": "@starter-bot-1 离线期间第一条艾特"},
				},
			},
			{
				BotID:       testBotID,
				RoomID:      "room_multi",
				IsMentioned: false,
				Event: bot.RoomEvent{
					WorkspaceID: "ws_default",
					RoomID:      "room_multi",
					Seq:         36,
					Kind:        bot.EventChatMessage,
					ActorID:     "u_alice",
					ActorName:   "Alice",
					ActorKind:   bot.ActorHuman,
					Payload:     map[string]any{"text": "普通闲聊，不需要回复也不该写待办"},
				},
			},
		},
		NextSeq: 60,
		HasMore: true,
	}
	h.deliveriesPage[60] = bot.DeliveriesResponse{
		Deliveries: []bot.BotDelivery{
			{
				BotID:       testBotID,
				RoomID:      "room_multi",
				IsMentioned: true,
				Event: bot.RoomEvent{
					WorkspaceID: "ws_default",
					RoomID:      "room_multi",
					Seq:         98,
					Kind:        bot.EventChatMessage,
					ActorID:     "u_me",
					ActorName:   "我",
					ActorKind:   bot.ActorHuman,
					Payload:     map[string]any{"text": "@starter-bot-1 离线期间第二条艾特"},
				},
			},
		},
		NextSeq: 98,
		HasMore: false,
	}

	_, _ = startTestRunner(t, h.srv.URL, 5*time.Millisecond)

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	h.pushWSJSON(t, map[string]any{
		"mode":          "bot",
		"frame_type":    "backlog_notice",
		"owner_user_id": "u_me",
		"room_id":       "room_multi",
		"bot_id":        testBotID,
		"hop_count":     0,
		"payload": bot.BacklogNotice{
			BotID:         testBotID,
			RoomID:        "room_multi",
			FromSeq:       1,
			ToSeq:         120,
			TotalMissed:   120,
			MentionedSeqs: []int64{35, 98},
		},
	})

	var replied []int64
	for len(replied) < 2 {
		select {
		case msg := <-h.msgCh:
			replied = append(replied, msg.ReplyToSeq)
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for backlog mention replies, got=%v", replied)
		}
	}

	select {
	case ack := <-h.ackCh:
		if ack.RoomID != "room_multi" || ack.ToSeq != 120 {
			t.Fatalf("expected ack to_seq=120, got %+v", ack)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for backlog ack")
	}

	h.mu.Lock()
	calls := append([]int64(nil), h.deliveryCalls...)
	h.mu.Unlock()
	if len(calls) != 2 || calls[0] != 34 || calls[1] != 60 {
		t.Fatalf("expected targeted delivery pagination after_seq=[34, 60] avoiding seq 0 replay, got %v", calls)
	}
}

func TestStarterBotOwnerGateTwoPhaseDeliveryAndLateAppMount(t *testing.T) {
	h := newHarnessServer(t)
	savedApps := h.rooms[0].Apps
	h.rooms[0].Apps = map[string]bot.AppSpec{}

	_, _ = startTestRunner(t, h.srv.URL, 10*time.Millisecond)

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	// 1) Pending Owner-Gate in an all_messages room: server delivers IsMentioned=false first.
	h.pushWSJSON(t, map[string]any{
		"mode":          "bot",
		"frame_type":    "delivery",
		"owner_user_id": "u_me",
		"room_id":       "room_multi",
		"bot_id":        testBotID,
		"is_mentioned":  false,
		"hop_count":     0,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: false,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         50,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   bot.ActorHuman,
				HopCount:    0,
				Payload:     map[string]any{"text": "@starter-bot-1 帮我处理一下待审批任务"},
			},
		},
	})

	// Confirm no reply is emitted while IsMentioned=false.
	select {
	case m := <-h.msgCh:
		t.Fatalf("did not expect reply before Owner-Gate approval, got %+v", m)
	case <-time.After(80 * time.Millisecond):
	}

	// 2) Mount apps after WS connect and wait past stale room cache window (500ms).
	h.mu.Lock()
	h.rooms[0].Apps = savedApps
	h.mu.Unlock()
	time.Sleep(550 * time.Millisecond)

	h.pushWSJSON(t, map[string]any{
		"mode":         "bot",
		"frame_type":   "delivery",
		"room_id":      "room_multi",
		"bot_id":       testBotID,
		"is_mentioned": false,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: false,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         51,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   bot.ActorHuman,
				Payload:     map[string]any{"text": "出九五新微单相机 2000元"},
			},
		},
	})

	select {
	case pe := <-h.entityCh:
		if pe.AppID != "secondhand-board" {
			t.Fatalf("expected late-mounted secondhand-board writeback, got %s", pe.AppID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for late-mounted app writeback")
	}
	select {
	case m := <-h.msgCh:
		if m.ReplyToSeq != 51 || m.HopCount != 1 || m.Text == "" {
			t.Fatalf("expected quoted confirmation reply for seq=51, got %+v", m)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for late-mounted app confirmation reply")
	}

	// 3) Owner approves Owner-Gate -> server delivers IsMentioned=true for seq=50.
	h.pushWSJSON(t, map[string]any{
		"mode":          "bot",
		"frame_type":    "delivery",
		"owner_user_id": "u_me",
		"room_id":       "room_multi",
		"bot_id":        testBotID,
		"is_mentioned":  true,
		"hop_count":     1,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: true,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         50,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   bot.ActorHuman,
				HopCount:    0,
				Payload:     map[string]any{"text": "@starter-bot-1 帮我处理一下待审批任务"},
			},
		},
	})

	select {
	case msg := <-h.msgCh:
		if msg.ReplyToSeq != 50 || msg.ClosesStreamID == "" {
			t.Fatalf("expected approved reply to seq=50 with closes_stream_id, got %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for approved Owner-Gate reply")
	}
}

func TestStarterBotProposeAndManageApps(t *testing.T) {
	h := newHarnessServer(t)
	h.rooms[0].Members = []bot.RoomMember{
		{ID: "u_admin", Name: "Admin", Kind: bot.ActorHuman, IsAdmin: true},
		{ID: "u_member", Name: "Member", Kind: bot.ActorHuman, IsAdmin: false},
		{ID: testBotID, Name: "Starter", Kind: bot.ActorBot, OwnerUserID: "u_admin", AppCapability: "propose"},
	}

	_, _ = startTestRunner(t, h.srv.URL, 5*time.Millisecond)
	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	pushMention := func(seq int64, actorID, actorName, text string) {
		h.pushWSJSON(t, map[string]any{
			"mode":         "bot",
			"frame_type":   "delivery",
			"room_id":      "room_multi",
			"bot_id":       testBotID,
			"is_mentioned": true,
			"payload": bot.BotDelivery{
				BotID:       testBotID,
				RoomID:      "room_multi",
				IsMentioned: true,
				IsOwner:     actorID == "u_admin",
				Event: bot.RoomEvent{
					WorkspaceID: "ws_default",
					RoomID:      "room_multi",
					Seq:         seq,
					Kind:        bot.EventChatMessage,
					ActorID:     actorID,
					ActorName:   actorName,
					ActorKind:   bot.ActorHuman,
					Payload:     map[string]any{"text": text},
				},
			},
		})
	}

	// 1) Propose -> 201 OK with custom declarative AppSpec
	pushMention(101, "u_admin", "Admin", "@starter-bot-1 提议应用 活动报名表")
	select {
	case prop := <-h.proposeCh:
		if !strings.HasPrefix(prop.Spec.AppID, "custom-") || prop.Spec.Name != "活动报名表" || prop.Spec.EntityName != "活动报名表" {
			t.Fatalf("unexpected proposed spec: %+v", prop.Spec)
		}
		if len(prop.Spec.FSM.States) != 3 || prop.Spec.FSM.Initial != "待确认" {
			t.Fatalf("unexpected FSM in proposed spec: %+v", prop.Spec.FSM)
		}
		if len(prop.Spec.AuthorizedWriterBots) != 1 || prop.Spec.AuthorizedWriterBots[0] != testBotID ||
			len(prop.Spec.MaintainerBots) != 1 || prop.Spec.MaintainerBots[0] != testBotID {
			t.Fatalf("expected botID in writer & maintainer bots: %+v", prop.Spec)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /apps/propose")
	}
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "已提交群应用「活动报名表」") {
			t.Fatalf("unexpected propose reply: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for propose confirmation reply")
	}

	// 2) Cooldown 429 handling -> clear explanation reply
	h.mu.Lock()
	h.proposeStatusCode = http.StatusTooManyRequests
	h.mu.Unlock()
	pushMention(102, "u_admin", "Admin", "@starter-bot-1 提议应用 值班表")
	select {
	case <-h.proposeCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for 2nd propose call")
	}
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "24 小时冷却") {
			t.Fatalf("expected 429 cooldown reply, got: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cooldown reply")
	}

	// 3) Create app while capability is still "propose" -> denied locally without calling POST /apps
	pushMention(103, "u_admin", "Admin", "@starter-bot-1 创建应用 直装清单")
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "缺少 manage 权限") {
			t.Fatalf("expected missing manage permission reply, got: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for missing manage permission reply")
	}

	// 4) Upgrade capability to "manage" -> direct install -> 201 OK
	h.mu.Lock()
	h.rooms[0].Members[2].AppCapability = "manage"
	h.mu.Unlock()
	pushMention(104, "u_admin", "Admin", "@starter-bot-1 创建应用 直装清单")
	select {
	case inst := <-h.installCh:
		if inst.Spec.Name != "直装清单" || !strings.HasPrefix(inst.Spec.AppID, "custom-") {
			t.Fatalf("unexpected installed spec: %+v", inst.Spec)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /apps")
	}
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "已创建并挂载群应用「直装清单」") {
			t.Fatalf("unexpected create app reply: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for create app reply")
	}

	// 5) Non-admin / non-owner trigger -> rejected with 403 explanation
	pushMention(105, "u_member", "Member", "@starter-bot-1 提议应用 越权应用")
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "403") {
			t.Fatalf("expected 403 explanation for non-admin, got: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for non-admin rejection reply")
	}
}

func TestStarterBotExternalAskCardAndSlowCancel(t *testing.T) {
	h := newHarnessServer(t)
	runner, err := bot.NewRunner(bot.Config{
		ServerURL:            h.srv.URL,
		BotID:                testBotID,
		BotKey:               testBotKey,
		WorkspaceID:          "ws_default",
		StreamChunkDelay:     10 * time.Millisecond,
		SlowStreamChunkDelay: 250 * time.Millisecond,
		ReconnectDelay:       50 * time.Millisecond,
		AckLimit:             50,
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = runner.Run(ctx) }()

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	// 1) External Bot Interactive Card (@bot 发起确认卡 <标题>)
	h.pushWSJSON(t, map[string]any{
		"mode":         "bot",
		"frame_type":   "delivery",
		"room_id":      "room_multi",
		"bot_id":       testBotID,
		"is_mentioned": true,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: true,
			IsOwner:     true,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         201,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_me",
				ActorName:   "我",
				ActorKind:   bot.ActorHuman,
				Payload:     map[string]any{"text": "@starter-bot-1 发起确认卡 发布生产版本"},
			},
		},
	})

	select {
	case card := <-h.cardCh:
		if card.RoomID != "room_multi" || card.WorkspaceID != "ws_default" || card.Title != "发布生产版本" {
			t.Fatalf("unexpected card request: %+v", card)
		}
		if len(card.Options) != 2 || card.Options[0] != "确认执行" || card.Options[1] != "暂不处理" || card.Recommend != 0 {
			t.Fatalf("unexpected card options/recommend: %+v", card)
		}
		if len(card.AllowedResponders) != 0 {
			t.Fatalf("expected allowed_responders omitted so server defaults, got %v", card.AllowedResponders)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /v1/bots/{id}/cards")
	}
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "发布生产版本") {
			t.Fatalf("unexpected ask card confirmation message: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ask card reply")
	}

	// Drain any previous stream frames before slow streaming test
	for len(h.streamCh) > 0 {
		<-h.streamCh
	}

	// 2) Slow Streaming Mode (@bot 慢速流式 <文本>) -> cancel mid-stream aborts commit
	h.pushWSJSON(t, map[string]any{
		"mode":         "bot",
		"frame_type":   "delivery",
		"room_id":      "room_multi",
		"bot_id":       testBotID,
		"is_mentioned": true,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: true,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         202,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_me",
				ActorName:   "我",
				ActorKind:   bot.ActorHuman,
				Payload:     map[string]any{"text": "@starter-bot-1 慢速流式 验证停止按钮"},
			},
		},
	})

	var firstSlow bot.EphemeralFrame
	select {
	case firstSlow = <-h.streamCh:
		if total, _ := firstSlow.Payload["total"].(float64); total != 10 {
			t.Fatalf("expected slow stream total=10 chunks, got %v", firstSlow.Payload["total"])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first slow stream chunk")
	}

	h.pushWSJSON(t, bot.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "cancel",
		RoomID:        "room_multi",
		ActorID:       "u_me",
		StreamID:      firstSlow.StreamID,
		TargetBotID:   testBotID,
	})

	select {
	case m := <-h.msgCh:
		t.Fatalf("expected slow stream cancel to abort commit, got: %+v", m)
	case <-time.After(600 * time.Millisecond):
	}
}

func TestStarterBotIgnoreCreateEntityConflict409(t *testing.T) {
	h := newHarnessServer(t)
	h.conflictCreateSeqs[301] = true

	var logBuf bytes.Buffer
	var logMu sync.Mutex
	logger := log.New(&lockedWriter{mu: &logMu, buf: &logBuf}, "", 0)

	runner, err := bot.NewRunner(bot.Config{
		ServerURL:        h.srv.URL,
		BotID:            testBotID,
		BotKey:           testBotKey,
		WorkspaceID:      "ws_default",
		StreamChunkDelay: 10 * time.Millisecond,
		ReconnectDelay:   50 * time.Millisecond,
		AckLimit:         50,
		Logger:           logger,
	})
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = runner.Run(ctx) }()

	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	h.pushWSJSON(t, map[string]any{
		"mode":         "bot",
		"frame_type":   "delivery",
		"room_id":      "room_multi",
		"bot_id":       testBotID,
		"is_mentioned": false,
		"payload": bot.BotDelivery{
			BotID:       testBotID,
			RoomID:      "room_multi",
			IsMentioned: false,
			Event: bot.RoomEvent{
				WorkspaceID: "ws_default",
				RoomID:      "room_multi",
				Seq:         301,
				Kind:        bot.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   bot.ActorHuman,
				Payload:     map[string]any{"text": "测试发现有个待办需要排查跟进"},
			},
		},
	})

	select {
	case seq := <-h.createConflictSeen:
		if seq != 301 {
			t.Fatalf("expected conflict on seq=301, got %d", seq)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for create entity 409 conflict")
	}

	// Wait for ack to confirm dispatch finished, then verify no error logged or retries attempted.
	select {
	case ack := <-h.ackCh:
		if ack.ToSeq != 301 {
			t.Fatalf("unexpected ack: %+v", ack)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ack")
	}

	logMu.Lock()
	logs := logBuf.String()
	logMu.Unlock()
	if strings.Contains(logs, "writeback failed") || strings.Contains(logs, "retry failed") {
		t.Fatalf("expected clean ignore on ExpectedVersion=0 409 without error log, got logs: %s", logs)
	}
}

func TestStarterBotSpacedDisplayNameMentions(t *testing.T) {
	targets := []string{"我的 Mac", "我的 Mac 助手", "mac-assistant", testBotID}

	// 1) Direct ParseMentionCommand / StripBotMentionPrefixes parity with @mac-assistant
	cases := []struct {
		name     string
		input    string
		baseline string
		wantKind bot.MentionCommandKind
		wantArg  string
	}{
		{
			name:     "propose_app_spaced_display_name",
			input:    "@我的 Mac 助手 提议应用 活动报名表",
			baseline: "@mac-assistant 提议应用 活动报名表",
			wantKind: bot.CmdProposeApp,
			wantArg:  "活动报名表",
		},
		{
			name:     "create_app_spaced_display_name",
			input:    "@我的 Mac 助手 创建应用 故障追踪",
			baseline: "@mac-assistant 创建应用 故障追踪",
			wantKind: bot.CmdCreateApp,
			wantArg:  "故障追踪",
		},
		{
			name:     "ask_card_spaced_display_name",
			input:    "@我的 Mac 助手 发起确认卡 发布生产版本",
			baseline: "@mac-assistant 发起确认卡 发布生产版本",
			wantKind: bot.CmdAskCard,
			wantArg:  "发布生产版本",
		},
		{
			name:     "slow_stream_spaced_display_name",
			input:    "@我的 Mac 助手 慢速流式 验证停止按钮",
			baseline: "@mac-assistant 慢速流式 验证停止按钮",
			wantKind: bot.CmdSlowStream,
			wantArg:  "验证停止按钮",
		},
		{
			name:     "case_insensitive_spaced_display_name",
			input:    "@我的 mac 助手 提议应用 活动报名表",
			baseline: "@mac-assistant 提议应用 活动报名表",
			wantKind: bot.CmdProposeApp,
			wantArg:  "活动报名表",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := bot.ParseMentionCommand(tc.input, targets...)
			base := bot.ParseMentionCommand(tc.baseline, targets...)
			if got != base {
				t.Fatalf("ParseMentionCommand(%q) = %+v, want parity with %q (%+v)", tc.input, got, tc.baseline, base)
			}
			if got.Kind != tc.wantKind || got.Arg != tc.wantArg {
				t.Fatalf("ParseMentionCommand(%q) = %+v, want {Kind:%q Arg:%q}", tc.input, got, tc.wantKind, tc.wantArg)
			}
		})
	}

	// Boundary & general BuildMentionReply check
	if stripped := bot.StripBotMentionPrefixes("@AliceBob 帮我看看", []string{"Alice"}); stripped != "帮我看看" {
		t.Fatalf("expected @AliceBob fallback strip, got %q", stripped)
	}
	if stripped := bot.StripBotMentionPrefixes("@我的 MacPro 帮我看看", []string{"我的 Mac"}); stripped != "MacPro 帮我看看" {
		t.Fatalf("expected boundary protection on @我的 MacPro, got %q", stripped)
	}
	replySpaced := bot.BuildMentionReply("Alice", "@我的 Mac 助手 帮我总结下进展", nil, targets...)
	replyID := bot.BuildMentionReply("Alice", "@mac-assistant 帮我总结下进展", nil, targets...)
	if replySpaced != replyID || strings.Contains(replySpaced, "Mac 助手") {
		t.Fatalf("expected BuildMentionReply parity and stripped bot name, got spaced=%q id=%q", replySpaced, replyID)
	}

	// 2) End-to-end Runner flow with spaced Bot Name in room.Members
	h := newHarnessServer(t)
	h.rooms[0].Members = []bot.RoomMember{
		{ID: "u_admin", Name: "Admin", Kind: bot.ActorHuman, IsAdmin: true},
		{ID: testBotID, Name: "我的 Mac 助手", Kind: bot.ActorBot, OwnerUserID: "u_admin", AppCapability: "manage"},
	}

	_, _ = startTestRunner(t, h.srv.URL, 5*time.Millisecond)
	select {
	case <-h.wsConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for WS connection")
	}

	pushMention := func(seq int64, text string) {
		h.pushWSJSON(t, map[string]any{
			"mode":         "bot",
			"frame_type":   "delivery",
			"room_id":      "room_multi",
			"bot_id":       testBotID,
			"is_mentioned": true,
			"payload": bot.BotDelivery{
				BotID:       testBotID,
				RoomID:      "room_multi",
				IsMentioned: true,
				IsOwner:     true,
				Event: bot.RoomEvent{
					WorkspaceID: "ws_default",
					RoomID:      "room_multi",
					Seq:         seq,
					Kind:        bot.EventChatMessage,
					ActorID:     "u_admin",
					ActorName:   "Admin",
					ActorKind:   bot.ActorHuman,
					Payload:     map[string]any{"text": text},
				},
			},
		})
	}

	pushMention(401, "@我的 Mac 助手 提议应用 活动报名表")
	select {
	case prop := <-h.proposeCh:
		if prop.Spec.Name != "活动报名表" || prop.Spec.EntityName != "活动报名表" {
			t.Fatalf("unexpected proposed spec from spaced mention: %+v", prop.Spec)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /apps/propose from spaced mention")
	}
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "已提交群应用「活动报名表」") {
			t.Fatalf("unexpected propose reply from spaced mention: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for propose reply from spaced mention")
	}

	pushMention(402, "@我的 Mac 助手 创建应用 故障追踪")
	select {
	case inst := <-h.installCh:
		if inst.Spec.Name != "故障追踪" || inst.Spec.EntityName != "故障追踪" {
			t.Fatalf("unexpected installed spec from spaced mention: %+v", inst.Spec)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for POST /apps from spaced mention")
	}
	select {
	case msg := <-h.msgCh:
		if !strings.Contains(msg.Text, "已创建并挂载群应用「故障追踪」") {
			t.Fatalf("unexpected create reply from spaced mention: %+v", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for create reply from spaced mention")
	}
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}
