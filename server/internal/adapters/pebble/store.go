package pebble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cockroachdb/pebble"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

type Store struct {
	wmu sync.Mutex
	db  *pebble.DB
}

var _ ports.EventStore = (*Store)(nil)

func Open(dir string) (*Store, error) {
	if dir == "" {
		dir = "./data/pebble"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	db, err := pebble.Open(dir, &pebble.Options{})
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func normWS(wsID string) string {
	if wsID == "" {
		return "ws_default"
	}
	return wsID
}

func roomKey(wsID, roomID string) []byte {
	return []byte(fmt.Sprintf("room/%s/%s", normWS(wsID), roomID))
}

func roomPrefix(wsID string) []byte {
	return []byte(fmt.Sprintf("room/%s/", normWS(wsID)))
}

func msgKey(wsID, roomID string, seq int64) []byte {
	return []byte(fmt.Sprintf("msg/%s/%s/%016d", normWS(wsID), roomID, seq))
}

func msgPrefix(wsID, roomID string) []byte {
	return []byte(fmt.Sprintf("msg/%s/%s/", normWS(wsID), roomID))
}

func idemKey(wsID, roomID, actorID, clientMsgID string) []byte {
	return []byte(fmt.Sprintf("idem/%s/%s/%s/%s", normWS(wsID), roomID, actorID, clientMsgID))
}

func ptsKey(userID string, pts int64) []byte {
	return []byte(fmt.Sprintf("pts/%s/%016d", userID, pts))
}

func ptsPrefix(userID string) []byte {
	return []byte(fmt.Sprintf("pts/%s/", userID))
}

func wmKey(wsID, roomID, userID string) []byte {
	return []byte(fmt.Sprintf("wm/%s/%s/%s", normWS(wsID), roomID, userID))
}

func botKey(botID string) []byte {
	return []byte(fmt.Sprintf("bot/%s", botID))
}

func botHashKey(hash string) []byte {
	return []byte(fmt.Sprintf("bothash/%s", hash))
}

func botAckKey(wsID, roomID, botID string) []byte {
	return []byte(fmt.Sprintf("botack/%s/%s/%s", normWS(wsID), roomID, botID))
}

func delegKey(userID, agentID string) []byte {
	return []byte(fmt.Sprintf("deleg/%s/%s", userID, agentID))
}

func delegPrefix(userID string) []byte {
	return []byte(fmt.Sprintf("deleg/%s/", userID))
}

func delegHashKey(hash string) []byte {
	return []byte(fmt.Sprintf("deleghash/%s", hash))
}

func appSnapPrefix(wsID, roomID, appID string) []byte {
	return []byte(fmt.Sprintf("appsnap/%s/%s/%s/", normWS(wsID), roomID, appID))
}

func appSnapKey(wsID, roomID, appID string, idx int64) []byte {
	return []byte(fmt.Sprintf("appsnap/%s/%s/%s/%016d", normWS(wsID), roomID, appID, idx))
}

func userKey(userID string) []byte {
	return []byte(fmt.Sprintf("user/%s", userID))
}

func usernameKey(username string) []byte {
	return []byte(fmt.Sprintf("username/%s", username))
}

func rsesKey(sessionID string) []byte {
	return []byte(fmt.Sprintf("rses/%s", sessionID))
}

func rsesHashKey(tokenHash string) []byte {
	return []byte(fmt.Sprintf("rseshash/%s", tokenHash))
}

func rsesUserKey(userID, sessionID string) []byte {
	return []byte(fmt.Sprintf("rsesuser/%s/%s", userID, sessionID))
}

func rsesUserPrefix(userID string) []byte {
	return []byte(fmt.Sprintf("rsesuser/%s/", userID))
}

func friendReqKey(wsID, requestID string) []byte {
	return []byte(fmt.Sprintf("freq/%s/%s", normWS(wsID), requestID))
}

func friendReqPrefix(wsID string) []byte {
	return []byte(fmt.Sprintf("freq/%s/", normWS(wsID)))
}

func contactRelKey(wsID, ownerUserID, targetUserID string) []byte {
	return []byte(fmt.Sprintf("crel/%s/%s/%s", normWS(wsID), ownerUserID, targetUserID))
}

func contactRelPrefix(wsID, ownerUserID string) []byte {
	return []byte(fmt.Sprintf("crel/%s/%s/", normWS(wsID), ownerUserID))
}

func roomPrefKey(wsID, userID, roomID string) []byte {
	return []byte(fmt.Sprintf("rpref/%s/%s/%s", normWS(wsID), userID, roomID))
}

func roomPrefPrefix(wsID, userID string) []byte {
	return []byte(fmt.Sprintf("rpref/%s/%s/", normWS(wsID), userID))
}

func keyUpperBound(prefix []byte) []byte {
	end := make([]byte, len(prefix))
	copy(end, prefix)
	for i := len(end) - 1; i >= 0; i-- {
		end[i]++
		if end[i] != 0 {
			return end[:i+1]
		}
	}
	return nil
}

func (s *Store) getJSON(key []byte, dst any) (bool, error) {
	val, closer, err := s.db.Get(key)
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	raw := append([]byte(nil), val...)
	if err := closer.Close(); err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) SaveRoom(_ context.Context, room domain.Room) error {
	room.WorkspaceID = normWS(room.WorkspaceID)
	room.RoomID = strings.TrimSpace(room.RoomID)
	if room.RoomID == "" {
		return errors.New("room_id is required")
	}
	if room.Apps == nil {
		room.Apps = make(map[string]domain.AppSpec)
	}
	if room.AppEntities == nil {
		room.AppEntities = make(map[string][]domain.AppEntity)
	}
	raw, err := json.Marshal(room)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.db.Set(roomKey(room.WorkspaceID, room.RoomID), raw, pebble.Sync)
}

func (s *Store) GetRoom(_ context.Context, wsID, roomID string) (domain.Room, bool, error) {
	var room domain.Room
	ok, err := s.getJSON(roomKey(wsID, roomID), &room)
	if err != nil || !ok {
		return domain.Room{}, ok, err
	}
	if room.Apps == nil {
		room.Apps = make(map[string]domain.AppSpec)
	}
	if room.AppEntities == nil {
		room.AppEntities = make(map[string][]domain.AppEntity)
	}
	return room, true, nil
}

func (s *Store) ListRooms(_ context.Context, wsID string) ([]domain.Room, error) {
	prefix := roomPrefix(wsID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.Room, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var r domain.Room
		if err := json.Unmarshal(iter.Value(), &r); err != nil {
			return nil, err
		}
		if r.Apps == nil {
			r.Apps = make(map[string]domain.AppSpec)
		}
		if r.AppEntities == nil {
			r.AppEntities = make(map[string][]domain.AppEntity)
		}
		out = append(out, r)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RoomID < out[j].RoomID })
	return out, nil
}

func (s *Store) lastUserPtsLocked(userID string) (int64, error) {
	prefix := ptsPrefix(userID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return 0, err
	}
	defer func() { _ = iter.Close() }()
	if !iter.Last() {
		return 0, iter.Error()
	}
	var last domain.UserPtsEntry
	if err := json.Unmarshal(iter.Value(), &last); err != nil {
		return 0, err
	}
	return last.Pts, iter.Error()
}

func (s *Store) AppendEvent(_ context.Context, ev domain.RoomEvent, visible bool) (domain.RoomEvent, bool, error) {
	ev.WorkspaceID = normWS(ev.WorkspaceID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	if ev.ClientMsgID != "" {
		var existing domain.RoomEvent
		ok, err := s.getJSON(idemKey(ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID), &existing)
		if err != nil {
			return domain.RoomEvent{}, false, err
		}
		if ok {
			return existing, true, nil
		}
	}

	var room domain.Room
	ok, err := s.getJSON(roomKey(ev.WorkspaceID, ev.RoomID), &room)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if !ok {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}

	room.LastSeq++
	ev.Seq = room.LastSeq
	if ev.EventID == "" {
		ev.EventID = fmt.Sprintf("%s-%d", room.RoomID, ev.Seq)
	}
	if ev.CreatedAtMs == 0 {
		ev.CreatedAtMs = time.Now().UnixMilli()
	}
	if visible {
		room.LastVisibleSeq = ev.Seq
	}

	roomRaw, err := json.Marshal(room)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	evRaw, err := json.Marshal(ev)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	if err := batch.Set(roomKey(room.WorkspaceID, room.RoomID), roomRaw, pebble.Sync); err != nil {
		return domain.RoomEvent{}, false, err
	}
	if err := batch.Set(msgKey(room.WorkspaceID, room.RoomID, ev.Seq), evRaw, pebble.Sync); err != nil {
		return domain.RoomEvent{}, false, err
	}
	if ev.ClientMsgID != "" {
		if err := batch.Set(idemKey(room.WorkspaceID, room.RoomID, ev.ActorID, ev.ClientMsgID), evRaw, pebble.Sync); err != nil {
			return domain.RoomEvent{}, false, err
		}
	}

	if visible {
		seen := make(map[string]struct{}, len(room.Members))
		for _, m := range room.Members {
			if m.ID == "" || m.Kind != domain.ActorHuman {
				continue
			}
			if _, dup := seen[m.ID]; dup {
				continue
			}
			seen[m.ID] = struct{}{}
			lastPts, err := s.lastUserPtsLocked(m.ID)
			if err != nil {
				return domain.RoomEvent{}, false, err
			}
			entry := domain.UserPtsEntry{
				UserID:         m.ID,
				Pts:            lastPts + 1,
				WorkspaceID:    room.WorkspaceID,
				RoomID:         room.RoomID,
				LastVisibleSeq: room.LastVisibleSeq,
				LastSeq:        room.LastSeq,
				UpdatedAtMs:    ev.CreatedAtMs,
			}
			entryRaw, err := json.Marshal(entry)
			if err != nil {
				return domain.RoomEvent{}, false, err
			}
			if err := batch.Set(ptsKey(m.ID, entry.Pts), entryRaw, pebble.Sync); err != nil {
				return domain.RoomEvent{}, false, err
			}
		}
	}

	if err := batch.Commit(pebble.Sync); err != nil {
		return domain.RoomEvent{}, false, err
	}
	return ev, false, nil
}

func (s *Store) LoadEvents(_ context.Context, wsID, roomID string, afterSeq int64, limit int) ([]domain.RoomEvent, error) {
	prefix := msgPrefix(wsID, roomID)
	startSeq := afterSeq + 1
	if startSeq < 0 {
		startSeq = 0
	}
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: msgKey(wsID, roomID, startSeq),
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.RoomEvent, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var ev domain.RoomEvent
		if err := json.Unmarshal(iter.Value(), &ev); err != nil {
			return nil, err
		}
		out = append(out, ev)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) LoadEventsBefore(_ context.Context, wsID, roomID string, beforeSeq int64, limit int) ([]domain.RoomEvent, bool, error) {
	prefix := msgPrefix(wsID, roomID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = iter.Close() }()

	var valid bool
	if beforeSeq <= 0 {
		valid = iter.Last()
	} else {
		valid = iter.SeekLT(msgKey(wsID, roomID, beforeSeq))
	}

	rev := make([]domain.RoomEvent, 0)
	for valid && (limit <= 0 || len(rev) < limit) {
		var ev domain.RoomEvent
		if err := json.Unmarshal(iter.Value(), &ev); err != nil {
			return nil, false, err
		}
		rev = append(rev, ev)
		valid = iter.Prev()
	}
	if err := iter.Error(); err != nil {
		return nil, false, err
	}
	hasMore := valid

	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, hasMore, nil
}

func (s *Store) ListUserPts(_ context.Context, userID string, afterPts int64, limit int) ([]domain.UserPtsEntry, int64, bool, error) {
	if limit <= 0 {
		limit = 100
	}
	startPts := afterPts + 1
	if startPts < 0 {
		startPts = 0
	}
	prefix := ptsPrefix(userID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: ptsKey(userID, startPts),
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, afterPts, false, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.UserPtsEntry, 0, limit)
	hasMore := false
	for iter.First(); iter.Valid(); iter.Next() {
		if len(out) == limit {
			hasMore = true
			break
		}
		var entry domain.UserPtsEntry
		if err := json.Unmarshal(iter.Value(), &entry); err != nil {
			return nil, afterPts, false, err
		}
		out = append(out, entry)
	}
	if err := iter.Error(); err != nil {
		return nil, afterPts, false, err
	}
	nextPts := afterPts
	if len(out) > 0 {
		nextPts = out[len(out)-1].Pts
	}
	return out, nextPts, hasMore, nil
}

func (s *Store) GetRoomByInviteCode(_ context.Context, wsID, inviteCode string) (domain.Room, bool, error) {
	code := strings.TrimSpace(inviteCode)
	if code == "" {
		return domain.Room{}, false, nil
	}
	prefix := roomPrefix(wsID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return domain.Room{}, false, err
	}
	defer func() { _ = iter.Close() }()

	for iter.First(); iter.Valid(); iter.Next() {
		var r domain.Room
		if err := json.Unmarshal(iter.Value(), &r); err != nil {
			return domain.Room{}, false, err
		}
		if !r.Dissolved && r.InviteCode != "" && strings.EqualFold(r.InviteCode, code) {
			if r.Apps == nil {
				r.Apps = make(map[string]domain.AppSpec)
			}
			if r.AppEntities == nil {
				r.AppEntities = make(map[string][]domain.AppEntity)
			}
			return r, true, nil
		}
	}
	return domain.Room{}, false, iter.Error()
}
