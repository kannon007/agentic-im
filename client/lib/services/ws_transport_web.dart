import 'dart:async';
import 'dart:js_interop';

import 'ws_transport.dart';

WsTransport createPlatformWsTransport() => _WebWsTransport();

@JS('WebSocket')
extension type _JsWebSocket._(JSObject _) implements JSObject {
  external factory _JsWebSocket(String url);
  external void send(String data);
  external void close([int? code, String? reason]);
  external set onopen(JSFunction? callback);
  external set onmessage(JSFunction? callback);
  external set onclose(JSFunction? callback);
  external set onerror(JSFunction? callback);
}

extension type _JsMessageEvent._(JSObject _) implements JSObject {
  external JSAny? get data;
}

class _WebWsTransport implements WsTransport {
  _JsWebSocket? _socket;
  final StreamController<String> _messages =
      StreamController<String>.broadcast();
  final StreamController<void> _onDone = StreamController<void>.broadcast();

  @override
  Stream<String> get messages => _messages.stream;

  @override
  Stream<void> get onDone => _onDone.stream;

  @override
  Future<void> connect(Uri uri, {Map<String, dynamic>? headers}) async {
    await close();
    final completer = Completer<void>();
    final ws = _JsWebSocket(uri.toString());
    _socket = ws;

    ws.onopen = (() {
      if (!completer.isCompleted) completer.complete();
    }).toJS;

    ws.onmessage = ((_JsMessageEvent event) {
      final raw = event.data;
      if (raw != null && raw.isA<JSString>() && !_messages.isClosed) {
        _messages.add((raw as JSString).toDart);
      }
    }).toJS;

    ws.onerror = (() {
      if (!completer.isCompleted) {
        completer.completeError(StateError('WebSocket connection failed'));
      }
      if (!_onDone.isClosed) _onDone.add(null);
    }).toJS;

    ws.onclose = (() {
      if (!completer.isCompleted) {
        completer.completeError(StateError('WebSocket closed before open'));
      }
      if (!_onDone.isClosed) _onDone.add(null);
    }).toJS;

    return completer.future;
  }

  @override
  void sendText(String payload) {
    _socket?.send(payload);
  }

  @override
  Future<void> close() async {
    final sock = _socket;
    _socket = null;
    sock?.close();
  }
}
