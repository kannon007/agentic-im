part of 'app_store.dart';

extension AppStoreSync on AppStore {
  @visibleForTesting
  Future<void> syncRoomForTest(String roomId) => _syncSingleRoom(roomId);

  Future<void> _syncSingleRoom(String roomId) async {
    if (!liveSyncEnabled) return;
    try {
      final existing = rooms[roomId];
      final after = existing?.lastSeq ?? 0;
      final isInitial =
          existing == null || existing.messages.isEmpty || after == 0;
      final payload = isInitial
          ? await _apiClient.syncRoom(
              roomId,
              afterSeq: 0,
              beforeSeq: 0,
              limit: 50,
            )
          : await _apiClient.syncRoom(roomId, afterSeq: after);
      _mergeRoomSync(payload, isInitialOrPrepend: isInitial);
      _emit();
      if (isInitial &&
          (rooms[roomId]?.hasMoreHistory ?? false) &&
          (rooms[roomId]?.messages.isEmpty ?? true)) {
        await loadOlderMessages(roomId);
      }
    } catch (_) {
      // Ignore transient room refresh failure.
    }
  }

  Future<void> loadOlderMessages(String roomId) async {
    final r = rooms[roomId];
    if (r == null || r.loadingHistory || !r.hasMoreHistory) return;
    var cursor = r.oldestSeq;
    if (cursor <= 0) {
      for (final m in r.messages) {
        if (m.seq > 0 && (cursor == 0 || m.seq < cursor)) {
          cursor = m.seq;
        }
      }
    }
    if (cursor <= 1) {
      rooms[roomId] = r.copyWith(hasMoreHistory: false);
      _emit();
      return;
    }

    rooms[roomId] = r.copyWith(loadingHistory: true);
    _emit();

    if (!liveSyncEnabled) {
      rooms[roomId] = rooms[roomId]!.copyWith(
        loadingHistory: false,
        hasMoreHistory: false,
      );
      _emit();
      return;
    }

    try {
      final beforeVisibleCount = rooms[roomId]?.messages.length ?? 0;
      const maxPages = 12;
      var pageCursor = cursor;
      var hasMore = true;

      for (var page = 0; page < maxPages; page++) {
        if (pageCursor <= 1) {
          hasMore = false;
          break;
        }
        final payload = await _apiClient.syncRoom(
          roomId,
          afterSeq: 0,
          beforeSeq: pageCursor,
          limit: 50,
        );
        _mergeRoomSync(payload, isInitialOrPrepend: true, isPrepend: true);
        hasMore = payload.events.isNotEmpty && payload.hasMore;
        final afterVisibleCount = rooms[roomId]?.messages.length ?? 0;
        final nextCursor = payload.oldestSeq > 0
            ? payload.oldestSeq
            : (rooms[roomId]?.oldestSeq ?? 0);
        if (afterVisibleCount > beforeVisibleCount ||
            !hasMore ||
            nextCursor <= 1 ||
            nextCursor >= pageCursor) {
          if (nextCursor >= pageCursor && afterVisibleCount == beforeVisibleCount) {
            hasMore = false;
          }
          break;
        }
        pageCursor = nextCursor;
      }

      final latest = rooms[roomId];
      if (latest != null) {
        rooms[roomId] = latest.copyWith(
          loadingHistory: false,
          hasMoreHistory: hasMore,
        );
      }
      _emit();
    } catch (e) {
      final latest = rooms[roomId];
      if (latest != null) {
        rooms[roomId] = latest.copyWith(loadingHistory: false);
      }
      showToast('加载历史消息失败：$e', isWarn: true);
    }
  }

  Future<void> syncFromServer() async {
    var hasMore = true;
    final touchedRooms = <String>{};
    while (hasMore) {
      final meSync = await _apiClient.getMeSync(afterPts: _lastPts);
      _roomSummaries.addAll(meSync.roomSummaries);
      for (final sid in meSync.roomSummaries.keys) {
        touchedRooms.add(sid);
      }
      for (final entry in meSync.entries) {
        touchedRooms.add(entry.roomId);
        final existing = rooms[entry.roomId];
        var sum = _roomSummaries[entry.roomId];
        if (sum == null && entry.readVisibleSeq > 0) {
          sum = MeSyncRoomSummary(
            roomId: entry.roomId,
            readVisibleSeq: entry.readVisibleSeq,
            unreadCount: entry.lastVisibleSeq > entry.readVisibleSeq
                ? entry.lastVisibleSeq - entry.readVisibleSeq
                : 0,
            lastSeq: entry.lastSeq,
            lastVisibleSeq: entry.lastVisibleSeq,
          );
          _roomSummaries[entry.roomId] = sum;
        }
        if (existing != null) {
          rooms[entry.roomId] = existing.copyWith(
            lastSeq: entry.lastSeq,
            lastVisibleSeq: entry.lastVisibleSeq,
            readVisibleSeq: sum?.readVisibleSeq ?? existing.readVisibleSeq,
          );
        }
      }
      if (meSync.nextPts > _lastPts) {
        _lastPts = meSync.nextPts;
      }
      hasMore = meSync.hasMore;
      if (meSync.entries.isEmpty) break;
    }

    try {
      final listed = await _apiClient.listRooms();
      for (final r in listed) {
        final rid = r['room_id'] as String? ?? '';
        if (rid.isNotEmpty) touchedRooms.add(rid);
      }
    } catch (_) {
      if (touchedRooms.isEmpty) rethrow;
    }

    for (final rid in touchedRooms) {
      final existing = rooms[rid];
      final after = existing?.lastSeq ?? 0;
      final isInitial =
          existing == null || existing.messages.isEmpty || after == 0;
      final payload = isInitial
          ? await _apiClient.syncRoom(
              rid,
              afterSeq: 0,
              beforeSeq: 0,
              limit: 50,
            )
          : await _apiClient.syncRoom(rid, afterSeq: after);
      _mergeRoomSync(payload, isInitialOrPrepend: isInitial);
    }
    if (!rooms.containsKey(activeRoomId) && rooms.isNotEmpty) {
      activeRoomId = rooms.keys.first;
    }
    _emit();
  }

  void _applyEventToTimeline(
    List<RoomMessage> timeline,
    RoomMessage ev, {
    String? roomId,
  }) {
    if (ev.eventKind == EventKind.chatRecalled) {
      final targetSeq =
          (ev.rawPayload['target_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      if (targetSeq != null && targetSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          final target = timeline[idx];
          final recalledByName =
              (ev.rawPayload['recalled_by_name'] as String?) ??
                  (ev.name.isNotEmpty ? ev.name : target.name);
          timeline[idx] = target.copyWith(
            text: '',
            recalled: true,
            recalledByName: recalledByName,
            clearMedia: true,
            clearFileCard: true,
            clearQuote: true,
            clearA2ui: true,
          );
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.chatEdited) {
      final targetSeq =
          (ev.rawPayload['target_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      final newText = (ev.rawPayload['text'] as String?) ??
          (ev.rawPayload['new_text'] as String?) ??
          ev.text;
      final editedAtMs = (ev.rawPayload['edited_at_ms'] as num?)?.toInt() ??
          (ev.createdAtMs > 0
              ? ev.createdAtMs
              : DateTime.now().millisecondsSinceEpoch);
      if (targetSeq != null && targetSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          timeline[idx] = timeline[idx].copyWith(
            text: newText,
            edited: true,
            editedAtMs: editedAtMs,
          );
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.chatReaction) {
      final targetSeq = (ev.rawPayload['target_seq'] as num?)?.toInt();
      final emoji = (ev.rawPayload['emoji'] as String?) ?? '';
      final action = (ev.rawPayload['action'] as String?) ?? 'add';
      if (targetSeq != null && targetSeq > 0 && emoji.isNotEmpty) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          final target = timeline[idx];
          final nextReactors = <String, List<String>>{};
          for (final entry in target.reactors.entries) {
            nextReactors[entry.key] = List<String>.from(entry.value);
          }
          final list = nextReactors[emoji] ?? <String>[];
          if (action == 'remove') {
            list.remove(ev.actorId);
          } else if (!list.contains(ev.actorId)) {
            list.add(ev.actorId);
          }
          nextReactors[emoji] = list;
          timeline[idx] = target.copyWith(reactors: nextReactors);
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.appStatePatched) {
      final mc = ev.microCapsule;
      final ent = ev.rawPayload['entity'];
      int? sourceSeq;
      if (ent is Map) {
        sourceSeq = (ent['source_seq'] as num?)?.toInt();
        if (sourceSeq == null || sourceSeq <= 0) {
          final fields = ent['fields'];
          if (fields is Map) {
            sourceSeq = (fields['source_seq'] as num?)?.toInt();
          }
        }
      }
      if (sourceSeq == null || sourceSeq <= 0) {
        sourceSeq = ev.replyToSeq;
      }
      if (mc != null && sourceSeq != null && sourceSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == sourceSeq);
        if (idx >= 0) {
          timeline[idx] = timeline[idx].copyWith(
            microCapsule: mc,
            capsuleRevoked: false,
          );
        } else if (roomId != null && roomId.isNotEmpty) {
          _pendingMicroCapsules.putIfAbsent(
            roomId,
            () => <int, MicroCapsule>{},
          )[sourceSeq] = mc;
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.a2uiCardAnswered) {
      final cardSeq =
          (ev.rawPayload['card_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      final choiceIdx = (ev.rawPayload['choice'] as num?)?.toInt() ??
          (ev.rawPayload['choice_idx'] as num?)?.toInt();
      final chosenFromPayload = (ev.rawPayload['chosen_label'] as String?) ??
          (ev.rawPayload['chosen'] is String
              ? ev.rawPayload['chosen'] as String
              : null);
      if (cardSeq != null && cardSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == cardSeq);
        if (idx >= 0 && timeline[idx].card != null) {
          final card = timeline[idx].card!;
          final chosen = (chosenFromPayload != null &&
                  chosenFromPayload.isNotEmpty)
              ? chosenFromPayload
              : (choiceIdx != null &&
                      choiceIdx >= 0 &&
                      choiceIdx < card.options.length
                  ? card.options[choiceIdx]
                  : card.chosen);
          timeline[idx] = timeline[idx].copyWith(
            card: card.copyWith(state: 'decided', chosen: chosen),
          );
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.a2uiMessagePatched) {
      final targetSeq =
          (ev.rawPayload['target_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      final rawA2ui = ev.rawPayload['a2ui'];
      if (targetSeq != null && targetSeq > 0 && rawA2ui is Map) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          final target = timeline[idx];
          timeline[idx] = target.copyWith(
            a2ui: _mergeInlineA2uiMap(
              target.a2ui,
              Map<String, dynamic>.from(rawA2ui),
            ),
          );
        }
      }
      return;
    }

    if (!ev.isTimelineVisible) {
      return;
    }

    var hydrated = ev;
    if (hydrated.viaAgentName != null && hydrated.viaAgentName!.isNotEmpty) {
      final bot = findBot(hydrated.viaAgentName);
      if (bot != null) {
        hydrated = hydrated.copyWith(viaAgentName: bot.name);
      }
    }
    if (hydrated.quote == null && hydrated.replyToSeq != null) {
      final qm = timeline.where((m) => m.seq == hydrated.replyToSeq).firstOrNull;
      if (qm != null) {
        final rawQ = qm.text.isNotEmpty ? qm.text : (qm.card?.title ?? '');
        hydrated = hydrated.copyWith(
          quote: QuotedMessage(
            name: qm.name,
            text: rawQ.length > 26 ? '${rawQ.substring(0, 26)}...' : rawQ,
          ),
        );
      }
    }

    final bufferedCapsule = (roomId != null && roomId.isNotEmpty && hydrated.seq > 0)
        ? _pendingMicroCapsules[roomId]?.remove(hydrated.seq)
        : null;
    if (bufferedCapsule != null && hydrated.microCapsule == null) {
      hydrated = hydrated.copyWith(
        microCapsule: bufferedCapsule,
        capsuleRevoked: false,
      );
    }

    if (hydrated.clientMsgId != null && hydrated.clientMsgId!.isNotEmpty) {
      final optIdx =
          timeline.indexWhere((m) => m.clientMsgId == hydrated.clientMsgId);
      if (optIdx >= 0) {
        final prev = timeline[optIdx];
        timeline[optIdx] = hydrated.copyWith(
          mediaAttachment: hydrated.mediaAttachment ?? prev.mediaAttachment,
          microCapsule: hydrated.microCapsule ?? prev.microCapsule,
          capsuleRevoked: hydrated.microCapsule != null
              ? hydrated.capsuleRevoked
              : prev.capsuleRevoked,
          reactors: hydrated.reactors.isNotEmpty ? hydrated.reactors : prev.reactors,
        );
        return;
      }
    }

    if (!timeline.any((m) => m.seq == hydrated.seq)) {
      timeline.add(hydrated);
    }
  }

  void _mergeRoomSync(
    RoomSyncPayload payload, {
    bool isInitialOrPrepend = false,
    bool isPrepend = false,
  }) {
    final existing = rooms[payload.roomId];
    final currentMessages =
        List<RoomMessage>.from(existing?.messages ?? const <RoomMessage>[]);
    final sortedEvents = List<RoomMessage>.from(payload.events)
      ..sort((a, b) => a.seq.compareTo(b.seq));
    for (final ev in sortedEvents) {
      _applyEventToTimeline(currentMessages, ev, roomId: payload.roomId);
    }
    currentMessages.sort((a, b) => a.seq.compareTo(b.seq));

    var minPositiveSeq = 0;
    for (final m in currentMessages) {
      if (m.seq > 0 && (minPositiveSeq == 0 || m.seq < minPositiveSeq)) {
        minPositiveSeq = m.seq;
      }
    }
    var resolvedOldestSeq = payload.oldestSeq > 0
        ? payload.oldestSeq
        : (minPositiveSeq > 0 ? minPositiveSeq : (existing?.oldestSeq ?? 0));
    if (existing != null &&
        existing.oldestSeq > 0 &&
        resolvedOldestSeq > 0 &&
        existing.oldestSeq < resolvedOldestSeq) {
      resolvedOldestSeq = existing.oldestSeq;
    }
    final resolvedHasMore = isPrepend
        ? (payload.events.isNotEmpty && payload.hasMore)
        : (isInitialOrPrepend
            ? payload.hasMore
            : (existing?.hasMoreHistory ?? payload.hasMore));

    final memberIds = <String>[];
    final adminIds = <String>[];
    String? ownerFromMember;
    final roomBots = <RoomBotConfig>[];
    for (final m in payload.members) {
      final id = (m['id'] as String?) ?? (m['user_id'] as String?) ?? '';
      if (id.isEmpty) continue;
      final kind = (m['kind'] as String?) ?? 'human';
      final name = (m['name'] as String?) ?? (m['display_name'] as String?) ?? id;
      if (kind == 'bot') {
        roomBots.add(
          RoomBotConfig(
            botId: id,
            deliveryScope:
                DeliveryScope.fromWire(m['delivery_scope'] as String?),
            appCapability:
                AppCapability.fromWire(m['app_capability'] as String?),
          ),
        );
        if (!bots.any((b) => b.botId == id)) {
          bots.add(
            BotAccount(
              botId: id,
              ownerUserId: (m['owner_user_id'] as String?) ?? '',
              name: name,
              avatarText: name.substring(0, 1),
              avatarClass: 'teal',
              enabled: true,
              online: (m['online'] as bool?) ?? true,
              ownerApprovalRequired:
                  (m['owner_approval_required'] as bool?) ?? true,
            ),
          );
        }
      } else {
        memberIds.add(id);
        final role = (m['role'] as String?) ?? '';
        if (role == 'owner') {
          ownerFromMember = id;
        }
        if ((m['is_admin'] as bool?) == true ||
            role == 'admin' ||
            role == 'owner') {
          adminIds.add(id);
        }
        if (!users.containsKey(id)) {
          users[id] = UserProfile(
            id: id,
            name: name,
            shortName: name,
            avatarText: avatarInitialForName(name),
            avatarClass: avatarClassForActorId(id),
            avatarUrl: m['avatar_url'] as String?,
          );
        }
      }
    }

    final resolvedRoomType =
        (memberIds.length <= 1 && roomBots.length == 1 && !payload.isDm)
            ? RoomType.dmBot
            : ((payload.isDm || payload.roomId.startsWith('dm_'))
                ? RoomType.dmHuman
                : RoomType.group);
    final resolvedOwnerId = payload.ownerId.isNotEmpty
        ? payload.ownerId
        : (ownerFromMember ??
            existing?.ownerId ??
            (adminIds.isNotEmpty
                ? adminIds.first
                : (memberIds.isNotEmpty ? memberIds.first : actorId)));
    final resolvedAvatarText = payload.avatarText.isNotEmpty
        ? payload.avatarText
        : (existing?.avatarText ??
            (payload.name.isNotEmpty ? payload.name.substring(0, 1) : '群'));
    final pref = roomPreferences[payload.roomId];

    rooms[payload.roomId] = RoomState(
      roomId: payload.roomId,
      type: existing?.type ?? resolvedRoomType,
      name: payload.name.isNotEmpty ? payload.name : (existing?.name ?? payload.roomId),
      avatarText: resolvedAvatarText,
      avatarClass: existing?.avatarClass ?? 'blue',
      avatarUrl: payload.avatarUrl ?? existing?.avatarUrl,
      ownerId: resolvedOwnerId,
      adminIds: adminIds.isNotEmpty
          ? adminIds
          : (existing?.adminIds ?? [resolvedOwnerId]),
      members: memberIds.isNotEmpty ? memberIds : (existing?.members ?? []),
      botId: existing?.botId ?? (roomBots.length == 1 ? roomBots.first.botId : null),
      botOwnerId: existing?.botOwnerId,
      announcement: payload.announcement,
      inviteCode: payload.inviteCode.isNotEmpty
          ? payload.inviteCode
          : (existing?.inviteCode ?? ''),
      dissolved: payload.dissolved || (existing?.dissolved ?? false),
      isDm: payload.isDm ||
          payload.roomId.startsWith('dm_') ||
          (existing?.isDm ?? false),
      pinned: pref?.pinned ?? existing?.pinned ?? false,
      muted: pref?.muted ?? existing?.muted ?? false,
      timeLabel: currentMessages.isNotEmpty
          ? currentMessages.last.timeLabel
          : (existing?.timeLabel ?? '刚刚'),
      lastActiveTs: existing?.lastActiveTs ?? DateTime.now().millisecondsSinceEpoch,
      lastSeq: max(existing?.lastSeq ?? 0, payload.lastSeq),
      lastVisibleSeq: max(existing?.lastVisibleSeq ?? 0, payload.lastVisibleSeq),
      readVisibleSeq: isPrepend
          ? (existing?.readVisibleSeq ?? 0)
          : max(
              existing?.readVisibleSeq ?? 0,
              _roomSummaries[payload.roomId]?.readVisibleSeq ?? 0,
            ),
      botsInRoom: payload.members.isNotEmpty
          ? roomBots
          : (existing?.botsInRoom ?? []),
      apps: payload.apps,
      entities: payload.entities,
      patchHistory: existing?.patchHistory ?? const {},
      versionHistory: existing?.versionHistory ?? const {},
      messages: currentMessages,
      pinnedMessages: payload.pinnedMessages,
      hasMoreHistory: resolvedHasMore,
      oldestSeq: resolvedOldestSeq,
      loadingHistory: existing?.loadingHistory ?? false,
    );
  }
}
