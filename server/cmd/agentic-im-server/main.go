package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/kannon007/agentic-im/server/internal/adapters/memory"
	_ "github.com/kannon007/agentic-im/server/internal/adapters/pebble"
	_ "github.com/kannon007/agentic-im/server/internal/adapters/postgres"
	"github.com/kannon007/agentic-im/server/internal/api"
	"github.com/kannon007/agentic-im/server/internal/auth"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	addr := getenv("OPENIM_HTTP_ADDR", "127.0.0.1:8090")
	maxHop, _ := strconv.Atoi(getenv("OPENIM_MAX_HOP_COUNT", "6"))
	artifactDir := getenv("OPENIM_ARTIFACT_DIR", "./data/artifacts")

	drivers, err := ports.OpenFromEnv(ctx)
	if err != nil {
		log.Fatalf("open storage/cache/broker drivers failed: %v", err)
	}
	defer func() { _ = drivers.Close() }()

	k, err := kernel.New(drivers, kernel.Config{MaxHopCount: maxHop})
	if err != nil {
		log.Fatalf("init kernel failed: %v", err)
	}
	defer func() { _ = k.Close() }()

	devMode := auth.IsDevelopmentEnv()
	authenticator, err := auth.NewAuthenticator(drivers.Store, nil, devMode)
	if err != nil {
		log.Fatalf("init authenticator failed: %v", err)
	}

	rooms, err := k.ListRooms(ctx, "ws_default")
	if err != nil {
		log.Fatalf("list rooms failed: %v", err)
	}
	if len(rooms) == 0 && (devMode || parseEnvBool("OPENIM_SEED_DEMO", false)) {
		seedDemoRooms(ctx, k)
	}

	rlCfg := parseRateLimitFromEnv()
	corsOrigins := parseEnvCSV("OPENIM_CORS_ORIGINS")
	webDir := strings.TrimSpace(os.Getenv("OPENIM_WEB_DIR"))
	srv, err := api.NewServer(k, authenticator, api.ServerOptions{
		ArtifactDir:        artifactDir,
		WebDir:             webDir,
		RateLimit:          rlCfg,
		CORSAllowedOrigins: corsOrigins,
	})
	if err != nil {
		log.Fatalf("init api server failed: %v", err)
	}
	defer func() { _ = srv.Close() }()

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	log.Printf("agentic-im-server listening on http://%s (store=%s, cache=%s, broker=%s, dev_mode=%v, web_dir=%q)",
		addr,
		getenv("OPENIM_STORE", "pebble"),
		getenv("OPENIM_CACHE", "memory"),
		getenv("OPENIM_BROKER", "memory"),
		devMode,
		webDir,
	)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server stopped: %v", err)
	}
}

func seedDemoRooms(ctx context.Context, k *kernel.Kernel) {
	// Ensure mac-assistant bot account exists with a runtime-generated key hash.
	if _, ok, _ := k.GetBot(ctx, "mac-assistant"); !ok {
		_, keyHash, err := auth.GenerateKey("oim_bot_")
		if err == nil {
			now := time.Now().UnixMilli()
			_ = k.Drivers().Store.SaveBot(ctx, domain.BotAccount{
				BotID:                 "mac-assistant",
				OwnerUserID:           "u_me",
				Name:                  "我的 Mac 助手",
				BotKeyHash:            keyHash,
				Enabled:               true,
				Online:                true,
				OwnerApprovalRequired: true,
				CreatedAtMs:           now,
				UpdatedAtMs:           now,
			})
		}
	}

	teamTasksSpec := loadRegistrySpec("../apps-registry/team-tasks.appspec.json", domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "team-tasks",
		Name:                 "群待办清单",
		Version:              1,
		EntityName:           "Task",
		AuthorizedWriterBots: []string{"mac-assistant"},
		Fields:               []domain.AppField{{Key: "title", Label: "事项内容", Type: "string", Required: true}},
		FSM:                  domain.AppFSM{Initial: "待处理", States: []string{"待处理", "进行中", "已完成"}},
		Surface:              domain.AppSurface{Layout: "list", GroupByField: "status", PrimaryTitleField: "title"},
	})

	groupVoteSpec := loadRegistrySpec("../apps-registry/group-vote.appspec.json", domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "group-vote",
		Name:                 "群投票",
		Version:              1,
		EntityName:           "Poll",
		AuthorizedWriterBots: []string{"mac-assistant"},
		Fields:               []domain.AppField{{Key: "title", Label: "投票议题", Type: "string", Required: true}, {Key: "summary", Label: "当前进展", Type: "string"}},
		FSM:                  domain.AppFSM{Initial: "进行中", States: []string{"进行中", "已截止"}},
		Surface:              domain.AppSurface{Layout: "list", GroupByField: "status", PrimaryTitleField: "title", BadgeFields: []string{"summary"}},
	})

	secondhandSpec := loadRegistrySpec("../apps-registry/secondhand-board.appspec.json", domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "secondhand-board",
		Name:                 "闲置清单",
		Version:              1,
		EntityName:           "Listing",
		AuthorizedWriterBots: []string{"mac-assistant"},
		Fields:               []domain.AppField{{Key: "title", Label: "物品名称", Type: "string", Required: true}, {Key: "price_cny", Label: "价格", Type: "string"}},
		FSM: domain.AppFSM{
			Initial: "在售",
			States:  []string{"在售", "已预订", "已出"},
			Transitions: []domain.AppTransition{
				{From: "在售", To: "已预订", AllowedActors: []string{"creator", "any_member", "authorized_bot"}},
				{From: "在售", To: "已出", AllowedActors: []string{"creator", "room_admin"}},
			},
		},
		Surface: domain.AppSurface{Layout: "list", GroupByField: "status", PrimaryTitleField: "title", BadgeFields: []string{"price_cny", "condition"}},
	})

	campSplitSpec := loadRegistrySpec("../apps-registry/camp-split.appspec.json", domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "camp-split",
		Name:                 "露营 AA 记账",
		Version:              1,
		EntityName:           "Expense",
		AuthorizedWriterBots: []string{"mac-assistant"},
		Fields:               []domain.AppField{{Key: "title", Label: "支出事项", Type: "string", Required: true}, {Key: "amount_cny", Label: "金额(元)", Type: "string", Required: true}, {Key: "payer", Label: "垫付人", Type: "string"}},
		FSM:                  domain.AppFSM{Initial: "待结算", States: []string{"待结算", "已结清"}},
		Surface:              domain.AppSurface{Layout: "list", GroupByField: "status", PrimaryTitleField: "title", BadgeFields: []string{"amount_cny", "payer"}},
	})

	extCampMapSpec := domain.AppSpec{
		Runtime:     domain.AppRuntimeExternalWeb,
		AppID:       "ext-camp-map",
		Name:        "露营营地地图",
		Icon:        "map",
		Description: "外部托管的露营选址地图与天气协同容器",
		Version:     1,
		Origin:      "admin_manual",
		ExternalWeb: &domain.ExternalWebConfig{
			URL:           "https://campmap.open-im.dev/room_weekend",
			OriginLabel:   "campmap.open-im.dev",
			DisplayMode:   "drawer",
			ContextClaims: []string{"room_id", "app_id", "user_id", "role", "theme"},
			LinkedBotID:   "mac-assistant",
		},
	}

	// 1. Direct 1-on-1 contact chat with the user's own Bot ("我的 Mac 助手")
	_, _ = k.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "dm_mac_assistant",
		Name:        "我的 Mac 助手",
		Subtitle:    "在线 · 随时帮你处理电脑上的事",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "我", Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: "mac-assistant", Name: "我的 Mac 助手", Kind: domain.ActorBot, OwnerUserID: "u_me", DeliveryScope: domain.ScopeAllMessages, OwnerApprovalRequired: true, Online: true},
		},
	})
	_, _, _ = k.PostChatMessage(ctx, kernel.PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "dm_mac_assistant",
		ActorID:     "u_me",
		ActorKind:   domain.ActorHuman,
		Text:        "帮我把桌面那份合作方案转成 PDF，顺便看看刚刚 PR #48 跑通没",
	})
	_, _ = k.CreateExternalBotCard(ctx, kernel.CreateCardInput{
		WorkspaceID: "ws_default",
		RoomID:      "dm_mac_assistant",
		BotID:       "mac-assistant",
		ExternalRef: "pr-48",
		Title:       "PR #48 检查已全部通过，现在帮你合并吗？",
		Text:        "点完后我会在你电脑上接着完成合并与线上检查，不用一直守在终端前。",
		Options:     []string{"立即合并", "先放着"},
		Recommend:   0,
	})

	// 2. Direct 1-on-1 human chat ("Alice")
	_, _ = k.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "dm_alice",
		Name:        "Alice",
		Subtitle:    "在线",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "我", Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, Online: true},
		},
	})
	_, _, _ = k.PostChatMessage(ctx, kernel.PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "dm_alice",
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		Text:        "周末露营的装备清单和营地链接我等会儿发群里",
	})

	// 3. Team group chat ("产品研发小群") with 2 declarative apps (team-tasks + group-vote)
	_, _ = k.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_team_dev",
		Name:        "产品研发小群",
		Subtitle:    "3 位成员 · 我的 Mac 助手在群里",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "我", Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, Online: true},
			{ID: "mac-assistant", Name: "我的 Mac 助手", Kind: domain.ActorBot, OwnerUserID: "u_me", DeliveryScope: domain.ScopeAllMessages, AppCapability: domain.AppCapManage, OwnerApprovalRequired: true, Online: true},
		},
	})
	_, _ = k.InstallApp(ctx, "ws_default", "room_team_dev", "u_me", domain.ActorHuman, teamTasksSpec)
	_, _ = k.InstallApp(ctx, "ws_default", "room_team_dev", "u_me", domain.ActorHuman, groupVoteSpec)
	evs, _, _ := k.PostChatMessage(ctx, kernel.PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_team_dev",
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		Text:        "刚刚测试发现 iOS 在弱网重连后登录态偶尔会超时，大家记得今天排查跟进一下",
	})
	if len(evs) > 0 {
		_, _ = k.UpsertAppEntityByBot(ctx, "ws_default", "room_team_dev", "team-tasks", "mac-assistant", domain.AppEntity{
			EntityID:    "tt-1",
			CreatorID:   "u_alice",
			CreatorName: "Alice",
			Status:      "待处理",
			Fields:      map[string]any{"title": "排查 iOS 弱网重连后登录态偶发超时问题", "assignee": "Alice 提出"},
			SourceSeq:   evs[0].Seq,
		}, "已收录到「群待办清单」")
	}
	_, _ = k.UpsertAppEntityByBot(ctx, "ws_default", "room_team_dev", "group-vote", "mac-assistant", domain.AppEntity{
		EntityID:    "gv-1",
		CreatorID:   "u_me",
		CreatorName: "我",
		Status:      "进行中",
		Fields:      map[string]any{"title": "下周架构评审时间投票", "summary": "周三 14:00 (2票)"},
	}, "")
	_, _, _ = k.PostChatMessage(ctx, kernel.PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_team_dev",
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		Text:        "@我的 Mac 助手 帮我查一下最近一次构建日志有没有报错",
	})

	// 4. Casual life group ("周末闲置与露营群") with 3 dual-track apps (secondhand-board + camp-split + ext-camp-map)
	_, _ = k.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_weekend",
		Name:        "周末闲置与露营群",
		Subtitle:    "6 位朋友",
		Members: []domain.RoomMember{
			{ID: "u_me", Name: "我", Kind: domain.ActorHuman, IsAdmin: true, Online: true},
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, Online: true},
			{ID: "u_bob", Name: "Bob", Kind: domain.ActorHuman, Online: true},
			{ID: "mac-assistant", Name: "我的 Mac 助手", Kind: domain.ActorBot, OwnerUserID: "u_me", DeliveryScope: domain.ScopeAllMessages, AppCapability: domain.AppCapWriteOnly, OwnerApprovalRequired: true, Online: true},
		},
	})
	_, _ = k.InstallApp(ctx, "ws_default", "room_weekend", "u_me", domain.ActorHuman, secondhandSpec)
	_, _ = k.InstallApp(ctx, "ws_default", "room_weekend", "u_me", domain.ActorHuman, campSplitSpec)
	_, _ = k.InstallApp(ctx, "ws_default", "room_weekend", "u_me", domain.ActorHuman, extCampMapSpec)
	shEvs, _, _ := k.PostChatMessage(ctx, kernel.PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_weekend",
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		Text:        "出九五新 HHKB 双模静音版 1350元 箱说全顺丰包邮，想要的群里说一声",
	})
	if len(shEvs) > 0 {
		_, _ = k.UpsertAppEntityByBot(ctx, "ws_default", "room_weekend", "secondhand-board", "mac-assistant", domain.AppEntity{
			EntityID:    "sh-1",
			CreatorID:   "u_alice",
			CreatorName: "Alice",
			Status:      "在售",
			Fields:      map[string]any{"title": "九五新 HHKB 双模静音版（箱说全顺丰包邮）", "price_cny": "¥1350", "condition": "Alice 发布"},
			SourceSeq:   shEvs[0].Seq,
		}, "已收录到「闲置清单」· ¥1350")
	}
	_, _ = k.UpsertAppEntityByBot(ctx, "ws_default", "room_weekend", "camp-split", "mac-assistant", domain.AppEntity{
		EntityID:    "cs-1",
		CreatorID:   "u_bob",
		CreatorName: "Bob",
		Status:      "待结算",
		Fields:      map[string]any{"title": "天幕与营地灯具租金", "amount_cny": "¥240", "payer": "Bob 垫付"},
	}, "")
}

func loadRegistrySpec(relPath string, fallback domain.AppSpec) domain.AppSpec {
	raw, err := os.ReadFile(filepath.Clean(relPath))
	if err != nil {
		return fallback
	}
	var spec domain.AppSpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return fallback
	}
	return spec
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func parseRateLimitFromEnv() api.RateLimitConfig {
	enabled := parseEnvBool("OPENIM_RL_ENABLED", true)
	trustProxy := parseEnvBool("OPENIM_TRUST_PROXY", false)
	return api.RateLimitConfig{
		Enabled:    api.BoolPtr(enabled),
		RPS:        parseEnvFloat("OPENIM_RL_RPS", 60),
		Burst:      parseEnvInt("OPENIM_RL_BURST", 120),
		AuthRPS:    parseEnvFloat("OPENIM_RL_AUTH_RPS", 15),
		AuthBurst:  parseEnvInt("OPENIM_RL_AUTH_BURST", 30),
		WSFPS:      parseEnvFloat("OPENIM_RL_WS_FPS", 30),
		WSBurst:    parseEnvInt("OPENIM_RL_WS_BURST", 60),
		TrustProxy: trustProxy,
	}
}

func parseEnvBool(k string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(k)))
	if v == "" {
		return def
	}
	switch v {
	case "false", "0", "no", "off":
		return false
	case "true", "1", "yes", "on":
		return true
	default:
		return def
	}
}

func parseEnvInt(k string, def int) int {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func parseEnvFloat(k string, def float64) float64 {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func parseEnvCSV(k string) []string {
	raw := strings.TrimSpace(os.Getenv(k))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
