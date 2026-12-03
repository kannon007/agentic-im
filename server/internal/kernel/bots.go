package kernel

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (k *Kernel) CreateBot(ctx context.Context, ownerUserID, name string, ownerApprovalRequired bool) (domain.BotAccount, string, error) {
	rawKey, keyHash, err := auth.GenerateKey("oim_bot_")
	if err != nil {
		return domain.BotAccount{}, "", err
	}
	idRaw, _, err := auth.GenerateKey("bot_")
	if err != nil {
		return domain.BotAccount{}, "", err
	}
	now := time.Now().UnixMilli()
	bot := domain.BotAccount{
		BotID:                 idRaw[:16],
		OwnerUserID:           ownerUserID,
		Name:                  name,
		BotKeyHash:            keyHash,
		Enabled:               true,
		Online:                false,
		OwnerApprovalRequired: ownerApprovalRequired,
		CreatedAtMs:           now,
		UpdatedAtMs:           now,
	}
	if err := k.drivers.Store.SaveBot(ctx, bot); err != nil {
		return domain.BotAccount{}, "", err
	}
	return bot, rawKey, nil
}

func (k *Kernel) ListBotsByOwner(ctx context.Context, ownerUserID string) ([]domain.BotAccount, error) {
	return k.drivers.Store.ListBotsByOwner(ctx, ownerUserID)
}

func (k *Kernel) GetBot(ctx context.Context, botID string) (domain.BotAccount, bool, error) {
	return k.drivers.Store.GetBot(ctx, botID)
}

func (k *Kernel) UpdateBot(ctx context.Context, ownerUserID, botID string, name *string, enabled, ownerApprovalRequired *bool) (domain.BotAccount, error) {
	bot, ok, err := k.drivers.Store.GetBot(ctx, botID)
	if err != nil {
		return domain.BotAccount{}, err
	}
	if !ok {
		return domain.BotAccount{}, domain.ErrBotNotFound
	}
	if bot.OwnerUserID != ownerUserID {
		return domain.BotAccount{}, domain.ErrForbiddenNotOwner
	}
	if name != nil && *name != "" {
		bot.Name = *name
	}
	if enabled != nil {
		bot.Enabled = *enabled
	}
	if ownerApprovalRequired != nil {
		bot.OwnerApprovalRequired = *ownerApprovalRequired
	}
	bot.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveBot(ctx, bot); err != nil {
		return domain.BotAccount{}, err
	}
	// Sync owner_approval_required & name onto rooms containing this bot.
	rooms, _ := k.drivers.Store.ListRooms(ctx, "ws_default")
	for _, r := range rooms {
		if _, has := findBotMember(r, botID); !has {
			continue
		}
		k.locks.Lock(r.WorkspaceID, r.RoomID)
		fresh, ok, _ := k.drivers.Store.GetRoom(ctx, r.WorkspaceID, r.RoomID)
		if ok {
			changed := false
			for i := range fresh.Members {
				if fresh.Members[i].ID == botID && fresh.Members[i].Kind == domain.ActorBot {
					fresh.Members[i].Name = bot.Name
					fresh.Members[i].OwnerApprovalRequired = bot.OwnerApprovalRequired
					changed = true
				}
			}
			if changed {
				_ = k.drivers.Store.SaveRoom(ctx, fresh)
			}
		}
		k.locks.Unlock(r.WorkspaceID, r.RoomID)
	}
	return bot, nil
}

func (k *Kernel) RotateBotKey(ctx context.Context, ownerUserID, botID string) (domain.BotAccount, string, error) {
	bot, ok, err := k.drivers.Store.GetBot(ctx, botID)
	if err != nil {
		return domain.BotAccount{}, "", err
	}
	if !ok {
		return domain.BotAccount{}, "", domain.ErrBotNotFound
	}
	if bot.OwnerUserID != ownerUserID {
		return domain.BotAccount{}, "", domain.ErrForbiddenNotOwner
	}
	rawKey, keyHash, err := auth.GenerateKey("oim_bot_")
	if err != nil {
		return domain.BotAccount{}, "", err
	}
	bot.BotKeyHash = keyHash
	bot.UpdatedAtMs = time.Now().UnixMilli()
	if err := k.drivers.Store.SaveBot(ctx, bot); err != nil {
		return domain.BotAccount{}, "", err
	}
	return bot, rawKey, nil
}

func (k *Kernel) DeleteBot(ctx context.Context, wsID, ownerUserID, botID string) error {
	wsID = normWS(wsID)
	bot, ok, err := k.drivers.Store.GetBot(ctx, botID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrBotNotFound
	}
	if bot.OwnerUserID != ownerUserID {
		return domain.ErrForbiddenNotOwner
	}
	if err := k.drivers.Store.DeleteBot(ctx, botID); err != nil {
		return err
	}

	rooms, err := k.drivers.Store.ListRooms(ctx, wsID)
	if err != nil {
		return err
	}
	for _, r := range rooms {
		if _, has := findBotMember(r, botID); !has {
			continue
		}
		k.locks.Lock(r.WorkspaceID, r.RoomID)
		fresh, ok, err := k.drivers.Store.GetRoom(ctx, r.WorkspaceID, r.RoomID)
		if err == nil && ok {
			removeBotFromRoom(&fresh, botID)
			if saveErr := k.drivers.Store.SaveRoom(ctx, fresh); saveErr == nil {
				_, _, _ = k.appendAndPublishLocked(ctx, &fresh, domain.RoomEvent{
					WorkspaceID: fresh.WorkspaceID,
					RoomID:      fresh.RoomID,
					Kind:        domain.EventSystemNotice,
					ActorID:     "system",
					ActorName:   "系统",
					ActorKind:   domain.ActorSystem,
					OwnerGate:   domain.GateNotApplicable,
					Payload: map[string]any{
						"text":   fmt.Sprintf("助手「%s」已被主人删除并移出群聊", bot.Name),
						"bot_id": botID,
					},
				})
			}
		}
		k.locks.Unlock(r.WorkspaceID, r.RoomID)
	}
	return nil
}

func (k *Kernel) UpsertRoomBot(
	ctx context.Context,
	wsID, roomID, adminID, botID string,
	deliveryScope domain.DeliveryScope,
	appCap domain.AppCapability,
) (domain.Room, domain.RoomEvent, error) {
	wsID = normWS(wsID)
	if deliveryScope == "" {
		deliveryScope = domain.ScopeMentionOnly
	}
	if deliveryScope != domain.ScopeMentionOnly && deliveryScope != domain.ScopeAllMessages {
		return domain.Room{}, domain.RoomEvent{}, fmt.Errorf("invalid delivery_scope %q", deliveryScope)
	}
	if appCap == "" {
		appCap = domain.AppCapNone
	}
	switch appCap {
	case domain.AppCapNone, domain.AppCapWriteOnly, domain.AppCapPropose, domain.AppCapManage:
	default:
		return domain.Room{}, domain.RoomEvent{}, fmt.Errorf("invalid app_capability %q", appCap)
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}
	if !ok {
		return domain.Room{}, domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	if !isAdmin(r, adminID) {
		return domain.Room{}, domain.RoomEvent{}, domain.ErrNotRoomAdmin
	}

	botAcc, botFound, err := k.drivers.Store.GetBot(ctx, botID)
	if err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}
	existingMember, memberExists := findBotMember(r, botID)
	if !botFound && !memberExists {
		return domain.Room{}, domain.RoomEvent{}, domain.ErrBotNotFound
	}

	if deliveryScope == domain.ScopeAllMessages {
		count := 0
		for _, m := range r.Members {
			if m.Kind == domain.ActorBot && m.ID != botID && m.DeliveryScope == domain.ScopeAllMessages {
				count++
			}
		}
		if count >= k.cfg.MaxAllMessagesBotsPerRoom {
			return domain.Room{}, domain.RoomEvent{}, domain.ErrAllMessagesBotCapReached
		}
	}

	botName := existingMember.Name
	ownerID := existingMember.OwnerUserID
	approvalReq := existingMember.OwnerApprovalRequired
	online := existingMember.Online
	if botFound {
		botName = botAcc.Name
		ownerID = botAcc.OwnerUserID
		approvalReq = botAcc.OwnerApprovalRequired
		online = botAcc.Online
	}

	newMember := domain.RoomMember{
		ID:                    botID,
		Name:                  botName,
		Kind:                  domain.ActorBot,
		OwnerUserID:           ownerID,
		DeliveryScope:         deliveryScope,
		AppCapability:         appCap,
		OwnerApprovalRequired: approvalReq,
		Online:                online,
	}

	updated := false
	for i := range r.Members {
		if r.Members[i].ID == botID {
			r.Members[i] = newMember
			updated = true
			break
		}
	}
	actionDesc := "已加入群聊"
	if updated {
		actionDesc = fmt.Sprintf("权限已更新为 %s / %s", deliveryScope, appCap)
	} else {
		r.Members = append(r.Members, newMember)
	}

	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}

	noticeEv, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventSystemNotice,
		ActorID:     "system",
		ActorName:   "系统",
		ActorKind:   domain.ActorSystem,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"text":           fmt.Sprintf("管理员调整了「%s」：%s", botName, actionDesc),
			"bot_id":         botID,
			"delivery_scope": deliveryScope,
			"app_capability": appCap,
		},
	})
	if err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}
	return sanitizeOutboundRoom(r), noticeEv, nil
}

func (k *Kernel) RemoveRoomBot(ctx context.Context, wsID, roomID, adminID, botID string) (domain.Room, domain.RoomEvent, error) {
	wsID = normWS(wsID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}
	if !ok {
		return domain.Room{}, domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	if !isAdmin(r, adminID) {
		return domain.Room{}, domain.RoomEvent{}, domain.ErrNotRoomAdmin
	}
	botMember, exists := findBotMember(r, botID)
	if !exists {
		return domain.Room{}, domain.RoomEvent{}, domain.ErrBotNotFound
	}
	removeBotFromRoom(&r, botID)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}
	noticeEv, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventSystemNotice,
		ActorID:     "system",
		ActorName:   "系统",
		ActorKind:   domain.ActorSystem,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"text":   fmt.Sprintf("管理员已将「%s」移出群聊", botMember.Name),
			"bot_id": botID,
		},
	})
	if err != nil {
		return domain.Room{}, domain.RoomEvent{}, err
	}
	return sanitizeOutboundRoom(r), noticeEv, nil
}

func (k *Kernel) SetBotOnline(ctx context.Context, botID string, online bool) {
	bot, ok, err := k.drivers.Store.GetBot(ctx, botID)
	if err != nil || !ok {
		return
	}
	if bot.Online == online {
		return
	}
	bot.Online = online
	bot.UpdatedAtMs = time.Now().UnixMilli()
	_ = k.drivers.Store.SaveBot(ctx, bot)

	rooms, err := k.drivers.Store.ListRooms(ctx, "ws_default")
	if err != nil {
		return
	}
	for _, r := range rooms {
		if _, has := findBotMember(r, botID); !has {
			continue
		}
		k.locks.Lock(r.WorkspaceID, r.RoomID)
		fresh, ok, err := k.drivers.Store.GetRoom(ctx, r.WorkspaceID, r.RoomID)
		if err == nil && ok {
			for i := range fresh.Members {
				if fresh.Members[i].ID == botID && fresh.Members[i].Kind == domain.ActorBot {
					fresh.Members[i].Online = online
				}
			}
			_ = k.drivers.Store.SaveRoom(ctx, fresh)
		}
		k.locks.Unlock(r.WorkspaceID, r.RoomID)
	}
}

func removeBotFromRoom(r *domain.Room, botID string) {
	filtered := make([]domain.RoomMember, 0, len(r.Members))
	for _, m := range r.Members {
		if m.ID != botID {
			filtered = append(filtered, m)
		}
	}
	r.Members = filtered
	for appID, spec := range r.Apps {
		spec.AuthorizedWriterBots = removeString(spec.AuthorizedWriterBots, botID)
		spec.MaintainerBots = removeString(spec.MaintainerBots, botID)
		r.Apps[appID] = spec
	}
}

func removeString(in []string, target string) []string {
	if len(in) == 0 || !slices.Contains(in, target) {
		return in
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != target {
			out = append(out, s)
		}
	}
	return out
}
