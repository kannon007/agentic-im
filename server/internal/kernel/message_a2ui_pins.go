package kernel

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func normalizeAndValidateMessageA2UI(raw map[string]any) (map[string]any, error) {
	if raw == nil {
		return nil, errors.New("a2ui payload cannot be nil")
	}
	rawTmpl, exists := raw["template"]
	if !exists || rawTmpl == nil {
		return nil, errors.New("a2ui.template is required")
	}
	tmpl, ok := rawTmpl.(map[string]any)
	if !ok {
		return nil, errors.New("a2ui.template must be an object")
	}
	if err := validateA2UITemplate(tmpl); err != nil {
		return nil, err
	}

	var dataMap map[string]any
	if rawData, hasData := raw["data"]; hasData && rawData != nil {
		dm, ok := rawData.(map[string]any)
		if !ok {
			return nil, errors.New("a2ui.data must be an object")
		}
		dataMap = deepCloneMap(dm)
	} else {
		dataMap = map[string]any{}
	}

	version := int64(1)
	if rawVer, hasVer := raw["version"]; hasVer && rawVer != nil {
		if f, isFloat := rawVer.(float64); isFloat && f != float64(int64(f)) {
			return nil, errors.New("a2ui.version must be a positive integer")
		}
		parsed, ok := toInt64(rawVer)
		if !ok || parsed < 0 {
			return nil, errors.New("a2ui.version must be a positive integer")
		}
		if parsed > 0 {
			version = parsed
		}
	}

	if rawExp, hasExp := raw["expires_at_ms"]; hasExp && rawExp != nil {
		if f, isFloat := rawExp.(float64); isFloat && f != float64(int64(f)) {
			return nil, errors.New("a2ui.expires_at_ms must be a non-negative integer")
		}
		parsedExp, ok := toInt64(rawExp)
		if !ok || parsedExp < 0 {
			return nil, errors.New("a2ui.expires_at_ms must be a non-negative integer")
		}
		raw["expires_at_ms"] = parsedExp
	}

	out := deepCloneMap(raw)
	out["template"] = deepCloneMap(tmpl)
	out["data"] = dataMap
	out["version"] = version
	return out, nil
}

func extractMessageA2UIFromInput(topA2UI, extra map[string]any) (map[string]any, error) {
	if topA2UI != nil {
		return normalizeAndValidateMessageA2UI(topA2UI)
	}
	if extra != nil {
		if raw, exists := extra["a2ui"]; exists && raw != nil {
			m, ok := raw.(map[string]any)
			if !ok {
				return nil, errors.New("a2ui must be an object")
			}
			return normalizeAndValidateMessageA2UI(m)
		}
	}
	return nil, nil
}

func applyMessageA2UIOverlay(evs []domain.RoomEvent, overlays map[int64]map[string]any) []domain.RoomEvent {
	if len(overlays) == 0 || len(evs) == 0 {
		return evs
	}
	out := make([]domain.RoomEvent, len(evs))
	for i, ev := range evs {
		if ev.Kind == domain.EventChatMessage {
			if recalled, _ := ev.Payload["recalled"].(bool); !recalled {
				if patched, ok := overlays[ev.Seq]; ok && patched != nil {
					p := clonePayload(ev.Payload)
					p["a2ui"] = deepCloneMap(patched)
					ev.Payload = p
				}
			}
		}
		out[i] = ev
	}
	return out
}

func pruneExpiredMessageA2UI(overlays map[int64]map[string]any, nowMs int64, maxEntries int) map[int64]map[string]any {
	if len(overlays) == 0 {
		return nil
	}
	for seq, a2ui := range overlays {
		if a2ui == nil {
			delete(overlays, seq)
			continue
		}
		if expMs, ok := toInt64(a2ui["expires_at_ms"]); ok && expMs > 0 && nowMs >= expMs {
			delete(overlays, seq)
		}
	}
	if maxEntries > 0 && len(overlays) > maxEntries {
		seqs := make([]int64, 0, len(overlays))
		for seq := range overlays {
			seqs = append(seqs, seq)
		}
		sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
		excess := len(seqs) - maxEntries
		for i := 0; i < excess; i++ {
			delete(overlays, seqs[i])
		}
	}
	if len(overlays) == 0 {
		return nil
	}
	return overlays
}

type TriggerMessageA2UIActionInput struct {
	WorkspaceID string
	RoomID      string
	TargetSeq   int64
	ActorID     string
	ActorName   string
	ActorKind   domain.ActorKind
	ViaAgentID  string
	Action      string
	Payload     map[string]any
}

// TriggerMessageA2UIAction validates an inline A2UI user action and dispatches a Seq=0
// EventA2UIMessageAction directly to the authoring Bot without appending to EventStore
// or advancing room.LastSeq.
func (k *Kernel) TriggerMessageA2UIAction(ctx context.Context, in TriggerMessageA2UIActionInput) (domain.RoomEvent, bool, error) {
	wsID := normWS(in.WorkspaceID)
	action := strings.TrimSpace(in.Action)
	if action == "" || len(action) > maxA2UIActionLen {
		return domain.RoomEvent{}, false, fmt.Errorf("action must be a non-empty string up to %d characters", maxA2UIActionLen)
	}
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorHuman
	}

	k.locks.RLock(wsID, in.RoomID)
	defer k.locks.RUnlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if !ok {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.RoomEvent{}, false, domain.ErrRoomDissolved
	}
	if _, isMember := findMember(r, in.ActorID); !isMember {
		return domain.RoomEvent{}, false, domain.ErrNotRoomMember
	}
	if in.ViaAgentID != "" {
		if err := k.validateDelegationReply(ctx, in.ActorID, in.ViaAgentID, in.RoomID); err != nil {
			return domain.RoomEvent{}, false, err
		}
	}
	if in.TargetSeq <= 0 {
		return domain.RoomEvent{}, false, domain.ErrEventNotFound
	}

	targetEv, err := k.loadSingleEvent(ctx, wsID, in.RoomID, in.TargetSeq)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if targetEv == nil {
		return domain.RoomEvent{}, false, domain.ErrEventNotFound
	}
	if targetEv.Kind != domain.EventChatMessage {
		return domain.RoomEvent{}, false, errors.New("only chat.message events support a2ui actions")
	}
	alreadyRecalled, _, _, err := k.lookupRoomMsgMeta(ctx, wsID, in.RoomID, in.TargetSeq, r.LastSeq)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if alreadyRecalled {
		return domain.RoomEvent{}, false, domain.ErrAlreadyRecalled
	}

	var currentA2UI map[string]any
	if patched, ok := r.MessageA2UI[in.TargetSeq]; ok && patched != nil {
		currentA2UI = patched
	} else if raw, ok := targetEv.Payload["a2ui"].(map[string]any); ok && raw != nil {
		currentA2UI = raw
	}
	if currentA2UI == nil {
		return domain.RoomEvent{}, false, errors.New("target message does not contain an a2ui payload")
	}
	if expMs, ok := toInt64(currentA2UI["expires_at_ms"]); ok && expMs > 0 && time.Now().UnixMilli() >= expMs {
		return domain.RoomEvent{}, false, domain.ErrCardExpired
	}
	currentVersion, ok := toInt64(currentA2UI["version"])
	if !ok || currentVersion < 1 {
		currentVersion = 1
	}

	actorName := memberName(r, in.ActorID)
	if actorName == in.ActorID && in.ActorName != "" {
		actorName = in.ActorName
	}
	actionPayload := deepCloneMap(in.Payload)
	if actionPayload == nil {
		actionPayload = map[string]any{}
	}
	targetSeq := in.TargetSeq
	hopCount := 0
	if in.ActorKind == domain.ActorBot {
		hopCount = 1
	}
	actionEv := domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		Seq:         0,
		Kind:        domain.EventA2UIMessageAction,
		ActorID:     in.ActorID,
		ActorName:   actorName,
		ActorKind:   in.ActorKind,
		ViaAgentID:  in.ViaAgentID,
		OwnerGate:   domain.GateNotApplicable,
		HopCount:    hopCount,
		ReplyToSeq:  &targetSeq,
		CreatedAtMs: time.Now().UnixMilli(),
		Payload: map[string]any{
			"target_seq":     in.TargetSeq,
			"action":         action,
			"action_payload": actionPayload,
			"actor_id":       in.ActorID,
			"actor_name":     actorName,
			"target_bot_id":  targetEv.ActorID,
			"a2ui_version":   currentVersion,
		},
	}

	dispatched := false
	if targetEv.ActorKind == domain.ActorBot {
		if bot, ok := findBotMember(r, targetEv.ActorID); ok {
			k.publishBotDelivery(r, bot, domain.BotDelivery{
				BotID:       bot.ID,
				RoomID:      r.RoomID,
				IsMentioned: true,
				IsOwner:     bot.OwnerUserID != "" && in.ActorID == bot.OwnerUserID,
				Event:       actionEv,
			})
			dispatched = true
		}
	}
	return actionEv, dispatched, nil
}

type PatchMessageA2UIInput struct {
	WorkspaceID     string
	RoomID          string
	TargetSeq       int64
	ActorID         string
	ActorName       string
	ActorKind       domain.ActorKind
	ViaAgentID      string
	Data            map[string]any
	Template        map[string]any
	ExpectedVersion *int64
}

// PatchMessageA2UIData updates an inline A2UI message's data (and optional validated template)
// in place with CAS expected_version enforcement, persists the latest overlay on Room, and
// broadcasts a Seq=0 state_only EventA2UIMessagePatched frame with 0 room.LastSeq growth.
func (k *Kernel) PatchMessageA2UIData(ctx context.Context, in PatchMessageA2UIInput) (domain.RoomEvent, map[string]any, error) {
	wsID := normWS(in.WorkspaceID)
	if in.Data == nil && in.Template == nil {
		return domain.RoomEvent{}, nil, errors.New("data or template is required")
	}
	if in.Template != nil {
		if err := validateA2UITemplate(in.Template); err != nil {
			return domain.RoomEvent{}, nil, err
		}
	}
	if in.ViaAgentID != "" {
		return domain.RoomEvent{}, nil, domain.ErrHumanOnlyAction
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, nil, err
	}
	if !ok {
		return domain.RoomEvent{}, nil, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return domain.RoomEvent{}, nil, domain.ErrRoomDissolved
	}
	member, isMember := findMember(r, in.ActorID)
	if !isMember {
		return domain.RoomEvent{}, nil, domain.ErrNotRoomMember
	}
	if in.ActorKind == "" {
		if member.Kind != "" {
			in.ActorKind = member.Kind
		} else {
			in.ActorKind = domain.ActorHuman
		}
	}
	if in.TargetSeq <= 0 {
		return domain.RoomEvent{}, nil, domain.ErrEventNotFound
	}

	targetEv, err := k.loadSingleEvent(ctx, wsID, in.RoomID, in.TargetSeq)
	if err != nil {
		return domain.RoomEvent{}, nil, err
	}
	if targetEv == nil {
		return domain.RoomEvent{}, nil, domain.ErrEventNotFound
	}
	if targetEv.Kind != domain.EventChatMessage {
		return domain.RoomEvent{}, nil, errors.New("only chat.message events support a2ui-data patch")
	}
	alreadyRecalled, _, _, err := k.lookupRoomMsgMeta(ctx, wsID, in.RoomID, in.TargetSeq, r.LastSeq)
	if err != nil {
		return domain.RoomEvent{}, nil, err
	}
	if alreadyRecalled {
		return domain.RoomEvent{}, nil, domain.ErrAlreadyRecalled
	}
	if targetEv.ActorID != in.ActorID && !isAdmin(r, in.ActorID) {
		return domain.RoomEvent{}, nil, domain.ErrForbiddenEdit
	}

	var currentA2UI map[string]any
	if patched, ok := r.MessageA2UI[in.TargetSeq]; ok && patched != nil {
		currentA2UI = patched
	} else if raw, ok := targetEv.Payload["a2ui"].(map[string]any); ok && raw != nil {
		currentA2UI = raw
	}
	if currentA2UI == nil {
		return domain.RoomEvent{}, nil, errors.New("target message does not contain an a2ui payload")
	}

	prevVersion, ok := toInt64(currentA2UI["version"])
	if !ok || prevVersion < 1 {
		prevVersion = 1
	}
	if in.ExpectedVersion != nil && *in.ExpectedVersion != prevVersion {
		return domain.RoomEvent{}, nil, domain.ErrVersionConflict
	}

	updatedA2UI := deepCloneMap(currentA2UI)
	if in.Data != nil {
		updatedA2UI["data"] = deepCloneMap(in.Data)
	} else if _, exists := updatedA2UI["data"]; !exists {
		updatedA2UI["data"] = map[string]any{}
	}
	if in.Template != nil {
		updatedA2UI["template"] = deepCloneMap(in.Template)
	}
	updatedA2UI["version"] = prevVersion + 1

	now := time.Now().UnixMilli()
	if r.MessageA2UI == nil {
		r.MessageA2UI = make(map[int64]map[string]any)
	}
	r.MessageA2UI[in.TargetSeq] = updatedA2UI
	r.MessageA2UI = pruneExpiredMessageA2UI(r.MessageA2UI, now, maxMessageA2UIOverlays)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, nil, err
	}

	actorName := memberName(r, in.ActorID)
	if actorName == in.ActorID && in.ActorName != "" {
		actorName = in.ActorName
	}
	targetSeq := in.TargetSeq
	patchedEv := domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		Seq:         0,
		Kind:        domain.EventA2UIMessagePatched,
		ActorID:     in.ActorID,
		ActorName:   actorName,
		ActorKind:   in.ActorKind,
		OwnerGate:   domain.GateNotApplicable,
		HopCount:    1,
		ReplyToSeq:  &targetSeq,
		CreatedAtMs: now,
		Payload: map[string]any{
			"target_seq": in.TargetSeq,
			"a2ui":       deepCloneMap(updatedA2UI),
			"state_only": true,
		},
	}
	k.publishRoomEventAsync(patchedEv)
	return patchedEv, deepCloneMap(updatedA2UI), nil
}

func clonePinnedMessages(in []domain.PinnedMessage) []domain.PinnedMessage {
	if len(in) == 0 {
		return []domain.PinnedMessage{}
	}
	out := make([]domain.PinnedMessage, len(in))
	copy(out, in)
	return out
}

func cleanPinLabel(raw string) string {
	s := strings.Join(strings.Fields(raw), " ")
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) > maxPinLabelRunes {
		return string(runes[:maxPinLabelRunes])
	}
	return s
}

func derivePinLabel(label string, ev domain.RoomEvent, editedText string, hasEditedText bool, a2uiOverlay map[string]any) string {
	if s := cleanPinLabel(label); s != "" {
		return s
	}
	if hasEditedText {
		if s := cleanPinLabel(editedText); s != "" {
			return s
		}
	} else if txt, _ := ev.Payload["text"].(string); txt != "" {
		if s := cleanPinLabel(txt); s != "" {
			return s
		}
	}
	a2ui := a2uiOverlay
	if a2ui == nil {
		a2ui, _ = ev.Payload["a2ui"].(map[string]any)
	}
	if a2ui != nil {
		if data, ok := a2ui["data"].(map[string]any); ok {
			if title, _ := data["title"].(string); title != "" {
				if s := cleanPinLabel(title); s != "" {
					return s
				}
			}
		}
	}
	if att, ok := ev.Payload["attachment"].(map[string]any); ok {
		if title, _ := att["title"].(string); title != "" {
			if s := cleanPinLabel(title); s != "" {
				return s
			}
		}
		if fn, _ := att["filename"].(string); fn != "" {
			if s := cleanPinLabel(fn); s != "" {
				return s
			}
		}
	}
	if title, _ := ev.Payload["title"].(string); title != "" {
		if s := cleanPinLabel(title); s != "" {
			return s
		}
	}
	return fmt.Sprintf("消息 #%d", ev.Seq)
}

func (k *Kernel) broadcastPinsUpdated(wsID, roomID, actorID, actorName string, actorKind domain.ActorKind, now int64, pins []domain.PinnedMessage) {
	hopCount := 0
	if actorKind == domain.ActorBot {
		hopCount = 1
	}
	ev := domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Seq:         0,
		Kind:        domain.EventRoomPinsUpdated,
		ActorID:     actorID,
		ActorName:   actorName,
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		HopCount:    hopCount,
		CreatedAtMs: now,
		Payload: map[string]any{
			"pinned_messages": clonePinnedMessages(pins),
			"state_only":      true,
		},
	}
	k.publishRoomEventAsync(ev)
}

// PinMessage pins an existing non-recalled message in a room (capped at maxPinnedMessagesPerRoom),
// persists the updated list on Room, and broadcasts a Seq=0 state_only EventRoomPinsUpdated frame
// with zero room.LastSeq growth. Room admins may pin any message; Bots may pin their own messages.
func (k *Kernel) PinMessage(ctx context.Context, wsID, roomID string, seq int64, label, actorID string, actorKind domain.ActorKind, expiresAtMsOpt ...int64) ([]domain.PinnedMessage, error) {
	wsID = normWS(wsID)
	var expiresAtMs int64
	if len(expiresAtMsOpt) > 0 {
		expiresAtMs = expiresAtMsOpt[0]
	}
	if expiresAtMs < 0 {
		return nil, errors.New("expires_at_ms must be non-negative")
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return nil, domain.ErrRoomDissolved
	}
	member, isMember := findMember(r, actorID)
	if !isMember {
		return nil, domain.ErrNotRoomMember
	}
	if actorKind == "" {
		if member.Kind != "" {
			actorKind = member.Kind
		} else {
			actorKind = domain.ActorHuman
		}
	}
	if seq <= 0 {
		return nil, domain.ErrEventNotFound
	}

	targetEv, err := k.loadSingleEvent(ctx, wsID, roomID, seq)
	if err != nil {
		return nil, err
	}
	if targetEv == nil {
		return nil, domain.ErrEventNotFound
	}
	alreadyRecalled, editedText, hasEditedText, err := k.lookupRoomMsgMeta(ctx, wsID, roomID, seq, r.LastSeq)
	if err != nil {
		return nil, err
	}
	if alreadyRecalled || targetEv.Kind == domain.EventChatRecalled {
		return nil, domain.ErrAlreadyRecalled
	}

	isBotActor := actorKind == domain.ActorBot || member.Kind == domain.ActorBot
	if !isAdmin(r, actorID) && !(isBotActor && targetEv.ActorID == actorID) {
		return nil, domain.ErrForbiddenGroupAction
	}

	now := time.Now().UnixMilli()
	if expiresAtMs > 0 && expiresAtMs <= now {
		return nil, errors.New("expires_at_ms must be in the future")
	}
	actorName := memberName(r, actorID)
	resolvedLabel := derivePinLabel(label, *targetEv, editedText, hasEditedText, r.MessageA2UI[seq])
	newPin := domain.PinnedMessage{
		Seq:          seq,
		Label:        resolvedLabel,
		PinnedBy:     actorID,
		PinnedByName: actorName,
		PinnedAtMs:   now,
		ExpiresAtMs:  expiresAtMs,
	}

	activeExisting := filterActivePins(r.PinnedMessages, now)
	updated := make([]domain.PinnedMessage, 0, min(len(activeExisting)+1, maxPinnedMessagesPerRoom))
	updated = append(updated, newPin)
	for _, p := range activeExisting {
		if p.Seq == seq {
			continue
		}
		if len(updated) >= maxPinnedMessagesPerRoom {
			break
		}
		updated = append(updated, p)
	}
	r.PinnedMessages = updated
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return nil, err
	}

	pinsSnapshot := clonePinnedMessages(r.PinnedMessages)
	k.broadcastPinsUpdated(wsID, roomID, actorID, actorName, actorKind, now, pinsSnapshot)
	return pinsSnapshot, nil
}

// UnpinMessage removes a pinned message from a room, persists on Room, and broadcasts
// a Seq=0 state_only EventRoomPinsUpdated frame with zero room.LastSeq growth.
// Allowed for room admins or the Bot that pinned or authored the target message.
func (k *Kernel) UnpinMessage(ctx context.Context, wsID, roomID string, seq int64, actorID string, actorKind domain.ActorKind) ([]domain.PinnedMessage, error) {
	wsID = normWS(wsID)

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrRoomNotFound
	}
	if r.Dissolved {
		return nil, domain.ErrRoomDissolved
	}
	member, isMember := findMember(r, actorID)
	if !isMember {
		return nil, domain.ErrNotRoomMember
	}
	if actorKind == "" {
		if member.Kind != "" {
			actorKind = member.Kind
		} else {
			actorKind = domain.ActorHuman
		}
	}
	if seq <= 0 {
		return nil, domain.ErrEventNotFound
	}

	idx := -1
	for i, p := range r.PinnedMessages {
		if p.Seq == seq {
			idx = i
			break
		}
	}

	allowed := isAdmin(r, actorID)
	if !allowed && (actorKind == domain.ActorBot || member.Kind == domain.ActorBot) {
		if idx >= 0 && r.PinnedMessages[idx].PinnedBy == actorID {
			allowed = true
		} else {
			evs, err := k.drivers.Store.LoadEvents(ctx, wsID, roomID, seq-1, 1)
			if err != nil {
				return nil, err
			}
			if len(evs) > 0 && evs[0].Seq == seq && evs[0].ActorID == actorID {
				allowed = true
			}
		}
	}
	if !allowed {
		return nil, domain.ErrForbiddenGroupAction
	}

	if idx < 0 {
		return clonePinnedMessages(filterActivePins(r.PinnedMessages, time.Now().UnixMilli())), nil
	}

	now := time.Now().UnixMilli()
	remaining := make([]domain.PinnedMessage, 0, len(r.PinnedMessages))
	for i, p := range r.PinnedMessages {
		if i == idx || (p.ExpiresAtMs > 0 && now >= p.ExpiresAtMs) {
			continue
		}
		remaining = append(remaining, p)
	}
	if len(remaining) == 0 {
		r.PinnedMessages = nil
	} else {
		r.PinnedMessages = remaining
	}
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return nil, err
	}

	pinsSnapshot := clonePinnedMessages(r.PinnedMessages)
	k.broadcastPinsUpdated(wsID, roomID, actorID, memberName(r, actorID), actorKind, now, pinsSnapshot)
	return pinsSnapshot, nil
}
