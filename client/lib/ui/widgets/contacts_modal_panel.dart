part of 'new_chat_dialog.dart';

class _ContactsModalPanel extends StatelessWidget {
  const _ContactsModalPanel({
    required this.store,
    required this.friends,
    required this.searchUserCtrl,
    required this.dmIdCtrl,
  });

  final AppStore store;
  final List<FriendEntry> friends;
  final TextEditingController searchUserCtrl;
  final TextEditingController dmIdCtrl;

  @override
  Widget build(BuildContext context) {
    final incoming = store.incomingFriendRequests;
    final outgoing = store.outgoingFriendRequests;
    final blocked = store.blockedUsers;
    final searchHits = store.userSearchResults;

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: searchUserCtrl,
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
        if (searchUserCtrl.text.trim().isNotEmpty) ...[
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
                        onPressed: () => store.sendFriendRequest(u.userId),
                        style: OutlinedButton.styleFrom(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 9,
                            vertical: 4,
                          ),
                          minimumSize: Size.zero,
                          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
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
                                crossAxisAlignment: CrossAxisAlignment.start,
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
                            store.contactAliases[f.userId] ?? f.alias ?? '',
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
                    onPressed: () => store.setUserBlocked(b.userId, false),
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
          controller: dmIdCtrl,
          hintText: '直接输入对方账号 ID 发起私聊',
        ),
      ],
    );
  }
}
