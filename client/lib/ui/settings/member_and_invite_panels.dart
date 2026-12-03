part of 'room_and_bot_drawers.dart';

extension _GroupMembersSection on _GroupSettingsDrawerState {
  Widget _buildMembersCard(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final isOwner = room.isOwner(store.actorId);
    final admin = room.isAdmin(store.actorId);
    return _SettingCard(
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
