part of 'im_models.dart';

enum RoomType {
  dmHuman,
  dmBot,
  group,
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
    this.pinnedMessages = const <PinnedMessage>[],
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
  final List<PinnedMessage> pinnedMessages;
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

  bool isMessagePinned(int seq) =>
      seq > 0 && pinnedMessages.any((p) => p.seq == seq);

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
    List<PinnedMessage>? pinnedMessages,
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
      pinnedMessages:
          pinnedMessages ?? List<PinnedMessage>.from(this.pinnedMessages),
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
    this.pinnedMessages = const <PinnedMessage>[],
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
  final List<PinnedMessage> pinnedMessages;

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
      pinnedMessages: PinnedMessage.listFromJson(room['pinned_messages']),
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
