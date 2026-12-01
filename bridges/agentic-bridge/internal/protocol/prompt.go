package protocol

import (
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
	SenderID       string
	SenderName     string
	IsOwner        bool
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
		fmt.Fprintf(&b, "- Upload generated file to this room: POST %s/task/upload\n", tc.TaskAPIURL)
		fmt.Fprintf(&b, "- Read/write authorized room app entities: GET/POST %s/task/apps/{appId}/entities\n", tc.TaskAPIURL)
		b.WriteString("</open_im_task_api>\n\n")
	}

	sender := tc.SenderName
	if sender == "" {
		sender = tc.SenderID
	}
	if sender == "" {
		sender = "群友"
	}
	roomName := tc.RoomName
	if roomName == "" {
		roomName = tc.RoomID
	}
	cleanMsg := strings.TrimSpace(tc.UserMessage)

	fmt.Fprintf(&b,
		"<open_im_message workspace_id=%q room_id=%q room_name=%q seq=%q sender_id=%q sender=%q is_owner=%q>\n%s\n</open_im_message>\n",
		tc.WorkspaceID,
		tc.RoomID,
		roomName,
		strconv.FormatInt(tc.Seq, 10),
		tc.SenderID,
		sender,
		strconv.FormatBool(tc.IsOwner),
		cleanMsg,
	)
	return b.String()
}

// FitArgvPrompt ensures argv-passed prompts (e.g., OpenClaw --message) fit within OS command-line limits
// while preserving the core <open_im_message> and <open_im_task_api> sections intact.
func FitArgvPrompt(prompt string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 24000
	}
	if len(prompt) <= maxBytes {
		return prompt
	}

	// Preserve everything from <open_im_attachments> / <open_im_task_api> / <open_im_message> onward if possible.
	for _, marker := range []string{"<open_im_attachments>", "<open_im_task_api>", "<open_im_message "} {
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
