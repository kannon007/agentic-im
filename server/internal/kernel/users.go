package kernel

import (
	"context"
	"crypto/hmac"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

var usernameRegexp = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,32}$`)

const defaultRefreshTTL = 30 * 24 * time.Hour

func validateAvatarURL(raw string) (string, error) {
	av := strings.TrimSpace(raw)
	if av == "" {
		return "", nil
	}
	for _, r := range av {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("avatar_url contains invalid control characters")
		}
	}
	lower := strings.ToLower(av)
	if strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "file:") ||
		strings.HasPrefix(lower, "vbscript:") {
		return "", errors.New("avatar_url uses a prohibited URL scheme")
	}
	if strings.HasPrefix(av, "//") {
		return "", errors.New("avatar_url must use https, http, or a relative path")
	}
	parsed, err := url.Parse(av)
	if err != nil {
		return "", errors.New("invalid avatar_url")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "" {
		if (scheme != "http" && scheme != "https") || parsed.Host == "" {
			return "", errors.New("avatar_url must use https, http, or a relative path")
		}
	}
	return av, nil
}

func sanitizeUserAccount(u domain.UserAccount) domain.UserAccount {
	u.PasswordHash = ""
	return u
}

func (k *Kernel) RegisterUser(ctx context.Context, username, password, displayName, inviteCode string) (domain.UserAccount, error) {
	if expectedInvite := os.Getenv("OPENIM_INVITE_CODE"); expectedInvite != "" {
		if !hmac.Equal([]byte(strings.TrimSpace(inviteCode)), []byte(expectedInvite)) {
			return domain.UserAccount{}, domain.ErrInvalidInviteCode
		}
	}

	uname := strings.ToLower(strings.TrimSpace(username))
	if !usernameRegexp.MatchString(uname) {
		return domain.UserAccount{}, errors.New("username must be 3-32 characters of letters, digits, '_' or '-'")
	}
	if len(password) < 6 {
		return domain.UserAccount{}, errors.New("password must be at least 6 characters")
	}
	dn := strings.TrimSpace(displayName)
	if dn == "" {
		dn = uname
	} else if utf8.RuneCountInString(dn) > 40 {
		return domain.UserAccount{}, errors.New("display_name must be <= 40 characters")
	}

	if _, exists, err := k.drivers.Store.GetUserByUsername(ctx, uname); err != nil {
		return domain.UserAccount{}, err
	} else if exists {
		return domain.UserAccount{}, domain.ErrUserExists
	}

	pwHash, err := auth.HashPassword(password)
	if err != nil {
		return domain.UserAccount{}, err
	}
	idRaw, _, err := auth.GenerateKey("u_")
	if err != nil {
		return domain.UserAccount{}, err
	}
	now := time.Now().UnixMilli()
	u := domain.UserAccount{
		UserID:       idRaw[:18],
		Username:     uname,
		DisplayName:  dn,
		PasswordHash: pwHash,
		CreatedAtMs:  now,
		UpdatedAtMs:  now,
	}
	if err := k.drivers.Store.SaveUser(ctx, u); err != nil {
		return domain.UserAccount{}, err
	}
	return sanitizeUserAccount(u), nil
}

func (k *Kernel) AuthenticateUser(ctx context.Context, username, password string) (domain.UserAccount, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" || password == "" {
		return domain.UserAccount{}, domain.ErrInvalidCredentials
	}
	u, ok, err := k.drivers.Store.GetUserByUsername(ctx, uname)
	if err != nil {
		return domain.UserAccount{}, err
	}
	if !ok || !auth.VerifyPassword(u.PasswordHash, password) {
		return domain.UserAccount{}, domain.ErrInvalidCredentials
	}
	return sanitizeUserAccount(u), nil
}

// IssueOrRotateRefreshSession issues a new RefreshSession for userID when presentedRefreshToken is empty,
// or validates and atomically rotates presentedRefreshToken. Reusing a revoked token revokes all sessions
// for that UserID and returns ErrInvalidCredentials.
func (k *Kernel) IssueOrRotateRefreshSession(ctx context.Context, userID, presentedRefreshToken string, ttl time.Duration) (string, domain.RefreshSession, error) {
	if ttl <= 0 {
		ttl = defaultRefreshTTL
	}

	k.refreshMu.Lock()
	defer k.refreshMu.Unlock()

	presented := strings.TrimSpace(presentedRefreshToken)
	if presented != "" {
		presentedHash := auth.HashKey(presented)
		existing, ok, err := k.drivers.Store.GetRefreshSessionByHash(ctx, presentedHash)
		if err != nil {
			return "", domain.RefreshSession{}, err
		}
		if !ok {
			return "", domain.RefreshSession{}, domain.ErrInvalidCredentials
		}
		if existing.Revoked {
			_ = k.drivers.Store.RevokeAllUserRefreshSessions(ctx, existing.UserID)
			return "", domain.RefreshSession{}, domain.ErrInvalidCredentials
		}
		if existing.ExpiresAtMs > 0 && time.Now().UnixMilli() > existing.ExpiresAtMs {
			_ = k.drivers.Store.RevokeRefreshSession(ctx, existing.SessionID)
			return "", domain.RefreshSession{}, domain.ErrInvalidCredentials
		}
		if _, userOK, err := k.drivers.Store.GetUser(ctx, existing.UserID); err != nil {
			return "", domain.RefreshSession{}, err
		} else if !userOK {
			return "", domain.RefreshSession{}, domain.ErrInvalidCredentials
		}
		if err := k.drivers.Store.RevokeRefreshSession(ctx, existing.SessionID); err != nil {
			return "", domain.RefreshSession{}, err
		}
		userID = existing.UserID
	}

	if userID == "" {
		return "", domain.RefreshSession{}, domain.ErrInvalidCredentials
	}

	rawToken, tokenHash, err := auth.GenerateKey("oim_ref_")
	if err != nil {
		return "", domain.RefreshSession{}, err
	}
	sidRaw, _, err := auth.GenerateKey("rses_")
	if err != nil {
		return "", domain.RefreshSession{}, err
	}
	now := time.Now().UnixMilli()
	sess := domain.RefreshSession{
		SessionID:   sidRaw[:20],
		UserID:      userID,
		TokenHash:   tokenHash,
		ExpiresAtMs: now + ttl.Milliseconds(),
		Revoked:     false,
		CreatedAtMs: now,
	}
	if err := k.drivers.Store.SaveRefreshSession(ctx, sess); err != nil {
		return "", domain.RefreshSession{}, err
	}
	return rawToken, sess, nil
}

func (k *Kernel) RevokeSession(ctx context.Context, userID, refreshToken string) error {
	if userID == "" {
		return domain.ErrUnauthorized
	}
	k.refreshMu.Lock()
	defer k.refreshMu.Unlock()

	tok := strings.TrimSpace(refreshToken)
	if tok == "" {
		return k.drivers.Store.RevokeAllUserRefreshSessions(ctx, userID)
	}
	sess, ok, err := k.drivers.Store.GetRefreshSessionByHash(ctx, auth.HashKey(tok))
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if sess.UserID != userID {
		return domain.ErrForbiddenNotOwner
	}
	return k.drivers.Store.RevokeRefreshSession(ctx, sess.SessionID)
}

func (k *Kernel) GetUserProfile(ctx context.Context, userID string) (domain.UserAccount, error) {
	u, ok, err := k.drivers.Store.GetUser(ctx, userID)
	if err != nil {
		return domain.UserAccount{}, err
	}
	if !ok {
		return domain.UserAccount{}, domain.ErrUserNotFound
	}
	return sanitizeUserAccount(u), nil
}

func (k *Kernel) UpdateUserProfile(ctx context.Context, userID string, displayName, avatarURL, bio *string) (domain.UserAccount, error) {
	u, ok, err := k.drivers.Store.GetUser(ctx, userID)
	if err != nil {
		return domain.UserAccount{}, err
	}
	if !ok {
		return domain.UserAccount{}, domain.ErrUserNotFound
	}

	nameChanged := false
	if displayName != nil {
		dn := strings.TrimSpace(*displayName)
		if dn == "" {
			return domain.UserAccount{}, errors.New("display_name cannot be empty")
		}
		if utf8.RuneCountInString(dn) > 40 {
			return domain.UserAccount{}, errors.New("display_name must be <= 40 characters")
		}
		if dn != u.DisplayName {
			u.DisplayName = dn
			nameChanged = true
		}
	}
	if avatarURL != nil {
		av, err := validateAvatarURL(*avatarURL)
		if err != nil {
			return domain.UserAccount{}, err
		}
		u.AvatarURL = av
	}
	if bio != nil {
		b := strings.TrimSpace(*bio)
		if utf8.RuneCountInString(b) > 200 {
			return domain.UserAccount{}, errors.New("bio must be <= 200 characters")
		}
		u.Bio = b
	}
	u.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveUser(ctx, u); err != nil {
		return domain.UserAccount{}, err
	}

	if nameChanged {
		rooms, _ := k.drivers.Store.ListRooms(ctx, "ws_default")
		for _, r := range rooms {
			if m, has := findMember(r, userID); !has || m.Kind != domain.ActorHuman {
				continue
			}
			k.locks.Lock(r.WorkspaceID, r.RoomID)
			fresh, ok, _ := k.drivers.Store.GetRoom(ctx, r.WorkspaceID, r.RoomID)
			if ok {
				changed := false
				for i := range fresh.Members {
					if fresh.Members[i].ID == userID && fresh.Members[i].Kind == domain.ActorHuman {
						fresh.Members[i].Name = u.DisplayName
						changed = true
					}
				}
				if changed {
					_ = k.drivers.Store.SaveRoom(ctx, fresh)
				}
			}
			k.locks.Unlock(r.WorkspaceID, r.RoomID)
		}
	}

	return sanitizeUserAccount(u), nil
}

func (k *Kernel) ChangeUserPassword(ctx context.Context, userID, oldPassword, newPassword string) error {
	u, ok, err := k.drivers.Store.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrUserNotFound
	}
	if !auth.VerifyPassword(u.PasswordHash, oldPassword) {
		return domain.ErrInvalidCredentials
	}
	if len(newPassword) < 6 {
		return errors.New("new_password must be at least 6 characters")
	}
	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}
	u.PasswordHash = newHash
	u.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveUser(ctx, u); err != nil {
		return err
	}
	k.refreshMu.Lock()
	defer k.refreshMu.Unlock()
	return k.drivers.Store.RevokeAllUserRefreshSessions(ctx, userID)
}
