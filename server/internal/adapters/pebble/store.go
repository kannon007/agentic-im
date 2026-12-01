package pebble

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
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

func (s *Store) AdvanceReadWatermark(_ context.Context, wsID, roomID, userID string, readVisibleSeq int64) error {
	wsID = normWS(wsID)
	key := wmKey(wsID, roomID, userID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	var cur domain.ReadWatermark
	ok, err := s.getJSON(key, &cur)
	if err != nil {
		return err
	}
	if ok && readVisibleSeq <= cur.ReadVisibleSeq {
		return nil
	}
	wm := domain.ReadWatermark{
		WorkspaceID:    wsID,
		RoomID:         roomID,
		UserID:         userID,
		ReadVisibleSeq: readVisibleSeq,
		UpdatedAtMs:    time.Now().UnixMilli(),
	}
	raw, err := json.Marshal(wm)
	if err != nil {
		return err
	}
	return s.db.Set(key, raw, pebble.Sync)
}

func (s *Store) GetReadWatermark(_ context.Context, wsID, roomID, userID string) (domain.ReadWatermark, bool, error) {
	var wm domain.ReadWatermark
	ok, err := s.getJSON(wmKey(wsID, roomID, userID), &wm)
	return wm, ok, err
}

func (s *Store) SaveBot(_ context.Context, bot domain.BotAccount) error {
	raw, err := json.Marshal(bot)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.BotAccount
	if ok, err := s.getJSON(botKey(bot.BotID), &prev); err != nil {
		return err
	} else if ok && prev.BotKeyHash != "" && prev.BotKeyHash != bot.BotKeyHash {
		if err := batch.Delete(botHashKey(prev.BotKeyHash), pebble.Sync); err != nil {
			return err
		}
	}
	if err := batch.Set(botKey(bot.BotID), raw, pebble.Sync); err != nil {
		return err
	}
	if bot.BotKeyHash != "" {
		if err := batch.Set(botHashKey(bot.BotKeyHash), []byte(bot.BotID), pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetBot(_ context.Context, botID string) (domain.BotAccount, bool, error) {
	var bot domain.BotAccount
	ok, err := s.getJSON(botKey(botID), &bot)
	return bot, ok, err
}

func (s *Store) GetBotByKeyHash(_ context.Context, keyHash string) (domain.BotAccount, bool, error) {
	if keyHash == "" {
		return domain.BotAccount{}, false, nil
	}
	val, closer, err := s.db.Get(botHashKey(keyHash))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.BotAccount{}, false, nil
		}
		return domain.BotAccount{}, false, err
	}
	botID := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.BotAccount{}, false, err
	}
	return s.GetBot(context.Background(), botID)
}

func (s *Store) ListBotsByOwner(_ context.Context, ownerUserID string) ([]domain.BotAccount, error) {
	prefix := []byte("bot/")
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.BotAccount, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var bot domain.BotAccount
		if err := json.Unmarshal(iter.Value(), &bot); err != nil {
			return nil, err
		}
		if bot.OwnerUserID == ownerUserID {
			out = append(out, bot)
		}
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BotID < out[j].BotID })
	return out, nil
}

func (s *Store) DeleteBot(_ context.Context, botID string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.BotAccount
	if ok, err := s.getJSON(botKey(botID), &prev); err != nil {
		return err
	} else if ok && prev.BotKeyHash != "" {
		if err := batch.Delete(botHashKey(prev.BotKeyHash), pebble.Sync); err != nil {
			return err
		}
	}
	if err := batch.Delete(botKey(botID), pebble.Sync); err != nil {
		return err
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetBotAckSeq(_ context.Context, wsID, roomID, botID string) (int64, error) {
	var ack int64
	ok, err := s.getJSON(botAckKey(wsID, roomID, botID), &ack)
	if err != nil || !ok {
		return 0, err
	}
	return ack, nil
}

func (s *Store) SetBotAckSeq(_ context.Context, wsID, roomID, botID string, seq int64) error {
	key := botAckKey(wsID, roomID, botID)
	s.wmu.Lock()
	defer s.wmu.Unlock()

	var cur int64
	ok, err := s.getJSON(key, &cur)
	if err != nil {
		return err
	}
	if ok && seq <= cur {
		return nil
	}
	raw, err := json.Marshal(seq)
	if err != nil {
		return err
	}
	return s.db.Set(key, raw, pebble.Sync)
}

func (s *Store) SaveDelegation(_ context.Context, d domain.UserDelegation) error {
	if err := domain.ValidateDelegationScopes(d.Scopes); err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	dk := delegKey(d.UserID, d.AgentID)
	var prev domain.UserDelegation
	if ok, err := s.getJSON(dk, &prev); err != nil {
		return err
	} else if ok && prev.DelegationKeyHash != "" && prev.DelegationKeyHash != d.DelegationKeyHash {
		if err := batch.Delete(delegHashKey(prev.DelegationKeyHash), pebble.Sync); err != nil {
			return err
		}
	}
	if err := batch.Set(dk, raw, pebble.Sync); err != nil {
		return err
	}
	if d.DelegationKeyHash != "" {
		ref := []byte(d.UserID + "::" + d.AgentID)
		if err := batch.Set(delegHashKey(d.DelegationKeyHash), ref, pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetDelegation(_ context.Context, userID, agentID string) (domain.UserDelegation, bool, error) {
	var d domain.UserDelegation
	ok, err := s.getJSON(delegKey(userID, agentID), &d)
	return d, ok, err
}

func (s *Store) GetDelegationByKeyHash(_ context.Context, keyHash string) (domain.UserDelegation, bool, error) {
	if keyHash == "" {
		return domain.UserDelegation{}, false, nil
	}
	val, closer, err := s.db.Get(delegHashKey(keyHash))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.UserDelegation{}, false, nil
		}
		return domain.UserDelegation{}, false, err
	}
	ref := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.UserDelegation{}, false, err
	}
	parts := strings.SplitN(ref, "::", 2)
	if len(parts) != 2 {
		return domain.UserDelegation{}, false, nil
	}
	return s.GetDelegation(context.Background(), parts[0], parts[1])
}

func (s *Store) ListDelegationsByUser(_ context.Context, userID string) ([]domain.UserDelegation, error) {
	prefix := delegPrefix(userID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.UserDelegation, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var d domain.UserDelegation
		if err := json.Unmarshal(iter.Value(), &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AgentID < out[j].AgentID })
	return out, nil
}

func (s *Store) SaveAppSnapshot(_ context.Context, wsID, roomID string, spec domain.AppSpec) error {
	raw, err := json.Marshal(spec)
	if err != nil {
		return err
	}
	prefix := appSnapPrefix(wsID, roomID, spec.AppID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return err
	}
	var nextIdx int64 = 1
	if iter.Last() {
		keyStr := string(iter.Key())
		if idx := strings.LastIndexByte(keyStr, '/'); idx >= 0 {
			if n, parseErr := strconv.ParseInt(keyStr[idx+1:], 10, 64); parseErr == nil {
				nextIdx = n + 1
			}
		}
	}
	if err := iter.Error(); err != nil {
		_ = iter.Close()
		return err
	}
	_ = iter.Close()

	return s.db.Set(appSnapKey(wsID, roomID, spec.AppID, nextIdx), raw, pebble.Sync)
}

func (s *Store) PopAppSnapshot(_ context.Context, wsID, roomID, appID string) (domain.AppSpec, bool, error) {
	prefix := appSnapPrefix(wsID, roomID, appID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return domain.AppSpec{}, false, err
	}
	if !iter.Last() {
		err := iter.Error()
		_ = iter.Close()
		return domain.AppSpec{}, false, err
	}
	key := append([]byte(nil), iter.Key()...)
	raw := append([]byte(nil), iter.Value()...)
	if err := iter.Error(); err != nil {
		_ = iter.Close()
		return domain.AppSpec{}, false, err
	}
	_ = iter.Close()

	var spec domain.AppSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return domain.AppSpec{}, false, err
	}
	if err := s.db.Delete(key, pebble.Sync); err != nil {
		return domain.AppSpec{}, false, err
	}
	return spec, true, nil
}

func (s *Store) SaveUser(_ context.Context, u domain.UserAccount) error {
	if u.UserID == "" {
		return fmt.Errorf("user_id is required")
	}
	uname := strings.ToLower(strings.TrimSpace(u.Username))
	u.Username = uname

	raw, err := json.Marshal(u)
	if err != nil {
		return err
	}

	s.wmu.Lock()
	defer s.wmu.Unlock()

	if uname != "" {
		val, closer, err := s.db.Get(usernameKey(uname))
		if err == nil {
			existingID := string(append([]byte(nil), val...))
			if cerr := closer.Close(); cerr != nil {
				return cerr
			}
			if existingID != u.UserID {
				return domain.ErrUserExists
			}
		} else if !errors.Is(err, pebble.ErrNotFound) {
			return err
		}
	}

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.UserAccount
	if ok, err := s.getJSON(userKey(u.UserID), &prev); err != nil {
		return err
	} else if ok {
		prevName := strings.ToLower(strings.TrimSpace(prev.Username))
		if prevName != "" && prevName != uname {
			if err := batch.Delete(usernameKey(prevName), pebble.Sync); err != nil {
				return err
			}
		}
	}
	if err := batch.Set(userKey(u.UserID), raw, pebble.Sync); err != nil {
		return err
	}
	if uname != "" {
		if err := batch.Set(usernameKey(uname), []byte(u.UserID), pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetUser(_ context.Context, userID string) (domain.UserAccount, bool, error) {
	var u domain.UserAccount
	ok, err := s.getJSON(userKey(userID), &u)
	return u, ok, err
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (domain.UserAccount, bool, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" {
		return domain.UserAccount{}, false, nil
	}
	val, closer, err := s.db.Get(usernameKey(uname))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.UserAccount{}, false, nil
		}
		return domain.UserAccount{}, false, err
	}
	userID := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.UserAccount{}, false, err
	}
	return s.GetUser(ctx, userID)
}

func (s *Store) ListUsers(_ context.Context) ([]domain.UserAccount, error) {
	prefix := []byte("user/")
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.UserAccount, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var u domain.UserAccount
		if err := json.Unmarshal(iter.Value(), &u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

func (s *Store) SaveRefreshSession(_ context.Context, sess domain.RefreshSession) error {
	if sess.SessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	raw, err := json.Marshal(sess)
	if err != nil {
		return err
	}

	s.wmu.Lock()
	defer s.wmu.Unlock()

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	var prev domain.RefreshSession
	if ok, err := s.getJSON(rsesKey(sess.SessionID), &prev); err != nil {
		return err
	} else if ok {
		if prev.TokenHash != "" && prev.TokenHash != sess.TokenHash {
			if err := batch.Delete(rsesHashKey(prev.TokenHash), pebble.Sync); err != nil {
				return err
			}
		}
		if prev.UserID != "" && prev.UserID != sess.UserID {
			if err := batch.Delete(rsesUserKey(prev.UserID, sess.SessionID), pebble.Sync); err != nil {
				return err
			}
		}
	}

	if err := batch.Set(rsesKey(sess.SessionID), raw, pebble.Sync); err != nil {
		return err
	}
	if sess.TokenHash != "" {
		if err := batch.Set(rsesHashKey(sess.TokenHash), []byte(sess.SessionID), pebble.Sync); err != nil {
			return err
		}
	}
	if sess.UserID != "" {
		if err := batch.Set(rsesUserKey(sess.UserID, sess.SessionID), []byte(sess.SessionID), pebble.Sync); err != nil {
			return err
		}
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) GetRefreshSessionByHash(_ context.Context, tokenHash string) (domain.RefreshSession, bool, error) {
	if tokenHash == "" {
		return domain.RefreshSession{}, false, nil
	}
	val, closer, err := s.db.Get(rsesHashKey(tokenHash))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return domain.RefreshSession{}, false, nil
		}
		return domain.RefreshSession{}, false, err
	}
	sessionID := string(append([]byte(nil), val...))
	if err := closer.Close(); err != nil {
		return domain.RefreshSession{}, false, err
	}
	var sess domain.RefreshSession
	ok, err := s.getJSON(rsesKey(sessionID), &sess)
	return sess, ok, err
}

func (s *Store) RevokeRefreshSession(_ context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()

	var sess domain.RefreshSession
	ok, err := s.getJSON(rsesKey(sessionID), &sess)
	if err != nil || !ok || sess.Revoked {
		return err
	}
	sess.Revoked = true
	raw, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.db.Set(rsesKey(sessionID), raw, pebble.Sync)
}

func (s *Store) RevokeAllUserRefreshSessions(_ context.Context, userID string) error {
	if userID == "" {
		return nil
	}
	prefix := rsesUserPrefix(userID)

	s.wmu.Lock()
	defer s.wmu.Unlock()

	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return err
	}
	var sessionIDs []string
	for iter.First(); iter.Valid(); iter.Next() {
		sessionIDs = append(sessionIDs, string(append([]byte(nil), iter.Value()...)))
	}
	if err := iter.Error(); err != nil {
		_ = iter.Close()
		return err
	}
	if err := iter.Close(); err != nil {
		return err
	}
	if len(sessionIDs) == 0 {
		return nil
	}

	batch := s.db.NewBatch()
	defer func() { _ = batch.Close() }()

	changed := false
	for _, sid := range sessionIDs {
		var sess domain.RefreshSession
		ok, err := s.getJSON(rsesKey(sid), &sess)
		if err != nil {
			return err
		}
		if !ok || sess.Revoked {
			continue
		}
		sess.Revoked = true
		raw, err := json.Marshal(sess)
		if err != nil {
			return err
		}
		if err := batch.Set(rsesKey(sid), raw, pebble.Sync); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	return batch.Commit(pebble.Sync)
}

func (s *Store) SearchUsers(ctx context.Context, query string, limit int) ([]domain.UserAccount, error) {
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]domain.UserAccount, 0)
	for _, u := range users {
		if q == "" ||
			strings.Contains(strings.ToLower(u.UserID), q) ||
			strings.Contains(strings.ToLower(u.Username), q) ||
			strings.Contains(strings.ToLower(u.DisplayName), q) {
			out = append(out, u)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *Store) SaveFriendRequest(_ context.Context, req domain.FriendRequest) error {
	if req.RequestID == "" {
		return fmt.Errorf("request_id is required")
	}
	req.WorkspaceID = normWS(req.WorkspaceID)
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.db.Set(friendReqKey(req.WorkspaceID, req.RequestID), raw, pebble.Sync)
}

func (s *Store) GetFriendRequest(_ context.Context, wsID, requestID string) (domain.FriendRequest, bool, error) {
	var req domain.FriendRequest
	ok, err := s.getJSON(friendReqKey(wsID, requestID), &req)
	return req, ok, err
}

func (s *Store) ListFriendRequestsForUser(_ context.Context, wsID, userID string) ([]domain.FriendRequest, error) {
	prefix := friendReqPrefix(wsID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.FriendRequest, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var req domain.FriendRequest
		if err := json.Unmarshal(iter.Value(), &req); err != nil {
			return nil, err
		}
		if req.FromUserID == userID || req.ToUserID == userID {
			out = append(out, req)
		}
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAtMs != out[j].CreatedAtMs {
			return out[i].CreatedAtMs > out[j].CreatedAtMs
		}
		return out[i].RequestID < out[j].RequestID
	})
	return out, nil
}

func (s *Store) SaveContactRelation(_ context.Context, rel domain.ContactRelation) error {
	if rel.OwnerUserID == "" || rel.TargetUserID == "" {
		return fmt.Errorf("owner_user_id and target_user_id are required")
	}
	rel.WorkspaceID = normWS(rel.WorkspaceID)
	raw, err := json.Marshal(rel)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.db.Set(contactRelKey(rel.WorkspaceID, rel.OwnerUserID, rel.TargetUserID), raw, pebble.Sync)
}

func (s *Store) GetContactRelation(_ context.Context, wsID, ownerUserID, targetUserID string) (domain.ContactRelation, bool, error) {
	var rel domain.ContactRelation
	ok, err := s.getJSON(contactRelKey(wsID, ownerUserID, targetUserID), &rel)
	return rel, ok, err
}

func (s *Store) ListContactRelations(_ context.Context, wsID, ownerUserID string) ([]domain.ContactRelation, error) {
	prefix := contactRelPrefix(wsID, ownerUserID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.ContactRelation, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var rel domain.ContactRelation
		if err := json.Unmarshal(iter.Value(), &rel); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TargetUserID < out[j].TargetUserID })
	return out, nil
}

func (s *Store) SaveRoomPreference(_ context.Context, pref domain.RoomPreference) error {
	if pref.UserID == "" || pref.RoomID == "" {
		return fmt.Errorf("user_id and room_id are required")
	}
	pref.WorkspaceID = normWS(pref.WorkspaceID)
	raw, err := json.Marshal(pref)
	if err != nil {
		return err
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.db.Set(roomPrefKey(pref.WorkspaceID, pref.UserID, pref.RoomID), raw, pebble.Sync)
}

func (s *Store) GetRoomPreference(_ context.Context, wsID, userID, roomID string) (domain.RoomPreference, bool, error) {
	var pref domain.RoomPreference
	ok, err := s.getJSON(roomPrefKey(wsID, userID, roomID), &pref)
	return pref, ok, err
}

func (s *Store) ListRoomPreferences(_ context.Context, wsID, userID string) ([]domain.RoomPreference, error) {
	prefix := roomPrefPrefix(wsID, userID)
	iter, err := s.db.NewIter(&pebble.IterOptions{
		LowerBound: prefix,
		UpperBound: keyUpperBound(prefix),
	})
	if err != nil {
		return nil, err
	}
	defer func() { _ = iter.Close() }()

	out := make([]domain.RoomPreference, 0)
	for iter.First(); iter.Valid(); iter.Next() {
		var pref domain.RoomPreference
		if err := json.Unmarshal(iter.Value(), &pref); err != nil {
			return nil, err
		}
		out = append(out, pref)
	}
	if err := iter.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RoomID < out[j].RoomID })
	return out, nil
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
