import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/bot_and_app_dialogs.dart';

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
                        store.buildBotConnectCommand(bot),
                        '已复制接入命令（${bot.botId}）',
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
                      '一键复制接入命令',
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

class _DelegationSection extends StatelessWidget {
  const _DelegationSection({required this.store});

  final AppStore store;

  @override
  Widget build(BuildContext context) {
    final d = store.currentDelegation;
    final childLocked = !d.enabled;
    final roomEntries =
        store.visibleRooms.where((r) => r.type != RoomType.dmBot).toList();
    final agentOptions = <String>[
      ...store.myBots.map((b) => b.name),
      if (!store.myBots.any((b) => b.name == '个人桌面助手')) '个人桌面助手',
    ];
    final currentAgent = agentOptions.contains(d.agentLabel)
        ? d.agentLabel
        : agentOptions.first;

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
                    '个人账号托管',
                    style: TextStyle(
                      fontSize: 20,
                      fontWeight: FontWeight.w800,
                      color: AppColors.textPrimary,
                    ),
                  ),
                  SizedBox(height: 4),
                  Text(
                    '托管不是新联系人，而是授权外部程序以你本人身份看消息、写草稿或替你回复；代发消息强制标注「由助手代回」。',
                    style: TextStyle(
                      fontSize: 13,
                      color: AppColors.textSecondary,
                      height: 1.5,
                    ),
                  ),
                ],
              ),
            ),
            OutlinedButton(
              onPressed: () {
                store.openDelegationKeyModal();
                showKeySetupDialog(context, store);
              },
              style: OutlinedButton.styleFrom(
                backgroundColor: AppColors.bgApp,
                foregroundColor: AppColors.textPrimary,
                side: const BorderSide(color: AppColors.borderHairline),
                padding: const EdgeInsets.symmetric(
                  horizontal: 14,
                  vertical: 10,
                ),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(9),
                ),
              ),
              child: const Text(
                '查看托管密钥',
                style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500),
              ),
            ),
          ],
        ),
        const SizedBox(height: 18),
        _PanelBox(
          child: Column(
            children: [
              _ScopeRow(
                title: '启用个人账号托管',
                subtitle: '关闭后立即暂停所有读取、草稿建议与代回能力',
                isBoldTitle: true,
                trailing: CleanToggleSwitch(
                  value: d.enabled,
                  onChanged: () => store.toggleDelegationField('enabled'),
                ),
              ),
              const Divider(height: 1),
              _ScopeRow(
                title: '代回时显示的助手名称',
                subtitle: '好友与群友将看到「由该助手代回」提示',
                isLast: true,
                trailing: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 9,
                    vertical: 3,
                  ),
                  decoration: BoxDecoration(
                    color: AppColors.surfaceSubtle,
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: AppColors.borderHairline),
                  ),
                  child: DropdownButtonHideUnderline(
                    child: DropdownButton<String>(
                      value: currentAgent,
                      isDense: true,
                      dropdownColor: AppColors.bgApp,
                      elevation: 4,
                      borderRadius: BorderRadius.circular(12),
                      icon: const Icon(
                        Icons.keyboard_arrow_down_rounded,
                        size: 16,
                        color: AppColors.textSecondary,
                      ),
                      iconSize: 16,
                      style: const TextStyle(
                        fontSize: 12,
                        color: AppColors.textPrimary,
                      ),
                      items: agentOptions
                          .map(
                            (name) => DropdownMenuItem(
                              value: name,
                              child: Text(name),
                            ),
                          )
                          .toList(),
                      onChanged: childLocked
                          ? null
                          : (val) {
                              if (val != null) store.setDelegationAgent(val);
                            },
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
        Opacity(
          opacity: childLocked ? 0.52 : 1.0,
          child: _PanelBox(
            child: Column(
              children: [
                _ScopeRow(
                  title: '读取消息做摘要与提醒',
                  subtitle: '只读梳理未读长对话，不会替你发任何消息',
                  trailing: CleanToggleSwitch(
                    value: d.readMessages,
                    enabled: !childLocked,
                    onChanged: () =>
                        store.toggleDelegationField('readMessages'),
                  ),
                ),
                const Divider(height: 1),
                _ScopeRow(
                  title: '在输入框起草回复建议',
                  subtitle: '在聊天框上方生成草稿条，由你点选后才发送',
                  trailing: CleanToggleSwitch(
                    value: d.draftReply,
                    enabled: !childLocked,
                    onChanged: () => store.toggleDelegationField('draftReply'),
                  ),
                ),
                const Divider(height: 1),
                _ScopeRow(
                  title: '白名单会话自动代回',
                  subtitle: '仅允许在下方明确开启的会话中自动代你回复',
                  isLast: true,
                  trailing: CleanToggleSwitch(
                    value: d.replyAllowlist,
                    enabled: !childLocked,
                    onChanged: () =>
                        store.toggleDelegationField('replyAllowlist'),
                  ),
                ),
              ],
            ),
          ),
        ),
        Opacity(
          opacity: (childLocked || !d.replyAllowlist) ? 0.52 : 1.0,
          child: _PanelBox(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  '允许自动代回的白名单会话',
                  style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 6),
                for (var i = 0; i < roomEntries.length; i++) ...[
                  if (i > 0) const Divider(height: 1),
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 10),
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Text(
                          store.roomDisplayName(roomEntries[i]),
                          style: const TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        CleanToggleSwitch(
                          value: d.allowedRooms[roomEntries[i].roomId] ?? false,
                          enabled: !childLocked && d.replyAllowlist,
                          onChanged: () =>
                              store.toggleAllowedRoom(roomEntries[i].roomId),
                        ),
                      ],
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
        _PanelBox(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Row(
                children: [
                  LinearIcon(
                    LinearIconKind.lock,
                    size: 14,
                    color: AppColors.textSecondary,
                  ),
                  SizedBox(width: 6),
                  Text(
                    '不可关闭的信任与安全红线',
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              const _LockedSecurityRow(
                label: '代发消息强制标注「由助手代回」',
                badge: '强制开启',
              ),
              const SizedBox(height: 6),
              const _LockedSecurityRow(
                label: '批准非主人调用 Bot 的确认请求',
                badge: '仅限真人本人',
              ),
              const SizedBox(height: 6),
              const _LockedSecurityRow(
                label: '修改账号或 Bot 密钥、调整群权限',
                badge: '仅限真人本人',
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _PanelBox extends StatelessWidget {
  const _PanelBox({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.only(bottom: 14),
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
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
      child: child,
    );
  }
}

class _ScopeRow extends StatelessWidget {
  const _ScopeRow({
    required this.title,
    required this.subtitle,
    required this.trailing,
    this.isBoldTitle = false,
    this.isLast = false,
  });

  final String title;
  final String subtitle;
  final Widget trailing;
  final bool isBoldTitle;
  final bool isLast;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: EdgeInsets.only(top: 10, bottom: isLast ? 0 : 10),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: TextStyle(
                    fontSize: isBoldTitle ? 14 : 13.5,
                    fontWeight: isBoldTitle ? FontWeight.w700 : FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  subtitle,
                  style: const TextStyle(
                    fontSize: 12,
                    color: AppColors.textSecondary,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 12),
          trailing,
        ],
      ),
    );
  }
}

class _LockedSecurityRow extends StatelessWidget {
  const _LockedSecurityRow({required this.label, required this.badge});

  final String label;
  final String badge;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: BoxDecoration(
        color: AppColors.surfaceSubtle,
        borderRadius: BorderRadius.circular(10),
      ),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Expanded(
            child: Text(
              label,
              style: const TextStyle(
                fontSize: 12.5,
                color: AppColors.textSecondary,
              ),
            ),
          ),
          const SizedBox(width: 8),
          Text(
            badge,
            style: const TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
              color: AppColors.textSecondary,
            ),
          ),
        ],
      ),
    );
  }
}
