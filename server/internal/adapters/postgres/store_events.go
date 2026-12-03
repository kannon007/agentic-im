package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

const eventSelectCols = `workspace_id, room_id, seq, event_id, client_msg_id, closes_stream_id,
	kind, actor_id, actor_name, actor_kind, via_agent_id, mentioned_ids, owner_gate,
	hop_count, reply_to_seq, micro_capsule, created_at_ms, payload`

func scanRoomEvent(row rowScanner) (domain.RoomEvent, error) {
	var ev domain.RoomEvent
	var mentionedRaw, microRaw, payloadRaw []byte
	var kind, actorKind, ownerGate string
	err := row.Scan(
		&ev.WorkspaceID,
		&ev.RoomID,
		&ev.Seq,
		&ev.EventID,
		&ev.ClientMsgID,
		&ev.ClosesStreamID,
		&kind,
		&ev.ActorID,
		&ev.ActorName,
		&actorKind,
		&ev.ViaAgentID,
		&mentionedRaw,
		&ownerGate,
		&ev.HopCount,
		&ev.ReplyToSeq,
		&microRaw,
		&ev.CreatedAtMs,
		&payloadRaw,
	)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	ev.Kind = domain.EventKind(kind)
	ev.ActorKind = domain.ActorKind(actorKind)
	ev.OwnerGate = domain.OwnerGateStatus(ownerGate)
	if err := unmarshalOptionalJSON(mentionedRaw, &ev.MentionedIDs); err != nil {
		return domain.RoomEvent{}, fmt.Errorf("decode mentioned_ids: %w", err)
	}
	if err := unmarshalOptionalJSON(microRaw, &ev.MicroCapsule); err != nil {
		return domain.RoomEvent{}, fmt.Errorf("decode micro_capsule: %w", err)
	}
	if err := unmarshalOptionalJSON(payloadRaw, &ev.Payload); err != nil {
		return domain.RoomEvent{}, fmt.Errorf("decode event payload: %w", err)
	}
	return ev, nil
}

func (s *Store) AppendEvent(ctx context.Context, ev domain.RoomEvent, visible bool) (domain.RoomEvent, bool, error) {
	ev.WorkspaceID = normWS(ev.WorkspaceID)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the room row first so sequence allocation and idempotency checks serialize per room.
	var membersRaw []byte
	var lastSeq, lastVisibleSeq int64
	err = tx.QueryRow(ctx, `
		SELECT members, last_seq, last_visible_seq
		FROM rooms
		WHERE workspace_id = $1 AND room_id = $2
		FOR UPDATE
	`, ev.WorkspaceID, ev.RoomID).Scan(&membersRaw, &lastSeq, &lastVisibleSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}
	if err != nil {
		return domain.RoomEvent{}, false, err
	}

	if ev.ClientMsgID != "" {
		var existingSeq int64
		err := tx.QueryRow(ctx, `
			SELECT seq
			FROM event_idempotency
			WHERE workspace_id = $1 AND room_id = $2 AND actor_id = $3 AND client_msg_id = $4
		`, ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID).Scan(&existingSeq)
		if err == nil {
			existingRow := tx.QueryRow(ctx, `
				SELECT `+eventSelectCols+`
				FROM room_events
				WHERE workspace_id = $1 AND room_id = $2 AND seq = $3
			`, ev.WorkspaceID, ev.RoomID, existingSeq)
			existingEv, err := scanRoomEvent(existingRow)
			if err != nil {
				return domain.RoomEvent{}, false, err
			}
			return existingEv, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return domain.RoomEvent{}, false, err
		}
	}

	var members []domain.RoomMember
	if err := unmarshalOptionalJSON(membersRaw, &members); err != nil {
		return domain.RoomEvent{}, false, fmt.Errorf("decode room members: %w", err)
	}

	lastSeq++
	ev.Seq = lastSeq
	if ev.EventID == "" {
		ev.EventID = fmt.Sprintf("%s-%d", ev.RoomID, ev.Seq)
	}
	if ev.CreatedAtMs == 0 {
		ev.CreatedAtMs = time.Now().UnixMilli()
	}
	if visible {
		lastVisibleSeq = ev.Seq
	}

	if _, err := tx.Exec(ctx, `
		UPDATE rooms
		SET last_seq = $1, last_visible_seq = $2, updated_at_ms = $3
		WHERE workspace_id = $4 AND room_id = $5
	`, lastSeq, lastVisibleSeq, time.Now().UnixMilli(), ev.WorkspaceID, ev.RoomID); err != nil {
		return domain.RoomEvent{}, false, err
	}

	mentionedRaw, err := marshalJSONNullable(ev.MentionedIDs != nil, ev.MentionedIDs)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	microRaw, err := marshalJSONNullable(ev.MicroCapsule != nil, ev.MicroCapsule)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	payloadRaw, err := marshalJSONNullable(ev.Payload != nil, ev.Payload)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO room_events (
			workspace_id, room_id, seq, event_id, client_msg_id, closes_stream_id,
			kind, actor_id, actor_name, actor_kind, via_agent_id, mentioned_ids,
			owner_gate, hop_count, reply_to_seq, micro_capsule, created_at_ms, payload, visible
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12,
			$13, $14, $15, $16, $17, $18, $19
		)
	`,
		ev.WorkspaceID, ev.RoomID, ev.Seq, ev.EventID, ev.ClientMsgID, ev.ClosesStreamID,
		string(ev.Kind), ev.ActorID, ev.ActorName, string(ev.ActorKind), ev.ViaAgentID, mentionedRaw,
		string(ev.OwnerGate), ev.HopCount, ev.ReplyToSeq, microRaw, ev.CreatedAtMs, payloadRaw, visible,
	); err != nil {
		return domain.RoomEvent{}, false, err
	}

	if ev.ClientMsgID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO event_idempotency (workspace_id, room_id, actor_id, client_msg_id, seq, created_at_ms)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID, ev.Seq, ev.CreatedAtMs); err != nil {
			return domain.RoomEvent{}, false, err
		}
	}

	if visible {
		humanIDs := dedupSortedHumanIDs(members)
		if len(humanIDs) > 0 {
			// Lexicographic ordering prevents cross-room lock cycles on user_pts_counters.
			if _, err := tx.Exec(ctx, `
				WITH bumped AS (
					INSERT INTO user_pts_counters (user_id, last_pts)
					SELECT uid, 1
					FROM unnest($1::text[]) AS uid
					ORDER BY uid
					ON CONFLICT (user_id)
					DO UPDATE SET last_pts = user_pts_counters.last_pts + 1
					RETURNING user_id, last_pts
				)
				INSERT INTO user_pts (user_id, pts, workspace_id, room_id, last_visible_seq, last_seq, updated_at_ms)
				SELECT user_id, last_pts, $2, $3, $4, $5, $6
				FROM bumped
			`, humanIDs, ev.WorkspaceID, ev.RoomID, lastVisibleSeq, lastSeq, ev.CreatedAtMs); err != nil {
				return domain.RoomEvent{}, false, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.RoomEvent{}, false, err
	}
	return ev, false, nil
}

func (s *Store) LoadEvents(ctx context.Context, wsID, roomID string, afterSeq int64, limit int) ([]domain.RoomEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+eventSelectCols+`
		FROM room_events
		WHERE workspace_id = $1 AND room_id = $2 AND seq > $3
		ORDER BY seq ASC
		LIMIT $4
	`, normWS(wsID), roomID, afterSeq, limitPtr(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RoomEvent, 0)
	for rows.Next() {
		ev, err := scanRoomEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) LoadEventsBefore(ctx context.Context, wsID, roomID string, beforeSeq int64, limit int) ([]domain.RoomEvent, bool, error) {
	wsID = normWS(wsID)
	var fetchLimit *int64
	if limit > 0 {
		v := int64(limit) + 1
		fetchLimit = &v
	}

	var (
		rows pgx.Rows
		err  error
	)
	if beforeSeq > 0 {
		rows, err = s.pool.Query(ctx, `
			SELECT `+eventSelectCols+`
			FROM room_events
			WHERE workspace_id = $1 AND room_id = $2 AND seq < $3
			ORDER BY seq DESC
			LIMIT $4
		`, wsID, roomID, beforeSeq, fetchLimit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT `+eventSelectCols+`
			FROM room_events
			WHERE workspace_id = $1 AND room_id = $2
			ORDER BY seq DESC
			LIMIT $3
		`, wsID, roomID, fetchLimit)
	}
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	out := make([]domain.RoomEvent, 0)
	for rows.Next() {
		ev, err := scanRoomEvent(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	hasMore := false
	if limit > 0 && len(out) > limit {
		hasMore = true
		out = out[:limit]
	}
	slices.Reverse(out)
	return out, hasMore, nil
}

func (s *Store) ListUserPts(ctx context.Context, userID string, afterPts int64, limit int) ([]domain.UserPtsEntry, int64, bool, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT user_id, pts, workspace_id, room_id, last_visible_seq, last_seq, updated_at_ms
		FROM user_pts
		WHERE user_id = $1 AND pts > $2
		ORDER BY pts ASC
		LIMIT $3
	`, userID, afterPts, limit+1)
	if err != nil {
		return nil, afterPts, false, err
	}
	defer rows.Close()

	entries := make([]domain.UserPtsEntry, 0, min(limit, 16))
	hasMore := false
	for rows.Next() {
		var e domain.UserPtsEntry
		if err := rows.Scan(
			&e.UserID,
			&e.Pts,
			&e.WorkspaceID,
			&e.RoomID,
			&e.LastVisibleSeq,
			&e.LastSeq,
			&e.UpdatedAtMs,
		); err != nil {
			return nil, afterPts, false, err
		}
		if len(entries) == limit {
			hasMore = true
			break
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, afterPts, false, err
	}

	nextPts := afterPts
	if len(entries) > 0 {
		nextPts = entries[len(entries)-1].Pts
	}
	return entries, nextPts, hasMore, nil
}
