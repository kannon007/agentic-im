part of 'open_im_client.dart';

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
