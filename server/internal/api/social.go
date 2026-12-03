package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

func decodeOptionalBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(dst)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// --- Social Endpoints ---

func (s *Server) handleSearchUsers(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.ActorKind != domain.ActorHuman {
		writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
		return
	}
	q := r.URL.Query().Get("q")
	wsID := r.URL.Query().Get("workspace_id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	users, err := s.kernel.SearchUsers(r.Context(), wsID, p.ActorID, q, limit)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleListFriends(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.ActorKind != domain.ActorHuman {
		writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
		return
	}
	wsID := r.URL.Query().Get("workspace_id")
	resp, err := s.kernel.ListFriendsAndRequests(r.Context(), wsID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSendFriendRequest(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		TargetUserID string `json:"target_user_id"`
		Message      string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	fr, err := s.kernel.SendFriendRequest(r.Context(), req.WorkspaceID, p.ActorID, p.ActorName, req.TargetUserID, req.Message)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, fr)
}

func (s *Server) handleAcceptFriendRequest(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	requestID := r.PathValue("requestId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeOptionalBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	res, err := s.kernel.AcceptFriendRequest(r.Context(), req.WorkspaceID, p.ActorID, requestID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	res.Room = sanitizeAPIRoom(res.Room)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRejectFriendRequest(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	requestID := r.PathValue("requestId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeOptionalBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	fr, err := s.kernel.RejectFriendRequest(r.Context(), req.WorkspaceID, p.ActorID, requestID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, fr)
}

func (s *Server) handleUpdateContactRelation(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	targetUserID := r.PathValue("userId")
	var req struct {
		WorkspaceID string  `json:"workspace_id"`
		Alias       *string `json:"alias"`
		Blocked     *bool   `json:"blocked"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	rel, err := s.kernel.UpdateContactRelation(r.Context(), req.WorkspaceID, p.ActorID, targetUserID, req.Alias, req.Blocked)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (s *Server) handleRemoveFriend(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	targetUserID := r.PathValue("userId")
	wsID := r.URL.Query().Get("workspace_id")
	if err := s.kernel.RemoveFriend(r.Context(), wsID, p.ActorID, targetUserID); err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": true, "user_id": targetUserID})
}

// --- Group Lifecycle Governance Endpoints ---

func (s *Server) handleAddRoomMembers(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string   `json:"workspace_id"`
		UserIDs     []string `json:"user_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.AddRoomMembers(r.Context(), req.WorkspaceID, roomID, p.ActorID, req.UserIDs)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleRemoveRoomMember(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	memberID := r.PathValue("memberId")
	wsID := r.URL.Query().Get("workspace_id")
	room, err := s.kernel.RemoveRoomMember(r.Context(), wsID, roomID, p.ActorID, memberID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleLeaveRoom(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeOptionalBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.LeaveRoom(r.Context(), req.WorkspaceID, roomID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleDissolveRoom(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeOptionalBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.DissolveRoom(r.Context(), req.WorkspaceID, roomID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleUpdateRoomProfile(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID  string  `json:"workspace_id"`
		Name         *string `json:"name"`
		Subtitle     *string `json:"subtitle"`
		AvatarText   *string `json:"avatar_text"`
		AvatarURL    *string `json:"avatar_url"`
		Announcement *string `json:"announcement"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.UpdateRoomProfile(r.Context(), req.WorkspaceID, roomID, p.ActorID, req.Name, req.Subtitle, req.AvatarText, req.AvatarURL, req.Announcement)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleUpdateRoomMemberRole(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	memberID := r.PathValue("memberId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Role        string `json:"role"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.UpdateRoomMemberRole(r.Context(), req.WorkspaceID, roomID, p.ActorID, memberID, req.Role)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleTransferRoomOwner(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID  string `json:"workspace_id"`
		TargetUserID string `json:"target_user_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.TransferRoomOwner(r.Context(), req.WorkspaceID, roomID, p.ActorID, req.TargetUserID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

func (s *Server) handleGenerateRoomInviteCode(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeOptionalBody(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	code, room, err := s.kernel.GenerateRoomInviteCode(r.Context(), req.WorkspaceID, roomID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invite_code": code,
		"room":        sanitizeAPIRoom(room),
	})
}

func (s *Server) handleJoinRoomByCode(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		InviteCode  string `json:"invite_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	room, err := s.kernel.JoinRoomByInviteCode(r.Context(), req.WorkspaceID, p.ActorID, p.ActorName, req.InviteCode)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": sanitizeAPIRoom(room)})
}

// --- Room Preferences Endpoints ---

func (s *Server) handleListRoomPreferences(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	if p.ActorKind != domain.ActorHuman {
		writeErr(w, http.StatusForbidden, domain.ErrHumanOnlyAction)
		return
	}
	wsID := r.URL.Query().Get("workspace_id")
	prefs, err := s.kernel.ListRoomPreferences(r.Context(), wsID, p.ActorID)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": prefs})
}

func (s *Server) handleUpdateRoomPreference(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	roomID := r.PathValue("roomId")
	var req struct {
		WorkspaceID string `json:"workspace_id"`
		Pinned      *bool  `json:"pinned"`
		Muted       *bool  `json:"muted"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = r.URL.Query().Get("workspace_id")
	}
	pref, err := s.kernel.UpdateRoomPreference(r.Context(), req.WorkspaceID, roomID, p.ActorID, req.Pinned, req.Muted)
	if err != nil {
		writeErr(w, mapDomainStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, pref)
}
