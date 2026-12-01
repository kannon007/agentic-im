package postgres

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kannon007/agentic-im/server/internal/domain"
	"github.com/kannon007/agentic-im/server/internal/ports"
)

//go:embed schema.sql
var schemaSQL string

const (
	defaultMaxConns        int32 = 25
	defaultMinConns        int32 = 2
	defaultMaxConnLifetime       = 30 * time.Minute
	defaultMaxConnIdleTime       = 5 * time.Minute
	sqlStateUniqueViolation      = "23505"
)

var (
	validSchemaRe   = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)
	kvPasswordRe    = regexp.MustCompile(`(?i)(\bpassword\s*=\s*)('(?:[^'\\]|\\.)*'|[^\s]+)`)
)

// Config configures the PostgreSQL EventStore connection pool and schema bootstrap.
type Config struct {
	DSN             string
	Schema          string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
	// AutoMigrate executes the embedded idempotent DDL inside an advisory lock on Open when nil or true.
	AutoMigrate *bool
}

// Store implements ports.EventStore backed by PostgreSQL using pure-Go jackc/pgx/v5.
type Store struct {
	pool      *pgxpool.Pool
	schema    string
	closeOnce sync.Once
}

var _ ports.EventStore = (*Store)(nil)

// RedactDSN masks credentials in PostgreSQL URLs or libpq key=value connection strings.
func RedactDSN(dsn string) string {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return ""
	}
	if u, err := url.Parse(trimmed); err == nil && (u.Scheme != "" || u.Host != "") {
		if u.User != nil {
			if _, hasPass := u.User.Password(); hasPass {
				u.User = url.UserPassword(u.User.Username(), "REDACTED")
			}
		}
		return u.String()
	}
	return kvPasswordRe.ReplaceAllString(trimmed, "${1}REDACTED")
}

// Open connects to PostgreSQL, configures the pool, optionally runs idempotent schema bootstrap,
// and returns a concurrency-safe ports.EventStore.
func Open(ctx context.Context, cfg Config) (*Store, error) {
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, fmt.Errorf("postgres: OPENIM_POSTGRES_DSN (or DATABASE_URL) is required")
	}

	schema := strings.TrimSpace(cfg.Schema)
	if schema != "" && !validSchemaRe.MatchString(schema) {
		return nil, fmt.Errorf("postgres: invalid schema name %q", schema)
	}

	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse dsn (%s): %s", RedactDSN(dsn), sanitizeErrString(err.Error(), dsn))
	}

	maxConns := cfg.MaxConns
	if maxConns <= 0 {
		maxConns = defaultMaxConns
	}
	minConns := cfg.MinConns
	if minConns <= 0 {
		minConns = defaultMinConns
	}
	if minConns > maxConns {
		minConns = maxConns
	}
	poolCfg.MaxConns = maxConns
	poolCfg.MinConns = minConns

	if cfg.MaxConnLifetime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	} else {
		poolCfg.MaxConnLifetime = defaultMaxConnLifetime
	}
	if cfg.MaxConnIdleTime > 0 {
		poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	} else {
		poolCfg.MaxConnIdleTime = defaultMaxConnIdleTime
	}

	if schema != "" {
		if poolCfg.ConnConfig.RuntimeParams == nil {
			poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
		}
		poolCfg.ConnConfig.RuntimeParams["search_path"] = pgx.Identifier{schema}.Sanitize()
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool (%s): %s", RedactDSN(dsn), sanitizeErrString(err.Error(), dsn))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping (%s): %s", RedactDSN(dsn), sanitizeErrString(err.Error(), dsn))
	}

	store := &Store{
		pool:   pool,
		schema: schema,
	}

	autoMigrate := cfg.AutoMigrate == nil || *cfg.AutoMigrate
	if autoMigrate {
		if err := store.initSchema(ctx); err != nil {
			store.Close()
			return nil, err
		}
	}

	return store, nil
}

func (s *Store) initSchema(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin schema tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	lockScope := s.schema
	if lockScope == "" {
		lockScope = "public"
	}
	// Coordinate concurrent cold starts across replicas so CREATE TABLE/INDEX never races.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('openim_schema_v1:' || $1))`, lockScope); err != nil {
		return fmt.Errorf("postgres: acquire schema lock: %w", err)
	}

	if s.schema != "" {
		quoted := pgx.Identifier{s.schema}.Sanitize()
		if _, err := tx.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS `+quoted); err != nil {
			return fmt.Errorf("postgres: create schema %q: %w", s.schema, err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL search_path TO `+quoted); err != nil {
			return fmt.Errorf("postgres: set search_path %q: %w", s.schema, err)
		}
	}

	// Execute with zero parameters so pgx uses simple query protocol for multi-statement DDL.
	if _, err := tx.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("postgres: apply embedded schema: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit schema tx: %w", err)
	}
	return nil
}

// Ping verifies PostgreSQL connectivity.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("postgres: store is closed")
	}
	return s.pool.Ping(ctx)
}

// Close releases all pooled database connections.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		if s.pool != nil {
			s.pool.Close()
		}
	})
	return nil
}

func normWS(wsID string) string {
	if wsID == "" {
		return "ws_default"
	}
	return wsID
}

func sanitizeErrString(msg, rawDSN string) string {
	if rawDSN == "" {
		return msg
	}
	return strings.ReplaceAll(msg, rawDSN, RedactDSN(rawDSN))
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == sqlStateUniqueViolation
}

func dedupSortedHumanIDs(members []domain.RoomMember) []string {
	if len(members) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(members))
	out := make([]string, 0, len(members))
	for _, m := range members {
		if m.ID == "" || m.Kind != domain.ActorHuman {
			continue
		}
		if _, exists := seen[m.ID]; exists {
			continue
		}
		seen[m.ID] = struct{}{}
		out = append(out, m.ID)
	}
	sort.Strings(out)
	return out
}

func limitPtr(limit int) *int64 {
	if limit <= 0 {
		return nil
	}
	v := int64(limit)
	return &v
}

func marshalJSONRequired(v any) ([]byte, error) {
	return json.Marshal(v)
}

// marshalJSONNullable returns nil (SQL NULL) when include is false so nil maps/slices/pointers
// distinguish SQL NULL from empty JSON arrays/objects.
func marshalJSONNullable(include bool, v any) ([]byte, error) {
	if !include {
		return nil, nil
	}
	return json.Marshal(v)
}

func unmarshalOptionalJSON(raw []byte, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

const roomSelectCols = `workspace_id, room_id, name, subtitle, owner_id, avatar_text, avatar_url,
	announcement, invite_code, dissolved, is_dm, members, apps, app_entities, last_seq, last_visible_seq`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRoom(row rowScanner) (domain.Room, error) {
	var r domain.Room
	var membersRaw, appsRaw, appEntitiesRaw []byte
	err := row.Scan(
		&r.WorkspaceID,
		&r.RoomID,
		&r.Name,
		&r.Subtitle,
		&r.OwnerID,
		&r.AvatarText,
		&r.AvatarURL,
		&r.Announcement,
		&r.InviteCode,
		&r.Dissolved,
		&r.IsDM,
		&membersRaw,
		&appsRaw,
		&appEntitiesRaw,
		&r.LastSeq,
		&r.LastVisibleSeq,
	)
	if err != nil {
		return domain.Room{}, err
	}
	if err := unmarshalOptionalJSON(membersRaw, &r.Members); err != nil {
		return domain.Room{}, fmt.Errorf("decode room members: %w", err)
	}
	if err := unmarshalOptionalJSON(appsRaw, &r.Apps); err != nil {
		return domain.Room{}, fmt.Errorf("decode room apps: %w", err)
	}
	if err := unmarshalOptionalJSON(appEntitiesRaw, &r.AppEntities); err != nil {
		return domain.Room{}, fmt.Errorf("decode room app_entities: %w", err)
	}
	if r.Apps == nil {
		r.Apps = make(map[string]domain.AppSpec)
	}
	if r.AppEntities == nil {
		r.AppEntities = make(map[string][]domain.AppEntity)
	}
	return r, nil
}

const eventSelectCols = `workspace_id, room_id, seq, event_id, client_msg_id, closes_stream_id,
	kind, actor_id, actor_name, actor_kind, via_agent_id, mentioned_ids, owner_gate,
	hop_count, reply_to_seq, micro_capsule, created_at_ms, payload`

func scanRoomEvent(row rowScanner) (domain.RoomEvent, error) {
	var ev domain.RoomEvent
	var mentionedRaw, microRaw, payloadRaw []byte
	var kind, actorKind, ownerGate string
	err := row.Scan(
		&ev.WorkspaceID,
		&ev.RoomID,
		&ev.Seq,
		&ev.EventID,
		&ev.ClientMsgID,
		&ev.ClosesStreamID,
		&kind,
		&ev.ActorID,
		&ev.ActorName,
		&actorKind,
		&ev.ViaAgentID,
		&mentionedRaw,
		&ownerGate,
		&ev.HopCount,
		&ev.ReplyToSeq,
		&microRaw,
		&ev.CreatedAtMs,
		&payloadRaw,
	)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	ev.Kind = domain.EventKind(kind)
	ev.ActorKind = domain.ActorKind(actorKind)
	ev.OwnerGate = domain.OwnerGateStatus(ownerGate)
	if err := unmarshalOptionalJSON(mentionedRaw, &ev.MentionedIDs); err != nil {
		return domain.RoomEvent{}, fmt.Errorf("decode mentioned_ids: %w", err)
	}
	if err := unmarshalOptionalJSON(microRaw, &ev.MicroCapsule); err != nil {
		return domain.RoomEvent{}, fmt.Errorf("decode micro_capsule: %w", err)
	}
	if err := unmarshalOptionalJSON(payloadRaw, &ev.Payload); err != nil {
		return domain.RoomEvent{}, fmt.Errorf("decode event payload: %w", err)
	}
	return ev, nil
}

func (s *Store) SaveRoom(ctx context.Context, room domain.Room) error {
	room.WorkspaceID = normWS(room.WorkspaceID)
	members := room.Members
	if members == nil {
		members = []domain.RoomMember{}
	}
	apps := room.Apps
	if apps == nil {
		apps = make(map[string]domain.AppSpec)
	}
	appEntities := room.AppEntities
	if appEntities == nil {
		appEntities = make(map[string][]domain.AppEntity)
	}

	membersRaw, err := marshalJSONRequired(members)
	if err != nil {
		return err
	}
	appsRaw, err := marshalJSONRequired(apps)
	if err != nil {
		return err
	}
	appEntitiesRaw, err := marshalJSONRequired(appEntities)
	if err != nil {
		return err
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO rooms (
			workspace_id, room_id, name, subtitle, owner_id, avatar_text, avatar_url,
			announcement, invite_code, dissolved, is_dm, members, apps, app_entities,
			last_seq, last_visible_seq, updated_at_ms
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12, $13, $14,
			$15, $16, $17
		)
		ON CONFLICT (workspace_id, room_id) DO UPDATE SET
			name             = EXCLUDED.name,
			subtitle         = EXCLUDED.subtitle,
			owner_id         = EXCLUDED.owner_id,
			avatar_text      = EXCLUDED.avatar_text,
			avatar_url       = EXCLUDED.avatar_url,
			announcement     = EXCLUDED.announcement,
			invite_code      = EXCLUDED.invite_code,
			dissolved        = EXCLUDED.dissolved,
			is_dm            = EXCLUDED.is_dm,
			members          = EXCLUDED.members,
			apps             = EXCLUDED.apps,
			app_entities     = EXCLUDED.app_entities,
			last_seq         = EXCLUDED.last_seq,
			last_visible_seq = EXCLUDED.last_visible_seq,
			updated_at_ms    = EXCLUDED.updated_at_ms
	`,
		room.WorkspaceID, room.RoomID, room.Name, room.Subtitle, room.OwnerID, room.AvatarText, room.AvatarURL,
		room.Announcement, room.InviteCode, room.Dissolved, room.IsDM, membersRaw, appsRaw, appEntitiesRaw,
		room.LastSeq, room.LastVisibleSeq, time.Now().UnixMilli(),
	)
	return err
}

func (s *Store) GetRoom(ctx context.Context, wsID, roomID string) (domain.Room, bool, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+roomSelectCols+` FROM rooms WHERE workspace_id = $1 AND room_id = $2`,
		normWS(wsID), roomID,
	)
	r, err := scanRoom(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Room{}, false, nil
	}
	if err != nil {
		return domain.Room{}, false, err
	}
	return r, true, nil
}

func (s *Store) ListRooms(ctx context.Context, wsID string) ([]domain.Room, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+roomSelectCols+` FROM rooms WHERE workspace_id = $1 ORDER BY room_id ASC`, normWS(wsID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Room, 0)
	for rows.Next() {
		r, err := scanRoom(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) GetRoomByInviteCode(ctx context.Context, wsID, inviteCode string) (domain.Room, bool, error) {
	code := strings.TrimSpace(inviteCode)
	if code == "" {
		return domain.Room{}, false, nil
	}
	row := s.pool.QueryRow(ctx, `
		SELECT `+roomSelectCols+`
		FROM rooms
		WHERE workspace_id = $1
		  AND dissolved = FALSE
		  AND invite_code <> ''
		  AND LOWER(invite_code) = LOWER($2)
		ORDER BY room_id ASC
		LIMIT 1
	`, normWS(wsID), code)
	r, err := scanRoom(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Room{}, false, nil
	}
	if err != nil {
		return domain.Room{}, false, err
	}
	return r, true, nil
}

func (s *Store) AppendEvent(ctx context.Context, ev domain.RoomEvent, visible bool) (domain.RoomEvent, bool, error) {
	ev.WorkspaceID = normWS(ev.WorkspaceID)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the room row first so sequence allocation and idempotency checks serialize per room.
	var membersRaw []byte
	var lastSeq, lastVisibleSeq int64
	err = tx.QueryRow(ctx, `
		SELECT members, last_seq, last_visible_seq
		FROM rooms
		WHERE workspace_id = $1 AND room_id = $2
		FOR UPDATE
	`, ev.WorkspaceID, ev.RoomID).Scan(&membersRaw, &lastSeq, &lastVisibleSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RoomEvent{}, false, domain.ErrRoomNotFound
	}
	if err != nil {
		return domain.RoomEvent{}, false, err
	}

	if ev.ClientMsgID != "" {
		var existingSeq int64
		err := tx.QueryRow(ctx, `
			SELECT seq
			FROM event_idempotency
			WHERE workspace_id = $1 AND room_id = $2 AND actor_id = $3 AND client_msg_id = $4
		`, ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID).Scan(&existingSeq)
		if err == nil {
			existingRow := tx.QueryRow(ctx, `
				SELECT `+eventSelectCols+`
				FROM room_events
				WHERE workspace_id = $1 AND room_id = $2 AND seq = $3
			`, ev.WorkspaceID, ev.RoomID, existingSeq)
			existingEv, err := scanRoomEvent(existingRow)
			if err != nil {
				return domain.RoomEvent{}, false, err
			}
			return existingEv, true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return domain.RoomEvent{}, false, err
		}
	}

	var members []domain.RoomMember
	if err := unmarshalOptionalJSON(membersRaw, &members); err != nil {
		return domain.RoomEvent{}, false, fmt.Errorf("decode room members: %w", err)
	}

	lastSeq++
	ev.Seq = lastSeq
	if ev.EventID == "" {
		ev.EventID = fmt.Sprintf("%s-%d", ev.RoomID, ev.Seq)
	}
	if ev.CreatedAtMs == 0 {
		ev.CreatedAtMs = time.Now().UnixMilli()
	}
	if visible {
		lastVisibleSeq = ev.Seq
	}

	if _, err := tx.Exec(ctx, `
		UPDATE rooms
		SET last_seq = $1, last_visible_seq = $2, updated_at_ms = $3
		WHERE workspace_id = $4 AND room_id = $5
	`, lastSeq, lastVisibleSeq, time.Now().UnixMilli(), ev.WorkspaceID, ev.RoomID); err != nil {
		return domain.RoomEvent{}, false, err
	}

	mentionedRaw, err := marshalJSONNullable(ev.MentionedIDs != nil, ev.MentionedIDs)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	microRaw, err := marshalJSONNullable(ev.MicroCapsule != nil, ev.MicroCapsule)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}
	payloadRaw, err := marshalJSONNullable(ev.Payload != nil, ev.Payload)
	if err != nil {
		return domain.RoomEvent{}, false, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO room_events (
			workspace_id, room_id, seq, event_id, client_msg_id, closes_stream_id,
			kind, actor_id, actor_name, actor_kind, via_agent_id, mentioned_ids,
			owner_gate, hop_count, reply_to_seq, micro_capsule, created_at_ms, payload, visible
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12,
			$13, $14, $15, $16, $17, $18, $19
		)
	`,
		ev.WorkspaceID, ev.RoomID, ev.Seq, ev.EventID, ev.ClientMsgID, ev.ClosesStreamID,
		string(ev.Kind), ev.ActorID, ev.ActorName, string(ev.ActorKind), ev.ViaAgentID, mentionedRaw,
		string(ev.OwnerGate), ev.HopCount, ev.ReplyToSeq, microRaw, ev.CreatedAtMs, payloadRaw, visible,
	); err != nil {
		return domain.RoomEvent{}, false, err
	}

	if ev.ClientMsgID != "" {
		if _, err := tx.Exec(ctx, `
			INSERT INTO event_idempotency (workspace_id, room_id, actor_id, client_msg_id, seq, created_at_ms)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, ev.WorkspaceID, ev.RoomID, ev.ActorID, ev.ClientMsgID, ev.Seq, ev.CreatedAtMs); err != nil {
			return domain.RoomEvent{}, false, err
		}
	}

	if visible {
		humanIDs := dedupSortedHumanIDs(members)
		if len(humanIDs) > 0 {
			// Lexicographic ordering prevents cross-room lock cycles on user_pts_counters.
			if _, err := tx.Exec(ctx, `
				WITH bumped AS (
					INSERT INTO user_pts_counters (user_id, last_pts)
					SELECT uid, 1
					FROM unnest($1::text[]) AS uid
					ORDER BY uid
					ON CONFLICT (user_id)
					DO UPDATE SET last_pts = user_pts_counters.last_pts + 1
					RETURNING user_id, last_pts
				)
				INSERT INTO user_pts (user_id, pts, workspace_id, room_id, last_visible_seq, last_seq, updated_at_ms)
				SELECT user_id, last_pts, $2, $3, $4, $5, $6
				FROM bumped
			`, humanIDs, ev.WorkspaceID, ev.RoomID, lastVisibleSeq, lastSeq, ev.CreatedAtMs); err != nil {
				return domain.RoomEvent{}, false, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.RoomEvent{}, false, err
	}
	return ev, false, nil
}

func (s *Store) LoadEvents(ctx context.Context, wsID, roomID string, afterSeq int64, limit int) ([]domain.RoomEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+eventSelectCols+`
		FROM room_events
		WHERE workspace_id = $1 AND room_id = $2 AND seq > $3
		ORDER BY seq ASC
		LIMIT $4
	`, normWS(wsID), roomID, afterSeq, limitPtr(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RoomEvent, 0)
	for rows.Next() {
		ev, err := scanRoomEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) LoadEventsBefore(ctx context.Context, wsID, roomID string, beforeSeq int64, limit int) ([]domain.RoomEvent, bool, error) {
	wsID = normWS(wsID)
	var fetchLimit *int64
	if limit > 0 {
		v := int64(limit) + 1
		fetchLimit = &v
	}

	var (
		rows pgx.Rows
		err  error
	)
	if beforeSeq > 0 {
		rows, err = s.pool.Query(ctx, `
			SELECT `+eventSelectCols+`
			FROM room_events
			WHERE workspace_id = $1 AND room_id = $2 AND seq < $3
			ORDER BY seq DESC
			LIMIT $4
		`, wsID, roomID, beforeSeq, fetchLimit)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT `+eventSelectCols+`
			FROM room_events
			WHERE workspace_id = $1 AND room_id = $2
			ORDER BY seq DESC
			LIMIT $3
		`, wsID, roomID, fetchLimit)
	}
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	out := make([]domain.RoomEvent, 0)
	for rows.Next() {
		ev, err := scanRoomEvent(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	hasMore := false
	if limit > 0 && len(out) > limit {
		hasMore = true
		out = out[:limit]
	}
	slices.Reverse(out)
	return out, hasMore, nil
}

func (s *Store) ListUserPts(ctx context.Context, userID string, afterPts int64, limit int) ([]domain.UserPtsEntry, int64, bool, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT user_id, pts, workspace_id, room_id, last_visible_seq, last_seq, updated_at_ms
		FROM user_pts
		WHERE user_id = $1 AND pts > $2
		ORDER BY pts ASC
		LIMIT $3
	`, userID, afterPts, limit+1)
	if err != nil {
		return nil, afterPts, false, err
	}
	defer rows.Close()

	entries := make([]domain.UserPtsEntry, 0, min(limit, 16))
	hasMore := false
	for rows.Next() {
		var e domain.UserPtsEntry
		if err := rows.Scan(
			&e.UserID,
			&e.Pts,
			&e.WorkspaceID,
			&e.RoomID,
			&e.LastVisibleSeq,
			&e.LastSeq,
			&e.UpdatedAtMs,
		); err != nil {
			return nil, afterPts, false, err
		}
		if len(entries) == limit {
			hasMore = true
			break
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, afterPts, false, err
	}

	nextPts := afterPts
	if len(entries) > 0 {
		nextPts = entries[len(entries)-1].Pts
	}
	return entries, nextPts, hasMore, nil
}

func (s *Store) AdvanceReadWatermark(ctx context.Context, wsID, roomID, userID string, readVisibleSeq int64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO read_watermarks (workspace_id, room_id, user_id, read_visible_seq, updated_at_ms)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (workspace_id, room_id, user_id) DO UPDATE SET
			read_visible_seq = EXCLUDED.read_visible_seq,
			updated_at_ms    = EXCLUDED.updated_at_ms
		WHERE EXCLUDED.read_visible_seq > read_watermarks.read_visible_seq
	`, normWS(wsID), roomID, userID, readVisibleSeq, time.Now().UnixMilli())
	return err
}

func (s *Store) GetReadWatermark(ctx context.Context, wsID, roomID, userID string) (domain.ReadWatermark, bool, error) {
	var wm domain.ReadWatermark
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, room_id, user_id, read_visible_seq, updated_at_ms
		FROM read_watermarks
		WHERE workspace_id = $1 AND room_id = $2 AND user_id = $3
	`, normWS(wsID), roomID, userID).Scan(
		&wm.WorkspaceID,
		&wm.RoomID,
		&wm.UserID,
		&wm.ReadVisibleSeq,
		&wm.UpdatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ReadWatermark{}, false, nil
	}
	if err != nil {
		return domain.ReadWatermark{}, false, err
	}
	return wm, true, nil
}

const botSelectCols = `bot_id, owner_user_id, name, bot_key_hash, enabled, online,
	owner_approval_required, created_at_ms, updated_at_ms`

func scanBot(row rowScanner) (domain.BotAccount, error) {
	var b domain.BotAccount
	err := row.Scan(
		&b.BotID,
		&b.OwnerUserID,
		&b.Name,
		&b.BotKeyHash,
		&b.Enabled,
		&b.Online,
		&b.OwnerApprovalRequired,
		&b.CreatedAtMs,
		&b.UpdatedAtMs,
	)
	return b, err
}

func (s *Store) SaveBot(ctx context.Context, bot domain.BotAccount) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO bots (
			bot_id, owner_user_id, name, bot_key_hash, enabled, online,
			owner_approval_required, created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (bot_id) DO UPDATE SET
			owner_user_id           = EXCLUDED.owner_user_id,
			name                    = EXCLUDED.name,
			bot_key_hash            = EXCLUDED.bot_key_hash,
			enabled                 = EXCLUDED.enabled,
			online                  = EXCLUDED.online,
			owner_approval_required = EXCLUDED.owner_approval_required,
			created_at_ms           = EXCLUDED.created_at_ms,
			updated_at_ms           = EXCLUDED.updated_at_ms
	`,
		bot.BotID, bot.OwnerUserID, bot.Name, bot.BotKeyHash, bot.Enabled, bot.Online,
		bot.OwnerApprovalRequired, bot.CreatedAtMs, bot.UpdatedAtMs,
	)
	return err
}

func (s *Store) GetBot(ctx context.Context, botID string) (domain.BotAccount, bool, error) {
	b, err := scanBot(s.pool.QueryRow(ctx, `SELECT `+botSelectCols+` FROM bots WHERE bot_id = $1`, botID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BotAccount{}, false, nil
	}
	if err != nil {
		return domain.BotAccount{}, false, err
	}
	return b, true, nil
}

func (s *Store) GetBotByKeyHash(ctx context.Context, keyHash string) (domain.BotAccount, bool, error) {
	if keyHash == "" {
		return domain.BotAccount{}, false, nil
	}
	b, err := scanBot(s.pool.QueryRow(ctx, `SELECT `+botSelectCols+` FROM bots WHERE bot_key_hash = $1`, keyHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BotAccount{}, false, nil
	}
	if err != nil {
		return domain.BotAccount{}, false, err
	}
	return b, true, nil
}

func (s *Store) ListBotsByOwner(ctx context.Context, ownerUserID string) ([]domain.BotAccount, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+botSelectCols+` FROM bots WHERE owner_user_id = $1 ORDER BY bot_id ASC`, ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.BotAccount, 0)
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) DeleteBot(ctx context.Context, botID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM bots WHERE bot_id = $1`, botID)
	return err
}

func (s *Store) GetBotAckSeq(ctx context.Context, wsID, roomID, botID string) (int64, error) {
	var ackSeq int64
	err := s.pool.QueryRow(ctx, `
		SELECT ack_seq
		FROM bot_ack_cursors
		WHERE workspace_id = $1 AND room_id = $2 AND bot_id = $3
	`, normWS(wsID), roomID, botID).Scan(&ackSeq)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return ackSeq, nil
}

func (s *Store) SetBotAckSeq(ctx context.Context, wsID, roomID, botID string, seq int64) error {
	if seq <= 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO bot_ack_cursors (workspace_id, room_id, bot_id, ack_seq)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (workspace_id, room_id, bot_id) DO UPDATE SET
			ack_seq = EXCLUDED.ack_seq
		WHERE EXCLUDED.ack_seq > bot_ack_cursors.ack_seq
	`, normWS(wsID), roomID, botID, seq)
	return err
}

const delegationSelectCols = `user_id, agent_id, delegation_key_hash, enabled, scopes, allowed_room_ids,
	created_at_ms, updated_at_ms`

func scanDelegation(row rowScanner) (domain.UserDelegation, error) {
	var d domain.UserDelegation
	var scopesRaw, allowedRaw []byte
	err := row.Scan(
		&d.UserID,
		&d.AgentID,
		&d.DelegationKeyHash,
		&d.Enabled,
		&scopesRaw,
		&allowedRaw,
		&d.CreatedAtMs,
		&d.UpdatedAtMs,
	)
	if err != nil {
		return domain.UserDelegation{}, err
	}
	if err := unmarshalOptionalJSON(scopesRaw, &d.Scopes); err != nil {
		return domain.UserDelegation{}, fmt.Errorf("decode delegation scopes: %w", err)
	}
	if err := unmarshalOptionalJSON(allowedRaw, &d.AllowedRoomIDs); err != nil {
		return domain.UserDelegation{}, fmt.Errorf("decode delegation allowed_room_ids: %w", err)
	}
	return d, nil
}

func (s *Store) SaveDelegation(ctx context.Context, d domain.UserDelegation) error {
	if err := domain.ValidateDelegationScopes(d.Scopes); err != nil {
		return err
	}
	scopesRaw, err := marshalJSONRequired(d.Scopes)
	if err != nil {
		return err
	}
	allowedRaw, err := marshalJSONNullable(d.AllowedRoomIDs != nil, d.AllowedRoomIDs)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO user_delegations (
			user_id, agent_id, delegation_key_hash, enabled, scopes, allowed_room_ids,
			created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id, agent_id) DO UPDATE SET
			delegation_key_hash = EXCLUDED.delegation_key_hash,
			enabled             = EXCLUDED.enabled,
			scopes              = EXCLUDED.scopes,
			allowed_room_ids    = EXCLUDED.allowed_room_ids,
			created_at_ms       = EXCLUDED.created_at_ms,
			updated_at_ms       = EXCLUDED.updated_at_ms
	`,
		d.UserID, d.AgentID, d.DelegationKeyHash, d.Enabled, scopesRaw, allowedRaw,
		d.CreatedAtMs, d.UpdatedAtMs,
	)
	return err
}

func (s *Store) GetDelegation(ctx context.Context, userID, agentID string) (domain.UserDelegation, bool, error) {
	d, err := scanDelegation(s.pool.QueryRow(ctx, `
		SELECT `+delegationSelectCols+` FROM user_delegations WHERE user_id = $1 AND agent_id = $2
	`, userID, agentID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserDelegation{}, false, nil
	}
	if err != nil {
		return domain.UserDelegation{}, false, err
	}
	return d, true, nil
}

func (s *Store) GetDelegationByKeyHash(ctx context.Context, keyHash string) (domain.UserDelegation, bool, error) {
	if keyHash == "" {
		return domain.UserDelegation{}, false, nil
	}
	d, err := scanDelegation(s.pool.QueryRow(ctx, `
		SELECT `+delegationSelectCols+` FROM user_delegations WHERE delegation_key_hash = $1
	`, keyHash))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserDelegation{}, false, nil
	}
	if err != nil {
		return domain.UserDelegation{}, false, err
	}
	return d, true, nil
}

func (s *Store) ListDelegationsByUser(ctx context.Context, userID string) ([]domain.UserDelegation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+delegationSelectCols+` FROM user_delegations WHERE user_id = $1 ORDER BY agent_id ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UserDelegation, 0)
	for rows.Next() {
		d, err := scanDelegation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveAppSnapshot(ctx context.Context, wsID, roomID string, spec domain.AppSpec) error {
	specRaw, err := marshalJSONRequired(spec)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO app_snapshots (workspace_id, room_id, app_id, spec, created_at_ms)
		VALUES ($1, $2, $3, $4, $5)
	`, normWS(wsID), roomID, spec.AppID, specRaw, time.Now().UnixMilli())
	return err
}

func (s *Store) PopAppSnapshot(ctx context.Context, wsID, roomID, appID string) (domain.AppSpec, bool, error) {
	var specRaw []byte
	err := s.pool.QueryRow(ctx, `
		DELETE FROM app_snapshots
		WHERE snapshot_id = (
			SELECT snapshot_id
			FROM app_snapshots
			WHERE workspace_id = $1 AND room_id = $2 AND app_id = $3
			ORDER BY snapshot_id DESC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING spec
	`, normWS(wsID), roomID, appID).Scan(&specRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AppSpec{}, false, nil
	}
	if err != nil {
		return domain.AppSpec{}, false, err
	}
	var spec domain.AppSpec
	if err := json.Unmarshal(specRaw, &spec); err != nil {
		return domain.AppSpec{}, false, fmt.Errorf("decode app snapshot: %w", err)
	}
	return spec, true, nil
}

const userSelectCols = `user_id, username, display_name, avatar_url, bio, password_hash, created_at_ms, updated_at_ms`

func scanUser(row rowScanner) (domain.UserAccount, error) {
	var u domain.UserAccount
	err := row.Scan(
		&u.UserID,
		&u.Username,
		&u.DisplayName,
		&u.AvatarURL,
		&u.Bio,
		&u.PasswordHash,
		&u.CreatedAtMs,
		&u.UpdatedAtMs,
	)
	return u, err
}

func (s *Store) SaveUser(ctx context.Context, u domain.UserAccount) error {
	if u.UserID == "" {
		return fmt.Errorf("user_id is required")
	}
	u.Username = strings.ToLower(strings.TrimSpace(u.Username))

	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (
			user_id, username, display_name, avatar_url, bio, password_hash, created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (user_id) DO UPDATE SET
			username      = EXCLUDED.username,
			display_name  = EXCLUDED.display_name,
			avatar_url    = EXCLUDED.avatar_url,
			bio           = EXCLUDED.bio,
			password_hash = EXCLUDED.password_hash,
			created_at_ms = EXCLUDED.created_at_ms,
			updated_at_ms = EXCLUDED.updated_at_ms
	`,
		u.UserID, u.Username, u.DisplayName, u.AvatarURL, u.Bio, u.PasswordHash, u.CreatedAtMs, u.UpdatedAtMs,
	)
	if isUniqueViolation(err) {
		return domain.ErrUserExists
	}
	return err
}

func (s *Store) GetUser(ctx context.Context, userID string) (domain.UserAccount, bool, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userSelectCols+` FROM users WHERE user_id = $1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserAccount{}, false, nil
	}
	if err != nil {
		return domain.UserAccount{}, false, err
	}
	return u, true, nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (domain.UserAccount, bool, error) {
	uname := strings.ToLower(strings.TrimSpace(username))
	if uname == "" {
		return domain.UserAccount{}, false, nil
	}
	u, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userSelectCols+` FROM users WHERE username = $1`, uname))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.UserAccount{}, false, nil
	}
	if err != nil {
		return domain.UserAccount{}, false, err
	}
	return u, true, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.UserAccount, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userSelectCols+` FROM users ORDER BY user_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UserAccount, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SearchUsers(ctx context.Context, query string, limit int) ([]domain.UserAccount, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	rows, err := s.pool.Query(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE $1 = ''
		   OR strpos(LOWER(user_id), $1) > 0
		   OR strpos(LOWER(username), $1) > 0
		   OR strpos(LOWER(display_name), $1) > 0
		ORDER BY user_id ASC
		LIMIT $2
	`, q, limitPtr(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.UserAccount, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveRefreshSession(ctx context.Context, sess domain.RefreshSession) error {
	if sess.SessionID == "" {
		return fmt.Errorf("session_id is required")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO refresh_sessions (session_id, user_id, token_hash, expires_at_ms, revoked, created_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (session_id) DO UPDATE SET
			user_id       = EXCLUDED.user_id,
			token_hash    = EXCLUDED.token_hash,
			expires_at_ms = EXCLUDED.expires_at_ms,
			revoked       = EXCLUDED.revoked,
			created_at_ms = EXCLUDED.created_at_ms
	`, sess.SessionID, sess.UserID, sess.TokenHash, sess.ExpiresAtMs, sess.Revoked, sess.CreatedAtMs)
	return err
}

func (s *Store) GetRefreshSessionByHash(ctx context.Context, tokenHash string) (domain.RefreshSession, bool, error) {
	if tokenHash == "" {
		return domain.RefreshSession{}, false, nil
	}
	var sess domain.RefreshSession
	err := s.pool.QueryRow(ctx, `
		SELECT session_id, user_id, token_hash, expires_at_ms, revoked, created_at_ms
		FROM refresh_sessions
		WHERE token_hash = $1
	`, tokenHash).Scan(
		&sess.SessionID,
		&sess.UserID,
		&sess.TokenHash,
		&sess.ExpiresAtMs,
		&sess.Revoked,
		&sess.CreatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RefreshSession{}, false, nil
	}
	if err != nil {
		return domain.RefreshSession{}, false, err
	}
	return sess, true, nil
}

func (s *Store) RevokeRefreshSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE refresh_sessions SET revoked = TRUE WHERE session_id = $1 AND NOT revoked`, sessionID)
	return err
}

func (s *Store) RevokeAllUserRefreshSessions(ctx context.Context, userID string) error {
	if userID == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `UPDATE refresh_sessions SET revoked = TRUE WHERE user_id = $1 AND NOT revoked`, userID)
	return err
}

const friendRequestSelectCols = `request_id, workspace_id, from_user_id, to_user_id,
	from_display_name, from_username, to_display_name, to_username, message, status,
	created_at_ms, updated_at_ms`

func scanFriendRequest(row rowScanner) (domain.FriendRequest, error) {
	var req domain.FriendRequest
	var status string
	err := row.Scan(
		&req.RequestID,
		&req.WorkspaceID,
		&req.FromUserID,
		&req.ToUserID,
		&req.FromDisplayName,
		&req.FromUsername,
		&req.ToDisplayName,
		&req.ToUsername,
		&req.Message,
		&status,
		&req.CreatedAtMs,
		&req.UpdatedAtMs,
	)
	if err != nil {
		return domain.FriendRequest{}, err
	}
	req.Status = domain.FriendRequestStatus(status)
	return req, nil
}

func (s *Store) SaveFriendRequest(ctx context.Context, req domain.FriendRequest) error {
	if req.RequestID == "" {
		return fmt.Errorf("request_id is required")
	}
	req.WorkspaceID = normWS(req.WorkspaceID)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO friend_requests (
			workspace_id, request_id, from_user_id, to_user_id,
			from_display_name, from_username, to_display_name, to_username,
			message, status, created_at_ms, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (workspace_id, request_id) DO UPDATE SET
			from_user_id      = EXCLUDED.from_user_id,
			to_user_id        = EXCLUDED.to_user_id,
			from_display_name = EXCLUDED.from_display_name,
			from_username     = EXCLUDED.from_username,
			to_display_name   = EXCLUDED.to_display_name,
			to_username       = EXCLUDED.to_username,
			message           = EXCLUDED.message,
			status            = EXCLUDED.status,
			created_at_ms     = EXCLUDED.created_at_ms,
			updated_at_ms     = EXCLUDED.updated_at_ms
	`,
		req.WorkspaceID, req.RequestID, req.FromUserID, req.ToUserID,
		req.FromDisplayName, req.FromUsername, req.ToDisplayName, req.ToUsername,
		req.Message, string(req.Status), req.CreatedAtMs, req.UpdatedAtMs,
	)
	return err
}

func (s *Store) GetFriendRequest(ctx context.Context, wsID, requestID string) (domain.FriendRequest, bool, error) {
	req, err := scanFriendRequest(s.pool.QueryRow(ctx, `
		SELECT `+friendRequestSelectCols+`
		FROM friend_requests
		WHERE workspace_id = $1 AND request_id = $2
	`, normWS(wsID), requestID))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.FriendRequest{}, false, nil
	}
	if err != nil {
		return domain.FriendRequest{}, false, err
	}
	return req, true, nil
}

func (s *Store) ListFriendRequestsForUser(ctx context.Context, wsID, userID string) ([]domain.FriendRequest, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+friendRequestSelectCols+`
		FROM friend_requests
		WHERE workspace_id = $1 AND (from_user_id = $2 OR to_user_id = $2)
		ORDER BY created_at_ms DESC, request_id ASC
	`, normWS(wsID), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.FriendRequest, 0)
	for rows.Next() {
		req, err := scanFriendRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveContactRelation(ctx context.Context, rel domain.ContactRelation) error {
	if rel.OwnerUserID == "" || rel.TargetUserID == "" {
		return fmt.Errorf("owner_user_id and target_user_id are required")
	}
	rel.WorkspaceID = normWS(rel.WorkspaceID)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO contact_relations (
			workspace_id, owner_user_id, target_user_id, is_friend, alias, blocked, updated_at_ms
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (workspace_id, owner_user_id, target_user_id) DO UPDATE SET
			is_friend     = EXCLUDED.is_friend,
			alias         = EXCLUDED.alias,
			blocked       = EXCLUDED.blocked,
			updated_at_ms = EXCLUDED.updated_at_ms
	`, rel.WorkspaceID, rel.OwnerUserID, rel.TargetUserID, rel.IsFriend, rel.Alias, rel.Blocked, rel.UpdatedAtMs)
	return err
}

func (s *Store) GetContactRelation(ctx context.Context, wsID, ownerUserID, targetUserID string) (domain.ContactRelation, bool, error) {
	var rel domain.ContactRelation
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, owner_user_id, target_user_id, is_friend, alias, blocked, updated_at_ms
		FROM contact_relations
		WHERE workspace_id = $1 AND owner_user_id = $2 AND target_user_id = $3
	`, normWS(wsID), ownerUserID, targetUserID).Scan(
		&rel.WorkspaceID,
		&rel.OwnerUserID,
		&rel.TargetUserID,
		&rel.IsFriend,
		&rel.Alias,
		&rel.Blocked,
		&rel.UpdatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ContactRelation{}, false, nil
	}
	if err != nil {
		return domain.ContactRelation{}, false, err
	}
	return rel, true, nil
}

func (s *Store) ListContactRelations(ctx context.Context, wsID, ownerUserID string) ([]domain.ContactRelation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, owner_user_id, target_user_id, is_friend, alias, blocked, updated_at_ms
		FROM contact_relations
		WHERE workspace_id = $1 AND owner_user_id = $2
		ORDER BY target_user_id ASC
	`, normWS(wsID), ownerUserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.ContactRelation, 0)
	for rows.Next() {
		var rel domain.ContactRelation
		if err := rows.Scan(
			&rel.WorkspaceID,
			&rel.OwnerUserID,
			&rel.TargetUserID,
			&rel.IsFriend,
			&rel.Alias,
			&rel.Blocked,
			&rel.UpdatedAtMs,
		); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveRoomPreference(ctx context.Context, pref domain.RoomPreference) error {
	if pref.UserID == "" || pref.RoomID == "" {
		return fmt.Errorf("user_id and room_id are required")
	}
	pref.WorkspaceID = normWS(pref.WorkspaceID)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO room_preferences (workspace_id, user_id, room_id, pinned, muted, updated_at_ms)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (workspace_id, user_id, room_id) DO UPDATE SET
			pinned        = EXCLUDED.pinned,
			muted         = EXCLUDED.muted,
			updated_at_ms = EXCLUDED.updated_at_ms
	`, pref.WorkspaceID, pref.UserID, pref.RoomID, pref.Pinned, pref.Muted, pref.UpdatedAtMs)
	return err
}

func (s *Store) GetRoomPreference(ctx context.Context, wsID, userID, roomID string) (domain.RoomPreference, bool, error) {
	var pref domain.RoomPreference
	err := s.pool.QueryRow(ctx, `
		SELECT workspace_id, user_id, room_id, pinned, muted, updated_at_ms
		FROM room_preferences
		WHERE workspace_id = $1 AND user_id = $2 AND room_id = $3
	`, normWS(wsID), userID, roomID).Scan(
		&pref.WorkspaceID,
		&pref.UserID,
		&pref.RoomID,
		&pref.Pinned,
		&pref.Muted,
		&pref.UpdatedAtMs,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RoomPreference{}, false, nil
	}
	if err != nil {
		return domain.RoomPreference{}, false, err
	}
	return pref, true, nil
}

func (s *Store) ListRoomPreferences(ctx context.Context, wsID, userID string) ([]domain.RoomPreference, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT workspace_id, user_id, room_id, pinned, muted, updated_at_ms
		FROM room_preferences
		WHERE workspace_id = $1 AND user_id = $2
		ORDER BY room_id ASC
	`, normWS(wsID), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RoomPreference, 0)
	for rows.Next() {
		var pref domain.RoomPreference
		if err := rows.Scan(
			&pref.WorkspaceID,
			&pref.UserID,
			&pref.RoomID,
			&pref.Pinned,
			&pref.Muted,
			&pref.UpdatedAtMs,
		); err != nil {
			return nil, err
		}
		out = append(out, pref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
