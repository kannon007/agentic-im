package daemon

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/adapter"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/taskapi"
)

const noReplySentinel = "[NO_REPLY]"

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
	isA2UIAction := ev.Kind == imclient.EventA2UIMessageAction
	cleanedInput := ev.Text()
	if deliv.IsMentioned && !isA2UIAction {
		mentionTargets := roomMentionTargets(room, d.cfg.BotID)
		cleanedInput = protocol.StripBotMentionPrefixes(cleanedInput, mentionTargets)
	}

	// Handle explicit session reset commands cleanly without spawning the CLI.
	if deliv.IsMentioned && !isA2UIAction && protocol.IsSessionResetCommand(cleanedInput) {
		_ = d.sessions.Clear(d.cfg.BotID, roomID)
		streamID := fmt.Sprintf("stream-%s-%d-%d", d.cfg.BotID, replySeq, d.streamCounter.Add(1))
		_ = d.commitReply(parentCtx, wsID, roomID, replySeq, ev.HopCount+1, streamID, "已重置本群会话上下文，下一条消息将从全新会话开始。", nil, nil)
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

	allowStream := deliv.IsMentioned && !isA2UIAction

	var taskToken string
	var taskURL string
	if d.taskAPI != nil {
		meta := taskapi.TurnMeta{ReplyToSeq: replySeq}
		if allowStream {
			meta.StreamID = streamID
		}
		tok, unreg, tErr := d.taskAPI.RegisterTurnWithMeta(turnCtx, roomID, d.cfg.BotID, meta)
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

	skillText := loadSkillFiles(d.cfg.SkillFile, d.cfg.Logger)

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
		EventKind:      ev.Kind,
		ReplyToSeq:     ev.ReplyToSeq,
		EventPayload:   ev.Payload,
		SenderID:       ev.ActorID,
		SenderName:     ev.ActorName,
		IsOwner:        deliv.IsOwner,
		IsMentioned:    deliv.IsMentioned,
		UserMessage:    cleanedInput,
		ReplyAncestors: deliv.ReplyAncestors,
		Attachments:    attachments,
		Apps:           apps,
		TaskAPIURL:     taskURL,
		TaskToken:      taskToken,
	})

	// Manage live WS stream updates + 6s keepalive heartbeat to prevent 15s client expiry.
	// Suppress live stream placeholder bubbles when !deliv.IsMentioned (passive all-message listener)
	// or during a2ui.message_action turns so button clicks update cards silently without flashing a bubble.
	startTime := time.Now()
	var streamMu sync.Mutex
	curStatus := "正在调用本地助手处理..."
	var curText string
	hasPartialText := false
	var lastSentAt time.Time

	emitStream := func(force bool, text string) {
		if !allowStream || turnCtx.Err() != nil {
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

	var hbStop chan struct{}
	var hbDone chan struct{}
	if allowStream {
		emitStream(true, curStatus)

		hbStop = make(chan struct{})
		hbDone = make(chan struct{})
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
	}

	var existingSession string
	if sess, ok := d.sessions.Get(d.cfg.BotID, roomID); ok && sess.Agent == d.cfg.Adapter.Name() {
		existingSession = sess.SessionID
	}

	extraEnv := map[string]string{
		"OPENIM_ROOM_ID":      roomID,
		"OPENIM_WORKSPACE_ID": wsID,
		"OPENIM_BOT_ID":       d.cfg.BotID,
		"OPENIM_EVENT_SEQ":    fmt.Sprintf("%d", replySeq),
		"OPENIM_EVENT_KIND":   string(ev.Kind),
		"OPENIM_OUTPUT_DIR":   outputDir,
		"OPENIM_INPUT_DIR":    inputDir,
		"OPENIM_IS_OWNER":     fmt.Sprintf("%t", deliv.IsOwner),
		"OPENIM_IS_MENTIONED": fmt.Sprintf("%t", deliv.IsMentioned),
	}
	if taskURL != "" {
		extraEnv["OPENIM_TASK_API_URL"] = taskURL
		extraEnv["OPENIM_TASK_TOKEN"] = taskToken
	}

	d.cfg.Logger.Printf("turn start room=%s seq=%d adapter=%s resume=%t is_owner=%t is_mentioned=%t",
		roomID, replySeq, d.cfg.Adapter.Name(), existingSession != "", deliv.IsOwner, deliv.IsMentioned)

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
			displayText := protocol.SanitizeStreamText(fullText)
			if strings.TrimSpace(displayText) == "" {
				return
			}
			streamMu.Lock()
			hasPartialText = true
			curText = displayText
			streamMu.Unlock()
			emitStream(false, displayText)
		},
	})

	if hbStop != nil {
		close(hbStop)
		<-hbDone
	}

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
	var replyA2UI map[string]any
	silent := false
	if runErr != nil {
		d.cfg.Logger.Printf("turn failed room=%s seq=%d elapsed=%s err=%v", roomID, replySeq, time.Since(startTime).Round(time.Millisecond), runErr)
		if !deliv.IsMentioned || isA2UIAction {
			silent = true
		} else {
			replyText = fmt.Sprintf("本地助手执行返回错误：%v", runErr)
		}
	} else {
		parsed := protocol.ParseAgentOutput(res.FinalText, outputDir)
		switch parsed.Kind {
		case protocol.ReplyA2UI:
			replyText = parsed.Caption
			replyA2UI = parsed.A2UI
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
			if replyText == noReplySentinel {
				silent = true
			} else if replyText == "" {
				if !deliv.IsMentioned || isA2UIAction {
					silent = true
				} else {
					replyText = strings.TrimSpace(res.RawStderr)
					if replyText == "" {
						replyText = "本地助手已处理完成，未返回文本内容。"
					}
				}
			}
		}
	}

	var commitErr error
	if silent {
		d.cfg.Logger.Printf("turn silent room=%s seq=%d elapsed=%s is_mentioned=%t is_a2ui_action=%t",
			roomID, replySeq, time.Since(startTime).Round(time.Millisecond), deliv.IsMentioned, isA2UIAction)
	} else {
		closesStream := ""
		if allowStream {
			closesStream = streamID
		}
		commitErr = d.commitReply(parentCtx, wsID, roomID, replySeq, ev.HopCount+1, closesStream, replyText, extraPayload, replyA2UI)
		if commitErr != nil {
			d.cfg.Logger.Printf("commit reply failed room=%s seq=%d: %v", roomID, replySeq, commitErr)
		} else {
			d.cfg.Logger.Printf("turn committed room=%s seq=%d elapsed=%s session=%s",
				roomID, replySeq, time.Since(startTime).Round(time.Millisecond), res.SessionID)
		}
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

func (d *Daemon) commitReply(ctx context.Context, workspaceID, roomID string, replyToSeq int64, hopCount int, streamID, text string, extraPayload map[string]any, a2ui map[string]any) error {
	var replyPtr *int64
	clientMsgID := fmt.Sprintf("bridge-msg-%s-%s-%d", d.cfg.BotID, roomID, replyToSeq)
	if replyToSeq > 0 {
		v := replyToSeq
		replyPtr = &v
	} else {
		clientMsgID = fmt.Sprintf("bridge-msg-%s-%s-n%d", d.cfg.BotID, roomID, d.streamCounter.Add(1))
	}
	_, err := d.client.PostMessage(ctx, roomID, imclient.PostMessageRequest{
		WorkspaceID:    workspaceID,
		ClientMsgID:    clientMsgID,
		ClosesStreamID: streamID,
		ReplyToSeq:     replyPtr,
		Text:           text,
		HopCount:       hopCount,
		Payload:        extraPayload,
		A2UI:           a2ui,
	})
	return err
}
