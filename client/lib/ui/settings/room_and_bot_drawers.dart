import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/bot_and_app_dialogs.dart';
import '../widgets/http_safe_selection_area.dart';
import '../widgets/proto_modal.dart';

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
    final myUnjoinedBots = store.myBots
        .where(
          (b) =>
              b.enabled && !room.botsInRoom.any((rb) => rb.botId == b.botId),
        )
        .toList();
    final hasManageBotInRoom =
        admin && room.botsInRoom.any((rb) => rb.appCapability == AppCapability.manage);
    final availableTemplates = kOfficialAppTemplates.values
        .where((t) => !room.apps.containsKey(t.id))
        .toList();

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
                _SettingCard(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Row(
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [
                          Text(
                            '群成员 (${room.members.length})',
                            style: const TextStyle(
                              fontSize: 12.5,
                              fontWeight: FontWeight.w700,
                            ),
                          ),
                          if (!room.dissolved)
                            _SmallActionBtn(
                              label: '+ 拉人入群',
                              primary: true,
                              onTap: () => unawaited(
                                _showInviteMembersDialog(context, store, room),
                              ),
                            ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      for (final uid in room.members) ...[
                        Padding(
                          padding: const EdgeInsets.symmetric(vertical: 4),
                          child: Row(
                            children: [
                              AvatarBadge(
                                text: store.users[uid]?.avatarText ?? '?',
                                avatarClass:
                                    store.users[uid]?.avatarClass ?? 'slate',
                                avatarUrl: store.users[uid]?.avatarUrl,
                                size: 24,
                              ),
                              const SizedBox(width: 8),
                              Expanded(
                                child: Text(
                                  store.userDisplayName(uid),
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 12.5,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                              ),
                              if (room.ownerId == uid)
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 1,
                                  ),
                                  decoration: BoxDecoration(
                                    color: AppColors.pillActiveBg,
                                    borderRadius: BorderRadius.circular(5),
                                  ),
                                  child: const Text(
                                    '群主',
                                    style: TextStyle(
                                      fontSize: 10,
                                      fontWeight: FontWeight.w700,
                                      color: AppColors.bubbleSelf,
                                    ),
                                  ),
                                )
                              else if (room.adminIds.contains(uid))
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 6,
                                    vertical: 1,
                                  ),
                                  decoration: BoxDecoration(
                                    color: AppColors.agentTint,
                                    borderRadius: BorderRadius.circular(5),
                                  ),
                                  child: const Text(
                                    '管理员',
                                    style: TextStyle(
                                      fontSize: 10,
                                      fontWeight: FontWeight.w700,
                                      color: AppColors.agentAccent,
                                    ),
                                  ),
                                ),
                              if (!room.dissolved &&
                                  uid != room.ownerId &&
                                  (isOwner ||
                                      (admin && !room.adminIds.contains(uid))))
                                PopupMenuButton<String>(
                                  tooltip: '成员管理',
                                  padding: EdgeInsets.zero,
                                  onSelected: (action) {
                                    if (action == 'toggle_admin') {
                                      unawaited(
                                        store.setMemberAdminRole(
                                          room.roomId,
                                          uid,
                                          !room.adminIds.contains(uid),
                                        ),
                                      );
                                    } else if (action == 'transfer') {
                                      unawaited(
                                        _confirmTransferOwner(
                                          context,
                                          store,
                                          room,
                                          uid,
                                        ),
                                      );
                                    } else if (action == 'kick') {
                                      unawaited(
                                        store.kickMemberFromRoom(
                                          room.roomId,
                                          uid,
                                        ),
                                      );
                                    }
                                  },
                                  itemBuilder: (_) => [
                                    if (isOwner) ...[
                                      PopupMenuItem(
                                        value: 'toggle_admin',
                                        height: 36,
                                        child: Text(
                                          room.adminIds.contains(uid)
                                              ? '取消管理员'
                                              : '设为管理员',
                                          style: const TextStyle(fontSize: 12.5),
                                        ),
                                      ),
                                      const PopupMenuItem(
                                        value: 'transfer',
                                        height: 36,
                                        child: Text(
                                          '转让群主',
                                          style: TextStyle(fontSize: 12.5),
                                        ),
                                      ),
                                    ],
                                    const PopupMenuItem(
                                      value: 'kick',
                                      height: 36,
                                      child: Text(
                                        '移出群聊',
                                        style: TextStyle(
                                          fontSize: 12.5,
                                          color: AppColors.dangerAccent,
                                        ),
                                      ),
                                    ),
                                  ],
                                  child: Container(
                                    width: 26,
                                    height: 24,
                                    decoration: BoxDecoration(
                                      color: AppColors.surfaceSubtle,
                                      borderRadius: BorderRadius.circular(7),
                                      border: Border.all(
                                        color: AppColors.borderHairline,
                                      ),
                                    ),
                                    alignment: Alignment.center,
                                    child: const LinearIcon(
                                      LinearIconKind.more,
                                      size: 13.5,
                                      color: AppColors.textSecondary,
                                    ),
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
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
                                  if (hasManageBotInRoom && app.version == 1)
                                    _SmallActionBtn(
                                      label: '升级 v2',
                                      primary: true,
                                      onTap: () =>
                                          store.upgradeAppVersion(app.appId),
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
                                  store.buildBotConnectCommand(bot),
                                  '已复制接入命令（${bot.botId}）',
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
                                '一键复制接入命令',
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

class _DrawerHeaderBar extends StatelessWidget {
  const _DrawerHeaderBar({
    required this.title,
    required this.subtitle,
    required this.onClose,
  });

  final String title;
  final String subtitle;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 10),
      decoration: const BoxDecoration(
        color: AppColors.bgApp,
        border: Border(
          bottom: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: const TextStyle(
                    fontSize: 15,
                    fontWeight: FontWeight.w700,
                    color: AppColors.textPrimary,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  subtitle,
                  style: const TextStyle(
                    fontSize: 11,
                    color: AppColors.textSecondary,
                  ),
                ),
              ],
            ),
          ),
          InkWell(
            onTap: onClose,
            borderRadius: BorderRadius.circular(AppRadii.pill),
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              decoration: BoxDecoration(
                color: AppColors.surfaceSubtle,
                borderRadius: BorderRadius.circular(AppRadii.pill),
                border: Border.all(color: AppColors.borderHairline),
              ),
              child: const LinearIcon(
                LinearIconKind.close,
                size: 13,
                color: AppColors.textSecondary,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _SettingCard extends StatelessWidget {
  const _SettingCard({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.all(13),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(12),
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

class _SectionLabel extends StatelessWidget {
  const _SectionLabel(this.text);

  final String text;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: const EdgeInsets.fromLTRB(2, 4, 2, 8),
      child: Text(
        text,
        style: const TextStyle(
          fontSize: 11,
          fontWeight: FontWeight.w700,
          color: AppColors.textMuted,
        ),
      ),
    );
  }
}

class _SmallActionBtn extends StatelessWidget {
  const _SmallActionBtn({
    required this.label,
    required this.onTap,
    this.primary = false,
    this.danger = false,
  });

  final String label;
  final VoidCallback onTap;
  final bool primary;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
        decoration: BoxDecoration(
          color: primary ? AppColors.pillActiveBg : AppColors.surfaceSubtle,
          borderRadius: BorderRadius.circular(AppRadii.pill),
          border: Border.all(
            color: primary
                ? AppColors.pillActiveBorder
                : AppColors.borderHairline,
          ),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 11,
            fontWeight: FontWeight.w600,
            color: danger
                ? AppColors.dangerAccent
                : (primary ? AppColors.bubbleSelf : AppColors.textSecondary),
          ),
        ),
      ),
    );
  }
}

class _CleanDropdown<T> extends StatelessWidget {
  const _CleanDropdown({
    required this.value,
    required this.enabled,
    required this.items,
    required this.onChanged,
  });

  final T value;
  final bool enabled;
  final List<DropdownMenuItem<T>> items;
  final ValueChanged<T?> onChanged;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 3),
      decoration: BoxDecoration(
        color: AppColors.surfaceSubtle,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: AppColors.borderHairline),
      ),
      child: DropdownButtonHideUnderline(
        child: DropdownButton<T>(
          value: value,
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
          items: items,
          onChanged: enabled ? onChanged : null,
        ),
      ),
    );
  }
}

class _EditGroupProfileDialog extends StatefulWidget {
  const _EditGroupProfileDialog({
    required this.store,
    required this.room,
  });

  final AppStore store;
  final RoomState room;

  @override
  State<_EditGroupProfileDialog> createState() =>
      _EditGroupProfileDialogState();
}

class _EditGroupProfileDialogState extends State<_EditGroupProfileDialog> {
  late final TextEditingController _nameCtrl;
  late final TextEditingController _avatarTextCtrl;
  late final TextEditingController _avatarUrlCtrl;
  late final TextEditingController _announcementCtrl;

  @override
  void initState() {
    super.initState();
    _nameCtrl = TextEditingController(text: widget.room.name);
    _avatarTextCtrl = TextEditingController(text: widget.room.avatarText);
    _avatarUrlCtrl = TextEditingController(text: widget.room.avatarUrl ?? '');
    _announcementCtrl = TextEditingController(text: widget.room.announcement);
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    _avatarTextCtrl.dispose();
    _avatarUrlCtrl.dispose();
    _announcementCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final previewName = _nameCtrl.text.trim().isNotEmpty
        ? _nameCtrl.text.trim()
        : widget.room.name;
    final previewAvatar = _avatarTextCtrl.text.trim().isNotEmpty
        ? _avatarTextCtrl.text.trim()
        : widget.room.avatarText;

    return ProtoDialogShell(
      maxWidth: 420,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(title: '编辑群资料与公告'),
          const SizedBox(height: 12),
          Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            decoration: BoxDecoration(
              color: AppColors.surfaceSubtle,
              borderRadius: BorderRadius.circular(12),
              border: Border.all(color: AppColors.borderHairline),
            ),
            child: Row(
              children: [
                AvatarBadge(
                  text: previewAvatar,
                  avatarClass: widget.room.avatarClass,
                  avatarUrl: _avatarUrlCtrl.text.trim(),
                  size: 38,
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        previewName,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: 13.5,
                          fontWeight: FontWeight.w700,
                          color: AppColors.textPrimary,
                        ),
                      ),
                      Text(
                        '${widget.room.members.length} 位成员',
                        style: const TextStyle(
                          fontSize: 11.5,
                          color: AppColors.textSecondary,
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(height: 14),
          ProtoFormField(
            label: '群名称',
            controller: _nameCtrl,
            hintText: '输入群聊名称',
            onChanged: (_) => setState(() {}),
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '群头像文字（1-2 字）',
            controller: _avatarTextCtrl,
            hintText: '例如：设计',
            maxLength: 4,
            onChanged: (_) => setState(() {}),
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '群头像链接（可选）',
            controller: _avatarUrlCtrl,
            hintText: 'https://...',
            onChanged: (_) => setState(() {}),
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '群公告',
            controller: _announcementCtrl,
            hintText: '输入群公告（置顶展示在群聊顶部）',
            minLines: 2,
            maxLines: 4,
          ),
          const SizedBox(height: 18),
          ProtoModalFooter(
            confirmLabel: '保存',
            onConfirm: () {
              final name = _nameCtrl.text;
              final avatarText = _avatarTextCtrl.text;
              final avatarUrl = _avatarUrlCtrl.text;
              final announcement = _announcementCtrl.text.trim();
              Navigator.of(context).pop();
              unawaited(
                widget.store.updateRoomProfile(
                  widget.room.roomId,
                  name: name,
                  avatarText: avatarText,
                  avatarUrl: avatarUrl,
                  announcement: announcement,
                ),
              );
            },
          ),
        ],
      ),
    );
  }
}

class _InviteMembersDialog extends StatefulWidget {
  const _InviteMembersDialog({
    required this.store,
    required this.room,
  });

  final AppStore store;
  final RoomState room;

  @override
  State<_InviteMembersDialog> createState() => _InviteMembersDialogState();
}

class _InviteMembersDialogState extends State<_InviteMembersDialog> {
  final TextEditingController _searchCtrl = TextEditingController();
  final Set<String> _selected = <String>{};

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    return ListenableBuilder(
      listenable: store,
      builder: (ctx, _) {
        final friendCandidates = store.friendsList
            .where((f) => !f.blocked && !room.members.contains(f.userId))
            .map((f) => (id: f.userId, name: f.effectiveName, avatar: f.avatarText))
            .toList();
        final userCandidates = !store.liveSyncEnabled && friendCandidates.isEmpty
            ? store.users.values
                .where((u) => u.id != store.actorId && !room.members.contains(u.id))
                .map((u) => (id: u.id, name: u.shortName, avatar: u.avatarText))
                .toList()
            : friendCandidates;
        final searchHits = _searchCtrl.text.trim().isNotEmpty
            ? store.userSearchResults
                .where((u) => !room.members.contains(u.userId) && !u.blocked)
                .map((u) => (id: u.userId, name: u.effectiveName, avatar: u.avatarText))
                .toList()
            : const <({String id, String name, String avatar})>[];

        final list = _searchCtrl.text.trim().isNotEmpty
            ? searchHits
            : userCandidates;

        return ProtoDialogShell(
          maxWidth: 400,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const ProtoModalHeader(
                title: '拉人入群',
                subtitle: '从好友列表中勾选成员，或搜索账号 ID 邀请',
              ),
              const SizedBox(height: 12),
              TextField(
                controller: _searchCtrl,
                onChanged: (v) => unawaited(store.searchUsers(v)),
                style: const TextStyle(fontSize: 13),
                decoration: const InputDecoration(
                  hintText: '搜索用户名或 ID...',
                  prefixIcon: Padding(
                    padding: EdgeInsets.all(10),
                    child: LinearIcon(
                      LinearIconKind.search,
                      size: 14,
                      color: AppColors.textMuted,
                    ),
                  ),
                  prefixIconConstraints: BoxConstraints(
                    minWidth: 34,
                    minHeight: 34,
                  ),
                ),
              ),
              const SizedBox(height: 10),
              ConstrainedBox(
                constraints: const BoxConstraints(maxHeight: 240),
                child: list.isEmpty
                    ? const Padding(
                        padding: EdgeInsets.symmetric(vertical: 28),
                        child: Text(
                          '暂无可邀请的好友或搜索结果',
                          textAlign: TextAlign.center,
                          style: TextStyle(
                            fontSize: 12,
                            color: AppColors.textMuted,
                          ),
                        ),
                      )
                    : ListView.builder(
                        shrinkWrap: true,
                        itemCount: list.length,
                        itemBuilder: (_, idx) {
                          final item = list[idx];
                          final checked = _selected.contains(item.id);
                          return Container(
                            margin: const EdgeInsets.only(bottom: 6),
                            decoration: BoxDecoration(
                              color: checked
                                  ? const Color(0xFFEFF6FF)
                                  : AppColors.surfaceSubtle,
                              borderRadius: BorderRadius.circular(10),
                              border: Border.all(
                                color: checked
                                    ? AppColors.pillActiveBorder
                                    : AppColors.borderHairline,
                              ),
                            ),
                            child: CheckboxListTile(
                              value: checked,
                              dense: true,
                              contentPadding: const EdgeInsets.symmetric(
                                horizontal: 10,
                                vertical: 1,
                              ),
                              shape: RoundedRectangleBorder(
                                borderRadius: BorderRadius.circular(10),
                              ),
                              title: Text(
                                item.name,
                                style: const TextStyle(
                                  fontSize: 13,
                                  fontWeight: FontWeight.w600,
                                ),
                              ),
                              secondary: AvatarBadge(
                                text: item.avatar,
                                avatarClass: 'violet',
                                size: 28,
                              ),
                              onChanged: (v) {
                                setState(() {
                                  if (v == true) {
                                    _selected.add(item.id);
                                  } else {
                                    _selected.remove(item.id);
                                  }
                                });
                              },
                            ),
                          );
                        },
                      ),
              ),
              const SizedBox(height: 16),
              ProtoModalFooter(
                confirmLabel: '邀请 (${_selected.length})',
                onConfirm: _selected.isEmpty
                    ? null
                    : () {
                        final ids = _selected.toList();
                        Navigator.of(context).pop();
                        unawaited(store.inviteMembersToRoom(room.roomId, ids));
                      },
              ),
            ],
          ),
        );
      },
    );
  }
}
