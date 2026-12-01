import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../theme/app_theme.dart';

Widget buildExternalWebIframe({
  required String safeUrl,
  required String originLabel,
  required bool hasContextToken,
  double height = 260,
}) {
  return Container(
    height: height,
    padding: const EdgeInsets.all(14),
    decoration: BoxDecoration(
      color: const Color(0xFFEEF6FF),
      borderRadius: BorderRadius.circular(10),
      border: Border.all(color: const Color(0xFFDBEAFE)),
    ),
    alignment: Alignment.center,
    child: Column(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        const LinearIcon(
          LinearIconKind.link,
          size: 20,
          color: AppColors.agentAccent,
        ),
        const SizedBox(height: 8),
        Text(
          '沙箱预览：$originLabel',
          style: const TextStyle(
            fontSize: 12.5,
            fontWeight: FontWeight.w700,
            color: AppColors.textPrimary,
          ),
        ),
        const SizedBox(height: 4),
        Text(
          hasContextToken
              ? '已附加短效签名上下文 (#oim_ctx) · sandbox="allow-scripts allow-forms allow-popups"'
              : 'sandbox="allow-scripts allow-forms allow-popups" · no-referrer',
          textAlign: TextAlign.center,
          style: const TextStyle(
            fontSize: 11,
            color: AppColors.textSecondary,
          ),
        ),
        const SizedBox(height: 6),
        Text(
          safeUrl,
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
          textAlign: TextAlign.center,
          style: const TextStyle(
            fontSize: 10.5,
            color: AppColors.textMuted,
          ),
        ),
      ],
    ),
  );
}

bool launchExternalWebUrl(String safeUrl) => false;
