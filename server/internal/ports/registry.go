package ports

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

type StoreFactory func(ctx context.Context) (EventStore, error)
type CacheFactory func(ctx context.Context) (StateCache, error)
type BrokerFactory func(ctx context.Context) (EventBroker, error)

type Drivers struct {
	Store  EventStore
	Cache  StateCache
	Broker EventBroker
}

func (d *Drivers) Close() error {
	if d == nil {
		return nil
	}
	var errs []error
	if d.Broker != nil {
		if err := d.Broker.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if d.Cache != nil {
		if err := d.Cache.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if d.Store != nil {
		if err := d.Store.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

var (
	regMu           sync.RWMutex
	storeFactories  = make(map[string]StoreFactory)
	cacheFactories  = make(map[string]CacheFactory)
	brokerFactories = make(map[string]BrokerFactory)
)

func RegisterStore(name string, factory StoreFactory) {
	regMu.Lock()
	defer regMu.Unlock()
	storeFactories[strings.ToLower(strings.TrimSpace(name))] = factory
}

func RegisterCache(name string, factory CacheFactory) {
	regMu.Lock()
	defer regMu.Unlock()
	cacheFactories[strings.ToLower(strings.TrimSpace(name))] = factory
}

func RegisterBroker(name string, factory BrokerFactory) {
	regMu.Lock()
	defer regMu.Unlock()
	brokerFactories[strings.ToLower(strings.TrimSpace(name))] = factory
}

func OpenStore(ctx context.Context, name string) (EventStore, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	regMu.RLock()
	f, ok := storeFactories[key]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("event store driver %q is not registered", name)
	}
	return f(ctx)
}

func OpenCache(ctx context.Context, name string) (StateCache, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	regMu.RLock()
	f, ok := cacheFactories[key]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("state cache driver %q is not registered", name)
	}
	return f(ctx)
}

func OpenBroker(ctx context.Context, name string) (EventBroker, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	regMu.RLock()
	f, ok := brokerFactories[key]
	regMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("event broker driver %q is not registered", name)
	}
	return f(ctx)
}

// OpenFromEnv opens the configured EventStore, StateCache, and EventBroker drivers.
// Defaults: OPENIM_STORE=pebble, OPENIM_CACHE=memory, OPENIM_BROKER=memory.
// Pebble adapters read OPENIM_PEBBLE_DIR (default ./data/pebble).
// Postgres adapters (OPENIM_STORE=postgres|postgresql|pgsql) read OPENIM_POSTGRES_DSN (or DATABASE_URL).
func OpenFromEnv(ctx context.Context) (*Drivers, error) {
	storeName := getenv("OPENIM_STORE", "pebble")
	cacheName := getenv("OPENIM_CACHE", "memory")
	brokerName := getenv("OPENIM_BROKER", "memory")

	store, err := OpenStore(ctx, storeName)
	if err != nil {
		return nil, err
	}
	cache, err := OpenCache(ctx, cacheName)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	broker, err := OpenBroker(ctx, brokerName)
	if err != nil {
		_ = cache.Close()
		_ = store.Close()
		return nil, err
	}
	return &Drivers{
		Store:  store,
		Cache:  cache,
		Broker: broker,
	}, nil
}

func getenv(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}
