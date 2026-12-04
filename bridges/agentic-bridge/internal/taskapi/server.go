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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
)

const maxUploadBytes = 10 << 20 // 10 MiB

type TurnMeta struct {
	ReplyToSeq int64
	StreamID   string
}

type TurnRegistration struct {
	Token      string
	RoomID     string
	BotID      string
	ReplyToSeq int64
	Ctx        context.Context
	CardCh     chan imclient.RoomEvent

	streamMu     sync.Mutex
	streamID     string
	streamClosed bool
}

func (r *TurnRegistration) consumeStreamID() string {
	r.streamMu.Lock()
	defer r.streamMu.Unlock()
	if r.streamClosed || r.streamID == "" {
		return ""
	}
	r.streamClosed = true
	return r.streamID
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
	mux.HandleFunc("POST /task/send-a2ui", s.withTurnAuth(s.handleSendA2UI))
	mux.HandleFunc("PATCH /task/events/{seq}/a2ui-data", s.withTurnAuth(s.handlePatchMessageA2UIData))
	mux.HandleFunc("POST /task/pins", s.withTurnAuth(s.handlePinMessage))
	mux.HandleFunc("DELETE /task/pins/{seq}", s.withTurnAuth(s.handleUnpinMessage))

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
	return s.RegisterTurnWithMeta(ctx, roomID, botID, TurnMeta{})
}

func (s *Server) RegisterTurnWithMeta(ctx context.Context, roomID, botID string, meta TurnMeta) (string, func(), error) {
	var raw [24]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", nil, err
	}
	tok := "oim_task_" + hex.EncodeToString(raw[:])
	reg := &TurnRegistration{
		Token:      tok,
		RoomID:     roomID,
		BotID:      botID,
		ReplyToSeq: meta.ReplyToSeq,
		Ctx:        ctx,
		CardCh:     make(chan imclient.RoomEvent, 8),
		streamID:   strings.TrimSpace(meta.StreamID),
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
		writeUpstreamError(w, err)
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
		ReplyToSeq  *int64 `json:"reply_to_seq"`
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
		writeUpstreamError(w, err)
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
		var replyPtr *int64
		if req.ReplyToSeq != nil {
			if *req.ReplyToSeq > 0 {
				v := *req.ReplyToSeq
				replyPtr = &v
			}
		} else if reg.ReplyToSeq > 0 {
			v := reg.ReplyToSeq
			replyPtr = &v
		}
		msgResp, err = s.client.PostMessage(reg.Ctx, reg.RoomID, imclient.PostMessageRequest{
			ClosesStreamID: reg.consumeStreamID(),
			ReplyToSeq:     replyPtr,
			Text:           caption,
			HopCount:       1,
			Payload:        map[string]any{"attachment": att},
		})
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
	}

	out := map[string]any{
		"room_id":  reg.RoomID,
		"artifact": up,
		"sent":     sendMsg,
		"events":   msgResp.Events,
	}
	if len(msgResp.Events) > 0 {
		out["seq"] = msgResp.Events[0].Seq
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleGetAppEntities(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	appID := strings.TrimSpace(r.PathValue("appId"))
	if appID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "appId is required"})
		return
	}
	res, err := s.client.GetAppEntities(reg.Ctx, reg.RoomID, appID)
	if err != nil {
		writeUpstreamError(w, err)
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
		Fields          map[string]any `json:"fields"`
		ExpectedVersion *int           `json:"expected_version"`
		SourceSeq       int64          `json:"source_seq"`
		ExpiresAtMs      int64          `json:"expires_at_ms"`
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
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"event": ev})
		return
	}

	expectedVer := req.ExpectedVersion
	expiresAtMs := req.ExpiresAtMs
	sourceSeq := req.SourceSeq
	if req.EntityID != "" && (expectedVer == nil || expiresAtMs == 0 || sourceSeq == 0) {
		if snap, err := s.client.GetAppEntities(reg.Ctx, reg.RoomID, appID); err == nil {
			v := 0
			for _, ent := range snap.Entities {
				if ent.EntityID == req.EntityID {
					v = ent.Version
					if expiresAtMs == 0 && ent.ExpiresAtMs > 0 {
						expiresAtMs = ent.ExpiresAtMs
					}
					if sourceSeq == 0 && ent.SourceSeq > 0 {
						sourceSeq = ent.SourceSeq
					}
					break
				}
			}
			if expectedVer == nil {
				expectedVer = &v
			}
		}
	}

	resp, err := s.client.UpsertAppEntity(reg.Ctx, reg.RoomID, appID, imclient.UpsertEntityInput{
		ClientMsgID:     req.ClientMsgID,
		ExpectedVersion: expectedVer,
		Entity: imclient.AppEntity{
			EntityID:    req.EntityID,
			AppID:       appID,
			Status:      req.Status,
			Fields:      req.Fields,
			SourceSeq:   sourceSeq,
			ExpiresAtMs: expiresAtMs,
		},
	})
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSendA2UI(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	var req struct {
		Text        string         `json:"text"`
		ReplyToSeq  *int64         `json:"reply_to_seq"`
		Template    map[string]any `json:"template"`
		Data        map[string]any `json:"data"`
		A2UI        map[string]any `json:"a2ui"`
		ExpiresAtMs int64          `json:"expires_at_ms"`
		ClientMsgID string         `json:"client_msg_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	a2ui := req.A2UI
	if a2ui == nil && (req.Template != nil || req.Data != nil) {
		a2ui = map[string]any{}
		if req.Template != nil {
			a2ui["template"] = req.Template
		}
		if req.Data != nil {
			a2ui["data"] = req.Data
		}
	}
	if a2ui != nil && req.ExpiresAtMs > 0 {
		if _, exists := a2ui["expires_at_ms"]; !exists {
			a2ui["expires_at_ms"] = req.ExpiresAtMs
		}
	}
	if a2ui == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "a2ui or template is required"})
		return
	}
	tpl, ok := a2ui["template"].(map[string]any)
	if !ok || len(tpl) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "a2ui.template must be a non-empty object"})
		return
	}
	if rawData, exists := a2ui["data"]; !exists || rawData == nil {
		a2ui["data"] = map[string]any{}
	} else if _, ok := rawData.(map[string]any); !ok {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "a2ui.data must be a JSON object"})
		return
	}

	// Strictly bound to reg.RoomID (any caller-supplied room_id is ignored).
	msgResp, err := s.client.PostMessage(reg.Ctx, reg.RoomID, imclient.PostMessageRequest{
		ClientMsgID:    strings.TrimSpace(req.ClientMsgID),
		ClosesStreamID: reg.consumeStreamID(),
		ReplyToSeq:     req.ReplyToSeq,
		Text:           strings.TrimSpace(req.Text),
		HopCount:       1,
		A2UI:           a2ui,
	})
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	out := map[string]any{
		"room_id": reg.RoomID,
		"events":  msgResp.Events,
	}
	if len(msgResp.Events) > 0 {
		out["seq"] = msgResp.Events[0].Seq
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handlePatchMessageA2UIData(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	seq, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("seq")), 10, 64)
	if err != nil || seq <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "valid positive seq is required"})
		return
	}
	var req struct {
		ExpectedVersion *int           `json:"expected_version"`
		Data            map[string]any `json:"data"`
		Template        map[string]any `json:"template"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if req.Data == nil && req.Template == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "data or template is required"})
		return
	}

	// Strictly bound to reg.RoomID (any caller-supplied room_id is ignored).
	res, err := s.client.PatchMessageA2UIData(reg.Ctx, "", reg.RoomID, seq, req.ExpectedVersion, req.Data, req.Template)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	if _, exists := res["room_id"]; !exists {
		res["room_id"] = reg.RoomID
	}
	if _, exists := res["seq"]; !exists {
		res["seq"] = seq
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handlePinMessage(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	var req struct {
		Seq         int64  `json:"seq"`
		Label       string `json:"label"`
		ExpiresAtMs int64  `json:"expires_at_ms"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if req.Seq <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "valid positive seq is required"})
		return
	}

	// Strictly bound to reg.RoomID (any caller-supplied room_id is ignored).
	pins, err := s.client.PinMessage(reg.Ctx, reg.RoomID, req.Seq, req.Label, req.ExpiresAtMs)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"room_id":         reg.RoomID,
		"seq":             req.Seq,
		"pinned_messages": pins,
	})
}

func (s *Server) handleUnpinMessage(w http.ResponseWriter, r *http.Request, reg *TurnRegistration) {
	seq, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("seq")), 10, 64)
	if err != nil || seq <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "valid positive seq is required"})
		return
	}

	// Strictly bound to reg.RoomID (any caller-supplied room_id is ignored).
	pins, err := s.client.UnpinMessage(reg.Ctx, reg.RoomID, seq)
	if err != nil {
		writeUpstreamError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"room_id":         reg.RoomID,
		"seq":             seq,
		"pinned_messages": pins,
	})
}

func writeUpstreamError(w http.ResponseWriter, err error) {
	var httpErr *imclient.HTTPStatusError
	if errors.As(err, &httpErr) && httpErr.StatusCode >= 400 && httpErr.StatusCode < 500 {
		writeJSON(w, httpErr.StatusCode, map[string]any{
			"error":  httpErr.Body,
			"status": httpErr.StatusCode,
		})
		return
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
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
