package kernel

import (
	"context"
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
	return AcceptFriendRequestResult{Request: req, Room: sanitizeOutboundRoom(dmRoom)}, nil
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
		return sanitizeOutboundRoom(existing), nil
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
