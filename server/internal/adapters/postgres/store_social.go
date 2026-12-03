package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (s *Store) SaveAppSnapshot(ctx context.Context, wsID, roomID string, spec domain.AppSpec) error {
	specRaw, err := marshalJSONRequired(spec)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO app_snapshots (workspace_id, room_id, app_id, spec, created_at_ms)
		VALUES ($1, $2, $3, $4, $5)
	`, normWS(wsID), roomID, spec.AppID, specRaw, time.Now().UnixMilli())
	return err
}

func (s *Store) PopAppSnapshot(ctx context.Context, wsID, roomID, appID string) (domain.AppSpec, bool, error) {
	var specRaw []byte
	err := s.pool.QueryRow(ctx, `
		DELETE FROM app_snapshots
		WHERE snapshot_id = (
			SELECT snapshot_id
			FROM app_snapshots
			WHERE workspace_id = $1 AND room_id = $2 AND app_id = $3
			ORDER BY snapshot_id DESC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING spec
	`, normWS(wsID), roomID, appID).Scan(&specRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AppSpec{}, false, nil
	}
	if err != nil {
		return domain.AppSpec{}, false, err
	}
	var spec domain.AppSpec
	if err := json.Unmarshal(specRaw, &spec); err != nil {
		return domain.AppSpec{}, false, fmt.Errorf("decode app snapshot: %w", err)
	}
	return spec, true, nil
}

const friendRequestSelectCols = `request_id, workspace_id, from_user_id, to_user_id,
	from_display_name, from_username, to_display_name, to_username, message, status,
	created_at_ms, updated_at_ms`

func scanFriendRequest(row rowScanner) (domain.FriendRequest, error) {
	var req domain.FriendRequest
	var status string
	err := row.Scan(
		&req.RequestID,
		&req.WorkspaceID,
		&req.FromUserID,
		&req.ToUserID,
		&req.FromDisplayName,
		&req.FromUsername,
		&req.ToDisplayName,
		&req.ToUsername,
		&req.Message,
		&status,
		&req.CreatedAtMs,
		&req.UpdatedAtMs,
	)
	if err != nil {
		return domain.FriendRequest{}, err
	}
	req.Status = domain.FriendRequestStatus(status)
	return req, nil
}

func (s *Store) SaveFriendRequest(ctx context.Context, req domain.FriendRequest) error {
	if req.RequestID == "" {
		return fmt.Errorf("request_id is required")
	}
	req.WorkspaceID = normWS(req.WorkspaceID)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO friend_requests (
			workspace_id, request_id, from_user_id, to_user_id,
			from_display_name, from_username, to_display_name, to_username,
			message, status, created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (workspace_id, request_id) DO UPDATE SET
			from_user_id      = EXCLUDED.from_user_id,
			to_user_id        = EXCLUDED.to_user_id,
			from_display_name = EXCLUDED.from_display_name,
			from_username     = EXCLUDED.from_username,
			to_display_name   = EXCLUDED.to_display_name,
			to_username       = EXCLUDED.to_username,
			message           = EXCLUDED.message,
			status            = EXCLUDED.status,
			created_at_ms     = EXCLUDED.created_at_ms,
			updated_at_ms     = EXCLUDED.updated_at_ms
	`,
		req.WorkspaceID, req.RequestID, req.FromUserID, req.ToUserID,
		req.FromDisplayName, req.FromUsername, req.ToDisplayName, req.ToUsername,
		req.Message, string(req.Status), req.CreatedAtMs, req.UpdatedAtMs,
	)
	return err
}

func (s *Store) GetFriendRequest(ctx context.Context, wsID, requestID string) (domain.FriendRequest, bool, error) {
	req, err := scanFriendRequest(s.pool.QueryRow(ctx, `
		SELECT `+friendRequestSelectCols+`
		FROM friend_requests
		WHERE workspace_id = $1 AND request_id = $2
	`, normWS(wsID), requestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FriendRequest{}, false, nil
	}
	if err != nil {
		return domain.FriendRequest{}, false, err
	}
	return req, true, nil
}

func (s *Store) ListFriendRequestsForUser(ctx context.Context, wsID, userID string) ([]domain.FriendRequest, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+friendRequestSelectCols+`
		FROM friend_requests
		WHERE workspace_id = $1 AND (from_user_id = $2 OR to_user_id = $2)
		ORDER BY created_at_ms DESC, request_id ASC
	`, normWS(wsID), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.FriendRequest, 0)
	for rows.Next() {
		req, err := scanFriendRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveContactRelation(ctx context.Context, rel domain.ContactRelation) error {
	if rel.OwnerUserID == "" || rel.TargetUserID == "" {
		return fmt.Errorf("owner_user_id and target_user_id are required")
	}
	rel.WorkspaceID = normWS(rel.WorkspaceID)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO contact_relations (
			workspace_id, owner_user_id, target_user_id, is_friend, alias, blocked, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (workspace_id, owner_user_id, target_user_id) DO UPDATE SET
			is_friend     = EXCLUDED.is_friend,
			alias         = EXCLUDED.alias,
			blocked       = EXCLUDED.blocked,
			updated_at_ms = EXCLUDED.updated_at_ms
	`, rel.WorkspaceID, rel.OwnerUserID, rel.TargetUserID, rel.IsFriend, rel.Alias, rel.Blocked, rel.UpdatedAtMs)
	return err
}

func (s *Store) GetContactRelation(ctx context.Context, wsID, ownerUserID, targetUserID string) (domain.ContactRelation, bool, error) {
	var rel domain.ContactRelation
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, owner_user_id, target_user_id, is_friend, alias, blocked, updated_at_ms
		FROM contact_relations
		WHERE workspace_id = $1 AND owner_user_id = $2 AND target_user_id = $3
	`, normWS(wsID), ownerUserID, targetUserID).Scan(
		&rel.WorkspaceID,
		&rel.OwnerUserID,
		&rel.TargetUserID,
		&rel.IsFriend,
		&rel.Alias,
		&rel.Blocked,
		&rel.UpdatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ContactRelation{}, false, nil
	}
	if err != nil {
		return domain.ContactRelation{}, false, err
	}
	return rel, true, nil
}

func (s *Store) ListContactRelations(ctx context.Context, wsID, ownerUserID string) ([]domain.ContactRelation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, owner_user_id, target_user_id, is_friend, alias, blocked, updated_at_ms
		FROM contact_relations
		WHERE workspace_id = $1 AND owner_user_id = $2
		ORDER BY target_user_id ASC
	`, normWS(wsID), ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ContactRelation, 0)
	for rows.Next() {
		var rel domain.ContactRelation
		if err := rows.Scan(
			&rel.WorkspaceID,
			&rel.OwnerUserID,
			&rel.TargetUserID,
			&rel.IsFriend,
			&rel.Alias,
			&rel.Blocked,
			&rel.UpdatedAtMs,
		); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveRoomPreference(ctx context.Context, pref domain.RoomPreference) error {
	if pref.UserID == "" || pref.RoomID == "" {
		return fmt.Errorf("user_id and room_id are required")
	}
	pref.WorkspaceID = normWS(pref.WorkspaceID)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO room_preferences (workspace_id, user_id, room_id, pinned, muted, updated_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (workspace_id, user_id, room_id) DO UPDATE SET
			pinned        = EXCLUDED.pinned,
			muted         = EXCLUDED.muted,
			updated_at_ms = EXCLUDED.updated_at_ms
	`, pref.WorkspaceID, pref.UserID, pref.RoomID, pref.Pinned, pref.Muted, pref.UpdatedAtMs)
	return err
}

func (s *Store) GetRoomPreference(ctx context.Context, wsID, userID, roomID string) (domain.RoomPreference, bool, error) {
	var pref domain.RoomPreference
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, user_id, room_id, pinned, muted, updated_at_ms
		FROM room_preferences
		WHERE workspace_id = $1 AND user_id = $2 AND room_id = $3
	`, normWS(wsID), userID, roomID).Scan(
		&pref.WorkspaceID,
		&pref.UserID,
		&pref.RoomID,
		&pref.Pinned,
		&pref.Muted,
		&pref.UpdatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RoomPreference{}, false, nil
	}
	if err != nil {
		return domain.RoomPreference{}, false, err
	}
	return pref, true, nil
}

func (s *Store) ListRoomPreferences(ctx context.Context, wsID, userID string) ([]domain.RoomPreference, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, user_id, room_id, pinned, muted, updated_at_ms
		FROM room_preferences
		WHERE workspace_id = $1 AND user_id = $2
		ORDER BY room_id ASC
	`, normWS(wsID), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RoomPreference, 0)
	for rows.Next() {
		var pref domain.RoomPreference
		if err := rows.Scan(
			&pref.WorkspaceID,
			&pref.UserID,
			&pref.RoomID,
			&pref.Pinned,
			&pref.Muted,
			&pref.UpdatedAtMs,
		); err != nil {
			return nil, err
		}
		out = append(out, pref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
