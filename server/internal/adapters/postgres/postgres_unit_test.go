package postgres

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func TestSchemaSQLIntegrity(t *testing.T) {
	requiredTables := []string{
		"rooms",
		"room_events",
		"event_idempotency",
		"user_pts_counters",
		"user_pts",
		"read_watermarks",
		"bots",
		"bot_ack_cursors",
		"user_delegations",
		"app_snapshots",
		"users",
		"refresh_sessions",
		"friend_requests",
		"contact_relations",
		"room_preferences",
	}
	for _, tbl := range requiredTables {
		needle := "CREATE TABLE IF NOT EXISTS " + tbl
		if !strings.Contains(schemaSQL, needle) {
			t.Fatalf("schema.sql missing %q", needle)
		}
	}

	requiredIndexes := []string{
		"idx_rooms_invite_lookup",
		"idx_bots_owner",
		"idx_bots_key_hash",
		"idx_delegations_key_hash",
		"idx_app_snapshots_stack",
		"idx_users_username_unique",
		"idx_refresh_sessions_token_hash",
		"idx_refresh_sessions_user_id",
		"idx_friend_requests_from",
		"idx_friend_requests_to",
	}
	for _, idx := range requiredIndexes {
		if !strings.Contains(schemaSQL, idx) {
			t.Fatalf("schema.sql missing index %q", idx)
		}
	}
	if !strings.Contains(schemaSQL, "message_a2ui") {
		t.Fatalf("schema.sql missing rooms.message_a2ui column")
	}
	if !strings.Contains(schemaSQL, "pinned_messages") {
		t.Fatalf("schema.sql missing rooms.pinned_messages column")
	}
}

func TestHelpers(t *testing.T) {
	got := dedupSortedHumanIDs([]domain.RoomMember{
		{ID: "u_bob", Kind: domain.ActorHuman},
		{ID: "bot_1", Kind: domain.ActorBot},
		{ID: "", Kind: domain.ActorHuman},
		{ID: "sys_1", Kind: domain.ActorSystem},
		{ID: "u_alice", Kind: domain.ActorHuman},
		{ID: "u_bob", Kind: domain.ActorHuman},
		{ID: "u_carol", Kind: domain.ActorHuman},
	})
	want := []string{"u_alice", "u_bob", "u_carol"}
	if !slices.Equal(got, want) {
		t.Fatalf("dedupSortedHumanIDs got %v, want %v", got, want)
	}

	if gotNil := dedupSortedHumanIDs(nil); gotNil != nil {
		t.Fatalf("expected nil for empty members, got %v", gotNil)
	}

	if !isUniqueViolation(&pgconn.PgError{Code: sqlStateUniqueViolation}) {
		t.Fatalf("expected isUniqueViolation=true for SQLSTATE 23505")
	}
	wrapped := fmt.Errorf("insert user: %w", &pgconn.PgError{Code: sqlStateUniqueViolation})
	if !isUniqueViolation(wrapped) {
		t.Fatalf("expected isUniqueViolation=true for wrapped SQLSTATE 23505")
	}
	if isUniqueViolation(&pgconn.PgError{Code: "23503"}) {
		t.Fatalf("expected isUniqueViolation=false for SQLSTATE 23503")
	}
	if isUniqueViolation(errors.New("plain error")) {
		t.Fatalf("expected isUniqueViolation=false for non-PgError")
	}
}
