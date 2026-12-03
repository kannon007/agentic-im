package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (s *Store) AdvanceReadWatermark(ctx context.Context, wsID, roomID, userID string, readVisibleSeq int64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO read_watermarks (workspace_id, room_id, user_id, read_visible_seq, updated_at_ms)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (workspace_id, room_id, user_id) DO UPDATE SET
			read_visible_seq = EXCLUDED.read_visible_seq,
			updated_at_ms    = EXCLUDED.updated_at_ms
		WHERE EXCLUDED.read_visible_seq > read_watermarks.read_visible_seq
	`, normWS(wsID), roomID, userID, readVisibleSeq, time.Now().UnixMilli())
	return err
}

func (s *Store) GetReadWatermark(ctx context.Context, wsID, roomID, userID string) (domain.ReadWatermark, bool, error) {
	var wm domain.ReadWatermark
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, room_id, user_id, read_visible_seq, updated_at_ms
		FROM read_watermarks
		WHERE workspace_id = $1 AND room_id = $2 AND user_id = $3
	`, normWS(wsID), roomID, userID).Scan(
		&wm.WorkspaceID,
		&wm.RoomID,
		&wm.UserID,
		&wm.ReadVisibleSeq,
		&wm.UpdatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ReadWatermark{}, false, nil
	}
	if err != nil {
		return domain.ReadWatermark{}, false, err
	}
	return wm, true, nil
}

const botSelectCols = `bot_id, owner_user_id, name, bot_key_hash, enabled, online,
	owner_approval_required, created_at_ms, updated_at_ms`

func scanBot(row rowScanner) (domain.BotAccount, error) {
	var b domain.BotAccount
	err := row.Scan(
		&b.BotID,
		&b.OwnerUserID,
		&b.Name,
		&b.BotKeyHash,
		&b.Enabled,
		&b.Online,
		&b.OwnerApprovalRequired,
		&b.CreatedAtMs,
		&b.UpdatedAtMs,
	)
	return b, err
}

func (s *Store) SaveBot(ctx context.Context, bot domain.BotAccount) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO bots (
			bot_id, owner_user_id, name, bot_key_hash, enabled, online,
			owner_approval_required, created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (bot_id) DO UPDATE SET
			owner_user_id           = EXCLUDED.owner_user_id,
			name                    = EXCLUDED.name,
			bot_key_hash            = EXCLUDED.bot_key_hash,
			enabled                 = EXCLUDED.enabled,
			online                  = EXCLUDED.online,
			owner_approval_required = EXCLUDED.owner_approval_required,
			created_at_ms           = EXCLUDED.created_at_ms,
			updated_at_ms           = EXCLUDED.updated_at_ms
	`,
		bot.BotID, bot.OwnerUserID, bot.Name, bot.BotKeyHash, bot.Enabled, bot.Online,
		bot.OwnerApprovalRequired, bot.CreatedAtMs, bot.UpdatedAtMs,
	)
	return err
}

func (s *Store) GetBot(ctx context.Context, botID string) (domain.BotAccount, bool, error) {
	b, err := scanBot(s.pool.QueryRow(ctx, `SELECT `+botSelectCols+` FROM bots WHERE bot_id = $1`, botID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BotAccount{}, false, nil
	}
	if err != nil {
		return domain.BotAccount{}, false, err
	}
	return b, true, nil
}

func (s *Store) GetBotByKeyHash(ctx context.Context, keyHash string) (domain.BotAccount, bool, error) {
	if keyHash == "" {
		return domain.BotAccount{}, false, nil
	}
	b, err := scanBot(s.pool.QueryRow(ctx, `SELECT `+botSelectCols+` FROM bots WHERE bot_key_hash = $1`, keyHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BotAccount{}, false, nil
	}
	if err != nil {
		return domain.BotAccount{}, false, err
	}
	return b, true, nil
}

func (s *Store) ListBotsByOwner(ctx context.Context, ownerUserID string) ([]domain.BotAccount, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+botSelectCols+` FROM bots WHERE owner_user_id = $1 ORDER BY bot_id ASC`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.BotAccount, 0)
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) DeleteBot(ctx context.Context, botID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM bots WHERE bot_id = $1`, botID)
	return err
}

func (s *Store) GetBotAckSeq(ctx context.Context, wsID, roomID, botID string) (int64, error) {
	var ackSeq int64
	err := s.pool.QueryRow(ctx, `
		SELECT ack_seq
		FROM bot_ack_cursors
		WHERE workspace_id = $1 AND room_id = $2 AND bot_id = $3
	`, normWS(wsID), roomID, botID).Scan(&ackSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return ackSeq, nil
}

func (s *Store) SetBotAckSeq(ctx context.Context, wsID, roomID, botID string, seq int64) error {
	if seq <= 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO bot_ack_cursors (workspace_id, room_id, bot_id, ack_seq)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id, room_id, bot_id) DO UPDATE SET
			ack_seq = EXCLUDED.ack_seq
		WHERE EXCLUDED.ack_seq > bot_ack_cursors.ack_seq
	`, normWS(wsID), roomID, botID, seq)
	return err
}

const delegationSelectCols = `user_id, agent_id, delegation_key_hash, enabled, scopes, allowed_room_ids,
	created_at_ms, updated_at_ms`

func scanDelegation(row rowScanner) (domain.UserDelegation, error) {
	var d domain.UserDelegation
	var scopesRaw, allowedRaw []byte
	err := row.Scan(
		&d.UserID,
		&d.AgentID,
		&d.DelegationKeyHash,
		&d.Enabled,
		&scopesRaw,
		&allowedRaw,
		&d.CreatedAtMs,
		&d.UpdatedAtMs,
	)
	if err != nil {
		return domain.UserDelegation{}, err
	}
	if err := unmarshalOptionalJSON(scopesRaw, &d.Scopes); err != nil {
		return domain.UserDelegation{}, fmt.Errorf("decode delegation scopes: %w", err)
	}
	if err := unmarshalOptionalJSON(allowedRaw, &d.AllowedRoomIDs); err != nil {
		return domain.UserDelegation{}, fmt.Errorf("decode delegation allowed_room_ids: %w", err)
	}
	return d, nil
}

func (s *Store) SaveDelegation(ctx context.Context, d domain.UserDelegation) error {
	if err := domain.ValidateDelegationScopes(d.Scopes); err != nil {
		return err
	}
	scopesRaw, err := marshalJSONRequired(d.Scopes)
	if err != nil {
		return err
	}
	allowedRaw, err := marshalJSONNullable(d.AllowedRoomIDs != nil, d.AllowedRoomIDs)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO user_delegations (
			user_id, agent_id, delegation_key_hash, enabled, scopes, allowed_room_ids,
			created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id, agent_id) DO UPDATE SET
			delegation_key_hash = EXCLUDED.delegation_key_hash,
			enabled             = EXCLUDED.enabled,
			scopes              = EXCLUDED.scopes,
			allowed_room_ids    = EXCLUDED.allowed_room_ids,
			created_at_ms       = EXCLUDED.created_at_ms,
			updated_at_ms       = EXCLUDED.updated_at_ms
	`,
		d.UserID, d.AgentID, d.DelegationKeyHash, d.Enabled, scopesRaw, allowedRaw,
		d.CreatedAtMs, d.UpdatedAtMs,
	)
	return err
}

func (s *Store) GetDelegation(ctx context.Context, userID, agentID string) (domain.UserDelegation, bool, error) {
	d, err := scanDelegation(s.pool.QueryRow(ctx, `
		SELECT `+delegationSelectCols+` FROM user_delegations WHERE user_id = $1 AND agent_id = $2
	`, userID, agentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserDelegation{}, false, nil
	}
	if err != nil {
		return domain.UserDelegation{}, false, err
	}
	return d, true, nil
}

func (s *Store) GetDelegationByKeyHash(ctx context.Context, keyHash string) (domain.UserDelegation, bool, error) {
	if keyHash == "" {
		return domain.UserDelegation{}, false, nil
	}
	d, err := scanDelegation(s.pool.QueryRow(ctx, `
		SELECT `+delegationSelectCols+` FROM user_delegations WHERE delegation_key_hash = $1
	`, keyHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserDelegation{}, false, nil
	}
	if err != nil {
		return domain.UserDelegation{}, false, err
	}
	return d, true, nil
}

func (s *Store) ListDelegationsByUser(ctx context.Context, userID string) ([]domain.UserDelegation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+delegationSelectCols+` FROM user_delegations WHERE user_id = $1 ORDER BY agent_id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UserDelegation, 0)
	for rows.Next() {
		d, err := scanDelegation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

const userSelectCols = `user_id, username, display_name, avatar_url, bio, password_hash, created_at_ms, updated_at_ms`

func scanUser(row rowScanner) (domain.UserAccount, error) {
	var u domain.UserAccount
	err := row.Scan(
		&u.UserID,
		&u.Username,
		&u.DisplayName,
		&u.AvatarURL,
		&u.Bio,
		&u.PasswordHash,
		&u.CreatedAtMs,
		&u.UpdatedAtMs,
	)
	return u, err
}

func (s *Store) SaveUser(ctx context.Context, u domain.UserAccount) error {
	if u.UserID == "" {
		return fmt.Errorf("user_id is required")
	}
	u.Username = strings.ToLower(strings.TrimSpace(u.Username))

	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (
			user_id, username, display_name, avatar_url, bio, password_hash, created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id) DO UPDATE SET
			username      = EXCLUDED.username,
			display_name  = EXCLUDED.display_name,
			avatar_url    = EXCLUDED.avatar_url,
			bio           = EXCLUDED.bio,
			password_hash = EXCLUDED.password_hash,
			created_at_ms = EXCLUDED.created_at_ms,
			updated_at_ms = EXCLUDED.updated_at_ms
	`,
		u.UserID, u.Username, u.DisplayName, u.AvatarURL, u.Bio, u.PasswordHash, u.CreatedAtMs, u.UpdatedAtMs,
	)
	if isUniqueViolation(err) {
		return domain.ErrUserExists
	}
	return err
}

func (s *Store) GetUser(ctx context.Context, userID string) (domain.UserAccount, bool, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userSelectCols+` FROM users WHERE user_id = $1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserAccount{}, false, nil
	}
	if err != nil {
		return domain.UserAccount{}, false, err
	}
	return u, true, nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (domain.UserAccount, bool, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" {
		return domain.UserAccount{}, false, nil
	}
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userSelectCols+` FROM users WHERE username = $1`, uname))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserAccount{}, false, nil
	}
	if err != nil {
		return domain.UserAccount{}, false, err
	}
	return u, true, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.UserAccount, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userSelectCols+` FROM users ORDER BY user_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UserAccount, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SearchUsers(ctx context.Context, query string, limit int) ([]domain.UserAccount, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	rows, err := s.pool.Query(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE $1 = ''
		   OR strpos(LOWER(user_id), $1) > 0
		   OR strpos(LOWER(username), $1) > 0
		   OR strpos(LOWER(display_name), $1) > 0
		ORDER BY user_id ASC
		LIMIT $2
	`, q, limitPtr(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UserAccount, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveRefreshSession(ctx context.Context, sess domain.RefreshSession) error {
	if sess.SessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO refresh_sessions (session_id, user_id, token_hash, expires_at_ms, revoked, created_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (session_id) DO UPDATE SET
			user_id       = EXCLUDED.user_id,
			token_hash    = EXCLUDED.token_hash,
			expires_at_ms = EXCLUDED.expires_at_ms,
			revoked       = EXCLUDED.revoked,
			created_at_ms = EXCLUDED.created_at_ms
	`, sess.SessionID, sess.UserID, sess.TokenHash, sess.ExpiresAtMs, sess.Revoked, sess.CreatedAtMs)
	return err
}

func (s *Store) GetRefreshSessionByHash(ctx context.Context, tokenHash string) (domain.RefreshSession, bool, error) {
	if tokenHash == "" {
		return domain.RefreshSession{}, false, nil
	}
	var sess domain.RefreshSession
	err := s.pool.QueryRow(ctx, `
		SELECT session_id, user_id, token_hash, expires_at_ms, revoked, created_at_ms
		FROM refresh_sessions
		WHERE token_hash = $1
	`, tokenHash).Scan(
		&sess.SessionID,
		&sess.UserID,
		&sess.TokenHash,
		&sess.ExpiresAtMs,
		&sess.Revoked,
		&sess.CreatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RefreshSession{}, false, nil
	}
	if err != nil {
		return domain.RefreshSession{}, false, err
	}
	return sess, true, nil
}

func (s *Store) RevokeRefreshSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE refresh_sessions SET revoked = TRUE WHERE session_id = $1 AND NOT revoked`, sessionID)
	return err
}

func (s *Store) RevokeAllUserRefreshSessions(ctx context.Context, userID string) error {
	if userID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE refresh_sessions SET revoked = TRUE WHERE user_id = $1 AND NOT revoked`, userID)
	return err
}
