import 'package:flutter/foundation.dart';

import 'clipboard_helper_stub.dart'
    if (dart.library.js_interop) 'clipboard_helper_web.dart';

/// Optional test hook overriding [copyTextToClipboard] in unit tests.
@visibleForTesting
Future<bool> Function(String text)? debugClipboardCopyOverride;

/// Copies [text] to the system clipboard and returns whether the platform
/// reported success. On non-HTTPS Web origins, uses a synchronous
/// `execCommand('copy')` fallback without breaking the user gesture.
Future<bool> copyTextToClipboard(String text) {
  final override = debugClipboardCopyOverride;
  if (override != null) {
    return override(text);
  }
  return platformCopyTextToClipboard(text);
}

/// Removes any `?join=...` query parameter from the browser URL bar without
/// triggering a page reload. No-op on non-Web targets.
void replaceBrowserUrlCleanJoinParam() =>
    platformReplaceBrowserUrlCleanJoinParam();
