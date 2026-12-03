part of 'im_models.dart';

enum EventKind {
  chatMessage('chat.message'),
  chatReaction('chat.reaction'),
  chatMessageRetracted('chat.message_retracted'),
  chatRecalled('chat.recalled'),
  chatEdited('chat.edited'),
  agentTaskQueued('agent.task_queued'),
  a2uiCardCreated('a2ui.card_created'),
  a2uiCardAnswered('a2ui.card_answered'),
  a2uiMessageAction('a2ui.message_action'),
  a2uiMessagePatched('a2ui.message_patched'),
  appInstalled('app.installed'),
  appUpgraded('app.upgraded'),
  appRolledBack('app.rolled_back'),
  appStatePatched('app.state_patched'),
  appStateReverted('app.state_reverted'),
  roomPinsUpdated('room.pins_updated'),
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
    this.microCapsule,
    this.capsuleRevoked = false,
    this.reactors = const <String, List<String>>{},
    this.card,
    this.a2ui,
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
  final MicroCapsule? microCapsule;
  final bool capsuleRevoked;
  final Map<String, List<String>> reactors;
  final A2uiCardData? card;
  final Map<String, dynamic>? a2ui;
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
      a2ui == null &&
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
    if (a2ui != null) return '[互动卡片]';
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
    Map<String, dynamic>? a2ui,
    bool? stopped,
    bool? recalled,
    String? recalledByName,
    bool? edited,
    int? editedAtMs,
    bool clearMedia = false,
    bool clearFileCard = false,
    bool clearQuote = false,
    bool clearA2ui = false,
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
      microCapsule: microCapsule ?? this.microCapsule,
      capsuleRevoked: capsuleRevoked ?? this.capsuleRevoked,
      reactors: reactors ?? this.reactors,
      card: card ?? this.card,
      a2ui: clearA2ui
          ? null
          : (a2ui != null
              ? _deepCopyJsonMap(a2ui)
              : (this.a2ui != null ? _deepCopyJsonMap(this.a2ui!) : null)),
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
    final rawA2ui = payload['a2ui'];
    final a2ui =
        (!isRecalled && rawA2ui is Map) ? _deepCopyJsonMap(rawA2ui) : null;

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
      a2ui: a2ui,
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

class PinnedMessage {
  const PinnedMessage({
    required this.seq,
    required this.label,
    this.pinnedBy = '',
    this.pinnedByName = '',
    this.pinnedAtMs = 0,
    this.expiresAtMs = 0,
  });

  final int seq;
  final String label;
  final String pinnedBy;
  final String pinnedByName;
  final int pinnedAtMs;
  final int expiresAtMs;

  bool get isExpired =>
      expiresAtMs > 0 && DateTime.now().millisecondsSinceEpoch >= expiresAtMs;

  factory PinnedMessage.fromJson(Map<String, dynamic> json) {
    return PinnedMessage(
      seq: (json['seq'] as num?)?.toInt() ?? 0,
      label: (json['label'] as String?) ?? '',
      pinnedBy: (json['pinned_by'] as String?) ?? '',
      pinnedByName: (json['pinned_by_name'] as String?) ?? '',
      pinnedAtMs: (json['pinned_at_ms'] as num?)?.toInt() ?? 0,
      expiresAtMs: (json['expires_at_ms'] as num?)?.toInt() ?? 0,
    );
  }

  static List<PinnedMessage> listFromJson(dynamic raw) {
    if (raw is! List<dynamic>) return const <PinnedMessage>[];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(PinnedMessage.fromJson)
        .where((p) => p.seq > 0)
        .toList();
  }
}
