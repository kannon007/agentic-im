-- open-im PostgreSQL EventStore schema (idempotent v1)
-- Executed on cold start inside a transaction guarded by pg_advisory_xact_lock.

CREATE TABLE IF NOT EXISTS rooms (
    workspace_id     TEXT NOT NULL,
    room_id          TEXT NOT NULL,
    name             TEXT NOT NULL DEFAULT '',
    subtitle         TEXT NOT NULL DEFAULT '',
    owner_id         TEXT NOT NULL DEFAULT '',
    avatar_text      TEXT NOT NULL DEFAULT '',
    avatar_url       TEXT NOT NULL DEFAULT '',
    announcement     TEXT NOT NULL DEFAULT '',
    invite_code      TEXT NOT NULL DEFAULT '',
    dissolved        BOOLEAN NOT NULL DEFAULT FALSE,
    is_dm            BOOLEAN NOT NULL DEFAULT FALSE,
    members          JSONB NOT NULL DEFAULT '[]'::jsonb,
    apps             JSONB NOT NULL DEFAULT '{}'::jsonb,
    app_entities     JSONB NOT NULL DEFAULT '{}'::jsonb,
    message_a2ui     JSONB NOT NULL DEFAULT '{}'::jsonb,
    pinned_messages  JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_seq         BIGINT NOT NULL DEFAULT 0,
    last_visible_seq BIGINT NOT NULL DEFAULT 0,
    updated_at_ms    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, room_id)
);

ALTER TABLE rooms ADD COLUMN IF NOT EXISTS message_a2ui JSONB NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE rooms ADD COLUMN IF NOT EXISTS pinned_messages JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE INDEX IF NOT EXISTS idx_rooms_invite_lookup
    ON rooms (workspace_id, LOWER(invite_code))
    WHERE dissolved = FALSE AND invite_code <> '';

CREATE TABLE IF NOT EXISTS room_events (
    workspace_id     TEXT NOT NULL,
    room_id          TEXT NOT NULL,
    seq              BIGINT NOT NULL,
    event_id         TEXT NOT NULL,
    client_msg_id    TEXT NOT NULL DEFAULT '',
    closes_stream_id TEXT NOT NULL DEFAULT '',
    kind             TEXT NOT NULL,
    actor_id         TEXT NOT NULL,
    actor_name       TEXT NOT NULL DEFAULT '',
    actor_kind       TEXT NOT NULL,
    via_agent_id     TEXT NOT NULL DEFAULT '',
    mentioned_ids    JSONB,
    owner_gate       TEXT NOT NULL DEFAULT '',
    hop_count        INTEGER NOT NULL DEFAULT 0,
    reply_to_seq     BIGINT,
    micro_capsule    JSONB,
    created_at_ms    BIGINT NOT NULL,
    payload          JSONB,
    visible          BOOLEAN NOT NULL DEFAULT TRUE,
    PRIMARY KEY (workspace_id, room_id, seq)
);

CREATE TABLE IF NOT EXISTS event_idempotency (
    workspace_id  TEXT NOT NULL,
    room_id       TEXT NOT NULL,
    actor_id      TEXT NOT NULL,
    client_msg_id TEXT NOT NULL,
    seq           BIGINT NOT NULL,
    created_at_ms BIGINT NOT NULL,
    PRIMARY KEY (workspace_id, room_id, actor_id, client_msg_id)
);

CREATE TABLE IF NOT EXISTS user_pts_counters (
    user_id  TEXT PRIMARY KEY,
    last_pts BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS user_pts (
    user_id          TEXT NOT NULL,
    pts              BIGINT NOT NULL,
    workspace_id     TEXT NOT NULL,
    room_id          TEXT NOT NULL,
    last_visible_seq BIGINT NOT NULL,
    last_seq         BIGINT NOT NULL,
    updated_at_ms    BIGINT NOT NULL,
    PRIMARY KEY (user_id, pts)
);

CREATE TABLE IF NOT EXISTS read_watermarks (
    workspace_id     TEXT NOT NULL,
    room_id          TEXT NOT NULL,
    user_id          TEXT NOT NULL,
    read_visible_seq BIGINT NOT NULL DEFAULT 0,
    updated_at_ms    BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, room_id, user_id)
);

CREATE TABLE IF NOT EXISTS bots (
    bot_id                  TEXT PRIMARY KEY,
    owner_user_id           TEXT NOT NULL,
    name                    TEXT NOT NULL DEFAULT '',
    bot_key_hash            TEXT NOT NULL DEFAULT '',
    enabled                 BOOLEAN NOT NULL DEFAULT TRUE,
    online                  BOOLEAN NOT NULL DEFAULT FALSE,
    owner_approval_required BOOLEAN NOT NULL DEFAULT FALSE,
    created_at_ms           BIGINT NOT NULL DEFAULT 0,
    updated_at_ms           BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_bots_owner
    ON bots (owner_user_id, bot_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_bots_key_hash
    ON bots (bot_key_hash)
    WHERE bot_key_hash <> '';

CREATE TABLE IF NOT EXISTS bot_ack_cursors (
    workspace_id TEXT NOT NULL,
    room_id      TEXT NOT NULL,
    bot_id       TEXT NOT NULL,
    ack_seq      BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, room_id, bot_id)
);

CREATE TABLE IF NOT EXISTS user_delegations (
    user_id             TEXT NOT NULL,
    agent_id            TEXT NOT NULL,
    delegation_key_hash TEXT NOT NULL DEFAULT '',
    enabled             BOOLEAN NOT NULL DEFAULT TRUE,
    scopes              JSONB NOT NULL DEFAULT '[]'::jsonb,
    allowed_room_ids    JSONB,
    created_at_ms       BIGINT NOT NULL DEFAULT 0,
    updated_at_ms       BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, agent_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_delegations_key_hash
    ON user_delegations (delegation_key_hash)
    WHERE delegation_key_hash <> '';

CREATE TABLE IF NOT EXISTS app_snapshots (
    snapshot_id  BIGSERIAL PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    room_id      TEXT NOT NULL,
    app_id       TEXT NOT NULL,
    spec         JSONB NOT NULL,
    created_at_ms BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_app_snapshots_stack
    ON app_snapshots (workspace_id, room_id, app_id, snapshot_id DESC);

CREATE TABLE IF NOT EXISTS users (
    user_id       TEXT PRIMARY KEY,
    username      TEXT NOT NULL DEFAULT '',
    display_name  TEXT NOT NULL DEFAULT '',
    avatar_url    TEXT NOT NULL DEFAULT '',
    bio           TEXT NOT NULL DEFAULT '',
    password_hash TEXT NOT NULL DEFAULT '',
    created_at_ms BIGINT NOT NULL DEFAULT 0,
    updated_at_ms BIGINT NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_unique
    ON users (username)
    WHERE username <> '';

CREATE TABLE IF NOT EXISTS refresh_sessions (
    session_id    TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL,
    token_hash    TEXT NOT NULL DEFAULT '',
    expires_at_ms BIGINT NOT NULL DEFAULT 0,
    revoked       BOOLEAN NOT NULL DEFAULT FALSE,
    created_at_ms BIGINT NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_refresh_sessions_token_hash
    ON refresh_sessions (token_hash)
    WHERE token_hash <> '';

CREATE INDEX IF NOT EXISTS idx_refresh_sessions_user_id
    ON refresh_sessions (user_id);

CREATE TABLE IF NOT EXISTS friend_requests (
    workspace_id      TEXT NOT NULL,
    request_id        TEXT NOT NULL,
    from_user_id      TEXT NOT NULL,
    to_user_id        TEXT NOT NULL,
    from_display_name TEXT NOT NULL DEFAULT '',
    from_username     TEXT NOT NULL DEFAULT '',
    to_display_name   TEXT NOT NULL DEFAULT '',
    to_username       TEXT NOT NULL DEFAULT '',
    message           TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL,
    created_at_ms     BIGINT NOT NULL DEFAULT 0,
    updated_at_ms     BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, request_id)
);

CREATE INDEX IF NOT EXISTS idx_friend_requests_from
    ON friend_requests (workspace_id, from_user_id, created_at_ms DESC, request_id ASC);

CREATE INDEX IF NOT EXISTS idx_friend_requests_to
    ON friend_requests (workspace_id, to_user_id, created_at_ms DESC, request_id ASC);

CREATE TABLE IF NOT EXISTS contact_relations (
    workspace_id   TEXT NOT NULL,
    owner_user_id  TEXT NOT NULL,
    target_user_id TEXT NOT NULL,
    is_friend      BOOLEAN NOT NULL DEFAULT FALSE,
    alias          TEXT NOT NULL DEFAULT '',
    blocked        BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at_ms  BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, owner_user_id, target_user_id)
);

CREATE TABLE IF NOT EXISTS room_preferences (
    workspace_id  TEXT NOT NULL,
    user_id       TEXT NOT NULL,
    room_id       TEXT NOT NULL,
    pinned        BOOLEAN NOT NULL DEFAULT FALSE,
    muted         BOOLEAN NOT NULL DEFAULT FALSE,
    updated_at_ms BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (workspace_id, user_id, room_id)
);
