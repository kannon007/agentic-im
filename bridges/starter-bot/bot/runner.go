package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Config configures the unprivileged reference starter-bot Runner.
type Config struct {
	ServerURL            string
	BotID                string
	BotKey               string
	WorkspaceID          string
	HTTPClient           *http.Client
	StreamChunkDelay     time.Duration
	SlowStreamChunkDelay time.Duration
	ReconnectDelay       time.Duration
	PingInterval         time.Duration
	AckLimit             int
	Logger               *log.Logger
	OnWSConnected        func()
	OnDelivery           func(BotDelivery)
	OnBacklogHandled     func(BacklogNotice)
}

type activeStream struct {
	streamID   string
	roomID     string
	replyToSeq int64
	cancel     context.CancelFunc
}

// Runner connects to agentic-im-server strictly as an unprivileged external Bot
// authenticated solely via Authorization: Bearer <BotKey>.
type Runner struct {
	cfg Config

	mu               sync.RWMutex
	rooms            map[string]Room
	lastRoomRefresh  time.Time
	activeStreams    map[string]activeStream
	processedAppSeqs map[string]struct{}
	repliedSeqs      map[string]struct{}
	ackedSeqs        map[string]int64
	ws               *WSClient

	streamCounter atomic.Int64
}

// NewRunner validates config and returns an initialized Runner.
func NewRunner(cfg Config) (*Runner, error) {
	cfg.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	cfg.BotID = strings.TrimSpace(cfg.BotID)
	cfg.BotKey = strings.TrimSpace(cfg.BotKey)
	if cfg.ServerURL == "" {
		return nil, errors.New("ServerURL is required")
	}
	if cfg.BotID == "" {
		return nil, errors.New("BotID is required")
	}
	if cfg.BotKey == "" {
		return nil, errors.New("BotKey is required")
	}
	if cfg.WorkspaceID == "" {
		cfg.WorkspaceID = "ws_default"
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.StreamChunkDelay <= 0 {
		cfg.StreamChunkDelay = 40 * time.Millisecond
	}
	if cfg.SlowStreamChunkDelay <= 0 {
		cfg.SlowStreamChunkDelay = 300 * time.Millisecond
	}
	if cfg.ReconnectDelay <= 0 {
		cfg.ReconnectDelay = 300 * time.Millisecond
	}
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = 25 * time.Second
	}
	if cfg.AckLimit <= 0 {
		cfg.AckLimit = 50
	}
	if cfg.Logger == nil {
		cfg.Logger = log.New(io.Discard, "", 0)
	}
	return &Runner{
		cfg:              cfg,
		rooms:            make(map[string]Room),
		activeStreams:    make(map[string]activeStream),
		processedAppSeqs: make(map[string]struct{}),
		repliedSeqs:      make(map[string]struct{}),
		ackedSeqs:        make(map[string]int64),
	}, nil
}

// Run maintains the WebSocket connection with automatic reconnects until ctx is canceled.
func (r *Runner) Run(ctx context.Context) error {
	backoff := r.cfg.ReconnectDelay
	for {
		if ctx.Err() != nil {
			return nil
		}
		err := r.runSession(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			r.cfg.Logger.Printf("starter-bot session ended (%v); reconnecting in %s", err, backoff)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		if backoff < 5*time.Second {
			backoff *= 2
			if backoff > 5*time.Second {
				backoff = 5 * time.Second
			}
		}
	}
}

func (r *Runner) runSession(ctx context.Context) error {
	if err := r.RefreshRooms(ctx); err != nil {
		r.cfg.Logger.Printf("starter-bot initial room refresh warning: %v", err)
	}

	ws, err := DialWS(ctx, r.cfg.ServerURL, r.cfg.BotKey, r.cfg.WorkspaceID)
	if err != nil {
		return err
	}
	r.setWS(ws)
	defer func() {
		r.clearWS(ws)
		_ = ws.Close()
	}()

	if r.cfg.OnWSConnected != nil {
		r.cfg.OnWSConnected()
	}

	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(r.cfg.PingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case <-ticker.C:
				if err := ws.WritePing(sessionCtx); err != nil {
					cancelSession()
					return
				}
			}
		}
	}()

	// Close WS when ctx cancels so ReadMessage unblocks promptly.
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-sessionCtx.Done()
		_ = ws.Close()
	}()

	var readErr error
	for {
		raw, err := ws.ReadMessage(sessionCtx)
		if err != nil {
			readErr = err
			break
		}
		if err := r.HandleWSFrame(sessionCtx, raw, &wg); err != nil {
			r.cfg.Logger.Printf("starter-bot handle ws frame warning: %v", err)
		}
	}

	cancelSession()
	wg.Wait()
	return readErr
}

// HandleWSFrame decodes and dispatches one WebSocket JSON frame.
func (r *Runner) HandleWSFrame(ctx context.Context, raw []byte, wg *sync.WaitGroup) error {
	msg, err := decodeWSMessage(raw)
	if err != nil {
		return err
	}

	if msg.Ephemeral != nil {
		if msg.Ephemeral.EphemeralKind == "cancel" {
			r.handleCancel(*msg.Ephemeral)
		}
		return nil
	}

	if msg.SyncRequired {
		_, err := r.PullAndProcessDeliveries(ctx, "", 0, nil, wg)
		return err
	}

	if msg.BacklogNotice != nil {
		return r.handleBacklogNotice(ctx, *msg.BacklogNotice, wg)
	}

	if msg.Delivery != nil {
		r.dispatchDelivery(ctx, *msg.Delivery, true, wg)
		return nil
	}

	if len(msg.DeliveryBatch) > 0 {
		for _, d := range msg.DeliveryBatch {
			r.dispatchDelivery(ctx, d, true, wg)
		}
		return nil
	}

	if msg.RawEvent != nil {
		ev := *msg.RawEvent
		isMentioned := slicesContains(ev.MentionedIDs, r.cfg.BotID)
		d := BotDelivery{
			BotID:       r.cfg.BotID,
			RoomID:      ev.RoomID,
			IsMentioned: isMentioned,
			Event:       ev,
		}
		r.dispatchDelivery(ctx, d, false, wg)
	}

	return nil
}

func (r *Runner) dispatchDelivery(ctx context.Context, d BotDelivery, ackAfter bool, wg *sync.WaitGroup) {
	if r.cfg.OnDelivery != nil {
		r.cfg.OnDelivery(d)
	}
	ev := d.Event
	if ev.RoomID == "" {
		ev.RoomID = d.RoomID
	}
	if ev.WorkspaceID == "" {
		ev.WorkspaceID = r.cfg.WorkspaceID
	}

	// Refresh room apps when schemas change, room is unknown, or cache is stale.
	if ev.Kind == EventAppInstalled || ev.Kind == EventAppUpgraded || ev.Kind == EventAppRolledBack || r.needsRoomRefresh(ev.RoomID) {
		_ = r.RefreshRooms(ctx)
	}

	if ev.ActorID == r.cfg.BotID {
		return
	}
	isMentionEvent := ev.Kind == EventChatMessage || ev.Kind == EventAgentTaskQueued
	if !isMentionEvent {
		if ackAfter && ev.Seq > 0 {
			_ = r.Ack(ctx, ev.WorkspaceID, ev.RoomID, ev.Seq)
		}
		return
	}

	// Deterministic mounted Room App writeback in authorized rooms (e.g. all_messages).
	if ev.Kind == EventChatMessage && r.markAppProcessed(ev.RoomID, ev.Seq) {
		r.processAppWriteback(ctx, ev)
	}

	if d.IsMentioned {
		replySeq := ev.Seq
		if ev.Kind == EventAgentTaskQueued && ev.ReplyToSeq != nil && *ev.ReplyToSeq > 0 {
			replySeq = *ev.ReplyToSeq
		}
		if r.markReplied(ev.RoomID, replySeq) {
			if ev.HopCount >= 6 {
				r.cfg.Logger.Printf("starter-bot skipping reply at hop_count=%d to respect circuit breaker", ev.HopCount)
			} else {
				if wg != nil {
					wg.Add(1)
					go func() {
						defer wg.Done()
						r.streamAndCommitReply(ctx, d, replySeq)
					}()
				} else {
					r.streamAndCommitReply(ctx, d, replySeq)
				}
			}
		}
	}

	if ackAfter && ev.Seq > 0 {
		if err := r.Ack(ctx, ev.WorkspaceID, ev.RoomID, ev.Seq); err != nil {
			r.cfg.Logger.Printf("starter-bot ack warning room=%s seq=%d: %v", ev.RoomID, ev.Seq, err)
		}
	}
}

func (r *Runner) streamAndCommitReply(parentCtx context.Context, d BotDelivery, replySeq int64) {
	ev := d.Event
	roomID := ev.RoomID
	if roomID == "" {
		roomID = d.RoomID
	}
	wsID := ev.WorkspaceID
	if wsID == "" {
		wsID = r.cfg.WorkspaceID
	}
	if replySeq <= 0 {
		replySeq = ev.Seq
	}

	streamID := fmt.Sprintf("stream-%s-%d-%d", r.cfg.BotID, replySeq, r.streamCounter.Add(1))
	streamCtx, cancel := context.WithCancel(parentCtx)
	r.registerStream(activeStream{
		streamID:   streamID,
		roomID:     roomID,
		replyToSeq: replySeq,
		cancel:     cancel,
	})
	defer func() {
		cancel()
		r.unregisterStream(streamID)
	}()

	room, _ := r.getRoom(roomID)
	mounted := make([]AppSpec, 0, len(room.Apps))
	for _, spec := range room.Apps {
		mounted = append(mounted, spec)
	}
	sender := ev.ActorName
	if sender == "" {
		sender = ev.ActorID
	}

	var replyText string
	var chunks []string
	chunkDelay := r.cfg.StreamChunkDelay

	mentionTargets := roomMentionTargets(room, r.cfg.BotID)
	cmd := ParseMentionCommand(ev.Text(), mentionTargets...)
	switch cmd.Kind {
	case CmdProposeApp:
		replyText = r.handleProposeAppCommand(streamCtx, d, roomID, wsID, cmd.Arg)
	case CmdCreateApp:
		replyText = r.handleCreateAppCommand(streamCtx, d, roomID, wsID, cmd.Arg)
	case CmdAskCard:
		replyText = r.handleAskCardCommand(streamCtx, wsID, roomID, sender, cmd.Arg)
	case CmdSlowStream:
		chunks = BuildSlowStreamChunks(cmd.Arg)
		replyText = strings.Join(chunks, "")
		chunkDelay = r.cfg.SlowStreamChunkDelay
	default:
		replyText = BuildMentionReply(sender, ev.Text(), mounted, mentionTargets...)
	}
	if len(chunks) == 0 {
		chunks = SplitStreamChunks(replyText, 4)
	}

	var accumulated strings.Builder
	for idx, chunk := range chunks {
		if streamCtx.Err() != nil {
			return
		}
		accumulated.WriteString(chunk)
		seq := replySeq
		frame := EphemeralFrame{
			Plane:         "ephemeral",
			EphemeralKind: "stream",
			RoomID:        roomID,
			ActorID:       r.cfg.BotID,
			StreamID:      streamID,
			ReplyToSeq:    &seq,
			Payload: map[string]any{
				"delta": chunk,
				"text":  accumulated.String(),
				"chunk": idx + 1,
				"total": len(chunks),
			},
		}
		if err := r.sendWSJSON(streamCtx, frame); err != nil {
			if streamCtx.Err() != nil {
				return
			}
			r.cfg.Logger.Printf("starter-bot stream frame send warning: %v", err)
			break
		}
		if idx < len(chunks)-1 {
			select {
			case <-streamCtx.Done():
				return
			case <-time.After(chunkDelay):
			}
		}
	}

	if streamCtx.Err() != nil {
		return
	}

	if err := r.commitReply(streamCtx, wsID, roomID, replySeq, ev.HopCount+1, streamID, replyText); err != nil {
		if !errors.Is(err, context.Canceled) {
			r.cfg.Logger.Printf("starter-bot commit reply failed room=%s seq=%d: %v", roomID, ev.Seq, err)
		}
	}
}

func (r *Runner) handleCancel(frame EphemeralFrame) {
	if frame.TargetBotID != "" && frame.TargetBotID != r.cfg.BotID {
		return
	}
	r.mu.RLock()
	var toCancel []context.CancelFunc
	for _, st := range r.activeStreams {
		if frame.StreamID != "" {
			if st.streamID == frame.StreamID {
				toCancel = append(toCancel, st.cancel)
			}
			continue
		}
		if frame.RoomID != "" && st.roomID != frame.RoomID {
			continue
		}
		if frame.ReplyToSeq != nil && st.replyToSeq != *frame.ReplyToSeq {
			continue
		}
		toCancel = append(toCancel, st.cancel)
	}
	r.mu.RUnlock()

	for _, cancel := range toCancel {
		cancel()
	}
}

func (r *Runner) handleBacklogNotice(ctx context.Context, notice BacklogNotice, wg *sync.WaitGroup) error {
	if r.cfg.OnBacklogHandled != nil {
		defer r.cfg.OnBacklogHandled(notice)
	}
	wsID := r.cfg.WorkspaceID
	if room, ok := r.getRoom(notice.RoomID); ok && room.WorkspaceID != "" {
		wsID = room.WorkspaceID
	}

	// Selectively inspect only mentioned_seqs instead of full replay.
	if len(notice.MentionedSeqs) > 0 {
		wanted := make(map[int64]bool, len(notice.MentionedSeqs))
		var minSeq int64
		for _, seq := range notice.MentionedSeqs {
			wanted[seq] = true
			if minSeq == 0 || seq < minSeq {
				minSeq = seq
			}
		}

		// First handle any mentioned events already present in recent_tail.
		for _, ev := range notice.RecentTail {
			if wanted[ev.Seq] {
				delete(wanted, ev.Seq)
				d := BotDelivery{
					BotID:       r.cfg.BotID,
					RoomID:      notice.RoomID,
					IsMentioned: true,
					Event:       ev,
				}
				r.dispatchDelivery(ctx, d, false, wg)
			}
		}

		// Fetch targeted deliveries only if there are remaining mentioned_seqs not in recent_tail.
		if len(wanted) > 0 {
			after := minSeq - 1
			if after < 0 {
				after = 0
			}
			if _, err := r.PullAndProcessDeliveries(ctx, notice.RoomID, after, wanted, wg); err != nil {
				return err
			}
		}
	}

	if notice.ToSeq > 0 {
		return r.Ack(ctx, wsID, notice.RoomID, notice.ToSeq)
	}
	return nil
}

// PullAndProcessDeliveries fetches paginated BotDeliveries via GET /v1/bots/{botId}/deliveries.
// When filterSeqs is non-nil, only deliveries matching filterSeqs are processed and pagination stops once all wanted seqs are seen.
func (r *Runner) PullAndProcessDeliveries(ctx context.Context, roomID string, afterSeq int64, filterSeqs map[int64]bool, wg *sync.WaitGroup) (int64, error) {
	cursor := afterSeq
	var maxSeen int64

	for {
		u := fmt.Sprintf("%s/v1/bots/%s/deliveries?limit=%d", r.cfg.ServerURL, url.PathEscape(r.cfg.BotID), r.cfg.AckLimit)
		if roomID != "" {
			u += "&room_id=" + url.QueryEscape(roomID)
		}
		if cursor > 0 {
			u += "&after_seq=" + strconv.FormatInt(cursor, 10)
		}

		var resp DeliveriesResponse
		if err := r.doJSON(ctx, http.MethodGet, u, nil, &resp); err != nil {
			return maxSeen, err
		}

		for _, d := range resp.Deliveries {
			if d.Event.Seq > maxSeen {
				maxSeen = d.Event.Seq
			}
			if filterSeqs != nil {
				if !filterSeqs[d.Event.Seq] {
					continue
				}
				delete(filterSeqs, d.Event.Seq)
			}
			r.dispatchDelivery(ctx, d, false, wg)
		}

		if filterSeqs != nil && len(filterSeqs) == 0 {
			break
		}
		if !resp.HasMore || len(resp.Deliveries) == 0 {
			break
		}
		if resp.NextSeq > cursor {
			cursor = resp.NextSeq
		} else {
			lastSeq := resp.Deliveries[len(resp.Deliveries)-1].Event.Seq
			if lastSeq <= cursor {
				break
			}
			cursor = lastSeq
		}
	}

	return maxSeen, nil
}

func (r *Runner) processAppWriteback(ctx context.Context, ev RoomEvent) {
	room, ok := r.getRoom(ev.RoomID)
	if !ok || len(room.Apps) == 0 {
		return
	}
	existing := make(map[string][]AppEntity, len(room.Apps))
	for appID, spec := range room.Apps {
		if spec.Runtime == "external_web" || !slicesContains(spec.AuthorizedWriterBots, r.cfg.BotID) {
			continue
		}
		if ents, err := r.fetchAppEntities(ctx, ev.WorkspaceID, ev.RoomID, appID); err == nil {
			existing[appID] = ents
		} else if cached, ok := room.AppEntities[appID]; ok {
			existing[appID] = cached
		}
	}

	plan := MatchAppAction(ev, room.Apps, existing, r.cfg.BotID, roomMentionTargets(room, r.cfg.BotID)...)
	if plan == nil {
		return
	}

	if err := r.upsertAppEntity(ctx, ev.WorkspaceID, ev.RoomID, plan); err != nil {
		if isConflictErr(err) {
			// ExpectedVersion == 0 conflict means another authorized Bot already created the entity for source_seq.
			if plan.ExpectedVersion == 0 {
				return
			}
			// On CAS version conflict (409), refresh entity snapshot once and retry.
			if fresh, fetchErr := r.fetchAppEntities(ctx, ev.WorkspaceID, ev.RoomID, plan.AppID); fetchErr == nil {
				for _, ent := range fresh {
					if ent.EntityID == plan.Entity.EntityID {
						plan.ExpectedVersion = ent.Version
						if retryErr := r.upsertAppEntity(ctx, ev.WorkspaceID, ev.RoomID, plan); retryErr != nil {
							r.cfg.Logger.Printf("starter-bot entity retry failed app=%s: %v", plan.AppID, retryErr)
						}
						return
					}
				}
			}
		}
		r.cfg.Logger.Printf("starter-bot entity writeback failed app=%s: %v", plan.AppID, err)
	}
}

func (r *Runner) fetchAppEntities(ctx context.Context, workspaceID, roomID, appID string) ([]AppEntity, error) {
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/%s/entities?workspace_id=%s",
		r.cfg.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(appID),
		url.QueryEscape(workspaceID),
	)
	var resp EntitiesResponse
	if err := r.doJSON(ctx, http.MethodGet, u, nil, &resp); err != nil {
		return nil, err
	}
	return resp.Entities, nil
}

func (r *Runner) upsertAppEntity(ctx context.Context, workspaceID, roomID string, plan *AppWritePlan) error {
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/%s/entities",
		r.cfg.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(plan.AppID),
	)
	body := map[string]any{
		"workspace_id":       workspaceID,
		"client_msg_id":      fmt.Sprintf("starter-ent-%s-%s-%s-%d", r.cfg.BotID, roomID, plan.AppID, plan.Entity.SourceSeq),
		"expected_version":   plan.ExpectedVersion,
		"entity":             plan.Entity,
		"micro_capsule_text": plan.MicroCapsuleText,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
}

func (r *Runner) commitReply(ctx context.Context, workspaceID, roomID string, replyToSeq int64, hopCount int, streamID, text string) error {
	u := fmt.Sprintf("%s/v1/rooms/%s/events", r.cfg.ServerURL, url.PathEscape(roomID))
	body := map[string]any{
		"workspace_id":     workspaceID,
		"client_msg_id":    fmt.Sprintf("starter-msg-%s-%s-%d", r.cfg.BotID, roomID, replyToSeq),
		"closes_stream_id": streamID,
		"hop_count":        hopCount,
		"reply_to_seq":     replyToSeq,
		"text":             text,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
}

// Ack advances the persisted bot_acked_seq cursor via POST /v1/bots/{botId}/ack.
func (r *Runner) Ack(ctx context.Context, workspaceID, roomID string, toSeq int64) error {
	if toSeq <= 0 {
		return nil
	}
	if workspaceID == "" {
		workspaceID = r.cfg.WorkspaceID
	}
	ackKey := workspaceID + "::" + roomID
	r.mu.Lock()
	if prev := r.ackedSeqs[ackKey]; toSeq <= prev {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	u := fmt.Sprintf("%s/v1/bots/%s/ack", r.cfg.ServerURL, url.PathEscape(r.cfg.BotID))
	body := map[string]any{
		"workspace_id": workspaceID,
		"room_id":      roomID,
		"to_seq":       toSeq,
	}
	if err := r.doJSON(ctx, http.MethodPost, u, body, nil); err != nil {
		return err
	}

	r.mu.Lock()
	if toSeq > r.ackedSeqs[ackKey] {
		r.ackedSeqs[ackKey] = toSeq
	}
	r.mu.Unlock()
	return nil
}

// RefreshRooms fetches accessible rooms and mounted Room Apps via GET /v1/rooms.
func (r *Runner) RefreshRooms(ctx context.Context) error {
	u := fmt.Sprintf("%s/v1/rooms?workspace_id=%s", r.cfg.ServerURL, url.QueryEscape(r.cfg.WorkspaceID))
	var resp struct {
		Rooms []Room `json:"rooms"`
	}
	if err := r.doJSON(ctx, http.MethodGet, u, nil, &resp); err != nil {
		return err
	}
	r.mu.Lock()
	for _, rm := range resp.Rooms {
		r.rooms[rm.RoomID] = rm
	}
	r.lastRoomRefresh = time.Now()
	r.mu.Unlock()
	return nil
}

func (r *Runner) handleProposeAppCommand(ctx context.Context, d BotDelivery, roomID, wsID, appName string) string {
	_ = r.RefreshRooms(ctx)
	room, _ := r.getRoom(roomID)
	if !isHumanAdminOrOwner(room, d, r.cfg.BotID) {
		return "无权提议群应用（403）：仅群管理员或助手主人可触发应用提议。"
	}
	botMember, ok := findRoomMember(room, r.cfg.BotID)
	if !ok || (botMember.AppCapability != "propose" && botMember.AppCapability != "manage") {
		capLabel := botMember.AppCapability
		if capLabel == "" {
			capLabel = "none"
		}
		return fmt.Sprintf("缺少 propose 权限（当前 app_capability=%s），请在群设置中授权 propose 或 manage 后重试。", capLabel)
	}

	spec := BuildCustomAppSpec(appName, d.Event.Seq, r.cfg.BotID)
	sender := d.Event.ActorName
	if sender == "" {
		sender = d.Event.ActorID
	}
	note := fmt.Sprintf("由 %s 发起，提议为本群添加「%s」应用。", sender, spec.Name)
	if err := r.proposeRoomApp(ctx, wsID, roomID, spec, note); err != nil {
		if isStatusErr(err, http.StatusTooManyRequests) {
			return "提议未发送：触发防打扰冷却限制（每群 24 小时冷却 / 拒后 7 天静默）。"
		}
		if isStatusErr(err, http.StatusForbidden) {
			return "无权提议群应用（403）：缺少 propose 权限或非管理员触发。"
		}
		return fmt.Sprintf("提议群应用「%s」失败：%v", spec.Name, err)
	}
	return fmt.Sprintf("已提交群应用「%s」（app_id: %s）安装提议卡片，请群管理员在聊天中点击批准。", spec.Name, spec.AppID)
}

func (r *Runner) handleCreateAppCommand(ctx context.Context, d BotDelivery, roomID, wsID, appName string) string {
	_ = r.RefreshRooms(ctx)
	room, _ := r.getRoom(roomID)
	if !isHumanAdminOrOwner(room, d, r.cfg.BotID) {
		return "无权直接创建群应用（403）：仅群管理员或助手主人可触发应用创建。"
	}
	botMember, ok := findRoomMember(room, r.cfg.BotID)
	if !ok || botMember.AppCapability != "manage" {
		capLabel := botMember.AppCapability
		if capLabel == "" {
			capLabel = "none"
		}
		return fmt.Sprintf("缺少 manage 权限（当前 app_capability=%s），请在群设置中授权 manage 后重试。", capLabel)
	}

	spec := BuildCustomAppSpec(appName, d.Event.Seq, r.cfg.BotID)
	if err := r.installRoomApp(ctx, wsID, roomID, spec); err != nil {
		if isStatusErr(err, http.StatusForbidden) {
			return "无权直接创建群应用（403）：缺少 manage 权限或非管理员触发。"
		}
		return fmt.Sprintf("创建群应用「%s」失败：%v", spec.Name, err)
	}
	_ = r.RefreshRooms(ctx)
	return fmt.Sprintf("已创建并挂载群应用「%s」（app_id: %s），可在群顶栏应用胶囊中打开使用。", spec.Name, spec.AppID)
}

func (r *Runner) handleAskCardCommand(ctx context.Context, wsID, roomID, sender, title string) string {
	text := fmt.Sprintf("由 %s 发起确认卡「%s」，请选择是否继续执行。", sender, title)
	if err := r.createBotAskCard(ctx, wsID, roomID, title, text); err != nil {
		return fmt.Sprintf("发起确认卡「%s」失败：%v", title, err)
	}
	return fmt.Sprintf("已发起互动确认卡「%s」，请点击上方卡片选项确认。", title)
}

func (r *Runner) proposeRoomApp(ctx context.Context, workspaceID, roomID string, spec AppSpec, note string) error {
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/propose", r.cfg.ServerURL, url.PathEscape(roomID))
	body := map[string]any{
		"workspace_id": workspaceID,
		"spec":         spec,
		"note":         note,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
}

func (r *Runner) installRoomApp(ctx context.Context, workspaceID, roomID string, spec AppSpec) error {
	u := fmt.Sprintf("%s/v1/rooms/%s/apps", r.cfg.ServerURL, url.PathEscape(roomID))
	body := map[string]any{
		"workspace_id": workspaceID,
		"spec":         spec,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
}

func (r *Runner) createBotAskCard(ctx context.Context, workspaceID, roomID, title, text string) error {
	u := fmt.Sprintf("%s/v1/bots/%s/cards", r.cfg.ServerURL, url.PathEscape(r.cfg.BotID))
	body := map[string]any{
		"workspace_id": workspaceID,
		"room_id":      roomID,
		"title":        title,
		"text":         text,
		"options":      []string{"确认执行", "暂不处理"},
		"recommend":    0,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
}

func findRoomMember(room Room, id string) (RoomMember, bool) {
	for _, m := range room.Members {
		if m.ID == id {
			return m, true
		}
	}
	return RoomMember{}, false
}

func roomMentionTargets(room Room, botID string) []string {
	targets := make([]string, 0, len(room.Members)+1)
	if botID != "" {
		targets = append(targets, botID)
	}
	for _, m := range room.Members {
		if m.Kind == ActorBot || m.ID == botID {
			if m.Name != "" {
				targets = append(targets, m.Name)
			}
			if m.ID != "" {
				targets = append(targets, m.ID)
			}
		}
	}
	return targets
}

func isHumanAdminOrOwner(room Room, d BotDelivery, botID string) bool {
	if d.Event.ActorKind != "" && d.Event.ActorKind != ActorHuman {
		return false
	}
	if d.IsOwner {
		return true
	}
	if botM, ok := findRoomMember(room, botID); ok && botM.OwnerUserID != "" && botM.OwnerUserID == d.Event.ActorID {
		return true
	}
	if senderM, ok := findRoomMember(room, d.Event.ActorID); ok && senderM.IsAdmin {
		return true
	}
	return false
}

type httpStatusError struct {
	StatusCode int
	Body       string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("http %d: %s", e.StatusCode, e.Body)
}

func isStatusErr(err error, code int) bool {
	var he *httpStatusError
	return errors.As(err, &he) && he.StatusCode == code
}

func isConflictErr(err error) bool {
	return isStatusErr(err, http.StatusConflict)
}

func (r *Runner) doJSON(ctx context.Context, method, targetURL string, payload any, out any) error {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.cfg.BotKey)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &httpStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(rawResp)),
		}
	}
	if out != nil && len(bytes.TrimSpace(rawResp)) > 0 {
		if err := json.Unmarshal(rawResp, out); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) sendWSJSON(ctx context.Context, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	r.mu.RLock()
	ws := r.ws
	r.mu.RUnlock()
	if ws == nil {
		return errors.New("websocket not connected")
	}
	return ws.WriteText(ctx, raw)
}

func (r *Runner) setWS(ws *WSClient) {
	r.mu.Lock()
	r.ws = ws
	r.mu.Unlock()
}

func (r *Runner) clearWS(ws *WSClient) {
	r.mu.Lock()
	if r.ws == ws {
		r.ws = nil
	}
	r.mu.Unlock()
}

func (r *Runner) needsRoomRefresh(roomID string) bool {
	r.mu.RLock()
	rm, ok := r.rooms[roomID]
	stale := len(rm.Apps) == 0 && time.Since(r.lastRoomRefresh) > 500*time.Millisecond
	periodic := time.Since(r.lastRoomRefresh) > 2*time.Second
	r.mu.RUnlock()
	return !ok || stale || periodic
}

func (r *Runner) getRoom(roomID string) (Room, bool) {
	r.mu.RLock()
	rm, ok := r.rooms[roomID]
	r.mu.RUnlock()
	return rm, ok
}

func (r *Runner) registerStream(st activeStream) {
	r.mu.Lock()
	r.activeStreams[st.streamID] = st
	r.mu.Unlock()
}

func (r *Runner) unregisterStream(streamID string) {
	r.mu.Lock()
	delete(r.activeStreams, streamID)
	r.mu.Unlock()
}

func (r *Runner) markAppProcessed(roomID string, seq int64) bool {
	return markSeq(&r.mu, &r.processedAppSeqs, roomID, seq)
}

func (r *Runner) markReplied(roomID string, seq int64) bool {
	return markSeq(&r.mu, &r.repliedSeqs, roomID, seq)
}

func markSeq(mu *sync.RWMutex, m *map[string]struct{}, roomID string, seq int64) bool {
	if seq <= 0 {
		return true
	}
	key := fmt.Sprintf("%s:%d", roomID, seq)
	mu.Lock()
	defer mu.Unlock()
	if _, exists := (*m)[key]; exists {
		return false
	}
	if len(*m) > 10000 {
		*m = make(map[string]struct{})
	}
	(*m)[key] = struct{}{}
	return true
}

func slicesContains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
