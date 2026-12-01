package bot

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	pricePattern = regexp.MustCompile(`(?:[¥￥$]\s*\d+(?:\.\d+)?|\d+(?:\.\d+)?\s*(?:元|块|rmb|RMB|CNY|cny))`)
	mentionStrip = regexp.MustCompile(`@[\p{L}\p{N}_-]+`)
)

// MentionCommandKind identifies deterministic Phase A reference triggers for starter-bot.
type MentionCommandKind string

const (
	CmdNone       MentionCommandKind = ""
	CmdProposeApp MentionCommandKind = "propose_app"
	CmdCreateApp  MentionCommandKind = "create_app"
	CmdAskCard    MentionCommandKind = "ask_card"
	CmdSlowStream MentionCommandKind = "slow_stream"
)

// MentionCommand holds the parsed deterministic command and its trimmed argument.
type MentionCommand struct {
	Kind MentionCommandKind
	Arg  string
}

// StripBotMentionPrefixes strips @<DisplayName> (exact case-insensitive match,
// longest match first), @<botID>, and fallback @[\p{L}\p{N}_-]+ mentions from text.
func StripBotMentionPrefixes(text string, mentionTargets []string) string {
	targets := normalizeMentionTargets(mentionTargets)
	var b strings.Builder
	b.Grow(len(text))
	lastWasSpace := false

	for i := 0; i < len(text); {
		if text[i] == '@' {
			stripped := 0
			if n := matchMentionTarget(text[i+1:], targets); n > 0 {
				stripped = 1 + n
			} else if loc := mentionStrip.FindStringIndex(text[i:]); loc != nil && loc[0] == 0 {
				stripped = loc[1]
			}
			if stripped > 0 {
				i += stripped
				if lastWasSpace && i < len(text) && text[i] == ' ' {
					i++
				}
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		if size <= 0 {
			size = 1
		}
		chunk := text[i : i+size]
		b.WriteString(chunk)
		lastWasSpace = chunk == " "
		i += size
	}
	return strings.TrimSpace(b.String())
}

func normalizeMentionTargets(raw []string) []string {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		t := strings.TrimSpace(item)
		t = strings.TrimPrefix(t, "@")
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b string) int {
		ra, rb := utf8.RuneCountInString(a), utf8.RuneCountInString(b)
		if ra != rb {
			return cmp.Compare(rb, ra)
		}
		if len(a) != len(b) {
			return cmp.Compare(len(b), len(a))
		}
		return cmp.Compare(a, b)
	})
	return out
}

func matchMentionTarget(rest string, targets []string) int {
	for _, target := range targets {
		targetRunes := utf8.RuneCountInString(target)
		end := 0
		count := 0
		for count < targetRunes && end < len(rest) {
			_, size := utf8.DecodeRuneInString(rest[end:])
			if size <= 0 {
				break
			}
			end += size
			count++
		}
		if count < targetRunes {
			continue
		}
		if !strings.EqualFold(rest[:end], target) {
			continue
		}
		if isMentionBoundary(rest, end) {
			return end
		}
	}
	return 0
}

func isMentionBoundary(rest string, end int) bool {
	if end >= len(rest) {
		return true
	}
	nextR, _ := utf8.DecodeRuneInString(rest[end:])
	return !isMentionTokenRune(nextR)
}

func isMentionTokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-'
}

// ParseMentionCommand extracts deterministic reference commands from a mention message.
func ParseMentionCommand(text string, mentionTargets ...string) MentionCommand {
	cleaned := StripBotMentionPrefixes(text, mentionTargets)
	prefixes := []struct {
		prefix string
		kind   MentionCommandKind
		defArg string
	}{
		{"提议应用", CmdProposeApp, "群协作应用"},
		{"创建应用", CmdCreateApp, "群协作应用"},
		{"发起确认卡", CmdAskCard, "确认执行操作"},
		{"慢速流式", CmdSlowStream, "流式响应与停止中断测试"},
	}
	for _, p := range prefixes {
		if cleaned == p.prefix || strings.HasPrefix(cleaned, p.prefix+" ") || strings.HasPrefix(cleaned, p.prefix+"\t") || strings.HasPrefix(cleaned, p.prefix+"：") || strings.HasPrefix(cleaned, p.prefix+":") {
			rest := strings.TrimSpace(strings.TrimPrefix(cleaned, p.prefix))
			if strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, "：") {
				rest = strings.TrimSpace(strings.TrimLeft(rest, "：:"))
			}
			if rest == "" {
				rest = p.defArg
			}
			return MentionCommand{Kind: p.kind, Arg: rest}
		}
	}
	return MentionCommand{Kind: CmdNone, Arg: cleaned}
}

// BuildCustomAppSpec constructs a clean custom declarative AppSpec for propose/create commands.
func BuildCustomAppSpec(name string, seq int64, botID string) AppSpec {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "群协作应用"
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	slug := fmt.Sprintf("custom-%08x", h.Sum32())
	if seq > 0 {
		slug = fmt.Sprintf("custom-%06x-%d", h.Sum32()&0xffffff, seq)
	}
	return AppSpec{
		Runtime:    "declarative",
		AppID:      slug,
		Name:       name,
		Version:    1,
		EntityName: name,
		Fields: []AppField{
			{Key: "title", Label: "标题", Type: "string", Required: true},
			{Key: "owner", Label: "负责人", Type: "string"},
			{Key: "status", Label: "状态", Type: "enum", Options: []string{"待确认", "进行中", "已完成"}},
		},
		FSM: AppFSM{
			Initial: "待确认",
			States:  []string{"待确认", "进行中", "已完成"},
			Transitions: []AppTransition{
				{From: "待确认", To: "进行中", AllowedActors: []string{"any_member", "authorized_bot", "room_admin"}},
				{From: "进行中", To: "已完成", AllowedActors: []string{"any_member", "authorized_bot", "room_admin"}},
				{From: "待确认", To: "已完成", AllowedActors: []string{"any_member", "authorized_bot", "room_admin"}},
			},
		},
		AuthorizedWriterBots: []string{botID},
		MaintainerBots:       []string{botID},
		Surface: AppSurface{
			Layout:            "list",
			GroupByField:      "status",
			PrimaryTitleField: "title",
			BadgeFields:       []string{"owner"},
		},
	}
}

// BuildSlowStreamChunks produces 10 deterministic UTF-8 chunks for slow streaming tests.
func BuildSlowStreamChunks(topic string) []string {
	topic = strings.TrimSpace(topic)
	if topic == "" {
		topic = "流式响应与停止中断测试"
	}
	chunks := make([]string, 10)
	for i := 0; i < 10; i++ {
		if i == 0 {
			chunks[i] = fmt.Sprintf("慢速流式「%s」[1/10] ", truncateRunes(topic, 40))
		} else if i == 9 {
			chunks[i] = "[10/10] 输出完成。"
		} else {
			chunks[i] = fmt.Sprintf("[%d/10] ", i+1)
		}
	}
	return chunks
}

// AppWritePlan represents a deterministic starter-bot entity create or state transition.
type AppWritePlan struct {
	AppID            string
	ExpectedVersion  int
	Entity           AppEntity
	MicroCapsuleText string
}

// BuildMentionReply generates a deterministic, zero-AI starter reply for @mention events.
func BuildMentionReply(senderName, text string, mountedApps []AppSpec, mentionTargets ...string) string {
	cleaned := StripBotMentionPrefixes(text, mentionTargets)
	if cleaned == "" {
		cleaned = "收到"
	}
	if senderName == "" {
		senderName = "你"
	}

	var appNames []string
	for _, spec := range mountedApps {
		if spec.Runtime == "external_web" {
			continue
		}
		if spec.Name != "" {
			appNames = append(appNames, spec.Name)
		} else {
			appNames = append(appNames, spec.AppID)
		}
	}

	if len(appNames) > 0 {
		return fmt.Sprintf("收到 %s 的消息：「%s」。我是无特权参考 starter-bot（零大模型），已连接当前群应用：%s。", senderName, truncateRunes(cleaned, 80), strings.Join(appNames, "、"))
	}
	return fmt.Sprintf("收到 %s 的消息：「%s」。我是无特权参考 starter-bot（零大模型），协议通道与流式响应正常。", senderName, truncateRunes(cleaned, 80))
}

// SplitStreamChunks splits a reply cleanly into deterministic UTF-8 chunks for ephemeral streaming.
func SplitStreamChunks(reply string, parts int) []string {
	runes := []rune(reply)
	if len(runes) == 0 {
		return nil
	}
	if parts <= 1 || len(runes) <= parts {
		return []string{reply}
	}
	chunkSize := (len(runes) + parts - 1) / parts
	var out []string
	for i := 0; i < len(runes); i += chunkSize {
		end := i + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[i:end]))
	}
	return out
}

// MatchAppAction inspects mounted declarative Room Apps for which botID is an authorized writer
// and applies deterministic starter-bot rules (explicitly zero-AI) to produce a structured writeback.
func MatchAppAction(ev RoomEvent, apps map[string]AppSpec, existing map[string][]AppEntity, botID string, mentionTargets ...string) *AppWritePlan {
	text := strings.TrimSpace(ev.Text())
	if text == "" || len(apps) == 0 {
		return nil
	}
	lower := strings.ToLower(text)
	senderName := ev.ActorName
	if senderName == "" {
		senderName = ev.ActorID
	}

	// Deterministic priority order so multi-app rooms route unambiguously:
	// 1. secondhand-board, 2. camp-split, 3. group-vote, 4. team-tasks.
	order := []string{"secondhand-board", "camp-split", "group-vote", "team-tasks"}
	for _, appID := range order {
		spec, ok := apps[appID]
		if !ok || spec.Runtime == "external_web" {
			continue
		}
		if !slices.Contains(spec.AuthorizedWriterBots, botID) {
			continue
		}
		switch appID {
		case "secondhand-board":
			if plan := matchSecondhand(ev, spec, existing[appID], text, lower, senderName, mentionTargets...); plan != nil {
				return plan
			}
		case "camp-split":
			if plan := matchCampSplit(ev, spec, existing[appID], text, lower, senderName, mentionTargets...); plan != nil {
				return plan
			}
		case "group-vote":
			if plan := matchGroupVote(ev, spec, existing[appID], text, lower, senderName, mentionTargets...); plan != nil {
				return plan
			}
		case "team-tasks":
			if plan := matchTeamTasks(ev, spec, existing[appID], text, lower, senderName, mentionTargets...); plan != nil {
				return plan
			}
		}
	}
	return nil
}

func matchSecondhand(ev RoomEvent, spec AppSpec, current []AppEntity, text, lower, senderName string, mentionTargets ...string) *AppWritePlan {
	if containsAny(lower, "已预订", "预订", "预定", "想要", "reserve") {
		if ent := findMatchingEntity(current, text, "在售"); ent != nil {
			fields := cloneFields(ent.Fields)
			fields["status"] = "已预订"
			return &AppWritePlan{
				AppID:           spec.AppID,
				ExpectedVersion: ent.Version,
				Entity: AppEntity{
					EntityID:    ent.EntityID,
					AppID:       spec.AppID,
					CreatorID:   ent.CreatorID,
					CreatorName: ent.CreatorName,
					Status:      "已预订",
					Fields:      fields,
					SourceSeq:   ev.Seq,
				},
				MicroCapsuleText: fmt.Sprintf("已更新「%s」为已预订", appTitle(spec, "闲置清单")),
			}
		}
	}

	price := extractPrice(text)
	hasSellSignal := containsAny(lower, "闲置", "二手", "转手", "转让", "甩卖", "包邮", "成新", "sell", "for sale") ||
		(strings.Contains(text, "出") && price != "")
	if !hasSellSignal {
		return nil
	}
	if price == "" {
		price = "面议"
	}
	title := cleanHeadline(text, mentionTargets...)
	status := initialStatus(spec, "在售")
	entityID := fmt.Sprintf("sh-%d", ev.Seq)
	return &AppWritePlan{
		AppID:           spec.AppID,
		ExpectedVersion: 0,
		Entity: AppEntity{
			EntityID:    entityID,
			AppID:       spec.AppID,
			CreatorID:   ev.ActorID,
			CreatorName: senderName,
			Status:      status,
			Fields: map[string]any{
				"title":     title,
				"price_cny": price,
				"condition": senderName + " 发布",
				"status":    status,
			},
			SourceSeq: ev.Seq,
		},
		MicroCapsuleText: fmt.Sprintf("已收录到「%s」· %s", appTitle(spec, "闲置清单"), price),
	}
}

func matchCampSplit(ev RoomEvent, spec AppSpec, current []AppEntity, text, lower, senderName string, mentionTargets ...string) *AppWritePlan {
	if containsAny(lower, "已结清", "结清", "settled") {
		if ent := findMatchingEntity(current, text, "待结算"); ent != nil {
			fields := cloneFields(ent.Fields)
			fields["status"] = "已结清"
			return &AppWritePlan{
				AppID:           spec.AppID,
				ExpectedVersion: ent.Version,
				Entity: AppEntity{
					EntityID:    ent.EntityID,
					AppID:       spec.AppID,
					CreatorID:   ent.CreatorID,
					CreatorName: ent.CreatorName,
					Status:      "已结清",
					Fields:      fields,
					SourceSeq:   ev.Seq,
				},
				MicroCapsuleText: fmt.Sprintf("已更新「%s」为已结清", appTitle(spec, "露营 AA 记账")),
			}
		}
	}

	amount := extractPrice(text)
	hasExpenseSignal := containsAny(lower, "aa", "垫付", "花了", "花费", "分摊", "平摊", "买单", "报销", "账单", "露营", "expense", "split", "paid")
	if !hasExpenseSignal || amount == "" {
		return nil
	}
	title := cleanHeadline(text, mentionTargets...)
	status := initialStatus(spec, "待结算")
	entityID := fmt.Sprintf("cs-%d", ev.Seq)
	return &AppWritePlan{
		AppID:           spec.AppID,
		ExpectedVersion: 0,
		Entity: AppEntity{
			EntityID:    entityID,
			AppID:       spec.AppID,
			CreatorID:   ev.ActorID,
			CreatorName: senderName,
			Status:      status,
			Fields: map[string]any{
				"title":      title,
				"amount_cny": amount,
				"payer":      senderName,
				"status":     status,
			},
			SourceSeq: ev.Seq,
		},
		MicroCapsuleText: fmt.Sprintf("已记入「%s」· %s", appTitle(spec, "露营 AA 记账"), amount),
	}
}

func matchGroupVote(ev RoomEvent, spec AppSpec, current []AppEntity, text, lower, senderName string, mentionTargets ...string) *AppWritePlan {
	if containsAny(lower, "已截止", "截止投票", "结束投票", "close poll") {
		if ent := findMatchingEntity(current, text, "进行中"); ent != nil {
			fields := cloneFields(ent.Fields)
			fields["status"] = "已截止"
			return &AppWritePlan{
				AppID:           spec.AppID,
				ExpectedVersion: ent.Version,
				Entity: AppEntity{
					EntityID:    ent.EntityID,
					AppID:       spec.AppID,
					CreatorID:   ent.CreatorID,
					CreatorName: ent.CreatorName,
					Status:      "已截止",
					Fields:      fields,
					SourceSeq:   ev.Seq,
				},
				MicroCapsuleText: fmt.Sprintf("已更新「%s」为已截止", appTitle(spec, "群投票")),
			}
		}
	}

	if !containsAny(lower, "投票", "表决", "选哪个", "二选一", "vote", "poll") {
		return nil
	}
	title := cleanHeadline(text, mentionTargets...)
	status := initialStatus(spec, "进行中")
	entityID := fmt.Sprintf("gv-%d", ev.Seq)
	return &AppWritePlan{
		AppID:           spec.AppID,
		ExpectedVersion: 0,
		Entity: AppEntity{
			EntityID:    entityID,
			AppID:       spec.AppID,
			CreatorID:   ev.ActorID,
			CreatorName: senderName,
			Status:      status,
			Fields: map[string]any{
				"title":   title,
				"summary": senderName + " 发起",
				"status":  status,
			},
			SourceSeq: ev.Seq,
		},
		MicroCapsuleText: fmt.Sprintf("已发起「%s」", appTitle(spec, "群投票")),
	}
}

func matchTeamTasks(ev RoomEvent, spec AppSpec, current []AppEntity, text, lower, senderName string, mentionTargets ...string) *AppWritePlan {
	if containsAny(lower, "已完成", "搞定了", "修好了", "done") {
		if ent := findMatchingEntity(current, text, "进行中"); ent != nil {
			fields := cloneFields(ent.Fields)
			fields["status"] = "已完成"
			return &AppWritePlan{
				AppID:           spec.AppID,
				ExpectedVersion: ent.Version,
				Entity: AppEntity{
					EntityID:    ent.EntityID,
					AppID:       spec.AppID,
					CreatorID:   ent.CreatorID,
					CreatorName: ent.CreatorName,
					Status:      "已完成",
					Fields:      fields,
					SourceSeq:   ev.Seq,
				},
				MicroCapsuleText: fmt.Sprintf("已更新「%s」为已完成", appTitle(spec, "群待办清单")),
			}
		}
	}
	if containsAny(lower, "开始处理", "我来跟进", "我来看", "进行中", "in progress") {
		if ent := findMatchingEntity(current, text, "待处理"); ent != nil {
			fields := cloneFields(ent.Fields)
			fields["status"] = "进行中"
			fields["assignee"] = senderName
			return &AppWritePlan{
				AppID:           spec.AppID,
				ExpectedVersion: ent.Version,
				Entity: AppEntity{
					EntityID:    ent.EntityID,
					AppID:       spec.AppID,
					CreatorID:   ent.CreatorID,
					CreatorName: ent.CreatorName,
					Status:      "进行中",
					Fields:      fields,
					SourceSeq:   ev.Seq,
				},
				MicroCapsuleText: fmt.Sprintf("已更新「%s」为进行中", appTitle(spec, "群待办清单")),
			}
		}
	}

	if !containsAny(lower, "待办", "跟进", "排查", "修复", "记得", "需要", "todo", "task", "bug", "fix", "测试发现", "超时", "报错") {
		return nil
	}
	title := cleanHeadline(text, mentionTargets...)
	status := initialStatus(spec, "待处理")
	entityID := fmt.Sprintf("tt-%d", ev.Seq)
	return &AppWritePlan{
		AppID:           spec.AppID,
		ExpectedVersion: 0,
		Entity: AppEntity{
			EntityID:    entityID,
			AppID:       spec.AppID,
			CreatorID:   ev.ActorID,
			CreatorName: senderName,
			Status:      status,
			Fields: map[string]any{
				"title":    title,
				"assignee": senderName + " 提出",
				"note":     "群聊收录",
				"status":   status,
			},
			SourceSeq: ev.Seq,
		},
		MicroCapsuleText: fmt.Sprintf("已收录到「%s」", appTitle(spec, "群待办清单")),
	}
}

func findMatchingEntity(entities []AppEntity, text, targetStatus string) *AppEntity {
	var candidates []AppEntity
	for _, ent := range entities {
		if targetStatus == "" || ent.Status == targetStatus {
			candidates = append(candidates, ent)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	for i := range candidates {
		if strings.Contains(text, candidates[i].EntityID) {
			return &candidates[i]
		}
		if title, _ := candidates[i].Fields["title"].(string); title != "" {
			if len([]rune(title)) >= 2 && strings.Contains(text, string([]rune(title)[:min(4, len([]rune(title)))])) {
				return &candidates[i]
			}
		}
	}
	if len(candidates) == 1 {
		return &candidates[0]
	}
	return nil
}

func extractPrice(text string) string {
	m := pricePattern.FindString(text)
	if m == "" {
		return ""
	}
	m = strings.TrimSpace(m)
	m = strings.ReplaceAll(m, "￥", "¥")
	m = strings.TrimSuffix(m, "元")
	m = strings.TrimSuffix(m, "块")
	m = strings.TrimSpace(m)
	if !strings.HasPrefix(m, "¥") && !strings.HasPrefix(m, "$") {
		return "¥" + m
	}
	return m
}

func cleanHeadline(text string, mentionTargets ...string) string {
	cleaned := StripBotMentionPrefixes(text, mentionTargets)
	return truncateRunes(cleaned, 60)
}

func truncateRunes(s string, max int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= max {
		return string(r)
	}
	return string(r[:max]) + "…"
}

func initialStatus(spec AppSpec, fallback string) string {
	if spec.FSM.Initial != "" {
		return spec.FSM.Initial
	}
	return fallback
}

func appTitle(spec AppSpec, fallback string) string {
	if spec.Name != "" {
		return spec.Name
	}
	return fallback
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func cloneFields(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
