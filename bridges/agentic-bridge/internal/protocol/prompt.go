package protocol

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
)

// PromptAttachment describes a downloaded or external attachment supplied to the agent turn.
type PromptAttachment struct {
	LocalPath   string
	Filename    string
	MediaKind   string
	ContentType string
	Size        int64
	SourceSeq   int64
}

// TurnContext bundles all room, security, reply-chain, attachment, and callback info for an agent turn.
type TurnContext struct {
	SkillContent   string
	WorkspaceID    string
	RoomID         string
	RoomName       string
	Seq            int64
	EventKind      imclient.EventKind
	ReplyToSeq     *int64
	EventPayload   map[string]any
	SenderID       string
	SenderName     string
	IsOwner        bool
	IsMentioned    bool
	UserMessage    string
	ReplyAncestors []imclient.RoomEvent
	Attachments    []PromptAttachment
	Apps           []imclient.AppSpec
	TaskAPIURL     string
	TaskToken      string
}

// StripBotMentionPrefixes removes leading @botID / @botName tokens cleanly,
// supporting display names with spaces by matching longest targets first.
func StripBotMentionPrefixes(raw string, targets []string) string {
	trimmed := strings.TrimSpace(raw)
	cleanTargets := make([]string, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		t = strings.TrimSpace(strings.TrimPrefix(t, "@"))
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		cleanTargets = append(cleanTargets, t)
	}
	sort.Slice(cleanTargets, func(i, j int) bool {
		return len(cleanTargets[i]) > len(cleanTargets[j])
	})

	for {
		if !strings.HasPrefix(trimmed, "@") {
			break
		}
		afterAt := trimmed[1:]
		matched := false
		for _, t := range cleanTargets {
			if len(afterAt) < len(t) || !strings.EqualFold(afterAt[:len(t)], t) {
				continue
			}
			rest := afterAt[len(t):]
			if rest != "" {
				r, _ := utf8.DecodeRuneInString(rest)
				if !unicode.IsSpace(r) && !strings.ContainsRune(",:：，;；!！?？", r) {
					continue
				}
			}
			trimmed = strings.TrimSpace(rest)
			trimmed = strings.TrimLeft(trimmed, ",:：， \t")
			trimmed = strings.TrimSpace(trimmed)
			matched = true
			break
		}
		if !matched {
			if idx := strings.IndexAny(trimmed, " \t\n\r"); idx > 0 {
				trimmed = strings.TrimSpace(trimmed[idx+1:])
				continue
			}
			return ""
		}
	}
	return trimmed
}

// IsSessionResetCommand reports whether the cleaned user message explicitly asks to reset room session context.
func IsSessionResetCommand(cleaned string) bool {
	switch strings.ToLower(strings.TrimSpace(cleaned)) {
	case "/new", "/reset", "新开会话", "重置会话":
		return true
	default:
		return false
	}
}

// BuildTurnPrompt renders the structured single- or multi-turn prompt for external desktop CLI agents.
func BuildTurnPrompt(tc TurnContext) string {
	var b strings.Builder

	if skill := strings.TrimSpace(tc.SkillContent); skill != "" {
		b.WriteString("<open_im_skill>\n")
		b.WriteString(skill)
		b.WriteString("\n</open_im_skill>\n\n")
	}

	if len(tc.ReplyAncestors) > 0 {
		b.WriteString("<open_im_reply_context>\n")
		for _, anc := range tc.ReplyAncestors {
			sender := anc.ActorName
			if sender == "" {
				sender = anc.ActorID
			}
			txt := strings.TrimSpace(anc.Text())
			if txt == "" {
				txt = fmt.Sprintf("[%s]", anc.Kind)
			}
			if anc.Payload != nil {
				if a2ui, ok := anc.Payload["a2ui"].(map[string]any); ok {
					if data, exists := a2ui["data"]; exists && data != nil {
						if raw, err := json.Marshal(data); err == nil {
							txt = fmt.Sprintf("%s [a2ui_data=%s]", txt, string(raw))
						}
					}
				}
			}
			fmt.Fprintf(&b, "- [seq=%d] %s (%s): %s\n", anc.Seq, sender, anc.ActorID, txt)
		}
		b.WriteString("</open_im_reply_context>\n\n")
	}

	if len(tc.Attachments) > 0 {
		b.WriteString("<open_im_attachments>\n")
		for _, att := range tc.Attachments {
			fmt.Fprintf(&b, "- path=%q filename=%q kind=%q content_type=%q size=%d source_seq=%d\n",
				att.LocalPath, att.Filename, att.MediaKind, att.ContentType, att.Size, att.SourceSeq)
		}
		b.WriteString("</open_im_attachments>\n\n")
	}

	if len(tc.Apps) > 0 {
		b.WriteString("<open_im_room_apps>\n")
		for _, spec := range tc.Apps {
			fmt.Fprintf(&b, "- app_id=%q name=%q runtime=%q\n", spec.AppID, spec.Name, spec.Runtime)
		}
		b.WriteString("</open_im_room_apps>\n\n")
	}

	if tc.TaskAPIURL != "" {
		b.WriteString("<open_im_task_api>\n")
		fmt.Fprintf(&b, "Local room-scoped callback server (use Authorization: Bearer $OPENIM_TASK_TOKEN):\n")
		fmt.Fprintf(&b, "- Ask owner approval card (blocks until answered): POST %s/task/ask-approval\n", tc.TaskAPIURL)
		fmt.Fprintf(&b, "- Upload generated image/file to this room (required so chat users can see local files; defaults to replying to current seq): POST %s/task/upload\n", tc.TaskAPIURL)
		fmt.Fprintf(&b, "- Read/write authorized room app entities: GET/POST %s/task/apps/{appId}/entities\n", tc.TaskAPIURL)
		fmt.Fprintf(&b, "- Send inline interactive A2UI message to this room: POST %s/task/send-a2ui\n", tc.TaskAPIURL)
		fmt.Fprintf(&b, "- Update inline A2UI message data in place: PATCH %s/task/events/{seq}/a2ui-data\n", tc.TaskAPIURL)
		fmt.Fprintf(&b, "- Pin or unpin one of your messages in this room (max 3): POST %s/task/pins | DELETE %s/task/pins/{seq}\n", tc.TaskAPIURL, tc.TaskAPIURL)
		b.WriteString("</open_im_task_api>\n\n")
	}

	roomName := tc.RoomName
	if roomName == "" {
		roomName = tc.RoomID
	}

	if tc.EventKind == imclient.EventA2UIMessageAction {
		writeA2UIActionPrompt(&b, tc, roomName)
		return b.String()
	}

	sender := tc.SenderName
	if sender == "" {
		sender = tc.SenderID
	}
	if sender == "" {
		sender = "群友"
	}
	cleanMsg := strings.TrimSpace(tc.UserMessage)

	fmt.Fprintf(&b,
		"<open_im_message workspace_id=%q room_id=%q room_name=%q seq=%q sender_id=%q sender=%q is_owner=%q is_mentioned=%q>\n%s\n</open_im_message>\n",
		tc.WorkspaceID,
		tc.RoomID,
		roomName,
		strconv.FormatInt(tc.Seq, 10),
		tc.SenderID,
		sender,
		strconv.FormatBool(tc.IsOwner),
		strconv.FormatBool(tc.IsMentioned),
		cleanMsg,
	)
	return b.String()
}

func writeA2UIActionPrompt(b *strings.Builder, tc TurnContext, roomName string) {
	targetSeq, hasTargetSeq := extractInt64Field(tc.EventPayload, "target_seq", "message_seq")
	if !hasTargetSeq && tc.ReplyToSeq != nil && *tc.ReplyToSeq > 0 {
		targetSeq = *tc.ReplyToSeq
		hasTargetSeq = true
	}
	targetSeqStr := ""
	if hasTargetSeq && targetSeq > 0 {
		targetSeqStr = strconv.FormatInt(targetSeq, 10)
	}

	actionName := extractA2UIActionName(tc.EventPayload)

	actorID := strings.TrimSpace(tc.SenderID)
	if actorID == "" {
		actorID = extractStringField(tc.EventPayload, "actor_id")
	}
	actor := strings.TrimSpace(tc.SenderName)
	if actor == "" {
		actor = extractStringField(tc.EventPayload, "actor_name")
	}
	if actor == "" {
		actor = actorID
	}
	if actor == "" {
		actor = "群友"
	}

	versionStr := ""
	if ver, ok := extractInt64Field(tc.EventPayload, "a2ui_version", "version", "current_version"); ok {
		versionStr = strconv.FormatInt(ver, 10)
	}

	if tc.EventPayload != nil {
		for _, key := range []string{"current_data", "a2ui_data"} {
			if curData, ok := tc.EventPayload[key]; ok && curData != nil {
				if raw, err := json.Marshal(curData); err == nil {
					fmt.Fprintf(b,
						"<open_im_a2ui_current_data target_seq=%q a2ui_version=%q>\n%s\n</open_im_a2ui_current_data>\n\n",
						targetSeqStr,
						versionStr,
						string(raw),
					)
				}
				break
			}
		}
	}

	payloadJSON := marshalA2UIActionPayload(tc.EventPayload)

	fmt.Fprintf(b,
		"<open_im_a2ui_action target_seq=%q action=%q actor_id=%q actor=%q a2ui_version=%q workspace_id=%q room_id=%q room_name=%q seq=%q is_owner=%q>\n%s\n</open_im_a2ui_action>\n",
		targetSeqStr,
		actionName,
		actorID,
		actor,
		versionStr,
		tc.WorkspaceID,
		tc.RoomID,
		roomName,
		strconv.FormatInt(tc.Seq, 10),
		strconv.FormatBool(tc.IsOwner),
		payloadJSON,
	)

	if tc.TaskAPIURL != "" && targetSeq > 0 {
		fmt.Fprintf(b,
			"To update this inline A2UI card in place without posting a new chat bubble, call PATCH %s/task/events/%d/a2ui-data (Authorization: Bearer $OPENIM_TASK_TOKEN) and output [NO_REPLY].\n",
			tc.TaskAPIURL,
			targetSeq,
		)
	}
}

func extractInt64Field(m map[string]any, keys ...string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch n := v.(type) {
		case int64:
			return n, true
		case int:
			return int64(n), true
		case int32:
			return int64(n), true
		case float64:
			return int64(n), true
		case json.Number:
			if parsed, err := n.Int64(); err == nil {
				return parsed, true
			}
		case string:
			if parsed, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
				return parsed, true
			}
		}
	}
	return 0, false
}

func extractStringField(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if s, ok := m[k].(string); ok {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func extractA2UIActionName(m map[string]any) string {
	if m == nil {
		return ""
	}
	if s := extractStringField(m, "action", "action_name", "name"); s != "" {
		return s
	}
	if nested, ok := m["action"].(map[string]any); ok {
		return extractStringField(nested, "name", "type")
	}
	return ""
}

func marshalA2UIActionPayload(m map[string]any) string {
	if m == nil {
		return "{}"
	}
	for _, key := range []string{"payload", "action_payload"} {
		if raw, ok := m[key]; ok && raw != nil {
			if b, err := json.Marshal(raw); err == nil {
				return string(b)
			}
		}
	}
	ignored := map[string]struct{}{
		"target_seq":      {},
		"message_seq":     {},
		"action":          {},
		"action_name":     {},
		"name":            {},
		"actor_id":        {},
		"actor_name":      {},
		"a2ui_version":    {},
		"version":         {},
		"current_version": {},
		"current_data":    {},
		"a2ui_data":       {},
		"text":            {},
		"bot_id":          {},
		"target_bot_id":   {},
	}
	extra := make(map[string]any)
	for k, v := range m {
		if _, skip := ignored[k]; skip {
			continue
		}
		extra[k] = v
	}
	if len(extra) == 0 {
		return "{}"
	}
	b, err := json.Marshal(extra)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// FitArgvPrompt ensures argv-passed prompts (e.g., OpenClaw --message) fit within OS command-line limits
// while preserving the core <open_im_message>/<open_im_a2ui_action> and <open_im_task_api> sections intact.
func FitArgvPrompt(prompt string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 24000
	}
	if len(prompt) <= maxBytes {
		return prompt
	}

	// Preserve everything from <open_im_attachments> / <open_im_task_api> / <open_im_a2ui_action> / <open_im_message> onward if possible.
	for _, marker := range []string{"<open_im_attachments>", "<open_im_task_api>", "<open_im_a2ui_current_data ", "<open_im_a2ui_action ", "<open_im_message "} {
		if idx := strings.Index(prompt, marker); idx > 0 {
			tail := prompt[idx:]
			if len(tail) < maxBytes-128 {
				headBudget := maxBytes - len(tail) - 64
				if headBudget > 200 {
					head := truncateUTF8(prompt[:idx], headBudget)
					return head + "\n...[truncated for argv limit]...\n\n" + tail
				}
				return tail
			}
		}
	}
	return truncateUTF8(prompt, maxBytes-32) + "\n...[truncated]"
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}
