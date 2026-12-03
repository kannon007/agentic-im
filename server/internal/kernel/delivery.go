package kernel

import (
	"context"
	"slices"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

type BotDeliveriesResponse struct {
	Deliveries []domain.BotDelivery `json:"deliveries"`
	NextSeq    int64                `json:"next_seq"`
	HasMore    bool                 `json:"has_more"`
}

// GetBotDeliveries paginates durable scoped deliveries for a Bot after afterSeq (defaulting to bot_acked_seq if afterSeq < 0).
func (k *Kernel) GetBotDeliveries(ctx context.Context, wsID, botID, roomID string, afterSeq int64, limit int) (BotDeliveriesResponse, error) {
	wsID = normWS(wsID)
	if limit <= 0 || limit > k.cfg.MaxReplayBatch {
		limit = k.cfg.MaxReplayBatch
	}

	if roomID == "" {
		rooms, err := k.drivers.Store.ListRooms(ctx, wsID)
		if err != nil {
			return BotDeliveriesResponse{}, err
		}
		var all []domain.BotDelivery
		for _, r := range rooms {
			if _, ok := findBotMember(r, botID); !ok {
				continue
			}
			ack, err := k.drivers.Store.GetBotAckSeq(ctx, wsID, r.RoomID, botID)
			if err != nil {
				return BotDeliveriesResponse{}, err
			}
			start := afterSeq
			if start < 0 {
				start = ack
			}
			res, err := k.getRoomBotDeliveries(ctx, wsID, r.RoomID, botID, start, limit-len(all))
			if err != nil {
				return BotDeliveriesResponse{}, err
			}
			all = append(all, res.Deliveries...)
			if len(all) >= limit {
				return BotDeliveriesResponse{Deliveries: all[:limit], HasMore: true}, nil
			}
		}
		return BotDeliveriesResponse{Deliveries: all, HasMore: false}, nil
	}

	if afterSeq < 0 {
		ack, err := k.drivers.Store.GetBotAckSeq(ctx, wsID, roomID, botID)
		if err != nil {
			return BotDeliveriesResponse{}, err
		}
		afterSeq = ack
	}
	return k.getRoomBotDeliveries(ctx, wsID, roomID, botID, afterSeq, limit)
}

func (k *Kernel) getRoomBotDeliveries(ctx context.Context, wsID, roomID, botID string, afterSeq int64, limit int) (BotDeliveriesResponse, error) {
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return BotDeliveriesResponse{}, err
	}
	if !ok {
		return BotDeliveriesResponse{}, domain.ErrRoomNotFound
	}
	botMember, isMember := findBotMember(r, botID)
	if !isMember {
		return BotDeliveriesResponse{}, domain.ErrNotRoomMember
	}

	scope := botMember.DeliveryScope
	if scope == "" {
		scope = domain.ScopeMentionOnly
	}

	deliveries := make([]domain.BotDelivery, 0)
	cursor := afterSeq
	hasMore := false

	const scanBatch = 200
	for {
		evs, err := k.drivers.Store.LoadEvents(ctx, wsID, roomID, cursor, scanBatch)
		if err != nil {
			return BotDeliveriesResponse{}, err
		}
		if len(evs) == 0 {
			break
		}
		for idx, ev := range evs {
			cursor = ev.Seq
			var isMentioned bool
			var deliverEv domain.RoomEvent

			switch {
			case ev.Kind == domain.EventChatMessage && ev.ActorID != botID:
				isMentioned = slices.Contains(ev.MentionedIDs, botID)
				// Withhold Owner-Gate-protected mentions from non-owners until GateOwnerApproved.
				if isMentioned && botMember.OwnerApprovalRequired && ev.ActorKind == domain.ActorHuman && ev.ActorID != botMember.OwnerUserID {
					continue
				}
				if scope != domain.ScopeAllMessages && !isMentioned {
					continue
				}
				deliverEv = ev
				if patched, ok := r.MessageA2UI[deliverEv.Seq]; ok && patched != nil {
					p := clonePayload(deliverEv.Payload)
					p["a2ui"] = deepCloneMap(patched)
					deliverEv.Payload = p
				}

			case ev.Kind == domain.EventAgentTaskQueued && ev.OwnerGate == domain.GateOwnerApproved:
				targetBot, _ := ev.Payload["bot_id"].(string)
				if targetBot != botID {
					continue
				}
				isMentioned = true
				origSeq, _ := toInt64(ev.Payload["original_msg_seq"])
				if origSeq == 0 && ev.ReplyToSeq != nil {
					origSeq = *ev.ReplyToSeq
				}
				prompt, _ := ev.Payload["prompt"].(string)
				reqBy, _ := ev.Payload["requested_by"].(string)
				reqByName, _ := ev.Payload["requested_by_name"].(string)
				deliverEv = k.buildApprovedBotEventLocked(ctx, &r, origSeq, ev.Seq, botID, prompt, reqBy, reqByName, ev.HopCount)

			default:
				continue
			}

			if len(deliveries) >= limit {
				hasMore = true
				cursor = deliveries[len(deliveries)-1].Event.Seq
				_ = idx
				return BotDeliveriesResponse{
					Deliveries: deliveries,
					NextSeq:    cursor,
					HasMore:    true,
				}, nil
			}
			var ancestors []domain.RoomEvent
			if deliverEv.ReplyToSeq != nil {
				ancestors = k.loadReplyAncestorsLocked(ctx, wsID, roomID, *deliverEv.ReplyToSeq, 5)
			}
			deliveries = append(deliveries, domain.BotDelivery{
				BotID:          botID,
				RoomID:         roomID,
				IsMentioned:    isMentioned,
				IsOwner:        botMember.OwnerUserID != "" && deliverEv.ActorID == botMember.OwnerUserID,
				Event:          deliverEv,
				ReplyAncestors: ancestors,
			})
		}
		if len(evs) < scanBatch {
			break
		}
	}

	nextSeq := afterSeq
	if len(deliveries) > 0 {
		nextSeq = deliveries[len(deliveries)-1].Event.Seq
	} else if cursor > afterSeq {
		nextSeq = cursor
	}
	return BotDeliveriesResponse{
		Deliveries: deliveries,
		NextSeq:    nextSeq,
		HasMore:    hasMore,
	}, nil
}

func (k *Kernel) AckBot(ctx context.Context, wsID, roomID, botID string, toSeq int64) (int64, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	k.locks.RUnlock(wsID, roomID)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, domain.ErrRoomNotFound
	}
	if _, isMember := findBotMember(r, botID); !isMember {
		return 0, domain.ErrNotRoomMember
	}
	if err := k.drivers.Store.SetBotAckSeq(ctx, wsID, roomID, botID, toSeq); err != nil {
		return 0, err
	}
	return k.drivers.Store.GetBotAckSeq(ctx, wsID, roomID, botID)
}

// ComputeBotReconnectFrames inspects every room containing botID and returns either a delivery_batch
// (when missed deliveries <= MaxReplayBatch) or a single lightweight backlog_notice (when > MaxReplayBatch).
func (k *Kernel) ComputeBotReconnectFrames(ctx context.Context, wsID, botID string) ([]map[string]any, error) {
	wsID = normWS(wsID)
	rooms, err := k.drivers.Store.ListRooms(ctx, wsID)
	if err != nil {
		return nil, err
	}
	var frames []map[string]any
	for _, r := range rooms {
		botMember, ok := findBotMember(r, botID)
		if !ok {
			continue
		}
		ackSeq, err := k.drivers.Store.GetBotAckSeq(ctx, wsID, r.RoomID, botID)
		if err != nil {
			return nil, err
		}
		// Load all eligible missed deliveries (up to a large reasonable scan; we only need counts + mentioned_seqs + tail)
		res, err := k.getRoomBotDeliveries(ctx, wsID, r.RoomID, botID, ackSeq, 100000)
		if err != nil {
			return nil, err
		}
		if len(res.Deliveries) == 0 {
			continue
		}
		scope := botMember.DeliveryScope
		if scope == "" {
			scope = domain.ScopeMentionOnly
		}
		appCap := botMember.AppCapability
		if appCap == "" {
			appCap = domain.AppCapNone
		}

		if len(res.Deliveries) <= k.cfg.MaxReplayBatch {
			frames = append(frames, map[string]any{
				"mode":           "bot",
				"frame_type":     "delivery_batch",
				"owner_user_id":  botMember.OwnerUserID,
				"room_id":        r.RoomID,
				"bot_id":         botID,
				"delivery_scope": string(scope),
				"app_capability": string(appCap),
				"hop_count":      0,
				"payload": map[string]any{
					"deliveries": res.Deliveries,
					"next_seq":   res.NextSeq,
					"has_more":   false,
				},
			})
			continue
		}

		var mentionedSeqs []int64
		for _, d := range res.Deliveries {
			if d.IsMentioned {
				mentionedSeqs = append(mentionedSeqs, d.Event.Seq)
			}
		}
		tailStart := len(res.Deliveries) - 5
		if tailStart < 0 {
			tailStart = 0
		}
		recentTail := make([]domain.RoomEvent, 0, len(res.Deliveries)-tailStart)
		for _, d := range res.Deliveries[tailStart:] {
			recentTail = append(recentTail, d.Event)
		}
		notice := domain.BacklogNotice{
			BotID:         botID,
			RoomID:        r.RoomID,
			FromSeq:       res.Deliveries[0].Event.Seq,
			ToSeq:         res.Deliveries[len(res.Deliveries)-1].Event.Seq,
			TotalMissed:   int64(len(res.Deliveries)),
			MentionedSeqs: mentionedSeqs,
			RecentTail:    recentTail,
		}
		frames = append(frames, map[string]any{
			"mode":           "bot",
			"frame_type":     "backlog_notice",
			"owner_user_id":  botMember.OwnerUserID,
			"room_id":        r.RoomID,
			"bot_id":         botID,
			"delivery_scope": string(scope),
			"app_capability": string(appCap),
			"hop_count":      0,
			"payload":        notice,
		})
	}
	return frames, nil
}
