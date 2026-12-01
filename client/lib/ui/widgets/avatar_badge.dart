import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../theme/app_theme.dart';

class AvatarBadge extends StatelessWidget {
  const AvatarBadge({
    super.key,
    required this.text,
    required this.avatarClass,
    this.avatarUrl,
    this.size = 42,
    this.isBot = false,
    this.showOnlineDot = false,
    this.online = false,
    this.isGateShield = false,
  });

  final String text;
  final String avatarClass;
  final String? avatarUrl;
  final double size;
  final bool isBot;
  final bool showOnlineDot;
  final bool online;
  final bool isGateShield;

  @override
  Widget build(BuildContext context) {
    final bg = isGateShield
        ? const Color(0xFFFEF3C7)
        : avatarColorForClass(avatarClass);
    final fg = isGateShield ? AppColors.gateAccent : Colors.white;
    final fontSize = size <= 24 ? 10.0 : (size <= 34 ? 12.0 : 13.0);
    final fallbackChild = isGateShield
        ? LinearIcon(
            LinearIconKind.shield,
            size: size * 0.48,
            color: AppColors.gateAccent,
          )
        : Text(
            text,
            maxLines: 1,
            overflow: TextOverflow.clip,
            style: TextStyle(
              color: fg,
              fontSize: fontSize,
              fontWeight: FontWeight.w700,
            ),
          );
    final trimmedUrl = avatarUrl?.trim() ?? '';
    final parsedUri = trimmedUrl.isEmpty ? null : Uri.tryParse(trimmedUrl);
    final hasHttpImage = !isGateShield &&
        parsedUri != null &&
        (parsedUri.scheme == 'http' || parsedUri.scheme == 'https') &&
        parsedUri.host.isNotEmpty;

    return SizedBox(
      width: size,
      height: size,
      child: Stack(
        clipBehavior: Clip.none,
        children: [
          Container(
            width: size,
            height: size,
            decoration: BoxDecoration(
              shape: BoxShape.circle,
              color: bg,
              border: isGateShield
                  ? Border.all(color: AppColors.gateBorder)
                  : (isBot
                      ? Border.all(
                          color: AppColors.agentAccent.withValues(alpha: 0.45),
                          width: 2,
                        )
                      : null),
            ),
            alignment: Alignment.center,
            child: hasHttpImage
                ? ClipOval(
                    child: Image.network(
                      trimmedUrl,
                      width: size,
                      height: size,
                      fit: BoxFit.cover,
                      errorBuilder: (_, _, _) => Center(child: fallbackChild),
                    ),
                  )
                : fallbackChild,
          ),
          if (showOnlineDot)
            Positioned(
              right: -1,
              bottom: -1,
              child: Container(
                width: 11,
                height: 11,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: online ? AppColors.onlineGreen : AppColors.textMuted,
                  border: Border.all(color: Colors.white, width: 2),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class CleanToggleSwitch extends StatelessWidget {
  const CleanToggleSwitch({
    super.key,
    required this.value,
    required this.onChanged,
    this.enabled = true,
  });

  final bool value;
  final VoidCallback onChanged;
  final bool enabled;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      onTap: enabled ? onChanged : null,
      child: AnimatedOpacity(
        duration: const Duration(milliseconds: 140),
        opacity: enabled ? 1.0 : 0.45,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 160),
          width: 40,
          height: 22,
          padding: const EdgeInsets.all(2),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(99),
            color: value ? AppColors.bubbleSelf : const Color(0xFFD1D5DB),
          ),
          alignment: value ? Alignment.centerRight : Alignment.centerLeft,
          child: Container(
            width: 18,
            height: 18,
            decoration: const BoxDecoration(
              shape: BoxShape.circle,
              color: Colors.white,
              boxShadow: [
                BoxShadow(
                  color: Color(0x2E000000),
                  blurRadius: 2,
                  offset: Offset(0, 1),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
