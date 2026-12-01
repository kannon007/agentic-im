package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"encoding/json"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/adapter"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/state"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/taskapi"
)

const (
	maxAttachmentDownloadBytes = 10 << 20
	dedupWindowPerRoom         = 512
)

type Config struct {
	ServerURL         string
	BotID             string
	BotKey            string
	WorkspaceID       string
	Adapter           adapter.AgentAdapter
	SkillFile         string
	WorkDir           string
	SessionFile       string
	MaxConcurrency    int
	RoomQueueSize     int
	HeartbeatInterval time.Duration
	StreamThrottle    time.Duration
	ReconnectDelay    time.Duration
	PingInterval      time.Duration
	AckLimit          int
	HTTPClient        *http.Client
	DisableTaskAPI    bool
	Logger            *log.Logger

	OnWSConnected    func()
	OnBacklogHandled func(imclient.BacklogNotice)
	OnTurnDone       func(roomID string, seq int64, err error)
}

type activeStream struct {
	streamID   string
	roomID     string
	replyToSeq int64
	cancel     context.CancelFunc
}

type queuedTask struct {
	delivery   imclient.BotDelivery
	ackAfter   bool
	ackOnlySeq int64
	replySeq   int64
}

type roomWorker struct {
	ch chan queuedTask
}

type ringDedup struct {
	order []int64
	set   map[int64]struct{}
}

func (d *ringDedup) mark(seq int64) bool {
	if seq <= 0 {
		return true
	}
	if d.set == nil {
		d.set = make(map[int64]struct{})
	}
	if _, ok := d.set[seq]; ok {
		return false
	}
	if len(d.order) >= dedupWindowPerRoom {
		evict := d.order[0]
		d.order = d.order[1:]
		delete(d.set, evict)
	}
	d.order = append(d.order, seq)
	d.set[seq] = struct{}{}
	return true
}

// Daemon connects a local desktop agent adapter (Codex / OpenClaw / generic)
// to agentic-im-server over WebSocket + REST with zero-trust credential isolation,
// per-room FIFO serialization, live streaming heartbeat, and deferred sequential ACK.
type Daemon struct {
	cfg      Config
	client   *imclient.Client
	sessions *state.SessionStore
	taskAPI  *taskapi.Server
	sem      chan struct{}

	mu              sync.RWMutex
	rooms           map[string]imclient.Room
	lastRoomRefresh time.Time
	activeStreams   map[string]activeStream
	roomWorkers     map[string]*roomWorker
	dedupByRoom     map[string]*ringDedup
	ackedSeqs       map[string]int64
	ws              *imclient.WSClient

	streamCounter atomic.Int64
	workersWG     sync.WaitGroup
}

func New(cfg Config) (*Daemon, error) {
	cfg.ServerURL = strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	cfg.BotID = strings.TrimSpace(cfg.BotID)
	cfg.BotKey = strings.TrimSpace(cfg.BotKey)
	if cfg.ServerURL == "" {
		return nil, errors.New("server URL is required")
	}
	if cfg.BotID == "" {
		return nil, errors.New("bot_id is required")
	}
	if cfg.BotKey == "" {
		return nil, errors.New("bot_key is required")
	}
	if cfg.Adapter == nil {
		return nil, errors.New("agent adapter is required")
	}
	if cfg.WorkspaceID == "" {
		cfg.WorkspaceID = "ws_default"
	}
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = 2
	}
	if cfg.RoomQueueSize <= 0 {
		cfg.RoomQueueSize = 32
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 6 * time.Second
	}
	if cfg.StreamThrottle <= 0 {
		cfg.StreamThrottle = 250 * time.Millisecond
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
	if cfg.WorkDir == "" {
		if wd, err := os.Getwd(); err == nil {
			cfg.WorkDir = wd
		}
	}

	sessStore, err := state.NewSessionStore(cfg.SessionFile)
	if err != nil {
		return nil, fmt.Errorf("init session store: %w", err)
	}

	client := imclient.NewClient(cfg.ServerURL, cfg.BotKey, cfg.WorkspaceID, cfg.BotID, cfg.HTTPClient)
	return &Daemon{
		cfg:           cfg,
		client:        client,
		sessions:      sessStore,
		sem:           make(chan struct{}, cfg.MaxConcurrency),
		rooms:         make(map[string]imclient.Room),
		activeStreams: make(map[string]activeStream),
		roomWorkers:   make(map[string]*roomWorker),
		dedupByRoom:   make(map[string]*ringDedup),
		ackedSeqs:     make(map[string]int64),
	}, nil
}

func (d *Daemon) Run(ctx context.Context) error {
	if !d.cfg.DisableTaskAPI {
		tapi, err := taskapi.Start(d.client)
		if err != nil {
			return fmt.Errorf("start local task api: %w", err)
		}
		d.taskAPI = tapi
		defer func() { _ = tapi.Close() }()
		d.cfg.Logger.Printf("local task callback ready at %s", tapi.URL())
	}

	defer d.shutdownWorkers()

	backoff := d.cfg.ReconnectDelay
	for {
		if ctx.Err() != nil {
			return nil
		}
		err := d.runSession(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			d.cfg.Logger.Printf("ws session ended (%v); reconnecting in %s", err, backoff)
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

func (d *Daemon) shutdownWorkers() {
	d.workersWG.Wait()
	d.mu.Lock()
	d.roomWorkers = make(map[string]*roomWorker)
	d.mu.Unlock()
}

func (d *Daemon) runSession(daemonCtx context.Context) error {
	if err := d.refreshRooms(daemonCtx); err != nil {
		d.cfg.Logger.Printf("initial room refresh warning: %v", err)
	}

	ws, err := imclient.DialWS(daemonCtx, d.cfg.ServerURL, d.cfg.BotKey, d.cfg.WorkspaceID)
	if err != nil {
		return err
	}
	d.setWS(ws)
	defer func() {
		d.clearWS(ws)
		_ = ws.Close()
	}()

	if d.cfg.OnWSConnected != nil {
		d.cfg.OnWSConnected()
	}

	sessionCtx, cancelSession := context.WithCancel(daemonCtx)
	defer cancelSession()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(d.cfg.PingInterval)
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
		if err := d.HandleWSFrame(daemonCtx, raw); err != nil {
			d.cfg.Logger.Printf("ws frame warning: %v", err)
		}
	}

	cancelSession()
	wg.Wait()
	return readErr
}

// HandleWSFrame decodes a WebSocket frame and dispatches it without blocking the WS reader.
func (d *Daemon) HandleWSFrame(ctx context.Context, raw []byte) error {
	msg, err := imclient.DecodeWSMessage(raw)
	if err != nil {
		return err
	}

	if msg.Ephemeral != nil {
		if msg.Ephemeral.EphemeralKind == "cancel" {
			d.handleCancel(*msg.Ephemeral)
		}
		return nil
	}

	if msg.SyncRequired {
		d.workersWG.Add(1)
		go func() {
			defer d.workersWG.Done()
			_, _ = d.pullAndEnqueueDeliveries(ctx, "", 0, nil, true)
		}()
		return nil
	}

	if msg.BacklogNotice != nil {
		bn := *msg.BacklogNotice
		d.workersWG.Add(1)
		go func() {
			defer d.workersWG.Done()
			if err := d.handleBacklogNotice(ctx, bn); err != nil {
				d.cfg.Logger.Printf("backlog notice warning room=%s: %v", bn.RoomID, err)
			}
		}()
		return nil
	}

	if msg.Delivery != nil {
		d.enqueueDelivery(ctx, *msg.Delivery, true)
		return nil
	}

	if len(msg.DeliveryBatch) > 0 {
		for _, deliv := range msg.DeliveryBatch {
			d.enqueueDelivery(ctx, deliv, true)
		}
		return nil
	}

	if msg.RawEvent != nil {
		ev := *msg.RawEvent
		deliv := imclient.BotDelivery{
			BotID:       d.cfg.BotID,
			RoomID:      ev.RoomID,
			IsMentioned: slicesContains(ev.MentionedIDs, d.cfg.BotID),
			Event:       ev,
		}
		d.enqueueDelivery(ctx, deliv, false)
	}
	return nil
}

func (d *Daemon) enqueueDelivery(ctx context.Context, deliv imclient.BotDelivery, ackAfter bool) {
	ev := deliv.Event
	if ev.RoomID == "" {
		ev.RoomID = deliv.RoomID
	}
	if ev.WorkspaceID == "" {
		ev.WorkspaceID = d.cfg.WorkspaceID
	}
	deliv.Event = ev

	// Immediately unblock any mid-turn WaitForCardAnswer call before queuing ACK behind the turn.
	if ev.Kind == imclient.EventA2UICardAnswered && d.taskAPI != nil {
		d.taskAPI.NotifyCardAnswer(ev)
	}

	if ev.ActorID == d.cfg.BotID {
		return
	}

	isMentionEvent := ev.Kind == imclient.EventChatMessage || ev.Kind == imclient.EventAgentTaskQueued
	if !isMentionEvent || !deliv.IsMentioned {
		if ackAfter && ev.Seq > 0 {
			d.enqueueRoomTask(ctx, ev.RoomID, queuedTask{
				delivery:   deliv,
				ackOnlySeq: ev.Seq,
			})
		}
		return
	}

	replySeq := ev.Seq
	if ev.Kind == imclient.EventAgentTaskQueued && ev.ReplyToSeq != nil && *ev.ReplyToSeq > 0 {
		replySeq = *ev.ReplyToSeq
	}
	if !d.markReplied(ev.RoomID, replySeq) {
		if ackAfter && ev.Seq > 0 {
			d.enqueueRoomTask(ctx, ev.RoomID, queuedTask{
				delivery:   deliv,
				ackOnlySeq: ev.Seq,
			})
		}
		return
	}

	d.enqueueRoomTask(ctx, ev.RoomID, queuedTask{
		delivery: deliv,
		ackAfter: ackAfter,
		replySeq: replySeq,
	})
}

func (d *Daemon) handleBacklogNotice(ctx context.Context, notice imclient.BacklogNotice) error {
	if d.cfg.OnBacklogHandled != nil {
		defer d.cfg.OnBacklogHandled(notice)
	}

	if len(notice.MentionedSeqs) > 0 {
		wanted := make(map[int64]bool, len(notice.MentionedSeqs))
		var minSeq int64
		for _, seq := range notice.MentionedSeqs {
			wanted[seq] = true
			if minSeq == 0 || seq < minSeq {
				minSeq = seq
			}
		}

		for _, ev := range notice.RecentTail {
			if wanted[ev.Seq] {
				delete(wanted, ev.Seq)
				d.enqueueDelivery(ctx, imclient.BotDelivery{
					BotID:       d.cfg.BotID,
					RoomID:      notice.RoomID,
					IsMentioned: true,
					Event:       ev,
				}, false)
			}
		}

		if len(wanted) > 0 {
			after := minSeq - 1
			if after < 0 {
				after = 0
			}
			if _, err := d.pullAndEnqueueDeliveries(ctx, notice.RoomID, after, wanted, false); err != nil {
				return err
			}
		}
	}

	if notice.ToSeq > 0 {
		wsID := d.cfg.WorkspaceID
		if rm, ok := d.getRoom(notice.RoomID); ok && rm.WorkspaceID != "" {
			wsID = rm.WorkspaceID
		}
		d.enqueueRoomTask(ctx, notice.RoomID, queuedTask{
			delivery: imclient.BotDelivery{
				BotID:  d.cfg.BotID,
				RoomID: notice.RoomID,
				Event: imclient.RoomEvent{
					WorkspaceID: wsID,
					RoomID:      notice.RoomID,
					Seq:         notice.ToSeq,
				},
			},
			ackOnlySeq: notice.ToSeq,
		})
	}
	return nil
}

func (d *Daemon) pullAndEnqueueDeliveries(ctx context.Context, roomID string, afterSeq int64, filterSeqs map[int64]bool, ackAfter bool) (int64, error) {
	cursor := afterSeq
	var maxSeen int64

	for {
		resp, err := d.client.PullBotDeliveries(ctx, d.cfg.BotID, roomID, cursor, d.cfg.AckLimit)
		if err != nil {
			return maxSeen, err
		}
		for _, deliv := range resp.Deliveries {
			if deliv.Event.Seq > maxSeen {
				maxSeen = deliv.Event.Seq
			}
			if filterSeqs != nil {
				if !filterSeqs[deliv.Event.Seq] {
					continue
				}
				delete(filterSeqs, deliv.Event.Seq)
			}
			d.enqueueDelivery(ctx, deliv, ackAfter)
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

func (d *Daemon) enqueueRoomTask(ctx context.Context, roomID string, task queuedTask) {
	if roomID == "" {
		return
	}
	d.mu.Lock()
	if ctx.Err() != nil {
		d.mu.Unlock()
		return
	}
	rw, ok := d.roomWorkers[roomID]
	if !ok {
		rw = &roomWorker{
			ch: make(chan queuedTask, d.cfg.RoomQueueSize),
		}
		d.roomWorkers[roomID] = rw
		d.workersWG.Add(1)
		go d.runRoomWorker(ctx, roomID, rw)
	}
	ch := rw.ch
	d.mu.Unlock()

	select {
	case ch <- task:
	default:
		d.cfg.Logger.Printf("room queue full (%d), dropping task room=%s seq=%d", d.cfg.RoomQueueSize, roomID, task.delivery.Event.Seq)
	}
}

func (d *Daemon) runRoomWorker(ctx context.Context, roomID string, rw *roomWorker) {
	defer d.workersWG.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-rw.ch:
			if ctx.Err() != nil {
				return
			}
			if task.ackOnlySeq > 0 {
				d.deferredAck(ctx, task.delivery.Event.WorkspaceID, roomID, task.ackOnlySeq)
				continue
			}
			d.executeMentionTurn(ctx, task)
		}
	}
}

func (d *Daemon) executeMentionTurn(parentCtx context.Context, task queuedTask) {
	deliv := task.delivery
	ev := deliv.Event
	roomID := ev.RoomID
	if roomID == "" {
		roomID = deliv.RoomID
	}
	wsID := ev.WorkspaceID
	if wsID == "" {
		wsID = d.cfg.WorkspaceID
	}
	replySeq := task.replySeq
	if replySeq <= 0 {
		replySeq = ev.Seq
	}

	if ev.HopCount >= 6 {
		d.cfg.Logger.Printf("skipping reply at hop_count=%d to respect circuit breaker", ev.HopCount)
		if task.ackAfter {
			d.deferredAck(parentCtx, wsID, roomID, ev.Seq)
		}
		return
	}

	if d.needsRoomRefresh(roomID) {
		_ = d.refreshRooms(parentCtx)
	}
	room, _ := d.getRoom(roomID)
	mentionTargets := roomMentionTargets(room, d.cfg.BotID)
	cleanedInput := protocol.StripBotMentionPrefixes(ev.Text(), mentionTargets)

	// Handle explicit session reset commands cleanly without spawning the CLI.
	if protocol.IsSessionResetCommand(cleanedInput) {
		_ = d.sessions.Clear(d.cfg.BotID, roomID)
		streamID := fmt.Sprintf("stream-%s-%d-%d", d.cfg.BotID, replySeq, d.streamCounter.Add(1))
		_ = d.commitReply(parentCtx, wsID, roomID, replySeq, ev.HopCount+1, streamID, "已重置本群会话上下文，下一条消息将从全新会话开始。", nil)
		if task.ackAfter {
			d.deferredAck(parentCtx, wsID, roomID, ev.Seq)
		}
		if d.cfg.OnTurnDone != nil {
			d.cfg.OnTurnDone(roomID, replySeq, nil)
		}
		return
	}

	// Acquire global concurrency semaphore so local machine resources stay bounded.
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	case <-parentCtx.Done():
		return
	}

	streamID := fmt.Sprintf("stream-%s-%d-%d", d.cfg.BotID, replySeq, d.streamCounter.Add(1))
	turnCtx, cancelTurn := context.WithCancel(parentCtx)
	d.registerStream(activeStream{
		streamID:   streamID,
		roomID:     roomID,
		replyToSeq: replySeq,
		cancel:     cancelTurn,
	})
	defer func() {
		cancelTurn()
		d.unregisterStream(streamID)
	}()

	var taskToken string
	var taskURL string
	if d.taskAPI != nil {
		tok, unreg, tErr := d.taskAPI.RegisterTurn(turnCtx, roomID, d.cfg.BotID)
		if tErr == nil {
			taskToken = tok
			taskURL = d.taskAPI.URL()
			defer unreg()
		}
	}

	// Prepare per-turn isolated temp directories for downloaded attachments and output files.
	inputDir, inErr := os.MkdirTemp("", "openim-in-*")
	if inErr == nil {
		defer func() { _ = os.RemoveAll(inputDir) }()
	}
	outputDir, outErr := os.MkdirTemp("", "openim-out-*")
	if outErr == nil {
		defer func() { _ = os.RemoveAll(outputDir) }()
	}

	attachments, imagePaths := d.prepareAttachments(turnCtx, roomID, ev, deliv.ReplyAncestors, inputDir)

	var skillText string
	if path := strings.TrimSpace(d.cfg.SkillFile); path != "" {
		if rawSkill, err := os.ReadFile(path); err == nil {
			skillText = string(rawSkill)
		} else {
			d.cfg.Logger.Printf("read skill_file %q warning: %v", path, err)
		}
	}

	var apps []imclient.AppSpec
	for _, sp := range room.Apps {
		apps = append(apps, sp)
	}
	if cleanedInput == "" {
		cleanedInput = ev.Text()
	}

	prompt := protocol.BuildTurnPrompt(protocol.TurnContext{
		SkillContent:   skillText,
		WorkspaceID:    wsID,
		RoomID:         roomID,
		RoomName:       room.Name,
		Seq:            replySeq,
		SenderID:       ev.ActorID,
		SenderName:     ev.ActorName,
		IsOwner:        deliv.IsOwner,
		UserMessage:    cleanedInput,
		ReplyAncestors: deliv.ReplyAncestors,
		Attachments:    attachments,
		Apps:           apps,
		TaskAPIURL:     taskURL,
		TaskToken:      taskToken,
	})

	// Manage live WS stream updates + 6s keepalive heartbeat to prevent 15s client expiry.
	startTime := time.Now()
	var streamMu sync.Mutex
	curStatus := "正在调用本地助手处理..."
	var curText string
	hasPartialText := false
	var lastSentAt time.Time

	emitStream := func(force bool, text string) {
		if turnCtx.Err() != nil {
			return
		}
		streamMu.Lock()
		if !force && time.Since(lastSentAt) < d.cfg.StreamThrottle {
			streamMu.Unlock()
			return
		}
		lastSentAt = time.Now()
		streamMu.Unlock()

		seq := replySeq
		_ = d.sendWSJSON(turnCtx, imclient.EphemeralFrame{
			Plane:         "ephemeral",
			EphemeralKind: "stream",
			RoomID:        roomID,
			ActorID:       d.cfg.BotID,
			StreamID:      streamID,
			ReplyToSeq:    &seq,
			Payload: map[string]any{
				"delta": text,
				"text":  text,
			},
		})
	}

	emitStream(true, curStatus)

	hbStop := make(chan struct{})
	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		ticker := time.NewTicker(d.cfg.HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-turnCtx.Done():
				return
			case <-hbStop:
				return
			case <-ticker.C:
				streamMu.Lock()
				since := time.Since(lastSentAt)
				shouldSend := since >= (d.cfg.HeartbeatInterval - 200*time.Millisecond)
				txt := curText
				st := curStatus
				partial := hasPartialText
				streamMu.Unlock()
				if !shouldSend {
					continue
				}
				if partial && txt != "" {
					emitStream(true, txt)
				} else {
					elapsed := int(time.Since(startTime).Seconds())
					if elapsed < 1 {
						elapsed = 1
					}
					emitStream(true, fmt.Sprintf("%s（已运行 %ds）", st, elapsed))
				}
			}
		}
	}()

	var existingSession string
	if sess, ok := d.sessions.Get(d.cfg.BotID, roomID); ok && sess.Agent == d.cfg.Adapter.Name() {
		existingSession = sess.SessionID
	}

	extraEnv := map[string]string{
		"OPENIM_ROOM_ID":      roomID,
		"OPENIM_WORKSPACE_ID": wsID,
		"OPENIM_BOT_ID":       d.cfg.BotID,
		"OPENIM_EVENT_SEQ":    fmt.Sprintf("%d", replySeq),
		"OPENIM_OUTPUT_DIR":   outputDir,
		"OPENIM_INPUT_DIR":    inputDir,
		"OPENIM_IS_OWNER":     fmt.Sprintf("%t", deliv.IsOwner),
	}
	if taskURL != "" {
		extraEnv["OPENIM_TASK_API_URL"] = taskURL
		extraEnv["OPENIM_TASK_TOKEN"] = taskToken
	}

	d.cfg.Logger.Printf("turn start room=%s seq=%d adapter=%s resume=%t is_owner=%t",
		roomID, replySeq, d.cfg.Adapter.Name(), existingSession != "", deliv.IsOwner)

	res, runErr := d.cfg.Adapter.RunTurn(turnCtx, adapter.RunRequest{
		Prompt:     prompt,
		WorkDir:    d.cfg.WorkDir,
		OutputDir:  outputDir,
		SessionID:  existingSession,
		BotID:      d.cfg.BotID,
		RoomID:     roomID,
		ImagePaths: imagePaths,
		ExtraEnv:   extraEnv,
		OnStatus: func(st string) {
			if strings.TrimSpace(st) == "" {
				return
			}
			streamMu.Lock()
			if hasPartialText {
				streamMu.Unlock()
				return
			}
			curStatus = st
			streamMu.Unlock()
			emitStream(false, st)
		},
		OnTextUpdate: func(fullText string) {
			if strings.TrimSpace(fullText) == "" {
				return
			}
			streamMu.Lock()
			hasPartialText = true
			curText = fullText
			streamMu.Unlock()
			emitStream(false, fullText)
		},
	})

	close(hbStop)
	<-hbDone

	if turnCtx.Err() != nil {
		d.cfg.Logger.Printf("turn canceled room=%s seq=%d elapsed=%s", roomID, replySeq, time.Since(startTime).Round(time.Millisecond))
		if task.ackAfter {
			d.deferredAck(parentCtx, wsID, roomID, ev.Seq)
		}
		if d.cfg.OnTurnDone != nil {
			d.cfg.OnTurnDone(roomID, replySeq, turnCtx.Err())
		}
		return
	}

	if res.SessionID != "" {
		_ = d.sessions.Set(d.cfg.BotID, roomID, d.cfg.Adapter.Name(), res.SessionID)
	}

	var replyText string
	var extraPayload map[string]any
	if runErr != nil {
		d.cfg.Logger.Printf("turn failed room=%s seq=%d elapsed=%s err=%v", roomID, replySeq, time.Since(startTime).Round(time.Millisecond), runErr)
		replyText = fmt.Sprintf("本地助手执行返回错误：%v", runErr)
	} else {
		parsed := protocol.ParseAgentOutput(res.FinalText, outputDir)
		switch parsed.Kind {
		case protocol.ReplyPlayableHTML:
			up, upErr := d.client.UploadArtifact(parentCtx, roomID, parsed.Filename, "text/html; charset=utf-8", parsed.HTMLBytes)
			if upErr != nil {
				replyText = fmt.Sprintf("互动网页《%s》生成完成，但上传附件失败：%v", parsed.Title, upErr)
			} else {
				att := map[string]any{
					"artifact_id":  up.ArtifactID,
					"media_kind":   "playable_html",
					"filename":     up.Filename,
					"content_type": up.ContentType,
					"size":         up.Size,
					"url":          up.URL,
					"title":        parsed.Title,
					"aspect_ratio": parsed.AspectRatio,
				}
				if len(parsed.PosterBytes) > 0 {
					if pUp, pErr := d.client.UploadArtifact(parentCtx, roomID, parsed.PosterFilename, parsed.PosterContentType, parsed.PosterBytes); pErr == nil {
						att["poster_artifact_id"] = pUp.ArtifactID
					}
				}
				extraPayload = map[string]any{"attachment": att}
				replyText = parsed.Caption
			}
		case protocol.ReplyPlayableURL:
			extraPayload = map[string]any{
				"attachment": map[string]any{
					"media_kind":   "playable_url",
					"filename":     parsed.Filename,
					"content_type": "text/uri-list",
					"size":         0,
					"url":          parsed.EntryURL,
					"entry_url":    parsed.EntryURL,
					"title":        parsed.Title,
					"aspect_ratio": parsed.AspectRatio,
				},
			}
			replyText = parsed.Caption
		default:
			replyText = strings.TrimSpace(parsed.Caption)
			if replyText == "" {
				replyText = strings.TrimSpace(res.RawStderr)
			}
			if replyText == "" {
				replyText = "本地助手已处理完成，未返回文本内容。"
			}
		}
	}

	commitErr := d.commitReply(parentCtx, wsID, roomID, replySeq, ev.HopCount+1, streamID, replyText, extraPayload)
	if commitErr != nil {
		d.cfg.Logger.Printf("commit reply failed room=%s seq=%d: %v", roomID, replySeq, commitErr)
	} else {
		d.cfg.Logger.Printf("turn committed room=%s seq=%d elapsed=%s session=%s",
			roomID, replySeq, time.Since(startTime).Round(time.Millisecond), res.SessionID)
	}

	if task.ackAfter {
		d.deferredAck(parentCtx, wsID, roomID, ev.Seq)
	}
	if d.cfg.OnTurnDone != nil {
		finalErr := runErr
		if finalErr == nil {
			finalErr = commitErr
		}
		d.cfg.OnTurnDone(roomID, replySeq, finalErr)
	}
}

func (d *Daemon) prepareAttachments(
	ctx context.Context,
	roomID string,
	ev imclient.RoomEvent,
	ancestors []imclient.RoomEvent,
	inputDir string,
) ([]protocol.PromptAttachment, []string) {
	if inputDir == "" {
		return nil, nil
	}
	type candidate struct {
		seq int64
		att imclient.Attachment
	}
	var candidates []candidate
	for _, anc := range ancestors {
		if att, ok := anc.Attachment(); ok {
			candidates = append(candidates, candidate{seq: anc.Seq, att: att})
		}
	}
	if att, ok := ev.Attachment(); ok {
		candidates = append(candidates, candidate{seq: ev.Seq, att: att})
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	var out []protocol.PromptAttachment
	var images []string
	seen := make(map[string]struct{})
	for idx, c := range candidates {
		if c.att.ArtifactID == "" {
			continue
		}
		if _, dup := seen[c.att.ArtifactID]; dup {
			continue
		}
		seen[c.att.ArtifactID] = struct{}{}

		data, ct, srvName, err := d.client.DownloadArtifact(ctx, roomID, c.att.ArtifactID, maxAttachmentDownloadBytes)
		if err != nil {
			d.cfg.Logger.Printf("download attachment %s warning: %v", c.att.ArtifactID, err)
			continue
		}
		name := sanitizeLocalFilename(c.att.Filename)
		if name == "" {
			name = sanitizeLocalFilename(srvName)
		}
		if name == "" {
			name = c.att.ArtifactID
		}
		dest := filepath.Join(inputDir, fmt.Sprintf("%02d_%s", idx+1, name))
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			continue
		}
		if ct == "" {
			ct = c.att.ContentType
		}
		out = append(out, protocol.PromptAttachment{
			LocalPath:   dest,
			Filename:    name,
			MediaKind:   c.att.MediaKind,
			ContentType: ct,
			Size:        int64(len(data)),
			SourceSeq:   c.seq,
		})
		if c.att.MediaKind == "image" || strings.HasPrefix(strings.ToLower(ct), "image/") {
			images = append(images, dest)
		}
	}
	return out, images
}

func (d *Daemon) commitReply(ctx context.Context, workspaceID, roomID string, replyToSeq int64, hopCount int, streamID, text string, extraPayload map[string]any) error {
	_, err := d.client.PostMessage(ctx, roomID, imclient.PostMessageRequest{
		WorkspaceID:    workspaceID,
		ClientMsgID:    fmt.Sprintf("bridge-msg-%s-%s-%d", d.cfg.BotID, roomID, replyToSeq),
		ClosesStreamID: streamID,
		ReplyToSeq:     &replyToSeq,
		Text:           text,
		HopCount:       hopCount,
		Payload:        extraPayload,
	})
	return err
}

func (d *Daemon) deferredAck(ctx context.Context, workspaceID, roomID string, toSeq int64) {
	if toSeq <= 0 {
		return
	}
	if workspaceID == "" {
		workspaceID = d.cfg.WorkspaceID
	}
	ackKey := workspaceID + "::" + roomID
	d.mu.RLock()
	prev := d.ackedSeqs[ackKey]
	d.mu.RUnlock()
	if toSeq <= prev {
		return
	}
	if _, err := d.client.AckBot(ctx, d.cfg.BotID, roomID, toSeq); err != nil {
		d.cfg.Logger.Printf("ack warning room=%s seq=%d: %v", roomID, toSeq, err)
		return
	}
	d.mu.Lock()
	if toSeq > d.ackedSeqs[ackKey] {
		d.ackedSeqs[ackKey] = toSeq
	}
	d.mu.Unlock()
}

func (d *Daemon) handleCancel(frame imclient.EphemeralFrame) {
	if frame.TargetBotID != "" && frame.TargetBotID != d.cfg.BotID {
		return
	}
	d.mu.RLock()
	var toCancel []context.CancelFunc
	for _, st := range d.activeStreams {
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
	d.mu.RUnlock()
	for _, cancel := range toCancel {
		cancel()
	}
}

func (d *Daemon) refreshRooms(ctx context.Context) error {
	summaries, err := d.client.ListRooms(ctx)
	if err != nil {
		return err
	}
	d.mu.Lock()
	for _, sum := range summaries {
		d.rooms[sum.Room.RoomID] = sum.Room
	}
	d.lastRoomRefresh = time.Now()
	d.mu.Unlock()
	return nil
}

func (d *Daemon) needsRoomRefresh(roomID string) bool {
	d.mu.RLock()
	_, ok := d.rooms[roomID]
	stale := time.Since(d.lastRoomRefresh) > 10*time.Second
	d.mu.RUnlock()
	return !ok || stale
}

func (d *Daemon) getRoom(roomID string) (imclient.Room, bool) {
	d.mu.RLock()
	rm, ok := d.rooms[roomID]
	d.mu.RUnlock()
	return rm, ok
}

func (d *Daemon) registerStream(st activeStream) {
	d.mu.Lock()
	d.activeStreams[st.streamID] = st
	d.mu.Unlock()
}

func (d *Daemon) unregisterStream(streamID string) {
	d.mu.Lock()
	delete(d.activeStreams, streamID)
	d.mu.Unlock()
}

func (d *Daemon) markReplied(roomID string, seq int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	dd, ok := d.dedupByRoom[roomID]
	if !ok {
		dd = &ringDedup{}
		d.dedupByRoom[roomID] = dd
	}
	return dd.mark(seq)
}

func (d *Daemon) sendWSJSON(ctx context.Context, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	d.mu.RLock()
	ws := d.ws
	d.mu.RUnlock()
	if ws == nil {
		return errors.New("websocket not connected")
	}
	return ws.WriteText(ctx, raw)
}

func (d *Daemon) setWS(ws *imclient.WSClient) {
	d.mu.Lock()
	d.ws = ws
	d.mu.Unlock()
}

func (d *Daemon) clearWS(ws *imclient.WSClient) {
	d.mu.Lock()
	if d.ws == ws {
		d.ws = nil
	}
	d.mu.Unlock()
}

func roomMentionTargets(room imclient.Room, botID string) []string {
	targets := make([]string, 0, len(room.Members)+1)
	if botID != "" {
		targets = append(targets, botID)
	}
	for _, m := range room.Members {
		if m.Kind == imclient.ActorBot || m.ID == botID {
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

func sanitizeLocalFilename(name string) string {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == ".." || name == "/" || name == "\\" {
		return ""
	}
	name = strings.ReplaceAll(name, "..", "_")
	return name
}

func slicesContains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
