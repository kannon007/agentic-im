package imclient

import (
	"encoding/json"
	"strings"
)

type ActorKind string

const (
	ActorHuman  ActorKind = "human"
	ActorBot    ActorKind = "bot"
	ActorSystem ActorKind = "system"
)

type EventKind string

const (
	EventChatMessage       EventKind = "chat.message"
	EventChatReaction      EventKind = "chat.reaction"
	EventChatRecalled      EventKind = "chat.recalled"
	EventChatEdited        EventKind = "chat.edited"
	EventAgentTaskQueued   EventKind = "agent.task_queued"
	EventA2UICardCreated   EventKind = "a2ui.card_created"
	EventA2UICardAnswered  EventKind = "a2ui.card_answered"
	EventA2UIMessageAction EventKind = "a2ui.message_action"
	EventAppInstalled      EventKind = "app.installed"
	EventAppUpgraded       EventKind = "app.upgraded"
	EventAppRolledBack     EventKind = "app.rolled_back"
	EventAppStatePatched   EventKind = "app.state_patched"
	EventRoomPinsUpdated   EventKind = "room.pins_updated"
	EventSystemNotice      EventKind = "system.notice"
)

type MicroCapsule struct {
	AppID    string `json:"app_id"`
	EntityID string `json:"entity_id"`
	Text     string `json:"text"`
}

type Attachment struct {
	ArtifactID  string  `json:"artifact_id,omitempty"`
	MediaKind   string  `json:"media_kind,omitempty"`
	Filename    string  `json:"filename,omitempty"`
	ContentType string  `json:"content_type,omitempty"`
	Size        int64   `json:"size,omitempty"`
	URL         string  `json:"url,omitempty"`
	EntryURL    string  `json:"entry_url,omitempty"`
	Title       string  `json:"title,omitempty"`
	AspectRatio float64 `json:"aspect_ratio,omitempty"`
}

type RoomEvent struct {
	WorkspaceID    string         `json:"workspace_id"`
	RoomID         string         `json:"room_id"`
	Seq            int64          `json:"seq"`
	EventID        string         `json:"event_id"`
	ClientMsgID    string         `json:"client_msg_id,omitempty"`
	ClosesStreamID string         `json:"closes_stream_id,omitempty"`
	Kind           EventKind      `json:"kind"`
	ActorID        string         `json:"actor_id"`
	ActorName      string         `json:"actor_name,omitempty"`
	ActorKind      ActorKind      `json:"actor_kind"`
	ViaAgentID     string         `json:"via_agent_id,omitempty"`
	MentionedIDs   []string       `json:"mentioned_ids,omitempty"`
	OwnerGate      string         `json:"owner_gate,omitempty"`
	HopCount       int            `json:"hop_count"`
	ReplyToSeq     *int64         `json:"reply_to_seq,omitempty"`
	MicroCapsule   *MicroCapsule  `json:"micro_capsule,omitempty"`
	CreatedAtMs    int64          `json:"created_at_ms"`
	Payload        map[string]any `json:"payload"`
}

func (e RoomEvent) Text() string {
	if e.Payload == nil {
		return ""
	}
	if v, _ := e.Payload["text"].(string); v != "" {
		return v
	}
	v, _ := e.Payload["prompt"].(string)
	return v
}

func (e RoomEvent) Attachment() (Attachment, bool) {
	if e.Payload == nil {
		return Attachment{}, false
	}
	raw, ok := e.Payload["attachment"]
	if !ok || raw == nil {
		return Attachment{}, false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return Attachment{}, false
	}
	var att Attachment
	if err := json.Unmarshal(b, &att); err != nil {
		return Attachment{}, false
	}
	if att.ArtifactID == "" && att.URL == "" && att.EntryURL == "" {
		return Attachment{}, false
	}
	return att, true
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
	Transitions []AppTransition `json:"transitions,omitempty"`
}

type AppSurface struct {
	Layout            string   `json:"layout,omitempty"`
	GroupByField      string   `json:"group_by_field,omitempty"`
	PrimaryTitleField string   `json:"primary_title_field,omitempty"`
	BadgeFields       []string `json:"badge_fields,omitempty"`
}

type AppSpec struct {
	Runtime              string     `json:"runtime,omitempty"`
	AppID                string     `json:"app_id"`
	Name                 string     `json:"name"`
	Version              int        `json:"version"`
	EntityName           string     `json:"entity_name,omitempty"`
	Fields               []AppField `json:"fields,omitempty"`
	FSM                  AppFSM     `json:"fsm,omitempty"`
	AuthorizedWriterBots []string   `json:"authorized_writer_bots,omitempty"`
	MaintainerBots       []string   `json:"maintainer_bots,omitempty"`
	BotHint              string     `json:"bot_hint,omitempty"`
	Surface              AppSurface `json:"surface,omitempty"`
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

type RoomMember struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Kind          ActorKind `json:"kind"`
	IsAdmin       bool      `json:"is_admin,omitempty"`
	OwnerUserID   string    `json:"owner_user_id,omitempty"`
	DeliveryScope string    `json:"delivery_scope,omitempty"`
	AppCapability string    `json:"app_capability,omitempty"`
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
	WorkspaceID    string                 `json:"workspace_id"`
	RoomID         string                 `json:"room_id"`
	Name           string                 `json:"name"`
	Subtitle       string                 `json:"subtitle,omitempty"`
	IsDM           bool                   `json:"is_dm,omitempty"`
	Members        []RoomMember           `json:"members"`
	Apps           map[string]AppSpec     `json:"apps"`
	AppEntities    map[string][]AppEntity `json:"app_entities"`
	PinnedMessages []PinnedMessage        `json:"pinned_messages,omitempty"`
	LastSeq        int64                  `json:"last_seq"`
	LastVisibleSeq int64                  `json:"last_visible_seq"`
}

type RoomUnreadSummary struct {
	Room        Room  `json:"room"`
	UnreadCount int64 `json:"unread_count"`
	ReadSeq     int64 `json:"read_visible_seq"`
}

type RoomSyncResponse struct {
	Room      Room        `json:"room"`
	Events    []RoomEvent `json:"events"`
	HasMore   bool        `json:"has_more"`
	OldestSeq int64       `json:"oldest_seq,omitempty"`
}

type SearchMessageResult struct {
	WorkspaceID string    `json:"workspace_id"`
	RoomID      string    `json:"room_id"`
	RoomName    string    `json:"room_name,omitempty"`
	Seq         int64     `json:"seq"`
	EventID     string    `json:"event_id"`
	Kind        EventKind `json:"kind"`
	ActorID     string    `json:"actor_id"`
	ActorName   string    `json:"actor_name,omitempty"`
	ActorKind   ActorKind `json:"actor_kind"`
	CreatedAtMs int64     `json:"created_at_ms"`
	Text        string    `json:"text"`
	Edited      bool      `json:"edited,omitempty"`
	Event       RoomEvent `json:"event"`
}

type DeliveriesResponse struct {
	Deliveries []BotDelivery `json:"deliveries"`
	NextSeq    int64         `json:"next_seq"`
	HasMore    bool          `json:"has_more"`
}

type EntitiesResponse struct {
	Spec     *AppSpec    `json:"spec,omitempty"`
	Entities []AppEntity `json:"entities"`
}

type UploadedArtifact struct {
	ArtifactID  string `json:"artifact_id"`
	RoomID      string `json:"room_id"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	URL         string `json:"url"`
}

type PostMessageRequest struct {
	WorkspaceID    string         `json:"workspace_id,omitempty"`
	ClientMsgID    string         `json:"client_msg_id,omitempty"`
	ClosesStreamID string         `json:"closes_stream_id,omitempty"`
	ReplyToSeq     *int64         `json:"reply_to_seq,omitempty"`
	Text           string         `json:"text"`
	HopCount       int            `json:"hop_count,omitempty"`
	Payload        map[string]any `json:"payload,omitempty"`
	A2UI           map[string]any `json:"a2ui,omitempty"`
}

type PostMessageResponse struct {
	Events []RoomEvent `json:"events"`
}

type CreateCardInput struct {
	WorkspaceID       string   `json:"workspace_id,omitempty"`
	RoomID            string   `json:"room_id"`
	ExternalRef       string   `json:"external_ref,omitempty"`
	Title             string   `json:"title"`
	Text              string   `json:"text"`
	Options           []string `json:"options,omitempty"`
	Recommend         int      `json:"recommend,omitempty"`
	ExpiresAtMs       int64    `json:"expires_at_ms,omitempty"`
	AllowedResponders []string `json:"allowed_responders,omitempty"`
}

type BotCardStatus struct {
	Card     RoomEvent  `json:"card"`
	Answered bool       `json:"answered"`
	Answer   *RoomEvent `json:"answer,omitempty"`
	Expired  bool       `json:"expired"`
}

type UpsertEntityInput struct {
	WorkspaceID      string    `json:"workspace_id,omitempty"`
	ClientMsgID      string    `json:"client_msg_id,omitempty"`
	ExpectedVersion  *int      `json:"expected_version,omitempty"`
	Entity           AppEntity `json:"entity"`
	MicroCapsuleText string    `json:"micro_capsule_text,omitempty"`
}

type UpsertEntityResponse struct {
	Event  RoomEvent `json:"event"`
	Entity AppEntity `json:"entity"`
}

type DecodedWSMessage struct {
	Ephemeral     *EphemeralFrame
	Delivery      *BotDelivery
	DeliveryBatch []BotDelivery
	BacklogNotice *BacklogNotice
	RawEvent      *RoomEvent
	SyncRequired  bool
}

type rawWSEnvelope struct {
	Type          string          `json:"type"`
	FrameType     string          `json:"frame_type"`
	Mode          string          `json:"mode"`
	Plane         string          `json:"plane"`
	EphemeralKind string          `json:"ephemeral_kind"`
	RoomID        string          `json:"room_id"`
	BotID         string          `json:"bot_id"`
	Seq           int64           `json:"seq"`
	FromSeq       int64           `json:"from_seq"`
	ToSeq         int64           `json:"to_seq"`
	TotalMissed   int64           `json:"total_missed"`
	Event         *RoomEvent      `json:"event"`
	Deliveries    []BotDelivery   `json:"deliveries"`
	Payload       json.RawMessage `json:"payload"`
}

// DecodeWSMessage parses an incoming RFC 6455 JSON frame into a typed envelope.
func DecodeWSMessage(raw []byte) (DecodedWSMessage, error) {
	var env rawWSEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return DecodedWSMessage{}, err
	}

	if env.Plane == "ephemeral" || env.EphemeralKind != "" {
		var ef EphemeralFrame
		if err := json.Unmarshal(raw, &ef); err != nil {
			return DecodedWSMessage{}, err
		}
		return DecodedWSMessage{Ephemeral: &ef}, nil
	}

	kind := strings.ToLower(strings.TrimSpace(env.FrameType))
	if kind == "" {
		kind = strings.ToLower(strings.TrimSpace(env.Type))
	}

	switch kind {
	case "sync_required":
		return DecodedWSMessage{SyncRequired: true}, nil
	case "delivery":
		if env.Event != nil {
			var d BotDelivery
			if err := json.Unmarshal(raw, &d); err != nil {
				return DecodedWSMessage{}, err
			}
			return DecodedWSMessage{Delivery: &d}, nil
		}
		if len(env.Payload) > 0 {
			var d BotDelivery
			if err := json.Unmarshal(env.Payload, &d); err == nil && (d.Event.Seq > 0 || d.Event.Kind != "") {
				if d.BotID == "" {
					d.BotID = env.BotID
				}
				if d.RoomID == "" {
					d.RoomID = env.RoomID
				}
				return DecodedWSMessage{Delivery: &d}, nil
			}
		}
	case "delivery_batch":
		if len(env.Deliveries) > 0 {
			return DecodedWSMessage{DeliveryBatch: env.Deliveries}, nil
		}
		if len(env.Payload) > 0 {
			var batch struct {
				Deliveries []BotDelivery `json:"deliveries"`
			}
			if err := json.Unmarshal(env.Payload, &batch); err == nil && len(batch.Deliveries) > 0 {
				return DecodedWSMessage{DeliveryBatch: batch.Deliveries}, nil
			}
			var direct []BotDelivery
			if err := json.Unmarshal(env.Payload, &direct); err == nil && len(direct) > 0 {
				return DecodedWSMessage{DeliveryBatch: direct}, nil
			}
		}
	case "backlog_notice":
		if env.ToSeq > 0 || env.TotalMissed > 0 {
			var bn BacklogNotice
			if err := json.Unmarshal(raw, &bn); err != nil {
				return DecodedWSMessage{}, err
			}
			return DecodedWSMessage{BacklogNotice: &bn}, nil
		}
		if len(env.Payload) > 0 {
			var bn BacklogNotice
			if err := json.Unmarshal(env.Payload, &bn); err == nil && (bn.ToSeq > 0 || bn.TotalMissed > 0) {
				if bn.BotID == "" {
					bn.BotID = env.BotID
				}
				if bn.RoomID == "" {
					bn.RoomID = env.RoomID
				}
				return DecodedWSMessage{BacklogNotice: &bn}, nil
			}
		}
	}

	if env.Event != nil {
		var d BotDelivery
		if err := json.Unmarshal(raw, &d); err != nil {
			return DecodedWSMessage{}, err
		}
		return DecodedWSMessage{Delivery: &d}, nil
	}
	if env.ToSeq > 0 && env.TotalMissed > 0 {
		var bn BacklogNotice
		if err := json.Unmarshal(raw, &bn); err != nil {
			return DecodedWSMessage{}, err
		}
		return DecodedWSMessage{BacklogNotice: &bn}, nil
	}
	if env.Seq > 0 && env.RoomID != "" {
		var ev RoomEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return DecodedWSMessage{}, err
		}
		return DecodedWSMessage{RawEvent: &ev}, nil
	}
	return DecodedWSMessage{}, nil
}
