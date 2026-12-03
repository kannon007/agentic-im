part of 'chat_stream_view.dart';

/// 桌面端单次右键直出的横向白底胶囊菜单（支持左键点击外侧/ESC/滚动关闭，以及右键直接切换到另一条气泡）。
class _DesktopMessageMenuOverlay {
  static OverlayEntry? _entry;
  static PointerRoute? _pointerRoute;
  static KeyEventCallback? _keyHandler;
  static GlobalKey? _cardKey;

  static void dismiss() {
    if (_pointerRoute != null) {
      GestureBinding.instance.pointerRouter.removeGlobalRoute(_pointerRoute!);
      _pointerRoute = null;
    }
    if (_keyHandler != null) {
      HardwareKeyboard.instance.removeHandler(_keyHandler!);
      _keyHandler = null;
    }
    _cardKey = null;
    _entry?.remove();
    _entry = null;
  }

  static void show(
    BuildContext context,
    Offset globalPos,
    AppStore store,
    RoomState room,
    RoomMessage message, {
    String selectedText = '',
  }) {
    dismiss();
    final overlay = Overlay.of(context, rootOverlay: true);
    final overlayBox = overlay.context.findRenderObject() as RenderBox?;
    final overlaySize = overlayBox?.size ?? const Size(1280, 800);
    final maxPillWidth = math.min(320.0, math.max(220.0, overlaySize.width - 24));
    final double left = (globalPos.dx - maxPillWidth * 0.48)
        .clamp(12.0, math.max(12.0, overlaySize.width - maxPillWidth - 12.0))
        .toDouble();
    final double top = (globalPos.dy > 96 ? globalPos.dy - 74 : globalPos.dy + 10)
        .clamp(12.0, math.max(12.0, overlaySize.height - 96.0))
        .toDouble();

    final cardKey = GlobalKey();
    _cardKey = cardKey;

    void onGlobalPointer(PointerEvent event) {
      if (event is PointerScrollEvent) {
        dismiss();
        return;
      }
      if (event is! PointerDownEvent) return;
      final box = _cardKey?.currentContext?.findRenderObject() as RenderBox?;
      if (box != null && box.attached) {
        final rect = box.localToGlobal(Offset.zero) & box.size;
        if (rect.contains(event.position)) {
          return;
        }
      }
      dismiss();
    }

    bool onKeyEvent(KeyEvent event) {
      if (event is KeyDownEvent &&
          event.logicalKey == LogicalKeyboardKey.escape) {
        dismiss();
        return true;
      }
      return false;
    }

    _pointerRoute = onGlobalPointer;
    GestureBinding.instance.pointerRouter.addGlobalRoute(onGlobalPointer);
    _keyHandler = onKeyEvent;
    HardwareKeyboard.instance.addHandler(onKeyEvent);

    _entry = OverlayEntry(
      builder: (_) => Stack(
        children: [
          Positioned.fill(
            child: Listener(
              behavior: HitTestBehavior.translucent,
              onPointerDown: (_) => dismiss(),
              child: const SizedBox.expand(),
            ),
          ),
          Positioned(
            left: left,
            top: top,
            child: Material(
              color: Colors.transparent,
              child: ConstrainedBox(
                constraints: BoxConstraints(maxWidth: maxPillWidth),
                child: _MessageActionPill(
                  key: cardKey,
                  store: store,
                  room: room,
                  message: message,
                  selectedText: selectedText,
                  hostContext: context,
                  onDone: dismiss,
                ),
              ),
            ),
          ),
        ],
      ),
    );
    overlay.insert(_entry!);
  }
}

class _MessageActionPill extends StatelessWidget {
  const _MessageActionPill({
    super.key,
    required this.store,
    required this.room,
    required this.message,
    this.selectedText = '',
    required this.hostContext,
    required this.onDone,
  });

  final AppStore store;
  final RoomState room;
  final RoomMessage message;
  final String selectedText;
  final BuildContext hostContext;
  final VoidCallback onDone;

  @override
  Widget build(BuildContext context) {
    final isSelf = message.actorId == store.actorId;
    final canCollect = room.declarativeApps.isNotEmpty;
    final canCopy = !message.recalled && message.previewText.isNotEmpty;
    final canEdit = isSelf && !message.recalled && message.text.isNotEmpty;
    final canRecall =
        (isSelf || room.isAdmin(store.actorId)) && !message.recalled;
    final canPin = room.isAdmin(store.actorId) &&
        !room.dissolved &&
        message.seq > 0 &&
        !message.recalled;
    final isPinned = room.isMessagePinned(message.seq);
    final liked = (message.reactors['👍'] ?? const []).contains(store.actorId);

    return Container(
      key: const ValueKey('desktop_message_menu_pill'),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x1F0F172A),
            blurRadius: 16,
            offset: Offset(0, 6),
          ),
        ],
      ),
      child: Wrap(
        spacing: 4,
        runSpacing: 2,
        children: [
          _PillActionBtn(
            icon: LinearIconKind.reply,
            label: '引用',
            onTap: () {
              onDone();
              store.setReply(message.seq);
            },
          ),
          _PillActionBtn(
            icon: LinearIconKind.thumbUp,
            label: '',
            active: liked,
            onTap: () {
              onDone();
              store.toggleReaction(message.seq, '👍');
            },
          ),
          if (canCopy)
            _PillActionBtn(
              icon: LinearIconKind.copy,
              label: '复制',
              onTap: () {
                onDone();
                final trimmedSel = selectedText.trim();
                if (trimmedSel.isNotEmpty && message.text.contains(trimmedSel)) {
                  unawaited(store.copyWithToast(trimmedSel, '已复制选中内容'));
                } else {
                  final copyText = message.text.isNotEmpty
                      ? message.text
                      : message.previewText;
                  unawaited(store.copyWithToast(copyText, '已复制消息内容'));
                }
              },
            ),
          if (canEdit)
            _PillActionBtn(
              icon: LinearIconKind.edit,
              label: '编辑',
              onTap: () {
                onDone();
                if (hostContext.mounted) {
                  showEditMessageDialog(hostContext, store, message);
                }
              },
            ),
          if (canRecall)
            _PillActionBtn(
              icon: LinearIconKind.undo,
              label: '撤回',
              danger: true,
              onTap: () {
                onDone();
                unawaited(store.recallMessage(message.seq));
              },
            ),
          _PillActionBtn(
            icon: LinearIconKind.forward,
            label: '转发',
            onTap: () {
              onDone();
              if (hostContext.mounted) {
                showForwardRoomPickerDialog(hostContext, store, [message.seq]);
              }
            },
          ),
          _PillActionBtn(
            icon: LinearIconKind.checkSquare,
            label: '多选',
            onTap: () {
              onDone();
              store.toggleMultiSelect(message.seq);
            },
          ),
          if (canPin)
            _PillActionBtn(
              icon: LinearIconKind.pin,
              label: isPinned ? '取消置顶' : '置顶消息',
              active: isPinned,
              onTap: () {
                onDone();
                unawaited(
                  isPinned
                      ? store.unpinRoomMessage(message.seq)
                      : store.pinRoomMessage(message.seq),
                );
              },
            ),
          if (canCollect)
            _PillActionBtn(
              icon: LinearIconKind.sparkle,
              label: '收录',
              onTap: () {
                onDone();
                if (hostContext.mounted) {
                  triggerManualCollect(hostContext, store, room, message.seq);
                }
              },
            ),
        ],
      ),
    );
  }
}

class _PillActionBtn extends StatelessWidget {
  const _PillActionBtn({
    required this.icon,
    required this.label,
    required this.onTap,
    this.active = false,
    this.danger = false,
  });

  final LinearIconKind icon;
  final String label;
  final VoidCallback onTap;
  final bool active;
  final bool danger;

  @override
  Widget build(BuildContext context) {
    final fg = danger
        ? AppColors.dangerAccent
        : (active ? AppColors.bubbleSelf : AppColors.textSecondary);
    return InkWell(
      borderRadius: BorderRadius.circular(8),
      onTap: onTap,
      child: Padding(
        padding: EdgeInsets.symmetric(
          horizontal: label.isEmpty ? 7 : 6,
          vertical: 4,
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            LinearIcon(icon, size: 13.5, color: fg),
            if (label.isNotEmpty) ...[
              const SizedBox(width: 4),
              Text(
                label,
                style: TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w500,
                  color: danger
                      ? AppColors.dangerAccent
                      : (active ? AppColors.bubbleSelf : AppColors.textPrimary),
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }
}

Future<void> showEditMessageDialog(
  BuildContext context,
  AppStore store,
  RoomMessage message,
) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _EditMessageDialog(store: store, message: message),
  );
}

class _EditMessageDialog extends StatefulWidget {
  const _EditMessageDialog({
    required this.store,
    required this.message,
  });

  final AppStore store;
  final RoomMessage message;

  @override
  State<_EditMessageDialog> createState() => _EditMessageDialogState();
}

class _EditMessageDialogState extends State<_EditMessageDialog> {
  late final TextEditingController _ctrl;

  @override
  void initState() {
    super.initState();
    _ctrl = TextEditingController(text: widget.message.text);
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 400,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(title: '编辑消息'),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '消息内容',
            controller: _ctrl,
            hintText: '输入新的消息内容',
            autofocus: true,
            minLines: 1,
            maxLines: 5,
          ),
          const SizedBox(height: 16),
          ProtoModalFooter(
            confirmLabel: '保存修改',
            onConfirm: () {
              final nextText = _ctrl.text.trim();
              if (nextText.isEmpty) {
                widget.store.showToast('消息内容不能为空', isWarn: true);
                return;
              }
              Navigator.of(context).pop();
              unawaited(widget.store.editMessage(widget.message.seq, nextText));
            },
          ),
        ],
      ),
    );
  }
}

Future<void> showForwardRoomPickerDialog(
  BuildContext context,
  AppStore store,
  List<int> seqs, {
  bool merge = false,
}) async {
  if (seqs.isEmpty) {
    store.showToast('请先选择要转发的消息', isWarn: true);
    return;
  }
  final targets = store.visibleRooms;
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => ProtoDialogShell(
      maxWidth: 380,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          ProtoModalHeader(
            title: merge
                ? '合并转发（${seqs.length} 条）到...'
                : (seqs.length > 1
                    ? '逐条转发（${seqs.length} 条）到...'
                    : '转发消息到...'),
          ),
          const SizedBox(height: 12),
          ConstrainedBox(
            constraints: const BoxConstraints(maxHeight: 320),
            child: targets.isEmpty
                ? const Padding(
                    padding: EdgeInsets.symmetric(vertical: 20),
                    child: Text(
                      '暂无可转发的目标会话',
                      textAlign: TextAlign.center,
                      style: TextStyle(fontSize: 13, color: AppColors.textMuted),
                    ),
                  )
                : ListView.builder(
                    shrinkWrap: true,
                    itemCount: targets.length,
                    itemBuilder: (_, idx) {
                      final r = targets[idx];
                      final name = store.roomDisplayName(r);
                      final kindTag = r.type == RoomType.group
                          ? '群聊'
                          : (r.type == RoomType.dmBot ? 'Bot' : '私聊');
                      return InkWell(
                        borderRadius: BorderRadius.circular(10),
                        onTap: () {
                          Navigator.of(ctx).pop();
                          unawaited(
                            store.forwardMessagesToRoom(
                              seqs,
                              r.roomId,
                              merge: merge,
                            ),
                          );
                        },
                        child: Padding(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 8,
                            vertical: 8,
                          ),
                          child: Row(
                            children: [
                              AvatarBadge(
                                text: store.roomAvatarText(r),
                                avatarClass: store.roomAvatarClass(r),
                                avatarUrl: store.roomAvatarUrl(r),
                                size: 32,
                                isBot: r.type == RoomType.dmBot,
                              ),
                              const SizedBox(width: 10),
                              Expanded(
                                child: Text(
                                  name,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 13.5,
                                    fontWeight: FontWeight.w600,
                                    color: AppColors.textPrimary,
                                  ),
                                ),
                              ),
                              const SizedBox(width: 8),
                              Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 7,
                                  vertical: 2,
                                ),
                                decoration: BoxDecoration(
                                  color: AppColors.surfaceInput,
                                  borderRadius:
                                      BorderRadius.circular(AppRadii.pill),
                                ),
                                child: Text(
                                  kindTag,
                                  style: const TextStyle(
                                    fontSize: 11,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                              ),
                            ],
                          ),
                        ),
                      );
                    },
                  ),
          ),
        ],
      ),
    ),
  );
}

Future<void> _showMobileActionSheet(
  BuildContext context,
  AppStore store,
  RoomState room,
  RoomMessage m,
) async {
  if (m.recalled) return;
  final isSelf = m.actorId == store.actorId;
  final hasApps = room.declarativeApps.isNotEmpty;
  final canCopy = m.previewText.isNotEmpty;
  final canEdit = isSelf && m.text.isNotEmpty;
  final canRecall = isSelf || room.isAdmin(store.actorId);
  final canPin = room.isAdmin(store.actorId) && !room.dissolved && m.seq > 0;
  final isPinned = room.isMessagePinned(m.seq);
  final liked = (m.reactors['👍'] ?? const []).contains(store.actorId);
  await showModalBottomSheet<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    backgroundColor: AppColors.bgApp,
    shape: const RoundedRectangleBorder(
      borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
    ),
    builder: (ctx) => SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(14, 10, 14, 14),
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
              padding: const EdgeInsets.fromLTRB(8, 4, 8, 8),
              decoration: const BoxDecoration(
                border: Border(
                  bottom: BorderSide(color: AppColors.borderHairline),
                ),
              ),
              child: Text(
                m.previewText,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 12,
                  color: AppColors.textSecondary,
                ),
              ),
            ),
            const SizedBox(height: 6),
            _SheetActionButton(
              icon: LinearIconKind.reply,
              label: '引用回复',
              onTap: () {
                Navigator.of(ctx).pop();
                store.setReply(m.seq);
              },
            ),
            const SizedBox(height: 6),
            _SheetActionButton(
              icon: LinearIconKind.thumbUp,
              label: liked ? '取消点赞' : '点个赞',
              onTap: () {
                Navigator.of(ctx).pop();
                store.toggleReaction(m.seq, '👍');
              },
            ),
            if (canCopy) ...[
              const SizedBox(height: 6),
              _SheetActionButton(
                icon: LinearIconKind.copy,
                label: '复制',
                onTap: () {
                  Navigator.of(ctx).pop();
                  final copyText = m.text.isNotEmpty ? m.text : m.previewText;
                  unawaited(store.copyWithToast(copyText, '已复制消息内容'));
                },
              ),
            ],
            if (canEdit) ...[
              const SizedBox(height: 6),
              _SheetActionButton(
                icon: LinearIconKind.edit,
                label: '编辑',
                onTap: () {
                  Navigator.of(ctx).pop();
                  unawaited(showEditMessageDialog(context, store, m));
                },
              ),
            ],
            if (canRecall) ...[
              const SizedBox(height: 6),
              _SheetActionButton(
                icon: LinearIconKind.undo,
                label: '撤回',
                onTap: () {
                  Navigator.of(ctx).pop();
                  unawaited(store.recallMessage(m.seq));
                },
              ),
            ],
            const SizedBox(height: 6),
            _SheetActionButton(
              icon: LinearIconKind.forward,
              label: '转发',
              onTap: () {
                Navigator.of(ctx).pop();
                unawaited(
                  showForwardRoomPickerDialog(context, store, [m.seq]),
                );
              },
            ),
            const SizedBox(height: 6),
            _SheetActionButton(
              icon: LinearIconKind.checkSquare,
              label: '多选',
              onTap: () {
                Navigator.of(ctx).pop();
                store.toggleMultiSelect(m.seq);
              },
            ),
            if (canPin) ...[
              const SizedBox(height: 6),
              _SheetActionButton(
                icon: LinearIconKind.pin,
                label: isPinned ? '取消置顶' : '置顶消息',
                onTap: () {
                  Navigator.of(ctx).pop();
                  unawaited(
                    isPinned
                        ? store.unpinRoomMessage(m.seq)
                        : store.pinRoomMessage(m.seq),
                  );
                },
              ),
            ],
            if (hasApps) ...[
              const SizedBox(height: 6),
              _SheetActionButton(
                icon: LinearIconKind.sparkle,
                label: '收录到群应用',
                onTap: () {
                  Navigator.of(ctx).pop();
                  triggerManualCollect(context, store, room, m.seq);
                },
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

class _SheetActionButton extends StatelessWidget {
  const _SheetActionButton({
    required this.icon,
    required this.label,
    required this.onTap,
  });

  final LinearIconKind icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      borderRadius: BorderRadius.circular(12),
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 11),
        decoration: BoxDecoration(
          color: AppColors.surfaceSubtle,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: AppColors.borderHairline),
        ),
        child: Row(
          children: [
            LinearIcon(icon, size: 15, color: AppColors.textPrimary),
            const SizedBox(width: 8),
            Text(
              label,
              style: const TextStyle(
                fontSize: 14,
                fontWeight: FontWeight.w600,
                color: AppColors.textPrimary,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
