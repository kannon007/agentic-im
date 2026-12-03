part of 'app_store.dart';

extension AppStoreSocial on AppStore {
  Future<void> startHumanDm(String rawTargetId, {String? rawTargetName}) async {
    final targetId = rawTargetId.trim();
    if (targetId.isEmpty || targetId == actorId) {
      showToast('请选择或输入有效的对方 ID', isWarn: true);
      return;
    }
    final targetName =
        (rawTargetName != null && rawTargetName.trim().isNotEmpty)
            ? rawTargetName.trim()
            : (users[targetId]?.shortName ?? targetId);

    final existing = rooms.values
        .where(
          (r) =>
              r.type == RoomType.dmHuman &&
              r.members.contains(actorId) &&
              r.members.contains(targetId),
        )
        .firstOrNull;
    if (existing != null) {
      selectRoom(existing.roomId);
      return;
    }

    if (liveSyncEnabled) {
      try {
        final res = await _apiClient.createOrOpenDm(
          targetId: targetId,
          targetName: targetName,
          targetKind: 'human',
        );
        final roomMap = (res['room'] as Map<String, dynamic>?) ?? res;
        final rid = (roomMap['room_id'] as String?) ?? '';
        if (rid.isNotEmpty) {
          await _syncSingleRoom(rid);
          selectRoom(rid);
          return;
        }
      } catch (e) {
        if (e is OpenImApiException && e.statusCode == 403) {
          showToast(
            e.message.toLowerCase().contains('block')
                ? '无法发起私聊：对方已将你拉黑或已被你拉黑'
                : '发起私聊失败：${e.message}',
            isWarn: true,
          );
        } else {
          showToast('发起私聊失败：$e', isWarn: true);
        }
        return;
      }
    }

    final id = 'dm_${actorId}_$targetId';
    rooms[id] = RoomState(
      roomId: id,
      type: RoomType.dmHuman,
      ownerId: actorId,
      adminIds: [actorId],
      members: [actorId, targetId],
      name: targetName,
      avatarText: targetName.substring(0, 1),
      avatarClass: 'violet',
      timeLabel: '刚刚',
      lastActiveTs: DateTime.now().millisecondsSinceEpoch,
      lastSeq: 0,
      messages: const [],
    );
    users.putIfAbsent(
      targetId,
      () => UserProfile(
        id: targetId,
        name: targetName,
        shortName: targetName,
        avatarText: targetName.substring(0, 1),
        avatarClass: 'violet',
      ),
    );
    selectRoom(id);
  }


  // --- TE.1 Social, Friends & Blocklist ---

  Future<void> refreshFriends() async {
    if (!liveSyncEnabled) return;
    friendsLoading = true;
    _emit();
    try {
      final snap = await _apiClient.getFriends();
      friendsList = snap.friends;
      incomingFriendRequests = snap.incomingRequests;
      outgoingFriendRequests = snap.outgoingRequests;
      blockedUsers = snap.blocked;
      contactAliases.clear();
      for (final f in snap.friends) {
        if (f.alias != null && f.alias!.trim().isNotEmpty) {
          contactAliases[f.userId] = f.alias!.trim();
        }
        _mergeFriendUserProfile(f);
      }
      blockedUserIds
        ..clear()
        ..addAll(snap.blocked.map((b) => b.userId))
        ..addAll(snap.friends.where((f) => f.blocked).map((f) => f.userId));
    } catch (_) {
      // Ignore if server doesn't expose friends endpoint yet.
    } finally {
      friendsLoading = false;
      _emit();
    }
  }

  void _mergeFriendUserProfile(FriendEntry f) {
    final existing = users[f.userId];
    final name = f.displayName.isNotEmpty
        ? f.displayName
        : (f.username.isNotEmpty ? f.username : f.userId);
    users[f.userId] = UserProfile(
      id: f.userId,
      name: name,
      shortName: name,
      avatarText: f.avatarText.isNotEmpty
          ? f.avatarText
          : avatarInitialForName(name),
      avatarClass: existing?.avatarClass ?? avatarClassForActorId(f.userId),
      username: f.username.isNotEmpty ? f.username : existing?.username,
      avatarUrl: f.avatarUrl ?? existing?.avatarUrl,
      bio: f.bio ?? existing?.bio,
    );
  }

  Future<void> searchUsers(String rawQuery) async {
    final q = rawQuery.trim();
    if (q.isEmpty) {
      userSearchResults = <UserSearchEntry>[];
      searchingUsers = false;
      _emit();
      return;
    }
    searchingUsers = true;
    _emit();

    if (!liveSyncEnabled) {
      final qLower = q.toLowerCase();
      final friendMap = {for (final f in friendsList) f.userId: f};
      userSearchResults = users.values
          .where((u) => u.id != actorId)
          .where(
            (u) =>
                u.id.toLowerCase().contains(qLower) ||
                u.name.toLowerCase().contains(qLower) ||
                (u.username?.toLowerCase().contains(qLower) ?? false),
          )
          .map((u) {
            final friend = friendMap[u.id];
            final outReq = outgoingFriendRequests
                .where((r) => r.toUserId == u.id)
                .firstOrNull;
            final inReq = incomingFriendRequests
                .where((r) => r.fromUserId == u.id)
                .firstOrNull;
            return UserSearchEntry(
              userId: u.id,
              username: u.username ?? u.id,
              displayName: u.name,
              avatarText: u.avatarText,
              avatarUrl: u.avatarUrl,
              bio: u.bio,
              isFriend: friend != null,
              alias: contactAliases[u.id] ?? friend?.alias,
              blocked: blockedUserIds.contains(u.id),
              pendingRequestId: outReq?.requestId ?? inReq?.requestId,
              pendingDirection: outReq != null
                  ? 'outgoing'
                  : (inReq != null ? 'incoming' : null),
            );
          })
          .toList();
      searchingUsers = false;
      _emit();
      return;
    }

    try {
      userSearchResults = await _apiClient.searchUsers(q);
    } catch (e) {
      showToast('搜索用户失败：$e', isWarn: true);
    } finally {
      searchingUsers = false;
      _emit();
    }
  }

  Future<bool> sendFriendRequest(
    String targetUserId, {
    String message = '',
  }) async {
    final tid = targetUserId.trim();
    if (tid.isEmpty || tid == actorId) return false;
    if (!liveSyncEnabled) {
      final target = users[tid];
      if (!outgoingFriendRequests.any((r) => r.toUserId == tid)) {
        outgoingFriendRequests = [
          ...outgoingFriendRequests,
          FriendRequestEntry(
            requestId: 'req_${DateTime.now().millisecondsSinceEpoch % 10000}',
            fromUserId: actorId,
            toUserId: tid,
            toDisplayName: target?.name ?? tid,
            avatarText: target?.avatarText ?? '?',
            message: message,
          ),
        ];
      }
      showToast('已发送好友申请');
      _emit();
      return true;
    }

    try {
      await _apiClient.sendFriendRequest(tid, message: message);
      showToast('已发送好友申请');
      await refreshFriends();
      return true;
    } catch (e) {
      showToast('发送好友申请失败：$e', isWarn: true);
      return false;
    }
  }

  Future<void> acceptFriendRequest(String requestId) async {
    if (!liveSyncEnabled) {
      final req = incomingFriendRequests
          .where((r) => r.requestId == requestId)
          .firstOrNull;
      if (req == null) return;
      incomingFriendRequests = incomingFriendRequests
          .where((r) => r.requestId != requestId)
          .toList();
      if (!friendsList.any((f) => f.userId == req.fromUserId)) {
        final name = req.fromDisplayName.isNotEmpty
            ? req.fromDisplayName
            : req.fromUserId;
        friendsList = [
          ...friendsList,
          FriendEntry(
            userId: req.fromUserId,
            username: req.fromUsername,
            displayName: name,
            avatarText: req.avatarText,
          ),
        ];
        users.putIfAbsent(
          req.fromUserId,
          () => UserProfile(
            id: req.fromUserId,
            name: name,
            shortName: name,
            avatarText: req.avatarText,
            avatarClass: 'violet',
            username: req.fromUsername,
          ),
        );
      }
      showToast('已同意好友申请');
      _emit();
      return;
    }

    try {
      final res = await _apiClient.acceptFriendRequest(requestId);
      final roomMap = res['room'] as Map<String, dynamic>?;
      final rid = (roomMap?['room_id'] as String?) ?? '';
      if (rid.isNotEmpty) {
        await _syncSingleRoom(rid);
      }
      await refreshFriends();
      showToast('已同意好友申请');
    } catch (e) {
      showToast('同意好友申请失败：$e', isWarn: true);
    }
  }

  Future<void> rejectFriendRequest(String requestId) async {
    if (!liveSyncEnabled) {
      incomingFriendRequests = incomingFriendRequests
          .where((r) => r.requestId != requestId)
          .toList();
      showToast('已拒绝好友申请');
      _emit();
      return;
    }
    try {
      await _apiClient.rejectFriendRequest(requestId);
      await refreshFriends();
      showToast('已拒绝好友申请');
    } catch (e) {
      showToast('拒绝好友申请失败：$e', isWarn: true);
    }
  }

  Future<bool> setFriendAlias(String userId, String rawAlias) async {
    final alias = rawAlias.trim();
    if (alias.isEmpty) {
      contactAliases.remove(userId);
    } else {
      contactAliases[userId] = alias;
    }
    friendsList = friendsList
        .map((f) => f.userId == userId ? f.copyWith(alias: alias) : f)
        .toList();
    _emit();

    if (!liveSyncEnabled) {
      showToast(alias.isEmpty ? '已清除备注名' : '已更新备注名为「$alias」');
      return true;
    }

    try {
      await _apiClient.updateFriend(userId, alias: alias);
      await refreshFriends();
      showToast(alias.isEmpty ? '已清除备注名' : '已更新备注名为「$alias」');
      return true;
    } catch (e) {
      showToast('更新备注失败：$e', isWarn: true);
      await refreshFriends();
      return false;
    }
  }

  Future<bool> setUserBlocked(String userId, bool blocked) async {
    if (blocked) {
      blockedUserIds.add(userId);
      final friend =
          friendsList.where((f) => f.userId == userId).firstOrNull;
      if (friend != null && !blockedUsers.any((b) => b.userId == userId)) {
        blockedUsers = [...blockedUsers, friend.copyWith(blocked: true)];
      } else if (friend == null &&
          !blockedUsers.any((b) => b.userId == userId)) {
        final u = users[userId];
        blockedUsers = [
          ...blockedUsers,
          FriendEntry(
            userId: userId,
            username: u?.username ?? userId,
            displayName: u?.name ?? userId,
            avatarText: u?.avatarText ?? '?',
            blocked: true,
          ),
        ];
      }
      friendsList = friendsList
          .map((f) => f.userId == userId ? f.copyWith(blocked: true) : f)
          .toList();
    } else {
      blockedUserIds.remove(userId);
      blockedUsers = blockedUsers.where((b) => b.userId != userId).toList();
      friendsList = friendsList
          .map((f) => f.userId == userId ? f.copyWith(blocked: false) : f)
          .toList();
    }
    _emit();

    if (!liveSyncEnabled) {
      showToast(blocked ? '已拉黑该用户' : '已取消拉黑');
      return true;
    }

    try {
      await _apiClient.updateFriend(userId, blocked: blocked);
      await refreshFriends();
      showToast(blocked ? '已拉黑该用户' : '已取消拉黑');
      return true;
    } catch (e) {
      showToast('操作失败：$e', isWarn: true);
      await refreshFriends();
      return false;
    }
  }

  Future<bool> removeFriend(String userId) async {
    friendsList = friendsList.where((f) => f.userId != userId).toList();
    contactAliases.remove(userId);
    _emit();

    if (!liveSyncEnabled) {
      showToast('已删除好友');
      return true;
    }

    try {
      await _apiClient.removeFriend(userId);
      await refreshFriends();
      showToast('已删除好友');
      return true;
    } catch (e) {
      showToast('删除好友失败：$e', isWarn: true);
      await refreshFriends();
      return false;
    }
  }
}
