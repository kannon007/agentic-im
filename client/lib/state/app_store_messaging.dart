part of 'app_store.dart';

extension AppStoreMessaging on AppStore {
  void jumpToMessage(int seq) {
    highlightedSeq = seq;
    drawerMode = DrawerMode.none;
    _emit();
    _highlightTimer?.cancel();
    _highlightTimer = Timer(const Duration(milliseconds: 2200), () {
      highlightedSeq = null;
      _emit();
    });
  }

  /// Jumps to a pinned message, fetching its history window first if it is
  /// older than the messages currently loaded in memory.
  Future<void> jumpToPinnedMessage(int seq) async {
    if (seq <= 0) return;
    final r = rooms[activeRoomId];
    if (r == null) return;
    final hasMsg = r.messages.any((m) => m.seq == seq);
    if (!hasMsg && liveSyncEnabled) {
      try {
        final payload = await _apiClient.syncRoom(
          r.roomId,
          afterSeq: 0,
          beforeSeq: seq + 25,
          limit: 50,
        );
        _mergeRoomSync(payload, isInitialOrPrepend: true, isPrepend: true);
      } catch (_) {
        // Fallback silently if sync fails.
      }
    }
    jumpToMessage(seq);
  }

  Future<void> pinRoomMessage(int seq, {String? label}) async {
    if (seq <= 0) return;
    final r = rooms[activeRoomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法置顶消息', isWarn: true);
      return;
    }
    if (!r.isAdmin(actorId)) {
      showToast('仅群主或管理员可置顶消息', isWarn: true);
      return;
    }
    final msg = r.messages.where((m) => m.seq == seq).firstOrNull;
    if (msg != null && msg.recalled) {
      showToast('已撤回的消息无法置顶', isWarn: true);
      return;
    }
    final resolvedLabel = (label ?? '').trim().isNotEmpty
        ? label!.trim()
        : (msg != null ? msg.previewText.trim() : '');

    if (liveSyncEnabled) {
      try {
        final pins = await _apiClient.pinMessage(
          r.roomId,
          seq,
          label: resolvedLabel.isNotEmpty ? resolvedLabel : null,
        );
        final latest = rooms[r.roomId];
        if (latest != null) {
          rooms[r.roomId] = latest.copyWith(pinnedMessages: pins);
        }
        showToast('已置顶该消息');
      } catch (e) {
        showToast('置顶消息失败：$e', isWarn: true);
      }
      return;
    }

    final newPin = PinnedMessage(
      seq: seq,
      label: resolvedLabel.isNotEmpty ? resolvedLabel : '消息 #$seq',
      pinnedBy: actorId,
      pinnedByName: currentUser.name,
      pinnedAtMs: DateTime.now().millisecondsSinceEpoch,
    );
    final updated = <PinnedMessage>[
      newPin,
      ...r.pinnedMessages.where((p) => p.seq != seq),
    ];
    final capped = updated.length > 3 ? updated.sublist(0, 3) : updated;
    rooms[r.roomId] = r.copyWith(pinnedMessages: capped);
    showToast('已置顶该消息');
  }

  Future<void> unpinRoomMessage(int seq) async {
    if (seq <= 0) return;
    final r = rooms[activeRoomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法取消置顶', isWarn: true);
      return;
    }
    if (!r.isAdmin(actorId)) {
      showToast('仅群主或管理员可取消置顶', isWarn: true);
      return;
    }

    if (liveSyncEnabled) {
      try {
        final pins = await _apiClient.unpinMessage(r.roomId, seq);
        final latest = rooms[r.roomId];
        if (latest != null) {
          rooms[r.roomId] = latest.copyWith(pinnedMessages: pins);
        }
        showToast('已取消置顶');
      } catch (e) {
        showToast('取消置顶失败：$e', isWarn: true);
      }
      return;
    }

    final remaining = r.pinnedMessages.where((p) => p.seq != seq).toList();
    rooms[r.roomId] = r.copyWith(pinnedMessages: remaining);
    showToast('已取消置顶');
  }

  // --- Messaging Actions ---

  void setReply(int seq) {
    replyToSeq = seq;
    _emit();
  }

  void clearReply() {
    replyToSeq = null;
    _emit();
  }


  Future<void> sendMessage(
    String rawText, {
    String? viaAgentName,
    FileAttachment? fileCard,
    MediaAttachment? mediaAttachment,
    String? imagePreviewLabel,
    int? durationMs,
    String? targetRoomId,
  }) async {
    final text = rawText.trim();
    if (text.isEmpty && mediaAttachment == null && fileCard == null) return;
    final r = rooms[targetRoomId ?? activeRoomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法发送消息', isWarn: true);
      return;
    }

    clearComposerTyping(r.roomId);

    final now = DateTime.now();
    final timeStr =
        '${now.hour.toString().padLeft(2, '0')}:${now.minute.toString().padLeft(2, '0')}';
    final seq = liveSyncEnabled ? (--_optimisticSeqCounter) : _nextSeq(r);
    final clientMsgId = _idGen.next(now: now);

    final targetReplySeq = replyToSeq;
    QuotedMessage? quote;
    if (targetReplySeq != null) {
      final qm = r.messages.where((m) => m.seq == targetReplySeq).firstOrNull;
      if (qm != null) {
        final rawQ = qm.previewText;
        quote = QuotedMessage(
          name: qm.name,
          text: rawQ.length > 26 ? '${rawQ.substring(0, 26)}...' : rawQ,
        );
      }
      replyToSeq = null;
    }

    final msg = RoomMessage(
      seq: seq,
      clientMsgId: clientMsgId,
      actorId: actorId,
      name: currentUser.shortName,
      kind: MessageKind.human,
      dayGroup: '今天',
      timeLabel: timeStr,
      createdAtMs: now.millisecondsSinceEpoch,
      text: text,
      viaAgentName: viaAgentName,
      quote: quote,
      fileCard: fileCard,
      mediaAttachment: mediaAttachment,
      imagePreviewLabel: imagePreviewLabel,
      replyToSeq: targetReplySeq,
    );

    _seenClientMsgIds.add('${r.roomId}_$clientMsgId');
    final nextVisible =
        liveSyncEnabled ? r.lastVisibleSeq : r.lastVisibleSeq + 1;
    rooms[r.roomId] = r.copyWith(
      messages: [...r.messages, msg],
      lastSeq: liveSyncEnabled ? r.lastSeq : seq,
      lastVisibleSeq: nextVisible,
      readVisibleSeq: nextVisible,
      timeLabel: timeStr,
      lastActiveTs: now.millisecondsSinceEpoch,
    );
    _emit();

    if (liveSyncEnabled) {
      try {
        final serverEvents = await _apiClient.postMessage(
          r.roomId,
          text,
          clientMsgId: clientMsgId,
          replyToSeq: targetReplySeq,
          extraPayload: mediaAttachment != null
              ? {
                  'attachment': mediaAttachment.toJson(),
                  'duration_ms': ?durationMs,
                }
              : null,
        );
        final latest = rooms[r.roomId];
        if (latest != null && serverEvents.isNotEmpty) {
          final merged = List<RoomMessage>.from(latest.messages);
          var maxSeq = latest.lastSeq;
          var maxVisible = latest.lastVisibleSeq;
          for (final sev in serverEvents) {
            _applyEventToTimeline(merged, sev, roomId: r.roomId);
            if (sev.seq > maxSeq) maxSeq = sev.seq;
            if (sev.eventKind.isVisibleMessage && sev.seq > maxVisible) {
              maxVisible = sev.seq;
            }
          }
          merged.sort((a, b) => a.seq.compareTo(b.seq));
          rooms[r.roomId] = latest.copyWith(
            messages: merged,
            lastSeq: maxSeq,
            lastVisibleSeq: maxVisible,
            readVisibleSeq: maxVisible,
          );
          _emit();
        }
      } catch (e) {
        if (e is OpenImApiException && e.statusCode == 403) {
          final latest = rooms[r.roomId];
          if (latest != null) {
            rooms[r.roomId] = latest.copyWith(
              messages: latest.messages
                  .where((m) => m.clientMsgId != clientMsgId)
                  .toList(),
            );
            _emit();
          }
          final msgLower = e.message.toLowerCase();
          showToast(
            msgLower.contains('block')
                ? '发送失败：对方已将你拉黑或已被你拉黑'
                : '发送失败：${e.message}',
            isWarn: true,
          );
        } else {
          showToast('发送失败：$e', isWarn: true);
        }
      }
    }
  }


  void setChatScrolledUp(bool scrolledUp) {
    if (isChatScrolledUp == scrolledUp &&
        (scrolledUp || newMessagesBelowCount == 0)) {
      return;
    }
    isChatScrolledUp = scrolledUp;
    if (!scrolledUp) {
      newMessagesBelowCount = 0;
    }
    _emit();
  }

  void clearNewMessagesBelowCount() {
    if (newMessagesBelowCount == 0 && !isChatScrolledUp) return;
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    _emit();
  }

  String composerDraftForRoom(String roomId) =>
      composerDraftsByRoom[roomId] ?? '';

  bool hasComposerDraft(String roomId) =>
      (composerDraftsByRoom[roomId] ?? '').trim().isNotEmpty;

  void setRoomComposerDraft(String roomId, String text) {
    final wasEmpty = (composerDraftsByRoom[roomId] ?? '').trim().isEmpty;
    final isNowEmpty = text.trim().isEmpty;
    if (isNowEmpty) {
      if (!composerDraftsByRoom.containsKey(roomId)) return;
      composerDraftsByRoom.remove(roomId);
      _draftNotifyTimer?.cancel();
      if (!wasEmpty) {
        _emit();
      }
      return;
    }
    if (composerDraftsByRoom[roomId] == text) return;
    composerDraftsByRoom[roomId] = text;
    if (wasEmpty) {
      _draftNotifyTimer?.cancel();
      _emit();
    } else {
      _draftNotifyTimer?.cancel();
      _draftNotifyTimer = Timer(const Duration(milliseconds: 200), () {
        _emit();
      });
    }
  }

  /// Populates the active room's composer draft from a generic `openim:draft`
  /// sandbox message for human review — NEVER auto-sends.
  void applySandboxDraft(String text) {
    final rid = activeRoomId;
    if (rid.isEmpty || !rooms.containsKey(rid)) return;
    final trimmed = text.trim();
    if (trimmed.isEmpty) return;

    var capped = trimmed;
    if (capped.length > maxSandboxDraftChars) {
      var cut = maxSandboxDraftChars;
      if (cut > 0 && cut < capped.length) {
        final unit = capped.codeUnitAt(cut - 1);
        if (unit >= 0xD800 && unit <= 0xDBFF) {
          cut -= 1;
        }
      }
      capped = capped.substring(0, cut).trimRight();
    }
    if (capped.isEmpty) return;

    _draftNotifyTimer?.cancel();
    composerDraftsByRoom[rid] = capped;
    _composerDraftRevision += 1;
    showToast('已填入输入框，确认后即可发送');
  }


  Future<void> recallMessage(int seq) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    if (msg.recalled) return;
    if (msg.actorId != actorId && !r.isAdmin(actorId)) {
      showToast('仅发送者或群管理员可撤回该消息', isWarn: true);
      return;
    }

    final updated = List<RoomMessage>.from(r.messages);
    updated[idx] = msg.copyWith(
      text: '',
      recalled: true,
      recalledByName: currentUser.shortName,
      clearMedia: true,
      clearFileCard: true,
      clearQuote: true,
      clearA2ui: true,
    );
    rooms[r.roomId] = r.copyWith(messages: updated);
    _emit();

    if (liveSyncEnabled && seq > 0) {
      try {
        final events = await _apiClient.recallMessage(r.roomId, seq);
        if (events.isNotEmpty) {
          final latest = rooms[r.roomId];
          if (latest != null) {
            final merged = List<RoomMessage>.from(latest.messages);
            for (final sev in events) {
              _applyEventToTimeline(merged, sev);
            }
            rooms[r.roomId] = latest.copyWith(messages: merged);
            _emit();
          }
        }
      } catch (e) {
        final latest = rooms[r.roomId];
        if (latest != null) {
          final rolled = List<RoomMessage>.from(latest.messages);
          final rIdx = rolled.indexWhere((m) => m.seq == seq);
          if (rIdx >= 0) {
            rolled[rIdx] = msg;
            rooms[r.roomId] = latest.copyWith(messages: rolled);
            _emit();
          }
        }
        showToast('撤回失败：$e', isWarn: true);
      }
    }
  }

  Future<void> editMessage(int seq, String newText) async {
    final trimmed = newText.trim();
    if (trimmed.isEmpty) {
      showToast('消息内容不能为空', isWarn: true);
      return;
    }
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    if (msg.recalled) return;
    if (msg.actorId != actorId) {
      showToast('仅可编辑自己发送的消息', isWarn: true);
      return;
    }
    if (trimmed == msg.text) return;

    final updated = List<RoomMessage>.from(r.messages);
    updated[idx] = msg.copyWith(
      text: trimmed,
      edited: true,
      editedAtMs: DateTime.now().millisecondsSinceEpoch,
    );
    rooms[r.roomId] = r.copyWith(messages: updated);
    _emit();

    if (liveSyncEnabled && seq > 0) {
      try {
        final events = await _apiClient.editMessage(r.roomId, seq, trimmed);
        if (events.isNotEmpty) {
          final latest = rooms[r.roomId];
          if (latest != null) {
            final merged = List<RoomMessage>.from(latest.messages);
            for (final sev in events) {
              _applyEventToTimeline(merged, sev);
            }
            rooms[r.roomId] = latest.copyWith(messages: merged);
            _emit();
          }
        }
      } catch (e) {
        final latest = rooms[r.roomId];
        if (latest != null) {
          final rolled = List<RoomMessage>.from(latest.messages);
          final rIdx = rolled.indexWhere((m) => m.seq == seq);
          if (rIdx >= 0) {
            rolled[rIdx] = msg;
            rooms[r.roomId] = latest.copyWith(messages: rolled);
            _emit();
          }
        }
        showToast('编辑失败：$e', isWarn: true);
      }
    }
  }

  Future<void> toggleReaction(int seq, String emoji) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    final nextReactors = <String, List<String>>{};
    for (final entry in msg.reactors.entries) {
      nextReactors[entry.key] = List<String>.from(entry.value);
    }
    final list = nextReactors[emoji] ?? <String>[];
    if (list.contains(actorId)) {
      list.remove(actorId);
    } else {
      list.add(actorId);
    }
    nextReactors[emoji] = list;
    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[idx] = msg.copyWith(reactors: nextReactors);
    rooms[r.roomId] = r.copyWith(messages: updatedMessages);
    _emit();
    if (liveSyncEnabled && seq > 0) {
      try {
        await _apiClient.toggleReaction(r.roomId, seq, emoji);
      } catch (e) {
        showToast('表态同步失败：$e', isWarn: true);
        unawaited(_syncSingleRoom(r.roomId));
      }
    }
  }

  // --- A2UI Cards ---

  /// Triggers an interactive `bot_action` on an inline A2UI message without
  /// fabricating local state mutations; live updates arrive via WS patches.
  Future<void> triggerMessageA2UIAction(
    int seq,
    String action,
    Map<String, dynamic> payload, {
    String? roomId,
  }) async {
    final cleanAction = action.trim();
    if (seq <= 0 || cleanAction.isEmpty) return;
    final targetRoomId =
        (roomId != null && roomId.isNotEmpty) ? roomId : activeRoomId;
    final r = rooms[targetRoomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法执行操作', isWarn: true);
      return;
    }
    if (!liveSyncEnabled) return;

    final key = AppStore.a2uiActionKey(r.roomId, seq);
    if (pendingA2UIActionKeys.contains(key)) return;

    final epoch = ++_a2uiActionEpoch;
    pendingA2UIActionKeys.add(key);
    _pendingA2UIActionEpochs[key] = epoch;
    _pendingA2UIActionTimers.remove(key)?.cancel();
    _emit();

    try {
      await _apiClient.triggerMessageAction(
        r.roomId,
        seq,
        cleanAction,
        payload: payload,
      );
      if (!rooms.containsKey(r.roomId)) return;
      showToast('已通知助手处理，请稍候...');
      if (_pendingA2UIActionEpochs[key] == epoch &&
          pendingA2UIActionKeys.contains(key)) {
        _pendingA2UIActionTimers[key] = Timer(AppStore.a2uiActionCooldown, () {
          if (_pendingA2UIActionEpochs[key] != epoch) return;
          _clearPendingA2UIAction(r.roomId, seq);
        });
      }
    } catch (e) {
      if (_pendingA2UIActionEpochs[key] == epoch) {
        _clearPendingA2UIAction(r.roomId, seq, notify: false);
      }
      if (!rooms.containsKey(r.roomId)) return;
      showToast('操作失败：$e', isWarn: true);
    }
  }
}
