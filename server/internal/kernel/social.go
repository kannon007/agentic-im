package kernel

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

type UserSearchItem struct {
	UserID           string `json:"user_id"`
	Username         string `json:"username"`
	DisplayName      string `json:"display_name"`
	AvatarText       string `json:"avatar_text"`
	AvatarURL        string `json:"avatar_url,omitempty"`
	Bio              string `json:"bio,omitempty"`
	IsFriend         bool   `json:"is_friend"`
	Alias            string `json:"alias,omitempty"`
	Blocked          bool   `json:"blocked"`
	PendingRequestID string `json:"pending_request_id,omitempty"`
	PendingDirection string `json:"pending_direction,omitempty"`
}

type FriendItem struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	AvatarText  string `json:"avatar_text"`
	AvatarURL   string `json:"avatar_url,omitempty"`
	Bio         string `json:"bio,omitempty"`
	Alias       string `json:"alias,omitempty"`
	Blocked     bool   `json:"blocked"`
	DMRoomID    string `json:"dm_room_id,omitempty"`
	UpdatedAtMs int64  `json:"updated_at_ms"`
}

type FriendsListResponse struct {
	Friends          []FriendItem           `json:"friends"`
	IncomingRequests []domain.FriendRequest `json:"incoming_requests"`
	OutgoingRequests []domain.FriendRequest `json:"outgoing_requests"`
	Blocked          []FriendItem           `json:"blocked"`
}

type AcceptFriendRequestResult struct {
	Request domain.FriendRequest `json:"request"`
	Room    domain.Room          `json:"room"`
}

func computeAvatarText(displayName, username, fallbackID string) string {
	for _, s := range []string{displayName, username, fallbackID} {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		r, _ := utf8.DecodeRuneInString(trimmed)
		if r != utf8.RuneError && r != 0 {
			return strings.ToUpper(string(r))
		}
	}
	return "?"
}

func userDisplayLabel(u domain.UserAccount) string {
	if strings.TrimSpace(u.DisplayName) != "" {
		return u.DisplayName
	}
	if strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	return u.UserID
}

func deterministicDMRoomID(userA, userB string) string {
	pair := []string{userA, userB}
	sort.Strings(pair)
	return fmt.Sprintf("dm_%s_%s", cleanRoomIDSeg(pair[0]), cleanRoomIDSeg(pair[1]))
}

func (k *Kernel) checkDMBlock(ctx context.Context, wsID string, members []domain.RoomMember) error {
	wsID = normWS(wsID)
	var humans []string
	for _, m := range members {
		if m.Kind == domain.ActorHuman && m.ID != "" {
			humans = append(humans, m.ID)
		}
	}
	if len(humans) < 2 {
		return nil
	}
	for i := 0; i < len(humans); i++ {
		for j := i + 1; j < len(humans); j++ {
			a, b := humans[i], humans[j]
			if a == b {
				continue
			}
			if rel, ok, err := k.drivers.Store.GetContactRelation(ctx, wsID, a, b); err != nil {
				return err
			} else if ok && rel.Blocked {
				return domain.ErrContactBlocked
			}
			if rel, ok, err := k.drivers.Store.GetContactRelation(ctx, wsID, b, a); err != nil {
				return err
			} else if ok && rel.Blocked {
				return domain.ErrContactBlocked
			}
		}
	}
	return nil
}

func (k *Kernel) isBlockedPair(ctx context.Context, wsID, userA, userB string) (bool, error) {
	wsID = normWS(wsID)
	if rel, ok, err := k.drivers.Store.GetContactRelation(ctx, wsID, userA, userB); err != nil {
		return false, err
	} else if ok && rel.Blocked {
		return true, nil
	}
	if rel, ok, err := k.drivers.Store.GetContactRelation(ctx, wsID, userB, userA); err != nil {
		return false, err
	} else if ok && rel.Blocked {
		return true, nil
	}
	return false, nil
}

func (k *Kernel) SearchUsers(ctx context.Context, wsID, callerID, query string, limit int) ([]UserSearchItem, error) {
	wsID = normWS(wsID)
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	users, err := k.drivers.Store.SearchUsers(ctx, query, 0)
	if err != nil {
		return nil, err
	}
	rels, err := k.drivers.Store.ListContactRelations(ctx, wsID, callerID)
	if err != nil {
		return nil, err
	}
	relMap := make(map[string]domain.ContactRelation, len(rels))
	for _, rel := range rels {
		relMap[rel.TargetUserID] = rel
	}

	reqs, err := k.drivers.Store.ListFriendRequestsForUser(ctx, wsID, callerID)
	if err != nil {
		return nil, err
	}
	type pendingMeta struct {
		reqID string
		dir   string
	}
	pendingMap := make(map[string]pendingMeta)
	for _, r := range reqs {
		if r.Status != domain.FriendReqPending {
			continue
		}
		if r.FromUserID == callerID {
			pendingMap[r.ToUserID] = pendingMeta{reqID: r.RequestID, dir: "outgoing"}
		} else if r.ToUserID == callerID {
			pendingMap[r.FromUserID] = pendingMeta{reqID: r.RequestID, dir: "incoming"}
		}
	}

	out := make([]UserSearchItem, 0, min(limit, len(users)))
	for _, u := range users {
		if u.UserID == "" || u.UserID == callerID {
			continue
		}
		rel := relMap[u.UserID]
		pm := pendingMap[u.UserID]
		dn := userDisplayLabel(u)
		out = append(out, UserSearchItem{
			UserID:           u.UserID,
			Username:         u.Username,
			DisplayName:      dn,
			AvatarText:       computeAvatarText(dn, u.Username, u.UserID),
			AvatarURL:        u.AvatarURL,
			Bio:              u.Bio,
			IsFriend:         rel.IsFriend,
			Alias:            rel.Alias,
			Blocked:          rel.Blocked,
			PendingRequestID: pm.reqID,
			PendingDirection: pm.dir,
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (k *Kernel) ListFriendsAndRequests(ctx context.Context, wsID, callerID string) (FriendsListResponse, error) {
	wsID = normWS(wsID)
	rels, err := k.drivers.Store.ListContactRelations(ctx, wsID, callerID)
	if err != nil {
		return FriendsListResponse{}, err
	}
	reqs, err := k.drivers.Store.ListFriendRequestsForUser(ctx, wsID, callerID)
	if err != nil {
		return FriendsListResponse{}, err
	}

	resp := FriendsListResponse{
		Friends:          make([]FriendItem, 0),
		IncomingRequests: make([]domain.FriendRequest, 0),
		OutgoingRequests: make([]domain.FriendRequest, 0),
		Blocked:          make([]FriendItem, 0),
	}

	buildItem := func(rel domain.ContactRelation) FriendItem {
		u, ok, _ := k.drivers.Store.GetUser(ctx, rel.TargetUserID)
		dn := rel.TargetUserID
		uname := ""
		avatarURL := ""
		bio := ""
		if ok {
			dn = userDisplayLabel(u)
			uname = u.Username
			avatarURL = u.AvatarURL
			bio = u.Bio
		}
		dmID := deterministicDMRoomID(callerID, rel.TargetUserID)
		if _, dmOK, err := k.drivers.Store.GetRoom(ctx, wsID, dmID); err != nil || !dmOK {
			dmID = ""
		}
		return FriendItem{
			UserID:      rel.TargetUserID,
			Username:    uname,
			DisplayName: dn,
			AvatarText:  computeAvatarText(dn, uname, rel.TargetUserID),
			AvatarURL:   avatarURL,
			Bio:         bio,
			Alias:       rel.Alias,
			Blocked:     rel.Blocked,
			DMRoomID:    dmID,
			UpdatedAtMs: rel.UpdatedAtMs,
		}
	}

	for _, rel := range rels {
		if !rel.IsFriend && !rel.Blocked {
			continue
		}
		item := buildItem(rel)
		if rel.IsFriend {
			resp.Friends = append(resp.Friends, item)
		}
		if rel.Blocked {
			resp.Blocked = append(resp.Blocked, item)
		}
	}

	for _, r := range reqs {
		if r.Status != domain.FriendReqPending {
			continue
		}
		if r.ToUserID == callerID {
			resp.IncomingRequests = append(resp.IncomingRequests, r)
		} else if r.FromUserID == callerID {
			resp.OutgoingRequests = append(resp.OutgoingRequests, r)
		}
	}
	return resp, nil
}

func (k *Kernel) SendFriendRequest(ctx context.Context, wsID, callerID, callerName, targetUserID, message string) (domain.FriendRequest, error) {
	wsID = normWS(wsID)
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return domain.FriendRequest{}, errors.New("target_user_id is required")
	}
	if targetUserID == callerID {
		return domain.FriendRequest{}, domain.ErrSelfAction
	}
	msg := strings.TrimSpace(message)
	if utf8.RuneCountInString(msg) > 200 {
		return domain.FriendRequest{}, errors.New("message must be <= 200 characters")
	}

	k.socialMu.Lock()
	defer k.socialMu.Unlock()

	targetUser, ok, err := k.drivers.Store.GetUser(ctx, targetUserID)
	if err != nil {
		return domain.FriendRequest{}, err
	}
	if !ok {
		return domain.FriendRequest{}, domain.ErrUserNotFound
	}

	fromDisplay := strings.TrimSpace(callerName)
	fromUsername := ""
	if callerUser, ok, err := k.drivers.Store.GetUser(ctx, callerID); err == nil && ok {
		fromDisplay = userDisplayLabel(callerUser)
		fromUsername = callerUser.Username
	}
	if fromDisplay == "" {
		fromDisplay = callerID
	}

	blocked, err := k.isBlockedPair(ctx, wsID, callerID, targetUserID)
	if err != nil {
		return domain.FriendRequest{}, err
	}
	if blocked {
		return domain.FriendRequest{}, domain.ErrContactBlocked
	}

	if relA, okA, err := k.drivers.Store.GetContactRelation(ctx, wsID, callerID, targetUserID); err != nil {
		return domain.FriendRequest{}, err
	} else if okA && relA.IsFriend {
		return domain.FriendRequest{}, domain.ErrAlreadyFriends
	}
	if relB, okB, err := k.drivers.Store.GetContactRelation(ctx, wsID, targetUserID, callerID); err != nil {
		return domain.FriendRequest{}, err
	} else if okB && relB.IsFriend {
		return domain.FriendRequest{}, domain.ErrAlreadyFriends
	}

	existingReqs, err := k.drivers.Store.ListFriendRequestsForUser(ctx, wsID, callerID)
	if err != nil {
		return domain.FriendRequest{}, err
	}
	for _, r := range existingReqs {
		if r.Status != domain.FriendReqPending {
			continue
		}
		if (r.FromUserID == callerID && r.ToUserID == targetUserID) || (r.FromUserID == targetUserID && r.ToUserID == callerID) {
			return domain.FriendRequest{}, domain.ErrFriendRequestExists
		}
	}

	idRaw, _, err := auth.GenerateKey("freq_")
	if err != nil {
		return domain.FriendRequest{}, err
	}
	now := time.Now().UnixMilli()
	req := domain.FriendRequest{
		RequestID:       idRaw[:20],
		WorkspaceID:     wsID,
		FromUserID:      callerID,
		ToUserID:        targetUserID,
		FromDisplayName: fromDisplay,
		FromUsername:    fromUsername,
		ToDisplayName:   userDisplayLabel(targetUser),
		ToUsername:      targetUser.Username,
		Message:         msg,
		Status:          domain.FriendReqPending,
		CreatedAtMs:     now,
		UpdatedAtMs:     now,
	}
	if err := k.drivers.Store.SaveFriendRequest(ctx, req); err != nil {
		return domain.FriendRequest{}, err
	}
	return req, nil
}

func (k *Kernel) AcceptFriendRequest(ctx context.Context, wsID, callerID, requestID string) (AcceptFriendRequestResult, error) {
	wsID = normWS(wsID)
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return AcceptFriendRequestResult{}, domain.ErrFriendRequestNotFound
	}

	k.socialMu.Lock()
	defer k.socialMu.Unlock()

	req, ok, err := k.drivers.Store.GetFriendRequest(ctx, wsID, requestID)
	if err != nil {
		return AcceptFriendRequestResult{}, err
	}
	if !ok {
		return AcceptFriendRequestResult{}, domain.ErrFriendRequestNotFound
	}
	if req.ToUserID != callerID {
		return AcceptFriendRequestResult{}, domain.ErrForbiddenNotOwner
	}
	if req.Status != domain.FriendReqPending {
		return AcceptFriendRequestResult{}, domain.ErrFriendRequestAlreadySettled
	}
	blocked, err := k.isBlockedPair(ctx, wsID, req.FromUserID, req.ToUserID)
	if err != nil {
		return AcceptFriendRequestResult{}, err
	}
	if blocked {
		return AcceptFriendRequestResult{}, domain.ErrContactBlocked
	}

	now := time.Now().UnixMilli()
	req.Status = domain.FriendReqAccepted
	req.UpdatedAtMs = now
	if err := k.drivers.Store.SaveFriendRequest(ctx, req); err != nil {
		return AcceptFriendRequestResult{}, err
	}

	for _, pair := range [][2]string{{req.ToUserID, req.FromUserID}, {req.FromUserID, req.ToUserID}} {
		rel, _, err := k.drivers.Store.GetContactRelation(ctx, wsID, pair[0], pair[1])
		if err != nil {
			return AcceptFriendRequestResult{}, err
		}
		rel.WorkspaceID = wsID
		rel.OwnerUserID = pair[0]
		rel.TargetUserID = pair[1]
		rel.IsFriend = true
		rel.UpdatedAtMs = now
		if err := k.drivers.Store.SaveContactRelation(ctx, rel); err != nil {
			return AcceptFriendRequestResult{}, err
		}
	}

	dmRoom, err := k.ensureFriendDMRoom(ctx, wsID, req.FromUserID, req.FromDisplayName, req.ToUserID, req.ToDisplayName)
	if err != nil {
		return AcceptFriendRequestResult{}, err
	}
	return AcceptFriendRequestResult{Request: req, Room: dmRoom}, nil
}

func (k *Kernel) ensureFriendDMRoom(ctx context.Context, wsID, userA, fallbackNameA, userB, fallbackNameB string) (domain.Room, error) {
	roomID := deterministicDMRoomID(userA, userB)
	resolveName := func(uid, fallback string) string {
		if u, ok, err := k.drivers.Store.GetUser(ctx, uid); err == nil && ok {
			return userDisplayLabel(u)
		}
		if strings.TrimSpace(fallback) != "" {
			return fallback
		}
		return uid
	}
	nameA := resolveName(userA, fallbackNameA)
	nameB := resolveName(userB, fallbackNameB)

	k.locks.Lock(wsID, roomID)
	existing, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		k.locks.Unlock(wsID, roomID)
		return domain.Room{}, err
	}
	if ok {
		changed := false
		if !existing.IsDM {
			existing.IsDM = true
			changed = true
		}
		if _, hasA := findMember(existing, userA); !hasA {
			existing.Members = append(existing.Members, domain.RoomMember{ID: userA, Name: nameA, Kind: domain.ActorHuman, Online: true})
			changed = true
		}
		if _, hasB := findMember(existing, userB); !hasB {
			existing.Members = append(existing.Members, domain.RoomMember{ID: userB, Name: nameB, Kind: domain.ActorHuman, Online: true})
			changed = true
		}
		if changed {
			if err := k.drivers.Store.SaveRoom(ctx, existing); err != nil {
				k.locks.Unlock(wsID, roomID)
				return domain.Room{}, err
			}
		}
		k.locks.Unlock(wsID, roomID)
		return existing, nil
	}
	k.locks.Unlock(wsID, roomID)

	return k.CreateRoom(ctx, domain.Room{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Name:        nameA,
		Subtitle:    "在线",
		OwnerID:     userB,
		IsDM:        true,
		Members: []domain.RoomMember{
			{ID: userB, Name: nameB, Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: userA, Name: nameA, Kind: domain.ActorHuman, Online: true},
		},
	})
}

func (k *Kernel) RejectFriendRequest(ctx context.Context, wsID, callerID, requestID string) (domain.FriendRequest, error) {
	wsID = normWS(wsID)
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return domain.FriendRequest{}, domain.ErrFriendRequestNotFound
	}

	k.socialMu.Lock()
	defer k.socialMu.Unlock()

	req, ok, err := k.drivers.Store.GetFriendRequest(ctx, wsID, requestID)
	if err != nil {
		return domain.FriendRequest{}, err
	}
	if !ok {
		return domain.FriendRequest{}, domain.ErrFriendRequestNotFound
	}
	if req.ToUserID != callerID {
		return domain.FriendRequest{}, domain.ErrForbiddenNotOwner
	}
	if req.Status != domain.FriendReqPending {
		return domain.FriendRequest{}, domain.ErrFriendRequestAlreadySettled
	}
	req.Status = domain.FriendReqRejected
	req.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveFriendRequest(ctx, req); err != nil {
		return domain.FriendRequest{}, err
	}
	return req, nil
}

func (k *Kernel) UpdateContactRelation(ctx context.Context, wsID, callerID, targetUserID string, alias *string, blocked *bool) (domain.ContactRelation, error) {
	wsID = normWS(wsID)
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return domain.ContactRelation{}, errors.New("target user_id is required")
	}
	if targetUserID == callerID {
		return domain.ContactRelation{}, domain.ErrSelfAction
	}
	if _, ok, err := k.drivers.Store.GetUser(ctx, targetUserID); err != nil {
		return domain.ContactRelation{}, err
	} else if !ok {
		return domain.ContactRelation{}, domain.ErrUserNotFound
	}

	k.socialMu.Lock()
	defer k.socialMu.Unlock()

	rel, _, err := k.drivers.Store.GetContactRelation(ctx, wsID, callerID, targetUserID)
	if err != nil {
		return domain.ContactRelation{}, err
	}
	rel.WorkspaceID = wsID
	rel.OwnerUserID = callerID
	rel.TargetUserID = targetUserID
	if alias != nil {
		a := strings.TrimSpace(*alias)
		if utf8.RuneCountInString(a) > 40 {
			return domain.ContactRelation{}, errors.New("alias must be <= 40 characters")
		}
		rel.Alias = a
	}
	if blocked != nil {
		rel.Blocked = *blocked
	}
	rel.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveContactRelation(ctx, rel); err != nil {
		return domain.ContactRelation{}, err
	}
	return rel, nil
}

func (k *Kernel) RemoveFriend(ctx context.Context, wsID, callerID, targetUserID string) error {
	wsID = normWS(wsID)
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return errors.New("target user_id is required")
	}
	if targetUserID == callerID {
		return domain.ErrSelfAction
	}

	k.socialMu.Lock()
	defer k.socialMu.Unlock()

	now := time.Now().UnixMilli()
	for _, pair := range [][2]string{{callerID, targetUserID}, {targetUserID, callerID}} {
		rel, ok, err := k.drivers.Store.GetContactRelation(ctx, wsID, pair[0], pair[1])
		if err != nil {
			return err
		}
		if !ok && !rel.IsFriend {
			continue
		}
		rel.WorkspaceID = wsID
		rel.OwnerUserID = pair[0]
		rel.TargetUserID = pair[1]
		rel.IsFriend = false
		rel.UpdatedAtMs = now
		if err := k.drivers.Store.SaveContactRelation(ctx, rel); err != nil {
			return err
		}
	}
	return nil
}

// --- Group Lifecycle Governance ---

func isRoomAdminOrOwner(r domain.Room, actorID string) bool {
	if actorID == "" {
		return false
	}
	if domain.EffectiveRoomOwner(r) == actorID {
		return true
	}
	m, ok := findMember(r, actorID)
	return ok && m.Kind == domain.ActorHuman && m.IsAdmin
}

func findMemberIndex(r domain.Room, actorID string) (domain.RoomMember, int, bool) {
	for i, m := range r.Members {
		if m.ID == actorID {
			return m, i, true
		}
	}
	return domain.RoomMember{}, -1, false
}

func (k *Kernel) resolveKnownHumanName(ctx context.Context, wsID, userID string) (string, bool, error) {
	if u, ok, err := k.drivers.Store.GetUser(ctx, userID); err != nil {
		return "", false, err
	} else if ok {
		return userDisplayLabel(u), true, nil
	}
	rooms, err := k.drivers.Store.ListRooms(ctx, wsID)
	if err != nil {
		return "", false, err
	}
	for _, r := range rooms {
		if m, ok := findMember(r, userID); ok && m.Kind == domain.ActorHuman {
			if m.Name != "" {
				return m.Name, true, nil
			}
			return m.ID, true, nil
		}
	}
	return "", false, nil
}

func (k *Kernel) emitSystemNoticeLocked(ctx context.Context, r *domain.Room, text string, extra map[string]any) {
	payload := map[string]any{"text": text}
	for pk, pv := range extra {
		payload[pk] = pv
	}
	_, _, _ = k.appendAndPublishLocked(ctx, r, domain.RoomEvent{
		WorkspaceID: r.WorkspaceID,
		RoomID:      r.RoomID,
		Kind:        domain.EventSystemNotice,
		ActorID:     "system",
		ActorName:   "系统",
		ActorKind:   domain.ActorSystem,
		OwnerGate:   domain.GateNotApplicable,
		Payload:     payload,
	})
}

func (k *Kernel) AddRoomMembers(ctx context.Context, wsID, roomID, actorID string, userIDs []string) (domain.Room, error) {
	wsID = normWS(wsID)
	seen := make(map[string]struct{}, len(userIDs))
	cleaned := make([]string, 0, len(userIDs))
	for _, raw := range userIDs {
		uid := strings.TrimSpace(raw)
		if uid == "" {
			continue
		}
		if _, dup := seen[uid]; dup {
			continue
		}
		seen[uid] = struct{}{}
		cleaned = append(cleaned, uid)
	}
	if len(cleaned) == 0 {
		return domain.Room{}, errors.New("user_ids is required")
	}

	resolved := make(map[string]string, len(cleaned))
	for _, uid := range cleaned {
		name, ok, err := k.resolveKnownHumanName(ctx, wsID, uid)
		if err != nil {
			return domain.Room{}, err
		}
		if !ok {
			return domain.Room{}, domain.ErrUserNotFound
		}
		resolved[uid] = name
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}
	if !isRoomAdminOrOwner(r, actorID) {
		return domain.Room{}, domain.ErrNotRoomAdmin
	}

	var addedNames []string
	var addedIDs []string
	for _, uid := range cleaned {
		if existing, exists := findMember(r, uid); exists {
			if existing.Kind != domain.ActorHuman {
				return domain.Room{}, errors.New("cannot add bot via human members endpoint")
			}
			continue
		}
		name := resolved[uid]
		r.Members = append(r.Members, domain.RoomMember{
			ID:     uid,
			Name:   name,
			Kind:   domain.ActorHuman,
			Online: true,
		})
		addedNames = append(addedNames, name)
		addedIDs = append(addedIDs, uid)
	}

	if len(addedIDs) > 0 {
		if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
			return domain.Room{}, err
		}
		k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 邀请 %s 加入了群聊", memberName(r, actorID), strings.Join(addedNames, "、")), map[string]any{
			"added_user_ids": addedIDs,
		})
	}
	return r, nil
}

func (k *Kernel) RemoveRoomMember(ctx context.Context, wsID, roomID, actorID, memberID string) (domain.Room, error) {
	wsID = normWS(wsID)
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		return domain.Room{}, domain.ErrMemberNotFound
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}
	if !isRoomAdminOrOwner(r, actorID) {
		return domain.Room{}, domain.ErrNotRoomAdmin
	}
	if memberID == actorID {
		return domain.Room{}, errors.New("cannot remove yourself; use leave")
	}

	target, idx, found := findMemberIndex(r, memberID)
	if !found {
		return domain.Room{}, domain.ErrMemberNotFound
	}
	ownerID := domain.EffectiveRoomOwner(r)
	if memberID == ownerID {
		return domain.Room{}, domain.ErrForbiddenGroupAction
	}
	if actorID != ownerID && target.IsAdmin {
		return domain.Room{}, domain.ErrForbiddenGroupAction
	}

	actorName := memberName(r, actorID)
	r.Members = append(r.Members[:idx], r.Members[idx+1:]...)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 已将 %s 移出群聊", actorName, target.Name), map[string]any{
		"removed_user_id": memberID,
	})
	return r, nil
}

func (k *Kernel) LeaveRoom(ctx context.Context, wsID, roomID, actorID string) (domain.Room, error) {
	wsID = normWS(wsID)

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}

	caller, idx, found := findMemberIndex(r, actorID)
	if !found || caller.Kind != domain.ActorHuman {
		return domain.Room{}, domain.ErrNotRoomMember
	}

	wasOwner := domain.EffectiveRoomOwner(r) == actorID
	r.Members = append(r.Members[:idx], r.Members[idx+1:]...)

	noticeText := fmt.Sprintf("%s 退出了群聊", caller.Name)
	if wasOwner {
		promoIdx := -1
		for i, m := range r.Members {
			if m.Kind == domain.ActorHuman && m.IsAdmin {
				promoIdx = i
				break
			}
		}
		if promoIdx < 0 {
			for i, m := range r.Members {
				if m.Kind == domain.ActorHuman {
					promoIdx = i
					break
				}
			}
		}
		if promoIdx >= 0 {
			r.OwnerID = r.Members[promoIdx].ID
			r.Members[promoIdx].IsAdmin = true
			noticeText = fmt.Sprintf("%s 退出了群聊，%s 已自动成为新群主", caller.Name, r.Members[promoIdx].Name)
		} else {
			r.OwnerID = ""
			r.Dissolved = true
			noticeText = fmt.Sprintf("%s 退出了群聊，群聊已自动解散", caller.Name)
		}
	} else {
		hasHumans := false
		for _, m := range r.Members {
			if m.Kind == domain.ActorHuman {
				hasHumans = true
				break
			}
		}
		if !hasHumans {
			r.Dissolved = true
			noticeText = fmt.Sprintf("%s 退出了群聊，群聊已自动解散", caller.Name)
		}
	}

	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	k.emitSystemNoticeLocked(ctx, &r, noticeText, map[string]any{
		"left_user_id": actorID,
		"owner_id":     r.OwnerID,
		"dissolved":    r.Dissolved,
	})
	return r, nil
}

func (k *Kernel) DissolveRoom(ctx context.Context, wsID, roomID, actorID string) (domain.Room, error) {
	wsID = normWS(wsID)

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}
	if domain.EffectiveRoomOwner(r) != actorID {
		return domain.Room{}, domain.ErrNotRoomOwner
	}
	if r.Dissolved {
		return r, nil
	}
	r.Dissolved = true
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 解散了群聊", memberName(r, actorID)), map[string]any{
		"dissolved": true,
	})
	return r, nil
}

func (k *Kernel) UpdateRoomProfile(
	ctx context.Context,
	wsID, roomID, actorID string,
	name, subtitle, avatarText, avatarURL, announcement *string,
) (domain.Room, error) {
	wsID = normWS(wsID)

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}
	if !isRoomAdminOrOwner(r, actorID) {
		return domain.Room{}, domain.ErrNotRoomAdmin
	}

	nameChanged := false
	announcementChanged := false

	if name != nil {
		n := strings.TrimSpace(*name)
		if n == "" {
			return domain.Room{}, errors.New("room name cannot be empty")
		}
		if utf8.RuneCountInString(n) > 60 {
			return domain.Room{}, errors.New("room name must be <= 60 characters")
		}
		if n != r.Name {
			r.Name = n
			nameChanged = true
		}
	}
	if subtitle != nil {
		sub := strings.TrimSpace(*subtitle)
		if utf8.RuneCountInString(sub) > 120 {
			return domain.Room{}, errors.New("subtitle must be <= 120 characters")
		}
		r.Subtitle = sub
	}
	if avatarText != nil {
		at := strings.TrimSpace(*avatarText)
		if utf8.RuneCountInString(at) > 8 {
			return domain.Room{}, errors.New("avatar_text must be <= 8 characters")
		}
		r.AvatarText = at
	}
	if avatarURL != nil {
		av, err := validateAvatarURL(*avatarURL)
		if err != nil {
			return domain.Room{}, err
		}
		r.AvatarURL = av
	}
	if announcement != nil {
		ann := strings.TrimSpace(*announcement)
		if utf8.RuneCountInString(ann) > 1000 {
			return domain.Room{}, errors.New("announcement must be <= 1000 characters")
		}
		if ann != r.Announcement {
			r.Announcement = ann
			announcementChanged = true
		}
	}

	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	actorName := memberName(r, actorID)
	if nameChanged {
		k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 将群名称修改为「%s」", actorName, r.Name), map[string]any{
			"name": r.Name,
		})
	}
	if announcementChanged {
		notice := fmt.Sprintf("%s 清空了群公告", actorName)
		if r.Announcement != "" {
			notice = fmt.Sprintf("%s 更新了群公告：%s", actorName, r.Announcement)
		}
		k.emitSystemNoticeLocked(ctx, &r, notice, map[string]any{
			"announcement": r.Announcement,
		})
	}
	return r, nil
}

func (k *Kernel) UpdateRoomMemberRole(ctx context.Context, wsID, roomID, actorID, memberID, role string) (domain.Room, error) {
	wsID = normWS(wsID)
	role = strings.ToLower(strings.TrimSpace(role))
	if role != "admin" && role != "member" {
		return domain.Room{}, errors.New("role must be 'admin' or 'member'")
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}
	ownerID := domain.EffectiveRoomOwner(r)
	if ownerID != actorID {
		return domain.Room{}, domain.ErrNotRoomOwner
	}

	target, idx, found := findMemberIndex(r, memberID)
	if !found {
		return domain.Room{}, domain.ErrMemberNotFound
	}
	if target.Kind != domain.ActorHuman {
		return domain.Room{}, errors.New("role can only be changed for human members")
	}
	if memberID == ownerID && role != "admin" {
		return domain.Room{}, domain.ErrForbiddenGroupAction
	}

	r.Members[idx].IsAdmin = role == "admin"
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	roleLabel := "普通成员"
	if role == "admin" {
		roleLabel = "管理员"
	}
	k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("群主将 %s 设为%s", target.Name, roleLabel), map[string]any{
		"member_id": memberID,
		"role":      role,
	})
	return r, nil
}

func (k *Kernel) TransferRoomOwner(ctx context.Context, wsID, roomID, actorID, targetUserID string) (domain.Room, error) {
	wsID = normWS(wsID)
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return domain.Room{}, errors.New("target_user_id is required")
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}
	if domain.EffectiveRoomOwner(r) != actorID {
		return domain.Room{}, domain.ErrNotRoomOwner
	}

	target, idx, found := findMemberIndex(r, targetUserID)
	if !found {
		return domain.Room{}, domain.ErrMemberNotFound
	}
	if target.Kind != domain.ActorHuman {
		return domain.Room{}, errors.New("room owner must be a human member")
	}

	r.OwnerID = targetUserID
	r.Members[idx].IsAdmin = true
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 已将群主转让给 %s", memberName(r, actorID), target.Name), map[string]any{
		"owner_id": targetUserID,
	})
	return r, nil
}

func generateInviteCode() (string, error) {
	buf := make([]byte, 7)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
	if len(encoded) > 10 {
		encoded = encoded[:10]
	}
	return encoded, nil
}

func (k *Kernel) GenerateRoomInviteCode(ctx context.Context, wsID, roomID, actorID string) (string, domain.Room, error) {
	wsID = normWS(wsID)

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return "", domain.Room{}, err
	}
	if !ok {
		return "", domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return "", domain.Room{}, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		return "", domain.Room{}, domain.ErrDMRoomUnsupported
	}
	if !isRoomAdminOrOwner(r, actorID) {
		return "", domain.Room{}, domain.ErrNotRoomAdmin
	}

	code, err := generateInviteCode()
	if err != nil {
		return "", domain.Room{}, err
	}
	r.InviteCode = code
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return "", domain.Room{}, err
	}
	return code, r, nil
}

func (k *Kernel) JoinRoomByInviteCode(ctx context.Context, wsID, actorID, actorName, inviteCode string) (domain.Room, error) {
	wsID = normWS(wsID)
	code := strings.TrimSpace(inviteCode)
	if code == "" {
		return domain.Room{}, errors.New("invite_code is required")
	}

	matched, ok, err := k.drivers.Store.GetRoomByInviteCode(ctx, wsID, code)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrInvalidRoomInviteCode
	}

	displayName := strings.TrimSpace(actorName)
	if u, ok, err := k.drivers.Store.GetUser(ctx, actorID); err == nil && ok {
		displayName = userDisplayLabel(u)
	}
	if displayName == "" {
		displayName = actorID
	}

	k.locks.Lock(wsID, matched.RoomID)
	defer k.locks.Unlock(wsID, matched.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, matched.RoomID)
	if err != nil {
		return domain.Room{}, err
	}
	if !ok {
		return domain.Room{}, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.Room{}, domain.ErrRoomDissolved
	}
	if r.InviteCode == "" || !strings.EqualFold(r.InviteCode, code) {
		return domain.Room{}, domain.ErrInvalidRoomInviteCode
	}
	if domain.IsDMRoom(r) {
		return domain.Room{}, domain.ErrDMRoomUnsupported
	}

	if _, exists := findMember(r, actorID); !exists {
		r.Members = append(r.Members, domain.RoomMember{
			ID:     actorID,
			Name:   displayName,
			Kind:   domain.ActorHuman,
			Online: true,
		})
		if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
			return domain.Room{}, err
		}
		k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 通过群邀请码加入了群聊", displayName), map[string]any{
			"joined_user_id": actorID,
		})
	}
	return r, nil
}

// --- Room Preferences ---

func (k *Kernel) ListRoomPreferences(ctx context.Context, wsID, userID string) (map[string]domain.RoomPreference, error) {
	wsID = normWS(wsID)
	list, err := k.drivers.Store.ListRoomPreferences(ctx, wsID, userID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]domain.RoomPreference, len(list))
	for _, pref := range list {
		out[pref.RoomID] = pref
	}
	return out, nil
}

func (k *Kernel) UpdateRoomPreference(ctx context.Context, wsID, roomID, userID string, pinned, muted *bool) (domain.RoomPreference, error) {
	wsID = normWS(wsID)

	k.locks.RLock(wsID, roomID)
	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	k.locks.RUnlock(wsID, roomID)
	if err != nil {
		return domain.RoomPreference{}, err
	}
	if !ok {
		return domain.RoomPreference{}, domain.ErrRoomNotFound
	}
	m, isMember := findMember(r, userID)
	if !isMember || m.Kind != domain.ActorHuman {
		return domain.RoomPreference{}, domain.ErrNotRoomMember
	}

	pref, _, err := k.drivers.Store.GetRoomPreference(ctx, wsID, userID, roomID)
	if err != nil {
		return domain.RoomPreference{}, err
	}
	pref.WorkspaceID = wsID
	pref.UserID = userID
	pref.RoomID = roomID
	if pinned != nil {
		pref.Pinned = *pinned
	}
	if muted != nil {
		pref.Muted = *muted
	}
	pref.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveRoomPreference(ctx, pref); err != nil {
		return domain.RoomPreference{}, err
	}
	return pref, nil
}
