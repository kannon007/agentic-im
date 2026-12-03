part of 'open_im_client.dart';

extension OpenImApiEndpoints on OpenImApiClient {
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

  Future<Map<String, dynamic>> triggerMessageAction(
    String roomId,
    int seq,
    String action, {
    Map<String, dynamic>? payload,
    String? clientMsgId,
  }) async {
    return _request(
      'POST',
      '/v1/rooms/$roomId/events/$seq/action',
      body: {
        'workspace_id': workspaceId,
        'action': action,
        'payload': payload ?? const <String, dynamic>{},
        'client_msg_id': clientMsgId ?? _idGen.next(),
      },
    );
  }

  Future<List<PinnedMessage>> pinMessage(
    String roomId,
    int seq, {
    String? label,
  }) async {
    final cleanLabel = label?.trim() ?? '';
    final res = await _request(
      'POST',
      '/v1/rooms/$roomId/pins',
      body: {
        'workspace_id': workspaceId,
        'seq': seq,
        if (cleanLabel.isNotEmpty) 'label': cleanLabel,
      },
    );
    return PinnedMessage.listFromJson(res['pinned_messages']);
  }

  Future<List<PinnedMessage>> unpinMessage(
    String roomId,
    int seq,
  ) async {
    final res = await _request(
      'DELETE',
      '/v1/rooms/$roomId/pins/$seq',
      query: {'workspace_id': workspaceId},
    );
    return PinnedMessage.listFromJson(res['pinned_messages']);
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
}
