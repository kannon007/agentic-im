package ports

import (
	"context"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

const (
	StreamRoomEvents            = "im.room.events"
	StreamBotDeliveries         = "im.bot.deliveries"
	StreamGatewayDispatchPrefix = "im.gateway.dispatch."
)

// EventStore persists rooms, append-only room events, user sync pointers, watermarks,
// bot accounts, and scoped user delegations.
type EventStore interface {
	Close() error

	// Room & Event
	SaveRoom(ctx context.Context, room domain.Room) error
	GetRoom(ctx context.Context, wsID, roomID string) (domain.Room, bool, error)
	ListRooms(ctx context.Context, wsID string) ([]domain.Room, error)
	AppendEvent(ctx context.Context, ev domain.RoomEvent, visible bool) (domain.RoomEvent, bool, error)
	LoadEvents(ctx context.Context, wsID, roomID string, afterSeq int64, limit int) ([]domain.RoomEvent, error)
	LoadEventsBefore(ctx context.Context, wsID, roomID string, beforeSeq int64, limit int) ([]domain.RoomEvent, bool, error)

	// User Directory Sync & Watermarks
	ListUserPts(ctx context.Context, userID string, afterPts int64, limit int) ([]domain.UserPtsEntry, int64, bool, error)
	AdvanceReadWatermark(ctx context.Context, wsID, roomID, userID string, readVisibleSeq int64) error
	GetReadWatermark(ctx context.Context, wsID, roomID, userID string) (domain.ReadWatermark, bool, error)

	// Bot Accounts & Offline Cursor
	SaveBot(ctx context.Context, bot domain.BotAccount) error
	GetBot(ctx context.Context, botID string) (domain.BotAccount, bool, error)
	GetBotByKeyHash(ctx context.Context, keyHash string) (domain.BotAccount, bool, error)
	ListBotsByOwner(ctx context.Context, ownerUserID string) ([]domain.BotAccount, error)
	DeleteBot(ctx context.Context, botID string) error
	GetBotAckSeq(ctx context.Context, wsID, roomID, botID string) (int64, error)
	SetBotAckSeq(ctx context.Context, wsID, roomID, botID string, seq int64) error

	// Delegations
	SaveDelegation(ctx context.Context, d domain.UserDelegation) error
	GetDelegation(ctx context.Context, userID, agentID string) (domain.UserDelegation, bool, error)
	GetDelegationByKeyHash(ctx context.Context, keyHash string) (domain.UserDelegation, bool, error)
	ListDelegationsByUser(ctx context.Context, userID string) ([]domain.UserDelegation, error)

	// AppSpec Snapshots (for additive upgrade rollback)
	SaveAppSnapshot(ctx context.Context, wsID, roomID string, spec domain.AppSpec) error
	PopAppSnapshot(ctx context.Context, wsID, roomID, appID string) (domain.AppSpec, bool, error)

	// User Accounts & Refresh Sessions
	SaveUser(ctx context.Context, u domain.UserAccount) error
	GetUser(ctx context.Context, userID string) (domain.UserAccount, bool, error)
	GetUserByUsername(ctx context.Context, username string) (domain.UserAccount, bool, error)
	ListUsers(ctx context.Context) ([]domain.UserAccount, error)
	SearchUsers(ctx context.Context, query string, limit int) ([]domain.UserAccount, error)
	SaveRefreshSession(ctx context.Context, s domain.RefreshSession) error
	GetRefreshSessionByHash(ctx context.Context, tokenHash string) (domain.RefreshSession, bool, error)
	RevokeRefreshSession(ctx context.Context, sessionID string) error
	RevokeAllUserRefreshSessions(ctx context.Context, userID string) error

	// Social: Friend Requests, Contact Relations & Room Preferences
	SaveFriendRequest(ctx context.Context, req domain.FriendRequest) error
	GetFriendRequest(ctx context.Context, wsID, requestID string) (domain.FriendRequest, bool, error)
	ListFriendRequestsForUser(ctx context.Context, wsID, userID string) ([]domain.FriendRequest, error)
	SaveContactRelation(ctx context.Context, rel domain.ContactRelation) error
	GetContactRelation(ctx context.Context, wsID, ownerUserID, targetUserID string) (domain.ContactRelation, bool, error)
	ListContactRelations(ctx context.Context, wsID, ownerUserID string) ([]domain.ContactRelation, error)
	SaveRoomPreference(ctx context.Context, pref domain.RoomPreference) error
	GetRoomPreference(ctx context.Context, wsID, userID, roomID string) (domain.RoomPreference, bool, error)
	ListRoomPreferences(ctx context.Context, wsID, userID string) ([]domain.RoomPreference, error)
	GetRoomByInviteCode(ctx context.Context, wsID, inviteCode string) (domain.Room, bool, error)
}

// StateCache provides ephemeral key-value state, rate-limit counters, hot deduplication,
// and actor-to-gateway-node routing.
type StateCache interface {
	Close() error

	Get(ctx context.Context, key string) ([]byte, bool, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	SetNXWithTTL(ctx context.Context, key string, val []byte, ttl time.Duration) (bool, error)
	IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error)
	SetOnlineNode(ctx context.Context, actorID, nodeID string, ttl time.Duration) error
	GetOnlineNode(ctx context.Context, actorID string) (string, bool, error)
}

// EventBroker delivers partition-keyed messages across static business streams.
type EventBroker interface {
	Close() error

	Publish(ctx context.Context, stream, partitionKey string, payload []byte) error
	Subscribe(ctx context.Context, stream, group string, handler func(ctx context.Context, partitionKey string, payload []byte)) (func() error, error)
}
