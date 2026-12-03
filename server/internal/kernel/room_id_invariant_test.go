package kernel_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func TestCreateRoomAutoGeneratesCanonicalIDAndRejectsInvalidID(t *testing.T) {
	ctx := context.Background()
	store := memory.NewStore()
	drivers := &ports.Drivers{
		Store:  store,
		Cache:  memory.NewCache(),
		Broker: memory.NewBroker(),
	}
	k, err := kernel.New(drivers, kernel.Config{})
	if err != nil {
		t.Fatalf("kernel.New: %v", err)
	}
	defer func() { _ = k.Close() }()

	r1, err := k.CreateRoom(ctx, domain.Room{
		Name: "Auto ID Group 1",
		Members: []domain.RoomMember{
			{ID: "u_1", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom(empty id) 1: %v", err)
	}
	if !strings.HasPrefix(r1.RoomID, "room_") || len(r1.RoomID) < 10 {
		t.Fatalf("expected auto-generated room_ ID, got %q", r1.RoomID)
	}

	r2, err := k.CreateRoom(ctx, domain.Room{
		RoomID: "   ",
		Name:   "Auto ID Group 2",
		Members: []domain.RoomMember{
			{ID: "u_1", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom(whitespace id) 2: %v", err)
	}
	if r2.RoomID == "" || r2.RoomID == r1.RoomID {
		t.Fatalf("expected distinct auto-generated room_ ID, got r1=%q r2=%q", r1.RoomID, r2.RoomID)
	}

	if _, err := k.CreateRoom(ctx, domain.Room{
		RoomID: "bad/room",
		Name:   "Bad Room",
	}); err == nil {
		t.Fatalf("expected error for room_id containing slash")
	}
}

func TestStorageAdaptersRejectEmptyRoomID(t *testing.T) {
	ctx := context.Background()

	memStore := memory.NewStore()
	if err := memStore.SaveRoom(ctx, domain.Room{RoomID: "  ", Name: "Empty"}); err == nil {
		t.Fatalf("memory.SaveRoom accepted empty room_id")
	}

	pebbleStore, err := pebble.Open(t.TempDir())
	if err != nil {
		t.Fatalf("pebble.Open: %v", err)
	}
	defer func() { _ = pebbleStore.Close() }()
	if err := pebbleStore.SaveRoom(ctx, domain.Room{RoomID: "", Name: "Empty"}); err == nil {
		t.Fatalf("pebble.SaveRoom accepted empty room_id")
	}
}
