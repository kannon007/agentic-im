package kernel

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

func appProposeCooldownKey(wsID, roomID, botID string) string {
	return "app_propose_24h:" + normWS(wsID) + ":" + roomID + ":" + botID
}

func appProposeMuteKey(wsID, roomID, botID string) string {
	return "app_propose_mute:" + normWS(wsID) + ":" + roomID + ":" + botID
}

func ValidateAppSpec(spec *domain.AppSpec) error {
	if spec.AppID == "" || spec.Name == "" {
		return fmt.Errorf("app_id and name are required")
	}
	if spec.Version < 1 {
		spec.Version = 1
	}
	if spec.Runtime == "" {
		spec.Runtime = domain.AppRuntimeDeclarative
	}
	switch spec.Runtime {
	case domain.AppRuntimeDeclarative:
		return nil
	case domain.AppRuntimeExternalWeb:
		if spec.ExternalWeb == nil {
			return domain.ErrInvalidExternalURL
		}
		rawURL := strings.TrimSpace(spec.ExternalWeb.URL)
		lower := strings.ToLower(rawURL)
		if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "file:") {
			return domain.ErrInvalidExternalURL
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Host == "" {
			return domain.ErrInvalidExternalURL
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme == "https" {
			return nil
		}
		if scheme == "http" && spec.ExternalWeb.AllowLanHTTP {
			return nil
		}
		return domain.ErrInvalidExternalURL
	default:
		return fmt.Errorf("unknown app runtime %q", spec.Runtime)
	}
}

func ValidateAdditiveUpgrade(oldSpec, newSpec domain.AppSpec) error {
	if oldSpec.Runtime == domain.AppRuntimeExternalWeb || newSpec.Runtime == domain.AppRuntimeExternalWeb {
		return nil
	}
	newFields := make(map[string]domain.AppField, len(newSpec.Fields))
	for _, f := range newSpec.Fields {
		newFields[f.Key] = f
	}
	for _, oldF := range oldSpec.Fields {
		nf, exists := newFields[oldF.Key]
		if !exists {
			return domain.ErrNonAdditiveUpgrade
		}
		if oldF.Type != "" && nf.Type != "" && nf.Type != oldF.Type {
			return domain.ErrNonAdditiveUpgrade
		}
	}
	newStates := make(map[string]struct{}, len(newSpec.FSM.States))
	for _, st := range newSpec.FSM.States {
		newStates[st] = struct{}{}
	}
	for _, oldSt := range oldSpec.FSM.States {
		if _, exists := newStates[oldSt]; !exists {
			return domain.ErrNonAdditiveUpgrade
		}
	}
	return nil
}

func (k *Kernel) InstallApp(ctx context.Context, wsID, roomID, actorID string, actorKind domain.ActorKind, spec domain.AppSpec) (domain.RoomEvent, error) {
	wsID = normWS(wsID)
	if err := ValidateAppSpec(&spec); err != nil {
		return domain.RoomEvent{}, err
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	if actorKind == "" {
		actorKind = domain.ActorHuman
	}
	if actorKind == domain.ActorBot {
		m, isMember := findBotMember(r, actorID)
		if !isMember || m.AppCapability != domain.AppCapManage {
			return domain.RoomEvent{}, domain.ErrNonAdminAppCreate
		}
	} else if !isAdmin(r, actorID) {
		return domain.RoomEvent{}, domain.ErrNonAdminAppCreate
	}

	var out []domain.RoomEvent
	if err := k.installAppLocked(ctx, &r, actorID, actorKind, spec, &out); err != nil {
		return domain.RoomEvent{}, err
	}
	return out[0], nil
}

func (k *Kernel) installAppLocked(ctx context.Context, r *domain.Room, actorID string, actorKind domain.ActorKind, spec domain.AppSpec, out *[]domain.RoomEvent) error {
	if err := ValidateAppSpec(&spec); err != nil {
		return err
	}
	if r.Apps == nil {
		r.Apps = make(map[string]domain.AppSpec)
	}
	if r.AppEntities == nil {
		r.AppEntities = make(map[string][]domain.AppEntity)
	}
	r.Apps[spec.AppID] = spec
	if _, exists := r.AppEntities[spec.AppID]; !exists {
		r.AppEntities[spec.AppID] = []domain.AppEntity{}
	}
	if err := k.drivers.Store.SaveRoom(ctx, *r); err != nil {
		return err
	}
	ev, _, err := k.appendAndPublishLocked(ctx, r, domain.RoomEvent{
		WorkspaceID: r.WorkspaceID,
		RoomID:      r.RoomID,
		Kind:        domain.EventAppInstalled,
		ActorID:     actorID,
		ActorName:   memberName(*r, actorID),
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"app_id": spec.AppID,
			"name":   spec.Name,
			"spec":   spec,
		},
	})
	if err != nil {
		return err
	}
	*out = append(*out, ev)
	return nil
}

func (k *Kernel) ProposeApp(ctx context.Context, wsID, roomID, actorID string, actorKind domain.ActorKind, spec domain.AppSpec, note string) (domain.RoomEvent, error) {
	wsID = normWS(wsID)
	if err := ValidateAppSpec(&spec); err != nil {
		return domain.RoomEvent{}, err
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	if actorKind == "" {
		actorKind = domain.ActorHuman
	}
	if actorKind == domain.ActorBot {
		m, isMember := findBotMember(r, actorID)
		if !isMember || (m.AppCapability != domain.AppCapPropose && m.AppCapability != domain.AppCapManage) {
			return domain.RoomEvent{}, domain.ErrNonAdminAppCreate
		}
		if _, muted, err := k.drivers.Cache.Get(ctx, appProposeMuteKey(wsID, roomID, actorID)); err == nil && muted {
			return domain.RoomEvent{}, domain.ErrProposalCooldown
		}
		okCooldown, err := k.drivers.Cache.SetNXWithTTL(ctx, appProposeCooldownKey(wsID, roomID, actorID), []byte("1"), 24*time.Hour)
		if err != nil {
			return domain.RoomEvent{}, err
		}
		if !okCooldown {
			return domain.RoomEvent{}, domain.ErrProposalCooldown
		}
	} else if !isAdmin(r, actorID) {
		return domain.RoomEvent{}, domain.ErrNonAdminAppCreate
	}

	var admins []string
	for _, m := range r.Members {
		if m.IsAdmin && m.Kind == domain.ActorHuman {
			admins = append(admins, m.ID)
		}
	}
	actorName := memberName(r, actorID)
	if note == "" {
		note = fmt.Sprintf("%s 提议为群聊添加「%s」应用。", actorName, spec.Name)
	}
	expiresAt := time.Now().Add(24 * time.Hour).UnixMilli()
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventA2UICardCreated,
		ActorID:     actorID,
		ActorName:   actorName,
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		HopCount:    1,
		Payload: map[string]any{
			"surface_type":       "app_install_proposal",
			"title":              fmt.Sprintf("提议安装群应用：%s", spec.Name),
			"text":               note,
			"options":            []string{"批准安装", "暂不需要"},
			"recommend":          0,
			"bot_id":             actorID,
			"spec":               spec,
			"allowed_responders": admins,
			"expires_at_ms":      expiresAt,
			"state":              "open",
		},
	})
	return ev, err
}

func (k *Kernel) UpgradeApp(ctx context.Context, wsID, roomID, appID, actorID string, actorKind domain.ActorKind, newSpec domain.AppSpec) (domain.RoomEvent, domain.AppSpec, error) {
	wsID = normWS(wsID)
	newSpec.AppID = appID
	if err := ValidateAppSpec(&newSpec); err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}

	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrRoomNotFound
	}
	oldSpec, exists := r.Apps[appID]
	if !exists {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrAppNotFound
	}
	if actorKind == "" {
		actorKind = domain.ActorHuman
	}
	if actorKind == domain.ActorBot {
		m, isMember := findBotMember(r, actorID)
		if !isMember || m.AppCapability != domain.AppCapManage {
			return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrInvalidAppCapability
		}
	} else if !isAdmin(r, actorID) {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrNotRoomAdmin
	}

	if err := ValidateAdditiveUpgrade(oldSpec, newSpec); err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	if newSpec.Version <= oldSpec.Version {
		newSpec.Version = oldSpec.Version + 1
	}

	if err := k.drivers.Store.SaveAppSnapshot(ctx, wsID, roomID, oldSpec); err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	r.Apps[appID] = newSpec
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventAppUpgraded,
		ActorID:     actorID,
		ActorName:   memberName(r, actorID),
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"app_id":       appID,
			"from_version": oldSpec.Version,
			"to_version":   newSpec.Version,
			"spec":         newSpec,
		},
	})
	return ev, newSpec, err
}

func (k *Kernel) RollbackApp(ctx context.Context, wsID, roomID, appID, adminID string) (domain.RoomEvent, domain.AppSpec, error) {
	wsID = normWS(wsID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrRoomNotFound
	}
	if !isAdmin(r, adminID) {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrNotRoomAdmin
	}
	curSpec, exists := r.Apps[appID]
	if !exists {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrAppNotFound
	}
	prevSpec, found, err := k.drivers.Store.PopAppSnapshot(ctx, wsID, roomID, appID)
	if err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	if !found {
		return domain.RoomEvent{}, domain.AppSpec{}, domain.ErrNoAppSnapshot
	}
	r.Apps[appID] = prevSpec
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, domain.AppSpec{}, err
	}
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventAppRolledBack,
		ActorID:     adminID,
		ActorName:   memberName(r, adminID),
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"app_id":       appID,
			"from_version": curSpec.Version,
			"to_version":   prevSpec.Version,
			"spec":         prevSpec,
		},
	})
	return ev, prevSpec, err
}

func (k *Kernel) UpdateAppConfig(ctx context.Context, wsID, roomID, appID, adminID string, authorizedWriterBots, maintainerBots []string) (domain.AppSpec, error) {
	wsID = normWS(wsID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.AppSpec{}, err
	}
	if !ok {
		return domain.AppSpec{}, domain.ErrRoomNotFound
	}
	if !isAdmin(r, adminID) {
		return domain.AppSpec{}, domain.ErrNotRoomAdmin
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.AppSpec{}, domain.ErrAppNotFound
	}
	if authorizedWriterBots != nil {
		spec.AuthorizedWriterBots = append([]string(nil), authorizedWriterBots...)
	}
	if maintainerBots != nil {
		spec.MaintainerBots = append([]string(nil), maintainerBots...)
	}
	r.Apps[appID] = spec
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.AppSpec{}, err
	}
	_, _, _ = k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventSystemNotice,
		ActorID:     "system",
		ActorName:   "系统",
		ActorKind:   domain.ActorSystem,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"text":   fmt.Sprintf("管理员更新了应用「%s」的授权配置", spec.Name),
			"app_id": appID,
		},
	})
	return spec, nil
}

func (k *Kernel) DeleteApp(ctx context.Context, wsID, roomID, appID, adminID string) error {
	wsID = normWS(wsID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrRoomNotFound
	}
	if !isAdmin(r, adminID) {
		return domain.ErrNotRoomAdmin
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.ErrAppNotFound
	}
	delete(r.Apps, appID)
	delete(r.AppEntities, appID)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return err
	}
	_, _, _ = k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventSystemNotice,
		ActorID:     "system",
		ActorName:   "系统",
		ActorKind:   domain.ActorSystem,
		OwnerGate:   domain.GateNotApplicable,
		Payload: map[string]any{
			"text":   fmt.Sprintf("管理员卸载了群应用「%s」", spec.Name),
			"app_id": appID,
		},
	})
	return nil
}

func (k *Kernel) GetAppEntities(ctx context.Context, wsID, roomID, appID, actorID string) (domain.AppSpec, []domain.AppEntity, error) {
	wsID = normWS(wsID)
	k.locks.RLock(wsID, roomID)
	defer k.locks.RUnlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.AppSpec{}, nil, err
	}
	if !ok {
		return domain.AppSpec{}, nil, domain.ErrRoomNotFound
	}
	if actorID != "" {
		if _, isMember := findMember(r, actorID); !isMember {
			return domain.AppSpec{}, nil, domain.ErrNotRoomMember
		}
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.AppSpec{}, nil, domain.ErrAppNotFound
	}
	return spec, cloneEntities(r.AppEntities[appID]), nil
}

type UpsertEntityInput struct {
	WorkspaceID      string
	RoomID           string
	AppID            string
	ActorID          string
	ActorKind        domain.ActorKind
	Entity           domain.AppEntity
	ExpectedVersion  *int
	MicroCapsuleText string
	ClientMsgID      string
}

func (k *Kernel) UpsertAppEntity(ctx context.Context, in UpsertEntityInput) (domain.RoomEvent, domain.AppEntity, bool, error) {
	wsID := normWS(in.WorkspaceID)
	if in.ActorKind == "" {
		in.ActorKind = domain.ActorBot
	}

	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, in.Entity, true, nil
		}
	}

	k.locks.Lock(wsID, in.RoomID)
	defer k.locks.Unlock(wsID, in.RoomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, in.RoomID)
	if err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrRoomNotFound
	}
	if in.ClientMsgID != "" {
		if existing, hit, err := k.lookupIdemCache(ctx, wsID, in.RoomID, in.ActorID, in.ClientMsgID); err == nil && hit {
			return existing, in.Entity, true, nil
		}
	}

	spec, exists := r.Apps[in.AppID]
	if !exists {
		return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrAppNotFound
	}
	member, isMember := findMember(r, in.ActorID)
	if !isMember {
		return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrNotRoomMember
	}

	isAuthorizedBot := false
	botOwner := ""
	if in.ActorKind == domain.ActorBot || member.Kind == domain.ActorBot {
		if !slices.Contains(spec.AuthorizedWriterBots, in.ActorID) {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrUnauthorizedBotWriter
		}
		if member.AppCapability == domain.AppCapNone {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrUnauthorizedBotWriter
		}
		isAuthorizedBot = true
		botOwner = member.OwnerUserID
	}

	entities := r.AppEntities[in.AppID]
	prevSnapshot := cloneEntities(entities)
	now := time.Now().UnixMilli()
	ent := in.Entity
	ent.AppID = in.AppID
	ent.UpdatedAtMs = now
	if ent.Fields == nil {
		ent.Fields = make(map[string]any)
	}
	if ent.Status == "" {
		ent.Status = spec.FSM.Initial
	}
	ent.Fields["status"] = ent.Status

	targetIdx := -1
	for i := range entities {
		if entities[i].EntityID == ent.EntityID {
			targetIdx = i
			break
		}
	}
	if targetIdx >= 0 {
		if in.ExpectedVersion != nil && *in.ExpectedVersion != entities[targetIdx].Version {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrVersionConflict
		}
		if err := domain.ValidateFSMTransition(spec, entities[targetIdx], ent.Status, in.ActorID, isAdmin(r, in.ActorID), isAuthorizedBot, botOwner); err != nil {
			return domain.RoomEvent{}, domain.AppEntity{}, false, err
		}
		if ent.CreatorID == "" {
			ent.CreatorID = entities[targetIdx].CreatorID
		}
		if ent.CreatorName == "" {
			ent.CreatorName = entities[targetIdx].CreatorName
		}
		ent.Version = entities[targetIdx].Version + 1
		entities[targetIdx] = ent
	} else {
		if in.ExpectedVersion != nil && *in.ExpectedVersion != 0 {
			return domain.RoomEvent{}, domain.AppEntity{}, false, domain.ErrVersionConflict
		}
		if ent.CreatorID == "" {
			ent.CreatorID = in.ActorID
		}
		if ent.CreatorName == "" {
			ent.CreatorName = memberName(r, in.ActorID)
		}
		ent.Version = 1
		entities = append([]domain.AppEntity{ent}, entities...)
	}
	r.AppEntities[in.AppID] = entities
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}

	var capsule *domain.MicroCapsule
	if in.MicroCapsuleText != "" {
		capsule = &domain.MicroCapsule{
			AppID:    in.AppID,
			EntityID: ent.EntityID,
			Text:     in.MicroCapsuleText,
		}
	}
	var replyTo *int64
	if ent.SourceSeq > 0 {
		s := ent.SourceSeq
		replyTo = &s
	}

	ev, dedup, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID:  wsID,
		RoomID:       in.RoomID,
		ClientMsgID:  in.ClientMsgID,
		Kind:         domain.EventAppStatePatched,
		ActorID:      in.ActorID,
		ActorName:    memberName(r, in.ActorID),
		ActorKind:    in.ActorKind,
		OwnerGate:    domain.GateNotApplicable,
		HopCount:     1,
		ReplyToSeq:   replyTo,
		MicroCapsule: capsule,
		Payload: map[string]any{
			"app_id":    in.AppID,
			"entity_id": ent.EntityID,
			"entity":    ent,
		},
	})
	if err != nil {
		return domain.RoomEvent{}, domain.AppEntity{}, false, err
	}
	if dedup {
		return ev, ent, true, nil
	}
	rk := roomKey(wsID, in.RoomID)
	k.undoMu.Lock()
	k.undoStacks[rk] = append(k.undoStacks[rk], patchHistoryEntry{
		AppID:        in.AppID,
		PatchSeq:     ev.Seq,
		PrevEntities: prevSnapshot,
	})
	k.undoMu.Unlock()
	return ev, ent, false, nil
}

// UpsertAppEntityByBot preserves the clean helper signature for bots.
func (k *Kernel) UpsertAppEntityByBot(
	ctx context.Context,
	workspaceID, roomID, appID, botID string,
	entity domain.AppEntity,
	microCapsuleText string,
) (domain.RoomEvent, error) {
	ev, _, _, err := k.UpsertAppEntity(ctx, UpsertEntityInput{
		WorkspaceID:      workspaceID,
		RoomID:           roomID,
		AppID:            appID,
		ActorID:          botID,
		ActorKind:        domain.ActorBot,
		Entity:           entity,
		MicroCapsuleText: microCapsuleText,
	})
	return ev, err
}

func (k *Kernel) TransitionEntity(ctx context.Context, workspaceID, roomID, appID, entityID, nextStatus, actorID string, expectedVersion *int) (domain.RoomEvent, error) {
	wsID := normWS(workspaceID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	spec, exists := r.Apps[appID]
	if !exists {
		return domain.RoomEvent{}, domain.ErrAppNotFound
	}
	entities := r.AppEntities[appID]
	targetIdx := -1
	for i := range entities {
		if entities[i].EntityID == entityID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return domain.RoomEvent{}, domain.ErrEntityNotFound
	}
	ent := entities[targetIdx]
	if expectedVersion != nil && *expectedVersion != ent.Version {
		return domain.RoomEvent{}, domain.ErrVersionConflict
	}

	admin := isAdmin(r, actorID)
	isAuthorizedBot := slices.Contains(spec.AuthorizedWriterBots, actorID)
	botOwner := ""
	actorKind := domain.ActorHuman
	if b, hasBot := findBotMember(r, actorID); hasBot {
		botOwner = b.OwnerUserID
		actorKind = domain.ActorBot
	}
	if err := domain.ValidateFSMTransition(spec, ent, nextStatus, actorID, admin, isAuthorizedBot, botOwner); err != nil {
		return domain.RoomEvent{}, err
	}

	prevSnapshot := cloneEntities(entities)
	entities[targetIdx].Status = nextStatus
	if entities[targetIdx].Fields == nil {
		entities[targetIdx].Fields = make(map[string]any)
	}
	entities[targetIdx].Fields["status"] = nextStatus
	entities[targetIdx].Version++
	entities[targetIdx].UpdatedAtMs = time.Now().UnixMilli()
	r.AppEntities[appID] = entities
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, err
	}

	var replyTo *int64
	if ent.SourceSeq > 0 {
		s := ent.SourceSeq
		replyTo = &s
	}
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventAppStatePatched,
		ActorID:     actorID,
		ActorName:   memberName(r, actorID),
		ActorKind:   actorKind,
		OwnerGate:   domain.GateNotApplicable,
		ReplyToSeq:  replyTo,
		Payload: map[string]any{
			"app_id":      appID,
			"entity_id":   entityID,
			"next_status": nextStatus,
			"entity":      entities[targetIdx],
		},
	})
	if err != nil {
		return domain.RoomEvent{}, err
	}
	rk := roomKey(wsID, roomID)
	k.undoMu.Lock()
	k.undoStacks[rk] = append(k.undoStacks[rk], patchHistoryEntry{
		AppID:        appID,
		PatchSeq:     ev.Seq,
		PrevEntities: prevSnapshot,
	})
	k.undoMu.Unlock()
	return ev, nil
}

func (k *Kernel) UndoLastAppPatch(ctx context.Context, workspaceID, roomID, appID, actorID string) (domain.RoomEvent, error) {
	wsID := normWS(workspaceID)
	k.locks.Lock(wsID, roomID)
	defer k.locks.Unlock(wsID, roomID)

	r, ok, err := k.drivers.Store.GetRoom(ctx, wsID, roomID)
	if err != nil {
		return domain.RoomEvent{}, err
	}
	if !ok {
		return domain.RoomEvent{}, domain.ErrRoomNotFound
	}
	rk := roomKey(wsID, roomID)
	k.undoMu.Lock()
	stack := k.undoStacks[rk]
	idx := -1
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i].AppID == appID {
			idx = i
			break
		}
	}
	if idx < 0 {
		k.undoMu.Unlock()
		return domain.RoomEvent{}, domain.ErrNothingToUndo
	}
	entry := stack[idx]
	k.undoStacks[rk] = append(stack[:idx], stack[idx+1:]...)
	k.undoMu.Unlock()

	r.AppEntities[appID] = cloneEntities(entry.PrevEntities)
	if err := k.drivers.Store.SaveRoom(ctx, r); err != nil {
		return domain.RoomEvent{}, err
	}
	revertedSeq := entry.PatchSeq
	ev, _, err := k.appendAndPublishLocked(ctx, &r, domain.RoomEvent{
		WorkspaceID: wsID,
		RoomID:      roomID,
		Kind:        domain.EventAppStateReverted,
		ActorID:     actorID,
		ActorName:   memberName(r, actorID),
		ActorKind:   domain.ActorHuman,
		OwnerGate:   domain.GateNotApplicable,
		ReplyToSeq:  &revertedSeq,
		Payload: map[string]any{
			"app_id":       appID,
			"reverted_seq": entry.PatchSeq,
		},
	})
	return ev, err
}
