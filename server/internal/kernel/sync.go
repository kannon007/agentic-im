package kernel

import (
	"context"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

type RoomUnreadSummary struct {
	Room        domain.Room `json:"room"`
	UnreadCount int64       `json:"unread_count"`
	ReadSeq     int64       `json:"read_visible_seq"`
}

type MeSyncResponse struct {
	Entries []domain.UserPtsEntry `json:"entries"`
	Rooms   []RoomUnreadSummary   `json:"rooms"`
	NextPts int64                 `json:"next_pts"`
	HasMore bool                  `json:"has_more"`
}

// MeSync returns incremental user_pts entries plus room unread counts computed from
// max(0, room.last_visible_seq - member.read_visible_seq).
func (k *Kernel) MeSync(ctx context.Context, wsID, userID string, afterPts int64, limit int) (MeSyncResponse, error) {
	wsID = normWS(wsID)
	if limit <= 0 {
		limit = 100
	}
	entries, nextPts, hasMore, err := k.drivers.Store.ListUserPts(ctx, userID, afterPts, limit)
	if err != nil {
		return MeSyncResponse{}, err
	}
	allRooms, err := k.drivers.Store.ListRooms(ctx, wsID)
	if err != nil {
		return MeSyncResponse{}, err
	}
	summaries := make([]RoomUnreadSummary, 0)
	for _, r := range allRooms {
		if _, ok := findMember(r, userID); !ok {
			continue
		}
		wm, ok, err := k.drivers.Store.GetReadWatermark(ctx, wsID, r.RoomID, userID)
		if err != nil {
			return MeSyncResponse{}, err
		}
		var readSeq int64
		if ok {
			readSeq = wm.ReadVisibleSeq
		}
		unread := r.LastVisibleSeq - readSeq
		if unread < 0 {
			unread = 0
		}
		summaries = append(summaries, RoomUnreadSummary{
			Room:        sanitizeOutboundRoom(r),
			UnreadCount: unread,
			ReadSeq:     readSeq,
		})
	}
	return MeSyncResponse{
		Entries: entries,
		Rooms:   summaries,
		NextPts: nextPts,
		HasMore: hasMore,
	}, nil
}

// ListUserRoomsWithUnread returns all rooms in wsID where userID is a member along with unread counts.
func (k *Kernel) ListUserRoomsWithUnread(ctx context.Context, wsID, userID string) ([]RoomUnreadSummary, error) {
	wsID = normWS(wsID)
	allRooms, err := k.drivers.Store.ListRooms(ctx, wsID)
	if err != nil {
		return nil, err
	}
	out := make([]RoomUnreadSummary, 0)
	for _, r := range allRooms {
		if _, ok := findMember(r, userID); !ok {
			continue
		}
		var readSeq int64
		if wm, ok, err := k.drivers.Store.GetReadWatermark(ctx, wsID, r.RoomID, userID); err == nil && ok {
			readSeq = wm.ReadVisibleSeq
		}
		unread := r.LastVisibleSeq - readSeq
		if unread < 0 {
			unread = 0
		}
		out = append(out, RoomUnreadSummary{
			Room:        sanitizeOutboundRoom(r),
			UnreadCount: unread,
			ReadSeq:     readSeq,
		})
	}
	return out, nil
}

// MarkRoomRead monotonically advances the user's read_visible_seq watermark.
func (k *Kernel) MarkRoomRead(ctx context.Context, wsID, roomID, userID string, readVisibleSeq int64) (domain.ReadWatermark, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	k.locks.RUnlock(wsID, roomID)
	if err != nil {
		return domain.ReadWatermark{}, err
	}
	if !ok {
		return domain.ReadWatermark{}, domain.ErrRoomNotFound
	}
	if _, isMember := findMember(r, userID); !isMember {
		return domain.ReadWatermark{}, domain.ErrNotRoomMember
	}
	if readVisibleSeq <= 0 || readVisibleSeq > r.LastVisibleSeq {
		readVisibleSeq = r.LastVisibleSeq
	}
	if err := k.drivers.Store.AdvanceReadWatermark(ctx, wsID, roomID, userID, readVisibleSeq); err != nil {
		return domain.ReadWatermark{}, err
	}
	wm, _, err := k.drivers.Store.GetReadWatermark(ctx, wsID, roomID, userID)
	return wm, err
}
