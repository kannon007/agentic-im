part of 'room_and_bot_drawers.dart';

/// Bot Profile & Safety Settings drawer (`Bot 资料与安全设置`).
class BotProfileDrawer extends StatelessWidget {
  const BotProfileDrawer({
    super.key,
    required this.store,
    required this.room,
  });

  final AppStore store;
  final RoomState room;

  @override
  Widget build(BuildContext context) {
    final bot = store.findBot(room.botId);
    if (bot == null) return const SizedBox.shrink();
    final isConfirmingDel = store.confirmDeleteBotId == bot.botId;
    final missedTotal = (store.offlineMissedByBot[bot.botId]?.values ?? const [])
        .fold<int>(0, (sum, n) => sum + n);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _DrawerHeaderBar(
          title: 'Bot 资料与安全设置',
          subtitle: '${bot.name} · 1v1 私聊设置',
          onClose: store.closeDrawer,
        ),
        Expanded(
          child: ColoredBox(
            color: AppColors.bgSidebar,
            child: ListView(
              padding: const EdgeInsets.all(14),
              children: [
                _SettingCard(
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
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  bot.name,
                                  style: const TextStyle(
                                    fontSize: 14,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                                Text(
                                  !bot.enabled
                                      ? '已停用'
                                      : (bot.online
                                          ? '在线 · 外部程序已连入'
                                          : '等待凭密钥接入'),
                                  style: TextStyle(
                                    fontSize: 11.5,
                                    fontWeight: FontWeight.w600,
                                    color: bot.enabled && bot.online
                                        ? AppColors.agentAccent
                                        : AppColors.textSecondary,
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
                      const SizedBox(height: 10),
                      Text(
                        bot.desc,
                        style: const TextStyle(
                          fontSize: 12,
                          color: AppColors.textSecondary,
                          height: 1.5,
                        ),
                      ),
                      if (!bot.online && bot.enabled && missedTotal > 0) ...[
                        const SizedBox(height: 8),
                        Text(
                          '离线期间群内累计 $missedTotal 条新消息，重连后将发送轻量提醒',
                          style: const TextStyle(
                            fontSize: 11.5,
                            fontWeight: FontWeight.w600,
                            color: AppColors.gateAccent,
                          ),
                        ),
                      ],
                      const SizedBox(height: 10),
                      OutlinedButton(
                        onPressed: () {
                          store.openBotKeyModal(bot.botId);
                          showKeySetupDialog(context, store);
                        },
                        style: OutlinedButton.styleFrom(
                          backgroundColor: AppColors.surfaceSubtle,
                          foregroundColor: AppColors.textPrimary,
                          side: const BorderSide(
                            color: AppColors.borderHairline,
                          ),
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(9),
                          ),
                        ),
                        child: const Text(
                          '管理密钥',
                          style: TextStyle(fontSize: 12),
                        ),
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
                                side: const BorderSide(
                                  color: AppColors.borderHairline,
                                ),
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
                                style: TextStyle(fontSize: 11.5),
                              ),
                            ),
                          ),
                          const SizedBox(width: 6),
                          OutlinedButton(
                            onPressed: () => store.refreshBotConnectivity(
                              targetBotId: bot.botId,
                            ),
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
                    ],
                  ),
                ),
                _SettingCard(
                  child: Column(
                    children: [
                      Row(
                        children: [
                          const Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  '群友调用需我确认',
                                  style: TextStyle(
                                    fontSize: 13,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                                Text(
                                  '开启后，群友 @ 此 Bot 需你点允许才会投递',
                                  style: TextStyle(
                                    fontSize: 11.5,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          CleanToggleSwitch(
                            value: bot.ownerApprovalRequired,
                            onChanged: () => store.toggleBotGate(bot.botId),
                          ),
                        ],
                      ),
                      const Padding(
                        padding: EdgeInsets.symmetric(vertical: 10),
                        child: Divider(height: 1),
                      ),
                      Row(
                        children: [
                          const Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  '启用状态',
                                  style: TextStyle(
                                    fontSize: 13,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                                Text(
                                  '停用后所有群聊和私聊将停止向此 Bot 推流',
                                  style: TextStyle(
                                    fontSize: 11.5,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          CleanToggleSwitch(
                            value: bot.enabled,
                            onChanged: () => store.toggleBotEnabled(bot.botId),
                          ),
                        ],
                      ),
                      const Padding(
                        padding: EdgeInsets.symmetric(vertical: 10),
                        child: Divider(height: 1),
                      ),
                      Row(
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [
                          const Text(
                            '置顶会话',
                            style: TextStyle(
                              fontSize: 13,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          CleanToggleSwitch(
                            value: room.pinned,
                            onChanged: () =>
                                unawaited(store.toggleRoomPinned(room.roomId)),
                          ),
                        ],
                      ),
                      const Padding(
                        padding: EdgeInsets.symmetric(vertical: 10),
                        child: Divider(height: 1),
                      ),
                      Row(
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [
                          const Text(
                            '消息免打扰',
                            style: TextStyle(
                              fontSize: 13,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                          CleanToggleSwitch(
                            value: room.muted,
                            onChanged: () =>
                                unawaited(store.toggleRoomMuted(room.roomId)),
                          ),
                        ],
                      ),
                    ],
                  ),
                ),
                _SettingCard(
                  child: Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      const Expanded(
                        child: Text(
                          '删除后不可恢复，已加入群聊将自动移出',
                          style: TextStyle(
                            fontSize: 12.5,
                            color: AppColors.textSecondary,
                          ),
                        ),
                      ),
                      const SizedBox(width: 8),
                      ElevatedButton(
                        onPressed: () => store.deleteBot(bot.botId),
                        style: ElevatedButton.styleFrom(
                          backgroundColor: isConfirmingDel
                              ? AppColors.dangerAccent
                              : AppColors.bgApp,
                          foregroundColor: isConfirmingDel
                              ? Colors.white
                              : AppColors.dangerAccent,
                          elevation: 0,
                          side: isConfirmingDel
                              ? BorderSide.none
                              : const BorderSide(
                                  color: AppColors.dangerBorder,
                                ),
                          padding: const EdgeInsets.symmetric(
                            horizontal: 11,
                            vertical: 6,
                          ),
                          minimumSize: Size.zero,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(9),
                          ),
                        ),
                        child: Text(
                          isConfirmingDel ? '确认删除？' : '删除 Bot',
                          style: const TextStyle(
                            fontSize: 12,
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
        ),
      ],
    );
  }
}
