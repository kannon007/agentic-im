package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kannon007/agentic-im/server/internal/adapters/memory"
	"github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func forEachDriver(t *testing.T, fn func(t *testing.T, k *Kernel)) {
	t.Helper()
	for _, driver := range []string{"memory", "pebble"} {
		t.Run(driver, func(t *testing.T) {
			var store ports.EventStore
			var err error
			if driver == "memory" {
				store = memory.NewStore()
			} else {
				store, err = pebble.Open(t.TempDir())
				if err != nil {
					t.Fatalf("open pebble: %v", err)
				}
			}
			drivers := &ports.Drivers{
				Store:  store,
				Cache:  memory.NewCache(),
				Broker: memory.NewBroker(),
			}
			k, err := New(drivers, Config{MaxHopCount: 6})
			if err != nil {
				t.Fatalf("new kernel: %v", err)
			}
			t.Cleanup(func() {
				_ = k.Close()
				_ = drivers.Close()
			})
			fn(t, k)
		})
	}
}

func TestBotDeliveryScopeEnforcesMentionOnlyVsAllMessagesWithFlag(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_scope",
			Name:        "作用域测试群",
			Members: []domain.RoomMember{
				{ID: "u_me", Name: "我", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				{ID: "bot_private", Name: "私密助手", Kind: domain.ActorBot, OwnerUserID: "u_alice", DeliveryScope: domain.ScopeMentionOnly},
				{ID: "bot_curator", Name: "整理助手", Kind: domain.ActorBot, OwnerUserID: "u_me", DeliveryScope: domain.ScopeAllMessages},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		// Unmentioned casual chat: only ScopeAllMessages receives it (with IsMentioned=false)
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_scope",
			ActorID:     "u_me",
			ActorKind:   domain.ActorHuman,
			Text:        "出闲置键盘 1350元",
		}); err != nil {
			t.Fatalf("post casual msg: %v", err)
		}

		privRes, err := k.GetBotDeliveries(ctx, "ws_default", "bot_private", "room_scope", 0, 50)
		if err != nil || len(privRes.Deliveries) != 0 {
			t.Fatalf("privacy leak: mention_only bot received unmentioned message: %+v err=%v", privRes, err)
		}
		curRes, err := k.GetBotDeliveries(ctx, "ws_default", "bot_curator", "room_scope", 0, 50)
		if err != nil || len(curRes.Deliveries) != 1 || curRes.Deliveries[0].IsMentioned || !curRes.Deliveries[0].IsOwner {
			t.Fatalf("expected all_messages bot to receive 1 delivery with IsMentioned=false IsOwner=true, got %+v err=%v", curRes, err)
		}
		_, _ = k.AckBot(ctx, "ws_default", "room_scope", "bot_curator", curRes.NextSeq)

		// mention_only Bot cannot call SyncRoom (403 ErrMentionOnlySyncDenied)
		if _, err := k.SyncRoom(ctx, "ws_default", "room_scope", "bot_private", domain.ActorBot, 0); !errors.Is(err, domain.ErrMentionOnlySyncDenied) {
			t.Fatalf("expected ErrMentionOnlySyncDenied, got %v", err)
		}

		// Mentioned message: both bots receive it with IsMentioned=true
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_scope",
			ActorID:     "u_me",
			ActorKind:   domain.ActorHuman,
			Text:        "@bot_private @bot_curator 帮我看下",
		}); err != nil {
			t.Fatalf("post mentioned msg: %v", err)
		}
		privRes2, err := k.GetBotDeliveries(ctx, "ws_default", "bot_private", "room_scope", 0, 50)
		curRes2, err2 := k.GetBotDeliveries(ctx, "ws_default", "bot_curator", "room_scope", -1, 50)
		if err != nil || err2 != nil || len(privRes2.Deliveries) != 1 || !privRes2.Deliveries[0].IsMentioned || privRes2.Deliveries[0].IsOwner || len(curRes2.Deliveries) != 1 || !curRes2.Deliveries[0].IsMentioned {
			t.Fatalf("expected both bots to receive IsMentioned=true, got priv=%+v cur=%+v", privRes2, curRes2)
		}
	})
}

func TestOwnerGatePerBotPolicyAndBlocksDelegatedApproval(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_gate",
			Name:        "产品研发小群",
			Members: []domain.RoomMember{
				{ID: "u_owner", Name: "机主", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_guest", Name: "群友", Kind: domain.ActorHuman},
				{ID: "bot_guarded", Name: "受保护Mac助手", Kind: domain.ActorBot, OwnerUserID: "u_owner", OwnerApprovalRequired: true},
				{ID: "bot_open", Name: "公共翻译Bot", Kind: domain.ActorBot, OwnerUserID: "u_owner", OwnerApprovalRequired: false},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		if err := k.Drivers().Store.SaveDelegation(ctx, domain.UserDelegation{
			UserID:         "u_owner",
			AgentID:        "personal-agent",
			Enabled:        true,
			Scopes:         []string{"read:messages", "reply:allowlist"},
			AllowedRoomIDs: []string{"room_gate"},
		}); err != nil {
			t.Fatalf("SaveDelegation: %v", err)
		}

		// Calling open Bot without OwnerApprovalRequired goes straight to queue
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_gate",
			ActorID:     "u_guest",
			ActorKind:   domain.ActorHuman,
			Text:        "@bot_open 翻译一下",
		}); err != nil {
			t.Fatalf("post to open bot: %v", err)
		}
		if claimed := k.ClaimNextBotTask("bot_open", "u_owner"); claimed == nil {
			t.Fatalf("expected open bot task to be directly claimable")
		}

		// Calling guarded Bot by non-owner MUST be intercepted into pending_owner_approval card
		evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_gate",
			ActorID:     "u_guest",
			ActorKind:   domain.ActorHuman,
			Text:        "@bot_guarded 清理构建缓存",
		})
		if err != nil {
			t.Fatalf("post to guarded bot: %v", err)
		}
		if task := k.ClaimNextBotTask("bot_guarded", "u_owner"); task != nil {
			t.Fatalf("SECURITY VIOLATION: guest bypassed Owner-Gate!")
		}
		if preDelivs, err := k.GetBotDeliveries(ctx, "ws_default", "bot_guarded", "room_gate", 0, 50); err != nil || len(preDelivs.Deliveries) != 0 {
			t.Fatalf("SECURITY VIOLATION: Owner-Gate leaked BotDelivery before approval: %+v err=%v", preDelivs, err)
		}
		var gateCardSeq int64
		for _, ev := range evs {
			if ev.Kind == domain.EventA2UICardCreated && ev.OwnerGate == domain.GatePendingApproval {
				gateCardSeq = ev.Seq
			}
		}
		if gateCardSeq == 0 {
			t.Fatalf("expected Owner-Gate card to be created")
		}

		// Delegated personal agent CANNOT approve Owner-Gate card (Human-Only boundary!)
		if _, _, err := k.AnswerCard(ctx, AnswerCardInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_gate",
			CardSeq:     gateCardSeq,
			ActorID:     "u_owner",
			Choice:      0,
			ViaAgentID:  "personal-agent",
		}); !errors.Is(err, domain.ErrHumanOnlyAction) {
			t.Fatalf("expected ErrHumanOnlyAction for delegated approval, got %v", err)
		}

		// Guest CANNOT approve
		if _, _, err := k.AnswerCard(ctx, AnswerCardInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_gate",
			CardSeq:     gateCardSeq,
			ActorID:     "u_guest",
			Choice:      0,
		}); !errors.Is(err, domain.ErrForbiddenNotOwner) {
			t.Fatalf("expected ErrForbiddenNotOwner for guest approval, got %v", err)
		}

		// Real human owner approves -> task enters queue AND BotDelivery is released
		if _, _, err := k.AnswerCard(ctx, AnswerCardInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_gate",
			CardSeq:     gateCardSeq,
			ActorID:     "u_owner",
			Choice:      0,
		}); err != nil {
			t.Fatalf("owner approval failed: %v", err)
		}
		if claimed := k.ClaimNextBotTask("bot_guarded", "u_owner"); claimed == nil {
			t.Fatalf("expected approved task in queue")
		}
		postDelivs, err := k.GetBotDeliveries(ctx, "ws_default", "bot_guarded", "room_gate", 0, 50)
		if err != nil || len(postDelivs.Deliveries) != 1 || !postDelivs.Deliveries[0].IsMentioned || postDelivs.Deliveries[0].Event.OwnerGate != domain.GateOwnerApproved {
			t.Fatalf("expected 1 approved BotDelivery after owner approval, got %+v err=%v", postDelivs, err)
		}
	})
}

func TestExternalBotAuthorizedAppWriteRBACCASAndUndo(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_market",
			Name:        "周末闲置与露营群",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "群主", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_seller", Name: "卖家", Kind: domain.ActorHuman},
				{ID: "u_troll", Name: "路人", Kind: domain.ActorHuman},
				{ID: "bot_writer", Name: "整理Bot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapWriteOnly},
				{ID: "bot_rogue", Name: "未授权Bot", Kind: domain.ActorBot, OwnerUserID: "u_troll", AppCapability: domain.AppCapWriteOnly},
			},
		})
		_, err := k.InstallApp(ctx, "ws_default", "room_market", "u_admin", domain.ActorHuman, domain.AppSpec{
			AppID:                "secondhand-board",
			Name:                 "闲置清单",
			Version:              1,
			EntityName:           "Listing",
			AuthorizedWriterBots: []string{"bot_writer"},
			Fields:               []domain.AppField{{Key: "title", Label: "物品", Type: "string"}},
			FSM: domain.AppFSM{
				Initial: "在售",
				States:  []string{"在售", "已出"},
				Transitions: []domain.AppTransition{
					{From: "在售", To: "已出", AllowedActors: []string{"creator", "room_admin"}},
				},
			},
			Surface: domain.AppSurface{Layout: "list", GroupByField: "status", PrimaryTitleField: "title"},
		})
		if err != nil {
			t.Fatalf("InstallApp: %v", err)
		}

		// Non-admin cannot install app
		if _, err := k.InstallApp(ctx, "ws_default", "room_market", "u_troll", domain.ActorHuman, domain.AppSpec{
			AppID: "rogue-app", Name: "Rogue", Version: 1,
		}); !errors.Is(err, domain.ErrNonAdminAppCreate) {
			t.Fatalf("expected ErrNonAdminAppCreate, got %v", err)
		}

		// Unauthorized bot cannot write to the app
		if _, err := k.UpsertAppEntityByBot(ctx, "ws_default", "room_market", "secondhand-board", "bot_rogue", domain.AppEntity{
			EntityID:  "item-x",
			CreatorID: "u_troll",
			Fields:    map[string]any{"title": "假商品"},
		}, "spam"); !errors.Is(err, domain.ErrUnauthorizedBotWriter) {
			t.Fatalf("expected ErrUnauthorizedBotWriter, got %v", err)
		}

		// Authorized bot writes entity + micro-capsule
		ev, err := k.UpsertAppEntityByBot(ctx, "ws_default", "room_market", "secondhand-board", "bot_writer", domain.AppEntity{
			EntityID:    "item-1",
			CreatorID:   "u_seller",
			CreatorName: "卖家",
			Status:      "在售",
			Fields:      map[string]any{"title": "HHKB 键盘", "price_cny": "¥1350"},
			SourceSeq:   1,
		}, "✨ 已收录到「闲置清单」· ¥1350")
		if err != nil {
			t.Fatalf("authorized bot write failed: %v", err)
		}
		if ev.MicroCapsule == nil || ev.MicroCapsule.AppID != "secondhand-board" {
			t.Fatalf("expected micro_capsule on patched event, got %+v", ev)
		}

		// CAS version conflict check
		wrongVer := 99
		if _, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID:     "ws_default",
			RoomID:          "room_market",
			AppID:           "secondhand-board",
			ActorID:         "bot_writer",
			ActorKind:       domain.ActorBot,
			ExpectedVersion: &wrongVer,
			Entity: domain.AppEntity{
				EntityID: "item-1",
				Status:   "在售",
				Fields:   map[string]any{"title": "conflict"},
			},
		}); !errors.Is(err, domain.ErrVersionConflict) {
			t.Fatalf("expected ErrVersionConflict, got %v", err)
		}

		// Troll cannot mark seller's item sold
		if _, err := k.TransitionEntity(ctx, "ws_default", "room_market", "secondhand-board", "item-1", "已出", "u_troll", nil); !errors.Is(err, domain.ErrForbiddenTransition) {
			t.Fatalf("expected ErrForbiddenTransition for troll, got %v", err)
		}

		// Seller marks sold, then 1-click Undo restores 在售
		if _, err := k.TransitionEntity(ctx, "ws_default", "room_market", "secondhand-board", "item-1", "已出", "u_seller", nil); err != nil {
			t.Fatalf("seller transition failed: %v", err)
		}
		if _, err := k.UndoLastAppPatch(ctx, "ws_default", "room_market", "secondhand-board", "u_seller"); err != nil {
			t.Fatalf("undo failed: %v", err)
		}
		syncResp, _ := k.SyncRoom(ctx, "ws_default", "room_market", "u_admin", domain.ActorHuman, 0)
		if syncResp.Room.AppEntities["secondhand-board"][0].Status != "在售" {
			t.Fatalf("expected undo to restore 在售, got %s", syncResp.Room.AppEntities["secondhand-board"][0].Status)
		}
	})
}

func TestScopedUserDelegationEnforcesAllowlistAndAttribution(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_allowed",
			Name:        "允许代回群",
			Members:     []domain.RoomMember{{ID: "u_me", Name: "我", Kind: domain.ActorHuman}},
		})
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_private",
			Name:        "禁止代回私密群",
			Members:     []domain.RoomMember{{ID: "u_me", Name: "我", Kind: domain.ActorHuman}},
		})
		_ = k.Drivers().Store.SaveDelegation(ctx, domain.UserDelegation{
			UserID:         "u_me",
			AgentID:        "my-openclaw",
			Enabled:        true,
			Scopes:         []string{"read:messages", "reply:allowlist"},
			AllowedRoomIDs: []string{"room_allowed"},
		})

		// Allowed room succeeds and stamps ViaAgentID
		evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_allowed",
			ActorID:     "u_me",
			ActorKind:   domain.ActorHuman,
			Text:        "收到，明天对齐",
			ViaAgentID:  "my-openclaw",
		})
		if err != nil {
			t.Fatalf("expected allowlisted delegation reply to succeed, got %v", err)
		}
		if evs[0].ViaAgentID != "my-openclaw" {
			t.Fatalf("expected ViaAgentID=my-openclaw, got %q", evs[0].ViaAgentID)
		}

		// Non-allowlisted private room MUST fail
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_private",
			ActorID:     "u_me",
			ActorKind:   domain.ActorHuman,
			Text:        "未经允许代发",
			ViaAgentID:  "my-openclaw",
		}); !errors.Is(err, domain.ErrDelegationScopeDenied) {
			t.Fatalf("expected ErrDelegationScopeDenied in private room, got %v", err)
		}
	})
}

func TestHopCountCircuitBreakerHaltsInfiniteLoops(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_loop",
			Name:        "防死循环群",
			Members:     []domain.RoomMember{{ID: "bot_a", Name: "BotA", Kind: domain.ActorBot}},
		})
		_, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_loop",
			ActorID:     "bot_a",
			ActorKind:   domain.ActorBot,
			Text:        "ping",
			HopCount:    7,
		})
		if !errors.Is(err, domain.ErrHopLimitExceeded) {
			t.Fatalf("expected ErrHopLimitExceeded, got %v", err)
		}
	})
}

func TestConcurrent50GoroutinesStripedLocksAndRestartRecovery(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	openKernel := func() (*Kernel, *ports.Drivers) {
		s, err := pebble.Open(dir)
		if err != nil {
			t.Fatalf("pebble open: %v", err)
		}
		d := &ports.Drivers{Store: s, Cache: memory.NewCache(), Broker: memory.NewBroker()}
		k, err := New(d, Config{MaxHopCount: 6})
		if err != nil {
			t.Fatalf("kernel new: %v", err)
		}
		return k, d
	}

	k, d := openKernel()
	for r := 0; r < 5; r++ {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      fmt.Sprintf("room_c_%d", r),
			Name:        fmt.Sprintf("Room %d", r),
			Members:     []domain.RoomMember{{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true}},
		})
		if err != nil {
			t.Fatalf("create room %d: %v", r, err)
		}
	}

	const goroutines = 50
	const msgsPerGoroutine = 4
	var wg sync.WaitGroup
	errs := make(chan error, goroutines*msgsPerGoroutine)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(gid int) {
			defer wg.Done()
			roomID := fmt.Sprintf("room_c_%d", gid%5)
			for m := 0; m < msgsPerGoroutine; m++ {
				_, _, err := k.PostChatMessage(ctx, PostMessageInput{
					WorkspaceID: "ws_default",
					RoomID:      roomID,
					ActorID:     "u_me",
					ActorKind:   domain.ActorHuman,
					ClientMsgID: fmt.Sprintf("c-%d-%d", gid, m),
					Text:        fmt.Sprintf("msg %d-%d", gid, m),
				})
				if err != nil {
					errs <- err
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent write error: %v", err)
	}

	_ = k.Close()
	_ = d.Close()

	// Reopen pebble and verify strict contiguous sequences (1..40 per room)
	k2, d2 := openKernel()
	defer func() {
		_ = k2.Close()
		_ = d2.Close()
	}()
	for r := 0; r < 5; r++ {
		resp, err := k2.SyncRoom(ctx, "ws_default", fmt.Sprintf("room_c_%d", r), "u_me", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("sync room %d after restart: %v", r, err)
		}
		if len(resp.Events) != 40 || resp.Room.LastSeq != 40 {
			t.Fatalf("room %d expected 40 contiguous events, got len=%d lastSeq=%d", r, len(resp.Events), resp.Room.LastSeq)
		}
		for i, ev := range resp.Events {
			if ev.Seq != int64(i+1) {
				t.Fatalf("room %d non-contiguous seq at index %d: got %d", r, i, ev.Seq)
			}
		}
	}
}

func TestIdempotencyConcurrent10xRetries(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_idem",
			Name:        "Idem Room",
			Members: []domain.RoomMember{
				{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "bot_1", Name: "Bot1", Kind: domain.ActorBot, OwnerUserID: "u_me", DeliveryScope: domain.ScopeAllMessages},
			},
		})

		const tries = 10
		var wg sync.WaitGroup
		seqs := make(chan int64, tries)
		for i := 0; i < tries; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
					WorkspaceID: "ws_default",
					RoomID:      "room_idem",
					ActorID:     "u_me",
					ActorKind:   domain.ActorHuman,
					ClientMsgID: "same-ulid-123",
					Text:        "hello once",
				})
				if err != nil {
					t.Errorf("PostChatMessage retry error: %v", err)
					return
				}
				seqs <- evs[0].Seq
			}()
		}
		wg.Wait()
		close(seqs)

		for s := range seqs {
			if s != 1 {
				t.Fatalf("expected all 10 retries to return seq=1, got %d", s)
			}
		}
		delivs, err := k.GetBotDeliveries(ctx, "ws_default", "bot_1", "room_idem", 0, 50)
		if err != nil || len(delivs.Deliveries) != 1 {
			t.Fatalf("expected exactly 1 bot delivery, got %+v err=%v", delivs, err)
		}
	})
}

func TestBacklog120MessagesNoticeAndPaginationAndCaps(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_backlog",
			Name:        "Backlog Room",
			Members: []domain.RoomMember{
				{ID: "u_me", Name: "Me", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				{ID: "bot_all", Name: "AllBot", Kind: domain.ActorBot, OwnerUserID: "u_me", DeliveryScope: domain.ScopeAllMessages},
			},
		})

		var seq35, seq98 int64
		for i := 1; i <= 120; i++ {
			txt := fmt.Sprintf("msg %d", i)
			if i == 35 || i == 98 {
				txt = fmt.Sprintf("@bot_all check #%d", i)
			}
			evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
				WorkspaceID: "ws_default",
				RoomID:      "room_backlog",
				ActorID:     "u_me",
				ActorKind:   domain.ActorHuman,
				Text:        txt,
			})
			if err != nil {
				t.Fatalf("msg %d: %v", i, err)
			}
			if i == 35 {
				seq35 = evs[0].Seq
			}
			if i == 98 {
				seq98 = evs[0].Seq
			}
		}

		frames, err := k.ComputeBotReconnectFrames(ctx, "ws_default", "bot_all")
		if err != nil || len(frames) != 1 {
			t.Fatalf("expected 1 backlog_notice frame, got %d err=%v", len(frames), err)
		}
		if frames[0]["frame_type"] != "backlog_notice" {
			t.Fatalf("expected frame_type=backlog_notice, got %v", frames[0]["frame_type"])
		}
		notice := frames[0]["payload"].(domain.BacklogNotice)
		if notice.TotalMissed != 120 || len(notice.MentionedSeqs) != 2 || notice.MentionedSeqs[0] != seq35 || notice.MentionedSeqs[1] != seq98 {
			t.Fatalf("backlog_notice mismatch (expected [%d,%d]): %+v", seq35, seq98, notice)
		}

		// Paginate all 120 deliveries (50 + 50 + 20)
		var total int
		var cursor int64
		for {
			page, err := k.GetBotDeliveries(ctx, "ws_default", "bot_all", "room_backlog", cursor, 50)
			if err != nil {
				t.Fatalf("GetBotDeliveries cursor=%d: %v", cursor, err)
			}
			total += len(page.Deliveries)
			cursor = page.NextSeq
			if !page.HasMore {
				break
			}
		}
		if total != 120 {
			t.Fatalf("expected 120 paginated deliveries, got %d", total)
		}

		// Ack up to 120 -> reconnect yields 0 frames
		if _, err := k.AckBot(ctx, "ws_default", "room_backlog", "bot_all", notice.ToSeq); err != nil {
			t.Fatalf("AckBot: %v", err)
		}
		framesAfterAck, err := k.ComputeBotReconnectFrames(ctx, "ws_default", "bot_all")
		if err != nil || len(framesAfterAck) != 0 {
			t.Fatalf("expected 0 frames after ack, got %+v err=%v", framesAfterAck, err)
		}
	})
}

func TestAppGovernanceCooldownUpgradeRollbackAndExternalURL(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, _ = k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_apps",
			Name:        "Apps Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_member", Name: "Member", Kind: domain.ActorHuman},
				{ID: "bot_mgr", Name: "MgrBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapManage},
				{ID: "bot_prop", Name: "PropBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapPropose},
			},
		})

		// Reject dangerous external URLs
		for _, badURL := range []string{"javascript:alert(1)", "data:text/html,<script>", "file:///etc/passwd"} {
			if _, err := k.InstallApp(ctx, "ws_default", "room_apps", "u_admin", domain.ActorHuman, domain.AppSpec{
				AppID:   "bad-ext",
				Name:    "Bad",
				Runtime: domain.AppRuntimeExternalWeb,
				ExternalWeb: &domain.ExternalWebConfig{
					URL:           badURL,
					OriginLabel:   "bad",
					DisplayMode:   "drawer",
					ContextClaims: []string{"room_id"},
				},
			}); !errors.Is(err, domain.ErrInvalidExternalURL) {
				t.Fatalf("expected ErrInvalidExternalURL for %q, got %v", badURL, err)
			}
		}

		// Propose cooldown: 1st succeeds, 2nd within 24h fails
		propSpec := domain.AppSpec{
			AppID:   "prop-app",
			Name:    "投票",
			Version: 1,
			Fields:  []domain.AppField{{Key: "title", Label: "标题", Type: "string"}},
			FSM:     domain.AppFSM{Initial: "open", States: []string{"open", "closed"}},
		}
		cardEv, err := k.ProposeApp(ctx, "ws_default", "room_apps", "bot_prop", domain.ActorBot, propSpec, "")
		if err != nil {
			t.Fatalf("first ProposeApp failed: %v", err)
		}
		if _, err := k.ProposeApp(ctx, "ws_default", "room_apps", "bot_prop", domain.ActorBot, propSpec, ""); !errors.Is(err, domain.ErrProposalCooldown) {
			t.Fatalf("expected ErrProposalCooldown on 2nd proposal, got %v", err)
		}
		// Admin declines proposal -> sets 7d mute
		if _, _, err := k.AnswerCard(ctx, AnswerCardInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_apps",
			CardSeq:     cardEv.Seq,
			ActorID:     "u_admin",
			Choice:      1,
		}); err != nil {
			t.Fatalf("decline proposal card: %v", err)
		}

		// Additive-only upgrade & rollback
		v1 := domain.AppSpec{
			AppID:   "tasks",
			Name:    "Tasks",
			Version: 1,
			Fields:  []domain.AppField{{Key: "title", Label: "Title", Type: "string"}},
			FSM:     domain.AppFSM{Initial: "todo", States: []string{"todo", "done"}},
		}
		if _, err := k.InstallApp(ctx, "ws_default", "room_apps", "u_admin", domain.ActorHuman, v1); err != nil {
			t.Fatalf("install v1: %v", err)
		}
		// Deleting a field MUST fail
		badV2 := v1
		badV2.Version = 2
		badV2.Fields = []domain.AppField{{Key: "priority", Label: "Priority", Type: "string"}}
		if _, _, err := k.UpgradeApp(ctx, "ws_default", "room_apps", "tasks", "bot_mgr", domain.ActorBot, badV2); !errors.Is(err, domain.ErrNonAdditiveUpgrade) {
			t.Fatalf("expected ErrNonAdditiveUpgrade when deleting field, got %v", err)
		}
		// Valid additive upgrade succeeds & rollback restores v1
		goodV2 := v1
		goodV2.Version = 2
		goodV2.Fields = []domain.AppField{
			{Key: "title", Label: "Title", Type: "string"},
			{Key: "priority", Label: "Priority", Type: "string"},
		}
		goodV2.FSM.States = append(append([]string(nil), v1.FSM.States...), "in_progress")
		if _, upgSpec, err := k.UpgradeApp(ctx, "ws_default", "room_apps", "tasks", "bot_mgr", domain.ActorBot, goodV2); err != nil || upgSpec.Version != 2 {
			t.Fatalf("valid upgrade failed: %+v err=%v", upgSpec, err)
		}
		if _, rbSpec, err := k.RollbackApp(ctx, "ws_default", "room_apps", "tasks", "u_admin"); err != nil || rbSpec.Version != 1 || len(rbSpec.Fields) != 1 {
			t.Fatalf("rollback failed: %+v err=%v", rbSpec, err)
		}
	})
}

func TestAppProposalApproveAtomicallyInstallsAndPersistsAcrossReload(t *testing.T) {
	ctx := context.Background()
	customSpec := domain.AppSpec{
		Runtime:    domain.AppRuntimeDeclarative,
		AppID:      "custom-duty-42",
		Name:       "值班排班表",
		EntityName: "值班排班表",
		Version:    1,
		Fields: []domain.AppField{
			{Key: "title", Label: "标题", Type: "string", Required: true},
			{Key: "owner", Label: "负责人", Type: "string"},
			{Key: "status", Label: "状态", Type: "enum", Options: []string{"待确认", "进行中", "已完成"}},
		},
		FSM: domain.AppFSM{
			Initial: "待确认",
			States:  []string{"待确认", "进行中", "已完成"},
			Transitions: []domain.AppTransition{
				{From: "待确认", To: "进行中", AllowedActors: []string{"any_member", "authorized_bot"}},
				{From: "进行中", To: "已完成", AllowedActors: []string{"any_member", "authorized_bot"}},
			},
		},
		AuthorizedWriterBots: []string{"bot_prop"},
		MaintainerBots:       []string{"bot_prop"},
		Surface: domain.AppSurface{
			Layout:            "list",
			GroupByField:      "status",
			PrimaryTitleField: "title",
			BadgeFields:       []string{"owner"},
		},
	}

	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_prop_approve",
			Name:        "Proposal Approve Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_member", Name: "Member", Kind: domain.ActorHuman},
				{ID: "bot_prop", Name: "PropBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapPropose},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		cardEv, err := k.ProposeApp(ctx, "ws_default", "room_prop_approve", "bot_prop", domain.ActorBot, customSpec, "提议安装值班排班表")
		if err != nil {
			t.Fatalf("ProposeApp: %v", err)
		}
		if cardEv.Kind != domain.EventA2UICardCreated || cardEv.Payload["surface_type"] != "app_install_proposal" {
			t.Fatalf("unexpected proposal card event: %+v", cardEv)
		}

		// Non-admin member cannot approve
		if _, _, err := k.AnswerCard(ctx, AnswerCardInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_prop_approve",
			CardSeq:     cardEv.Seq,
			ActorID:     "u_member",
			Choice:      0,
		}); !errors.Is(err, domain.ErrForbiddenResponder) && !errors.Is(err, domain.ErrNotRoomAdmin) {
			t.Fatalf("expected non-admin approval error, got %v", err)
		}

		// Admin approves choice 0 -> atomically emits a2ui.card_answered + app.installed and mounts room.Apps
		ansOut, dedup, err := k.AnswerCard(ctx, AnswerCardInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_prop_approve",
			CardSeq:     cardEv.Seq,
			ActorID:     "u_admin",
			Choice:      0,
		})
		if err != nil || dedup || len(ansOut) != 2 {
			t.Fatalf("expected 2 events (answered + installed), got len=%d dedup=%v err=%v", len(ansOut), dedup, err)
		}
		ansEv, instEv := ansOut[0], ansOut[1]
		if ansEv.Kind != domain.EventA2UICardAnswered || ansEv.Payload["state"] != "decided" || ansEv.Payload["chosen"] != "批准安装" {
			t.Fatalf("unexpected a2ui.card_answered payload: %+v", ansEv.Payload)
		}
		if cs, ok := toInt64(ansEv.Payload["card_seq"]); !ok || cs != cardEv.Seq {
			t.Fatalf("expected card_seq=%d, got %+v", cardEv.Seq, ansEv.Payload["card_seq"])
		}
		if instEv.Kind != domain.EventAppInstalled || instEv.Payload["app_id"] != customSpec.AppID {
			t.Fatalf("unexpected app.installed event: %+v", instEv)
		}

		syncResp, err := k.SyncRoom(ctx, "ws_default", "room_prop_approve", "u_admin", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("SyncRoom: %v", err)
		}
		mounted, ok := syncResp.Room.Apps[customSpec.AppID]
		if !ok || mounted.Name != customSpec.Name || len(mounted.Fields) != 3 || len(mounted.FSM.Transitions) != 2 {
			t.Fatalf("expected full custom spec mounted in room.Apps, got ok=%v spec=%+v", ok, mounted)
		}
	})

	// Explicit Pebble reopen persistence check for app_install_proposal + CreateExternalBotCard
	dir := t.TempDir()
	s1, err := pebble.Open(dir)
	if err != nil {
		t.Fatalf("pebble.Open 1: %v", err)
	}
	d1 := &ports.Drivers{Store: s1, Cache: memory.NewCache(), Broker: memory.NewBroker()}
	k1, err := New(d1, Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("New kernel 1: %v", err)
	}
	_, _ = k1.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_pebble_reload",
		Name:        "Pebble Reload Room",
		Members: []domain.RoomMember{
			{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "bot_prop", Name: "PropBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapPropose},
		},
	})
	propCard, err := k1.ProposeApp(ctx, "ws_default", "room_pebble_reload", "bot_prop", domain.ActorBot, customSpec, "")
	if err != nil {
		t.Fatalf("ProposeApp pebble: %v", err)
	}
	if _, _, err := k1.AnswerCard(ctx, AnswerCardInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_pebble_reload",
		CardSeq:     propCard.Seq,
		ActorID:     "u_admin",
		Choice:      0,
	}); err != nil {
		t.Fatalf("AnswerCard proposal pebble: %v", err)
	}
	askCard, err := k1.CreateExternalBotCard(ctx, CreateCardInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_pebble_reload",
		BotID:       "bot_prop",
		Title:       "部署确认",
		Text:        "确认执行部署？",
		Options:     []string{"确认执行", "暂不处理"},
		Recommend:   0,
	})
	if err != nil {
		t.Fatalf("CreateExternalBotCard pebble: %v", err)
	}
	if _, _, err := k1.AnswerCard(ctx, AnswerCardInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_pebble_reload",
		CardSeq:     askCard.Seq,
		ActorID:     "u_admin",
		Choice:      0,
	}); err != nil {
		t.Fatalf("AnswerCard askCard pebble: %v", err)
	}
	_ = k1.Close()
	_ = d1.Close()

	s2, err := pebble.Open(dir)
	if err != nil {
		t.Fatalf("pebble.Open 2: %v", err)
	}
	d2 := &ports.Drivers{Store: s2, Cache: memory.NewCache(), Broker: memory.NewBroker()}
	defer d2.Close()
	k2, err := New(d2, Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("New kernel 2: %v", err)
	}
	defer k2.Close()

	reloaded, err := k2.SyncRoom(ctx, "ws_default", "room_pebble_reload", "u_admin", domain.ActorHuman, 0)
	if err != nil {
		t.Fatalf("SyncRoom after Pebble reopen: %v", err)
	}
	if _, ok := reloaded.Room.Apps[customSpec.AppID]; !ok {
		t.Fatalf("expected %s to persist in Pebble Room.Apps across reopen", customSpec.AppID)
	}
	answeredSeqs := map[int64]bool{}
	var hasAppInstalled bool
	for _, ev := range reloaded.Events {
		if ev.Kind == domain.EventA2UICardAnswered {
			if cs, ok := toInt64(ev.Payload["card_seq"]); ok && ev.Payload["state"] == "decided" {
				answeredSeqs[cs] = true
			}
		}
		if ev.Kind == domain.EventAppInstalled && ev.Payload["app_id"] == customSpec.AppID {
			hasAppInstalled = true
		}
	}
	if !answeredSeqs[propCard.Seq] || !answeredSeqs[askCard.Seq] || !hasAppInstalled {
		t.Fatalf("missing persisted card answers or app.installed after Pebble reopen: answered=%+v installed=%v", answeredSeqs, hasAppInstalled)
	}
}

func TestRecallAndEditPermissionsWindowIdempotencyAndSilentUnread(t *testing.T) {
	ctx := context.Background()
	if IsVisibleEventKind(domain.EventChatRecalled) || IsVisibleEventKind(domain.EventChatEdited) {
		t.Fatalf("recall and edit events must be silent (IsVisibleEventKind == false)")
	}

	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			Name:        "Recall & Edit",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman},
				{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		if err := k.drivers.Store.SaveDelegation(ctx, domain.UserDelegation{
			UserID:         "u_admin",
			AgentID:        "agent_admin",
			Enabled:        true,
			Scopes:         []string{"read:messages", "reply:allowlist"},
			AllowedRoomIDs: []string{"room_re"},
		}); err != nil {
			t.Fatalf("SaveDelegation: %v", err)
		}

		// Alice posts msg 1 with media/file_card/micro_capsule and msg 2
		ev1, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			Text:        "secret photo",
			ExtraPayload: map[string]any{
				"media":     map[string]any{"url": "/v1/rooms/room_re/artifacts/a1"},
				"file_card": map[string]any{"name": "secret.pdf"},
			},
		})
		if err != nil {
			t.Fatalf("PostChatMessage 1: %v", err)
		}
		msg1Seq := ev1[0].Seq

		ev2, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			Text:        "alice second msg",
		})
		if err != nil {
			t.Fatalf("PostChatMessage 2: %v", err)
		}
		msg2Seq := ev2[0].Seq

		// Mark Bob read up to msg1Seq -> unread for Bob is 1 (msg2)
		if _, err := k.MarkRoomRead(ctx, "ws_default", "room_re", "u_bob", msg1Seq); err != nil {
			t.Fatalf("MarkRoomRead: %v", err)
		}

		// Bob (non-author, non-admin) cannot recall msg1
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg1Seq,
			ActorID:     "u_bob",
			ActorKind:   domain.ActorHuman,
		}); !errors.Is(err, domain.ErrForbiddenRecall) {
			t.Fatalf("expected ErrForbiddenRecall for non-author non-admin, got %v", err)
		}

		// Outsider cannot recall
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg1Seq,
			ActorID:     "u_outsider",
			ActorKind:   domain.ActorHuman,
		}); !errors.Is(err, domain.ErrNotRoomMember) {
			t.Fatalf("expected ErrNotRoomMember, got %v", err)
		}

		// Alice recalls msg1 within window + idempotency
		recEv, dedup, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg1Seq,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			ClientMsgID: "rec-1",
		})
		if err != nil || dedup || recEv.Kind != domain.EventChatRecalled {
			t.Fatalf("RecallMessage failed: ev=%+v dedup=%v err=%v", recEv, dedup, err)
		}
		recDup, dedup2, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg1Seq,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			ClientMsgID: "rec-1",
		})
		if err != nil || !dedup2 || recDup.Seq != recEv.Seq {
			t.Fatalf("expected idempotent recall hit seq=%d, got ev=%+v dedup=%v err=%v", recEv.Seq, recDup, dedup2, err)
		}
		// Second recall with different ClientMsgID -> ErrAlreadyRecalled
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg1Seq,
			ActorID:     "u_admin",
			ActorKind:   domain.ActorHuman,
			ClientMsgID: "rec-2",
		}); !errors.Is(err, domain.ErrAlreadyRecalled) {
			t.Fatalf("expected ErrAlreadyRecalled, got %v", err)
		}

		// Edit after recall -> ErrAlreadyRecalled
		if _, _, err := k.EditMessage(ctx, EditMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg1Seq,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			Text:        "cannot edit recalled",
		}); !errors.Is(err, domain.ErrAlreadyRecalled) {
			t.Fatalf("expected ErrAlreadyRecalled on edit after recall, got %v", err)
		}

		// Non-author edit -> ErrForbiddenEdit
		if _, _, err := k.EditMessage(ctx, EditMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg2Seq,
			ActorID:     "u_bob",
			ActorKind:   domain.ActorHuman,
			Text:        "bob hijack",
		}); !errors.Is(err, domain.ErrForbiddenEdit) {
			t.Fatalf("expected ErrForbiddenEdit, got %v", err)
		}

		// Author edit succeeds
		editEv, _, err := k.EditMessage(ctx, EditMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   msg2Seq,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			Text:        "alice edited msg",
		})
		if err != nil || editEv.Kind != domain.EventChatEdited {
			t.Fatalf("EditMessage failed: ev=%+v err=%v", editEv, err)
		}

		// Verify Bob's unread count is still 1 (msg2 only), unchanged by silent recall (seq 3) & edit (seq 4)
		meSync1, err := k.MeSync(ctx, "ws_default", "u_bob", 0, 100)
		if err != nil || len(meSync1.Rooms) != 1 || meSync1.Rooms[0].UnreadCount != 1 || meSync1.Rooms[0].Room.LastVisibleSeq != msg2Seq {
			t.Fatalf("expected Bob unread=1 LastVisibleSeq=%d after silent recall/edit, got %+v err=%v", msg2Seq, meSync1.Rooms, err)
		}

		// Old message past RecallWindow: author gets ErrRecallWindowExpired, admin human succeeds, delegated admin gets ErrHumanOnlyAction
		oldEv, _, err := k.drivers.Store.AppendEvent(ctx, domain.RoomEvent{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			Kind:        domain.EventChatMessage,
			ActorID:     "u_alice",
			ActorName:   "Alice",
			ActorKind:   domain.ActorHuman,
			OwnerGate:   domain.GateNotApplicable,
			CreatedAtMs: time.Now().Add(-5 * time.Minute).UnixMilli(),
			Payload:     map[string]any{"text": "old message"},
		}, true)
		if err != nil {
			t.Fatalf("append old event: %v", err)
		}
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   oldEv.Seq,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
		}); !errors.Is(err, domain.ErrRecallWindowExpired) {
			t.Fatalf("expected ErrRecallWindowExpired for author past 2m, got %v", err)
		}
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   oldEv.Seq,
			ActorID:     "u_admin",
			ActorKind:   domain.ActorHuman,
			ViaAgentID:  "agent_admin",
		}); !errors.Is(err, domain.ErrHumanOnlyAction) {
			t.Fatalf("expected ErrHumanOnlyAction for delegated cross-actor recall, got %v", err)
		}
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_re",
			TargetSeq:   oldEv.Seq,
			ActorID:     "u_admin",
			ActorKind:   domain.ActorHuman,
		}); err != nil {
			t.Fatalf("expected admin recall past window to succeed, got %v", err)
		}

		// Verify Bob's unread count only reflects visible events up to oldEv.Seq (unchanged by admin recall at seq 6)
		meSync, err := k.MeSync(ctx, "ws_default", "u_bob", 0, 100)
		expectedUnread := oldEv.Seq - msg1Seq
		if err != nil || len(meSync.Rooms) != 1 || meSync.Rooms[0].UnreadCount != expectedUnread || meSync.Rooms[0].Room.LastVisibleSeq != oldEv.Seq {
			t.Fatalf("expected Bob unread=%d LastVisibleSeq=%d (silent recall unchanged), got %+v err=%v", expectedUnread, oldEv.Seq, meSync.Rooms, err)
		}

		// Verify SyncRoom applies redactions and edit hydration
		syncResp, err := k.SyncRoom(ctx, "ws_default", "room_re", "u_bob", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("SyncRoom: %v", err)
		}
		bySeq := make(map[int64]domain.RoomEvent)
		for _, ev := range syncResp.Events {
			bySeq[ev.Seq] = ev
		}
		m1 := bySeq[msg1Seq]
		if m1.Payload["text"] != "" || m1.Payload["media"] != nil || m1.Payload["file_card"] != nil || m1.MicroCapsule != nil || m1.Payload["recalled"] != true || m1.Payload["recalled_by_name"] != "Alice" {
			t.Fatalf("expected msg1 redacted, got %+v", m1)
		}
		m2 := bySeq[msg2Seq]
		if m2.Payload["text"] != "alice edited msg" || m2.Payload["edited"] != true {
			t.Fatalf("expected msg2 hydrated with edit, got %+v", m2)
		}
	})
}

func TestReversePaginationAndSearchIsolation(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		if _, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_a",
			Name:        "Room A",
			Members: []domain.RoomMember{
				{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman},
			},
		}); err != nil {
			t.Fatalf("CreateRoom A: %v", err)
		}
		if _, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_b",
			Name:        "Room B Private",
			Members: []domain.RoomMember{
				{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman, IsAdmin: true},
			},
		}); err != nil {
			t.Fatalf("CreateRoom B: %v", err)
		}

		// Populate 125 events in room_a
		for i := 1; i <= 125; i++ {
			actor := "u_alice"
			if i%2 == 0 {
				actor = "u_bob"
			}
			if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
				WorkspaceID: "ws_default",
				RoomID:      "room_a",
				ActorID:     actor,
				ActorKind:   domain.ActorHuman,
				Text:        fmt.Sprintf("alpha message %03d", i),
			}); err != nil {
				t.Fatalf("PostChatMessage %d: %v", i, err)
			}
		}
		// Recall seq 10 (bob) and edit seq 11 (alice) AFTER seq 125
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_a",
			TargetSeq:   10,
			ActorID:     "u_bob",
			ActorKind:   domain.ActorHuman,
		}); err != nil {
			t.Fatalf("RecallMessage 10: %v", err)
		}
		if _, _, err := k.EditMessage(ctx, EditMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_a",
			TargetSeq:   11,
			ActorID:     "u_alice",
			ActorKind:   domain.ActorHuman,
			Text:        "beta updated marker 011",
		}); err != nil {
			t.Fatalf("EditMessage 11: %v", err)
		}
		// Bob posts secret in room_b
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_b",
			ActorID:     "u_bob",
			ActorKind:   domain.ActorHuman,
			Text:        "topsecret room_b beta",
		}); err != nil {
			t.Fatalf("PostChatMessage room_b: %v", err)
		}

		// Reverse paginate all 127 events in room_a in pages of 50
		p1, err := k.SyncRoomPage(ctx, "ws_default", "room_a", "u_alice", domain.ActorHuman, 0, 0, 50)
		if err != nil || !p1.HasMore || len(p1.Events) != 50 || p1.OldestSeq != 78 || p1.Events[49].Seq != 127 {
			t.Fatalf("p1 mismatch: hasMore=%v len=%d oldest=%d err=%v", p1.HasMore, len(p1.Events), p1.OldestSeq, err)
		}
		p2, err := k.SyncRoomPage(ctx, "ws_default", "room_a", "u_alice", domain.ActorHuman, 0, p1.OldestSeq, 50)
		if err != nil || !p2.HasMore || len(p2.Events) != 50 || p2.OldestSeq != 28 || p2.Events[49].Seq != 77 {
			t.Fatalf("p2 mismatch: hasMore=%v len=%d oldest=%d err=%v", p2.HasMore, len(p2.Events), p2.OldestSeq, err)
		}
		p3, err := k.SyncRoomPage(ctx, "ws_default", "room_a", "u_alice", domain.ActorHuman, 0, p2.OldestSeq, 50)
		if err != nil || p3.HasMore || len(p3.Events) != 27 || p3.OldestSeq != 1 || p3.Events[26].Seq != 27 {
			t.Fatalf("p3 mismatch: hasMore=%v len=%d oldest=%d err=%v", p3.HasMore, len(p3.Events), p3.OldestSeq, err)
		}
		// Verify seq 10 redacted and seq 11 hydrated in oldest page p3
		if p3.Events[9].Seq != 10 || p3.Events[9].Payload["text"] != "" || p3.Events[9].Payload["recalled"] != true {
			t.Fatalf("expected seq 10 redacted in oldest page, got %+v", p3.Events[9])
		}
		if p3.Events[10].Seq != 11 || p3.Events[10].Payload["text"] != "beta updated marker 011" || p3.Events[10].Payload["edited"] != true {
			t.Fatalf("expected seq 11 edited in oldest page, got %+v", p3.Events[10])
		}

		// Search isolation: Alice searching room_b -> ErrNotRoomMember
		if _, err := k.SearchMessages(ctx, SearchMessagesInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_b",
			RequesterID: "u_alice",
			Query:       "topsecret",
		}); !errors.Is(err, domain.ErrNotRoomMember) {
			t.Fatalf("expected ErrNotRoomMember for Alice searching room_b, got %v", err)
		}

		// Alice global search for "topsecret" -> 0 results
		secRes, err := k.SearchMessages(ctx, SearchMessagesInput{
			WorkspaceID: "ws_default",
			RequesterID: "u_alice",
			Query:       "topsecret",
		})
		if err != nil || len(secRes) != 0 {
			t.Fatalf("expected 0 results for Alice searching room_b secret, got %+v err=%v", secRes, err)
		}

		// Alice global search for "beta" -> finds edited seq 11 in room_a, NOT room_b
		betaRes, err := k.SearchMessages(ctx, SearchMessagesInput{
			WorkspaceID: "ws_default",
			RequesterID: "u_alice",
			Query:       "beta",
		})
		if err != nil || len(betaRes) != 1 || betaRes[0].RoomID != "room_a" || betaRes[0].Seq != 11 || !betaRes[0].Edited {
			t.Fatalf("expected only room_a seq 11 for beta, got %+v err=%v", betaRes, err)
		}

		// Recalled seq 10 ("alpha message 010") must NOT appear in search
		recSearch, err := k.SearchMessages(ctx, SearchMessagesInput{
			WorkspaceID: "ws_default",
			RequesterID: "u_alice",
			Query:       "alpha message 010",
		})
		if err != nil || len(recSearch) != 0 {
			t.Fatalf("recalled message leaked in search: %+v err=%v", recSearch, err)
		}

		// Old unedited text of seq 11 ("alpha message 011") must NOT match either
		oldEditSearch, err := k.SearchMessages(ctx, SearchMessagesInput{
			WorkspaceID: "ws_default",
			RequesterID: "u_alice",
			Query:       "alpha message 011",
		})
		if err != nil || len(oldEditSearch) != 0 {
			t.Fatalf("old pre-edit text should not match: %+v err=%v", oldEditSearch, err)
		}
	})
}

func TestUndoStackBoundedPerRoom(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		const (
			wsID   = "ws_default"
			roomID = "room_undo_cap"
			appID  = "stock-board"
			total  = maxUndoStackPerRoom + 25 // 75 upserts
		)
		if _, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: wsID,
			RoomID:      roomID,
			Name:        "Undo Cap Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "bot_ticker", Name: "TickerBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapWriteOnly},
			},
		}); err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		if _, err := k.InstallApp(ctx, wsID, roomID, "u_admin", domain.ActorHuman, domain.AppSpec{
			AppID:                appID,
			Name:                 "Stock Gains",
			Version:              1,
			EntityName:           "Ticker",
			AuthorizedWriterBots: []string{"bot_ticker"},
			Fields:               []domain.AppField{{Key: "tick", Label: "Tick", Type: "string"}},
			Surface:              domain.AppSurface{Layout: "list", PrimaryTitleField: "tick"},
		}); err != nil {
			t.Fatalf("InstallApp: %v", err)
		}

		for i := 1; i <= total; i++ {
			if _, err := k.UpsertAppEntityByBot(ctx, wsID, roomID, appID, "bot_ticker", domain.AppEntity{
				EntityID:  "AAPL",
				CreatorID: "bot_ticker",
				Fields:    map[string]any{"tick": fmt.Sprintf("tick-%d", i)},
			}, fmt.Sprintf("tick %d", i)); err != nil {
				t.Fatalf("upsert %d: %v", i, err)
			}
		}

		rk := roomKey(wsID, roomID)
		k.undoMu.Lock()
		gotLen := len(k.undoStacks[rk])
		k.undoMu.Unlock()
		if gotLen != maxUndoStackPerRoom {
			t.Fatalf("expected undo stack capped at %d, got %d", maxUndoStackPerRoom, gotLen)
		}

		// Undo once and verify it restores the previous upsert (tick-74)
		if _, err := k.UndoLastAppPatch(ctx, wsID, roomID, appID, "u_admin"); err != nil {
			t.Fatalf("first UndoLastAppPatch: %v", err)
		}
		syncResp, err := k.SyncRoom(ctx, wsID, roomID, "u_admin", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("SyncRoom: %v", err)
		}
		ents := syncResp.Room.AppEntities[appID]
		if len(ents) != 1 || ents[0].Fields["tick"] != fmt.Sprintf("tick-%d", total-1) {
			t.Fatalf("expected restored tick-%d, got %+v", total-1, ents)
		}

		// Drain the remaining 49 retained undo entries
		for i := 1; i < maxUndoStackPerRoom; i++ {
			if _, err := k.UndoLastAppPatch(ctx, wsID, roomID, appID, "u_admin"); err != nil {
				t.Fatalf("undo #%d failed: %v", i+1, err)
			}
		}
		// One more undo must report ErrNothingToUndo
		if _, err := k.UndoLastAppPatch(ctx, wsID, roomID, appID, "u_admin"); !errors.Is(err, domain.ErrNothingToUndo) {
			t.Fatalf("expected ErrNothingToUndo after draining capped stack, got %v", err)
		}
	})
}

func TestStateOnlyEntityRefreshDoesNotPolluteEventLog(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		const (
			wsID      = "ws_default"
			roomID    = "room_state_only"
			appID     = "stock-board"
			refreshes = 50
		)
		if _, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: wsID,
			RoomID:      roomID,
			Name:        "State-Only Refresh Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "bot_ticker", Name: "TickerBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapWriteOnly},
			},
		}); err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		if _, err := k.InstallApp(ctx, wsID, roomID, "u_admin", domain.ActorHuman, domain.AppSpec{
			AppID:                appID,
			Name:                 "Stock Gains",
			Version:              1,
			EntityName:           "Ticker",
			AuthorizedWriterBots: []string{"bot_ticker"},
			Fields: []domain.AppField{
				{Key: "title", Label: "Symbol", Type: "string"},
				{Key: "price", Label: "Price", Type: "string"},
			},
			FSM:     domain.AppFSM{Initial: "active", States: []string{"active", "archived"}},
			Surface: domain.AppSurface{Layout: "list", PrimaryTitleField: "title"},
		}); err != nil {
			t.Fatalf("InstallApp: %v", err)
		}

		// Subscribe to broker to capture real-time Seq=0 state_only events.
		stateOnlyCh := make(chan domain.RoomEvent, refreshes+10)
		unsub, err := k.Drivers().Broker.Subscribe(ctx, ports.StreamRoomEvents, "test-state-only", func(_ context.Context, _ string, payload []byte) {
			var ev domain.RoomEvent
			if err := json.Unmarshal(payload, &ev); err != nil {
				return
			}
			if ev.RoomID == roomID && ev.Kind == domain.EventAppStatePatched && ev.Seq == 0 {
				stateOnlyCh <- ev
			}
		})
		if err != nil {
			t.Fatalf("Broker.Subscribe: %v", err)
		}
		defer unsub()

		// Initial entity creation MUST still append a RoomEvent (version 1) and push to undoStacks.
		createEv, err := k.UpsertAppEntityByBot(ctx, wsID, roomID, appID, "bot_ticker", domain.AppEntity{
			EntityID:  "AAPL",
			CreatorID: "bot_ticker",
			Status:    "active",
			Fields:    map[string]any{"title": "AAPL", "price": "100.00"},
		}, "")
		if err != nil {
			t.Fatalf("initial entity create: %v", err)
		}
		if createEv.Seq == 0 {
			t.Fatalf("expected initial entity creation to have Seq > 0, got 0")
		}

		baseSync, err := k.SyncRoom(ctx, wsID, roomID, "u_admin", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("baseline SyncRoom: %v", err)
		}
		baseSeq := baseSync.Room.LastSeq
		baseEventCount := len(baseSync.Events)

		rk := roomKey(wsID, roomID)
		k.undoMu.Lock()
		baseUndoLen := len(k.undoStacks[rk])
		k.undoMu.Unlock()

		// Run 50 silent in-place field refreshes (same entity, same status, empty micro_capsule_text).
		for i := 1; i <= refreshes; i++ {
			ev, ent, dedup, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
				WorkspaceID: wsID,
				RoomID:      roomID,
				AppID:       appID,
				ActorID:     "bot_ticker",
				ActorKind:   domain.ActorBot,
				Entity: domain.AppEntity{
					EntityID: "AAPL",
					Status:   "active",
					Fields:   map[string]any{"title": "AAPL", "price": fmt.Sprintf("%d.00", 100+i)},
				},
			})
			if err != nil {
				t.Fatalf("silent refresh %d: %v", i, err)
			}
			if dedup {
				t.Fatalf("silent refresh %d unexpectedly deduped", i)
			}
			if ev.Seq != 0 || ev.Kind != domain.EventAppStatePatched || ev.Payload["state_only"] != true {
				t.Fatalf("silent refresh %d expected Seq=0 state_only=true EventAppStatePatched, got %+v", i, ev)
			}
			if ent.Version != 1+i {
				t.Fatalf("silent refresh %d expected version=%d, got %d", i, 1+i, ent.Version)
			}
		}

		// Verify room.LastSeq, EventStore event count, and undoStacks are completely unchanged,
		// while AppEntities holds the latest value and version == 51.
		afterSync, err := k.SyncRoom(ctx, wsID, roomID, "u_admin", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("after SyncRoom: %v", err)
		}
		if afterSync.Room.LastSeq != baseSeq {
			t.Fatalf("expected room.LastSeq unchanged (%d), got %d", baseSeq, afterSync.Room.LastSeq)
		}
		if len(afterSync.Events) != baseEventCount {
			t.Fatalf("expected EventStore event count unchanged (%d), got %d", baseEventCount, len(afterSync.Events))
		}
		k.undoMu.Lock()
		afterUndoLen := len(k.undoStacks[rk])
		k.undoMu.Unlock()
		if afterUndoLen != baseUndoLen {
			t.Fatalf("expected undoStacks length unchanged (%d), got %d", baseUndoLen, afterUndoLen)
		}
		ents := afterSync.Room.AppEntities[appID]
		if len(ents) != 1 || ents[0].Version != 51 || ents[0].Fields["price"] != "150.00" {
			t.Fatalf("expected AppEntities updated to version=51 price=150.00, got %+v", ents)
		}

		// Verify broker received all 50 real-time Seq=0 state_only=true events.
		deadline := time.After(3 * time.Second)
		received := 0
		for received < refreshes {
			select {
			case ev := <-stateOnlyCh:
				if ev.Seq != 0 || ev.Kind != domain.EventAppStatePatched || ev.Payload["state_only"] != true {
					t.Fatalf("unexpected broker event: %+v", ev)
				}
				received++
			case <-deadline:
				t.Fatalf("timed out waiting for broker state_only events: received %d/%d", received, refreshes)
			}
		}
	})
}

func TestAppSpecA2UITemplateValidation(t *testing.T) {
	v1 := domain.AppSpec{
		Runtime: domain.AppRuntimeDeclarative,
		AppID:   "watchlist",
		Name:    "Watchlist",
		Version: 1,
		Fields: []domain.AppField{
			{Key: "title", Label: "Title", Type: "string", Required: true},
			{Key: "change_pct", Label: "Change", Type: "string"},
			{Key: "pickers", Label: "Pickers", Type: "array"},
		},
		FSM: domain.AppFSM{Initial: "active", States: []string{"active", "archived"}},
		Surface: domain.AppSurface{
			Layout:            "card_list",
			PrimaryTitleField: "title",
		},
	}
	if err := ValidateAppSpec(&v1); err != nil {
		t.Fatalf("ValidateAppSpec v1 failed: %v", err)
	}

	// Valid A2UI item_template using Expandable + Repeat + Badge + JumpLink.
	validTemplate := map[string]any{
		"type": "Column",
		"gap":  6,
		"children": []any{
			map[string]any{
				"type":    "Row",
				"justify": "space_between",
				"children": []any{
					map[string]any{"type": "Text", "value": "${fields.title}", "weight": "semibold"},
					map[string]any{"type": "Badge", "value": "${fields.change_pct}", "tone_by_sign": "red_up"},
				},
			},
			map[string]any{
				"type":         "Expandable",
				"default_open": false,
				"summary":      map[string]any{"type": "Text", "value": "Pickers", "size": "sm"},
				"content": map[string]any{
					"type":       "Repeat",
					"each":       "fields.pickers",
					"empty_text": "No pickers yet",
					"item": map[string]any{
						"type": "Row",
						"gap":  8,
						"children": []any{
							map[string]any{"type": "Badge", "value": "${item.name}"},
							map[string]any{"type": "JumpLink", "label": "View msg", "seq": "${item.seq}"},
						},
					},
				},
			},
		},
	}

	// Additive upgrade adding surface.item_template succeeds.
	v2 := v1
	v2.Version = 2
	v2.Surface.ItemTemplate = validTemplate
	if err := ValidateAppSpec(&v2); err != nil {
		t.Fatalf("ValidateAppSpec v2 with valid item_template failed: %v", err)
	}
	if err := ValidateAdditiveUpgrade(v1, v2); err != nil {
		t.Fatalf("ValidateAdditiveUpgrade v1->v2 adding item_template failed: %v", err)
	}

	// Additive upgrade updating surface.item_template succeeds.
	v3 := v2
	v3.Version = 3
	v3.Surface.ItemTemplate = map[string]any{
		"type": "Column",
		"children": []any{
			map[string]any{"type": "KeyValue", "label": "Ticker", "value": "${fields.title}"},
			map[string]any{"type": "Divider"},
			map[string]any{"type": "Button", "label": "Archive", "action": "transition:archived"},
		},
	}
	if err := ValidateAppSpec(&v3); err != nil {
		t.Fatalf("ValidateAppSpec v3 updating item_template failed: %v", err)
	}
	if err := ValidateAdditiveUpgrade(v2, v3); err != nil {
		t.Fatalf("ValidateAdditiveUpgrade v2->v3 updating item_template failed: %v", err)
	}

	// Disallowed component types must be rejected.
	for _, disallowed := range []string{"HttpFetch", "Script"} {
		badSpec := v2
		badSpec.Surface.ItemTemplate = map[string]any{
			"type": "Column",
			"children": []any{
				map[string]any{"type": disallowed, "value": "https://evil.example"},
			},
		}
		if err := ValidateAppSpec(&badSpec); err == nil {
			t.Fatalf("expected ValidateAppSpec to reject disallowed component type %q", disallowed)
		}
	}

	// Depth > 8 must be rejected (chain of 9 nested Columns).
	deepNode := map[string]any{"type": "Text", "value": "leaf"}
	for i := 0; i < 8; i++ {
		deepNode = map[string]any{
			"type":     "Column",
			"children": []any{deepNode},
		}
	}
	deepSpec := v2
	deepSpec.Surface.ItemTemplate = deepNode
	if err := ValidateAppSpec(&deepSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject item_template exceeding max depth 8")
	}

	// Node count > 64 must be rejected (root Column + 64 Text children = 65 nodes).
	tooManyChildren := make([]any, 64)
	for i := range tooManyChildren {
		tooManyChildren[i] = map[string]any{"type": "Text", "value": fmt.Sprintf("item-%d", i)}
	}
	wideSpec := v2
	wideSpec.Surface.ItemTemplate = map[string]any{
		"type":     "Column",
		"children": tooManyChildren,
	}
	if err := ValidateAppSpec(&wideSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject item_template exceeding max node count 64")
	}
}

func TestAppSpecExternalLinkAndSortByValidation(t *testing.T) {
	baseSpec := func() domain.AppSpec {
		return domain.AppSpec{
			Runtime: domain.AppRuntimeDeclarative,
			AppID:   "stock-rank",
			Name:    "Stock Rank",
			Version: 1,
			Fields: []domain.AppField{
				{Key: "title", Label: "Title", Type: "string", Required: true},
				{Key: "change_pct", Label: "Change", Type: "number"},
				{Key: "quote_url", Label: "Quote URL", Type: "string"},
			},
			FSM: domain.AppFSM{Initial: "active", States: []string{"active"}},
			Surface: domain.AppSurface{
				Layout:            "card_list",
				PrimaryTitleField: "title",
				SortBy: &domain.AppSortConfig{
					Field: "change_pct",
					Order: "desc",
					Type:  "number",
				},
				ItemTemplate: map[string]any{
					"type": "Column",
					"children": []any{
						map[string]any{
							"type":  "ExternalLink",
							"label": "Open Quote",
							"url":   "https://quote.example.com/aapl",
						},
						map[string]any{
							"type":  "ExternalLink",
							"label": "Dynamic Link",
							"url":   "{{fields.quote_url}}",
						},
					},
				},
			},
		}
	}

	// Valid ExternalLink (static https, http, interpolated https, single {{...}} expression) and valid sort_by must pass.
	spec := baseSpec()
	spec.Surface.ItemTemplate = map[string]any{
		"type": "Column",
		"children": []any{
			map[string]any{"type": "ExternalLink", "label": "HTTPS", "url": "https://quote.example.com/aapl"},
			map[string]any{"type": "ExternalLink", "label": "HTTP", "url": "http://127.0.0.1:8080/live"},
			map[string]any{"type": "ExternalLink", "label": "Interpolated", "url": "https://quote.example.com/{{$.ticker}}"},
			map[string]any{"type": "ExternalLink", "label": "Dynamic", "url": "{{fields.quote_url}}"},
			map[string]any{"type": "ExternalLink", "label": "DynamicSpaced", "url": "{{ $.quote_url }}"},
			map[string]any{"type": "ExternalLink", "label": "Empty", "url": ""},
			map[string]any{
				"type": "Repeat",
				"each": "$.links",
				"template": map[string]any{
					"type":  "ExternalLink",
					"label": "{{item.label}}",
					"url":   "{{item.url}}",
				},
			},
		},
	}
	if err := ValidateAppSpec(&spec); err != nil {
		t.Fatalf("expected valid ExternalLink + Repeat.template + sort_by spec to pass, got %v", err)
	}

	// Default/empty order & type in sort_by must also pass.
	defaultSortSpec := baseSpec()
	defaultSortSpec.Surface.SortBy = &domain.AppSortConfig{Field: "title"}
	if err := ValidateAppSpec(&defaultSortSpec); err != nil {
		t.Fatalf("expected sort_by with default order/type to pass, got %v", err)
	}

	// Dangerous schemes, template-wrapper bypasses, control chars, and non-http(s) URLs must be rejected.
	for _, badURL := range []string{
		"javascript:alert(1)",
		"  JAVASCRIPT:void(0)",
		"data:text/html,<script>alert(1)</script>",
		"file:///etc/passwd",
		"vbscript:msgbox(1)",
		"blob:https://example.com/uuid",
		"{{$.a}}javascript:alert(1){{$.b}}",
		"{{$.a}}{{$.b}}",
		"{{}}",
		"{{   }}",
		"{{javascript:alert(1)}}",
		"{{$.a}}javascript:alert(1)",
		"java\tscript:alert(1)",
		"java\nscript:alert(1)",
		"\x00https://example.com/ok",
		"https://example.com/\r\nX-Test: 1",
		"ftp://example.com/file",
		"mailto:user@example.com",
		"//evil.example.com/path",
		"/relative/path",
		"https:///no-host",
	} {
		badSpec := baseSpec()
		badSpec.Surface.ItemTemplate = map[string]any{
			"type": "Column",
			"children": []any{
				map[string]any{
					"type":  "ExternalLink",
					"label": "Bad Link",
					"url":   badURL,
				},
			},
		}
		if err := ValidateAppSpec(&badSpec); !errors.Is(err, domain.ErrInvalidExternalURL) {
			t.Fatalf("expected ErrInvalidExternalURL for ExternalLink url %q, got %v", badURL, err)
		}

		// Same validation must apply inside Repeat.template and Button.action.url.
		repeatBadSpec := baseSpec()
		repeatBadSpec.Surface.ItemTemplate = map[string]any{
			"type": "Repeat",
			"each": "$.items",
			"template": map[string]any{
				"type":   "Button",
				"label":  "Open",
				"action": map[string]any{"type": "open_url", "url": badURL},
			},
		}
		if err := ValidateAppSpec(&repeatBadSpec); !errors.Is(err, domain.ErrInvalidExternalURL) {
			t.Fatalf("expected ErrInvalidExternalURL for Repeat.template Button action.url %q, got %v", badURL, err)
		}
	}

	// Repeat.template must enforce component allowlist, object type, depth <= 8, and node count <= 64.
	for _, disallowed := range []string{"Script", "HttpFetch"} {
		badRepeatSpec := baseSpec()
		badRepeatSpec.Surface.ItemTemplate = map[string]any{
			"type": "Repeat",
			"each": "$.items",
			"template": map[string]any{
				"type":  disallowed,
				"value": "pwn",
			},
		}
		if err := ValidateAppSpec(&badRepeatSpec); err == nil {
			t.Fatalf("expected ValidateAppSpec to reject disallowed component %q under Repeat.template", disallowed)
		}
	}
	nonObjTemplateSpec := baseSpec()
	nonObjTemplateSpec.Surface.ItemTemplate = map[string]any{
		"type":     "Repeat",
		"each":     "$.items",
		"template": "not-an-object",
	}
	if err := ValidateAppSpec(&nonObjTemplateSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject non-object Repeat.template")
	}

	// Depth > 8 via Repeat.template (root Repeat + 8 nested Repeat.template = depth 9).
	deepRepeat := map[string]any{"type": "Text", "value": "leaf"}
	for i := 0; i < 8; i++ {
		deepRepeat = map[string]any{
			"type":     "Repeat",
			"each":     "$.items",
			"template": deepRepeat,
		}
	}
	deepRepeatSpec := baseSpec()
	deepRepeatSpec.Surface.ItemTemplate = deepRepeat
	if err := ValidateAppSpec(&deepRepeatSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject Repeat.template exceeding max depth 8")
	}

	// Node count > 64 via Repeat.template (Repeat + Column + 63 Text children = 65 nodes).
	tooManyRepeatChildren := make([]any, 63)
	for i := range tooManyRepeatChildren {
		tooManyRepeatChildren[i] = map[string]any{"type": "Text", "value": fmt.Sprintf("n-%d", i)}
	}
	countRepeatSpec := baseSpec()
	countRepeatSpec.Surface.ItemTemplate = map[string]any{
		"type": "Repeat",
		"each": "$.items",
		"template": map[string]any{
			"type":     "Column",
			"children": tooManyRepeatChildren,
		},
	}
	if err := ValidateAppSpec(&countRepeatSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject Repeat.template exceeding max node count 64")
	}

	// Invalid sort_by.order must be rejected.
	badOrderSpec := baseSpec()
	badOrderSpec.Surface.SortBy = &domain.AppSortConfig{
		Field: "change_pct",
		Order: "random",
		Type:  "number",
	}
	if err := ValidateAppSpec(&badOrderSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject invalid sort_by.order")
	}

	// Invalid sort_by.type must be rejected.
	badTypeSpec := baseSpec()
	badTypeSpec.Surface.SortBy = &domain.AppSortConfig{
		Field: "change_pct",
		Order: "asc",
		Type:  "boolean",
	}
	if err := ValidateAppSpec(&badTypeSpec); err == nil {
		t.Fatalf("expected ValidateAppSpec to reject invalid sort_by.type")
	}
}

func TestUpsertEntityAutoGeneratesIDAndDeleteAppEntityRBAC(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_del_ent",
			Name:        "Entity Delete Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_creator", Name: "Creator", Kind: domain.ActorHuman},
				{ID: "u_other", Name: "Other", Kind: domain.ActorHuman},
				{ID: "bot_auth", Name: "AuthBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapWriteOnly},
				{ID: "bot_unauth", Name: "UnauthBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", AppCapability: domain.AppCapWriteOnly},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		// App 1: default RBAC.Delete (empty -> ["creator", "room_admin"])
		defaultSpec := domain.AppSpec{
			Runtime:              domain.AppRuntimeDeclarative,
			AppID:                "app_default_del",
			Name:                 "Default Delete App",
			Version:              1,
			Fields:               []domain.AppField{{Key: "title", Label: "Title", Type: "string"}},
			FSM:                  domain.AppFSM{Initial: "open", States: []string{"open", "done"}},
			AuthorizedWriterBots: []string{"bot_auth"},
		}
		if _, err := k.InstallApp(ctx, "ws_default", "room_del_ent", "u_admin", domain.ActorHuman, defaultSpec); err != nil {
			t.Fatalf("InstallApp default: %v", err)
		}

		// App 2: explicit RBAC.Delete including authorized_bot
		botDelSpec := domain.AppSpec{
			Runtime:              domain.AppRuntimeDeclarative,
			AppID:                "app_bot_del",
			Name:                 "Bot Delete App",
			Version:              1,
			Fields:               []domain.AppField{{Key: "title", Label: "Title", Type: "string"}},
			FSM:                  domain.AppFSM{Initial: "open", States: []string{"open", "done"}},
			RBAC:                 domain.AppRBAC{Delete: []string{"creator", "room_admin", "authorized_bot"}},
			AuthorizedWriterBots: []string{"bot_auth"},
		}
		if _, err := k.InstallApp(ctx, "ws_default", "room_del_ent", "u_admin", domain.ActorHuman, botDelSpec); err != nil {
			t.Fatalf("InstallApp botDel: %v", err)
		}

		// 1. Upsert with empty and whitespace entity_id auto-generates non-empty "ent_..." IDs
		_, ent1, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_del_ent",
			AppID:       "app_default_del",
			ActorID:     "u_creator",
			ActorKind:   domain.ActorHuman,
			Entity:      domain.AppEntity{EntityID: "", Fields: map[string]any{"title": "item-1"}},
		})
		if err != nil {
			t.Fatalf("UpsertAppEntity empty id: %v", err)
		}
		if !strings.HasPrefix(ent1.EntityID, "ent_") || len(ent1.EntityID) < 8 {
			t.Fatalf("expected auto-generated ent_... ID, got %q", ent1.EntityID)
		}

		_, ent2, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_del_ent",
			AppID:       "app_default_del",
			ActorID:     "u_creator",
			ActorKind:   domain.ActorHuman,
			Entity:      domain.AppEntity{EntityID: "   ", Fields: map[string]any{"title": "item-2"}},
		})
		if err != nil {
			t.Fatalf("UpsertAppEntity whitespace id: %v", err)
		}
		if !strings.HasPrefix(ent2.EntityID, "ent_") || ent2.EntityID == ent1.EntityID {
			t.Fatalf("expected unique auto-generated ent_... ID, got %q (ent1=%q)", ent2.EntityID, ent1.EntityID)
		}

		_, entBot, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_del_ent",
			AppID:       "app_bot_del",
			ActorID:     "u_creator",
			ActorKind:   domain.ActorHuman,
			Entity:      domain.AppEntity{EntityID: "", Fields: map[string]any{"title": "bot-deletable"}},
		})
		if err != nil {
			t.Fatalf("UpsertAppEntity botDel: %v", err)
		}

		roomBefore, ok, err := k.GetRoom(ctx, "ws_default", "room_del_ent")
		if err != nil || !ok {
			t.Fatalf("GetRoom before delete: ok=%v err=%v", ok, err)
		}
		seqBefore := roomBefore.LastSeq

		// Subscribe to verify real-time broadcast
		subCh := make(chan domain.RoomEvent, 8)
		unsub, err := k.Drivers().Broker.Subscribe(ctx, ports.StreamRoomEvents, "test-delete-entity", func(_ context.Context, _ string, payload []byte) {
			var ev domain.RoomEvent
			if err := json.Unmarshal(payload, &ev); err == nil && ev.RoomID == "room_del_ent" {
				subCh <- ev
			}
		})
		if err != nil {
			t.Fatalf("Broker.Subscribe: %v", err)
		}
		defer func() { _ = unsub() }()

		// 2. Unauthorized member and unauthorized bot rejected with ErrForbiddenTransition
		if _, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_default_del", ent1.EntityID, "u_other", domain.ActorHuman); !errors.Is(err, domain.ErrForbiddenTransition) {
			t.Fatalf("expected ErrForbiddenTransition for u_other, got %v", err)
		}
		if _, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_default_del", ent1.EntityID, "bot_auth", domain.ActorBot); !errors.Is(err, domain.ErrForbiddenTransition) {
			t.Fatalf("expected ErrForbiddenTransition for bot_auth on default RBAC, got %v", err)
		}
		if _, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_bot_del", entBot.EntityID, "bot_unauth", domain.ActorBot); !errors.Is(err, domain.ErrForbiddenTransition) {
			t.Fatalf("expected ErrForbiddenTransition for bot_unauth, got %v", err)
		}

		// 3. Creator deletes ent1 -> succeeds, Seq=0, deleted=true, state_only=true, room.LastSeq unchanged
		delEv, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_default_del", ent1.EntityID, "u_creator", domain.ActorHuman)
		if err != nil {
			t.Fatalf("DeleteAppEntity by creator: %v", err)
		}
		if delEv.Seq != 0 || delEv.Kind != domain.EventAppStatePatched || delEv.Payload["deleted"] != true || delEv.Payload["state_only"] != true || delEv.Payload["entity_id"] != ent1.EntityID {
			t.Fatalf("unexpected delete event: %+v", delEv)
		}
		deadline := time.After(2 * time.Second)
		gotDeleteBroadcast := false
		for !gotDeleteBroadcast {
			select {
			case bEv := <-subCh:
				if bEv.Seq == 0 && bEv.Kind == domain.EventAppStatePatched && bEv.Payload["entity_id"] == ent1.EntityID {
					if bEv.Payload["deleted"] != true || bEv.Payload["state_only"] != true {
						t.Fatalf("unexpected broadcast delete payload: %+v", bEv)
					}
					gotDeleteBroadcast = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for delete broadcast event")
			}
		}

		// 4. Admin deletes ent2 -> succeeds
		if _, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_default_del", ent2.EntityID, "u_admin", domain.ActorHuman); err != nil {
			t.Fatalf("DeleteAppEntity by admin: %v", err)
		}

		// 5. Authorized bot deletes entBot -> succeeds
		if _, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_bot_del", entBot.EntityID, "bot_auth", domain.ActorBot); err != nil {
			t.Fatalf("DeleteAppEntity by authorized_bot: %v", err)
		}

		// 6. Deleting missing entity returns ErrEntityNotFound
		if _, err := k.DeleteAppEntity(ctx, "ws_default", "room_del_ent", "app_default_del", ent1.EntityID, "u_admin", domain.ActorHuman); !errors.Is(err, domain.ErrEntityNotFound) {
			t.Fatalf("expected ErrEntityNotFound on repeat delete, got %v", err)
		}

		// 7. Verify entities removed and room.LastSeq unchanged
		_, remDefault, err := k.GetAppEntities(ctx, "ws_default", "room_del_ent", "app_default_del", "u_admin")
		if err != nil || len(remDefault) != 0 {
			t.Fatalf("expected 0 remaining default entities, got %d (err=%v)", len(remDefault), err)
		}
		_, remBot, err := k.GetAppEntities(ctx, "ws_default", "room_del_ent", "app_bot_del", "u_admin")
		if err != nil || len(remBot) != 0 {
			t.Fatalf("expected 0 remaining bot entities, got %d (err=%v)", len(remBot), err)
		}
		roomAfter, _, err := k.GetRoom(ctx, "ws_default", "room_del_ent")
		if err != nil {
			t.Fatalf("GetRoom after delete: %v", err)
		}
		if roomAfter.LastSeq != seqBefore {
			t.Fatalf("expected room.LastSeq unchanged (%d), got %d", seqBefore, roomAfter.LastSeq)
		}
	})
}

func TestInlineA2UIMessageLifecycleActionAndPatch(t *testing.T) {
	ctx := context.Background()
	validTemplate := map[string]any{
		"type": "Column",
		"gap":  8,
		"children": []any{
			map[string]any{"type": "Text", "value": "{{data.headline}}", "weight": "semibold"},
			map[string]any{
				"type": "Row",
				"gap":  6,
				"children": []any{
					map[string]any{"type": "Badge", "value": "{{data.status}}"},
					map[string]any{"type": "Progress", "value": "{{data.count}}", "max": 10},
				},
			},
			map[string]any{
				"type":  "Button",
				"label": "Interact",
				"action": map[string]any{
					"type":      "bot_action",
					"action_id": "select_item",
					"payload":   map[string]any{"slot": "primary"},
				},
			},
		},
	}

	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_inline_a2ui",
			Name:        "Inline A2UI Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_member", Name: "Member", Kind: domain.ActorHuman},
				{ID: "bot_author", Name: "AuthorBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", DeliveryScope: domain.ScopeMentionOnly},
				{ID: "bot_other", Name: "OtherBot", Kind: domain.ActorBot, OwnerUserID: "u_member", DeliveryScope: domain.ScopeAllMessages},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		// 1. Disallowed components and dangerous URLs must be rejected on PostChatMessage.
		for _, badComp := range []string{"Script", "HttpFetch"} {
			_, _, err := k.PostChatMessage(ctx, PostMessageInput{
				WorkspaceID: "ws_default",
				RoomID:      "room_inline_a2ui",
				ActorID:     "bot_author",
				ActorKind:   domain.ActorBot,
				A2UI: map[string]any{
					"template": map[string]any{
						"type": "Column",
						"children": []any{
							map[string]any{"type": badComp, "value": "evil"},
						},
					},
					"data": map[string]any{},
				},
			})
			if err == nil {
				t.Fatalf("expected PostChatMessage to reject disallowed component %q", badComp)
			}
		}

		for _, badURL := range []string{"javascript:alert(1)", "data:text/html,hi", "file:///etc/passwd"} {
			_, _, err := k.PostChatMessage(ctx, PostMessageInput{
				WorkspaceID: "ws_default",
				RoomID:      "room_inline_a2ui",
				ActorID:     "bot_author",
				ActorKind:   domain.ActorBot,
				A2UI: map[string]any{
					"template": map[string]any{
						"type":  "ExternalLink",
						"label": "Bad",
						"url":   badURL,
					},
				},
			})
			if !errors.Is(err, domain.ErrInvalidExternalURL) {
				t.Fatalf("expected ErrInvalidExternalURL for %q, got %v", badURL, err)
			}
		}

		// Depth > 8 rejected.
		deep := map[string]any{"type": "Text", "value": "leaf"}
		for i := 0; i < 8; i++ {
			deep = map[string]any{"type": "Column", "children": []any{deep}}
		}
		if _, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_inline_a2ui",
			ActorID:     "bot_author",
			ActorKind:   domain.ActorBot,
			A2UI:        map[string]any{"template": deep},
		}); err == nil {
			t.Fatalf("expected PostChatMessage to reject template depth > 8")
		}

		// 2. Post plain message (without a2ui) and valid inline a2ui message (with empty text & missing version).
		plainEvs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_inline_a2ui",
			ActorID:     "u_admin",
			ActorKind:   domain.ActorHuman,
			Text:        "plain text message",
		})
		if err != nil {
			t.Fatalf("post plain msg: %v", err)
		}
		plainSeq := plainEvs[0].Seq

		a2uiEvs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_inline_a2ui",
			ActorID:     "bot_author",
			ActorKind:   domain.ActorBot,
			Text:        "",
			A2UI: map[string]any{
				"template": validTemplate,
				"data":     map[string]any{"headline": "Interactive Card", "status": "open", "count": 1},
			},
		})
		if err != nil {
			t.Fatalf("post inline a2ui msg: %v", err)
		}
		msgEv := a2uiEvs[0]
		msgSeq := msgEv.Seq
		storedA2UI, ok := msgEv.Payload["a2ui"].(map[string]any)
		if !ok {
			t.Fatalf("expected payload.a2ui map on stored event, got %#v", msgEv.Payload["a2ui"])
		}
		if ver, ok := toInt64(storedA2UI["version"]); !ok || ver != 1 {
			t.Fatalf("expected normalized version=1, got %#v", storedA2UI["version"])
		}

		roomBefore, _, err := k.GetRoom(ctx, "ws_default", "room_inline_a2ui")
		if err != nil {
			t.Fatalf("GetRoom before action/patch: %v", err)
		}
		seqBefore := roomBefore.LastSeq

		// Subscribe to bot deliveries and room events.
		type botDelivMsg struct {
			botID string
			raw   []byte
		}
		botCh := make(chan botDelivMsg, 8)
		unsubBot, err := k.Drivers().Broker.Subscribe(ctx, ports.StreamBotDeliveries, "test-a2ui-action", func(_ context.Context, key string, payload []byte) {
			botCh <- botDelivMsg{botID: key, raw: append([]byte(nil), payload...)}
		})
		if err != nil {
			t.Fatalf("Subscribe StreamBotDeliveries: %v", err)
		}
		defer func() { _ = unsubBot() }()

		roomEvCh := make(chan domain.RoomEvent, 8)
		unsubRoom, err := k.Drivers().Broker.Subscribe(ctx, ports.StreamRoomEvents, "test-a2ui-patch", func(_ context.Context, _ string, payload []byte) {
			var ev domain.RoomEvent
			if err := json.Unmarshal(payload, &ev); err == nil && ev.RoomID == "room_inline_a2ui" {
				roomEvCh <- ev
			}
		})
		if err != nil {
			t.Fatalf("Subscribe StreamRoomEvents: %v", err)
		}
		defer func() { _ = unsubRoom() }()

		// 3. Action validation errors.
		if _, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_outsider", ActorKind: domain.ActorHuman, Action: "select_item",
		}); !errors.Is(err, domain.ErrNotRoomMember) {
			t.Fatalf("expected ErrNotRoomMember for outsider action, got %v", err)
		}
		if _, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: plainSeq,
			ActorID: "u_member", ActorKind: domain.ActorHuman, Action: "select_item",
		}); err == nil {
			t.Fatalf("expected error for action on non-a2ui message")
		}
		if _, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_member", ActorKind: domain.ActorHuman, Action: "   ",
		}); err == nil {
			t.Fatalf("expected error for empty action")
		}
		if _, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_member", ActorKind: domain.ActorHuman, Action: strings.Repeat("a", 65),
		}); err == nil {
			t.Fatalf("expected error for action > 64 chars")
		}

		// 4. Valid user action dispatches directly to authoring Bot with 0 LastSeq growth.
		actionEv, dispatched, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_inline_a2ui",
			TargetSeq:   msgSeq,
			ActorID:     "u_member",
			ActorKind:   domain.ActorHuman,
			Action:      "select_item",
			Payload:     map[string]any{"slot": "primary"},
		})
		if err != nil || !dispatched {
			t.Fatalf("TriggerMessageA2UIAction failed: dispatched=%v err=%v", dispatched, err)
		}
		if actionEv.Seq != 0 || actionEv.Kind != domain.EventA2UIMessageAction ||
			actionEv.ActorID != "u_member" || actionEv.ActorName != "Member" ||
			actionEv.Payload["actor_id"] != "u_member" || actionEv.Payload["actor_name"] != "Member" ||
			actionEv.Payload["target_bot_id"] != "bot_author" || actionEv.Payload["action"] != "select_item" {
			t.Fatalf("unexpected action event: %+v", actionEv)
		}
		if v, ok := toInt64(actionEv.Payload["a2ui_version"]); !ok || v != 1 {
			t.Fatalf("expected a2ui_version=1 on action event, got %#v", actionEv.Payload["a2ui_version"])
		}

		actionDeadline := time.After(2 * time.Second)
		gotActionDeliv := false
		for !gotActionDeliv {
			select {
			case d := <-botCh:
				var env struct {
					FrameType   string             `json:"frame_type"`
					IsMentioned bool               `json:"is_mentioned"`
					Payload     domain.BotDelivery `json:"payload"`
				}
				if err := json.Unmarshal(d.raw, &env); err != nil {
					t.Fatalf("unmarshal bot delivery: %v", err)
				}
				if env.Payload.Event.Kind != domain.EventA2UIMessageAction {
					// Ignore async chat.message deliveries from earlier PostChatMessage to ScopeAllMessages bots.
					continue
				}
				if d.botID != "bot_author" {
					t.Fatalf("expected a2ui.message_action delivery only to bot_author, got %q", d.botID)
				}
				if env.FrameType != "delivery" || !env.IsMentioned || !env.Payload.IsMentioned || env.Payload.IsOwner {
					t.Fatalf("unexpected bot delivery envelope: %+v", env)
				}
				if env.Payload.Event.Seq != 0 ||
					env.Payload.Event.ActorID != "u_member" || env.Payload.Event.ActorName != "Member" {
					t.Fatalf("unexpected bot delivery event: %+v", env.Payload.Event)
				}
				gotActionDeliv = true
			case <-actionDeadline:
				t.Fatalf("timed out waiting for BotDelivery of a2ui.message_action")
			}
		}

		roomAfterAction, _, _ := k.GetRoom(ctx, "ws_default", "room_inline_a2ui")
		if roomAfterAction.LastSeq != seqBefore {
			t.Fatalf("expected 0 LastSeq growth after action (%d), got %d", seqBefore, roomAfterAction.LastSeq)
		}

		// 5. PatchMessageA2UIData authorization & CAS enforcement.
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_member", ActorKind: domain.ActorHuman, Data: map[string]any{"count": 99},
		}); !errors.Is(err, domain.ErrForbiddenEdit) {
			t.Fatalf("expected ErrForbiddenEdit for non-author member patch, got %v", err)
		}
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "bot_other", ActorKind: domain.ActorBot, Data: map[string]any{"count": 99},
		}); !errors.Is(err, domain.ErrForbiddenEdit) {
			t.Fatalf("expected ErrForbiddenEdit for non-author bot patch, got %v", err)
		}
		wrongVer := int64(7)
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "bot_author", ActorKind: domain.ActorBot, ExpectedVersion: &wrongVer,
			Data: map[string]any{"count": 2},
		}); !errors.Is(err, domain.ErrVersionConflict) {
			t.Fatalf("expected ErrVersionConflict for mismatched expected_version, got %v", err)
		}
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "bot_author", ActorKind: domain.ActorBot,
			Template: map[string]any{"type": "Script", "value": "alert(1)"},
		}); err == nil {
			t.Fatalf("expected error for invalid replacement template")
		}

		// 6. Authoring Bot patches data with matching expected_version=1 -> version=2, broadcasts Seq=0 state_only=true, persists in SyncRoom, 0 LastSeq growth.
		exp1 := int64(1)
		patchEv, updatedA2UI, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID:     "ws_default",
			RoomID:          "room_inline_a2ui",
			TargetSeq:       msgSeq,
			ActorID:         "bot_author",
			ActorKind:       domain.ActorBot,
			ExpectedVersion: &exp1,
			Data:            map[string]any{"headline": "Interactive Card", "status": "updated", "count": 4},
		})
		if err != nil {
			t.Fatalf("PatchMessageA2UIData by author failed: %v", err)
		}
		if patchEv.Seq != 0 || patchEv.Kind != domain.EventA2UIMessagePatched || patchEv.Payload["state_only"] != true {
			t.Fatalf("unexpected patch event: %+v", patchEv)
		}
		if v, ok := toInt64(updatedA2UI["version"]); !ok || v != 2 {
			t.Fatalf("expected updated version=2, got %#v", updatedA2UI["version"])
		}

		deadline := time.After(2 * time.Second)
		gotPatchBroadcast := false
		for !gotPatchBroadcast {
			select {
			case ev := <-roomEvCh:
				if ev.Kind == domain.EventA2UIMessagePatched {
					if ev.Seq != 0 || ev.Payload["state_only"] != true {
						t.Fatalf("unexpected broadcast patch event: %+v", ev)
					}
					if ts, ok := toInt64(ev.Payload["target_seq"]); !ok || ts != msgSeq {
						t.Fatalf("unexpected target_seq in broadcast: %+v", ev.Payload)
					}
					gotPatchBroadcast = true
				}
			case <-deadline:
				t.Fatalf("timed out waiting for a2ui.message_patched broadcast")
			}
		}

		// SyncRoom overlays latest a2ui.data & version=2 and keeps LastSeq unchanged.
		syncResp, err := k.SyncRoom(ctx, "ws_default", "room_inline_a2ui", "u_member", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("SyncRoom after patch: %v", err)
		}
		if syncResp.Room.LastSeq != seqBefore {
			t.Fatalf("expected LastSeq unchanged (%d), got %d", seqBefore, syncResp.Room.LastSeq)
		}
		var syncedMsg *domain.RoomEvent
		for i := range syncResp.Events {
			if syncResp.Events[i].Seq == msgSeq {
				syncedMsg = &syncResp.Events[i]
				break
			}
		}
		if syncedMsg == nil {
			t.Fatalf("missing msgSeq=%d in SyncRoom", msgSeq)
		}
		syncedA2UI, _ := syncedMsg.Payload["a2ui"].(map[string]any)
		syncedData, _ := syncedA2UI["data"].(map[string]any)
		if v, ok := toInt64(syncedA2UI["version"]); !ok || v != 2 || syncedData["status"] != "updated" {
			t.Fatalf("expected SyncRoom overlaid a2ui v2/updated, got %#v", syncedA2UI)
		}
		if cnt, ok := toInt64(syncedData["count"]); !ok || cnt != 4 {
			t.Fatalf("expected SyncRoom overlaid count=4, got %#v", syncedData["count"])
		}

		// Subsequent action reports a2ui_version=2.
		actionEv2, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Action: "confirm",
		})
		if err != nil {
			t.Fatalf("second action failed: %v", err)
		}
		if v, ok := toInt64(actionEv2.Payload["a2ui_version"]); !ok || v != 2 {
			t.Fatalf("expected a2ui_version=2 after patch, got %#v", actionEv2.Payload["a2ui_version"])
		}

		// 7. Room admin can also patch data + template with expected_version=2 -> version=3.
		exp2 := int64(2)
		newTemplate := map[string]any{
			"type":  "Text",
			"value": "{{data.summary}}",
		}
		_, updatedV3, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID:     "ws_default",
			RoomID:          "room_inline_a2ui",
			TargetSeq:       msgSeq,
			ActorID:         "u_admin",
			ActorKind:       domain.ActorHuman,
			ExpectedVersion: &exp2,
			Data:            map[string]any{"summary": "settled by admin"},
			Template:        newTemplate,
		})
		if err != nil {
			t.Fatalf("PatchMessageA2UIData by admin failed: %v", err)
		}
		if v, ok := toInt64(updatedV3["version"]); !ok || v != 3 {
			t.Fatalf("expected version=3, got %#v", updatedV3["version"])
		}
		roomAfterAdminPatch, _, _ := k.GetRoom(ctx, "ws_default", "room_inline_a2ui")
		if roomAfterAdminPatch.LastSeq != seqBefore {
			t.Fatalf("expected LastSeq still %d, got %d", seqBefore, roomAfterAdminPatch.LastSeq)
		}
		if roomAfterAdminPatch.MessageA2UI != nil {
			t.Fatalf("expected outbound GetRoom to strip MessageA2UI, got %#v", roomAfterAdminPatch.MessageA2UI)
		}
		// Verify outbound SyncRoom / MeSync / ListUserRoomsWithUnread / ListRooms strip Room.MessageA2UI.
		if syncAfterPatch, err := k.SyncRoom(ctx, "ws_default", "room_inline_a2ui", "u_member", domain.ActorHuman, 0); err != nil {
			t.Fatalf("SyncRoom after admin patch: %v", err)
		} else if syncAfterPatch.Room.MessageA2UI != nil {
			t.Fatalf("expected SyncRoom Room.MessageA2UI to be nil, got %#v", syncAfterPatch.Room.MessageA2UI)
		}
		if meSyncResp, err := k.MeSync(ctx, "ws_default", "u_member", 0, 50); err != nil {
			t.Fatalf("MeSync: %v", err)
		} else {
			for _, rs := range meSyncResp.Rooms {
				if rs.Room.MessageA2UI != nil {
					t.Fatalf("expected MeSync Room.MessageA2UI to be nil, got %#v", rs.Room.MessageA2UI)
				}
			}
		}
		if userRooms, err := k.ListUserRoomsWithUnread(ctx, "ws_default", "bot_other"); err != nil {
			t.Fatalf("ListUserRoomsWithUnread: %v", err)
		} else {
			for _, rs := range userRooms {
				if rs.Room.MessageA2UI != nil {
					t.Fatalf("expected ListUserRoomsWithUnread Room.MessageA2UI to be nil for mention_only bot, got %#v", rs.Room.MessageA2UI)
				}
			}
		}
		// Verify underlying store holds the overlay prior to recall.
		rawBeforeRecall, ok, err := k.drivers.Store.GetRoom(ctx, "ws_default", "room_inline_a2ui")
		if err != nil || !ok || rawBeforeRecall.MessageA2UI[msgSeq] == nil {
			t.Fatalf("expected stored room to contain MessageA2UI[%d] before recall, got ok=%v err=%v map=%#v", msgSeq, ok, err, rawBeforeRecall.MessageA2UI)
		}

		// PatchMessageA2UIData must also reject Repeat.template bypass and tightened URL bypass.
		exp3 := int64(3)
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "bot_author", ActorKind: domain.ActorBot, ExpectedVersion: &exp3,
			Template: map[string]any{
				"type":     "Repeat",
				"each":     "$.items",
				"template": map[string]any{"type": "Script", "value": "evil"},
			},
		}); err == nil {
			t.Fatalf("expected PatchMessageA2UIData to reject disallowed component under Repeat.template")
		}
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "bot_author", ActorKind: domain.ActorBot, ExpectedVersion: &exp3,
			Template: map[string]any{
				"type": "Repeat",
				"each": "$.items",
				"template": map[string]any{
					"type":  "ExternalLink",
					"label": "Bypass",
					"url":   "{{$.a}}javascript:alert(1){{$.b}}",
				},
			},
		}); !errors.Is(err, domain.ErrInvalidExternalURL) {
			t.Fatalf("expected ErrInvalidExternalURL on PatchMessageA2UIData Repeat.template URL bypass, got %v", err)
		}

		// Post and patch a second A2UI card to ensure recalling msgSeq only deletes msgSeq's overlay.
		secondEvs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default",
			RoomID:      "room_inline_a2ui",
			ActorID:     "bot_author",
			ActorKind:   domain.ActorBot,
			A2UI: map[string]any{
				"template": map[string]any{"type": "Text", "value": "{{$.note}}"},
				"data":     map[string]any{"note": "keep-me-v1"},
			},
		})
		if err != nil {
			t.Fatalf("post second a2ui msg: %v", err)
		}
		secondSeq := secondEvs[0].Seq
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: secondSeq,
			ActorID: "bot_author", ActorKind: domain.ActorBot,
			Data: map[string]any{"note": "keep-me-v2"},
		}); err != nil {
			t.Fatalf("patch second a2ui msg: %v", err)
		}

		// 8. Recalling msgSeq deletes r.MessageA2UI[msgSeq] from store, strips a2ui from SyncRoom,
		// preserves other messages' overlays, and rejects further actions/patches.
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
		}); err != nil {
			t.Fatalf("RecallMessage: %v", err)
		}
		rawAfterRecall, ok, err := k.drivers.Store.GetRoom(ctx, "ws_default", "room_inline_a2ui")
		if err != nil || !ok {
			t.Fatalf("Store.GetRoom after recall: ok=%v err=%v", ok, err)
		}
		if _, leaked := rawAfterRecall.MessageA2UI[msgSeq]; leaked {
			t.Fatalf("expected RecallMessage to delete stored MessageA2UI[%d], still present: %#v", msgSeq, rawAfterRecall.MessageA2UI[msgSeq])
		}
		if rawAfterRecall.MessageA2UI[secondSeq] == nil {
			t.Fatalf("expected RecallMessage on seq=%d to preserve MessageA2UI[%d]", msgSeq, secondSeq)
		}
		// Recalling the second card too empties MessageA2UI to nil.
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: secondSeq,
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
		}); err != nil {
			t.Fatalf("RecallMessage secondSeq: %v", err)
		}
		rawAfterSecondRecall, _, _ := k.drivers.Store.GetRoom(ctx, "ws_default", "room_inline_a2ui")
		if len(rawAfterSecondRecall.MessageA2UI) != 0 {
			t.Fatalf("expected stored MessageA2UI to be empty after recalling all A2UI messages, got %#v", rawAfterSecondRecall.MessageA2UI)
		}
		syncRecalled, err := k.SyncRoom(ctx, "ws_default", "room_inline_a2ui", "u_member", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("SyncRoom after recall: %v", err)
		}
		if syncRecalled.Room.MessageA2UI != nil {
			t.Fatalf("expected SyncRoom Room.MessageA2UI to be nil after recall, got %#v", syncRecalled.Room.MessageA2UI)
		}
		for _, ev := range syncRecalled.Events {
			if ev.Seq == msgSeq {
				if _, hasA2UI := ev.Payload["a2ui"]; hasA2UI {
					t.Fatalf("expected recalled message to omit a2ui payload, got %#v", ev.Payload)
				}
			}
		}
		if _, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "u_member", ActorKind: domain.ActorHuman, Action: "select_item",
		}); !errors.Is(err, domain.ErrAlreadyRecalled) {
			t.Fatalf("expected ErrAlreadyRecalled on action after recall, got %v", err)
		}
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_inline_a2ui", TargetSeq: msgSeq,
			ActorID: "bot_author", ActorKind: domain.ActorBot, Data: map[string]any{"x": 1},
		}); !errors.Is(err, domain.ErrAlreadyRecalled) {
			t.Fatalf("expected ErrAlreadyRecalled on patch after recall, got %v", err)
		}
	})
}

func TestInlineA2UIPebblePersistenceAcrossReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	openKernel := func() (*Kernel, *ports.Drivers) {
		store, err := pebble.Open(dir)
		if err != nil {
			t.Fatalf("open pebble: %v", err)
		}
		drivers := &ports.Drivers{
			Store:  store,
			Cache:  memory.NewCache(),
			Broker: memory.NewBroker(),
		}
		k, err := New(drivers, Config{MaxHopCount: 6})
		if err != nil {
			_ = drivers.Close()
			t.Fatalf("new kernel: %v", err)
		}
		return k, drivers
	}

	k1, d1 := openKernel()
	_, err := k1.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_a2ui_restart",
		Name:        "Restart Room",
		Members: []domain.RoomMember{
			{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "bot_1", Name: "Bot1", Kind: domain.ActorBot, OwnerUserID: "u_admin"},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	evs, _, err := k1.PostChatMessage(ctx, PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_a2ui_restart",
		ActorID:     "bot_1",
		ActorKind:   domain.ActorBot,
		A2UI: map[string]any{
			"template": map[string]any{"type": "Text", "value": "{{data.label}}"},
			"data":     map[string]any{"label": "v1"},
		},
	})
	if err != nil {
		t.Fatalf("PostChatMessage: %v", err)
	}
	msgSeq := evs[0].Seq
	exp1 := int64(1)
	if _, _, err := k1.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
		WorkspaceID:     "ws_default",
		RoomID:          "room_a2ui_restart",
		TargetSeq:       msgSeq,
		ActorID:         "bot_1",
		ActorKind:       domain.ActorBot,
		ExpectedVersion: &exp1,
		Data:            map[string]any{"label": "persisted-v2"},
	}); err != nil {
		t.Fatalf("PatchMessageA2UIData: %v", err)
	}
	_ = k1.Close()
	_ = d1.Close()

	// Reopen Pebble from the same directory and verify SyncRoom returns patched v2 state.
	k2, d2 := openKernel()
	defer func() {
		_ = k2.Close()
		_ = d2.Close()
	}()
	syncResp, err := k2.SyncRoom(ctx, "ws_default", "room_a2ui_restart", "u_admin", domain.ActorHuman, 0)
	if err != nil {
		t.Fatalf("SyncRoom after reopen: %v", err)
	}
	if syncResp.Room.LastSeq != msgSeq || len(syncResp.Events) != 1 {
		t.Fatalf("unexpected reopened sync state: lastSeq=%d len=%d", syncResp.Room.LastSeq, len(syncResp.Events))
	}
	a2uiMap, _ := syncResp.Events[0].Payload["a2ui"].(map[string]any)
	dataMap, _ := a2uiMap["data"].(map[string]any)
	if v, ok := toInt64(a2uiMap["version"]); !ok || v != 2 || dataMap["label"] != "persisted-v2" {
		t.Fatalf("expected persisted v2 a2ui after reopen, got %#v", a2uiMap)
	}
}

func TestPinUnpinMessageLifecycleAndRecallAutoUnpin(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_pins",
			Name:        "Pins Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_member", Name: "Member", Kind: domain.ActorHuman},
				{ID: "bot_author", Name: "AuthorBot", Kind: domain.ActorBot, OwnerUserID: "u_admin", DeliveryScope: domain.ScopeMentionOnly},
				{ID: "bot_other", Name: "OtherBot", Kind: domain.ActorBot, OwnerUserID: "u_member", DeliveryScope: domain.ScopeMentionOnly},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		// Post 4 diverse messages: normal chat, inline A2UI card (empty text), playable_html attachment (empty text), empty fallback.
		m1Evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_pins",
			ActorID: "u_member", ActorKind: domain.ActorHuman,
			Text: "  重要通知：\n今晚 8 点发布  ",
		})
		if err != nil {
			t.Fatalf("post m1: %v", err)
		}
		seq1 := m1Evs[0].Seq

		m2Evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_pins",
			ActorID: "bot_author", ActorKind: domain.ActorBot,
			Text: "",
			A2UI: map[string]any{
				"template": map[string]any{"type": "Text", "value": "{{$.title}}"},
				"data":     map[string]any{"title": "本周值班表"},
			},
		})
		if err != nil {
			t.Fatalf("post m2 a2ui: %v", err)
		}
		seq2 := m2Evs[0].Seq

		m3Evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_pins",
			ActorID: "bot_author", ActorKind: domain.ActorBot,
			Text: "",
			ExtraPayload: map[string]any{
				"attachment": map[string]any{
					"media_kind": "playable_html",
					"title":      "双人五子棋",
					"filename":   "gomoku.html",
				},
			},
		})
		if err != nil {
			t.Fatalf("post m3 playable: %v", err)
		}
		seq3 := m3Evs[0].Seq

		m4Evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_pins",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Text: "",
		})
		if err != nil {
			t.Fatalf("post m4 empty: %v", err)
		}
		seq4 := m4Evs[0].Seq

		roomBefore, _, _ := k.GetRoom(ctx, "ws_default", "room_pins")
		seqBefore := roomBefore.LastSeq

		// Subscribe to StreamRoomEvents to verify Seq=0 state_only room.pins_updated broadcasts.
		evCh := make(chan domain.RoomEvent, 32)
		unsub, err := k.Drivers().Broker.Subscribe(ctx, ports.StreamRoomEvents, "test-pins", func(_ context.Context, _ string, payload []byte) {
			var ev domain.RoomEvent
			if err := json.Unmarshal(payload, &ev); err == nil && ev.RoomID == "room_pins" && ev.Kind == domain.EventRoomPinsUpdated {
				evCh <- ev
			}
		})
		if err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
		defer func() { _ = unsub() }()

		waitPinEvent := func(wantLen int) domain.RoomEvent {
			t.Helper()
			deadline := time.After(2 * time.Second)
			for {
				select {
				case ev := <-evCh:
					if ev.Seq != 0 || ev.Payload["state_only"] != true {
						t.Fatalf("expected Seq=0 state_only=true room.pins_updated, got %+v", ev)
					}
					rawPins, _ := ev.Payload["pinned_messages"].([]any)
					if len(rawPins) == wantLen {
						return ev
					}
				case <-deadline:
					t.Fatalf("timed out waiting for room.pins_updated with len=%d", wantLen)
				}
			}
		}

		// 1. Authorization rejections.
		if _, err := k.PinMessage(ctx, "ws_default", "room_pins", seq1, "", "u_outsider", domain.ActorHuman); !errors.Is(err, domain.ErrNotRoomMember) {
			t.Fatalf("expected ErrNotRoomMember for outsider, got %v", err)
		}
		if _, err := k.PinMessage(ctx, "ws_default", "room_pins", seq1, "", "u_member", domain.ActorHuman); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction for non-admin member pinning own message, got %v", err)
		}
		if _, err := k.PinMessage(ctx, "ws_default", "room_pins", seq1, "", "bot_other", domain.ActorBot); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction for bot pinning another actor's message, got %v", err)
		}
		if _, err := k.PinMessage(ctx, "ws_default", "room_pins", seq2, "", "bot_other", domain.ActorBot); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction for unrelated bot pinning bot_author's message, got %v", err)
		}
		if _, err := k.PinMessage(ctx, "ws_default", "room_pins", 9999, "", "u_admin", domain.ActorHuman); !errors.Is(err, domain.ErrEventNotFound) {
			t.Fatalf("expected ErrEventNotFound for missing seq, got %v", err)
		}

		// 2. Admin pins seq1 with empty label -> cleaned from text.
		pins, err := k.PinMessage(ctx, "ws_default", "room_pins", seq1, "", "u_admin", domain.ActorHuman)
		if err != nil {
			t.Fatalf("admin pin seq1: %v", err)
		}
		if len(pins) != 1 || pins[0].Seq != seq1 || pins[0].Label != "重要通知： 今晚 8 点发布" || pins[0].PinnedBy != "u_admin" || pins[0].PinnedByName != "Admin" {
			t.Fatalf("unexpected pins after seq1: %+v", pins)
		}
		waitPinEvent(1)

		// 3. Authoring Bot self-pins seq2 (A2UI) and seq3 (playable_html) -> labels derived from a2ui.data.title and attachment.title.
		pins, err = k.PinMessage(ctx, "ws_default", "room_pins", seq2, "", "bot_author", domain.ActorBot)
		if err != nil {
			t.Fatalf("bot self-pin seq2: %v", err)
		}
		if len(pins) != 2 || pins[0].Seq != seq2 || pins[0].Label != "本周值班表" || pins[1].Seq != seq1 {
			t.Fatalf("unexpected pins after seq2: %+v", pins)
		}
		waitPinEvent(2)

		pins, err = k.PinMessage(ctx, "ws_default", "room_pins", seq3, "", "bot_author", domain.ActorBot)
		if err != nil {
			t.Fatalf("bot self-pin seq3: %v", err)
		}
		if len(pins) != 3 || pins[0].Seq != seq3 || pins[0].Label != "双人五子棋" {
			t.Fatalf("unexpected pins after seq3: %+v", pins)
		}
		waitPinEvent(3)

		// 4. Max-3 cap eviction: pinning seq4 evicts oldest seq1 and uses fallback label "消息 #<seq4>".
		pins, err = k.PinMessage(ctx, "ws_default", "room_pins", seq4, "", "u_admin", domain.ActorHuman)
		if err != nil {
			t.Fatalf("admin pin seq4: %v", err)
		}
		if len(pins) != 3 || pins[0].Seq != seq4 || pins[0].Label != fmt.Sprintf("消息 #%d", seq4) || pins[1].Seq != seq3 || pins[2].Seq != seq2 {
			t.Fatalf("expected [seq4, seq3, seq2] with seq1 evicted, got %+v", pins)
		}
		waitPinEvent(3)

		// 5. Re-pinning existing seq2 with >60-rune custom label deduplicates, moves to front, and truncates to 60 runes.
		longLabel := strings.Repeat("置顶测试", 20) // 80 runes
		pins, err = k.PinMessage(ctx, "ws_default", "room_pins", seq2, longLabel, "bot_author", domain.ActorBot)
		if err != nil {
			t.Fatalf("bot re-pin seq2: %v", err)
		}
		if len(pins) != 3 || pins[0].Seq != seq2 || pins[1].Seq != seq4 || pins[2].Seq != seq3 {
			t.Fatalf("expected deduplicated [seq2, seq4, seq3], got %+v", pins)
		}
		if utf8.RuneCountInString(pins[0].Label) != 60 {
			t.Fatalf("expected label truncated to 60 runes, got %d (%q)", utf8.RuneCountInString(pins[0].Label), pins[0].Label)
		}
		waitPinEvent(3)

		// 6. Verify 0 LastSeq growth and SyncRoom includes room.PinnedMessages.
		syncResp, err := k.SyncRoom(ctx, "ws_default", "room_pins", "u_member", domain.ActorHuman, 0)
		if err != nil {
			t.Fatalf("SyncRoom: %v", err)
		}
		if syncResp.Room.LastSeq != seqBefore {
			t.Fatalf("expected 0 LastSeq growth (%d), got %d", seqBefore, syncResp.Room.LastSeq)
		}
		if len(syncResp.Room.PinnedMessages) != 3 || syncResp.Room.PinnedMessages[0].Seq != seq2 {
			t.Fatalf("expected SyncRoom.Room.PinnedMessages=[seq2,seq4,seq3], got %+v", syncResp.Room.PinnedMessages)
		}

		// 7. Unpin permissions: non-admin member & unrelated bot denied; authoring bot & admin allowed.
		if _, err := k.UnpinMessage(ctx, "ws_default", "room_pins", seq2, "u_member", domain.ActorHuman); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction for member unpin, got %v", err)
		}
		if _, err := k.UnpinMessage(ctx, "ws_default", "room_pins", seq2, "bot_other", domain.ActorBot); !errors.Is(err, domain.ErrForbiddenGroupAction) {
			t.Fatalf("expected ErrForbiddenGroupAction for unrelated bot unpin, got %v", err)
		}
		pins, err = k.UnpinMessage(ctx, "ws_default", "room_pins", seq3, "bot_author", domain.ActorBot)
		if err != nil {
			t.Fatalf("bot_author unpin seq3: %v", err)
		}
		if len(pins) != 2 || pins[0].Seq != seq2 || pins[1].Seq != seq4 {
			t.Fatalf("expected [seq2, seq4] after bot unpin seq3, got %+v", pins)
		}
		waitPinEvent(2)

		// Admin unpins seq4 -> [seq2], still 0 LastSeq growth.
		pins, err = k.UnpinMessage(ctx, "ws_default", "room_pins", seq4, "u_admin", domain.ActorHuman)
		if err != nil {
			t.Fatalf("admin unpin seq4: %v", err)
		}
		if len(pins) != 1 || pins[0].Seq != seq2 {
			t.Fatalf("expected [seq2] after admin unpin seq4, got %+v", pins)
		}
		waitPinEvent(1)
		roomAfterUnpin, _, _ := k.GetRoom(ctx, "ws_default", "room_pins")
		if roomAfterUnpin.LastSeq != seqBefore {
			t.Fatalf("expected 0 LastSeq growth after unpin (%d), got %d", seqBefore, roomAfterUnpin.LastSeq)
		}

		// 8. Recalling a pinned message (seq2) auto-unpins it, broadcasts room.pins_updated, and blocks re-pinning.
		if _, _, err := k.RecallMessage(ctx, RecallMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_pins", TargetSeq: seq2,
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
		}); err != nil {
			t.Fatalf("RecallMessage seq2: %v", err)
		}
		waitPinEvent(0)
		roomAfterRecall, _, _ := k.GetRoom(ctx, "ws_default", "room_pins")
		if len(roomAfterRecall.PinnedMessages) != 0 {
			t.Fatalf("expected pinned_messages empty after recall, got %+v", roomAfterRecall.PinnedMessages)
		}
		if _, err := k.PinMessage(ctx, "ws_default", "room_pins", seq2, "", "u_admin", domain.ActorHuman); !errors.Is(err, domain.ErrAlreadyRecalled) {
			t.Fatalf("expected ErrAlreadyRecalled when pinning recalled seq2, got %v", err)
		}
	})
}

func TestExpiresAtMsTTL(t *testing.T) {
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		ctx := context.Background()
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_ttl",
			Name:        "TTL Room",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
				{ID: "u_member", Name: "Member", Kind: domain.ActorHuman},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}

		// 1. PinnedMessage expires_at_ms
		evs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_ttl",
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Text: "temp pin",
		})
		if err != nil {
			t.Fatalf("PostChatMessage: %v", err)
		}
		seq1 := evs[0].Seq

		// Reject past expires_at_ms
		if _, err := k.PinMessage(ctx, "ws_default", "room_ttl", seq1, "past", "u_admin", domain.ActorHuman, time.Now().Add(-time.Second).UnixMilli()); err == nil {
			t.Fatalf("expected error for past pin expires_at_ms")
		}
		// Short future expires_at_ms -> visible before expiry, filtered out after expiry
		expPin := time.Now().Add(120 * time.Millisecond).UnixMilli()
		pins, err := k.PinMessage(ctx, "ws_default", "room_ttl", seq1, "temp", "u_admin", domain.ActorHuman, expPin)
		if err != nil || len(pins) != 1 || pins[0].ExpiresAtMs != expPin {
			t.Fatalf("expected 1 pin with expires_at_ms=%d, got err=%v pins=%+v", expPin, err, pins)
		}

		// 2. AppEntity expires_at_ms
		spec := domain.AppSpec{
			Runtime: domain.AppRuntimeDeclarative,
			AppID:   "ttl-board",
			Name:    "TTL Board",
			Version: 1,
			Fields: []domain.AppField{
				{Key: "title", Label: "Title", Type: "string", Required: true},
			},
			FSM:     domain.AppFSM{Initial: "open", States: []string{"open"}},
			Surface: domain.AppSurface{Layout: "card_list", PrimaryTitleField: "title"},
		}
		if _, err := k.InstallApp(ctx, "ws_default", "room_ttl", "u_admin", domain.ActorHuman, spec); err != nil {
			t.Fatalf("InstallApp: %v", err)
		}
		if _, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default", RoomID: "room_ttl", AppID: "ttl-board",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Entity: domain.AppEntity{
				EntityID:    "ent_neg",
				Status:      "open",
				Fields:      map[string]any{"title": "neg"},
				ExpiresAtMs: -1,
			},
		}); err == nil {
			t.Fatalf("expected error for negative entity expires_at_ms")
		}
		expEnt := time.Now().Add(120 * time.Millisecond).UnixMilli()
		if _, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default", RoomID: "room_ttl", AppID: "ttl-board",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Entity: domain.AppEntity{
				EntityID:    "ent_exp",
				Status:      "open",
				Fields:      map[string]any{"title": "expiring"},
				ExpiresAtMs: expEnt,
			},
		}); err != nil {
			t.Fatalf("UpsertAppEntity expiring: %v", err)
		}
		if _, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default", RoomID: "room_ttl", AppID: "ttl-board",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Entity: domain.AppEntity{
				EntityID: "ent_keep",
				Status:   "open",
				Fields:   map[string]any{"title": "permanent"},
			},
		}); err != nil {
			t.Fatalf("UpsertAppEntity permanent: %v", err)
		}
		_, entsBefore, err := k.GetAppEntities(ctx, "ws_default", "room_ttl", "ttl-board", "u_admin")
		if err != nil || len(entsBefore) != 2 {
			t.Fatalf("expected 2 entities before expiry, got err=%v len=%d", err, len(entsBefore))
		}

		// 3. Inline A2UI message expires_at_ms
		expA2UI := time.Now().Add(120 * time.Millisecond).UnixMilli()
		a2uiEvs, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_ttl",
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Text: "temp card",
			A2UI: map[string]any{
				"expires_at_ms": expA2UI,
				"template": map[string]any{
					"type": "Column",
					"children": []any{
						map[string]any{"type": "Text", "value": "Vote"},
					},
				},
				"data": map[string]any{"count": 0},
			},
		})
		if err != nil {
			t.Fatalf("PostChatMessage inline a2ui: %v", err)
		}
		a2uiSeq := a2uiEvs[0].Seq

		// Wait for all three 120ms TTLs to expire
		time.Sleep(160 * time.Millisecond)

		roomAfter, ok, err := k.GetRoom(ctx, "ws_default", "room_ttl")
		if err != nil || !ok {
			t.Fatalf("GetRoom after expiry: err=%v ok=%v", err, ok)
		}
		if len(roomAfter.PinnedMessages) != 0 {
			t.Fatalf("expected expired pin filtered from GetRoom, got %+v", roomAfter.PinnedMessages)
		}
		if len(roomAfter.AppEntities["ttl-board"]) != 1 || roomAfter.AppEntities["ttl-board"][0].EntityID != "ent_keep" {
			t.Fatalf("expected only ent_keep in GetRoom.AppEntities, got %+v", roomAfter.AppEntities["ttl-board"])
		}
		_, entsAfter, err := k.GetAppEntities(ctx, "ws_default", "room_ttl", "ttl-board", "u_admin")
		if err != nil || len(entsAfter) != 1 || entsAfter[0].EntityID != "ent_keep" {
			t.Fatalf("expected only ent_keep in GetAppEntities, got err=%v ents=%+v", err, entsAfter)
		}
		if _, _, err := k.TriggerMessageA2UIAction(ctx, TriggerMessageA2UIActionInput{
			WorkspaceID: "ws_default", RoomID: "room_ttl", TargetSeq: a2uiSeq,
			ActorID: "u_member", ActorKind: domain.ActorHuman, Action: "vote",
		}); !errors.Is(err, domain.ErrCardExpired) {
			t.Fatalf("expected ErrCardExpired on expired inline a2ui action, got %v", err)
		}
	})
}

func TestUpsertAppEntityPreservesExpiresAtAndSourceSeqAndCapsSize(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_ent_preserve",
			Name:        "Entity Preserve Test",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		if _, err := k.InstallApp(ctx, "ws_default", "room_ent_preserve", "u_admin", domain.ActorHuman, domain.AppSpec{
			AppID: "board", Name: "Board", Runtime: domain.AppRuntimeDeclarative,
			FSM: domain.AppFSM{Initial: "open", States: []string{"open", "done"}},
		}); err != nil {
			t.Fatalf("InstallApp: %v", err)
		}

		expAt := time.Now().Add(10 * time.Minute).UnixMilli()
		_, created, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default", RoomID: "room_ent_preserve", AppID: "board",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Entity: domain.AppEntity{
				EntityID:    "ent_1",
				Status:      "open",
				Fields:      map[string]any{"title": "v1"},
				ExpiresAtMs: expAt,
				SourceSeq:   42,
			},
		})
		if err != nil {
			t.Fatalf("UpsertAppEntity create: %v", err)
		}
		if created.ExpiresAtMs != expAt || created.SourceSeq != 42 {
			t.Fatalf("unexpected created entity metadata: exp=%d src=%d", created.ExpiresAtMs, created.SourceSeq)
		}

		// Field-only update omitting ExpiresAtMs and SourceSeq (both 0) must preserve them.
		_, updated, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default", RoomID: "room_ent_preserve", AppID: "board",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Entity: domain.AppEntity{
				EntityID: "ent_1",
				Status:   "open",
				Fields:   map[string]any{"title": "v2"},
			},
		})
		if err != nil {
			t.Fatalf("UpsertAppEntity update: %v", err)
		}
		if updated.ExpiresAtMs != expAt || updated.SourceSeq != 42 {
			t.Fatalf("expected ExpiresAtMs=%d SourceSeq=42 to be preserved, got exp=%d src=%d", expAt, updated.ExpiresAtMs, updated.SourceSeq)
		}

		// Reject entity > 64 KiB without mutating existing room state.
		oversized := strings.Repeat("a", maxAppEntityBytes+1024)
		if _, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
			WorkspaceID: "ws_default", RoomID: "room_ent_preserve", AppID: "board",
			ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Entity: domain.AppEntity{
				EntityID: "ent_1",
				Status:   "open",
				Fields:   map[string]any{"blob": oversized},
			},
		}); err == nil {
			t.Fatalf("expected error for oversized entity (>64 KiB)")
		}
		_, ents, err := k.GetAppEntities(ctx, "ws_default", "room_ent_preserve", "board", "u_admin")
		if err != nil || len(ents) != 1 || ents[0].Fields["title"] != "v2" {
			t.Fatalf("expected existing entity unchanged after rejected oversized upsert, got err=%v ents=%+v", err, ents)
		}
	})
}

func TestUnpinNonPinnedSeqHidesExpiredPins(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_unpin_exp",
			Name:        "Unpin Expired Test",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		evs1, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_unpin_exp",
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Text: "expiring pin",
		})
		if err != nil {
			t.Fatalf("PostChatMessage 1: %v", err)
		}
		evs2, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_unpin_exp",
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Text: "not pinned",
		})
		if err != nil {
			t.Fatalf("PostChatMessage 2: %v", err)
		}

		expAt := time.Now().Add(100 * time.Millisecond).UnixMilli()
		if _, err := k.PinMessage(ctx, "ws_default", "room_unpin_exp", evs1[0].Seq, "temp", "u_admin", domain.ActorHuman, expAt); err != nil {
			t.Fatalf("PinMessage: %v", err)
		}
		time.Sleep(140 * time.Millisecond)

		pins, err := k.UnpinMessage(ctx, "ws_default", "room_unpin_exp", evs2[0].Seq, "u_admin", domain.ActorHuman)
		if err != nil {
			t.Fatalf("UnpinMessage: %v", err)
		}
		if len(pins) != 0 {
			t.Fatalf("expected expired pin hidden when unpinning non-pinned seq, got %+v", pins)
		}
	})
}

func TestPatchMessageA2UIDataPrunesExpiredOverlays(t *testing.T) {
	ctx := context.Background()
	forEachDriver(t, func(t *testing.T, k *Kernel) {
		_, err := k.CreateRoom(ctx, domain.Room{
			WorkspaceID: "ws_default",
			RoomID:      "room_a2ui_prune",
			Name:        "A2UI Prune Test",
			Members: []domain.RoomMember{
				{ID: "u_admin", Name: "Admin", Kind: domain.ActorHuman, IsAdmin: true},
			},
		})
		if err != nil {
			t.Fatalf("CreateRoom: %v", err)
		}
		tmpl := map[string]any{
			"type": "Column",
			"children": []any{
				map[string]any{"type": "Text", "value": "Card"},
			},
		}
		expAt := time.Now().Add(100 * time.Millisecond).UnixMilli()
		evsExp, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_a2ui_prune",
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Text: "expiring card",
			A2UI: map[string]any{"expires_at_ms": expAt, "template": tmpl, "data": map[string]any{"v": 1}},
		})
		if err != nil {
			t.Fatalf("PostChatMessage expiring: %v", err)
		}
		evsLive, _, err := k.PostChatMessage(ctx, PostMessageInput{
			WorkspaceID: "ws_default", RoomID: "room_a2ui_prune",
			ActorID: "u_admin", ActorKind: domain.ActorHuman, Text: "live card",
			A2UI: map[string]any{"template": tmpl, "data": map[string]any{"v": 1}},
		})
		if err != nil {
			t.Fatalf("PostChatMessage live: %v", err)
		}

		// Patch expiring message before it expires so it is stored in r.MessageA2UI.
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_a2ui_prune",
			TargetSeq: evsExp[0].Seq, ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Data: map[string]any{"v": 2},
		}); err != nil {
			t.Fatalf("PatchMessageA2UIData expiring: %v", err)
		}

		time.Sleep(140 * time.Millisecond)

		// Patching the live message should lazily prune the expired overlay from Room.MessageA2UI.
		if _, _, err := k.PatchMessageA2UIData(ctx, PatchMessageA2UIInput{
			WorkspaceID: "ws_default", RoomID: "room_a2ui_prune",
			TargetSeq: evsLive[0].Seq, ActorID: "u_admin", ActorKind: domain.ActorHuman,
			Data: map[string]any{"v": 2},
		}); err != nil {
			t.Fatalf("PatchMessageA2UIData live: %v", err)
		}

		stored, ok, err := k.drivers.Store.GetRoom(ctx, "ws_default", "room_a2ui_prune")
		if err != nil || !ok {
			t.Fatalf("Store.GetRoom: err=%v ok=%v", err, ok)
		}
		if _, exists := stored.MessageA2UI[evsExp[0].Seq]; exists {
			t.Fatalf("expected expired MessageA2UI overlay seq=%d to be pruned", evsExp[0].Seq)
		}
		if _, exists := stored.MessageA2UI[evsLive[0].Seq]; !exists {
			t.Fatalf("expected live MessageA2UI overlay seq=%d to remain", evsLive[0].Seq)
		}
	})

	// Also verify maxEntries evicts lowest seq keys.
	overlays := map[int64]map[string]any{
		10: {"version": int64(1)},
		2:  {"version": int64(1)},
		5:  {"version": int64(1)},
		1:  {"version": int64(1), "expires_at_ms": int64(500)},
	}
	pruned := pruneExpiredMessageA2UI(overlays, 1000, 2)
	if len(pruned) != 2 {
		t.Fatalf("expected 2 entries after prune, got %d (%+v)", len(pruned), pruned)
	}
	if _, ok := pruned[5]; !ok {
		t.Fatalf("expected seq 5 to remain")
	}
	if _, ok := pruned[10]; !ok {
		t.Fatalf("expected seq 10 to remain")
	}
}
