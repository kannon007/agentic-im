import 'dart:async';
import 'dart:io';

import 'ws_transport.dart';

WsTransport createPlatformWsTransport() => _IoWsTransport();

class _IoWsTransport implements WsTransport {
  WebSocket? _socket;
  final StreamController<String> _messages =
      StreamController<String>.broadcast();
  final StreamController<void> _onDone = StreamController<void>.broadcast();
  StreamSubscription<dynamic>? _sub;

  @override
  Stream<String> get messages => _messages.stream;

  @override
  Stream<void> get onDone => _onDone.stream;

  @override
  Future<void> connect(Uri uri, {Map<String, dynamic>? headers}) async {
    await close();
    _socket = await WebSocket.connect(uri.toString(), headers: headers);
    _socket!.pingInterval = const Duration(seconds: 25);
    _sub = _socket!.listen(
      (data) {
        if (data is String && !_messages.isClosed) {
          _messages.add(data);
        }
      },
      onDone: () {
        if (!_onDone.isClosed) {
          _onDone.add(null);
        }
      },
      onError: (_) {
        if (!_onDone.isClosed) {
          _onDone.add(null);
        }
      },
    );
  }

  @override
  void sendText(String payload) {
    _socket?.add(payload);
  }

  @override
  Future<void> close() async {
    await _sub?.cancel();
    _sub = null;
    final sock = _socket;
    _socket = null;
    if (sock != null) {
      await sock.close();
    }
  }
}
