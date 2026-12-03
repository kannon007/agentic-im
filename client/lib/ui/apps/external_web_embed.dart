import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../theme/app_theme.dart';
import 'external_web_embed_stub.dart'
    if (dart.library.js_interop) 'external_web_embed_web.dart'
    if (dart.library.io) 'external_web_embed_io.dart';

/// Builds a sanitized URL for an `external_web` sandbox container.
///
/// - Rejects `javascript:`, `data:`, `file:`, `vbscript:`, `blob:`, and any
///   non-HTTP(S) scheme.
/// - Requires `allowLanHttp == true` to permit `http://` URLs.
/// - Appends short-lived signed context in `#oim_ctx=` when provided and
///   strictly refuses any `oim_ses_` main session token.
String? buildSafeExternalWebUrl(
  String rawUrl, {
  required bool allowLanHttp,
  String? webContextToken,
}) {
  final trimmed = rawUrl.trim();
  if (trimmed.isEmpty) return null;

  final lower = trimmed.toLowerCase();
  if (lower.startsWith('javascript:') ||
      lower.startsWith('data:') ||
      lower.startsWith('file:') ||
      lower.startsWith('vbscript:') ||
      lower.startsWith('blob:')) {
    return null;
  }

  final uri = Uri.tryParse(trimmed);
  if (uri == null || uri.host.isEmpty) return null;

  final isHttps = uri.scheme == 'https';
  final isAllowedHttp = uri.scheme == 'http' && allowLanHttp;
  if (!isHttps && !isAllowedHttp) return null;

  final tok = webContextToken?.trim() ?? '';
  if (tok.isNotEmpty && !tok.startsWith('oim_ses_')) {
    return uri
        .replace(fragment: 'oim_ctx=${Uri.encodeComponent(tok)}')
        .toString();
  }
  return uri.toString();
}

/// Opens a sanitized external web URL in a new browser tab/window with
/// `noopener,noreferrer` when running on Web. Returns `false` on non-web.
bool openExternalWebWindow(String safeUrl) => launchExternalWebUrl(safeUrl);

/// Sandboxed `external_web` container widget.
///
/// On Flutter Web, mounts a real `<iframe>` with restrictive `sandbox`
/// (`allow-scripts allow-forms allow-popups`, no `allow-same-origin` and no
/// `allow-top-navigation`) and `referrerPolicy="no-referrer"`.
/// On non-web platforms and VM widget tests, renders a safe sandbox summary.
class ExternalWebEmbed extends StatelessWidget {
  const ExternalWebEmbed({
    super.key,
    required this.url,
    required this.originLabel,
    this.allowLanHttp = false,
    this.webContextToken,
    this.height = 260,
  });

  final String url;
  final String originLabel;
  final bool allowLanHttp;
  final String? webContextToken;
  final double height;

  @override
  Widget build(BuildContext context) {
    final safeUrl = buildSafeExternalWebUrl(
      url,
      allowLanHttp: allowLanHttp,
      webContextToken: webContextToken,
    );

    if (safeUrl == null) {
      final parsed = Uri.tryParse(url.trim());
      final needsLanFlag =
          parsed != null && parsed.scheme == 'http' && !allowLanHttp;
      final reason = needsLanFlag
          ? '该外部应用使用 http://，需启用 allow_lan_http 才可加载'
          : '安全拦截：仅允许受信任的 https://（或已授权的局域网 http://）外链';
      return Container(
        height: 120,
        padding: const EdgeInsets.all(14),
        decoration: BoxDecoration(
          color: const Color(0xFFFEF2F2),
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: const Color(0xFFFECACA)),
        ),
        alignment: Alignment.center,
        child: Column(
          mainAxisAlignment: MainAxisAlignment.center,
          children: [
            const LinearIcon(
              LinearIconKind.lock,
              size: 18,
              color: AppColors.dangerAccent,
            ),
            const SizedBox(height: 6),
            Text(
              reason,
              textAlign: TextAlign.center,
              style: const TextStyle(
                fontSize: 11.5,
                fontWeight: FontWeight.w600,
                color: AppColors.dangerAccent,
              ),
            ),
          ],
        ),
      );
    }

    return buildExternalWebIframe(
      safeUrl: safeUrl,
      originLabel: originLabel,
      hasContextToken:
          webContextToken != null &&
          webContextToken!.isNotEmpty &&
          !webContextToken!.startsWith('oim_ses_'),
      height: height,
    );
  }
}
