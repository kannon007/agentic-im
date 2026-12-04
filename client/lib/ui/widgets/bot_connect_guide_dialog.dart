import 'dart:async';

import 'package:flutter/material.dart';

import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import 'bot_and_app_dialogs.dart';
import 'proto_modal.dart';

/// Opens a modal displaying the Bot's self-contained Markdown onboarding guide,
/// with a prominent top action bar to copy the full Markdown for desktop agents.
Future<void> showBotConnectGuideDialog(
  BuildContext context,
  AppStore store,
  String botId,
) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _BotConnectGuideDialog(store: store, botId: botId),
  );
}

class _BotConnectGuideDialog extends StatefulWidget {
  const _BotConnectGuideDialog({
    required this.store,
    required this.botId,
  });

  final AppStore store;
  final String botId;

  @override
  State<_BotConnectGuideDialog> createState() => _BotConnectGuideDialogState();
}

class _BotConnectGuideDialogState extends State<_BotConnectGuideDialog> {
  final ScrollController _scrollCtrl = ScrollController();

  @override
  void dispose() {
    _scrollCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final screenH = MediaQuery.sizeOf(context).height;
    return ListenableBuilder(
      listenable: widget.store,
      builder: (context, _) {
        final bot = widget.store.findBot(widget.botId);
        if (bot == null) return const SizedBox.shrink();
        final guideMd = widget.store.buildBotConnectGuide(bot);
        final hasKey = bot.botKey.trim().isNotEmpty;

        return Dialog(
          backgroundColor: AppColors.bgApp,
          surfaceTintColor: Colors.transparent,
          elevation: 0,
          insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(16),
            side: const BorderSide(color: AppColors.borderHairline, width: 1),
          ),
          child: ConstrainedBox(
            constraints: BoxConstraints(
              maxWidth: 720,
              maxHeight: (screenH - 48).clamp(360.0, 740.0),
            ),
            child: Container(
              decoration: BoxDecoration(
                color: AppColors.bgApp,
                borderRadius: BorderRadius.circular(16),
                boxShadow: const [
                  BoxShadow(
                    color: Color(0x1F0F172A),
                    blurRadius: 28,
                    offset: Offset(0, 12),
                  ),
                ],
              ),
              padding: const EdgeInsets.all(18),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  ProtoModalHeader(
                    title: '${bot.name} · 接入指南',
                    subtitle: '直接复制下方 Markdown 给 Codex / OpenClaw 等桌面 Agent，按文档自动完成接入',
                    onClose: () => Navigator.of(context).pop(),
                  ),
                  const SizedBox(height: 12),
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 10,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceSubtle,
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Wrap(
                      alignment: WrapAlignment.spaceBetween,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      spacing: 10,
                      runSpacing: 8,
                      children: [
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            Container(
                              width: 7,
                              height: 7,
                              decoration: BoxDecoration(
                                color: hasKey
                                    ? AppColors.agentAccent
                                    : AppColors.gateAccent,
                                shape: BoxShape.circle,
                              ),
                            ),
                            const SizedBox(width: 7),
                            Text(
                              hasKey
                                  ? '已自动填入 Bot Key（请保存到环境变量 OPENIM_BOT_KEY）'
                                  : '当前未缓存明文密钥，文档中为占位符',
                              style: TextStyle(
                                fontSize: 12,
                                fontWeight: FontWeight.w500,
                                color: hasKey
                                    ? AppColors.textSecondary
                                    : AppColors.gateAccent,
                              ),
                            ),
                          ],
                        ),
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            if (!hasKey) ...[
                              OutlinedButton(
                                onPressed: () {
                                  widget.store.openBotKeyModal(bot.botId);
                                  unawaited(
                                    showKeySetupDialog(context, widget.store),
                                  );
                                },
                                style: OutlinedButton.styleFrom(
                                  backgroundColor: AppColors.bgApp,
                                  foregroundColor: AppColors.textPrimary,
                                  side: const BorderSide(
                                    color: AppColors.borderHairline,
                                  ),
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                    vertical: 8,
                                  ),
                                  shape: RoundedRectangleBorder(
                                    borderRadius: BorderRadius.circular(8),
                                  ),
                                ),
                                child: const Text(
                                  '管理密钥',
                                  style: TextStyle(fontSize: 12),
                                ),
                              ),
                              const SizedBox(width: 8),
                            ],
                            ElevatedButton.icon(
                              onPressed: () => unawaited(
                                widget.store.copyBotConnectGuide(bot),
                              ),
                              icon: const Icon(Icons.copy_rounded, size: 15),
                              label: const Text(
                                '一键复制给 Agent',
                                style: TextStyle(
                                  fontSize: 12.5,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              style: ElevatedButton.styleFrom(
                                backgroundColor: AppColors.bubbleSelf,
                                foregroundColor: Colors.white,
                                elevation: 0,
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 14,
                                  vertical: 9,
                                ),
                                shape: RoundedRectangleBorder(
                                  borderRadius: BorderRadius.circular(9),
                                ),
                              ),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(height: 12),
                  Expanded(
                    child: Container(
                      decoration: BoxDecoration(
                        color: AppColors.surfaceInput,
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(color: AppColors.borderHairline),
                      ),
                      child: Scrollbar(
                        controller: _scrollCtrl,
                        thumbVisibility: true,
                        child: SingleChildScrollView(
                          controller: _scrollCtrl,
                          padding: const EdgeInsets.all(14),
                          child: SelectableText(
                            guideMd,
                            style: const TextStyle(
                              fontSize: 12.5,
                              height: 1.6,
                              fontFamily: 'monospace',
                              color: AppColors.textPrimary,
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }
}
