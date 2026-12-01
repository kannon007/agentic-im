import 'dart:async';

import 'ws_transport.dart';

WsTransport createPlatformWsTransport() => _StubWsTransport();

class _StubWsTransport implements WsTransport {
  final StreamController<String> _messages =
      StreamController<String>.broadcast();
  final StreamController<void> _onDone = StreamController<void>.broadcast();

  @override
  Stream<String> get messages => _messages.stream;

  @override
  Stream<void> get onDone => _onDone.stream;

  @override
  Future<void> connect(Uri uri, {Map<String, dynamic>? headers}) async {}

  @override
  void sendText(String payload) {}

  @override
  Future<void> close() async {}
}
