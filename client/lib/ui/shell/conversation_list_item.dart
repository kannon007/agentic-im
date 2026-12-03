part of 'open_im_shell.dart';

class _RoomListItem extends StatefulWidget {
  const _RoomListItem({
    required this.avatarText,
    required this.avatarClass,
    this.avatarUrl,
    required this.isBot,
    required this.showOnlineDot,
    required this.online,
    required this.name,
    required this.timeLabel,
    required this.preview,
    this.draftText,
    required this.unread,
    this.pinned = false,
    this.muted = false,
    required this.active,
    required this.onTap,
    this.onTogglePin,
    this.onToggleMute,
  });

  final String avatarText;
  final String avatarClass;
  final String? avatarUrl;
  final bool isBot;
  final bool showOnlineDot;
  final bool online;
  final String name;
  final String timeLabel;
  final String preview;
  final String? draftText;
  final int unread;
  final bool pinned;
  final bool muted;
  final bool active;
  final VoidCallback onTap;
  final VoidCallback? onTogglePin;
  final VoidCallback? onToggleMute;

  @override
  State<_RoomListItem> createState() => _RoomListItemState();
}

class _RoomListItemState extends State<_RoomListItem> {
  bool _hovered = false;

  void _showContextSheet(BuildContext context) {
    if (widget.onTogglePin == null && widget.onToggleMute == null) return;
    showModalBottomSheet<void>(
      context: context,
      barrierColor: const Color(0x470F172A),
      backgroundColor: AppColors.bgApp,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (ctx) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(14, 10, 14, 16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Center(
                child: Container(
                  width: 36,
                  height: 4,
                  margin: const EdgeInsets.only(bottom: 10),
                  decoration: BoxDecoration(
                    color: const Color(0xFFD1D5DB),
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
              Container(
                padding: const EdgeInsets.fromLTRB(8, 2, 8, 8),
                decoration: const BoxDecoration(
                  border: Border(
                    bottom: BorderSide(color: AppColors.borderHairline),
                  ),
                ),
                child: Text(
                  widget.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                    color: AppColors.textSecondary,
                  ),
                ),
              ),
              if (widget.onTogglePin != null) ...[
                const SizedBox(height: 8),
                InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: () {
                    Navigator.of(ctx).pop();
                    widget.onTogglePin!();
                  },
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 11,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceSubtle,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.pin,
                          size: 15,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 8),
                        Text(
                          widget.pinned ? '取消置顶' : '置顶会话',
                          style: const TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textPrimary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
              if (widget.onToggleMute != null) ...[
                const SizedBox(height: 6),
                InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: () {
                    Navigator.of(ctx).pop();
                    widget.onToggleMute!();
                  },
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 11,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceSubtle,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.bellOff,
                          size: 15,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 8),
                        Text(
                          widget.muted ? '取消免打扰' : '消息免打扰',
                          style: const TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textPrimary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
              const SizedBox(height: 6),
              TextButton(
                onPressed: () => Navigator.of(ctx).pop(),
                child: const Text(
                  '取消',
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.w600,
                    color: AppColors.textSecondary,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final hasMenu = widget.onTogglePin != null || widget.onToggleMute != null;
    final bgColor = widget.active
        ? AppColors.activeTint
        : (widget.pinned ? AppColors.surfaceSubtle : Colors.transparent);

    return MouseRegion(
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: InkWell(
        onTap: widget.onTap,
        onLongPress: hasMenu ? () => _showContextSheet(context) : null,
        borderRadius: BorderRadius.circular(12),
        child: Container(
          margin: const EdgeInsets.only(bottom: 2),
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: bgColor,
            borderRadius: BorderRadius.circular(12),
          ),
          child: Row(
            children: [
              AvatarBadge(
                text: widget.avatarText,
                avatarClass: widget.avatarClass,
                avatarUrl: widget.avatarUrl,
                size: 42,
                isBot: widget.isBot,
                showOnlineDot: widget.showOnlineDot,
                online: widget.online,
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Row(
                            children: [
                              if (widget.pinned) ...[
                                const LinearIcon(
                                  LinearIconKind.pin,
                                  size: 11,
                                  color: AppColors.bubbleSelf,
                                ),
                                const SizedBox(width: 4),
                              ],
                              Flexible(
                                child: Text(
                                  widget.name,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 14,
                                    fontWeight: FontWeight.w600,
                                    color: AppColors.textPrimary,
                                  ),
                                ),
                              ),
                              if (widget.isBot) ...[
                                const SizedBox(width: 5),
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 5,
                                    vertical: 1,
                                  ),
                                  decoration: BoxDecoration(
                                    color: AppColors.agentTint,
                                    borderRadius: BorderRadius.circular(5),
                                  ),
                                  child: const Text(
                                    'Bot',
                                    style: TextStyle(
                                      fontSize: 10,
                                      fontWeight: FontWeight.w700,
                                      color: AppColors.agentAccent,
                                    ),
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ),
                        const SizedBox(width: 6),
                        if (_hovered && hasMenu)
                          PopupMenuButton<String>(
                            tooltip: '会话选项',
                            padding: EdgeInsets.zero,
                            constraints: const BoxConstraints(
                              minWidth: 20,
                              minHeight: 20,
                            ),
                            onSelected: (val) {
                              if (val == 'pin') {
                                widget.onTogglePin?.call();
                              } else if (val == 'mute') {
                                widget.onToggleMute?.call();
                              }
                            },
                            itemBuilder: (_) => [
                              if (widget.onTogglePin != null)
                                PopupMenuItem(
                                  value: 'pin',
                                  height: 36,
                                  child: Text(
                                    widget.pinned ? '取消置顶' : '置顶会话',
                                    style: const TextStyle(fontSize: 12.5),
                                  ),
                                ),
                              if (widget.onToggleMute != null)
                                PopupMenuItem(
                                  value: 'mute',
                                  height: 36,
                                  child: Text(
                                    widget.muted ? '取消免打扰' : '免打扰',
                                    style: const TextStyle(fontSize: 12.5),
                                  ),
                                ),
                            ],
                            child: const Padding(
                              padding: EdgeInsets.symmetric(horizontal: 2),
                              child: LinearIcon(
                                LinearIconKind.more,
                                size: 14,
                                color: AppColors.textSecondary,
                              ),
                            ),
                          )
                        else
                          Text(
                            widget.timeLabel,
                            style: AppTypography.tabularTime,
                          ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Row(
                      children: [
                        Expanded(
                          child: (widget.draftText != null &&
                                  widget.draftText!.trim().isNotEmpty)
                              ? Row(
                                  children: [
                                    const Text(
                                      '[草稿]',
                                      style: TextStyle(
                                        fontSize: 12,
                                        fontWeight: FontWeight.w600,
                                        color: AppColors.gateAccent,
                                      ),
                                    ),
                                    Expanded(
                                      child: Text(
                                        ' ${widget.draftText!.trim()}',
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(
                                          fontSize: 12,
                                          color: AppColors.textSecondary,
                                        ),
                                      ),
                                    ),
                                  ],
                                )
                              : Text(
                                  widget.preview,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 12,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                        ),
                        if (widget.muted) ...[
                          const SizedBox(width: 5),
                          const LinearIcon(
                            LinearIconKind.bellOff,
                            size: 11.5,
                            color: AppColors.textMuted,
                          ),
                        ],
                        if (widget.unread > 0) ...[
                          const SizedBox(width: 6),
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 6,
                              vertical: 1,
                            ),
                            decoration: BoxDecoration(
                              color: widget.muted
                                  ? AppColors.textMuted
                                  : AppColors.bubbleSelf,
                              borderRadius: BorderRadius.circular(AppRadii.pill),
                            ),
                            child: Text(
                              '${widget.unread}',
                              style: const TextStyle(
                                fontSize: 11,
                                fontWeight: FontWeight.w600,
                                color: Colors.white,
                              ),
                            ),
                          ),
                        ],
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
