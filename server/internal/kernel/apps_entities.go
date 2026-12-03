package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func (k *Kernel) pushUndoEntry(rk string, entry patchHistoryEntry) {
	k.undoMu.Lock()
	defer k.undoMu.Unlock()
	stack := append(k.undoStacks[rk], entry)
	if len(stack) > maxUndoStackPerRoom {
		excess := len(stack) - maxUndoStackPerRoom
		copy(stack, stack[excess:])
		clear(stack[maxUndoStackPerRoom:])
		stack = stack[:maxUndoStackPerRoom]
	}
	k.undoStacks[rk] = stack
}

func (k *Kernel) GetAppEntities(ctx context.Context, wsID, roomID, appID, actorID string) (domain.AppSpec, []domain.AppEntity, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.AppSpec{}, nil, err
	}
	if !ok {
		return domain.AppSpec{}, nil, domain.ErrRoomNotFound
	}
	if actorID != "" {
		if _, isMember := findMember(r, actorID); !isMember {
			return domain.AppSpec{}, nil, domain.ErrNotRoomMember
		}
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.AppSpec{}, nil, domain.ErrAppNotFound
	}
	return spec, cloneEntities(filterActiveEntities(r.AppEntities[appID], time.Now().UnixMilli())), nil
}

type UpsertEntityInput struct {
	WorkspaceID      string
	RoomID           string
	AppID            string
	ActorID          string
	ActorKind        domain.ActorKind
	Entity           domain.AppEntity
	ExpectedVersion  *int
	MicroCapsuleText string
	ClientMsgID      string
}

func (k *Kernel) UpsertAppEntity(ctx context.Context, in UpsertEntityInput) (domain.RoomEvent, domain.AppEntity, bool, error) {
	wsID := normWS(in.WorkspaceID)
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorBot
	}

	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, in.Entity, true, nil
		}
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrRoomNotFound
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, in.Entity, true, nil
		}
	}

	spec, exists := r.Apps[in.AppID]
	if !exists {
		return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrAppNotFound
	}
	member, isMember := findMember(r, in.ActorID)
	if !isMember {
		return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrNotRoomMember
	}

	isAuthorizedBot := false
	botOwner := ""
	if in.ActorKind == domain.ActorBot || member.Kind == domain.ActorBot {
		if !slices.Contains(spec.AuthorizedWriterBots, in.ActorID) {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrUnauthorizedBotWriter
		}
		if member.AppCapability == domain.AppCapNone {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrUnauthorizedBotWriter
		}
		isAuthorizedBot = true
		botOwner = member.OwnerUserID
	}

	now := time.Now().UnixMilli()
	entities := filterActiveEntities(r.AppEntities[in.AppID], now)
	prevSnapshot := cloneEntities(entities)
	ent := in.Entity
	if ent.ExpiresAtMs < 0 {
		return domain.RoomEvent{}, domain.AppEntity{}, false, errors.New("expires_at_ms must be non-negative")
	}
	ent.AppID = in.AppID
	ent.UpdatedAtMs = now
	if ent.Fields == nil {
		ent.Fields = make(map[string]any)
	}
	if ent.Status == "" {
		ent.Status = spec.FSM.Initial
	}
	ent.Fields["status"] = ent.Status

	ent.EntityID = strings.TrimSpace(ent.EntityID)
	if ent.EntityID == "" {
		if idRaw, _, err := auth.GenerateKey("ent_"); err == nil && len(idRaw) >= 16 {
			ent.EntityID = idRaw[:16]
		} else {
			ent.EntityID = fmt.Sprintf("ent_%x", time.Now().UnixNano())
		}
	}

	targetIdx := -1
	for i := range entities {
		if entities[i].EntityID == ent.EntityID {
			targetIdx = i
			break
		}
	}
	var prevStatus string
	if targetIdx >= 0 {
		if in.ExpectedVersion != nil && *in.ExpectedVersion != entities[targetIdx].Version {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrVersionConflict
		}
		if err := domain.ValidateFSMTransition(spec, entities[targetIdx], ent.Status, in.ActorID, isAdmin(r, in.ActorID), isAuthorizedBot, botOwner); err != nil {
			return domain.RoomEvent{}, domain.AppEntity{}, false, err
		}
		prevStatus = entities[targetIdx].Status
		if ent.CreatorID == "" {
			ent.CreatorID = entities[targetIdx].CreatorID
		}
		if ent.CreatorName == "" {
			ent.CreatorName = entities[targetIdx].CreatorName
		}
		if ent.ExpiresAtMs == 0 {
			ent.ExpiresAtMs = entities[targetIdx].ExpiresAtMs
		}
		if ent.SourceSeq == 0 {
			ent.SourceSeq = entities[targetIdx].SourceSeq
		}
		ent.Version = entities[targetIdx].Version + 1
	} else {
		if in.ExpectedVersion != nil && *in.ExpectedVersion != 0 {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrVersionConflict
		}
		if ent.CreatorID == "" {
			ent.CreatorID = in.ActorID
		}
		if ent.CreatorName == "" {
			ent.CreatorName = memberName(r, in.ActorID)
		}
		ent.Version = 1
	}
	rawEnt, err := json.Marshal(ent)
	if err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}
	if len(rawEnt) > maxAppEntityBytes {
		return domain.RoomEvent{}, domain.AppEntity{}, false, fmt.Errorf("app entity exceeds max size of %d bytes", maxAppEntityBytes)
	}
	if targetIdx >= 0 {
		entities[targetIdx] = ent
	} else {
		entities = append([]domain.AppEntity{ent}, entities...)
	}
	r.AppEntities[in.AppID] = entities
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}

	// State-only refresh: silent in-place field update on an existing entity with no
	// micro-capsule and no FSM status transition. Overwrites Room.AppEntities in O(1)
	// space and publishes a lightweight Seq=0 real-time event without appending to
	// EventStore, advancing room.Seq/user_pts, or polluting undoStacks.
	isStateOnlyRefresh := targetIdx >= 0 && in.MicroCapsuleText == "" && prevStatus == ent.Status
	if isStateOnlyRefresh {
		stateEv := domain.RoomEvent{
			WorkspaceID: wsID,
			RoomID:      in.RoomID,
			Seq:         0,
			ClientMsgID: in.ClientMsgID,
			Kind:        domain.EventAppStatePatched,
			ActorID:     in.ActorID,
			ActorName:   memberName(r, in.ActorID),
			ActorKind:   in.ActorKind,
			OwnerGate:   domain.GateNotApplicable,
			HopCount:    1,
			CreatedAtMs: now,
			Payload: map[string]any{
				"app_id":     in.AppID,
				"entity_id":  ent.EntityID,
				"entity":     ent,
				"state_only": true,
			},
		}
		if stateEv.ClientMsgID != "" {
			if raw, err := json.Marshal(stateEv); err == nil {
				_ = k.drivers.Cache.Set(ctx, idemCacheKey(stateEv.WorkspaceID, stateEv.RoomID, stateEv.ActorID, stateEv.ClientMsgID), raw, 10*time.Minute)
			}
		}
		k.publishRoomEventAsync(stateEv)
		return stateEv, ent, false, nil
	}

	var capsule *domain.MicroCapsule
	if in.MicroCapsuleText != "" {
		capsule = &domain.MicroCapsule{
			AppID:    in.AppID,
			EntityID: ent.EntityID,
			Text:     in.MicroCapsuleText,
		}
	}
	var replyTo *int64
	if ent.SourceSeq > 0 {
		s := ent.SourceSeq
		replyTo = &s
	}

	ev, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID:  wsID,
		RoomID:       in.RoomID,
		ClientMsgID:  in.ClientMsgID,
		Kind:         domain.EventAppStatePatched,
		ActorID:      in.ActorID,
		ActorName:    memberName(r, in.ActorID),
		ActorKind:    in.ActorKind,
		OwnerGate:    domain.GateNotApplicable,
		HopCount:     1,
		ReplyToSeq:   replyTo,
		MicroCapsule: capsule,
		Payload: map[string]any{
			"app_id":    in.AppID,
			"entity_id": ent.EntityID,
			"entity":    ent,
		},
	})
	if err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}
	if dedup {
		return ev, ent, true, nil
	}
	rk := roomKey(wsID, in.RoomID)
	k.pushUndoEntry(rk, patchHistoryEntry{
		AppID:        in.AppID,
		PatchSeq:     ev.Seq,
		PrevEntities: prevSnapshot,
	})
	return ev, ent, false, nil
}

// UpsertAppEntityByBot preserves the clean helper signature for bots.
func (k *Kernel) UpsertAppEntityByBot(
	ctx context.Context,
	workspaceID, roomID, appID, botID string,
	entity domain.AppEntity,
	microCapsuleText string,
) (domain.RoomEvent, error) {
	ev, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
		WorkspaceID:      workspaceID,
		RoomID:           roomID,
		AppID:            appID,
		ActorID:          botID,
		ActorKind:        domain.ActorBot,
		Entity:           entity,
		MicroCapsuleText: microCapsuleText,
	})
	return ev, err
}

func (k *Kernel) DeleteAppEntity(ctx context.Context, wsID, roomID, appID, entityID, actorID string, actorKind domain.ActorKind) (domain.RoomEvent, error) {
	wsID = normWS(wsID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	member, isMember := findMember(r, actorID)
	if !isMember {
		return domain.RoomEvent{}, domain.ErrNotRoomMember
	}
	if actorKind == "" {
		if member.Kind != "" {
			actorKind = member.Kind
		} else {
			actorKind = domain.ActorHuman
		}
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.RoomEvent{}, domain.ErrAppNotFound
	}

	entities := r.AppEntities[appID]
	targetIdx := -1
	for i := range entities {
		if entities[i].EntityID == entityID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return domain.RoomEvent{}, domain.ErrEntityNotFound
	}
	ent := entities[targetIdx]

	deleteRoles := spec.RBAC.Delete
	if len(deleteRoles) == 0 {
		deleteRoles = []string{"creator", "room_admin"}
	}
	allowed := false
	for _, role := range deleteRoles {
		switch role {
		case "room_admin":
			if isAdmin(r, actorID) {
				allowed = true
			}
		case "creator":
			if actorID != "" && ent.CreatorID == actorID {
				allowed = true
			}
		case "authorized_bot":
			if (actorKind == domain.ActorBot || member.Kind == domain.ActorBot) &&
				member.AppCapability != domain.AppCapNone &&
				slices.Contains(spec.AuthorizedWriterBots, actorID) {
				allowed = true
			}
		case "any_member":
			allowed = true
		}
		if allowed {
			break
		}
	}
	if !allowed {
		return domain.RoomEvent{}, domain.ErrForbiddenTransition
	}

	now := time.Now().UnixMilli()
	remaining := append(entities[:targetIdx], entities[targetIdx+1:]...)
	r.AppEntities[appID] = filterActiveEntities(remaining, now)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, err
	}

	stateEv := domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Seq:         0,
		Kind:        domain.EventAppStatePatched,
		ActorID:     actorID,
		ActorName:   memberName(r, actorID),
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		HopCount:    1,
		CreatedAtMs: now,
		Payload: map[string]any{
			"app_id":     appID,
			"entity_id":  entityID,
			"deleted":    true,
			"state_only": true,
		},
	}
	k.publishRoomEventAsync(stateEv)
	return stateEv, nil
}

func (k *Kernel) TransitionEntity(ctx context.Context, workspaceID, roomID, appID, entityID, nextStatus, actorID string, expectedVersion *int) (domain.RoomEvent, error) {
	wsID := normWS(workspaceID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.RoomEvent{}, domain.ErrAppNotFound
	}
	entities := r.AppEntities[appID]
	targetIdx := -1
	for i := range entities {
		if entities[i].EntityID == entityID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return domain.RoomEvent{}, domain.ErrEntityNotFound
	}
	ent := entities[targetIdx]
	if expectedVersion != nil && *expectedVersion != ent.Version {
		return domain.RoomEvent{}, domain.ErrVersionConflict
	}

	admin := isAdmin(r, actorID)
	isAuthorizedBot := slices.Contains(spec.AuthorizedWriterBots, actorID)
	botOwner := ""
	actorKind := domain.ActorHuman
	if b, hasBot := findBotMember(r, actorID); hasBot {
		botOwner = b.OwnerUserID
		actorKind = domain.ActorBot
	}
	if err := domain.ValidateFSMTransition(spec, ent, nextStatus, actorID, admin, isAuthorizedBot, botOwner); err != nil {
		return domain.RoomEvent{}, err
	}

	prevSnapshot := cloneEntities(entities)
	entities[targetIdx].Status = nextStatus
	if entities[targetIdx].Fields == nil {
		entities[targetIdx].Fields = make(map[string]any)
	}
	entities[targetIdx].Fields["status"] = nextStatus
	entities[targetIdx].Version++
	entities[targetIdx].UpdatedAtMs = time.Now().UnixMilli()
	r.AppEntities[appID] = entities
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, err
	}

	var replyTo *int64
	if ent.SourceSeq > 0 {
		s := ent.SourceSeq
		replyTo = &s
	}
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventAppStatePatched,
		ActorID:     actorID,
		ActorName:   memberName(r, actorID),
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		ReplyToSeq:  replyTo,
		Payload: map[string]any{
			"app_id":      appID,
			"entity_id":   entityID,
			"next_status": nextStatus,
			"entity":      entities[targetIdx],
		},
	})
	if err != nil {
		return domain.RoomEvent{}, err
	}
	rk := roomKey(wsID, roomID)
	k.pushUndoEntry(rk, patchHistoryEntry{
		AppID:        appID,
		PatchSeq:     ev.Seq,
		PrevEntities: prevSnapshot,
	})
	return ev, nil
}

func (k *Kernel) UndoLastAppPatch(ctx context.Context, workspaceID, roomID, appID, actorID string) (domain.RoomEvent, error) {
	wsID := normWS(workspaceID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	rk := roomKey(wsID, roomID)
	k.undoMu.Lock()
	stack := k.undoStacks[rk]
	idx := -1
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].AppID == appID {
			idx = i
			break
		}
	}
	if idx < 0 {
		k.undoMu.Unlock()
		return domain.RoomEvent{}, domain.ErrNothingToUndo
	}
	entry := stack[idx]
	k.undoStacks[rk] = append(stack[:idx], stack[idx+1:]...)
	k.undoMu.Unlock()

	r.AppEntities[appID] = cloneEntities(entry.PrevEntities)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, err
	}
	revertedSeq := entry.PatchSeq
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventAppStateReverted,
		ActorID:     actorID,
		ActorName:   memberName(r, actorID),
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		ReplyToSeq:  &revertedSeq,
		Payload: map[string]any{
			"app_id":       appID,
			"reverted_seq": entry.PatchSeq,
		},
	})
	return ev, err
}
