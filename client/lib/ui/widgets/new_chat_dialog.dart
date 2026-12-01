import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import 'avatar_badge.dart';
import 'proto_modal.dart';

Future<void> showNewGroupDialog(BuildContext context, AppStore store) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _NewGroupDialog(store: store),
  );
}

class _NewGroupDialog extends StatefulWidget {
  const _NewGroupDialog({required this.store});
  final AppStore store;

  @override
  State<_NewGroupDialog> createState() => _NewGroupDialogState();
}

class _NewGroupDialogState extends State<_NewGroupDialog> {
  final TextEditingController _controller = TextEditingController();
  final TextEditingController _inviteCodeCtrl = TextEditingController();
  final TextEditingController _dmIdCtrl = TextEditingController();
  final TextEditingController _searchUserCtrl = TextEditingController();
  final Set<String> _selectedGroupMembers = <String>{};
  int _tab = 0; // 0: 发起新群聊, 1: 好友私聊

  @override
  void initState() {
    super.initState();
    if (widget.store.liveSyncEnabled) {
      unawaited(widget.store.refreshFriends());
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    _inviteCodeCtrl.dispose();
    _dmIdCtrl.dispose();
    _searchUserCtrl.dispose();
    super.dispose();
  }

  Future<void> _showAliasDialog(
    BuildContext context,
    AppStore store,
    String userId,
    String currentAlias,
    String displayName,
  ) async {
    final saved = await showDialog<String>(
      context: context,
      barrierColor: const Color(0x470F172A),
      builder: (ctx) => _EditAliasDialog(
        displayName: displayName,
        initialAlias: currentAlias,
      ),
    );
    if (saved != null) {
      await store.setFriendAlias(userId, saved);
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    return ListenableBuilder(
      listenable: store,
      builder: (context, _) {
        final friends = store.friendsList.isNotEmpty
            ? store.friendsList.where((f) => !f.blocked).toList()
            : (!store.liveSyncEnabled
                ? store.users.values
                    .where((u) => u.id != store.actorId)
                    .map(
                      (u) => FriendEntry(
                        userId: u.id,
                        username: u.username ?? u.id,
                        displayName: u.name,
                        avatarText: u.avatarText,
                        alias: store.contactAliases[u.id],
                        blocked: store.blockedUserIds.contains(u.id),
                      ),
                    )
                    .where((f) => !f.blocked)
                    .toList()
                : const <FriendEntry>[]);
        final incoming = store.incomingFriendRequests;
        final outgoing = store.outgoingFriendRequests;
        final blocked = store.blockedUsers;
        final searchHits = store.userSearchResults;

        return ProtoDialogShell(
          maxWidth: 420,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              ProtoModalHeader(
                leading: Row(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    _DialogModeTab(
                      label: '发起新群聊',
                      active: _tab == 0,
                      onTap: () => setState(() => _tab = 0),
                    ),
                    const SizedBox(width: 8),
                    _DialogModeTab(
                      label: '好友私聊',
                      active: _tab == 1,
                      badgeCount: incoming.length,
                      onTap: () => setState(() => _tab = 1),
                    ),
                  ],
                ),
              ),
              const SizedBox(height: 12),
              if (_tab == 0) ...[
                const Text(
                  '建一个群，随后可在右上角「···」里拉入 Bot、设置群公告或生成邀请码。',
                  style: TextStyle(
                    fontSize: 12,
                    color: AppColors.textSecondary,
                    height: 1.5,
                  ),
                ),
                const SizedBox(height: 12),
                ProtoFormField(
                  label: '群名称',
                  controller: _controller,
                  hintText: '群名称，例如：设计讨论群',
                  autofocus: true,
                ),
                if (friends.isNotEmpty) ...[
                  const SizedBox(height: 12),
                  const Text(
                    '选择初始群成员（可选）',
                    style: TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                      color: Color(0xFF374151),
                    ),
                  ),
                  const SizedBox(height: 6),
                  Wrap(
                    spacing: 6,
                    runSpacing: 6,
                    children: friends.map((f) {
                      final selected =
                          _selectedGroupMembers.contains(f.userId);
                      return FilterChip(
                        label: Text(
                          f.effectiveName,
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: selected
                                ? FontWeight.w600
                                : FontWeight.w500,
                            color: selected
                                ? AppColors.bubbleSelf
                                : AppColors.textPrimary,
                          ),
                        ),
                        selected: selected,
                        showCheckmark: true,
                        checkmarkColor: AppColors.bubbleSelf,
                        backgroundColor: AppColors.surfaceSubtle,
                        selectedColor: const Color(0xFFEFF6FF),
                        side: BorderSide(
                          color: selected
                              ? AppColors.pillActiveBorder
                              : AppColors.borderHairline,
                        ),
                        shape: RoundedRectangleBorder(
                          borderRadius: BorderRadius.circular(9),
                        ),
                        onSelected: (v) {
                          setState(() {
                            if (v) {
                              _selectedGroupMembers.add(f.userId);
                            } else {
                              _selectedGroupMembers.remove(f.userId);
                            }
                          });
                        },
                      );
                    }).toList(),
                  ),
                ],
                const ProtoDivider(verticalMargin: 14),
                const Text(
                  '通过邀请码加群',
                  style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w600,
                    color: Color(0xFF374151),
                  ),
                ),
                const SizedBox(height: 6),
                Row(
                  children: [
                    Expanded(
                      child: TextField(
                        controller: _inviteCodeCtrl,
                        style: const TextStyle(fontSize: 13),
                        decoration: const InputDecoration(
                          hintText: '输入群邀请码或粘贴邀请链接',
                        ),
                      ),
                    ),
                    const SizedBox(width: 8),
                    OutlinedButton(
                      onPressed: () async {
                        final code = _inviteCodeCtrl.text.trim();
                        if (code.isEmpty) {
                          store.showToast('请输入群邀请码', isWarn: true);
                          return;
                        }
                        final ok = await store.joinRoomByInviteCode(code);
                        if (ok && context.mounted) {
                          Navigator.of(context).pop();
                        }
                      },
                      style: OutlinedButton.styleFrom(
                        foregroundColor: AppColors.bubbleSelf,
                        backgroundColor: const Color(0xFFF8FAFF),
                        side: const BorderSide(
                          color: AppColors.pillActiveBorder,
                        ),
                      ),
                      child: const Text(
                        '加入群聊',
                        style: TextStyle(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                        ),
                      ),
                    ),
                  ],
                ),
              ] else ...[
                TextField(
                  controller: _searchUserCtrl,
                  onChanged: (v) => unawaited(store.searchUsers(v)),
                  style: const TextStyle(fontSize: 13),
                  decoration: const InputDecoration(
                    hintText: '搜索用户名或 ID 添加好友',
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
                if (_searchUserCtrl.text.trim().isNotEmpty) ...[
                  const SizedBox(height: 8),
                  if (store.searchingUsers)
                    const Padding(
                      padding: EdgeInsets.symmetric(vertical: 8),
                      child: Text(
                        '搜索用户中...',
                        style: TextStyle(
                          fontSize: 12,
                          color: AppColors.textMuted,
                        ),
                      ),
                    )
                  else if (searchHits.isEmpty)
                    const Padding(
                      padding: EdgeInsets.symmetric(vertical: 8),
                      child: Text(
                        '未找到匹配用户',
                        style: TextStyle(
                          fontSize: 12,
                          color: AppColors.textMuted,
                        ),
                      ),
                    )
                  else
                    for (final u in searchHits)
                      Container(
                        margin: const EdgeInsets.only(bottom: 6),
                        padding: const EdgeInsets.symmetric(
                          horizontal: 10,
                          vertical: 7,
                        ),
                        decoration: BoxDecoration(
                          color: AppColors.surfaceSubtle,
                          borderRadius: BorderRadius.circular(10),
                          border: Border.all(
                            color: AppColors.borderHairline,
                          ),
                        ),
                        child: Row(
                          children: [
                            AvatarBadge(
                              text: u.avatarText,
                              avatarClass: 'violet',
                              size: 28,
                            ),
                            const SizedBox(width: 8),
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    u.effectiveName,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      fontSize: 12.5,
                                      fontWeight: FontWeight.w600,
                                    ),
                                  ),
                                  Text(
                                    '@${u.username.isNotEmpty ? u.username : u.userId}',
                                    style: const TextStyle(
                                      fontSize: 11,
                                      color: AppColors.textMuted,
                                    ),
                                  ),
                                ],
                              ),
                            ),
                            if (u.blocked)
                              TextButton(
                                onPressed: () =>
                                    store.setUserBlocked(u.userId, false),
                                child: const Text(
                                  '取消拉黑',
                                  style: TextStyle(fontSize: 11.5),
                                ),
                              )
                            else if (u.isFriend)
                              TextButton(
                                onPressed: () {
                                  Navigator.of(context).pop();
                                  unawaited(
                                    store.startHumanDm(
                                      u.userId,
                                      rawTargetName: u.effectiveName,
                                    ),
                                  );
                                },
                                child: const Text(
                                  '发消息',
                                  style: TextStyle(fontSize: 11.5),
                                ),
                              )
                            else if (u.pendingDirection == 'outgoing')
                              const Text(
                                '已申请',
                                style: TextStyle(
                                  fontSize: 11.5,
                                  color: AppColors.textMuted,
                                ),
                              )
                            else if (u.pendingDirection == 'incoming' &&
                                u.pendingRequestId != null)
                              TextButton(
                                onPressed: () => store.acceptFriendRequest(
                                  u.pendingRequestId!,
                                ),
                                child: const Text(
                                  '同意',
                                  style: TextStyle(fontSize: 11.5),
                                ),
                              )
                            else
                              OutlinedButton(
                                onPressed: () =>
                                    store.sendFriendRequest(u.userId),
                                style: OutlinedButton.styleFrom(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 9,
                                    vertical: 4,
                                  ),
                                  minimumSize: Size.zero,
                                  tapTargetSize:
                                      MaterialTapTargetSize.shrinkWrap,
                                ),
                                child: const Text(
                                  '加好友',
                                  style: TextStyle(fontSize: 11.5),
                                ),
                              ),
                          ],
                        ),
                      ),
                ],
                if (incoming.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Text(
                    '待处理好友申请 (${incoming.length})',
                    style: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700,
                      color: AppColors.gateAccent,
                    ),
                  ),
                  const SizedBox(height: 6),
                  for (final req in incoming)
                    Container(
                      margin: const EdgeInsets.only(bottom: 6),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 7,
                      ),
                      decoration: BoxDecoration(
                        color: AppColors.gateTint,
                        borderRadius: BorderRadius.circular(10),
                        border: Border.all(
                          color: AppColors.gateBorder,
                        ),
                      ),
                      child: Row(
                        children: [
                          AvatarBadge(
                            text: req.avatarText,
                            avatarClass: 'amber',
                            size: 26,
                          ),
                          const SizedBox(width: 8),
                          Expanded(
                            child: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  req.fromDisplayName,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 12.5,
                                    fontWeight: FontWeight.w600,
                                  ),
                                ),
                                if (req.message.isNotEmpty)
                                  Text(
                                    req.message,
                                    maxLines: 1,
                                    overflow: TextOverflow.ellipsis,
                                    style: const TextStyle(
                                      fontSize: 11,
                                      color: AppColors.textSecondary,
                                    ),
                                  ),
                              ],
                            ),
                          ),
                          TextButton(
                            onPressed: () =>
                                store.rejectFriendRequest(req.requestId),
                            style: TextButton.styleFrom(
                              foregroundColor: AppColors.textSecondary,
                              padding: const EdgeInsets.symmetric(
                                horizontal: 6,
                              ),
                              minimumSize: Size.zero,
                            ),
                            child: const Text(
                              '拒绝',
                              style: TextStyle(fontSize: 11.5),
                            ),
                          ),
                          ElevatedButton(
                            onPressed: () =>
                                store.acceptFriendRequest(req.requestId),
                            style: ElevatedButton.styleFrom(
                              backgroundColor: AppColors.bubbleSelf,
                              foregroundColor: Colors.white,
                              elevation: 0,
                              padding: const EdgeInsets.symmetric(
                                horizontal: 9,
                                vertical: 4,
                              ),
                              minimumSize: Size.zero,
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            ),
                            child: const Text(
                              '同意',
                              style: TextStyle(fontSize: 11.5),
                            ),
                          ),
                        ],
                      ),
                    ),
                ],
                if (outgoing.isNotEmpty) ...[
                  const SizedBox(height: 8),
                  Text(
                    '已发出申请 (${outgoing.length})',
                    style: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textSecondary,
                    ),
                  ),
                  const SizedBox(height: 4),
                  for (final req in outgoing)
                    Padding(
                      padding: const EdgeInsets.only(bottom: 4),
                      child: Text(
                        '• 等待 ${req.toDisplayName.isNotEmpty ? req.toDisplayName : req.toUserId} 通过',
                        style: const TextStyle(
                          fontSize: 11.5,
                          color: AppColors.textMuted,
                        ),
                      ),
                    ),
                ],
                const SizedBox(height: 10),
                Text(
                  '好友列表 (${friends.length})',
                  style: const TextStyle(
                    fontSize: 11.5,
                    fontWeight: FontWeight.w700,
                    color: AppColors.textSecondary,
                  ),
                ),
                const SizedBox(height: 6),
                if (friends.isEmpty)
                  const Padding(
                    padding: EdgeInsets.symmetric(vertical: 8),
                    child: Text(
                      '暂无好友，可通过上方搜索用户名添加，或输入 ID 发起临时私聊',
                      style: TextStyle(
                        fontSize: 12,
                        color: AppColors.textMuted,
                      ),
                    ),
                  )
                else
                  for (final f in friends)
                    Container(
                      margin: const EdgeInsets.only(bottom: 4),
                      decoration: BoxDecoration(
                        color: AppColors.surfaceSubtle,
                        borderRadius: BorderRadius.circular(10),
                        border: Border.all(
                          color: AppColors.borderHairline,
                        ),
                      ),
                      child: Row(
                        children: [
                          Expanded(
                            child: InkWell(
                              borderRadius: BorderRadius.circular(10),
                              onTap: () {
                                Navigator.of(context).pop();
                                unawaited(
                                  store.startHumanDm(
                                    f.userId,
                                    rawTargetName: f.effectiveName,
                                  ),
                                );
                              },
                              child: Padding(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 10,
                                  vertical: 8,
                                ),
                                child: Row(
                                  children: [
                                    AvatarBadge(
                                      text: f.avatarText,
                                      avatarClass: 'violet',
                                      size: 28,
                                    ),
                                    const SizedBox(width: 8),
                                    Expanded(
                                      child: Column(
                                        crossAxisAlignment:
                                            CrossAxisAlignment.start,
                                        children: [
                                          Text(
                                            f.effectiveName,
                                            maxLines: 1,
                                            overflow: TextOverflow.ellipsis,
                                            style: const TextStyle(
                                              fontSize: 13,
                                              fontWeight: FontWeight.w600,
                                            ),
                                          ),
                                          if (f.alias != null &&
                                              f.alias!.trim().isNotEmpty)
                                            Text(
                                              '昵称：${f.displayName}',
                                              style: const TextStyle(
                                                fontSize: 11,
                                                color: AppColors.textMuted,
                                              ),
                                            ),
                                        ],
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                          ),
                          PopupMenuButton<String>(
                            tooltip: '好友操作',
                            padding: EdgeInsets.zero,
                            onSelected: (action) {
                              if (action == 'alias') {
                                unawaited(
                                  _showAliasDialog(
                                    context,
                                    store,
                                    f.userId,
                                    store.contactAliases[f.userId] ??
                                        f.alias ??
                                        '',
                                    f.displayName,
                                  ),
                                );
                              } else if (action == 'block') {
                                unawaited(
                                  store.setUserBlocked(f.userId, true),
                                );
                              } else if (action == 'remove') {
                                unawaited(store.removeFriend(f.userId));
                              }
                            },
                            itemBuilder: (_) => const [
                              PopupMenuItem(
                                value: 'alias',
                                height: 36,
                                child: Text(
                                  '设置备注名',
                                  style: TextStyle(fontSize: 12.5),
                                ),
                              ),
                              PopupMenuItem(
                                value: 'block',
                                height: 36,
                                child: Text(
                                  '拉黑',
                                  style: TextStyle(fontSize: 12.5),
                                ),
                              ),
                              PopupMenuItem(
                                value: 'remove',
                                height: 36,
                                child: Text(
                                  '删除好友',
                                  style: TextStyle(
                                    fontSize: 12.5,
                                    color: AppColors.dangerAccent,
                                  ),
                                ),
                              ),
                            ],
                            child: Container(
                              width: 28,
                              height: 28,
                              margin: const EdgeInsets.only(right: 6),
                              decoration: BoxDecoration(
                                color: AppColors.bgApp,
                                borderRadius: BorderRadius.circular(8),
                                border: Border.all(
                                  color: AppColors.borderHairline,
                                ),
                              ),
                              alignment: Alignment.center,
                              child: const LinearIcon(
                                LinearIconKind.more,
                                size: 14,
                                color: AppColors.textSecondary,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                if (blocked.isNotEmpty) ...[
                  const SizedBox(height: 10),
                  Text(
                    '黑名单 (${blocked.length})',
                    style: const TextStyle(
                      fontSize: 11.5,
                      fontWeight: FontWeight.w700,
                      color: AppColors.textMuted,
                    ),
                  ),
                  const SizedBox(height: 6),
                  for (final b in blocked)
                    Container(
                      margin: const EdgeInsets.only(bottom: 4),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 6,
                      ),
                      decoration: BoxDecoration(
                        color: AppColors.dangerTint,
                        borderRadius: BorderRadius.circular(9),
                        border: Border.all(
                          color: AppColors.dangerBorder,
                        ),
                      ),
                      child: Row(
                        children: [
                          Expanded(
                            child: Text(
                              b.effectiveName,
                              style: const TextStyle(
                                fontSize: 12.5,
                                fontWeight: FontWeight.w600,
                                color: AppColors.textPrimary,
                              ),
                            ),
                          ),
                          TextButton(
                            onPressed: () =>
                                store.setUserBlocked(b.userId, false),
                            style: TextButton.styleFrom(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 8,
                              ),
                              minimumSize: Size.zero,
                            ),
                            child: const Text(
                              '取消拉黑',
                              style: TextStyle(fontSize: 11.5),
                            ),
                          ),
                        ],
                      ),
                    ),
                ],
                const SizedBox(height: 12),
                ProtoFormField(
                  label: '通过 ID 发起私聊',
                  controller: _dmIdCtrl,
                  hintText: '直接输入对方账号 ID 发起私聊（如 u_bob）',
                ),
              ],
              const SizedBox(height: 18),
              ProtoModalFooter(
                confirmLabel: _tab == 0 ? '创建' : '发起私聊',
                onConfirm: () {
                  if (_tab == 0) {
                    final name = _controller.text.trim();
                    if (name.isEmpty) {
                      widget.store.showToast('请先输入群名称', isWarn: true);
                      return;
                    }
                    Navigator.of(context).pop();
                    widget.store.createRoom(
                      name,
                      memberIds: _selectedGroupMembers.isNotEmpty
                          ? _selectedGroupMembers.toList()
                          : null,
                    );
                  } else {
                    final targetId = _dmIdCtrl.text.trim();
                    if (targetId.isEmpty) {
                      widget.store.showToast('请选择联系人或输入对方 ID', isWarn: true);
                      return;
                    }
                    Navigator.of(context).pop();
                    unawaited(widget.store.startHumanDm(targetId));
                  }
                },
              ),
            ],
          ),
        );
      },
    );
  }
}

class _DialogModeTab extends StatelessWidget {
  const _DialogModeTab({
    required this.label,
    required this.active,
    required this.onTap,
    this.badgeCount = 0,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;
  final int badgeCount;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(8),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: active ? AppColors.activeTint : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              label,
              style: TextStyle(
                fontSize: 13.5,
                fontWeight: FontWeight.w700,
                color: active ? AppColors.bubbleSelf : AppColors.textSecondary,
              ),
            ),
            if (badgeCount > 0) ...[
              const SizedBox(width: 5),
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                decoration: BoxDecoration(
                  color: AppColors.dangerAccent,
                  borderRadius: BorderRadius.circular(AppRadii.pill),
                ),
                child: Text(
                  '$badgeCount',
                  style: const TextStyle(
                    fontSize: 10,
                    fontWeight: FontWeight.w700,
                    color: Colors.white,
                  ),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

class _EditAliasDialog extends StatefulWidget {
  const _EditAliasDialog({
    required this.displayName,
    required this.initialAlias,
  });

  final String displayName;
  final String initialAlias;

  @override
  State<_EditAliasDialog> createState() => _EditAliasDialogState();
}

class _EditAliasDialogState extends State<_EditAliasDialog> {
  late final TextEditingController _ctrl;

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.initialAlias);
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 380,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          ProtoModalHeader(title: '设置备注名 · ${widget.displayName}'),
          const SizedBox(height: 14),
          ProtoFormField(
            label: '备注名',
            controller: _ctrl,
            hintText: '输入备注名（留空可恢复默认昵称）',
            autofocus: true,
          ),
          const SizedBox(height: 18),
          ProtoModalFooter(
            confirmLabel: '保存',
            onConfirm: () => Navigator.of(context).pop(_ctrl.text),
          ),
        ],
      ),
    );
  }
}
