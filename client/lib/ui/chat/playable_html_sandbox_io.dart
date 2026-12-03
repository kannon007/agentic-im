import 'package:flutter/widgets.dart';

import '../widgets/embedded_web/embedded_web_surface.dart';

Widget buildPlayableHtmlPlayerImpl({
  String? htmlContent,
  String? sourceUrl,
  required String title,
  void Function(String text)? onDraftShare,
}) {
  return EmbeddedWebSurface(
    htmlContent: htmlContent,
    sourceUrl: sourceUrl,
    title: title,
    onDraftShare: onDraftShare,
    darkBackground: true,
  );
}

bool openPlayableHtmlInBrowserTabImpl({
  required String htmlContent,
  required String title,
}) =>
    false;

bool openPlayableUrlInBrowserTabImpl(String url) => false;

void restoreFlutterHostFocusImpl() {}
