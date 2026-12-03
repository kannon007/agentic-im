part of 'app_store.dart';

extension AppStoreWs on AppStore {
  Future<void> _ensureWsConnected() async {
    if (!liveSyncEnabled) return;
    _wsClient ??= OpenImWsClient(
      apiClient: _apiClient,
      onFrame: handleWsFrame,
      onReconnect: () => unawaited(syncFromServer()),
    );
    await _wsClient!.connect();
  }


  /// Handles incoming WebSocket JSON frames:
  /// - `{"type": "sync_required"}`: triggers incremental recovery.
  /// - Ephemeral frames (`plane == "ephemeral"`): `stream`, `cancel`, `draft`.
  /// - Persisted `RoomEvent` frames (`seq` + `kind`).
  void handleWsFrame(Map<String, dynamic> frame) {
    if (frame['type'] == 'sync_required') {
      _recoveryCount += 1;
      if (liveSyncEnabled) {
        unawaited(syncFromServer());
      }
      _emit();
      return;
    }

    if (frame['plane'] == 'ephemeral') {
      _handleEphemeralFrame(frame);
      return;
    }

    if ((frame.containsKey('seq') ||
            frame['kind'] == EventKind.appStatePatched.wire ||
            frame['kind'] == EventKind.a2uiMessagePatched.wire ||
            frame['kind'] == EventKind.roomPinsUpdated.wire) &&
        frame.containsKey('room_id')) {
      final eventKind = EventKind.fromWire(frame['kind'] as String?);
      final rid = frame['room_id'] as String? ?? '';
      final roomUnknown = rooms[rid] == null;
      final payload = frame['payload'];
      final seq = (frame['seq'] as num?)?.toInt() ?? 0;

      if (eventKind == EventKind.appStatePatched) {
        final isStateOnly = seq == 0 ||
            (payload is Map<String, dynamic> && payload['state_only'] == true);
        if (payload is Map<String, dynamic>) {
          _applyEntityPatchInMemory(rid, payload);
        }
        if (isStateOnly) {
          return;
        }
      }

      if (eventKind == EventKind.a2uiMessagePatched) {
        final isStateOnly =
            seq == 0 || (payload is Map && payload['state_only'] == true);
        if (payload is Map) {
          _applyMessageA2uiPatchInMemory(
            rid,
            Map<String, dynamic>.from(payload),
          );
        }
        if (isStateOnly) {
          return;
        }
      }

      if (eventKind == EventKind.roomPinsUpdated) {
        final isStateOnly =
            seq == 0 || (payload is Map && payload['state_only'] == true);
        if (payload is Map) {
          _applyRoomPinsInMemory(rid, Map<String, dynamic>.from(payload));
        }
        if (isStateOnly) {
          return;
        }
      }

      final msg = RoomMessage.fromRoomEvent(frame);
      _ingestRoomEvent(rid, msg, eventKind);
      if (eventKind == EventKind.systemNotice && rooms[rid] != null) {
        if (payload is Map<String, dynamic>) {
          var updated = rooms[rid]!;
          var changed = false;
          if (payload.containsKey('announcement') &&
              payload['announcement'] is String) {
            updated = updated.copyWith(
              announcement: payload['announcement'] as String,
            );
            changed = true;
          }
          if (payload['dissolved'] == true && !updated.dissolved) {
            updated = updated.copyWith(dissolved: true);
            changed = true;
          }
          if (changed) {
            rooms[rid] = updated;
            _emit();
          }
        }
      }
      final hasInlineEntityUpdate = eventKind == EventKind.appStatePatched &&
          !roomUnknown &&
          payload is Map &&
          (payload['entity'] is Map || payload['deleted'] == true);
      if (liveSyncEnabled &&
          (roomUnknown ||
              eventKind == EventKind.systemNotice ||
              eventKind == EventKind.appInstalled ||
              eventKind == EventKind.appUpgraded ||
              eventKind == EventKind.appRolledBack ||
              (eventKind == EventKind.appStatePatched && !hasInlineEntityUpdate) ||
              eventKind == EventKind.appStateReverted)) {
        unawaited(_syncSingleRoom(rid));
      }
    }
  }

  void _applyEntityPatchInMemory(String roomId, Map<String, dynamic> payload) {
    final r = rooms[roomId];
    if (r == null) return;
    if (payload['deleted'] == true) {
      final appId = (payload['app_id'] as String?) ?? '';
      final entityId = (payload['entity_id'] as String?) ?? '';
      if (appId.isEmpty || entityId.isEmpty) return;
      final existing = r.entities[appId];
      if (existing == null) return;
      final list = existing.where((e) => e.entityId != entityId).toList();
      if (list.length == existing.length) return;
      final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
      nextEntities[appId] = list;
      rooms[roomId] = r.copyWith(entities: nextEntities);
      _emit();
      return;
    }
    final rawEnt = payload['entity'];
    if (rawEnt is! Map<String, dynamic>) return;

    final rawAppId = (payload['app_id'] as String?) ?? '';
    final entMap = (rawAppId.isNotEmpty &&
            ((rawEnt['app_id'] as String?)?.isEmpty ?? true))
        ? <String, dynamic>{...rawEnt, 'app_id': rawAppId}
        : rawEnt;
    final ent = AppEntity.fromJson(entMap);
    final appId = rawAppId.isNotEmpty ? rawAppId : ent.appId;
    if (appId.isEmpty || ent.entityId.isEmpty) return;

    final list = List<AppEntity>.from(r.entities[appId] ?? const <AppEntity>[]);
    final idx = list.indexWhere((e) => e.entityId == ent.entityId);
    if (idx >= 0) {
      list[idx] = ent;
    } else {
      list.insert(0, ent);
    }
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;
    rooms[roomId] = r.copyWith(entities: nextEntities);
    _emit();
  }

  Map<String, dynamic> _mergeInlineA2uiMap(
    Map<String, dynamic>? existing,
    Map<String, dynamic> incoming,
  ) {
    if (!incoming.containsKey('template') &&
        existing != null &&
        existing.containsKey('template')) {
      return <String, dynamic>{
        'template': existing['template'],
        ...incoming,
      };
    }
    return incoming;
  }

  bool _clearPendingA2UIAction(
    String roomId,
    int seq, {
    bool notify = true,
  }) {
    if (roomId.isEmpty || seq <= 0) return false;
    final key = AppStore.a2uiActionKey(roomId, seq);
    _pendingA2UIActionTimers.remove(key)?.cancel();
    _pendingA2UIActionEpochs.remove(key);
    final removed = pendingA2UIActionKeys.remove(key);
    if (removed && notify) {
      _emit();
    }
    return removed;
  }

  void _applyMessageA2uiPatchInMemory(
    String roomId,
    Map<String, dynamic> payload,
  ) {
    final targetSeq = (payload['target_seq'] as num?)?.toInt();
    final clearedPending = targetSeq != null && targetSeq > 0
        ? _clearPendingA2UIAction(roomId, targetSeq, notify: false)
        : false;
    final r = rooms[roomId];
    final rawA2ui = payload['a2ui'];
    if (r == null || targetSeq == null || targetSeq <= 0 || rawA2ui is! Map) {
      if (clearedPending) _emit();
      return;
    }

    final idx = r.messages.indexWhere((m) => m.seq == targetSeq);
    if (idx < 0) {
      if (clearedPending) _emit();
      return;
    }

    final target = r.messages[idx];
    final nextA2ui = _mergeInlineA2uiMap(
      target.a2ui,
      Map<String, dynamic>.from(rawA2ui),
    );
    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[idx] = target.copyWith(a2ui: nextA2ui);
    rooms[roomId] = r.copyWith(messages: updatedMessages);
    _emit();
  }

  void _applyRoomPinsInMemory(String roomId, Map<String, dynamic> payload) {
    final r = rooms[roomId];
    if (r == null) return;
    final pins = PinnedMessage.listFromJson(payload['pinned_messages']);
    rooms[roomId] = r.copyWith(pinnedMessages: pins);
    _emit();
  }

  void _handleEphemeralFrame(Map<String, dynamic> frame) {
    final kind = frame['ephemeral_kind'] as String?;
    final rid = frame['room_id'] as String? ?? '';
    final botId = frame['actor_id'] as String? ?? '';
    final streamId = frame['stream_id'] as String? ?? '';
    final payload = (frame['payload'] as Map<String, dynamic>?) ?? const {};

    switch (kind) {
      case 'stream':
        if (streamId.isEmpty || rid.isEmpty) return;
        final existing = activeStreams[streamId];
        final delta = payload['delta'] as String? ?? '';
        final replaceText = payload['text'] as String?;
        final nextText = replaceText ??
            '${existing?.currentText ?? ''}$delta';
        final botName = findBot(botId)?.name ??
            (payload['actor_name'] as String?) ??
            botId;
        activeStreams[streamId] = EphemeralStream(
          streamId: streamId,
          roomId: rid,
          botId: botId,
          botName: botName,
          currentText: nextText,
          lastUpdatedMs: DateTime.now().millisecondsSinceEpoch,
        );
        _armStreamInactivityTimer(streamId);
        _emit();
      case 'cancel':
        if (streamId.isEmpty) return;
        _expireOrRemoveStream(streamId);
      case 'draft':
        if (rid.isEmpty) return;
        final text = (payload['text'] as String?) ?? '';
        if (text.isEmpty) return;
        final agentName = (payload['agent_name'] as String?) ??
            currentDelegation.agentLabel;
        draftsByRoom[rid] = DraftSuggestion(
          roomId: rid,
          text: text,
          agentName: agentName,
          fromEphemeralWs: true,
        );
        _dismissedDraftRooms.remove(rid);
        _emit();
      case 'typing':
        final typingActorId = frame['actor_id'] as String? ?? '';
        if (rid.isEmpty ||
            typingActorId.isEmpty ||
            typingActorId == actorId) {
          return;
        }
        final isTyping = (payload['is_typing'] as bool?) ?? true;
        final timerKey = '$rid::$typingActorId';
        _typingExpiryTimers.remove(timerKey)?.cancel();
        if (!isTyping) {
          final roomTyping = typingByRoom[rid];
          if (roomTyping != null && roomTyping.remove(typingActorId) != null) {
            if (roomTyping.isEmpty) typingByRoom.remove(rid);
            _emit();
          }
          return;
        }
        final rawDisplayName = (payload['display_name'] as String?) ?? '';
        final displayName = rawDisplayName.trim().isNotEmpty
            ? rawDisplayName.trim()
            : userDisplayName(typingActorId);
        final roomMap = typingByRoom.putIfAbsent(
          rid,
          () => <String, TypingIndicator>{},
        );
        roomMap[typingActorId] = TypingIndicator(
          actorId: typingActorId,
          displayName: displayName,
          expiresAtMs: DateTime.now().millisecondsSinceEpoch + 4000,
        );
        _typingExpiryTimers[timerKey] = Timer(const Duration(seconds: 4), () {
          _typingExpiryTimers.remove(timerKey);
          final map = typingByRoom[rid];
          if (map != null && map.remove(typingActorId) != null) {
            if (map.isEmpty) typingByRoom.remove(rid);
            _emit();
          }
        });
        _emit();
    }
  }

  void _armStreamInactivityTimer(String streamId) {
    _streamTimers[streamId]?.cancel();
    _streamTimers[streamId] = Timer(streamInactivityTimeout, () {
      _expireOrRemoveStream(streamId);
    });
  }

  void _expireOrRemoveStream(String streamId) {
    _streamTimers.remove(streamId)?.cancel();
    if (activeStreams.remove(streamId) != null) {
      _emit();
    }
  }

  void _ingestRoomEvent(String roomId, RoomMessage msg, EventKind eventKind) {
    final r = rooms[roomId];
    if (r == null) return;

    if (msg.clientMsgId != null &&
        msg.clientMsgId!.isNotEmpty &&
        _seenClientMsgIds.contains('${roomId}_${msg.clientMsgId}')) {
      final hasOptimisticPlaceholder = r.messages.any(
        (m) => m.clientMsgId == msg.clientMsgId && m.seq <= 0,
      );
      if (!hasOptimisticPlaceholder) {
        return;
      }
    }
    if (msg.clientMsgId != null && msg.clientMsgId!.isNotEmpty) {
      _seenClientMsgIds.add('${roomId}_${msg.clientMsgId}');
    }

    if (msg.closesStreamId != null && msg.closesStreamId!.isNotEmpty) {
      _streamTimers.remove(msg.closesStreamId!)?.cancel();
      activeStreams.remove(msg.closesStreamId!);
    }

    final messages = List<RoomMessage>.from(r.messages);
    _applyEventToTimeline(messages, msg, roomId: roomId);
    messages.sort((a, b) => a.seq.compareTo(b.seq));

    var nextLastVisible = r.lastVisibleSeq;
    var nextReadVisible = r.readVisibleSeq;
    if (eventKind.isVisibleMessage && msg.seq > nextLastVisible) {
      nextLastVisible = msg.seq;
      final isViewing = railTab == RailTab.chats && activeRoomId == roomId;
      if (isViewing || msg.actorId == actorId) {
        nextReadVisible = nextLastVisible;
      }
      if (isViewing && msg.actorId != actorId && isChatScrolledUp) {
        newMessagesBelowCount += 1;
      }
    }

    rooms[roomId] = r.copyWith(
      messages: messages,
      lastSeq: msg.seq > r.lastSeq ? msg.seq : r.lastSeq,
      lastVisibleSeq: nextLastVisible,
      readVisibleSeq: nextReadVisible,
      timeLabel: eventKind.isVisibleMessage && msg.timeLabel.isNotEmpty
          ? msg.timeLabel
          : r.timeLabel,
      lastActiveTs: eventKind.isVisibleMessage
          ? DateTime.now().millisecondsSinceEpoch
          : r.lastActiveTs,
    );

    if (eventKind.isVisibleMessage &&
        msg.actorId != actorId &&
        !r.muted &&
        !msg.recalled) {
      final isDifferentRoom =
          railTab != RailTab.chats || activeRoomId != roomId;
      final hidden = forceDocumentHiddenForTest ?? isDocumentHidden;
      if (isDifferentRoom || hidden) {
        if (soundChimeEnabled) {
          chimeCountForTest += 1;
          playNotificationChime();
        }
        if (desktopNotificationsEnabled) {
          final title = roomDisplayName(r);
          final body = '${msg.name}: ${msg.previewText}';
          onDesktopNotifyForTest?.call(title, body);
          showDesktopNotification(title: title, body: body, tag: roomId);
        }
      }
    }

    _emit();
  }


  void dismissDraft(String roomId) {
    _dismissedDraftRooms.add(roomId);
    draftsByRoom.remove(roomId);
    _emit();
  }

  Future<void> sendDraftReply(String roomId) async {
    final draft = draftsByRoom[roomId];
    if (draft == null) return;
    _dismissedDraftRooms.add(roomId);
    draftsByRoom.remove(roomId);
    if (activeRoomId != roomId && rooms.containsKey(roomId)) {
      activeRoomId = roomId;
    }
    await sendMessage(
      draft.text,
      viaAgentName: liveSyncEnabled ? null : draft.agentName,
    );
  }


  void cancelStream(String streamId) {
    final s = activeStreams[streamId];
    if (s == null) return;
    _streamTimers.remove(streamId)?.cancel();
    activeStreams.remove(streamId);

    final r = rooms[s.roomId];
    if (r != null) {
      final now = DateTime.now();
      final timeStr =
          '${now.hour.toString().padLeft(2, '0')}:${now.minute.toString().padLeft(2, '0')}';
      final seq = _nextSeq(r);
      final stoppedMsg = RoomMessage(
        seq: seq,
        actorId: s.botId,
        name: s.botName,
        kind: MessageKind.bot,
        dayGroup: '今天',
        timeLabel: timeStr,
        createdAtMs: now.millisecondsSinceEpoch,
        text: s.currentText,
        stopped: true,
      );
      final nextVis = r.lastVisibleSeq + 1;
      rooms[r.roomId] = r.copyWith(
        messages: [...r.messages, stoppedMsg],
        lastSeq: seq,
        lastVisibleSeq: nextVis,
        readVisibleSeq: r.roomId == activeRoomId ? nextVis : r.readVisibleSeq,
      );
    }

    if (liveSyncEnabled) {
      _wsClient?.sendCancel(
        roomId: s.roomId,
        actorId: actorId,
        streamId: streamId,
        targetBotId: s.botId,
      );
    }
    _emit();
  }


  List<TypingIndicator> typingIndicatorsForRoom(String roomId) {
    final map = typingByRoom[roomId];
    if (map == null || map.isEmpty) return const <TypingIndicator>[];
    final now = DateTime.now().millisecondsSinceEpoch;
    return map.values.where((t) => t.expiresAtMs > now).toList();
  }

  void notifyComposerTyping(String roomId, String text) {
    if (!liveSyncEnabled || !isAuthenticated) return;
    final r = rooms[roomId];
    if (r == null || r.dissolved) return;

    if (text.trim().isEmpty) {
      clearComposerTyping(roomId);
      return;
    }

    final now = DateTime.now();
    if (_wasTypingSent &&
        _lastTypingRoomId == roomId &&
        _lastTypingSentAt != null &&
        now.difference(_lastTypingSentAt!) < const Duration(seconds: 2)) {
      return;
    }
    _lastTypingSentAt = now;
    _lastTypingRoomId = roomId;
    _wasTypingSent = true;
    _wsClient?.sendTyping(
      roomId: roomId,
      actorId: actorId,
      isTyping: true,
      displayName: currentUser.shortName,
    );
  }

  void clearComposerTyping(String roomId) {
    if (!_wasTypingSent) return;
    final targetRoom = _lastTypingRoomId ?? roomId;
    _wasTypingSent = false;
    _lastTypingSentAt = null;
    _lastTypingRoomId = null;
    if (!liveSyncEnabled) return;
    _wsClient?.sendTyping(
      roomId: targetRoom,
      actorId: actorId,
      isTyping: false,
      displayName: currentUser.shortName,
    );
  }
}
