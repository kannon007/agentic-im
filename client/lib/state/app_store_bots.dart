part of 'app_store.dart';

extension AppStoreBots on AppStore {
  Future<void> answerCard(int seq, int choiceIdx) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    final card = msg.card;
    if (card == null || card.state != 'open') return;

    final nowMs = DateTime.now().millisecondsSinceEpoch;
    if (card.isExpiredAt(nowMs)) {
      showToast('该确认请求已过期', isWarn: true);
      _emit();
      return;
    }
    if (!card.canRespond(actorId)) {
      showToast('仅机主本人可以确认或批准此卡片', isWarn: true);
      return;
    }

    final chosen = (choiceIdx >= 0 && choiceIdx < card.options.length)
        ? card.options[choiceIdx]
        : '';
    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[idx] = msg.copyWith(
      card: card.copyWith(state: 'decided', chosen: chosen),
    );
    rooms[r.roomId] = r.copyWith(messages: updatedMessages);

    if (liveSyncEnabled) {
      _emit();
      try {
        await _apiClient.answerCard(r.roomId, seq, choiceIdx);
        await _syncSingleRoom(r.roomId);
        if (!rooms.containsKey(r.roomId)) {
          await syncFromServer();
        }
        if (card.gate) {
          if (choiceIdx == 0) {
            final bot = findBot(card.targetBotId);
            showToast('已允许，已投递给「${bot?.name ?? 'Bot'}」处理');
          } else {
            showToast('已拒绝此次调用');
          }
        } else if (card.type == 'app_install') {
          if (choiceIdx == 0) {
            showToast('已批准安装群应用');
          } else {
            rooms[r.roomId] = rooms[r.roomId]!
                .copyWith(proactiveProposalCooldown: card.proactive);
            showToast(
              card.proactive
                  ? '已忽略推荐，该 Bot 7 天内不再重复推荐此类应用'
                  : '已忽略此次群应用挂载',
            );
          }
        }
      } catch (e) {
        final currentRoom = rooms[r.roomId];
        if (currentRoom != null) {
          final reverted = List<RoomMessage>.from(currentRoom.messages);
          final rIdx = reverted.indexWhere((m) => m.seq == seq);
          if (rIdx >= 0) {
            reverted[rIdx] = msg;
            rooms[r.roomId] = currentRoom.copyWith(messages: reverted);
          }
        }
        showToast('确认请求失败：$e', isWarn: true);
        await _syncSingleRoom(r.roomId);
      }
      _emit();
      return;
    }

    if (card.gate) {
      if (choiceIdx == 0) {
        final bot = findBot(card.targetBotId);
        showToast('已允许，已投递给「${bot?.name ?? 'Bot'}」处理');
      } else {
        _appendSystemNotice(r.roomId, '机主已拒绝此次外部 Bot 调用请求');
        showToast('已拒绝此次调用');
      }
    } else if (card.type == 'app_install' && card.templateId != null) {
      if (choiceIdx == 0) {
        mountTemplateApp(
          card.templateId!,
          preferredBotId: card.proposerBotId,
          origin: 'bot_developed',
        );
      } else {
        rooms[r.roomId] = rooms[r.roomId]!
            .copyWith(proactiveProposalCooldown: card.proactive);
        showToast(
          card.proactive
              ? '已忽略推荐，该 Bot 7 天内不再重复推荐此类应用'
              : '已忽略此次群应用挂载',
        );
      }
    }
    _emit();
  }


  void setBotDeliveryScope(String botId, DeliveryScope scope) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可调整 Bot 接收范围', isWarn: true);
      return;
    }
    final idx = r.botsInRoom.indexWhere((b) => b.botId == botId);
    final bot = findBot(botId);
    if (idx < 0 || bot == null) return;

    if (scope == DeliveryScope.allMessages &&
        r.botsInRoom[idx].deliveryScope != DeliveryScope.allMessages) {
      final currentCount = r.botsInRoom.where((x) {
        final xb = findBot(x.botId);
        return xb != null &&
            xb.enabled &&
            x.deliveryScope == DeliveryScope.allMessages &&
            x.botId != botId;
      }).length;
      if (currentCount >= 3) {
        showToast('每个群最多允许 3 个 Bot 阅读全群消息', isWarn: true);
        return;
      }
    }

    final currentCap = r.botsInRoom[idx].appCapability;
    final nextBots = List<RoomBotConfig>.from(r.botsInRoom);
    nextBots[idx] = nextBots[idx].copyWith(deliveryScope: scope);
    rooms[r.roomId] = r.copyWith(botsInRoom: nextBots);
    final notice = scope == DeliveryScope.allMessages
        ? '群主已允许「${bot.name}」阅读本群全部消息'
        : '群主已将「${bot.name}」设为仅被 @ 时收到消息';
    _appendSystemNotice(r.roomId, notice);
    showToast(notice);
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.updateRoomBot(
          r.roomId,
          botId,
          deliveryScope: scope,
          appCapability: currentCap,
        ),
      );
    }
    _emit();
  }

  void setBotAppCapability(String botId, AppCapability cap) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可分配 Bot 群应用权限', isWarn: true);
      return;
    }
    final idx = r.botsInRoom.indexWhere((b) => b.botId == botId);
    final bot = findBot(botId);
    if (idx < 0 || bot == null) return;

    final currentScope = r.botsInRoom[idx].deliveryScope;
    final nextBots = List<RoomBotConfig>.from(r.botsInRoom);
    nextBots[idx] = nextBots[idx].copyWith(appCapability: cap);
    rooms[r.roomId] = r.copyWith(botsInRoom: nextBots);
    final notice = '群主将「${bot.name}」的群应用权限设为「${cap.label}」';
    _appendSystemNotice(r.roomId, notice);
    showToast(notice);
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.updateRoomBot(
          r.roomId,
          botId,
          deliveryScope: currentScope,
          appCapability: cap,
        ),
      );
    }
    _emit();
  }

  void inviteBotToRoom(String botId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可拉入 Bot', isWarn: true);
      return;
    }
    final bot = findBot(botId);
    if (bot == null || r.botsInRoom.any((rb) => rb.botId == botId)) return;

    rooms[r.roomId] = r.copyWith(
      botsInRoom: [
        ...r.botsInRoom,
        RoomBotConfig(botId: botId),
      ],
    );
    _appendSystemNotice(
      r.roomId,
      '群主拉入了「${bot.name}」（默认仅被 @ 时收到消息 · 无群应用权限）',
    );
    showToast('已拉入「${bot.name}」');
    if (liveSyncEnabled) {
      unawaited(_apiClient.inviteBotToRoom(r.roomId, botId));
    }
    _emit();
  }

  void removeBotFromRoom(String botId) {
    final r = rooms[activeRoomId];
    final bot = findBot(botId);
    if (r == null || bot == null) return;
    if (!r.isAdmin(actorId) && bot.ownerUserId != actorId) {
      showToast('仅群主或该 Bot 主人可移出', isWarn: true);
      return;
    }

    offlineMissedByBot[botId]?.remove(r.roomId);
    final nextApps = <String, AppSpec>{};
    for (final entry in r.apps.entries) {
      nextApps[entry.key] = entry.value.copyWith(
        writerBots:
            entry.value.writerBots.where((id) => id != botId).toList(),
      );
    }
    rooms[r.roomId] = r.copyWith(
      botsInRoom: r.botsInRoom.where((rb) => rb.botId != botId).toList(),
      apps: nextApps,
    );
    _appendSystemNotice(r.roomId, '已将「${bot.name}」移出本群');
    showToast('已将「${bot.name}」移出群聊');
    if (liveSyncEnabled) {
      unawaited(_apiClient.removeBotFromRoom(r.roomId, botId));
    }
    _emit();
  }

  // --- Bot Lifecycle & Delegation Management ---

  Future<BotAccount?> createBot(String rawName, {String rawDesc = ''}) async {
    final name = rawName.trim();
    if (name.isEmpty) {
      showToast('请先输入 Bot 名称', isWarn: true);
      return null;
    }
    final desc = rawDesc.trim().isNotEmpty
        ? rawDesc.trim()
        : '已签发专属密钥，外部程序凭密钥连入后即可对话或进群';

    if (liveSyncEnabled) {
      try {
        final created = await _apiClient.createBot(name, desc: desc);
        final bot = created.copyWith(desc: desc);
        bots.removeWhere((b) => b.botId == bot.botId);
        bots.add(bot);
        activeKeyModalTarget = KeyModalTarget.bot(bot.botId);
        revealKey = true;
        confirmRotateKey = false;
        showToast('已创建 Bot「$name」，请妥善保存一次性密钥');
        _emit();
        return bot;
      } catch (e) {
        showToast('创建 Bot 失败：$e', isWarn: true);
        return null;
      }
    }

    final id = 'bot-${DateTime.now().millisecondsSinceEpoch % 10000}';
    final bot = BotAccount(
      botId: id,
      ownerUserId: actorId,
      name: name,
      avatarText: name.substring(0, 1),
      avatarClass: 'teal',
      botKey: 'local-key-$id-${(DateTime.now().millisecondsSinceEpoch % 1000).toString().padLeft(3, '0')}',
      enabled: true,
      online: false,
      ownerApprovalRequired: true,
      desc: desc,
    );
    bots.add(bot);
    activeKeyModalTarget = KeyModalTarget.bot(id);
    revealKey = true;
    confirmRotateKey = false;
    showToast('已创建 Bot「$name」，等待外部程序凭密钥接入');
    _emit();
    return bot;
  }

  Future<void> openBotDm(String botId) async {
    final existing = rooms.values
        .where((r) => r.type == RoomType.dmBot && r.botId == botId)
        .firstOrNull;
    if (existing != null) {
      selectRoom(existing.roomId);
      return;
    }
    final b = findBot(botId);
    if (b == null) return;
    if (liveSyncEnabled) {
      try {
        final res = await _apiClient.createOrOpenDm(
          targetId: botId,
          targetName: b.name,
          targetKind: 'bot',
        );
        final roomMap = (res['room'] as Map<String, dynamic>?) ?? res;
        final rid = (roomMap['room_id'] as String?) ?? '';
        if (rid.isNotEmpty) {
          await _syncSingleRoom(rid);
          selectRoom(rid);
          return;
        }
      } catch (e) {
        showToast('打开 Bot 私聊失败：$e', isWarn: true);
        return;
      }
    }
    final id = 'dm_$botId';
    rooms[id] = RoomState(
      roomId: id,
      type: RoomType.dmBot,
      botId: botId,
      botOwnerId: b.ownerUserId,
      ownerId: b.ownerUserId,
      adminIds: [b.ownerUserId],
      members: [b.ownerUserId],
      name: b.name,
      avatarText: b.avatarText,
      avatarClass: b.avatarClass,
      timeLabel: '刚刚',
      lastActiveTs: DateTime.now().millisecondsSinceEpoch,
      lastSeq: 1,
      lastVisibleSeq: 0,
      readVisibleSeq: 0,
      botsInRoom: [
        RoomBotConfig(
          botId: botId,
          deliveryScope: DeliveryScope.allMessages,
        ),
      ],
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'system',
          name: '系统',
          kind: MessageKind.system,
          dayGroup: '今天',
          text: '已创建与「${b.name}」的私聊，外部程序凭密钥连入后即可开始对话',
          timeLabel: '刚刚',
        ),
      ],
    );
    selectRoom(id);
  }


  void _mergeServerBots(List<BotAccount> serverBots) {
    final existingKeys = <String, String>{
      for (final b in bots)
        if (b.botKey.isNotEmpty) b.botId: b.botKey,
    };
    final seenIds = <String>{};
    final merged = <BotAccount>[];
    for (final sb in serverBots) {
      seenIds.add(sb.botId);
      final key = sb.botKey.isNotEmpty ? sb.botKey : (existingKeys[sb.botId] ?? '');
      merged.add(key.isNotEmpty ? sb.copyWith(botKey: key) : sb);
    }
    // Preserve room-referenced bots owned by other members if not returned in /v1/bots.
    for (final existing in bots) {
      if (!seenIds.contains(existing.botId) && existing.ownerUserId != actorId) {
        merged.add(existing);
      }
    }
    bots
      ..clear()
      ..addAll(merged);
  }

  /// Builds a self-contained Markdown onboarding guide for desktop AI agents
  /// (Codex, OpenClaw, Claude Code, etc.) pre-filled with this Bot's connection info.
  String buildBotConnectGuide(BotAccount bot) {
    return buildBotConnectGuideMarkdown(
      bot: bot,
      serverUrl: _apiClient.baseUrl,
      workspaceId: _apiClient.workspaceId,
    );
  }

  /// Copies the Bot onboarding Markdown guide and shows a key-aware toast.
  Future<void> copyBotConnectGuide(BotAccount bot) {
    final guide = buildBotConnectGuide(bot);
    if (bot.botKey.trim().isNotEmpty) {
      return copyWithToast(
        guide,
        '已复制接入指南 Markdown（含密钥，请保存到环境变量 OPENIM_BOT_KEY）',
      );
    }
    return copyWithToast(
      guide,
      '已复制接入指南 Markdown（未缓存明文密钥，可点「管理密钥 → 重置密钥」获取）',
    );
  }

  /// Backward-compatible alias for [buildBotConnectGuide].
  String buildBotConnectCommand(BotAccount bot) => buildBotConnectGuide(bot);

  /// Calls `GET /v1/bots` in live mode and reports Bot connectivity status.
  Future<void> refreshBotConnectivity({String? targetBotId}) async {
    if (!liveSyncEnabled) {
      if (targetBotId != null) {
        final b = findBot(targetBotId);
        if (b != null) {
          showToast(
            '连通诊断：「${b.name}」(${b.botId}) ${b.online ? '在线 · 已连接' : '离线 · 等待接入'}',
          );
        }
      } else {
        final onlineCount = myBots.where((b) => b.online).length;
        showToast('已刷新连通状态：$onlineCount/${myBots.length} 个 Bot 在线');
      }
      return;
    }

    try {
      final serverBots = await _apiClient.listBots();
      _mergeServerBots(serverBots);
      if (targetBotId != null) {
        final b = findBot(targetBotId);
        if (b != null) {
          showToast(
            '连通诊断：「${b.name}」(${b.botId}) ${b.online ? '在线 · 已连接' : '离线 · 等待凭密钥接入'}',
          );
        } else {
          showToast('未在服务端找到 Bot ($targetBotId)', isWarn: true);
        }
      } else {
        final onlineCount = myBots.where((b) => b.online).length;
        showToast('已刷新连通状态：$onlineCount/${myBots.length} 个 Bot 在线');
      }
      _emit();
    } catch (e) {
      showToast('刷新连通状态失败：$e', isWarn: true);
    }
  }

  void toggleBotGate(String botId) {
    final idx = bots.indexWhere((b) => b.botId == botId);
    if (idx < 0 || bots[idx].ownerUserId != actorId) return;
    final next = !bots[idx].ownerApprovalRequired;
    bots[idx] = bots[idx].copyWith(ownerApprovalRequired: next);
    showToast(next ? '已开启：群友调用需你确认' : '已关闭：群友可直接调用该 Bot');
    if (liveSyncEnabled) {
      unawaited(_apiClient.updateBot(botId, ownerApprovalRequired: next));
    }
    _emit();
  }

  void toggleBotEnabled(String botId) {
    final idx = bots.indexWhere((b) => b.botId == botId);
    if (idx < 0 || bots[idx].ownerUserId != actorId) return;
    final next = !bots[idx].enabled;
    bots[idx] = bots[idx].copyWith(enabled: next);
    if (!next) {
      for (final s in activeStreams.values.where((s) => s.botId == botId).toList()) {
        _expireOrRemoveStream(s.streamId);
      }
    }
    showToast(next ? '已启用「${bots[idx].name}」' : '已停用「${bots[idx].name}」');
    if (liveSyncEnabled) {
      unawaited(_apiClient.updateBot(botId, enabled: next));
    }
    _emit();
  }

  bool deleteBot(String botId) {
    final idx = bots.indexWhere((b) => b.botId == botId);
    if (idx < 0 || bots[idx].ownerUserId != actorId) return false;
    if (confirmDeleteBotId != botId) {
      confirmDeleteBotId = botId;
      _emit();
      return false;
    }
    final botName = bots[idx].name;
    confirmDeleteBotId = null;
    bots.removeAt(idx);
    offlineMissedByBot.remove(botId);

    for (final rid in rooms.keys.toList()) {
      final r = rooms[rid]!;
      if (r.type == RoomType.dmBot && r.botId == botId) {
        rooms.remove(rid);
        continue;
      }
      final nextApps = <String, AppSpec>{};
      for (final e in r.apps.entries) {
        nextApps[e.key] = e.value.copyWith(
          writerBots: e.value.writerBots.where((id) => id != botId).toList(),
        );
      }
      rooms[rid] = r.copyWith(
        botsInRoom: r.botsInRoom.where((rb) => rb.botId != botId).toList(),
        apps: nextApps,
      );
    }

    if (!rooms.containsKey(activeRoomId) && visibleRooms.isNotEmpty) {
      activeRoomId = visibleRooms.first.roomId;
      drawerMode = DrawerMode.none;
    }
    showToast('已永久删除「$botName」');
    if (liveSyncEnabled) {
      unawaited(_apiClient.deleteBot(botId));
    }
    _emit();
    return true;
  }

  void openBotKeyModal(String botId) {
    activeKeyModalTarget = KeyModalTarget.bot(botId);
    revealKey = false;
    confirmRotateKey = false;
    _emit();
  }

  void openDelegationKeyModal() {
    activeKeyModalTarget = const KeyModalTarget.delegation();
    revealKey = false;
    confirmRotateKey = false;
    _emit();
  }

  void toggleRevealKey() {
    revealKey = !revealKey;
    _emit();
  }

  String maskKey(String raw) {
    if (raw.length < 10) return '••••••••';
    return '${raw.substring(0, 9)}••••••••${raw.substring(raw.length - 4)}';
  }

  String? activeKeyRaw() {
    final t = activeKeyModalTarget;
    if (t == null) return null;
    if (!t.isDelegation) {
      return findBot(t.botId)?.botKey;
    }
    return currentDelegation.delegationKey;
  }

  Future<void> rotateActiveKey() async {
    if (!confirmRotateKey) {
      confirmRotateKey = true;
      _emit();
      return;
    }
    final t = activeKeyModalTarget;
    if (t == null) return;

    if (liveSyncEnabled) {
      try {
        if (!t.isDelegation && t.botId != null) {
          final realKey = await _apiClient.rotateBotKey(t.botId!);
          final idx = bots.indexWhere((b) => b.botId == t.botId);
          if (idx >= 0 && realKey.isNotEmpty) {
            bots[idx] = bots[idx].copyWith(botKey: realKey);
          }
        } else {
          final realKey = await _apiClient.rotateDelegationKey();
          if (realKey.isNotEmpty) {
            delegations[actorId] =
                currentDelegation.copyWith(delegationKey: realKey);
          }
        }
        confirmRotateKey = false;
        revealKey = true;
        showToast('已重置密钥，旧密钥立即失效');
        _emit();
      } catch (e) {
        showToast('重置密钥失败：$e', isWarn: true);
      }
      return;
    }

    final suffix =
        (DateTime.now().millisecondsSinceEpoch % 10000).toString().padLeft(4, '0');
    if (!t.isDelegation && t.botId != null) {
      final idx = bots.indexWhere((b) => b.botId == t.botId);
      if (idx >= 0) {
        bots[idx] = bots[idx].copyWith(
          botKey: 'local-key-${t.botId}-$suffix',
        );
      }
    } else {
      final d = currentDelegation;
      delegations[actorId] = d.copyWith(
        delegationKey: 'local-delegation-key-$actorId-$suffix',
      );
    }
    confirmRotateKey = false;
    revealKey = true;
    showToast('已重置密钥，旧密钥立即失效');
    _emit();
  }

  String _delegationAgentWireId(String label) {
    final matched = bots.where((b) => b.name == label || b.botId == label).firstOrNull;
    if (matched != null) return matched.botId;
    return label.trim().isNotEmpty ? label.trim() : 'assistant-primary';
  }

  void setDelegationAgent(String label) {
    final d = currentDelegation.copyWith(agentLabel: label);
    delegations[actorId] = d;
    showToast('代回助手已切换为「$label」');
    if (liveSyncEnabled) {
      final effectiveScopes = d.scopes.isNotEmpty ? d.scopes : const ['read:messages'];
      unawaited(
        _apiClient.updateDelegation(
          enabled: d.enabled && d.scopes.isNotEmpty,
          agentId: _delegationAgentWireId(d.agentLabel),
          scopes: effectiveScopes,
          allowedRoomIds: d.allowedRoomIds,
        ),
      );
    }
    _emit();
  }

  void toggleDelegationField(String field) {
    var d = currentDelegation;
    if (field != 'enabled' && !d.enabled) {
      showToast('请先打开「启用个人账号托管」总开关', isWarn: true);
      return;
    }
    if ((field == 'draftReply' || field == 'replyAllowlist') &&
        !(field == 'draftReply' ? d.draftReply : d.replyAllowlist) &&
        !d.readMessages) {
      showToast('请先开启「读取消息做摘要与提醒」', isWarn: true);
      return;
    }

    switch (field) {
      case 'enabled':
        d = d.copyWith(enabled: !d.enabled);
      case 'readMessages':
        final nextRead = !d.readMessages;
        d = d.copyWith(
          readMessages: nextRead,
          draftReply: nextRead ? d.draftReply : false,
          replyAllowlist: nextRead ? d.replyAllowlist : false,
        );
        if (!nextRead) {
          showToast('已关闭读取消息，已同步暂停草稿与自动代回');
        }
      case 'draftReply':
        d = d.copyWith(draftReply: !d.draftReply);
      case 'replyAllowlist':
        d = d.copyWith(replyAllowlist: !d.replyAllowlist);
    }
    delegations[actorId] = d;
    if (liveSyncEnabled) {
      final scopes = d.scopes;
      final wireScopes = scopes.isNotEmpty ? scopes : const ['read:messages'];
      final wireEnabled = d.enabled && scopes.isNotEmpty;
      unawaited(
        _apiClient.updateDelegation(
          enabled: wireEnabled,
          agentId: _delegationAgentWireId(d.agentLabel),
          scopes: wireScopes,
          allowedRoomIds: d.allowedRoomIds,
        ),
      );
    }
    _emit();
  }

  void toggleAllowedRoom(String roomId) {
    final d = currentDelegation;
    if (!d.enabled || !d.replyAllowlist) return;
    final nextMap = Map<String, bool>.from(d.allowedRooms);
    nextMap[roomId] = !(nextMap[roomId] ?? false);
    final updated = d.copyWith(allowedRooms: nextMap);
    delegations[actorId] = updated;
    if (liveSyncEnabled) {
      final wireScopes =
          updated.scopes.isNotEmpty ? updated.scopes : const ['read:messages'];
      unawaited(
        _apiClient.updateDelegation(
          enabled: updated.enabled,
          agentId: _delegationAgentWireId(updated.agentLabel),
          scopes: wireScopes,
          allowedRoomIds: updated.allowedRoomIds,
        ),
      );
    }
    _emit();
  }
}
