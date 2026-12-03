package kernel

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (k *Kernel) CreateRoom(ctx context.Context, room domain.Room) (domain.Room, error) {
	room.WorkspaceID = normWS(room.WorkspaceID)
	room.RoomID = strings.TrimSpace(room.RoomID)
	room.Name = strings.TrimSpace(room.Name)
	if room.RoomID == "" {
		idRaw, _, err := auth.GenerateKey("room_")
		if err != nil {
			return domain.Room{}, err
		}
		room.RoomID = idRaw[:17]
	} else if strings.ContainsAny(room.RoomID, "/\\\r\n\t ") {
		return domain.Room{}, errors.New("invalid room_id: must not contain slashes or whitespace")
	}
	room.MessageA2UI = nil
	if room.AvatarURL != "" {
		av, err := validateAvatarURL(room.AvatarURL)
		if err != nil {
			return domain.Room{}, err
		}
		room.AvatarURL = av
	}
	if strings.HasPrefix(room.RoomID, "dm_") {
		room.IsDM = true
	}
	if room.OwnerID == "" {
		room.OwnerID = domain.EffectiveRoomOwner(room)
	}
	if domain.IsDMRoom(room) {
		if err := k.checkDMBlock(ctx, room.WorkspaceID, room.Members); err != nil {
			return domain.Room{}, err
		}
	}
	if room.Apps == nil {
		room.Apps = make(map[string]domain.AppSpec)
	}
	if room.AppEntities == nil {
		room.AppEntities = make(map[string][]domain.AppEntity)
	}
	k.locks.Lock(room.WorkspaceID, room.RoomID)
	defer k.locks.Unlock(room.WorkspaceID, room.RoomID)

	if err := k.drivers.Store.SaveRoom(ctx, room); err != nil {
		return domain.Room{}, err
	}
	stored, _, err := k.drivers.Store.GetRoom(ctx, room.WorkspaceID, room.RoomID)
	if err != nil {
		return domain.Room{}, err
	}
	return sanitizeOutboundRoom(stored), nil
}

func (k *Kernel) GetRoom(ctx context.Context, wsID, roomID string) (domain.Room, bool, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)
	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil || !ok {
		return domain.Room{}, ok, err
	}
	return sanitizeOutboundRoom(r), true, nil
}

func (k *Kernel) ListRooms(ctx context.Context, wsID string) ([]domain.Room, error) {
	rooms, err := k.drivers.Store.ListRooms(ctx, normWS(wsID))
	if err != nil {
		return nil, err
	}
	for i := range rooms {
		rooms[i] = sanitizeOutboundRoom(rooms[i])
	}
	return rooms, nil
}

func (k *Kernel) SyncRoom(ctx context.Context, wsID, roomID, actorID string, actorKind domain.ActorKind, afterSeq int64) (domain.RoomSyncResponse, error) {
	return k.SyncRoomPage(ctx, wsID, roomID, actorID, actorKind, afterSeq, 0, 0)
}

func (k *Kernel) SyncRoomPage(ctx context.Context, wsID, roomID, actorID string, actorKind domain.ActorKind, afterSeq, beforeSeq int64, limit int) (domain.RoomSyncResponse, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomSyncResponse{}, err
	}
	if !ok {
		return domain.RoomSyncResponse{}, domain.ErrRoomNotFound
	}
	if actorID != "" {
		m, isMember := findMember(r, actorID)
		if !isMember {
			return domain.RoomSyncResponse{}, domain.ErrNotRoomMember
		}
		if actorKind == domain.ActorBot || m.Kind == domain.ActorBot {
			scope := m.DeliveryScope
			if scope == "" {
				scope = domain.ScopeMentionOnly
			}
			if scope != domain.ScopeAllMessages {
				return domain.RoomSyncResponse{}, domain.ErrMentionOnlySyncDenied
			}
		}
	}

	var evs []domain.RoomEvent
	var hasMore bool
	if beforeSeq > 0 || limit > 0 {
		if limit <= 0 {
			limit = k.cfg.MaxReplayBatch
		}
		evs, hasMore, err = k.drivers.Store.LoadEventsBefore(ctx, wsID, roomID, beforeSeq, limit)
	} else {
		evs, err = k.drivers.Store.LoadEvents(ctx, wsID, roomID, afterSeq, 0)
	}
	if err != nil {
		return domain.RoomSyncResponse{}, err
	}

	if len(evs) > 0 {
		var extra []domain.RoomEvent
		maxSeq := evs[len(evs)-1].Seq
		if maxSeq < r.LastSeq {
			extra, err = k.drivers.Store.LoadEvents(ctx, wsID, roomID, maxSeq, 0)
			if err != nil {
				return domain.RoomSyncResponse{}, err
			}
		}
		evs = applyRecallAndEditOverlays(evs, extra)
		evs = applyMessageA2UIOverlay(evs, r.MessageA2UI)
	}

	var oldestSeq int64
	if len(evs) > 0 {
		oldestSeq = evs[0].Seq
	}
	return domain.RoomSyncResponse{
		Room:      sanitizeOutboundRoom(r),
		Events:    evs,
		HasMore:   hasMore,
		OldestSeq: oldestSeq,
	}, nil
}

type PostMessageInput struct {
	WorkspaceID    string
	RoomID         string
	ActorID        string
	ActorName      string
	ActorKind      domain.ActorKind
	ViaAgentID     string
	Text           string
	HopCount       int
	ClientMsgID    string
	ClosesStreamID string
	ReplyToSeq     *int64
	A2UI           map[string]any
	ExtraPayload   map[string]any
}

// PostChatMessage appends a message, enforces client_msg_id idempotency, hop_count TTL,
// Scoped User Delegation, Bot delivery_scope privacy gates, max 3 @Bot triggers/msg, and per-Bot Owner-Gate.
func (k *Kernel) PostChatMessage(ctx context.Context, in PostMessageInput) ([]domain.RoomEvent, bool, error) {
	wsID := normWS(in.WorkspaceID)
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorHuman
	}

	normalizedA2UI, err := extractMessageA2UIFromInput(in.A2UI, in.ExtraPayload)
	if err != nil {
		return nil, false, err
	}

	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return []domain.RoomEvent{existing}, true, nil
		}
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, domain.ErrRoomNotFound
	}
	if _, isMember := findMember(r, in.ActorID); !isMember {
		return nil, false, domain.ErrNotRoomMember
	}
	if r.Dissolved {
		return nil, false, domain.ErrRoomDissolved
	}
	if domain.IsDMRoom(r) {
		if err := k.checkDMBlock(ctx, wsID, r.Members); err != nil {
			return nil, false, err
		}
	}

	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return []domain.RoomEvent{existing}, true, nil
		}
	}

	if in.HopCount > k.cfg.MaxHopCount {
		cbEv, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
			WorkspaceID: wsID,
			RoomID:      in.RoomID,
			Kind:        domain.EventCircuitBroken,
			ActorID:     "system",
			ActorName:   "系统",
			ActorKind:   domain.ActorSystem,
			OwnerGate:   domain.GateNotApplicable,
			HopCount:    in.HopCount,
			Payload: map[string]any{
				"reason":   domain.ErrHopLimitExceeded.Error(),
				"max_hops": k.cfg.MaxHopCount,
			},
		})
		if err != nil {
			return nil, false, err
		}
		return []domain.RoomEvent{cbEv}, false, domain.ErrHopLimitExceeded
	}

	if in.ViaAgentID != "" {
		if err := k.validateDelegationReply(ctx, in.ActorID, in.ViaAgentID, in.RoomID); err != nil {
			return nil, false, err
		}
	}

	actorName := memberName(r, in.ActorID)
	if actorName == in.ActorID && in.ActorName != "" {
		actorName = in.ActorName
	}
	allMentioned := detectMentionedIDs(r, in.Text, in.ActorKind)

	// Cap Bot @ triggers per message at MaxBotMentionsPerMsg (default 3).
	var triggeredBotIDs []string
	var ignoredBotIDs []string
	var humanMentionedIDs []string
	for _, id := range allMentioned {
		if m, exists := findMember(r, id); exists && m.Kind == domain.ActorBot && m.ID != in.ActorID {
			if len(triggeredBotIDs) < k.cfg.MaxBotMentionsPerMsg {
				triggeredBotIDs = append(triggeredBotIDs, id)
			} else {
				ignoredBotIDs = append(ignoredBotIDs, id)
			}
		} else {
			humanMentionedIDs = append(humanMentionedIDs, id)
		}
	}
	effectiveMentioned := append(append([]string(nil), humanMentionedIDs...), triggeredBotIDs...)

	payload := map[string]any{
		"text": in.Text,
	}
	for pk, pv := range in.ExtraPayload {
		if pk != "text" && pk != "a2ui" {
			payload[pk] = pv
		}
	}
	if normalizedA2UI != nil {
		payload["a2ui"] = normalizedA2UI
	}

	msgEv, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID:    wsID,
		RoomID:         in.RoomID,
		ClientMsgID:    in.ClientMsgID,
		ClosesStreamID: in.ClosesStreamID,
		Kind:           domain.EventChatMessage,
		ActorID:        in.ActorID,
		ActorName:      actorName,
		ActorKind:      in.ActorKind,
		ViaAgentID:     in.ViaAgentID,
		MentionedIDs:   effectiveMentioned,
		OwnerGate:      domain.GateNotApplicable,
		HopCount:       in.HopCount,
		ReplyToSeq:     in.ReplyToSeq,
		Payload:        payload,
	})
	if err != nil {
		return nil, false, err
	}
	if dedup {
		return []domain.RoomEvent{msgEv}, true, nil
	}

	emitted := []domain.RoomEvent{msgEv}
	msgSeq := msgEv.Seq

	// Collect reply ancestors (up to 5) once if needed for deliveries.
	var ancestors []domain.RoomEvent
	if msgEv.ReplyToSeq != nil {
		ancestors = k.loadReplyAncestorsLocked(ctx, wsID, in.RoomID, *msgEv.ReplyToSeq, 5)
	}

	for _, m := range r.Members {
		if m.Kind != domain.ActorBot || m.ID == in.ActorID {
			continue
		}
		isMentioned := slices.Contains(triggeredBotIDs, m.ID)
		ownerGatePending := isMentioned && in.ActorKind == domain.ActorHuman && m.OwnerApprovalRequired && in.ActorID != m.OwnerUserID
		scope := m.DeliveryScope
		if scope == "" {
			scope = domain.ScopeMentionOnly
		}
		if !ownerGatePending && (scope == domain.ScopeAllMessages || isMentioned) {
			deliv := domain.BotDelivery{
				BotID:          m.ID,
				RoomID:         r.RoomID,
				IsMentioned:    isMentioned,
				IsOwner:        m.OwnerUserID != "" && in.ActorID == m.OwnerUserID,
				Event:          msgEv,
				ReplyAncestors: ancestors,
			}
			k.publishBotDelivery(r, m, deliv)
		}

		if isMentioned && in.ActorKind == domain.ActorHuman {
			if ownerGatePending {
				expiresAt := time.Now().Add(k.cfg.CardDefaultTTL).UnixMilli()
				gateCard, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
					WorkspaceID: wsID,
					RoomID:      in.RoomID,
					Kind:        domain.EventA2UICardCreated,
					ActorID:     "system",
					ActorName:   "隐私安全确认",
					ActorKind:   domain.ActorSystem,
					OwnerGate:   domain.GatePendingApproval,
					HopCount:    in.HopCount + 1,
					ReplyToSeq:  &msgSeq,
					Payload: map[string]any{
						"surface_type":       "approval_gate_card",
						"title":              fmt.Sprintf("%s 想让你的「%s」帮忙处理请求，允许吗？", actorName, m.Name),
						"text":               fmt.Sprintf("请求内容：%s\n群友无法直接操作你的设备，仅你本人允许后才会投递给该助手。", in.Text),
						"options":            []string{"允许这一次", "拒绝"},
						"recommend":          0,
						"bot_id":             m.ID,
						"owner_user_id":      m.OwnerUserID,
						"allowed_responders": []string{m.OwnerUserID},
						"expires_at_ms":      expiresAt,
						"requested_by":       in.ActorID,
						"requested_by_name":  actorName,
						"original_msg_seq":   msgSeq,
						"pending_prompt":     in.Text,
						"state":              "open",
					},
				})
				if err != nil {
					return emitted, false, err
				}
				emitted = append(emitted, gateCard)
			} else {
				taskEv, err := k.enqueueBotTaskLocked(ctx, &r, m, in.ActorID, in.Text, msgSeq, in.HopCount+1, domain.GateOwnerVerified, nil)
				if err != nil {
					return emitted, false, err
				}
				emitted = append(emitted, taskEv)
			}
		}
	}

	if len(ignoredBotIDs) > 0 {
		noticeEv, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
			WorkspaceID: wsID,
			RoomID:      in.RoomID,
			Kind:        domain.EventSystemNotice,
			ActorID:     "system",
			ActorName:   "系统",
			ActorKind:   domain.ActorSystem,
			OwnerGate:   domain.GateNotApplicable,
			HopCount:    in.HopCount,
			ReplyToSeq:  &msgSeq,
			Payload: map[string]any{
				"text":            fmt.Sprintf("单条消息最多同时触发 %d 个 @Bot，已忽略多余触发：%s", k.cfg.MaxBotMentionsPerMsg, strings.Join(ignoredBotIDs, ", ")),
				"ignored_bot_ids": ignoredBotIDs,
			},
		})
		if err == nil {
			emitted = append(emitted, noticeEv)
		}
	}

	return emitted, false, nil
}

func (k *Kernel) validateDelegationReply(ctx context.Context, userID, agentID, roomID string) error {
	d, ok, err := k.drivers.Store.GetDelegation(ctx, userID, agentID)
	if err != nil {
		return err
	}
	if !ok || !d.Enabled {
		return domain.ErrDelegationScopeDenied
	}
	if err := domain.ValidateDelegationScopes(d.Scopes); err != nil {
		return err
	}
	if slices.Contains(d.Scopes, "reply:allowlist") && slices.Contains(d.AllowedRoomIDs, roomID) {
		return nil
	}
	return domain.ErrDelegationScopeDenied
}

type ToggleReactionInput struct {
	WorkspaceID string
	RoomID      string
	TargetSeq   int64
	ActorID     string
	ActorName   string
	ActorKind   domain.ActorKind
	ViaAgentID  string
	Emoji       string
	ClientMsgID string
}

// ToggleReaction appends a silent EventChatReaction toggling emoji on TargetSeq without raising unread watermarks.
func (k *Kernel) ToggleReaction(ctx context.Context, in ToggleReactionInput) (domain.RoomEvent, string, bool, error) {
	wsID := normWS(in.WorkspaceID)
	emoji := strings.TrimSpace(in.Emoji)
	if emoji == "" {
		return domain.RoomEvent{}, "", false, errors.New("emoji is required")
	}
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorHuman
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			act, _ := existing.Payload["action"].(string)
			return existing, act, true, nil
		}
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, "", false, err
	}
	if !ok {
		return domain.RoomEvent{}, "", false, domain.ErrRoomNotFound
	}
	if _, isMember := findMember(r, in.ActorID); !isMember {
		return domain.RoomEvent{}, "", false, domain.ErrNotRoomMember
	}
	if in.ViaAgentID != "" {
		if err := k.validateDelegationReply(ctx, in.ActorID, in.ViaAgentID, in.RoomID); err != nil {
			return domain.RoomEvent{}, "", false, err
		}
	}
	if in.TargetSeq <= 0 {
		return domain.RoomEvent{}, "", false, domain.ErrEventNotFound
	}
	evs, err := k.drivers.Store.LoadEvents(ctx, wsID, in.RoomID, in.TargetSeq-1, 0)
	if err != nil {
		return domain.RoomEvent{}, "", false, err
	}
	foundTarget := false
	active := false
	for _, ev := range evs {
		if ev.Seq == in.TargetSeq {
			foundTarget = true
		}
		if ev.Kind == domain.EventChatReaction {
			tSeq, _ := toInt64(ev.Payload["target_seq"])
			evEmoji, _ := ev.Payload["emoji"].(string)
			act, _ := ev.Payload["action"].(string)
			if tSeq == in.TargetSeq && ev.ActorID == in.ActorID && evEmoji == emoji {
				active = act != "remove"
			}
		}
	}
	if !foundTarget {
		return domain.RoomEvent{}, "", false, domain.ErrEventNotFound
	}
	action := "add"
	if active {
		action = "remove"
	}
	actorName := memberName(r, in.ActorID)
	if actorName == in.ActorID && in.ActorName != "" {
		actorName = in.ActorName
	}
	ev, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		ClientMsgID: in.ClientMsgID,
		Kind:        domain.EventChatReaction,
		ActorID:     in.ActorID,
		ActorName:   actorName,
		ActorKind:   in.ActorKind,
		ViaAgentID:  in.ViaAgentID,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"target_seq": in.TargetSeq,
			"emoji":      emoji,
			"action":     action,
		},
	})
	if err != nil {
		return domain.RoomEvent{}, "", false, err
	}
	if dedup {
		act, _ := ev.Payload["action"].(string)
		return ev, act, true, nil
	}
	return ev, action, false, nil
}

type KnownUser struct {
	ID        string           `json:"id"`
	Username  string           `json:"username,omitempty"`
	Name      string           `json:"name"`
	Kind      domain.ActorKind `json:"kind"`
	AvatarURL string           `json:"avatar_url,omitempty"`
	Bio       string           `json:"bio,omitempty"`
	Online    bool             `json:"online"`
}

// ListKnownUsers returns deduplicated human contacts & bots visible in the workspace.
func (k *Kernel) ListKnownUsers(ctx context.Context, wsID, requesterID string) ([]KnownUser, error) {
	rooms, err := k.drivers.Store.ListRooms(ctx, normWS(wsID))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]KnownUser)
	for _, r := range rooms {
		for _, m := range r.Members {
			if m.ID == "" || m.Kind == domain.ActorSystem {
				continue
			}
			prev, exists := byID[m.ID]
			if !exists || (prev.Name == prev.ID && m.Name != "") {
				byID[m.ID] = KnownUser{
					ID:     m.ID,
					Name:   m.Name,
					Kind:   m.Kind,
					Online: prev.Online || m.Online,
				}
			} else if m.Online && !prev.Online {
				prev.Online = true
				byID[m.ID] = prev
			}
		}
	}
	if users, err := k.drivers.Store.ListUsers(ctx); err == nil {
		for _, u := range users {
			if u.UserID == "" {
				continue
			}
			prev := byID[u.UserID]
			name := u.DisplayName
			if name == "" {
				name = u.Username
			}
			if name == "" {
				name = prev.Name
			}
			byID[u.UserID] = KnownUser{
				ID:        u.UserID,
				Username:  u.Username,
				Name:      name,
				Kind:      domain.ActorHuman,
				AvatarURL: u.AvatarURL,
				Bio:       u.Bio,
				Online:    prev.Online,
			}
		}
	}
	if requesterID != "" {
		if bots, err := k.drivers.Store.ListBotsByOwner(ctx, requesterID); err == nil {
			for _, b := range bots {
				if !b.Enabled {
					continue
				}
				if _, exists := byID[b.BotID]; !exists {
					byID[b.BotID] = KnownUser{
						ID:     b.BotID,
						Name:   b.Name,
						Kind:   domain.ActorBot,
						Online: b.Online,
					}
				}
			}
		}
	}
	out := make([]KnownUser, 0, len(byID))
	for _, u := range byID {
		if u.Name == "" {
			u.Name = u.ID
		}
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == domain.ActorHuman
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// CreateOrGetDM returns an existing 1-on-1 DM room between requesterID and targetID or creates one idempotently.
func (k *Kernel) CreateOrGetDM(ctx context.Context, wsID, requesterID, requesterName, targetID, targetName string, targetKind domain.ActorKind) (domain.Room, bool, error) {
	wsID = normWS(wsID)
	targetID = strings.TrimSpace(targetID)
	if targetID == "" || targetID == requesterID {
		return domain.Room{}, false, errors.New("valid target_id is required")
	}
	rooms, err := k.drivers.Store.ListRooms(ctx, wsID)
	if err != nil {
		return domain.Room{}, false, err
	}
	var fallbackName string
	var fallbackKind domain.ActorKind
	for _, r := range rooms {
		for _, m := range r.Members {
			if m.ID == targetID {
				if fallbackName == "" {
					fallbackName = m.Name
				}
				if fallbackKind == "" {
					fallbackKind = m.Kind
				}
			}
		}
		if len(r.Members) == 2 {
			_, hasReq := findMember(r, requesterID)
			_, hasTarget := findMember(r, targetID)
			if hasReq && hasTarget {
				return sanitizeOutboundRoom(r), false, nil
			}
		}
	}
	targetMember := domain.RoomMember{
		ID:     targetID,
		Name:   strings.TrimSpace(targetName),
		Kind:   targetKind,
		Online: true,
	}
	if bot, ok, err := k.drivers.Store.GetBot(ctx, targetID); err == nil && ok {
		if targetMember.Name == "" {
			targetMember.Name = bot.Name
		}
		targetMember.Kind = domain.ActorBot
		targetMember.OwnerUserID = bot.OwnerUserID
		targetMember.OwnerApprovalRequired = bot.OwnerApprovalRequired
		targetMember.Online = bot.Online
		if bot.OwnerUserID == requesterID {
			targetMember.DeliveryScope = domain.ScopeAllMessages
		} else {
			targetMember.DeliveryScope = domain.ScopeMentionOnly
		}
	}
	if targetMember.Kind == "" {
		if fallbackKind != "" {
			targetMember.Kind = fallbackKind
		} else {
			targetMember.Kind = domain.ActorHuman
		}
	}
	if targetMember.Kind == domain.ActorHuman && targetMember.Name == "" {
		if u, ok, err := k.drivers.Store.GetUser(ctx, targetID); err == nil && ok {
			if u.DisplayName != "" {
				targetMember.Name = u.DisplayName
			} else if u.Username != "" {
				targetMember.Name = u.Username
			}
		}
	}
	if targetMember.Name == "" {
		if fallbackName != "" {
			targetMember.Name = fallbackName
		} else {
			targetMember.Name = targetID
		}
	}
	if requesterName == "" {
		requesterName = requesterID
	}
	pair := []string{requesterID, targetID}
	sort.Strings(pair)
	roomID := fmt.Sprintf("dm_%s_%s", cleanRoomIDSeg(pair[0]), cleanRoomIDSeg(pair[1]))
	sub := "在线"
	if targetMember.Kind == domain.ActorBot {
		sub = "外部 BYO-Bot · 私聊直连"
	}
	created, err := k.CreateRoom(ctx, domain.Room{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Name:        targetMember.Name,
		Subtitle:    sub,
		OwnerID:     requesterID,
		IsDM:        true,
		Members: []domain.RoomMember{
			{ID: requesterID, Name: requesterName, Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			targetMember,
		},
	})
	if err != nil {
		return domain.Room{}, false, err
	}
	return created, true, nil
}
