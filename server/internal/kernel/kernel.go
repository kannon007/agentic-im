package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

type Config struct {
	MaxHopCount               int
	MaxReplayBatch            int
	MaxAllMessagesBotsPerRoom int
	MaxBotMentionsPerMsg      int
	CardDefaultTTL            time.Duration
	RecallWindow              time.Duration
}

type patchHistoryEntry struct {
	AppID        string
	PatchSeq     int64
	PrevEntities []domain.AppEntity
}

type QueuedBotTask struct {
	TaskEventSeq int64          `json:"task_event_seq"`
	WorkspaceID  string         `json:"workspace_id"`
	RoomID       string         `json:"room_id"`
	BotID        string         `json:"bot_id"`
	OwnerUserID  string         `json:"owner_user_id"`
	Prompt       string         `json:"prompt"`
	SourceSeq    int64          `json:"source_seq"`
	CreatedAtMs  int64          `json:"created_at_ms"`
	Claimed      bool           `json:"claimed"`
	Meta         map[string]any `json:"meta,omitempty"`
}

// Kernel is a 100% Zero-AI pure IM event-sourced state engine backed by ports.Drivers
// with 256-way striped per-room locks.
type Kernel struct {
	cfg     Config
	drivers *ports.Drivers
	locks   StripedRoomLock

	undoMu     sync.Mutex
	undoStacks map[string][]patchHistoryEntry

	taskMu   sync.Mutex
	botQueue []QueuedBotTask

	refreshMu sync.Mutex
	socialMu  sync.Mutex

	pubMu  sync.Mutex
	closed bool
	pubCtx context.Context
	cancel context.CancelFunc
	pubWG  sync.WaitGroup
}

func New(drivers *ports.Drivers, cfg Config) (*Kernel, error) {
	if drivers == nil || drivers.Store == nil || drivers.Cache == nil || drivers.Broker == nil {
		return nil, fmt.Errorf("kernel requires non-nil ports.Drivers (Store, Cache, Broker)")
	}
	if cfg.MaxHopCount <= 0 {
		cfg.MaxHopCount = 6
	}
	if cfg.MaxReplayBatch <= 0 {
		cfg.MaxReplayBatch = 50
	}
	if cfg.MaxAllMessagesBotsPerRoom <= 0 {
		cfg.MaxAllMessagesBotsPerRoom = 3
	}
	if cfg.MaxBotMentionsPerMsg <= 0 {
		cfg.MaxBotMentionsPerMsg = 3
	}
	if cfg.CardDefaultTTL <= 0 {
		cfg.CardDefaultTTL = 15 * time.Minute
	}
	if cfg.RecallWindow <= 0 {
		cfg.RecallWindow = 2 * time.Minute
	}
	pubCtx, cancel := context.WithCancel(context.Background())
	return &Kernel{
		cfg:        cfg,
		drivers:    drivers,
		undoStacks: make(map[string][]patchHistoryEntry),
		pubCtx:     pubCtx,
		cancel:     cancel,
	}, nil
}

func (k *Kernel) Close() error {
	k.pubMu.Lock()
	if !k.closed {
		k.closed = true
		k.cancel()
	}
	k.pubMu.Unlock()
	k.pubWG.Wait()
	return nil
}

func (k *Kernel) Drivers() *ports.Drivers {
	return k.drivers
}

func normWS(wsID string) string {
	if wsID == "" {
		return "ws_default"
	}
	return wsID
}

func roomKey(wsID, roomID string) string {
	return normWS(wsID) + "::" + roomID
}

func idemCacheKey(wsID, roomID, actorID, clientMsgID string) string {
	return "idem:" + normWS(wsID) + ":" + roomID + ":" + actorID + ":" + clientMsgID
}

// IsVisibleEventKind distinguishes user-visible timeline messages/cards from background patches and notices.
func IsVisibleEventKind(kind domain.EventKind) bool {
	switch kind {
	case domain.EventChatMessage, domain.EventA2UICardCreated:
		return true
	default:
		return false
	}
}

func (k *Kernel) CreateRoom(ctx context.Context, room domain.Room) (domain.Room, error) {
	room.WorkspaceID = normWS(room.WorkspaceID)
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
	return stored, nil
}

func (k *Kernel) GetRoom(ctx context.Context, wsID, roomID string) (domain.Room, bool, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)
	return k.drivers.Store.GetRoom(ctx, wsID, roomID)
}

func (k *Kernel) ListRooms(ctx context.Context, wsID string) ([]domain.Room, error) {
	return k.drivers.Store.ListRooms(ctx, normWS(wsID))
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
	}

	var oldestSeq int64
	if len(evs) > 0 {
		oldestSeq = evs[0].Seq
	}
	return domain.RoomSyncResponse{
		Room:      r,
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
	ExtraPayload   map[string]any
}

// PostChatMessage appends a message, enforces client_msg_id idempotency, hop_count TTL,
// Scoped User Delegation, Bot delivery_scope privacy gates, max 3 @Bot triggers/msg, and per-Bot Owner-Gate.
func (k *Kernel) PostChatMessage(ctx context.Context, in PostMessageInput) ([]domain.RoomEvent, bool, error) {
	wsID := normWS(in.WorkspaceID)
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorHuman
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
		if pk != "text" {
			payload[pk] = pv
		}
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
						"surface_type":        "approval_gate_card",
						"title":               fmt.Sprintf("%s 想让你的「%s」帮忙处理请求，允许吗？", actorName, m.Name),
						"text":                fmt.Sprintf("请求内容：%s\n群友无法直接操作你的设备，仅你本人允许后才会投递给该助手。", in.Text),
						"options":             []string{"允许这一次", "拒绝"},
						"recommend":           0,
						"bot_id":              m.ID,
						"owner_user_id":       m.OwnerUserID,
						"allowed_responders":  []string{m.OwnerUserID},
						"expires_at_ms":       expiresAt,
						"requested_by":        in.ActorID,
						"requested_by_name":   actorName,
						"original_msg_seq":    msgSeq,
						"pending_prompt":      in.Text,
						"state":               "open",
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

func (k *Kernel) appendAndPublishLocked(ctx context.Context, r *domain.Room, ev domain.RoomEvent) (domain.RoomEvent, bool, error) {
	ev.WorkspaceID = normWS(r.WorkspaceID)
	ev.RoomID = r.RoomID
	if ev.CreatedAtMs == 0 {
		ev.CreatedAtMs = time.Now().UnixMilli()
	}
	visible := IsVisibleEventKind(ev.Kind)
	stored, dedup, err := k.drivers.Store.AppendEvent(ctx, ev, visible)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	if dedup {
		return stored, true, nil
	}
	r.LastSeq = stored.Seq
	if visible {
		r.LastVisibleSeq = stored.Seq
	}
	if stored.ClientMsgID != "" {
		if raw, err := json.Marshal(stored); err == nil {
			_ = k.drivers.Cache.Set(ctx, idemCacheKey(stored.WorkspaceID, stored.RoomID, stored.ActorID, stored.ClientMsgID), raw, 10*time.Minute)
		}
	}
	k.publishRoomEventAsync(stored)
	return stored, false, nil
}

func (k *Kernel) lookupIdemCache(ctx context.Context, wsID, roomID, actorID, clientMsgID string) (domain.RoomEvent, bool, error) {
	raw, ok, err := k.drivers.Cache.Get(ctx, idemCacheKey(wsID, roomID, actorID, clientMsgID))
	if err != nil || !ok {
		return domain.RoomEvent{}, false, err
	}
	var ev domain.RoomEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return domain.RoomEvent{}, false, nil
	}
	return ev, true, nil
}

func (k *Kernel) publishRoomEventAsync(ev domain.RoomEvent) {
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	k.publishAsync(ports.StreamRoomEvents, ev.RoomID, raw)
}

func (k *Kernel) publishBotDelivery(r domain.Room, bot domain.RoomMember, deliv domain.BotDelivery) {
	scope := bot.DeliveryScope
	if scope == "" {
		scope = domain.ScopeMentionOnly
	}
	appCap := bot.AppCapability
	if appCap == "" {
		appCap = domain.AppCapNone
	}
	delivMap := map[string]any{
		"bot_id":       deliv.BotID,
		"room_id":      deliv.RoomID,
		"is_mentioned": deliv.IsMentioned,
		"is_owner":     deliv.IsOwner,
		"event":        deliv.Event,
	}
	if len(deliv.ReplyAncestors) > 0 {
		delivMap["reply_ancestors"] = deliv.ReplyAncestors
	}
	frame := map[string]any{
		"mode":           "bot",
		"frame_type":     "delivery",
		"owner_user_id":  bot.OwnerUserID,
		"room_id":        r.RoomID,
		"bot_id":         bot.ID,
		"delivery_scope": string(scope),
		"app_capability": string(appCap),
		"is_mentioned":   deliv.IsMentioned,
		"is_owner":       deliv.IsOwner,
		"hop_count":      deliv.Event.HopCount,
		"payload":        delivMap,
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return
	}
	k.publishAsync(ports.StreamBotDeliveries, bot.ID, raw)
}

func (k *Kernel) publishAsync(stream, partitionKey string, payload []byte) {
	k.pubMu.Lock()
	if k.closed {
		k.pubMu.Unlock()
		return
	}
	k.pubWG.Add(1)
	k.pubMu.Unlock()

	go func() {
		defer k.pubWG.Done()
		_ = k.drivers.Broker.Publish(k.pubCtx, stream, partitionKey, payload)
	}()
}

func (k *Kernel) loadReplyAncestorsLocked(ctx context.Context, wsID, roomID string, replyToSeq int64, maxDepth int) []domain.RoomEvent {
	if replyToSeq <= 0 || maxDepth <= 0 {
		return nil
	}
	// Load events up to replyToSeq and walk backwards along ReplyToSeq links.
	evs, err := k.drivers.Store.LoadEvents(ctx, wsID, roomID, 0, int(replyToSeq))
	if err != nil || len(evs) == 0 {
		return nil
	}
	bySeq := make(map[int64]domain.RoomEvent, len(evs))
	for _, ev := range evs {
		bySeq[ev.Seq] = ev
	}
	var chain []domain.RoomEvent
	cur := replyToSeq
	for len(chain) < maxDepth && cur > 0 {
		ev, ok := bySeq[cur]
		if !ok {
			break
		}
		chain = append(chain, ev)
		if ev.ReplyToSeq == nil || *ev.ReplyToSeq >= cur {
			break
		}
		cur = *ev.ReplyToSeq
	}
	// Reverse to chronological oldest -> newest
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

func detectMentionedIDs(r domain.Room, text string, actorKind domain.ActorKind) []string {
	lower := strings.ToLower(text)
	var ids []string
	// In a 1-on-1 direct chat between a human and a single Bot, treat every human message as directed at that Bot.
	if actorKind == domain.ActorHuman && len(r.Members) == 2 {
		for _, m := range r.Members {
			if m.Kind == domain.ActorBot {
				ids = append(ids, m.ID)
			}
		}
	}
	// Preserve appearance order in text when possible; fall back to member order.
	type match struct {
		pos int
		id  string
	}
	var found []match
	for _, m := range r.Members {
		if slices.Contains(ids, m.ID) {
			continue
		}
		pos := -1
		if idx := strings.Index(lower, "@"+strings.ToLower(m.ID)); idx >= 0 {
			pos = idx
		}
		if idx := strings.Index(lower, "@"+strings.ToLower(m.Name)); idx >= 0 && (pos < 0 || idx < pos) {
			pos = idx
		}
		if pos >= 0 {
			found = append(found, match{pos: pos, id: m.ID})
		}
	}
	slices.SortFunc(found, func(a, b match) int {
		if a.pos != b.pos {
			return a.pos - b.pos
		}
		return strings.Compare(a.id, b.id)
	})
	for _, f := range found {
		ids = append(ids, f.id)
	}
	return ids
}

func findMember(r domain.Room, actorID string) (domain.RoomMember, bool) {
	for _, m := range r.Members {
		if m.ID == actorID {
			return m, true
		}
	}
	return domain.RoomMember{}, false
}

func findBotMember(r domain.Room, botID string) (domain.RoomMember, bool) {
	for _, m := range r.Members {
		if m.ID == botID && m.Kind == domain.ActorBot {
			return m, true
		}
	}
	return domain.RoomMember{}, false
}

func memberName(r domain.Room, actorID string) string {
	for _, m := range r.Members {
		if m.ID == actorID {
			return m.Name
		}
	}
	return actorID
}

func isAdmin(r domain.Room, actorID string) bool {
	for _, m := range r.Members {
		if m.ID == actorID && m.IsAdmin {
			return true
		}
	}
	return false
}

func toStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			out = append(out, fmt.Sprintf("%v", item))
		}
		return out
	default:
		return nil
	}
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	case json.Number:
		parsed, err := n.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func cloneEntities(in []domain.AppEntity) []domain.AppEntity {
	out := make([]domain.AppEntity, len(in))
	for i, e := range in {
		out[i] = e
		fields := make(map[string]any, len(e.Fields))
		for fk, fv := range e.Fields {
			fields[fk] = fv
		}
		out[i].Fields = fields
	}
	return out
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
				return r, false, nil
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

func cleanRoomIDSeg(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "id"
	}
	return b.String()
}
