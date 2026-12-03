package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/adapter"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/state"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/taskapi"
)

const dedupWindowPerRoom = 512

type Config struct {
	ServerURL         string
	BotID             string
	BotKey            string
	WorkspaceID       string
	Adapter           adapter.AgentAdapter
	SkillFile         string
	HandleAllMessages bool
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

func slicesContains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
