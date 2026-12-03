part of 'app_store.dart';

extension AppStoreApps on AppStore {
  // --- Room Apps (Declarative + External Web) ---

  void toggleAddEntityForm() {
    showAddEntityForm = !showAddEntityForm;
    _emit();
  }

  void startEditEntity(String entityId) {
    editingEntityId = entityId;
    _emit();
  }

  void cancelEditEntity() {
    editingEntityId = null;
    _emit();
  }

  void collectMessageIntoApp(int seq, String appId) {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final app = r.apps[appId];
    if (app == null || app.isExternalWeb) return;
    final mIdx = r.messages.indexWhere((m) => m.seq == seq);
    if (mIdx < 0) return;
    final m = r.messages[mIdx];

    final currentList = List<AppEntity>.from(r.entities[appId] ?? const []);
    if (currentList.any((e) => e.sourceSeq == seq)) {
      showToast('这条消息已经收录在「${app.name}」中了', isWarn: true);
      return;
    }

    final eid = 'm-$seq-${DateTime.now().millisecondsSinceEpoch % 1000}';
    final initialStatus = app.states.length > 1 ? app.states[1] : '待处理';
    final entity = AppEntity(
      entityId: eid,
      appId: appId,
      title: m.text.isNotEmpty ? m.text : (m.card?.title ?? '对话记录'),
      status: initialStatus,
      creatorId: actorId,
      creatorName: currentUser.shortName,
      meta: '${currentUser.shortName} 手动收录 · 原发 ${m.name}',
      sourceSeq: seq,
    );
    currentList.insert(0, entity);

    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = currentList;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    final listHist = List<AppPatchRecord>.from(nextHistory[appId] ?? const []);
    listHist.add(
      AppPatchRecord(
        op: 'create',
        entityId: eid,
        sourceSeq: seq,
        actorId: actorId,
      ),
    );
    nextHistory[appId] = listHist;

    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[mIdx] = m.copyWith(
      microCapsule: MicroCapsule(
        appId: appId,
        entityId: eid,
        text: '已手动收录到「${app.name}」',
      ),
      capsuleRevoked: false,
    );

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
      messages: updatedMessages,
    );
    showToast('已收录到「${app.name}」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .upsertAppEntity(
              r.roomId,
              appId,
              entity,
              expectedVersion: 0,
              microCapsuleText: '已手动收录到「${app.name}」',
            )
            .catchError((Object e) {
          showToast('收录同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    _emit();
  }

  void createManualEntity(String appId, String rawTitle) {
    final title = rawTitle.trim();
    if (title.isEmpty) {
      showToast('请先输入条目内容', isWarn: true);
      return;
    }
    final r = rooms[activeRoomId];
    if (r == null) return;
    final app = r.apps[appId];
    if (app == null || app.isExternalWeb) return;

    final eid = 'man-${DateTime.now().millisecondsSinceEpoch % 100000}';
    final initialStatus = app.states.length > 1 ? app.states[1] : '待处理';
    final entity = AppEntity(
      entityId: eid,
      appId: appId,
      title: title,
      status: initialStatus,
      creatorId: actorId,
      creatorName: currentUser.shortName,
      meta: '${currentUser.shortName} 手动添加 · 刚刚',
    );
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = [entity, ...?(nextEntities[appId])];

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = [
      ...?(nextHistory[appId]),
      AppPatchRecord(op: 'create', entityId: eid, actorId: actorId),
    ];

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
    );
    showAddEntityForm = false;
    showToast('已添加到群应用');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.upsertAppEntity(r.roomId, appId, entity, expectedVersion: 0).catchError((Object e) {
          showToast('添加同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    _emit();
  }

  void saveEditEntity(String appId, String entityId, String rawTitle) {
    final title = rawTitle.trim();
    if (title.isEmpty) {
      showToast('标题不能为空', isWarn: true);
      return;
    }
    final r = rooms[activeRoomId];
    if (r == null) return;
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    final idx = list.indexWhere((e) => e.entityId == entityId);
    if (idx < 0) return;

    final prev = list[idx];
    final app = r.apps[appId];
    final primaryKey = app?.primaryTitleField ?? 'title';
    final nextFields = Map<String, dynamic>.from(prev.fields);
    final prevPrimaryRaw =
        primaryKey.isNotEmpty ? prev.fields[primaryKey]?.toString().trim() : null;
    final prevEffectiveTitle =
        (prevPrimaryRaw != null && prevPrimaryRaw.isNotEmpty)
            ? prevPrimaryRaw
            : prev.title;
    if (primaryKey.isNotEmpty &&
        (primaryKey != 'title' || nextFields.containsKey(primaryKey))) {
      nextFields[primaryKey] = title;
    }
    final nextEnt = prev.copyWith(
      title: title,
      fields: nextFields,
      version: prev.version + 1,
    );
    list[idx] = nextEnt;
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = [
      ...?(nextHistory[appId]),
      AppPatchRecord(
        op: 'edit',
        entityId: entityId,
        prevTitle: prevEffectiveTitle,
        actorId: actorId,
      ),
    ];

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
    );
    editingEntityId = null;
    showToast('已更新条目内容');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .upsertAppEntity(
              r.roomId,
              appId,
              prev.copyWith(title: title, fields: nextFields),
              expectedVersion: prev.version,
            )
            .catchError((Object e) {
          showToast('编辑同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    _emit();
  }

  void upsertEntityFields(
    String appId,
    String entityId,
    Map<String, dynamic> patchFields,
  ) {
    if (patchFields.isEmpty) return;
    final r = rooms[activeRoomId];
    if (r == null) return;
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    final idx = list.indexWhere((e) => e.entityId == entityId);
    if (idx < 0) return;

    final prev = list[idx];
    final app = r.apps[appId];
    final nextFields = Map<String, dynamic>.from(prev.fields)
      ..addAll(patchFields);

    final primaryKey = app?.primaryTitleField ?? 'title';
    final groupKey = app?.groupByField ?? 'status';
    var nextTitle = prev.title;
    if (patchFields.containsKey(primaryKey)) {
      final t = patchFields[primaryKey]?.toString().trim() ?? '';
      if (t.isNotEmpty) nextTitle = t;
    } else if (patchFields.containsKey('title')) {
      final t = patchFields['title']?.toString().trim() ?? '';
      if (t.isNotEmpty) nextTitle = t;
    }

    var nextStatus = prev.status;
    if (patchFields.containsKey(groupKey)) {
      final s = patchFields[groupKey]?.toString().trim() ?? '';
      if (s.isNotEmpty) nextStatus = s;
    } else if (patchFields.containsKey('status')) {
      final s = patchFields['status']?.toString().trim() ?? '';
      if (s.isNotEmpty) nextStatus = s;
    }

    final nextEnt = prev.copyWith(
      title: nextTitle,
      status: nextStatus,
      fields: nextFields,
      version: prev.version + 1,
    );
    list[idx] = nextEnt;
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    rooms[r.roomId] = r.copyWith(entities: nextEntities);
    showToast('已更新条目字段');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .upsertAppEntity(
              r.roomId,
              appId,
              nextEnt,
              expectedVersion: prev.version,
            )
            .catchError((Object e) {
          showToast('字段更新同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    _emit();
  }

  void transitionEntity(String appId, String entityId, String nextStatus) {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    final idx = list.indexWhere((e) => e.entityId == entityId);
    if (idx < 0) return;

    final item = list[idx];
    final app = r.apps[appId];
    final groupKey = app?.groupByField ?? 'status';
    final nextFields = Map<String, dynamic>.from(item.fields);
    if (groupKey.isNotEmpty &&
        (groupKey != 'status' || nextFields.containsKey(groupKey))) {
      nextFields[groupKey] = nextStatus;
    }

    list[idx] = item.copyWith(
      status: nextStatus,
      fields: nextFields,
      version: item.version + 1,
    );
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = [
      ...?(nextHistory[appId]),
      AppPatchRecord(
        op: 'transition',
        entityId: entityId,
        prevStatus: item.status,
        actorId: actorId,
      ),
    ];

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
    );
    showToast('已更新状态为「$nextStatus」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .transitionEntity(
              r.roomId,
              appId,
              entityId,
              nextStatus,
              expectedVersion: item.version,
            )
            .catchError((Object e) {
          showToast('状态流转失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    _emit();
  }

  Future<void> undoAppPatch(String appId) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final hist = List<AppPatchRecord>.from(r.patchHistory[appId] ?? const []);
    if (hist.isEmpty) {
      if (liveSyncEnabled) {
        try {
          await _apiClient.undoApp(r.roomId, appId);
          await _syncSingleRoom(r.roomId);
          showToast('已从服务端撤销最近一次修改');
        } catch (e) {
          showToast('暂无可撤销的操作：$e', isWarn: true);
        }
        return;
      }
      showToast('暂无可撤销的操作', isWarn: true);
      return;
    }

    final last = hist.removeLast();
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    var messages = List<RoomMessage>.from(r.messages);

    if (last.op == 'create') {
      list.removeWhere((e) => e.entityId == last.entityId);
      if (last.sourceSeq != null) {
        messages = messages.map((m) {
          if (m.seq == last.sourceSeq) {
            return m.copyWith(capsuleRevoked: true);
          }
          return m;
        }).toList();
      }
      showToast('已撤销最近一条新增记录');
    } else if (last.op == 'transition' && last.prevStatus != null) {
      final idx = list.indexWhere((e) => e.entityId == last.entityId);
      if (idx >= 0) {
        final cur = list[idx];
        final app = r.apps[appId];
        final groupKey = app?.groupByField ?? 'status';
        final nextFields = Map<String, dynamic>.from(cur.fields);
        if (groupKey.isNotEmpty &&
            (groupKey != 'status' || nextFields.containsKey(groupKey))) {
          nextFields[groupKey] = last.prevStatus;
        }
        list[idx] = cur.copyWith(status: last.prevStatus, fields: nextFields);
      }
      showToast('已恢复状态为「${last.prevStatus}」');
    } else if (last.op == 'edit' && last.prevTitle != null) {
      final idx = list.indexWhere((e) => e.entityId == last.entityId);
      if (idx >= 0) {
        final cur = list[idx];
        final app = r.apps[appId];
        final primaryKey = app?.primaryTitleField ?? 'title';
        final nextFields = Map<String, dynamic>.from(cur.fields);
        if (primaryKey.isNotEmpty &&
            (primaryKey != 'title' || nextFields.containsKey(primaryKey))) {
          nextFields[primaryKey] = last.prevTitle;
        }
        list[idx] = cur.copyWith(title: last.prevTitle, fields: nextFields);
      }
      showToast('已撤销标题修改');
    }

    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;
    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = hist;
    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
      messages: messages,
    );
    if (liveSyncEnabled) {
      unawaited(_apiClient.undoApp(r.roomId, appId));
    }
    _emit();
  }

  void undoCapsuleEntity(String appId, String entityId, int msgSeq) {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final mIdx = r.messages.indexWhere((m) => m.seq == msgSeq);
    if (mIdx < 0) return;
    final m = r.messages[mIdx];

    if (actorId != m.actorId && !r.isAdmin(actorId)) {
      showToast('仅原消息发送者或群主可撤销此收录', isWarn: true);
      return;
    }

    final targetId = entityId.isNotEmpty
        ? entityId
        : (m.microCapsule?.entityId ?? '');
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    list.removeWhere(
      (e) => e.entityId == targetId || (targetId.isEmpty && e.sourceSeq == msgSeq),
    );
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = (nextHistory[appId] ?? const [])
        .where((p) => p.entityId != targetId)
        .toList();

    final messages = List<RoomMessage>.from(r.messages);
    messages[mIdx] = m.copyWith(capsuleRevoked: true);

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
      messages: messages,
    );
    showToast('已精准撤销该条收录');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.undoApp(r.roomId, appId).catchError((Object e) {
          showToast('撤销同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    _emit();
  }

  Future<void> rollbackAppVersion(String appId) async {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) return;
    final app = r.apps[appId];
    if (app == null) return;
    final snaps = List<AppSpecSnapshot>.from(r.versionHistory[appId] ?? const []);
    if (snaps.isEmpty) {
      if (liveSyncEnabled) {
        try {
          await _apiClient.rollbackApp(r.roomId, appId);
          await _syncSingleRoom(r.roomId);
          showToast('已从服务端回滚应用版本');
        } catch (e) {
          showToast('回滚失败：$e', isWarn: true);
        }
        return;
      }
      showToast('暂无可回滚的历史版本', isWarn: true);
      return;
    }
    final prev = snaps.removeLast();
    final nextApps = Map<String, AppSpec>.from(r.apps);
    nextApps[appId] = app.copyWith(
      version: prev.version,
      extraFields: prev.extraFields,
    );
    final nextVersionHistory =
        Map<String, List<AppSpecSnapshot>>.from(r.versionHistory);
    nextVersionHistory[appId] = snaps;

    rooms[r.roomId] = r.copyWith(
      apps: nextApps,
      versionHistory: nextVersionHistory,
    );
    _appendSystemNotice(r.roomId, '群主已将「${app.name}」回滚至 v${prev.version}');
    showToast('已回滚至 v${prev.version}');
    if (liveSyncEnabled) {
      try {
        await _apiClient.rollbackApp(r.roomId, appId);
      } catch (e) {
        showToast('回滚同步失败：$e', isWarn: true);
        await _syncSingleRoom(r.roomId);
      }
    }
    _emit();
  }

  void mountTemplateApp(
    String templateId, {
    String? preferredBotId,
    String origin = 'admin_manual',
  }) {
    final r = rooms[activeRoomId];
    final tpl = kOfficialAppTemplates[templateId];
    if (r == null || tpl == null) return;
    if (!r.isAdmin(actorId) && origin != 'bot_developed') {
      showToast('仅群主可添加群应用', isWarn: true);
      return;
    }
    if (r.apps.containsKey(templateId)) {
      openAppDrawer(templateId);
      return;
    }
    final writerId = preferredBotId ??
        (r.botsInRoom.isNotEmpty ? r.botsInRoom.first.botId : null);
    final spec = tpl.toSpec(
      writerBots: writerId != null && writerId.isNotEmpty ? [writerId] : [],
      origin: origin,
    );
    final nextApps = Map<String, AppSpec>.from(r.apps)..[templateId] = spec;
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities)
      ..putIfAbsent(templateId, () => const []);
    rooms[r.roomId] = r.copyWith(apps: nextApps, entities: nextEntities);
    _appendSystemNotice(
      r.roomId,
      origin == 'bot_developed'
          ? '授权 Bot 已创建并挂载群应用「${tpl.name}」(v1)'
          : '群主为本群添加了「${tpl.name}」',
    );
    showToast('已添加群应用「${tpl.name}」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.installApp(r.roomId, spec).catchError((Object e) {
          showToast('安装同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    openAppDrawer(templateId);
  }

  bool mountExternalWebApp(String rawName, String rawUrl) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可挂载外部托管应用', isWarn: true);
      return false;
    }
    final name = rawName.trim();
    final url = rawUrl.trim();
    if (name.isEmpty || url.isEmpty) {
      showToast('请填写应用名称和外部托管链接', isWarn: true);
      return false;
    }
    if (!isSafeExternalHttpUrl(url)) {
      showToast('安全拦截：仅支持 https:// 或本地开发 http:// 链接', isWarn: true);
      return false;
    }
    final uri = Uri.parse(url);
    final hostLabel = uri.host.isNotEmpty ? uri.host : '外部站点';
    final id = 'ext-${DateTime.now().millisecondsSinceEpoch % 10000}';
    final spec = AppSpec(
      appId: id,
      name: name,
      runtime: AppRuntime.externalWeb,
      icon: 'link',
      version: 1,
      origin: 'admin_manual',
      states: const ['全部'],
      externalWeb: ExternalWebConfig(
        url: url,
        originLabel: hostLabel,
        allowLanHttp: uri.scheme == 'http',
      ),
    );
    final nextApps = Map<String, AppSpec>.from(r.apps)..[id] = spec;
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    _appendSystemNotice(r.roomId, '群主挂载了外部托管应用「$name」（$hostLabel）');
    showToast('已挂载外部应用「$name」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.installApp(r.roomId, spec).catchError((Object e) {
          showToast('外部应用挂载同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    openAppDrawer(id);
    return true;
  }

  void removeRoomApp(String appId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可移除群应用', isWarn: true);
      return;
    }
    final app = r.apps[appId];
    if (app == null) return;
    final nextApps = Map<String, AppSpec>.from(r.apps)..remove(appId);
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities)
      ..remove(appId);
    rooms[r.roomId] = r.copyWith(apps: nextApps, entities: nextEntities);
    if (activeAppId == appId) {
      activeAppId = nextApps.keys.firstOrNull;
    }
    showToast('已移除群应用「${app.name}」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.deleteRoomApp(r.roomId, appId).catchError((Object e) {
          showToast('移除同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    _emit();
  }

  // --- Room Bot & Settings Governance ---

  void setAppWriterBot(String appId, String? botId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可授权群应用写入权限', isWarn: true);
      return;
    }
    final app = r.apps[appId];
    if (app == null) return;
    final writers = (botId != null && botId.isNotEmpty) ? [botId] : <String>[];
    final nextApps = Map<String, AppSpec>.from(r.apps)
      ..[appId] = app.copyWith(writerBots: writers);
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    showToast(writers.isNotEmpty ? '已更新群应用写入授权' : '已暂停自动写入');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .updateAppConfig(r.roomId, appId, authorizedWriterBots: writers)
            .catchError((Object e) {
          showToast('写入授权同步失败：$e', isWarn: true);
        }),
      );
    }
    _emit();
  }


  Future<void> mintExternalWebContext(String appId) async {
    final r = rooms[activeRoomId];
    if (r == null || !liveSyncEnabled) return;
    final cacheKey = '${r.roomId}::$appId';
    try {
      final res = await _apiClient.mintWebContext(r.roomId, appId);
      final rawTok = (res['token'] as String?) ?? '';
      final safeTok = rawTok.startsWith('oim_ses_') ? '' : rawTok;
      final exp = (res['expires_at'] as num?)?.toInt() ?? 0;
      final claims = (res['claims'] as Map<String, dynamic>?) ?? const {};
      externalWebContexts[cacheKey] = (
        expiresAt: exp,
        claims: claims,
        token: safeTok,
      );
      _emit();
    } catch (e) {
      debugPrint('[AppStore] mintExternalWebContext failed: $e');
      showToast('外部应用鉴权失败，请稍后重试');
    }
  }
}
