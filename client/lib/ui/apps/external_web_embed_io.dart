import 'dart:io' show Platform;

import 'package:flutter/widgets.dart';

import '../widgets/embedded_web/embedded_web_surface.dart';
import 'external_web_embed_stub.dart' as stub;

Widget buildExternalWebIframe({
  required String safeUrl,
  required String originLabel,
  required bool hasContextToken,
  double height = 260,
}) {
  if (Platform.environment.containsKey('FLUTTER_TEST')) {
    return stub.buildExternalWebIframe(
      safeUrl: safeUrl,
      originLabel: originLabel,
      hasContextToken: hasContextToken,
      height: height,
    );
  }
  return SizedBox(
    width: double.infinity,
    height: height,
    child: ClipRRect(
      borderRadius: BorderRadius.circular(10),
      child: EmbeddedWebSurface(
        sourceUrl: safeUrl,
        title: originLabel,
        darkBackground: false,
      ),
    ),
  );
}

bool launchExternalWebUrl(String safeUrl) => false;
