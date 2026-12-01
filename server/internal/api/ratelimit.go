package api

import (
	"hash/fnv"
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	rlShardCount       = 64
	defaultRLRPS       = 60.0
	defaultRLBurst     = 120
	defaultRLAuthRPS   = 15.0
	defaultRLAuthBurst = 30
	defaultRLWSFPS     = 30.0
	defaultRLWSBurst   = 60
	defaultRLEntryTTL  = 5 * time.Minute
	defaultRLMaxEntry  = 16384
)

// RateLimitConfig configures HTTP and WebSocket token-bucket rate limits.
type RateLimitConfig struct {
	Enabled    *bool
	RPS        float64
	Burst      int
	AuthRPS    float64
	AuthBurst  int
	WSFPS      float64
	WSBurst    int
	EntryTTL   time.Duration
	MaxEntries int
	TrustProxy bool
}

// BoolPtr returns a pointer to b for configuring optional boolean flags.
func BoolPtr(b bool) *bool {
	return &b
}

type normalizedRateLimitConfig struct {
	Enabled    bool
	RPS        float64
	Burst      int
	AuthRPS    float64
	AuthBurst  int
	WSFPS      float64
	WSBurst    int
	EntryTTL   time.Duration
	MaxEntries int
	TrustProxy bool
}

func normalizeRateLimitConfig(cfg RateLimitConfig) normalizedRateLimitConfig {
	enabled := true
	if cfg.Enabled != nil {
		enabled = *cfg.Enabled
	}
	rps := cfg.RPS
	if rps <= 0 {
		rps = defaultRLRPS
	}
	burst := cfg.Burst
	if burst <= 0 {
		burst = defaultRLBurst
	}
	authRPS := cfg.AuthRPS
	if authRPS <= 0 {
		authRPS = defaultRLAuthRPS
	}
	authBurst := cfg.AuthBurst
	if authBurst <= 0 {
		authBurst = defaultRLAuthBurst
	}
	wsFPS := cfg.WSFPS
	if wsFPS <= 0 {
		wsFPS = defaultRLWSFPS
	}
	wsBurst := cfg.WSBurst
	if wsBurst <= 0 {
		wsBurst = defaultRLWSBurst
	}
	ttl := cfg.EntryTTL
	if ttl <= 0 {
		ttl = defaultRLEntryTTL
	}
	maxEntries := cfg.MaxEntries
	if maxEntries <= 0 {
		maxEntries = defaultRLMaxEntry
	}
	return normalizedRateLimitConfig{
		Enabled:    enabled,
		RPS:        rps,
		Burst:      burst,
		AuthRPS:    authRPS,
		AuthBurst:  authBurst,
		WSFPS:      wsFPS,
		WSBurst:    wsBurst,
		EntryTTL:   ttl,
		MaxEntries: maxEntries,
		TrustProxy: cfg.TrustProxy,
	}
}

type tokenBucketEntry struct {
	tokens     float64
	lastUpdate time.Time
	lastSeen   time.Time
}

type rateLimitShard struct {
	mu        sync.Mutex
	buckets   map[string]*tokenBucketEntry
	lastSweep time.Time
}

// TokenBucketLimiter is a sharded, bounded-memory pure-Go token-bucket limiter.
type TokenBucketLimiter struct {
	shards      [rlShardCount]rateLimitShard
	entryTTL    time.Duration
	shardMaxCap int
}

func NewTokenBucketLimiter(entryTTL time.Duration, maxEntries int) *TokenBucketLimiter {
	if entryTTL <= 0 {
		entryTTL = defaultRLEntryTTL
	}
	if maxEntries <= 0 {
		maxEntries = defaultRLMaxEntry
	}
	shardCap := maxEntries / rlShardCount
	if shardCap < 1 {
		shardCap = 1
	}
	l := &TokenBucketLimiter{
		entryTTL:    entryTTL,
		shardMaxCap: shardCap,
	}
	for i := range l.shards {
		l.shards[i].buckets = make(map[string]*tokenBucketEntry)
	}
	return l
}

func rlShardIndex(key string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return int(h.Sum32() % rlShardCount)
}

func (l *TokenBucketLimiter) Allow(key string, rps float64, burst int) (allowed bool, retryAfterSec int) {
	return l.AllowAt(key, time.Now(), rps, burst)
}

func (l *TokenBucketLimiter) AllowAt(key string, now time.Time, rps float64, burst int) (allowed bool, retryAfterSec int) {
	if l == nil || rps <= 0 || burst <= 0 {
		return true, 0
	}
	sh := &l.shards[rlShardIndex(key)]
	sh.mu.Lock()
	defer sh.mu.Unlock()

	if sh.lastSweep.IsZero() {
		sh.lastSweep = now
	}
	sweepInterval := l.entryTTL / 2
	if sweepInterval <= 0 {
		sweepInterval = time.Second
	}
	if len(sh.buckets) >= l.shardMaxCap || now.Sub(sh.lastSweep) >= sweepInterval {
		l.sweepShardLocked(sh, now)
	}

	b := sh.buckets[key]
	if b == nil {
		if len(sh.buckets) >= l.shardMaxCap {
			evictOldestShardLocked(sh)
		}
		b = &tokenBucketEntry{
			tokens:     float64(burst),
			lastUpdate: now,
			lastSeen:   now,
		}
		sh.buckets[key] = b
	}

	if elapsed := now.Sub(b.lastUpdate).Seconds(); elapsed > 0 {
		b.tokens += elapsed * rps
		if b.tokens > float64(burst) {
			b.tokens = float64(burst)
		}
		b.lastUpdate = now
	}
	b.lastSeen = now

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, 0
	}
	waitSec := int(math.Ceil((1.0 - b.tokens) / rps))
	if waitSec < 1 {
		waitSec = 1
	}
	return false, waitSec
}

func (l *TokenBucketLimiter) sweepShardLocked(sh *rateLimitShard, now time.Time) int {
	removed := 0
	for k, b := range sh.buckets {
		if now.Sub(b.lastSeen) >= l.entryTTL {
			delete(sh.buckets, k)
			removed++
		}
	}
	sh.lastSweep = now
	return removed
}

func evictOldestShardLocked(sh *rateLimitShard) {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, b := range sh.buckets {
		if first || b.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = b.lastSeen
			first = false
		}
	}
	if !first {
		delete(sh.buckets, oldestKey)
	}
}

// Sweep evicts all idle entries older than entryTTL across every shard.
func (l *TokenBucketLimiter) Sweep(now time.Time) int {
	if l == nil {
		return 0
	}
	total := 0
	for i := range l.shards {
		sh := &l.shards[i]
		sh.mu.Lock()
		total += l.sweepShardLocked(sh, now)
		sh.mu.Unlock()
	}
	return total
}

// Len returns the current number of tracked buckets across all shards.
func (l *TokenBucketLimiter) Len() int {
	if l == nil {
		return 0
	}
	total := 0
	for i := range l.shards {
		sh := &l.shards[i]
		sh.mu.Lock()
		total += len(sh.buckets)
		sh.mu.Unlock()
	}
	return total
}

type wsTokenBucket struct {
	mu         sync.Mutex
	fps        float64
	burst      int
	tokens     float64
	lastUpdate time.Time
}

func newWSTokenBucket(fps float64, burst int) *wsTokenBucket {
	if fps <= 0 || burst <= 0 {
		return nil
	}
	return &wsTokenBucket{
		fps:        fps,
		burst:      burst,
		tokens:     float64(burst),
		lastUpdate: time.Now(),
	}
}

func (b *wsTokenBucket) Allow() bool {
	if b == nil {
		return true
	}
	now := time.Now()
	b.mu.Lock()
	defer b.mu.Unlock()
	if elapsed := now.Sub(b.lastUpdate).Seconds(); elapsed > 0 {
		b.tokens += elapsed * b.fps
		if b.tokens > float64(b.burst) {
			b.tokens = float64(b.burst)
		}
		b.lastUpdate = now
	}
	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true
	}
	return false
}

func isAuthOrUploadTier(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(p, "/v1/auth/") {
		return true
	}
	if r.Method == http.MethodPost && strings.HasPrefix(p, "/v1/rooms/") && strings.HasSuffix(p, "/artifacts") {
		return true
	}
	return false
}

func clientIPFromRequest(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			if first, _, ok := strings.Cut(xff, ","); ok {
				xff = strings.TrimSpace(first)
			}
			if ip := net.ParseIP(xff); ip != nil {
				return ip.String()
			}
		}
		if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
			if ip := net.ParseIP(xrip); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}
