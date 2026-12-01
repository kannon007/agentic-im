package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func TestAuthenticatorAllCredentialKinds(t *testing.T) {
	ctx := context.Background()
	store := memory.NewStore()
	defer func() { _ = store.Close() }()

	a, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}

	// 1. Human HMAC session token
	sesTok, _, err := a.IssueSessionToken("u_alice", "Alice", time.Hour)
	if err != nil {
		t.Fatalf("IssueSessionToken: %v", err)
	}
	pHuman, err := a.AuthenticateToken(ctx, sesTok)
	if err != nil || pHuman.ActorID != "u_alice" || pHuman.ActorKind != domain.ActorHuman || pHuman.IsDelegated {
		t.Fatalf("human auth mismatch: %+v err=%v", pHuman, err)
	}

	// Expired session token rejected
	expTok, _, _ := a.IssueSessionToken("u_alice", "Alice", -time.Minute)
	if _, err := a.AuthenticateToken(ctx, expTok); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for expired token, got %v", err)
	}

	// 2. BotKey SHA-256 hash (enabled vs disabled)
	botRaw, botHash, _ := auth.GenerateKey("oim_bot_")
	_ = store.SaveBot(ctx, domain.BotAccount{
		BotID:       "bot_1",
		OwnerUserID: "u_alice",
		Name:        "Alice Bot",
		BotKeyHash:  botHash,
		Enabled:     true,
	})
	pBot, err := a.AuthenticateToken(ctx, botRaw)
	if err != nil || pBot.ActorID != "bot_1" || pBot.ActorKind != domain.ActorBot || pBot.OwnerUserID != "u_alice" {
		t.Fatalf("bot auth mismatch: %+v err=%v", pBot, err)
	}

	_ = store.SaveBot(ctx, domain.BotAccount{
		BotID:       "bot_1",
		OwnerUserID: "u_alice",
		Name:        "Alice Bot",
		BotKeyHash:  botHash,
		Enabled:     false,
	})
	if _, err := a.AuthenticateToken(ctx, botRaw); !errors.Is(err, auth.ErrCredentialMuted) {
		t.Fatalf("expected ErrCredentialMuted for disabled bot, got %v", err)
	}

	// 3. DelegationKey SHA-256 hash
	delRaw, delHash, _ := auth.GenerateKey("oim_del_")
	_ = store.SaveDelegation(ctx, domain.UserDelegation{
		UserID:            "u_alice",
		AgentID:           "openclaw-1",
		DelegationKeyHash: delHash,
		Enabled:           true,
		Scopes:            []string{"read:messages", "draft:reply"},
		AllowedRoomIDs:    []string{"room_1"},
	})
	pDel, err := a.AuthenticateToken(ctx, delRaw)
	if err != nil || pDel.ActorID != "u_alice" || !pDel.IsDelegated || pDel.ViaAgentID != "openclaw-1" {
		t.Fatalf("delegation auth mismatch: %+v err=%v", pDel, err)
	}

	// 4. WebContext short-lived HMAC token
	wTok, _, err := a.IssueWebContextToken(auth.WebContextClaims{
		RoomID: "room_1",
		AppID:  "ext-map",
		UserID: "u_alice",
		Role:   "member",
		Theme:  "light",
	}, 5*time.Minute)
	if err != nil {
		t.Fatalf("IssueWebContextToken: %v", err)
	}
	wc, err := a.VerifyWebContextToken(wTok)
	if err != nil || wc.RoomID != "room_1" || wc.UserID != "u_alice" {
		t.Fatalf("VerifyWebContextToken mismatch: %+v err=%v", wc, err)
	}

	// 5. ExtractBearerToken (header + WS fallbacks)
	req := httptest.NewRequest(http.MethodGet, "/v1/ws?token=ws_q_tok", nil)
	if got := auth.ExtractBearerToken(req, false); got != "" {
		t.Fatalf("expected empty token when WS fallback disabled, got %q", got)
	}
	if got := auth.ExtractBearerToken(req, true); got != "ws_q_tok" {
		t.Fatalf("expected ws_q_tok, got %q", got)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/v1/ws", nil)
	req2.Header.Set("Sec-WebSocket-Protocol", "chat, openim.bearer.proto_tok")
	if got := auth.ExtractBearerToken(req2, true); got != "proto_tok" {
		t.Fatalf("expected proto_tok, got %q", got)
	}
}

func TestPasswordHashingAndDynamicDisplayName(t *testing.T) {
	ctx := context.Background()
	store := memory.NewStore()
	defer func() { _ = store.Close() }()

	h1, err := auth.HashPassword("s3cr3t-pass")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	h2, err := auth.HashPassword("s3cr3t-pass")
	if err != nil {
		t.Fatalf("HashPassword 2: %v", err)
	}
	if h1 == h2 {
		t.Fatalf("expected random salt per HashPassword call")
	}
	if !auth.VerifyPassword(h1, "s3cr3t-pass") {
		t.Fatalf("expected VerifyPassword to succeed for matching password")
	}
	if auth.VerifyPassword(h1, "wrong-pass") {
		t.Fatalf("expected VerifyPassword to fail for wrong password")
	}
	if auth.VerifyPassword("invalid-format", "s3cr3t-pass") {
		t.Fatalf("expected malformed hash to fail")
	}

	a, err := auth.NewAuthenticator(store, []byte("test-production-secret-32-bytes!!"), false)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	if err := store.SaveUser(ctx, domain.UserAccount{
		UserID:      "u_dyn",
		Username:    "dynuser",
		DisplayName: "Updated Display",
	}); err != nil {
		t.Fatalf("SaveUser: %v", err)
	}
	sesTok, _, err := a.IssueSessionToken("u_dyn", "Initial Name", time.Hour)
	if err != nil {
		t.Fatalf("IssueSessionToken: %v", err)
	}
	p, err := a.AuthenticateToken(ctx, sesTok)
	if err != nil || p.ActorName != "Updated Display" {
		t.Fatalf("expected stored DisplayName to override claim name, got %+v err=%v", p, err)
	}
}

func TestNewAuthenticatorFailClosedOutsideDevelopment(t *testing.T) {
	store := memory.NewStore()
	defer func() { _ = store.Close() }()

	// Empty OPENIM_AUTH_SECRET in non-dev mode MUST fail closed.
	t.Setenv("OPENIM_AUTH_SECRET", "")
	if _, err := auth.NewAuthenticator(store, nil, false); !errors.Is(err, auth.ErrMissingAuthSecret) {
		t.Fatalf("expected ErrMissingAuthSecret when OPENIM_AUTH_SECRET is empty in prod mode, got %v", err)
	}

	// Whitespace-only OPENIM_AUTH_SECRET in non-dev mode MUST also fail closed.
	t.Setenv("OPENIM_AUTH_SECRET", "   \t  ")
	if _, err := auth.NewAuthenticator(store, nil, false); !errors.Is(err, auth.ErrMissingAuthSecret) {
		t.Fatalf("expected ErrMissingAuthSecret when OPENIM_AUTH_SECRET is whitespace in prod mode, got %v", err)
	}

	// Dev mode still permits ephemeral random secret when OPENIM_AUTH_SECRET is empty.
	t.Setenv("OPENIM_AUTH_SECRET", "")
	devAuth, err := auth.NewAuthenticator(store, nil, true)
	if err != nil {
		t.Fatalf("expected dev mode to generate ephemeral secret, got err=%v", err)
	}
	if _, _, err := devAuth.IssueSessionToken("u_dev", "Dev", time.Hour); err != nil {
		t.Fatalf("devAuth.IssueSessionToken: %v", err)
	}

	// Non-empty OPENIM_AUTH_SECRET succeeds in non-dev mode and signs tokens consistently.
	t.Setenv("OPENIM_AUTH_SECRET", "prod-env-secret-value-for-testing")
	prodAuth1, err := auth.NewAuthenticator(store, nil, false)
	if err != nil {
		t.Fatalf("expected prod mode with OPENIM_AUTH_SECRET to succeed, got %v", err)
	}
	prodAuth2, err := auth.NewAuthenticator(store, nil, false)
	if err != nil {
		t.Fatalf("expected second prod authenticator with OPENIM_AUTH_SECRET to succeed, got %v", err)
	}
	tok, _, err := prodAuth1.IssueSessionToken("u_prod", "Prod", time.Hour)
	if err != nil {
		t.Fatalf("prodAuth1.IssueSessionToken: %v", err)
	}
	claims, err := prodAuth2.VerifySessionToken(tok)
	if err != nil || claims.UserID != "u_prod" {
		t.Fatalf("expected prodAuth2 to verify prodAuth1 token, claims=%+v err=%v", claims, err)
	}
}
