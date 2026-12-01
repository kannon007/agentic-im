import 'ws_transport_stub.dart'
    if (dart.library.io) 'ws_transport_io.dart'
    if (dart.library.js_interop) 'ws_transport_web.dart';

/// Platform-agnostic WebSocket transport abstraction.
abstract class WsTransport {
  Stream<String> get messages;
  Stream<void> get onDone;
  Future<void> connect(Uri uri, {Map<String, dynamic>? headers});
  void sendText(String payload);
  Future<void> close();
}

WsTransport createWsTransport() => createPlatformWsTransport();
