package memory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

type Store struct {
	mu              sync.RWMutex
	closed          bool
	rooms           map[string]domain.Room
	events          map[string][]domain.RoomEvent
	idem            map[string]domain.RoomEvent
	userPts         map[string][]domain.UserPtsEntry
	watermarks      map[string]domain.ReadWatermark
	bots            map[string]domain.BotAccount
	botByHash       map[string]string
	botAcks         map[string]int64
	deleg           map[string]domain.UserDelegation
	delegByHash     map[string]string
	appSnapshots    map[string][]domain.AppSpec
	users            map[string]domain.UserAccount
	userByName       map[string]string
	refreshSessions  map[string]domain.RefreshSession
	refreshByHash    map[string]string
	friendRequests   map[string]domain.FriendRequest
	contactRelations map[string]domain.ContactRelation
	roomPrefs        map[string]domain.RoomPreference
}

var _ ports.EventStore = (*Store)(nil)

func NewStore() *Store {
	return &Store{
		rooms:            make(map[string]domain.Room),
		events:           make(map[string][]domain.RoomEvent),
		idem:             make(map[string]domain.RoomEvent),
		userPts:          make(map[string][]domain.UserPtsEntry),
		watermarks:       make(map[string]domain.ReadWatermark),
		bots:             make(map[string]domain.BotAccount),
		botByHash:        make(map[string]string),
		botAcks:          make(map[string]int64),
		deleg:            make(map[string]domain.UserDelegation),
		delegByHash:      make(map[string]string),
		appSnapshots:     make(map[string][]domain.AppSpec),
		users:            make(map[string]domain.UserAccount),
		userByName:       make(map[string]string),
		refreshSessions:  make(map[string]domain.RefreshSession),
		refreshByHash:    make(map[string]string),
		friendRequests:   make(map[string]domain.FriendRequest),
		contactRelations: make(map[string]domain.ContactRelation),
		roomPrefs:        make(map[string]domain.RoomPreference),
	}
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func normWS(wsID string) string {
	if wsID == "" {
		return "ws_default"
	}
	return wsID
}

func rk(wsID, roomID string) string {
	return normWS(wsID) + "::" + roomID
}

func idemKey(wsID, roomID, actorID, clientMsgID string) string {
	return normWS(wsID) + "::" + roomID + "::" + actorID + "::" + clientMsgID
}

func wmKey(wsID, roomID, userID string) string {
	return normWS(wsID) + "::" + roomID + "::" + userID
}

func botAckKey(wsID, roomID, botID string) string {
	return normWS(wsID) + "::" + roomID + "::" + botID
}

func delegKey(userID, agentID string) string {
	return userID + "::" + agentID
}

func (s *Store) SaveRoom(_ context.Context, room domain.Room) error {
	room.WorkspaceID = normWS(room.WorkspaceID)
	if room.Apps == nil {
		room.Apps = make(map[string]domain.AppSpec)
	}
	if room.AppEntities == nil {
		room.AppEntities = make(map[string][]domain.AppEntity)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rooms[rk(room.WorkspaceID, room.RoomID)] = cloneRoom(room)
	return nil
}

func (s *Store) GetRoom(_ context.Context, wsID, roomID string) (domain.Room, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.rooms[rk(wsID, roomID)]
	if !ok {
		return domain.Room{}, false, nil
	}
	return cloneRoom(r), true, nil
}

func (s *Store) ListRooms(_ context.Context, wsID string) ([]domain.Room, error) {
	wsID = normWS(wsID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]domain.Room, 0)
	for _, r := range s.rooms {
		if r.WorkspaceID == wsID {
			out = append(out, cloneRoom(r))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RoomID < out[j].RoomID })
	return out, nil
}

func (s *Store) AppendEvent(_ context.Context, ev domain.RoomEvent, visible bool) (domain.RoomEvent, bool, error) {
	ev.WorkspaceID = normWS(ev.WorkspaceID)
	key := rk(ev.WorkspaceID, ev.RoomID)

	s.mu.Lock()
	defer s.mu.Unlock()

	if ev.ClientMsgID != "" {
		ik := idemKey(ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID)
		if existing, ok := s.idem[ik]; ok {
			return cloneEvent(existing), true, nil
		}
	}

	r, ok := s.rooms[key]
	if !ok {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}

	r.LastSeq++
	ev.Seq = r.LastSeq
	if ev.EventID == "" {
		ev.EventID = fmt.Sprintf("%s-%d", r.RoomID, ev.Seq)
	}
	if ev.CreatedAtMs == 0 {
		ev.CreatedAtMs = time.Now().UnixMilli()
	}
	if visible {
		r.LastVisibleSeq = ev.Seq
	}
	s.rooms[key] = r

	stored := cloneEvent(ev)
	s.events[key] = append(s.events[key], stored)
	if ev.ClientMsgID != "" {
		s.idem[idemKey(ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID)] = stored
	}

	if visible {
		seen := make(map[string]struct{}, len(r.Members))
		for _, m := range r.Members {
			if m.ID == "" || m.Kind != domain.ActorHuman {
				continue
			}
			if _, dup := seen[m.ID]; dup {
				continue
			}
			seen[m.ID] = struct{}{}
			cur := s.userPts[m.ID]
			nextPts := int64(len(cur) + 1)
			s.userPts[m.ID] = append(cur, domain.UserPtsEntry{
				UserID:         m.ID,
				Pts:            nextPts,
				WorkspaceID:    r.WorkspaceID,
				RoomID:         r.RoomID,
				LastVisibleSeq: r.LastVisibleSeq,
				LastSeq:        r.LastSeq,
				UpdatedAtMs:    ev.CreatedAtMs,
			})
		}
	}

	return cloneEvent(stored), false, nil
}

func (s *Store) LoadEvents(_ context.Context, wsID, roomID string, afterSeq int64, limit int) ([]domain.RoomEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	evs := s.events[rk(wsID, roomID)]
	out := make([]domain.RoomEvent, 0)
	for _, ev := range evs {
		if ev.Seq > afterSeq {
			out = append(out, cloneEvent(ev))
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (s *Store) LoadEventsBefore(_ context.Context, wsID, roomID string, beforeSeq int64, limit int) ([]domain.RoomEvent, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	evs := s.events[rk(wsID, roomID)]
	end := len(evs)
	if beforeSeq > 0 {
		end = sort.Search(len(evs), func(i int) bool {
			return evs[i].Seq >= beforeSeq
		})
	}
	start := 0
	if limit > 0 && end > limit {
		start = end - limit
	}
	hasMore := start > 0
	out := make([]domain.RoomEvent, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, cloneEvent(evs[i]))
	}
	return out, hasMore, nil
}

func (s *Store) ListUserPts(_ context.Context, userID string, afterPts int64, limit int) ([]domain.UserPtsEntry, int64, bool, error) {
	if limit <= 0 {
		limit = 100
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.userPts[userID]
	out := make([]domain.UserPtsEntry, 0, min(limit, len(all)))
	hasMore := false
	for _, e := range all {
		if e.Pts <= afterPts {
			continue
		}
		if len(out) == limit {
			hasMore = true
			break
		}
		out = append(out, e)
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

func (s *Store) GetRoomByInviteCode(_ context.Context, wsID, inviteCode string) (domain.Room, bool, error) {
	wsID = normWS(wsID)
	code := strings.TrimSpace(inviteCode)
	if code == "" {
		return domain.Room{}, false, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.rooms {
		if r.WorkspaceID == wsID && !r.Dissolved && r.InviteCode != "" && strings.EqualFold(r.InviteCode, code) {
			return cloneRoom(r), true, nil
		}
	}
	return domain.Room{}, false, nil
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

func cloneAppSpec(spec domain.AppSpec) domain.AppSpec {
	cp := spec
	cp.MaintainerBots = append([]string(nil), spec.MaintainerBots...)
	cp.Fields = append([]domain.AppField(nil), spec.Fields...)
	for i := range cp.Fields {
		cp.Fields[i].Options = append([]string(nil), spec.Fields[i].Options...)
	}
	cp.FSM.States = append([]string(nil), spec.FSM.States...)
	cp.FSM.Transitions = append([]domain.AppTransition(nil), spec.FSM.Transitions...)
	for i := range cp.FSM.Transitions {
		cp.FSM.Transitions[i].AllowedActors = append([]string(nil), spec.FSM.Transitions[i].AllowedActors...)
	}
	cp.RBAC.Create = append([]string(nil), spec.RBAC.Create...)
	cp.RBAC.Delete = append([]string(nil), spec.RBAC.Delete...)
	cp.AuthorizedWriterBots = append([]string(nil), spec.AuthorizedWriterBots...)
	cp.Surface.BadgeFields = append([]string(nil), spec.Surface.BadgeFields...)
	cp.Surface.A2UICardCatalog = append([]string(nil), spec.Surface.A2UICardCatalog...)
	if spec.ExternalWeb != nil {
		ew := *spec.ExternalWeb
		ew.ContextClaims = append([]string(nil), spec.ExternalWeb.ContextClaims...)
		cp.ExternalWeb = &ew
	}
	return cp
}

func cloneRoom(r domain.Room) domain.Room {
	cp := r
	cp.Members = append([]domain.RoomMember(nil), r.Members...)
	cp.Apps = make(map[string]domain.AppSpec, len(r.Apps))
	for k, v := range r.Apps {
		cp.Apps[k] = cloneAppSpec(v)
	}
	cp.AppEntities = make(map[string][]domain.AppEntity, len(r.AppEntities))
	for k, v := range r.AppEntities {
		ents := make([]domain.AppEntity, len(v))
		for i, e := range v {
			ents[i] = e
			fields := make(map[string]any, len(e.Fields))
			for fk, fv := range e.Fields {
				fields[fk] = fv
			}
			ents[i].Fields = fields
		}
		cp.AppEntities[k] = ents
	}
	return cp
}

func cloneEvent(ev domain.RoomEvent) domain.RoomEvent {
	cp := ev
	if ev.MentionedIDs != nil {
		cp.MentionedIDs = append([]string(nil), ev.MentionedIDs...)
	}
	if ev.ReplyToSeq != nil {
		v := *ev.ReplyToSeq
		cp.ReplyToSeq = &v
	}
	if ev.MicroCapsule != nil {
		mc := *ev.MicroCapsule
		cp.MicroCapsule = &mc
	}
	if ev.Payload != nil {
		p := make(map[string]any, len(ev.Payload))
		for k, v := range ev.Payload {
			p[k] = v
		}
		cp.Payload = p
	}
	return cp
}
