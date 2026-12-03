part of 'room_and_bot_drawers.dart';

extension _GroupBotsAndAppsSection on _GroupSettingsDrawerState {
  List<Widget> _buildBotsAndPrivacySection(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final admin = room.isAdmin(store.actorId);
    final myUnjoinedBots = store.myBots
        .where(
          (b) =>
              b.enabled && !room.botsInRoom.any((rb) => rb.botId == b.botId),
        )
        .toList();
    return [
      const _SectionLabel('群内 Bot 与隐私范围'),
      if (room.botsInRoom.isEmpty)
        const _SettingCard(
          child: Text(
            '当前群聊暂无外部 Bot',
            style: TextStyle(fontSize: 12, color: AppColors.textMuted),
          ),
        )
      else
        ...room.botsInRoom.map((rb) {
          final bot = store.findBot(rb.botId);
          if (bot == null) return const SizedBox.shrink();
          final isMyBot = bot.ownerUserId == store.actorId;
          final ownerName =
              store.users[bot.ownerUserId]?.shortName ?? '群友';
          final canRemove = admin || isMyBot;
          return _SettingCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  children: [
                    AvatarBadge(
                      text: bot.avatarText,
                      avatarClass: bot.avatarClass,
                      size: 28,
                    ),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            bot.name,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: const TextStyle(
                              fontSize: 13,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          Text(
                            '归属：${isMyBot ? '我' : ownerName} · ${bot.enabled && bot.online ? '在线' : '离线'}',
                            style: const TextStyle(
                              fontSize: 11,
                              color: AppColors.textSecondary,
                            ),
                          ),
                        ],
                      ),
                    ),
                    if (canRemove)
                      _SmallActionBtn(
                        label: '移出群',
                        danger: true,
                        onTap: () =>
                            store.removeBotFromRoom(bot.botId),
                      ),
                  ],
                ),
                const SizedBox(height: 8),
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    const Text(
                      '消息接收范围',
                      style: TextStyle(
                        fontSize: 12,
                        color: AppColors.textSecondary,
                      ),
                    ),
                    _CleanDropdown<DeliveryScope>(
                      value: rb.deliveryScope,
                      enabled: admin,
                      items: const [
                        DropdownMenuItem(
                          value: DeliveryScope.mentionOnly,
                          child: Text('仅在被 @ 时收到消息'),
                        ),
                        DropdownMenuItem(
                          value: DeliveryScope.allMessages,
                          child: Text('允许阅读全群消息'),
                        ),
                      ],
                      onChanged: (val) {
                        if (val != null) {
                          store.setBotDeliveryScope(bot.botId, val);
                        }
                      },
                    ),
                  ],
                ),
                const SizedBox(height: 8),
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    const Text(
                      '群应用权限',
                      style: TextStyle(
                        fontSize: 12,
                        color: AppColors.textSecondary,
                      ),
                    ),
                    _CleanDropdown<AppCapability>(
                      value: rb.appCapability,
                      enabled: admin,
                      items: AppCapability.values
                          .map(
                            (cap) => DropdownMenuItem(
                              value: cap,
                              child: Text(cap.label),
                            ),
                          )
                          .toList(),
                      onChanged: (val) {
                        if (val != null) {
                          store.setBotAppCapability(bot.botId, val);
                        }
                      },
                    ),
                  ],
                ),
              ],
            ),
          );
        }),
      if (admin && myUnjoinedBots.isNotEmpty)
        _SettingCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                '拉入我管理的 Bot',
                style: TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: myUnjoinedBots
                    .map(
                      (b) => OutlinedButton(
                        onPressed: () =>
                            store.inviteBotToRoom(b.botId),
                        style: OutlinedButton.styleFrom(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 10,
                            vertical: 5,
                          ),
                          minimumSize: Size.zero,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(9),
                          ),
                        ),
                        child: Text(
                          '+ ${b.name}',
                          style: const TextStyle(fontSize: 11.5),
                        ),
                      ),
                    )
                    .toList(),
              ),
            ],
          ),
        ),
    ];
  }

  List<Widget> _buildAppsAuthSection(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final admin = room.isAdmin(store.actorId);
    final availableTemplates = kOfficialAppTemplates.values
        .where((t) => !room.apps.containsKey(t.id))
        .toList();
    return [
      _SectionLabel('群应用与写入授权 (${room.apps.length})'),
      if (room.apps.isEmpty)
        const _SettingCard(
          child: Text(
            '暂未挂载群应用，可由管理员在下方添加，或授权 Bot 自主推荐开发',
            style: TextStyle(fontSize: 12, color: AppColors.textMuted),
          ),
        )
      else
        ...room.apps.values.map((app) {
          if (app.isExternalWeb) {
            return _SettingCard(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Row(
                    mainAxisAlignment: MainAxisAlignment.spaceBetween,
                    children: [
                      Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          const LinearIcon(
                            LinearIconKind.link,
                            size: 14,
                            color: AppColors.textPrimary,
                          ),
                          const SizedBox(width: 5),
                          Text(
                            app.name,
                            style: const TextStyle(
                              fontSize: 13,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                        ],
                      ),
                      Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          _SmallActionBtn(
                            label: '打开',
                            onTap: () =>
                                store.openAppDrawer(app.appId),
                          ),
                          if (admin) ...[
                            const SizedBox(width: 5),
                            _SmallActionBtn(
                              label: '移除',
                              danger: true,
                              onTap: () =>
                                  store.removeRoomApp(app.appId),
                            ),
                          ],
                        ],
                      ),
                    ],
                  ),
                  const SizedBox(height: 4),
                  Text(
                    '外部托管 · ${app.externalWeb?.originLabel ?? ''}（平台不管实现）',
                    style: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w600,
                      color: AppColors.agentAccent,
                    ),
                  ),
                ],
              ),
            );
          }

          final currentWriter = app.writerBots.firstOrNull ?? '';
          return _SettingCard(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        LinearIcon(
                          appLinearIconForKey(app.icon),
                          size: 14,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 5),
                        Text(
                          app.name,
                          style: const TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        const SizedBox(width: 5),
                        Text(
                          'v${app.version}',
                          style: const TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textMuted,
                          ),
                        ),
                      ],
                    ),
                      Wrap(
                        spacing: 5,
                        children: [
                          _SmallActionBtn(
                            label: '打开',
                            onTap: () => store.openAppDrawer(app.appId),
                          ),
                          if (admin)
                            _SmallActionBtn(
                              label: '移除',
                              danger: true,
                              onTap: () =>
                                  store.removeRoomApp(app.appId),
                            ),
                        ],
                      ),
                  ],
                ),
                const SizedBox(height: 8),
                Row(
                  mainAxisAlignment: MainAxisAlignment.spaceBetween,
                  children: [
                    const Text(
                      '自动整理写入 Bot',
                      style: TextStyle(
                        fontSize: 12,
                        color: AppColors.textSecondary,
                      ),
                    ),
                    _CleanDropdown<String>(
                      value: room.botsInRoom.any(
                              (rb) => rb.botId == currentWriter)
                          ? currentWriter
                          : '',
                      enabled: admin,
                      items: [
                        const DropdownMenuItem(
                          value: '',
                          child: Text('暂不自动写入'),
                        ),
                        ...room.botsInRoom.map((rb) {
                          final b = store.findBot(rb.botId);
                          return DropdownMenuItem(
                            value: rb.botId,
                            child: Text(b?.name ?? rb.botId),
                          );
                        }),
                      ],
                      onChanged: (val) =>
                          store.setAppWriterBot(app.appId, val),
                    ),
                  ],
                ),
              ],
            ),
          );
        }),
      if (admin)
        _SettingCard(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Text(
                '+ 添加或挂载群应用',
                style: TextStyle(
                  fontSize: 12.5,
                  fontWeight: FontWeight.w700,
                ),
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  ...availableTemplates.map(
                    (t) => OutlinedButton(
                      onPressed: () => store.mountTemplateApp(t.id),
                      style: OutlinedButton.styleFrom(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 6,
                        ),
                        minimumSize: Size.zero,
                        shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(9),
                        ),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          LinearIcon(
                            appLinearIconForKey(t.icon),
                            size: 13,
                            color: AppColors.textPrimary,
                          ),
                          const SizedBox(width: 5),
                          Text(
                            t.name,
                            style: const TextStyle(fontSize: 11.5),
                          ),
                        ],
                      ),
                    ),
                  ),
                  OutlinedButton(
                    onPressed: () =>
                        showMountWebAppDialog(context, store),
                    style: OutlinedButton.styleFrom(
                      foregroundColor: AppColors.agentAccent,
                      side: const BorderSide(
                        color: AppColors.agentBorder,
                      ),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 6,
                      ),
                      minimumSize: Size.zero,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(9),
                      ),
                    ),
                    child: const Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        LinearIcon(
                          LinearIconKind.link,
                          size: 13,
                          color: AppColors.agentAccent,
                        ),
                        SizedBox(width: 5),
                        Text(
                          '挂载外部托管应用',
                          style: TextStyle(fontSize: 11.5),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
            ],
          ),
        ),
    ];
  }
}
