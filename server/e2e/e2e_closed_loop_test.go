package e2e_test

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
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/kannon007/agentic-im/server/internal/adapters/memory"
	_ "github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

type runningServer struct {
	closeOnce sync.Once
	baseURL   string
	kernel    *kernel.Kernel
	drivers   *ports.Drivers
	apiSrv    *api.Server
	httpSrv   *http.Server
}

func (s *runningServer) Close() {
	s.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s.httpSrv != nil {
			_ = s.httpSrv.Shutdown(ctx)
		}
		if s.apiSrv != nil {
			_ = s.apiSrv.Close()
		}
		if s.kernel != nil {
			_ = s.kernel.Close()
		}
		if s.drivers != nil {
			_ = s.drivers.Close()
		}
	})
}

func startPebbleServer(t *testing.T, pebbleDir, artifactDir string) *runningServer {
	t.Helper()
	t.Setenv("OPENIM_ENV", "development")
	t.Setenv("OPENIM_STORE", "pebble")
	t.Setenv("OPENIM_PEBBLE_DIR", pebbleDir)
	t.Setenv("OPENIM_CACHE", "memory")
	t.Setenv("OPENIM_BROKER", "memory")

	ctx := context.Background()
	drivers, err := ports.OpenFromEnv(ctx)
	if err != nil {
		t.Fatalf("ports.OpenFromEnv: %v", err)
	}
	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
	if err != nil {
		_ = drivers.Close()
		t.Fatalf("kernel.New: %v", err)
	}
	authenticator, err := auth.NewAuthenticator(drivers.Store, nil, auth.IsDevelopmentEnv())
	if err != nil {
		_ = k.Close()
		_ = drivers.Close()
		t.Fatalf("auth.NewAuthenticator: %v", err)
	}
	srv, err := api.NewServer(k, authenticator, api.ServerOptions{
		ArtifactDir: artifactDir,
		WS: api.WSConfig{
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 5 * time.Second,
			PingInterval: 10 * time.Second,
		},
	})
	if err != nil {
		_ = k.Close()
		_ = drivers.Close()
		t.Fatalf("api.NewServer: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = srv.Close()
		_ = k.Close()
		_ = drivers.Close()
		t.Fatalf("net.Listen: %v", err)
	}
	httpSrv := &http.Server{
		Handler:           srv,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = httpSrv.Serve(ln)
	}()

	rs := &runningServer{
		baseURL: "http://" + ln.Addr().String(),
		kernel:  k,
		drivers: drivers,
		apiSrv:  srv,
		httpSrv: httpSrv,
	}
	return rs
}

func buildStarterBotBinary(t *testing.T, repoRoot string) string {
	t.Helper()
	binName := "starter-bot"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	botDir := filepath.Join(repoRoot, "bridges", "starter-bot")
	cmd := exec.Command("go", "build", "-o", binPath, ".")
	cmd.Dir = botDir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build starter-bot failed: %v\n%s", err, string(out))
	}
	return binPath
}

type starterBotProc struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	done   chan error
	logs   *syncBuffer
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startStarterBotSubprocess(t *testing.T, binPath, serverURL, botID, botKey string) *starterBotProc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binPath)
	cmd.Env = append(cmd.Environ(),
		"OPENIM_SERVER_URL="+serverURL,
		"OPENIM_BOT_ID="+botID,
		"OPENIM_BOT_KEY="+botKey,
		"OPENIM_WORKSPACE_ID=ws_default",
	)
	logs := &syncBuffer{}
	cmd.Stdout = logs
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start starter-bot subprocess: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	return &starterBotProc{
		cmd:    cmd,
		cancel: cancel,
		done:   done,
		logs:   logs,
	}
}

func (p *starterBotProc) Stop(t *testing.T) {
	t.Helper()
	p.cancel()
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		<-p.done
	}
}

type wsClient struct {
	conn net.Conn
	br   *bufio.Reader
}

func dialWS(t *testing.T, baseURL, token string) *wsClient {
	t.Helper()
	host := strings.TrimPrefix(baseURL, "http://")
	conn, err := net.DialTimeout("tcp", host, 3*time.Second)
	if err != nil {
		t.Fatalf("dialWS tcp: %v", err)
	}
	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])

	req := fmt.Sprintf("GET /v1/ws?workspace_id=ws_default HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\nAuthorization: Bearer %s\r\n\r\n",
		host, wsKey, token)
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		t.Fatalf("dialWS handshake write: %v", err)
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
	return &wsClient{conn: conn, br: br}
}

func (c *wsClient) Close() {
	_ = c.conn.Close()
}

func (c *wsClient) ReadText(timeout time.Duration) ([]byte, error) {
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
		if opcode == 0x9 {
			var mask [4]byte
			_, _ = c.conn.Write(append([]byte{0x8A, 0x80}, mask[:]...))
			continue
		}
		if opcode == 0x1 {
			return buf, nil
		}
	}
}

func doJSON(t *testing.T, baseURL, method, path, token string, body any) (int, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal %s %s: %v", method, path, err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, baseURL+path, rdr)
	if err != nil {
		t.Fatalf("NewRequest %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("HTTP %s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func issueDevToken(t *testing.T, baseURL, userID, name string) string {
	t.Helper()
	code, body := doJSON(t, baseURL, http.MethodPost, "/v1/auth/dev-token", "", map[string]string{
		"user_id": userID,
		"name":    name,
	})
	if code != http.StatusOK {
		t.Fatalf("dev-token %s failed: %d %s", userID, code, body)
	}
	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Token == "" {
		t.Fatalf("invalid dev-token response: %s", body)
	}
	return resp.Token
}

func loadAppSpecFromRegistry(t *testing.T, repoRoot, filename, botID string) domain.AppSpec {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot, "apps-registry", filename))
	if err != nil {
		t.Fatalf("read appspec %s: %v", filename, err)
	}
	var spec domain.AppSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("unmarshal appspec %s: %v", filename, err)
	}
	spec.AuthorizedWriterBots = []string{botID}
	spec.MaintainerBots = []string{botID}
	return spec
}

func waitForCondition(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for: %s", timeout, desc)
}

func waitForBotOnline(t *testing.T, baseURL, ownerTok, botID string, wantOnline bool) {
	t.Helper()
	waitForCondition(t, 8*time.Second, fmt.Sprintf("bot %s online=%v", botID, wantOnline), func() bool {
		code, body := doJSON(t, baseURL, http.MethodGet, "/v1/bots", ownerTok, nil)
		if code != http.StatusOK {
			return false
		}
		var resp struct {
			Bots []domain.BotAccount `json:"bots"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			return false
		}
		for _, b := range resp.Bots {
			if b.BotID == botID {
				return b.Online == wantOnline
			}
		}
		return false
	})
}

func TestE2EClosedLoop(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	starterBotBin := buildStarterBotBinary(t, repoRoot)

	pebbleDir := t.TempDir()
	artifactDir := t.TempDir()
	srv := startPebbleServer(t, pebbleDir, artifactDir)
	var botProc *starterBotProc
	t.Cleanup(func() {
		if botProc != nil {
			botProc.Stop(t)
		}
		srv.Close()
	})

	// -------------------------------------------------------------------------
	// Scenario 1: Dev tokens, group room, Bot + BotKey, 3 coexisting apps,
	//             non-admin rejected 403 on app mount.
	// -------------------------------------------------------------------------
	meTok := issueDevToken(t, srv.baseURL, "u_me", "我")
	aliceTok := issueDevToken(t, srv.baseURL, "u_alice", "Alice")

	const roomID = "room_e2e_weekend"
	code, body := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms", meTok, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      roomID,
		Name:        "E2E 周末闲置与露营群",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "我", Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, Online: true},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", code, body)
	}

	code, body = doJSON(t, srv.baseURL, http.MethodPost, "/v1/bots", meTok, map[string]any{
		"name":                    "E2E Starter Bot",
		"owner_approval_required": false,
	})
	if code != http.StatusCreated {
		t.Fatalf("create bot failed: %d %s", code, body)
	}
	var createBotResp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	if err := json.Unmarshal(body, &createBotResp); err != nil {
		t.Fatalf("unmarshal create bot: %v", err)
	}
	botID := createBotResp.Bot.BotID
	botKey := createBotResp.BotKey
	if botID == "" || botKey == "" {
		t.Fatalf("missing bot_id or bot_key: %s", body)
	}

	code, body = doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/bots/"+botID, meTok, map[string]any{
		"delivery_scope": "all_messages",
		"app_capability": "write_only",
	})
	if code != http.StatusOK {
		t.Fatalf("invite bot failed: %d %s", code, body)
	}

	secondhandSpec := loadAppSpecFromRegistry(t, repoRoot, "secondhand-board.appspec.json", botID)
	campSplitSpec := loadAppSpecFromRegistry(t, repoRoot, "camp-split.appspec.json", botID)
	extCampMapSpec := domain.AppSpec{
		Runtime:     domain.AppRuntimeExternalWeb,
		AppID:       "ext-camp-map",
		Name:        "露营营地地图",
		Icon:        "map",
		Description: "外部托管营地地图与天气容器",
		Version:     1,
		Origin:      "admin_manual",
		ExternalWeb: &domain.ExternalWebConfig{
			URL:           "https://campmap.open-im.dev/e2e",
			OriginLabel:   "campmap.open-im.dev",
			DisplayMode:   "drawer",
			ContextClaims: []string{"room_id", "app_id", "user_id", "role", "theme"},
			LinkedBotID:   botID,
		},
	}

	// Non-admin u_alice MUST be rejected 403 when attempting to mount an app.
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps", aliceTok, map[string]any{
		"spec": secondhandSpec,
	}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin app mount, got %d %s", c, b)
	}

	// Admin u_me mounts all 3 coexisting apps (2 declarative + 1 external_web).
	for _, spec := range []domain.AppSpec{secondhandSpec, campSplitSpec, extCampMapSpec} {
		if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps", meTok, map[string]any{
			"spec": spec,
		}); c != http.StatusCreated {
			t.Fatalf("mount app %s failed: %d %s", spec.AppID, c, b)
		}
	}

	// Start real compiled starter-bot subprocess & human WS observer.
	botProc = startStarterBotSubprocess(t, starterBotBin, srv.baseURL, botID, botKey)
	waitForBotOnline(t, srv.baseURL, meTok, botID, true)

	wsMe := dialWS(t, srv.baseURL, meTok)
	defer wsMe.Close()

	// -------------------------------------------------------------------------
	// Scenario 2: Enable owner_approval_required -> u_alice @Bot triggers
	//             Owner-Gate -> delegated token rejected 403 -> human u_me
	//             approves -> starter-bot streams WS chunks & commits with
	//             closes_stream_id.
	// -------------------------------------------------------------------------
	approvalTrue := true
	if c, b := doJSON(t, srv.baseURL, http.MethodPatch, "/v1/bots/"+botID, meTok, map[string]any{
		"owner_approval_required": &approvalTrue,
	}); c != http.StatusOK {
		t.Fatalf("enable owner_approval_required failed: %d %s", c, b)
	}

	code, delBody := doJSON(t, srv.baseURL, http.MethodPut, "/v1/me/delegation", meTok, map[string]any{
		"agent_id":         "e2e-delegated-agent",
		"enabled":          true,
		"scopes":           []string{"read:messages", "draft:reply", "reply:allowlist"},
		"allowed_room_ids": []string{roomID},
	})
	if code != http.StatusOK {
		t.Fatalf("put delegation failed: %d %s", code, delBody)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(delBody, &delResp)
	if delResp.DelegationKey == "" {
		t.Fatalf("missing delegation_key: %s", delBody)
	}

	code, msgBody := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", aliceTok, map[string]any{
		"client_msg_id": "e2e-alice-gate-1",
		"text":          "@" + botID + " 帮我看下露营群有哪些应用",
	})
	if code != http.StatusOK {
		t.Fatalf("alice @Bot post failed: %d %s", code, msgBody)
	}
	var postResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(msgBody, &postResp)
	var gateCardSeq int64
	for _, ev := range postResp.Events {
		if ev.Kind == domain.EventA2UICardCreated && ev.OwnerGate == domain.GatePendingApproval {
			gateCardSeq = ev.Seq
		}
	}
	if gateCardSeq == 0 {
		t.Fatalf("expected Owner-Gate card, got events: %+v", postResp.Events)
	}

	// Confirm starter-bot did NOT reply before owner approval.
	time.Sleep(250 * time.Millisecond)
	_, preSyncBody := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
	var preSync domain.RoomSyncResponse
	_ = json.Unmarshal(preSyncBody, &preSync)
	for _, ev := range preSync.Events {
		if ev.ActorID == botID && ev.Kind == domain.EventChatMessage {
			t.Fatalf("SECURITY VIOLATION: starter-bot replied before Owner-Gate approval! ev=%+v", ev)
		}
	}

	// Delegated token tries to approve Owner-Gate -> rejected 403 ErrHumanOnlyAction.
	cDel, bDel := doJSON(t, srv.baseURL, http.MethodPost, fmt.Sprintf("/v1/rooms/%s/cards/%d/answer", roomID, gateCardSeq), delResp.DelegationKey, map[string]any{
		"choice": 0,
	})
	if cDel != http.StatusForbidden || !strings.Contains(string(bDel), "human-only") {
		t.Fatalf("expected 403 ErrHumanOnlyAction for delegated approval, got %d %s", cDel, bDel)
	}

	// Real human u_me approves Owner-Gate card.
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, fmt.Sprintf("/v1/rooms/%s/cards/%d/answer", roomID, gateCardSeq), meTok, map[string]any{
		"choice": 0,
	}); c != http.StatusOK {
		t.Fatalf("human u_me approval failed: %d %s", c, b)
	}

	// Observe WS stream chunks and final committed chat.message with matching closes_stream_id.
	var streamIDs []string
	var botReply *domain.RoomEvent
	wsDeadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(wsDeadline) && (len(streamIDs) == 0 || botReply == nil) {
		raw, err := wsMe.ReadText(time.Until(wsDeadline))
		if err != nil {
			t.Fatalf("wsMe ReadText failed waiting for stream+reply: %v (streams=%v reply=%v logs=%s)", err, streamIDs, botReply != nil, botProc.logs.String())
		}
		var probe map[string]any
		if err := json.Unmarshal(raw, &probe); err != nil {
			continue
		}
		if probe["plane"] == "ephemeral" && probe["ephemeral_kind"] == "stream" && probe["actor_id"] == botID {
			if sid, _ := probe["stream_id"].(string); sid != "" {
				streamIDs = append(streamIDs, sid)
			}
			continue
		}
		var ev domain.RoomEvent
		if err := json.Unmarshal(raw, &ev); err == nil && ev.Kind == domain.EventChatMessage && ev.ActorID == botID {
			cp := ev
			botReply = &cp
		}
	}
	if len(streamIDs) == 0 {
		t.Fatalf("expected >= 1 WS ephemeral stream frame from starter-bot")
	}
	if botReply == nil || botReply.ClosesStreamID == "" {
		t.Fatalf("expected bot chat.message with closes_stream_id, got %+v", botReply)
	}
	if botReply.ClosesStreamID != streamIDs[0] {
		t.Fatalf("closes_stream_id=%q does not match streamed id=%q", botReply.ClosesStreamID, streamIDs[0])
	}

	// -------------------------------------------------------------------------
	// Scenario 3: Chat messages for 闲置 (1350元) & AA (240元) -> starter-bot
	//             writes structured entities + quoted reply -> human FSM
	//             transition, Undo, v1->v2 upgrade + rollback, web-context.
	// -------------------------------------------------------------------------
	cIdle, bIdle := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", aliceTok, map[string]any{
		"client_msg_id": "e2e-idle-1350",
		"text":          "出闲置 HHKB 双模静音键盘 1350元 箱说全",
	})
	if cIdle != http.StatusOK {
		t.Fatalf("post secondhand message failed: %d %s", cIdle, bIdle)
	}
	var idleResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(bIdle, &idleResp)
	if len(idleResp.Events) == 0 {
		t.Fatalf("expected event in secondhand post response: %s", bIdle)
	}
	idleSeq := idleResp.Events[0].Seq

	cAA, bAA := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", aliceTok, map[string]any{
		"client_msg_id": "e2e-aa-240",
		"text":          "露营天幕和营地灯我垫付了 240元 大家AA",
	})
	if cAA != http.StatusOK {
		t.Fatalf("post camp-split message failed: %d %s", cAA, bAA)
	}
	var aaResp struct {
		Events []domain.RoomEvent `json:"events"`
	}
	_ = json.Unmarshal(bAA, &aaResp)
	if len(aaResp.Events) == 0 {
		t.Fatalf("expected event in camp-split post response: %s", bAA)
	}
	aaSeq := aaResp.Events[0].Seq

	var secondhandEntityID string
	var campEntityID string
	waitForCondition(t, 8*time.Second, "starter-bot writes secondhand-board & camp-split entities with quoted replies", func() bool {
		_, sb := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
		var syncResp domain.RoomSyncResponse
		if err := json.Unmarshal(sb, &syncResp); err != nil {
			return false
		}
		var hasSHReply, hasCSReply bool
		for _, ev := range syncResp.Events {
			if ev.Kind == domain.EventChatMessage && ev.ActorKind == domain.ActorBot && ev.ReplyToSeq != nil {
				if *ev.ReplyToSeq == idleSeq {
					hasSHReply = true
				}
				if *ev.ReplyToSeq == aaSeq {
					hasCSReply = true
				}
			}
		}
		shEnts := syncResp.Room.AppEntities["secondhand-board"]
		csEnts := syncResp.Room.AppEntities["camp-split"]
		if hasSHReply && hasCSReply && len(shEnts) == 1 && len(csEnts) == 1 {
			secondhandEntityID = shEnts[0].EntityID
			campEntityID = csEnts[0].EntityID
			return shEnts[0].Fields["price_cny"] == "¥1350" && csEnts[0].Fields["amount_cny"] == "¥240"
		}
		return false
	})

	// Human FSM transition: 在售 -> 已预订
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps/secondhand-board/transition", aliceTok, map[string]any{
		"entity_id":   secondhandEntityID,
		"next_status": "已预订",
	}); c != http.StatusOK {
		t.Fatalf("FSM transition failed: %d %s", c, b)
	}
	// Verify transition persisted
	_, entBody := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/apps/secondhand-board/entities", meTok, nil)
	var entResp struct {
		Spec     domain.AppSpec     `json:"spec"`
		Entities []domain.AppEntity `json:"entities"`
	}
	_ = json.Unmarshal(entBody, &entResp)
	if len(entResp.Entities) != 1 || entResp.Entities[0].Status != "已预订" {
		t.Fatalf("expected status 已预订 after transition, got %+v", entResp.Entities)
	}

	// Human 1-click Undo -> reverts to 在售
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps/secondhand-board/undo", aliceTok, map[string]any{}); c != http.StatusOK {
		t.Fatalf("Undo failed: %d %s", c, b)
	}
	_, entBodyUndo := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/apps/secondhand-board/entities", meTok, nil)
	_ = json.Unmarshal(entBodyUndo, &entResp)
	if len(entResp.Entities) != 1 || entResp.Entities[0].Status != "在售" {
		t.Fatalf("expected status 在售 after undo, got %+v", entResp.Entities)
	}

	// v1 -> v2 additive upgrade
	v2Spec := secondhandSpec
	v2Spec.Version = 2
	v2Spec.Fields = append(append([]domain.AppField(nil), secondhandSpec.Fields...), domain.AppField{
		Key:   "pickup_city",
		Label: "自提城市",
		Type:  "string",
	})
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps/secondhand-board/upgrade", meTok, map[string]any{
		"spec": v2Spec,
	}); c != http.StatusOK {
		t.Fatalf("v1->v2 upgrade failed: %d %s", c, b)
	}
	_, entBodyV2 := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/apps/secondhand-board/entities", meTok, nil)
	_ = json.Unmarshal(entBodyV2, &entResp)
	if entResp.Spec.Version != 2 || len(entResp.Spec.Fields) != len(secondhandSpec.Fields)+1 {
		t.Fatalf("expected v2 spec with added field, got version=%d fields=%d", entResp.Spec.Version, len(entResp.Spec.Fields))
	}

	// 1-click rollback -> v1
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps/secondhand-board/rollback", meTok, map[string]any{}); c != http.StatusOK {
		t.Fatalf("rollback failed: %d %s", c, b)
	}
	_, entBodyRB := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/apps/secondhand-board/entities", meTok, nil)
	_ = json.Unmarshal(entBodyRB, &entResp)
	if entResp.Spec.Version != 1 || len(entResp.Spec.Fields) != len(secondhandSpec.Fields) {
		t.Fatalf("expected rolled-back v1 spec, got version=%d fields=%d", entResp.Spec.Version, len(entResp.Spec.Fields))
	}

	// web-context minting on external_web app
	cWC, bWC := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/apps/ext-camp-map/web-context", meTok, map[string]any{
		"theme": "light",
	})
	if cWC != http.StatusOK {
		t.Fatalf("web-context mint failed: %d %s", cWC, bWC)
	}
	var wcResp struct {
		Token  string         `json:"token"`
		Claims map[string]any `json:"claims"`
	}
	_ = json.Unmarshal(bWC, &wcResp)
	if wcResp.Token == "" || wcResp.Claims["room_id"] != roomID || wcResp.Claims["app_id"] != "ext-camp-map" || wcResp.Claims["role"] != "admin" {
		t.Fatalf("unexpected web-context response: %s", bWC)
	}

	// -------------------------------------------------------------------------
	// Scenario 4: Stop starter-bot -> send 80 messages (with 2 @Bot mentions) ->
	//             restart starter-bot -> verify single backlog_notice
	//             (total_missed >= 80, len(mentioned_seqs) == 2), handles mentions
	//             & calls /ack -> subsequent reconnect has zero backlog.
	// -------------------------------------------------------------------------
	botProc.Stop(t)
	botProc = nil
	waitForBotOnline(t, srv.baseURL, meTok, botID, false)

	// Ack current baseline seq so the upcoming 80 messages form an exact 80-message backlog.
	_, preBacklogSync := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
	var preBacklogResp domain.RoomSyncResponse
	_ = json.Unmarshal(preBacklogSync, &preBacklogResp)
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/bots/"+botID+"/ack", botKey, map[string]any{
		"workspace_id": "ws_default",
		"room_id":      roomID,
		"to_seq":       preBacklogResp.Room.LastSeq,
	}); c != http.StatusOK {
		t.Fatalf("baseline bot ack failed: %d %s", c, b)
	}

	var expectedMentionedSeqs []int64
	for i := 1; i <= 80; i++ {
		text := fmt.Sprintf("离线期间普通闲聊 #%d", i)
		if i == 15 || i == 65 {
			text = fmt.Sprintf("@%s 离线期间第%d条关键提问", botID, i)
		}
		c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/events", meTok, map[string]any{
			"client_msg_id": fmt.Sprintf("e2e-backlog-%d", i),
			"text":          text,
		})
		if c != http.StatusOK {
			t.Fatalf("send backlog msg %d failed: %d %s", i, c, b)
		}
		if i == 15 || i == 65 {
			var er struct {
				Events []domain.RoomEvent `json:"events"`
			}
			_ = json.Unmarshal(b, &er)
			expectedMentionedSeqs = append(expectedMentionedSeqs, er.Events[0].Seq)
		}
	}

	// Verify server reconnect frame builder produces exactly 1 backlog_notice
	// with total_missed >= 80 and len(mentioned_seqs) == 2 before bot reconnects.
	frames, err := srv.kernel.ComputeBotReconnectFrames(context.Background(), "ws_default", botID)
	if err != nil {
		t.Fatalf("ComputeBotReconnectFrames failed: %v", err)
	}
	if len(frames) != 1 || frames[0]["frame_type"] != "backlog_notice" {
		t.Fatalf("expected single backlog_notice frame, got %+v", frames)
	}
	notice, ok := frames[0]["payload"].(domain.BacklogNotice)
	if !ok {
		t.Fatalf("expected BacklogNotice payload, got %T", frames[0]["payload"])
	}
	if notice.TotalMissed < 80 || len(notice.MentionedSeqs) != 2 {
		t.Fatalf("expected total_missed >= 80 and len(mentioned_seqs) == 2, got total_missed=%d mentioned=%v", notice.TotalMissed, notice.MentionedSeqs)
	}

	// Restart real starter-bot subprocess -> consumes backlog_notice, replies to both mentions, and /ack's.
	botProc = startStarterBotSubprocess(t, starterBotBin, srv.baseURL, botID, botKey)
	waitForBotOnline(t, srv.baseURL, meTok, botID, true)

	waitForCondition(t, 12*time.Second, "starter-bot replies to both backlog mentions and advances /ack", func() bool {
		// 1) Check bot has replied to both expectedMentionedSeqs
		_, sb := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after="+fmt.Sprintf("%d", preBacklogResp.Room.LastSeq), meTok, nil)
		var sr domain.RoomSyncResponse
		if err := json.Unmarshal(sb, &sr); err != nil {
			return false
		}
		replied := make(map[int64]bool)
		for _, ev := range sr.Events {
			if ev.Kind == domain.EventChatMessage && ev.ActorID == botID && ev.ReplyToSeq != nil {
				replied[*ev.ReplyToSeq] = true
			}
		}
		for _, wantSeq := range expectedMentionedSeqs {
			if !replied[wantSeq] {
				return false
			}
		}
		// 2) Check /deliveries (using persisted bot_acked_seq) is empty
		c, db := doJSON(t, srv.baseURL, http.MethodGet, "/v1/bots/"+botID+"/deliveries?room_id="+roomID, botKey, nil)
		if c != http.StatusOK {
			return false
		}
		var dr kernel.BotDeliveriesResponse
		if err := json.Unmarshal(db, &dr); err != nil {
			return false
		}
		return len(dr.Deliveries) == 0
	})

	// Subsequent reconnect has zero backlog frames.
	botProc.Stop(t)
	botProc = nil
	waitForBotOnline(t, srv.baseURL, meTok, botID, false)

	framesAfterAck, err := srv.kernel.ComputeBotReconnectFrames(context.Background(), "ws_default", botID)
	if err != nil {
		t.Fatalf("ComputeBotReconnectFrames after ack failed: %v", err)
	}
	if len(framesAfterAck) != 0 {
		t.Fatalf("expected 0 reconnect frames after /ack, got %+v", framesAfterAck)
	}

	// Mark room read for u_me before restart so read_visible_seq watermark is non-zero.
	_, preRestartRoomSync := doJSON(t, srv.baseURL, http.MethodGet, "/v1/rooms/"+roomID+"/sync?after=0", meTok, nil)
	var preRestartSync domain.RoomSyncResponse
	_ = json.Unmarshal(preRestartRoomSync, &preRestartSync)
	if c, b := doJSON(t, srv.baseURL, http.MethodPost, "/v1/rooms/"+roomID+"/read", meTok, map[string]any{
		"read_visible_seq": preRestartSync.Room.LastVisibleSeq,
	}); c != http.StatusOK {
		t.Fatalf("mark room read failed: %d %s", c, b)
	}

	_, preMeSyncBody := doJSON(t, srv.baseURL, http.MethodGet, "/v1/me/sync?after_pts=0&limit=500", meTok, nil)
	var preMeSync kernel.MeSyncResponse
	_ = json.Unmarshal(preMeSyncBody, &preMeSync)
	preAckSeq, err := srv.drivers.Store.GetBotAckSeq(context.Background(), "ws_default", roomID, botID)
	if err != nil || preAckSeq == 0 {
		t.Fatalf("expected non-zero preAckSeq, got %d err=%v", preAckSeq, err)
	}

	// -------------------------------------------------------------------------
	// Scenario 5: Close & reopen Pebble store / server on SAME OPENIM_PEBBLE_DIR
	//             -> verify rooms, multi-app specs/entities, last_seq, user_pts,
	//             and read/bot-ack watermarks survive restart!
	// -------------------------------------------------------------------------
	wsMe.Close()
	srv.Close()

	srv2 := startPebbleServer(t, pebbleDir, artifactDir)
	defer srv2.Close()

	meTok2 := issueDevToken(t, srv2.baseURL, "u_me", "我")

	// Verify rooms & unread_count == 0 (read_visible_seq survived)
	cRooms, bRooms := doJSON(t, srv2.baseURL, http.MethodGet, "/v1/rooms?workspace_id=ws_default", meTok2, nil)
	if cRooms != http.StatusOK {
		t.Fatalf("list rooms after restart failed: %d %s", cRooms, bRooms)
	}
	var roomsResp struct {
		Summaries []kernel.RoomUnreadSummary `json:"summaries"`
	}
	_ = json.Unmarshal(bRooms, &roomsResp)
	if len(roomsResp.Summaries) != 1 {
		t.Fatalf("expected 1 persisted room, got %d", len(roomsResp.Summaries))
	}
	persistedRoom := roomsResp.Summaries[0]
	if persistedRoom.Room.RoomID != roomID ||
		persistedRoom.Room.LastSeq != preRestartSync.Room.LastSeq ||
		persistedRoom.Room.LastVisibleSeq != preRestartSync.Room.LastVisibleSeq ||
		persistedRoom.ReadSeq != preRestartSync.Room.LastVisibleSeq ||
		persistedRoom.UnreadCount != 0 {
		t.Fatalf("room sequences/watermarks mismatch after restart: got=%+v wantLastSeq=%d wantVisible=%d",
			persistedRoom, preRestartSync.Room.LastSeq, preRestartSync.Room.LastVisibleSeq)
	}
	if len(persistedRoom.Room.Apps) != 3 {
		t.Fatalf("expected 3 persisted coexisting apps after restart, got %d", len(persistedRoom.Room.Apps))
	}
	if len(persistedRoom.Room.AppEntities["secondhand-board"]) != 1 || persistedRoom.Room.AppEntities["secondhand-board"][0].EntityID != secondhandEntityID {
		t.Fatalf("secondhand-board entity lost across restart: %+v", persistedRoom.Room.AppEntities["secondhand-board"])
	}
	if len(persistedRoom.Room.AppEntities["camp-split"]) != 1 || persistedRoom.Room.AppEntities["camp-split"][0].EntityID != campEntityID {
		t.Fatalf("camp-split entity lost across restart: %+v", persistedRoom.Room.AppEntities["camp-split"])
	}

	// Verify user_pts survived restart
	cMeSync, bMeSync := doJSON(t, srv2.baseURL, http.MethodGet, "/v1/me/sync?after_pts=0&limit=500", meTok2, nil)
	if cMeSync != http.StatusOK {
		t.Fatalf("me/sync after restart failed: %d %s", cMeSync, bMeSync)
	}
	var postMeSync kernel.MeSyncResponse
	_ = json.Unmarshal(bMeSync, &postMeSync)
	if postMeSync.NextPts != preMeSync.NextPts || len(postMeSync.Entries) != len(preMeSync.Entries) {
		t.Fatalf("user_pts mismatch after restart: pre=(next=%d,len=%d) post=(next=%d,len=%d)",
			preMeSync.NextPts, len(preMeSync.Entries), postMeSync.NextPts, len(postMeSync.Entries))
	}

	// Verify BotKey + bot_acked_seq survived restart & starter-bot reconnects cleanly with zero backlog
	postAckSeq, err := srv2.drivers.Store.GetBotAckSeq(context.Background(), "ws_default", roomID, botID)
	if err != nil || postAckSeq != preAckSeq {
		t.Fatalf("bot_acked_seq mismatch after restart: pre=%d post=%d err=%v", preAckSeq, postAckSeq, err)
	}
	cDeliv, bDeliv := doJSON(t, srv2.baseURL, http.MethodGet, "/v1/bots/"+botID+"/deliveries?room_id="+roomID, botKey, nil)
	if cDeliv != http.StatusOK {
		t.Fatalf("bot deliveries with original BotKey after restart failed: %d %s", cDeliv, bDeliv)
	}
	var postDeliv kernel.BotDeliveriesResponse
	_ = json.Unmarshal(bDeliv, &postDeliv)
	if len(postDeliv.Deliveries) != 0 {
		t.Fatalf("expected 0 pending deliveries after restart, got %+v", postDeliv.Deliveries)
	}

	botProc2 := startStarterBotSubprocess(t, starterBotBin, srv2.baseURL, botID, botKey)
	defer botProc2.Stop(t)
	waitForBotOnline(t, srv2.baseURL, meTok2, botID, true)
}
