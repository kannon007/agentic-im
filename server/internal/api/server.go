package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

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
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/events/{seq}/action", s.requireAuth(s.handleTriggerMessageA2UIAction))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/events/{seq}", s.requireAuth(s.handleEditMessage))
	s.mux.HandleFunc("PATCH /v1/rooms/{roomId}/events/{seq}/a2ui-data", s.requireAuth(s.handlePatchMessageA2UIData))
	s.mux.HandleFunc("POST /v1/rooms/{roomId}/pins", s.requireAuth(s.handlePinMessage))
	s.mux.HandleFunc("DELETE /v1/rooms/{roomId}/pins/{seq}", s.requireAuth(s.handleUnpinMessage))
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
	s.mux.HandleFunc("DELETE /v1/rooms/{roomId}/apps/{appId}/entities/{entityId}", s.requireAuth(s.handleDeleteEntity))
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

func sanitizeAPIRoom(r domain.Room) domain.Room {
	r.MessageA2UI = nil
	return r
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
