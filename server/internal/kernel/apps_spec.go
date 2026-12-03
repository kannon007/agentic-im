package kernel

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/kannon007/agentic-im/server/internal/domain"
)

const (
	maxUndoStackPerRoom  = 50
	maxA2UITemplateDepth = 8
	maxA2UITemplateNodes = 64
	maxAppEntityBytes    = 64 << 10
)

var allowedA2UIComponents = map[string]struct{}{
	"Column":       {},
	"Row":          {},
	"Wrap":         {},
	"Expandable":   {},
	"Repeat":       {},
	"Text":         {},
	"Badge":        {},
	"Progress":     {},
	"KeyValue":     {},
	"Divider":      {},
	"JumpLink":     {},
	"ExternalLink": {},
	"Button":       {},
}

func validateA2UITemplate(node map[string]any) error {
	count := 0
	return validateA2UINode(node, 1, &count)
}

var disallowedA2UIURLSchemes = []string{
	"javascript:",
	"data:",
	"file:",
	"vbscript:",
	"blob:",
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func validateA2UIURL(nodeType, field string, rawURL any) error {
	urlStr, ok := rawURL.(string)
	if !ok {
		return fmt.Errorf("a2ui node %q field %q must be a string", nodeType, field)
	}
	if hasControlChar(urlStr) {
		return fmt.Errorf("%w: control character in %s %s", domain.ErrInvalidExternalURL, nodeType, field)
	}
	trimmed := strings.TrimSpace(urlStr)
	if trimmed == "" {
		return nil
	}
	if strings.HasPrefix(trimmed, "{{") && strings.HasSuffix(trimmed, "}}") {
		inner := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
		if inner == "" || strings.ContainsAny(inner, "{}") {
			return fmt.Errorf("%w: invalid url template expression in %s", domain.ErrInvalidExternalURL, nodeType)
		}
		innerCompact := strings.ToLower(strings.Join(strings.Fields(inner), ""))
		for _, bad := range disallowedA2UIURLSchemes {
			if strings.Contains(innerCompact, bad) {
				return fmt.Errorf("%w: disallowed url scheme in %s", domain.ErrInvalidExternalURL, nodeType)
			}
		}
		if strings.Contains(inner, ":") {
			return fmt.Errorf("%w: invalid url template expression in %s", domain.ErrInvalidExternalURL, nodeType)
		}
		return nil
	}
	lower := strings.ToLower(trimmed)
	for _, bad := range disallowedA2UIURLSchemes {
		if strings.HasPrefix(lower, bad) {
			return fmt.Errorf("%w: disallowed url scheme in %s", domain.ErrInvalidExternalURL, nodeType)
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("%w: invalid url in %s", domain.ErrInvalidExternalURL, nodeType)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: disallowed url scheme %q in %s", domain.ErrInvalidExternalURL, parsed.Scheme, nodeType)
	}
	return nil
}

func validateA2UINode(node map[string]any, depth int, nodeCount *int) error {
	if node == nil {
		return fmt.Errorf("a2ui item_template node cannot be nil")
	}
	if depth > maxA2UITemplateDepth {
		return fmt.Errorf("a2ui item_template exceeds max depth %d", maxA2UITemplateDepth)
	}
	*nodeCount++
	if *nodeCount > maxA2UITemplateNodes {
		return fmt.Errorf("a2ui item_template exceeds max node count %d", maxA2UITemplateNodes)
	}

	rawType, ok := node["type"]
	if !ok {
		return fmt.Errorf("a2ui item_template node missing required type")
	}
	nodeType, ok := rawType.(string)
	if !ok || nodeType == "" {
		return fmt.Errorf("a2ui item_template node type must be a non-empty string")
	}
	if _, allowed := allowedA2UIComponents[nodeType]; !allowed {
		return fmt.Errorf("disallowed a2ui component type %q", nodeType)
	}

	if nodeType == "ExternalLink" {
		if rawURL, exists := node["url"]; exists && rawURL != nil {
			if err := validateA2UIURL(nodeType, "url", rawURL); err != nil {
				return err
			}
		}
	}
	if nodeType == "Button" {
		if actMap, ok := node["action"].(map[string]any); ok {
			if rawURL, exists := actMap["url"]; exists && rawURL != nil {
				if err := validateA2UIURL(nodeType, "action.url", rawURL); err != nil {
					return err
				}
			}
		}
	}

	for _, slot := range []string{"summary", "content", "item", "template"} {
		if rawChild, exists := node[slot]; exists && rawChild != nil {
			childMap, ok := rawChild.(map[string]any)
			if !ok {
				return fmt.Errorf("a2ui node %q field %q must be an object", nodeType, slot)
			}
			if err := validateA2UINode(childMap, depth+1, nodeCount); err != nil {
				return err
			}
		}
	}

	if rawChildren, exists := node["children"]; exists && rawChildren != nil {
		switch children := rawChildren.(type) {
		case []any:
			for i, item := range children {
				childMap, ok := item.(map[string]any)
				if !ok {
					return fmt.Errorf("a2ui node %q children[%d] must be an object", nodeType, i)
				}
				if err := validateA2UINode(childMap, depth+1, nodeCount); err != nil {
					return err
				}
			}
		case []map[string]any:
			for _, childMap := range children {
				if err := validateA2UINode(childMap, depth+1, nodeCount); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("a2ui node %q children must be an array", nodeType)
		}
	}

	return nil
}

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
		if spec.Surface.SortBy != nil {
			switch spec.Surface.SortBy.Order {
			case "", "asc", "desc":
			default:
				return fmt.Errorf("invalid surface.sort_by.order %q", spec.Surface.SortBy.Order)
			}
			switch spec.Surface.SortBy.Type {
			case "", "string", "number":
			default:
				return fmt.Errorf("invalid surface.sort_by.type %q", spec.Surface.SortBy.Type)
			}
		}
		if spec.Surface.ItemTemplate != nil {
			if err := validateA2UITemplate(spec.Surface.ItemTemplate); err != nil {
				return err
			}
		}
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
