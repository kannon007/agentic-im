package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
)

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
		req.Name = req.UserID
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

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, p auth.Principal) {
	wsID := r.URL.Query().Get("workspace_id")
	users, err := s.kernel.ListKnownUsers(r.Context(), wsID, p.ActorID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}
