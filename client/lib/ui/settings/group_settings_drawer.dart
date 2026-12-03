part of 'room_and_bot_drawers.dart';

/// Group Settings & Bot Permissions drawer (`群设置与 Bot 权限`).
/// Strictly enforces read-only view for non-admin members.
class GroupSettingsDrawer extends StatefulWidget {
  const GroupSettingsDrawer({
    super.key,
    required this.store,
    required this.room,
  });

  final AppStore store;
  final RoomState room;

  @override
  State<GroupSettingsDrawer> createState() => _GroupSettingsDrawerState();
}

class _GroupSettingsDrawerState extends State<GroupSettingsDrawer> {
  bool _confirmLeave = false;
  bool _confirmDissolve = false;

  Future<void> _showEditGroupProfileDialog(
    BuildContext context,
    AppStore store,
    RoomState room,
  ) async {
    await showDialog<void>(
      context: context,
      barrierColor: const Color(0x470F172A),
      builder: (ctx) => _EditGroupProfileDialog(store: store, room: room),
    );
  }

  Future<void> _showInviteMembersDialog(
    BuildContext context,
    AppStore store,
    RoomState room,
  ) async {
    await showDialog<void>(
      context: context,
      barrierColor: const Color(0x470F172A),
      builder: (ctx) => _InviteMembersDialog(store: store, room: room),
    );
  }

  Future<void> _confirmTransferOwner(
    BuildContext context,
    AppStore store,
    RoomState room,
    String targetUserId,
  ) async {
    final targetName = store.userDisplayName(targetUserId);
    final ok = await showDialog<bool>(
      context: context,
      barrierColor: const Color(0x470F172A),
      builder: (ctx) => ProtoDialogShell(
        maxWidth: 380,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const ProtoModalHeader(title: '转让群主'),
            const SizedBox(height: 10),
            Text(
              '确认将群主身份转让给「$targetName」？转让后你将变为普通管理员。',
              style: const TextStyle(
                fontSize: 12.5,
                color: AppColors.textSecondary,
                height: 1.5,
              ),
            ),
            const SizedBox(height: 18),
            ProtoModalFooter(
              onCancel: () => Navigator.of(ctx).pop(false),
              confirmLabel: '确认转让',
              isDanger: true,
              onConfirm: () => Navigator.of(ctx).pop(true),
            ),
          ],
        ),
      ),
    );
    if (ok == true) {
      await store.transferRoomOwnership(room.roomId, targetUserId);
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final isOwner = room.isOwner(store.actorId);
    final admin = room.isAdmin(store.actorId);

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _DrawerHeaderBar(
          title: '群设置与 Bot 权限',
          subtitle: '管理群资料、成员权限、Bot 消息范围与群应用',
          onClose: store.closeDrawer,
        ),
        Expanded(
          child: ColoredBox(
            color: AppColors.bgSidebar,
            child: ListView(
              padding: const EdgeInsets.all(14),
              children: [
                if (room.dissolved)
                  Container(
                    margin: const EdgeInsets.only(bottom: 10),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 11,
                      vertical: 8,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.dangerTint,
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: AppColors.dangerBorder),
                    ),
                    child: const Text(
                      '该群聊已解散，群内消息与配置已锁定为只读',
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: AppColors.dangerAccent,
                      ),
                    ),
                  )
                else if (!admin)
                  Container(
                    margin: const EdgeInsets.only(bottom: 10),
                    padding: const EdgeInsets.symmetric(
                      horizontal: 11,
                      vertical: 8,
                    ),
                    decoration: BoxDecoration(
                      color: const Color(0xFFFEF3C7),
                      borderRadius: BorderRadius.circular(10),
                      border: Border.all(color: AppColors.gateBorder),
                    ),
                    child: const Text(
                      '当前为普通成员视角，仅群主可调整 Bot 权限与群应用（以下内容只读透明可见）',
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: Color(0xFF92400E),
                      ),
                    ),
                  ),
                _SettingCard(
                  child: Column(
                    children: [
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
                        padding: EdgeInsets.symmetric(vertical: 8),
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
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Row(
                        children: [
                          AvatarBadge(
                            text: room.avatarText,
                            avatarClass: room.avatarClass,
                            avatarUrl: room.avatarUrl,
                            size: 36,
                          ),
                          const SizedBox(width: 10),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  room.name,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 14,
                                    fontWeight: FontWeight.w700,
                                  ),
                                ),
                                Text(
                                  room.announcement.trim().isNotEmpty
                                      ? '公告：${room.announcement.trim()}'
                                      : '暂无群公告',
                                  maxLines: 2,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 11.5,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                              ],
                            ),
                          ),
                          if (admin && !room.dissolved) ...[
                            const SizedBox(width: 6),
                            _SmallActionBtn(
                              label: '编辑群资料',
                              onTap: () => unawaited(
                                _showEditGroupProfileDialog(context, store, room),
                              ),
                            ),
                          ],
                        ],
                      ),
                      if (admin && !room.dissolved) ...[
                        const Padding(
                          padding: EdgeInsets.symmetric(vertical: 8),
                          child: Divider(height: 1),
                        ),
                        Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  const Text(
                                    '群邀请码',
                                    style: TextStyle(
                                      fontSize: 12,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                  const SizedBox(height: 2),
                                  if (room.inviteCode.isNotEmpty)
                                    HttpSafeSelectionArea(
                                      onCopied: (_) =>
                                          store.showToast('已复制选中内容'),
                                      child: Text(
                                        room.inviteCode,
                                        style: const TextStyle(
                                          fontSize: 12.5,
                                          fontWeight: FontWeight.w700,
                                          fontFamily: 'monospace',
                                          color: AppColors.textPrimary,
                                        ),
                                      ),
                                    )
                                  else
                                    const Text(
                                      '尚未生成，生成后可复制邀请链接或邀请码直接加群',
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                      style: TextStyle(
                                        fontSize: 11,
                                        color: AppColors.textSecondary,
                                      ),
                                    ),
                                ],
                              ),
                            ),
                            if (room.inviteCode.isNotEmpty) ...[
                              _SmallActionBtn(
                                label: '复制',
                                onTap: () => unawaited(
                                  store.copyWithToast(
                                    room.inviteCode,
                                    '已复制群邀请码',
                                  ),
                                ),
                              ),
                              const SizedBox(width: 5),
                            ],
                            _SmallActionBtn(
                              label: room.inviteCode.isNotEmpty ? '刷新' : '生成邀请码',
                              primary: true,
                              onTap: () => unawaited(
                                store.generateRoomInviteCode(room.roomId),
                              ),
                            ),
                          ],
                        ),
                        if (room.inviteCode.isNotEmpty) ...[
                          const SizedBox(height: 8),
                          Container(
                            width: double.infinity,
                            padding: const EdgeInsets.symmetric(
                              horizontal: 10,
                              vertical: 8,
                            ),
                            decoration: BoxDecoration(
                              color: const Color(0xFFF8FAFC),
                              borderRadius: BorderRadius.circular(8),
                              border: Border.all(
                                color: AppColors.borderHairline,
                              ),
                            ),
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Row(
                                  mainAxisAlignment:
                                      MainAxisAlignment.spaceBetween,
                                  children: [
                                    const Text(
                                      '群邀请链接',
                                      style: TextStyle(
                                        fontSize: 11,
                                        fontWeight: FontWeight.w600,
                                        color: AppColors.textSecondary,
                                      ),
                                    ),
                                    _SmallActionBtn(
                                      label: '复制链接',
                                      primary: true,
                                      onTap: () => unawaited(
                                        store.copyWithToast(
                                          store.buildRoomInviteLink(
                                            room.inviteCode,
                                          ),
                                          '已复制群邀请链接',
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                                const SizedBox(height: 4),
                                HttpSafeSelectionArea(
                                  onCopied: (_) => store.showToast('已复制选中内容'),
                                  child: Text(
                                    store.buildRoomInviteLink(room.inviteCode),
                                    style: const TextStyle(
                                      fontSize: 11.5,
                                      fontFamily: 'monospace',
                                      color: AppColors.textPrimary,
                                      height: 1.35,
                                    ),
                                  ),
                                ),
                              ],
                            ),
                          ),
                        ],
                      ],
                    ],
                  ),
                ),
                _buildMembersCard(context),
                ..._buildBotsAndPrivacySection(context),
                ..._buildAppsAuthSection(context),
                const _SectionLabel('群生命周期'),
                _SettingCard(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      if (!isOwner || room.dissolved)
                        Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            const Expanded(
                              child: Text(
                                '退出后将不再接收该群聊新消息',
                                style: TextStyle(
                                  fontSize: 12.5,
                                  color: AppColors.textSecondary,
                                ),
                              ),
                            ),
                            const SizedBox(width: 8),
                            ElevatedButton(
                              onPressed: () {
                                if (!_confirmLeave) {
                                  setState(() => _confirmLeave = true);
                                  return;
                                }
                                setState(() => _confirmLeave = false);
                                unawaited(store.leaveRoom(room.roomId));
                              },
                              style: ElevatedButton.styleFrom(
                                backgroundColor: _confirmLeave
                                    ? AppColors.dangerAccent
                                    : AppColors.bgApp,
                                foregroundColor: _confirmLeave
                                    ? Colors.white
                                    : AppColors.dangerAccent,
                                elevation: 0,
                                side: _confirmLeave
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
                                _confirmLeave ? '确认退出？' : '退出群聊',
                                style: const TextStyle(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                          ],
                        )
                      else
                        Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            const Expanded(
                              child: Text(
                                '解散后所有成员将无法再发送新消息（历史可只读）',
                                style: TextStyle(
                                  fontSize: 12.5,
                                  color: AppColors.textSecondary,
                                ),
                              ),
                            ),
                            const SizedBox(width: 8),
                            ElevatedButton(
                              onPressed: () {
                                if (!_confirmDissolve) {
                                  setState(() => _confirmDissolve = true);
                                  return;
                                }
                                setState(() => _confirmDissolve = false);
                                unawaited(store.dissolveRoom(room.roomId));
                              },
                              style: ElevatedButton.styleFrom(
                                backgroundColor: _confirmDissolve
                                    ? AppColors.dangerAccent
                                    : AppColors.bgApp,
                                foregroundColor: _confirmDissolve
                                    ? Colors.white
                                    : AppColors.dangerAccent,
                                elevation: 0,
                                side: _confirmDissolve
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
                                _confirmDissolve ? '确认解散？' : '解散群聊',
                                style: const TextStyle(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                            ),
                          ],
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
