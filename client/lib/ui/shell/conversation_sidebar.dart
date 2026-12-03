part of 'open_im_shell.dart';

class _RoomSidebar extends StatefulWidget {
  const _RoomSidebar({required this.store, required this.isMobile});

  final AppStore store;
  final bool isMobile;

  @override
  State<_RoomSidebar> createState() => _RoomSidebarState();
}

class _RoomSidebarState extends State<_RoomSidebar> {
  final TextEditingController _searchCtrl = TextEditingController();

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  void _openMobileAccountSheet(BuildContext context, AppStore store) {
    showModalBottomSheet<void>(
      context: context,
      barrierColor: const Color(0x470F172A),
      backgroundColor: AppColors.bgApp,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetCtx) {
        return SafeArea(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(16, 10, 16, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Center(
                  child: Container(
                    width: 36,
                    height: 4,
                    margin: const EdgeInsets.only(bottom: 12),
                    decoration: BoxDecoration(
                      color: const Color(0xFFD1D5DB),
                      borderRadius: BorderRadius.circular(2),
                    ),
                  ),
                ),
                _AccountMenuContent(
                  store: store,
                  onEditProfileTap: () {
                    Navigator.of(sheetCtx).pop();
                    unawaited(showEditProfileDialog(context, store));
                  },
                  onChangePasswordTap: () {
                    Navigator.of(sheetCtx).pop();
                    unawaited(showChangePasswordDialog(context, store));
                  },
                  onManageTap: () {
                    Navigator.of(sheetCtx).pop();
                    store.switchRailTab(RailTab.assistant);
                  },
                  onLogoutTap: () {
                    Navigator.of(sheetCtx).pop();
                    unawaited(store.logoutAccount());
                  },
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final q = store.searchQuery.trim().toLowerCase();
    final user = store.currentUser;

    return Container(
      width: widget.isMobile ? double.infinity : 280,
      decoration: BoxDecoration(
        color: AppColors.bgSidebar,
        border: widget.isMobile
            ? null
            : const Border(
                right: BorderSide(color: AppColors.borderHairline),
              ),
      ),
      child: Column(
        children: [
          Container(
            height: 60,
            padding: const EdgeInsets.symmetric(horizontal: 14),
            child: Row(
              children: [
                if (widget.isMobile) ...[
                  Tooltip(
                    message: '当前账号',
                    child: InkWell(
                      onTap: () => _openMobileAccountSheet(context, store),
                      customBorder: const CircleBorder(),
                      child: AvatarBadge(
                        text: user.avatarText,
                        avatarClass: user.avatarClass,
                        avatarUrl: user.avatarUrl,
                        size: 32,
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                ],
                Expanded(
                  child: Container(
                    height: 36,
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceInput,
                      borderRadius: BorderRadius.circular(AppRadii.pill),
                    ),
                    child: Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.search,
                          size: 14,
                          color: AppColors.textMuted,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: TextField(
                            controller: _searchCtrl,
                            onChanged: store.setSearchQuery,
                            style: const TextStyle(
                              fontSize: 13,
                              color: AppColors.textPrimary,
                            ),
                            decoration: const InputDecoration(
                              hintText: '搜索好友、群聊或聊天记录',
                              hintStyle: TextStyle(
                                fontSize: 13,
                                color: AppColors.textMuted,
                              ),
                              filled: false,
                              border: InputBorder.none,
                              enabledBorder: InputBorder.none,
                              focusedBorder: InputBorder.none,
                              disabledBorder: InputBorder.none,
                              isDense: true,
                              contentPadding: EdgeInsets.zero,
                            ),
                          ),
                        ),
                        if (store.searchQuery.isNotEmpty)
                          InkWell(
                            borderRadius: BorderRadius.circular(99),
                            onTap: () {
                              _searchCtrl.clear();
                              store.setSearchQuery('');
                            },
                            child: const Padding(
                              padding: EdgeInsets.all(4),
                              child: LinearIcon(
                                LinearIconKind.close,
                                size: 12,
                                color: AppColors.textMuted,
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Tooltip(
                  message: '发起新群聊',
                  child: InkWell(
                    onTap: () => showNewGroupDialog(context, store),
                    borderRadius: BorderRadius.circular(99),
                    child: Container(
                      width: 34,
                      height: 34,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: AppColors.bgApp,
                        border: Border.all(color: AppColors.borderHairline),
                      ),
                      alignment: Alignment.center,
                      child: const LinearIcon(
                        LinearIconKind.plus,
                        size: 16,
                        color: AppColors.textSecondary,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 8),
            child: Row(
              children: [
                _FilterChip(
                  label: '全部',
                  active: store.sidebarFilter == SidebarFilter.all,
                  onTap: () => store.setSidebarFilter(SidebarFilter.all),
                ),
                const SizedBox(width: 6),
                _FilterChip(
                  label: '未读',
                  active: store.sidebarFilter == SidebarFilter.unread,
                  onTap: () => store.setSidebarFilter(SidebarFilter.unread),
                ),
                const SizedBox(width: 6),
                _FilterChip(
                  label: '我的 Bot',
                  active: store.sidebarFilter == SidebarFilter.bots,
                  onTap: () => store.setSidebarFilter(SidebarFilter.bots),
                ),
              ],
            ),
          ),
          Expanded(
            child: _buildList(store, q),
          ),
        ],
      ),
    );
  }

  Widget _buildList(AppStore store, String q) {
    if (store.sidebarFilter == SidebarFilter.bots) {
      final bots = store.myBots
          .where((b) => q.isEmpty || b.name.toLowerCase().contains(q))
          .toList();
      if (bots.isEmpty) {
        return const Center(
          child: Text(
            '暂无匹配 Bot\n可前往「助手与托管」创建一个',
            textAlign: TextAlign.center,
            style: TextStyle(
              fontSize: 12.5,
              color: AppColors.textMuted,
              height: 1.6,
            ),
          ),
        );
      }
      return ListView.builder(
        padding: const EdgeInsets.fromLTRB(8, 2, 8, 12),
        itemCount: bots.length,
        itemBuilder: (context, index) {
          final b = bots[index];
          final dmRoom = store.rooms.values
              .where((r) => r.type == RoomType.dmBot && r.botId == b.botId)
              .firstOrNull;
          final lastMsg =
              dmRoom != null && dmRoom.messages.isNotEmpty
                  ? dmRoom.messages.last
                  : null;
          final preview = lastMsg != null
              ? lastMsg.previewText
              : (b.online ? '点击发起 1v1 私聊' : '等待凭密钥连入外部程序');
          final time = dmRoom != null
              ? dmRoom.timeLabel
              : (b.enabled ? (b.online ? '在线' : '待接入') : '已停用');
          final isActive =
              !widget.isMobile && dmRoom?.roomId == store.activeRoomId;

          return _RoomListItem(
            avatarText: b.avatarText,
            avatarClass: b.avatarClass,
            isBot: true,
            showOnlineDot: true,
            online: b.enabled && b.online,
            name: b.name,
            timeLabel: time,
            preview: preview,
            unread: 0,
            active: isActive,
            onTap: () => store.openBotDm(b.botId),
          );
        },
      );
    }

    final visible = store.visibleRooms.where((r) {
      final name = store.roomDisplayName(r);
      if (q.isNotEmpty && !name.toLowerCase().contains(q)) return false;
      if (store.sidebarFilter == SidebarFilter.unread && r.unread == 0) {
        return false;
      }
      return true;
    }).toList();

    if (q.isNotEmpty) {
      final hits = store.messageSearchResults;
      return ListView(
        padding: const EdgeInsets.fromLTRB(8, 2, 8, 14),
        children: [
          const Padding(
            padding: EdgeInsets.fromLTRB(10, 6, 10, 4),
            child: Text(
              '会话匹配',
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w700,
                color: AppColors.textMuted,
              ),
            ),
          ),
          if (visible.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              child: Text(
                '无匹配会话',
                style: TextStyle(fontSize: 12, color: AppColors.textMuted),
              ),
            )
          else
            for (final r in visible)
              _RoomListItem(
                avatarText: store.roomAvatarText(r),
                avatarClass: store.roomAvatarClass(r),
                avatarUrl: store.roomAvatarUrl(r),
                isBot: r.type == RoomType.dmBot,
                showOnlineDot: store.isRoomOnline(r) || r.type == RoomType.dmBot,
                online: store.isRoomOnline(r),
                name: store.roomDisplayName(r),
                timeLabel: r.timeLabel,
                preview: r.messages.isNotEmpty
                    ? r.messages.last.previewText
                    : '暂无消息',
                draftText: store.composerDraftForRoom(r.roomId),
                unread: r.unread,
                pinned: r.pinned,
                muted: r.muted,
                active: !widget.isMobile && r.roomId == store.activeRoomId,
                onTap: () => store.selectRoom(r.roomId),
                onTogglePin: () => unawaited(store.toggleRoomPinned(r.roomId)),
                onToggleMute: () => unawaited(store.toggleRoomMuted(r.roomId)),
              ),
          const Padding(
            padding: EdgeInsets.fromLTRB(10, 12, 10, 4),
            child: Text(
              '聊天记录',
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w700,
                color: AppColors.textMuted,
              ),
            ),
          ),
          if (store.searchingMessages && hits.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              child: Text(
                '正在搜索聊天记录...',
                style: TextStyle(fontSize: 12, color: AppColors.textMuted),
              ),
            )
          else if (hits.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              child: Text(
                '无匹配聊天记录',
                style: TextStyle(fontSize: 12, color: AppColors.textMuted),
              ),
            )
          else
            for (final hit in hits)
              _SearchHitItem(
                hit: hit,
                onTap: () => unawaited(store.openSearchResult(hit)),
              ),
        ],
      );
    }

    if (visible.isEmpty) {
      return Center(
        child: Text(
          store.sidebarFilter == SidebarFilter.unread
              ? '没有未读消息'
              : '没有匹配的会话',
          style: const TextStyle(fontSize: 12.5, color: AppColors.textMuted),
        ),
      );
    }

    return ListView.builder(
      padding: const EdgeInsets.fromLTRB(8, 2, 8, 12),
      itemCount: visible.length,
      itemBuilder: (context, index) {
        final r = visible[index];
        final lastMsg = r.messages.isNotEmpty ? r.messages.last : null;
        final preview = lastMsg != null ? lastMsg.previewText : '暂无消息';
        final isActive = !widget.isMobile && r.roomId == store.activeRoomId;
        final isBotDm = r.type == RoomType.dmBot;

        return _RoomListItem(
          avatarText: store.roomAvatarText(r),
          avatarClass: store.roomAvatarClass(r),
          avatarUrl: store.roomAvatarUrl(r),
          isBot: isBotDm,
          showOnlineDot: store.isRoomOnline(r) || isBotDm,
          online: store.isRoomOnline(r),
          name: store.roomDisplayName(r),
          timeLabel: r.timeLabel,
          preview: preview,
          draftText: store.composerDraftForRoom(r.roomId),
          unread: r.unread,
          pinned: r.pinned,
          muted: r.muted,
          active: isActive,
          onTap: () => store.selectRoom(r.roomId),
          onTogglePin: () => unawaited(store.toggleRoomPinned(r.roomId)),
          onToggleMute: () => unawaited(store.toggleRoomMuted(r.roomId)),
        );
      },
    );
  }
}

class _FilterChip extends StatelessWidget {
  const _FilterChip({
    required this.label,
    required this.active,
    required this.onTap,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
        decoration: BoxDecoration(
          color: active ? AppColors.activeTint : Colors.transparent,
          borderRadius: BorderRadius.circular(AppRadii.pill),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: active ? AppColors.bubbleSelf : AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

class _SearchHitItem extends StatelessWidget {
  const _SearchHitItem({
    required this.hit,
    required this.onTap,
  });

  final MessageSearchResult hit;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final roomLabel = hit.roomName.isNotEmpty ? hit.roomName : hit.roomId;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(10),
      child: Container(
        margin: const EdgeInsets.only(bottom: 2),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(10),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    roomLabel,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 12.5,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textPrimary,
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                Text(
                  hit.actorName,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 11,
                    color: AppColors.textMuted,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 2),
            Text(
              hit.text,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 12,
                color: AppColors.textSecondary,
                height: 1.35,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
