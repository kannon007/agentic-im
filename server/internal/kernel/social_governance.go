package kernel

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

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
	return sanitizeOutboundRoom(r), nil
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
	return sanitizeOutboundRoom(r), nil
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
	return sanitizeOutboundRoom(r), nil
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
		k.deleteRoomMsgIndex(wsID, roomID)
		return sanitizeOutboundRoom(r), nil
	}
	r.Dissolved = true
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, err
	}
	k.deleteRoomMsgIndex(wsID, roomID)
	k.emitSystemNoticeLocked(ctx, &r, fmt.Sprintf("%s 解散了群聊", memberName(r, actorID)), map[string]any{
		"dissolved": true,
	})
	return sanitizeOutboundRoom(r), nil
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
	return sanitizeOutboundRoom(r), nil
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
	return sanitizeOutboundRoom(r), nil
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
	return sanitizeOutboundRoom(r), nil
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
	return code, sanitizeOutboundRoom(r), nil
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
	return sanitizeOutboundRoom(r), nil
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
