package memory_test

import (
	"context"
	"testing"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/ports"
	"github.com/kannon007/agentic-im/server/internal/ports/porttest"
)

func TestMemoryStoreConformance(t *testing.T) {
	porttest.RunEventStoreConformance(t, func(*testing.T) ports.EventStore {
		return memory.NewStore()
	})
}

func TestMemoryCacheConformance(t *testing.T) {
	porttest.RunStateCacheConformance(t, func(*testing.T) ports.StateCache {
		return memory.NewCache()
	})
}

func TestMemoryBrokerConformance(t *testing.T) {
	porttest.RunEventBrokerConformance(t, func(*testing.T) ports.EventBroker {
		return memory.NewBroker()
	})
}

func TestMemoryDriversRegisteredInRegistry(t *testing.T) {
	t.Setenv("OPENIM_STORE", "memory")
	t.Setenv("OPENIM_CACHE", "memory")
	t.Setenv("OPENIM_BROKER", "memory")
	drivers, err := ports.OpenFromEnv(context.Background())
	if err != nil {
		t.Fatalf("OpenFromEnv: %v", err)
	}
	defer func() { _ = drivers.Close() }()
}
