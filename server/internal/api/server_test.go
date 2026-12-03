package api_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

type testHarness struct {
	t       *testing.T
	drivers *ports.Drivers
	kernel  *kernel.Kernel
	auth    *auth.Authenticator
	srv     *api.Server
	ts      *httptest.Server
}

func newTestHarness(t *testing.T, devMode bool, maxArtifactBytes int64) *testHarness {
	t.Helper()
	store, err := pebble.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open pebble: %v", err)
	}
	drivers := &ports.Drivers{
		Store:  store,
		Cache:  memory.NewCache(),
		Broker: memory.NewBroker(),
	}
	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("new kernel: %v", err)
	}
	var secret []byte
	if !devMode {
		secret = []byte("test-production-secret-32-bytes!!")
	}
	a, err := auth.NewAuthenticator(store, secret, devMode)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactDir:      t.TempDir(),
		MaxArtifactBytes: maxArtifactBytes,
		WS: api.WSConfig{
			ReadTimeout:  15 * time.Second,
			WriteTimeout: 5 * time.Second,
			PingInterval: 10 * time.Second,
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
		_ = k.Close()
		_ = drivers.Close()
	})
	return &testHarness{t: t, drivers: drivers, kernel: k, auth: a, srv: srv, ts: ts}
}

func (h *testHarness) issueHuman(userID, name string) string {
	tok, _, err := h.auth.IssueSessionToken(userID, name, time.Hour)
	if err != nil {
		h.t.Fatalf("issueHuman: %v", err)
	}
	return tok
}

func (h *testHarness) doReq(method, path, token string, body any) (int, []byte) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.ts.URL+path, rdr)
	if err != nil {
		h.t.Fatalf("NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("HTTP %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

type rawWSClient struct {
	conn net.Conn
	br   *bufio.Reader
}

func dialWS(t *testing.T, baseURL, path, token string) *rawWSClient {
	t.Helper()
	host := strings.TrimPrefix(baseURL, "http://")
	conn, err := net.DialTimeout("tcp", host, 3*time.Second)
	if err != nil {
		t.Fatalf("dialWS tcp: %v", err)
	}
	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\nAuthorization: Bearer %s\r\n\r\n",
		path, host, wsKey, token)
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		t.Fatalf("dialWS write handshake: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = conn.Close()
		t.Fatalf("dialWS expected 101, got %q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			t.Fatalf("dialWS header read: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	return &rawWSClient{conn: conn, br: br}
}

func (c *rawWSClient) Close() {
	_ = c.conn.Close()
}

func (c *rawWSClient) SendText(payload []byte) error {
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	header := []byte{0x81}
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, 0x80|byte(n))
	case n <= 65535:
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	default:
		b := make([]byte, 8)
		binary.BigEndian.PutUint64(b, uint64(n))
		header = append(header, 0x80|127)
		header = append(header, b...)
	}
	header = append(header, mask[:]...)
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := c.conn.Write(header); err != nil {
		return err
	}
	_, err := c.conn.Write(masked)
	return err
}

func (c *rawWSClient) ReadText(timeout time.Duration) ([]byte, error) {
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	for {
		b0, err := c.br.ReadByte()
		if err != nil {
			return nil, err
		}
		b1, err := c.br.ReadByte()
		if err != nil {
			return nil, err
		}
		opcode := b0 & 0x0f
		length := int64(b1 & 0x7f)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			length = int64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.br, ext[:]); err != nil {
				return nil, err
			}
			length = int64(binary.BigEndian.Uint64(ext[:]))
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(c.br, buf); err != nil {
			return nil, err
		}
		if opcode == 0x9 { // Ping -> Pong
			var mask [4]byte
			_, _ = c.conn.Write(append([]byte{0x8A, 0x80}, mask[:]...))
			continue
		}
		if opcode == 0x1 {
			return buf, nil
		}
	}
}

func TestAuthBearerHumanOnlyAndSpoofRejection(t *testing.T) {
	h := newTestHarness(t, true, 0)

	// 1. Unauthenticated -> 401
	if code, _ := h.doReq(http.MethodGet, "/v1/rooms", "", nil); code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", code)
	}

	// 2. Dev-token works when devMode=true
	code, body := h.doReq(http.MethodPost, "/v1/auth/dev-token", "", map[string]string{"user_id": "u_me"})
	if code != http.StatusOK {
		t.Fatalf("dev-token failed: %d %s", code, body)
	}
	var devResp struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(body, &devResp)
	meTok := devResp.Token
	aliceTok := h.issueHuman("u_alice", "Alice")

	// 3. Create Bot (returns bot_key once)
	code, body = h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{
		"name":                    "MyMacBot",
		"owner_approval_required": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create bot failed: %d %s", code, body)
	}
	var createBotResp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(body, &createBotResp)
	botID := createBotResp.Bot.BotID
	botKey := createBotResp.BotKey

	// 4. Create room + invite Bot with all_messages + app_capability manage
	code, _ = h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_auth",
		Name:   "Auth Test Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create room failed: %d", code)
	}
	code, _ = h.doReq(http.MethodPost, "/v1/rooms/room_auth/bots/"+botID, meTok, map[string]any{
		"delivery_scope": "all_messages",
		"app_capability": "manage",
	})
	if code != http.StatusOK {
		t.Fatalf("invite bot failed: %d", code)
	}

	// 5. Alice attempts to spoof actor_id="u_me" in body -> server ignores body actor_id and records u_alice!
	code, body = h.doReq(http.MethodPost, "/v1/rooms/room_auth/events", aliceTok, map[string]any{
		"actor_id": "u_me",
		"text":     "@" + botID + " help me",
	})
	if code != http.StatusOK {
		t.Fatalf("alice post failed: %d %s", code, body)
	}
	var evResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(body, &evResp)
	if evResp.Events[0].ActorID != "u_alice" {
		t.Fatalf("SPOOFING VULNERABILITY: expected ActorID=u_alice, got %q", evResp.Events[0].ActorID)
	}
	var gateCardSeq int64
	for _, ev := range evResp.Events {
		if ev.Kind == domain.EventA2UICardCreated && ev.OwnerGate == domain.GatePendingApproval {
			gateCardSeq = ev.Seq
		}
	}
	if gateCardSeq == 0 {
		t.Fatalf("expected Owner-Gate card seq")
	}

	// 6. Setup DelegationKey for u_me -> Human-Only actions MUST return 403!
	code, body = h.doReq(http.MethodPut, "/v1/me/delegation", meTok, map[string]any{
		"agent_id":         "my-agent",
		"enabled":          true,
		"scopes":           []string{"read:messages", "draft:reply", "reply:allowlist"},
		"allowed_room_ids": []string{"room_auth"},
	})
	if code != http.StatusOK {
		t.Fatalf("put delegation failed: %d %s", code, body)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(body, &delResp)
	delKey := delResp.DelegationKey

	humanOnlyChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, fmt.Sprintf("/v1/rooms/room_auth/cards/%d/answer", gateCardSeq), map[string]any{"choice": 0}},
		{http.MethodPost, "/v1/bots", map[string]any{"name": "Illegal"}},
		{http.MethodPost, "/v1/bots/" + botID + "/rotate-key", nil},
		{http.MethodPatch, "/v1/rooms/room_auth/bots/" + botID, map[string]any{"delivery_scope": "mention_only"}},
		{http.MethodPut, "/v1/me/delegation", map[string]any{"agent_id": "x", "enabled": true, "scopes": []string{"read:messages"}}},
		{http.MethodPost, "/v1/me/delegation/rotate-key", nil},
	}
	for _, chk := range humanOnlyChecks {
		c, b := h.doReq(chk.method, chk.path, delKey, chk.body)
		if c != http.StatusForbidden || !strings.Contains(string(b), "human-only") {
			t.Fatalf("expected 403 ErrHumanOnlyAction for %s %s, got %d %s", chk.method, chk.path, c, b)
		}
	}

	// 7. Delegated agent CAN post to allowlisted room (via_agent_id stamped), CANNOT post to non-allowlisted room
	code, body = h.doReq(http.MethodPost, "/v1/rooms/room_auth/events", delKey, map[string]any{
		"text": "delegated reply",
	})
	if code != http.StatusOK {
		t.Fatalf("delegated post to allowlisted room failed: %d %s", code, body)
	}
	var delEvResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(body, &delEvResp)
	if delEvResp.Events[0].ViaAgentID != "my-agent" {
		t.Fatalf("expected ViaAgentID=my-agent, got %q", delEvResp.Events[0].ViaAgentID)
	}

	// 8. Disable Bot -> BotKey returns 403
	disabled := false
	code, _ = h.doReq(http.MethodPatch, "/v1/bots/"+botID, meTok, map[string]any{"enabled": &disabled})
	if code != http.StatusOK {
		t.Fatalf("disable bot failed: %d", code)
	}
	if code, _ := h.doReq(http.MethodGet, "/v1/bots/"+botID+"/deliveries", botKey, nil); code != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled BotKey, got %d", code)
	}

	// 9. Dev-token disabled when devMode=false
	hProd := newTestHarness(t, false, 0)
	if code, _ := hProd.doReq(http.MethodPost, "/v1/auth/dev-token", "", map[string]string{"user_id": "u_me"}); code != http.StatusNotFound {
		t.Fatalf("expected 404 for dev-token in prod mode, got %d", code)
	}
}

func TestMeSyncReadWatermarkSilentEventsAndArtifactsRange(t *testing.T) {
	h := newTestHarness(t, true, 1024) // 1KB artifact cap for test
	meTok := h.issueHuman("u_me", "Me")
	aliceTok := h.issueHuman("u_alice", "Alice")
	bobTok := h.issueHuman("u_bob", "Bob")

	// Bot
	_, botBody := h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{"name": "Curator"})
	var bResp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(botBody, &bResp)

	h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_sync",
		Name:   "Sync Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
		},
	})
	h.doReq(http.MethodPost, "/v1/rooms/room_sync/bots/"+bResp.Bot.BotID, meTok, map[string]any{
		"delivery_scope": "mention_only",
		"app_capability": "write_only",
	})
	h.doReq(http.MethodPost, "/v1/rooms/room_sync/apps", meTok, map[string]any{
		"spec": domain.AppSpec{
			AppID:                "tasks",
			Name:                 "Tasks",
			Version:              1,
			AuthorizedWriterBots: []string{bResp.Bot.BotID},
			FSM:                  domain.AppFSM{Initial: "todo", States: []string{"todo", "done"}},
			Fields:               []domain.AppField{{Key: "title", Label: "Title", Type: "string"}},
		},
	})

	// u_me sends initial visible msg and marks read so baseline read_visible_seq == 3
	_, setupBody := h.doReq(http.MethodPost, "/v1/rooms/room_sync/events", meTok, map[string]any{"text": "setup", "client_msg_id": "m0"})
	var setupResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(setupBody, &setupResp)
	h.doReq(http.MethodPost, "/v1/rooms/room_sync/read", meTok, map[string]any{"read_visible_seq": setupResp.Events[0].Seq})

	// Alice posts 2 visible messages
	h.doReq(http.MethodPost, "/v1/rooms/room_sync/events", aliceTok, map[string]any{"text": "msg 1", "client_msg_id": "m1"})
	h.doReq(http.MethodPost, "/v1/rooms/room_sync/events", aliceTok, map[string]any{"text": "msg 2", "client_msg_id": "m2"})

	// Bot writes silent app patch (must NOT increase unread count!)
	code, _ := h.doReq(http.MethodPost, "/v1/rooms/room_sync/apps/tasks/entities", bResp.BotKey, map[string]any{
		"entity": domain.AppEntity{EntityID: "t1", Status: "todo", Fields: map[string]any{"title": "task 1"}},
	})
	if code != http.StatusOK {
		t.Fatalf("bot upsert entity failed: %d", code)
	}

	// mention_only Bot blocked from /sync (403) but allowed on /apps/{appId}/entities (200)
	if c, _ := h.doReq(http.MethodGet, "/v1/rooms/room_sync/sync", bResp.BotKey, nil); c != http.StatusForbidden {
		t.Fatalf("expected 403 for mention_only bot on /sync, got %d", c)
	}
	if c, _ := h.doReq(http.MethodGet, "/v1/rooms/room_sync/apps/tasks/entities", bResp.BotKey, nil); c != http.StatusOK {
		t.Fatalf("expected 200 for bot reading entities, got %d", c)
	}

	// Check /v1/me/sync unread count == 2
	code, syncBody := h.doReq(http.MethodGet, "/v1/me/sync?after_pts=0&limit=10", meTok, nil)
	if code != http.StatusOK {
		t.Fatalf("me/sync failed: %d %s", code, syncBody)
	}
	var ms kernel.MeSyncResponse
	_ = json.Unmarshal(syncBody, &ms)
	if len(ms.Rooms) != 1 || ms.Rooms[0].UnreadCount != 2 {
		t.Fatalf("expected unread_count=2 (excluding silent app patch), got %+v", ms.Rooms)
	}

	// Mark read -> unread drops to 0
	code, _ = h.doReq(http.MethodPost, "/v1/rooms/room_sync/read", meTok, map[string]any{
		"read_visible_seq": ms.Rooms[0].Room.LastVisibleSeq,
	})
	if code != http.StatusOK {
		t.Fatalf("mark read failed: %d", code)
	}
	_, syncBody2 := h.doReq(http.MethodGet, "/v1/me/sync?after_pts=0&limit=10", meTok, nil)
	var ms2 kernel.MeSyncResponse
	_ = json.Unmarshal(syncBody2, &ms2)
	if ms2.Rooms[0].UnreadCount != 0 {
		t.Fatalf("expected unread_count=0 after read, got %d", ms2.Rooms[0].UnreadCount)
	}

	// Artifacts upload + Range + size limit + non-member isolation
	payload := bytes.Repeat([]byte("A"), 800)
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/v1/rooms/room_sync/artifacts", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+meTok)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Filename", "sample.bin")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("artifact upload failed: resp=%v err=%v", resp, err)
	}
	var artResp struct {
		ArtifactID string `json:"artifact_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&artResp)
	_ = resp.Body.Close()

	// Oversized upload (> 1024 bytes) -> 413
	bigReq, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/v1/rooms/room_sync/artifacts", bytes.NewReader(bytes.Repeat([]byte("B"), 1500)))
	bigReq.Header.Set("Authorization", "Bearer "+meTok)
	bigResp, _ := http.DefaultClient.Do(bigReq)
	_ = bigResp.Body.Close()
	if bigResp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized artifact, got %d", bigResp.StatusCode)
	}

	// Range download -> 206 Partial Content (bytes 0-99)
	rngReq, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/v1/rooms/room_sync/artifacts/"+artResp.ArtifactID, nil)
	rngReq.Header.Set("Authorization", "Bearer "+aliceTok)
	rngReq.Header.Set("Range", "bytes=0-99")
	rngResp, _ := http.DefaultClient.Do(rngReq)
	rngBytes, _ := io.ReadAll(rngResp.Body)
	_ = rngResp.Body.Close()
	if rngResp.StatusCode != http.StatusPartialContent || len(rngBytes) != 100 {
		t.Fatalf("expected 206 with 100 bytes, got status=%d len=%d", rngResp.StatusCode, len(rngBytes))
	}

	// Non-member Bob cannot download artifact (403)
	if c, _ := h.doReq(http.MethodGet, "/v1/rooms/room_sync/artifacts/"+artResp.ArtifactID, bobTok, nil); c != http.StatusForbidden {
		t.Fatalf("expected 403 for non-member artifact download, got %d", c)
	}
}

func TestWebSocketMembershipIsolationBackpressureAndEphemeral(t *testing.T) {
	h := newTestHarness(t, true, 0)
	meTok := h.issueHuman("u_me", "Me")
	aliceTok := h.issueHuman("u_alice", "Alice")
	bobTok := h.issueHuman("u_bob", "Bob")

	// Create Bot + Delegation
	_, botBody := h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{"name": "StreamBot"})
	var bResp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(botBody, &bResp)
	botID := bResp.Bot.BotID
	botKey := bResp.BotKey

	_, delBody := h.doReq(http.MethodPut, "/v1/me/delegation", meTok, map[string]any{
		"agent_id":         "draft-agent",
		"enabled":          true,
		"scopes":           []string{"read:messages", "draft:reply"},
		"allowed_room_ids": []string{"room_ws"},
	})
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(delBody, &delResp)

	h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_ws",
		Name:   "WS Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
		},
	})
	h.doReq(http.MethodPost, "/v1/rooms/room_ws/bots/"+botID, meTok, map[string]any{
		"delivery_scope": "all_messages",
		"app_capability": "none",
	})

	wsMe := dialWS(t, h.ts.URL, "/v1/ws", meTok)
	defer wsMe.Close()
	wsAlice := dialWS(t, h.ts.URL, "/v1/ws", aliceTok)
	defer wsAlice.Close()
	wsBob := dialWS(t, h.ts.URL, "/v1/ws", bobTok) // NOT in room_ws!
	defer wsBob.Close()
	wsBot := dialWS(t, h.ts.URL, "/v1/ws", botKey)
	defer wsBot.Close()
	wsDel := dialWS(t, h.ts.URL, "/v1/ws", delResp.DelegationKey)
	defer wsDel.Close()

	// Allow WS hub subscriptions to register
	time.Sleep(50 * time.Millisecond)

	// 1. Draft unicast strictly to u_me (Alice and Bob must NOT receive it)
	draftFrame, _ := json.Marshal(domain.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "draft",
		RoomID:        "room_ws",
		ActorID:       "spoofed",
		Payload:       map[string]any{"text": "private suggestion"},
	})
	if err := wsDel.SendText(draftFrame); err != nil {
		t.Fatalf("send draft: %v", err)
	}
	gotDraft, err := wsMe.ReadText(2 * time.Second)
	if err != nil || !strings.Contains(string(gotDraft), "private suggestion") {
		t.Fatalf("u_me did not receive draft: %q err=%v", gotDraft, err)
	}
	if _, err := wsAlice.ReadText(150 * time.Millisecond); err == nil {
		t.Fatalf("PRIVACY LEAK: Alice received u_me's private draft!")
	}

	// 2. Stream frame from Bot -> reaches Me and Alice, NOT Bob
	streamFrame, _ := json.Marshal(domain.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "stream",
		RoomID:        "room_ws",
		ActorID:       botID,
		StreamID:      "str-1",
		Payload:       map[string]any{"delta": "thinking..."},
	})
	if err := wsBot.SendText(streamFrame); err != nil {
		t.Fatalf("send stream: %v", err)
	}
	if _, err := wsMe.ReadText(2 * time.Second); err != nil {
		t.Fatalf("u_me did not receive stream: %v", err)
	}
	if _, err := wsAlice.ReadText(2 * time.Second); err != nil {
		t.Fatalf("u_alice did not receive stream: %v", err)
	}
	if _, err := wsBob.ReadText(150 * time.Millisecond); err == nil {
		t.Fatalf("PRIVACY LEAK: non-member Bob received room_ws stream!")
	}

	// 3. Cancel authorization: Alice (non-admin, non-owner, no reply_to_seq) cannot cancel; Me (owner/admin) CAN cancel
	cancelUnauth, _ := json.Marshal(domain.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "cancel",
		RoomID:        "room_ws",
		ActorID:       "u_alice",
		StreamID:      "str-1",
		TargetBotID:   botID,
		Payload:       map[string]any{"reason": "stop"},
	})
	_ = wsAlice.SendText(cancelUnauth)
	if _, err := wsBot.ReadText(150 * time.Millisecond); err == nil {
		t.Fatalf("unauthorized Alice cancel should not reach Bot")
	}

	cancelAuth, _ := json.Marshal(domain.EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "cancel",
		RoomID:        "room_ws",
		ActorID:       "u_me",
		StreamID:      "str-1",
		TargetBotID:   botID,
		Payload:       map[string]any{"reason": "owner_stop"},
	})
	_ = wsMe.SendText(cancelAuth)
	gotCancel, err := wsBot.ReadText(2 * time.Second)
	if err != nil || !strings.Contains(string(gotCancel), "owner_stop") {
		t.Fatalf("Bot did not receive authorized cancel: %q err=%v", gotCancel, err)
	}

	// 4. Backpressure test: slow WS client that does NOT read while >140 events arrive -> emits sync_required without blocking fast client
	wsSlow := dialWS(t, h.ts.URL, "/v1/ws", meTok)
	defer wsSlow.Close()
	// Set small SO_RCVBUF or simply don't read wsSlow while blasting 150 events; ring capacity is 128 so overflowing 128 triggers sync_required.
	for i := 0; i < 150; i++ {
		h.doReq(http.MethodPost, "/v1/rooms/room_ws/events", meTok, map[string]any{
			"text": fmt.Sprintf("burst-%d", i),
		})
	}

	// Fast client wsAlice keeps receiving without blocking
	gotFast := 0
	for i := 0; i < 150; i++ {
		msg, err := wsAlice.ReadText(2 * time.Second)
		if err != nil {
			break
		}
		if strings.Contains(string(msg), "burst-") {
			gotFast++
		}
	}
	if gotFast == 0 {
		t.Fatalf("fast client should receive burst events")
	}
	_ = gotFast
}

func TestWebContextAndAllMessagesCapAndBotCardTasks(t *testing.T) {
	h := newTestHarness(t, true, 0)
	meTok := h.issueHuman("u_me", "Me")

	h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_caps",
		Name:   "Caps Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
		},
	})

	// Create 4 bots and test 3 all_messages cap
	var botIDs []string
	var lastBotKey string
	for i := 1; i <= 4; i++ {
		_, body := h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{"name": fmt.Sprintf("Bot%d", i)})
		var r struct {
			Bot    domain.BotAccount `json:"bot"`
			BotKey string            `json:"bot_key"`
		}
		_ = json.Unmarshal(body, &r)
		botIDs = append(botIDs, r.Bot.BotID)
		lastBotKey = r.BotKey
	}
	for i := 0; i < 3; i++ {
		c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_caps/bots/"+botIDs[i], meTok, map[string]any{
			"delivery_scope": "all_messages",
		})
		if c != http.StatusOK {
			t.Fatalf("invite bot %d failed: %d", i, c)
		}
	}
	// 4th all_messages bot MUST be rejected
	if c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_caps/bots/"+botIDs[3], meTok, map[string]any{
		"delivery_scope": "all_messages",
	}); c != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 4th all_messages bot, got %d", c)
	}
	// Inviting 4th as mention_only succeeds
	if c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_caps/bots/"+botIDs[3], meTok, map[string]any{
		"delivery_scope": "mention_only",
	}); c != http.StatusOK {
		t.Fatalf("expected mention_only 4th bot to succeed, got %d", c)
	}

	// Install external_web app & mint minimal HMAC web-context
	c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_caps/apps", meTok, map[string]any{
		"spec": domain.AppSpec{
			Runtime: domain.AppRuntimeExternalWeb,
			AppID:   "ext-map",
			Name:    "露营营地地图",
			Version: 1,
			ExternalWeb: &domain.ExternalWebConfig{
				URL:           "https://maps.example.org/camp",
				OriginLabel:   "maps.example.org",
				DisplayMode:   "drawer",
				ContextClaims: []string{"room_id", "app_id", "user_id", "role", "theme"},
			},
		},
	})
	if c != http.StatusCreated {
		t.Fatalf("install external_web failed: %d", c)
	}
	c, wcBody := h.doReq(http.MethodPost, "/v1/rooms/room_caps/apps/ext-map/web-context", meTok, map[string]any{"theme": "light"})
	if c != http.StatusOK {
		t.Fatalf("mint web-context failed: %d %s", c, wcBody)
	}
	var wcResp struct {
		Token  string         `json:"token"`
		Claims map[string]any `json:"claims"`
	}
	_ = json.Unmarshal(wcBody, &wcResp)
	if wcResp.Claims["room_id"] != "room_caps" || wcResp.Claims["role"] != "admin" {
		t.Fatalf("unexpected web-context claims: %+v", wcResp.Claims)
	}
	if _, err := h.auth.VerifyWebContextToken(wcResp.Token); err != nil {
		t.Fatalf("VerifyWebContextToken failed: %v", err)
	}

	// Canonical external bot card creation & task claiming
	lastBotID := botIDs[len(botIDs)-1]
	c, cardBody := h.doReq(http.MethodPost, "/v1/bots/"+lastBotID+"/cards", lastBotKey, map[string]any{
		"room_id": "room_caps",
		"title":   "Bot card",
		"text":    "Confirm?",
		"options": []string{"Yes", "No"},
	})
	if c != http.StatusCreated {
		t.Fatalf("bot card creation failed: %d %s", c, cardBody)
	}
	var cardResp struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(cardBody, &cardResp)
	if cardResp.Event.Seq <= 0 {
		t.Fatalf("expected created bot card seq > 0, got %+v", cardResp.Event)
	}

	c, msgBody := h.doReq(http.MethodPost, "/v1/rooms/room_caps/events", meTok, map[string]any{
		"text": "@" + lastBotID + " run check",
	})
	if c != http.StatusOK {
		t.Fatalf("mention bot to enqueue task failed: %d %s", c, msgBody)
	}
	c, taskBody := h.doReq(http.MethodGet, "/v1/bots/"+lastBotID+"/tasks", lastBotKey, nil)
	if c != http.StatusOK {
		t.Fatalf("bot task claim failed: %d %s", c, taskBody)
	}
	var taskResp struct {
		Task  *kernel.QueuedBotTask  `json:"task"`
		Tasks []kernel.QueuedBotTask `json:"tasks"`
	}
	_ = json.Unmarshal(taskBody, &taskResp)
	if taskResp.Task == nil || taskResp.Task.BotID != lastBotID || taskResp.Task.RoomID != "room_caps" {
		t.Fatalf("expected claimed task for %s in room_caps, got %+v", lastBotID, taskResp)
	}
	if len(taskResp.Tasks) != 0 {
		t.Fatalf("expected no remaining unclaimed tasks, got %+v", taskResp.Tasks)
	}
}

func TestBotRotateDeleteMax3MentionsReplyAncestorsAndExpiredCard(t *testing.T) {
	h := newTestHarness(t, true, 0)
	meTok := h.issueHuman("u_me", "Me")

	// Create 5 bots
	var botIDs []string
	var botKeys []string
	for i := 1; i <= 5; i++ {
		_, b := h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{"name": fmt.Sprintf("M%d", i)})
		var r struct {
			Bot    domain.BotAccount `json:"bot"`
			BotKey string            `json:"bot_key"`
		}
		_ = json.Unmarshal(b, &r)
		botIDs = append(botIDs, r.Bot.BotID)
		botKeys = append(botKeys, r.BotKey)
	}

	h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_m",
		Name:   "Multi Bot Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
		},
	})
	for _, id := range botIDs {
		h.doReq(http.MethodPost, "/v1/rooms/room_m/bots/"+id, meTok, map[string]any{
			"delivery_scope": "mention_only",
			"app_capability": "write_only",
		})
	}

	// Mention all 5 bots in one message -> only first 3 triggered!
	text := fmt.Sprintf("@%s @%s @%s @%s @%s ping", botIDs[0], botIDs[1], botIDs[2], botIDs[3], botIDs[4])
	c, body := h.doReq(http.MethodPost, "/v1/rooms/room_m/events", meTok, map[string]any{"text": text})
	if c != http.StatusOK {
		t.Fatalf("post 5 mentions failed: %d %s", c, body)
	}
	for i := 0; i < 3; i++ {
		_, db := h.doReq(http.MethodGet, "/v1/bots/"+botIDs[i]+"/deliveries?room_id=room_m&after_seq=0", botKeys[i], nil)
		var dr kernel.BotDeliveriesResponse
		_ = json.Unmarshal(db, &dr)
		if len(dr.Deliveries) != 1 {
			t.Fatalf("expected bot %d to receive 1 delivery, got %d", i, len(dr.Deliveries))
		}
	}
	for i := 3; i < 5; i++ {
		_, db := h.doReq(http.MethodGet, "/v1/bots/"+botIDs[i]+"/deliveries?room_id=room_m&after_seq=0", botKeys[i], nil)
		var dr kernel.BotDeliveriesResponse
		_ = json.Unmarshal(db, &dr)
		if len(dr.Deliveries) != 0 {
			t.Fatalf("expected bot %d (>3rd mention) to receive 0 deliveries, got %d", i, len(dr.Deliveries))
		}
	}

	// Build a 6-deep reply chain and check reply_ancestors capped at 5
	var prevSeq *int64
	for i := 1; i <= 6; i++ {
		msgText := fmt.Sprintf("chain %d", i)
		if i == 6 {
			msgText = "@" + botIDs[3] + " chain 6"
		}
		_, rb := h.doReq(http.MethodPost, "/v1/rooms/room_m/events", meTok, map[string]any{
			"text":         msgText,
			"reply_to_seq": prevSeq,
		})
		var er struct {
			Events []domain.RoomEvent `json:"events"`
		}
		_ = json.Unmarshal(rb, &er)
		s := er.Events[0].Seq
		prevSeq = &s
	}
	_, db3 := h.doReq(http.MethodGet, "/v1/bots/"+botIDs[3]+"/deliveries?room_id=room_m&after_seq=0", botKeys[3], nil)
	var dr3 kernel.BotDeliveriesResponse
	_ = json.Unmarshal(db3, &dr3)
	if len(dr3.Deliveries) != 1 || len(dr3.Deliveries[0].ReplyAncestors) != 5 {
		t.Fatalf("expected 5 reply_ancestors, got %+v", dr3.Deliveries)
	}

	// Expired A2UI card rejected
	c, cardBody := h.doReq(http.MethodPost, "/v1/bots/"+botIDs[0]+"/cards", botKeys[0], map[string]any{
		"room_id":       "room_m",
		"title":         "Expired",
		"text":          "Too late",
		"options":       []string{"OK"},
		"expires_at_ms": time.Now().Add(-time.Minute).UnixMilli(),
	})
	if c != http.StatusCreated {
		t.Fatalf("create expired card failed: %d %s", c, cardBody)
	}
	var cardResp struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(cardBody, &cardResp)
	if c, _ := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_m/cards/%d/answer", cardResp.Event.Seq), meTok, map[string]any{"choice": 0}); c != http.StatusBadRequest {
		t.Fatalf("expected 400 ErrCardExpired, got %d", c)
	}

	// Rotate BotKey invalidates old key & activates new key
	c, rotBody := h.doReq(http.MethodPost, "/v1/bots/"+botIDs[0]+"/rotate-key", meTok, nil)
	if c != http.StatusOK {
		t.Fatalf("rotate key failed: %d", c)
	}
	var rotResp struct {
		BotKey string `json:"bot_key"`
	}
	_ = json.Unmarshal(rotBody, &rotResp)
	if c, _ := h.doReq(http.MethodGet, "/v1/bots/"+botIDs[0]+"/deliveries", botKeys[0], nil); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old BotKey after rotation, got %d", c)
	}
	if c, _ := h.doReq(http.MethodGet, "/v1/bots/"+botIDs[0]+"/deliveries", rotResp.BotKey, nil); c != http.StatusOK {
		t.Fatalf("expected 200 for new BotKey, got %d", c)
	}

	// Delete Bot removes from room
	if c, _ := h.doReq(http.MethodDelete, "/v1/bots/"+botIDs[0], meTok, nil); c != http.StatusOK {
		t.Fatalf("delete bot failed: %d", c)
	}
	room, _, _ := h.kernel.GetRoom(context.Background(), "ws_default", "room_m")
	for _, m := range room.Members {
		if m.ID == botIDs[0] {
			t.Fatalf("deleted bot still present in room members")
		}
	}
}

func TestUsersDMReactionsFSM400AndArtifactSafety(t *testing.T) {
	h := newTestHarness(t, true, 1<<20)
	meTok := h.issueHuman("u_me", "Me")
	aliceTok := h.issueHuman("u_alice", "Alice")
	bobTok := h.issueHuman("u_bob", "Bob")

	// Seed a group room so u_bob & u_alice appear in workspace users
	c, _ := h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_qa_prim",
		Name:   "Prim Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, Online: true},
		},
	})
	if c != http.StatusCreated {
		t.Fatalf("create room failed: %d", c)
	}

	// 1. GET /v1/users returns known workspace users
	c, uBody := h.doReq(http.MethodGet, "/v1/users", meTok, nil)
	if c != http.StatusOK || !strings.Contains(string(uBody), "u_alice") {
		t.Fatalf("expected users list containing u_alice, got %d %s", c, uBody)
	}

	// 2. POST /v1/dm idempotently creates and reuses DM room
	c, dmBody := h.doReq(http.MethodPost, "/v1/dm", meTok, map[string]any{
		"target_id":   "u_bob",
		"target_name": "Bob",
		"target_kind": "human",
	})
	if c != http.StatusCreated {
		t.Fatalf("expected 201 on first DM create, got %d %s", c, dmBody)
	}
	var dmResp struct {
		Room    domain.Room `json:"room"`
		Created bool        `json:"created"`
	}
	_ = json.Unmarshal(dmBody, &dmResp)
	if !dmResp.Created || len(dmResp.Room.Members) != 2 {
		t.Fatalf("unexpected DM response: %+v", dmResp)
	}
	c, dmBody2 := h.doReq(http.MethodPost, "/v1/dm", meTok, map[string]any{"target_id": "u_bob"})
	if c != http.StatusOK {
		t.Fatalf("expected 200 idempotent reuse on second DM, got %d %s", c, dmBody2)
	}

	// 3. Reactions: add -> silent event (no unread bump for u_alice) -> remove -> 403 non-member -> 404 unknown seq
	c, msgBody := h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/events", meTok, map[string]any{"text": "hello reaction"})
	if c != http.StatusOK {
		t.Fatalf("post msg failed: %d %s", c, msgBody)
	}
	var postResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(msgBody, &postResp)
	msgSeq := postResp.Events[0].Seq

	// Mark read for u_alice first
	_, _ = h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/read", aliceTok, map[string]any{"read_visible_seq": msgSeq})

	// Add reaction
	c, rAdd := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_qa_prim/events/%d/reactions", msgSeq), meTok, map[string]any{"emoji": "👍"})
	if c != http.StatusOK || !strings.Contains(string(rAdd), `"action":"add"`) {
		t.Fatalf("expected add reaction 200, got %d %s", c, rAdd)
	}
	// Verify u_alice unread count remains 0
	_, roomsBody := h.doReq(http.MethodGet, "/v1/rooms", aliceTok, nil)
	var roomsResp struct {
		UnreadCounts map[string]int64 `json:"unread_counts"`
	}
	_ = json.Unmarshal(roomsBody, &roomsResp)
	if roomsResp.UnreadCounts["room_qa_prim"] != 0 {
		t.Fatalf("reaction must NOT bump unread count, got %d", roomsResp.UnreadCounts["room_qa_prim"])
	}
	// Toggle again removes reaction
	c, rRem := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_qa_prim/events/%d/reactions", msgSeq), meTok, map[string]any{"emoji": "👍"})
	if c != http.StatusOK || !strings.Contains(string(rRem), `"action":"remove"`) {
		t.Fatalf("expected remove reaction 200, got %d %s", c, rRem)
	}
	// Non-member blocked 403; nonexistent seq -> 404
	if c, _ := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_qa_prim/events/%d/reactions", msgSeq), bobTok, map[string]any{"emoji": "👍"}); c != http.StatusForbidden {
		t.Fatalf("expected 403 non-member reaction, got %d", c)
	}
	if c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/events/9999/reactions", meTok, map[string]any{"emoji": "👍"}); c != http.StatusNotFound {
		t.Fatalf("expected 404 unknown seq reaction, got %d", c)
	}

	// 4. FSM invalid target state returns 400 (not 403), while forbidden RBAC returns 403
	_, _ = h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/apps", meTok, map[string]any{
		"spec": domain.AppSpec{
			Runtime: domain.AppRuntimeDeclarative,
			AppID:   "fsm-app",
			Name:    "FSM App",
			Version: 1,
			FSM: domain.AppFSM{
				Initial: "在售",
				States:  []string{"在售", "已出"},
				Transitions: []domain.AppTransition{
					{From: "在售", To: "已出", AllowedActors: []string{"room_admin"}},
				},
			},
		},
	})
	_, _ = h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/apps/fsm-app/entities", meTok, map[string]any{
		"expected_version": 0,
		"entity":           domain.AppEntity{EntityID: "e-1", Status: "在售", Fields: map[string]any{"title": "Item"}},
	})
	if c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/apps/fsm-app/transition", meTok, map[string]any{
		"entity_id": "e-1", "next_status": "nonexistent_state",
	}); c != http.StatusBadRequest {
		t.Fatalf("expected 400 on nonexistent FSM state, got %d", c)
	}
	if c, _ := h.doReq(http.MethodPost, "/v1/rooms/room_qa_prim/apps/fsm-app/transition", aliceTok, map[string]any{
		"entity_id": "e-1", "next_status": "已出",
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 on unauthorized RBAC FSM transition, got %d", c)
	}

	// 5. Artifact Content-Disposition safety: PNG inline vs HTML attachment
	uploadRaw := func(ct, fn string, payload []byte) string {
		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/v1/rooms/room_qa_prim/artifacts", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+meTok)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-Filename", fn)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("upload artifact: %v", err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 upload, got %d %s", resp.StatusCode, b)
		}
		var res struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(b, &res)
		return res.URL
	}
	pngURL := uploadRaw("image/png", "pic.png", []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	htmlURL := uploadRaw("text/html; charset=utf-8", "evil.html", []byte("<script>alert(1)</script>"))

	getHdr := func(u string) http.Header {
		req, _ := http.NewRequest(http.MethodGet, h.ts.URL+u, nil)
		req.Header.Set("Authorization", "Bearer "+meTok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("download artifact: %v", err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.Header
	}
	if cd := getHdr(pngURL).Get("Content-Disposition"); !strings.HasPrefix(cd, "inline") {
		t.Fatalf("expected inline Content-Disposition for image/png, got %q", cd)
	}
	hHdr := getHdr(htmlURL)
	if cd := hHdr.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Fatalf("expected attachment Content-Disposition for text/html, got %q", cd)
	}
	if hHdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", hHdr.Get("X-Content-Type-Options"))
	}
}

func TestAppProposalAnswerSyncAndExternalBotCardLifecycle(t *testing.T) {
	h := newTestHarness(t, true, 0)
	meTok := h.issueHuman("u_me", "Me")

	_, b := h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{"name": "PropBot"})
	var botRes struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(b, &botRes)

	h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_prop_api",
		Name:   "Proposal API Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
		},
	})
	if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_prop_api/bots/"+botRes.Bot.BotID, meTok, map[string]any{
		"delivery_scope": "mention_only",
		"app_capability": "propose",
	}); c != http.StatusOK {
		t.Fatalf("mount bot failed: %d %s", c, body)
	}

	customSpec := domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "custom-api-99",
		Name:                 "活动报名表",
		EntityName:           "活动报名表",
		Version:              1,
		Fields:               []domain.AppField{{Key: "title", Label: "标题", Type: "string", Required: true}},
		FSM:                  domain.AppFSM{Initial: "待确认", States: []string{"待确认", "进行中", "已完成"}},
		AuthorizedWriterBots: []string{botRes.Bot.BotID},
		MaintainerBots:       []string{botRes.Bot.BotID},
	}

	// Bot proposes app -> 201 a2ui.card_created
	c, propBody := h.doReq(http.MethodPost, "/v1/rooms/room_prop_api/apps/propose", botRes.BotKey, map[string]any{
		"workspace_id": "ws_default",
		"spec":         customSpec,
		"note":         "提议安装活动报名表",
	})
	if c != http.StatusCreated {
		t.Fatalf("propose app failed: %d %s", c, propBody)
	}
	var propResp struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(propBody, &propResp)

	// Admin answers choice 0 -> 200 with a2ui.card_answered + app.installed
	c, ansBody := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_prop_api/cards/%d/answer", propResp.Event.Seq), meTok, map[string]any{
		"workspace_id": "ws_default",
		"choice":       0,
	})
	if c != http.StatusOK {
		t.Fatalf("answer proposal card failed: %d %s", c, ansBody)
	}
	var ansResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(ansBody, &ansResp)
	if len(ansResp.Events) != 2 || ansResp.Events[0].Kind != domain.EventA2UICardAnswered || ansResp.Events[1].Kind != domain.EventAppInstalled {
		t.Fatalf("expected [a2ui.card_answered, app.installed], got %+v", ansResp.Events)
	}
	if ansResp.Events[0].Payload["state"] != "decided" || ansResp.Events[0].Payload["chosen"] != "批准安装" {
		t.Fatalf("unexpected card_answered payload: %+v", ansResp.Events[0].Payload)
	}

	// External Bot interactive card -> answer -> SyncRoom returns all persisted state
	c, cardBody := h.doReq(http.MethodPost, "/v1/bots/"+botRes.Bot.BotID+"/cards", botRes.BotKey, map[string]any{
		"workspace_id": "ws_default",
		"room_id":      "room_prop_api",
		"title":        "确认卡测试",
		"text":         "是否继续执行？",
		"options":      []string{"确认执行", "暂不处理"},
		"recommend":    0,
	})
	if c != http.StatusCreated {
		t.Fatalf("create external bot card failed: %d %s", c, cardBody)
	}
	var extResp struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(cardBody, &extResp)
	if c, ansExtBody := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_prop_api/cards/%d/answer", extResp.Event.Seq), meTok, map[string]any{
		"workspace_id": "ws_default",
		"choice":       0,
	}); c != http.StatusOK {
		t.Fatalf("answer external card failed: %d %s", c, ansExtBody)
	}

	c, syncBody := h.doReq(http.MethodGet, "/v1/rooms/room_prop_api/sync?after_seq=0", meTok, nil)
	if c != http.StatusOK {
		t.Fatalf("sync room failed: %d %s", c, syncBody)
	}
	var syncResp domain.RoomSyncResponse
	_ = json.Unmarshal(syncBody, &syncResp)
	if _, ok := syncResp.Room.Apps[customSpec.AppID]; !ok {
		t.Fatalf("expected %s mounted in synced room.Apps", customSpec.AppID)
	}
}

func TestUserAuthRefreshProfilePasswordAndHumanOnlyRedline(t *testing.T) {
	// 1. Production mode (devMode=false) disables /v1/auth/dev-token (404)
	hProd := newTestHarness(t, false, 0)
	if c, body := hProd.doReq(http.MethodPost, "/v1/auth/dev-token", "", map[string]any{
		"user_id": "u_me",
	}); c != http.StatusNotFound {
		t.Fatalf("expected dev-token 404 when devMode=false, got %d %s", c, body)
	}

	// 2. Invite code gate on register
	t.Setenv("OPENIM_INVITE_CODE", "secret-invite-2026")
	if c, body := hProd.doReq(http.MethodPost, "/v1/auth/register", "", map[string]any{
		"username":     "alice_real",
		"password":     "pass1234",
		"display_name": "Alice Real",
		"invite_code":  "wrong-code",
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong invite_code, got %d %s", c, body)
	}

	c, regBody := hProd.doReq(http.MethodPost, "/v1/auth/register", "", map[string]any{
		"username":     "Alice_Real",
		"password":     "pass1234",
		"display_name": "Alice Real",
		"invite_code":  "secret-invite-2026",
	})
	if c != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d %s", c, regBody)
	}
	if strings.Contains(string(regBody), "password_hash") {
		t.Fatalf("register response leaked password_hash: %s", regBody)
	}
	var authResp struct {
		Token        string             `json:"token"`
		RefreshToken string             `json:"refresh_token"`
		ExpiresAt    int64              `json:"expires_at"`
		User         domain.UserAccount `json:"user"`
	}
	_ = json.Unmarshal(regBody, &authResp)
	if authResp.Token == "" || authResp.RefreshToken == "" || authResp.User.UserID == "" || authResp.User.Username != "alice_real" {
		t.Fatalf("unexpected register response: %+v", authResp)
	}

	// Duplicate username (case-insensitive) -> 409
	if c, dupBody := hProd.doReq(http.MethodPost, "/v1/auth/register", "", map[string]any{
		"username":    "ALICE_REAL",
		"password":    "pass1234",
		"invite_code": "secret-invite-2026",
	}); c != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate username, got %d %s", c, dupBody)
	}

	// 3. Login (200 + wrong password 401)
	if c, badLogin := hProd.doReq(http.MethodPost, "/v1/auth/login", "", map[string]any{
		"username": "alice_real",
		"password": "wrong-password",
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d %s", c, badLogin)
	}
	c, loginBody := hProd.doReq(http.MethodPost, "/v1/auth/login", "", map[string]any{
		"username": "Alice_Real",
		"password": "pass1234",
	})
	if c != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d %s", c, loginBody)
	}
	if strings.Contains(string(loginBody), "password_hash") {
		t.Fatalf("login response leaked password_hash: %s", loginBody)
	}
	var loginResp struct {
		Token        string             `json:"token"`
		RefreshToken string             `json:"refresh_token"`
		User         domain.UserAccount `json:"user"`
	}
	_ = json.Unmarshal(loginBody, &loginResp)
	if loginResp.Token == "" || loginResp.RefreshToken == "" {
		t.Fatalf("login missing tokens: %+v", loginResp)
	}

	// 4. Refresh rotation + reuse detection revokes chain
	c, ref1Body := hProd.doReq(http.MethodPost, "/v1/auth/refresh", "", map[string]any{
		"refresh_token": loginResp.RefreshToken,
	})
	if c != http.StatusOK {
		t.Fatalf("expected 200 on first refresh, got %d %s", c, ref1Body)
	}
	var ref1Resp struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(ref1Body, &ref1Resp)
	if ref1Resp.RefreshToken == "" || ref1Resp.RefreshToken == loginResp.RefreshToken {
		t.Fatalf("expected rotated refresh token, got %q", ref1Resp.RefreshToken)
	}
	// Reusing old refresh token -> 401 AND revokes entire chain (including ref1Resp.RefreshToken)
	if c, reuseBody := hProd.doReq(http.MethodPost, "/v1/auth/refresh", "", map[string]any{
		"refresh_token": loginResp.RefreshToken,
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 on refresh token reuse, got %d %s", c, reuseBody)
	}
	if c, chainBody := hProd.doReq(http.MethodPost, "/v1/auth/refresh", "", map[string]any{
		"refresh_token": ref1Resp.RefreshToken,
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 on descendant refresh token after chain revocation, got %d %s", c, chainBody)
	}

	// 5. Profile GET / PATCH + avatar_url XSS scheme block + visible in GET /v1/users
	c, profBody := hProd.doReq(http.MethodGet, "/v1/me/profile", authResp.Token, nil)
	if c != http.StatusOK {
		t.Fatalf("expected 200 on GET /v1/me/profile, got %d %s", c, profBody)
	}
	for _, badAvatar := range []string{
		"javascript:alert(1)",
		"JAVASCRIPT:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"file:///etc/passwd",
		"vbscript:msgbox(1)",
	} {
		if c, xssBody := hProd.doReq(http.MethodPatch, "/v1/me/profile", authResp.Token, map[string]any{
			"avatar_url": badAvatar,
		}); c != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad avatar_url %q, got %d %s", badAvatar, c, xssBody)
		}
	}
	c, patchBody := hProd.doReq(http.MethodPatch, "/v1/me/profile", authResp.Token, map[string]any{
		"display_name": "Alice Updated",
		"avatar_url":   "https://cdn.example.com/alice.png",
		"bio":          "Building pure IM",
	})
	if c != http.StatusOK {
		t.Fatalf("expected 200 on PATCH /v1/me/profile, got %d %s", c, patchBody)
	}
	if strings.Contains(string(patchBody), "password_hash") {
		t.Fatalf("profile response leaked password_hash: %s", patchBody)
	}
	var patchResp struct {
		User domain.UserAccount `json:"user"`
	}
	_ = json.Unmarshal(patchBody, &patchResp)
	if patchResp.User.DisplayName != "Alice Updated" || patchResp.User.AvatarURL != "https://cdn.example.com/alice.png" || patchResp.User.Bio != "Building pure IM" {
		t.Fatalf("unexpected patched profile: %+v", patchResp.User)
	}
	// Verify AuthenticateToken immediately resolves updated DisplayName on existing token
	pResolved, err := hProd.auth.AuthenticateToken(context.Background(), authResp.Token)
	if err != nil || pResolved.ActorName != "Alice Updated" {
		t.Fatalf("expected updated ActorName on existing token, got %+v err=%v", pResolved, err)
	}
	// Verify registered user & profile fields appear in GET /v1/users
	c, usersBody := hProd.doReq(http.MethodGet, "/v1/users", authResp.Token, nil)
	if c != http.StatusOK {
		t.Fatalf("expected 200 on GET /v1/users, got %d %s", c, usersBody)
	}
	var usersResp struct {
		Users []kernel.KnownUser `json:"users"`
	}
	_ = json.Unmarshal(usersBody, &usersResp)
	foundAlice := false
	for _, u := range usersResp.Users {
		if u.ID == authResp.User.UserID {
			foundAlice = true
			if u.Name != "Alice Updated" || u.AvatarURL != "https://cdn.example.com/alice.png" || u.Bio != "Building pure IM" {
				t.Fatalf("GET /v1/users missing updated profile fields: %+v", u)
			}
		}
	}
	if !foundAlice {
		t.Fatalf("newly registered user not found in GET /v1/users: %+v", usersResp.Users)
	}

	// 6. Human-Only redline: delegated token -> 403 on profile edit, password change, and logout
	c, delBody := hProd.doReq(http.MethodPut, "/v1/me/delegation", authResp.Token, map[string]any{
		"agent_id": "agent_redline",
		"enabled":  true,
		"scopes":   []string{"read:messages", "draft:reply"},
	})
	if c != http.StatusOK {
		t.Fatalf("put delegation failed: %d %s", c, delBody)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(delBody, &delResp)
	if c, body := hProd.doReq(http.MethodPatch, "/v1/me/profile", delResp.DelegationKey, map[string]any{
		"display_name": "Hacked",
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated PATCH /v1/me/profile, got %d %s", c, body)
	}
	if c, body := hProd.doReq(http.MethodPost, "/v1/me/password", delResp.DelegationKey, map[string]any{
		"old_password": "pass1234",
		"new_password": "newpass99",
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated POST /v1/me/password, got %d %s", c, body)
	}
	if c, body := hProd.doReq(http.MethodPost, "/v1/auth/logout", delResp.DelegationKey, map[string]any{
		"refresh_token": authResp.RefreshToken,
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated POST /v1/auth/logout, got %d %s", c, body)
	}

	// 7. Password change (wrong old -> 401; valid -> 200; new works, old fails)
	if c, body := hProd.doReq(http.MethodPost, "/v1/me/password", authResp.Token, map[string]any{
		"old_password": "wrong-old-password",
		"new_password": "newpass99",
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong old_password, got %d %s", c, body)
	}
	if c, body := hProd.doReq(http.MethodPost, "/v1/me/password", authResp.Token, map[string]any{
		"old_password": "pass1234",
		"new_password": "newpass99",
	}); c != http.StatusOK {
		t.Fatalf("expected 200 for password change, got %d %s", c, body)
	}
	if c, body := hProd.doReq(http.MethodPost, "/v1/auth/login", "", map[string]any{
		"username": "alice_real",
		"password": "pass1234",
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old password after change, got %d %s", c, body)
	}
	c, newLoginBody := hProd.doReq(http.MethodPost, "/v1/auth/login", "", map[string]any{
		"username": "alice_real",
		"password": "newpass99",
	})
	if c != http.StatusOK {
		t.Fatalf("expected 200 for new password login, got %d %s", c, newLoginBody)
	}
	var newLoginResp struct {
		Token        string `json:"token"`
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.Unmarshal(newLoginBody, &newLoginResp)

	// Also verify Flutter client contract using current_password
	if c, body := hProd.doReq(http.MethodPost, "/v1/me/password", newLoginResp.Token, map[string]any{
		"current_password": "wrong-current-password",
		"new_password":     "newpass100",
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong current_password, got %d %s", c, body)
	}
	if c, body := hProd.doReq(http.MethodPost, "/v1/me/password", newLoginResp.Token, map[string]any{
		"current_password": "newpass99",
		"new_password":     "newpass100",
	}); c != http.StatusOK {
		t.Fatalf("expected 200 for password change via current_password, got %d %s", c, body)
	}
	if c, body := hProd.doReq(http.MethodPost, "/v1/auth/login", "", map[string]any{
		"username": "alice_real",
		"password": "newpass99",
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 for old password after current_password change, got %d %s", c, body)
	}
	c, finalLoginBody := hProd.doReq(http.MethodPost, "/v1/auth/login", "", map[string]any{
		"username": "alice_real",
		"password": "newpass100",
	})
	if c != http.StatusOK {
		t.Fatalf("expected 200 for final password login, got %d %s", c, finalLoginBody)
	}
	_ = json.Unmarshal(finalLoginBody, &newLoginResp)

	// 8. Logout (200, subsequent refresh fails 401)
	if c, logoutBody := hProd.doReq(http.MethodPost, "/v1/auth/logout", newLoginResp.Token, map[string]any{
		"refresh_token": newLoginResp.RefreshToken,
	}); c != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d %s", c, logoutBody)
	}
	if c, refAfterLogout := hProd.doReq(http.MethodPost, "/v1/auth/refresh", "", map[string]any{
		"refresh_token": newLoginResp.RefreshToken,
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected 401 on refresh after logout, got %d %s", c, refAfterLogout)
	}
}

func TestArtifactAudioAndWebMSafeInlineMediaAndRange(t *testing.T) {
	h := newTestHarness(t, true, 0)
	meTok := h.issueHuman("u_me", "Me")

	if c, b := h.doReq(http.MethodPost, "/v1/rooms", meTok, map[string]any{
		"room_id": "room_media_c",
		"title":   "Media Phase C",
	}); c != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", c, b)
	}

	uploadRaw := func(ct, fn string, payload []byte) (string, string) {
		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/v1/rooms/room_media_c/artifacts", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+meTok)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-Filename", fn)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("upload artifact %s: %v", fn, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 upload for %s, got %d %s", fn, resp.StatusCode, b)
		}
		var res struct {
			URL         string `json:"url"`
			ContentType string `json:"content_type"`
		}
		_ = json.Unmarshal(b, &res)
		return res.URL, res.ContentType
	}

	inlineCases := []struct {
		name        string
		contentType string
		filename    string
		payload     []byte
	}{
		{
			name:        "audio/webm with codecs param",
			contentType: "audio/webm;codecs=opus",
			filename:    "voice.webm",
			payload:     []byte("0123456789abcdef-webm-opus"),
		},
		{
			name:        "audio/webm uppercase with spaces",
			contentType: "Audio/WebM ; codecs=opus",
			filename:    "voice-upper.webm",
			payload:     []byte("ABCDEFGHijklmnop-webm-upper"),
		},
		{
			name:        "audio/ogg",
			contentType: "audio/ogg",
			filename:    "voice.ogg",
			payload:     []byte("OggS0123456789abcdef"),
		},
		{
			name:        "audio/wav",
			contentType: "audio/wav",
			filename:    "clip.wav",
			payload:     []byte("RIFF0123WAVEfmt "),
		},
		{
			name:        "audio/x-wav",
			contentType: "audio/x-wav",
			filename:    "clip-x.wav",
			payload:     []byte("RIFF9876WAVEfmt "),
		},
		{
			name:        "audio/mp4",
			contentType: "audio/mp4",
			filename:    "voice.m4a",
			payload:     []byte("\x00\x00\x00\x18ftypM4A "),
		},
		{
			name:        "audio/mpeg",
			contentType: "audio/mpeg",
			filename:    "track.mp3",
			payload:     []byte("ID3\x03\x00\x00\x00\x00\x00\x00mp3data"),
		},
		{
			name:        "video/webm",
			contentType: "video/webm",
			filename:    "clip.webm",
			payload:     []byte("\x1a\x45\xdf\xa3webmvideo-payload"),
		},
	}

	for _, tc := range inlineCases {
		t.Run(tc.name, func(t *testing.T) {
			artURL, respCT := uploadRaw(tc.contentType, tc.filename, tc.payload)
			if respCT != tc.contentType {
				t.Fatalf("upload content_type mismatch: got %q want %q", respCT, tc.contentType)
			}

			// Full GET -> 200, inline, nosniff, Content-Type preserved
			fullReq, _ := http.NewRequest(http.MethodGet, h.ts.URL+artURL, nil)
			fullReq.Header.Set("Authorization", "Bearer "+meTok)
			fullResp, err := http.DefaultClient.Do(fullReq)
			if err != nil {
				t.Fatalf("download %s: %v", tc.name, err)
			}
			fullBody, _ := io.ReadAll(fullResp.Body)
			_ = fullResp.Body.Close()
			if fullResp.StatusCode != http.StatusOK {
				t.Fatalf("expected 200, got %d", fullResp.StatusCode)
			}
			if cd := fullResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
				t.Fatalf("expected inline Content-Disposition for %q, got %q", tc.contentType, cd)
			}
			if nosniff := fullResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
				t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", nosniff)
			}
			if gotCT := fullResp.Header.Get("Content-Type"); gotCT != tc.contentType {
				t.Fatalf("expected Content-Type %q, got %q", tc.contentType, gotCT)
			}
			if !bytes.Equal(fullBody, tc.payload) {
				t.Fatalf("body mismatch: got %q want %q", fullBody, tc.payload)
			}

			// Range GET (bytes=0-7) -> 206 Partial Content, inline, nosniff, 8 bytes
			rngReq, _ := http.NewRequest(http.MethodGet, h.ts.URL+artURL, nil)
			rngReq.Header.Set("Authorization", "Bearer "+meTok)
			rngReq.Header.Set("Range", "bytes=0-7")
			rngResp, err := http.DefaultClient.Do(rngReq)
			if err != nil {
				t.Fatalf("range download %s: %v", tc.name, err)
			}
			rngBody, _ := io.ReadAll(rngResp.Body)
			_ = rngResp.Body.Close()
			if rngResp.StatusCode != http.StatusPartialContent {
				t.Fatalf("expected 206 Partial Content for %s, got %d", tc.name, rngResp.StatusCode)
			}
			if cd := rngResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
				t.Fatalf("expected inline Content-Disposition on 206 for %q, got %q", tc.contentType, cd)
			}
			if nosniff := rngResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
				t.Fatalf("expected nosniff on 206, got %q", nosniff)
			}
			if !bytes.Equal(rngBody, tc.payload[:8]) {
				t.Fatalf("range body mismatch: got %q want %q", rngBody, tc.payload[:8])
			}
		})
	}

	// Multipart upload with audio/webm;codecs=opus preserves Content-Type and inline Range 206
	t.Run("multipart audio/webm;codecs=opus", func(t *testing.T) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", `form-data; name="file"; filename="note.webm"`)
		hdr.Set("Content-Type", "audio/webm;codecs=opus")
		pw, err := mw.CreatePart(hdr)
		if err != nil {
			t.Fatalf("CreatePart: %v", err)
		}
		payload := []byte("MULTIPART-WEBM-OPUS-DATA")
		_, _ = pw.Write(payload)
		_ = mw.Close()

		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/v1/rooms/room_media_c/artifacts", &buf)
		req.Header.Set("Authorization", "Bearer "+meTok)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("multipart upload: %v", err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 multipart upload, got %d %s", resp.StatusCode, b)
		}
		var res struct {
			URL         string `json:"url"`
			ContentType string `json:"content_type"`
		}
		_ = json.Unmarshal(b, &res)
		if res.ContentType != "audio/webm;codecs=opus" {
			t.Fatalf("expected content_type audio/webm;codecs=opus, got %q", res.ContentType)
		}

		rngReq, _ := http.NewRequest(http.MethodGet, h.ts.URL+res.URL, nil)
		rngReq.Header.Set("Authorization", "Bearer "+meTok)
		rngReq.Header.Set("Range", "bytes=0-7")
		rngResp, err := http.DefaultClient.Do(rngReq)
		if err != nil {
			t.Fatalf("multipart range download: %v", err)
		}
		rngBody, _ := io.ReadAll(rngResp.Body)
		_ = rngResp.Body.Close()
		if rngResp.StatusCode != http.StatusPartialContent {
			t.Fatalf("expected 206, got %d", rngResp.StatusCode)
		}
		if cd := rngResp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
			t.Fatalf("expected inline Content-Disposition, got %q", cd)
		}
		if nosniff := rngResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
			t.Fatalf("expected nosniff, got %q", nosniff)
		}
		if !bytes.Equal(rngBody, payload[:8]) {
			t.Fatalf("range body mismatch: got %q want %q", rngBody, payload[:8])
		}
	})

	// Unsafe / executable types MUST remain strictly attachment + nosniff
	unsafeCases := []struct {
		contentType string
		filename    string
		payload     []byte
	}{
		{"image/svg+xml", "icon.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
		{"text/html", "page.html", []byte(`<html><body><script>alert(1)</script></body></html>`)},
		{"text/html; charset=utf-8", "page2.html", []byte(`<h1>unsafe</h1>`)},
		{"application/javascript", "run.js", []byte(`alert(1);`)},
	}
	for _, tc := range unsafeCases {
		t.Run("unsafe_"+tc.contentType, func(t *testing.T) {
			artURL, _ := uploadRaw(tc.contentType, tc.filename, tc.payload)
			req, _ := http.NewRequest(http.MethodGet, h.ts.URL+artURL, nil)
			req.Header.Set("Authorization", "Bearer "+meTok)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("download unsafe %s: %v", tc.contentType, err)
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
				t.Fatalf("expected attachment Content-Disposition for %q, got %q", tc.contentType, cd)
			}
			if nosniff := resp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
				t.Fatalf("expected X-Content-Type-Options: nosniff for %q, got %q", tc.contentType, nosniff)
			}
		})
	}
}

func TestMessageRecallAndEditHTTP(t *testing.T) {
	h := newTestHarness(t, true, 0)
	ctx := context.Background()

	adminTok := h.issueHuman("u_admin", "Admin")
	aliceTok := h.issueHuman("u_alice", "Alice")
	bobTok := h.issueHuman("u_bob", "Bob")

	_, err := h.kernel.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_http_re",
		Name:        "HTTP Recall Edit",
		Members: []domain.RoomMember{
			{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
			{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	// Alice sends msg1 (to recall) and msg2 (to edit)
	st, b := h.doReq(http.MethodPost, "/v1/rooms/room_http_re/events", aliceTok, map[string]any{
		"text":          "will be recalled",
		"client_msg_id": "m1",
		"payload": map[string]any{
			"media":     map[string]any{"url": "/v1/rooms/room_http_re/artifacts/pic1"},
			"file_card": map[string]any{"name": "doc.pdf"},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("post m1: %d %s", st, b)
	}
	var post1 struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(b, &post1)
	seq1 := post1.Events[0].Seq

	st, b = h.doReq(http.MethodPost, "/v1/rooms/room_http_re/events", aliceTok, map[string]any{
		"text":          "original draft",
		"client_msg_id": "m2",
	})
	if st != http.StatusOK {
		t.Fatalf("post m2: %d %s", st, b)
	}
	var post2 struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(b, &post2)
	seq2 := post2.Events[0].Seq

	// Bob marks seq1 read -> unread = 1
	st, b = h.doReq(http.MethodPost, "/v1/rooms/room_http_re/read", bobTok, map[string]any{"read_visible_seq": seq1})
	if st != http.StatusOK {
		t.Fatalf("mark read: %d %s", st, b)
	}

	// Non-author non-admin Bob recall -> 403
	st, b = h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_http_re/events/%d/recall", seq1), bobTok, map[string]any{})
	if st != http.StatusForbidden {
		t.Fatalf("expected 403 for non-author non-admin recall, got %d %s", st, b)
	}

	// Alice recalls seq1 within window -> 200
	st, b = h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_http_re/events/%d/recall", seq1), aliceTok, map[string]any{
		"client_msg_id": "recall-idem-1",
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 author recall, got %d %s", st, b)
	}
	var recResp1 struct {
		Event     domain.RoomEvent `json:"event"`
		TargetSeq int64            `json:"target_seq"`
	}
	_ = json.Unmarshal(b, &recResp1)
	if recResp1.TargetSeq != seq1 || recResp1.Event.Kind != domain.EventChatRecalled {
		t.Fatalf("unexpected recall response: %+v", recResp1)
	}

	// Recall idempotency with same client_msg_id -> 200, same seq
	st, b = h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_http_re/events/%d/recall", seq1), aliceTok, map[string]any{
		"client_msg_id": "recall-idem-1",
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 idempotent recall, got %d %s", st, b)
	}
	var recResp2 struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(b, &recResp2)
	if recResp2.Event.Seq != recResp1.Event.Seq {
		t.Fatalf("expected idempotent recall seq=%d, got %d", recResp1.Event.Seq, recResp2.Event.Seq)
	}

	// Edit after recall -> 409
	st, b = h.doReq(http.MethodPatch, fmt.Sprintf("/v1/rooms/room_http_re/events/%d", seq1), aliceTok, map[string]any{
		"text": "too late",
	})
	if st != http.StatusConflict {
		t.Fatalf("expected 409 edit after recall, got %d %s", st, b)
	}

	// Non-author edit -> 403
	st, b = h.doReq(http.MethodPatch, fmt.Sprintf("/v1/rooms/room_http_re/events/%d", seq2), bobTok, map[string]any{
		"text": "hijack",
	})
	if st != http.StatusForbidden {
		t.Fatalf("expected 403 non-author edit, got %d %s", st, b)
	}

	// Author edit -> 200
	st, b = h.doReq(http.MethodPatch, fmt.Sprintf("/v1/rooms/room_http_re/events/%d", seq2), aliceTok, map[string]any{
		"text": "revised searchable text",
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 author edit, got %d %s", st, b)
	}

	// Bob's unread count must still be 1 (seq2 only), unchanged by silent recall/edit
	st, b = h.doReq(http.MethodGet, "/v1/me/sync", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("me/sync before oldEv: %d %s", st, b)
	}
	var meSyncBefore struct {
		Rooms []struct {
			Room        domain.Room `json:"room"`
			UnreadCount int64       `json:"unread_count"`
		} `json:"rooms"`
	}
	_ = json.Unmarshal(b, &meSyncBefore)
	if len(meSyncBefore.Rooms) != 1 || meSyncBefore.Rooms[0].UnreadCount != 1 || meSyncBefore.Rooms[0].Room.LastVisibleSeq != seq2 {
		t.Fatalf("expected Bob unread_count=1 LastVisibleSeq=%d, got %+v", seq2, meSyncBefore.Rooms)
	}

	// Old event past RecallWindow: author gets 400, admin gets 200
	oldEv, _, err := h.drivers.Store.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_default",
		RoomID:      "room_http_re",
		Kind:        domain.EventChatMessage,
		ActorID:     "u_alice",
		ActorName:   "Alice",
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		CreatedAtMs: time.Now().Add(-5 * time.Minute).UnixMilli(),
		Payload:     map[string]any{"text": "expired recall msg"},
	}, true)
	if err != nil {
		t.Fatalf("append old event: %v", err)
	}
	st, b = h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_http_re/events/%d/recall", oldEv.Seq), aliceTok, nil)
	if st != http.StatusBadRequest {
		t.Fatalf("expected 400 recall window expired, got %d %s", st, b)
	}
	st, b = h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_http_re/events/%d/recall", oldEv.Seq), adminTok, nil)
	if st != http.StatusOK {
		t.Fatalf("expected 200 admin recall past window, got %d %s", st, b)
	}

	// Bob's unread count must reflect oldEv.Seq - seq1, unchanged by silent admin recall
	st, b = h.doReq(http.MethodGet, "/v1/me/sync", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("me/sync: %d %s", st, b)
	}
	var meSync struct {
		Rooms []struct {
			Room        domain.Room `json:"room"`
			UnreadCount int64       `json:"unread_count"`
		} `json:"rooms"`
	}
	_ = json.Unmarshal(b, &meSync)
	if len(meSync.Rooms) != 1 || meSync.Rooms[0].UnreadCount != oldEv.Seq-seq1 || meSync.Rooms[0].Room.LastVisibleSeq != oldEv.Seq {
		t.Fatalf("expected Bob unread_count=%d LastVisibleSeq=%d (silent recall/edit), got %+v", oldEv.Seq-seq1, oldEv.Seq, meSync.Rooms)
	}

	// Verify /sync redacts seq1 and reflects edited seq2
	st, b = h.doReq(http.MethodGet, "/v1/rooms/room_http_re/sync", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("sync: %d %s", st, b)
	}
	var syncResp domain.RoomSyncResponse
	_ = json.Unmarshal(b, &syncResp)
	bySeq := map[int64]domain.RoomEvent{}
	for _, ev := range syncResp.Events {
		bySeq[ev.Seq] = ev
	}
	if bySeq[seq1].Payload["text"] != "" || bySeq[seq1].Payload["media"] != nil || bySeq[seq1].Payload["file_card"] != nil || bySeq[seq1].Payload["recalled"] != true {
		t.Fatalf("expected seq1 redacted on /sync, got %+v", bySeq[seq1])
	}
	if bySeq[seq2].Payload["text"] != "revised searchable text" || bySeq[seq2].Payload["edited"] != true {
		t.Fatalf("expected seq2 edited on /sync, got %+v", bySeq[seq2])
	}

	// Verify search matches edited text and excludes recalled text
	st, b = h.doReq(http.MethodGet, "/v1/search/messages?q=revised+searchable", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("search edited: %d %s", st, b)
	}
	var sr struct {
		Results []kernel.SearchMessageResult `json:"results"`
	}
	_ = json.Unmarshal(b, &sr)
	if len(sr.Results) != 1 || sr.Results[0].Seq != seq2 || sr.Results[0].Text != "revised searchable text" {
		t.Fatalf("unexpected search edited results: %+v", sr.Results)
	}
	st, b = h.doReq(http.MethodGet, "/v1/search/messages?q=will+be+recalled", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("search recalled: %d %s", st, b)
	}
	var srRec struct {
		Results []kernel.SearchMessageResult `json:"results"`
	}
	_ = json.Unmarshal(b, &srRec)
	if len(srRec.Results) != 0 {
		t.Fatalf("recalled text must not be returned by search, got %+v", srRec.Results)
	}
}

func TestReversePaginationAndCrossRoomSearchIsolationHTTP(t *testing.T) {
	h := newTestHarness(t, true, 0)
	ctx := context.Background()

	aliceTok := h.issueHuman("u_alice", "Alice")
	bobTok := h.issueHuman("u_bob", "Bob")

	if _, err := h.kernel.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_pub",
		Name:        "Public Team",
		Members: []domain.RoomMember{
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman},
		},
	}); err != nil {
		t.Fatalf("CreateRoom pub: %v", err)
	}
	if _, err := h.kernel.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_secret",
		Name:        "Bob Vault",
		Members: []domain.RoomMember{
			{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman, IsAdmin: true},
		},
	}); err != nil {
		t.Fatalf("CreateRoom secret: %v", err)
	}

	// Post 122 messages in room_pub
	for i := 1; i <= 122; i++ {
		tok := aliceTok
		if i%3 == 0 {
			tok = bobTok
		}
		st, b := h.doReq(http.MethodPost, "/v1/rooms/room_pub/events", tok, map[string]any{
			"text": fmt.Sprintf("timeline item %03d", i),
		})
		if st != http.StatusOK {
			t.Fatalf("post %d: %d %s", i, st, b)
		}
	}
	// Recall seq 15 (Bob) and edit seq 16 (Alice) AFTER seq 122
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/room_pub/events/15/recall", bobTok, nil); st != http.StatusOK {
		t.Fatalf("recall 15: %d %s", st, b)
	}
	if st, b := h.doReq(http.MethodPatch, "/v1/rooms/room_pub/events/16", aliceTok, map[string]any{
		"text": "needle edited item 016",
	}); st != http.StatusOK {
		t.Fatalf("edit 16: %d %s", st, b)
	}

	// Bob posts private needle in unjoined room_secret
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/room_secret/events", bobTok, map[string]any{
		"text": "needle vaultsecret",
	}); st != http.StatusOK {
		t.Fatalf("post room_secret: %d %s", st, b)
	}

	// Reverse paginate room_pub (124 total events: 122 msgs + 1 recall + 1 edit)
	var collected []domain.RoomEvent
	seenSeqs := map[int64]bool{}

	st, b := h.doReq(http.MethodGet, "/v1/rooms/room_pub/sync?before_seq=0&limit=50", aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("page 1: %d %s", st, b)
	}
	var p1 domain.RoomSyncResponse
	_ = json.Unmarshal(b, &p1)
	if !p1.HasMore || len(p1.Events) != 50 || p1.OldestSeq != 75 || p1.Events[49].Seq != 124 {
		t.Fatalf("page 1 unexpected: hasMore=%v len=%d oldest=%d last=%d", p1.HasMore, len(p1.Events), p1.OldestSeq, p1.Events[len(p1.Events)-1].Seq)
	}

	st, b = h.doReq(http.MethodGet, fmt.Sprintf("/v1/rooms/room_pub/sync?before_seq=%d&limit=50", p1.OldestSeq), aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("page 2: %d %s", st, b)
	}
	var p2 domain.RoomSyncResponse
	_ = json.Unmarshal(b, &p2)
	if !p2.HasMore || len(p2.Events) != 50 || p2.OldestSeq != 25 || p2.Events[49].Seq != 74 {
		t.Fatalf("page 2 unexpected: hasMore=%v len=%d oldest=%d", p2.HasMore, len(p2.Events), p2.OldestSeq)
	}

	st, b = h.doReq(http.MethodGet, fmt.Sprintf("/v1/rooms/room_pub/sync?before_seq=%d&limit=50", p2.OldestSeq), aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("page 3: %d %s", st, b)
	}
	var p3 domain.RoomSyncResponse
	_ = json.Unmarshal(b, &p3)
	if p3.HasMore || len(p3.Events) != 24 || p3.OldestSeq != 1 || p3.Events[23].Seq != 24 {
		t.Fatalf("page 3 unexpected: hasMore=%v len=%d oldest=%d", p3.HasMore, len(p3.Events), p3.OldestSeq)
	}

	// Reassemble chronological order: p3 + p2 + p1 and verify contiguous 1..124 with no duplicates
	collected = append(collected, p3.Events...)
	collected = append(collected, p2.Events...)
	collected = append(collected, p1.Events...)
	if len(collected) != 124 {
		t.Fatalf("expected 124 total events across reverse pages, got %d", len(collected))
	}
	for i, ev := range collected {
		expectedSeq := int64(i + 1)
		if ev.Seq != expectedSeq || seenSeqs[ev.Seq] {
			t.Fatalf("sequence discontinuity or duplicate at idx=%d: got seq=%d want=%d", i, ev.Seq, expectedSeq)
		}
		seenSeqs[ev.Seq] = true
	}
	if collected[14].Seq != 15 || collected[14].Payload["text"] != "" || collected[14].Payload["recalled"] != true {
		t.Fatalf("expected seq 15 redacted in oldest page, got %+v", collected[14])
	}
	if collected[15].Seq != 16 || collected[15].Payload["text"] != "needle edited item 016" || collected[15].Payload["edited"] != true {
		t.Fatalf("expected seq 16 hydrated in oldest page, got %+v", collected[15])
	}

	// Cross-room search isolation
	st, b = h.doReq(http.MethodGet, "/v1/search/messages?room_id=room_secret&q=vaultsecret", aliceTok, nil)
	if st != http.StatusForbidden {
		t.Fatalf("expected 403 for non-member searching room_secret, got %d %s", st, b)
	}
	st, b = h.doReq(http.MethodGet, "/v1/search/messages?q=vaultsecret", aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("global search Alice: %d %s", st, b)
	}
	var srAliceSecret struct {
		Results []kernel.SearchMessageResult `json:"results"`
	}
	_ = json.Unmarshal(b, &srAliceSecret)
	if len(srAliceSecret.Results) != 0 {
		t.Fatalf("expected 0 results for unjoined room secret, got %+v", srAliceSecret.Results)
	}

	// Alice searches "needle" -> sees only room_pub seq 16 (edited), NOT room_secret
	st, b = h.doReq(http.MethodGet, "/v1/search/messages?q=needle", aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("search needle Alice: %d %s", st, b)
	}
	var srAliceNeedle struct {
		Results []kernel.SearchMessageResult `json:"results"`
	}
	_ = json.Unmarshal(b, &srAliceNeedle)
	if len(srAliceNeedle.Results) != 1 || srAliceNeedle.Results[0].RoomID != "room_pub" || srAliceNeedle.Results[0].Seq != 16 {
		t.Fatalf("expected only room_pub seq 16 for Alice, got %+v", srAliceNeedle.Results)
	}

	// Bob searches "needle" -> sees BOTH room_secret and room_pub, ordered newest-first, filterable by actor_id
	st, b = h.doReq(http.MethodGet, "/v1/search/messages?q=needle&actor_id=u_bob", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("search needle Bob filtered by actor_id: %d %s", st, b)
	}
	var srBobFiltered struct {
		Results []kernel.SearchMessageResult `json:"results"`
	}
	_ = json.Unmarshal(b, &srBobFiltered)
	if len(srBobFiltered.Results) != 1 || srBobFiltered.Results[0].RoomID != "room_secret" {
		t.Fatalf("expected only Bob's room_secret msg with actor_id=u_bob, got %+v", srBobFiltered.Results)
	}
}

func TestCORSAllowlistAndHealthServiceName(t *testing.T) {
	newCORSServer := func(origins []string) *api.Server {
		t.Helper()
		store := memory.NewStore()
		drivers := &ports.Drivers{
			Store:  store,
			Cache:  memory.NewCache(),
			Broker: memory.NewBroker(),
		}
		k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
		if err != nil {
			t.Fatalf("kernel.New: %v", err)
		}
		a, err := auth.NewAuthenticator(store, []byte("test-production-secret-32-bytes!!"), false)
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		srv, err := api.NewServer(k, a, api.ServerOptions{
			ArtifactDir:        t.TempDir(),
			CORSAllowedOrigins: origins,
		})
		if err != nil {
			t.Fatalf("api.NewServer: %v", err)
		}
		t.Cleanup(func() {
			_ = srv.Close()
			_ = k.Close()
			_ = drivers.Close()
		})
		return srv
	}

	// 1. Default empty allowlist -> wildcard "*" and /healthz reports agentic-im-server.
	defaultSrv := newCORSServer(nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("Origin", "https://any.example.com")
	defaultSrv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected wildcard Access-Control-Allow-Origin='*', got %q", got)
	}
	var healthResp struct {
		OK      bool   `json:"ok"`
		Service string `json:"service"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &healthResp); err != nil {
		t.Fatalf("decode /healthz: %v", err)
	}
	if !healthResp.OK || healthResp.Service != "agentic-im-server" {
		t.Fatalf("expected service=agentic-im-server ok=true, got %+v", healthResp)
	}

	// Explicit "*" entry also behaves as wildcard.
	starSrv := newCORSServer([]string{"https://app.example.com", "*"})
	recStar := httptest.NewRecorder()
	reqStar := httptest.NewRequest(http.MethodOptions, "/healthz", nil)
	reqStar.Header.Set("Origin", "https://other.example.com")
	starSrv.ServeHTTP(recStar, reqStar)
	if recStar.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on OPTIONS, got %d", recStar.Code)
	}
	if got := recStar.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("expected wildcard Access-Control-Allow-Origin='*' when '*' configured, got %q", got)
	}

	// 2. Explicit allowlist: allowed origin echoed + Vary: Origin; disallowed/missing omitted + Vary: Origin.
	strictSrv := newCORSServer([]string{"  https://chat.example.com  ", "", "http://localhost:5173"})

	for _, method := range []string{http.MethodGet, http.MethodOptions} {
		// Allowed origin
		recAllow := httptest.NewRecorder()
		reqAllow := httptest.NewRequest(method, "/healthz", nil)
		reqAllow.Header.Set("Origin", "https://chat.example.com")
		strictSrv.ServeHTTP(recAllow, reqAllow)
		if got := recAllow.Header().Get("Access-Control-Allow-Origin"); got != "https://chat.example.com" {
			t.Fatalf("%s allowed origin: expected echoed ACAO, got %q", method, got)
		}
		if got := recAllow.Header().Get("Vary"); got != "Origin" {
			t.Fatalf("%s allowed origin: expected Vary='Origin', got %q", method, got)
		}

		// Disallowed origin
		recDeny := httptest.NewRecorder()
		reqDeny := httptest.NewRequest(method, "/healthz", nil)
		reqDeny.Header.Set("Origin", "https://evil.example.com")
		strictSrv.ServeHTTP(recDeny, reqDeny)
		if got := recDeny.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("%s disallowed origin: expected empty ACAO, got %q", method, got)
		}
		if got := recDeny.Header().Get("Vary"); got != "Origin" {
			t.Fatalf("%s disallowed origin: expected Vary='Origin', got %q", method, got)
		}
	}

	// Missing Origin header
	recNoOrigin := httptest.NewRecorder()
	reqNoOrigin := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	strictSrv.ServeHTTP(recNoOrigin, reqNoOrigin)
	if got := recNoOrigin.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("missing origin: expected empty ACAO, got %q", got)
	}
	if got := recNoOrigin.Header().Get("Vary"); got != "Origin" {
		t.Fatalf("missing origin: expected Vary='Origin', got %q", got)
	}
}

func TestDeleteAppEntityAPIAndAutoEntityID(t *testing.T) {
	h := newTestHarness(t, true, 0)
	adminTok := h.issueHuman("u_admin", "Admin")
	creatorTok := h.issueHuman("u_creator", "Creator")
	otherTok := h.issueHuman("u_other", "Other")

	_, botBody := h.doReq(http.MethodPost, "/v1/bots", adminTok, map[string]any{"name": "EntityBot"})
	var botRes struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(botBody, &botRes)

	if c, body := h.doReq(http.MethodPost, "/v1/rooms", adminTok, domain.Room{
		RoomID: "room_api_del_ent",
		Name:   "API Delete Entity Room",
		Members: []domain.RoomMember{
			{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_creator", Name: "Creator", Kind: domain.ActorHuman},
			{ID: "u_other", Name: "Other", Kind: domain.ActorHuman},
		},
	}); c != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", c, body)
	}
	if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_api_del_ent/bots/"+botRes.Bot.BotID, adminTok, map[string]any{
		"delivery_scope": "mention_only",
		"app_capability": "write_only",
	}); c != http.StatusOK {
		t.Fatalf("mount bot failed: %d %s", c, body)
	}

	spec := domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "notes_app",
		Name:                 "Notes",
		Version:              1,
		Fields:               []domain.AppField{{Key: "title", Label: "Title", Type: "string"}},
		FSM:                  domain.AppFSM{Initial: "open", States: []string{"open", "done"}},
		RBAC:                 domain.AppRBAC{Delete: []string{"creator", "room_admin", "authorized_bot"}},
		AuthorizedWriterBots: []string{botRes.Bot.BotID},
	}
	if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_api_del_ent/apps", adminTok, map[string]any{
		"spec": spec,
	}); c != http.StatusCreated {
		t.Fatalf("install app failed: %d %s", c, body)
	}

	upsertEmptyID := func(tok, title string) string {
		t.Helper()
		c, body := h.doReq(http.MethodPost, "/v1/rooms/room_api_del_ent/apps/notes_app/entities", tok, map[string]any{
			"entity": map[string]any{
				"entity_id": "",
				"fields":    map[string]any{"title": title},
			},
		})
		if c != http.StatusOK {
			t.Fatalf("upsert entity failed: %d %s", c, body)
		}
		var res struct {
			Entity domain.AppEntity `json:"entity"`
		}
		_ = json.Unmarshal(body, &res)
		if !strings.HasPrefix(res.Entity.EntityID, "ent_") || len(res.Entity.EntityID) < 8 {
			t.Fatalf("expected auto-generated ent_... entity_id, got %q", res.Entity.EntityID)
		}
		return res.Entity.EntityID
	}

	entCreator := upsertEmptyID(creatorTok, "by-creator")
	entAdmin := upsertEmptyID(creatorTok, "for-admin-del")
	entBot := upsertEmptyID(creatorTok, "for-bot-del")

	c, syncBeforeBody := h.doReq(http.MethodGet, "/v1/rooms/room_api_del_ent/sync?after_seq=0", adminTok, nil)
	if c != http.StatusOK {
		t.Fatalf("sync before failed: %d %s", c, syncBeforeBody)
	}
	var syncBefore domain.RoomSyncResponse
	_ = json.Unmarshal(syncBeforeBody, &syncBefore)
	seqBefore := syncBefore.Room.LastSeq

	// Unauthorized member -> 403
	if c, body := h.doReq(http.MethodDelete, "/v1/rooms/room_api_del_ent/apps/notes_app/entities/"+entCreator, otherTok, nil); c != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized member delete, got %d %s", c, body)
	}

	// Creator deletes own entity -> 200 with Seq=0, deleted=true, state_only=true
	c, delBody := h.doReq(http.MethodDelete, "/v1/rooms/room_api_del_ent/apps/notes_app/entities/"+entCreator, creatorTok, nil)
	if c != http.StatusOK {
		t.Fatalf("expected 200 for creator delete, got %d %s", c, delBody)
	}
	var delResp struct {
		Deleted  bool             `json:"deleted"`
		EntityID string           `json:"entity_id"`
		Event    domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(delBody, &delResp)
	if !delResp.Deleted || delResp.EntityID != entCreator || delResp.Event.Seq != 0 ||
		delResp.Event.Kind != domain.EventAppStatePatched ||
		delResp.Event.Payload["deleted"] != true || delResp.Event.Payload["state_only"] != true {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}

	// Admin deletes entity -> 200
	if c, body := h.doReq(http.MethodDelete, "/v1/rooms/room_api_del_ent/apps/notes_app/entities/"+entAdmin, adminTok, nil); c != http.StatusOK {
		t.Fatalf("expected 200 for admin delete, got %d %s", c, body)
	}

	// Authorized bot deletes entity -> 200
	if c, body := h.doReq(http.MethodDelete, "/v1/rooms/room_api_del_ent/apps/notes_app/entities/"+entBot, botRes.BotKey, nil); c != http.StatusOK {
		t.Fatalf("expected 200 for authorized_bot delete, got %d %s", c, body)
	}

	// Repeat delete -> 404
	if c, body := h.doReq(http.MethodDelete, "/v1/rooms/room_api_del_ent/apps/notes_app/entities/"+entCreator, adminTok, nil); c != http.StatusNotFound {
		t.Fatalf("expected 404 for missing entity delete, got %d %s", c, body)
	}

	// Verify room.LastSeq unchanged and entities empty
	c, syncAfterBody := h.doReq(http.MethodGet, "/v1/rooms/room_api_del_ent/sync?after_seq=0", adminTok, nil)
	if c != http.StatusOK {
		t.Fatalf("sync after failed: %d %s", c, syncAfterBody)
	}
	var syncAfter domain.RoomSyncResponse
	_ = json.Unmarshal(syncAfterBody, &syncAfter)
	if syncAfter.Room.LastSeq != seqBefore {
		t.Fatalf("expected room.LastSeq unchanged (%d), got %d", seqBefore, syncAfter.Room.LastSeq)
	}
	if len(syncAfter.Room.AppEntities["notes_app"]) != 0 {
		t.Fatalf("expected 0 remaining entities, got %d", len(syncAfter.Room.AppEntities["notes_app"]))
	}
}

func newTestHarnessWithDriver(t *testing.T, driver string) *testHarness {
	t.Helper()
	var store ports.EventStore
	var err error
	if driver == "memory" {
		store = memory.NewStore()
	} else {
		store, err = pebble.Open(t.TempDir())
		if err != nil {
			t.Fatalf("open pebble: %v", err)
		}
	}
	drivers := &ports.Drivers{
		Store:  store,
		Cache:  memory.NewCache(),
		Broker: memory.NewBroker(),
	}
	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("new kernel: %v", err)
	}
	a, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactDir: t.TempDir(),
		WS: api.WSConfig{
			ReadTimeout:  15 * time.Second,
			WriteTimeout: 5 * time.Second,
			PingInterval: 10 * time.Second,
		},
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
		_ = k.Close()
		_ = drivers.Close()
	})
	return &testHarness{t: t, drivers: drivers, kernel: k, auth: a, srv: srv, ts: ts}
}

func TestInlineA2UIMessageActionAndPatchAPI(t *testing.T) {
	validTemplate := map[string]any{
		"type": "Column",
		"gap":  6,
		"children": []any{
			map[string]any{"type": "Text", "value": "{{data.title}}", "weight": "bold"},
			map[string]any{"type": "Badge", "value": "{{data.state}}"},
			map[string]any{
				"type":  "Button",
				"label": "Choose",
				"action": map[string]any{
					"type":      "bot_action",
					"action_id": "pick_option",
				},
			},
		},
	}

	for _, driver := range []string{"memory", "pebble"} {
		t.Run(driver, func(t *testing.T) {
			h := newTestHarnessWithDriver(t, driver)
			adminTok := h.issueHuman("u_admin", "Admin")
			aliceTok := h.issueHuman("u_alice", "Alice")

			// Create authoring Bot and an unrelated Bot.
			c, botBody := h.doReq(http.MethodPost, "/v1/bots", adminTok, map[string]any{"name": "CardBot"})
			if c != http.StatusCreated {
				t.Fatalf("create CardBot failed: %d %s", c, botBody)
			}
			var authorBot struct {
				Bot    domain.BotAccount `json:"bot"`
				BotKey string            `json:"bot_key"`
			}
			_ = json.Unmarshal(botBody, &authorBot)

			c, otherBotBody := h.doReq(http.MethodPost, "/v1/bots", aliceTok, map[string]any{"name": "OtherBot"})
			if c != http.StatusCreated {
				t.Fatalf("create OtherBot failed: %d %s", c, otherBotBody)
			}
			var otherBot struct {
				Bot    domain.BotAccount `json:"bot"`
				BotKey string            `json:"bot_key"`
			}
			_ = json.Unmarshal(otherBotBody, &otherBot)

			// Create room and mount both Bots (authoring Bot strictly in mention_only mode).
			if c, body := h.doReq(http.MethodPost, "/v1/rooms", adminTok, domain.Room{
				RoomID: "room_a2ui_api",
				Name:   "Inline A2UI API Room",
				Members: []domain.RoomMember{
					{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
					{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				},
			}); c != http.StatusCreated {
				t.Fatalf("create room failed: %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/bots/"+authorBot.Bot.BotID, adminTok, map[string]any{
				"delivery_scope": "mention_only",
				"app_capability": "none",
			}); c != http.StatusOK {
				t.Fatalf("mount author bot failed: %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/bots/"+otherBot.Bot.BotID, adminTok, map[string]any{
				"delivery_scope": "all_messages",
				"app_capability": "none",
			}); c != http.StatusOK {
				t.Fatalf("mount other bot failed: %d %s", c, body)
			}

			// 1. Disallowed components (including via Repeat.template) and URL bypasses must be rejected with 400.
			for _, bad := range []string{"Script", "HttpFetch"} {
				if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/events", authorBot.BotKey, map[string]any{
					"a2ui": map[string]any{
						"template": map[string]any{"type": bad, "value": "bad"},
						"data":     map[string]any{},
					},
				}); c != http.StatusBadRequest {
					t.Fatalf("expected 400 for disallowed component %q, got %d %s", bad, c, body)
				}
				if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/events", authorBot.BotKey, map[string]any{
					"a2ui": map[string]any{
						"template": map[string]any{
							"type":     "Repeat",
							"each":     "$.items",
							"template": map[string]any{"type": bad, "value": "bad"},
						},
						"data": map[string]any{},
					},
				}); c != http.StatusBadRequest {
					t.Fatalf("expected 400 for Repeat.template disallowed component %q, got %d %s", bad, c, body)
				}
			}
			for _, badURL := range []string{"{{$.a}}javascript:alert(1){{$.b}}", "vbscript:msgbox(1)", "blob:https://evil.test/1", "java\tscript:alert(1)"} {
				if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/events", authorBot.BotKey, map[string]any{
					"a2ui": map[string]any{
						"template": map[string]any{
							"type": "Repeat",
							"each": "$.items",
							"template": map[string]any{
								"type":  "ExternalLink",
								"label": "Bad",
								"url":   badURL,
							},
						},
						"data": map[string]any{},
					},
				}); c != http.StatusBadRequest {
					t.Fatalf("expected 400 for Repeat.template bad url %q, got %d %s", badURL, c, body)
				}
			}

			// 2. Author Bot posts inline A2UI message with empty text and omitted version -> normalized to 1.
			c, postBody := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/events", authorBot.BotKey, map[string]any{
				"a2ui": map[string]any{
					"template": validTemplate,
					"data":     map[string]any{"title": "Card One", "state": "initial"},
				},
			})
			if c != http.StatusOK {
				t.Fatalf("post inline a2ui failed: %d %s", c, postBody)
			}
			var postResp struct {
				Events []domain.RoomEvent `json:"events"`
			}
			_ = json.Unmarshal(postBody, &postResp)
			if len(postResp.Events) != 1 {
				t.Fatalf("expected 1 event, got %d", len(postResp.Events))
			}
			msgSeq := postResp.Events[0].Seq
			a2uiInitial, _ := postResp.Events[0].Payload["a2ui"].(map[string]any)
			if v, _ := a2uiInitial["version"].(float64); int64(v) != 1 {
				t.Fatalf("expected normalized version=1, got %#v", a2uiInitial)
			}

			// Record room.LastSeq before action & patch.
			c, syncBeforeBody := h.doReq(http.MethodGet, "/v1/rooms/room_a2ui_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync before failed: %d %s", c, syncBeforeBody)
			}
			var syncBefore domain.RoomSyncResponse
			_ = json.Unmarshal(syncBeforeBody, &syncBefore)
			seqBefore := syncBefore.Room.LastSeq

			// Open real WS connections for authoring Bot and human Alice.
			botWS := dialWS(t, h.ts.URL, "/v1/ws?workspace_id=ws_default", authorBot.BotKey)
			defer botWS.Close()
			aliceWS := dialWS(t, h.ts.URL, "/v1/ws?workspace_id=ws_default", aliceTok)
			defer aliceWS.Close()

			// 3. Unauthenticated action -> 401.
			actionPath := fmt.Sprintf("/v1/rooms/room_a2ui_api/events/%d/action", msgSeq)
			if c, _ := h.doReq(http.MethodPost, actionPath, "", map[string]any{"action": "pick_option"}); c != http.StatusUnauthorized {
				t.Fatalf("expected 401 for unauth action, got %d", c)
			}

			// 4. Alice triggers action (trying to spoof actor_id -> ignored, real identity stamped).
			c, actBody := h.doReq(http.MethodPost, actionPath, aliceTok, map[string]any{
				"actor_id": "u_admin",
				"action":   "pick_option",
				"payload":  map[string]any{"choice": "opt_b"},
			})
			if c != http.StatusOK {
				t.Fatalf("action failed: %d %s", c, actBody)
			}
			var actResp struct {
				OK         bool             `json:"ok"`
				TargetSeq  int64            `json:"target_seq"`
				Dispatched bool             `json:"dispatched"`
				Event      domain.RoomEvent `json:"event"`
			}
			_ = json.Unmarshal(actBody, &actResp)
			if !actResp.OK || !actResp.Dispatched || actResp.TargetSeq != msgSeq ||
				actResp.Event.Seq != 0 || actResp.Event.Kind != domain.EventA2UIMessageAction ||
				actResp.Event.ActorID != "u_alice" || actResp.Event.ActorName != "Alice" {
				t.Fatalf("unexpected action response: %+v", actResp)
			}

			// Authoring Bot receives BotDelivery over WS with IsMentioned=true and real Alice identity.
			deadline := time.Now().Add(3 * time.Second)
			gotBotAction := false
			for time.Now().Before(deadline) {
				raw, err := botWS.ReadText(time.Until(deadline))
				if err != nil {
					t.Fatalf("read botWS: %v", err)
				}
				var env struct {
					FrameType   string             `json:"frame_type"`
					IsMentioned bool               `json:"is_mentioned"`
					Payload     domain.BotDelivery `json:"payload"`
				}
				if err := json.Unmarshal(raw, &env); err != nil {
					continue
				}
				if env.FrameType == "delivery" && env.Payload.Event.Kind == domain.EventA2UIMessageAction {
					ev := env.Payload.Event
					if !env.IsMentioned || !env.Payload.IsMentioned || ev.Seq != 0 ||
						ev.ActorID != "u_alice" || ev.ActorName != "Alice" ||
						ev.Payload["actor_id"] != "u_alice" || ev.Payload["actor_name"] != "Alice" ||
						ev.Payload["action"] != "pick_option" || ev.Payload["target_bot_id"] != authorBot.Bot.BotID {
						t.Fatalf("unexpected bot WS action delivery: %+v", env)
					}
					if ver, _ := ev.Payload["a2ui_version"].(float64); int64(ver) != 1 {
						t.Fatalf("expected a2ui_version=1 in bot WS delivery, got %#v", ev.Payload["a2ui_version"])
					}
					gotBotAction = true
					break
				}
			}
			if !gotBotAction {
				t.Fatalf("author bot WS did not receive a2ui.message_action delivery")
			}

			// 5. PATCH /events/{seq}/a2ui-data authorization & CAS checks.
			patchPath := fmt.Sprintf("/v1/rooms/room_a2ui_api/events/%d/a2ui-data", msgSeq)
			if c, body := h.doReq(http.MethodPatch, patchPath, aliceTok, map[string]any{
				"data": map[string]any{"title": "hacked"},
			}); c != http.StatusForbidden {
				t.Fatalf("expected 403 for non-author non-admin patch, got %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPatch, patchPath, otherBot.BotKey, map[string]any{
				"data": map[string]any{"title": "hacked-by-bot"},
			}); c != http.StatusForbidden {
				t.Fatalf("expected 403 for non-author bot patch, got %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPatch, patchPath, authorBot.BotKey, map[string]any{
				"expected_version": 99,
				"data":             map[string]any{"title": "stale"},
			}); c != http.StatusConflict {
				t.Fatalf("expected 409 Conflict for wrong expected_version, got %d %s", c, body)
			}

			// 6. Author Bot patches data with expected_version=1 -> 200, version=2, Alice WS receives a2ui.message_patched (seq=0, state_only=true).
			c, patchBody := h.doReq(http.MethodPatch, patchPath, authorBot.BotKey, map[string]any{
				"expected_version": 1,
				"data":             map[string]any{"title": "Card One", "state": "active", "selected": "opt_b"},
			})
			if c != http.StatusOK {
				t.Fatalf("author bot patch failed: %d %s", c, patchBody)
			}
			var patchResp struct {
				Event     domain.RoomEvent `json:"event"`
				TargetSeq int64            `json:"target_seq"`
				A2UI      map[string]any   `json:"a2ui"`
			}
			_ = json.Unmarshal(patchBody, &patchResp)
			if patchResp.TargetSeq != msgSeq || patchResp.Event.Seq != 0 ||
				patchResp.Event.Kind != domain.EventA2UIMessagePatched ||
				patchResp.Event.Payload["state_only"] != true {
				t.Fatalf("unexpected patch HTTP response: %+v", patchResp)
			}
			if v, _ := patchResp.A2UI["version"].(float64); int64(v) != 2 {
				t.Fatalf("expected patched version=2, got %#v", patchResp.A2UI)
			}

			wsDeadline := time.Now().Add(3 * time.Second)
			gotHumanPatch := false
			for time.Now().Before(wsDeadline) {
				raw, err := aliceWS.ReadText(time.Until(wsDeadline))
				if err != nil {
					t.Fatalf("read aliceWS: %v", err)
				}
				var ev domain.RoomEvent
				if err := json.Unmarshal(raw, &ev); err != nil {
					continue
				}
				if ev.Kind == domain.EventA2UIMessagePatched {
					if ev.Seq != 0 || ev.Payload["state_only"] != true {
						t.Fatalf("unexpected human WS patch frame: %+v", ev)
					}
					ts, _ := ev.Payload["target_seq"].(float64)
					a2uiMap, _ := ev.Payload["a2ui"].(map[string]any)
					dataMap, _ := a2uiMap["data"].(map[string]any)
					ver, _ := a2uiMap["version"].(float64)
					if int64(ts) != msgSeq || int64(ver) != 2 || dataMap["selected"] != "opt_b" {
						t.Fatalf("unexpected human WS patch payload: %+v", ev.Payload)
					}
					gotHumanPatch = true
					break
				}
			}
			if !gotHumanPatch {
				t.Fatalf("human WS did not receive a2ui.message_patched")
			}

			// 7. Room admin can also patch with expected_version=2 -> version=3.
			c, adminPatchBody := h.doReq(http.MethodPatch, patchPath, adminTok, map[string]any{
				"expected_version": 2,
				"data":             map[string]any{"title": "Card One", "state": "closed", "selected": "opt_b"},
			})
			if c != http.StatusOK {
				t.Fatalf("admin patch failed: %d %s", c, adminPatchBody)
			}

			// 8. SyncRoom returns overlaid v3 a2ui.data and 0 LastSeq growth, while omitting room.message_a2ui.
			c, syncAfterBody := h.doReq(http.MethodGet, "/v1/rooms/room_a2ui_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync after failed: %d %s", c, syncAfterBody)
			}
			if strings.Contains(string(syncAfterBody), `"message_a2ui"`) {
				t.Fatalf("GET /v1/rooms/{id}/sync leaked message_a2ui field: %s", syncAfterBody)
			}
			var syncAfter domain.RoomSyncResponse
			_ = json.Unmarshal(syncAfterBody, &syncAfter)
			if syncAfter.Room.LastSeq != seqBefore {
				t.Fatalf("expected room.LastSeq unchanged (%d), got %d", seqBefore, syncAfter.Room.LastSeq)
			}
			if syncAfter.Room.MessageA2UI != nil {
				t.Fatalf("expected syncAfter.Room.MessageA2UI to be nil, got %#v", syncAfter.Room.MessageA2UI)
			}
			var found bool
			for _, ev := range syncAfter.Events {
				if ev.Seq == msgSeq {
					a2uiMap, _ := ev.Payload["a2ui"].(map[string]any)
					dataMap, _ := a2uiMap["data"].(map[string]any)
					ver, _ := a2uiMap["version"].(float64)
					if int64(ver) != 3 || dataMap["state"] != "closed" || dataMap["selected"] != "opt_b" {
						t.Fatalf("expected synced v3 a2ui data, got %#v", a2uiMap)
					}
					found = true
				}
			}
			if !found {
				t.Fatalf("msgSeq=%d not found in SyncRoom response", msgSeq)
			}

			// 9. mention_only Bot calling GET /v1/rooms must NOT see message_a2ui or unmentioned patched A2UI content.
			// Register a separate mention_only observer bot in the room who was never mentioned on the A2UI message.
			c, mentionOnlyBotBody := h.doReq(http.MethodPost, "/v1/bots", adminTok, map[string]any{
				"name":                    "MentionOnly Observer",
				"owner_approval_required": false,
			})
			if c != http.StatusCreated {
				t.Fatalf("register mention_only observer bot failed: %d %s", c, mentionOnlyBotBody)
			}
			var mentionOnlyBot struct {
				Bot    domain.BotAccount `json:"bot"`
				BotKey string            `json:"bot_key"`
			}
			_ = json.Unmarshal(mentionOnlyBotBody, &mentionOnlyBot)
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_a2ui_api/bots/"+mentionOnlyBot.Bot.BotID, adminTok, map[string]any{
				"delivery_scope": "mention_only",
				"app_capability": "none",
			}); c != http.StatusOK {
				t.Fatalf("mount mention_only observer bot failed: %d %s", c, body)
			}
			// Patch with a unique secret marker so any leak in /v1/rooms or /v1/me/sync is unmistakably detected.
			const secretMarker = "SUPER_SECRET_INLINE_A2UI_MARKER_9911"
			if c, body := h.doReq(http.MethodPatch, patchPath, adminTok, map[string]any{
				"expected_version": 3,
				"data":             map[string]any{"title": secretMarker, "state": "closed"},
			}); c != http.StatusOK {
				t.Fatalf("admin secret marker patch failed: %d %s", c, body)
			}
			c, botRoomsBody := h.doReq(http.MethodGet, "/v1/rooms", mentionOnlyBot.BotKey, nil)
			if c != http.StatusOK {
				t.Fatalf("mention_only bot GET /v1/rooms failed: %d %s", c, botRoomsBody)
			}
			if strings.Contains(string(botRoomsBody), `"message_a2ui"`) || strings.Contains(string(botRoomsBody), secretMarker) {
				t.Fatalf("mention_only bot GET /v1/rooms leaked inline A2UI overlay: %s", botRoomsBody)
			}
			c, humanRoomsBody := h.doReq(http.MethodGet, "/v1/rooms", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("human GET /v1/rooms failed: %d %s", c, humanRoomsBody)
			}
			if strings.Contains(string(humanRoomsBody), `"message_a2ui"`) || strings.Contains(string(humanRoomsBody), secretMarker) {
				t.Fatalf("human GET /v1/rooms leaked message_a2ui: %s", humanRoomsBody)
			}
			c, meSyncBody := h.doReq(http.MethodGet, "/v1/me/sync?after_pts=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("GET /v1/me/sync failed: %d %s", c, meSyncBody)
			}
			if strings.Contains(string(meSyncBody), `"message_a2ui"`) || strings.Contains(string(meSyncBody), secretMarker) {
				t.Fatalf("GET /v1/me/sync leaked message_a2ui: %s", meSyncBody)
			}

			// 10. Recalling the message purges the stored overlay and leaves no secret marker in any endpoint.
			recallPath := fmt.Sprintf("/v1/rooms/room_a2ui_api/events/%d/recall", msgSeq)
			if c, body := h.doReq(http.MethodPost, recallPath, adminTok, map[string]any{}); c != http.StatusOK {
				t.Fatalf("recall inline a2ui msg failed: %d %s", c, body)
			}
			for _, ep := range []struct {
				path string
				tok  string
			}{
				{"/v1/rooms", aliceTok},
				{"/v1/rooms", mentionOnlyBot.BotKey},
				{"/v1/me/sync?after_pts=0", aliceTok},
				{"/v1/rooms/room_a2ui_api/sync?after=0", aliceTok},
			} {
				c, respBody := h.doReq(http.MethodGet, ep.path, ep.tok, nil)
				if c != http.StatusOK {
					t.Fatalf("GET %s after recall failed: %d %s", ep.path, c, respBody)
				}
				if strings.Contains(string(respBody), `"message_a2ui"`) || strings.Contains(string(respBody), secretMarker) {
					t.Fatalf("GET %s after recall leaked recalled A2UI overlay: %s", ep.path, respBody)
				}
			}
		})
	}
}

func TestPinUnpinMessageHTTPAndWS(t *testing.T) {
	for _, driver := range []string{"memory", "pebble"} {
		t.Run(driver, func(t *testing.T) {
			h := newTestHarnessWithDriver(t, driver)
			adminTok := h.issueHuman("u_admin", "Admin")
			aliceTok := h.issueHuman("u_alice", "Alice")

			// Create a Bot owned by Admin and a delegated human token for Admin (Human-Only guard must reject it!).
			c, botBody := h.doReq(http.MethodPost, "/v1/bots", adminTok, map[string]any{"name": "PinBot"})
			if c != http.StatusCreated {
				t.Fatalf("create PinBot failed: %d %s", c, botBody)
			}
			var pinBot struct {
				Bot    domain.BotAccount `json:"bot"`
				BotKey string            `json:"bot_key"`
			}
			_ = json.Unmarshal(botBody, &pinBot)

			c, delBody := h.doReq(http.MethodPut, "/v1/me/delegation", adminTok, map[string]any{
				"agent_id":         "agent_admin_proxy",
				"enabled":          true,
				"scopes":           []string{"read:messages", "reply:allowlist"},
				"allowed_room_ids": []string{"room_pins_api"},
			})
			if c != http.StatusOK {
				t.Fatalf("put delegation failed: %d %s", c, delBody)
			}
			var delRes struct {
				DelegationKey string `json:"delegation_key"`
			}
			_ = json.Unmarshal(delBody, &delRes)

			if c, body := h.doReq(http.MethodPost, "/v1/rooms", adminTok, domain.Room{
				RoomID: "room_pins_api",
				Name:   "Pins API Room",
				Members: []domain.RoomMember{
					{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
					{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				},
			}); c != http.StatusCreated {
				t.Fatalf("create room failed: %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/bots/"+pinBot.Bot.BotID, adminTok, map[string]any{
				"delivery_scope": "mention_only",
				"app_capability": "none",
			}); c != http.StatusOK {
				t.Fatalf("mount bot failed: %d %s", c, body)
			}

			postMsg := func(tok string, body map[string]any) int64 {
				t.Helper()
				code, raw := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/events", tok, body)
				if code != http.StatusOK {
					t.Fatalf("post msg failed: %d %s", code, raw)
				}
				var resp struct {
					Events []domain.RoomEvent `json:"events"`
				}
				_ = json.Unmarshal(raw, &resp)
				return resp.Events[0].Seq
			}

			seq1 := postMsg(aliceTok, map[string]any{"text": "第一条普通消息"})
			seq2 := postMsg(pinBot.BotKey, map[string]any{
				"a2ui": map[string]any{
					"template": map[string]any{"type": "Text", "value": "{{$.title}}"},
					"data":     map[string]any{"title": "Bot 投票卡"},
				},
			})
			seq3 := postMsg(adminTok, map[string]any{"text": "第三条公告"})
			seq4 := postMsg(adminTok, map[string]any{"text": "第四条置顶"})

			c, syncBeforeRaw := h.doReq(http.MethodGet, "/v1/rooms/room_pins_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync before failed: %d %s", c, syncBeforeRaw)
			}
			var syncBefore domain.RoomSyncResponse
			_ = json.Unmarshal(syncBeforeRaw, &syncBefore)
			seqBefore := syncBefore.Room.LastSeq

			aliceWS := dialWS(t, h.ts.URL, "/v1/ws?workspace_id=ws_default", aliceTok)
			defer aliceWS.Close()

			readWSPinUpdate := func(wantCount int) domain.RoomEvent {
				t.Helper()
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					raw, err := aliceWS.ReadText(time.Until(deadline))
					if err != nil {
						t.Fatalf("read aliceWS: %v", err)
					}
					var ev domain.RoomEvent
					if err := json.Unmarshal(raw, &ev); err != nil {
						continue
					}
					if ev.Kind == domain.EventRoomPinsUpdated {
						if ev.Seq != 0 || ev.Payload["state_only"] != true {
							t.Fatalf("unexpected WS room.pins_updated frame: %+v", ev)
						}
						rawPins, _ := ev.Payload["pinned_messages"].([]any)
						if len(rawPins) == wantCount {
							return ev
						}
					}
				}
				t.Fatalf("timed out waiting for WS room.pins_updated count=%d", wantCount)
				return domain.RoomEvent{}
			}

			// 1. Non-admin member & delegated admin token must be rejected with 403.
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", aliceTok, map[string]any{"seq": seq1}); c != http.StatusForbidden {
				t.Fatalf("expected 403 for non-admin member pin, got %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", delRes.DelegationKey, map[string]any{"seq": seq1}); c != http.StatusForbidden {
				t.Fatalf("expected 403 for delegated token pin, got %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", pinBot.BotKey, map[string]any{"seq": seq1}); c != http.StatusForbidden {
				t.Fatalf("expected 403 for bot pinning someone else's message, got %d %s", c, body)
			}

			// 2. Admin pins seq1 -> 200 + WS broadcast.
			c, pin1Raw := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", adminTok, map[string]any{"seq": seq1})
			if c != http.StatusOK {
				t.Fatalf("admin pin seq1 failed: %d %s", c, pin1Raw)
			}
			var pinResp struct {
				PinnedMessages []domain.PinnedMessage `json:"pinned_messages"`
			}
			_ = json.Unmarshal(pin1Raw, &pinResp)
			if len(pinResp.PinnedMessages) != 1 || pinResp.PinnedMessages[0].Seq != seq1 || pinResp.PinnedMessages[0].Label != "第一条普通消息" {
				t.Fatalf("unexpected pin1 response: %+v", pinResp)
			}
			readWSPinUpdate(1)

			// 3. Authoring Bot self-pins seq2 (A2UI card) -> 200 + derived label "Bot 投票卡".
			c, pin2Raw := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", pinBot.BotKey, map[string]any{"seq": seq2})
			if c != http.StatusOK {
				t.Fatalf("bot self-pin seq2 failed: %d %s", c, pin2Raw)
			}
			_ = json.Unmarshal(pin2Raw, &pinResp)
			if len(pinResp.PinnedMessages) != 2 || pinResp.PinnedMessages[0].Seq != seq2 || pinResp.PinnedMessages[0].Label != "Bot 投票卡" {
				t.Fatalf("unexpected pin2 response: %+v", pinResp)
			}
			readWSPinUpdate(2)

			// 4. Pin seq3 and seq4 -> max-3 eviction removes seq1, keeping [seq4, seq3, seq2].
			if c, body := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", adminTok, map[string]any{"seq": seq3, "label": "公告置顶"}); c != http.StatusOK {
				t.Fatalf("admin pin seq3 failed: %d %s", c, body)
			}
			readWSPinUpdate(3)
			c, pin4Raw := h.doReq(http.MethodPost, "/v1/rooms/room_pins_api/pins", adminTok, map[string]any{"seq": seq4})
			if c != http.StatusOK {
				t.Fatalf("admin pin seq4 failed: %d %s", c, pin4Raw)
			}
			_ = json.Unmarshal(pin4Raw, &pinResp)
			if len(pinResp.PinnedMessages) != 3 || pinResp.PinnedMessages[0].Seq != seq4 || pinResp.PinnedMessages[1].Seq != seq3 || pinResp.PinnedMessages[2].Seq != seq2 {
				t.Fatalf("expected [seq4, seq3, seq2] after max-3 eviction, got %+v", pinResp.PinnedMessages)
			}
			readWSPinUpdate(3)

			// 5. SyncRoom returns room.pinned_messages and confirms 0 room.LastSeq growth.
			c, syncMidRaw := h.doReq(http.MethodGet, "/v1/rooms/room_pins_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync mid failed: %d %s", c, syncMidRaw)
			}
			var syncMid domain.RoomSyncResponse
			_ = json.Unmarshal(syncMidRaw, &syncMid)
			if syncMid.Room.LastSeq != seqBefore {
				t.Fatalf("expected 0 LastSeq growth (%d), got %d", seqBefore, syncMid.Room.LastSeq)
			}
			if len(syncMid.Room.PinnedMessages) != 3 || syncMid.Room.PinnedMessages[0].Seq != seq4 {
				t.Fatalf("expected SyncRoom pinned_messages=[seq4,seq3,seq2], got %+v", syncMid.Room.PinnedMessages)
			}

			// 6. Delegated token and non-admin member rejected 403 on DELETE /pins/{seq}.
			if c, body := h.doReq(http.MethodDelete, fmt.Sprintf("/v1/rooms/room_pins_api/pins/%d", seq4), delRes.DelegationKey, nil); c != http.StatusForbidden {
				t.Fatalf("expected 403 for delegated token unpin, got %d %s", c, body)
			}
			if c, body := h.doReq(http.MethodDelete, fmt.Sprintf("/v1/rooms/room_pins_api/pins/%d", seq4), aliceTok, nil); c != http.StatusForbidden {
				t.Fatalf("expected 403 for non-admin member unpin, got %d %s", c, body)
			}

			// 7. Authoring Bot unpins its own seq2 -> 200, WS update count=2, 0 LastSeq growth.
			c, unpinRaw := h.doReq(http.MethodDelete, fmt.Sprintf("/v1/rooms/room_pins_api/pins/%d", seq2), pinBot.BotKey, nil)
			if c != http.StatusOK {
				t.Fatalf("bot unpin seq2 failed: %d %s", c, unpinRaw)
			}
			_ = json.Unmarshal(unpinRaw, &pinResp)
			if len(pinResp.PinnedMessages) != 2 || pinResp.PinnedMessages[0].Seq != seq4 || pinResp.PinnedMessages[1].Seq != seq3 {
				t.Fatalf("expected [seq4, seq3] after bot unpin, got %+v", pinResp.PinnedMessages)
			}
			readWSPinUpdate(2)

			// 8. Admin unpins seq3 -> [seq4], still 0 LastSeq growth.
			if c, body := h.doReq(http.MethodDelete, fmt.Sprintf("/v1/rooms/room_pins_api/pins/%d", seq3), adminTok, nil); c != http.StatusOK {
				t.Fatalf("admin unpin seq3 failed: %d %s", c, body)
			}
			readWSPinUpdate(1)
			c, syncBeforeRecallRaw := h.doReq(http.MethodGet, "/v1/rooms/room_pins_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync before recall failed: %d %s", c, syncBeforeRecallRaw)
			}
			var syncBeforeRecall domain.RoomSyncResponse
			_ = json.Unmarshal(syncBeforeRecallRaw, &syncBeforeRecall)
			if syncBeforeRecall.Room.LastSeq != seqBefore {
				t.Fatalf("expected 0 LastSeq growth after unpin (%d), got %d", seqBefore, syncBeforeRecall.Room.LastSeq)
			}

			// 9. Recalling pinned seq4 auto-unpins it and broadcasts WS room.pins_updated with 0 pins.
			if c, body := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_pins_api/events/%d/recall", seq4), adminTok, map[string]any{}); c != http.StatusOK {
				t.Fatalf("recall seq4 failed: %d %s", c, body)
			}
			readWSPinUpdate(0)

			c, syncFinalRaw := h.doReq(http.MethodGet, "/v1/rooms/room_pins_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync final failed: %d %s", c, syncFinalRaw)
			}
			var syncFinal domain.RoomSyncResponse
			_ = json.Unmarshal(syncFinalRaw, &syncFinal)
			if len(syncFinal.Room.PinnedMessages) != 0 {
				t.Fatalf("expected 0 pinned_messages after recall, got %+v", syncFinal.Room.PinnedMessages)
			}
		})
	}
}

func TestHTTPExpiresAtMsTTL(t *testing.T) {
	for _, driver := range []string{"memory", "pebble"} {
		t.Run(driver, func(t *testing.T) {
			h := newTestHarnessWithDriver(t, driver)
			adminTok := h.issueHuman("u_admin", "Admin")
			aliceTok := h.issueHuman("u_alice", "Alice")

			if c, body := h.doReq(http.MethodPost, "/v1/rooms", adminTok, domain.Room{
				RoomID: "room_ttl_api",
				Name:   "TTL API Room",
				Members: []domain.RoomMember{
					{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
					{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				},
			}); c != http.StatusCreated {
				t.Fatalf("create room: %d %s", c, body)
			}

			// 1. Post inline a2ui message with 120ms TTL
			expMs := time.Now().Add(120 * time.Millisecond).UnixMilli()
			c, raw := h.doReq(http.MethodPost, "/v1/rooms/room_ttl_api/events", adminTok, map[string]any{
				"text": "temporary poll",
				"a2ui": map[string]any{
					"expires_at_ms": expMs,
					"template": map[string]any{
						"type": "Column",
						"children": []any{
							map[string]any{"type": "Text", "value": "Poll"},
						},
					},
					"data": map[string]any{"votes": 0},
				},
			})
			if c != http.StatusOK {
				t.Fatalf("post inline a2ui: %d %s", c, raw)
			}
			var postResp struct {
				Events []domain.RoomEvent `json:"events"`
			}
			_ = json.Unmarshal(raw, &postResp)
			seq := postResp.Events[0].Seq

			// 2. Pin with 120ms TTL
			c, pinRaw := h.doReq(http.MethodPost, "/v1/rooms/room_ttl_api/pins", adminTok, map[string]any{
				"seq":           seq,
				"label":         "临时投票",
				"expires_at_ms": expMs,
			})
			if c != http.StatusOK {
				t.Fatalf("pin with expires_at_ms: %d %s", c, pinRaw)
			}

			// Wait for expiry
			time.Sleep(160 * time.Millisecond)

			// 3. SyncRoom hides expired pin
			c, syncRaw := h.doReq(http.MethodGet, "/v1/rooms/room_ttl_api/sync?after=0", aliceTok, nil)
			if c != http.StatusOK {
				t.Fatalf("sync after expiry: %d %s", c, syncRaw)
			}
			var syncResp domain.RoomSyncResponse
			_ = json.Unmarshal(syncRaw, &syncResp)
			if len(syncResp.Room.PinnedMessages) != 0 {
				t.Fatalf("expected 0 active pins after expiry, got %+v", syncResp.Room.PinnedMessages)
			}

			// 4. Action on expired inline a2ui returns ErrCardExpired
			c, actRaw := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_ttl_api/events/%d/action", seq), aliceTok, map[string]any{
				"action": "vote",
			})
			if c != http.StatusBadRequest || !strings.Contains(string(actRaw), domain.ErrCardExpired.Error()) {
				t.Fatalf("expected 400 card expired for expired inline a2ui action, got %d %s", c, actRaw)
			}
		})
	}
}
