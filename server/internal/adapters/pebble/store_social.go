package pebble

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/cockroachdb/pebble"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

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
