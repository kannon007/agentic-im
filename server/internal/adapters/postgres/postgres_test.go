package postgres_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	_ "github.com/kannon007/agentic-im/server/internal/adapters/memory"
	pgadapter "github.com/kannon007/agentic-im/server/internal/adapters/postgres"
	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/kernel"
	"github.com/kannon007/agentic-im/server/internal/ports"
	"github.com/kannon007/agentic-im/server/internal/ports/porttest"
)

var testSchemaSeq atomic.Uint64

func requireTestPostgresDSN(t *testing.T) string {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("OPENIM_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("OPENIM_TEST_POSTGRES_DSN not set; skipping real PostgreSQL test")
	}
	return dsn
}

func newIsolatedSchema(t *testing.T, dsn string) string {
	t.Helper()
	seq := testSchemaSeq.Add(1)
	schema := fmt.Sprintf("openim_test_%d_%d", time.Now().UnixNano(), seq)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Logf("cleanup connect failed for schema %s: %v", schema, err)
			return
		}
		defer func() { _ = conn.Close(ctx) }()
		if _, err := conn.Exec(ctx, `DROP SCHEMA IF EXISTS `+pgx.Identifier{schema}.Sanitize()+` CASCADE`); err != nil {
			t.Logf("cleanup drop schema %s failed: %v", schema, err)
		}
	})
	return schema
}

func TestPostgresDriverAliasesRegistered(t *testing.T) {
	ctx := context.Background()
	t.Setenv("OPENIM_POSTGRES_DSN", "")
	t.Setenv("DATABASE_URL", "")

	for _, name := range []string{"postgres", "postgresql", "pgsql", "POSTGRES"} {
		_, err := ports.OpenStore(ctx, name)
		if err == nil {
			t.Fatalf("OpenStore(%q) unexpectedly succeeded with empty DSN", name)
		}
		if strings.Contains(err.Error(), "is not registered") {
			t.Fatalf("driver alias %q is not registered: %v", name, err)
		}
	}
}

func TestConfigFromEnvAndValidation(t *testing.T) {
	t.Run("DSNPrecedenceAndDefaults", func(t *testing.T) {
		t.Setenv("OPENIM_POSTGRES_DSN", "")
		t.Setenv("DATABASE_URL", "postgres://openim@localhost:5432/db_fallback")
		t.Setenv("OPENIM_POSTGRES_SCHEMA", "openim_custom")
		t.Setenv("OPENIM_POSTGRES_MAX_CONNS", "40")
		t.Setenv("OPENIM_POSTGRES_MIN_CONNS", "5")
		t.Setenv("OPENIM_POSTGRES_MAX_CONN_LIFETIME", "45m")
		t.Setenv("OPENIM_POSTGRES_MAX_CONN_IDLE_TIME", "10m")
		t.Setenv("OPENIM_POSTGRES_AUTO_MIGRATE", "false")

		cfg, err := pgadapter.ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv failed: %v", err)
		}
		if cfg.DSN != "postgres://openim@localhost:5432/db_fallback" {
			t.Fatalf("unexpected fallback DSN: %s", cfg.DSN)
		}
		if cfg.Schema != "openim_custom" || cfg.MaxConns != 40 || cfg.MinConns != 5 {
			t.Fatalf("unexpected pool config: %+v", cfg)
		}
		if cfg.MaxConnLifetime != 45*time.Minute || cfg.MaxConnIdleTime != 10*time.Minute {
			t.Fatalf("unexpected durations: %+v", cfg)
		}
		if cfg.AutoMigrate == nil || *cfg.AutoMigrate {
			t.Fatalf("expected AutoMigrate=false")
		}

		t.Setenv("OPENIM_POSTGRES_DSN", "postgres://openim@primary:5432/db_primary")
		cfg2, err := pgadapter.ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv override failed: %v", err)
		}
		if cfg2.DSN != "postgres://openim@primary:5432/db_primary" {
			t.Fatalf("expected OPENIM_POSTGRES_DSN precedence, got %s", cfg2.DSN)
		}
	})

	t.Run("MinConnsClampedToMaxConns", func(t *testing.T) {
		t.Setenv("OPENIM_POSTGRES_MAX_CONNS", "4")
		t.Setenv("OPENIM_POSTGRES_MIN_CONNS", "10")
		cfg, err := pgadapter.ConfigFromEnv()
		if err != nil {
			t.Fatalf("ConfigFromEnv failed: %v", err)
		}
		if cfg.MinConns != 4 {
			t.Fatalf("expected MinConns clamped to 4, got %d", cfg.MinConns)
		}
	})

	t.Run("InvalidEnvValues", func(t *testing.T) {
		for _, tc := range []struct {
			key string
			val string
		}{
			{"OPENIM_POSTGRES_MAX_CONNS", "0"},
			{"OPENIM_POSTGRES_MIN_CONNS", "-1"},
			{"OPENIM_POSTGRES_MAX_CONN_LIFETIME", "not-a-duration"},
			{"OPENIM_POSTGRES_MAX_CONN_IDLE_TIME", "0s"},
			{"OPENIM_POSTGRES_AUTO_MIGRATE", "maybe"},
		} {
			t.Run(tc.key, func(t *testing.T) {
				t.Setenv(tc.key, tc.val)
				if _, err := pgadapter.ConfigFromEnv(); err == nil {
					t.Fatalf("expected error for %s=%q", tc.key, tc.val)
				}
			})
		}
	})

	t.Run("SchemaAndDSNValidationAndRedaction", func(t *testing.T) {
		ctx := context.Background()
		if _, err := pgadapter.Open(ctx, pgadapter.Config{DSN: ""}); err == nil {
			t.Fatalf("expected error for empty DSN")
		}
		for _, badSchema := range []string{"bad-schema", "1starts_digit", "a;DROP TABLE users"} {
			if _, err := pgadapter.Open(ctx, pgadapter.Config{
				DSN:    "postgres://openim@127.0.0.1:5432/db",
				Schema: badSchema,
			}); err == nil {
				t.Fatalf("expected error for invalid schema %q", badSchema)
			}
		}

		urlSecret := "s3cr3t_url_pw"
		redactedURL := pgadapter.RedactDSN("postgres://openim:" + urlSecret + "@localhost:5432/openim?sslmode=disable")
		if strings.Contains(redactedURL, urlSecret) || !strings.Contains(redactedURL, "REDACTED") {
			t.Fatalf("RedactDSN failed to mask URL secret: %q", redactedURL)
		}

		kvSecret := "kv_secret_pw"
		redactedKV := pgadapter.RedactDSN("host=localhost port=5432 user=openim password=" + kvSecret + " dbname=openim")
		if strings.Contains(redactedKV, kvSecret) || !strings.Contains(redactedKV, "password=REDACTED") {
			t.Fatalf("RedactDSN failed to mask key=value secret: %q", redactedKV)
		}

		// Parse errors must also redact credentials.
		badSecret := "super_secret_bad_dsn"
		_, err := pgadapter.Open(ctx, pgadapter.Config{
			DSN: "postgres://user:" + badSecret + "@127.0.0.1:99999/openim",
		})
		if err == nil {
			t.Fatalf("expected parse error for invalid port DSN")
		}
		if strings.Contains(err.Error(), badSecret) {
			t.Fatalf("error output leaked DSN secret: %v", err)
		}
	})
}

func TestPostgresEventStoreConformance(t *testing.T) {
	dsn := requireTestPostgresDSN(t)
	porttest.RunEventStoreConformance(t, func(t *testing.T) ports.EventStore {
		t.Helper()
		schema := newIsolatedSchema(t, dsn)
		store, err := pgadapter.Open(context.Background(), pgadapter.Config{
			DSN:    dsn,
			Schema: schema,
		})
		if err != nil {
			t.Fatalf("open postgres store (schema=%s): %v", schema, err)
		}
		return store
	})
}

func TestPostgresPersistenceAcrossReopen(t *testing.T) {
	dsn := requireTestPostgresDSN(t)
	schema := newIsolatedSchema(t, dsn)
	ctx := context.Background()

	s1, err := pgadapter.Open(ctx, pgadapter.Config{DSN: dsn, Schema: schema})
	if err != nil {
		t.Fatalf("open postgres #1: %v", err)
	}
	if err := s1.SaveRoom(ctx, domain.Room{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		Name:        "Persist Room",
		Members: []domain.RoomMember{
			{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "bot_1", Name: "Bot1", Kind: domain.ActorBot, OwnerUserID: "u_alice"},
		},
	}); err != nil {
		t.Fatalf("SaveRoom: %v", err)
	}
	ev1, dedup, err := s1.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		ClientMsgID: "idem-persist-1",
		Kind:        domain.EventChatMessage,
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		CreatedAtMs: 5000,
		Payload:     map[string]any{"text": "survives restart"},
	}, true)
	if err != nil || dedup || ev1.Seq != 1 {
		t.Fatalf("AppendEvent 1 failed: ev=%+v dedup=%v err=%v", ev1, dedup, err)
	}
	ev2, _, err := s1.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		ClientMsgID: "idem-bg-2",
		Kind:        domain.EventAppStatePatched,
		ActorID:     "bot_1",
		ActorKind:   domain.ActorBot,
		OwnerGate:   domain.GateNotApplicable,
		CreatedAtMs: 5001,
		Payload:     map[string]any{"patch": true},
	}, false)
	if err != nil || ev2.Seq != 2 {
		t.Fatalf("AppendEvent 2 failed: ev=%+v err=%v", ev2, err)
	}

	if err := s1.AdvanceReadWatermark(ctx, "ws_1", "room_persist", "u_alice", 1); err != nil {
		t.Fatalf("AdvanceReadWatermark: %v", err)
	}
	if err := s1.SaveBot(ctx, domain.BotAccount{
		BotID:       "bot_1",
		OwnerUserID: "u_alice",
		Name:        "Bot1",
		BotKeyHash:  "hash_persist_bot1",
		Enabled:     true,
	}); err != nil {
		t.Fatalf("SaveBot: %v", err)
	}
	if err := s1.SetBotAckSeq(ctx, "ws_1", "room_persist", "bot_1", 2); err != nil {
		t.Fatalf("SetBotAckSeq: %v", err)
	}
	if err := s1.SaveDelegation(ctx, domain.UserDelegation{
		UserID:            "u_alice",
		AgentID:           "agent_1",
		DelegationKeyHash: "dhash_persist_1",
		Enabled:           true,
		Scopes:            []string{"read:messages", "draft:reply"},
		AllowedRoomIDs:    []string{"room_persist"},
	}); err != nil {
		t.Fatalf("SaveDelegation: %v", err)
	}
	if err := s1.SaveAppSnapshot(ctx, "ws_1", "room_persist", domain.AppSpec{AppID: "tasks", Name: "Tasks v1", Version: 1}); err != nil {
		t.Fatalf("SaveAppSnapshot: %v", err)
	}
	if err := s1.SaveUser(ctx, domain.UserAccount{
		UserID:       "u_persist",
		Username:     "PersistUser",
		DisplayName:  "Persist Name",
		AvatarURL:    "https://example.com/p.png",
		Bio:          "bio text",
		PasswordHash: "pbkdf2-sha256$120000$0011$2233",
		CreatedAtMs:  5000,
		UpdatedAtMs:  5000,
	}); err != nil {
		t.Fatalf("SaveUser: %v", err)
	}
	if err := s1.SaveRefreshSession(ctx, domain.RefreshSession{
		SessionID:   "rs_persist_1",
		UserID:      "u_persist",
		TokenHash:   "rhash_persist_1",
		ExpiresAtMs: 9999999,
		CreatedAtMs: 5000,
	}); err != nil {
		t.Fatalf("SaveRefreshSession: %v", err)
	}
	if err := s1.SaveRoom(ctx, domain.Room{
		WorkspaceID:  "ws_1",
		RoomID:       "room_gov_persist",
		Name:         "Gov Persist",
		OwnerID:      "u_alice",
		Announcement: "Pinned rules",
		InviteCode:   "GOVCODE1",
		Members:      []domain.RoomMember{{ID: "u_alice", Name: "Alice", Kind: domain.ActorHuman, IsAdmin: true}},
	}); err != nil {
		t.Fatalf("SaveRoom gov: %v", err)
	}
	if err := s1.SaveFriendRequest(ctx, domain.FriendRequest{
		RequestID:   "freq_persist_1",
		WorkspaceID: "ws_1",
		FromUserID:  "u_alice",
		ToUserID:    "u_persist",
		Message:     "persist req",
		Status:      domain.FriendReqPending,
		CreatedAtMs: 5002,
		UpdatedAtMs: 5002,
	}); err != nil {
		t.Fatalf("SaveFriendRequest: %v", err)
	}
	if err := s1.SaveContactRelation(ctx, domain.ContactRelation{
		WorkspaceID:  "ws_1",
		OwnerUserID:  "u_alice",
		TargetUserID: "u_persist",
		IsFriend:     true,
		Alias:        "Buddy",
		UpdatedAtMs:  5003,
	}); err != nil {
		t.Fatalf("SaveContactRelation: %v", err)
	}
	if err := s1.SaveRoomPreference(ctx, domain.RoomPreference{
		WorkspaceID: "ws_1",
		UserID:      "u_alice",
		RoomID:      "room_gov_persist",
		Pinned:      true,
		Muted:       true,
		UpdatedAtMs: 5004,
	}); err != nil {
		t.Fatalf("SaveRoomPreference: %v", err)
	}
	_ = s1.Close()

	s2, err := pgadapter.Open(ctx, pgadapter.Config{DSN: dsn, Schema: schema})
	if err != nil {
		t.Fatalf("open postgres #2: %v", err)
	}
	defer func() { _ = s2.Close() }()

	room, ok, err := s2.GetRoom(ctx, "ws_1", "room_persist")
	if err != nil || !ok || room.LastSeq != 2 || room.LastVisibleSeq != 1 {
		t.Fatalf("reopened room mismatch: %+v ok=%v err=%v", room, ok, err)
	}
	evs, err := s2.LoadEvents(ctx, "ws_1", "room_persist", 0, 10)
	if err != nil || len(evs) != 2 || evs[0].Payload["text"] != "survives restart" {
		t.Fatalf("reopened events mismatch: %+v err=%v", evs, err)
	}
	revLatest, revMore, err := s2.LoadEventsBefore(ctx, "ws_1", "room_persist", 0, 1)
	if err != nil || !revMore || len(revLatest) != 1 || revLatest[0].Seq != 2 {
		t.Fatalf("reopened LoadEventsBefore latest mismatch: evs=%+v hasMore=%v err=%v", revLatest, revMore, err)
	}
	dupEv, dedup, err := s2.AppendEvent(ctx, domain.RoomEvent{
		WorkspaceID: "ws_1",
		RoomID:      "room_persist",
		ClientMsgID: "idem-persist-1",
		Kind:        domain.EventChatMessage,
		ActorID:     "u_alice",
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		Payload:     map[string]any{"text": "retry"},
	}, true)
	if err != nil || !dedup || dupEv.Seq != 1 {
		t.Fatalf("reopened idempotency mismatch: ev=%+v dedup=%v err=%v", dupEv, dedup, err)
	}
	pts, nextPts, hasMore, err := s2.ListUserPts(ctx, "u_alice", 0, 10)
	if err != nil || len(pts) != 1 || pts[0].Pts != 1 || nextPts != 1 || hasMore {
		t.Fatalf("reopened user_pts mismatch: pts=%+v next=%d hasMore=%v err=%v", pts, nextPts, hasMore, err)
	}
	wm, ok, err := s2.GetReadWatermark(ctx, "ws_1", "room_persist", "u_alice")
	if err != nil || !ok || wm.ReadVisibleSeq != 1 {
		t.Fatalf("reopened watermark mismatch: %+v ok=%v err=%v", wm, ok, err)
	}
	botByHash, ok, err := s2.GetBotByKeyHash(ctx, "hash_persist_bot1")
	if err != nil || !ok || botByHash.BotID != "bot_1" {
		t.Fatalf("reopened bot by hash mismatch: %+v ok=%v err=%v", botByHash, ok, err)
	}
	ack, err := s2.GetBotAckSeq(ctx, "ws_1", "room_persist", "bot_1")
	if err != nil || ack != 2 {
		t.Fatalf("reopened bot ack mismatch: %d err=%v", ack, err)
	}
	delegByHash, ok, err := s2.GetDelegationByKeyHash(ctx, "dhash_persist_1")
	if err != nil || !ok || delegByHash.AgentID != "agent_1" {
		t.Fatalf("reopened delegation mismatch: %+v ok=%v err=%v", delegByHash, ok, err)
	}
	snap, ok, err := s2.PopAppSnapshot(ctx, "ws_1", "room_persist", "tasks")
	if err != nil || !ok || snap.Version != 1 {
		t.Fatalf("reopened snapshot mismatch: %+v ok=%v err=%v", snap, ok, err)
	}
	uByName, ok, err := s2.GetUserByUsername(ctx, "PERSISTUSER")
	if err != nil || !ok || uByName.UserID != "u_persist" {
		t.Fatalf("reopened GetUserByUsername mismatch: %+v ok=%v err=%v", uByName, ok, err)
	}
	rs, ok, err := s2.GetRefreshSessionByHash(ctx, "rhash_persist_1")
	if err != nil || !ok || rs.SessionID != "rs_persist_1" {
		t.Fatalf("reopened RefreshSession mismatch: %+v ok=%v err=%v", rs, ok, err)
	}
	govRoom, ok, err := s2.GetRoomByInviteCode(ctx, "ws_1", "govcode1")
	if err != nil || !ok || govRoom.RoomID != "room_gov_persist" {
		t.Fatalf("reopened GetRoomByInviteCode mismatch: %+v ok=%v err=%v", govRoom, ok, err)
	}
	fr, ok, err := s2.GetFriendRequest(ctx, "ws_1", "freq_persist_1")
	if err != nil || !ok || fr.Message != "persist req" {
		t.Fatalf("reopened FriendRequest mismatch: %+v ok=%v err=%v", fr, ok, err)
	}
	rel, ok, err := s2.GetContactRelation(ctx, "ws_1", "u_alice", "u_persist")
	if err != nil || !ok || !rel.IsFriend || rel.Alias != "Buddy" {
		t.Fatalf("reopened ContactRelation mismatch: %+v ok=%v err=%v", rel, ok, err)
	}
	pref, ok, err := s2.GetRoomPreference(ctx, "ws_1", "u_alice", "room_gov_persist")
	if err != nil || !ok || !pref.Pinned || !pref.Muted {
		t.Fatalf("reopened RoomPreference mismatch: %+v ok=%v err=%v", pref, ok, err)
	}
}

func TestPostgresConcurrentAppendNoDeadlock(t *testing.T) {
	dsn := requireTestPostgresDSN(t)
	schema := newIsolatedSchema(t, dsn)
	ctx := context.Background()

	store, err := pgadapter.Open(ctx, pgadapter.Config{
		DSN:      dsn,
		Schema:   schema,
		MaxConns: 24,
	})
	if err != nil {
		t.Fatalf("open postgres store: %v", err)
	}
	defer func() { _ = store.Close() }()

	// Opposite member orderings across rooms exercise counter lock ordering under contention.
	forwardMembers := []domain.RoomMember{
		{ID: "u_1", Name: "U1", Kind: domain.ActorHuman},
		{ID: "u_2", Name: "U2", Kind: domain.ActorHuman},
		{ID: "u_3", Name: "U3", Kind: domain.ActorHuman},
		{ID: "u_4", Name: "U4", Kind: domain.ActorHuman},
	}
	reverseMembers := []domain.RoomMember{
		{ID: "u_4", Name: "U4", Kind: domain.ActorHuman},
		{ID: "u_3", Name: "U3", Kind: domain.ActorHuman},
		{ID: "u_2", Name: "U2", Kind: domain.ActorHuman},
		{ID: "u_1", Name: "U1", Kind: domain.ActorHuman},
	}
	rooms := []string{"room_a", "room_b", "room_c", "room_d"}
	for idx, rid := range rooms {
		members := forwardMembers
		if idx%2 == 1 {
			members = reverseMembers
		}
		if err := store.SaveRoom(ctx, domain.Room{
			WorkspaceID: "ws_1",
			RoomID:      rid,
			Name:        rid,
			Members:     members,
		}); err != nil {
			t.Fatalf("SaveRoom %s: %v", rid, err)
		}
	}

	const workers = 20
	const perWorkerUnique = 6
	var wg sync.WaitGroup
	errCh := make(chan error, workers*perWorkerUnique*2)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			rid := rooms[worker%len(rooms)]
			actor := fmt.Sprintf("u_%d", (worker%4)+1)
			for i := 0; i < perWorkerUnique; i++ {
				visible := i%3 != 0
				cmsg := fmt.Sprintf("w%d-m%d", worker, i)
				ev := domain.RoomEvent{
					WorkspaceID: "ws_1",
					RoomID:      rid,
					ClientMsgID: cmsg,
					Kind:        domain.EventChatMessage,
					ActorID:     actor,
					ActorKind:   domain.ActorHuman,
					OwnerGate:   domain.GateNotApplicable,
					CreatedAtMs: time.Now().UnixMilli(),
					Payload:     map[string]any{"text": cmsg},
				}
				first, dedup1, err := store.AppendEvent(ctx, ev, visible)
				if err != nil {
					errCh <- fmt.Errorf("worker %d iter %d append: %w", worker, i, err)
					return
				}
				if dedup1 {
					errCh <- fmt.Errorf("worker %d iter %d expected dedup=false", worker, i)
					return
				}
				// Concurrent/immediate retry with same client_msg_id must return original seq.
				retry, dedup2, err := store.AppendEvent(ctx, ev, visible)
				if err != nil {
					errCh <- fmt.Errorf("worker %d iter %d retry: %w", worker, i, err)
					return
				}
				if !dedup2 || retry.Seq != first.Seq {
					errCh <- fmt.Errorf("worker %d iter %d retry mismatch: got seq=%d dedup=%v want seq=%d",
						worker, i, retry.Seq, dedup2, first.Seq)
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatalf("concurrent append failure: %v", err)
	}

	expectedEventsPerRoom := int64((workers / len(rooms)) * perWorkerUnique)
	expectedVisiblePerRoom := int64((workers / len(rooms)) * (perWorkerUnique - (perWorkerUnique / 3)))
	for _, rid := range rooms {
		evs, err := store.LoadEvents(ctx, "ws_1", rid, 0, 1000)
		if err != nil {
			t.Fatalf("LoadEvents %s: %v", rid, err)
		}
		if int64(len(evs)) != expectedEventsPerRoom {
			t.Fatalf("%s event count=%d want %d", rid, len(evs), expectedEventsPerRoom)
		}
		for i, ev := range evs {
			if ev.Seq != int64(i+1) {
				t.Fatalf("%s non-contiguous seq at index %d: got %d", rid, i, ev.Seq)
			}
		}
	}

	totalExpectedVisible := expectedVisiblePerRoom * int64(len(rooms))
	for _, uid := range []string{"u_1", "u_2", "u_3", "u_4"} {
		pts, _, hasMore, err := store.ListUserPts(ctx, uid, 0, 1000)
		if err != nil {
			t.Fatalf("ListUserPts %s: %v", uid, err)
		}
		if hasMore || int64(len(pts)) != totalExpectedVisible {
			t.Fatalf("user %s pts count=%d hasMore=%v want %d", uid, len(pts), hasMore, totalExpectedVisible)
		}
		for i, e := range pts {
			if e.Pts != int64(i+1) {
				t.Fatalf("user %s pts not strictly monotonic at %d: got %d", uid, i, e.Pts)
			}
		}
	}
}

func TestPostgresOpenFromEnvAndKernelRoundTrip(t *testing.T) {
	dsn := requireTestPostgresDSN(t)
	schema := newIsolatedSchema(t, dsn)
	ctx := context.Background()

	t.Setenv("OPENIM_STORE", "postgres")
	t.Setenv("OPENIM_POSTGRES_DSN", dsn)
	t.Setenv("OPENIM_POSTGRES_SCHEMA", schema)
	t.Setenv("OPENIM_CACHE", "memory")
	t.Setenv("OPENIM_BROKER", "memory")

	drivers1, err := ports.OpenFromEnv(ctx)
	if err != nil {
		t.Fatalf("OpenFromEnv postgres #1: %v", err)
	}
	k1, err := kernel.New(drivers1, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("kernel.New #1: %v", err)
	}

	if err := drivers1.Store.SaveBot(ctx, domain.BotAccount{
		BotID:       "bot_pg",
		OwnerUserID: "u_owner",
		Name:        "PG Bot",
		BotKeyHash:  "pg_bot_hash_1",
		Enabled:     true,
		Online:      true,
	}); err != nil {
		t.Fatalf("SaveBot: %v", err)
	}

	_, err = k1.CreateRoom(ctx, domain.Room{
		WorkspaceID: "ws_default",
		RoomID:      "room_pg",
		Name:        "Postgres E2E Room",
		OwnerID:     "u_owner",
		Members: []domain.RoomMember{
			{ID: "u_owner", Name: "Owner", Kind: domain.ActorHuman, IsAdmin: true},
			{ID: "u_guest", Name: "Guest", Kind: domain.ActorHuman},
			{ID: "bot_pg", Name: "PG Bot", Kind: domain.ActorBot, OwnerUserID: "u_owner", DeliveryScope: domain.ScopeMentionOnly, AppCapability: domain.AppCapManage, OwnerApprovalRequired: true, Online: true},
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	postEvs, _, err := k1.PostChatMessage(ctx, kernel.PostMessageInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_pg",
		ActorID:     "u_guest",
		ActorKind:   domain.ActorHuman,
		ClientMsgID: "guest-msg-1",
		Text:        "@PG Bot please check",
	})
	if err != nil {
		t.Fatalf("PostChatMessage guest: %v", err)
	}
	var gateCardSeq int64
	for _, ev := range postEvs {
		if ev.Kind == domain.EventA2UICardCreated {
			gateCardSeq = ev.Seq
		}
	}
	if gateCardSeq == 0 {
		t.Fatalf("expected Owner-Gate card created for non-owner mention, got %+v", postEvs)
	}
	if _, _, err := k1.AnswerCard(ctx, kernel.AnswerCardInput{
		WorkspaceID: "ws_default",
		RoomID:      "room_pg",
		CardSeq:     gateCardSeq,
		ActorID:     "u_owner",
		Choice:      0,
		ClientMsgID: "owner-approve-1",
	}); err != nil {
		t.Fatalf("AnswerCard owner approve: %v", err)
	}

	specV1 := domain.AppSpec{
		Runtime:              domain.AppRuntimeDeclarative,
		AppID:                "tasks",
		Name:                 "Tasks",
		Version:              1,
		EntityName:           "Task",
		AuthorizedWriterBots: []string{"bot_pg"},
		Fields:               []domain.AppField{{Key: "title", Label: "Title", Type: "string", Required: true}},
		FSM:                  domain.AppFSM{Initial: "open", States: []string{"open", "done"}},
		Surface:              domain.AppSurface{Layout: "list", GroupByField: "status", PrimaryTitleField: "title"},
	}
	if _, err := k1.InstallApp(ctx, "ws_default", "room_pg", "u_owner", domain.ActorHuman, specV1); err != nil {
		t.Fatalf("InstallApp v1: %v", err)
	}
	specV2 := specV1
	specV2.Version = 2
	specV2.Fields = append(specV2.Fields, domain.AppField{Key: "priority", Label: "Priority", Type: "string"})
	if _, _, err := k1.UpgradeApp(ctx, "ws_default", "room_pg", "tasks", "bot_pg", domain.ActorBot, specV2); err != nil {
		t.Fatalf("UpgradeApp v2: %v", err)
	}
	if _, _, err := k1.RollbackApp(ctx, "ws_default", "room_pg", "tasks", "u_owner"); err != nil {
		t.Fatalf("RollbackApp: %v", err)
	}

	_ = k1.Close()
	_ = drivers1.Close()

	drivers2, err := ports.OpenFromEnv(ctx)
	if err != nil {
		t.Fatalf("OpenFromEnv postgres #2: %v", err)
	}
	defer func() { _ = drivers2.Close() }()
	k2, err := kernel.New(drivers2, kernel.Config{MaxHopCount: 6})
	if err != nil {
		t.Fatalf("kernel.New #2: %v", err)
	}
	defer func() { _ = k2.Close() }()

	syncResp, err := k2.SyncRoom(ctx, "ws_default", "room_pg", "u_owner", domain.ActorHuman, 0)
	if err != nil {
		t.Fatalf("SyncRoom after reopen: %v", err)
	}
	if syncResp.Room.Apps["tasks"].Version != 1 {
		t.Fatalf("expected rolled-back tasks app version 1, got %d", syncResp.Room.Apps["tasks"].Version)
	}
	if len(syncResp.Events) < 3 {
		t.Fatalf("expected persisted events >= 3, got %d", len(syncResp.Events))
	}
}
