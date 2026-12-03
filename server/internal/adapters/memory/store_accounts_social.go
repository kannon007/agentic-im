package memory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (s *Store) AdvanceReadWatermark(_ context.Context, wsID, roomID, userID string, readVisibleSeq int64) error {
	wsID = normWS(wsID)
	key := wmKey(wsID, roomID, userID)
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.watermarks[key]
	if ok && readVisibleSeq <= cur.ReadVisibleSeq {
		return nil
	}
	s.watermarks[key] = domain.ReadWatermark{
		WorkspaceID:    wsID,
		RoomID:         roomID,
		UserID:         userID,
		ReadVisibleSeq: readVisibleSeq,
		UpdatedAtMs:    time.Now().UnixMilli(),
	}
	return nil
}

func (s *Store) GetReadWatermark(_ context.Context, wsID, roomID, userID string) (domain.ReadWatermark, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	wm, ok := s.watermarks[wmKey(wsID, roomID, userID)]
	return wm, ok, nil
}

func (s *Store) SaveBot(_ context.Context, bot domain.BotAccount) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.bots[bot.BotID]; ok && prev.BotKeyHash != "" && prev.BotKeyHash != bot.BotKeyHash {
		delete(s.botByHash, prev.BotKeyHash)
	}
	s.bots[bot.BotID] = bot
	if bot.BotKeyHash != "" {
		s.botByHash[bot.BotKeyHash] = bot.BotID
	}
	return nil
}

func (s *Store) GetBot(_ context.Context, botID string) (domain.BotAccount, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	b, ok := s.bots[botID]
	return b, ok, nil
}

func (s *Store) GetBotByKeyHash(_ context.Context, keyHash string) (domain.BotAccount, bool, error) {
	if keyHash == "" {
		return domain.BotAccount{}, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	botID, ok := s.botByHash[keyHash]
	if !ok {
		return domain.BotAccount{}, false, nil
	}
	b, ok := s.bots[botID]
	return b, ok, nil
}

func (s *Store) ListBotsByOwner(_ context.Context, ownerUserID string) ([]domain.BotAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.BotAccount, 0)
	for _, b := range s.bots {
		if b.OwnerUserID == ownerUserID {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BotID < out[j].BotID })
	return out, nil
}

func (s *Store) DeleteBot(_ context.Context, botID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.bots[botID]; ok && prev.BotKeyHash != "" {
		delete(s.botByHash, prev.BotKeyHash)
	}
	delete(s.bots, botID)
	return nil
}

func (s *Store) GetBotAckSeq(_ context.Context, wsID, roomID, botID string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.botAcks[botAckKey(wsID, roomID, botID)], nil
}

func (s *Store) SetBotAckSeq(_ context.Context, wsID, roomID, botID string, seq int64) error {
	key := botAckKey(wsID, roomID, botID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq > s.botAcks[key] {
		s.botAcks[key] = seq
	}
	return nil
}

func cloneDelegation(d domain.UserDelegation) domain.UserDelegation {
	return domain.UserDelegation{
		UserID:            d.UserID,
		AgentID:           d.AgentID,
		DelegationKeyHash: d.DelegationKeyHash,
		Enabled:           d.Enabled,
		Scopes:            append([]string(nil), d.Scopes...),
		AllowedRoomIDs:    append([]string(nil), d.AllowedRoomIDs...),
		CreatedAtMs:       d.CreatedAtMs,
		UpdatedAtMs:       d.UpdatedAtMs,
	}
}

func (s *Store) SaveDelegation(_ context.Context, d domain.UserDelegation) error {
	if err := domain.ValidateDelegationScopes(d.Scopes); err != nil {
		return err
	}
	cp := cloneDelegation(d)
	dk := delegKey(d.UserID, d.AgentID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.deleg[dk]; ok && prev.DelegationKeyHash != "" && prev.DelegationKeyHash != cp.DelegationKeyHash {
		delete(s.delegByHash, prev.DelegationKeyHash)
	}
	s.deleg[dk] = cp
	if cp.DelegationKeyHash != "" {
		s.delegByHash[cp.DelegationKeyHash] = dk
	}
	return nil
}

func (s *Store) GetDelegation(_ context.Context, userID, agentID string) (domain.UserDelegation, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d, ok := s.deleg[delegKey(userID, agentID)]
	if !ok {
		return domain.UserDelegation{}, false, nil
	}
	return cloneDelegation(d), true, nil
}

func (s *Store) GetDelegationByKeyHash(_ context.Context, keyHash string) (domain.UserDelegation, bool, error) {
	if keyHash == "" {
		return domain.UserDelegation{}, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	dk, ok := s.delegByHash[keyHash]
	if !ok {
		return domain.UserDelegation{}, false, nil
	}
	d, ok := s.deleg[dk]
	if !ok {
		return domain.UserDelegation{}, false, nil
	}
	return cloneDelegation(d), true, nil
}

func (s *Store) ListDelegationsByUser(_ context.Context, userID string) ([]domain.UserDelegation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UserDelegation, 0)
	for _, d := range s.deleg {
		if d.UserID == userID {
			out = append(out, cloneDelegation(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AgentID < out[j].AgentID })
	return out, nil
}

func appSnapKey(wsID, roomID, appID string) string {
	return normWS(wsID) + "::" + roomID + "::" + appID
}

func (s *Store) SaveAppSnapshot(_ context.Context, wsID, roomID string, spec domain.AppSpec) error {
	key := appSnapKey(wsID, roomID, spec.AppID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appSnapshots[key] = append(s.appSnapshots[key], cloneAppSpec(spec))
	return nil
}

func (s *Store) PopAppSnapshot(_ context.Context, wsID, roomID, appID string) (domain.AppSpec, bool, error) {
	key := appSnapKey(wsID, roomID, appID)
	s.mu.Lock()
	defer s.mu.Unlock()
	stack := s.appSnapshots[key]
	if len(stack) == 0 {
		return domain.AppSpec{}, false, nil
	}
	top := stack[len(stack)-1]
	s.appSnapshots[key] = stack[:len(stack)-1]
	return cloneAppSpec(top), true, nil
}

func (s *Store) SaveUser(_ context.Context, u domain.UserAccount) error {
	if u.UserID == "" {
		return fmt.Errorf("user_id is required")
	}
	uname := strings.ToLower(strings.TrimSpace(u.Username))
	u.Username = uname

	s.mu.Lock()
	defer s.mu.Unlock()

	if uname != "" {
		if existingID, exists := s.userByName[uname]; exists && existingID != u.UserID {
			return domain.ErrUserExists
		}
	}
	if prev, ok := s.users[u.UserID]; ok {
		prevName := strings.ToLower(strings.TrimSpace(prev.Username))
		if prevName != "" && prevName != uname {
			delete(s.userByName, prevName)
		}
	}
	s.users[u.UserID] = u
	if uname != "" {
		s.userByName[uname] = u.UserID
	}
	return nil
}

func (s *Store) GetUser(_ context.Context, userID string) (domain.UserAccount, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[userID]
	return u, ok, nil
}

func (s *Store) GetUserByUsername(_ context.Context, username string) (domain.UserAccount, bool, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" {
		return domain.UserAccount{}, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	uid, ok := s.userByName[uname]
	if !ok {
		return domain.UserAccount{}, false, nil
	}
	u, ok := s.users[uid]
	return u, ok, nil
}

func (s *Store) ListUsers(_ context.Context) ([]domain.UserAccount, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UserAccount, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

func (s *Store) SearchUsers(_ context.Context, query string, limit int) ([]domain.UserAccount, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.UserAccount, 0)
	for _, u := range s.users {
		if q == "" ||
			strings.Contains(strings.ToLower(u.UserID), q) ||
			strings.Contains(strings.ToLower(u.Username), q) ||
			strings.Contains(strings.ToLower(u.DisplayName), q) {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func friendReqKey(wsID, requestID string) string {
	return normWS(wsID) + "::" + requestID
}

func contactRelKey(wsID, ownerUserID, targetUserID string) string {
	return normWS(wsID) + "::" + ownerUserID + "::" + targetUserID
}

func roomPrefKey(wsID, userID, roomID string) string {
	return normWS(wsID) + "::" + userID + "::" + roomID
}

func (s *Store) SaveFriendRequest(_ context.Context, req domain.FriendRequest) error {
	if req.RequestID == "" {
		return fmt.Errorf("request_id is required")
	}
	req.WorkspaceID = normWS(req.WorkspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.friendRequests[friendReqKey(req.WorkspaceID, req.RequestID)] = req
	return nil
}

func (s *Store) GetFriendRequest(_ context.Context, wsID, requestID string) (domain.FriendRequest, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	req, ok := s.friendRequests[friendReqKey(wsID, requestID)]
	return req, ok, nil
}

func (s *Store) ListFriendRequestsForUser(_ context.Context, wsID, userID string) ([]domain.FriendRequest, error) {
	wsID = normWS(wsID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.FriendRequest, 0)
	for _, req := range s.friendRequests {
		if req.WorkspaceID == wsID && (req.FromUserID == userID || req.ToUserID == userID) {
			out = append(out, req)
		}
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
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contactRelations[contactRelKey(rel.WorkspaceID, rel.OwnerUserID, rel.TargetUserID)] = rel
	return nil
}

func (s *Store) GetContactRelation(_ context.Context, wsID, ownerUserID, targetUserID string) (domain.ContactRelation, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rel, ok := s.contactRelations[contactRelKey(wsID, ownerUserID, targetUserID)]
	return rel, ok, nil
}

func (s *Store) ListContactRelations(_ context.Context, wsID, ownerUserID string) ([]domain.ContactRelation, error) {
	wsID = normWS(wsID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.ContactRelation, 0)
	for _, rel := range s.contactRelations {
		if rel.WorkspaceID == wsID && rel.OwnerUserID == ownerUserID {
			out = append(out, rel)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TargetUserID < out[j].TargetUserID })
	return out, nil
}

func (s *Store) SaveRoomPreference(_ context.Context, pref domain.RoomPreference) error {
	if pref.UserID == "" || pref.RoomID == "" {
		return fmt.Errorf("user_id and room_id are required")
	}
	pref.WorkspaceID = normWS(pref.WorkspaceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roomPrefs[roomPrefKey(pref.WorkspaceID, pref.UserID, pref.RoomID)] = pref
	return nil
}

func (s *Store) GetRoomPreference(_ context.Context, wsID, userID, roomID string) (domain.RoomPreference, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	pref, ok := s.roomPrefs[roomPrefKey(wsID, userID, roomID)]
	return pref, ok, nil
}

func (s *Store) ListRoomPreferences(_ context.Context, wsID, userID string) ([]domain.RoomPreference, error) {
	wsID = normWS(wsID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.RoomPreference, 0)
	for _, pref := range s.roomPrefs {
		if pref.WorkspaceID == wsID && pref.UserID == userID {
			out = append(out, pref)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RoomID < out[j].RoomID })
	return out, nil
}

func (s *Store) SaveRefreshSession(_ context.Context, sess domain.RefreshSession) error {
	if sess.SessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.refreshSessions[sess.SessionID]; ok && prev.TokenHash != "" && prev.TokenHash != sess.TokenHash {
		delete(s.refreshByHash, prev.TokenHash)
	}
	s.refreshSessions[sess.SessionID] = sess
	if sess.TokenHash != "" {
		s.refreshByHash[sess.TokenHash] = sess.SessionID
	}
	return nil
}

func (s *Store) GetRefreshSessionByHash(_ context.Context, tokenHash string) (domain.RefreshSession, bool, error) {
	if tokenHash == "" {
		return domain.RefreshSession{}, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	sid, ok := s.refreshByHash[tokenHash]
	if !ok {
		return domain.RefreshSession{}, false, nil
	}
	sess, ok := s.refreshSessions[sid]
	return sess, ok, nil
}

func (s *Store) RevokeRefreshSession(_ context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.refreshSessions[sessionID]
	if !ok {
		return nil
	}
	sess.Revoked = true
	s.refreshSessions[sessionID] = sess
	return nil
}

func (s *Store) RevokeAllUserRefreshSessions(_ context.Context, userID string) error {
	if userID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for sid, sess := range s.refreshSessions {
		if sess.UserID == userID && !sess.Revoked {
			sess.Revoked = true
			s.refreshSessions[sid] = sess
		}
	}
	return nil
}
