part of 'app_store.dart';

extension AppStoreAuth on AppStore {
  // --- Auth, Session Persistence & Profile Lifecycle ---

  void clearAuthError() {
    if (authError != null) {
      authError = null;
      _emit();
    }
  }

  /// Normalizes and updates the target server URL before authentication.
  /// Returns a validation error message if invalid, or `null` on success.
  String? updateServerUrl(String rawUrl) {
    final trimmed = rawUrl.trim();
    if (trimmed.isEmpty) {
      return '请输入服务器地址';
    }
    final normalized = trimmed.replaceAll(RegExp(r'/+$'), '');
    if (!isSafeExternalHttpUrl(normalized)) {
      return '服务器地址须以 http:// 或 https:// 开头';
    }
    if (_apiClient.baseUrl != normalized) {
      _apiClient.baseUrl = normalized;
      _emit();
    }
    return null;
  }

  String _friendlyAuthError(Object err) {
    if (err is OpenImApiException) {
      return err.message;
    }
    return err.toString();
  }

  void _persistSession(UserProfile profile) {
    final tok = _apiClient.bearerToken ?? '';
    final rt = refreshToken ?? _apiClient.refreshToken ?? '';
    if (tok.isEmpty && rt.isEmpty) return;
    _sessionStorage.save(
      StoredSession(
        token: tok,
        refreshToken: rt,
        userId: profile.id.isNotEmpty ? profile.id : actorId,
        serverUrl: _apiClient.baseUrl,
        username: profile.username ?? myUsername ?? '',
        displayName: profile.name,
      ),
    );
  }

  void _handleTokenRefreshed(AuthSessionResult refreshed) {
    if (refreshed.refreshToken.isNotEmpty) {
      refreshToken = refreshed.refreshToken;
    }
    final existing = users[actorId];
    final merged = refreshed.user.id.isNotEmpty
        ? refreshed.user
        : (existing ?? currentUser);
    if (merged.id.isNotEmpty) {
      users[merged.id] = merged;
    }
    _persistSession(merged);
  }

  Future<void> _completeAuthSession(AuthSessionResult session) async {
    final resolvedUser = session.user.id.isNotEmpty
        ? session.user
        : UserProfile(
            id: actorId,
            name: session.user.name,
            shortName: session.user.shortName,
            avatarText: session.user.avatarText,
            avatarClass: session.user.avatarClass,
            username: session.user.username,
            avatarUrl: session.user.avatarUrl,
            bio: session.user.bio,
          );
    if (resolvedUser.id.isNotEmpty) {
      actorId = resolvedUser.id;
    }
    refreshToken = session.refreshToken.isNotEmpty
        ? session.refreshToken
        : _apiClient.refreshToken;
    myUsername = resolvedUser.username;
    myBio = resolvedUser.bio;
    users[actorId] = resolvedUser;
    _persistSession(resolvedUser);
    isAuthenticated = true;
    await _hydrateLiveWorkspace();
  }

  /// Stores a pending room invite code (or invite link) parsed from `?join=...`.
  void setPendingRoomInviteCode(String? raw) {
    final code = AppStore.extractInviteCode(raw ?? '');
    pendingRoomInviteCode = code.isEmpty ? null : code;
  }

  Future<void> _consumePendingRoomInviteIfReady() async {
    final code = pendingRoomInviteCode?.trim() ?? '';
    if (!isAuthenticated || code.isEmpty) return;
    pendingRoomInviteCode = null;
    replaceBrowserUrlCleanJoinParam();
    await joinRoomByInviteCode(code);
  }

  Future<void> bootstrapLiveSession({String? devUserId}) async {
    if (!liveSyncEnabled) return;
    final trimmedDev = devUserId?.trim() ?? '';
    if (trimmedDev.isNotEmpty) {
      await connectDevLive(userId: trimmedDev);
      return;
    }

    final saved = _sessionStorage.load();
    if (saved == null ||
        (saved.token.isEmpty && saved.refreshToken.isEmpty) ||
        (saved.serverUrl.isNotEmpty && saved.serverUrl != _apiClient.baseUrl)) {
      isAuthenticated = false;
      authBusy = false;
      _emit();
      return;
    }

    authBusy = true;
    authError = null;
    _emit();

    _apiClient.bearerToken = saved.token.isNotEmpty ? saved.token : null;
    _apiClient.refreshToken =
        saved.refreshToken.isNotEmpty ? saved.refreshToken : null;
    refreshToken = _apiClient.refreshToken;

    try {
      if ((_apiClient.bearerToken == null || _apiClient.bearerToken!.isEmpty) &&
          saved.refreshToken.isNotEmpty) {
        await _apiClient.refreshSession(saved.refreshToken);
      }
      final rawProfile = await _apiClient.getMyProfile();
      final profile = rawProfile.id.isNotEmpty
          ? rawProfile
          : rawProfile.copyWith(
              username: rawProfile.username ?? saved.username,
            );
      actorId = profile.id.isNotEmpty
          ? profile.id
          : (saved.userId.isNotEmpty ? saved.userId : actorId);
      myUsername = profile.username ??
          (saved.username.isNotEmpty ? saved.username : null);
      myBio = profile.bio;
      users[actorId] = profile.id.isNotEmpty
          ? profile
          : UserProfile(
              id: actorId,
              name: profile.name,
              shortName: profile.shortName,
              avatarText: profile.avatarText,
              avatarClass: profile.avatarClass,
              username: myUsername,
              avatarUrl: profile.avatarUrl,
              bio: profile.bio,
            );
      _persistSession(users[actorId]!);
      isAuthenticated = true;
      await _hydrateLiveWorkspace();
    } catch (_) {
      _sessionStorage.clear();
      _apiClient.bearerToken = null;
      _apiClient.refreshToken = null;
      refreshToken = null;
      isAuthenticated = false;
    } finally {
      authBusy = false;
      _emit();
    }
  }

  Future<bool> registerAccount({
    required String username,
    required String passcode,
    String? displayName,
    String? inviteCode,
  }) async {
    if (!liveSyncEnabled) return false;
    authBusy = true;
    authError = null;
    _emit();
    try {
      final session = await _apiClient.register(
        username: username.trim(),
        passcode: passcode,
        displayName: displayName?.trim(),
        inviteCode: inviteCode?.trim(),
      );
      await _completeAuthSession(session);
      return true;
    } catch (e) {
      authError = _friendlyAuthError(e);
      isAuthenticated = false;
      return false;
    } finally {
      authBusy = false;
      _emit();
    }
  }

  Future<bool> loginAccount({
    required String username,
    required String passcode,
  }) async {
    if (!liveSyncEnabled) return false;
    authBusy = true;
    authError = null;
    _emit();
    try {
      final session = await _apiClient.login(
        username: username.trim(),
        passcode: passcode,
      );
      await _completeAuthSession(session);
      return true;
    } catch (e) {
      authError = _friendlyAuthError(e);
      isAuthenticated = false;
      return false;
    } finally {
      authBusy = false;
      _emit();
    }
  }

  static ({String username, String passcode, String displayName})
      _generateRandomCredentials() {
    final rng = Random.secure();
    const lower = 'abcdefghijkmnpqrstuvwxyz23456789';
    const upper = 'ABCDEFGHJKLMNPQRSTUVWXYZ';
    const digits = '23456789';
    const allChars = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789';

    String pick(String alphabet, int count) {
      final buf = StringBuffer();
      for (var i = 0; i < count; i++) {
        buf.write(alphabet[rng.nextInt(alphabet.length)]);
      }
      return buf.toString();
    }

    final suffix = pick(lower, 8);
    final username = 'u_$suffix';
    final displayName = '成员_${suffix.substring(0, 4).toUpperCase()}';

    final pwChars = <String>[
      upper[rng.nextInt(upper.length)],
      lower[rng.nextInt(lower.length)],
      digits[rng.nextInt(digits.length)],
      ...List<String>.generate(
        9,
        (_) => allChars[rng.nextInt(allChars.length)],
      ),
    ];
    for (var i = pwChars.length - 1; i > 0; i--) {
      final j = rng.nextInt(i + 1);
      final tmp = pwChars[i];
      pwChars[i] = pwChars[j];
      pwChars[j] = tmp;
    }
    return (
      username: username,
      passcode: pwChars.join(),
      displayName: displayName,
    );
  }

  /// Registers a random account and binds its persistent session to this browser.
  Future<bool> quickRegisterBrowserAccount({String? inviteCode}) async {
    if (!liveSyncEnabled) return false;
    authBusy = true;
    authError = null;
    _emit();
    try {
      for (var attempt = 0; attempt < 3; attempt++) {
        final creds = _generateRandomCredentials();
        try {
          final session = await _apiClient.register(
            username: creds.username,
            passcode: creds.passcode,
            displayName: creds.displayName,
            inviteCode: inviteCode?.trim(),
          );
          await _completeAuthSession(session);
          pendingQuickCredentials = QuickRegisteredCredentials(
            username: creds.username,
            passcode: creds.passcode,
            displayName: creds.displayName,
          );
          showToast('已自动注册并绑定当前浏览器');
          return true;
        } on OpenImApiException catch (e) {
          if (e.statusCode == 409 && attempt < 2) {
            continue;
          }
          rethrow;
        }
      }
      return false;
    } catch (e) {
      authError = _friendlyAuthError(e);
      isAuthenticated = false;
      return false;
    } finally {
      authBusy = false;
      _emit();
    }
  }

  void dismissQuickCredentials() {
    if (pendingQuickCredentials == null) return;
    pendingQuickCredentials = null;
    _emit();
  }

  Future<void> logoutAccount() async {
    final rt = refreshToken ?? _apiClient.refreshToken;
    try {
      await _apiClient.logout(rt);
    } catch (_) {
      // Clear local session regardless of server network errors.
    }
    await _wsClient?.dispose();
    _wsClient = null;
    _sessionStorage.clear();
    _apiClient.bearerToken = null;
    _apiClient.refreshToken = null;
    refreshToken = null;
    myBio = null;
    myUsername = null;
    authError = null;
    authBusy = false;
    pendingQuickCredentials = null;
    drawerMode = DrawerMode.none;
    activeAppId = null;
    replyToSeq = null;
    rooms.clear();
    bots.clear();
    delegations.clear();
    activeStreams.clear();
    for (final t in _streamTimers.values) {
      t.cancel();
    }
    _streamTimers.clear();
    draftsByRoom.clear();
    _dismissedDraftRooms.clear();
    _roomSummaries.clear();
    _seenClientMsgIds.clear();
    _lastPts = 0;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    messageSearchResults = <MessageSearchResult>[];
    searchingMessages = false;
    composerDraftsByRoom.clear();
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    friendsList = <FriendEntry>[];
    incomingFriendRequests = <FriendRequestEntry>[];
    outgoingFriendRequests = <FriendRequestEntry>[];
    blockedUsers = <FriendEntry>[];
    userSearchResults = <UserSearchEntry>[];
    contactAliases.clear();
    blockedUserIds.clear();
    roomPreferences.clear();
    typingByRoom.clear();
    for (final t in _typingExpiryTimers.values) {
      t.cancel();
    }
    _typingExpiryTimers.clear();
    _lastTypingSentAt = null;
    _lastTypingRoomId = null;
    _wasTypingSent = false;
    _searchDebounceTimer?.cancel();
    _draftNotifyTimer?.cancel();
    for (final t in _pendingA2UIActionTimers.values) {
      t.cancel();
    }
    _pendingA2UIActionTimers.clear();
    pendingA2UIActionKeys.clear();
    _pendingA2UIActionEpochs.clear();
    isAuthenticated = false;
    _emit();
  }

  Future<bool> updateMyProfile({
    String? displayName,
    String? avatarUrl,
    String? bio,
  }) async {
    final previous = users[actorId];
    final previousBio = myBio;
    final trimmedName = displayName?.trim();
    final base = currentUser;
    final nextName = (trimmedName != null && trimmedName.isNotEmpty)
        ? trimmedName
        : base.name;
    final optimistic = base.copyWith(
      name: nextName,
      shortName: nextName,
      avatarText: nextName.isNotEmpty ? nextName.substring(0, 1) : base.avatarText,
      avatarUrl: avatarUrl?.trim() ?? base.avatarUrl,
      bio: bio?.trim() ?? base.bio,
    );
    users[actorId] = optimistic;
    myBio = optimistic.bio;
    _emit();

    if (!liveSyncEnabled) {
      showToast('个人资料已更新');
      return true;
    }

    try {
      final resUser = await _apiClient.updateMyProfile(
        displayName: trimmedName,
        avatarUrl: avatarUrl?.trim(),
        bio: bio?.trim(),
      );
      final resolved = resUser.id.isNotEmpty
          ? resUser
          : optimistic.copyWith(
              username: resUser.username ?? myUsername,
              avatarUrl: resUser.avatarUrl ?? optimistic.avatarUrl,
              bio: resUser.bio ?? optimistic.bio,
            );
      users[actorId] = resolved;
      myBio = resolved.bio;
      if (resolved.username != null && resolved.username!.isNotEmpty) {
        myUsername = resolved.username;
      }
      _persistSession(resolved);
      showToast('个人资料已更新');
      _emit();
      return true;
    } catch (e) {
      if (previous != null) {
        users[actorId] = previous;
      }
      myBio = previousBio;
      _emit();
      showToast('更新资料失败：${_friendlyAuthError(e)}', isWarn: true);
      return false;
    }
  }

  Future<bool> changePassword({
    required String currentPassword,
    required String newPassword,
  }) async {
    if (!liveSyncEnabled) {
      showToast('密码已更新（预览模式）');
      return true;
    }
    try {
      await _apiClient.changePassword(
        currentPassword: currentPassword,
        newPassword: newPassword,
      );
      showToast('密码已修改');
      return true;
    } catch (e) {
      showToast('修改密码失败：${_friendlyAuthError(e)}', isWarn: true);
      return false;
    }
  }

  // --- Server Sync & WebSocket Frame Ingestion ---

  Future<void> _hydrateLiveWorkspace() async {
    if (!delegations.containsKey(actorId)) {
      delegations[actorId] = DelegationConfig(
        userId: actorId,
        enabled: false,
        agentLabel: 'assistant-primary',
        delegationKey: '',
        readMessages: true,
        draftReply: false,
        replyAllowlist: false,
        allowedRooms: const {},
      );
    }
    try {
      final rawUsers = await _apiClient.listUsers();
      for (final u in rawUsers) {
        final id = (u['id'] as String?) ?? '';
        final kind = (u['kind'] as String?) ?? 'human';
        final name = (u['name'] as String?) ?? id;
        if (id.isNotEmpty && kind != 'bot') {
          final existing = users[id];
          users[id] = UserProfile(
            id: id,
            name: existing?.name ?? name,
            shortName: existing?.shortName ?? name,
            avatarText: (existing != null && existing.avatarText.trim().isNotEmpty)
                ? existing.avatarText
                : avatarInitialForName(name),
            avatarClass: existing?.avatarClass ?? avatarClassForActorId(id),
            username: existing?.username ?? (u['username'] as String?),
            avatarUrl: existing?.avatarUrl ?? (u['avatar_url'] as String?),
            bio: existing?.bio ?? (u['bio'] as String?),
          );
        }
      }
    } catch (e) {
      debugPrint('[AppStore] listUsers failed: $e');
    }
    try {
      final serverBots = await _apiClient.listBots();
      if (serverBots.isNotEmpty) {
        _mergeServerBots(serverBots);
      }
    } catch (e) {
      debugPrint('[AppStore] listBots failed: $e');
    }
    try {
      final delRes = await _apiClient.getDelegation();
      final list = (delRes['delegations'] as List<dynamic>?) ?? const [];
      if (list.isNotEmpty && list.first is Map<String, dynamic>) {
        final d = list.first as Map<String, dynamic>;
        final scopes = ((d['scopes'] as List<dynamic>?) ?? const [])
            .map((e) => e.toString())
            .toSet();
        final allowedList =
            ((d['allowed_room_ids'] as List<dynamic>?) ?? const [])
                .map((e) => e.toString());
        final allowedMap = <String, bool>{
          for (final rid in allowedList) rid: true,
        };
        delegations[actorId] = DelegationConfig(
          userId: actorId,
          enabled: (d['enabled'] as bool?) ?? false,
          agentLabel: (d['agent_id'] as String?) ?? 'assistant-primary',
          delegationKey: currentDelegation.delegationKey,
          readMessages: scopes.contains('read:messages'),
          draftReply: scopes.contains('draft:reply'),
          replyAllowlist: scopes.contains('reply:allowlist'),
          allowedRooms: allowedMap,
        );
      }
    } catch (e) {
      debugPrint('[AppStore] getDelegation failed: $e');
    }
    await refreshFriends();
    await refreshRoomPreferences();
    await syncFromServer();
    await _consumePendingRoomInviteIfReady();
    if (!rooms.containsKey(activeRoomId) && rooms.isNotEmpty) {
      activeRoomId = rooms.keys.first;
    }
    _emit();
    unawaited(_ensureWsConnected());
  }


  Future<void> connectDevLive({required String userId}) async {
    if (!liveSyncEnabled) return;
    actorId = userId;
    try {
      await _apiClient.devLogin(userId);
      isAuthenticated = true;
      await _hydrateLiveWorkspace();
    } catch (e) {
      showToast('连接服务端失败：$e', isWarn: true);
    }
  }
}
