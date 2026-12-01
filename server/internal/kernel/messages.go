package kernel

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

type RecallMessageInput struct {
	WorkspaceID string
	RoomID      string
	TargetSeq   int64
	ActorID     string
	ActorKind   domain.ActorKind
	ViaAgentID  string
	ClientMsgID string
}

type EditMessageInput struct {
	WorkspaceID string
	RoomID      string
	TargetSeq   int64
	ActorID     string
	ActorKind   domain.ActorKind
	ViaAgentID  string
	Text        string
	ClientMsgID string
}

type SearchMessagesInput struct {
	WorkspaceID     string
	RoomID          string
	RequesterID     string
	RequesterKind   domain.ActorKind
	IsDelegated     bool
	CanReadAllRooms bool
	AllowedRoomIDs  []string
	Query           string
	FilterActorID   string
	Kind            domain.EventKind
	Limit           int
}

type SearchMessageResult struct {
	WorkspaceID string           `json:"workspace_id"`
	RoomID      string           `json:"room_id"`
	RoomName    string           `json:"room_name,omitempty"`
	Seq         int64            `json:"seq"`
	EventID     string           `json:"event_id"`
	Kind        domain.EventKind `json:"kind"`
	ActorID     string           `json:"actor_id"`
	ActorName   string           `json:"actor_name,omitempty"`
	ActorKind   domain.ActorKind `json:"actor_kind"`
	CreatedAtMs int64            `json:"created_at_ms"`
	Text        string           `json:"text"`
	Edited      bool             `json:"edited,omitempty"`
	Event       domain.RoomEvent `json:"event"`
}

type recallInfo struct {
	RecalledBy     string
	RecalledByName string
	RecalledAtMs   int64
}

type editInfo struct {
	Text       string
	EditedBy   string
	EditedAtMs int64
}

func clonePayload(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// applyRecallAndEditOverlays applies silent chat.recalled and chat.edited events from
// both the primary page and any newer room events so paginated windows never leak recalled
// content or miss newer edits.
func applyRecallAndEditOverlays(evs, newer []domain.RoomEvent) []domain.RoomEvent {
	recalls := make(map[int64]recallInfo)
	edits := make(map[int64]editInfo)

	scan := func(slice []domain.RoomEvent) {
		for _, ev := range slice {
			switch ev.Kind {
			case domain.EventChatRecalled:
				targetSeq, ok := toInt64(ev.Payload["target_seq"])
				if !ok || targetSeq <= 0 {
					continue
				}
				recBy, _ := ev.Payload["recalled_by"].(string)
				if recBy == "" {
					recBy = ev.ActorID
				}
				recName, _ := ev.Payload["recalled_by_name"].(string)
				if recName == "" {
					recName = ev.ActorName
				}
				recAt, _ := toInt64(ev.Payload["recalled_at_ms"])
				if recAt == 0 {
					recAt = ev.CreatedAtMs
				}
				recalls[targetSeq] = recallInfo{
					RecalledBy:     recBy,
					RecalledByName: recName,
					RecalledAtMs:   recAt,
				}
			case domain.EventChatEdited:
				targetSeq, ok := toInt64(ev.Payload["target_seq"])
				if !ok || targetSeq <= 0 {
					continue
				}
				txt, _ := ev.Payload["text"].(string)
				edBy, _ := ev.Payload["edited_by"].(string)
				if edBy == "" {
					edBy = ev.ActorID
				}
				edAt, _ := toInt64(ev.Payload["edited_at_ms"])
				if edAt == 0 {
					edAt = ev.CreatedAtMs
				}
				edits[targetSeq] = editInfo{
					Text:       txt,
					EditedBy:   edBy,
					EditedAtMs: edAt,
				}
			}
		}
	}

	scan(evs)
	scan(newer)

	out := make([]domain.RoomEvent, len(evs))
	for i, ev := range evs {
		if ev.Kind == domain.EventChatMessage {
			if rec, ok := recalls[ev.Seq]; ok {
				ev.MicroCapsule = nil
				p := clonePayload(ev.Payload)
				p["text"] = ""
				delete(p, "media")
				delete(p, "file_card")
				delete(p, "edited")
				delete(p, "edited_at_ms")
				delete(p, "edited_by")
				p["recalled"] = true
				p["recalled_by"] = rec.RecalledBy
				p["recalled_by_name"] = rec.RecalledByName
				p["recalled_at_ms"] = rec.RecalledAtMs
				ev.Payload = p
			} else if ed, ok := edits[ev.Seq]; ok {
				p := clonePayload(ev.Payload)
				p["text"] = ed.Text
				p["edited"] = true
				p["edited_at_ms"] = ed.EditedAtMs
				if ed.EditedBy != "" {
					p["edited_by"] = ed.EditedBy
				}
				ev.Payload = p
			}
		}
		out[i] = ev
	}
	return out
}

// RecallMessage appends a silent chat.recalled event for a chat.message.
// Original authors may recall within RecallWindow; room admins may recall at any time
// (Human-Only for admin or cross-actor recall).
func (k *Kernel) RecallMessage(ctx context.Context, in RecallMessageInput) (domain.RoomEvent, bool, error) {
	wsID := normWS(in.WorkspaceID)
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorHuman
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, true, nil
		}
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if !ok {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}
	m, isMember := findMember(r, in.ActorID)
	if !isMember {
		return domain.RoomEvent{}, false, domain.ErrNotRoomMember
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, true, nil
		}
	}
	if in.TargetSeq <= 0 {
		return domain.RoomEvent{}, false, domain.ErrEventNotFound
	}

	evs, err := k.drivers.Store.LoadEvents(ctx, wsID, in.RoomID, in.TargetSeq-1, 0)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	var targetEv *domain.RoomEvent
	alreadyRecalled := false
	for i := range evs {
		if evs[i].Seq == in.TargetSeq {
			targetEv = &evs[i]
		}
		if evs[i].Kind == domain.EventChatRecalled {
			if tSeq, ok := toInt64(evs[i].Payload["target_seq"]); ok && tSeq == in.TargetSeq {
				if in.ClientMsgID != "" && evs[i].ClientMsgID == in.ClientMsgID && evs[i].ActorID == in.ActorID {
					return evs[i], true, nil
				}
				alreadyRecalled = true
			}
		}
	}
	if targetEv == nil {
		return domain.RoomEvent{}, false, domain.ErrEventNotFound
	}
	if targetEv.Kind != domain.EventChatMessage {
		return domain.RoomEvent{}, false, errors.New("only chat.message events can be recalled")
	}
	if alreadyRecalled {
		return domain.RoomEvent{}, false, domain.ErrAlreadyRecalled
	}

	isAuthor := targetEv.ActorID == in.ActorID
	isHumanCaller := in.ViaAgentID == "" && in.ActorKind == domain.ActorHuman && m.Kind == domain.ActorHuman
	now := time.Now().UnixMilli()

	if !isAuthor {
		if !isAdmin(r, in.ActorID) {
			return domain.RoomEvent{}, false, domain.ErrForbiddenRecall
		}
		if !isHumanCaller {
			return domain.RoomEvent{}, false, domain.ErrHumanOnlyAction
		}
	} else {
		expired := k.cfg.RecallWindow > 0 && time.Duration(now-targetEv.CreatedAtMs)*time.Millisecond > k.cfg.RecallWindow
		if expired {
			if !isAdmin(r, in.ActorID) {
				return domain.RoomEvent{}, false, domain.ErrRecallWindowExpired
			}
			if !isHumanCaller {
				return domain.RoomEvent{}, false, domain.ErrHumanOnlyAction
			}
		} else if in.ViaAgentID != "" {
			if err := k.validateDelegationReply(ctx, in.ActorID, in.ViaAgentID, in.RoomID); err != nil {
				return domain.RoomEvent{}, false, err
			}
		}
	}

	actorName := memberName(r, in.ActorID)
	ev, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		ClientMsgID: in.ClientMsgID,
		Kind:        domain.EventChatRecalled,
		ActorID:     in.ActorID,
		ActorName:   actorName,
		ActorKind:   in.ActorKind,
		ViaAgentID:  in.ViaAgentID,
		OwnerGate:   domain.GateNotApplicable,
		ReplyToSeq:  &in.TargetSeq,
		CreatedAtMs: now,
		Payload: map[string]any{
			"target_seq":       in.TargetSeq,
			"recalled_by":      in.ActorID,
			"recalled_by_name": actorName,
			"recalled_at_ms":   now,
		},
	})
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	return ev, dedup, nil
}

// EditMessage appends a silent chat.edited event for a non-recalled chat.message by its original author.
func (k *Kernel) EditMessage(ctx context.Context, in EditMessageInput) (domain.RoomEvent, bool, error) {
	wsID := normWS(in.WorkspaceID)
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorHuman
	}
	if strings.TrimSpace(in.Text) == "" {
		return domain.RoomEvent{}, false, errors.New("text is required")
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, true, nil
		}
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if !ok {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}
	if _, isMember := findMember(r, in.ActorID); !isMember {
		return domain.RoomEvent{}, false, domain.ErrNotRoomMember
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, true, nil
		}
	}
	if in.TargetSeq <= 0 {
		return domain.RoomEvent{}, false, domain.ErrEventNotFound
	}

	evs, err := k.drivers.Store.LoadEvents(ctx, wsID, in.RoomID, in.TargetSeq-1, 0)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	var targetEv *domain.RoomEvent
	alreadyRecalled := false
	for i := range evs {
		if evs[i].Seq == in.TargetSeq {
			targetEv = &evs[i]
		}
		if evs[i].Kind == domain.EventChatRecalled {
			if tSeq, ok := toInt64(evs[i].Payload["target_seq"]); ok && tSeq == in.TargetSeq {
				alreadyRecalled = true
			}
		}
		if evs[i].Kind == domain.EventChatEdited && in.ClientMsgID != "" && evs[i].ClientMsgID == in.ClientMsgID && evs[i].ActorID == in.ActorID {
			if tSeq, ok := toInt64(evs[i].Payload["target_seq"]); ok && tSeq == in.TargetSeq {
				return evs[i], true, nil
			}
		}
	}
	if targetEv == nil {
		return domain.RoomEvent{}, false, domain.ErrEventNotFound
	}
	if targetEv.Kind != domain.EventChatMessage {
		return domain.RoomEvent{}, false, errors.New("only chat.message events can be edited")
	}
	if alreadyRecalled {
		return domain.RoomEvent{}, false, domain.ErrAlreadyRecalled
	}
	if in.ViaAgentID != "" {
		return domain.RoomEvent{}, false, domain.ErrHumanOnlyAction
	}
	if targetEv.ActorID != in.ActorID {
		return domain.RoomEvent{}, false, domain.ErrForbiddenEdit
	}

	now := time.Now().UnixMilli()
	ev, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		ClientMsgID: in.ClientMsgID,
		Kind:        domain.EventChatEdited,
		ActorID:     in.ActorID,
		ActorName:   memberName(r, in.ActorID),
		ActorKind:   in.ActorKind,
		ViaAgentID:  in.ViaAgentID,
		OwnerGate:   domain.GateNotApplicable,
		ReplyToSeq:  &in.TargetSeq,
		CreatedAtMs: now,
		Payload: map[string]any{
			"target_seq":   in.TargetSeq,
			"text":         in.Text,
			"edited_by":    in.ActorID,
			"edited_at_ms": now,
		},
	})
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	return ev, dedup, nil
}

// SearchMessages performs member-scoped full-text search across rooms in wsID (or a single roomID).
// Recalled messages are redacted and excluded; edited messages match against their latest text.
func (k *Kernel) SearchMessages(ctx context.Context, in SearchMessagesInput) ([]SearchMessageResult, error) {
	wsID := normWS(in.WorkspaceID)
	if in.Limit <= 0 {
		in.Limit = 50
	}
	if in.Limit > 200 {
		in.Limit = 200
	}
	if in.IsDelegated {
		if !in.CanReadAllRooms && len(in.AllowedRoomIDs) == 0 {
			return nil, domain.ErrDelegationScopeDenied
		}
		if in.RoomID != "" && !in.CanReadAllRooms && !slices.Contains(in.AllowedRoomIDs, in.RoomID) {
			return nil, domain.ErrDelegationScopeDenied
		}
	}

	var targetRooms []domain.Room
	if in.RoomID != "" {
		k.locks.RLock(wsID, in.RoomID)
		r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
		k.locks.RUnlock(wsID, in.RoomID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, domain.ErrRoomNotFound
		}
		m, isMember := findMember(r, in.RequesterID)
		if !isMember {
			return nil, domain.ErrNotRoomMember
		}
		if (in.RequesterKind == domain.ActorBot || m.Kind == domain.ActorBot) && m.DeliveryScope != domain.ScopeAllMessages {
			return nil, domain.ErrMentionOnlySyncDenied
		}
		targetRooms = []domain.Room{r}
	} else {
		allRooms, err := k.drivers.Store.ListRooms(ctx, wsID)
		if err != nil {
			return nil, err
		}
		for _, r := range allRooms {
			m, isMember := findMember(r, in.RequesterID)
			if !isMember {
				continue
			}
			if (in.RequesterKind == domain.ActorBot || m.Kind == domain.ActorBot) && m.DeliveryScope != domain.ScopeAllMessages {
				continue
			}
			if in.IsDelegated && !in.CanReadAllRooms && !slices.Contains(in.AllowedRoomIDs, r.RoomID) {
				continue
			}
			targetRooms = append(targetRooms, r)
		}
	}

	if strings.TrimSpace(in.Query) == "" && in.FilterActorID == "" && in.Kind == "" {
		return []SearchMessageResult{}, nil
	}

	qLower := strings.ToLower(in.Query)
	results := make([]SearchMessageResult, 0)
	for _, r := range targetRooms {
		k.locks.RLock(wsID, r.RoomID)
		evs, err := k.drivers.Store.LoadEvents(ctx, wsID, r.RoomID, 0, 0)
		k.locks.RUnlock(wsID, r.RoomID)
		if err != nil {
			return nil, err
		}
		evs = applyRecallAndEditOverlays(evs, nil)
		for _, ev := range evs {
			if ev.Kind == domain.EventChatRecalled || ev.Kind == domain.EventChatEdited {
				continue
			}
			if in.Kind != "" && ev.Kind != in.Kind {
				continue
			}
			if in.Kind == "" && !IsVisibleEventKind(ev.Kind) {
				continue
			}
			if in.FilterActorID != "" && ev.ActorID != in.FilterActorID {
				continue
			}
			if recalled, _ := ev.Payload["recalled"].(bool); recalled {
				continue
			}
			txt, _ := ev.Payload["text"].(string)
			if qLower != "" && !strings.Contains(strings.ToLower(txt), qLower) {
				continue
			}
			edited, _ := ev.Payload["edited"].(bool)
			results = append(results, SearchMessageResult{
				WorkspaceID: wsID,
				RoomID:      r.RoomID,
				RoomName:    r.Name,
				Seq:         ev.Seq,
				EventID:     ev.EventID,
				Kind:        ev.Kind,
				ActorID:     ev.ActorID,
				ActorName:   ev.ActorName,
				ActorKind:   ev.ActorKind,
				CreatedAtMs: ev.CreatedAtMs,
				Text:        txt,
				Edited:      edited,
				Event:       ev,
			})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].CreatedAtMs != results[j].CreatedAtMs {
			return results[i].CreatedAtMs > results[j].CreatedAtMs
		}
		if results[i].RoomID == results[j].RoomID && results[i].Seq != results[j].Seq {
			return results[i].Seq > results[j].Seq
		}
		if results[i].Seq != results[j].Seq {
			return results[i].Seq > results[j].Seq
		}
		return results[i].RoomID < results[j].RoomID
	})
	if len(results) > in.Limit {
		results = results[:in.Limit]
	}
	return results, nil
}
