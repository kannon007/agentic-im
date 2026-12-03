package daemon

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/imclient"
	"github.com/kannon007/agentic-im/bridges/agentic-bridge/internal/protocol"
)

const maxAttachmentDownloadBytes = 10 << 20

func (d *Daemon) enqueueDelivery(ctx context.Context, deliv imclient.BotDelivery, ackAfter bool) {
	ev := deliv.Event
	if ev.RoomID == "" {
		ev.RoomID = deliv.RoomID
	}
	if ev.WorkspaceID == "" {
		ev.WorkspaceID = d.cfg.WorkspaceID
	}
	deliv.Event = ev

	// Immediately unblock any mid-turn WaitForCardAnswer call before queuing ACK behind the turn.
	if ev.Kind == imclient.EventA2UICardAnswered && d.taskAPI != nil {
		d.taskAPI.NotifyCardAnswer(ev)
	}

	if ev.ActorID == d.cfg.BotID {
		return
	}

	isA2UIAction := ev.Kind == imclient.EventA2UIMessageAction
	isMentionEvent := ev.Kind == imclient.EventChatMessage || ev.Kind == imclient.EventAgentTaskQueued
	shouldHandle := false
	if isA2UIAction {
		shouldHandle = true
	} else if deliv.IsMentioned {
		shouldHandle = isMentionEvent
	} else if d.cfg.HandleAllMessages && ev.Kind == imclient.EventChatMessage {
		shouldHandle = !d.isBotOrSystemActor(ev)
	}
	if !shouldHandle {
		if ackAfter && ev.Seq > 0 {
			d.enqueueRoomTask(ctx, ev.RoomID, queuedTask{
				delivery:   deliv,
				ackOnlySeq: ev.Seq,
			})
		}
		return
	}

	replySeq := ev.Seq
	if ev.Kind == imclient.EventAgentTaskQueued && ev.ReplyToSeq != nil && *ev.ReplyToSeq > 0 {
		replySeq = *ev.ReplyToSeq
	}
	if !d.markReplied(ev.RoomID, replySeq) {
		if ackAfter && ev.Seq > 0 {
			d.enqueueRoomTask(ctx, ev.RoomID, queuedTask{
				delivery:   deliv,
				ackOnlySeq: ev.Seq,
			})
		}
		return
	}

	d.enqueueRoomTask(ctx, ev.RoomID, queuedTask{
		delivery: deliv,
		ackAfter: ackAfter,
		replySeq: replySeq,
	})
}

func (d *Daemon) prepareAttachments(
	ctx context.Context,
	roomID string,
	ev imclient.RoomEvent,
	ancestors []imclient.RoomEvent,
	inputDir string,
) ([]protocol.PromptAttachment, []string) {
	if inputDir == "" {
		return nil, nil
	}
	type candidate struct {
		seq int64
		att imclient.Attachment
	}
	var candidates []candidate
	for _, anc := range ancestors {
		if att, ok := anc.Attachment(); ok {
			candidates = append(candidates, candidate{seq: anc.Seq, att: att})
		}
	}
	if att, ok := ev.Attachment(); ok {
		candidates = append(candidates, candidate{seq: ev.Seq, att: att})
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	var out []protocol.PromptAttachment
	var images []string
	seen := make(map[string]struct{})
	for idx, c := range candidates {
		if c.att.ArtifactID == "" {
			continue
		}
		if _, dup := seen[c.att.ArtifactID]; dup {
			continue
		}
		seen[c.att.ArtifactID] = struct{}{}

		data, ct, srvName, err := d.client.DownloadArtifact(ctx, roomID, c.att.ArtifactID, maxAttachmentDownloadBytes)
		if err != nil {
			d.cfg.Logger.Printf("download attachment %s warning: %v", c.att.ArtifactID, err)
			continue
		}
		name := sanitizeLocalFilename(c.att.Filename)
		if name == "" {
			name = sanitizeLocalFilename(srvName)
		}
		if name == "" {
			name = c.att.ArtifactID
		}
		dest := filepath.Join(inputDir, fmt.Sprintf("%02d_%s", idx+1, name))
		if err := os.WriteFile(dest, data, 0o600); err != nil {
			continue
		}
		if ct == "" {
			ct = c.att.ContentType
		}
		out = append(out, protocol.PromptAttachment{
			LocalPath:   dest,
			Filename:    name,
			MediaKind:   c.att.MediaKind,
			ContentType: ct,
			Size:        int64(len(data)),
			SourceSeq:   c.seq,
		})
		if c.att.MediaKind == "image" || strings.HasPrefix(strings.ToLower(ct), "image/") {
			images = append(images, dest)
		}
	}
	return out, images
}

func roomMentionTargets(room imclient.Room, botID string) []string {
	targets := make([]string, 0, len(room.Members)+1)
	if botID != "" {
		targets = append(targets, botID)
	}
	for _, m := range room.Members {
		if m.Kind == imclient.ActorBot || m.ID == botID {
			if m.Name != "" {
				targets = append(targets, m.Name)
			}
			if m.ID != "" {
				targets = append(targets, m.ID)
			}
		}
	}
	return targets
}

func sanitizeLocalFilename(name string) string {
	name = strings.TrimSpace(filepath.Base(name))
	if name == "" || name == "." || name == ".." || name == "/" || name == "\\" {
		return ""
	}
	name = strings.ReplaceAll(name, "..", "_")
	return name
}

func (d *Daemon) isBotOrSystemActor(ev imclient.RoomEvent) bool {
	if ev.ActorKind == imclient.ActorBot || ev.ActorKind == imclient.ActorSystem {
		return true
	}
	if ev.ActorKind == "" {
		if room, ok := d.getRoom(ev.RoomID); ok {
			for _, m := range room.Members {
				if m.ID == ev.ActorID && (m.Kind == imclient.ActorBot || m.Kind == imclient.ActorSystem) {
					return true
				}
			}
		}
	}
	return false
}

func loadSkillFiles(rawPaths string, logger *log.Logger) string {
	var sections []string
	for _, part := range strings.Split(rawPaths, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		rawSkill, err := os.ReadFile(p)
		if err != nil {
			if logger != nil {
				logger.Printf("read skill_file %q warning: %v", p, err)
			}
			continue
		}
		if trimmed := strings.TrimSpace(string(rawSkill)); trimmed != "" {
			sections = append(sections, trimmed)
		}
	}
	return strings.Join(sections, "\n\n---\n\n")
}
