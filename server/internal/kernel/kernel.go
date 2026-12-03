package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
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

type roomMsgIndex struct {
	scannedUpTo int64
	recalled    map[int64]struct{}
	editedText  map[int64]string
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

	msgIdxMu sync.Mutex
	msgIdx   map[string]*roomMsgIndex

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
		msgIdx:     make(map[string]*roomMsgIndex),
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

func filterActivePins(pins []domain.PinnedMessage, nowMs int64) []domain.PinnedMessage {
	if len(pins) == 0 {
		return nil
	}
	out := make([]domain.PinnedMessage, 0, len(pins))
	for _, p := range pins {
		if p.ExpiresAtMs > 0 && nowMs >= p.ExpiresAtMs {
			continue
		}
		out = append(out, p)
	}
	return out
}

func filterActiveEntities(entities []domain.AppEntity, nowMs int64) []domain.AppEntity {
	if len(entities) == 0 {
		return nil
	}
	out := make([]domain.AppEntity, 0, len(entities))
	for _, e := range entities {
		if e.ExpiresAtMs > 0 && nowMs >= e.ExpiresAtMs {
			continue
		}
		out = append(out, e)
	}
	return out
}

func filterActiveAppEntitiesMap(src map[string][]domain.AppEntity, nowMs int64) map[string][]domain.AppEntity {
	if len(src) == 0 {
		return src
	}
	out := make(map[string][]domain.AppEntity, len(src))
	for appID, list := range src {
		out[appID] = filterActiveEntities(list, nowMs)
	}
	return out
}

// sanitizeOutboundRoom strips storage-only internal fields (such as MessageA2UI)
// and lazily filters expired pins and app entities before returning a Room outside the kernel.
func sanitizeOutboundRoom(r domain.Room) domain.Room {
	now := time.Now().UnixMilli()
	r.MessageA2UI = nil
	r.PinnedMessages = filterActivePins(r.PinnedMessages, now)
	r.AppEntities = filterActiveAppEntitiesMap(r.AppEntities, now)
	return r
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
