package memory

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/server/internal/ports"
)

type cacheEntry struct {
	val       []byte
	numVal    int64
	expiresAt time.Time
}

func (e cacheEntry) expired(now time.Time) bool {
	return !e.expiresAt.IsZero() && !now.Before(e.expiresAt)
}

type Cache struct {
	mu      sync.Mutex
	entries map[string]cacheEntry
}

var _ ports.StateCache = (*Cache)(nil)

func NewCache() *Cache {
	return &Cache{
		entries: make(map[string]cacheEntry),
	}
}

func (c *Cache) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]cacheEntry)
	return nil
}

func (c *Cache) Get(_ context.Context, key string) ([]byte, bool, error) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || e.expired(now) {
		if ok {
			delete(c.entries, key)
		}
		return nil, false, nil
	}
	return append([]byte(nil), e.val...), true, nil
}

func (c *Cache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = cacheEntry{
		val:       append([]byte(nil), val...),
		expiresAt: exp,
	}
	return nil
}

func (c *Cache) Delete(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
	return nil
}

func (c *Cache) SetNXWithTTL(_ context.Context, key string, val []byte, ttl time.Duration) (bool, error) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[key]; ok && !e.expired(now) {
		return false, nil
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	c.entries[key] = cacheEntry{
		val:       append([]byte(nil), val...),
		expiresAt: exp,
	}
	return true, nil
}

func (c *Cache) IncrWithTTL(_ context.Context, key string, ttl time.Duration) (int64, error) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || e.expired(now) {
		var exp time.Time
		if ttl > 0 {
			exp = now.Add(ttl)
		}
		c.entries[key] = cacheEntry{
			val:       []byte("1"),
			numVal:    1,
			expiresAt: exp,
		}
		return 1, nil
	}
	e.numVal++
	e.val = []byte(strconv.FormatInt(e.numVal, 10))
	c.entries[key] = e
	return e.numVal, nil
}

func (c *Cache) SetOnlineNode(ctx context.Context, actorID, nodeID string, ttl time.Duration) error {
	return c.Set(ctx, "online:"+actorID, []byte(nodeID), ttl)
}

func (c *Cache) GetOnlineNode(ctx context.Context, actorID string) (string, bool, error) {
	v, ok, err := c.Get(ctx, "online:"+actorID)
	if err != nil || !ok {
		return "", false, err
	}
	return string(v), true, nil
}
