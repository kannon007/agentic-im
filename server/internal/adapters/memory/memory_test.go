package memory_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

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

func TestMemoryBrokerUnsubAndCloseWaitForInFlightHandler(t *testing.T) {
	t.Run("unsub blocks until handler exits", func(t *testing.T) {
		b := memory.NewBroker()
		defer func() { _ = b.Close() }()

		entered := make(chan struct{})
		release := make(chan struct{})
		var finished atomic.Bool

		unsub, err := b.Subscribe(context.Background(), "room.events", "g1", func(ctx context.Context, _ string, _ []byte) {
			close(entered)
			<-release
			finished.Store(true)
		})
		if err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
		if err := b.Publish(context.Background(), "room.events", "r1", []byte("hello")); err != nil {
			t.Fatalf("Publish: %v", err)
		}
		<-entered

		unsubDone := make(chan struct{})
		go func() {
			_ = unsub()
			close(unsubDone)
		}()

		select {
		case <-unsubDone:
			t.Fatalf("unsub returned while handler was still in-flight")
		case <-time.After(40 * time.Millisecond):
		}

		close(release)
		select {
		case <-unsubDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("unsub did not return after handler exited")
		}
		if !finished.Load() {
			t.Fatalf("expected handler to have finished before unsub returned")
		}
		// Calling unsub a second time must be safe and non-blocking.
		_ = unsub()
	})

	t.Run("Close blocks until handler exits", func(t *testing.T) {
		b := memory.NewBroker()

		entered := make(chan struct{})
		release := make(chan struct{})
		var finished atomic.Bool

		_, err := b.Subscribe(context.Background(), "room.events", "g1", func(ctx context.Context, _ string, _ []byte) {
			close(entered)
			<-release
			finished.Store(true)
		})
		if err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
		if err := b.Publish(context.Background(), "room.events", "r1", []byte("hello")); err != nil {
			t.Fatalf("Publish: %v", err)
		}
		<-entered

		closeDone := make(chan struct{})
		go func() {
			_ = b.Close()
			close(closeDone)
		}()

		select {
		case <-closeDone:
			t.Fatalf("Broker.Close returned while handler was still in-flight")
		case <-time.After(40 * time.Millisecond):
		}

		close(release)
		select {
		case <-closeDone:
		case <-time.After(2 * time.Second):
			t.Fatalf("Broker.Close did not return after handler exited")
		}
		if !finished.Load() {
			t.Fatalf("expected handler to have finished before Broker.Close returned")
		}
	})
}
