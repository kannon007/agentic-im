package api

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

const (
	wsGUID            = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsRingCapacity    = 128
	wsDefaultReadTTL  = 60 * time.Second
	wsDefaultWriteTTL = 10 * time.Second
	wsDefaultPingTick = 25 * time.Second
)

// wsConn implements a minimal, zero-dependency RFC 6455 WebSocket server connection
// with read/write deadlines and Ping/Pong support.
type wsConn struct {
	conn         net.Conn
	rw           *bufio.ReadWriter
	wmu          sync.Mutex
	writeTimeout time.Duration
	readTimeout  time.Duration
}

func upgradeWebSocket(w http.ResponseWriter, r *http.Request, readTimeout, writeTimeout time.Duration) (*wsConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("not a websocket upgrade")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, errors.New("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("hijacking not supported")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(sum[:])

	var selectedProto string
	for _, proto := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		p := strings.TrimSpace(proto)
		if strings.HasPrefix(p, "openim.bearer.") || strings.HasPrefix(p, "bearer.") {
			selectedProto = p
			break
		}
	}

	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	if selectedProto != "" {
		resp += "Sec-WebSocket-Protocol: " + selectedProto + "\r\n"
	}
	resp += "\r\n"

	if writeTimeout > 0 {
		_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	}
	if _, err := rw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if writeTimeout > 0 {
		_ = conn.SetWriteDeadline(time.Time{})
	}
	return &wsConn{
		conn:         conn,
		rw:           rw,
		writeTimeout: writeTimeout,
		readTimeout:  readTimeout,
	}, nil
}

func (c *wsConn) WriteFrame(opcode byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.writeTimeout > 0 {
		_ = c.conn.SetWriteDeadline(time.Now().Add(c.writeTimeout))
	}
	header := []byte{0x80 | (opcode & 0x0f)}
	n := len(payload)
	switch {
	case n < 126:
		header = append(header, byte(n))
	case n <= 65535:
		header = append(header, 126, byte(n>>8), byte(n))
	default:
		b := make([]byte, 8)
		binary.BigEndian.PutUint64(b, uint64(n))
		header = append(header, 127)
		header = append(header, b...)
	}
	if _, err := c.rw.Write(header); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := c.rw.Write(payload); err != nil {
			return err
		}
	}
	return c.rw.Flush()
}

func (c *wsConn) WriteText(payload []byte) error {
	return c.WriteFrame(0x1, payload)
}

func (c *wsConn) WritePing() error {
	return c.WriteFrame(0x9, nil)
}

func (c *wsConn) ReadLoop(onText func([]byte)) {
	for {
		if c.readTimeout > 0 {
			_ = c.conn.SetReadDeadline(time.Now().Add(c.readTimeout))
		}
		b0, err := c.rw.ReadByte()
		if err != nil {
			return
		}
		b1, err := c.rw.ReadByte()
		if err != nil {
			return
		}
		opcode := b0 & 0x0f
		if opcode == 0x8 { // Close frame
			return
		}
		masked := (b1 & 0x80) != 0
		length := int64(b1 & 0x7f)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(c.rw, ext[:]); err != nil {
				return
			}
			length = int64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(c.rw, ext[:]); err != nil {
				return
			}
			length = int64(binary.BigEndian.Uint64(ext[:]))
		}
		if length > 1024*1024 {
			return
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(c.rw, mask[:]); err != nil {
				return
			}
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(c.rw, buf); err != nil {
			return
		}
		if masked {
			for i := range buf {
				buf[i] ^= mask[i%4]
			}
		}
		switch opcode {
		case 0x9: // Ping -> Pong
			_ = c.WriteFrame(0xA, buf)
		case 0xA: // Pong -> deadline refreshed at top of loop
		case 0x1: // Text frame
			if onText != nil {
				onText(buf)
			}
		}
	}
}

func (c *wsConn) Close() error {
	return c.conn.Close()
}

type wsClient struct {
	principal auth.Principal
	wsID      string
	conn      *wsConn
	inLimiter *wsTokenBucket

	mu           sync.Mutex
	ring         [wsRingCapacity][]byte
	head         int
	tail         int
	count        int
	syncRequired bool
	closed       bool
	inDrops      int
	errNoticed   bool
	notify       chan struct{}
}

func newWSClient(p auth.Principal, wsID string, conn *wsConn) *wsClient {
	return &wsClient{
		principal: p,
		wsID:      wsID,
		conn:      conn,
		notify:    make(chan struct{}, 1),
	}
}

// Enqueue pushes a frame into the bounded 128-slot ring buffer without blocking.
// On overflow, live frames are dropped and a single sync_required notice is queued.
func (c *wsClient) Enqueue(frame []byte) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.count >= wsRingCapacity {
		c.head = 0
		c.tail = 0
		c.count = 0
		c.syncRequired = true
	} else {
		c.ring[c.tail] = frame
		c.tail = (c.tail + 1) % wsRingCapacity
		c.count++
	}
	c.mu.Unlock()

	select {
	case c.notify <- struct{}{}:
	default:
	}
}

func (c *wsClient) nextFrame() (frame []byte, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, false
	}
	if c.syncRequired {
		c.syncRequired = false
		return []byte(`{"type":"sync_required"}`), true
	}
	if c.count == 0 {
		return nil, false
	}
	frame = c.ring[c.head]
	c.ring[c.head] = nil
	c.head = (c.head + 1) % wsRingCapacity
	c.count--
	return frame, true
}

func (c *wsClient) close() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
	}
	c.mu.Unlock()
	_ = c.conn.Close()
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

type WSConfig struct {
	ReadTimeout  time.Duration
	WriteTimeout time.Duration
	PingInterval time.Duration
	InboundFPS   float64
	InboundBurst int
	RateLimitOff bool
}

type WSGateway struct {
	kernel *kernel.Kernel
	cfg    WSConfig

	mu      sync.RWMutex
	closing bool
	clients map[*wsClient]struct{}

	unsubs []func() error
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewWSGateway(k *kernel.Kernel, cfg WSConfig) (*WSGateway, error) {
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = wsDefaultReadTTL
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = wsDefaultWriteTTL
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = wsDefaultPingTick
	}
	if !cfg.RateLimitOff {
		if cfg.InboundFPS <= 0 {
			cfg.InboundFPS = defaultRLWSFPS
		}
		if cfg.InboundBurst <= 0 {
			cfg.InboundBurst = defaultRLWSBurst
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	gw := &WSGateway{
		kernel:  k,
		cfg:     cfg,
		clients: make(map[*wsClient]struct{}),
		ctx:     ctx,
		cancel:  cancel,
	}

	broker := k.Drivers().Broker
	unsubRoom, err := broker.Subscribe(ctx, ports.StreamRoomEvents, "ws-gateway", gw.onRoomEvent)
	if err != nil {
		cancel()
		return nil, err
	}
	unsubBot, err := broker.Subscribe(ctx, ports.StreamBotDeliveries, "ws-gateway", gw.onBotDelivery)
	if err != nil {
		_ = unsubRoom()
		cancel()
		return nil, err
	}
	gw.unsubs = []func() error{unsubRoom, unsubBot}
	return gw, nil
}

func (g *WSGateway) Close() error {
	g.cancel()
	for _, fn := range g.unsubs {
		_ = fn()
	}
	g.mu.Lock()
	g.closing = true
	for c := range g.clients {
		c.close()
	}
	g.clients = make(map[*wsClient]struct{})
	g.mu.Unlock()
	g.wg.Wait()
	return nil
}

func (g *WSGateway) onRoomEvent(ctx context.Context, _ string, payload []byte) {
	if ctx.Err() != nil {
		return
	}
	var ev domain.RoomEvent
	if err := json.Unmarshal(payload, &ev); err != nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	room, ok, err := g.kernel.GetRoom(ctx, ev.WorkspaceID, ev.RoomID)
	if err != nil || !ok {
		return
	}
	humans := roomHumanMemberSet(room)
	isAppSchemaEvent := ev.Kind == domain.EventAppInstalled || ev.Kind == domain.EventAppUpgraded || ev.Kind == domain.EventAppRolledBack

	g.mu.RLock()
	targets := make([]*wsClient, 0, len(g.clients))
	for c := range g.clients {
		if shouldReceiveRoomEvent(c.principal, room, humans) {
			targets = append(targets, c)
		} else if isAppSchemaEvent && c.principal.ActorKind == domain.ActorBot && isRoomMember(room, c.principal.ActorID) {
			targets = append(targets, c)
		}
	}
	g.mu.RUnlock()

	for _, c := range targets {
		c.Enqueue(payload)
	}
}

func (g *WSGateway) onBotDelivery(_ context.Context, botID string, payload []byte) {
	g.sendToBot(botID, payload)
}

func (g *WSGateway) sendToBot(botID string, payload []byte) {
	g.mu.RLock()
	var targets []*wsClient
	for c := range g.clients {
		if c.principal.ActorKind == domain.ActorBot && c.principal.ActorID == botID {
			targets = append(targets, c)
		}
	}
	g.mu.RUnlock()
	for _, c := range targets {
		c.Enqueue(payload)
	}
}

func (g *WSGateway) broadcastToRoomHumans(room domain.Room, payload []byte, excludeActorID string) {
	humans := roomHumanMemberSet(room)
	g.mu.RLock()
	var targets []*wsClient
	for c := range g.clients {
		if c.principal.ActorID == excludeActorID {
			continue
		}
		if shouldReceiveRoomEvent(c.principal, room, humans) {
			targets = append(targets, c)
		}
	}
	g.mu.RUnlock()
	for _, c := range targets {
		c.Enqueue(payload)
	}
}

func (g *WSGateway) unicastToHuman(userID string, payload []byte) {
	g.mu.RLock()
	var targets []*wsClient
	for c := range g.clients {
		if c.principal.ActorKind == domain.ActorHuman && !c.principal.IsDelegated && c.principal.ActorID == userID {
			targets = append(targets, c)
		}
	}
	g.mu.RUnlock()
	for _, c := range targets {
		c.Enqueue(payload)
	}
}

func (g *WSGateway) tryAddClient(c *wsClient) bool {
	g.mu.Lock()
	if g.closing {
		g.mu.Unlock()
		return false
	}
	g.clients[c] = struct{}{}
	g.wg.Add(2)
	g.mu.Unlock()
	if c.principal.ActorKind == domain.ActorBot {
		g.kernel.SetBotOnline(g.ctx, c.principal.ActorID, true)
	}
	return true
}

func (g *WSGateway) removeClient(c *wsClient) {
	g.mu.Lock()
	delete(g.clients, c)
	stillOnline := false
	if c.principal.ActorKind == domain.ActorBot {
		for other := range g.clients {
			if other.principal.ActorKind == domain.ActorBot && other.principal.ActorID == c.principal.ActorID {
				stillOnline = true
				break
			}
		}
	}
	g.mu.Unlock()
	c.close()
	if c.principal.ActorKind == domain.ActorBot && !stillOnline && g.ctx.Err() == nil {
		g.kernel.SetBotOnline(g.ctx, c.principal.ActorID, false)
	}
}

func (c *wsClient) allowInboundFrame(burst int) bool {
	if c.inLimiter == nil {
		return true
	}
	if c.inLimiter.Allow() {
		c.mu.Lock()
		c.inDrops = 0
		c.errNoticed = false
		c.mu.Unlock()
		return true
	}
	c.mu.Lock()
	c.inDrops++
	drops := c.inDrops
	shouldNotice := !c.errNoticed || drops%20 == 1
	c.errNoticed = true
	c.mu.Unlock()

	if shouldNotice {
		c.Enqueue([]byte(`{"type":"error","error":"rate limit exceeded"}`))
	}
	maxDrops := burst * 2
	if maxDrops < 120 {
		maxDrops = 120
	}
	if drops >= maxDrops {
		c.close()
	}
	return false
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	p, hasPrincipal := auth.PrincipalFromContext(r.Context())
	if !hasPrincipal {
		tok := auth.ExtractBearerToken(r, true)
		if tok == "" {
			writeErr(w, http.StatusUnauthorized, auth.ErrMissingToken)
			return
		}
		var err error
		p, err = s.auth.AuthenticateToken(r.Context(), tok)
		if err != nil {
			status := http.StatusUnauthorized
			if errors.Is(err, auth.ErrCredentialMuted) {
				status = http.StatusForbidden
			}
			writeErr(w, status, err)
			return
		}
	}

	wsID := r.URL.Query().Get("workspace_id")
	if wsID == "" {
		wsID = "ws_default"
	}
	conn, err := upgradeWebSocket(w, r, s.ws.cfg.ReadTimeout, s.ws.cfg.WriteTimeout)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	client := newWSClient(p, wsID, conn)
	if !s.ws.cfg.RateLimitOff {
		client.inLimiter = newWSTokenBucket(s.ws.cfg.InboundFPS, s.ws.cfg.InboundBurst)
	}
	if !s.ws.tryAddClient(client) {
		_ = conn.Close()
		return
	}

	if p.ActorKind == domain.ActorBot {
		frames, err := s.kernel.ComputeBotReconnectFrames(s.ws.ctx, wsID, p.ActorID)
		if err == nil {
			for _, f := range frames {
				if raw, mErr := json.Marshal(f); mErr == nil {
					client.Enqueue(raw)
				}
			}
		}
	}

	done := make(chan struct{})
	go func() {
		defer s.ws.wg.Done()
		defer close(done)
		conn.ReadLoop(func(msg []byte) {
			if s.ws.ctx.Err() != nil {
				return
			}
			if !client.allowInboundFrame(s.ws.cfg.InboundBurst) {
				return
			}
			s.ws.handleEphemeralFrame(s.ws.ctx, client, msg)
		})
	}()

	go func() {
		defer s.ws.wg.Done()
		ticker := time.NewTicker(s.ws.cfg.PingInterval)
		defer func() {
			ticker.Stop()
			s.ws.removeClient(client)
		}()
		for {
			for {
				frame, ok := client.nextFrame()
				if !ok {
					break
				}
				if err := conn.WriteText(frame); err != nil {
					return
				}
			}
			select {
			case <-done:
				return
			case <-s.ws.ctx.Done():
				return
			case <-client.notify:
			case <-ticker.C:
				if err := conn.WritePing(); err != nil {
					return
				}
			}
		}
	}()
}
