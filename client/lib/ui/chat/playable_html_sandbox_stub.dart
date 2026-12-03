import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../services/playable_html_sanitizer.dart';
import '../../theme/app_theme.dart';

Widget buildPlayableHtmlPlayerImpl({
  String? htmlContent,
  String? sourceUrl,
  required String title,
  void Function(String text)? onDraftShare,
}) {
  final isUrl = sourceUrl != null && sourceUrl.trim().isNotEmpty;
  final hostLabel = isUrl ? playableUrlHostLabel(sourceUrl) : '';
  return Container(
    decoration: BoxDecoration(
      gradient: const LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: [Color(0xFF0F172A), Color(0xFF1E293B)],
      ),
      borderRadius: BorderRadius.circular(10),
      border: Border.all(color: Colors.white.withValues(alpha: 0.14)),
    ),
    padding: const EdgeInsets.all(24),
    alignment: Alignment.center,
    child: Column(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        Container(
          width: 56,
          height: 56,
          decoration: BoxDecoration(
            color: AppColors.agentAccent.withValues(alpha: 0.2),
            shape: BoxShape.circle,
            border: Border.all(
              color: AppColors.agentAccent.withValues(alpha: 0.55),
            ),
          ),
          alignment: Alignment.center,
          child: LinearIcon(
            isUrl ? LinearIconKind.link : LinearIconKind.code,
            size: 24,
            color: const Color(0xFF5EEAD4),
          ),
        ),
        const SizedBox(height: 14),
        Text(
          title,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          textAlign: TextAlign.center,
          style: const TextStyle(
            fontSize: 16,
            fontWeight: FontWeight.w700,
            color: Colors.white,
          ),
        ),
        if (hostLabel.isNotEmpty) ...[
          const SizedBox(height: 4),
          Text(
            hostLabel,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            textAlign: TextAlign.center,
            style: TextStyle(
              fontSize: 12,
              color: const Color(0xFF5EEAD4).withValues(alpha: 0.85),
            ),
          ),
        ],
        const SizedBox(height: 8),
        Text(
          '请在 Web 浏览器客户端中打开此互动网页',
          textAlign: TextAlign.center,
          style: TextStyle(
            fontSize: 12.5,
            color: Colors.white.withValues(alpha: 0.78),
          ),
        ),
      ],
    ),
  );
}

bool openPlayableHtmlInBrowserTabImpl({
  required String htmlContent,
  required String title,
}) =>
    false;

bool openPlayableUrlInBrowserTabImpl(String url) => false;

void restoreFlutterHostFocusImpl() {}
