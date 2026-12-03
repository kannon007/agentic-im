part of 'open_im_client.dart';

extension OpenImApiSocialEndpoints on OpenImApiClient {
  Future<List<Map<String, dynamic>>> listUsers() async {
    final res = await _request(
      'GET',
      '/v1/users',
      query: {'workspace_id': workspaceId},
    );
    final raw = (res['users'] as List<dynamic>?) ?? const [];
    return raw.whereType<Map<String, dynamic>>().toList();
  }

  Future<Map<String, dynamic>> createOrOpenDm({
    required String targetId,
    String? targetName,
    String targetKind = 'human',
  }) async {
    return _request(
      'POST',
      '/v1/dm',
      body: {
        'workspace_id': workspaceId,
        'target_id': targetId,
        if (targetName != null && targetName.isNotEmpty)
          'target_name': targetName,
        'target_kind': targetKind,
      },
    );
  }

  // --- TE.1 Social & Friends APIs ---

  Future<List<UserSearchEntry>> searchUsers(
    String query, {
    int limit = 20,
  }) async {
    final res = await _request(
      'GET',
      '/v1/users/search',
      query: {
        'q': query,
        'limit': '$limit',
        'workspace_id': workspaceId,
      },
    );
    final raw = (res['users'] as List<dynamic>?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(UserSearchEntry.fromJson)
        .toList();
  }

  Future<FriendsSnapshot> getFriends() async {
    final res = await _request('GET', '/v1/friends');
    return FriendsSnapshot.fromJson(res);
  }

  Future<FriendRequestEntry> sendFriendRequest(
    String targetUserId, {
    String message = '',
  }) async {
    final res = await _request(
      'POST',
      '/v1/friends/requests',
      body: {
        'target_user_id': targetUserId,
        'message': message,
      },
    );
    final raw = (res['request'] as Map<String, dynamic>?) ?? res;
    return FriendRequestEntry.fromJson(raw);
  }

  Future<Map<String, dynamic>> acceptFriendRequest(String requestId) async {
    return _request('POST', '/v1/friends/requests/$requestId/accept');
  }

  Future<void> rejectFriendRequest(String requestId) async {
    await _request('POST', '/v1/friends/requests/$requestId/reject');
  }

  Future<Map<String, dynamic>> updateFriend(
    String userId, {
    String? alias,
    bool? blocked,
  }) async {
    return _request(
      'PATCH',
      '/v1/friends/$userId',
      body: {
        'alias': ?alias,
        'blocked': ?blocked,
      },
    );
  }

  Future<void> removeFriend(String userId) async {
    await _request('DELETE', '/v1/friends/$userId');
  }

  // --- TE.2 Group Lifecycle Governance APIs ---

  Future<Map<String, dynamic>> addRoomMembers(
    String roomId,
    List<String> userIds,
  ) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/members',
      body: {
        'workspace_id': workspaceId,
        'user_ids': userIds,
      },
    );
  }

  Future<Map<String, dynamic>> removeRoomMember(
    String roomId,
    String memberId,
  ) async {
    return _request(
      'DELETE',
      '/v1/rooms/$roomId/members/$memberId',
      query: {'workspace_id': workspaceId},
    );
  }

  Future<Map<String, dynamic>> leaveRoom(String roomId) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/leave',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<Map<String, dynamic>> dissolveRoom(String roomId) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/dissolve',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<Map<String, dynamic>> updateRoomProfile(
    String roomId, {
    String? name,
    String? subtitle,
    String? avatarText,
    String? avatarUrl,
    String? announcement,
  }) async {
    return _request(
      'PATCH',
      '/v1/rooms/$roomId/profile',
      body: {
        'workspace_id': workspaceId,
        'name': ?name,
        'subtitle': ?subtitle,
        'avatar_text': ?avatarText,
        'avatar_url': ?avatarUrl,
        'announcement': ?announcement,
      },
    );
  }

  Future<Map<String, dynamic>> updateRoomMemberRole(
    String roomId,
    String memberId,
    String role,
  ) async {
    return _request(
      'PATCH',
      '/v1/rooms/$roomId/members/$memberId/role',
      body: {
        'workspace_id': workspaceId,
        'role': role,
      },
    );
  }

  Future<Map<String, dynamic>> transferRoomOwner(
    String roomId,
    String targetUserId,
  ) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/transfer-owner',
      body: {
        'workspace_id': workspaceId,
        'target_user_id': targetUserId,
      },
    );
  }

  Future<Map<String, dynamic>> generateRoomInviteCode(String roomId) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/invite-code',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<Map<String, dynamic>> joinRoomByCode(String inviteCode) async {
    return _request(
      'POST',
      '/v1/rooms/join-by-code',
      body: {
        'workspace_id': workspaceId,
        'invite_code': inviteCode,
      },
    );
  }

  // --- TE.3 Room Preferences APIs ---

  Future<Map<String, RoomPreference>> getRoomPreferences() async {
    final res = await _request('GET', '/v1/preferences/rooms');
    final raw = (res['preferences'] as Map<String, dynamic>?) ?? const {};
    final prefs = <String, RoomPreference>{};
    for (final entry in raw.entries) {
      if (entry.value is Map<String, dynamic>) {
        prefs[entry.key] = RoomPreference.fromJson(
          entry.value as Map<String, dynamic>,
        );
      }
    }
    return prefs;
  }

  Future<void> updateRoomPreferences(
    String roomId, {
    bool? pinned,
    bool? muted,
  }) async {
    await _request(
      'PATCH',
      '/v1/rooms/$roomId/preferences',
      body: {
        'pinned': ?pinned,
        'muted': ?muted,
      },
    );
  }
}
