import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/bot_and_app_dialogs.dart';

part 'delegation_panel.dart';

/// Assistant & Delegation Management Center (`助手与托管`).
class AssistantCenterView extends StatelessWidget {
  const AssistantCenterView({
    super.key,
    required this.store,
    required this.isMobile,
  });

  final AppStore store;
  final bool isMobile;

  @override
  Widget build(BuildContext context) {
    return ColoredBox(
      color: AppColors.bgChatCanvas,
      child: ListView(
        padding: EdgeInsets.fromLTRB(
          isMobile ? 14 : 30,
          isMobile ? 16 : 24,
          isMobile ? 14 : 30,
          76,
        ),
        children: [
          Center(
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 840),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Align(
                    alignment: Alignment.centerLeft,
                    child: Container(
                      padding: const EdgeInsets.all(3),
                      decoration: BoxDecoration(
                        color: const Color(0xFFE5E7EB),
                        borderRadius: BorderRadius.circular(11),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          _SubTabButton(
                            label: '我的 Bot',
                            active: store.assistantTab == AssistantSubTab.bots,
                            onTap: () => store
                                .switchAssistantTab(AssistantSubTab.bots),
                          ),
                          _SubTabButton(
                            label: '账号托管',
                            active: store.assistantTab ==
                                AssistantSubTab.delegation,
                            onTap: () => store
                                .switchAssistantTab(AssistantSubTab.delegation),
                          ),
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 18),
                  if (store.assistantTab == AssistantSubTab.bots)
                    _MyBotsSection(store: store)
                  else
                    _DelegationSection(store: store),
                ],
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _SubTabButton extends StatelessWidget {
  const _SubTabButton({
    required this.label,
    required this.active,
    required this.onTap,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
        decoration: BoxDecoration(
          color: active ? AppColors.bgApp : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
          boxShadow: active
              ? const [
                  BoxShadow(
                    color: Color(0x0F0F172A),
                    blurRadius: 2,
                    offset: Offset(0, 1),
                  ),
                ]
              : null,
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 13,
            fontWeight: FontWeight.w700,
            color: active ? AppColors.textPrimary : AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

class _MyBotsSection extends StatelessWidget {
  const _MyBotsSection({required this.store});

  final AppStore store;

  @override
  Widget build(BuildContext context) {
    final myBots = store.myBots;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          alignment: WrapAlignment.spaceBetween,
          crossAxisAlignment: WrapCrossAlignment.start,
          runSpacing: 12,
          spacing: 14,
          children: [
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 560),
              child: const Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '我的 Bot',
                    style: TextStyle(
                      fontSize: 20,
                      fontWeight: FontWeight.w800,
                      color: AppColors.textPrimary,
                    ),
                  ),
                  SizedBox(height: 4),
                  Text(
                    'Bot 是你创建的外部智能联系人：独立头像发言，只分配一把专属密钥，无论你的程序跑在本地还是云端均可连入。',
                    style: TextStyle(
                      fontSize: 13,
                      color: AppColors.textSecondary,
                      height: 1.5,
                    ),
                  ),
                ],
              ),
            ),
            Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                OutlinedButton(
                  onPressed: () => store.refreshBotConnectivity(),
                  style: OutlinedButton.styleFrom(
                    backgroundColor: AppColors.bgApp,
                    foregroundColor: AppColors.textPrimary,
                    side: const BorderSide(color: AppColors.borderHairline),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 10,
                    ),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(9),
                    ),
                  ),
                  child: const Text(
                    '刷新连通状态',
                    style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500),
                  ),
                ),
                const SizedBox(width: 8),
                ElevatedButton(
                  onPressed: () => showCreateBotDialog(context, store),
                  style: ElevatedButton.styleFrom(
                    backgroundColor: AppColors.bubbleSelf,
                    foregroundColor: Colors.white,
                    elevation: 0,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 10,
                    ),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(9),
                    ),
                  ),
                  child: const Text(
                    '+ 创建新 Bot',
                    style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
                  ),
                ),
              ],
            ),
          ],
        ),
        const SizedBox(height: 18),
        if (myBots.isEmpty)
          const _PanelBox(
            child: Padding(
              padding: EdgeInsets.symmetric(vertical: 28),
              child: Text(
                '你还没有创建自己的 Bot，点击右上角「+ 创建新 Bot」立即开始。',
                textAlign: TextAlign.center,
                style: TextStyle(fontSize: 12.5, color: AppColors.textMuted),
              ),
            ),
          )
        else
          LayoutBuilder(
            builder: (context, constraints) {
              final cols = constraints.maxWidth >= 780
                  ? 3
                  : (constraints.maxWidth >= 520 ? 2 : 1);
              final cardWidth =
                  (constraints.maxWidth - (cols - 1) * 14) / cols;
              return Wrap(
                spacing: 14,
                runSpacing: 14,
                children: myBots.map((b) {
                  return SizedBox(
                    width: cardWidth,
                    child: _BotCard(store: store, bot: b),
                  );
                }).toList(),
              );
            },
          ),
      ],
    );
  }
}

class _BotCard extends StatelessWidget {
  const _BotCard({required this.store, required this.bot});

  final AppStore store;
  final BotAccount bot;

  @override
  Widget build(BuildContext context) {
    final joinedRooms = store.rooms.values
        .where(
          (r) =>
              r.type == RoomType.group &&
              r.botsInRoom.any((rb) => rb.botId == bot.botId),
        )
        .toList();
    final joinedLabel = joinedRooms.isNotEmpty
        ? '已入群：${joinedRooms.map((r) => r.name).join('、')}'
        : '暂未加入群聊';
    final statusLabel = !bot.enabled
        ? '已停用'
        : (bot.online ? '在线 · 已连接' : '等待凭密钥接入');
    final statusColor = !bot.enabled
        ? AppColors.textMuted
        : (bot.online ? AppColors.agentAccent : AppColors.gateAccent);
    final isConfirmingDel = store.confirmDeleteBotId == bot.botId;
    final missedTotal =
        (store.offlineMissedByBot[bot.botId]?.values ?? const [])
            .fold<int>(0, (sum, n) => sum + n);

    return Opacity(
      opacity: bot.enabled ? 1.0 : 0.72,
      child: Container(
        padding: const EdgeInsets.all(16),
        decoration: BoxDecoration(
          color: bot.enabled ? AppColors.bgApp : AppColors.surfaceSubtle,
          borderRadius: BorderRadius.circular(16),
          border: Border.all(color: AppColors.borderHairline),
          boxShadow: const [
            BoxShadow(
              color: Color(0x0F0F172A),
              blurRadius: 2,
              offset: Offset(0, 1),
            ),
          ],
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                AvatarBadge(
                  text: bot.avatarText,
                  avatarClass: bot.avatarClass,
                  size: 42,
                  isBot: true,
                  showOnlineDot: true,
                  online: bot.enabled && bot.online,
                ),
                const SizedBox(width: 11),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        bot.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 15,
                          fontWeight: FontWeight.w700,
                        ),
                      ),
                      Text(
                        statusLabel,
                        style: TextStyle(
                          fontSize: 11.5,
                          fontWeight: FontWeight.w600,
                          color: statusColor,
                        ),
                      ),
                      Text(
                        'ID: ${bot.botId}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 10.5,
                          color: AppColors.textMuted,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
            const SizedBox(height: 11),
            Text(
              '${bot.desc}\n$joinedLabel',
              style: const TextStyle(
                fontSize: 12,
                color: AppColors.textSecondary,
                height: 1.55,
              ),
            ),
            if (!bot.online && bot.enabled && missedTotal > 0)
              Padding(
                padding: const EdgeInsets.only(top: 4),
                child: Text(
                  '离线积压 $missedTotal 条群消息',
                  style: const TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                    color: AppColors.gateAccent,
                  ),
                ),
              ),
            const SizedBox(height: 11),
            Container(
              padding: const EdgeInsets.only(top: 8),
              decoration: const BoxDecoration(
                border: Border(
                  top: BorderSide(color: AppColors.borderHairline),
                ),
              ),
              child: Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  const Text(
                    '群友调用需我确认',
                    style: TextStyle(
                      fontSize: 12.5,
                      fontWeight: FontWeight.w600,
                    ),
                  ),
                  CleanToggleSwitch(
                    value: bot.ownerApprovalRequired,
                    onChanged: () => store.toggleBotGate(bot.botId),
                  ),
                ],
              ),
            ),
            const SizedBox(height: 11),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () {
                      store.openBotKeyModal(bot.botId);
                      showKeySetupDialog(context, store);
                    },
                    style: OutlinedButton.styleFrom(
                      backgroundColor: AppColors.surfaceSubtle,
                      foregroundColor: AppColors.textPrimary,
                      side: const BorderSide(color: AppColors.borderHairline),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(9),
                      ),
                    ),
                    child: const Text(
                      '管理密钥',
                      style: TextStyle(fontSize: 12),
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                Expanded(
                  child: ElevatedButton(
                    onPressed: () => store.openBotDm(bot.botId),
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.bubbleSelf,
                      foregroundColor: Colors.white,
                      elevation: 0,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(9),
                      ),
                    ),
                    child: const Text(
                      '发消息',
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 6),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton(
                    onPressed: () => unawaited(
                      store.copyWithToast(
                        store.buildBotConnectGuide(bot),
                        '已复制接入指南 Markdown（${bot.botId}），可粘贴给 Codex 等桌面 Agent',
                      ),
                    ),
                    style: OutlinedButton.styleFrom(
                      backgroundColor: AppColors.bgApp,
                      foregroundColor: AppColors.textPrimary,
                      side: const BorderSide(color: AppColors.borderHairline),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 8,
                        vertical: 8,
                      ),
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(9),
                      ),
                    ),
                    child: const Text(
                      '一键复制接入指南',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(fontSize: 11.5),
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                OutlinedButton(
                  onPressed: () =>
                      store.refreshBotConnectivity(targetBotId: bot.botId),
                  style: OutlinedButton.styleFrom(
                    backgroundColor: AppColors.bgApp,
                    foregroundColor: AppColors.textPrimary,
                    side: const BorderSide(color: AppColors.borderHairline),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 10,
                      vertical: 8,
                    ),
                    shape: RoundedRectangleBorder(
                      borderRadius: BorderRadius.circular(9),
                    ),
                  ),
                  child: const Text(
                    '连通诊断',
                    style: TextStyle(fontSize: 11.5),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 8),
            Container(
              padding: const EdgeInsets.only(top: 6),
              decoration: const BoxDecoration(
                border: Border(
                  top: BorderSide(color: AppColors.borderHairline),
                ),
              ),
              child: Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  GestureDetector(
                    onTap: () => store.toggleBotEnabled(bot.botId),
                    child: Text(
                      bot.enabled ? '停用' : '启用',
                      style: const TextStyle(
                        fontSize: 11.5,
                        color: AppColors.textMuted,
                        fontWeight: FontWeight.w500,
                      ),
                    ),
                  ),
                  GestureDetector(
                    onTap: () => store.deleteBot(bot.botId),
                    child: Text(
                      isConfirmingDel ? '确认删除？' : '删除',
                      style: const TextStyle(
                        fontSize: 11.5,
                        color: AppColors.dangerAccent,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}
