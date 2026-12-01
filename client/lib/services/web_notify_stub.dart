bool get isDesktopNotifySupportedImpl => false;

String get notificationPermissionImpl => 'unsupported';

bool get isDocumentHiddenImpl => false;

Future<String> requestNotificationPermissionImpl() async => 'unsupported';

bool showDesktopNotificationImpl({
  required String title,
  required String body,
  String? tag,
}) =>
    false;

void playNotificationChimeImpl() {}
