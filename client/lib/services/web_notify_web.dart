import 'dart:js_interop';
import 'dart:js_interop_unsafe';

@JS('document')
external _JsNotifyDocument? get _document;

extension type _JsNotifyDocument._(JSObject _) implements JSObject {
  external bool get hidden;
}

@JS('Notification')
external _JsNotificationConstructor get _notificationCtor;

@JS('Notification')
extension type _JsNotification._(JSObject _) implements JSObject {
  external factory _JsNotification(
    String title, [
    _JsNotificationOptions options,
  ]);
  external void close();
}

extension type _JsNotificationConstructor._(JSObject _) implements JSObject {
  external String get permission;
  external JSPromise<JSString> requestPermission();
}

extension type _JsNotificationOptions._(JSObject _) implements JSObject {
  external factory _JsNotificationOptions({String body, String? tag});
}

@JS('AudioContext')
extension type _JsAudioContext._(JSObject _) implements JSObject {
  external factory _JsAudioContext();
  external double get currentTime;
  external _JsAudioDestination get destination;
  external _JsOscillator createOscillator();
  external _JsGainNode createGain();
  external JSPromise<JSAny?> close();
}

extension type _JsAudioDestination._(JSObject _) implements JSObject {}

extension type _JsOscillator._(JSObject _) implements JSObject {
  external set type(String value);
  external _JsAudioParam get frequency;
  external void connect(_JsGainNode target);
  external void start([double when]);
  external void stop([double when]);
}

extension type _JsGainNode._(JSObject _) implements JSObject {
  external _JsAudioParam get gain;
  external void connect(_JsAudioDestination target);
}

extension type _JsAudioParam._(JSObject _) implements JSObject {
  external void setValueAtTime(double value, double startTime);
  external void exponentialRampToValueAtTime(double value, double endTime);
}

bool get isDesktopNotifySupportedImpl => globalContext.has('Notification');

String get notificationPermissionImpl {
  if (!isDesktopNotifySupportedImpl) return 'unsupported';
  try {
    return _notificationCtor.permission;
  } catch (_) {
    return 'unsupported';
  }
}

bool get isDocumentHiddenImpl {
  try {
    return _document?.hidden ?? false;
  } catch (_) {
    return false;
  }
}

Future<String> requestNotificationPermissionImpl() async {
  if (!isDesktopNotifySupportedImpl) return 'unsupported';
  try {
    final res = await _notificationCtor.requestPermission().toDart;
    return res.toDart;
  } catch (_) {
    return notificationPermissionImpl;
  }
}

bool showDesktopNotificationImpl({
  required String title,
  required String body,
  String? tag,
}) {
  if (!isDesktopNotifySupportedImpl) return false;
  try {
    if (_notificationCtor.permission != 'granted') return false;
    _JsNotification(
      title,
      tag != null && tag.isNotEmpty
          ? _JsNotificationOptions(body: body, tag: tag)
          : _JsNotificationOptions(body: body),
    );
    return true;
  } catch (_) {
    return false;
  }
}

void playNotificationChimeImpl() {
  if (!globalContext.has('AudioContext')) return;
  try {
    final ctx = _JsAudioContext();
    final now = ctx.currentTime;
    final osc = ctx.createOscillator();
    final gain = ctx.createGain();
    osc.type = 'sine';
    osc.frequency.setValueAtTime(587.33, now);
    osc.frequency.setValueAtTime(880.0, now + 0.08);
    gain.gain.setValueAtTime(0.05, now);
    gain.gain.exponentialRampToValueAtTime(0.001, now + 0.22);
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start(now);
    osc.stop(now + 0.24);
    Future<void>.delayed(const Duration(milliseconds: 320), () {
      try {
        ctx.close();
      } catch (_) {}
    });
  } catch (_) {}
}
