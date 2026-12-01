import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import '../models/im_models.dart';
import 'ws_transport.dart';

class OpenImApiException implements Exception {
  const OpenImApiException(this.statusCode, this.message);

  final int statusCode;
  final String message;

  @override
  String toString() => 'OpenImApiException($statusCode): $message';
}

/// Generates unique client-side idempotency keys (`client_msg_id`).
class ClientMsgIdGenerator {
  ClientMsgIdGenerator({Random? random}) : _random = random ?? Random();

  final Random _random;
  int _counter = 0;

  String next({DateTime? now}) {
    _counter += 1;
    final ts = (now ?? DateTime.now()).millisecondsSinceEpoch.toRadixString(36);
    final seq = _counter.toRadixString(36).padLeft(3, '0');
    final suffix = _random.nextInt(0xFFFFFF).toRadixString(16).padLeft(6, '0');
    return 'cm_${ts}_${seq}_$suffix';
  }
}

/// Validates external URLs for `external_web` mounts and Markdown chips.
/// Rejects `javascript:`, `data:`, `file:`, and non-http(s) schemes.
bool isSafeExternalHttpUrl(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return false;
  final lower = trimmed.toLowerCase();
  if (lower.startsWith('javascript:') ||
      lower.startsWith('data:') ||
      lower.startsWith('file:')) {
    return false;
  }
  final uri = Uri.tryParse(trimmed);
  if (uri == null) return false;
  return (uri.scheme == 'https' || uri.scheme == 'http') && uri.host.isNotEmpty;
}

/// Real HTTP REST client for `open-im-server` v1 endpoints.
class OpenImApiClient {
  OpenImApiClient({
    this.baseUrl = defaultDevBaseUrl,
    this.workspaceId = 'ws_default',
    this.bearerToken,
    this.refreshToken,
    this.onTokenRefreshed,
    http.Client? httpClient,
    ClientMsgIdGenerator? idGenerator,
  }) : _http = httpClient ?? http.Client(),
       _idGen = idGenerator ?? ClientMsgIdGenerator();

  static const String defaultDevBaseUrl = 'http://127.0.0.1:8090';

  final String baseUrl;
  final String workspaceId;
  final http.Client _http;
  final ClientMsgIdGenerator _idGen;
  String? bearerToken;
  String? refreshToken;
  FutureOr<void> Function(AuthSessionResult refreshed)? onTokenRefreshed;
  Completer<bool>? _refreshInFlight;

  Uri _uri(String path, [Map<String, String>? query]) {
    final normalizedBase =
        baseUrl.endsWith('/') ? baseUrl.substring(0, baseUrl.length - 1) : baseUrl;
    final normalizedPath = path.startsWith('/') ? path : '/$path';
    final base = Uri.parse('$normalizedBase$normalizedPath');
    if (query == null || query.isEmpty) return base;
    return base.replace(queryParameters: query);
  }

  Map<String, String> _headers() {
    final headers = <String, String>{
      'Content-Type': 'application/json; charset=utf-8',
      'Accept': 'application/json',
    };
    final tok = bearerToken;
    if (tok != null && tok.isNotEmpty) {
      headers['Authorization'] = 'Bearer $tok';
    }
    return headers;
  }

  Future<bool> _tryRefreshOnce() async {
    final existing = _refreshInFlight;
    if (existing != null) {
      return existing.future;
    }
    final rt = refreshToken;
    if (rt == null || rt.isEmpty) {
      return false;
    }
    final completer = Completer<bool>();
    _refreshInFlight = completer;
    try {
      final refreshed = await refreshSession(rt);
      final ok = refreshed.token.isNotEmpty;
      completer.complete(ok);
      return ok;
    } catch (_) {
      completer.complete(false);
      return false;
    } finally {
      if (identical(_refreshInFlight, completer)) {
        _refreshInFlight = null;
      }
    }
  }

  Future<http.Response> _sendWithRefresh(
    Future<http.Response> Function() send, {
    required bool allowRefresh,
  }) async {
    var res = await send();
    if (res.statusCode == 401 &&
        allowRefresh &&
        refreshToken != null &&
        refreshToken!.isNotEmpty) {
      final refreshed = await _tryRefreshOnce();
      if (refreshed) {
        res = await send();
      }
    }
    return res;
  }

  Future<Map<String, dynamic>> _request(
    String method,
    String path, {
    Map<String, String>? query,
    Map<String, dynamic>? body,
    bool allowRefresh = true,
  }) async {
    final uri = _uri(path, query);
    final encoded = body != null ? jsonEncode(body) : null;
    final res = await _sendWithRefresh(
      () {
        switch (method) {
          case 'GET':
            return _http.get(uri, headers: _headers());
          case 'POST':
            return _http.post(uri, headers: _headers(), body: encoded);
          case 'PUT':
            return _http.put(uri, headers: _headers(), body: encoded);
          case 'PATCH':
            return _http.patch(uri, headers: _headers(), body: encoded);
          case 'DELETE':
            return _http.delete(uri, headers: _headers(), body: encoded);
          default:
            throw ArgumentError('Unsupported HTTP method: $method');
        }
      },
      allowRefresh: allowRefresh,
    );
    final rawText = res.bodyBytes.isNotEmpty ? utf8.decode(res.bodyBytes) : '';
    Map<String, dynamic> map = <String, dynamic>{};
    if (rawText.isNotEmpty) {
      try {
        final decoded = jsonDecode(rawText);
        if (decoded is Map<String, dynamic>) {
          map = decoded;
        } else {
          map = <String, dynamic>{'data': decoded};
        }
      } catch (_) {
        map = <String, dynamic>{'error': rawText};
      }
    }
    if (res.statusCode < 200 || res.statusCode >= 300) {
      final errMsg = (map['error'] as String?) ?? 'HTTP ${res.statusCode}';
      throw OpenImApiException(res.statusCode, errMsg);
    }
    return map;
  }

  Future<String> devLogin(String userId) async {
    final res = await _request(
      'POST',
      '/v1/auth/dev-token',
      body: {'user_id': userId},
      allowRefresh: false,
    );
    final token = (res['token'] as String?) ?? '';
    if (token.isNotEmpty) {
      bearerToken = token;
    }
    return token;
  }

  AuthSessionResult _applyAuthResult(Map<String, dynamic> res) {
    final session = AuthSessionResult.fromJson(res);
    if (session.token.isNotEmpty) {
      bearerToken = session.token;
    }
    if (session.refreshToken.isNotEmpty) {
      refreshToken = session.refreshToken;
    }
    return session;
  }

  Future<AuthSessionResult> register({
    required String username,
    required String passcode,
    String? displayName,
    String? inviteCode,
  }) async {
    final res = await _request(
      'POST',
      '/v1/auth/register',
      body: {
        'username': username,
        'password': passcode,
        if (displayName != null && displayName.isNotEmpty)
          'display_name': displayName,
        if (inviteCode != null && inviteCode.isNotEmpty)
          'invite_code': inviteCode,
      },
      allowRefresh: false,
    );
    return _applyAuthResult(res);
  }

  Future<AuthSessionResult> login({
    required String username,
    required String passcode,
  }) async {
    final res = await _request(
      'POST',
      '/v1/auth/login',
      body: {
        'username': username,
        'password': passcode,
      },
      allowRefresh: false,
    );
    return _applyAuthResult(res);
  }

  Future<AuthSessionResult> refreshSession(String refreshToken) async {
    final res = await _request(
      'POST',
      '/v1/auth/refresh',
      body: {'refresh_token': refreshToken},
      allowRefresh: false,
    );
    final session = _applyAuthResult(res);
    await onTokenRefreshed?.call(session);
    return session;
  }

  Future<void> logout(String? refreshToken) async {
    try {
      await _request(
        'POST',
        '/v1/auth/logout',
        body: {
          if (refreshToken != null && refreshToken.isNotEmpty)
            'refresh_token': refreshToken,
        },
        allowRefresh: false,
      );
    } finally {
      bearerToken = null;
      this.refreshToken = null;
    }
  }

  Future<UserProfile> getMyProfile() async {
    final res = await _request('GET', '/v1/me/profile');
    final userMap = (res['user'] as Map<String, dynamic>?) ?? res;
    return UserProfile.fromJson(userMap);
  }

  Future<UserProfile> updateMyProfile({
    String? displayName,
    String? avatarUrl,
    String? bio,
  }) async {
    final res = await _request(
      'PATCH',
      '/v1/me/profile',
      body: {
        'display_name': ?displayName,
        'avatar_url': ?avatarUrl,
        'bio': ?bio,
      },
    );
    final userMap = (res['user'] as Map<String, dynamic>?) ?? res;
    return UserProfile.fromJson(userMap);
  }

  Future<void> changePassword({
    required String currentPassword,
    required String newPassword,
  }) async {
    await _request(
      'POST',
      '/v1/me/password',
      body: {
        'current_password': currentPassword,
        'new_password': newPassword,
      },
    );
  }

  Future<MeSyncResponse> getMeSync({int afterPts = 0, int limit = 100}) async {
    final res = await _request(
      'GET',
      '/v1/me/sync',
      query: {
        'after_pts': '$afterPts',
        'limit': '$limit',
        'workspace_id': workspaceId,
      },
    );
    return MeSyncResponse.fromJson(res);
  }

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

  Future<List<Map<String, dynamic>>> listRooms() async {
    final res = await _request(
      'GET',
      '/v1/rooms',
      query: {'workspace_id': workspaceId},
    );
    final raw = (res['rooms'] as List<dynamic>?) ?? const [];
    return raw.whereType<Map<String, dynamic>>().toList();
  }

  Future<Map<String, dynamic>> createRoom({
    required String name,
    String? roomId,
    List<String> memberIds = const <String>[],
  }) async {
    return _request(
      'POST',
      '/v1/rooms',
      body: {
        'workspace_id': workspaceId,
        'room_id': ?roomId,
        'name': name,
        'members': memberIds
            .map((id) => {'id': id, 'name': id, 'kind': 'human'})
            .toList(),
      },
    );
  }

  Future<RoomSyncPayload> syncRoom(
    String roomId, {
    int afterSeq = 0,
    int? beforeSeq,
    int? limit,
  }) async {
    final query = <String, String>{
      'workspace_id': workspaceId,
      'after': '$afterSeq',
      if (beforeSeq != null) 'before_seq': '$beforeSeq',
      if (limit != null) 'limit': '$limit',
    };
    final res = await _request(
      'GET',
      '/v1/rooms/$roomId/sync',
      query: query,
    );
    return RoomSyncPayload.fromJson(res);
  }

  Future<void> markRoomRead(String roomId, int readVisibleSeq) async {
    await _request(
      'POST',
      '/v1/rooms/$roomId/read',
      body: {
        'workspace_id': workspaceId,
        'read_visible_seq': readVisibleSeq,
      },
    );
  }

  Future<List<RoomMessage>> postMessage(
    String roomId,
    String text, {
    String? clientMsgId,
    int? replyToSeq,
    int hopCount = 0,
    Map<String, dynamic>? extraPayload,
  }) async {
    final idKey = clientMsgId ?? _idGen.next();
    final res = await _request(
      'POST',
      '/v1/rooms/$roomId/events',
      body: {
        'workspace_id': workspaceId,
        'client_msg_id': idKey,
        'text': text,
        'hop_count': hopCount,
        'reply_to_seq': ?replyToSeq,
        if (extraPayload != null && extraPayload.isNotEmpty)
          'payload': extraPayload,
      },
    );
    final raw = (res['events'] as List<dynamic>?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(RoomMessage.fromRoomEvent)
        .toList();
  }

  Future<Map<String, dynamic>> toggleReaction(
    String roomId,
    int targetSeq,
    String emoji, {
    String? clientMsgId,
  }) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/events/$targetSeq/reactions',
      body: {
        'workspace_id': workspaceId,
        'emoji': emoji,
        'client_msg_id': clientMsgId ?? _idGen.next(),
      },
    );
  }

  List<RoomMessage> _parseEventList(Map<String, dynamic> res) {
    final raw = res['events'];
    if (raw is List<dynamic>) {
      return raw
          .whereType<Map<String, dynamic>>()
          .map(RoomMessage.fromRoomEvent)
          .toList();
    }
    final single = res['event'];
    if (single is Map<String, dynamic>) {
      return [RoomMessage.fromRoomEvent(single)];
    }
    return const <RoomMessage>[];
  }

  Future<List<RoomMessage>> recallMessage(
    String roomId,
    int seq, {
    String? clientMsgId,
  }) async {
    final res = await _request(
      'POST',
      '/v1/rooms/$roomId/events/$seq/recall',
      body: {
        'workspace_id': workspaceId,
        'client_msg_id': clientMsgId ?? _idGen.next(),
      },
    );
    return _parseEventList(res);
  }

  Future<List<RoomMessage>> editMessage(
    String roomId,
    int seq,
    String text, {
    String? clientMsgId,
  }) async {
    final res = await _request(
      'PATCH',
      '/v1/rooms/$roomId/events/$seq',
      body: {
        'workspace_id': workspaceId,
        'text': text,
        'client_msg_id': clientMsgId ?? _idGen.next(),
      },
    );
    return _parseEventList(res);
  }

  Future<List<MessageSearchResult>> searchMessages(
    String query, {
    String? roomId,
    int limit = 50,
  }) async {
    final res = await _request(
      'GET',
      '/v1/search/messages',
      query: {
        'workspace_id': workspaceId,
        'q': query,
        if (roomId != null && roomId.isNotEmpty) 'room_id': roomId,
        'limit': '$limit',
      },
    );
    final raw = (res['results'] as List<dynamic>?) ??
        (res['messages'] as List<dynamic>?) ??
        (res['hits'] as List<dynamic>?) ??
        const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(MessageSearchResult.fromJson)
        .toList();
  }

  Future<MediaAttachment> uploadArtifact(
    String roomId,
    Uint8List bytes, {
    required String filename,
    required String contentType,
  }) async {
    final uri = _uri('/v1/rooms/$roomId/artifacts', {'workspace_id': workspaceId});
    final res = await _sendWithRefresh(
      () {
        final headers = <String, String>{
          'Content-Type': contentType,
          'X-Filename': filename,
        };
        final tok = bearerToken;
        if (tok != null && tok.isNotEmpty) {
          headers['Authorization'] = 'Bearer $tok';
        }
        return _http.post(uri, headers: headers, body: bytes);
      },
      allowRefresh: true,
    );
    final decoded =
        res.body.isNotEmpty ? jsonDecode(res.body) : <String, dynamic>{};
    final map = decoded is Map<String, dynamic>
        ? decoded
        : <String, dynamic>{};
    if (res.statusCode < 200 || res.statusCode >= 300) {
      final errMsg = (map['error'] as String?) ?? 'HTTP ${res.statusCode}';
      throw OpenImApiException(res.statusCode, errMsg);
    }
    return MediaAttachment.fromJson(map);
  }

  Future<({int statusCode, Uint8List bytes, Map<String, String> headers})>
      downloadArtifactBytes(
    String roomId,
    String artifactId, {
    String? rangeHeader,
  }) async {
    final uri = _uri(
      '/v1/rooms/$roomId/artifacts/$artifactId',
      {'workspace_id': workspaceId},
    );
    final res = await _sendWithRefresh(
      () {
        final headers = <String, String>{};
        final tok = bearerToken;
        if (tok != null && tok.isNotEmpty) {
          headers['Authorization'] = 'Bearer $tok';
        }
        if (rangeHeader != null && rangeHeader.isNotEmpty) {
          headers['Range'] = rangeHeader;
        }
        return _http.get(uri, headers: headers);
      },
      allowRefresh: true,
    );
    if (res.statusCode < 200 || res.statusCode >= 300) {
      throw OpenImApiException(res.statusCode, 'HTTP ${res.statusCode}');
    }
    return (
      statusCode: res.statusCode,
      bytes: res.bodyBytes,
      headers: res.headers,
    );
  }

  Future<List<RoomMessage>> answerCard(
    String roomId,
    int cardSeq,
    int choice, {
    String? clientMsgId,
    String note = '',
  }) async {
    final res = await _request(
      'POST',
      '/v1/rooms/$roomId/cards/$cardSeq/answer',
      body: {
        'workspace_id': workspaceId,
        'client_msg_id': clientMsgId ?? _idGen.next(),
        'choice': choice,
        if (note.isNotEmpty) 'note': note,
      },
    );
    final raw = (res['events'] as List<dynamic>?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(RoomMessage.fromRoomEvent)
        .toList();
  }

  Future<void> installApp(String roomId, AppSpec spec) async {
    await _request(
      'POST',
      '/v1/rooms/$roomId/apps',
      body: {
        'workspace_id': workspaceId,
        'spec': spec.toJson(),
      },
    );
  }

  Future<List<AppEntity>> getAppEntities(String roomId, String appId) async {
    final res = await _request(
      'GET',
      '/v1/rooms/$roomId/apps/$appId/entities',
      query: {'workspace_id': workspaceId},
    );
    final raw = (res['entities'] as List<dynamic>?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(AppEntity.fromJson)
        .toList();
  }

  Future<Map<String, dynamic>> upsertAppEntity(
    String roomId,
    String appId,
    AppEntity entity, {
    int? expectedVersion,
    String? clientMsgId,
    String? microCapsuleText,
  }) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/apps/$appId/entities',
      body: {
        'workspace_id': workspaceId,
        'client_msg_id': clientMsgId ?? _idGen.next(),
        'expected_version': ?expectedVersion,
        'entity': entity.toJson(),
        'micro_capsule_text': ?microCapsuleText,
      },
    );
  }

  Future<Map<String, dynamic>> transitionEntity(
    String roomId,
    String appId,
    String entityId,
    String nextStatus, {
    int? expectedVersion,
    String? clientMsgId,
  }) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/apps/$appId/transition',
      body: {
        'workspace_id': workspaceId,
        'client_msg_id': clientMsgId ?? _idGen.next(),
        'entity_id': entityId,
        'next_status': nextStatus,
        'expected_version': ?expectedVersion,
      },
    );
  }

  Future<void> undoApp(String roomId, String appId) async {
    await _request(
      'POST',
      '/v1/rooms/$roomId/apps/$appId/undo',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<void> upgradeApp(String roomId, String appId, AppSpec nextSpec) async {
    await _request(
      'POST',
      '/v1/rooms/$roomId/apps/$appId/upgrade',
      body: {
        'workspace_id': workspaceId,
        'spec': nextSpec.toJson(),
      },
    );
  }

  Future<void> rollbackApp(String roomId, String appId) async {
    await _request(
      'POST',
      '/v1/rooms/$roomId/apps/$appId/rollback',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<void> updateAppConfig(
    String roomId,
    String appId, {
    List<String>? authorizedWriterBots,
  }) async {
    await _request(
      'PATCH',
      '/v1/rooms/$roomId/apps/$appId',
      body: {
        'workspace_id': workspaceId,
        'authorized_writer_bots': ?authorizedWriterBots,
      },
    );
  }

  Future<void> deleteRoomApp(String roomId, String appId) async {
    await _request(
      'DELETE',
      '/v1/rooms/$roomId/apps/$appId',
      query: {'workspace_id': workspaceId},
    );
  }

  Future<Map<String, dynamic>> mintWebContext(
    String roomId,
    String appId,
  ) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/apps/$appId/web-context',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<List<BotAccount>> listBots() async {
    final res = await _request('GET', '/v1/bots');
    final raw = (res['bots'] as List<dynamic>?) ?? const [];
    return raw
        .whereType<Map<String, dynamic>>()
        .map(BotAccount.fromJson)
        .toList();
  }

  Future<BotAccount> createBot(String name, {String desc = ''}) async {
    final res = await _request(
      'POST',
      '/v1/bots',
      body: {'name': name, if (desc.isNotEmpty) 'desc': desc},
    );
    final botMap = (res['bot'] as Map<String, dynamic>?) ?? res;
    final created = BotAccount.fromJson(botMap);
    final rawKey = (res['bot_key'] as String?) ?? created.botKey;
    return created.copyWith(botKey: rawKey);
  }

  Future<void> updateBot(
    String botId, {
    bool? enabled,
    bool? ownerApprovalRequired,
  }) async {
    await _request(
      'PATCH',
      '/v1/bots/$botId',
      body: {
        'enabled': ?enabled,
        'owner_approval_required': ?ownerApprovalRequired,
      },
    );
  }

  Future<String> rotateBotKey(String botId) async {
    final res = await _request('POST', '/v1/bots/$botId/rotate-key');
    return (res['bot_key'] as String?) ?? '';
  }

  Future<void> deleteBot(String botId) async {
    await _request('DELETE', '/v1/bots/$botId');
  }

  Future<void> inviteBotToRoom(String roomId, String botId) async {
    await _request(
      'POST',
      '/v1/rooms/$roomId/bots/$botId',
      body: {'workspace_id': workspaceId},
    );
  }

  Future<void> updateRoomBot(
    String roomId,
    String botId, {
    DeliveryScope? deliveryScope,
    AppCapability? appCapability,
  }) async {
    await _request(
      'PATCH',
      '/v1/rooms/$roomId/bots/$botId',
      body: {
        'workspace_id': workspaceId,
        'delivery_scope': ?deliveryScope?.wire,
        'app_capability': ?appCapability?.wire,
      },
    );
  }

  Future<void> removeBotFromRoom(String roomId, String botId) async {
    await _request(
      'DELETE',
      '/v1/rooms/$roomId/bots/$botId',
      query: {'workspace_id': workspaceId},
    );
  }

  Future<Map<String, dynamic>> getDelegation() async {
    return _request('GET', '/v1/me/delegation');
  }

  Future<void> updateDelegation({
    required bool enabled,
    required String agentId,
    required List<String> scopes,
    required List<String> allowedRoomIds,
  }) async {
    await _request(
      'PUT',
      '/v1/me/delegation',
      body: {
        'enabled': enabled,
        'agent_id': agentId,
        'scopes': scopes,
        'allowed_room_ids': allowedRoomIds,
      },
    );
  }

  Future<String> rotateDelegationKey() async {
    final res = await _request('POST', '/v1/me/delegation/rotate-key');
    return (res['delegation_key'] as String?) ?? '';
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

  void dispose() {
    _http.close();
  }
}

/// Reconnecting WebSocket client with exponential backoff and stateless ephemeral send support.
class OpenImWsClient {
  OpenImWsClient({
    required this.apiClient,
    required this.onFrame,
    this.onReconnect,
    WsTransport? transport,
  }) : _transport = transport ?? createWsTransport();

  final OpenImApiClient apiClient;
  final void Function(Map<String, dynamic> frame) onFrame;
  final void Function()? onReconnect;
  final WsTransport _transport;

  StreamSubscription<String>? _msgSub;
  StreamSubscription<void>? _doneSub;
  Timer? _reconnectTimer;
  bool _disposed = false;
  bool _connected = false;
  bool _hasConnectedOnce = false;
  int _attempt = 0;

  bool get isConnected => _connected;

  Uri buildWsUri() {
    final httpUri = Uri.parse(apiClient.baseUrl);
    final scheme = httpUri.scheme == 'https' ? 'wss' : 'ws';
    final query = <String, String>{'workspace_id': apiClient.workspaceId};
    final tok = apiClient.bearerToken;
    if (tok != null && tok.isNotEmpty) {
      query['token'] = tok;
    }
    return httpUri.replace(
      scheme: scheme,
      path: '/v1/ws',
      queryParameters: query,
    );
  }

  Future<void> connect() async {
    if (_disposed) return;
    _reconnectTimer?.cancel();
    await _msgSub?.cancel();
    await _doneSub?.cancel();

    _msgSub = _transport.messages.listen((raw) {
      try {
        final decoded = jsonDecode(raw);
        if (decoded is Map<String, dynamic>) {
          onFrame(decoded);
        }
      } catch (_) {
        // Ignore malformed non-JSON frame.
      }
    });
    _doneSub = _transport.onDone.listen((_) {
      _connected = false;
      _scheduleReconnect();
    });

    try {
      final headers = <String, dynamic>{};
      final tok = apiClient.bearerToken;
      if (tok != null && tok.isNotEmpty) {
        headers['Authorization'] = 'Bearer $tok';
      }
      await _transport.connect(buildWsUri(), headers: headers);
      final reconnected = _hasConnectedOnce;
      _connected = true;
      _hasConnectedOnce = true;
      _attempt = 0;
      if (reconnected) {
        onReconnect?.call();
      }
    } catch (_) {
      _connected = false;
      _scheduleReconnect();
    }
  }

  void sendCancel({
    required String roomId,
    required String actorId,
    required String streamId,
    required String targetBotId,
  }) {
    if (!_connected) return;
    _transport.sendText(
      jsonEncode({
        'plane': 'ephemeral',
        'ephemeral_kind': 'cancel',
        'room_id': roomId,
        'actor_id': actorId,
        'stream_id': streamId,
        'target_bot_id': targetBotId,
        'payload': const <String, dynamic>{},
      }),
    );
  }

  void sendTyping({
    required String roomId,
    required String actorId,
    required bool isTyping,
    required String displayName,
  }) {
    if (!_connected) return;
    _transport.sendText(
      jsonEncode({
        'plane': 'ephemeral',
        'ephemeral_kind': 'typing',
        'room_id': roomId,
        'actor_id': actorId,
        'payload': {
          'is_typing': isTyping,
          'display_name': displayName,
        },
      }),
    );
  }

  void _scheduleReconnect() {
    if (_disposed) return;
    _reconnectTimer?.cancel();
    final backoffSeconds = min(30, 1 << min(_attempt, 5));
    _attempt += 1;
    _reconnectTimer = Timer(Duration(seconds: backoffSeconds), connect);
  }

  Future<void> dispose() async {
    _disposed = true;
    _connected = false;
    _reconnectTimer?.cancel();
    await _msgSub?.cancel();
    await _doneSub?.cancel();
    await _transport.close();
  }
}
