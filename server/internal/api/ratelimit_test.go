package api_test

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func newRateLimitHarness(t *testing.T, rl api.RateLimitConfig) (*testHarness, string, string) {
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
	a, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("new auth: %v", err)
	}
	srv, err := api.NewServer(k, a, api.ServerOptions{
		ArtifactDir: t.TempDir(),
		RateLimit:   rl,
		WS: api.WSConfig{
			ReadTimeout:  10 * time.Second,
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
	h := &testHarness{t: t, drivers: drivers, kernel: k, auth: a, srv: srv, ts: ts}
	meTok := h.issueHuman("u_me", "Me")
	aliceTok := h.issueHuman("u_alice", "Alice")
	return h, meTok, aliceTok
}

func TestTokenBucketLimiterRefillAndBoundedEviction(t *testing.T) {
	lim := api.NewTokenBucketLimiter(10*time.Second, 128) // 128/64 = 2 entries per shard max
	t0 := time.Unix(1_700_000_000, 0)

	// Burst of 3 succeeds, 4th fails with Retry-After >= 1.
	for i := 0; i < 3; i++ {
		if ok, _ := lim.AllowAt("ip1|u1", t0, 2, 3); !ok {
			t.Fatalf("expected burst request %d to succeed", i)
		}
	}
	if ok, retry := lim.AllowAt("ip1|u1", t0, 2, 3); ok || retry < 1 {
		t.Fatalf("expected rejection with retry>=1, got ok=%v retry=%d", ok, retry)
	}

	// Advance 1s -> 2 tokens refilled.
	if ok, _ := lim.AllowAt("ip1|u1", t0.Add(time.Second), 2, 3); !ok {
		t.Fatalf("expected refill after 1s")
	}

	// Flood 1000 distinct keys -> total tracked entries must stay bounded <= 128.
	for i := 0; i < 1000; i++ {
		key := fmt.Sprintf("flood|%d", i)
		lim.AllowAt(key, t0.Add(time.Duration(i)*time.Millisecond), 10, 10)
	}
	if got := lim.Len(); got > 128 {
		t.Fatalf("expected bounded bucket count <= 128, got %d", got)
	}

	// Advancing past EntryTTL and calling Sweep evicts all idle entries.
	evicted := lim.Sweep(t0.Add(20 * time.Second))
	if evicted == 0 || lim.Len() != 0 {
		t.Fatalf("expected all expired entries evicted, evicted=%d remaining=%d", evicted, lim.Len())
	}
}

func TestHTTPRateLimit429RetryAfterActorIsolationAndHealthzBypass(t *testing.T) {
	h, meTok, aliceTok := newRateLimitHarness(t, api.RateLimitConfig{
		Enabled:   api.BoolPtr(true),
		RPS:       1,
		Burst:     3,
		AuthRPS:   1,
		AuthBurst: 2,
	})

	// 1. General API burst=3 for u_me -> 4th returns 429 + Retry-After >= 1.
	for i := 0; i < 3; i++ {
		if code, body := h.doReq(http.MethodGet, "/v1/rooms", meTok, nil); code != http.StatusOK {
			t.Fatalf("expected 200 on request %d, got %d %s", i, code, body)
		}
	}
	code, body := h.doReq(http.MethodGet, "/v1/rooms", meTok, nil)
	if code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 4th request, got %d %s", code, body)
	}
	if !strings.Contains(string(body), `"rate limit exceeded"`) {
		t.Fatalf("expected rate limit exceeded json, got %s", body)
	}

	// Verify Retry-After header directly via http.Client.
	req, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/v1/rooms", nil)
	req.Header.Set("Authorization", "Bearer "+meTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", resp.StatusCode)
	}
	ra, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || ra < 1 {
		t.Fatalf("expected integer Retry-After >= 1, got %q", resp.Header.Get("Retry-After"))
	}

	// 2. Account isolation on same IP: Alice still has her own bucket and gets 200!
	if code, body := h.doReq(http.MethodGet, "/v1/rooms", aliceTok, nil); code != http.StatusOK {
		t.Fatalf("expected 200 for distinct account u_alice, got %d %s", code, body)
	}

	// 3. /healthz never trips rate limits.
	for i := 0; i < 20; i++ {
		if code, body := h.doReq(http.MethodGet, "/healthz", "", nil); code != http.StatusOK {
			t.Fatalf("expected /healthz 200 on iteration %d, got %d %s", i, code, body)
		}
	}

	// 4. Auth/Upload tier uses stricter AuthBurst=2.
	for i := 0; i < 2; i++ {
		c, _ := h.doReq(http.MethodPost, "/v1/auth/dev-token", "", map[string]any{"user_id": "u_me"})
		if c != http.StatusOK {
			t.Fatalf("expected 200 on auth request %d, got %d", i, c)
		}
	}
	if c, _ := h.doReq(http.MethodPost, "/v1/auth/dev-token", "", map[string]any{"user_id": "u_me"}); c != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd auth request (AuthBurst=2), got %d", c)
	}
}

func TestHTTPRateLimitDisabledBypass(t *testing.T) {
	h, meTok, _ := newRateLimitHarness(t, api.RateLimitConfig{
		Enabled: api.BoolPtr(false),
		RPS:     1,
		Burst:   1,
	})
	for i := 0; i < 15; i++ {
		if code, body := h.doReq(http.MethodGet, "/v1/rooms", meTok, nil); code != http.StatusOK {
			t.Fatalf("expected 200 when rate limit disabled (iter %d), got %d %s", i, code, body)
		}
	}
}

func dialTestWS(t *testing.T, baseURL, token string) (net.Conn, *bufio.Reader) {
	t.Helper()
	addr := strings.TrimPrefix(baseURL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	var keyRaw [16]byte
	_, _ = rand.Read(keyRaw[:])
	wsKey := base64.StdEncoding.EncodeToString(keyRaw[:])

	req := fmt.Sprintf("GET /v1/ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nAuthorization: Bearer %s\r\n\r\n",
		addr, wsKey, token)
	if _, err := conn.Write([]byte(req)); err != nil {
		_ = conn.Close()
		t.Fatalf("write ws handshake: %v", err)
	}
	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil || !strings.Contains(statusLine, "101") {
		_ = conn.Close()
		t.Fatalf("ws handshake failed: line=%q err=%v", statusLine, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			_ = conn.Close()
			t.Fatalf("ws headers: %v", err)
		}
		if line == "\r\n" {
			break
		}
	}
	return conn, br
}

func writeMaskedTextFrame(t *testing.T, conn net.Conn, payload []byte) {
	t.Helper()
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	header := []byte{0x81}
	n := len(payload)
	if n < 126 {
		header = append(header, 0x80|byte(n))
	} else {
		header = append(header, 0x80|126, byte(n>>8), byte(n))
	}
	header = append(header, mask[:]...)
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	if _, err := conn.Write(append(header, masked...)); err != nil {
		t.Fatalf("writeMaskedTextFrame: %v", err)
	}
}

func readServerTextFrame(br *bufio.Reader, conn net.Conn, timeout time.Duration) (string, error) {
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	for {
		b0, err := br.ReadByte()
		if err != nil {
			return "", err
		}
		b1, err := br.ReadByte()
		if err != nil {
			return "", err
		}
		opcode := b0 & 0x0f
		length := int64(b1 & 0x7f)
		switch length {
		case 126:
			var ext [2]byte
			if _, err := io.ReadFull(br, ext[:]); err != nil {
				return "", err
			}
			length = int64(binary.BigEndian.Uint16(ext[:]))
		case 127:
			var ext [8]byte
			if _, err := io.ReadFull(br, ext[:]); err != nil {
				return "", err
			}
			length = int64(binary.BigEndian.Uint64(ext[:]))
		}
		buf := make([]byte, length)
		if _, err := io.ReadFull(br, buf); err != nil {
			return "", err
		}
		if opcode == 0x9 || opcode == 0xA {
			continue
		}
		if opcode == 0x1 {
			return string(buf), nil
		}
		return "", fmt.Errorf("unexpected opcode %d", opcode)
	}
}

func TestWSInboundFrameRateGuard(t *testing.T) {
	h, meTok, aliceTok := newRateLimitHarness(t, api.RateLimitConfig{
		Enabled: api.BoolPtr(true),
		RPS:     60,
		Burst:   120,
		WSFPS:   1,
		WSBurst: 3,
	})

	if code, body := h.doReq(http.MethodPost, "/v1/rooms", meTok, map[string]any{
		"room_id": "room_ws_rl",
		"title":   "WS RL",
		"members": []map[string]any{
			{"id": "u_me", "name": "Me", "kind": "human", "is_admin": true},
			{"id": "u_alice", "name": "Alice", "kind": "human"},
		},
	}); code != http.StatusCreated {
		t.Fatalf("create room: %d %s", code, body)
	}

	meConn, meBR := dialTestWS(t, h.ts.URL, meTok)
	defer func() { _ = meConn.Close() }()
	aliceConn, aliceBR := dialTestWS(t, h.ts.URL, aliceTok)
	defer func() { _ = aliceConn.Close() }()

	// Rapidly flood 10 typing frames from me (WSBurst=3).
	framePayload := []byte(`{"plane":"ephemeral","ephemeral_kind":"typing","room_id":"room_ws_rl"}`)
	for i := 0; i < 10; i++ {
		writeMaskedTextFrame(t, meConn, framePayload)
	}

	// me should receive a rate limit error notice frame.
	notice, err := readServerTextFrame(meBR, meConn, 2*time.Second)
	if err != nil {
		t.Fatalf("expected WS error notice frame, got err=%v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(notice), &parsed); err != nil || parsed["type"] != "error" || parsed["error"] != "rate limit exceeded" {
		t.Fatalf("unexpected WS notice frame: %q", notice)
	}

	// alice should receive at most 3 forwarded typing frames (7 excess dropped!).
	forwarded := 0
	for i := 0; i < 5; i++ {
		msg, err := readServerTextFrame(aliceBR, aliceConn, 250*time.Millisecond)
		if err != nil {
			break
		}
		if strings.Contains(msg, `"ephemeral_kind":"typing"`) {
			forwarded++
		}
	}
	if forwarded == 0 || forwarded > 3 {
		t.Fatalf("expected 1..3 forwarded typing frames (burst=3), got %d", forwarded)
	}
}
