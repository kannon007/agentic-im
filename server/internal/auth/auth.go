package auth

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

var (
	ErrMissingToken      = errors.New("missing bearer token")
	ErrInvalidToken      = errors.New("invalid or expired bearer token")
	ErrCredentialMuted   = errors.New("bot or delegation credential is disabled")
	ErrMissingAuthSecret = errors.New("OPENIM_AUTH_SECRET is required outside OPENIM_ENV=development")
)

type Principal struct {
	ActorID        string
	ActorName      string
	ActorKind      domain.ActorKind
	OwnerUserID    string
	IsDelegated    bool
	ViaAgentID     string
	Scopes         []string
	AllowedRoomIDs []string
}

func (p Principal) HasScope(scope string) bool {
	return slices.Contains(p.Scopes, scope)
}

func (p Principal) AllowsRoom(roomID string) bool {
	return slices.Contains(p.AllowedRoomIDs, roomID)
}

type SessionClaims struct {
	UserID string `json:"user_id"`
	Name   string `json:"name,omitempty"`
	Issued int64  `json:"iat"`
	Exp    int64  `json:"exp"`
}

type WebContextClaims struct {
	RoomID string `json:"room_id"`
	AppID  string `json:"app_id"`
	UserID string `json:"user_id"`
	Role   string `json:"role"`
	Theme  string `json:"theme"`
	Issued int64  `json:"iat"`
	Exp    int64  `json:"exp"`
}

type Authenticator struct {
	store   ports.EventStore
	secret  []byte
	devMode bool
}

func NewAuthenticator(store ports.EventStore, secret []byte, devMode bool) (*Authenticator, error) {
	if len(secret) == 0 {
		if envSecret := strings.TrimSpace(os.Getenv("OPENIM_AUTH_SECRET")); envSecret != "" {
			secret = []byte(envSecret)
		} else {
			if !devMode {
				return nil, ErrMissingAuthSecret
			}
			secret = make([]byte, 32)
			if _, err := rand.Read(secret); err != nil {
				return nil, err
			}
		}
	}
	return &Authenticator{
		store:   store,
		secret:  append([]byte(nil), secret...),
		devMode: devMode,
	}, nil
}

func IsDevelopmentEnv() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("OPENIM_ENV")), "development")
}

func (a *Authenticator) DevMode() bool {
	return a.devMode
}

func HashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func GenerateKey(prefix string) (raw string, hash string, err error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = prefix + hex.EncodeToString(buf)
	return raw, HashKey(raw), nil
}

const (
	pbkdf2Algorithm  = "pbkdf2-sha256"
	pbkdf2Iterations = 120000
	pbkdf2KeyLen     = 32
	pbkdf2SaltLen    = 16
)

func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password cannot be empty")
	}
	salt := make([]byte, pbkdf2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s", pbkdf2Algorithm, pbkdf2Iterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

func VerifyPassword(encodedHash, password string) bool {
	if encodedHash == "" || password == "" {
		return false
	}
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 4 || parts[0] != pbkdf2Algorithm {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	expectedKey, err := hex.DecodeString(parts[3])
	if err != nil || len(expectedKey) == 0 {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, iters, len(expectedKey))
	if err != nil {
		return false
	}
	return hmac.Equal(derived, expectedKey)
}

func (a *Authenticator) IssueSessionToken(userID, name string, ttl time.Duration) (string, int64, error) {
	if userID == "" {
		return "", 0, errors.New("user_id is required")
	}
	if ttl == 0 {
		ttl = 24 * time.Hour
	}
	now := time.Now()
	exp := now.Add(ttl).Unix()
	claims := SessionClaims{
		UserID: userID,
		Name:   name,
		Issued: now.Unix(),
		Exp:    exp,
	}
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", 0, err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	sig := a.sign("ses:" + payload)
	return "oim_ses_" + payload + "." + sig, exp, nil
}

func (a *Authenticator) VerifySessionToken(token string) (SessionClaims, error) {
	if !strings.HasPrefix(token, "oim_ses_") {
		return SessionClaims{}, ErrInvalidToken
	}
	body := strings.TrimPrefix(token, "oim_ses_")
	parts := strings.SplitN(body, ".", 2)
	if len(parts) != 2 {
		return SessionClaims{}, ErrInvalidToken
	}
	expected := a.sign("ses:" + parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
		return SessionClaims{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return SessionClaims{}, ErrInvalidToken
	}
	var claims SessionClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return SessionClaims{}, ErrInvalidToken
	}
	if claims.UserID == "" || (claims.Exp > 0 && time.Now().Unix() > claims.Exp) {
		return SessionClaims{}, ErrInvalidToken
	}
	return claims, nil
}

func (a *Authenticator) IssueWebContextToken(claims WebContextClaims, ttl time.Duration) (string, int64, error) {
	if ttl == 0 {
		ttl = 5 * time.Minute
	}
	now := time.Now()
	claims.Issued = now.Unix()
	claims.Exp = now.Add(ttl).Unix()
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", 0, err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	sig := a.sign("wctx:" + payload)
	return payload + "." + sig, claims.Exp, nil
}

func (a *Authenticator) VerifyWebContextToken(token string) (WebContextClaims, error) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return WebContextClaims{}, ErrInvalidToken
	}
	expected := a.sign("wctx:" + parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
		return WebContextClaims{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return WebContextClaims{}, ErrInvalidToken
	}
	var claims WebContextClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return WebContextClaims{}, ErrInvalidToken
	}
	if claims.Exp > 0 && time.Now().Unix() > claims.Exp {
		return WebContextClaims{}, ErrInvalidToken
	}
	return claims, nil
}

func (a *Authenticator) sign(msg string) string {
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (a *Authenticator) AuthenticateToken(ctx context.Context, token string) (Principal, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Principal{}, ErrMissingToken
	}

	if strings.HasPrefix(token, "oim_ses_") {
		claims, err := a.VerifySessionToken(token)
		if err != nil {
			return Principal{}, err
		}
		name := claims.Name
		if u, ok, err := a.store.GetUser(ctx, claims.UserID); err == nil && ok && u.DisplayName != "" {
			name = u.DisplayName
		}
		if name == "" {
			name = claims.UserID
		}
		return Principal{
			ActorID:   claims.UserID,
			ActorName: name,
			ActorKind: domain.ActorHuman,
		}, nil
	}

	keyHash := HashKey(token)
	if bot, ok, err := a.store.GetBotByKeyHash(ctx, keyHash); err != nil {
		return Principal{}, err
	} else if ok {
		if !bot.Enabled {
			return Principal{}, ErrCredentialMuted
		}
		return Principal{
			ActorID:     bot.BotID,
			ActorName:   bot.Name,
			ActorKind:   domain.ActorBot,
			OwnerUserID: bot.OwnerUserID,
		}, nil
	}

	if deleg, ok, err := a.store.GetDelegationByKeyHash(ctx, keyHash); err != nil {
		return Principal{}, err
	} else if ok {
		if !deleg.Enabled {
			return Principal{}, ErrCredentialMuted
		}
		return Principal{
			ActorID:        deleg.UserID,
			ActorName:      deleg.UserID,
			ActorKind:      domain.ActorHuman,
			IsDelegated:    true,
			ViaAgentID:     deleg.AgentID,
			Scopes:         append([]string(nil), deleg.Scopes...),
			AllowedRoomIDs: append([]string(nil), deleg.AllowedRoomIDs...),
		}, nil
	}

	return Principal{}, ErrInvalidToken
}

func ExtractBearerToken(r *http.Request, allowWSFallback bool) string {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	if !allowWSFallback {
		return ""
	}
	if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" {
		return tok
	}
	// Sec-WebSocket-Protocol fallback: "openim.bearer.<token>" or "bearer.<token>"
	for _, proto := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
		p := strings.TrimSpace(proto)
		if strings.HasPrefix(p, "openim.bearer.") {
			return strings.TrimPrefix(p, "openim.bearer.")
		}
		if strings.HasPrefix(p, "bearer.") {
			return strings.TrimPrefix(p, "bearer.")
		}
	}
	return ""
}

type contextKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, contextKey{}, p)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	return p, ok
}
