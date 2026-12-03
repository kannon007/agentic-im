part of 'app_store.dart';

extension AppStoreSearch on AppStore {
  void searchChatHistory(
    String query, {
    String? roomId,
    bool immediate = false,
  }) {
    _searchDebounceTimer?.cancel();
    final q = query.trim();
    if (q.isEmpty) {
      _searchGeneration += 1;
      messageSearchResults = <MessageSearchResult>[];
      searchingMessages = false;
      _emit();
      return;
    }
    if (immediate) {
      searchingMessages = true;
      _emit();
      unawaited(_executeSearch(q, roomId: roomId));
      return;
    }
    searchingMessages = true;
    _emit();
    _searchDebounceTimer = Timer(const Duration(milliseconds: 220), () {
      unawaited(_executeSearch(q, roomId: roomId));
    });
  }

  Future<void> _executeSearch(String q, {String? roomId}) async {
    final gen = ++_searchGeneration;
    if (liveSyncEnabled) {
      try {
        final hits =
            await _apiClient.searchMessages(q, roomId: roomId, limit: 50);
        if (gen != _searchGeneration) return;
        messageSearchResults = hits.map((h) {
          if (h.roomName.isNotEmpty) return h;
          final r = rooms[h.roomId];
          return MessageSearchResult(
            roomId: h.roomId,
            roomName: r != null ? roomDisplayName(r) : h.roomId,
            seq: h.seq,
            actorId: h.actorId,
            actorName: h.actorName,
            text: h.text,
            kind: h.kind,
            createdAtMs: h.createdAtMs,
          );
        }).toList();
      } catch (_) {
        if (gen != _searchGeneration) return;
        messageSearchResults = _searchLocalRooms(q, roomId: roomId);
      } finally {
        if (gen == _searchGeneration) {
          searchingMessages = false;
          _emit();
        }
      }
      return;
    }

    messageSearchResults = _searchLocalRooms(q, roomId: roomId);
    searchingMessages = false;
    _emit();
  }

  List<MessageSearchResult> _searchLocalRooms(String q, {String? roomId}) {
    final qLower = q.toLowerCase();
    final results = <MessageSearchResult>[];
    final targetRooms = roomId != null
        ? (rooms[roomId] != null ? [rooms[roomId]!] : const <RoomState>[])
        : visibleRooms;
    for (final r in targetRooms) {
      final rName = roomDisplayName(r);
      for (final m in r.messages.reversed) {
        if (m.recalled || m.kind == MessageKind.system) continue;
        final preview = m.previewText;
        if (preview.isEmpty) continue;
        if (preview.toLowerCase().contains(qLower) ||
            m.name.toLowerCase().contains(qLower)) {
          results.add(
            MessageSearchResult(
              roomId: r.roomId,
              roomName: rName,
              seq: m.seq,
              actorId: m.actorId,
              actorName: m.name,
              text: preview,
              kind: m.eventKind.wire,
              createdAtMs: m.createdAtMs,
            ),
          );
          if (results.length >= 50) return results;
        }
      }
    }
    return results;
  }

  Future<void> openSearchResult(MessageSearchResult hit) async {
    if (!rooms.containsKey(hit.roomId) && liveSyncEnabled) {
      await _syncSingleRoom(hit.roomId);
    }
    if (!rooms.containsKey(hit.roomId)) return;
    selectRoom(hit.roomId);

    final room = rooms[hit.roomId];
    final hasHit = room?.messages.any((m) => m.seq == hit.seq) ?? false;
    if (!hasHit && liveSyncEnabled && hit.seq > 0) {
      try {
        final payload = await _apiClient.syncRoom(
          hit.roomId,
          afterSeq: 0,
          beforeSeq: hit.seq + 25,
          limit: 50,
        );
        _mergeRoomSync(payload, isInitialOrPrepend: true, isPrepend: true);
      } catch (_) {
        // Fallback silently if sync fails.
      }
    }
    jumpToMessage(hit.seq);
  }


  void toggleMultiSelect([int? initialSeq]) {
    if (multiSelectMode) {
      exitMultiSelect();
      return;
    }
    multiSelectMode = true;
    selectedMessageSeqs.clear();
    if (initialSeq != null) {
      selectedMessageSeqs.add(initialSeq);
    }
    _emit();
  }

  void toggleSelectMessage(int seq) {
    if (!multiSelectMode) {
      multiSelectMode = true;
    }
    if (selectedMessageSeqs.contains(seq)) {
      selectedMessageSeqs.remove(seq);
    } else {
      selectedMessageSeqs.add(seq);
    }
    _emit();
  }

  void exitMultiSelect() {
    if (!multiSelectMode && selectedMessageSeqs.isEmpty) return;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    _emit();
  }

  Future<void> forwardMessagesToRoom(
    List<int> seqs,
    String targetRoomId, {
    bool merge = false,
  }) async {
    final srcRoom = rooms[activeRoomId];
    final dstRoom = rooms[targetRoomId];
    if (srcRoom == null || dstRoom == null || seqs.isEmpty) return;
    final seqSet = seqs.toSet();
    final items = srcRoom.messages
        .where(
          (m) =>
              seqSet.contains(m.seq) &&
              !m.recalled &&
              m.kind != MessageKind.system,
        )
        .toList()
      ..sort((a, b) => a.seq.compareTo(b.seq));
    if (items.isEmpty) {
      showToast('没有可转发的有效消息', isWarn: true);
      return;
    }

    if (merge) {
      final header =
          '[合并转发 · 来自「${roomDisplayName(srcRoom)}」的 ${items.length} 条消息]';
      final lines =
          items.map((m) => '${m.name}: ${m.previewText}').join('\n');
      await sendMessage('$header\n$lines', targetRoomId: targetRoomId);
    } else {
      for (final m in items) {
        if (m.mediaAttachment != null) {
          await sendMessage(
            m.text,
            mediaAttachment: m.mediaAttachment,
            durationMs: m.mediaAttachment!.durationMs,
            targetRoomId: targetRoomId,
          );
        } else if (m.fileCard != null) {
          await sendMessage(
            m.text.isNotEmpty ? m.text : '[转发文件] ${m.fileCard!.name}',
            fileCard: m.fileCard,
            targetRoomId: targetRoomId,
          );
        } else {
          await sendMessage(m.previewText, targetRoomId: targetRoomId);
        }
      }
    }
    exitMultiSelect();
    showToast('已转发到「${roomDisplayName(dstRoom)}」');
  }
}
