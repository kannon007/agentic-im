package porttest

import (
	"context"
	"errors"
	"testing"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func runUserAccountAndRefreshSessionsConformance(t *testing.T, factory func(t *testing.T) ports.EventStore) {
	t.Helper()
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
}

func runSocialAndInviteCodeConformance(t *testing.T, factory func(t *testing.T) ports.EventStore) {
	t.Helper()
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
