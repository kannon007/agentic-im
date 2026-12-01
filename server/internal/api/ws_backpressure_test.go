package api

import (
	"net"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
)

func TestWSClientRingBuffer128OverflowEmitsSyncRequired(t *testing.T) {
	c1, c2 := net.Pipe()
	defer func() {
		_ = c1.Close()
		_ = c2.Close()
	}()
	wc := &wsConn{conn: c1, writeTimeout: time.Second, readTimeout: time.Second}
	client := newWSClient(auth.Principal{ActorID: "u_slow"}, "ws_default", wc)

	// Fill all 128 slots without draining
	for i := 0; i < wsRingCapacity; i++ {
		client.Enqueue([]byte(`{"seq":1}`))
	}
	// 129th frame overflows -> drops live frames and flags syncRequired
	client.Enqueue([]byte(`{"seq":129}`))

	frame, ok := client.nextFrame()
	if !ok || string(frame) != `{"type":"sync_required"}` {
		t.Fatalf("expected sync_required on overflow, got ok=%v frame=%q", ok, frame)
	}
	if _, ok := client.nextFrame(); ok {
		t.Fatalf("expected buffered live frames to be dropped on overflow")
	}
}
