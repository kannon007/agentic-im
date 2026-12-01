package porttest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

// RunEventStoreConformance verifies all EventStore contract invariants against any driver implementation.
func RunEventStoreConformance(t *testing.T, factory func(t *testing.T) ports.EventStore) {
	t.Helper()

	t.Run("RoomAndEventIdempotencyAndLoadEvents", func(t *testing.T) {
		ctx := context.Background()
		store := factory(t)
		defer func() { _ = store.Close() }()

		room := domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      "room_1",
			Name:        "General",
			Members: []domain.RoomMember{
				{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman},
				{ID: "bot_1", Name: "Helper", Kind: domain.ActorBot, OwnerUserID: "u_alice"},
			},
		}
		if err := store.SaveRoom(ctx, room); err != nil {
			t.Fatalf("SaveRoom: %v", err)
		}
		if err := store.SaveRoom(ctx, domain.Room{WorkspaceID: "ws_2", RoomID: "room_other", Name: "Other"}); err != nil {
			t.Fatalf("SaveRoom ws_2: %v", err)
		}

		gotRoom, ok, err := store.GetRoom(ctx, "ws_1", "room_1")
		if err != nil || !ok || gotRoom.Name != "General" {
			t.Fatalf("GetRoom failed: room=%+v ok=%v err=%v", gotRoom, ok, err)
		}
		if _, ok, err := store.GetRoom(ctx, "ws_1", "missing"); err != nil || ok {
			t.Fatalf("expected missing room ok=false, got ok=%v err=%v", ok, err)
		}

		ws1Rooms, err := store.ListRooms(ctx, "ws_1")
		if err != nil || len(ws1Rooms) != 1 || ws1Rooms[0].RoomID != "room_1" {
			t.Fatalf("ListRooms ws_1 mismatch: %+v err=%v", ws1Rooms, err)
		}

		// Append 3 visible events
		for i := 1; i <= 3; i++ {
			ev, dedup, err := store.AppendEvent(ctx, domain.RoomEvent{
				WorkspaceID: "ws_1",
				RoomID:      "room_1",
				ClientMsgID: fmt.Sprintf("cmsg-%d", i),
				Kind:        domain.EventChatMessage,
				ActorID:     "u_alice",
				ActorName:   "Alice",
				ActorKind:   domain.ActorHuman,
				OwnerGate:   domain.GateNotApplicable,
				CreatedAtMs: int64(1000 + i),
				Payload:     map[string]any{"text": fmt.Sprintf("hello %d", i)},
			}, true)
			if err != nil || dedup || ev.Seq != int64(i) {
				t.Fatalf("AppendEvent #%d unexpected: ev=%+v dedup=%v err=%v", i, ev, dedup, err)
			}
		}

		// Idempotent retry with same (ws, room, actor_id, client_msg_id)
		dupEv, dedup, err := store.AppendEvent(ctx, domain.RoomEvent{
			WorkspaceID: "ws_1",
			RoomID:      "room_1",
			ClientMsgID: "cmsg-2",
			Kind:        domain.EventChatMessage,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			OwnerGate:   domain.GateNotApplicable,
			Payload:     map[string]any{"text": "retry"},
		}, true)
		if err != nil || !dedup || dupEv.Seq != 2 {
			t.Fatalf("expected idempotent hit seq=2 dedup=true, got ev=%+v dedup=%v err=%v", dupEv, dedup, err)
		}

		// Different actor with same client_msg_id is NOT a duplicate
		bobEv, dedup, err := store.AppendEvent(ctx, domain.RoomEvent{
			WorkspaceID: "ws_1",
			RoomID:      "room_1",
			ClientMsgID: "cmsg-2",
			Kind:        domain.EventChatMessage,
			ActorID:     "u_bob",
			ActorKind:   domain.ActorHuman,
			OwnerGate:   domain.GateNotApplicable,
			CreatedAtMs: 1004,
			Payload:     map[string]any{"text": "bob msg"},
		}, true)
		if err != nil || dedup || bobEv.Seq != 4 {
			t.Fatalf("expected bob seq=4 dedup=false, got ev=%+v dedup=%v err=%v", bobEv, dedup, err)
		}

		// Background invisible event increments LastSeq (5) but NOT LastVisibleSeq (stays 4)
		bgEv, dedup, err := store.AppendEvent(ctx, domain.RoomEvent{
			WorkspaceID: "ws_1",
			RoomID:      "room_1",
			ClientMsgID: "bg-1",
			Kind:        domain.EventAppStatePatched,
			ActorID:     "bot_1",
			ActorKind:   domain.ActorBot,
			OwnerGate:   domain.GateNotApplicable,
			CreatedAtMs: 1005,
			Payload:     map[string]any{"app_id": "tasks"},
		}, false)
		if err != nil || dedup || bgEv.Seq != 5 {
			t.Fatalf("expected bg event seq=5, got ev=%+v dedup=%v err=%v", bgEv, dedup, err)
		}

		updatedRoom, ok, err := store.GetRoom(ctx, "ws_1", "room_1")
		if err != nil || !ok {
			t.Fatalf("GetRoom after events: ok=%v err=%v", ok, err)
		}
		if updatedRoom.LastSeq != 5 || updatedRoom.LastVisibleSeq != 4 {
			t.Fatalf("expected LastSeq=5 LastVisibleSeq=4, got LastSeq=%d LastVisibleSeq=%d", updatedRoom.LastSeq, updatedRoom.LastVisibleSeq)
		}

		// LoadEvents ascending slice & limit
		page1, err := store.LoadEvents(ctx, "ws_1", "room_1", 1, 2)
		if err != nil || len(page1) != 2 || page1[0].Seq != 2 || page1[1].Seq != 3 {
			t.Fatalf("LoadEvents page1 mismatch: %+v err=%v", page1, err)
		}
		page2, err := store.LoadEvents(ctx, "ws_1", "room_1", 3, 10)
		if err != nil || len(page2) != 2 || page2[0].Seq != 4 || page2[1].Seq != 5 {
			t.Fatalf("LoadEvents page2 mismatch: %+v err=%v", page2, err)
		}
	})

	t.Run("LoadEventsBeforePagination", func(t *testing.T) {
		ctx := context.Background()
		store := factory(t)
		defer func() { _ = store.Close() }()

		if err := store.SaveRoom(ctx, domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      "room_empty",
			Name:        "Empty",
		}); err != nil {
			t.Fatalf("SaveRoom empty: %v", err)
		}
		if err := store.SaveRoom(ctx, domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      "room_rev",
			Name:        "Reverse",
		}); err != nil {
			t.Fatalf("SaveRoom rev: %v", err)
		}
		if err := store.SaveRoom(ctx, domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      "room_other_tail",
			Name:        "Other Tail",
		}); err != nil {
			t.Fatalf("SaveRoom other: %v", err)
		}

		// Empty room
		emptyEvs, emptyMore, err := store.LoadEventsBefore(ctx, "ws_1", "room_empty", 0, 5)
		if err != nil || len(emptyEvs) != 0 || emptyMore {
			t.Fatalf("expected empty room emptyEvs=[], hasMore=false, got len=%d hasMore=%v err=%v", len(emptyEvs), emptyMore, err)
		}

		// Populate 7 events in room_rev and 2 in room_other_tail to verify prefix isolation
		for i := 1; i <= 7; i++ {
			if _, _, err := store.AppendEvent(ctx, domain.RoomEvent{
				WorkspaceID: "ws_1",
				RoomID:      "room_rev",
				ClientMsgID: fmt.Sprintf("rev-%d", i),
				Kind:        domain.EventChatMessage,
				ActorID:     "u_alice",
				ActorKind:   domain.ActorHuman,
				OwnerGate:   domain.GateNotApplicable,
				CreatedAtMs: int64(3000 + i),
				Payload:     map[string]any{"text": fmt.Sprintf("m%d", i)},
			}, true); err != nil {
				t.Fatalf("AppendEvent %d: %v", i, err)
			}
		}
		for i := 1; i <= 2; i++ {
			if _, _, err := store.AppendEvent(ctx, domain.RoomEvent{
				WorkspaceID: "ws_1",
				RoomID:      "room_other_tail",
				Kind:        domain.EventChatMessage,
				ActorID:     "u_alice",
				ActorKind:   domain.ActorHuman,
				OwnerGate:   domain.GateNotApplicable,
				CreatedAtMs: int64(4000 + i),
				Payload:     map[string]any{"text": "other"},
			}, true); err != nil {
				t.Fatalf("AppendEvent other %d: %v", i, err)
			}
		}

		// Latest page (beforeSeq <= 0, limit=3): expects [5, 6, 7], hasMore=true
		p1, more1, err := store.LoadEventsBefore(ctx, "ws_1", "room_rev", 0, 3)
		if err != nil || !more1 || len(p1) != 3 || p1[0].Seq != 5 || p1[1].Seq != 6 || p1[2].Seq != 7 {
			t.Fatalf("LoadEventsBefore latest page mismatch: evs=%+v hasMore=%v err=%v", p1, more1, err)
		}

		// Middle page (beforeSeq=5, limit=3): expects [2, 3, 4], hasMore=true
		p2, more2, err := store.LoadEventsBefore(ctx, "ws_1", "room_rev", p1[0].Seq, 3)
		if err != nil || !more2 || len(p2) != 3 || p2[0].Seq != 2 || p2[1].Seq != 3 || p2[2].Seq != 4 {
			t.Fatalf("LoadEventsBefore middle page mismatch: evs=%+v hasMore=%v err=%v", p2, more2, err)
		}

		// Head page (beforeSeq=2, limit=3): expects [1], hasMore=false
		p3, more3, err := store.LoadEventsBefore(ctx, "ws_1", "room_rev", p2[0].Seq, 3)
		if err != nil || more3 || len(p3) != 1 || p3[0].Seq != 1 {
			t.Fatalf("LoadEventsBefore head page mismatch: evs=%+v hasMore=%v err=%v", p3, more3, err)
		}

		// Exact boundary at head (beforeSeq=4, limit=3): expects [1, 2, 3], hasMore=false
		exactHead, moreExact, err := store.LoadEventsBefore(ctx, "ws_1", "room_rev", 4, 3)
		if err != nil || moreExact || len(exactHead) != 3 || exactHead[0].Seq != 1 || exactHead[2].Seq != 3 {
			t.Fatalf("LoadEventsBefore exact head mismatch: evs=%+v hasMore=%v err=%v", exactHead, moreExact, err)
		}

		// Before seq=1: empty, hasMore=false
		p4, more4, err := store.LoadEventsBefore(ctx, "ws_1", "room_rev", 1, 3)
		if err != nil || more4 || len(p4) != 0 {
			t.Fatalf("LoadEventsBefore beforeSeq=1 expected empty, got evs=%+v hasMore=%v err=%v", p4, more4, err)
		}
	})

	t.Run("UserPtsPaginationAndReadWatermarkUnread", func(t *testing.T) {
		ctx := context.Background()
		store := factory(t)
		defer func() { _ = store.Close() }()

		room := domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      "room_pts",
			Name:        "Pts Room",
			Members: []domain.RoomMember{
				{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman},
				{ID: "bot_pts", Name: "PtsBot", Kind: domain.ActorBot, OwnerUserID: "u_alice"},
			},
		}
		if err := store.SaveRoom(ctx, room); err != nil {
			t.Fatalf("SaveRoom: %v", err)
		}

		// 5 visible events -> 5 user_pts entries per member; 1 invisible event -> 0 extra user_pts
		for i := 1; i <= 5; i++ {
			if _, _, err := store.AppendEvent(ctx, domain.RoomEvent{
				WorkspaceID: "ws_1",
				RoomID:      "room_pts",
				ClientMsgID: fmt.Sprintf("vis-%d", i),
				Kind:        domain.EventChatMessage,
				ActorID:     "u_bob",
				ActorKind:   domain.ActorHuman,
				OwnerGate:   domain.GateNotApplicable,
				CreatedAtMs: int64(2000 + i),
				Payload:     map[string]any{"text": "hi"},
			}, true); err != nil {
				t.Fatalf("AppendEvent visible %d: %v", i, err)
			}
		}
		if _, _, err := store.AppendEvent(ctx, domain.RoomEvent{
			WorkspaceID: "ws_1",
			RoomID:      "room_pts",
			ClientMsgID: "invis-1",
			Kind:        domain.EventAppStatePatched,
			ActorID:     "u_bob",
			ActorKind:   domain.ActorHuman,
			OwnerGate:   domain.GateNotApplicable,
			CreatedAtMs: 2006,
			Payload:     map[string]any{"patch": true},
		}, false); err != nil {
			t.Fatalf("AppendEvent invisible: %v", err)
		}

		var allPts []domain.UserPtsEntry
		afterPts := int64(0)
		pageCount := 0
		for {
			entries, nextPts, hasMore, err := store.ListUserPts(ctx, "u_alice", afterPts, 2)
			if err != nil {
				t.Fatalf("ListUserPts: %v", err)
			}
			pageCount++
			allPts = append(allPts, entries...)
			if pageCount == 1 && !hasMore {
				t.Fatalf("expected hasMore=true on first page of 5 entries")
			}
			afterPts = nextPts
			if !hasMore {
				break
			}
			if pageCount > 10 {
				t.Fatalf("infinite pagination loop detected")
			}
		}
		if len(allPts) != 5 {
			t.Fatalf("expected 5 user_pts entries for u_alice, got %d", len(allPts))
		}
		botPts, _, _, err := store.ListUserPts(ctx, "bot_pts", 0, 10)
		if err != nil || len(botPts) != 0 {
			t.Fatalf("expected 0 user_pts entries for ActorBot bot_pts, got %+v err=%v", botPts, err)
		}
		for i := 1; i < len(allPts); i++ {
			if allPts[i].Pts <= allPts[i-1].Pts {
				t.Fatalf("user_pts not strictly increasing: %+v", allPts)
			}
		}

		// Read watermark monotonic advance & unread calculation
		if _, ok, err := store.GetReadWatermark(ctx, "ws_1", "room_pts", "u_alice"); err != nil || ok {
			t.Fatalf("expected initial watermark ok=false, got ok=%v err=%v", ok, err)
		}
		if err := store.AdvanceReadWatermark(ctx, "ws_1", "room_pts", "u_alice", 3); err != nil {
			t.Fatalf("AdvanceReadWatermark(3): %v", err)
		}
		// Regression should be ignored
		if err := store.AdvanceReadWatermark(ctx, "ws_1", "room_pts", "u_alice", 1); err != nil {
			t.Fatalf("AdvanceReadWatermark(1): %v", err)
		}
		wm, ok, err := store.GetReadWatermark(ctx, "ws_1", "room_pts", "u_alice")
		if err != nil || !ok || wm.ReadVisibleSeq != 3 {
			t.Fatalf("expected ReadVisibleSeq=3, got %+v ok=%v err=%v", wm, ok, err)
		}
		r, _, err := store.GetRoom(ctx, "ws_1", "room_pts")
		if err != nil {
			t.Fatalf("GetRoom: %v", err)
		}
		unread := max(int64(0), r.LastVisibleSeq-wm.ReadVisibleSeq)
		if unread != 2 {
			t.Fatalf("expected unread=2 (5 visible - 3 read, excluding invisible seq 6), got %d", unread)
		}
	})

	t.Run("BotCRUDAndAckCursorAndDelegations", func(t *testing.T) {
		ctx := context.Background()
		store := factory(t)
		defer func() { _ = store.Close() }()

		bot1 := domain.BotAccount{BotID: "bot_1", OwnerUserID: "u_alice", Name: "Bot One", BotKeyHash: "hash_bot_1", Enabled: true, CreatedAtMs: 100}
		bot2 := domain.BotAccount{BotID: "bot_2", OwnerUserID: "u_alice", Name: "Bot Two", BotKeyHash: "hash_bot_2", Enabled: true, CreatedAtMs: 200}
		bot3 := domain.BotAccount{BotID: "bot_3", OwnerUserID: "u_bob", Name: "Bot Three", BotKeyHash: "hash_bot_3", Enabled: true, CreatedAtMs: 300}
		for _, b := range []domain.BotAccount{bot1, bot2, bot3} {
			if err := store.SaveBot(ctx, b); err != nil {
				t.Fatalf("SaveBot %s: %v", b.BotID, err)
			}
		}

		got, ok, err := store.GetBot(ctx, "bot_1")
		if err != nil || !ok || got.Name != "Bot One" {
			t.Fatalf("GetBot mismatch: %+v ok=%v err=%v", got, ok, err)
		}
		gotByHash, ok, err := store.GetBotByKeyHash(ctx, "hash_bot_1")
		if err != nil || !ok || gotByHash.BotID != "bot_1" {
			t.Fatalf("GetBotByKeyHash mismatch: %+v ok=%v err=%v", gotByHash, ok, err)
		}
		// Rotate hash and ensure old hash is invalidated
		bot2.BotKeyHash = "hash_bot_2_v2"
		if err := store.SaveBot(ctx, bot2); err != nil {
			t.Fatalf("SaveBot rotate hash: %v", err)
		}
		if _, ok, err := store.GetBotByKeyHash(ctx, "hash_bot_2"); err != nil || ok {
			t.Fatalf("expected old bot hash invalidated, got ok=%v err=%v", ok, err)
		}
		if got2, ok, err := store.GetBotByKeyHash(ctx, "hash_bot_2_v2"); err != nil || !ok || got2.BotID != "bot_2" {
			t.Fatalf("expected new bot hash to resolve bot_2, got %+v ok=%v err=%v", got2, ok, err)
		}
		aliceBots, err := store.ListBotsByOwner(ctx, "u_alice")
		if err != nil || len(aliceBots) != 2 {
			t.Fatalf("ListBotsByOwner u_alice expected 2, got %+v err=%v", aliceBots, err)
		}
		if err := store.DeleteBot(ctx, "bot_1"); err != nil {
			t.Fatalf("DeleteBot: %v", err)
		}
		if _, ok, err := store.GetBot(ctx, "bot_1"); err != nil || ok {
			t.Fatalf("expected deleted bot ok=false, got ok=%v err=%v", ok, err)
		}
		if _, ok, err := store.GetBotByKeyHash(ctx, "hash_bot_1"); err != nil || ok {
			t.Fatalf("expected deleted bot hash ok=false, got ok=%v err=%v", ok, err)
		}
		aliceBots, err = store.ListBotsByOwner(ctx, "u_alice")
		if err != nil || len(aliceBots) != 1 || aliceBots[0].BotID != "bot_2" {
			t.Fatalf("ListBotsByOwner after delete expected [bot_2], got %+v err=%v", aliceBots, err)
		}

		// Bot ack seq
		ack, err := store.GetBotAckSeq(ctx, "ws_1", "room_1", "bot_2")
		if err != nil || ack != 0 {
			t.Fatalf("expected initial bot ack 0, got %d err=%v", ack, err)
		}
		if err := store.SetBotAckSeq(ctx, "ws_1", "room_1", "bot_2", 12); err != nil {
			t.Fatalf("SetBotAckSeq(12): %v", err)
		}
		if err := store.SetBotAckSeq(ctx, "ws_1", "room_1", "bot_2", 7); err != nil {
			t.Fatalf("SetBotAckSeq(7): %v", err)
		}
		ack, err = store.GetBotAckSeq(ctx, "ws_1", "room_1", "bot_2")
		if err != nil || ack != 12 {
			t.Fatalf("expected monotonic bot ack=12, got %d err=%v", ack, err)
		}

		// Delegations
		if err := store.SaveDelegation(ctx, domain.UserDelegation{
			UserID:            "u_alice",
			AgentID:           "agent_1",
			DelegationKeyHash: "dhash_1",
			Enabled:           true,
			Scopes:            []string{"read:messages", "reply:allowlist"},
			AllowedRoomIDs:    []string{"room_1"},
		}); err != nil {
			t.Fatalf("SaveDelegation valid: %v", err)
		}
		if err := store.SaveDelegation(ctx, domain.UserDelegation{
			UserID:            "u_alice",
			AgentID:           "agent_2",
			DelegationKeyHash: "dhash_2",
			Enabled:           false,
			Scopes:            []string{"read:messages"},
		}); err != nil {
			t.Fatalf("SaveDelegation 2: %v", err)
		}
		d, ok, err := store.GetDelegation(ctx, "u_alice", "agent_1")
		if err != nil || !ok || len(d.Scopes) != 2 {
			t.Fatalf("GetDelegation mismatch: %+v ok=%v err=%v", d, ok, err)
		}
		dByHash, ok, err := store.GetDelegationByKeyHash(ctx, "dhash_1")
		if err != nil || !ok || dByHash.AgentID != "agent_1" {
			t.Fatalf("GetDelegationByKeyHash mismatch: %+v ok=%v err=%v", dByHash, ok, err)
		}
		listDel, err := store.ListDelegationsByUser(ctx, "u_alice")
		if err != nil || len(listDel) != 2 {
			t.Fatalf("ListDelegationsByUser expected 2, got %+v err=%v", listDel, err)
		}
		if err := store.SaveDelegation(ctx, domain.UserDelegation{
			UserID:  "u_alice",
			AgentID: "agent_bad",
			Scopes:  []string{"admin:everything"},
		}); !errors.Is(err, domain.ErrProhibitedScope) {
			t.Fatalf("expected ErrProhibitedScope, got %v", err)
		}

		// AppSpec Snapshots (LIFO)
		if err := store.SaveAppSnapshot(ctx, "ws_1", "room_1", domain.AppSpec{AppID: "tasks", Name: "Tasks v1", Version: 1}); err != nil {
			t.Fatalf("SaveAppSnapshot v1: %v", err)
		}
		if err := store.SaveAppSnapshot(ctx, "ws_1", "room_1", domain.AppSpec{AppID: "tasks", Name: "Tasks v2", Version: 2}); err != nil {
			t.Fatalf("SaveAppSnapshot v2: %v", err)
		}
		snap2, ok, err := store.PopAppSnapshot(ctx, "ws_1", "room_1", "tasks")
		if err != nil || !ok || snap2.Version != 2 {
			t.Fatalf("PopAppSnapshot expected v2, got %+v ok=%v err=%v", snap2, ok, err)
		}
		snap1, ok, err := store.PopAppSnapshot(ctx, "ws_1", "room_1", "tasks")
		if err != nil || !ok || snap1.Version != 1 {
			t.Fatalf("PopAppSnapshot expected v1, got %+v ok=%v err=%v", snap1, ok, err)
		}
		if _, ok, err := store.PopAppSnapshot(ctx, "ws_1", "room_1", "tasks"); err != nil || ok {
			t.Fatalf("PopAppSnapshot empty expected ok=false, got ok=%v err=%v", ok, err)
		}
	})

	t.Run("UserAccountAndRefreshSessions", func(t *testing.T) {
		ctx := context.Background()
		store := factory(t)
		defer func() { _ = store.Close() }()

		u1 := domain.UserAccount{
			UserID:       "u_1",
			Username:     "Alice_One",
			DisplayName:  "Alice",
			AvatarURL:    "https://example.com/a.png",
			Bio:          "Hello",
			PasswordHash: "pbkdf2-sha256$120000$aa$bb",
			CreatedAtMs:  1000,
			UpdatedAtMs:  1000,
		}
		if err := store.SaveUser(ctx, u1); err != nil {
			t.Fatalf("SaveUser u1: %v", err)
		}
		// Duplicate username with different UserID must fail with ErrUserExists
		if err := store.SaveUser(ctx, domain.UserAccount{
			UserID:   "u_2",
			Username: "alice_one",
		}); !errors.Is(err, domain.ErrUserExists) {
			t.Fatalf("expected ErrUserExists for duplicate username, got %v", err)
		}
		got, ok, err := store.GetUser(ctx, "u_1")
		if err != nil || !ok || got.Username != "alice_one" || got.DisplayName != "Alice" {
			t.Fatalf("GetUser mismatch: %+v ok=%v err=%v", got, ok, err)
		}
		gotByName, ok, err := store.GetUserByUsername(ctx, "ALICE_ONE")
		if err != nil || !ok || gotByName.UserID != "u_1" {
			t.Fatalf("GetUserByUsername mismatch: %+v ok=%v err=%v", gotByName, ok, err)
		}
		// Updating same user's username reindexes cleanly
		u1.Username = "alice_v2"
		u1.DisplayName = "Alice V2"
		if err := store.SaveUser(ctx, u1); err != nil {
			t.Fatalf("SaveUser update: %v", err)
		}
		if _, ok, err := store.GetUserByUsername(ctx, "alice_one"); err != nil || ok {
			t.Fatalf("expected old username removed, got ok=%v err=%v", ok, err)
		}
		if err := store.SaveUser(ctx, domain.UserAccount{UserID: "u_2", Username: "bob", DisplayName: "Bob"}); err != nil {
			t.Fatalf("SaveUser u2: %v", err)
		}
		users, err := store.ListUsers(ctx)
		if err != nil || len(users) != 2 || users[0].UserID != "u_1" || users[1].UserID != "u_2" {
			t.Fatalf("ListUsers mismatch: %+v err=%v", users, err)
		}

		// Refresh sessions
		s1 := domain.RefreshSession{SessionID: "rs_1", UserID: "u_1", TokenHash: "rhash_1", ExpiresAtMs: 999999, CreatedAtMs: 1000}
		s2 := domain.RefreshSession{SessionID: "rs_2", UserID: "u_1", TokenHash: "rhash_2", ExpiresAtMs: 999999, CreatedAtMs: 1001}
		s3 := domain.RefreshSession{SessionID: "rs_3", UserID: "u_2", TokenHash: "rhash_3", ExpiresAtMs: 999999, CreatedAtMs: 1002}
		for _, rs := range []domain.RefreshSession{s1, s2, s3} {
			if err := store.SaveRefreshSession(ctx, rs); err != nil {
				t.Fatalf("SaveRefreshSession %s: %v", rs.SessionID, err)
			}
		}
		gotRS, ok, err := store.GetRefreshSessionByHash(ctx, "rhash_1")
		if err != nil || !ok || gotRS.SessionID != "rs_1" || gotRS.Revoked {
			t.Fatalf("GetRefreshSessionByHash mismatch: %+v ok=%v err=%v", gotRS, ok, err)
		}
		if err := store.RevokeRefreshSession(ctx, "rs_1"); err != nil {
			t.Fatalf("RevokeRefreshSession: %v", err)
		}
		gotRS, ok, err = store.GetRefreshSessionByHash(ctx, "rhash_1")
		if err != nil || !ok || !gotRS.Revoked {
			t.Fatalf("expected rs_1 revoked, got %+v ok=%v err=%v", gotRS, ok, err)
		}
		if err := store.RevokeAllUserRefreshSessions(ctx, "u_1"); err != nil {
			t.Fatalf("RevokeAllUserRefreshSessions: %v", err)
		}
		gotRS2, ok, err := store.GetRefreshSessionByHash(ctx, "rhash_2")
		if err != nil || !ok || !gotRS2.Revoked {
			t.Fatalf("expected rs_2 revoked after RevokeAll, got %+v ok=%v err=%v", gotRS2, ok, err)
		}
		gotRS3, ok, err := store.GetRefreshSessionByHash(ctx, "rhash_3")
		if err != nil || !ok || gotRS3.Revoked {
			t.Fatalf("expected u_2 session rs_3 NOT revoked, got %+v ok=%v err=%v", gotRS3, ok, err)
		}

		// SearchUsers
		matched, err := store.SearchUsers(ctx, "ALICE", 10)
		if err != nil || len(matched) != 1 || matched[0].UserID != "u_1" {
			t.Fatalf("SearchUsers ALICE mismatch: %+v err=%v", matched, err)
		}
		allLimited, err := store.SearchUsers(ctx, "", 1)
		if err != nil || len(allLimited) != 1 || allLimited[0].UserID != "u_1" {
			t.Fatalf("SearchUsers empty limit=1 mismatch: %+v err=%v", allLimited, err)
		}
	})

	t.Run("SocialFriendRequestsContactsRoomPreferencesAndInviteCode", func(t *testing.T) {
		ctx := context.Background()
		store := factory(t)
		defer func() { _ = store.Close() }()

		// FriendRequest CRUD & workspace isolation
		fr1 := domain.FriendRequest{
			RequestID:       "freq_1",
			WorkspaceID:     "ws_1",
			FromUserID:      "u_alice",
			ToUserID:        "u_bob",
			FromDisplayName: "Alice",
			FromUsername:    "alice",
			ToDisplayName:   "Bob",
			ToUsername:      "bob",
			Message:         "hi bob",
			Status:          domain.FriendReqPending,
			CreatedAtMs:     1000,
			UpdatedAtMs:     1000,
		}
		frOtherWS := domain.FriendRequest{
			RequestID:   "freq_ws2",
			WorkspaceID: "ws_2",
			FromUserID:  "u_alice",
			ToUserID:    "u_carol",
			Status:      domain.FriendReqPending,
			CreatedAtMs: 1001,
			UpdatedAtMs: 1001,
		}
		if err := store.SaveFriendRequest(ctx, fr1); err != nil {
			t.Fatalf("SaveFriendRequest fr1: %v", err)
		}
		if err := store.SaveFriendRequest(ctx, frOtherWS); err != nil {
			t.Fatalf("SaveFriendRequest frOtherWS: %v", err)
		}
		gotFR, ok, err := store.GetFriendRequest(ctx, "ws_1", "freq_1")
		if err != nil || !ok || gotFR.Message != "hi bob" || gotFR.Status != domain.FriendReqPending {
			t.Fatalf("GetFriendRequest mismatch: %+v ok=%v err=%v", gotFR, ok, err)
		}
		aliceReqs, err := store.ListFriendRequestsForUser(ctx, "ws_1", "u_alice")
		if err != nil || len(aliceReqs) != 1 || aliceReqs[0].RequestID != "freq_1" {
			t.Fatalf("ListFriendRequestsForUser ws_1 u_alice mismatch: %+v err=%v", aliceReqs, err)
		}
		bobReqs, err := store.ListFriendRequestsForUser(ctx, "ws_1", "u_bob")
		if err != nil || len(bobReqs) != 1 || bobReqs[0].RequestID != "freq_1" {
			t.Fatalf("ListFriendRequestsForUser ws_1 u_bob mismatch: %+v err=%v", bobReqs, err)
		}

		// ContactRelation CRUD
		rel1 := domain.ContactRelation{
			WorkspaceID:  "ws_1",
			OwnerUserID:  "u_alice",
			TargetUserID: "u_bob",
			IsFriend:     true,
			Alias:        "Bobby",
			Blocked:      false,
			UpdatedAtMs:  2000,
		}
		rel2 := domain.ContactRelation{
			WorkspaceID:  "ws_1",
			OwnerUserID:  "u_alice",
			TargetUserID: "u_carol",
			IsFriend:     false,
			Blocked:      true,
			UpdatedAtMs:  2001,
		}
		if err := store.SaveContactRelation(ctx, rel1); err != nil {
			t.Fatalf("SaveContactRelation rel1: %v", err)
		}
		if err := store.SaveContactRelation(ctx, rel2); err != nil {
			t.Fatalf("SaveContactRelation rel2: %v", err)
		}
		gotRel, ok, err := store.GetContactRelation(ctx, "ws_1", "u_alice", "u_bob")
		if err != nil || !ok || !gotRel.IsFriend || gotRel.Alias != "Bobby" {
			t.Fatalf("GetContactRelation mismatch: %+v ok=%v err=%v", gotRel, ok, err)
		}
		rels, err := store.ListContactRelations(ctx, "ws_1", "u_alice")
		if err != nil || len(rels) != 2 || rels[0].TargetUserID != "u_bob" || rels[1].TargetUserID != "u_carol" {
			t.Fatalf("ListContactRelations mismatch: %+v err=%v", rels, err)
		}

		// RoomPreference CRUD
		pref1 := domain.RoomPreference{
			WorkspaceID: "ws_1",
			UserID:      "u_alice",
			RoomID:      "room_1",
			Pinned:      true,
			Muted:       false,
			UpdatedAtMs: 3000,
		}
		if err := store.SaveRoomPreference(ctx, pref1); err != nil {
			t.Fatalf("SaveRoomPreference: %v", err)
		}
		gotPref, ok, err := store.GetRoomPreference(ctx, "ws_1", "u_alice", "room_1")
		if err != nil || !ok || !gotPref.Pinned || gotPref.Muted {
			t.Fatalf("GetRoomPreference mismatch: %+v ok=%v err=%v", gotPref, ok, err)
		}
		prefs, err := store.ListRoomPreferences(ctx, "ws_1", "u_alice")
		if err != nil || len(prefs) != 1 || prefs[0].RoomID != "room_1" {
			t.Fatalf("ListRoomPreferences mismatch: %+v err=%v", prefs, err)
		}

		// GetRoomByInviteCode (excludes dissolved and wrong workspace)
		if err := store.SaveRoom(ctx, domain.Room{
			WorkspaceID:  "ws_1",
			RoomID:       "room_inv",
			Name:         "Invite Room",
			OwnerID:      "u_alice",
			InviteCode:   "JOINME99",
			Announcement: "Welcome",
		}); err != nil {
			t.Fatalf("SaveRoom invite: %v", err)
		}
		if err := store.SaveRoom(ctx, domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      "room_dead",
			Name:        "Dead Room",
			InviteCode:  "DEADCODE",
			Dissolved:   true,
		}); err != nil {
			t.Fatalf("SaveRoom dead: %v", err)
		}
		byCode, ok, err := store.GetRoomByInviteCode(ctx, "ws_1", "joinme99")
		if err != nil || !ok || byCode.RoomID != "room_inv" || byCode.OwnerID != "u_alice" {
			t.Fatalf("GetRoomByInviteCode mismatch: %+v ok=%v err=%v", byCode, ok, err)
		}
		if _, ok, err := store.GetRoomByInviteCode(ctx, "ws_1", "DEADCODE"); err != nil || ok {
			t.Fatalf("expected dissolved room invite code ignored, got ok=%v err=%v", ok, err)
		}
		if _, ok, err := store.GetRoomByInviteCode(ctx, "ws_2", "JOINME99"); err != nil || ok {
			t.Fatalf("expected cross-workspace invite code isolated, got ok=%v err=%v", ok, err)
		}
	})
}

// RunStateCacheConformance verifies all StateCache contract invariants against any driver implementation.
func RunStateCacheConformance(t *testing.T, factory func(t *testing.T) ports.StateCache) {
	t.Helper()

	ctx := context.Background()
	cache := factory(t)
	defer func() { _ = cache.Close() }()

	if err := cache.Set(ctx, "k1", []byte("v1"), 0); err != nil {
		t.Fatalf("Set: %v", err)
	}
	v, ok, err := cache.Get(ctx, "k1")
	if err != nil || !ok || !bytes.Equal(v, []byte("v1")) {
		t.Fatalf("Get k1 mismatch: %q ok=%v err=%v", v, ok, err)
	}
	if err := cache.Delete(ctx, "k1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, err := cache.Get(ctx, "k1"); err != nil || ok {
		t.Fatalf("expected k1 deleted, got ok=%v err=%v", ok, err)
	}

	// SetNXWithTTL & expiration
	acquired, err := cache.SetNXWithTTL(ctx, "lock:1", []byte("a"), 80*time.Millisecond)
	if err != nil || !acquired {
		t.Fatalf("SetNXWithTTL first acquire failed: acquired=%v err=%v", acquired, err)
	}
	acquired2, err := cache.SetNXWithTTL(ctx, "lock:1", []byte("b"), 80*time.Millisecond)
	if err != nil || acquired2 {
		t.Fatalf("SetNXWithTTL second acquire should be false, got %v err=%v", acquired2, err)
	}
	time.Sleep(110 * time.Millisecond)
	acquired3, err := cache.SetNXWithTTL(ctx, "lock:1", []byte("c"), 80*time.Millisecond)
	if err != nil || !acquired3 {
		t.Fatalf("SetNXWithTTL after expiry should succeed: acquired=%v err=%v", acquired3, err)
	}

	// IncrWithTTL & expiration
	for expected := int64(1); expected <= 3; expected++ {
		n, err := cache.IncrWithTTL(ctx, "rl:bot:1", 80*time.Millisecond)
		if err != nil || n != expected {
			t.Fatalf("IncrWithTTL expected %d, got %d err=%v", expected, n, err)
		}
	}
	time.Sleep(110 * time.Millisecond)
	nReset, err := cache.IncrWithTTL(ctx, "rl:bot:1", 80*time.Millisecond)
	if err != nil || nReset != 1 {
		t.Fatalf("IncrWithTTL after expiry expected 1, got %d err=%v", nReset, err)
	}

	// Online node routing
	if err := cache.SetOnlineNode(ctx, "u_alice", "node-gw-1", 80*time.Millisecond); err != nil {
		t.Fatalf("SetOnlineNode: %v", err)
	}
	nodeID, ok, err := cache.GetOnlineNode(ctx, "u_alice")
	if err != nil || !ok || nodeID != "node-gw-1" {
		t.Fatalf("GetOnlineNode mismatch: %q ok=%v err=%v", nodeID, ok, err)
	}
	time.Sleep(110 * time.Millisecond)
	if _, ok, err := cache.GetOnlineNode(ctx, "u_alice"); err != nil || ok {
		t.Fatalf("expected online node expired, got ok=%v err=%v", ok, err)
	}
}

// RunEventBrokerConformance verifies all EventBroker contract invariants against any driver implementation.
func RunEventBrokerConformance(t *testing.T, factory func(t *testing.T) ports.EventBroker) {
	t.Helper()

	ctx := context.Background()
	broker := factory(t)
	defer func() { _ = broker.Close() }()

	type msg struct {
		key string
		val string
	}

	var mu sync.Mutex
	var gotA, gotB []msg
	doneA := make(chan struct{})
	doneB := make(chan struct{})

	unsubA, err := broker.Subscribe(ctx, ports.StreamRoomEvents, "group_a", func(_ context.Context, partitionKey string, payload []byte) {
		mu.Lock()
		gotA = append(gotA, msg{key: partitionKey, val: string(payload)})
		if len(gotA) == 2 {
			close(doneA)
		}
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("Subscribe group_a: %v", err)
	}

	unsubB, err := broker.Subscribe(ctx, ports.StreamRoomEvents, "group_b", func(_ context.Context, partitionKey string, payload []byte) {
		mu.Lock()
		gotB = append(gotB, msg{key: partitionKey, val: string(payload)})
		if len(gotB) == 2 {
			close(doneB)
		}
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("Subscribe group_b: %v", err)
	}
	defer func() { _ = unsubB() }()

	if err := broker.Publish(ctx, ports.StreamRoomEvents, "room_1", []byte("ev-1")); err != nil {
		t.Fatalf("Publish 1: %v", err)
	}
	if err := broker.Publish(ctx, ports.StreamRoomEvents, "room_1", []byte("ev-2")); err != nil {
		t.Fatalf("Publish 2: %v", err)
	}

	select {
	case <-doneA:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for group_a")
	}
	select {
	case <-doneB:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for group_b")
	}

	mu.Lock()
	if len(gotA) != 2 || gotA[0] != (msg{"room_1", "ev-1"}) || gotA[1] != (msg{"room_1", "ev-2"}) {
		mu.Unlock()
		t.Fatalf("group_a unexpected messages: %+v", gotA)
	}
	if len(gotB) != 2 || gotB[0] != (msg{"room_1", "ev-1"}) || gotB[1] != (msg{"room_1", "ev-2"}) {
		mu.Unlock()
		t.Fatalf("group_b unexpected messages: %+v", gotB)
	}
	mu.Unlock()

	// Unsubscribe group_a and verify group_b still receives
	if err := unsubA(); err != nil {
		t.Fatalf("unsubA: %v", err)
	}
	doneB3 := make(chan struct{})
	unsubB2, err := broker.Subscribe(ctx, ports.StreamBotDeliveries, "group_bot", func(_ context.Context, partitionKey string, payload []byte) {
		if partitionKey == "bot_1" && string(payload) == "deliv-1" {
			close(doneB3)
		}
	})
	if err != nil {
		t.Fatalf("Subscribe StreamBotDeliveries: %v", err)
	}
	defer func() { _ = unsubB2() }()

	if err := broker.Publish(ctx, ports.StreamBotDeliveries, "bot_1", []byte("deliv-1")); err != nil {
		t.Fatalf("Publish bot delivery: %v", err)
	}
	select {
	case <-doneB3:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for StreamBotDeliveries")
	}
}
