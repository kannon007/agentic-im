package taskapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
)

const maxUploadBytes = 10 << 20 // 10 MiB

type TurnRegistration struct {
	Token  string
	RoomID string
	BotID  string
	Ctx    context.Context
	CardCh chan imclient.RoomEvent
}

// Server exposes a loopback-only single-turn HTTP callback API so spawned desktop agent
// subprocesses can ask owner approvals, upload files, or sync room apps strictly within
// their assigned room without ever seeing OPENIM_BOT_KEY.
type Server struct {
	client *imclient.Client
	ln     net.Listener
	http   *http.Server
	url    string

	mu    sync.RWMutex
	turns map[string]*TurnRegistration
}

func Start(client *imclient.Client) (*Server, error) {
	if client == nil {
		return nil, errors.New("imclient is required")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{
		client: client,
		ln:     ln,
		url:    "http://" + ln.Addr().String(),
		turns:  make(map[string]*TurnRegistration),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /task/ask-approval", s.withTurnAuth(s.handleAskApproval))
	mux.HandleFunc("POST /task/upload", s.withTurnAuth(s.handleUpload))
	mux.HandleFunc("GET /task/apps/{appId}/entities", s.withTurnAuth(s.handleGetAppEntities))
	mux.HandleFunc("POST /task/apps/{appId}/entities", s.withTurnAuth(s.handleUpsertAppEntity))

	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = s.http.Serve(ln)
	}()
	return s, nil
}

func (s *Server) URL() string {
	return s.url
}

func (s *Server) Close() error {
	if s == nil || s.http == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return s.http.Shutdown(ctx)
}

func (s *Server) RegisterTurn(ctx context.Context, roomID, botID string) (string, func(), error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", nil, err
	}
	tok := "oim_task_" + hex.EncodeToString(raw[:])
	reg := &TurnRegistration{
		Token:  tok,
		RoomID: roomID,
		BotID:  botID,
		Ctx:    ctx,
		CardCh: make(chan imclient.RoomEvent, 8),
	}
	s.mu.Lock()
	s.turns[tok] = reg
	s.mu.Unlock()

	unregister := func() {
		s.mu.Lock()
		delete(s.turns, tok)
		s.mu.Unlock()
	}
	return tok, unregister, nil
}

// NotifyCardAnswer forwards an incoming a2ui.card_answered event to any matching active turn.
func (s *Server) NotifyCardAnswer(ev imclient.RoomEvent) {
	if s == nil || ev.Kind != imclient.EventA2UICardAnswered {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, reg := range s.turns {
		if reg.RoomID == ev.RoomID {
			select {
			case reg.CardCh <- ev:
			default:
			}
		}
	}
}

func (s *Server) withTurnAuth(next func(http.ResponseWriter, *http.Request, *TurnRegistration)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(authz) <= 7 || !strings.EqualFold(authz[:7], "Bearer ") {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing task bearer token"})
			return
		}
		tok := strings.TrimSpace(authz[7:])
		reg := s.lookupTurn(tok)
		if reg == nil || reg.Ctx.Err() != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid or expired task token"})
			return
		}
		next(w, r, reg)
	}
}

func (s *Server) lookupTurn(tok string) *TurnRegistration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for k, reg := range s.turns {
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			return reg
		}
	}
	return nil
}

func (s *Server) handleAskApproval(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	var req struct {
		Title          string   `json:"title"`
		Text           string   `json:"text"`
		Options        []string `json:"options"`
		Recommend      int      `json:"recommend"`
		TimeoutSeconds int      `json:"timeout_seconds"`
		Wait           *bool    `json:"wait"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if strings.TrimSpace(req.Title) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "title is required"})
		return
	}
	if len(req.Options) == 0 {
		req.Options = []string{"批准", "拒绝"}
	}
	timeoutSec := req.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	if timeoutSec > 600 {
		timeoutSec = 600
	}
	wait := true
	if req.Wait != nil {
		wait = *req.Wait
	}

	expiresAt := time.Now().Add(time.Duration(timeoutSec) * time.Second).UnixMilli()
	cardEv, err := s.client.CreateBotCard(reg.Ctx, reg.BotID, imclient.CreateCardInput{
		RoomID:    reg.RoomID,
		Title:     req.Title,
		Text:      req.Text,
		Options:   req.Options,
		Recommend: req.Recommend,
		ExpiresAtMs: expiresAt,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	if !wait {
		writeJSON(w, http.StatusCreated, map[string]any{
			"room_id":  reg.RoomID,
			"card_seq": cardEv.Seq,
			"status":   "pending",
		})
		return
	}

	waitCtx, cancel := context.WithTimeout(reg.Ctx, time.Duration(timeoutSec+5)*time.Second)
	defer cancel()
	go func() {
		<-r.Context().Done()
		cancel()
	}()

	st, err := s.client.WaitForCardAnswer(waitCtx, reg.BotID, reg.RoomID, cardEv.Seq, reg.CardCh, 2*time.Second)
	if err != nil {
		writeJSON(w, http.StatusGatewayTimeout, map[string]any{
			"room_id":  reg.RoomID,
			"card_seq": cardEv.Seq,
			"status":   "timeout",
			"error":    err.Error(),
		})
		return
	}
	if st.Expired && !st.Answered {
		writeJSON(w, http.StatusOK, map[string]any{
			"room_id":  reg.RoomID,
			"card_seq": cardEv.Seq,
			"status":   "expired",
			"answered": false,
			"expired":  true,
		})
		return
	}

	resp := map[string]any{
		"room_id":  reg.RoomID,
		"card_seq": cardEv.Seq,
		"status":   "answered",
		"answered": true,
		"expired":  false,
	}
	if st.Answer != nil {
		resp["answered_by"] = st.Answer.ActorID
		if st.Answer.Payload != nil {
			resp["choice"] = st.Answer.Payload["choice"]
			resp["chosen_label"] = st.Answer.Payload["chosen_label"]
			resp["note"] = st.Answer.Payload["note"]
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	var req struct {
		FilePath    string `json:"file_path"`
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Caption     string `json:"caption"`
		SendMessage *bool  `json:"send_message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	cleanPath := filepath.Clean(strings.TrimSpace(req.FilePath))
	if cleanPath == "" || cleanPath == "." {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file_path is required"})
		return
	}
	info, err := os.Stat(cleanPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("stat file: %v", err)})
		return
	}
	if info.IsDir() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file_path cannot be a directory"})
		return
	}
	if info.Size() <= 0 || info.Size() > maxUploadBytes {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": fmt.Sprintf("file size must be between 1 byte and %d bytes", maxUploadBytes)})
		return
	}

	f, err := os.Open(cleanPath)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	data, readErr := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
	_ = f.Close()
	if readErr != nil || int64(len(data)) > maxUploadBytes {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed reading bounded file"})
		return
	}

	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = filepath.Base(cleanPath)
	}
	ct := strings.TrimSpace(req.ContentType)
	if ct == "" {
		ct = mime.TypeByExtension(strings.ToLower(filepath.Ext(filename)))
	}
	if ct == "" {
		ct = http.DetectContentType(data)
	}

	up, err := s.client.UploadArtifact(reg.Ctx, reg.RoomID, filename, ct, data)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}

	sendMsg := true
	if req.SendMessage != nil {
		sendMsg = *req.SendMessage
	}
	var msgResp imclient.PostMessageResponse
	if sendMsg {
		caption := strings.TrimSpace(req.Caption)
		if caption == "" {
			caption = fmt.Sprintf("已上传文件：%s", up.Filename)
		}
		mediaKind := inferMediaKind(ct, up.Filename)
		att := map[string]any{
			"artifact_id":  up.ArtifactID,
			"media_kind":   mediaKind,
			"filename":     up.Filename,
			"content_type": up.ContentType,
			"size":         up.Size,
			"url":          up.URL,
		}
		if mediaKind == "playable_html" {
			att["title"] = up.Filename
			att["aspect_ratio"] = 1.6
		}
		msgResp, err = s.client.PostMessage(reg.Ctx, reg.RoomID, imclient.PostMessageRequest{
			Text:     caption,
			HopCount: 1,
			Payload:  map[string]any{"attachment": att},
		})
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"room_id":  reg.RoomID,
		"artifact": up,
		"sent":     sendMsg,
		"events":   msgResp.Events,
	})
}

func (s *Server) handleGetAppEntities(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	appID := strings.TrimSpace(r.PathValue("appId"))
	if appID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "appId is required"})
		return
	}
	res, err := s.client.GetAppEntities(reg.Ctx, reg.RoomID, appID)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpsertAppEntity(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	appID := strings.TrimSpace(r.PathValue("appId"))
	if appID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "appId is required"})
		return
	}
	var req struct {
		Action           string         `json:"action"`
		EntityID         string         `json:"entity_id"`
		Status           string         `json:"status"`
		NextStatus       string         `json:"next_status"`
		Fields           map[string]any `json:"fields"`
		ExpectedVersion  *int           `json:"expected_version"`
		MicroCapsuleText string         `json:"micro_capsule_text"`
		SourceSeq        int64          `json:"source_seq"`
		ClientMsgID      string         `json:"client_msg_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	if strings.EqualFold(strings.TrimSpace(req.Action), "transition") {
		nextSt := strings.TrimSpace(req.NextStatus)
		if nextSt == "" {
			nextSt = strings.TrimSpace(req.Status)
		}
		ev, err := s.client.TransitionAppEntity(reg.Ctx, reg.RoomID, appID, req.EntityID, nextSt, req.ExpectedVersion)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"event": ev})
		return
	}

	expectedVer := req.ExpectedVersion
	if expectedVer == nil && req.EntityID != "" {
		if snap, err := s.client.GetAppEntities(reg.Ctx, reg.RoomID, appID); err == nil {
			v := 0
			for _, ent := range snap.Entities {
				if ent.EntityID == req.EntityID {
					v = ent.Version
					break
				}
			}
			expectedVer = &v
		}
	}

	resp, err := s.client.UpsertAppEntity(reg.Ctx, reg.RoomID, appID, imclient.UpsertEntityInput{
		ClientMsgID:     req.ClientMsgID,
		ExpectedVersion: expectedVer,
		Entity: imclient.AppEntity{
			EntityID:  req.EntityID,
			AppID:     appID,
			Status:    req.Status,
			Fields:    req.Fields,
			SourceSeq: req.SourceSeq,
		},
		MicroCapsuleText: req.MicroCapsuleText,
	})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func inferMediaKind(contentType, filename string) string {
	base := strings.ToLower(strings.TrimSpace(strings.SplitN(contentType, ";", 2)[0]))
	ext := strings.ToLower(filepath.Ext(filename))
	switch {
	case strings.HasPrefix(base, "image/"):
		return "image"
	case strings.HasPrefix(base, "video/"):
		return "video"
	case strings.HasPrefix(base, "audio/"):
		return "audio"
	case base == "text/html" || ext == ".html" || ext == ".htm":
		return "playable_html"
	default:
		return "file"
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
