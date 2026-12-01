package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
)

func TestDecisionCardDeliveryStatusAndGuards(t *testing.T) {
	h := newTestHarness(t, true, 0)
	meTok := h.issueHuman("u_me", "Me")
	aliceTok := h.issueHuman("u_alice", "Alice")

	// Create primary Bot and a second unrelated Bot.
	code, body := h.doReq(http.MethodPost, "/v1/bots", meTok, map[string]any{
		"name":                    "BridgeBot",
		"owner_approval_required": false,
	})
	if code != http.StatusCreated {
		t.Fatalf("create primary bot failed: %d %s", code, body)
	}
	var bot1Resp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(body, &bot1Resp)

	code, body = h.doReq(http.MethodPost, "/v1/bots", aliceTok, map[string]any{
		"name":                    "OtherBot",
		"owner_approval_required": false,
	})
	if code != http.StatusCreated {
		t.Fatalf("create second bot failed: %d %s", code, body)
	}
	var bot2Resp struct {
		Bot    domain.BotAccount `json:"bot"`
		BotKey string            `json:"bot_key"`
	}
	_ = json.Unmarshal(body, &bot2Resp)

	// Create room and invite primary Bot strictly in mention_only mode.
	code, body = h.doReq(http.MethodPost, "/v1/rooms", meTok, domain.Room{
		RoomID: "room_cards",
		Name:   "Card Test Room",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create room failed: %d %s", code, body)
	}
	code, body = h.doReq(http.MethodPost, "/v1/rooms/room_cards/bots/"+bot1Resp.Bot.BotID, meTok, map[string]any{
		"delivery_scope": "mention_only",
		"app_capability": "none",
	})
	if code != http.StatusOK {
		t.Fatalf("invite primary bot failed: %d %s", code, body)
	}
	code, body = h.doReq(http.MethodPost, "/v1/rooms/room_cards/bots/"+bot2Resp.Bot.BotID, meTok, map[string]any{
		"delivery_scope": "mention_only",
		"app_capability": "none",
	})
	if code != http.StatusOK {
		t.Fatalf("invite second bot failed: %d %s", code, body)
	}

	// Setup DelegationKey for u_me.
	code, body = h.doReq(http.MethodPut, "/v1/me/delegation", meTok, map[string]any{
		"agent_id":         "copilot-agent",
		"enabled":          true,
		"scopes":           []string{"read:messages", "draft:reply", "reply:allowlist"},
		"allowed_room_ids": []string{"room_cards"},
	})
	if code != http.StatusOK {
		t.Fatalf("put delegation failed: %d %s", code, body)
	}
	var delResp struct {
		DelegationKey string `json:"delegation_key"`
	}
	_ = json.Unmarshal(body, &delResp)

	// Open WS connection as primary Bot in mention_only mode.
	botWS := dialWS(t, h.ts.URL, "/v1/ws?workspace_id=ws_default", bot1Resp.BotKey)
	defer botWS.Close()

	// Primary Bot creates a decision_card.
	code, body = h.doReq(http.MethodPost, "/v1/bots/"+bot1Resp.Bot.BotID+"/cards", bot1Resp.BotKey, map[string]any{
		"workspace_id":  "ws_default",
		"room_id":       "room_cards",
		"external_ref":  "deploy-prod-1",
		"title":         "确认推送生产分支",
		"text":          "即将执行 git push origin main",
		"options":       []string{"批准", "拒绝"},
		"recommend":     0,
		"expires_at_ms": time.Now().Add(2 * time.Minute).UnixMilli(),
	})
	if code != http.StatusCreated {
		t.Fatalf("create decision card failed: %d %s", code, body)
	}
	var cardResp struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(body, &cardResp)
	cardSeq := cardResp.Event.Seq
	if cardSeq <= 0 {
		t.Fatalf("expected positive cardSeq, got %d", cardSeq)
	}

	// Status endpoint initially shows answered=false, expired=false.
	statusPath := fmt.Sprintf("/v1/bots/%s/cards/%d?room_id=room_cards&workspace_id=ws_default", bot1Resp.Bot.BotID, cardSeq)
	code, body = h.doReq(http.MethodGet, statusPath, bot1Resp.BotKey, nil)
	if code != http.StatusOK {
		t.Fatalf("get bot card status failed: %d %s", code, body)
	}
	var st kernel.BotCardStatus
	_ = json.Unmarshal(body, &st)
	if st.Answered || st.Expired || st.Card.Seq != cardSeq {
		t.Fatalf("unexpected initial card status: %+v", st)
	}

	// Unrelated Bot gets 403 accessing either route.
	if c, b := h.doReq(http.MethodGet, statusPath, bot2Resp.BotKey, nil); c != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong bot route, got %d %s", c, b)
	}
	otherBotCardPath := fmt.Sprintf("/v1/bots/%s/cards/%d?room_id=room_cards&workspace_id=ws_default", bot2Resp.Bot.BotID, cardSeq)
	if c, b := h.doReq(http.MethodGet, otherBotCardPath, bot2Resp.BotKey, nil); c != http.StatusForbidden {
		t.Fatalf("expected 403 for reading another bot's card, got %d %s", c, b)
	}

	// Delegated agent is hard-blocked (403) from answering Human-Only card.
	answerPath := fmt.Sprintf("/v1/rooms/room_cards/cards/%d/answer", cardSeq)
	if c, b := h.doReq(http.MethodPost, answerPath, delResp.DelegationKey, map[string]any{"choice": 0}); c != http.StatusForbidden {
		t.Fatalf("expected 403 for delegated agent answering card, got %d %s", c, b)
	}

	// Human owner approves the card.
	code, body = h.doReq(http.MethodPost, answerPath, meTok, map[string]any{
		"choice": 0,
		"note":   "同意推送",
	})
	if code != http.StatusOK {
		t.Fatalf("human answer card failed: %d %s", code, body)
	}

	// Bot receives real-time WS delivery with a2ui.card_answered and is_mentioned=false.
	deadline := time.Now().Add(3 * time.Second)
	var received bool
	for time.Now().Before(deadline) {
		raw, err := botWS.ReadText(time.Until(deadline))
		if err != nil {
			t.Fatalf("read bot ws frame: %v", err)
		}
		var env struct {
			FrameType string             `json:"frame_type"`
			Payload   domain.BotDelivery `json:"payload"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		if env.FrameType == "delivery" && env.Payload.Event.Kind == domain.EventA2UICardAnswered {
			if env.Payload.IsMentioned {
				t.Fatalf("expected is_mentioned=false on decision_card answer delivery")
			}
			gotCardSeq, _ := env.Payload.Event.Payload["card_seq"].(float64)
			gotChoice, _ := env.Payload.Event.Payload["choice"].(float64)
			if int64(gotCardSeq) != cardSeq || int(gotChoice) != 0 {
				t.Fatalf("unexpected card answer payload: %+v", env.Payload.Event.Payload)
			}
			received = true
			break
		}
	}
	if !received {
		t.Fatalf("bot WS did not receive a2ui.card_answered")
	}

	// Status endpoint now returns answered=true with matching answer.
	code, body = h.doReq(http.MethodGet, statusPath, bot1Resp.BotKey, nil)
	if code != http.StatusOK {
		t.Fatalf("get answered card status failed: %d %s", code, body)
	}
	st = kernel.BotCardStatus{}
	_ = json.Unmarshal(body, &st)
	if !st.Answered || st.Answer == nil || st.Expired {
		t.Fatalf("expected answered=true, got %+v", st)
	}
	if ch, _ := st.Answer.Payload["choice"].(float64); int(ch) != 0 {
		t.Fatalf("expected answer choice=0, got %+v", st.Answer.Payload)
	}

	// Expired card reports expired=true and rejects answers with 400.
	code, body = h.doReq(http.MethodPost, "/v1/bots/"+bot1Resp.Bot.BotID+"/cards", bot1Resp.BotKey, map[string]any{
		"workspace_id":  "ws_default",
		"room_id":       "room_cards",
		"external_ref":  "expired-1",
		"title":         "已过期卡片",
		"text":          "过期测试",
		"options":       []string{"批准", "拒绝"},
		"expires_at_ms": time.Now().Add(-5 * time.Second).UnixMilli(),
	})
	if code != http.StatusCreated {
		t.Fatalf("create expired card failed: %d %s", code, body)
	}
	var expCardResp struct {
		Event domain.RoomEvent `json:"event"`
	}
	_ = json.Unmarshal(body, &expCardResp)
	expSeq := expCardResp.Event.Seq

	expStatusPath := fmt.Sprintf("/v1/bots/%s/cards/%d?room_id=room_cards&workspace_id=ws_default", bot1Resp.Bot.BotID, expSeq)
	code, body = h.doReq(http.MethodGet, expStatusPath, bot1Resp.BotKey, nil)
	if code != http.StatusOK {
		t.Fatalf("get expired card status failed: %d %s", code, body)
	}
	st = kernel.BotCardStatus{}
	_ = json.Unmarshal(body, &st)
	if !st.Expired || st.Answered {
		t.Fatalf("expected expired=true answered=false, got %+v", st)
	}
	if c, b := h.doReq(http.MethodPost, fmt.Sprintf("/v1/rooms/room_cards/cards/%d/answer", expSeq), meTok, map[string]any{"choice": 0}); c != http.StatusBadRequest {
		t.Fatalf("expected 400 for expired card answer, got %d %s", c, b)
	}
}
