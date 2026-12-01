import 'web_notify_stub.dart'
    if (dart.library.js_interop) 'web_notify_web.dart' as platform;

/// Whether browser Notification API is available on this platform.
bool get isDesktopNotifySupported => platform.isDesktopNotifySupportedImpl;

/// Current browser Notification permission (`granted`, `denied`, `default`, or `unsupported`).
String get notificationPermission => platform.notificationPermissionImpl;

/// Whether the current tab/window is backgrounded or hidden.
bool get isDocumentHidden => platform.isDocumentHiddenImpl;

/// Requests browser Notification permission if supported.
Future<String> requestNotificationPermission() =>
    platform.requestNotificationPermissionImpl();

/// Fires a browser Notification when supported and permitted.
bool showDesktopNotification({
  required String title,
  required String body,
  String? tag,
}) =>
    platform.showDesktopNotificationImpl(title: title, body: body, tag: tag);

/// Plays a subtle WebAudio chime when supported.
void playNotificationChime() => platform.playNotificationChimeImpl();
