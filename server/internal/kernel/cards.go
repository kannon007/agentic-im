package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

type CreateCardInput struct {
	WorkspaceID       string
	RoomID            string
	BotID             string
	ExternalRef       string
	Title             string
	Text              string
	Options           []string
	Recommend         int
	ExpiresAtMs       int64
	AllowedResponders []string
}

// CreateExternalBotCard ingests an interactive ask/notice card from an external Bot as an A2UI bubble.
func (k *Kernel) CreateExternalBotCard(ctx context.Context, in CreateCardInput) (domain.RoomEvent, error) {
	wsID := normWS(in.WorkspaceID)
	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	ownerID := ""
	botName := in.BotID
	if m, isMember := findMember(r, in.BotID); isMember {
		ownerID = m.OwnerUserID
		botName = m.Name
	} else {
		return domain.RoomEvent{}, domain.ErrNotRoomMember
	}
	if len(in.Options) == 0 {
		in.Options = []string{"确认"}
	}
	allowed := in.AllowedResponders
	if len(allowed) == 0 && ownerID != "" {
		allowed = []string{ownerID}
	}
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		Kind:        domain.EventA2UICardCreated,
		ActorID:     in.BotID,
		ActorName:   botName,
		ActorKind:   domain.ActorBot,
		OwnerGate:   domain.GateOwnerVerified,
		HopCount:    1,
		Payload: map[string]any{
			"surface_type":       "decision_card",
			"external_ref":       in.ExternalRef,
			"title":              in.Title,
			"text":               in.Text,
			"options":            in.Options,
			"recommend":          in.Recommend,
			"bot_id":             in.BotID,
			"owner_user_id":      ownerID,
			"allowed_responders": allowed,
			"expires_at_ms":      in.ExpiresAtMs,
			"state":              "open",
		},
	})
	return ev, err
}

type AnswerCardInput struct {
	WorkspaceID string
	RoomID      string
	CardSeq     int64
	ActorID     string
	Choice      int
	Note        string
	ViaAgentID  string
	ClientMsgID string
}

// AnswerCard validates Human-Only, Owner-Gate, expiry, allowed_responders, and records the decision on an A2UI bubble.
func (k *Kernel) AnswerCard(ctx context.Context, in AnswerCardInput) ([]domain.RoomEvent, bool, error) {
	wsID := normWS(in.WorkspaceID)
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
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return []domain.RoomEvent{existing}, true, nil
		}
	}

	evs, err := k.drivers.Store.LoadEvents(ctx, wsID, in.RoomID, in.CardSeq-1, 0)
	if err != nil {
		return nil, false, err
	}
	var cardEv *domain.RoomEvent
	for i := range evs {
		if evs[i].Seq == in.CardSeq && evs[i].Kind == domain.EventA2UICardCreated {
			cardEv = &evs[i]
			continue
		}
		if evs[i].Kind == domain.EventA2UICardAnswered {
			if evs[i].ReplyToSeq != nil && *evs[i].ReplyToSeq == in.CardSeq {
				return nil, false, domain.ErrCardAlreadySettled
			}
			if cs, ok := toInt64(evs[i].Payload["card_seq"]); ok && cs == in.CardSeq {
				return nil, false, domain.ErrCardAlreadySettled
			}
		}
	}
	if cardEv == nil {
		return nil, false, domain.ErrCardNotFound
	}

	// Human-Only boundary: delegated user agents can NEVER approve/answer HITL cards.
	if in.ViaAgentID != "" {
		return nil, false, domain.ErrHumanOnlyAction
	}

	if expMs, ok := toInt64(cardEv.Payload["expires_at_ms"]); ok && expMs > 0 && time.Now().UnixMilli() > expMs {
		return nil, false, domain.ErrCardExpired
	}

	if allowed := toStringSlice(cardEv.Payload["allowed_responders"]); len(allowed) > 0 {
		if !slices.Contains(allowed, in.ActorID) {
			if cardEv.OwnerGate == domain.GatePendingApproval {
				return nil, false, domain.ErrForbiddenNotOwner
			}
			return nil, false, domain.ErrForbiddenResponder
		}
	}
	surfaceType, _ := cardEv.Payload["surface_type"].(string)
	if ownerID, _ := cardEv.Payload["owner_user_id"].(string); ownerID != "" && in.ActorID != ownerID {
		if cardEv.OwnerGate == domain.GatePendingApproval || surfaceType == "approval_gate_card" || surfaceType == "decision_card" {
			return nil, false, domain.ErrForbiddenNotOwner
		}
	}

	var proposalSpec *domain.AppSpec
	if surfaceType == "app_install_proposal" {
		if !isAdmin(r, in.ActorID) {
			return nil, false, domain.ErrNotRoomAdmin
		}
		if in.Choice == 0 {
			rawSpec, ok := cardEv.Payload["spec"]
			if !ok {
				return nil, false, fmt.Errorf("app_install_proposal missing spec")
			}
			specBytes, err := json.Marshal(rawSpec)
			if err != nil {
				return nil, false, err
			}
			var spec domain.AppSpec
			if err := json.Unmarshal(specBytes, &spec); err != nil {
				return nil, false, err
			}
			if err := ValidateAppSpec(&spec); err != nil {
				return nil, false, err
			}
			proposalSpec = &spec
		}
	}

	opts := toStringSlice(cardEv.Payload["options"])
	chosenLabel := in.Note
	if in.Choice >= 0 && in.Choice < len(opts) {
		chosenLabel = opts[in.Choice]
	}

	gateResult := domain.GateOwnerVerified
	if cardEv.OwnerGate == domain.GatePendingApproval {
		if in.Choice == 0 {
			gateResult = domain.GateOwnerApproved
		} else {
			gateResult = domain.GateOwnerRejected
		}
	}

	ansEv, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      in.RoomID,
		ClientMsgID: in.ClientMsgID,
		Kind:        domain.EventA2UICardAnswered,
		ActorID:     in.ActorID,
		ActorName:   memberName(r, in.ActorID),
		ActorKind:   domain.ActorHuman,
		ViaAgentID:  in.ViaAgentID,
		OwnerGate:   gateResult,
		HopCount:    cardEv.HopCount + 1,
		ReplyToSeq:  &in.CardSeq,
		Payload: map[string]any{
			"card_seq":     in.CardSeq,
			"external_ref": cardEv.Payload["external_ref"],
			"choice":       in.Choice,
			"chosen_label": chosenLabel,
			"chosen":       chosenLabel,
			"state":        "decided",
			"note":         in.Note,
		},
	})
	if err != nil {
		return nil, false, err
	}
	if dedup {
		return []domain.RoomEvent{ansEv}, true, nil
	}

	out := []domain.RoomEvent{ansEv}

	if surfaceType == "app_install_proposal" {
		botID, _ := cardEv.Payload["bot_id"].(string)
		if in.Choice == 0 && proposalSpec != nil {
			if err := k.installAppLocked(ctx, &r, in.ActorID, domain.ActorHuman, *proposalSpec, &out); err != nil {
				return out, false, err
			}
		} else if botID != "" {
			muteKey := appProposeMuteKey(wsID, in.RoomID, botID)
			_ = k.drivers.Cache.Set(ctx, muteKey, []byte("declined"), 7*24*time.Hour)
		}
	} else if gateResult == domain.GateOwnerApproved {
		botID, _ := cardEv.Payload["bot_id"].(string)
		prompt, _ := cardEv.Payload["pending_prompt"].(string)
		requestedBy, _ := cardEv.Payload["requested_by"].(string)
		requestedByName, _ := cardEv.Payload["requested_by_name"].(string)
		origSeq := in.CardSeq
		if s, ok := toInt64(cardEv.Payload["original_msg_seq"]); ok && s > 0 {
			origSeq = s
		} else if cardEv.ReplyToSeq != nil && *cardEv.ReplyToSeq > 0 {
			origSeq = *cardEv.ReplyToSeq
		}
		if bot, ok := findBotMember(r, botID); ok {
			extra := map[string]any{
				"original_msg_seq":  origSeq,
				"requested_by":      requestedBy,
				"requested_by_name": requestedByName,
			}
			queuedEv, err := k.enqueueBotTaskLocked(ctx, &r, bot, in.ActorID, prompt, origSeq, cardEv.HopCount+1, domain.GateOwnerApproved, extra)
			if err != nil {
				return out, false, err
			}
			out = append(out, queuedEv)

			// Deliver the approved prompt to the Bot over WS / StreamBotDeliveries using monotonic queuedEv.Seq.
			deliverEv := k.buildApprovedBotEventLocked(ctx, &r, origSeq, queuedEv.Seq, bot.ID, prompt, requestedBy, requestedByName, cardEv.HopCount)
			var ancestors []domain.RoomEvent
			if deliverEv.ReplyToSeq != nil {
				ancestors = k.loadReplyAncestorsLocked(ctx, wsID, in.RoomID, *deliverEv.ReplyToSeq, 5)
			}
			k.publishBotDelivery(r, bot, domain.BotDelivery{
				BotID:          bot.ID,
				RoomID:         r.RoomID,
				IsMentioned:    true,
				IsOwner:        bot.OwnerUserID != "" && requestedBy == bot.OwnerUserID,
				Event:          deliverEv,
				ReplyAncestors: ancestors,
			})
		}
	} else if surfaceType == "decision_card" {
		botID, _ := cardEv.Payload["bot_id"].(string)
		if botID != "" {
			if bot, ok := findBotMember(r, botID); ok {
				k.publishBotDelivery(r, bot, domain.BotDelivery{
					BotID:       bot.ID,
					RoomID:      r.RoomID,
					IsMentioned: false,
					IsOwner:     bot.OwnerUserID != "" && ansEv.ActorID == bot.OwnerUserID,
					Event:       ansEv,
				})
			}
		}
	}

	return out, false, nil
}

// BotCardStatus describes the current state of an A2UI card created by a Bot.
type BotCardStatus struct {
	Card     domain.RoomEvent  `json:"card"`
	Answered bool              `json:"answered"`
	Answer   *domain.RoomEvent `json:"answer,omitempty"`
	Expired  bool              `json:"expired"`
}

// GetBotCardStatus returns the card and any recorded answer for a card owned by botID.
func (k *Kernel) GetBotCardStatus(ctx context.Context, wsID, roomID, botID string, cardSeq int64) (BotCardStatus, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return BotCardStatus{}, err
	}
	if !ok {
		return BotCardStatus{}, domain.ErrRoomNotFound
	}
	if _, isMember := findMember(r, botID); !isMember {
		return BotCardStatus{}, domain.ErrNotRoomMember
	}
	if cardSeq <= 0 {
		return BotCardStatus{}, domain.ErrCardNotFound
	}

	evs, err := k.drivers.Store.LoadEvents(ctx, wsID, roomID, cardSeq-1, 0)
	if err != nil {
		return BotCardStatus{}, err
	}
	var cardEv *domain.RoomEvent
	var answerEv *domain.RoomEvent
	for i := range evs {
		if evs[i].Seq == cardSeq && evs[i].Kind == domain.EventA2UICardCreated {
			cp := evs[i]
			cardEv = &cp
			continue
		}
		if evs[i].Kind == domain.EventA2UICardAnswered {
			if (evs[i].ReplyToSeq != nil && *evs[i].ReplyToSeq == cardSeq) ||
				func() bool { cs, ok := toInt64(evs[i].Payload["card_seq"]); return ok && cs == cardSeq }() {
				cp := evs[i]
				answerEv = &cp
				break
			}
		}
	}
	if cardEv == nil {
		return BotCardStatus{}, domain.ErrCardNotFound
	}

	payloadBotID, _ := cardEv.Payload["bot_id"].(string)
	if cardEv.ActorID != botID && payloadBotID != botID {
		return BotCardStatus{}, domain.ErrForbiddenNotOwner
	}

	answered := answerEv != nil
	expired := false
	if !answered {
		if expMs, ok := toInt64(cardEv.Payload["expires_at_ms"]); ok && expMs > 0 && time.Now().UnixMilli() > expMs {
			expired = true
		}
	}
	return BotCardStatus{
		Card:     *cardEv,
		Answered: answered,
		Answer:   answerEv,
		Expired:  expired,
	}, nil
}

func (k *Kernel) ClaimNextBotTask(botID, ownerUserID string) *QueuedBotTask {
	k.taskMu.Lock()
	defer k.taskMu.Unlock()
	for i := range k.botQueue {
		t := &k.botQueue[i]
		if !t.Claimed && t.BotID == botID && (ownerUserID == "" || t.OwnerUserID == ownerUserID) {
			t.Claimed = true
			cp := *t
			return &cp
		}
	}
	return nil
}

func (k *Kernel) ListBotTasks(botID string) []QueuedBotTask {
	k.taskMu.Lock()
	defer k.taskMu.Unlock()
	out := make([]QueuedBotTask, 0)
	for _, t := range k.botQueue {
		if t.BotID == botID && !t.Claimed {
			out = append(out, t)
		}
	}
	return out
}

func (k *Kernel) enqueueBotTaskLocked(
	ctx context.Context,
	r *domain.Room,
	bot domain.RoomMember,
	actorID, prompt string,
	sourceSeq int64,
	hopCount int,
	gate domain.OwnerGateStatus,
	extra map[string]any,
) (domain.RoomEvent, error) {
	statusLabel := "进行中"
	if !bot.Online {
		statusLabel = "排队等待上线"
	}
	payload := map[string]any{
		"bot_id":      bot.ID,
		"bot_name":    bot.Name,
		"bot_online":  bot.Online,
		"prompt":      prompt,
		"queue_state": statusLabel,
	}
	for kExtra, vExtra := range extra {
		payload[kExtra] = vExtra
	}
	ev, _, err := k.appendAndPublishLocked(ctx, r, domain.RoomEvent{
		WorkspaceID: r.WorkspaceID,
		RoomID:      r.RoomID,
		Kind:        domain.EventAgentTaskQueued,
		ActorID:     actorID,
		ActorName:   memberName(*r, actorID),
		ActorKind:   domain.ActorHuman,
		OwnerGate:   gate,
		HopCount:    hopCount,
		ReplyToSeq:  &sourceSeq,
		Payload:     payload,
	})
	if err != nil {
		return domain.RoomEvent{}, err
	}
	k.taskMu.Lock()
	k.botQueue = append(k.botQueue, QueuedBotTask{
		TaskEventSeq: ev.Seq,
		WorkspaceID:  r.WorkspaceID,
		RoomID:       r.RoomID,
		BotID:        bot.ID,
		OwnerUserID:  bot.OwnerUserID,
		Prompt:       prompt,
		SourceSeq:    sourceSeq,
		CreatedAtMs:  ev.CreatedAtMs,
	})
	k.taskMu.Unlock()
	return ev, nil
}

func (k *Kernel) buildApprovedBotEventLocked(
	ctx context.Context,
	r *domain.Room,
	origSeq, deliverySeq int64,
	botID, prompt, requestedBy, requestedByName string,
	fallbackHop int,
) domain.RoomEvent {
	if origSeq > 0 {
		if origEvs, err := k.drivers.Store.LoadEvents(ctx, r.WorkspaceID, r.RoomID, origSeq-1, 1); err == nil && len(origEvs) == 1 && origEvs[0].Seq == origSeq {
			ev := origEvs[0]
			ev.Seq = deliverySeq
			ev.OwnerGate = domain.GateOwnerApproved
			if !slices.Contains(ev.MentionedIDs, botID) {
				ev.MentionedIDs = append(ev.MentionedIDs, botID)
			}
			return ev
		}
	}
	if requestedBy == "" {
		requestedBy = r.RoomID
	}
	if requestedByName == "" {
		requestedByName = memberName(*r, requestedBy)
	}
	return domain.RoomEvent{
		WorkspaceID:  r.WorkspaceID,
		RoomID:       r.RoomID,
		Seq:          deliverySeq,
		EventID:      fmt.Sprintf("%s-%d", r.RoomID, deliverySeq),
		Kind:         domain.EventChatMessage,
		ActorID:      requestedBy,
		ActorName:    requestedByName,
		ActorKind:    domain.ActorHuman,
		MentionedIDs: []string{botID},
		OwnerGate:    domain.GateOwnerApproved,
		HopCount:     fallbackHop,
		CreatedAtMs:  time.Now().UnixMilli(),
		Payload:      map[string]any{"text": prompt},
	}
}
