package kernel

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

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
		goodV2.Fields = append(append([]domain.AppField(nil), v1.Fields...), domain.AppField{Key: "priority", Label: "Priority", Type: "string"})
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
