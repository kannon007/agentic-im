import 'package:flutter/widgets.dart';

import 'playable_html_sandbox_stub.dart'
    if (dart.library.js_interop) 'playable_html_sandbox_web.dart' as platform;

/// Renders the interactive HTML artifact ([htmlContent]) or web URL
/// ([sourceUrl]) inside an isolated sandbox dialog on Web.
Widget buildPlayableHtmlPlayer({
  String? htmlContent,
  String? sourceUrl,
  required String title,
}) =>
    platform.buildPlayableHtmlPlayerImpl(
      htmlContent: htmlContent,
      sourceUrl: sourceUrl,
      title: title,
    );

/// Opens [htmlContent] inside an isolated sandbox wrapper in a new browser tab.
bool openPlayableHtmlInBrowserTab({
  required String htmlContent,
  required String title,
}) =>
    platform.openPlayableHtmlInBrowserTabImpl(
      htmlContent: htmlContent,
      title: title,
    );

/// Opens a validated `http://`/`https://` [url] in a new browser tab with `noopener,noreferrer`.
bool openPlayableUrlInBrowserTab(String url) =>
    platform.openPlayableUrlInBrowserTabImpl(url);

/// Restores DOM focus to the host `flutter-view` after sandboxed iframe teardown.
void restoreFlutterHostFocus() => platform.restoreFlutterHostFocusImpl();
