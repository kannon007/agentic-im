part of 'im_models.dart';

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
