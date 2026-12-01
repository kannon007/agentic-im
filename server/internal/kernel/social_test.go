package kernel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func seedSocialUsers(t *testing.T, k *Kernel) (alice, bob, carol domain.UserAccount) {
	t.Helper()
	ctx := context.Background()
	var err error
	alice, err = k.RegisterUser(ctx, "alice_soc", "secret123", "Alice Wonderland", "")
	if err != nil {
		t.Fatalf("RegisterUser alice: %v", err)
	}
	bob, err = k.RegisterUser(ctx, "bob_soc", "secret123", "Bob Builder", "")
	if err != nil {
		t.Fatalf("RegisterUser bob: %v", err)
	}
	carol, err = k.RegisterUser(ctx, "carol_soc", "secret123", "Carol Singer", "")
	if err != nil {
		t.Fatalf("RegisterUser carol: %v", err)
	}
	return alice, bob, carol
}

func TestSocialFriendsRequestsBlockAndSearch(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		alice, bob, carol := seedSocialUsers(t, k)

		// SearchUsers excludes self, matches username/display_name/user_id case-insensitively
		res, err := k.SearchUsers(ctx, "ws_default", alice.UserID, "BOB", 20)
		if err != nil || len(res) != 1 || res[0].UserID != bob.UserID || res[0].AvatarText != "B" {
			t.Fatalf("SearchUsers BOB mismatch: %+v err=%v", res, err)
		}
		allRes, err := k.SearchUsers(ctx, "ws_default", alice.UserID, "", 1)
		if err != nil || len(allRes) != 1 || allRes[0].UserID == alice.UserID {
			t.Fatalf("SearchUsers empty limit=1 mismatch: %+v err=%v", allRes, err)
		}

		// Invalid friend requests
		if _, err := k.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, alice.UserID, ""); !errors.Is(err, domain.ErrSelfAction) {
			t.Fatalf("expected ErrSelfAction, got %v", err)
		}
		if _, err := k.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, "u_missing", ""); !errors.Is(err, domain.ErrUserNotFound) {
			t.Fatalf("expected ErrUserNotFound, got %v", err)
		}

		// Valid friend request Alice -> Bob
		fr, err := k.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, bob.UserID, "Hi Bob!")
		if err != nil || fr.Status != domain.FriendReqPending || fr.FromUsername != "alice_soc" || fr.ToUsername != "bob_soc" {
			t.Fatalf("SendFriendRequest mismatch: %+v err=%v", fr, err)
		}
		// Duplicate same direction & opposite direction rejected with 409 ErrFriendRequestExists
		if _, err := k.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, bob.UserID, "dup"); !errors.Is(err, domain.ErrFriendRequestExists) {
			t.Fatalf("expected ErrFriendRequestExists same dir, got %v", err)
		}
		if _, err := k.SendFriendRequest(ctx, "ws_default", bob.UserID, bob.DisplayName, alice.UserID, "opp"); !errors.Is(err, domain.ErrFriendRequestExists) {
			t.Fatalf("expected ErrFriendRequestExists opp dir, got %v", err)
		}

		// Search shows outgoing for Alice and incoming for Bob
		searchA, _ := k.SearchUsers(ctx, "ws_default", alice.UserID, bob.UserID, 10)
		if len(searchA) != 1 || searchA[0].PendingDirection != "outgoing" || searchA[0].PendingRequestID != fr.RequestID {
			t.Fatalf("expected outgoing pending in searchA, got %+v", searchA)
		}
		searchB, _ := k.SearchUsers(ctx, "ws_default", bob.UserID, alice.UserID, 10)
		if len(searchB) != 1 || searchB[0].PendingDirection != "incoming" || searchB[0].PendingRequestID != fr.RequestID {
			t.Fatalf("expected incoming pending in searchB, got %+v", searchB)
		}

		// Sender cannot accept own request; Carol cannot accept
		if _, err := k.AcceptFriendRequest(ctx, "ws_default", alice.UserID, fr.RequestID); !errors.Is(err, domain.ErrForbiddenNotOwner) {
			t.Fatalf("expected ErrForbiddenNotOwner for sender accept, got %v", err)
		}
		if _, err := k.AcceptFriendRequest(ctx, "ws_default", carol.UserID, fr.RequestID); !errors.Is(err, domain.ErrForbiddenNotOwner) {
			t.Fatalf("expected ErrForbiddenNotOwner for third-party accept, got %v", err)
		}

		// Bob accepts -> mutual friendship + deterministic DM room
		accepted, err := k.AcceptFriendRequest(ctx, "ws_default", bob.UserID, fr.RequestID)
		if err != nil || accepted.Request.Status != domain.FriendReqAccepted || !accepted.Room.IsDM || !strings.HasPrefix(accepted.Room.RoomID, "dm_") {
			t.Fatalf("AcceptFriendRequest mismatch: %+v err=%v", accepted, err)
		}
		if _, err := k.AcceptFriendRequest(ctx, "ws_default", bob.UserID, fr.RequestID); !errors.Is(err, domain.ErrFriendRequestAlreadySettled) {
			t.Fatalf("expected ErrFriendRequestAlreadySettled, got %v", err)
		}
		if _, err := k.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, bob.UserID, "again"); !errors.Is(err, domain.ErrAlreadyFriends) {
			t.Fatalf("expected ErrAlreadyFriends, got %v", err)
		}

		// Reject flow Alice -> Carol
		fr2, err := k.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, carol.UserID, "hi carol")
		if err != nil {
			t.Fatalf("SendFriendRequest carol: %v", err)
		}
		rej, err := k.RejectFriendRequest(ctx, "ws_default", carol.UserID, fr2.RequestID)
		if err != nil || rej.Status != domain.FriendReqRejected {
			t.Fatalf("RejectFriendRequest mismatch: %+v err=%v", rej, err)
		}

		// Alias + Block enforcement in DM
		alias := "Bestie"
		blocked := true
		rel, err := k.UpdateContactRelation(ctx, "ws_default", alice.UserID, bob.UserID, &alias, &blocked)
		if err != nil || rel.Alias != "Bestie" || !rel.Blocked || !rel.IsFriend {
			t.Fatalf("UpdateContactRelation mismatch: %+v err=%v", rel, err)
		}

		// Bob sending DM to Alice must fail with ErrContactBlocked
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      accepted.Room.RoomID,
			ActorID:     bob.UserID,
			ActorKind:   domain.ActorHuman,
			Text:        "blocked msg",
		}); !errors.Is(err, domain.ErrContactBlocked) {
			t.Fatalf("expected ErrContactBlocked on DM post, got %v", err)
		}
		// Creating a new DM room with a blocked contact must also fail
		if _, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "dm_test_block",
			IsDM:        true,
			Members: []domain.RoomMember{
				{ID: alice.UserID, Kind: domain.ActorHuman},
				{ID: bob.UserID, Kind: domain.ActorHuman},
			},
		}); !errors.Is(err, domain.ErrContactBlocked) {
			t.Fatalf("expected ErrContactBlocked on CreateRoom DM, got %v", err)
		}

		// Unblock -> DM messaging succeeds
		unblocked := false
		if _, err := k.UpdateContactRelation(ctx, "ws_default", alice.UserID, bob.UserID, nil, &unblocked); err != nil {
			t.Fatalf("unblock: %v", err)
		}
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      accepted.Room.RoomID,
			ActorID:     bob.UserID,
			ActorKind:   domain.ActorHuman,
			Text:        "unblocked msg",
		}); err != nil {
			t.Fatalf("expected unblocked DM post to succeed, got %v", err)
		}

		// RemoveFriend clears IsFriend in both directions, preserves Alias
		if err := k.RemoveFriend(ctx, "ws_default", alice.UserID, bob.UserID); err != nil {
			t.Fatalf("RemoveFriend: %v", err)
		}
		listA, err := k.ListFriendsAndRequests(ctx, "ws_default", alice.UserID)
		if err != nil || len(listA.Friends) != 0 {
			t.Fatalf("expected 0 friends for Alice after remove, got %+v err=%v", listA, err)
		}
		listB, err := k.ListFriendsAndRequests(ctx, "ws_default", bob.UserID)
		if err != nil || len(listB.Friends) != 0 {
			t.Fatalf("expected 0 friends for Bob after remove, got %+v err=%v", listB, err)
		}
	})
}

func TestGroupGovernanceAndRoomPreferences(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		alice, bob, carol := seedSocialUsers(t, k)
		dave, err := k.RegisterUser(ctx, "dave_soc", "secret123", "Dave Ops", "")
		if err != nil {
			t.Fatalf("RegisterUser dave: %v", err)
		}

		// Legacy room without OwnerID falls back to first IsAdmin human member
		legacyRoom, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_legacy",
			Name:        "Legacy Room",
			Members: []domain.RoomMember{
				{ID: bob.UserID, Name: bob.DisplayName, Kind: domain.ActorHuman, IsAdmin: false},
				{ID: alice.UserID, Name: alice.DisplayName, Kind: domain.ActorHuman, IsAdmin: true},
			},
		})
		if err != nil || legacyRoom.OwnerID != alice.UserID {
			t.Fatalf("expected OwnerID=%s, got %+v err=%v", alice.UserID, legacyRoom, err)
		}

		// Add Carol via AddRoomMembers (owner/admin)
		updated, err := k.AddRoomMembers(ctx, "ws_default", "room_legacy", alice.UserID, []string{carol.UserID})
		if err != nil || len(updated.Members) != 3 {
			t.Fatalf("AddRoomMembers mismatch: %+v err=%v", updated, err)
		}
		// Non-admin Bob cannot add Dave
		if _, err := k.AddRoomMembers(ctx, "ws_default", "room_legacy", bob.UserID, []string{dave.UserID}); !errors.Is(err, domain.ErrNotRoomAdmin) {
			t.Fatalf("expected ErrNotRoomAdmin, got %v", err)
		}

		// Owner promotes Bob to admin; non-owner cannot promote
		if _, err := k.UpdateRoomMemberRole(ctx, "ws_default", "room_legacy", bob.UserID, carol.UserID, "admin"); !errors.Is(err, domain.ErrNotRoomOwner) {
			t.Fatalf("expected ErrNotRoomOwner on role change, got %v", err)
		}
		updated, err = k.UpdateRoomMemberRole(ctx, "ws_default", "room_legacy", alice.UserID, bob.UserID, "admin")
		if err != nil || !isAdmin(updated, bob.UserID) {
			t.Fatalf("expected Bob promoted to admin, got %+v err=%v", updated, err)
		}

		// Non-owner admin Bob cannot kick owner Alice or demote owner
		if _, err := k.RemoveRoomMember(ctx, "ws_default", "room_legacy", bob.UserID, alice.UserID); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction kicking owner, got %v", err)
		}
		if _, err := k.UpdateRoomMemberRole(ctx, "ws_default", "room_legacy", alice.UserID, alice.UserID, "member"); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction demoting owner, got %v", err)
		}

		// Invite code & JoinRoomByInviteCode
		code, _, err := k.GenerateRoomInviteCode(ctx, "ws_default", "room_legacy", bob.UserID)
		if err != nil || len(code) < 8 || len(code) > 12 {
			t.Fatalf("GenerateRoomInviteCode mismatch: code=%q err=%v", code, err)
		}
		joined, err := k.JoinRoomByInviteCode(ctx, "ws_default", dave.UserID, dave.DisplayName, strings.ToLower(code))
		if err != nil || len(joined.Members) != 4 {
			t.Fatalf("JoinRoomByInviteCode mismatch: %+v err=%v", joined, err)
		}

		// UpdateRoomProfile rejects javascript: URL
		badURL := "javascript:alert(1)"
		if _, err := k.UpdateRoomProfile(ctx, "ws_default", "room_legacy", alice.UserID, nil, nil, nil, &badURL, nil); err == nil {
			t.Fatalf("expected error for javascript: avatar_url")
		}
		newName := "Renamed Legacy"
		ann := "No spam"
		updated, err = k.UpdateRoomProfile(ctx, "ws_default", "room_legacy", bob.UserID, &newName, nil, nil, nil, &ann)
		if err != nil || updated.Name != newName || updated.Announcement != ann {
			t.Fatalf("UpdateRoomProfile mismatch: %+v err=%v", updated, err)
		}

		// Owner Alice leaves -> auto-promotes oldest IsAdmin human (Bob)
		afterLeave, err := k.LeaveRoom(ctx, "ws_default", "room_legacy", alice.UserID)
		if err != nil || afterLeave.OwnerID != bob.UserID || afterLeave.Dissolved {
			t.Fatalf("expected Bob auto-promoted on owner leave, got %+v err=%v", afterLeave, err)
		}

		// Room preferences for Carol
		pin := true
		mute := true
		pref, err := k.UpdateRoomPreference(ctx, "ws_default", "room_legacy", carol.UserID, &pin, &mute)
		if err != nil || !pref.Pinned || !pref.Muted {
			t.Fatalf("UpdateRoomPreference mismatch: %+v err=%v", pref, err)
		}
		prefs, err := k.ListRoomPreferences(ctx, "ws_default", carol.UserID)
		if err != nil || !prefs["room_legacy"].Pinned {
			t.Fatalf("ListRoomPreferences mismatch: %+v err=%v", prefs, err)
		}

		// Transfer ownership Bob -> Carol, then Carol dissolves room
		transferred, err := k.TransferRoomOwner(ctx, "ws_default", "room_legacy", bob.UserID, carol.UserID)
		if err != nil || transferred.OwnerID != carol.UserID || !isAdmin(transferred, carol.UserID) {
			t.Fatalf("TransferRoomOwner mismatch: %+v err=%v", transferred, err)
		}
		dissolved, err := k.DissolveRoom(ctx, "ws_default", "room_legacy", carol.UserID)
		if err != nil || !dissolved.Dissolved {
			t.Fatalf("DissolveRoom mismatch: %+v err=%v", dissolved, err)
		}
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_legacy",
			ActorID:     carol.UserID,
			ActorKind:   domain.ActorHuman,
			Text:        "after dissolve",
		}); !errors.Is(err, domain.ErrRoomDissolved) {
			t.Fatalf("expected ErrRoomDissolved on post, got %v", err)
		}
	})
}
