package postgres

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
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
	announcement, invite_code, dissolved, is_dm, members, apps, app_entities, message_a2ui, pinned_messages, last_seq, last_visible_seq`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRoom(row rowScanner) (domain.Room, error) {
	var r domain.Room
	var membersRaw, appsRaw, appEntitiesRaw, messageA2UIRaw, pinnedMessagesRaw []byte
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
		&messageA2UIRaw,
		&pinnedMessagesRaw,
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
	if err := unmarshalOptionalJSON(messageA2UIRaw, &r.MessageA2UI); err != nil {
		return domain.Room{}, fmt.Errorf("decode room message_a2ui: %w", err)
	}
	if err := unmarshalOptionalJSON(pinnedMessagesRaw, &r.PinnedMessages); err != nil {
		return domain.Room{}, fmt.Errorf("decode room pinned_messages: %w", err)
	}
	if r.Apps == nil {
		r.Apps = make(map[string]domain.AppSpec)
	}
	if r.AppEntities == nil {
		r.AppEntities = make(map[string][]domain.AppEntity)
	}
	if len(r.MessageA2UI) == 0 {
		r.MessageA2UI = nil
	}
	if len(r.PinnedMessages) == 0 {
		r.PinnedMessages = nil
	}
	return r, nil
}

func (s *Store) SaveRoom(ctx context.Context, room domain.Room) error {
	room.WorkspaceID = normWS(room.WorkspaceID)
	room.RoomID = strings.TrimSpace(room.RoomID)
	if room.RoomID == "" {
		return errors.New("room_id is required")
	}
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
	messageA2UI := room.MessageA2UI
	if messageA2UI == nil {
		messageA2UI = make(map[int64]map[string]any)
	}
	pinnedMessages := room.PinnedMessages
	if pinnedMessages == nil {
		pinnedMessages = []domain.PinnedMessage{}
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
	messageA2UIRaw, err := marshalJSONRequired(messageA2UI)
	if err != nil {
		return err
	}
	pinnedMessagesRaw, err := marshalJSONRequired(pinnedMessages)
	if err != nil {
		return err
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO rooms (
			workspace_id, room_id, name, subtitle, owner_id, avatar_text, avatar_url,
			announcement, invite_code, dissolved, is_dm, members, apps, app_entities, message_a2ui, pinned_messages,
			last_seq, last_visible_seq, updated_at_ms
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12, $13, $14, $15, $16,
			$17, $18, $19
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
			message_a2ui     = EXCLUDED.message_a2ui,
			pinned_messages  = EXCLUDED.pinned_messages,
			last_seq         = EXCLUDED.last_seq,
			last_visible_seq = EXCLUDED.last_visible_seq,
			updated_at_ms    = EXCLUDED.updated_at_ms
	`,
		room.WorkspaceID, room.RoomID, room.Name, room.Subtitle, room.OwnerID, room.AvatarText, room.AvatarURL,
		room.Announcement, room.InviteCode, room.Dissolved, room.IsDM, membersRaw, appsRaw, appEntitiesRaw, messageA2UIRaw, pinnedMessagesRaw,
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
