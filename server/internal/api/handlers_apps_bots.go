package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
)

func (s *Server) handleGetDelegation(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.ActorKind != domain.ActorHuman {
		writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
		return
	}
	list, err := s.kernel.ListDelegations(r.Context(), p.ActorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// Strip key hash from response
	sanitized := make([]domain.UserDelegation, len(list))
	for i, d := range list {
		d.DelegationKeyHash = ""
		sanitized[i] = d
	}
	writeJSON(w, http.StatusOK, map[string]any{"delegations": sanitized})
}

func (s *Server) handlePutDelegation(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		AgentID        string   `json:"agent_id"`
		Enabled        bool     `json:"enabled"`
		Scopes         []string `json:"scopes"`
		AllowedRoomIDs []string `json:"allowed_room_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	d, rawKey, err := s.kernel.UpsertDelegation(r.Context(), p.ActorID, req.AgentID, req.Enabled, req.Scopes, req.AllowedRoomIDs)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	d.DelegationKeyHash = ""
	resp := map[string]any{"delegation": d}
	if rawKey != "" {
		resp["delegation_key"] = rawKey
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRotateDelegationKey(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		AgentID string `json:"agent_id"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	d, rawKey, err := s.kernel.RotateDelegationKey(r.Context(), p.ActorID, req.AgentID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	d.DelegationKeyHash = ""
	writeJSON(w, http.StatusOK, map[string]any{
		"delegation":     d,
		"delegation_key": rawKey,
	})
}

func (s *Server) handleAnswerCard(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	cardSeq, err := strconv.ParseInt(r.PathValue("cardSeq"), 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		ClientMsgID string `json:"client_msg_id"`
		Choice      int    `json:"choice"`
		Note        string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	evs, _, err := s.kernel.AnswerCard(r.Context(), kernel.AnswerCardInput{
		WorkspaceID: req.WorkspaceID,
		RoomID:      roomID,
		CardSeq:     cardSeq,
		ActorID:     p.ActorID,
		Choice:      req.Choice,
		Note:        req.Note,
		ClientMsgID: req.ClientMsgID,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs})
}

func (s *Server) handleInstallApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if denyDelegated(w, p) {
		return
	}
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string         `json:"workspace_id"`
		Spec        domain.AppSpec `json:"spec"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ev, err := s.kernel.InstallApp(r.Context(), req.WorkspaceID, roomID, p.ActorID, p.ActorKind, req.Spec)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"spec": req.Spec, "event": ev})
}

func (s *Server) handleProposeApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if denyDelegated(w, p) {
		return
	}
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string         `json:"workspace_id"`
		Spec        domain.AppSpec `json:"spec"`
		Note        string         `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ev, err := s.kernel.ProposeApp(r.Context(), req.WorkspaceID, roomID, p.ActorID, p.ActorKind, req.Spec, req.Note)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"event": ev})
}

func (s *Server) handleUpdateApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID          string   `json:"workspace_id"`
		AuthorizedWriterBots []string `json:"authorized_writer_bots"`
		MaintainerBots       []string `json:"maintainer_bots"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	spec, err := s.kernel.UpdateAppConfig(r.Context(), req.WorkspaceID, roomID, appID, p.ActorID, req.AuthorizedWriterBots, req.MaintainerBots)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"spec": spec})
}

func (s *Server) handleDeleteApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	wsID := r.URL.Query().Get("workspace_id")
	if err := s.kernel.DeleteApp(r.Context(), wsID, roomID, appID, p.ActorID); err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "app_id": appID})
}

func (s *Server) handleUpgradeApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if denyDelegated(w, p) {
		return
	}
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID string         `json:"workspace_id"`
		Spec        domain.AppSpec `json:"spec"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ev, spec, err := s.kernel.UpgradeApp(r.Context(), req.WorkspaceID, roomID, appID, p.ActorID, p.ActorKind, req.Spec)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"spec": spec, "event": ev})
}

func (s *Server) handleRollbackApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	ev, spec, err := s.kernel.RollbackApp(r.Context(), req.WorkspaceID, roomID, appID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"spec": spec, "event": ev})
}

func (s *Server) handleMintWebContext(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Theme       string `json:"theme"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	if req.Theme == "" {
		req.Theme = "light"
	}
	wsID := req.WorkspaceID
	if wsID == "" {
		wsID = "ws_default"
	}
	room, ok, err := s.kernel.GetRoom(r.Context(), wsID, roomID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if !ok {
		writeErr(w, http.StatusNotFound, domain.ErrRoomNotFound)
		return
	}
	if _, exists := room.Apps[appID]; !exists {
		writeErr(w, http.StatusNotFound, domain.ErrAppNotFound)
		return
	}
	var member *domain.RoomMember
	for i := range room.Members {
		if room.Members[i].ID == p.ActorID {
			member = &room.Members[i]
			break
		}
	}
	if member == nil {
		writeErr(w, http.StatusForbidden, domain.ErrNotRoomMember)
		return
	}
	role := "member"
	if member.IsAdmin {
		role = "admin"
	} else if member.Kind == domain.ActorBot {
		role = "bot"
	}
	claims := auth.WebContextClaims{
		RoomID: roomID,
		AppID:  appID,
		UserID: p.ActorID,
		Role:   role,
		Theme:  req.Theme,
	}
	tok, exp, err := s.auth.IssueWebContextToken(claims, 5*time.Minute)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      tok,
		"expires_at": exp,
		"claims": map[string]any{
			"room_id": claims.RoomID,
			"app_id":  claims.AppID,
			"user_id": claims.UserID,
			"role":    claims.Role,
			"theme":   claims.Theme,
		},
	})
}

func (s *Server) handleGetAppEntities(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	wsID := r.URL.Query().Get("workspace_id")
	spec, entities, err := s.kernel.GetAppEntities(r.Context(), wsID, roomID, appID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"spec":     spec,
		"entities": entities,
	})
}

func (s *Server) handleUpsertEntity(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID      string           `json:"workspace_id"`
		ClientMsgID      string           `json:"client_msg_id"`
		ExpectedVersion  *int             `json:"expected_version"`
		Entity           domain.AppEntity `json:"entity"`
		MicroCapsuleText string           `json:"micro_capsule_text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if p.IsDelegated && (!p.HasScope("reply:allowlist") || !p.AllowsRoom(roomID)) {
		writeErr(w, http.StatusForbidden, domain.ErrDelegationScopeDenied)
		return
	}
	ev, ent, _, err := s.kernel.UpsertAppEntity(r.Context(), kernel.UpsertEntityInput{
		WorkspaceID:      req.WorkspaceID,
		RoomID:           roomID,
		AppID:            appID,
		ActorID:          p.ActorID,
		ActorKind:        p.ActorKind,
		Entity:           req.Entity,
		ExpectedVersion:  req.ExpectedVersion,
		MicroCapsuleText: req.MicroCapsuleText,
		ClientMsgID:      req.ClientMsgID,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": ev, "entity": ent})
}

func (s *Server) handleDeleteEntity(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	entityID := r.PathValue("entityId")
	wsID := r.URL.Query().Get("workspace_id")
	if p.IsDelegated && (!p.HasScope("reply:allowlist") || !p.AllowsRoom(roomID)) {
		writeErr(w, http.StatusForbidden, domain.ErrDelegationScopeDenied)
		return
	}
	ev, err := s.kernel.DeleteAppEntity(r.Context(), wsID, roomID, appID, entityID, p.ActorID, p.ActorKind)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "entity_id": entityID, "event": ev})
}

func (s *Server) handleTransitionEntity(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID     string `json:"workspace_id"`
		EntityID        string `json:"entity_id"`
		NextStatus      string `json:"next_status"`
		ExpectedVersion *int   `json:"expected_version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ev, err := s.kernel.TransitionEntity(r.Context(), req.WorkspaceID, roomID, appID, req.EntityID, req.NextStatus, p.ActorID, req.ExpectedVersion)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": ev})
}

func (s *Server) handleUndoApp(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	appID := r.PathValue("appId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	ev, err := s.kernel.UndoLastAppPatch(r.Context(), req.WorkspaceID, roomID, appID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": ev})
}

func (s *Server) handleCreateBot(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		Name                  string `json:"name"`
		OwnerApprovalRequired bool   `json:"owner_approval_required"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, errors.New("bot name is required"))
		return
	}
	bot, rawKey, err := s.kernel.CreateBot(r.Context(), p.ActorID, req.Name, req.OwnerApprovalRequired)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	bot.BotKeyHash = ""
	writeJSON(w, http.StatusCreated, map[string]any{
		"bot":     bot,
		"bot_key": rawKey,
	})
}

func (s *Server) handleListBots(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.ActorKind != domain.ActorHuman {
		writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
		return
	}
	bots, err := s.kernel.ListBotsByOwner(r.Context(), p.ActorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	for i := range bots {
		bots[i].BotKeyHash = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"bots": bots})
}

func (s *Server) handleUpdateBot(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	var req struct {
		Name                  *string `json:"name"`
		Enabled               *bool   `json:"enabled"`
		OwnerApprovalRequired *bool   `json:"owner_approval_required"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	bot, err := s.kernel.UpdateBot(r.Context(), p.ActorID, botID, req.Name, req.Enabled, req.OwnerApprovalRequired)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	bot.BotKeyHash = ""
	writeJSON(w, http.StatusOK, map[string]any{"bot": bot})
}

func (s *Server) handleRotateBotKey(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	drainBodyShort(r)
	botID := r.PathValue("botId")
	bot, rawKey, err := s.kernel.RotateBotKey(r.Context(), p.ActorID, botID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	bot.BotKeyHash = ""
	writeJSON(w, http.StatusOK, map[string]any{
		"bot":     bot,
		"bot_key": rawKey,
	})
}

func (s *Server) handleDeleteBot(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	wsID := r.URL.Query().Get("workspace_id")
	if err := s.kernel.DeleteBot(r.Context(), wsID, p.ActorID, botID); err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "bot_id": botID})
}

func (s *Server) handleUpsertRoomBot(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	botID := r.PathValue("botId")
	var req struct {
		WorkspaceID   string               `json:"workspace_id"`
		DeliveryScope domain.DeliveryScope `json:"delivery_scope"`
		AppCapability domain.AppCapability `json:"app_capability"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	room, ev, err := s.kernel.UpsertRoomBot(r.Context(), req.WorkspaceID, roomID, p.ActorID, botID, req.DeliveryScope, req.AppCapability)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room), "event": ev})
}

func (s *Server) handleRemoveRoomBot(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	botID := r.PathValue("botId")
	wsID := r.URL.Query().Get("workspace_id")
	room, ev, err := s.kernel.RemoveRoomBot(r.Context(), wsID, roomID, p.ActorID, botID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room), "event": ev})
}

func (s *Server) authorizeBotAccess(r *http.Request, p auth.Principal, botID string) bool {
	if p.ActorKind == domain.ActorBot {
		return p.ActorID == botID
	}
	if p.ActorKind == domain.ActorHuman && !p.IsDelegated {
		b, ok, err := s.kernel.GetBot(r.Context(), botID)
		return err == nil && ok && b.OwnerUserID == p.ActorID
	}
	return false
}

func (s *Server) handlePullBotDeliveries(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	if !s.authorizeBotAccess(r, p, botID) {
		writeErr(w, http.StatusForbidden, domain.ErrForbiddenNotOwner)
		return
	}
	wsID := r.URL.Query().Get("workspace_id")
	roomID := r.URL.Query().Get("room_id")
	afterSeq := int64(-1)
	if raw := r.URL.Query().Get("after_seq"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		afterSeq = parsed
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	res, err := s.kernel.GetBotDeliveries(r.Context(), wsID, botID, roomID, afterSeq, limit)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAckBot(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	if !s.authorizeBotAccess(r, p, botID) {
		writeErr(w, http.StatusForbidden, domain.ErrForbiddenNotOwner)
		return
	}
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		RoomID      string `json:"room_id"`
		ToSeq       int64  `json:"to_seq"`
		Seq         int64  `json:"seq"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	toSeq := req.ToSeq
	if toSeq == 0 {
		toSeq = req.Seq
	}
	acked, err := s.kernel.AckBot(r.Context(), req.WorkspaceID, req.RoomID, botID, toSeq)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bot_id":    botID,
		"room_id":   req.RoomID,
		"acked_seq": acked,
	})
}

func (s *Server) handleCreateBotCard(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	if !s.authorizeBotAccess(r, p, botID) {
		writeErr(w, http.StatusForbidden, domain.ErrForbiddenNotOwner)
		return
	}
	var req struct {
		WorkspaceID       string   `json:"workspace_id"`
		RoomID            string   `json:"room_id"`
		ExternalRef       string   `json:"external_ref"`
		Title             string   `json:"title"`
		Text              string   `json:"text"`
		Options           []string `json:"options"`
		Recommend         int      `json:"recommend"`
		ExpiresAtMs       int64    `json:"expires_at_ms"`
		AllowedResponders []string `json:"allowed_responders"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ev, err := s.kernel.CreateExternalBotCard(r.Context(), kernel.CreateCardInput{
		WorkspaceID:       req.WorkspaceID,
		RoomID:            req.RoomID,
		BotID:             botID,
		ExternalRef:       req.ExternalRef,
		Title:             req.Title,
		Text:              req.Text,
		Options:           req.Options,
		Recommend:         req.Recommend,
		ExpiresAtMs:       req.ExpiresAtMs,
		AllowedResponders: req.AllowedResponders,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"event": ev})
}

func (s *Server) handleGetBotCardStatus(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	if !s.authorizeBotAccess(r, p, botID) {
		writeErr(w, http.StatusForbidden, domain.ErrForbiddenNotOwner)
		return
	}
	cardSeq, err := strconv.ParseInt(r.PathValue("cardSeq"), 10, 64)
	if err != nil || cardSeq <= 0 {
		writeErr(w, http.StatusBadRequest, errors.New("invalid cardSeq"))
		return
	}
	roomID := strings.TrimSpace(r.URL.Query().Get("room_id"))
	if roomID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("room_id query parameter is required"))
		return
	}
	wsID := r.URL.Query().Get("workspace_id")
	status, err := s.kernel.GetBotCardStatus(r.Context(), wsID, roomID, botID, cardSeq)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleClaimBotTask(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	botID := r.PathValue("botId")
	if !s.authorizeBotAccess(r, p, botID) {
		writeErr(w, http.StatusForbidden, domain.ErrForbiddenNotOwner)
		return
	}
	ownerID := p.OwnerUserID
	if p.ActorKind == domain.ActorHuman {
		ownerID = p.ActorID
	}
	task := s.kernel.ClaimNextBotTask(botID, ownerID)
	tasks := s.kernel.ListBotTasks(botID)
	writeJSON(w, http.StatusOK, map[string]any{
		"task":  task,
		"tasks": tasks,
	})
}
