part of 'app_store.dart';

extension AppStoreRooms on AppStore {
  // --- Navigation & Shell Actions ---

  void switchRailTab(RailTab tab) {
    railTab = tab;
    drawerMode = DrawerMode.none;
    if (tab == RailTab.chats) {
      mobileInChat = false;
    }
    _emit();
  }

  void switchAssistantTab(AssistantSubTab tab) {
    assistantTab = tab;
    _emit();
  }

  void setSidebarFilter(SidebarFilter filter) {
    sidebarFilter = filter;
    _emit();
  }

  void setSearchQuery(String query) {
    searchQuery = query;
    searchChatHistory(query);
  }


  void selectRoom(String roomId, {bool enterMobileChat = true}) {
    final r = rooms[roomId];
    if (r == null) return;
    activeRoomId = roomId;
    railTab = RailTab.chats;
    drawerMode = DrawerMode.none;
    replyToSeq = null;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    if (enterMobileChat) {
      mobileInChat = true;
    }
    markRoomRead(roomId);
    _emit();
  }

  void mobileBackToList() {
    mobileInChat = false;
    drawerMode = DrawerMode.none;
    _emit();
  }

  void markRoomRead(String roomId) {
    final r = rooms[roomId];
    if (r == null) return;
    if (r.readVisibleSeq >= r.lastVisibleSeq) return;
    rooms[roomId] = r.copyWith(readVisibleSeq: r.lastVisibleSeq);
    if (liveSyncEnabled) {
      unawaited(_apiClient.markRoomRead(roomId, r.lastVisibleSeq));
    }
  }

  void openAppDrawer(String appId) {
    activeAppId = appId;
    activeAppFilter = '全部';
    showAddEntityForm = false;
    editingEntityId = null;
    drawerMode = DrawerMode.app;
    final app = rooms[activeRoomId]?.apps[appId];
    if (liveSyncEnabled && app != null && app.isExternalWeb) {
      unawaited(mintExternalWebContext(appId));
    }
    _emit();
  }

  void openGroupSettingsDrawer() {
    drawerMode = DrawerMode.groupSettings;
    _emit();
  }

  void openBotProfileDrawer() {
    confirmDeleteBotId = null;
    drawerMode = DrawerMode.botProfile;
    _emit();
  }

  void closeDrawer() {
    drawerMode = DrawerMode.none;
    showAddEntityForm = false;
    editingEntityId = null;
    confirmDeleteBotId = null;
    _emit();
  }

  void setAppFilter(String status) {
    activeAppFilter = status;
    _emit();
  }


  Future<void> createRoom(String rawName, {List<String>? memberIds}) async {
    final name = rawName.trim();
    if (name.isEmpty) {
      showToast('请先输入群名称', isWarn: true);
      return;
    }
    final resolvedMembers = <String>{
      actorId,
      ...(memberIds ?? const <String>[]),
    }.toList();
    final id = 'room_${DateTime.now().millisecondsSinceEpoch % 10000}';
    rooms[id] = RoomState(
      roomId: id,
      type: RoomType.group,
      name: name,
      avatarText: name.substring(0, 1),
      avatarClass: 'blue',
      ownerId: actorId,
      adminIds: [actorId],
      members: resolvedMembers,
      timeLabel: '刚刚',
      lastActiveTs: DateTime.now().millisecondsSinceEpoch,
      lastSeq: 1,
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'system',
          name: '系统',
          kind: MessageKind.system,
          dayGroup: '今天',
          text: '${currentUser.shortName} 创建了群聊「$name」',
          timeLabel: '刚刚',
        ),
      ],
    );
    selectRoom(id);
    if (liveSyncEnabled) {
      try {
        await _apiClient.createRoom(
          name: name,
          roomId: id,
          memberIds: resolvedMembers,
        );
        await _syncSingleRoom(id);
      } catch (e) {
        showToast('建群失败：$e', isWarn: true);
      }
    }
  }


  // --- TE.2 Group Lifecycle Governance ---

  void _applyRoomMap(String roomId, Map<String, dynamic> roomMap) {
    final existing = rooms[roomId];
    if (existing == null) return;
    final rawMembers = roomMap['members'] as List<dynamic>?;
    final nextMembers = <String>[];
    final nextAdmins = <String>[];
    if (rawMembers != null) {
      for (final m in rawMembers) {
        if (m is Map<String, dynamic>) {
          final id = (m['id'] as String?) ?? (m['user_id'] as String?) ?? '';
          final kind = (m['kind'] as String?) ?? 'human';
          if (id.isNotEmpty && kind != 'bot') {
            nextMembers.add(id);
            final role = (m['role'] as String?) ?? '';
            if ((m['is_admin'] as bool?) == true ||
                role == 'admin' ||
                role == 'owner') {
              nextAdmins.add(id);
            }
          }
        }
      }
    }
    final nextName = (roomMap['name'] as String?) ?? '';
    final nextAvatarText = (roomMap['avatar_text'] as String?) ?? '';
    final nextOwner = (roomMap['owner_id'] as String?) ?? '';
    final nextAnnouncement = roomMap['announcement'] as String?;
    final nextInviteCode = roomMap['invite_code'] as String?;
    final nextDissolved = roomMap['dissolved'] as bool?;
    rooms[roomId] = existing.copyWith(
      name: nextName.isNotEmpty ? nextName : existing.name,
      avatarText: nextAvatarText.isNotEmpty ? nextAvatarText : existing.avatarText,
      avatarUrl: (roomMap['avatar_url'] as String?) ?? existing.avatarUrl,
      ownerId: nextOwner.isNotEmpty ? nextOwner : existing.ownerId,
      adminIds: nextAdmins.isNotEmpty ? nextAdmins : existing.adminIds,
      members: nextMembers.isNotEmpty ? nextMembers : existing.members,
      announcement: nextAnnouncement ?? existing.announcement,
      inviteCode: nextInviteCode ?? existing.inviteCode,
      dissolved: nextDissolved ?? existing.dissolved,
    );
  }

  Future<bool> updateRoomProfile(
    String roomId, {
    String? name,
    String? subtitle,
    String? avatarText,
    String? avatarUrl,
    String? announcement,
  }) async {
    final r = rooms[roomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主或管理员可修改群资料', isWarn: true);
      return false;
    }
    if (r.dissolved) {
      showToast('群聊已解散，无法修改', isWarn: true);
      return false;
    }
    final nextName = (name != null && name.trim().isNotEmpty)
        ? name.trim()
        : r.name;
    final nextAvatarText = (avatarText != null && avatarText.trim().isNotEmpty)
        ? avatarText.trim()
        : (name != null && name.trim().isNotEmpty
            ? name.trim().substring(0, 1)
            : r.avatarText);
    rooms[roomId] = r.copyWith(
      name: nextName,
      avatarText: nextAvatarText,
      avatarUrl: avatarUrl?.trim(),
      announcement: announcement ?? r.announcement,
    );
    _emit();

    if (!liveSyncEnabled) {
      showToast('群资料已更新');
      return true;
    }

    try {
      final res = await _apiClient.updateRoomProfile(
        roomId,
        name: name?.trim(),
        subtitle: subtitle?.trim(),
        avatarText: avatarText?.trim(),
        avatarUrl: avatarUrl?.trim(),
        announcement: announcement,
      );
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      } else {
        await _syncSingleRoom(roomId);
      }
      showToast('群资料已更新');
      _emit();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      _emit();
      showToast('更新群资料失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> inviteMembersToRoom(
    String roomId,
    List<String> userIds,
  ) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved || userIds.isEmpty) return false;
    final toAdd = userIds.where((id) => !r.members.contains(id)).toList();
    if (toAdd.isEmpty) return true;

    rooms[roomId] = r.copyWith(members: [...r.members, ...toAdd]);
    final names = toAdd.map(userDisplayName).join('、');
    _appendSystemNotice(roomId, '${currentUser.shortName} 邀请了 $names 加入群聊');
    _emit();

    if (!liveSyncEnabled) {
      showToast('已拉入 ${toAdd.length} 位成员');
      return true;
    }

    try {
      final res = await _apiClient.addRoomMembers(roomId, toAdd);
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      await _syncSingleRoom(roomId);
      showToast('已拉入 ${toAdd.length} 位成员');
      _emit();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      _emit();
      showToast('拉人入群失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> kickMemberFromRoom(String roomId, String memberId) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved) return false;
    if (memberId == r.ownerId) {
      showToast('不能移出群主', isWarn: true);
      return false;
    }
    if (!r.isAdmin(actorId) ||
        (!r.isOwner(actorId) && r.adminIds.contains(memberId))) {
      showToast('权限不足，无法移出该成员', isWarn: true);
      return false;
    }

    final memberName = userDisplayName(memberId);
    rooms[roomId] = r.copyWith(
      members: r.members.where((id) => id != memberId).toList(),
      adminIds: r.adminIds.where((id) => id != memberId).toList(),
    );
    _appendSystemNotice(roomId, '$memberName 已被移出群聊');
    _emit();

    if (!liveSyncEnabled) {
      showToast('已将 $memberName 移出群聊');
      return true;
    }

    try {
      final res = await _apiClient.removeRoomMember(roomId, memberId);
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      showToast('已将 $memberName 移出群聊');
      _emit();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      _emit();
      showToast('移出成员失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> setMemberAdminRole(
    String roomId,
    String memberId,
    bool makeAdmin,
  ) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved) return false;
    if (!r.isOwner(actorId)) {
      showToast('仅群主可设置管理员', isWarn: true);
      return false;
    }
    if (memberId == r.ownerId) return false;

    final nextAdmins = List<String>.from(r.adminIds);
    if (makeAdmin) {
      if (!nextAdmins.contains(memberId)) nextAdmins.add(memberId);
    } else {
      nextAdmins.remove(memberId);
    }
    rooms[roomId] = r.copyWith(adminIds: nextAdmins);
    final memberName = userDisplayName(memberId);
    _appendSystemNotice(
      roomId,
      makeAdmin ? '$memberName 已被设为群管理员' : '已取消 $memberName 的群管理员权限',
    );
    _emit();

    if (!liveSyncEnabled) {
      showToast(makeAdmin ? '已设为管理员' : '已取消管理员');
      return true;
    }

    try {
      final res = await _apiClient.updateRoomMemberRole(
        roomId,
        memberId,
        makeAdmin ? 'admin' : 'member',
      );
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      showToast(makeAdmin ? '已设为管理员' : '已取消管理员');
      _emit();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      _emit();
      showToast('设置管理员失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> transferRoomOwnership(
    String roomId,
    String targetUserId,
  ) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved) return false;
    if (!r.isOwner(actorId)) {
      showToast('仅群主可转让群主身份', isWarn: true);
      return false;
    }
    if (targetUserId == r.ownerId || !r.members.contains(targetUserId)) {
      return false;
    }
    final nextAdmins = <String>{...r.adminIds, targetUserId}.toList();
    rooms[roomId] = r.copyWith(ownerId: targetUserId, adminIds: nextAdmins);
    final targetName = userDisplayName(targetUserId);
    _appendSystemNotice(roomId, '群主已将群转让给 $targetName');
    _emit();

    if (!liveSyncEnabled) {
      showToast('已将群主转让给 $targetName');
      return true;
    }

    try {
      final res = await _apiClient.transferRoomOwner(roomId, targetUserId);
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      showToast('已将群主转让给 $targetName');
      _emit();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      _emit();
      showToast('转让群主失败：$e', isWarn: true);
      return false;
    }
  }

  Future<String?> generateRoomInviteCode(String roomId) async {
    final r = rooms[roomId];
    if (r == null || !r.isAdmin(actorId) || r.dissolved) {
      showToast('仅群主或管理员可生成邀请码', isWarn: true);
      return null;
    }
    if (!liveSyncEnabled) {
      final code =
          'GRP${(roomId.hashCode.abs() + DateTime.now().millisecondsSinceEpoch % 1000).toRadixString(36).toUpperCase()}';
      rooms[roomId] = r.copyWith(inviteCode: code);
      showToast('已生成群邀请码：$code');
      _emit();
      return code;
    }

    try {
      final res = await _apiClient.generateRoomInviteCode(roomId);
      final code = (res['invite_code'] as String?) ??
          ((res['room'] as Map<String, dynamic>?)?['invite_code'] as String?) ??
          '';
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      if (code.isNotEmpty && rooms[roomId] != null) {
        rooms[roomId] = rooms[roomId]!.copyWith(inviteCode: code);
      }
      showToast('已生成群邀请码：$code');
      _emit();
      return code;
    } catch (e) {
      showToast('生成邀请码失败：$e', isWarn: true);
      return null;
    }
  }


  /// Builds a shareable Web link containing `?join=<inviteCode>`.
  String buildRoomInviteLink(String inviteCode) {
    final code = inviteCode.trim();
    if (code.isEmpty) return '';
    if (kIsWeb &&
        (Uri.base.scheme == 'http' || Uri.base.scheme == 'https') &&
        Uri.base.host.isNotEmpty) {
      return Uri(
        scheme: Uri.base.scheme,
        host: Uri.base.host,
        port: Uri.base.hasPort ? Uri.base.port : null,
        path: '/',
        queryParameters: <String, String>{'join': code},
      ).toString();
    }
    final apiUri = Uri.tryParse(_apiClient.baseUrl);
    if (apiUri != null &&
        (apiUri.scheme == 'http' || apiUri.scheme == 'https') &&
        apiUri.host.isNotEmpty) {
      return Uri(
        scheme: apiUri.scheme,
        host: apiUri.host,
        port: apiUri.hasPort ? apiUri.port : null,
        path: '/',
        queryParameters: <String, String>{'join': code},
      ).toString();
    }
    return code;
  }

  Future<bool> joinRoomByInviteCode(String rawCode) async {
    final code = AppStore.extractInviteCode(rawCode);
    if (code.isEmpty) {
      showToast('请输入群邀请码或邀请链接', isWarn: true);
      return false;
    }
    if (!liveSyncEnabled) {
      final match = rooms.values
          .where((r) => r.inviteCode.toUpperCase() == code.toUpperCase())
          .firstOrNull;
      if (match != null) {
        if (!match.members.contains(actorId)) {
          rooms[match.roomId] = match.copyWith(
            members: [...match.members, actorId],
          );
          _appendSystemNotice(
            match.roomId,
            '${currentUser.shortName} 通过邀请码加入了群聊',
          );
        }
        selectRoom(match.roomId);
        mobileInChat = true;
        showToast('已加入群聊「${match.name}」');
        return true;
      }
      showToast('未找到匹配的群邀请码', isWarn: true);
      return false;
    }

    try {
      final res = await _apiClient.joinRoomByCode(code);
      final roomMap = (res['room'] as Map<String, dynamic>?) ?? res;
      final rid = (roomMap['room_id'] as String?) ?? '';
      if (rid.isNotEmpty) {
        await _syncSingleRoom(rid);
        selectRoom(rid);
        mobileInChat = true;
        showToast('已加入群聊');
        return true;
      }
      return false;
    } catch (e) {
      showToast('加群失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> leaveRoom(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return false;
    if (r.isOwner(actorId) && !r.dissolved) {
      showToast('群主需先转让群主或解散群聊后才能退出', isWarn: true);
      return false;
    }

    if (liveSyncEnabled) {
      try {
        await _apiClient.leaveRoom(roomId);
      } catch (e) {
        showToast('退出群聊失败：$e', isWarn: true);
        return false;
      }
    }

    rooms.remove(roomId);
    drawerMode = DrawerMode.none;
    if (activeRoomId == roomId) {
      activeRoomId = visibleRooms.isNotEmpty ? visibleRooms.first.roomId : '';
    }
    showToast('已退出群聊「${r.name}」');
    _emit();
    return true;
  }

  Future<bool> dissolveRoom(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return false;
    if (!r.isOwner(actorId)) {
      showToast('仅群主可解散群聊', isWarn: true);
      return false;
    }
    if (r.dissolved) return true;

    if (liveSyncEnabled) {
      try {
        final res = await _apiClient.dissolveRoom(roomId);
        final roomMap = res['room'] as Map<String, dynamic>?;
        if (roomMap != null) {
          _applyRoomMap(roomId, roomMap);
        }
      } catch (e) {
        showToast('解散群聊失败：$e', isWarn: true);
        return false;
      }
    }

    rooms[roomId] = (rooms[roomId] ?? r).copyWith(dissolved: true);
    _appendSystemNotice(roomId, '群主已解散该群聊，历史消息仍可只读查看');
    showToast('群聊「${r.name}」已解散');
    _emit();
    return true;
  }

  // --- TE.3 Pin/Mute Preferences, Typing Indicator & Notifications ---

  Future<void> refreshRoomPreferences() async {
    if (!liveSyncEnabled) return;
    try {
      final prefs = await _apiClient.getRoomPreferences();
      roomPreferences
        ..clear()
        ..addAll(prefs);
      for (final entry in prefs.entries) {
        final r = rooms[entry.key];
        if (r != null) {
          rooms[entry.key] = r.copyWith(
            pinned: entry.value.pinned,
            muted: entry.value.muted,
          );
        }
      }
      _emit();
    } catch (_) {
      // Ignore if server doesn't expose preferences endpoint yet.
    }
  }

  Future<void> toggleRoomPinned(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return;
    final nextPinned = !r.pinned;
    rooms[roomId] = r.copyWith(pinned: nextPinned);
    roomPreferences[roomId] =
        (roomPreferences[roomId] ?? const RoomPreference())
            .copyWith(pinned: nextPinned);
    _emit();
    showToast(nextPinned ? '已置顶会话' : '已取消置顶');

    if (liveSyncEnabled) {
      try {
        await _apiClient.updateRoomPreferences(roomId, pinned: nextPinned);
      } catch (e) {
        showToast('同步置顶设置失败：$e', isWarn: true);
      }
    }
  }

  Future<void> toggleRoomMuted(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return;
    final nextMuted = !r.muted;
    rooms[roomId] = r.copyWith(muted: nextMuted);
    roomPreferences[roomId] =
        (roomPreferences[roomId] ?? const RoomPreference())
            .copyWith(muted: nextMuted);
    _emit();
    showToast(nextMuted ? '已开启消息免打扰' : '已关闭消息免打扰');

    if (liveSyncEnabled) {
      try {
        await _apiClient.updateRoomPreferences(roomId, muted: nextMuted);
      } catch (e) {
        showToast('同步免打扰设置失败：$e', isWarn: true);
      }
    }
  }

  Future<void> toggleDesktopNotifications() async {
    final next = !desktopNotificationsEnabled;
    if (next && isDesktopNotifySupported) {
      final perm = await requestNotificationPermission();
      if (perm == 'denied') {
        desktopNotificationsEnabled = false;
        showToast('浏览器已拒绝桌面通知权限，请在地址栏权限设置中允许', isWarn: true);
        _emit();
        return;
      }
    }
    desktopNotificationsEnabled = next;
    showToast(next ? '已开启桌面通知' : '已关闭桌面通知');
    _emit();
  }

  void toggleSoundChime() {
    soundChimeEnabled = !soundChimeEnabled;
    showToast(soundChimeEnabled ? '已开启新消息提示音' : '已关闭新消息提示音');
    _emit();
  }
}
