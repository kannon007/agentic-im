package proc

import (
	"bytes"
	"sync"
)

// LimitedBuffer is a thread-safe bounded buffer that discards bytes beyond maxBytes
// so runaway child stdout/stderr never causes unbounded memory growth.
type LimitedBuffer struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	maxBytes int
}

func NewLimitedBuffer(maxBytes int) *LimitedBuffer {
	if maxBytes <= 0 {
		maxBytes = 4 * 1024 * 1024
	}
	return &LimitedBuffer{maxBytes: maxBytes}
}

func (b *LimitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	rem := b.maxBytes - b.buf.Len()
	if rem <= 0 {
		return len(p), nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		return len(p), nil
	}
	_, _ = b.buf.Write(p)
	return len(p), nil
}

func (b *LimitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
