package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
)

type ServerOptions struct {
	ArtifactDir        string
	MaxArtifactBytes   int64
	ArtifactStorage    ArtifactStorage
	WebDir             string
	WS                 WSConfig
	RateLimit          RateLimitConfig
	CORSAllowedOrigins []string
}

// Options aliases ServerOptions for callers configuring rate limiting and storage.
type Options = ServerOptions

type Server struct {
	kernel       *kernel.Kernel
	auth         *auth.Authenticator
	ws           *WSGateway
	artifacts    *ArtifactStore
	webStatic    *webStaticHandler
	rl           *TokenBucketLimiter
	rlCfg        normalizedRateLimitConfig
	corsWildcard bool
	corsOrigins  map[string]struct{}
	mux          *http.ServeMux
}

func NewServer(k *kernel.Kernel, authenticator *auth.Authenticator, opts ...ServerOptions) (*Server, error) {
	var opt ServerOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	rlCfg := normalizeRateLimitConfig(opt.RateLimit)
	wsCfg := opt.WS
	if !rlCfg.Enabled {
		wsCfg.RateLimitOff = true
	} else {
		if wsCfg.InboundFPS <= 0 {
			wsCfg.InboundFPS = rlCfg.WSFPS
		}
		if wsCfg.InboundBurst <= 0 {
			wsCfg.InboundBurst = rlCfg.WSBurst
		}
	}

	gw, err := NewWSGateway(k, wsCfg)
	if err != nil {
		return nil, err
	}

	var art *ArtifactStore
	if opt.ArtifactStorage != nil {
		art, err = NewArtifactStoreWithStorage(opt.ArtifactStorage, opt.MaxArtifactBytes)
	} else {
		art, err = NewArtifactStore(opt.ArtifactDir, opt.MaxArtifactBytes)
	}
	if err != nil {
		_ = gw.Close()
		return nil, err
	}
	var webHandler *webStaticHandler
	if strings.TrimSpace(opt.WebDir) != "" {
		webHandler, err = newWebStaticHandler(opt.WebDir)
		if err != nil {
			_ = gw.Close()
			return nil, err
		}
	}
	corsWildcard, corsOrigins := normalizeCORSOrigins(opt.CORSAllowedOrigins)
	s := &Server{
		kernel:       k,
		auth:         authenticator,
		ws:           gw,
		artifacts:    art,
		webStatic:    webHandler,
		rl:           NewTokenBucketLimiter(rlCfg.EntryTTL, rlCfg.MaxEntries),
		rlCfg:        rlCfg,
		corsWildcard: corsWildcard,
		corsOrigins:  corsOrigins,
		mux:          http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

func normalizeCORSOrigins(origins []string) (bool, map[string]struct{}) {
	allowed := make(map[string]struct{}, len(origins))
	for _, raw := range origins {
		o := strings.TrimSpace(raw)
		if o == "" {
			continue
		}
		if o == "*" {
			return true, nil
		}
		allowed[o] = struct{}{}
	}
	if len(allowed) == 0 {
		return true, nil
	}
	return false, allowed
}

func (s *Server) Close() error {
	if s.webStatic != nil {
		_ = s.webStatic.Close()
	}
	if s.ws != nil {
		return s.ws.Close()
	}
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.corsWildcard {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	} else {
		w.Header().Add("Vary", "Origin")
		if reqOrigin := strings.TrimSpace(r.Header.Get("Origin")); reqOrigin != "" {
			if _, ok := s.corsOrigins[reqOrigin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", reqOrigin)
			}
		}
	}
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Workspace-ID, X-Filename, Range")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var allowed bool
	r, allowed = s.applyRateLimit(w, r)
	if !allowed {
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	// Public / Dev auth
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("POST /v1/auth/dev-token", s.handleDevToken)
	s.mux.HandleFunc("POST /v1/auth/register", s.handleRegister)
	s.mux.HandleFunc("POST /v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /v1/auth/refresh", s.handleRefresh)
	s.mux.HandleFunc("POST /v1/auth/logout", s.requireHumanOnly(s.handleLogout))

	// User Profile, Sync & Watermarks
	s.mux.HandleFunc("GET /v1/me/profile", s.requireAuth(s.handleGetProfile))
	s.mux.HandleFunc("PATCH /v1/me/profile", s.requireHumanOnly(s.handleUpdateProfile))
	s.mux.HandleFunc("POST /v1/me/password", s.requireHumanOnly(s.handleChangePassword))
	s.mux.HandleFunc("GET /v1/me/sync", s.requireAuth(s.handleMeSync))
	s.mux.HandleFunc("GET /v1/me/delegation", s.requireAuth(s.handleGetDelegation))
	s.mux.HandleFunc("PUT /v1/me/delegation", s.requireHumanOnly(s.handlePutDelegation))
	s.mux.HandleFunc("POST /v1/me/delegation/rotate-key", s.requireHumanOnly(s.handleRotateDelegationKey))

	// Rooms, Friends & Events
	s.mux.HandleFunc("GET /v1/users", s.requireAuth(s.handleListUsers))
	s.mux.HandleFunc("GET /v1/users/search", s.requireAuth(s.handleSearchUsers))
	s.mux.HandleFunc("GET /v1/friends", s.requireAuth(s.handleListFriends))
	s.mux.HandleFunc("POST /v1/friends/requests", s.requireHumanOnly(s.handleSendFriendRequest))
	s.mux.HandleFunc("POST /v1/friends/requests/{requestId}/accept", s.requireHumanOnly(s.handleAcceptFriendRequest))
	s.mux.HandleFunc("POST /v1/friends/requests/{requestId}/reject", s.requireHumanOnly(s.handleRejectFriendRequest))
	s.mux.HandleFunc("PATCH /v1/friends/{userId}", s.requireHumanOnly(s.handleUpdateContactRelation))
	s.mux.HandleFunc("DELETE /v1/friends/{userId}", s.requireHumanOnly(s.handleRemoveFriend))
	s.mux.HandleFunc("POST /v1/dm", s.requireHumanOnly(s.handleCreateOrGetDM))
	s.mux.HandleFunc("GET /v1/rooms", s.requireAuth(s.handleListRooms))
	s.mux.HandleFunc("POST /v1/rooms", s.requireHumanOnly(s.handleCreateRoom))
	s.mux.HandleFunc("POST /v1/rooms/join-by-code", s.requireHumanOnly(s.handleJoinRoomByCode))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/members", s.requireHumanOnly(s.handleAddRoomMembers))
	s.mux.HandleFunc("DELETE /v1/rooms/{roomId}/members/{memberId}", s.requireHumanOnly(s.handleRemoveRoomMember))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/leave", s.requireHumanOnly(s.handleLeaveRoom))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/dissolve", s.requireHumanOnly(s.handleDissolveRoom))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/profile", s.requireHumanOnly(s.handleUpdateRoomProfile))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/members/{memberId}/role", s.requireHumanOnly(s.handleUpdateRoomMemberRole))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/transfer-owner", s.requireHumanOnly(s.handleTransferRoomOwner))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/invite-code", s.requireHumanOnly(s.handleGenerateRoomInviteCode))
	s.mux.HandleFunc("GET /v1/preferences/rooms", s.requireAuth(s.handleListRoomPreferences))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/preferences", s.requireHumanOnly(s.handleUpdateRoomPreference))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/read", s.requireAuth(s.handleMarkRoomRead))
	s.mux.HandleFunc("GET /v1/rooms/{roomId}/sync", s.requireAuth(s.handleSyncRoom))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/events", s.requireAuth(s.handlePostMessage))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/events/{seq}/reactions", s.requireAuth(s.handleToggleReaction))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/events/{seq}/recall", s.requireAuth(s.handleRecallMessage))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/events/{seq}", s.requireAuth(s.handleEditMessage))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/cards/{cardSeq}/answer", s.requireHumanOnly(s.handleAnswerCard))
	s.mux.HandleFunc("GET /v1/search/messages", s.requireAuth(s.handleSearchMessages))

	// Room Apps (Dual-track declarative + external_web)
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps", s.requireAuth(s.handleInstallApp))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/propose", s.requireAuth(s.handleProposeApp))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/apps/{appId}", s.requireHumanOnly(s.handleUpdateApp))
	s.mux.HandleFunc("DELETE /v1/rooms/{roomId}/apps/{appId}", s.requireHumanOnly(s.handleDeleteApp))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/upgrade", s.requireAuth(s.handleUpgradeApp))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/rollback", s.requireHumanOnly(s.handleRollbackApp))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/web-context", s.requireAuth(s.handleMintWebContext))
	s.mux.HandleFunc("GET /v1/rooms/{roomId}/apps/{appId}/entities", s.requireAuth(s.handleGetAppEntities))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/entities", s.requireAuth(s.handleUpsertEntity))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/transition", s.requireAuth(s.handleTransitionEntity))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/apps/{appId}/undo", s.requireAuth(s.handleUndoApp))

	// Artifacts
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/artifacts", s.requireAuth(s.handleUploadArtifact))
	s.mux.HandleFunc("GET /v1/rooms/{roomId}/artifacts/{artifactId}", s.requireAuth(s.handleDownloadArtifact))

	// Bot Lifecycle & Room Bot Governance
	s.mux.HandleFunc("POST /v1/bots", s.requireHumanOnly(s.handleCreateBot))
	s.mux.HandleFunc("GET /v1/bots", s.requireAuth(s.handleListBots))
	s.mux.HandleFunc("PATCH /v1/bots/{botId}", s.requireHumanOnly(s.handleUpdateBot))
	s.mux.HandleFunc("DELETE /v1/bots/{botId}", s.requireHumanOnly(s.handleDeleteBot))
	s.mux.HandleFunc("POST /v1/bots/{botId}/rotate-key", s.requireHumanOnly(s.handleRotateBotKey))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/bots/{botId}", s.requireHumanOnly(s.handleUpsertRoomBot))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/bots/{botId}", s.requireHumanOnly(s.handleUpsertRoomBot))
	s.mux.HandleFunc("DELETE /v1/rooms/{roomId}/bots/{botId}", s.requireHumanOnly(s.handleRemoveRoomBot))

	// Bot Protocol
	s.mux.HandleFunc("GET /v1/bots/{botId}/deliveries", s.requireAuth(s.handlePullBotDeliveries))
	s.mux.HandleFunc("POST /v1/bots/{botId}/ack", s.requireAuth(s.handleAckBot))
	s.mux.HandleFunc("POST /v1/bots/{botId}/cards", s.requireAuth(s.handleCreateBotCard))
	s.mux.HandleFunc("GET /v1/bots/{botId}/cards/{cardSeq}", s.requireAuth(s.handleGetBotCardStatus))
	s.mux.HandleFunc("GET /v1/bots/{botId}/tasks", s.requireAuth(s.handleClaimBotTask))

	// WebSocket Gateway
	s.mux.HandleFunc("GET /v1/ws", s.handleWebSocket)

	// Optional embedded/prebuilt Web UI static hosting (OPENIM_WEB_DIR)
	if s.webStatic != nil {
		s.mux.Handle("GET /", s.webStatic)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "service": "agentic-im-server"})
}

func (s *Server) handleDevToken(w http.ResponseWriter, r *http.Request) {
	if !s.auth.DevMode() {
		writeErr(w, http.StatusNotFound, errors.New("dev-token endpoint disabled outside OPENIM_ENV=development"))
		return
	}
	var req struct {
		UserID string `json:"user_id"`
		Name   string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.UserID == "" {
		writeErr(w, http.StatusBadRequest, errors.New("user_id is required"))
		return
	}
	if req.Name == "" {
		switch req.UserID {
		case "u_me":
			req.Name = "我"
		case "u_alice":
			req.Name = "Alice"
		case "u_bob":
			req.Name = "Bob"
		default:
			req.Name = req.UserID
		}
	}
	tok, exp, err := s.auth.IssueSessionToken(req.UserID, req.Name, 24*time.Hour)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      tok,
		"user_id":    req.UserID,
		"name":       req.Name,
		"expires_at": exp,
	})
}

func (s *Server) writeSessionAuthResponse(w http.ResponseWriter, r *http.Request, status int, u domain.UserAccount, refreshToken string) {
	u.PasswordHash = ""
	tok, exp, err := s.auth.IssueSessionToken(u.UserID, u.DisplayName, 24*time.Hour)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if refreshToken == "" {
		var err error
		refreshToken, _, err = s.kernel.IssueOrRotateRefreshSession(r.Context(), u.UserID, "", 30*24*time.Hour)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	}
	writeJSON(w, status, map[string]any{
		"token":         tok,
		"refresh_token": refreshToken,
		"expires_at":    exp,
		"user":          u,
	})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
		InviteCode  string `json:"invite_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u, err := s.kernel.RegisterUser(r.Context(), req.Username, req.Password, req.DisplayName, req.InviteCode)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	s.writeSessionAuthResponse(w, r, http.StatusCreated, u, "")
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u, err := s.kernel.AuthenticateUser(r.Context(), req.Username, req.Password)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	s.writeSessionAuthResponse(w, r, http.StatusOK, u, "")
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	newRefresh, sess, err := s.kernel.IssueOrRotateRefreshSession(r.Context(), "", req.RefreshToken, 30*24*time.Hour)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	u, err := s.kernel.GetUserProfile(r.Context(), sess.UserID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	s.writeSessionAuthResponse(w, r, http.StatusOK, u, newRefresh)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if err := s.kernel.RevokeSession(r.Context(), p.ActorID, req.RefreshToken); err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetProfile(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	u, err := s.kernel.GetUserProfile(r.Context(), p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	u.PasswordHash = ""
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		DisplayName *string `json:"display_name"`
		AvatarURL   *string `json:"avatar_url"`
		Bio         *string `json:"bio"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	u, err := s.kernel.UpdateUserProfile(r.Context(), p.ActorID, req.DisplayName, req.AvatarURL, req.Bio)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	u.PasswordHash = ""
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		OldPassword     string `json:"old_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.CurrentPassword == "" {
		req.CurrentPassword = req.OldPassword
	}
	if err := s.kernel.ChangeUserPassword(r.Context(), p.ActorID, req.CurrentPassword, req.NewPassword); err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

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
	writeJSON(w, http.StatusOK, resp)
}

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

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	wsID := r.URL.Query().Get("workspace_id")
	summaries, err := s.kernel.ListUserRoomsWithUnread(r.Context(), wsID, p.ActorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	rooms := make([]domain.Room, len(summaries))
	unreads := make(map[string]int64, len(summaries))
	for i, item := range summaries {
		rooms[i] = item.Room
		unreads[item.Room.RoomID] = item.UnreadCount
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
	writeJSON(w, http.StatusCreated, created)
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
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	wsID := r.URL.Query().Get("workspace_id")
	users, err := s.kernel.ListKnownUsers(r.Context(), wsID, p.ActorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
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
	writeJSON(w, status, map[string]any{"room": room, "created": created})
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
		ExtraPayload:   req.Payload,
	})
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs})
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
	writeJSON(w, http.StatusOK, map[string]any{"room": room, "event": ev})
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
	writeJSON(w, http.StatusOK, map[string]any{"room": room, "event": ev})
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

func mapDomainStatus(err error) int {
	switch {
	case errors.Is(err, domain.ErrInvalidCredentials):
		return http.StatusUnauthorized
	case errors.Is(err, domain.ErrRoomNotFound),
		errors.Is(err, domain.ErrAppNotFound),
		errors.Is(err, domain.ErrEntityNotFound),
		errors.Is(err, domain.ErrCardNotFound),
		errors.Is(err, domain.ErrBotNotFound),
		errors.Is(err, domain.ErrDelegationNotFound),
		errors.Is(err, domain.ErrEventNotFound),
		errors.Is(err, domain.ErrUserNotFound),
		errors.Is(err, domain.ErrFriendRequestNotFound),
		errors.Is(err, domain.ErrMemberNotFound),
		errors.Is(err, domain.ErrInvalidRoomInviteCode):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrVersionConflict),
		errors.Is(err, domain.ErrCardAlreadySettled),
		errors.Is(err, domain.ErrAlreadyRecalled),
		errors.Is(err, domain.ErrUserExists),
		errors.Is(err, domain.ErrAlreadyFriends),
		errors.Is(err, domain.ErrFriendRequestExists),
		errors.Is(err, domain.ErrFriendRequestAlreadySettled):
		return http.StatusConflict
	case errors.Is(err, domain.ErrProposalCooldown),
		errors.Is(err, domain.ErrAllMessagesBotCapReached):
		return http.StatusTooManyRequests
	case errors.Is(err, domain.ErrHumanOnlyAction),
		errors.Is(err, domain.ErrDelegationScopeDenied),
		errors.Is(err, domain.ErrForbiddenNotOwner),
		errors.Is(err, domain.ErrForbiddenTransition),
		errors.Is(err, domain.ErrForbiddenResponder),
		errors.Is(err, domain.ErrForbiddenRecall),
		errors.Is(err, domain.ErrForbiddenEdit),
		errors.Is(err, domain.ErrUnauthorizedBotWriter),
		errors.Is(err, domain.ErrNonAdminAppCreate),
		errors.Is(err, domain.ErrInvalidAppCapability),
		errors.Is(err, domain.ErrMentionOnlySyncDenied),
		errors.Is(err, domain.ErrNotRoomMember),
		errors.Is(err, domain.ErrNotRoomAdmin),
		errors.Is(err, domain.ErrNotRoomOwner),
		errors.Is(err, domain.ErrForbiddenGroupAction),
		errors.Is(err, domain.ErrContactBlocked),
		errors.Is(err, domain.ErrRoomDissolved),
		errors.Is(err, domain.ErrInvalidInviteCode):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrCardExpired),
		errors.Is(err, domain.ErrRecallWindowExpired),
		errors.Is(err, domain.ErrInvalidExternalURL),
		errors.Is(err, domain.ErrInvalidTransitionState),
		errors.Is(err, domain.ErrNonAdditiveUpgrade),
		errors.Is(err, domain.ErrHopLimitExceeded),
		errors.Is(err, domain.ErrProhibitedScope),
		errors.Is(err, domain.ErrNothingToUndo),
		errors.Is(err, domain.ErrNoAppSnapshot),
		errors.Is(err, domain.ErrDMRoomUnsupported),
		errors.Is(err, domain.ErrSelfAction):
		return http.StatusBadRequest
	default:
		return http.StatusBadRequest
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"error": err.Error()})
}
