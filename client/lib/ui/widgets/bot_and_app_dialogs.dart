import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import 'proto_modal.dart';

/// Shows the masked/revealed Bot Key or Delegation Key dialog with 2-step rotation.
Future<void> showKeySetupDialog(BuildContext context, AppStore store) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => ListenableBuilder(
      listenable: store,
      builder: (context, _) {
        final target = store.activeKeyModalTarget;
        if (target == null) return const SizedBox.shrink();
        final raw = store.activeKeyRaw() ?? '';
        final shown = store.revealKey ? raw : store.maskKey(raw);
        final bot = target.botId != null ? store.findBot(target.botId) : null;
        final title = target.isDelegation
            ? '个人账号托管密钥'
            : '${bot?.name ?? 'Bot'} · 专属密钥';
        final desc = target.isDelegation
            ? '受上方权限开关与白名单约束，不可用于批准确认卡或改密：'
            : '平台不限制运行位置与接入方式，你的程序凭下方密钥即可接入：';
        final serverUrl = store.apiClient.baseUrl;
        final codeLines = target.isDelegation
            ? '接入节点:       $serverUrl\nDelegation Key: $shown'
            : '接入节点: $serverUrl\nBot ID:   ${bot?.botId ?? ''}\nBot Key:  $shown';

        return ProtoDialogShell(
          maxWidth: 400,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              ProtoModalHeader(
                title: title,
                subtitle: desc,
                onClose: () {
                  store.confirmRotateKey = false;
                  Navigator.of(ctx).pop();
                },
              ),
              const SizedBox(height: 12),
              Container(
                padding: const EdgeInsets.fromLTRB(12, 10, 12, 12),
                decoration: BoxDecoration(
                  color: AppColors.surfaceInput,
                  borderRadius: BorderRadius.circular(10),
                  border: Border.all(color: AppColors.borderHairline),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        const Text(
                          '接入配置',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textSecondary,
                          ),
                        ),
                        TextButton(
                          style: TextButton.styleFrom(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 6,
                              vertical: 2,
                            ),
                            minimumSize: Size.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          ),
                          onPressed: store.toggleRevealKey,
                          child: Text(
                            store.revealKey ? '隐藏密钥' : '显示密钥',
                            style: const TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: AppColors.bubbleSelf,
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 6),
                    SingleChildScrollView(
                      scrollDirection: Axis.horizontal,
                      child: SelectableText(
                        codeLines,
                        style: const TextStyle(
                          fontSize: 11.5,
                          height: 1.5,
                          fontFamily: 'monospace',
                          color: Color(0xFF1F2937),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 16),
              Wrap(
                alignment: WrapAlignment.end,
                spacing: 8,
                runSpacing: 8,
                children: [
                  if (store.confirmRotateKey)
                    ElevatedButton(
                      style: ElevatedButton.styleFrom(
                        backgroundColor: AppColors.dangerAccent,
                        foregroundColor: Colors.white,
                      ),
                      onPressed: store.rotateActiveKey,
                      child: const Text('确认重置？'),
                    )
                  else
                    OutlinedButton(
                      onPressed: store.rotateActiveKey,
                      child: const Text('重置密钥'),
                    ),
                  if (!target.isDelegation && bot != null)
                    OutlinedButton(
                      onPressed: () => unawaited(
                        store.copyWithToast(
                          store.buildBotConnectGuide(bot),
                          '已复制接入指南 Markdown（${bot.botId}），可粘贴给 Codex 等桌面 Agent',
                        ),
                      ),
                      child: const Text('复制接入指南'),
                    ),
                  ElevatedButton(
                    onPressed: () => unawaited(
                      store.copyWithToast(raw, '已复制密钥到剪贴板'),
                    ),
                    child: const Text('复制密钥'),
                  ),
                ],
              ),
            ],
          ),
        );
      },
    ),
  );
}

Future<void> showCreateBotDialog(BuildContext context, AppStore store) async {
  final created = await showDialog<bool>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _CreateBotDialog(store: store),
  );
  if (created == true && context.mounted) {
    await showKeySetupDialog(context, store);
  }
}

class _CreateBotDialog extends StatefulWidget {
  const _CreateBotDialog({required this.store});
  final AppStore store;

  @override
  State<_CreateBotDialog> createState() => _CreateBotDialogState();
}

class _CreateBotDialogState extends State<_CreateBotDialog> {
  final TextEditingController _nameCtrl = TextEditingController();
  final TextEditingController _descCtrl = TextEditingController();

  @override
  void dispose() {
    _nameCtrl.dispose();
    _descCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 400,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(
            title: '创建我的 Bot',
            subtitle: '填写名称即可创建，系统将只为你分配一把专属密钥，外部任意程序凭密钥连上即可。',
          ),
          const SizedBox(height: 14),
          ProtoFormField(
            label: 'Bot 名称',
            controller: _nameCtrl,
            hintText: 'Bot 名称，例如：家庭 NAS 管家',
            autofocus: true,
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '备注用途（可选）',
            controller: _descCtrl,
            hintText: '一句话备注用途',
          ),
          const SizedBox(height: 18),
          ProtoModalFooter(
            onCancel: () => Navigator.of(context).pop(false),
            confirmLabel: '创建并生成密钥',
            onConfirm: () async {
              final created = await widget.store.createBot(
                _nameCtrl.text,
                rawDesc: _descCtrl.text,
              );
              if (!context.mounted) return;
              if (created != null) {
                Navigator.of(context).pop(true);
              }
            },
          ),
        ],
      ),
    );
  }
}

Future<void> showMountWebAppDialog(BuildContext context, AppStore store) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _MountWebAppDialog(store: store),
  );
}

class _MountWebAppDialog extends StatefulWidget {
  const _MountWebAppDialog({required this.store});
  final AppStore store;

  @override
  State<_MountWebAppDialog> createState() => _MountWebAppDialogState();
}

class _MountWebAppDialogState extends State<_MountWebAppDialog> {
  final TextEditingController _nameCtrl = TextEditingController();
  final TextEditingController _urlCtrl = TextEditingController();

  @override
  void dispose() {
    _nameCtrl.dispose();
    _urlCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 400,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(
            title: '挂载外部托管应用',
            subtitle: '平台不管源码与部署，仅在隔离沙箱容器中加载，并传入当前群最小签名身份（不包含主账号凭证）。',
          ),
          const SizedBox(height: 14),
          ProtoFormField(
            label: '应用名称',
            controller: _nameCtrl,
            hintText: '应用名称，例如：团队看板',
            autofocus: true,
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '外部应用链接',
            controller: _urlCtrl,
            hintText: 'https://app.example.com',
          ),
          const SizedBox(height: 18),
          ProtoModalFooter(
            confirmLabel: '挂载到本群',
            onConfirm: () {
              if (widget.store.mountExternalWebApp(_nameCtrl.text, _urlCtrl.text)) {
                Navigator.of(context).pop();
              }
            },
          ),
        ],
      ),
    );
  }
}

/// Triggers manual collection into declarative Room Apps ONLY (filters out `external_web`).
Future<void> triggerManualCollect(
  BuildContext context,
  AppStore store,
  RoomState room,
  int msgSeq,
) async {
  final declApps = room.declarativeApps;
  if (declApps.isEmpty) return;
  if (declApps.length == 1) {
    store.collectMessageIntoApp(msgSeq, declApps.first.appId);
    return;
  }

  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => ProtoDialogShell(
      maxWidth: 380,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(
            title: '收录到哪个群应用？',
            subtitle: '当前群聊挂载了多个轻应用，请选择要收录的目标清单：',
          ),
          const SizedBox(height: 14),
          ...declApps.map((app) {
            final count = (room.entities[app.appId] ?? const []).length;
            return Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: OutlinedButton(
                style: OutlinedButton.styleFrom(
                  backgroundColor: AppColors.surfaceSubtle,
                  foregroundColor: AppColors.textPrimary,
                  side: const BorderSide(color: AppColors.borderHairline),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 11,
                  ),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(10),
                  ),
                ),
                onPressed: () {
                  Navigator.of(ctx).pop();
                  store.collectMessageIntoApp(msgSeq, app.appId);
                },
                child: Row(
                  children: [
                    LinearIcon(
                      appLinearIconForKey(app.icon),
                      size: 14,
                      color: AppColors.textPrimary,
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        app.name,
                        style: const TextStyle(
                          fontSize: 13,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                    Text(
                      '$count 条',
                      style: const TextStyle(
                        fontSize: 11,
                        color: AppColors.textMuted,
                      ),
                    ),
                  ],
                ),
              ),
            );
          }),
        ],
      ),
    ),
  );
}
