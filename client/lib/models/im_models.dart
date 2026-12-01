/// Protocol & UI domain models aligned with `protocol/*.schema.json`
/// and `server/internal/domain/types.go`.
library;

import '../services/playable_html_sanitizer.dart';

enum ActorKind {
  human('human'),
  bot('bot'),
  system('system');

  const ActorKind(this.wire);
  final String wire;

  static ActorKind fromWire(String? raw) {
    switch (raw) {
      case 'bot':
        return ActorKind.bot;
      case 'system':
        return ActorKind.system;
      case 'human':
      default:
        return ActorKind.human;
    }
  }
}

enum DeliveryScope {
  mentionOnly('mention_only'),
  allMessages('all_messages');

  const DeliveryScope(this.wire);
  final String wire;

  static DeliveryScope fromWire(String? raw) {
    return raw == 'all_messages'
        ? DeliveryScope.allMessages
        : DeliveryScope.mentionOnly;
  }
}

enum AppCapability {
  none('none'),
  writeOnly('write_only'),
  propose('propose'),
  manage('manage');

  const AppCapability(this.wire);
  final String wire;

  String get label {
    switch (this) {
      case AppCapability.none:
        return '不允许';
      case AppCapability.writeOnly:
        return '仅写入指定应用';
      case AppCapability.propose:
        return '可推荐与提议开发';
      case AppCapability.manage:
        return '自主创建与维护';
    }
  }

  static AppCapability fromWire(String? raw) {
    switch (raw) {
      case 'write_only':
        return AppCapability.writeOnly;
      case 'propose':
        return AppCapability.propose;
      case 'manage':
        return AppCapability.manage;
      case 'none':
      default:
        return AppCapability.none;
    }
  }
}

enum AppRuntime {
  declarative('declarative'),
  externalWeb('external_web');

  const AppRuntime(this.wire);
  final String wire;

  static AppRuntime fromWire(String? raw) {
    return raw == 'external_web'
        ? AppRuntime.externalWeb
        : AppRuntime.declarative;
  }
}

enum RoomType {
  dmHuman,
  dmBot,
  group,
}

enum EventKind {
  chatMessage('chat.message'),
  chatReaction('chat.reaction'),
  chatMessageRetracted('chat.message_retracted'),
  chatRecalled('chat.recalled'),
  chatEdited('chat.edited'),
  agentTaskQueued('agent.task_queued'),
  a2uiCardCreated('a2ui.card_created'),
  a2uiCardAnswered('a2ui.card_answered'),
  appInstalled('app.installed'),
  appUpgraded('app.upgraded'),
  appRolledBack('app.rolled_back'),
  appStatePatched('app.state_patched'),
  appStateReverted('app.state_reverted'),
  systemNotice('system.notice'),
  systemCircuitBroken('system.circuit_broken');

  const EventKind(this.wire);
  final String wire;

  /// Background patches and system notices never advance `last_visible_seq`
  /// or increment unread badges.
  bool get isVisibleMessage =>
      this == EventKind.chatMessage || this == EventKind.a2uiCardCreated;

  static EventKind fromWire(String? raw) {
    for (final kind in EventKind.values) {
      if (kind.wire == raw) return kind;
    }
    return EventKind.chatMessage;
  }
}

/// Returns a crisp single-character avatar initial for [name], uppercasing ASCII a-z.
String avatarInitialForName(String name) {
  final trimmed = name.trim();
  if (trimmed.isEmpty) return '?';
  final firstRune = trimmed.runes.first;
  final ch = String.fromCharCode(firstRune);
  if (firstRune >= 0x61 && firstRune <= 0x7A) {
    return ch.toUpperCase();
  }
  return ch;
}

/// Deterministically maps an actor ID to one of the theme's 5 avatar color classes.
String avatarClassForActorId(String id) {
  const palette = <String>['blue', 'violet', 'teal', 'amber', 'slate'];
  var sum = 0;
  for (final code in id.codeUnits) {
    sum += code;
  }
  return palette[sum % palette.length];
}

class UserProfile {
  const UserProfile({
    required this.id,
    required this.name,
    required this.shortName,
    required this.avatarText,
    required this.avatarClass,
    this.username,
    this.avatarUrl,
    this.bio,
  });

  final String id;
  final String name;
  final String shortName;
  final String avatarText;
  final String avatarClass;
  final String? username;
  final String? avatarUrl;
  final String? bio;

  UserProfile copyWith({
    String? name,
    String? shortName,
    String? avatarText,
    String? avatarClass,
    String? username,
    String? avatarUrl,
    String? bio,
  }) {
    return UserProfile(
      id: id,
      name: name ?? this.name,
      shortName: shortName ?? this.shortName,
      avatarText: avatarText ?? this.avatarText,
      avatarClass: avatarClass ?? this.avatarClass,
      username: username ?? this.username,
      avatarUrl: avatarUrl ?? this.avatarUrl,
      bio: bio ?? this.bio,
    );
  }

  factory UserProfile.fromJson(
    Map<String, dynamic> json, {
    String? fallbackId,
  }) {
    final id = (json['id'] as String?) ??
        (json['user_id'] as String?) ??
        fallbackId ??
        '';
    final username = json['username'] as String?;
    final rawName = (json['display_name'] as String?) ??
        (json['name'] as String?) ??
        username ??
        id;
    final resolvedName = rawName.isNotEmpty ? rawName : id;
    final avatarText = avatarInitialForName(resolvedName);
    final rawAvatarClass = (json['avatar_class'] as String?)?.trim() ?? '';
    return UserProfile(
      id: id,
      name: resolvedName,
      shortName: resolvedName,
      avatarText: avatarText,
      avatarClass:
          rawAvatarClass.isNotEmpty ? rawAvatarClass : avatarClassForActorId(id),
      username: username,
      avatarUrl: json['avatar_url'] as String?,
      bio: json['bio'] as String?,
    );
  }
}

class AuthSessionResult {
  const AuthSessionResult({
    required this.token,
    required this.refreshToken,
    required this.expiresAt,
    required this.user,
  });

  final String token;
  final String refreshToken;
  final int expiresAt;
  final UserProfile user;

  factory AuthSessionResult.fromJson(Map<String, dynamic> json) {
    final rawUser = json['user'];
    final userMap = rawUser is Map<String, dynamic>
        ? rawUser
        : <String, dynamic>{
            if (json['user_id'] != null) 'id': json['user_id'],
            if (json['username'] != null) 'username': json['username'],
            if (json['display_name'] != null)
              'display_name': json['display_name'],
            if (json['name'] != null) 'name': json['name'],
            if (json['avatar_url'] != null) 'avatar_url': json['avatar_url'],
            if (json['bio'] != null) 'bio': json['bio'],
          };
    return AuthSessionResult(
      token: (json['token'] as String?) ?? '',
      refreshToken: (json['refresh_token'] as String?) ?? '',
      expiresAt: (json['expires_at'] as num?)?.toInt() ?? 0,
      user: UserProfile.fromJson(userMap),
    );
  }
}

class BotAccount {
  const BotAccount({
    required this.botId,
    required this.ownerUserId,
    required this.name,
    required this.avatarText,
    required this.avatarClass,
    this.botKey = '',
    this.enabled = true,
    this.online = false,
    this.ownerApprovalRequired = true,
    this.desc = '',
    this.createdAtMs = 0,
    this.updatedAtMs = 0,
  });

  final String botId;
  final String ownerUserId;
  final String name;
  final String avatarText;
  final String avatarClass;
  final String botKey;
  final bool enabled;
  final bool online;
  final bool ownerApprovalRequired;
  final String desc;
  final int createdAtMs;
  final int updatedAtMs;

  BotAccount copyWith({
    String? name,
    String? botKey,
    bool? enabled,
    bool? online,
    bool? ownerApprovalRequired,
    String? desc,
    int? updatedAtMs,
  }) {
    return BotAccount(
      botId: botId,
      ownerUserId: ownerUserId,
      name: name ?? this.name,
      avatarText: avatarText,
      avatarClass: avatarClass,
      botKey: botKey ?? this.botKey,
      enabled: enabled ?? this.enabled,
      online: online ?? this.online,
      ownerApprovalRequired:
          ownerApprovalRequired ?? this.ownerApprovalRequired,
      desc: desc ?? this.desc,
      createdAtMs: createdAtMs,
      updatedAtMs: updatedAtMs ?? this.updatedAtMs,
    );
  }

  factory BotAccount.fromJson(Map<String, dynamic> json) {
    final name = (json['name'] as String?) ?? 'Bot';
    return BotAccount(
      botId: (json['bot_id'] as String?) ?? '',
      ownerUserId: (json['owner_user_id'] as String?) ?? '',
      name: name,
      avatarText: name.isNotEmpty ? name.substring(0, 1) : 'B',
      avatarClass: 'teal',
      botKey: (json['bot_key'] as String?) ?? '',
      enabled: (json['enabled'] as bool?) ?? true,
      online: (json['online'] as bool?) ?? false,
      ownerApprovalRequired:
          (json['owner_approval_required'] as bool?) ?? true,
      desc: (json['desc'] as String?) ?? (json['description'] as String?) ?? '',
      createdAtMs: (json['created_at_ms'] as num?)?.toInt() ?? 0,
      updatedAtMs: (json['updated_at_ms'] as num?)?.toInt() ?? 0,
    );
  }
}

class RoomBotConfig {
  const RoomBotConfig({
    required this.botId,
    this.deliveryScope = DeliveryScope.mentionOnly,
    this.appCapability = AppCapability.none,
  });

  final String botId;
  final DeliveryScope deliveryScope;
  final AppCapability appCapability;

  RoomBotConfig copyWith({
    DeliveryScope? deliveryScope,
    AppCapability? appCapability,
  }) {
    return RoomBotConfig(
      botId: botId,
      deliveryScope: deliveryScope ?? this.deliveryScope,
      appCapability: appCapability ?? this.appCapability,
    );
  }
}

class DelegationConfig {
  const DelegationConfig({
    required this.userId,
    required this.enabled,
    required this.agentLabel,
    required this.delegationKey,
    required this.readMessages,
    required this.draftReply,
    required this.replyAllowlist,
    required this.allowedRooms,
  });

  final String userId;
  final bool enabled;
  final String agentLabel;
  final String delegationKey;
  final bool readMessages;
  final bool draftReply;
  final bool replyAllowlist;
  final Map<String, bool> allowedRooms;

  List<String> get scopes {
    final list = <String>[];
    if (readMessages) list.add('read:messages');
    if (draftReply) list.add('draft:reply');
    if (replyAllowlist) list.add('reply:allowlist');
    return list;
  }

  List<String> get allowedRoomIds => allowedRooms.entries
      .where((e) => e.value)
      .map((e) => e.key)
      .toList();

  DelegationConfig copyWith({
    bool? enabled,
    String? agentLabel,
    String? delegationKey,
    bool? readMessages,
    bool? draftReply,
    bool? replyAllowlist,
    Map<String, bool>? allowedRooms,
  }) {
    return DelegationConfig(
      userId: userId,
      enabled: enabled ?? this.enabled,
      agentLabel: agentLabel ?? this.agentLabel,
      delegationKey: delegationKey ?? this.delegationKey,
      readMessages: readMessages ?? this.readMessages,
      draftReply: draftReply ?? this.draftReply,
      replyAllowlist: replyAllowlist ?? this.replyAllowlist,
      allowedRooms: allowedRooms ?? Map<String, bool>.from(this.allowedRooms),
    );
  }
}

class ExternalWebConfig {
  const ExternalWebConfig({
    required this.url,
    required this.originLabel,
    this.displayMode = 'drawer',
    this.contextClaims = const <String>[
      'room_id',
      'app_id',
      'user_id',
      'role',
      'theme',
    ],
    this.allowLanHttp = false,
    this.linkedBotId,
  });

  final String url;
  final String originLabel;
  final String displayMode;
  final List<String> contextClaims;
  final bool allowLanHttp;
  final String? linkedBotId;

  factory ExternalWebConfig.fromJson(Map<String, dynamic> json) {
    return ExternalWebConfig(
      url: (json['url'] as String?) ?? '',
      originLabel: (json['origin_label'] as String?) ?? '',
      displayMode: (json['display_mode'] as String?) ?? 'drawer',
      contextClaims: ((json['context_claims'] as List<dynamic>?) ?? const [])
          .map((e) => e.toString())
          .toList(),
      allowLanHttp: (json['allow_lan_http'] as bool?) ?? false,
      linkedBotId: json['linked_bot_id'] as String?,
    );
  }

  Map<String, dynamic> toJson() => {
    'url': url,
    'origin_label': originLabel,
    'display_mode': displayMode,
    'context_claims': contextClaims,
    'allow_lan_http': allowLanHttp,
    if (linkedBotId != null && linkedBotId!.isNotEmpty)
      'linked_bot_id': linkedBotId,
  };
}

class AppSpecSnapshot {
  const AppSpecSnapshot({
    required this.version,
    required this.extraFields,
  });

  final int version;
  final List<String> extraFields;
}

class AppSpec {
  const AppSpec({
    required this.appId,
    required this.name,
    this.runtime = AppRuntime.declarative,
    this.icon = 'tasks',
    this.description = '',
    this.version = 1,
    this.origin = 'admin_manual',
    this.states = const <String>['全部', '待处理', '进行中', '已完成'],
    this.writerBots = const <String>[],
    this.maintainerBots = const <String>[],
    this.extraFields = const <String>[],
    this.externalWeb,
    this.pendingWritebackConfirm = false,
  });

  final String appId;
  final String name;
  final AppRuntime runtime;
  final String icon;
  final String description;
  final int version;
  final String origin;
  final List<String> states;
  final List<String> writerBots;
  final List<String> maintainerBots;
  final List<String> extraFields;
  final ExternalWebConfig? externalWeb;
  final bool pendingWritebackConfirm;

  bool get isExternalWeb => runtime == AppRuntime.externalWeb;

  AppSpec copyWith({
    String? name,
    int? version,
    List<String>? states,
    List<String>? writerBots,
    List<String>? extraFields,
    bool? pendingWritebackConfirm,
  }) {
    return AppSpec(
      appId: appId,
      name: name ?? this.name,
      runtime: runtime,
      icon: icon,
      description: description,
      version: version ?? this.version,
      origin: origin,
      states: states ?? List<String>.from(this.states),
      writerBots: writerBots ?? List<String>.from(this.writerBots),
      maintainerBots: List<String>.from(maintainerBots),
      extraFields: extraFields ?? List<String>.from(this.extraFields),
      externalWeb: externalWeb,
      pendingWritebackConfirm:
          pendingWritebackConfirm ?? this.pendingWritebackConfirm,
    );
  }

  factory AppSpec.fromJson(Map<String, dynamic> json) {
    final runtime = AppRuntime.fromWire(json['runtime'] as String?);
    final fsm = json['fsm'] as Map<String, dynamic>?;
    final rawStates = (fsm?['states'] as List<dynamic>?) ?? const [];
    final states = <String>['全部', ...rawStates.map((e) => e.toString())];
    final extMap = json['external_web'] as Map<String, dynamic>?;
    final fields = (json['fields'] as List<dynamic>?) ?? const [];
    final extraFields = <String>[];
    for (final f in fields) {
      if (f is Map<String, dynamic>) {
        final key = f['key'] as String? ?? '';
        if (key == 'due_date' || key == 'deadline') {
          extraFields.add(f['label'] as String? ?? '截止时间');
        }
      }
    }
    return AppSpec(
      appId: (json['app_id'] as String?) ?? '',
      name: (json['name'] as String?) ?? '',
      runtime: runtime,
      icon: (json['icon'] as String?) ??
          (runtime == AppRuntime.externalWeb ? 'link' : 'tasks'),
      description: (json['description'] as String?) ?? '',
      version: (json['version'] as num?)?.toInt() ?? 1,
      origin: (json['origin'] as String?) ?? 'admin_manual',
      states: states.length > 1 ? states : const <String>['全部', '待处理', '已完成'],
      writerBots: ((json['authorized_writer_bots'] as List<dynamic>?) ??
              const [])
          .map((e) => e.toString())
          .toList(),
      maintainerBots:
          ((json['maintainer_bots'] as List<dynamic>?) ?? const [])
              .map((e) => e.toString())
              .toList(),
      extraFields: extraFields,
      externalWeb:
          extMap != null ? ExternalWebConfig.fromJson(extMap) : null,
    );
  }

  Map<String, dynamic> toJson() {
    if (isExternalWeb && externalWeb != null) {
      return {
        'runtime': 'external_web',
        'app_id': appId,
        'name': name,
        'icon': icon,
        'description': description,
        'version': version,
        'origin': origin,
        'external_web': externalWeb!.toJson(),
      };
    }
    final fsmStates = states.where((s) => s != '全部').toList();
    return {
      'runtime': 'declarative',
      'app_id': appId,
      'name': name,
      'icon': icon,
      'description': description,
      'version': version,
      'origin': origin,
      'entity_name': name,
      'fields': [
        {
          'key': 'title',
          'label': '内容',
          'type': 'string',
          'required': true,
        },
        {
          'key': 'status',
          'label': '状态',
          'type': 'enum',
          'required': true,
          'options': fsmStates,
        },
      ],
      'fsm': {
        'initial': fsmStates.isNotEmpty ? fsmStates.first : '待处理',
        'states': fsmStates,
        'transitions': [
          if (fsmStates.length >= 2)
            {
              'from': fsmStates.first,
              'to': fsmStates.last,
              'allowed_actors': ['any_member', 'authorized_bot'],
            },
        ],
      },
      'rbac': {
        'create': ['any_member', 'authorized_bot'],
        'delete': ['creator', 'room_admin'],
      },
      'authorized_writer_bots': writerBots,
      'maintainer_bots': maintainerBots,
      'surface': {
        'layout': 'list',
        'group_by_field': 'status',
        'primary_title_field': 'title',
      },
    };
  }
}

class AppEntity {
  const AppEntity({
    required this.entityId,
    required this.appId,
    required this.title,
    required this.status,
    required this.creatorId,
    this.creatorName = '',
    this.meta = '',
    this.sourceSeq,
    this.version = 1,
    this.fields = const <String, dynamic>{},
    this.updatedAtMs = 0,
  });

  final String entityId;
  final String appId;
  final String title;
  final String status;
  final String creatorId;
  final String creatorName;
  final String meta;
  final int? sourceSeq;
  final int version;
  final Map<String, dynamic> fields;
  final int updatedAtMs;

  AppEntity copyWith({
    String? title,
    String? status,
    String? meta,
    int? version,
    Map<String, dynamic>? fields,
  }) {
    return AppEntity(
      entityId: entityId,
      appId: appId,
      title: title ?? this.title,
      status: status ?? this.status,
      creatorId: creatorId,
      creatorName: creatorName,
      meta: meta ?? this.meta,
      sourceSeq: sourceSeq,
      version: version ?? this.version,
      fields: fields ?? Map<String, dynamic>.from(this.fields),
      updatedAtMs: updatedAtMs,
    );
  }

  factory AppEntity.fromJson(Map<String, dynamic> json) {
    final fields = (json['fields'] as Map<String, dynamic>?) ?? const {};
    final creatorName = (json['creator_name'] as String?) ?? '';
    return AppEntity(
      entityId: (json['entity_id'] as String?) ?? '',
      appId: (json['app_id'] as String?) ?? '',
      title: (fields['title'] as String?) ??
          (json['title'] as String?) ??
          '',
      status: (json['status'] as String?) ?? '',
      creatorId: (json['creator_id'] as String?) ?? '',
      creatorName: creatorName,
      meta: (json['meta'] as String?) ??
          (creatorName.isNotEmpty ? creatorName : ''),
      sourceSeq: (json['source_seq'] as num?)?.toInt(),
      version: (json['version'] as num?)?.toInt() ?? 1,
      fields: Map<String, dynamic>.from(fields),
      updatedAtMs: (json['updated_at_ms'] as num?)?.toInt() ?? 0,
    );
  }

  Map<String, dynamic> toJson() => {
    'entity_id': entityId,
    'app_id': appId,
    'creator_id': creatorId,
    'creator_name': creatorName,
    'status': status,
    'fields': {'title': title, ...fields},
    if (sourceSeq != null) 'source_seq': sourceSeq,
    'version': version,
  };
}

class AppPatchRecord {
  const AppPatchRecord({
    required this.op,
    required this.entityId,
    this.prevStatus,
    this.prevTitle,
    this.sourceSeq,
    required this.actorId,
  });

  final String op; // 'create' | 'transition' | 'edit'
  final String entityId;
  final String? prevStatus;
  final String? prevTitle;
  final int? sourceSeq;
  final String actorId;
}

class A2uiCardData {
  const A2uiCardData({
    this.gate = false,
    this.type = 'decision',
    this.templateId,
    required this.tag,
    required this.cost,
    required this.title,
    required this.desc,
    required this.options,
    this.ownerId,
    this.targetBotId,
    this.proposerBotId,
    this.requesterId,
    this.requestText,
    this.allowedResponders = const <String>[],
    this.expiresAtMs,
    this.proactive = false,
    this.state = 'open',
    this.chosen = '',
  });

  final bool gate;
  final String type; // 'decision' | 'app_install'
  final String? templateId;
  final String tag;
  final String cost;
  final String title;
  final String desc;
  final List<String> options;
  final String? ownerId;
  final String? targetBotId;
  final String? proposerBotId;
  final String? requesterId;
  final String? requestText;
  final List<String> allowedResponders;
  final int? expiresAtMs;
  final bool proactive;
  final String state; // 'open' | 'decided'
  final String chosen;

  bool isExpiredAt(int nowMs) =>
      expiresAtMs != null && expiresAtMs! > 0 && nowMs > expiresAtMs!;

  bool canRespond(String actorId) {
    if (allowedResponders.isNotEmpty) {
      return allowedResponders.contains(actorId);
    }
    if (ownerId != null && ownerId!.isNotEmpty) {
      return actorId == ownerId;
    }
    return true;
  }

  A2uiCardData copyWith({
    String? state,
    String? chosen,
  }) {
    return A2uiCardData(
      gate: gate,
      type: type,
      templateId: templateId,
      tag: tag,
      cost: cost,
      title: title,
      desc: desc,
      options: options,
      ownerId: ownerId,
      targetBotId: targetBotId,
      proposerBotId: proposerBotId,
      requesterId: requesterId,
      requestText: requestText,
      allowedResponders: allowedResponders,
      expiresAtMs: expiresAtMs,
      proactive: proactive,
      state: state ?? this.state,
      chosen: chosen ?? this.chosen,
    );
  }

  factory A2uiCardData.fromPayload(Map<String, dynamic> payload) {
    final surfaceType = payload['surface_type'] as String?;
    final isGate = (payload['gate'] as bool?) ??
        (surfaceType == 'approval_gate_card' ||
            (payload['card_kind'] as String?) == 'owner_gate');
    final resolvedType = (payload['type'] as String?) ??
        (surfaceType == 'app_install_proposal' ? 'app_install' : 'decision');
    final specMap = payload['spec'] as Map<String, dynamic>?;
    final resolvedTemplateId =
        (payload['template_id'] as String?) ?? (specMap?['app_id'] as String?);
    final options = ((payload['options'] as List<dynamic>?) ?? const ['确认', '取消'])
        .map((e) => e.toString())
        .toList();
    final chosenIdx = (payload['chosen'] as num?)?.toInt() ??
        (payload['choice_idx'] as num?)?.toInt() ??
        (payload['choice'] as num?)?.toInt();
    final chosenText = (payload['chosen_label'] as String?) ??
        (payload['chosen'] is String
            ? payload['chosen'] as String
            : (chosenIdx != null && chosenIdx >= 0 && chosenIdx < options.length
                ? options[chosenIdx]
                : ''));
    final rawExp = (payload['expires_at_ms'] as num?)?.toInt();
    return A2uiCardData(
      gate: isGate,
      type: resolvedType,
      templateId: resolvedTemplateId,
      tag: (payload['tag'] as String?) ??
          (isGate
              ? '机主确认门控'
              : (resolvedType == 'app_install' ? '群应用提案' : '等待确认')),
      cost: (payload['cost'] as String?) ??
          (isGate
              ? '需机主确认'
              : (resolvedType == 'app_install' ? '仅管理员可批' : '互动确认')),
      title: (payload['title'] as String?) ?? '',
      desc: (payload['desc'] as String?) ?? (payload['text'] as String?) ?? '',
      options: options,
      ownerId: (payload['owner_id'] as String?) ??
          (payload['owner_user_id'] as String?),
      targetBotId: (payload['target_bot_id'] as String?) ??
          (payload['bot_id'] as String?),
      proposerBotId: (payload['proposer_bot_id'] as String?) ??
          (payload['bot_id'] as String?),
      requesterId: payload['requester_id'] as String?,
      requestText: payload['request_text'] as String?,
      allowedResponders:
          ((payload['allowed_responders'] as List<dynamic>?) ?? const [])
              .map((e) => e.toString())
              .toList(),
      expiresAtMs: (rawExp != null && rawExp > 0) ? rawExp : null,
      proactive: (payload['proactive'] as bool?) ?? false,
      state: (payload['state'] as String?) ?? 'open',
      chosen: chosenText,
    );
  }
}

class MicroCapsule {
  const MicroCapsule({
    required this.appId,
    required this.entityId,
    required this.text,
  });

  final String appId;
  final String entityId;
  final String text;

  static String cleanCapsuleText(String raw) {
    return raw.replaceFirst(RegExp(r'^[✨📋🧾\s]+'), '').trim();
  }

  factory MicroCapsule.fromJson(Map<String, dynamic> json) {
    return MicroCapsule(
      appId: (json['app_id'] as String?) ?? '',
      entityId: (json['entity_id'] as String?) ?? '',
      text: cleanCapsuleText((json['text'] as String?) ?? ''),
    );
  }
}

class QuotedMessage {
  const QuotedMessage({
    required this.name,
    required this.text,
  });

  final String name;
  final String text;
}

class FileAttachment {
  const FileAttachment({
    required this.ext,
    required this.name,
    required this.size,
  });

  final String ext;
  final String name;
  final String size;
}

class MediaAttachment {
  const MediaAttachment({
    required this.artifactId,
    required this.mediaKind, // 'image' | 'video' | 'voice' | 'playable_html' | 'playable_url' | 'file'
    required this.filename,
    required this.contentType,
    required this.size,
    required this.url,
    this.durationMs,
    this.title,
    this.posterArtifactId,
    this.aspectRatio,
    this.entryUrl,
  });

  final String artifactId;
  final String mediaKind;
  final String filename;
  final String contentType;
  final int size;
  final String url;
  final int? durationMs;
  final String? title;
  final String? posterArtifactId;
  final double? aspectRatio;
  final String? entryUrl;

  static String _baseContentType(String ct) {
    final semi = ct.indexOf(';');
    final raw = semi >= 0 ? ct.substring(0, semi) : ct;
    return raw.trim().toLowerCase();
  }

  static bool _hasHtmlExtension(String name) {
    final lower = name.trim().toLowerCase();
    return lower.endsWith('.html') || lower.endsWith('.htm');
  }

  bool get isImage =>
      mediaKind == 'image' || contentType.toLowerCase().startsWith('image/');
  bool get isVideo =>
      mediaKind == 'video' || contentType.toLowerCase().startsWith('video/');
  bool get isAudio =>
      mediaKind == 'voice' ||
      mediaKind == 'audio' ||
      contentType.toLowerCase().startsWith('audio/');

  String? get safePlayableUrl {
    final fromEntry = sanitizePlayableWebUrl(entryUrl);
    if (fromEntry != null) return fromEntry;
    if (artifactId.trim().isEmpty &&
        (mediaKind == 'playable_html' ||
            mediaKind == 'playable_url' ||
            mediaKind == 'playable_web')) {
      return sanitizePlayableWebUrl(url);
    }
    return null;
  }

  bool get isPlayableUrl =>
      safePlayableUrl != null &&
      (mediaKind == 'playable_html' ||
          mediaKind == 'playable_url' ||
          mediaKind == 'playable_web');

  bool get isPlayableHtmlFile =>
      !isPlayableUrl &&
      (mediaKind == 'playable_html' ||
          (mediaKind.isEmpty &&
              (_baseContentType(contentType) == 'text/html' ||
                  _hasHtmlExtension(filename)))) &&
      size <= maxPlayableHtmlBytes;

  bool get isPlayableHtml => isPlayableUrl || isPlayableHtmlFile;

  String get playableHostLabel => playableUrlHostLabel(safePlayableUrl);

  String get displayTitle {
    final custom = title?.trim();
    if (custom != null && custom.isNotEmpty) return custom;
    if (isPlayableUrl) {
      final host = playableHostLabel;
      if (host.isNotEmpty) return host;
      return '互动网页';
    }
    final stripped = filename
        .trim()
        .replaceFirst(RegExp(r'\.html?$', caseSensitive: false), '');
    return stripped.isNotEmpty ? stripped : '互动网页';
  }

  String get formattedSize {
    if (size < 1024) return '$size B';
    if (size < 1024 * 1024) return '${(size / 1024).toStringAsFixed(1)} KB';
    return '${(size / (1024 * 1024)).toStringAsFixed(1)} MB';
  }

  String get formattedDuration {
    final ms = durationMs;
    if (ms == null || ms <= 0) return '';
    final totalSec = (ms / 1000).round().clamp(1, 36000);
    final min = totalSec ~/ 60;
    final sec = totalSec % 60;
    if (min > 0) {
      return '$min:${sec.toString().padLeft(2, '0')}';
    }
    return '$totalSec"';
  }

  Map<String, dynamic> toJson() => {
    'artifact_id': artifactId,
    'media_kind': mediaKind,
    'filename': filename,
    'content_type': contentType,
    'size': size,
    'url': url,
    'duration_ms': ?durationMs,
    if (title != null && title!.trim().isNotEmpty) 'title': title!.trim(),
    if (posterArtifactId != null && posterArtifactId!.trim().isNotEmpty)
      'poster_artifact_id': posterArtifactId!.trim(),
    'aspect_ratio': ?aspectRatio,
    if (entryUrl != null && entryUrl!.trim().isNotEmpty)
      'entry_url': entryUrl!.trim(),
  };

  factory MediaAttachment.fromJson(
    Map<String, dynamic> json, {
    int? fallbackDurationMs,
  }) {
    final ct = (json['content_type'] as String?) ?? 'application/octet-stream';
    final baseCt = _baseContentType(ct);
    final filename = (json['filename'] as String?) ?? 'attachment';
    final size = (json['size'] as num?)?.toInt() ?? 0;
    final rawEntryUrl = (json['entry_url'] as String?)?.trim();
    final safeEntry = sanitizePlayableWebUrl(rawEntryUrl);
    var kind = (json['media_kind'] as String?) ?? '';
    if (kind.isEmpty) {
      if (safeEntry != null) {
        kind = 'playable_url';
      } else if (baseCt.startsWith('image/')) {
        kind = 'image';
      } else if (baseCt.startsWith('video/')) {
        kind = 'video';
      } else if (baseCt.startsWith('audio/')) {
        kind = 'voice';
      } else if ((baseCt == 'text/html' || _hasHtmlExtension(filename)) &&
          size <= maxPlayableHtmlBytes) {
        kind = 'playable_html';
      } else {
        kind = 'file';
      }
    }
    final rawTitle = (json['title'] as String?)?.trim();
    final rawPoster = (json['poster_artifact_id'] as String?)?.trim();
    final rawRatio = (json['aspect_ratio'] as num?)?.toDouble();
    final clampedRatio = (rawRatio != null && rawRatio.isFinite)
        ? rawRatio.clamp(0.5, 2.2)
        : null;
    return MediaAttachment(
      artifactId: (json['artifact_id'] as String?) ?? '',
      mediaKind: kind,
      filename: filename,
      contentType: ct,
      size: size,
      url: (json['url'] as String?) ?? '',
      durationMs:
          (json['duration_ms'] as num?)?.toInt() ?? fallbackDurationMs,
      title: (rawTitle != null && rawTitle.isNotEmpty) ? rawTitle : null,
      posterArtifactId:
          (rawPoster != null && rawPoster.isNotEmpty) ? rawPoster : null,
      aspectRatio: clampedRatio,
      entryUrl: (rawEntryUrl != null && rawEntryUrl.isNotEmpty)
          ? rawEntryUrl
          : null,
    );
  }
}

enum MessageKind { human, bot, a2ui, system }

class RoomMessage {
  const RoomMessage({
    required this.seq,
    required this.actorId,
    required this.name,
    required this.kind,
    required this.text,
    this.eventKind = EventKind.chatMessage,
    this.eventId = '',
    this.clientMsgId,
    this.closesStreamId,
    this.dayGroup = '今天',
    this.timeLabel = '',
    this.createdAtMs = 0,
    this.viaAgentName,
    this.quote,
    this.fileCard,
    this.mediaAttachment,
    this.imagePreviewLabel,
    this.productSvgPreview = false,
    this.microCapsule,
    this.capsuleRevoked = false,
    this.reactors = const <String, List<String>>{},
    this.card,
    this.stopped = false,
    this.rawPayload = const <String, dynamic>{},
    this.replyToSeq,
    this.recalled = false,
    this.recalledByName,
    this.edited = false,
    this.editedAtMs,
  });

  final int seq;
  final EventKind eventKind;
  final String eventId;
  final String? clientMsgId;
  final String? closesStreamId;
  final String actorId;
  final String name;
  final MessageKind kind;
  final String dayGroup;
  final String timeLabel;
  final int createdAtMs;
  final String text;
  final String? viaAgentName;
  final QuotedMessage? quote;
  final FileAttachment? fileCard;
  final MediaAttachment? mediaAttachment;
  final String? imagePreviewLabel;
  final bool productSvgPreview;
  final MicroCapsule? microCapsule;
  final bool capsuleRevoked;
  final Map<String, List<String>> reactors;
  final A2uiCardData? card;
  final bool stopped;
  final Map<String, dynamic> rawPayload;
  final int? replyToSeq;
  final bool recalled;
  final String? recalledByName;
  final bool edited;
  final int? editedAtMs;

  bool get isTimelineVisible =>
      eventKind == EventKind.chatMessage ||
      eventKind == EventKind.a2uiCardCreated ||
      eventKind == EventKind.systemNotice ||
      eventKind == EventKind.systemCircuitBroken;

  bool get isGroupable =>
      (kind == MessageKind.human || kind == MessageKind.bot) &&
      (viaAgentName == null || viaAgentName!.isEmpty) &&
      !stopped &&
      !recalled &&
      microCapsule == null &&
      !reactors.values.any((list) => list.isNotEmpty);

  String get previewText {
    if (recalled) return '已撤回一条消息';
    if (card != null && card!.title.isNotEmpty) return card!.title;
    if (text.isNotEmpty) return text;
    if (mediaAttachment != null) {
      if (mediaAttachment!.isImage) return '[图片] ${mediaAttachment!.filename}';
      if (mediaAttachment!.isVideo) return '[视频] ${mediaAttachment!.filename}';
      if (mediaAttachment!.isAudio) return '[语音]';
      if (mediaAttachment!.isPlayableHtml) {
        return '[互动网页] ${mediaAttachment!.displayTitle}';
      }
      return '[文件] ${mediaAttachment!.filename}';
    }
    if (fileCard != null) return '[文件] ${fileCard!.name}';
    return '';
  }

  RoomMessage copyWith({
    int? seq,
    String? text,
    String? viaAgentName,
    QuotedMessage? quote,
    MediaAttachment? mediaAttachment,
    MicroCapsule? microCapsule,
    bool? capsuleRevoked,
    Map<String, List<String>>? reactors,
    A2uiCardData? card,
    bool? stopped,
    bool? recalled,
    String? recalledByName,
    bool? edited,
    int? editedAtMs,
    bool clearMedia = false,
    bool clearFileCard = false,
    bool clearQuote = false,
  }) {
    return RoomMessage(
      seq: seq ?? this.seq,
      eventKind: eventKind,
      eventId: eventId,
      clientMsgId: clientMsgId,
      closesStreamId: closesStreamId,
      actorId: actorId,
      name: name,
      kind: kind,
      dayGroup: dayGroup,
      timeLabel: timeLabel,
      createdAtMs: createdAtMs,
      text: text ?? this.text,
      viaAgentName: viaAgentName ?? this.viaAgentName,
      quote: clearQuote ? null : (quote ?? this.quote),
      fileCard: clearFileCard ? null : fileCard,
      mediaAttachment: clearMedia ? null : (mediaAttachment ?? this.mediaAttachment),
      imagePreviewLabel: imagePreviewLabel,
      productSvgPreview: productSvgPreview,
      microCapsule: microCapsule ?? this.microCapsule,
      capsuleRevoked: capsuleRevoked ?? this.capsuleRevoked,
      reactors: reactors ?? this.reactors,
      card: card ?? this.card,
      stopped: stopped ?? this.stopped,
      rawPayload: rawPayload,
      replyToSeq: replyToSeq,
      recalled: recalled ?? this.recalled,
      recalledByName: recalledByName ?? this.recalledByName,
      edited: edited ?? this.edited,
      editedAtMs: editedAtMs ?? this.editedAtMs,
    );
  }

  factory RoomMessage.fromRoomEvent(Map<String, dynamic> json) {
    final seq = (json['seq'] as num?)?.toInt() ?? 0;
    final kindWire = (json['kind'] as String?) ?? 'chat.message';
    final parsedEventKind = EventKind.fromWire(kindWire);
    final actorKind = ActorKind.fromWire(json['actor_kind'] as String?);
    final actorId = (json['actor_id'] as String?) ?? '';
    final actorName = (json['actor_name'] as String?) ?? actorId;
    final viaAgent = json['via_agent_id'] as String?;
    final createdAtMs = (json['created_at_ms'] as num?)?.toInt() ?? 0;
    final payload = (json['payload'] as Map<String, dynamic>?) ?? const {};
    final mcMap = json['micro_capsule'] as Map<String, dynamic>?;
    final replyToSeq = (json['reply_to_seq'] as num?)?.toInt();
    final isRecalled = (payload['recalled'] as bool?) ?? false;
    final recalledByName = payload['recalled_by_name'] as String?;
    final isEdited = (payload['edited'] as bool?) ?? false;
    final editedAtMs = (payload['edited_at_ms'] as num?)?.toInt();
    final attMap = payload['attachment'] as Map<String, dynamic>?;
    final durationMs = (payload['duration_ms'] as num?)?.toInt();
    final media = (!isRecalled && attMap != null)
        ? MediaAttachment.fromJson(attMap, fallbackDurationMs: durationMs)
        : null;

    final dt = createdAtMs > 0
        ? DateTime.fromMillisecondsSinceEpoch(createdAtMs)
        : DateTime.now();
    final timeLabel =
        '${dt.hour.toString().padLeft(2, '0')}:${dt.minute.toString().padLeft(2, '0')}';

    final msgKind = kindWire == 'a2ui.card_created'
        ? MessageKind.a2ui
        : (kindWire == 'system.notice' ||
                kindWire == 'system.circuit_broken' ||
                actorKind == ActorKind.system
            ? MessageKind.system
            : (actorKind == ActorKind.bot
                ? MessageKind.bot
                : MessageKind.human));

    return RoomMessage(
      seq: seq,
      eventKind: parsedEventKind,
      eventId: (json['event_id'] as String?) ?? '',
      clientMsgId: json['client_msg_id'] as String?,
      closesStreamId: json['closes_stream_id'] as String?,
      actorId: actorId,
      name: actorName,
      kind: msgKind,
      dayGroup: _dayGroupFromDateTime(dt),
      timeLabel: timeLabel,
      createdAtMs: createdAtMs,
      text: isRecalled ? '' : ((payload['text'] as String?) ?? ''),
      viaAgentName: viaAgent != null && viaAgent.isNotEmpty ? viaAgent : null,
      mediaAttachment: media,
      microCapsule: mcMap != null ? MicroCapsule.fromJson(mcMap) : null,
      card: msgKind == MessageKind.a2ui
          ? A2uiCardData.fromPayload(payload)
          : null,
      rawPayload: Map<String, dynamic>.from(payload),
      replyToSeq: replyToSeq,
      recalled: isRecalled,
      recalledByName: recalledByName != null && recalledByName.isNotEmpty
          ? recalledByName
          : null,
      edited: isEdited,
      editedAtMs: (editedAtMs != null && editedAtMs > 0) ? editedAtMs : null,
    );
  }

  static String _dayGroupFromDateTime(DateTime dt) {
    final now = DateTime.now();
    final today = DateTime(now.year, now.month, now.day);
    final target = DateTime(dt.year, dt.month, dt.day);
    final diff = today.difference(target).inDays;
    if (diff == 0) return '今天';
    if (diff == 1) return '昨天';
    return '${dt.month}/${dt.day}';
  }
}

class EphemeralStream {
  const EphemeralStream({
    required this.streamId,
    required this.roomId,
    required this.botId,
    required this.botName,
    required this.currentText,
    required this.lastUpdatedMs,
  });

  final String streamId;
  final String roomId;
  final String botId;
  final String botName;
  final String currentText;
  final int lastUpdatedMs;

  EphemeralStream copyWith({
    String? currentText,
    int? lastUpdatedMs,
  }) {
    return EphemeralStream(
      streamId: streamId,
      roomId: roomId,
      botId: botId,
      botName: botName,
      currentText: currentText ?? this.currentText,
      lastUpdatedMs: lastUpdatedMs ?? this.lastUpdatedMs,
    );
  }
}

class DraftSuggestion {
  const DraftSuggestion({
    required this.roomId,
    required this.text,
    this.agentName = '助手',
    this.fromEphemeralWs = false,
  });

  final String roomId;
  final String text;
  final String agentName;
  final bool fromEphemeralWs;
}

class RoomState {
  const RoomState({
    required this.roomId,
    this.workspaceId = 'ws_default',
    required this.type,
    required this.name,
    required this.avatarText,
    required this.avatarClass,
    this.avatarUrl,
    required this.ownerId,
    this.adminIds = const <String>[],
    this.members = const <String>[],
    this.botId,
    this.botOwnerId,
    this.announcement = '',
    this.inviteCode = '',
    this.dissolved = false,
    this.isDm = false,
    this.pinned = false,
    this.muted = false,
    this.timeLabel = '刚刚',
    this.lastActiveTs = 0,
    this.lastSeq = 0,
    this.lastVisibleSeq = 0,
    this.readVisibleSeq = 0,
    this.botsInRoom = const <RoomBotConfig>[],
    this.apps = const <String, AppSpec>{},
    this.entities = const <String, List<AppEntity>>{},
    this.patchHistory = const <String, List<AppPatchRecord>>{},
    this.versionHistory = const <String, List<AppSpecSnapshot>>{},
    this.messages = const <RoomMessage>[],
    this.proactiveProposalCooldown = false,
    this.hasMoreHistory = false,
    this.oldestSeq = 0,
    this.loadingHistory = false,
  });

  final String workspaceId;
  final String roomId;
  final RoomType type;
  final String name;
  final String avatarText;
  final String avatarClass;
  final String? avatarUrl;
  final String ownerId;
  final List<String> adminIds;
  final List<String> members;
  final String? botId;
  final String? botOwnerId;
  final String announcement;
  final String inviteCode;
  final bool dissolved;
  final bool isDm;
  final bool pinned;
  final bool muted;
  final String timeLabel;
  final int lastActiveTs;
  final int lastSeq;
  final int lastVisibleSeq;
  final int readVisibleSeq;
  final List<RoomBotConfig> botsInRoom;
  final Map<String, AppSpec> apps;
  final Map<String, List<AppEntity>> entities;
  final Map<String, List<AppPatchRecord>> patchHistory;
  final Map<String, List<AppSpecSnapshot>> versionHistory;
  final List<RoomMessage> messages;
  final bool proactiveProposalCooldown;
  final bool hasMoreHistory;
  final int oldestSeq;
  final bool loadingHistory;

  int get unread =>
      lastVisibleSeq > readVisibleSeq ? lastVisibleSeq - readVisibleSeq : 0;

  List<AppSpec> get declarativeApps =>
      apps.values.where((a) => !a.isExternalWeb).toList();

  bool isOwner(String actorId) => ownerId == actorId;

  bool isAdmin(String actorId) =>
      ownerId == actorId || adminIds.contains(actorId);

  RoomState copyWith({
    RoomType? type,
    String? name,
    String? avatarText,
    String? avatarClass,
    String? avatarUrl,
    bool clearAvatarUrl = false,
    String? ownerId,
    List<String>? adminIds,
    List<String>? members,
    String? announcement,
    String? inviteCode,
    bool? dissolved,
    bool? isDm,
    bool? pinned,
    bool? muted,
    String? timeLabel,
    int? lastActiveTs,
    int? lastSeq,
    int? lastVisibleSeq,
    int? readVisibleSeq,
    List<RoomBotConfig>? botsInRoom,
    Map<String, AppSpec>? apps,
    Map<String, List<AppEntity>>? entities,
    Map<String, List<AppPatchRecord>>? patchHistory,
    Map<String, List<AppSpecSnapshot>>? versionHistory,
    List<RoomMessage>? messages,
    bool? proactiveProposalCooldown,
    bool? hasMoreHistory,
    int? oldestSeq,
    bool? loadingHistory,
  }) {
    return RoomState(
      workspaceId: workspaceId,
      roomId: roomId,
      type: type ?? this.type,
      name: name ?? this.name,
      avatarText: avatarText ?? this.avatarText,
      avatarClass: avatarClass ?? this.avatarClass,
      avatarUrl: clearAvatarUrl ? null : (avatarUrl ?? this.avatarUrl),
      ownerId: ownerId ?? this.ownerId,
      adminIds: adminIds ?? List<String>.from(this.adminIds),
      members: members ?? List<String>.from(this.members),
      botId: botId,
      botOwnerId: botOwnerId,
      announcement: announcement ?? this.announcement,
      inviteCode: inviteCode ?? this.inviteCode,
      dissolved: dissolved ?? this.dissolved,
      isDm: isDm ?? this.isDm,
      pinned: pinned ?? this.pinned,
      muted: muted ?? this.muted,
      timeLabel: timeLabel ?? this.timeLabel,
      lastActiveTs: lastActiveTs ?? this.lastActiveTs,
      lastSeq: lastSeq ?? this.lastSeq,
      lastVisibleSeq: lastVisibleSeq ?? this.lastVisibleSeq,
      readVisibleSeq: readVisibleSeq ?? this.readVisibleSeq,
      botsInRoom: botsInRoom ?? List<RoomBotConfig>.from(this.botsInRoom),
      apps: apps ?? Map<String, AppSpec>.from(this.apps),
      entities: entities ?? Map<String, List<AppEntity>>.from(this.entities),
      patchHistory:
          patchHistory ?? Map<String, List<AppPatchRecord>>.from(this.patchHistory),
      versionHistory: versionHistory ??
          Map<String, List<AppSpecSnapshot>>.from(this.versionHistory),
      messages: messages ?? List<RoomMessage>.from(this.messages),
      proactiveProposalCooldown:
          proactiveProposalCooldown ?? this.proactiveProposalCooldown,
      hasMoreHistory: hasMoreHistory ?? this.hasMoreHistory,
      oldestSeq: oldestSeq ?? this.oldestSeq,
      loadingHistory: loadingHistory ?? this.loadingHistory,
    );
  }
}

class UserPtsEntry {
  const UserPtsEntry({
    required this.pts,
    required this.workspaceId,
    required this.roomId,
    required this.lastVisibleSeq,
    required this.lastSeq,
    required this.readVisibleSeq,
  });

  final int pts;
  final String workspaceId;
  final String roomId;
  final int lastVisibleSeq;
  final int lastSeq;
  final int readVisibleSeq;

  factory UserPtsEntry.fromJson(Map<String, dynamic> json) {
    return UserPtsEntry(
      pts: (json['pts'] as num?)?.toInt() ?? 0,
      workspaceId: (json['workspace_id'] as String?) ?? 'ws_default',
      roomId: (json['room_id'] as String?) ?? '',
      lastVisibleSeq: (json['last_visible_seq'] as num?)?.toInt() ?? 0,
      lastSeq: (json['last_seq'] as num?)?.toInt() ?? 0,
      readVisibleSeq: (json['read_visible_seq'] as num?)?.toInt() ?? 0,
    );
  }
}

class MeSyncRoomSummary {
  const MeSyncRoomSummary({
    required this.roomId,
    required this.readVisibleSeq,
    required this.unreadCount,
    required this.lastSeq,
    required this.lastVisibleSeq,
  });

  final String roomId;
  final int readVisibleSeq;
  final int unreadCount;
  final int lastSeq;
  final int lastVisibleSeq;

  factory MeSyncRoomSummary.fromJson(Map<String, dynamic> json) {
    final room = (json['room'] as Map<String, dynamic>?) ?? const {};
    return MeSyncRoomSummary(
      roomId: (room['room_id'] as String?) ?? '',
      readVisibleSeq: (json['read_visible_seq'] as num?)?.toInt() ?? 0,
      unreadCount: (json['unread_count'] as num?)?.toInt() ?? 0,
      lastSeq: (room['last_seq'] as num?)?.toInt() ?? 0,
      lastVisibleSeq: (room['last_visible_seq'] as num?)?.toInt() ?? 0,
    );
  }
}

class MeSyncResponse {
  const MeSyncResponse({
    required this.entries,
    required this.nextPts,
    required this.hasMore,
    this.roomSummaries = const <String, MeSyncRoomSummary>{},
  });

  final List<UserPtsEntry> entries;
  final int nextPts;
  final bool hasMore;
  final Map<String, MeSyncRoomSummary> roomSummaries;

  factory MeSyncResponse.fromJson(Map<String, dynamic> json) {
    final list = (json['entries'] as List<dynamic>?) ??
        (json['changes'] as List<dynamic>?) ??
        const [];
    final rawRooms = (json['rooms'] as List<dynamic>?) ?? const [];
    final summaries = <String, MeSyncRoomSummary>{};
    for (final item in rawRooms) {
      if (item is Map<String, dynamic>) {
        final s = MeSyncRoomSummary.fromJson(item);
        if (s.roomId.isNotEmpty) {
          summaries[s.roomId] = s;
        }
      }
    }
    return MeSyncResponse(
      entries: list
          .whereType<Map<String, dynamic>>()
          .map(UserPtsEntry.fromJson)
          .toList(),
      nextPts: (json['next_pts'] as num?)?.toInt() ?? 0,
      hasMore: (json['has_more'] as bool?) ?? false,
      roomSummaries: summaries,
    );
  }
}

class MessageSearchResult {
  const MessageSearchResult({
    required this.roomId,
    required this.roomName,
    required this.seq,
    required this.actorId,
    required this.actorName,
    required this.text,
    this.kind = 'chat.message',
    this.createdAtMs = 0,
  });

  final String roomId;
  final String roomName;
  final int seq;
  final String actorId;
  final String actorName;
  final String text;
  final String kind;
  final int createdAtMs;

  factory MessageSearchResult.fromJson(Map<String, dynamic> json) {
    final payload = json['payload'] as Map<String, dynamic>?;
    final actorId = (json['actor_id'] as String?) ?? '';
    return MessageSearchResult(
      roomId: (json['room_id'] as String?) ?? '',
      roomName: (json['room_name'] as String?) ?? '',
      seq: (json['seq'] as num?)?.toInt() ?? 0,
      actorId: actorId,
      actorName: (json['actor_name'] as String?) ?? actorId,
      text: (json['text'] as String?) ?? (payload?['text'] as String?) ?? '',
      kind: (json['kind'] as String?) ?? 'chat.message',
      createdAtMs: (json['created_at_ms'] as num?)?.toInt() ?? 0,
    );
  }
}

class RoomSyncPayload {
  const RoomSyncPayload({
    required this.roomId,
    required this.name,
    required this.subtitle,
    required this.lastSeq,
    required this.lastVisibleSeq,
    required this.apps,
    required this.entities,
    required this.events,
    required this.members,
    this.ownerId = '',
    this.avatarText = '',
    this.avatarUrl,
    this.announcement = '',
    this.inviteCode = '',
    this.dissolved = false,
    this.isDm = false,
    this.hasMore = false,
    this.oldestSeq = 0,
  });

  final String roomId;
  final String name;
  final String subtitle;
  final int lastSeq;
  final int lastVisibleSeq;
  final Map<String, AppSpec> apps;
  final Map<String, List<AppEntity>> entities;
  final List<RoomMessage> events;
  final List<Map<String, dynamic>> members;
  final String ownerId;
  final String avatarText;
  final String? avatarUrl;
  final String announcement;
  final String inviteCode;
  final bool dissolved;
  final bool isDm;
  final bool hasMore;
  final int oldestSeq;

  factory RoomSyncPayload.fromJson(Map<String, dynamic> json) {
    final room = (json['room'] as Map<String, dynamic>?) ?? const {};
    final rawApps = (room['apps'] as Map<String, dynamic>?) ?? const {};
    final apps = <String, AppSpec>{};
    for (final entry in rawApps.entries) {
      if (entry.value is Map<String, dynamic>) {
        apps[entry.key] = AppSpec.fromJson(entry.value as Map<String, dynamic>);
      }
    }
    final rawEntities =
        (room['app_entities'] as Map<String, dynamic>?) ?? const {};
    final entities = <String, List<AppEntity>>{};
    for (final entry in rawEntities.entries) {
      if (entry.value is List<dynamic>) {
        entities[entry.key] = (entry.value as List<dynamic>)
            .whereType<Map<String, dynamic>>()
            .map(AppEntity.fromJson)
            .toList();
      }
    }
    final rawEvents = (json['events'] as List<dynamic>?) ?? const [];
    final events = rawEvents
        .whereType<Map<String, dynamic>>()
        .map(RoomMessage.fromRoomEvent)
        .toList();
    final rawMembers = (room['members'] as List<dynamic>?) ?? const [];
    return RoomSyncPayload(
      roomId: (room['room_id'] as String?) ?? '',
      name: (room['name'] as String?) ?? '',
      subtitle: (room['subtitle'] as String?) ?? '',
      lastSeq: (room['last_seq'] as num?)?.toInt() ?? 0,
      lastVisibleSeq: (room['last_visible_seq'] as num?)?.toInt() ?? 0,
      apps: apps,
      entities: entities,
      events: events,
      members: rawMembers.whereType<Map<String, dynamic>>().toList(),
      ownerId: (room['owner_id'] as String?) ?? '',
      avatarText: (room['avatar_text'] as String?) ?? '',
      avatarUrl: room['avatar_url'] as String?,
      announcement: (room['announcement'] as String?) ?? '',
      inviteCode: (room['invite_code'] as String?) ?? '',
      dissolved: (room['dissolved'] as bool?) ?? false,
      isDm: (room['is_dm'] as bool?) ?? false,
      hasMore: (json['has_more'] as bool?) ??
          (room['has_more'] as bool?) ??
          false,
      oldestSeq: (json['oldest_seq'] as num?)?.toInt() ??
          (room['oldest_seq'] as num?)?.toInt() ??
          0,
    );
  }
}

class UserSearchEntry {
  const UserSearchEntry({
    required this.userId,
    required this.username,
    required this.displayName,
    required this.avatarText,
    this.avatarUrl,
    this.bio,
    this.isFriend = false,
    this.alias,
    this.blocked = false,
    this.pendingRequestId,
    this.pendingDirection,
  });

  final String userId;
  final String username;
  final String displayName;
  final String avatarText;
  final String? avatarUrl;
  final String? bio;
  final bool isFriend;
  final String? alias;
  final bool blocked;
  final String? pendingRequestId;
  final String? pendingDirection;

  String get effectiveName {
    if (alias != null && alias!.trim().isNotEmpty) return alias!.trim();
    if (displayName.trim().isNotEmpty) return displayName.trim();
    if (username.trim().isNotEmpty) return username.trim();
    return userId;
  }

  factory UserSearchEntry.fromJson(Map<String, dynamic> json) {
    final userId = (json['user_id'] as String?) ?? (json['id'] as String?) ?? '';
    final username = (json['username'] as String?) ?? '';
    final displayName = (json['display_name'] as String?) ??
        (json['name'] as String?) ??
        (username.isNotEmpty ? username : userId);
    final rawAvatar = (json['avatar_text'] as String?) ?? '';
    final resolvedAvatar = rawAvatar.isNotEmpty
        ? rawAvatar
        : (displayName.isNotEmpty ? displayName.substring(0, 1) : '?');
    return UserSearchEntry(
      userId: userId,
      username: username,
      displayName: displayName,
      avatarText: resolvedAvatar,
      avatarUrl: json['avatar_url'] as String?,
      bio: json['bio'] as String?,
      isFriend: (json['is_friend'] as bool?) ?? false,
      alias: json['alias'] as String?,
      blocked: (json['blocked'] as bool?) ?? false,
      pendingRequestId: json['pending_request_id'] as String?,
      pendingDirection: json['pending_direction'] as String?,
    );
  }
}

class FriendEntry {
  const FriendEntry({
    required this.userId,
    required this.username,
    required this.displayName,
    required this.avatarText,
    this.avatarUrl,
    this.bio,
    this.alias,
    this.blocked = false,
    this.dmRoomId,
    this.updatedAtMs = 0,
  });

  final String userId;
  final String username;
  final String displayName;
  final String avatarText;
  final String? avatarUrl;
  final String? bio;
  final String? alias;
  final bool blocked;
  final String? dmRoomId;
  final int updatedAtMs;

  String get effectiveName {
    if (alias != null && alias!.trim().isNotEmpty) return alias!.trim();
    if (displayName.trim().isNotEmpty) return displayName.trim();
    if (username.trim().isNotEmpty) return username.trim();
    return userId;
  }

  FriendEntry copyWith({
    String? alias,
    bool? blocked,
    String? dmRoomId,
  }) {
    return FriendEntry(
      userId: userId,
      username: username,
      displayName: displayName,
      avatarText: avatarText,
      avatarUrl: avatarUrl,
      bio: bio,
      alias: alias ?? this.alias,
      blocked: blocked ?? this.blocked,
      dmRoomId: dmRoomId ?? this.dmRoomId,
      updatedAtMs: updatedAtMs,
    );
  }

  factory FriendEntry.fromJson(Map<String, dynamic> json) {
    final userId = (json['user_id'] as String?) ?? (json['id'] as String?) ?? '';
    final username = (json['username'] as String?) ?? '';
    final displayName = (json['display_name'] as String?) ??
        (json['name'] as String?) ??
        (username.isNotEmpty ? username : userId);
    final rawAvatar = (json['avatar_text'] as String?) ?? '';
    final resolvedAvatar = rawAvatar.isNotEmpty
        ? rawAvatar
        : (displayName.isNotEmpty ? displayName.substring(0, 1) : '?');
    return FriendEntry(
      userId: userId,
      username: username,
      displayName: displayName,
      avatarText: resolvedAvatar,
      avatarUrl: json['avatar_url'] as String?,
      bio: json['bio'] as String?,
      alias: json['alias'] as String?,
      blocked: (json['blocked'] as bool?) ?? false,
      dmRoomId: json['dm_room_id'] as String?,
      updatedAtMs: (json['updated_at_ms'] as num?)?.toInt() ?? 0,
    );
  }
}

class FriendRequestEntry {
  const FriendRequestEntry({
    required this.requestId,
    required this.fromUserId,
    required this.toUserId,
    this.fromUsername = '',
    this.fromDisplayName = '',
    this.toUsername = '',
    this.toDisplayName = '',
    this.avatarText = '?',
    this.avatarUrl,
    this.message = '',
    this.status = 'pending',
    this.createdAtMs = 0,
  });

  final String requestId;
  final String fromUserId;
  final String toUserId;
  final String fromUsername;
  final String fromDisplayName;
  final String toUsername;
  final String toDisplayName;
  final String avatarText;
  final String? avatarUrl;
  final String message;
  final String status;
  final int createdAtMs;

  factory FriendRequestEntry.fromJson(Map<String, dynamic> json) {
    final fromId = (json['from_user_id'] as String?) ?? '';
    final toId = (json['to_user_id'] as String?) ??
        (json['target_user_id'] as String?) ??
        '';
    final fromName = (json['from_display_name'] as String?) ??
        (json['display_name'] as String?) ??
        (json['from_username'] as String?) ??
        (json['username'] as String?) ??
        fromId;
    final toName = (json['to_display_name'] as String?) ??
        (json['to_username'] as String?) ??
        toId;
    final rawAvatar = (json['avatar_text'] as String?) ?? '';
    final resolvedAvatar = rawAvatar.isNotEmpty
        ? rawAvatar
        : (fromName.isNotEmpty ? fromName.substring(0, 1) : '?');
    return FriendRequestEntry(
      requestId: (json['request_id'] as String?) ?? (json['id'] as String?) ?? '',
      fromUserId: fromId,
      toUserId: toId,
      fromUsername:
          (json['from_username'] as String?) ?? (json['username'] as String?) ?? '',
      fromDisplayName: fromName,
      toUsername: (json['to_username'] as String?) ?? '',
      toDisplayName: toName,
      avatarText: resolvedAvatar,
      avatarUrl: json['avatar_url'] as String?,
      message: (json['message'] as String?) ?? '',
      status: (json['status'] as String?) ?? 'pending',
      createdAtMs: (json['created_at_ms'] as num?)?.toInt() ?? 0,
    );
  }
}

class FriendsSnapshot {
  const FriendsSnapshot({
    this.friends = const <FriendEntry>[],
    this.incomingRequests = const <FriendRequestEntry>[],
    this.outgoingRequests = const <FriendRequestEntry>[],
    this.blocked = const <FriendEntry>[],
  });

  final List<FriendEntry> friends;
  final List<FriendRequestEntry> incomingRequests;
  final List<FriendRequestEntry> outgoingRequests;
  final List<FriendEntry> blocked;

  factory FriendsSnapshot.fromJson(Map<String, dynamic> json) {
    List<FriendEntry> parseFriends(dynamic raw) {
      if (raw is! List<dynamic>) return const <FriendEntry>[];
      return raw
          .whereType<Map<String, dynamic>>()
          .map(FriendEntry.fromJson)
          .toList();
    }

    List<FriendRequestEntry> parseReqs(dynamic raw) {
      if (raw is! List<dynamic>) return const <FriendRequestEntry>[];
      return raw
          .whereType<Map<String, dynamic>>()
          .map(FriendRequestEntry.fromJson)
          .toList();
    }

    return FriendsSnapshot(
      friends: parseFriends(json['friends']),
      incomingRequests: parseReqs(json['incoming_requests']),
      outgoingRequests: parseReqs(json['outgoing_requests']),
      blocked: parseFriends(json['blocked']),
    );
  }
}

class RoomPreference {
  const RoomPreference({
    this.pinned = false,
    this.muted = false,
  });

  final bool pinned;
  final bool muted;

  RoomPreference copyWith({bool? pinned, bool? muted}) {
    return RoomPreference(
      pinned: pinned ?? this.pinned,
      muted: muted ?? this.muted,
    );
  }

  factory RoomPreference.fromJson(Map<String, dynamic> json) {
    return RoomPreference(
      pinned: (json['pinned'] as bool?) ?? false,
      muted: (json['muted'] as bool?) ?? false,
    );
  }
}

class TypingIndicator {
  const TypingIndicator({
    required this.actorId,
    required this.displayName,
    required this.expiresAtMs,
  });

  final String actorId;
  final String displayName;
  final int expiresAtMs;
}
