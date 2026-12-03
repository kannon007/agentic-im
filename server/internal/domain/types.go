package domain

import (
	"errors"
	"slices"
	"strings"
)

var (
	ErrRoomNotFound             = errors.New("room not found")
	ErrAppNotFound              = errors.New("room app not found")
	ErrEntityNotFound           = errors.New("app entity not found")
	ErrCardNotFound             = errors.New("card not found")
	ErrCardAlreadySettled       = errors.New("card already settled")
	ErrCardExpired              = errors.New("card expired")
	ErrVersionConflict          = errors.New("entity version conflict")
	ErrAllMessagesBotCapReached = errors.New("room all_messages bot cap reached")
	ErrNonAdminAppCreate        = errors.New("only room admins may create or propose room apps")
	ErrInvalidExternalURL       = errors.New("invalid external_web URL")
	ErrForbiddenResponder       = errors.New("actor is not in card allowed_responders")
	ErrProhibitedScope          = errors.New("delegation scope is prohibited or unknown")
	ErrForbiddenNotOwner        = errors.New("owner-gate rejected: only bound bot owner may approve or execute")
	ErrForbiddenTransition      = errors.New("rbac/fsm rejected: actor not permitted for this state transition")
	ErrHopLimitExceeded         = errors.New("automation hop_count exceeded max circuit breaker limit")
	ErrNothingToUndo            = errors.New("no state patches available to undo")
	ErrUnauthorizedBotWriter    = errors.New("bot is not authorized in app.authorized_writer_bots")
	ErrHumanOnlyAction          = errors.New("human-only action cannot be executed via delegated agent token")
	ErrDelegationScopeDenied    = errors.New("delegated agent lacks required scope or room allowlist permission")
	ErrProposalCooldown         = errors.New("bot app proposal is in cooldown")
	ErrNonAdditiveUpgrade       = errors.New("app upgrade must be additive-only: cannot remove existing fields or states")
	ErrInvalidAppCapability     = errors.New("bot lacks required room app_capability")
	ErrMentionOnlySyncDenied    = errors.New("mention_only bot cannot read full room sync")
	ErrUnauthorized             = errors.New("unauthorized")
	ErrArtifactTooLarge         = errors.New("artifact exceeds max allowed size")
	ErrNotRoomMember            = errors.New("actor is not a member of the room")
	ErrNotRoomAdmin             = errors.New("only room admins may perform this action")
	ErrBotNotFound              = errors.New("bot not found")
	ErrDelegationNotFound       = errors.New("delegation not found")
	ErrNoAppSnapshot            = errors.New("no previous app version snapshot available for rollback")
	ErrEventNotFound            = errors.New("target event not found")
	ErrInvalidTransitionState   = errors.New("fsm rejected: invalid or undefined target state")
	ErrUserExists               = errors.New("user already exists")
	ErrInvalidCredentials       = errors.New("invalid credentials")
	ErrInvalidInviteCode        = errors.New("invalid invite code")
	ErrUserNotFound             = errors.New("user not found")
	ErrRecallWindowExpired       = errors.New("recall window expired")
	ErrForbiddenRecall           = errors.New("forbidden to recall message")
	ErrForbiddenEdit             = errors.New("forbidden to edit message")
	ErrAlreadyRecalled           = errors.New("message already recalled")
	ErrFriendRequestNotFound     = errors.New("friend request not found")
	ErrFriendRequestAlreadySettled = errors.New("friend request already settled")
	ErrAlreadyFriends            = errors.New("users are already friends")
	ErrFriendRequestExists       = errors.New("pending friend request already exists")
	ErrContactBlocked            = errors.New("contact is blocked")
	ErrRoomDissolved             = errors.New("room is dissolved")
	ErrNotRoomOwner              = errors.New("only room owner may perform this action")
	ErrForbiddenGroupAction      = errors.New("forbidden group governance action")
	ErrDMRoomUnsupported         = errors.New("action not supported in direct message rooms")
	ErrInvalidRoomInviteCode     = errors.New("invalid room invite code")
	ErrMemberNotFound            = errors.New("target user is not a member of the room")
	ErrSelfAction                = errors.New("cannot perform this action on yourself")
)

type ActorKind string

const (
	ActorHuman  ActorKind = "human"
	ActorBot    ActorKind = "bot"
	ActorSystem ActorKind = "system"
)

type DeliveryScope string

const (
	ScopeMentionOnly DeliveryScope = "mention_only"
	ScopeAllMessages DeliveryScope = "all_messages"
)

type AppCapability string

const (
	AppCapNone      AppCapability = "none"
	AppCapWriteOnly AppCapability = "write_only"
	AppCapPropose   AppCapability = "propose"
	AppCapManage    AppCapability = "manage"
)

type AppRuntime string

const (
	AppRuntimeDeclarative AppRuntime = "declarative"
	AppRuntimeExternalWeb AppRuntime = "external_web"
)

type OwnerGateStatus string

const (
	GateNotApplicable   OwnerGateStatus = "not_applicable"
	GateOwnerVerified   OwnerGateStatus = "owner_verified"
	GatePendingApproval OwnerGateStatus = "pending_owner_approval"
	GateOwnerApproved   OwnerGateStatus = "owner_approved"
	GateOwnerRejected   OwnerGateStatus = "owner_rejected"
)

type EventKind string

const (
	EventChatMessage          EventKind = "chat.message"
	EventChatReaction         EventKind = "chat.reaction"
	EventChatRecalled         EventKind = "chat.recalled"
	EventChatEdited           EventKind = "chat.edited"
	EventChatMessageRetracted EventKind = "chat.message_retracted"
	EventAgentTaskQueued      EventKind = "agent.task_queued"
	EventA2UICardCreated      EventKind = "a2ui.card_created"
	EventA2UICardAnswered     EventKind = "a2ui.card_answered"
	EventA2UIMessageAction    EventKind = "a2ui.message_action"
	EventA2UIMessagePatched   EventKind = "a2ui.message_patched"
	EventAppInstalled         EventKind = "app.installed"
	EventAppUpgraded          EventKind = "app.upgraded"
	EventAppRolledBack        EventKind = "app.rolled_back"
	EventAppStatePatched      EventKind = "app.state_patched"
	EventAppStateReverted     EventKind = "app.state_reverted"
	EventRoomPinsUpdated      EventKind = "room.pins_updated"
	EventSystemNotice         EventKind = "system.notice"
	EventCircuitBroken        EventKind = "system.circuit_broken"
)

type MicroCapsule struct {
	AppID    string `json:"app_id"`
	EntityID string `json:"entity_id"`
	Text     string `json:"text"`
}

type RoomEvent struct {
	WorkspaceID    string          `json:"workspace_id"`
	RoomID         string          `json:"room_id"`
	Seq            int64           `json:"seq"`
	EventID        string          `json:"event_id"`
	ClientMsgID    string          `json:"client_msg_id,omitempty"`
	ClosesStreamID string          `json:"closes_stream_id,omitempty"`
	Kind           EventKind       `json:"kind"`
	ActorID        string          `json:"actor_id"`
	ActorName      string          `json:"actor_name,omitempty"`
	ActorKind      ActorKind       `json:"actor_kind"`
	ViaAgentID     string          `json:"via_agent_id,omitempty"`
	MentionedIDs   []string        `json:"mentioned_ids,omitempty"`
	OwnerGate      OwnerGateStatus `json:"owner_gate"`
	HopCount       int             `json:"hop_count"`
	ReplyToSeq     *int64          `json:"reply_to_seq,omitempty"`
	MicroCapsule   *MicroCapsule   `json:"micro_capsule,omitempty"`
	CreatedAtMs    int64           `json:"created_at_ms"`
	Payload        map[string]any  `json:"payload"`
}

type RoomMember struct {
	ID                    string        `json:"id"`
	Name                  string        `json:"name"`
	Kind                  ActorKind     `json:"kind"`
	IsAdmin               bool          `json:"is_admin"`
	OwnerUserID           string        `json:"owner_user_id,omitempty"`           // Bound owner when Kind == ActorBot
	DeliveryScope         DeliveryScope `json:"delivery_scope,omitempty"`          // Defaults to ScopeMentionOnly for Bots
	AppCapability         AppCapability `json:"app_capability,omitempty"`          // Room-admin Group App permission for this Bot
	OwnerApprovalRequired bool          `json:"owner_approval_required,omitempty"` // Bot owner toggle for Owner-Gate
	Online                bool          `json:"online"`
}

type UserDelegation struct {
	UserID            string   `json:"user_id"`
	AgentID           string   `json:"agent_id"`
	DelegationKeyHash string   `json:"delegation_key_hash,omitempty"`
	Enabled           bool     `json:"enabled"`
	Scopes            []string `json:"scopes"` // Allowed scopes: read:messages, draft:reply, reply:allowlist
	AllowedRoomIDs    []string `json:"allowed_room_ids,omitempty"`
	CreatedAtMs       int64    `json:"created_at_ms,omitempty"`
	UpdatedAtMs       int64    `json:"updated_at_ms,omitempty"`
}

// ValidateDelegationScopes enforces the strict delegation scope allowlist.
// Any prohibited or unknown scope is rejected with ErrProhibitedScope.
func ValidateDelegationScopes(scopes []string) error {
	if len(scopes) == 0 {
		return ErrProhibitedScope
	}
	for _, s := range scopes {
		switch s {
		case "read:messages", "draft:reply", "reply:allowlist":
		default:
			return ErrProhibitedScope
		}
	}
	return nil
}

type BotDelivery struct {
	BotID          string      `json:"bot_id"`
	RoomID         string      `json:"room_id"`
	IsMentioned    bool        `json:"is_mentioned"`
	IsOwner        bool        `json:"is_owner"`
	Event          RoomEvent   `json:"event"`
	ReplyAncestors []RoomEvent `json:"reply_ancestors,omitempty"`
}

type BacklogNotice struct {
	BotID         string      `json:"bot_id"`
	RoomID        string      `json:"room_id"`
	FromSeq       int64       `json:"from_seq"`
	ToSeq         int64       `json:"to_seq"`
	TotalMissed   int64       `json:"total_missed"`
	MentionedSeqs []int64     `json:"mentioned_seqs,omitempty"`
	RecentTail    []RoomEvent `json:"recent_tail,omitempty"`
}

type UserPtsEntry struct {
	UserID         string `json:"user_id"`
	Pts            int64  `json:"pts"`
	WorkspaceID    string `json:"workspace_id"`
	RoomID         string `json:"room_id"`
	LastVisibleSeq int64  `json:"last_visible_seq"`
	LastSeq        int64  `json:"last_seq"`
	UpdatedAtMs    int64  `json:"updated_at_ms"`
}

type ReadWatermark struct {
	WorkspaceID    string `json:"workspace_id"`
	RoomID         string `json:"room_id"`
	UserID         string `json:"user_id"`
	ReadVisibleSeq int64  `json:"read_visible_seq"`
	UpdatedAtMs    int64  `json:"updated_at_ms"`
}

type EphemeralFrame struct {
	Plane         string         `json:"plane"`
	EphemeralKind string         `json:"ephemeral_kind"`
	RoomID        string         `json:"room_id"`
	ActorID       string         `json:"actor_id"`
	StreamID      string         `json:"stream_id,omitempty"`
	TargetBotID   string         `json:"target_bot_id,omitempty"`
	ReplyToSeq    *int64         `json:"reply_to_seq,omitempty"`
	Payload       map[string]any `json:"payload"`
}

type BotAccount struct {
	BotID                 string `json:"bot_id"`
	OwnerUserID           string `json:"owner_user_id"`
	Name                  string `json:"name"`
	BotKeyHash            string `json:"bot_key_hash,omitempty"`
	Enabled               bool   `json:"enabled"`
	Online                bool   `json:"online"`
	OwnerApprovalRequired bool   `json:"owner_approval_required,omitempty"`
	CreatedAtMs           int64  `json:"created_at_ms"`
	UpdatedAtMs           int64  `json:"updated_at_ms"`
}

type UserAccount struct {
	UserID       string `json:"user_id"`
	Username     string `json:"username"`
	DisplayName  string `json:"display_name"`
	AvatarURL    string `json:"avatar_url,omitempty"`
	Bio          string `json:"bio,omitempty"`
	PasswordHash string `json:"password_hash,omitempty"`
	CreatedAtMs  int64  `json:"created_at_ms"`
	UpdatedAtMs  int64  `json:"updated_at_ms"`
}

type RefreshSession struct {
	SessionID   string `json:"session_id"`
	UserID      string `json:"user_id"`
	TokenHash   string `json:"token_hash"`
	ExpiresAtMs int64  `json:"expires_at_ms"`
	Revoked     bool   `json:"revoked"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

type AppField struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Type       string   `json:"type"`
	Required   bool     `json:"required,omitempty"`
	Deprecated bool     `json:"deprecated,omitempty"`
	Options    []string `json:"options,omitempty"`
}

type AppTransition struct {
	From          string   `json:"from"`
	To            string   `json:"to"`
	AllowedActors []string `json:"allowed_actors"`
}

type AppFSM struct {
	Initial     string          `json:"initial"`
	States      []string        `json:"states"`
	Transitions []AppTransition `json:"transitions"`
}

type AppRBAC struct {
	Create []string `json:"create"`
	Delete []string `json:"delete"`
}

type AppSortConfig struct {
	Field string `json:"field"`
	Order string `json:"order,omitempty"`
	Type  string `json:"type,omitempty"`
}

type AppSurface struct {
	Layout            string         `json:"layout"`
	GroupByField      string         `json:"group_by_field"`
	PrimaryTitleField string         `json:"primary_title_field"`
	BadgeFields       []string       `json:"badge_fields,omitempty"`
	SummaryField      string         `json:"summary_field,omitempty"`
	A2UICardCatalog   []string       `json:"a2ui_card_catalog,omitempty"`
	SortBy            *AppSortConfig `json:"sort_by,omitempty"`
	ItemTemplate      map[string]any `json:"item_template,omitempty"`
}

type ExternalWebConfig struct {
	URL           string   `json:"url"`
	OriginLabel   string   `json:"origin_label"`
	DisplayMode   string   `json:"display_mode"`
	ContextClaims []string `json:"context_claims"`
	AllowLanHTTP  bool     `json:"allow_lan_http,omitempty"`
	LinkedBotID   string   `json:"linked_bot_id,omitempty"`
}

type AppSpec struct {
	Runtime              AppRuntime         `json:"runtime,omitempty"`
	AppID                string             `json:"app_id"`
	Name                 string             `json:"name"`
	Icon                 string             `json:"icon,omitempty"`
	Description          string             `json:"description,omitempty"`
	Version              int                `json:"version"`
	Origin               string             `json:"origin,omitempty"`
	CreatedBy            string             `json:"created_by,omitempty"`
	MaintainerBots       []string           `json:"maintainer_bots,omitempty"`
	EntityName           string             `json:"entity_name,omitempty"`
	Fields               []AppField         `json:"fields,omitempty"`
	FSM                  AppFSM             `json:"fsm,omitempty"`
	RBAC                 AppRBAC            `json:"rbac,omitempty"`
	AuthorizedWriterBots []string           `json:"authorized_writer_bots,omitempty"`
	BotHint              string             `json:"bot_hint,omitempty"`
	Surface              AppSurface         `json:"surface,omitempty"`
	ExternalWeb          *ExternalWebConfig `json:"external_web,omitempty"`
}

type AppEntity struct {
	EntityID    string         `json:"entity_id"`
	AppID       string         `json:"app_id"`
	CreatorID   string         `json:"creator_id"`
	CreatorName string         `json:"creator_name"`
	Status      string         `json:"status"`
	Fields      map[string]any `json:"fields"`
	SourceSeq   int64          `json:"source_seq"`
	UpdatedAtMs int64          `json:"updated_at_ms"`
	ExpiresAtMs int64          `json:"expires_at_ms,omitempty"`
	Version     int            `json:"version"`
}

type FriendRequestStatus string

const (
	FriendReqPending  FriendRequestStatus = "pending"
	FriendReqAccepted FriendRequestStatus = "accepted"
	FriendReqRejected FriendRequestStatus = "rejected"
)

type FriendRequest struct {
	RequestID       string              `json:"request_id"`
	WorkspaceID     string              `json:"workspace_id"`
	FromUserID      string              `json:"from_user_id"`
	ToUserID        string              `json:"to_user_id"`
	FromDisplayName string              `json:"from_display_name,omitempty"`
	FromUsername    string              `json:"from_username,omitempty"`
	ToDisplayName   string              `json:"to_display_name,omitempty"`
	ToUsername      string              `json:"to_username,omitempty"`
	Message         string              `json:"message,omitempty"`
	Status          FriendRequestStatus `json:"status"`
	CreatedAtMs     int64               `json:"created_at_ms"`
	UpdatedAtMs     int64               `json:"updated_at_ms"`
}

type ContactRelation struct {
	WorkspaceID  string `json:"workspace_id"`
	OwnerUserID  string `json:"owner_user_id"`
	TargetUserID string `json:"target_user_id"`
	IsFriend     bool   `json:"is_friend"`
	Alias        string `json:"alias,omitempty"`
	Blocked      bool   `json:"blocked"`
	UpdatedAtMs  int64  `json:"updated_at_ms"`
}

type RoomPreference struct {
	WorkspaceID string `json:"workspace_id"`
	UserID      string `json:"user_id"`
	RoomID      string `json:"room_id"`
	Pinned      bool   `json:"pinned"`
	Muted       bool   `json:"muted"`
	UpdatedAtMs int64  `json:"updated_at_ms"`
}

type PinnedMessage struct {
	Seq          int64  `json:"seq"`
	Label        string `json:"label"`
	PinnedBy     string `json:"pinned_by"`
	PinnedByName string `json:"pinned_by_name,omitempty"`
	PinnedAtMs   int64  `json:"pinned_at_ms"`
	ExpiresAtMs  int64  `json:"expires_at_ms,omitempty"`
}

type Room struct {
	WorkspaceID    string                   `json:"workspace_id"`
	RoomID         string                   `json:"room_id"`
	Name           string                   `json:"name"`
	Subtitle       string                   `json:"subtitle"`
	OwnerID        string                   `json:"owner_id,omitempty"`
	AvatarText     string                   `json:"avatar_text,omitempty"`
	AvatarURL      string                   `json:"avatar_url,omitempty"`
	Announcement   string                   `json:"announcement,omitempty"`
	InviteCode     string                   `json:"invite_code,omitempty"`
	Dissolved      bool                     `json:"dissolved,omitempty"`
	IsDM           bool                     `json:"is_dm,omitempty"`
	Members        []RoomMember             `json:"members"`
	Apps           map[string]AppSpec       `json:"apps"`
	AppEntities    map[string][]AppEntity   `json:"app_entities"`
	MessageA2UI    map[int64]map[string]any `json:"message_a2ui,omitempty"`
	PinnedMessages []PinnedMessage          `json:"pinned_messages,omitempty"`
	LastSeq        int64                    `json:"last_seq"`
	LastVisibleSeq int64                    `json:"last_visible_seq"`
}

// EffectiveRoomOwner returns Room.OwnerID or falls back to the first IsAdmin human member,
// or the first human member for backwards compatibility with legacy rooms.
func EffectiveRoomOwner(r Room) string {
	if r.OwnerID != "" {
		return r.OwnerID
	}
	for _, m := range r.Members {
		if m.Kind == ActorHuman && m.IsAdmin && m.ID != "" {
			return m.ID
		}
	}
	for _, m := range r.Members {
		if m.Kind == ActorHuman && m.ID != "" {
			return m.ID
		}
	}
	return ""
}

// IsDMRoom reports whether the room is a 1v1 direct message room.
func IsDMRoom(r Room) bool {
	return r.IsDM || strings.HasPrefix(r.RoomID, "dm_")
}

type RoomSyncResponse struct {
	Room      Room        `json:"room"`
	Events    []RoomEvent `json:"events"`
	HasMore   bool        `json:"has_more"`
	OldestSeq int64       `json:"oldest_seq,omitempty"`
}

// ValidateFSMTransition enforces server-side RBAC + FSM rules regardless of external Bot or client claims.
func ValidateFSMTransition(
	spec AppSpec,
	entity AppEntity,
	nextState string,
	actorID string,
	isRoomAdmin bool,
	isAuthorizedBot bool,
	botOwnerID string,
) error {
	if entity.Status == nextState {
		return nil
	}
	if len(spec.FSM.States) > 0 && !slices.Contains(spec.FSM.States, nextState) {
		return ErrInvalidTransitionState
	}
	for _, tr := range spec.FSM.Transitions {
		if tr.From != entity.Status || tr.To != nextState {
			continue
		}
		for _, role := range tr.AllowedActors {
			switch role {
			case "any_member":
				return nil
			case "creator":
				if actorID != "" && actorID == entity.CreatorID {
					return nil
				}
			case "room_admin":
				if isRoomAdmin {
					return nil
				}
			case "authorized_bot":
				if isAuthorizedBot {
					return nil
				}
			case "bot_owner":
				if actorID != "" && botOwnerID != "" && actorID == botOwnerID {
					return nil
				}
			}
		}
		return ErrForbiddenTransition
	}
	return ErrInvalidTransitionState
}
