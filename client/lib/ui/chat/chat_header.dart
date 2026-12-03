part of 'chat_stage.dart';

class _ChatHeader extends StatelessWidget {
  const _ChatHeader({
    required this.store,
    required this.room,
    required this.subtitle,
    required this.isPrivacyHighlight,
    required this.isMobile,
    required this.compactPills,
  });

  final AppStore store;
  final RoomState room;
  final String subtitle;
  final bool isPrivacyHighlight;
  final bool isMobile;
  final bool compactPills;

  @override
  Widget build(BuildContext context) {
    final appsList = room.apps.values.toList();

    return Container(
      height: 60,
      padding: EdgeInsets.symmetric(horizontal: isMobile ? 12 : 18),
      decoration: const BoxDecoration(
        color: AppColors.bgApp,
        border: Border(
          bottom: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      child: Row(
        children: [
          if (isMobile) ...[
            IconButton(
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints(minWidth: 28, minHeight: 28),
              onPressed: store.mobileBackToList,
              icon: const LinearIcon(
                LinearIconKind.back,
                size: 20,
                color: AppColors.bubbleSelf,
                strokeWidth: 2.2,
              ),
              tooltip: '返回会话列表',
            ),
            const SizedBox(width: 6),
          ],
          AvatarBadge(
            text: store.roomAvatarText(room),
            avatarClass: store.roomAvatarClass(room),
            avatarUrl: store.roomAvatarUrl(room),
            size: 34,
            isBot: room.type == RoomType.dmBot,
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  store.roomDisplayName(room),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 15,
                    fontWeight: FontWeight.w700,
                    color: AppColors.textPrimary,
                  ),
                ),
                Text(
                  isMobile
                      ? subtitle.replaceFirst(' 个 Bot 可读全群消息', ' Bot 可读全群')
                      : subtitle,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: isMobile ? 11 : 12,
                    fontWeight:
                        isPrivacyHighlight ? FontWeight.w600 : FontWeight.w400,
                    color: isPrivacyHighlight
                        ? AppColors.agentAccent
                        : AppColors.textSecondary,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              ..._buildAppPills(appsList),
              if (room.type == RoomType.group ||
                  room.type == RoomType.dmBot) ...[
                if (appsList.isNotEmpty) const SizedBox(width: 6),
                _HeaderMoreButton(
                  active: (room.type == RoomType.group &&
                          store.drawerMode == DrawerMode.groupSettings) ||
                      (room.type == RoomType.dmBot &&
                          store.drawerMode == DrawerMode.botProfile),
                  tooltip: room.type == RoomType.group
                      ? '群设置与 Bot 权限'
                      : 'Bot 资料与安全设置',
                  onTap: () {
                    if (room.type == RoomType.group) {
                      if (store.drawerMode == DrawerMode.groupSettings) {
                        store.closeDrawer();
                      } else {
                        store.openGroupSettingsDrawer();
                      }
                    } else {
                      if (store.drawerMode == DrawerMode.botProfile) {
                        store.closeDrawer();
                      } else {
                        store.openBotProfileDrawer();
                      }
                    }
                  },
                ),
              ],
            ],
          ),
        ],
      ),
    );
  }

  List<Widget> _buildAppPills(List<AppSpec> appsList) {
    if (appsList.isEmpty) return const <Widget>[];
    if (appsList.length == 1) {
      final app = appsList.first;
      final countLabel = app.isExternalWeb
          ? '外部'
          : '${(room.entities[app.appId] ?? const <AppEntity>[]).where((e) => !e.isExpired).length}';
      final isActive =
          store.drawerMode == DrawerMode.app && store.activeAppId == app.appId;
      return [
        _AppHeaderPill(
          icon: appLinearIconForKey(app.icon),
          label: app.name,
          countLabel: countLabel,
          active: isActive,
          compact: isMobile,
          onTap: () =>
              isActive ? store.closeDrawer() : store.openAppDrawer(app.appId),
        ),
      ];
    }

    if (compactPills) {
      final isAnyOpen = store.drawerMode == DrawerMode.app;
      final targetAppId = (store.activeAppId != null &&
              room.apps.containsKey(store.activeAppId))
          ? store.activeAppId!
          : appsList.first.appId;
      return [
        _AppHeaderPill(
          icon: LinearIconKind.apps,
          label: '应用',
          countLabel: '${appsList.length}',
          active: isAnyOpen,
          compact: true,
          onTap: () =>
              isAnyOpen ? store.closeDrawer() : store.openAppDrawer(targetAppId),
        ),
      ];
    }

    final pills = <Widget>[];
    for (final app in appsList.take(2)) {
      final countLabel = app.isExternalWeb
          ? '外部'
          : '${(room.entities[app.appId] ?? const <AppEntity>[]).where((e) => !e.isExpired).length}';
      final isActive =
          store.drawerMode == DrawerMode.app && store.activeAppId == app.appId;
      if (pills.isNotEmpty) pills.add(const SizedBox(width: 6));
      pills.add(
        _AppHeaderPill(
          icon: appLinearIconForKey(app.icon),
          label: app.name,
          countLabel: countLabel,
          active: isActive,
          compact: false,
          onTap: () =>
              isActive ? store.closeDrawer() : store.openAppDrawer(app.appId),
        ),
      );
    }

    if (appsList.length >= 3) {
      final activeIdx =
          appsList.indexWhere((a) => a.appId == store.activeAppId);
      final isOverflowActive =
          store.drawerMode == DrawerMode.app && activeIdx >= 2;
      pills.add(const SizedBox(width: 6));
      pills.add(
        _AppHeaderPill(
          icon: LinearIconKind.apps,
          label: '全部',
          countLabel: '${appsList.length}',
          active: isOverflowActive,
          compact: false,
          onTap: () => isOverflowActive
              ? store.closeDrawer()
              : store.openAppDrawer(appsList[2].appId),
        ),
      );
    }
    return pills;
  }
}

class _AppHeaderPill extends StatelessWidget {
  const _AppHeaderPill({
    required this.icon,
    required this.label,
    required this.countLabel,
    required this.active,
    required this.compact,
    required this.onTap,
  });

  final LinearIconKind icon;
  final String label;
  final String countLabel;
  final bool active;
  final bool compact;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        height: 30,
        padding: EdgeInsets.symmetric(horizontal: compact ? 9 : 11),
        decoration: BoxDecoration(
          color: active ? AppColors.pillActiveBg : AppColors.bgApp,
          borderRadius: BorderRadius.circular(AppRadii.pill),
          border: Border.all(
            color: active
                ? AppColors.pillActiveBorder
                : AppColors.borderHairline,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            LinearIcon(
              icon,
              size: 14,
              color: active ? AppColors.bubbleSelf : AppColors.textPrimary,
            ),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                fontSize: compact ? 11.5 : 12,
                fontWeight: FontWeight.w600,
                color: active ? AppColors.bubbleSelf : AppColors.textPrimary,
              ),
            ),
            const SizedBox(width: 5),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
              decoration: BoxDecoration(
                color: active
                    ? const Color(0xFFDBEAFE)
                    : AppColors.surfaceInput,
                borderRadius: BorderRadius.circular(99),
              ),
              child: Text(
                countLabel,
                style: TextStyle(
                  fontSize: 11,
                  fontWeight: FontWeight.w700,
                  color: active
                      ? AppColors.bubbleSelf
                      : AppColors.textSecondary,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _HeaderMoreButton extends StatelessWidget {
  const _HeaderMoreButton({
    required this.active,
    required this.tooltip,
    required this.onTap,
  });

  final bool active;
  final String tooltip;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(99),
        child: Container(
          width: 30,
          height: 30,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: active ? AppColors.pillActiveBg : AppColors.bgApp,
            border: Border.all(
              color: active
                  ? AppColors.pillActiveBorder
                  : AppColors.borderHairline,
            ),
          ),
          alignment: Alignment.center,
          child: LinearIcon(
            LinearIconKind.more,
            size: 16,
            color: active ? AppColors.bubbleSelf : AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

class _MultiSelectBar extends StatelessWidget {
  const _MultiSelectBar({
    required this.store,
    required this.isMobile,
  });

  final AppStore store;
  final bool isMobile;

  @override
  Widget build(BuildContext context) {
    final count = store.selectedMessageSeqs.length;
    final seqs = store.selectedMessageSeqs.toList();
    return Container(
      margin: EdgeInsets.fromLTRB(
        isMobile ? 10 : 18,
        6,
        isMobile ? 10 : 18,
        isMobile ? 12 : 14,
      ),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x0D0F172A),
            blurRadius: 10,
            offset: Offset(0, 2),
          ),
        ],
      ),
      child: Wrap(
        spacing: 8,
        runSpacing: 8,
        alignment: WrapAlignment.spaceBetween,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Text(
            '已选 $count 条消息',
            style: const TextStyle(
              fontSize: 13,
              fontWeight: FontWeight.w600,
              color: AppColors.textPrimary,
            ),
          ),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              OutlinedButton(
                onPressed: count > 0
                    ? () => showForwardRoomPickerDialog(
                          context,
                          store,
                          seqs,
                          merge: false,
                        )
                    : null,
                style: OutlinedButton.styleFrom(
                  foregroundColor: AppColors.bubbleSelf,
                  side: const BorderSide(color: AppColors.pillActiveBorder),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                  ),
                ),
                child: const Text(
                  '逐条转发',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: 8),
              ElevatedButton(
                onPressed: count > 0
                    ? () => showForwardRoomPickerDialog(
                          context,
                          store,
                          seqs,
                          merge: true,
                        )
                    : null,
                style: ElevatedButton.styleFrom(
                  backgroundColor: AppColors.bubbleSelf,
                  foregroundColor: Colors.white,
                  elevation: 0,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                  ),
                ),
                child: const Text(
                  '合并转发',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: 8),
              TextButton(
                onPressed: store.exitMultiSelect,
                style: TextButton.styleFrom(
                  foregroundColor: AppColors.textSecondary,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 10,
                    vertical: 6,
                  ),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                child: const Text(
                  '取消',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
            ],
          ),
        ],
      ),
    );
  }
}
