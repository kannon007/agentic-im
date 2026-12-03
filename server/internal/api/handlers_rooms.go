package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
)

func (s *Server) handleMeSync(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.ActorKind != domain.ActorHuman {
		writeErr(w, http.StatusForbidden, domain.ErrMentionOnlySyncDenied)
		return
	}
	if p.IsDelegated && !p.HasScope("read:messages") && !p.HasScope("reply:allowlist") {
		writeErr(w, http.StatusForbidden, domain.ErrDelegationScopeDenied)
		return
	}
	wsID := r.URL.Query().Get("workspace_id")
	afterPts, _ := strconv.ParseInt(r.URL.Query().Get("after_pts"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	resp, err := s.kernel.MeSync(r.Context(), wsID, p.ActorID, afterPts, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	for i := range resp.Rooms {
		resp.Rooms[i].Room = sanitizeAPIRoom(resp.Rooms[i].Room)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	wsID := r.URL.Query().Get("workspace_id")
	summaries, err := s.kernel.ListUserRoomsWithUnread(r.Context(), wsID, p.ActorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	rooms := make([]domain.Room, len(summaries))
	unreads := make(map[string]int64, len(summaries))
	for i := range summaries {
		summaries[i].Room = sanitizeAPIRoom(summaries[i].Room)
		rooms[i] = summaries[i].Room
		unreads[summaries[i].Room.RoomID] = summaries[i].UnreadCount
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rooms":         rooms,
		"unread_counts": unreads,
		"summaries":     summaries,
	})
}

func (s *Server) handleCreateRoom(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req domain.Room
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.MessageA2UI = nil
	req.PinnedMessages = nil
	// Ensure creator is included as admin member
	foundSelf := false
	for i := range req.Members {
		if req.Members[i].ID == p.ActorID {
			req.Members[i].IsAdmin = true
			req.Members[i].Kind = domain.ActorHuman
			foundSelf = true
		}
	}
	if !foundSelf {
		req.Members = append([]domain.RoomMember{{
			ID:      p.ActorID,
			Name:    p.ActorName,
			Kind:    domain.ActorHuman,
			IsAdmin: true,
			Online:  true,
		}}, req.Members...)
	}
	if req.OwnerID == "" {
		req.OwnerID = p.ActorID
	}
	created, err := s.kernel.CreateRoom(r.Context(), req)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, sanitizeAPIRoom(created))
}

func (s *Server) handleMarkRoomRead(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID    string `json:"workspace_id"`
		ReadVisibleSeq int64  `json:"read_visible_seq"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	wm, err := s.kernel.MarkRoomRead(r.Context(), req.WorkspaceID, roomID, p.ActorID, req.ReadVisibleSeq)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, wm)
}

func (s *Server) handleSyncRoom(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	wsID := r.URL.Query().Get("workspace_id")
	roomID := r.PathValue("roomId")
	afterSeq, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	beforeSeq, _ := strconv.ParseInt(r.URL.Query().Get("before_seq"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if p.IsDelegated && !p.HasScope("read:messages") && !(p.HasScope("reply:allowlist") && p.AllowsRoom(roomID)) {
		writeErr(w, http.StatusForbidden, domain.ErrDelegationScopeDenied)
		return
	}
	resp, err := s.kernel.SyncRoomPage(r.Context(), wsID, roomID, p.ActorID, p.ActorKind, afterSeq, beforeSeq, limit)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	resp.Room = sanitizeAPIRoom(resp.Room)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateOrGetDM(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		WorkspaceID string           `json:"workspace_id"`
		TargetID    string           `json:"target_id"`
		TargetName  string           `json:"target_name"`
		TargetKind  domain.ActorKind `json:"target_kind"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	room, created, err := s.kernel.CreateOrGetDM(r.Context(), req.WorkspaceID, p.ActorID, p.ActorName, req.TargetID, req.TargetName, req.TargetKind)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"room": sanitizeAPIRoom(room), "created": created})
}

func (s *Server) handleToggleReaction(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	targetSeq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Emoji       string `json:"emoji"`
		ClientMsgID string `json:"client_msg_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	viaAgentID := ""
	if p.IsDelegated {
		viaAgentID = p.ViaAgentID
	}
	ev, action, dedup, err := s.kernel.ToggleReaction(r.Context(), kernel.ToggleReactionInput{
		WorkspaceID: req.WorkspaceID,
		RoomID:      roomID,
		TargetSeq:   targetSeq,
		ActorID:     p.ActorID,
		ActorName:   p.ActorName,
		ActorKind:   p.ActorKind,
		ViaAgentID:  viaAgentID,
		Emoji:       req.Emoji,
		ClientMsgID: req.ClientMsgID,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event":  ev,
		"action": action,
		"dedup":  dedup,
	})
}

func (s *Server) handleRecallMessage(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	targetSeq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		ClientMsgID string `json:"client_msg_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	viaAgentID := ""
	if p.IsDelegated {
		viaAgentID = p.ViaAgentID
	}
	ev, _, err := s.kernel.RecallMessage(r.Context(), kernel.RecallMessageInput{
		WorkspaceID: req.WorkspaceID,
		RoomID:      roomID,
		TargetSeq:   targetSeq,
		ActorID:     p.ActorID,
		ActorKind:   p.ActorKind,
		ViaAgentID:  viaAgentID,
		ClientMsgID: req.ClientMsgID,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event":      ev,
		"target_seq": targetSeq,
	})
}

func (s *Server) handleEditMessage(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	targetSeq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Text        string `json:"text"`
		ClientMsgID string `json:"client_msg_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	viaAgentID := ""
	if p.IsDelegated {
		viaAgentID = p.ViaAgentID
	}
	ev, _, err := s.kernel.EditMessage(r.Context(), kernel.EditMessageInput{
		WorkspaceID: req.WorkspaceID,
		RoomID:      roomID,
		TargetSeq:   targetSeq,
		ActorID:     p.ActorID,
		ActorKind:   p.ActorKind,
		ViaAgentID:  viaAgentID,
		Text:        req.Text,
		ClientMsgID: req.ClientMsgID,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event":      ev,
		"target_seq": targetSeq,
	})
}

func (s *Server) handleSearchMessages(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	q := r.URL.Query()
	wsID := q.Get("workspace_id")
	roomID := q.Get("room_id")
	query := q.Get("q")
	filterActorID := q.Get("actor_id")
	kind := domain.EventKind(strings.TrimSpace(q.Get("kind")))
	limit, _ := strconv.Atoi(q.Get("limit"))

	results, err := s.kernel.SearchMessages(r.Context(), kernel.SearchMessagesInput{
		WorkspaceID:     wsID,
		RoomID:          roomID,
		RequesterID:     p.ActorID,
		RequesterKind:   p.ActorKind,
		IsDelegated:     p.IsDelegated,
		CanReadAllRooms: p.HasScope("read:messages"),
		AllowedRoomIDs:  p.AllowedRoomIDs,
		Query:           query,
		FilterActorID:   filterActorID,
		Kind:            kind,
		Limit:           limit,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handlePostMessage(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID    string         `json:"workspace_id"`
		ClientMsgID    string         `json:"client_msg_id"`
		ClosesStreamID string         `json:"closes_stream_id"`
		ReplyToSeq     *int64         `json:"reply_to_seq"`
		Text           string         `json:"text"`
		HopCount       int            `json:"hop_count"`
		A2UI           map[string]any `json:"a2ui"`
		Payload        map[string]any `json:"payload"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// Derive actor identity strictly from Bearer principal (ignore any client-supplied actor_id).
	viaAgentID := ""
	if p.IsDelegated {
		viaAgentID = p.ViaAgentID
	}
	evs, _, err := s.kernel.PostChatMessage(r.Context(), kernel.PostMessageInput{
		WorkspaceID:    req.WorkspaceID,
		RoomID:         roomID,
		ActorID:        p.ActorID,
		ActorName:      p.ActorName,
		ActorKind:      p.ActorKind,
		ViaAgentID:     viaAgentID,
		Text:           req.Text,
		HopCount:       req.HopCount,
		ClientMsgID:    req.ClientMsgID,
		ClosesStreamID: req.ClosesStreamID,
		ReplyToSeq:     req.ReplyToSeq,
		A2UI:           req.A2UI,
		ExtraPayload:   req.Payload,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs})
}

func (s *Server) handleTriggerMessageA2UIAction(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	targetSeq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		WorkspaceID   string         `json:"workspace_id"`
		Action        string         `json:"action"`
		Payload       map[string]any `json:"payload"`
		ActionPayload map[string]any `json:"action_payload"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	actionPayload := req.Payload
	if actionPayload == nil && req.ActionPayload != nil {
		actionPayload = req.ActionPayload
	}
	viaAgentID := ""
	if p.IsDelegated {
		viaAgentID = p.ViaAgentID
	}
	ev, dispatched, err := s.kernel.TriggerMessageA2UIAction(r.Context(), kernel.TriggerMessageA2UIActionInput{
		WorkspaceID: req.WorkspaceID,
		RoomID:      roomID,
		TargetSeq:   targetSeq,
		ActorID:     p.ActorID,
		ActorName:   p.ActorName,
		ActorKind:   p.ActorKind,
		ViaAgentID:  viaAgentID,
		Action:      req.Action,
		Payload:     actionPayload,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"target_seq": targetSeq,
		"dispatched": dispatched,
		"event":      ev,
	})
}

func (s *Server) handlePatchMessageA2UIData(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	targetSeq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		WorkspaceID     string         `json:"workspace_id"`
		Data            map[string]any `json:"data"`
		Template        map[string]any `json:"template"`
		ExpectedVersion *int64         `json:"expected_version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	viaAgentID := ""
	if p.IsDelegated {
		viaAgentID = p.ViaAgentID
	}
	ev, updatedA2UI, err := s.kernel.PatchMessageA2UIData(r.Context(), kernel.PatchMessageA2UIInput{
		WorkspaceID:     req.WorkspaceID,
		RoomID:          roomID,
		TargetSeq:       targetSeq,
		ActorID:         p.ActorID,
		ActorName:       p.ActorName,
		ActorKind:       p.ActorKind,
		ViaAgentID:      viaAgentID,
		Data:            req.Data,
		Template:        req.Template,
		ExpectedVersion: req.ExpectedVersion,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event":      ev,
		"target_seq": targetSeq,
		"a2ui":       updatedA2UI,
	})
}

func (s *Server) handlePinMessage(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if denyDelegated(w, p) {
		return
	}
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Seq         int64  `json:"seq"`
		Label       string `json:"label"`
		ExpiresAtMs int64  `json:"expires_at_ms"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	if req.Seq <= 0 {
		writeErr(w, http.StatusBadRequest, errors.New("seq must be a positive integer"))
		return
	}
	pins, err := s.kernel.PinMessage(r.Context(), req.WorkspaceID, roomID, req.Seq, req.Label, p.ActorID, p.ActorKind, req.ExpiresAtMs)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pinned_messages": pins,
	})
}

func (s *Server) handleUnpinMessage(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if denyDelegated(w, p) {
		return
	}
	roomID := r.PathValue("roomId")
	seq, err := strconv.ParseInt(r.PathValue("seq"), 10, 64)
	if err != nil || seq <= 0 {
		writeErr(w, http.StatusBadRequest, errors.New("invalid seq"))
		return
	}
	wsID := r.URL.Query().Get("workspace_id")
	pins, err := s.kernel.UnpinMessage(r.Context(), wsID, roomID, seq, p.ActorID, p.ActorKind)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pinned_messages": pins,
	})
}
