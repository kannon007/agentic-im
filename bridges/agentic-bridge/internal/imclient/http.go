package imclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// HTTPStatusError represents a non-2xx HTTP response from agentic-im-server.
type HTTPStatusError struct {
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("http %d: %s", e.StatusCode, e.Body)
}

func IsStatusErr(err error, code int) bool {
	var he *HTTPStatusError
	return errors.As(err, &he) && he.StatusCode == code
}

// Client talks to agentic-im-server v1 HTTP and WebSocket endpoints using a single Bearer token.
type Client struct {
	ServerURL   string
	Token       string
	WorkspaceID string
	BotID       string
	HTTP        *http.Client
}

func NewClient(serverURL, token, workspaceID, botID string, hc *http.Client) *Client {
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if workspaceID == "" {
		workspaceID = "ws_default"
	}
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{
		ServerURL:   serverURL,
		Token:       strings.TrimSpace(token),
		WorkspaceID: strings.TrimSpace(workspaceID),
		BotID:       strings.TrimSpace(botID),
		HTTP:        hc,
	}
}

func (c *Client) ListRooms(ctx context.Context) ([]RoomSummary, error) {
	u := fmt.Sprintf("%s/v1/rooms?workspace_id=%s", c.ServerURL, url.QueryEscape(c.WorkspaceID))
	var resp struct {
		Rooms        []Room           `json:"rooms"`
		UnreadCounts map[string]int64 `json:"unread_counts"`
		Summaries    []RoomSummary    `json:"summaries"`
	}
	if err := c.doJSON(ctx, http.MethodGet, u, nil, &resp); err != nil {
		return nil, err
	}
	if len(resp.Summaries) > 0 {
		return resp.Summaries, nil
	}
	out := make([]RoomSummary, 0, len(resp.Rooms))
	for _, rm := range resp.Rooms {
		out = append(out, RoomSummary{
			Room:        rm,
			UnreadCount: resp.UnreadCounts[rm.RoomID],
		})
	}
	return out, nil
}

// RoomSummary aliases RoomUnreadSummary for MCP and daemon room metadata.
type RoomSummary = RoomUnreadSummary

func (c *Client) SyncRoom(ctx context.Context, roomID string, afterSeq, beforeSeq int64, limit int) (RoomSyncResponse, error) {
	q := url.Values{}
	q.Set("workspace_id", c.WorkspaceID)
	if afterSeq > 0 {
		q.Set("after", strconv.FormatInt(afterSeq, 10))
	}
	if beforeSeq > 0 {
		q.Set("before_seq", strconv.FormatInt(beforeSeq, 10))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/sync?%s", c.ServerURL, url.PathEscape(roomID), q.Encode())
	var out RoomSyncResponse
	err := c.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

func (c *Client) SearchMessages(ctx context.Context, roomID, query, filterActorID, kind string, limit int) ([]SearchMessageResult, error) {
	q := url.Values{}
	q.Set("workspace_id", c.WorkspaceID)
	if roomID != "" {
		q.Set("room_id", roomID)
	}
	if query != "" {
		q.Set("q", query)
	}
	if filterActorID != "" {
		q.Set("actor_id", filterActorID)
	}
	if kind != "" {
		q.Set("kind", kind)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	u := fmt.Sprintf("%s/v1/search/messages?%s", c.ServerURL, q.Encode())
	var resp struct {
		Results []SearchMessageResult `json:"results"`
	}
	err := c.doJSON(ctx, http.MethodGet, u, nil, &resp)
	return resp.Results, err
}

func (c *Client) PostMessage(ctx context.Context, roomID string, in PostMessageRequest) (PostMessageResponse, error) {
	if in.WorkspaceID == "" {
		in.WorkspaceID = c.WorkspaceID
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/events", c.ServerURL, url.PathEscape(roomID))
	var out PostMessageResponse
	err := c.doJSON(ctx, http.MethodPost, u, in, &out)
	return out, err
}

func (c *Client) PatchMessageA2UIData(
	ctx context.Context,
	wsID, roomID string,
	seq int64,
	expectedVersion *int,
	data map[string]any,
	template map[string]any,
) (map[string]any, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return nil, errors.New("room_id is required")
	}
	if seq <= 0 {
		return nil, errors.New("seq must be positive")
	}
	if strings.TrimSpace(wsID) == "" {
		wsID = c.WorkspaceID
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/events/%d/a2ui-data",
		c.ServerURL,
		url.PathEscape(roomID),
		seq,
	)
	body := map[string]any{
		"workspace_id": wsID,
	}
	if expectedVersion != nil {
		body["expected_version"] = *expectedVersion
	}
	if data != nil {
		body["data"] = data
	}
	if template != nil {
		body["template"] = template
	}
	var out map[string]any
	if err := c.doJSON(ctx, http.MethodPatch, u, body, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func (c *Client) PinMessage(ctx context.Context, roomID string, seq int64, label string, expiresAtMsOpt ...int64) ([]PinnedMessage, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return nil, errors.New("room_id is required")
	}
	if seq <= 0 {
		return nil, errors.New("seq must be positive")
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/pins", c.ServerURL, url.PathEscape(roomID))
	body := map[string]any{
		"workspace_id": c.WorkspaceID,
		"seq":          seq,
	}
	if trimmed := strings.TrimSpace(label); trimmed != "" {
		body["label"] = trimmed
	}
	if len(expiresAtMsOpt) > 0 && expiresAtMsOpt[0] > 0 {
		body["expires_at_ms"] = expiresAtMsOpt[0]
	}
	var resp struct {
		PinnedMessages []PinnedMessage `json:"pinned_messages"`
	}
	if err := c.doJSON(ctx, http.MethodPost, u, body, &resp); err != nil {
		return nil, err
	}
	if resp.PinnedMessages == nil {
		resp.PinnedMessages = []PinnedMessage{}
	}
	return resp.PinnedMessages, nil
}

func (c *Client) UnpinMessage(ctx context.Context, roomID string, seq int64) ([]PinnedMessage, error) {
	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return nil, errors.New("room_id is required")
	}
	if seq <= 0 {
		return nil, errors.New("seq must be positive")
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/pins/%d?workspace_id=%s",
		c.ServerURL,
		url.PathEscape(roomID),
		seq,
		url.QueryEscape(c.WorkspaceID),
	)
	var resp struct {
		PinnedMessages []PinnedMessage `json:"pinned_messages"`
	}
	if err := c.doJSON(ctx, http.MethodDelete, u, nil, &resp); err != nil {
		return nil, err
	}
	if resp.PinnedMessages == nil {
		resp.PinnedMessages = []PinnedMessage{}
	}
	return resp.PinnedMessages, nil
}

func (c *Client) UploadArtifact(ctx context.Context, roomID, filename, contentType string, data []byte) (UploadedArtifact, error) {
	u := fmt.Sprintf("%s/v1/rooms/%s/artifacts?workspace_id=%s",
		c.ServerURL,
		url.PathEscape(roomID),
		url.QueryEscape(c.WorkspaceID),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
	if err != nil {
		return UploadedArtifact{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", contentType)
	if filename != "" {
		req.Header.Set("X-Filename", filename)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return UploadedArtifact{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return UploadedArtifact{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return UploadedArtifact{}, &HTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(rawResp)),
		}
	}
	var out UploadedArtifact
	if err := json.Unmarshal(rawResp, &out); err != nil {
		return UploadedArtifact{}, err
	}
	return out, nil
}

func (c *Client) DownloadArtifact(ctx context.Context, roomID, artifactID string, maxBytes int64) ([]byte, string, string, error) {
	if maxBytes <= 0 {
		maxBytes = 10 << 20
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/artifacts/%s?workspace_id=%s",
		c.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(artifactID),
		url.QueryEscape(c.WorkspaceID),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		return nil, "", "", &HTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(errBody)),
		}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", "", err
	}
	if int64(len(data)) > maxBytes {
		return nil, "", "", fmt.Errorf("artifact %s exceeds %d bytes", artifactID, maxBytes)
	}
	ct := resp.Header.Get("Content-Type")
	var filename string
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, params, pErr := mime.ParseMediaType(cd); pErr == nil {
			filename = params["filename"]
		}
	}
	return data, ct, filename, nil
}

func (c *Client) PullBotDeliveries(ctx context.Context, botID, roomID string, afterSeq int64, limit int) (DeliveriesResponse, error) {
	if botID == "" {
		botID = c.BotID
	}
	q := url.Values{}
	q.Set("workspace_id", c.WorkspaceID)
	if roomID != "" {
		q.Set("room_id", roomID)
	}
	if afterSeq >= 0 {
		q.Set("after_seq", strconv.FormatInt(afterSeq, 10))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	u := fmt.Sprintf("%s/v1/bots/%s/deliveries?%s", c.ServerURL, url.PathEscape(botID), q.Encode())
	var out DeliveriesResponse
	err := c.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

func (c *Client) AckBot(ctx context.Context, botID, roomID string, toSeq int64) (int64, error) {
	if toSeq <= 0 {
		return 0, nil
	}
	if botID == "" {
		botID = c.BotID
	}
	u := fmt.Sprintf("%s/v1/bots/%s/ack", c.ServerURL, url.PathEscape(botID))
	var resp struct {
		AckedSeq int64 `json:"acked_seq"`
	}
	err := c.doJSON(ctx, http.MethodPost, u, map[string]any{
		"workspace_id": c.WorkspaceID,
		"room_id":      roomID,
		"to_seq":       toSeq,
	}, &resp)
	return resp.AckedSeq, err
}

func (c *Client) CreateBotCard(ctx context.Context, botID string, in CreateCardInput) (RoomEvent, error) {
	if botID == "" {
		botID = c.BotID
	}
	if in.WorkspaceID == "" {
		in.WorkspaceID = c.WorkspaceID
	}
	u := fmt.Sprintf("%s/v1/bots/%s/cards", c.ServerURL, url.PathEscape(botID))
	var resp struct {
		Event RoomEvent `json:"event"`
	}
	err := c.doJSON(ctx, http.MethodPost, u, in, &resp)
	return resp.Event, err
}

func (c *Client) GetBotCardStatus(ctx context.Context, botID, roomID string, cardSeq int64) (BotCardStatus, error) {
	if botID == "" {
		botID = c.BotID
	}
	q := url.Values{}
	q.Set("workspace_id", c.WorkspaceID)
	q.Set("room_id", roomID)
	u := fmt.Sprintf("%s/v1/bots/%s/cards/%d?%s", c.ServerURL, url.PathEscape(botID), cardSeq, q.Encode())
	var out BotCardStatus
	err := c.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

func (c *Client) GetAppEntities(ctx context.Context, roomID, appID string) (EntitiesResponse, error) {
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/%s/entities?workspace_id=%s",
		c.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(appID),
		url.QueryEscape(c.WorkspaceID),
	)
	var out EntitiesResponse
	err := c.doJSON(ctx, http.MethodGet, u, nil, &out)
	return out, err
}

func (c *Client) UpsertAppEntity(ctx context.Context, roomID, appID string, in UpsertEntityInput) (UpsertEntityResponse, error) {
	if in.WorkspaceID == "" {
		in.WorkspaceID = c.WorkspaceID
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/%s/entities",
		c.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(appID),
	)
	var out UpsertEntityResponse
	err := c.doJSON(ctx, http.MethodPost, u, in, &out)
	return out, err
}

func (c *Client) TransitionAppEntity(ctx context.Context, roomID, appID, entityID, nextStatus string, expectedVersion *int) (RoomEvent, error) {
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/%s/transition",
		c.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(appID),
	)
	body := map[string]any{
		"workspace_id": c.WorkspaceID,
		"entity_id":    entityID,
		"next_status":  nextStatus,
	}
	if expectedVersion != nil {
		body["expected_version"] = *expectedVersion
	}
	var resp struct {
		Event RoomEvent `json:"event"`
	}
	err := c.doJSON(ctx, http.MethodPost, u, body, &resp)
	return resp.Event, err
}

func (c *Client) DeleteAppEntity(ctx context.Context, wsID, roomID, appID, entityID string) error {
	if strings.TrimSpace(wsID) == "" {
		wsID = c.WorkspaceID
	}
	u := fmt.Sprintf("%s/v1/rooms/%s/apps/%s/entities/%s?workspace_id=%s",
		c.ServerURL,
		url.PathEscape(roomID),
		url.PathEscape(appID),
		url.PathEscape(entityID),
		url.QueryEscape(wsID),
	)
	return c.doJSON(ctx, http.MethodDelete, u, nil, nil)
}

// SendEphemeralDraft emits an ephemeral draft frame over a short-lived WebSocket connection
// so delegated agents can surface reply suggestions privately to the owning human user.
func (c *Client) SendEphemeralDraft(ctx context.Context, roomID, text string, replyToSeq *int64) error {
	ws, err := DialWS(ctx, c.ServerURL, c.Token, c.WorkspaceID)
	if err != nil {
		return err
	}
	defer func() { _ = ws.Close() }()

	frame := EphemeralFrame{
		Plane:         "ephemeral",
		EphemeralKind: "draft",
		RoomID:        roomID,
		ReplyToSeq:    replyToSeq,
		Payload: map[string]any{
			"text": text,
		},
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if err := ws.WriteText(ctx, raw); err != nil {
		return err
	}
	// Ping guarantees the server ReadLoop processed the preceding text frame before closing.
	_ = ws.WritePing(ctx)
	return nil
}

// WaitForCardAnswer waits for a human response to cardSeq using either wsNotify
// (when provided by a long-lived daemon WS loop) or a short-lived WS listener
// paired with periodic GetBotCardStatus polling as fallback.
func (c *Client) WaitForCardAnswer(
	ctx context.Context,
	botID, roomID string,
	cardSeq int64,
	wsNotify <-chan RoomEvent,
	pollInterval time.Duration,
) (BotCardStatus, error) {
	if botID == "" {
		botID = c.BotID
	}
	if pollInterval <= 0 {
		pollInterval = 2 * time.Second
	}

	if st, err := c.GetBotCardStatus(ctx, botID, roomID, cardSeq); err == nil && (st.Answered || st.Expired) {
		return st, nil
	}

	var ownedCancel context.CancelFunc
	if wsNotify == nil {
		localCh := make(chan RoomEvent, 8)
		wsNotify = localCh
		wsCtx, cancel := context.WithCancel(ctx)
		ownedCancel = cancel
		go c.listenCardAnswersWS(wsCtx, roomID, cardSeq, localCh)
	}
	if ownedCancel != nil {
		defer ownedCancel()
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return BotCardStatus{}, ctx.Err()
		case ev := <-wsNotify:
			if matchesCardAnswer(ev, roomID, cardSeq) {
				if st, err := c.GetBotCardStatus(ctx, botID, roomID, cardSeq); err == nil && st.Answered {
					return st, nil
				}
				return BotCardStatus{
					Answered: true,
					Answer:   &ev,
				}, nil
			}
		case <-ticker.C:
			st, err := c.GetBotCardStatus(ctx, botID, roomID, cardSeq)
			if err != nil {
				if IsStatusErr(err, http.StatusForbidden) || IsStatusErr(err, http.StatusNotFound) {
					return BotCardStatus{}, err
				}
				continue
			}
			if st.Answered || st.Expired {
				return st, nil
			}
		}
	}
}

func (c *Client) listenCardAnswersWS(ctx context.Context, roomID string, cardSeq int64, out chan<- RoomEvent) {
	ws, err := DialWS(ctx, c.ServerURL, c.Token, c.WorkspaceID)
	if err != nil {
		return
	}
	defer func() { _ = ws.Close() }()

	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		_ = ws.Close()
	}()
	defer func() { <-done }()

	for {
		raw, err := ws.ReadMessage(ctx)
		if err != nil {
			return
		}
		msg, err := DecodeWSMessage(raw)
		if err != nil {
			continue
		}
		if msg.Delivery != nil && matchesCardAnswer(msg.Delivery.Event, roomID, cardSeq) {
			select {
			case out <- msg.Delivery.Event:
			default:
			}
			return
		}
	}
}

func matchesCardAnswer(ev RoomEvent, roomID string, cardSeq int64) bool {
	if ev.Kind != EventA2UICardAnswered {
		return false
	}
	if roomID != "" && ev.RoomID != "" && ev.RoomID != roomID {
		return false
	}
	if ev.ReplyToSeq != nil && *ev.ReplyToSeq == cardSeq {
		return true
	}
	if ev.Payload != nil {
		switch v := ev.Payload["card_seq"].(type) {
		case float64:
			return int64(v) == cardSeq
		case int64:
			return v == cardSeq
		case int:
			return int64(v) == cardSeq
		}
	}
	return false
}

func (c *Client) doJSON(ctx context.Context, method, targetURL string, payload any, out any) error {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &HTTPStatusError{
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(rawResp)),
		}
	}
	if out != nil && len(bytes.TrimSpace(rawResp)) > 0 {
		if err := json.Unmarshal(rawResp, out); err != nil {
			return err
		}
	}
	return nil
}
