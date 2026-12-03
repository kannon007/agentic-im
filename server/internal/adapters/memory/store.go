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
	room.RoomID = strings.TrimSpace(room.RoomID)
	if room.RoomID == "" {
		return fmt.Errorf("room_id is required")
	}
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

func cloneAny(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return cloneMap(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = cloneAny(item)
		}
		return out
	case []map[string]any:
		out := make([]map[string]any, len(val))
		for i, item := range val {
			out[i] = cloneMap(item)
		}
		return out
	case []string:
		return append([]string(nil), val...)
	default:
		return v
	}
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = cloneAny(v)
	}
	return dst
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
				fields[fk] = cloneAny(fv)
			}
			ents[i].Fields = fields
		}
		cp.AppEntities[k] = ents
	}
	if len(r.MessageA2UI) > 0 {
		cp.MessageA2UI = make(map[int64]map[string]any, len(r.MessageA2UI))
		for seq, a2ui := range r.MessageA2UI {
			cp.MessageA2UI[seq] = cloneMap(a2ui)
		}
	} else {
		cp.MessageA2UI = nil
	}
	if len(r.PinnedMessages) > 0 {
		cp.PinnedMessages = append([]domain.PinnedMessage(nil), r.PinnedMessages...)
	} else {
		cp.PinnedMessages = nil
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
		cp.Payload = cloneMap(ev.Payload)
	}
	return cp
}
