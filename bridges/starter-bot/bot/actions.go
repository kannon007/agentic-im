package bot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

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

	err := r.upsertAppEntity(ctx, ev.WorkspaceID, ev.RoomID, plan)
	if err != nil {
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
						err = r.upsertAppEntity(ctx, ev.WorkspaceID, ev.RoomID, plan)
						break
					}
				}
			}
		}
		if err != nil {
			r.cfg.Logger.Printf("starter-bot entity writeback failed app=%s: %v", plan.AppID, err)
			return
		}
	}
	if strings.TrimSpace(plan.ReplyText) != "" && ev.HopCount < 6 {
		wsID := ev.WorkspaceID
		if wsID == "" {
			wsID = r.cfg.WorkspaceID
		}
		if replyErr := r.commitReply(ctx, wsID, ev.RoomID, ev.Seq, ev.HopCount+1, "", plan.ReplyText); replyErr != nil {
			if !errors.Is(replyErr, context.Canceled) {
				r.cfg.Logger.Printf("starter-bot writeback reply failed room=%s seq=%d: %v", ev.RoomID, ev.Seq, replyErr)
			}
		}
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
		"workspace_id":     workspaceID,
		"client_msg_id":    fmt.Sprintf("starter-ent-%s-%s-%s-%d", r.cfg.BotID, roomID, plan.AppID, plan.Entity.SourceSeq),
		"expected_version": plan.ExpectedVersion,
		"entity":           plan.Entity,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
}

func (r *Runner) commitReply(ctx context.Context, workspaceID, roomID string, replyToSeq int64, hopCount int, streamID, text string) error {
	u := fmt.Sprintf("%s/v1/rooms/%s/events", r.cfg.ServerURL, url.PathEscape(roomID))
	clientMsgID := fmt.Sprintf("starter-msg-%s-%s-%d", r.cfg.BotID, roomID, replyToSeq)
	if streamID == "" {
		clientMsgID = fmt.Sprintf("starter-app-reply-%s-%s-%d", r.cfg.BotID, roomID, replyToSeq)
	}
	body := map[string]any{
		"workspace_id":     workspaceID,
		"client_msg_id":    clientMsgID,
		"closes_stream_id": streamID,
		"hop_count":        hopCount,
		"reply_to_seq":     replyToSeq,
		"text":             text,
	}
	return r.doJSON(ctx, http.MethodPost, u, body, nil)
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
