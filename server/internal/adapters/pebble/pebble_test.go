package pebble_test

import (
	"context"
	"testing"

	_ "github.com/kannon007/agentic-im/server/internal/adapters/memory"
	pebbleadapter "github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
	"github.com/kannon007/agentic-im/server/internal/ports/porttest"
)

func TestPebbleEventStoreConformance(t *testing.T) {
	porttest.RunEventStoreConformance(t, func(t *testing.T) ports.EventStore {
		s, err := pebbleadapter.Open(t.TempDir())
		if err != nil {
			t.Fatalf("open pebble: %v", err)
		}
		return s
	})
}

func TestPebblePersistenceAcrossReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s1, err := pebbleadapter.Open(dir)
	if err != nil {
		t.Fatalf("open pebble #1: %v", err)
	}
	if err := s1.SaveRoom(ctx, domain.Room{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		Name:        "Persist Room",
		Members: []domain.RoomMember{
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "bot_1", Name: "Bot1", Kind: domain.ActorBot, OwnerUserID: "u_alice"},
		},
	}); err != nil {
		t.Fatalf("SaveRoom: %v", err)
	}

	ev1, dedup, err := s1.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		ClientMsgID: "idem-persist-1",
		Kind:        domain.EventChatMessage,
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		CreatedAtMs: 5000,
		Payload:     map[string]any{"text": "survives restart"},
	}, true)
	if err != nil || dedup || ev1.Seq != 1 {
		t.Fatalf("AppendEvent 1 failed: ev=%+v dedup=%v err=%v", ev1, dedup, err)
	}
	ev2, _, err := s1.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		ClientMsgID: "idem-bg-2",
		Kind:        domain.EventAppStatePatched,
		ActorID:     "bot_1",
		ActorKind:   domain.ActorBot,
		OwnerGate:   domain.GateNotApplicable,
		CreatedAtMs: 5001,
		Payload:     map[string]any{"patch": true},
	}, false)
	if err != nil || ev2.Seq != 2 {
		t.Fatalf("AppendEvent 2 failed: ev=%+v err=%v", ev2, err)
	}

	if err := s1.AdvanceReadWatermark(ctx, "ws_1", "room_persist", "u_alice", 1); err != nil {
		t.Fatalf("AdvanceReadWatermark: %v", err)
	}
	if err := s1.SaveBot(ctx, domain.BotAccount{
		BotID:       "bot_1",
		OwnerUserID: "u_alice",
		Name:        "Bot1",
		BotKeyHash:  "hash_persist_bot1",
		Enabled:     true,
	}); err != nil {
		t.Fatalf("SaveBot: %v", err)
	}
	if err := s1.SetBotAckSeq(ctx, "ws_1", "room_persist", "bot_1", 2); err != nil {
		t.Fatalf("SetBotAckSeq: %v", err)
	}
	if err := s1.SaveDelegation(ctx, domain.UserDelegation{
		UserID:            "u_alice",
		AgentID:           "agent_1",
		DelegationKeyHash: "dhash_persist_1",
		Enabled:           true,
		Scopes:            []string{"read:messages", "draft:reply"},
		AllowedRoomIDs:    []string{"room_persist"},
	}); err != nil {
		t.Fatalf("SaveDelegation: %v", err)
	}
	if err := s1.SaveAppSnapshot(ctx, "ws_1", "room_persist", domain.AppSpec{AppID: "tasks", Name: "Tasks v1", Version: 1}); err != nil {
		t.Fatalf("SaveAppSnapshot: %v", err)
	}
	if err := s1.SaveUser(ctx, domain.UserAccount{
		UserID:       "u_persist",
		Username:     "PersistUser",
		DisplayName:  "Persist Name",
		AvatarURL:    "https://example.com/p.png",
		Bio:          "bio text",
		PasswordHash: "pbkdf2-sha256$120000$0011$2233",
		CreatedAtMs:  5000,
		UpdatedAtMs:  5000,
	}); err != nil {
		t.Fatalf("SaveUser: %v", err)
	}
	if err := s1.SaveRefreshSession(ctx, domain.RefreshSession{
		SessionID:   "rs_persist_1",
		UserID:      "u_persist",
		TokenHash:   "rhash_persist_1",
		ExpiresAtMs: 9999999,
		Revoked:     false,
		CreatedAtMs: 5000,
	}); err != nil {
		t.Fatalf("SaveRefreshSession 1: %v", err)
	}
	if err := s1.SaveRefreshSession(ctx, domain.RefreshSession{
		SessionID:   "rs_persist_2",
		UserID:      "u_persist",
		TokenHash:   "rhash_persist_2",
		ExpiresAtMs: 9999999,
		Revoked:     true,
		CreatedAtMs: 5001,
	}); err != nil {
		t.Fatalf("SaveRefreshSession 2: %v", err)
	}
	if err := s1.SaveRoom(ctx, domain.Room{
		WorkspaceID:  "ws_1",
		RoomID:       "room_gov_persist",
		Name:         "Gov Persist",
		OwnerID:      "u_alice",
		AvatarText:   "GP",
		AvatarURL:    "https://example.com/g.png",
		Announcement: "Pinned rules",
		InviteCode:   "GOVCODE1",
		IsDM:         false,
		Members:      []domain.RoomMember{{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true}},
	}); err != nil {
		t.Fatalf("SaveRoom gov: %v", err)
	}
	if err := s1.SaveFriendRequest(ctx, domain.FriendRequest{
		RequestID:   "freq_persist_1",
		WorkspaceID: "ws_1",
		FromUserID:  "u_alice",
		ToUserID:    "u_persist",
		Message:     "persist req",
		Status:      domain.FriendReqPending,
		CreatedAtMs: 5002,
		UpdatedAtMs: 5002,
	}); err != nil {
		t.Fatalf("SaveFriendRequest: %v", err)
	}
	if err := s1.SaveContactRelation(ctx, domain.ContactRelation{
		WorkspaceID:  "ws_1",
		OwnerUserID:  "u_alice",
		TargetUserID: "u_persist",
		IsFriend:     true,
		Alias:        "Buddy",
		Blocked:      false,
		UpdatedAtMs:  5003,
	}); err != nil {
		t.Fatalf("SaveContactRelation: %v", err)
	}
	if err := s1.SaveRoomPreference(ctx, domain.RoomPreference{
		WorkspaceID: "ws_1",
		UserID:      "u_alice",
		RoomID:      "room_gov_persist",
		Pinned:      true,
		Muted:       true,
		UpdatedAtMs: 5004,
	}); err != nil {
		t.Fatalf("SaveRoomPreference: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("close pebble #1: %v", err)
	}

	// Reopen same directory and verify everything persisted
	s2, err := pebbleadapter.Open(dir)
	if err != nil {
		t.Fatalf("open pebble #2: %v", err)
	}
	defer func() { _ = s2.Close() }()

	room, ok, err := s2.GetRoom(ctx, "ws_1", "room_persist")
	if err != nil || !ok || room.LastSeq != 2 || room.LastVisibleSeq != 1 {
		t.Fatalf("reopened room mismatch: %+v ok=%v err=%v", room, ok, err)
	}
	evs, err := s2.LoadEvents(ctx, "ws_1", "room_persist", 0, 10)
	if err != nil || len(evs) != 2 || evs[0].Payload["text"] != "survives restart" {
		t.Fatalf("reopened events mismatch: %+v err=%v", evs, err)
	}
	revLatest, revMore, err := s2.LoadEventsBefore(ctx, "ws_1", "room_persist", 0, 1)
	if err != nil || !revMore || len(revLatest) != 1 || revLatest[0].Seq != 2 {
		t.Fatalf("reopened LoadEventsBefore latest mismatch: evs=%+v hasMore=%v err=%v", revLatest, revMore, err)
	}
	revHead, revHeadMore, err := s2.LoadEventsBefore(ctx, "ws_1", "room_persist", revLatest[0].Seq, 5)
	if err != nil || revHeadMore || len(revHead) != 1 || revHead[0].Seq != 1 {
		t.Fatalf("reopened LoadEventsBefore head mismatch: evs=%+v hasMore=%v err=%v", revHead, revHeadMore, err)
	}
	dupEv, dedup, err := s2.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		ClientMsgID: "idem-persist-1",
		Kind:        domain.EventChatMessage,
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		Payload:     map[string]any{"text": "retry"},
	}, true)
	if err != nil || !dedup || dupEv.Seq != 1 {
		t.Fatalf("reopened idempotency mismatch: ev=%+v dedup=%v err=%v", dupEv, dedup, err)
	}

	pts, nextPts, hasMore, err := s2.ListUserPts(ctx, "u_alice", 0, 10)
	if err != nil || len(pts) != 1 || pts[0].Pts != 1 || nextPts != 1 || hasMore {
		t.Fatalf("reopened user_pts mismatch: pts=%+v next=%d hasMore=%v err=%v", pts, nextPts, hasMore, err)
	}
	if botPts, _, _, err := s2.ListUserPts(ctx, "bot_1", 0, 10); err != nil || len(botPts) != 0 {
		t.Fatalf("expected 0 user_pts for bot_1, got %+v err=%v", botPts, err)
	}
	wm, ok, err := s2.GetReadWatermark(ctx, "ws_1", "room_persist", "u_alice")
	if err != nil || !ok || wm.ReadVisibleSeq != 1 {
		t.Fatalf("reopened watermark mismatch: %+v ok=%v err=%v", wm, ok, err)
	}
	bot, ok, err := s2.GetBot(ctx, "bot_1")
	if err != nil || !ok || bot.Name != "Bot1" {
		t.Fatalf("reopened bot mismatch: %+v ok=%v err=%v", bot, ok, err)
	}
	botByHash, ok, err := s2.GetBotByKeyHash(ctx, "hash_persist_bot1")
	if err != nil || !ok || botByHash.BotID != "bot_1" {
		t.Fatalf("reopened bot by hash mismatch: %+v ok=%v err=%v", botByHash, ok, err)
	}
	ack, err := s2.GetBotAckSeq(ctx, "ws_1", "room_persist", "bot_1")
	if err != nil || ack != 2 {
		t.Fatalf("reopened bot ack mismatch: %d err=%v", ack, err)
	}
	deleg, ok, err := s2.GetDelegation(ctx, "u_alice", "agent_1")
	if err != nil || !ok || len(deleg.Scopes) != 2 {
		t.Fatalf("reopened delegation mismatch: %+v ok=%v err=%v", deleg, ok, err)
	}
	delegByHash, ok, err := s2.GetDelegationByKeyHash(ctx, "dhash_persist_1")
	if err != nil || !ok || delegByHash.AgentID != "agent_1" {
		t.Fatalf("reopened delegation by hash mismatch: %+v ok=%v err=%v", delegByHash, ok, err)
	}
	delegs, err := s2.ListDelegationsByUser(ctx, "u_alice")
	if err != nil || len(delegs) != 1 {
		t.Fatalf("reopened ListDelegationsByUser mismatch: %+v err=%v", delegs, err)
	}
	snap, ok, err := s2.PopAppSnapshot(ctx, "ws_1", "room_persist", "tasks")
	if err != nil || !ok || snap.Version != 1 {
		t.Fatalf("reopened PopAppSnapshot mismatch: %+v ok=%v err=%v", snap, ok, err)
	}
	u, ok, err := s2.GetUser(ctx, "u_persist")
	if err != nil || !ok || u.Username != "persistuser" || u.DisplayName != "Persist Name" {
		t.Fatalf("reopened GetUser mismatch: %+v ok=%v err=%v", u, ok, err)
	}
	uByName, ok, err := s2.GetUserByUsername(ctx, "PERSISTUSER")
	if err != nil || !ok || uByName.UserID != "u_persist" {
		t.Fatalf("reopened GetUserByUsername mismatch: %+v ok=%v err=%v", uByName, ok, err)
	}
	users, err := s2.ListUsers(ctx)
	if err != nil || len(users) != 1 || users[0].UserID != "u_persist" {
		t.Fatalf("reopened ListUsers mismatch: %+v err=%v", users, err)
	}
	rs1, ok, err := s2.GetRefreshSessionByHash(ctx, "rhash_persist_1")
	if err != nil || !ok || rs1.SessionID != "rs_persist_1" || rs1.Revoked {
		t.Fatalf("reopened GetRefreshSessionByHash 1 mismatch: %+v ok=%v err=%v", rs1, ok, err)
	}
	rs2, ok, err := s2.GetRefreshSessionByHash(ctx, "rhash_persist_2")
	if err != nil || !ok || !rs2.Revoked {
		t.Fatalf("reopened GetRefreshSessionByHash 2 mismatch: %+v ok=%v err=%v", rs2, ok, err)
	}
	govRoom, ok, err := s2.GetRoomByInviteCode(ctx, "ws_1", "GOVCODE1")
	if err != nil || !ok || govRoom.RoomID != "room_gov_persist" || govRoom.OwnerID != "u_alice" || govRoom.Announcement != "Pinned rules" {
		t.Fatalf("reopened GetRoomByInviteCode mismatch: %+v ok=%v err=%v", govRoom, ok, err)
	}
	fr, ok, err := s2.GetFriendRequest(ctx, "ws_1", "freq_persist_1")
	if err != nil || !ok || fr.Message != "persist req" {
		t.Fatalf("reopened GetFriendRequest mismatch: %+v ok=%v err=%v", fr, ok, err)
	}
	rel, ok, err := s2.GetContactRelation(ctx, "ws_1", "u_alice", "u_persist")
	if err != nil || !ok || !rel.IsFriend || rel.Alias != "Buddy" {
		t.Fatalf("reopened GetContactRelation mismatch: %+v ok=%v err=%v", rel, ok, err)
	}
	pref, ok, err := s2.GetRoomPreference(ctx, "ws_1", "u_alice", "room_gov_persist")
	if err != nil || !ok || !pref.Pinned || !pref.Muted {
		t.Fatalf("reopened GetRoomPreference mismatch: %+v ok=%v err=%v", pref, ok, err)
	}
}

func TestPebbleRegisteredDefaultInEnv(t *testing.T) {
	t.Setenv("OPENIM_PEBBLE_DIR", t.TempDir())
	t.Setenv("OPENIM_STORE", "pebble")
	t.Setenv("OPENIM_CACHE", "memory")
	t.Setenv("OPENIM_BROKER", "memory")
	drivers, err := ports.OpenFromEnv(context.Background())
	if err != nil {
		t.Fatalf("OpenFromEnv default pebble: %v", err)
	}
	defer func() { _ = drivers.Close() }()
}
