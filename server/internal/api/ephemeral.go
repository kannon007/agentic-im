package api

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

// handleEphemeralFrame validates and dispatches stateless ephemeral WS frames (stream, cancel, draft)
// without ever writing them to EventStore.
func (g *WSGateway) handleEphemeralFrame(ctx context.Context, sender *wsClient, raw []byte) {
	var frame domain.EphemeralFrame
	if err := json.Unmarshal(raw, &frame); err != nil {
		return
	}
	if frame.Plane != "ephemeral" || frame.RoomID == "" {
		return
	}

	// Never trust client-spoofed actor_id; stamp trusted Bearer identity.
	frame.ActorID = sender.principal.ActorID

	wsID := sender.wsID
	room, ok, err := g.kernel.GetRoom(ctx, wsID, frame.RoomID)
	if err != nil || !ok {
		return
	}
	if !isRoomMember(room, sender.principal.ActorID) {
		return
	}

	outRaw, err := json.Marshal(frame)
	if err != nil {
		return
	}

	switch frame.EphemeralKind {
	case "stream":
		if frame.Payload == nil {
			return
		}
		// Forward live streaming chunks to online human members of the room.
		g.broadcastToRoomHumans(room, outRaw, sender.principal.ActorID)

	case "typing":
		// Forward ephemeral typing indicator to online human members without writing to EventStore.
		g.broadcastToRoomHumans(room, outRaw, sender.principal.ActorID)

	case "cancel":
		// Authorized only for room admin, target Bot owner, or requester of reply_to_seq.
		if frame.TargetBotID == "" {
			return
		}
		if !g.canCancelBot(ctx, room, sender.principal, frame.TargetBotID, frame.ReplyToSeq) {
			return
		}
		g.sendToBot(frame.TargetBotID, outRaw)

	case "draft":
		if sender.principal.IsDelegated && !sender.principal.HasScope("draft:reply") {
			return
		}
		ownerID := sender.principal.ActorID
		if sender.principal.ActorKind == domain.ActorBot {
			ownerID = sender.principal.OwnerUserID
			if ownerID == "" {
				for _, m := range room.Members {
					if m.ID == sender.principal.ActorID && m.Kind == domain.ActorBot {
						ownerID = m.OwnerUserID
						break
					}
				}
			}
		}
		if ownerID == "" {
			return
		}
		// Unicast strictly to the owning human user's online devices (never broadcast to room).
		g.unicastToHuman(ownerID, outRaw)
	}
}

func (g *WSGateway) canCancelBot(ctx context.Context, room domain.Room, p auth.Principal, targetBotID string, replyToSeq *int64) bool {
	if p.ActorKind != domain.ActorHuman || p.IsDelegated {
		return false
	}
	for _, m := range room.Members {
		if m.ID == p.ActorID && m.IsAdmin {
			return true
		}
	}
	for _, m := range room.Members {
		if m.ID == targetBotID && m.Kind == domain.ActorBot && m.OwnerUserID == p.ActorID {
			return true
		}
	}
	if replyToSeq != nil && *replyToSeq > 0 {
		evs, err := g.kernel.Drivers().Store.LoadEvents(ctx, room.WorkspaceID, room.RoomID, *replyToSeq-1, 1)
		if err == nil && len(evs) == 1 && evs[0].Seq == *replyToSeq && evs[0].ActorID == p.ActorID {
			return true
		}
	}
	return false
}

func isRoomMember(r domain.Room, actorID string) bool {
	for _, m := range r.Members {
		if m.ID == actorID {
			return true
		}
	}
	return false
}

func roomHumanMemberSet(r domain.Room) map[string]struct{} {
	set := make(map[string]struct{}, len(r.Members))
	for _, m := range r.Members {
		if m.Kind == domain.ActorHuman {
			set[m.ID] = struct{}{}
		}
	}
	return set
}

func shouldReceiveRoomEvent(p auth.Principal, room domain.Room, humans map[string]struct{}) bool {
	if p.ActorKind != domain.ActorHuman {
		return false
	}
	if _, ok := humans[p.ActorID]; !ok {
		return false
	}
	if p.IsDelegated {
		return p.HasScope("read:messages") || (p.HasScope("reply:allowlist") && slices.Contains(p.AllowedRoomIDs, room.RoomID))
	}
	return true
}
