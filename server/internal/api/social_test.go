package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func registerUserHTTP(t *testing.T, h *testHarness, username, displayName string) (string, domain.UserAccount) {
	t.Helper()
	st, body := h.doReq(http.MethodPost, "/v1/auth/register", "", map[string]any{
		"username":     username,
		"password":     "password123",
		"display_name": displayName,
	})
	if st != http.StatusCreated {
		t.Fatalf("register %s failed: %d %s", username, st, body)
	}
	var resp struct {
		Token string             `json:"token"`
		User  domain.UserAccount `json:"user"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("unmarshal register: %v", err)
	}
	return resp.Token, resp.User
}

func TestSocialFriendsAndDMBlockHTTP(t *testing.T) {
	h := newTestHarness(t, true, 0)

	aliceTok, alice := registerUserHTTP(t, h, "alice_http", "Alice HTTP")
	bobTok, bob := registerUserHTTP(t, h, "bob_http", "Bob HTTP")
	carolTok, carol := registerUserHTTP(t, h, "carol_http", "Carol HTTP")

	// Create delegated token and bot token to test Human-Only enforcement
	st, b := h.doReq(http.MethodPut, "/v1/me/delegation", aliceTok, map[string]any{
		"agent_id": "agent_soc",
		"enabled":  true,
		"scopes":   []string{"read:messages", "draft:reply", "reply:allowlist"},
	})
	if st != http.StatusOK {
		t.Fatalf("put delegation: %d %s", st, b)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(b, &delResp)

	st, b = h.doReq(http.MethodPost, "/v1/bots", aliceTok, map[string]any{"name": "SocialBot"})
	if st != http.StatusCreated {
		t.Fatalf("create bot: %d %s", st, b)
	}
	var botResp struct {
		BotKey string `json:"bot_key"`
	}
	_ = json.Unmarshal(b, &botResp)

	// Search users
	st, b = h.doReq(http.MethodGet, "/v1/users/search?q=bob&limit=10", aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("search users: %d %s", st, b)
	}
	var sr struct {
		Users []kernel.UserSearchItem `json:"users"`
	}
	_ = json.Unmarshal(b, &sr)
	if len(sr.Users) != 1 || sr.Users[0].UserID != bob.UserID {
		t.Fatalf("unexpected search results: %+v", sr.Users)
	}

	// Empty query returns other users (excludes Alice)
	st, b = h.doReq(http.MethodGet, "/v1/users/search", aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("search users empty: %d %s", st, b)
	}
	_ = json.Unmarshal(b, &sr)
	if len(sr.Users) != 2 {
		t.Fatalf("expected 2 other users, got %+v", sr.Users)
	}

	// Human-Only rejects delegated token and bot token on social mutations
	if st, _ := h.doReq(http.MethodPost, "/v1/friends/requests", delResp.DelegationKey, map[string]any{"target_user_id": bob.UserID}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated POST /v1/friends/requests, got %d", st)
	}
	if st, _ := h.doReq(http.MethodPost, "/v1/friends/requests", botResp.BotKey, map[string]any{"target_user_id": bob.UserID}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for bot POST /v1/friends/requests, got %d", st)
	}

	// Send friend request Alice -> Bob
	st, b = h.doReq(http.MethodPost, "/v1/friends/requests", aliceTok, map[string]any{
		"target_user_id": bob.UserID,
		"message":        "Let's chat",
	})
	if st != http.StatusCreated {
		t.Fatalf("send friend request: %d %s", st, b)
	}
	var fr domain.FriendRequest
	_ = json.Unmarshal(b, &fr)
	if fr.FromUserID != alice.UserID || fr.ToUserID != bob.UserID || fr.Status != domain.FriendReqPending {
		t.Fatalf("unexpected friend request: %+v", fr)
	}

	// Unknown target -> 404, self -> 400
	if st, _ := h.doReq(http.MethodPost, "/v1/friends/requests", aliceTok, map[string]any{"target_user_id": "u_unknown"}); st != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown target, got %d", st)
	}
	if st, _ := h.doReq(http.MethodPost, "/v1/friends/requests", aliceTok, map[string]any{"target_user_id": alice.UserID}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for self request, got %d", st)
	}

	// GET /v1/friends shows incoming for Bob and outgoing for Alice
	st, b = h.doReq(http.MethodGet, "/v1/friends", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("get friends bob: %d %s", st, b)
	}
	var flBob kernel.FriendsListResponse
	_ = json.Unmarshal(b, &flBob)
	if len(flBob.IncomingRequests) != 1 || flBob.IncomingRequests[0].RequestID != fr.RequestID {
		t.Fatalf("expected 1 incoming request for Bob, got %+v", flBob)
	}

	// Delegated cannot accept/reject
	if st, _ := h.doReq(http.MethodPost, "/v1/friends/requests/"+fr.RequestID+"/accept", delResp.DelegationKey, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated accept, got %d", st)
	}

	// Bob accepts -> returns request + DM room
	st, b = h.doReq(http.MethodPost, "/v1/friends/requests/"+fr.RequestID+"/accept", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("accept friend request: %d %s", st, b)
	}
	var accResp kernel.AcceptFriendRequestResult
	_ = json.Unmarshal(b, &accResp)
	if accResp.Request.Status != domain.FriendReqAccepted || !accResp.Room.IsDM {
		t.Fatalf("unexpected accept response: %+v", accResp)
	}

	// Alice sends to Carol, Carol rejects
	st, b = h.doReq(http.MethodPost, "/v1/friends/requests", aliceTok, map[string]any{"target_user_id": carol.UserID})
	if st != http.StatusCreated {
		t.Fatalf("send req to carol: %d %s", st, b)
	}
	var frCarol domain.FriendRequest
	_ = json.Unmarshal(b, &frCarol)
	if st, _ := h.doReq(http.MethodPost, "/v1/friends/requests/"+frCarol.RequestID+"/reject", delResp.DelegationKey, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated reject, got %d", st)
	}
	st, b = h.doReq(http.MethodPost, "/v1/friends/requests/"+frCarol.RequestID+"/reject", carolTok, nil)
	if st != http.StatusOK {
		t.Fatalf("reject carol: %d %s", st, b)
	}

	// Alice updates alias and blocks Bob
	if st, _ := h.doReq(http.MethodPatch, "/v1/friends/"+bob.UserID, delResp.DelegationKey, map[string]any{"alias": "hacked"}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated PATCH /v1/friends, got %d", st)
	}
	st, b = h.doReq(http.MethodPatch, "/v1/friends/"+bob.UserID, aliceTok, map[string]any{
		"alias":   "Bob Bro",
		"blocked": true,
	})
	if st != http.StatusOK {
		t.Fatalf("patch friend relation: %d %s", st, b)
	}

	// Bob cannot post in DM while blocked -> 403
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/"+accResp.Room.RoomID+"/events", bobTok, map[string]any{"text": "hi"}); st != http.StatusForbidden {
		t.Fatalf("expected 403 on blocked DM post, got %d %s", st, b)
	}

	// Alice unblocks Bob -> Bob can post
	if st, b := h.doReq(http.MethodPatch, "/v1/friends/"+bob.UserID, aliceTok, map[string]any{"blocked": false}); st != http.StatusOK {
		t.Fatalf("unblock: %d %s", st, b)
	}
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/"+accResp.Room.RoomID+"/events", bobTok, map[string]any{"text": "hi again"}); st != http.StatusOK {
		t.Fatalf("expected 200 on unblocked DM post, got %d %s", st, b)
	}

	// Delete friend
	if st, _ := h.doReq(http.MethodDelete, "/v1/friends/"+bob.UserID, delResp.DelegationKey, nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated DELETE /v1/friends, got %d", st)
	}
	st, b = h.doReq(http.MethodDelete, "/v1/friends/"+bob.UserID, aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("delete friend: %d %s", st, b)
	}
	st, b = h.doReq(http.MethodGet, "/v1/friends", aliceTok, nil)
	var flAlice kernel.FriendsListResponse
	_ = json.Unmarshal(b, &flAlice)
	if len(flAlice.Friends) != 0 {
		t.Fatalf("expected 0 friends after delete, got %+v", flAlice.Friends)
	}
}

func TestGroupGovernancePreferencesAndTypingWS(t *testing.T) {
	h := newTestHarness(t, true, 0)

	aliceTok, alice := registerUserHTTP(t, h, "alice_grp", "Alice Group")
	bobTok, bob := registerUserHTTP(t, h, "bob_grp", "Bob Group")
	carolTok, carol := registerUserHTTP(t, h, "carol_grp", "Carol Group")
	daveTok, dave := registerUserHTTP(t, h, "dave_grp", "Dave Group")

	// Delegated token & Bot for Human-Only checks
	st, b := h.doReq(http.MethodPut, "/v1/me/delegation", aliceTok, map[string]any{
		"agent_id": "agent_grp",
		"enabled":  true,
		"scopes":   []string{"read:messages", "draft:reply", "reply:allowlist"},
	})
	if st != http.StatusOK {
		t.Fatalf("put delegation: %d %s", st, b)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(b, &delResp)

	st, b = h.doReq(http.MethodPost, "/v1/bots", aliceTok, map[string]any{"name": "GrpBot"})
	if st != http.StatusCreated {
		t.Fatalf("create bot: %d %s", st, b)
	}
	var botResp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(b, &botResp)

	// Create group room
	st, b = h.doReq(http.MethodPost, "/v1/rooms", aliceTok, map[string]any{
		"room_id": "room_gov_http",
		"name":    "Gov Room",
	})
	if st != http.StatusCreated {
		t.Fatalf("create room: %d %s", st, b)
	}
	var created domain.Room
	_ = json.Unmarshal(b, &created)
	if created.OwnerID != alice.UserID {
		t.Fatalf("expected OwnerID=%s, got %+v", alice.UserID, created)
	}

	// Add bot to room (with manage=none) to verify typing frames don't go to bots
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/bots/"+botResp.Bot.BotID, aliceTok, map[string]any{
		"delivery_scope": "all_messages",
		"app_capability": "none",
	}); st != http.StatusOK {
		t.Fatalf("add bot to room: %d %s", st, b)
	}

	// Add Bob & Carol
	st, b = h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/members", aliceTok, map[string]any{
		"user_ids": []string{bob.UserID, carol.UserID},
	})
	if st != http.StatusOK {
		t.Fatalf("add members: %d %s", st, b)
	}

	// Delegated token rejected (403) across ALL mutating governance routes
	delegatedChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/v1/rooms/room_gov_http/members", map[string]any{"user_ids": []string{dave.UserID}}},
		{http.MethodDelete, "/v1/rooms/room_gov_http/members/" + carol.UserID, nil},
		{http.MethodPost, "/v1/rooms/room_gov_http/leave", nil},
		{http.MethodPost, "/v1/rooms/room_gov_http/dissolve", nil},
		{http.MethodPatch, "/v1/rooms/room_gov_http/profile", map[string]any{"name": "Hack"}},
		{http.MethodPatch, "/v1/rooms/room_gov_http/members/" + bob.UserID + "/role", map[string]any{"role": "admin"}},
		{http.MethodPost, "/v1/rooms/room_gov_http/transfer-owner", map[string]any{"target_user_id": bob.UserID}},
		{http.MethodPost, "/v1/rooms/room_gov_http/invite-code", nil},
		{http.MethodPost, "/v1/rooms/join-by-code", map[string]any{"invite_code": "12345678"}},
		{http.MethodPatch, "/v1/rooms/room_gov_http/preferences", map[string]any{"pinned": true}},
	}
	for _, tc := range delegatedChecks {
		if st, _ := h.doReq(tc.method, tc.path, delResp.DelegationKey, tc.body); st != http.StatusForbidden {
			t.Fatalf("expected 403 for delegated %s %s, got %d", tc.method, tc.path, st)
		}
	}

	// Ephemeral typing over WS: Alice -> Bob receives with stamped actor_id, Alice doesn't, Bot doesn't, EventStore untouched
	aliceWS := dialWS(t, h.ts.URL, "/v1/ws", aliceTok)
	defer aliceWS.Close()
	bobWS := dialWS(t, h.ts.URL, "/v1/ws", bobTok)
	defer bobWS.Close()
	botWS := dialWS(t, h.ts.URL, "/v1/ws", botResp.BotKey)
	defer botWS.Close()

	time.Sleep(50 * time.Millisecond)

	// Drain any initial bot online system notice if any
	stSyncBefore, bodySyncBefore := h.doReq(http.MethodGet, "/v1/rooms/room_gov_http/sync", aliceTok, nil)
	if stSyncBefore != http.StatusOK {
		t.Fatalf("sync before typing: %d %s", stSyncBefore, bodySyncBefore)
	}
	var syncBefore domain.RoomSyncResponse
	_ = json.Unmarshal(bodySyncBefore, &syncBefore)

	typingPayload, _ := json.Marshal(map[string]any{
		"plane":          "ephemeral",
		"ephemeral_kind": "typing",
		"room_id":        "room_gov_http",
		"actor_id":       "spoofed_carol",
		"payload":        map[string]any{"typing": true},
	})
	if err := aliceWS.SendText(typingPayload); err != nil {
		t.Fatalf("aliceWS write typing: %v", err)
	}

	frameRaw, err := bobWS.ReadText(2 * time.Second)
	if err != nil {
		t.Fatalf("bobWS read typing: %v", err)
	}
	var gotTyping domain.EphemeralFrame
	if err := json.Unmarshal(frameRaw, &gotTyping); err != nil {
		t.Fatalf("unmarshal typing frame: %v", err)
	}
	if gotTyping.Plane != "ephemeral" || gotTyping.EphemeralKind != "typing" || gotTyping.ActorID != alice.UserID {
		t.Fatalf("unexpected typing frame (actor_id must be stamped to Alice): %+v", gotTyping)
	}
	if _, err := aliceWS.ReadText(120 * time.Millisecond); err == nil {
		t.Fatalf("sender Alice must not receive own typing echo")
	}
	if _, err := botWS.ReadText(120 * time.Millisecond); err == nil {
		t.Fatalf("bot must not receive human typing frame")
	}
	// Verify EventStore did NOT record typing event
	_, bodySyncAfter := h.doReq(http.MethodGet, "/v1/rooms/room_gov_http/sync", aliceTok, nil)
	var syncAfter domain.RoomSyncResponse
	_ = json.Unmarshal(bodySyncAfter, &syncAfter)
	if syncAfter.Room.LastSeq != syncBefore.Room.LastSeq {
		t.Fatalf("typing must not write to EventStore: before=%d after=%d", syncBefore.Room.LastSeq, syncAfter.Room.LastSeq)
	}

	// Preferences HTTP
	st, b = h.doReq(http.MethodPatch, "/v1/rooms/room_gov_http/preferences", bobTok, map[string]any{
		"pinned": true,
		"muted":  false,
	})
	if st != http.StatusOK {
		t.Fatalf("patch pref: %d %s", st, b)
	}
	st, b = h.doReq(http.MethodGet, "/v1/preferences/rooms", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("get prefs: %d %s", st, b)
	}
	var prefsResp struct {
		Preferences map[string]domain.RoomPreference `json:"preferences"`
	}
	_ = json.Unmarshal(b, &prefsResp)
	if !prefsResp.Preferences["room_gov_http"].Pinned || prefsResp.Preferences["room_gov_http"].Muted {
		t.Fatalf("unexpected prefs response: %+v", prefsResp)
	}

	// Governance HTTP flow: role -> invite-code -> join-by-code -> kick -> profile -> leave -> dissolve
	st, _ = h.doReq(http.MethodPatch, "/v1/rooms/room_gov_http/members/"+bob.UserID+"/role", aliceTok, map[string]any{"role": "admin"})
	if st != http.StatusOK {
		t.Fatalf("promote bob: %d", st)
	}
	st, b = h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/invite-code", bobTok, nil)
	if st != http.StatusOK {
		t.Fatalf("invite code: %d %s", st, b)
	}
	var invResp struct {
		InviteCode string      `json:"invite_code"`
		Room       domain.Room `json:"room"`
	}
	_ = json.Unmarshal(b, &invResp)
	if len(invResp.InviteCode) < 8 {
		t.Fatalf("invalid invite code: %q", invResp.InviteCode)
	}
	st, b = h.doReq(http.MethodPost, "/v1/rooms/join-by-code", daveTok, map[string]any{"invite_code": invResp.InviteCode})
	if st != http.StatusOK {
		t.Fatalf("join by code: %d %s", st, b)
	}
	// Kick Dave
	if st, b := h.doReq(http.MethodDelete, "/v1/rooms/room_gov_http/members/"+dave.UserID, bobTok, nil); st != http.StatusOK {
		t.Fatalf("kick dave: %d %s", st, b)
	}
	// Profile update with bad URL -> 400; good update -> 200
	if st, _ := h.doReq(http.MethodPatch, "/v1/rooms/room_gov_http/profile", bobTok, map[string]any{"avatar_url": "data:text/html,xss"}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 for data: avatar_url, got %d", st)
	}
	st, b = h.doReq(http.MethodPatch, "/v1/rooms/room_gov_http/profile", bobTok, map[string]any{
		"name":         "Gov Room v2",
		"avatar_text":  "G2",
		"announcement": "Be kind",
	})
	if st != http.StatusOK {
		t.Fatalf("update profile: %d %s", st, b)
	}
	// Alice leaves -> Bob auto-promoted
	st, b = h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/leave", aliceTok, nil)
	if st != http.StatusOK {
		t.Fatalf("alice leave: %d %s", st, b)
	}
	var leaveResp struct {
		Room domain.Room `json:"room"`
	}
	_ = json.Unmarshal(b, &leaveResp)
	if leaveResp.Room.OwnerID != bob.UserID {
		t.Fatalf("expected Bob promoted to owner, got %+v", leaveResp.Room)
	}
	// Transfer to Carol, Carol dissolves, message rejected 403
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/transfer-owner", bobTok, map[string]any{"target_user_id": carol.UserID}); st != http.StatusOK {
		t.Fatalf("transfer owner: %d %s", st, b)
	}
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/dissolve", carolTok, nil); st != http.StatusOK {
		t.Fatalf("dissolve: %d %s", st, b)
	}
	if st, b := h.doReq(http.MethodPost, "/v1/rooms/room_gov_http/events", carolTok, map[string]any{"text": "nope"}); st != http.StatusForbidden {
		t.Fatalf("expected 403 posting to dissolved room, got %d %s", st, b)
	}
}

func TestSocialAndGroupStateSurvivesPebbleRestart(t *testing.T) {
	dir := t.TempDir()
	secret := []byte("0123456789abcdef0123456789abcdef")

	openServer := func() (*kernel.Kernel, *auth.Authenticator, *api.Server, func()) {
		store, err := pebble.Open(dir)
		if err != nil {
			t.Fatalf("open pebble: %v", err)
		}
		drivers := &ports.Drivers{
			Store:  store,
			Cache:  memory.NewCache(),
			Broker: memory.NewBroker(),
		}
		k, err := kernel.New(drivers, kernel.Config{MaxHopCount: 6})
		if err != nil {
			t.Fatalf("new kernel: %v", err)
		}
		a, err := auth.NewAuthenticator(store, secret, false)
		if err != nil {
			t.Fatalf("new auth: %v", err)
		}
		srv, err := api.NewServer(k, a, api.ServerOptions{ArtifactDir: t.TempDir()})
		if err != nil {
			t.Fatalf("new server: %v", err)
		}
		return k, a, srv, func() {
			_ = srv.Close()
			_ = k.Close()
			_ = drivers.Close()
		}
	}

	ctx := context.Background()
	k1, a1, _, close1 := openServer()
	alice, err := k1.RegisterUser(ctx, "alice_peb", "secret123", "Alice Peb", "")
	if err != nil {
		t.Fatalf("reg alice: %v", err)
	}
	bob, err := k1.RegisterUser(ctx, "bob_peb", "secret123", "Bob Peb", "")
	if err != nil {
		t.Fatalf("reg bob: %v", err)
	}
	fr, err := k1.SendFriendRequest(ctx, "ws_default", alice.UserID, alice.DisplayName, bob.UserID, "pebble hi")
	if err != nil {
		t.Fatalf("SendFriendRequest: %v", err)
	}
	if _, err := k1.AcceptFriendRequest(ctx, "ws_default", bob.UserID, fr.RequestID); err != nil {
		t.Fatalf("AcceptFriendRequest: %v", err)
	}
	room, err := k1.CreateRoom(ctx, domain.Room{
		WorkspaceID:  "ws_default",
		RoomID:       "room_peb_gov",
		Name:         "Pebble Gov",
		OwnerID:      alice.UserID,
		Announcement: "Survives restart",
		Members: []domain.RoomMember{
			{ID: alice.UserID, Name: alice.DisplayName, Kind: domain.ActorHuman, IsAdmin: true},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	code, _, err := k1.GenerateRoomInviteCode(ctx, "ws_default", room.RoomID, alice.UserID)
	if err != nil {
		t.Fatalf("GenerateRoomInviteCode: %v", err)
	}
	pin := true
	if _, err := k1.UpdateRoomPreference(ctx, "ws_default", room.RoomID, alice.UserID, &pin, nil); err != nil {
		t.Fatalf("UpdateRoomPreference: %v", err)
	}
	_, _, _ = a1, alice, bob
	close1()

	// Reopen against same Pebble directory
	k2, _, _, close2 := openServer()
	defer close2()

	fl, err := k2.ListFriendsAndRequests(ctx, "ws_default", alice.UserID)
	if err != nil || len(fl.Friends) != 1 || fl.Friends[0].UserID != bob.UserID || !strings.HasPrefix(fl.Friends[0].DMRoomID, "dm_") {
		t.Fatalf("reopened friends mismatch: %+v err=%v", fl, err)
	}
	prefs, err := k2.ListRoomPreferences(ctx, "ws_default", alice.UserID)
	if err != nil || !prefs["room_peb_gov"].Pinned {
		t.Fatalf("reopened prefs mismatch: %+v err=%v", prefs, err)
	}
	joined, err := k2.JoinRoomByInviteCode(ctx, "ws_default", bob.UserID, bob.DisplayName, code)
	if err != nil || len(joined.Members) != 2 || joined.Announcement != "Survives restart" {
		t.Fatalf("reopened join by code mismatch: %+v err=%v", joined, err)
	}
}
