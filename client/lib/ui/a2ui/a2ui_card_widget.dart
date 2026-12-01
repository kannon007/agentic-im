import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../theme/app_theme.dart';

/// Compact native interactive A2UI bubble (`maxWidth: 380`).
/// Enforces `expires_at_ms` timeout disabling and owner-only authorization.
class A2uiCardWidget extends StatelessWidget {
  const A2uiCardWidget({
    super.key,
    required this.card,
    required this.currentActorId,
    required this.ownerDisplayName,
    required this.onChoose,
    this.nowMs,
  });

  final A2uiCardData card;
  final String currentActorId;
  final String ownerDisplayName;
  final void Function(int optionIndex) onChoose;
  final int? nowMs;

  @override
  Widget build(BuildContext context) {
    final effectiveNow = nowMs ?? DateTime.now().millisecondsSinceEpoch;
    final isExpired = card.state == 'open' && card.isExpiredAt(effectiveNow);
    final canRespond = card.canRespond(currentActorId);

    final borderColor =
        card.gate ? AppColors.gateBorder : AppColors.borderHairline;
    final pillBg = card.gate ? AppColors.gateTint : AppColors.agentTint;
    final pillFg = card.gate ? AppColors.gateAccent : AppColors.agentAccent;
    final primaryBtnBg =
        card.gate ? AppColors.gateAccent : AppColors.bubbleSelf;

    return ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 380),
      child: Container(
        width: double.infinity,
        padding: const EdgeInsets.fromLTRB(14, 13, 14, 13),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(AppRadii.card),
          border: Border.all(color: borderColor),
          gradient: card.gate
              ? const LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  stops: [0.0, 0.45],
                  colors: [Color(0xFFFFFDF7), Color(0xFFFFFFFF)],
                )
              : null,
          color: card.gate ? null : AppColors.bgApp,
          boxShadow: const [
            BoxShadow(
              color: Color(0x0F0F172A),
              blurRadius: 8,
              offset: Offset(0, 2),
            ),
          ],
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              mainAxisAlignment: MainAxisAlignment.spaceBetween,
              children: [
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 8,
                    vertical: 2,
                  ),
                  decoration: BoxDecoration(
                    color: pillBg,
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (card.gate) ...[
                        LinearIcon(
                          LinearIconKind.shield,
                          size: 12,
                          color: pillFg,
                        ),
                        const SizedBox(width: 4),
                      ],
                      Text(
                        card.tag,
                        style: TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w700,
                          color: pillFg,
                        ),
                      ),
                    ],
                  ),
                ),
                Text(
                  isExpired ? '已过期' : card.cost,
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: isExpired ? FontWeight.w600 : FontWeight.w400,
                    color: isExpired
                        ? AppColors.dangerAccent
                        : AppColors.textMuted,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 7),
            Text(
              card.title,
              style: const TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w700,
                color: AppColors.textPrimary,
                height: 1.4,
              ),
            ),
            const SizedBox(height: 5),
            Text(
              card.desc,
              style: const TextStyle(
                fontSize: 12.5,
                color: AppColors.textSecondary,
                height: 1.5,
              ),
            ),
            const SizedBox(height: 11),
            if (card.state != 'open')
              Container(
                padding: const EdgeInsets.symmetric(
                  horizontal: 11,
                  vertical: 7,
                ),
                decoration: BoxDecoration(
                  color: AppColors.surfaceInput,
                  borderRadius: BorderRadius.circular(9),
                ),
                child: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const LinearIcon(
                      LinearIconKind.check,
                      size: 13,
                      color: AppColors.agentAccent,
                    ),
                    const SizedBox(width: 4),
                    Text(
                      '已确认：${card.chosen}',
                      style: const TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: AppColors.agentAccent,
                      ),
                    ),
                  ],
                ),
              )
            else if (isExpired)
              Wrap(
                spacing: 8,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  ElevatedButton(
                    onPressed: null,
                    style: ElevatedButton.styleFrom(
                      disabledBackgroundColor: const Color(0xFFE5E7EB),
                      disabledForegroundColor: AppColors.textMuted,
                      elevation: 0,
                      padding: const EdgeInsets.symmetric(
                        horizontal: 12,
                        vertical: 7,
                      ),
                      minimumSize: Size.zero,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(9),
                      ),
                    ),
                    child: const Text(
                      '已过期',
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  const Text(
                    '该确认请求已超时失效',
                    style: TextStyle(
                      fontSize: 11,
                      color: AppColors.textMuted,
                    ),
                  ),
                ],
              )
            else
              Wrap(
                spacing: 7,
                runSpacing: 6,
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  for (var i = 0; i < card.options.length; i++)
                    if (i == 0)
                      ElevatedButton(
                        onPressed: canRespond ? () => onChoose(i) : null,
                        style: ElevatedButton.styleFrom(
                          backgroundColor: primaryBtnBg,
                          foregroundColor: Colors.white,
                          disabledBackgroundColor: const Color(0xFF93C5FD),
                          disabledForegroundColor: Colors.white,
                          elevation: 0,
                          padding: const EdgeInsets.symmetric(
                            horizontal: 13,
                            vertical: 7,
                          ),
                          minimumSize: Size.zero,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(9),
                          ),
                        ),
                        child: Text(
                          card.options[i],
                          style: const TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      )
                    else
                      OutlinedButton(
                        onPressed: canRespond ? () => onChoose(i) : null,
                        style: OutlinedButton.styleFrom(
                          foregroundColor: AppColors.textPrimary,
                          backgroundColor: AppColors.surfaceSubtle,
                          side: const BorderSide(
                            color: AppColors.borderHairline,
                          ),
                          padding: const EdgeInsets.symmetric(
                            horizontal: 12,
                            vertical: 7,
                          ),
                          minimumSize: Size.zero,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(9),
                          ),
                        ),
                        child: Text(
                          card.options[i],
                          style: const TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                      ),
                  if (!canRespond)
                    Text(
                      '等待 $ownerDisplayName 确认',
                      style: const TextStyle(
                        fontSize: 11,
                        color: AppColors.textMuted,
                      ),
                    ),
                ],
              ),
          ],
        ),
      ),
    );
  }
}
