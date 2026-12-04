package taskapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/taskapi"
)

func TestTaskAPISendAndPatchInlineA2UIRoomIsolation(t *testing.T) {
	var gotPostRoom string
	var gotPostReq imclient.PostMessageRequest
	var gotPatchRoom string
	var gotPatchSeq string
	var gotPatchBody map[string]any

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/rooms/room_locked/events":
			gotPostRoom = "room_locked"
			_ = json.NewDecoder(r.Body).Decode(&gotPostReq)
			_ = json.NewEncoder(w).Encode(imclient.PostMessageResponse{
				Events: []imclient.RoomEvent{{RoomID: "room_locked", Seq: 77, Kind: imclient.EventChatMessage}},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/v1/rooms/room_locked/events/77/a2ui-data":
			gotPatchRoom = "room_locked"
			gotPatchSeq = "77"
			_ = json.NewDecoder(r.Body).Decode(&gotPatchBody)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"target_seq":   77,
				"a2ui_version": 2,
			})
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	cli := imclient.NewClient(upstream.URL, "oim_bot_secret", "ws_test", "bot_1", upstream.Client())
	srv, err := taskapi.Start(cli)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	tok, unreg, err := srv.RegisterTurn(context.Background(), "room_locked", "bot_1")
	if err != nil {
		t.Fatal(err)
	}
	defer unreg()

	// 1. POST /task/send-a2ui with spoofed room_id must post strictly to room_locked.
	sendBody, _ := json.Marshal(map[string]any{
		"room_id":  "room_other_forbidden",
		"text":     "状态卡片",
		"template": map[string]any{"type": "Text", "text": "{{$.label}}"},
		"data":     map[string]any{"label": "初始"},
	})
	req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/send-a2ui", bytes.NewReader(sendBody))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var sendOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&sendOut)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 from /task/send-a2ui, got %d: %+v", resp.StatusCode, sendOut)
	}
	if gotPostRoom != "room_locked" || gotPostReq.Text != "状态卡片" || gotPostReq.A2UI == nil {
		t.Fatalf("unexpected upstream post: room=%q req=%+v", gotPostRoom, gotPostReq)
	}
	if sendOut["seq"] != float64(77) || sendOut["room_id"] != "room_locked" {
		t.Fatalf("unexpected send-a2ui response: %+v", sendOut)
	}

	// 2. PATCH /task/events/77/a2ui-data with spoofed room_id must patch strictly room_locked.
	patchBody, _ := json.Marshal(map[string]any{
		"room_id":          "room_other_forbidden",
		"expected_version": 1,
		"data":             map[string]any{"label": "已更新"},
		"template":         map[string]any{"type": "Badge", "text": "{{$.label}}"},
	})
	preq, _ := http.NewRequest(http.MethodPatch, srv.URL()+"/task/events/77/a2ui-data", bytes.NewReader(patchBody))
	preq.Header.Set("Authorization", "Bearer "+tok)
	preq.Header.Set("Content-Type", "application/json")
	presp, err := http.DefaultClient.Do(preq)
	if err != nil {
		t.Fatal(err)
	}
	var patchOut map[string]any
	_ = json.NewDecoder(presp.Body).Decode(&patchOut)
	_ = presp.Body.Close()
	if presp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /task/events/77/a2ui-data, got %d: %+v", presp.StatusCode, patchOut)
	}
	if gotPatchRoom != "room_locked" || gotPatchSeq != "77" {
		t.Fatalf("unexpected upstream patch target: room=%q seq=%q", gotPatchRoom, gotPatchSeq)
	}
	if gotPatchBody["workspace_id"] != "ws_test" || gotPatchBody["expected_version"] != float64(1) {
		t.Fatalf("unexpected upstream patch body: %+v", gotPatchBody)
	}
	if tpl, _ := gotPatchBody["template"].(map[string]any); tpl["type"] != "Badge" {
		t.Fatalf("expected template forwarded in patch body, got %+v", gotPatchBody)
	}

	// 3. Invalid inputs must be rejected locally with 400.
	badReq, _ := http.NewRequest(http.MethodPatch, srv.URL()+"/task/events/77/a2ui-data", bytes.NewBufferString(`{}`))
	badReq.Header.Set("Authorization", "Bearer "+tok)
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 when both data and template omitted, got %d", badResp.StatusCode)
	}

	// 4. Unauthorized caller must be rejected with 401.
	unauthReq, _ := http.NewRequest(http.MethodPatch, srv.URL()+"/task/events/77/a2ui-data", bytes.NewReader(patchBody))
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", unauthResp.StatusCode)
	}
}

func TestTaskAPIPinAndUnpinRoomIsolation(t *testing.T) {
	var gotPinBody map[string]any
	var gotUnpinWS string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/rooms/room_locked/pins":
			_ = json.NewDecoder(r.Body).Decode(&gotPinBody)
			if gotPinBody["seq"] == float64(999) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":"forbidden group governance action"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pinned_messages": []imclient.PinnedMessage{
					{Seq: 42, Label: "置顶公告", PinnedBy: "bot_1", PinnedAtMs: 12345},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/rooms/room_locked/pins/42":
			gotUnpinWS = r.URL.Query().Get("workspace_id")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pinned_messages": []imclient.PinnedMessage{},
			})
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	cli := imclient.NewClient(upstream.URL, "oim_bot_secret", "ws_test", "bot_1", upstream.Client())
	srv, err := taskapi.Start(cli)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	tok, unreg, err := srv.RegisterTurn(context.Background(), "room_locked", "bot_1")
	if err != nil {
		t.Fatal(err)
	}
	defer unreg()

	// 1. POST /task/pins with spoofed room_id must pin strictly in room_locked.
	pinBody, _ := json.Marshal(map[string]any{
		"room_id": "room_other_forbidden",
		"seq":     42,
		"label":   "置顶公告",
	})
	req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/pins", bytes.NewReader(pinBody))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var pinOut map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&pinOut)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /task/pins, got %d: %+v", resp.StatusCode, pinOut)
	}
	if gotPinBody["workspace_id"] != "ws_test" || gotPinBody["seq"] != float64(42) || gotPinBody["label"] != "置顶公告" {
		t.Fatalf("unexpected upstream pin body: %+v", gotPinBody)
	}
	if pinOut["room_id"] != "room_locked" || pinOut["seq"] != float64(42) {
		t.Fatalf("unexpected pin response: %+v", pinOut)
	}

	// 1b. POST /task/pins forwards optional expires_at_ms to upstream.
	expPinMs := int64(1893456000000)
	expBody, _ := json.Marshal(map[string]any{
		"seq":           42,
		"label":         "限时置顶",
		"expires_at_ms": expPinMs,
	})
	expReq, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/pins", bytes.NewReader(expBody))
	expReq.Header.Set("Authorization", "Bearer "+tok)
	expReq.Header.Set("Content-Type", "application/json")
	expResp, err := http.DefaultClient.Do(expReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = expResp.Body.Close()
	if expResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /task/pins with expires_at_ms, got %d", expResp.StatusCode)
	}
	if gotPinBody["expires_at_ms"] != float64(expPinMs) {
		t.Fatalf("expected upstream expires_at_ms=%d, got %+v", expPinMs, gotPinBody)
	}

	// 2. Upstream 403 propagates as 403.
	forbBody, _ := json.Marshal(map[string]any{"seq": 999})
	forbReq, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/pins", bytes.NewReader(forbBody))
	forbReq.Header.Set("Authorization", "Bearer "+tok)
	forbResp, err := http.DefaultClient.Do(forbReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = forbResp.Body.Close()
	if forbResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 propagated from upstream, got %d", forbResp.StatusCode)
	}

	// 3. DELETE /task/pins/42 calls upstream room_locked with ws_test.
	delReq, _ := http.NewRequest(http.MethodDelete, srv.URL()+"/task/pins/42", nil)
	delReq.Header.Set("Authorization", "Bearer "+tok)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	var delOut map[string]any
	_ = json.NewDecoder(delResp.Body).Decode(&delOut)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK || gotUnpinWS != "ws_test" {
		t.Fatalf("unexpected unpin result: status=%d ws=%q body=%+v", delResp.StatusCode, gotUnpinWS, delOut)
	}

	// 4. Invalid seq -> 400; missing bearer -> 401.
	badReq, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/pins", bytes.NewBufferString(`{"seq":0}`))
	badReq.Header.Set("Authorization", "Bearer "+tok)
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for seq=0, got %d", badResp.StatusCode)
	}

	unauthReq, _ := http.NewRequest(http.MethodDelete, srv.URL()+"/task/pins/42", nil)
	unauthResp, err := http.DefaultClient.Do(unauthReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bearer token, got %d", unauthResp.StatusCode)
	}
}

func TestTaskAPIUpsertAppEntityConflictAndPreservesTTL(t *testing.T) {
	const existingExpiresMs int64 = 1893456000000
	const existingSourceSeq int64 = 88

	var gotUpsert imclient.UpsertEntityInput
	returnConflict := false

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/rooms/room_locked/apps/stock-picks/entities":
			_ = json.NewEncoder(w).Encode(imclient.EntitiesResponse{
				Entities: []imclient.AppEntity{
					{
						EntityID:    "ent_1",
						AppID:       "stock-picks",
						Status:      "交易中",
						Version:     3,
						SourceSeq:   existingSourceSeq,
						ExpiresAtMs: existingExpiresMs,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/rooms/room_locked/apps/stock-picks/entities":
			_ = json.NewDecoder(r.Body).Decode(&gotUpsert)
			if returnConflict {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"version conflict"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(imclient.UpsertEntityResponse{
				Entity: imclient.AppEntity{
					EntityID:    gotUpsert.Entity.EntityID,
					AppID:       "stock-picks",
					Status:      gotUpsert.Entity.Status,
					Version:     4,
					SourceSeq:   gotUpsert.Entity.SourceSeq,
					ExpiresAtMs: gotUpsert.Entity.ExpiresAtMs,
				},
			})
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	cli := imclient.NewClient(upstream.URL, "oim_bot_secret", "ws_test", "bot_1", upstream.Client())
	srv, err := taskapi.Start(cli)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	tok, unreg, err := srv.RegisterTurn(context.Background(), "room_locked", "bot_1")
	if err != nil {
		t.Fatal(err)
	}
	defer unreg()

	// 1. Updating existing entity without expires_at_ms or source_seq preserves existing values (including when expected_version is provided).
	upsertBody, _ := json.Marshal(map[string]any{
		"entity_id":        "ent_1",
		"status":           "红榜",
		"expected_version": 3,
		"fields":           map[string]any{"change_pct": "+5.00%"},
	})
	req, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/apps/stock-picks/entities", bytes.NewReader(upsertBody))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /task/apps/stock-picks/entities, got %d: %+v", resp.StatusCode, out)
	}
	if gotUpsert.Entity.ExpiresAtMs != existingExpiresMs {
		t.Fatalf("expected preserved expires_at_ms=%d, got %d", existingExpiresMs, gotUpsert.Entity.ExpiresAtMs)
	}
	if gotUpsert.Entity.SourceSeq != existingSourceSeq {
		t.Fatalf("expected preserved source_seq=%d, got %d", existingSourceSeq, gotUpsert.Entity.SourceSeq)
	}
	if gotUpsert.ExpectedVersion == nil || *gotUpsert.ExpectedVersion != 3 {
		t.Fatalf("expected expected_version=3, got %v", gotUpsert.ExpectedVersion)
	}

	// 2. Upstream 409 Conflict propagates as HTTP 409 (not 502).
	returnConflict = true
	conflictBody, _ := json.Marshal(map[string]any{
		"entity_id":        "ent_1",
		"status":           "绿榜",
		"expected_version": 2,
	})
	creq, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/apps/stock-picks/entities", bytes.NewReader(conflictBody))
	creq.Header.Set("Authorization", "Bearer "+tok)
	creq.Header.Set("Content-Type", "application/json")
	cresp, err := http.DefaultClient.Do(creq)
	if err != nil {
		t.Fatal(err)
	}
	var conflictOut map[string]any
	_ = json.NewDecoder(cresp.Body).Decode(&conflictOut)
	_ = cresp.Body.Close()
	if cresp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 propagated from upstream, got %d: %+v", cresp.StatusCode, conflictOut)
	}
}

func TestTaskAPIUploadImageWithReplyAndStreamClose(t *testing.T) {
	var posted []imclient.PostMessageRequest
	var uploadSeq int64 = 100

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/rooms/room_locked/artifacts":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"artifact_id":  "art_img_1",
				"room_id":      "room_locked",
				"filename":     "meme.png",
				"content_type": "image/png",
				"size":         16,
				"url":          "/v1/rooms/room_locked/artifacts/art_img_1",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/rooms/room_locked/events":
			var req imclient.PostMessageRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			posted = append(posted, req)
			uploadSeq++
			_ = json.NewEncoder(w).Encode(imclient.PostMessageResponse{
				Events: []imclient.RoomEvent{{RoomID: "room_locked", Seq: uploadSeq, Kind: imclient.EventChatMessage}},
			})
		default:
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	imgPath := filepath.Join(t.TempDir(), "meme.png")
	// Minimal valid PNG header bytes.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0, 0, 0, 0, 0}
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	cli := imclient.NewClient(upstream.URL, "oim_bot_secret", "ws_test", "bot_1", upstream.Client())
	srv, err := taskapi.Start(cli)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Close() }()

	tok, unreg, err := srv.RegisterTurnWithMeta(context.Background(), "room_locked", "bot_1", taskapi.TurnMeta{
		ReplyToSeq: 74,
		StreamID:   "stream-bot-74-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer unreg()

	// 1. First upload inherits reply_to_seq=74 and consumes streamID.
	body1, _ := json.Marshal(map[string]any{
		"file_path":    imgPath,
		"caption":      "送你一只猫猫！",
		"send_message": true,
	})
	req1, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/upload", bytes.NewReader(body1))
	req1.Header.Set("Authorization", "Bearer "+tok)
	req1.Header.Set("Content-Type", "application/json")
	resp1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatal(err)
	}
	var out1 map[string]any
	_ = json.NewDecoder(resp1.Body).Decode(&out1)
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 from /task/upload, got %d: %+v", resp1.StatusCode, out1)
	}
	if out1["seq"] != float64(101) {
		t.Fatalf("expected seq=101 in response, got %+v", out1)
	}

	// 2. Second upload in the same turn must not reuse streamID and respects explicit reply_to_seq=0.
	body2, _ := json.Marshal(map[string]any{
		"file_path":    imgPath,
		"caption":      "再来一张",
		"reply_to_seq": 0,
		"send_message": true,
	})
	req2, _ := http.NewRequest(http.MethodPost, srv.URL()+"/task/upload", bytes.NewReader(body2))
	req2.Header.Set("Authorization", "Bearer "+tok)
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 from second /task/upload, got %d", resp2.StatusCode)
	}

	if len(posted) != 2 {
		t.Fatalf("expected 2 posted messages, got %d", len(posted))
	}
	if posted[0].ClosesStreamID != "stream-bot-74-1" || posted[0].ReplyToSeq == nil || *posted[0].ReplyToSeq != 74 {
		t.Fatalf("unexpected first posted message: %+v", posted[0])
	}
	att, _ := posted[0].Payload["attachment"].(map[string]any)
	if att["media_kind"] != "image" || att["artifact_id"] != "art_img_1" {
		t.Fatalf("expected image attachment, got %+v", att)
	}
	if posted[1].ClosesStreamID != "" || posted[1].ReplyToSeq != nil {
		t.Fatalf("expected empty ClosesStreamID and nil ReplyToSeq on second upload, got %+v", posted[1])
	}
}
