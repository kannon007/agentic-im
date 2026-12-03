part of 'chat_stream_view.dart';

class _InlineA2uiCard extends StatefulWidget {
  const _InlineA2uiCard({
    required this.message,
    required this.a2ui,
    required this.store,
    this.roomId,
  });

  final RoomMessage message;
  final Map<String, dynamic> a2ui;
  final AppStore? store;
  final String? roomId;

  @override
  State<_InlineA2uiCard> createState() => _InlineA2uiCardState();
}

class _InlineA2uiCardState extends State<_InlineA2uiCard> {
  static final int _maxTimerWindowMs = const Duration(hours: 24).inMilliseconds;
  Timer? _expiryTimer;

  @override
  void initState() {
    super.initState();
    _scheduleExpiryTimer();
  }

  @override
  void didUpdateWidget(covariant _InlineA2uiCard oldWidget) {
    super.didUpdateWidget(oldWidget);
    final oldExp = (oldWidget.a2ui['expires_at_ms'] as num?)?.toInt() ?? 0;
    final newExp = (widget.a2ui['expires_at_ms'] as num?)?.toInt() ?? 0;
    if (oldExp != newExp || oldWidget.message.seq != widget.message.seq) {
      _scheduleExpiryTimer();
    }
  }

  void _scheduleExpiryTimer() {
    _expiryTimer?.cancel();
    _expiryTimer = null;
    final expiresAtMs = (widget.a2ui['expires_at_ms'] as num?)?.toInt() ?? 0;
    if (expiresAtMs <= 0) return;
    final diffMs = expiresAtMs - DateTime.now().millisecondsSinceEpoch;
    if (diffMs > 0 && diffMs <= _maxTimerWindowMs) {
      _expiryTimer = Timer(Duration(milliseconds: diffMs + 1), () {
        if (mounted) {
          setState(() {});
        }
      });
    }
  }

  @override
  void dispose() {
    _expiryTimer?.cancel();
    _expiryTimer = null;
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final message = widget.message;
    final a2ui = widget.a2ui;
    final store = widget.store;
    final roomId = widget.roomId;

    final rawTemplate = a2ui['template'];
    if (rawTemplate is! Map) {
      return const SizedBox.shrink();
    }
    final template = Map<String, dynamic>.from(rawTemplate);
    final rawData = a2ui['data'];
    final fields = rawData is Map
        ? Map<String, dynamic>.from(rawData)
        : const <String, dynamic>{};

    final entity = AppEntity(
      entityId: 'msg-${message.seq}',
      appId: 'inline-a2ui',
      title: message.text,
      status: '',
      creatorId: message.actorId,
      creatorName: message.name,
      sourceSeq: message.seq,
      fields: fields,
    );

    final effectiveRoomId =
        (roomId != null && roomId.isNotEmpty) ? roomId : (store?.activeRoomId ?? '');
    final expiresAtMs = (a2ui['expires_at_ms'] as num?)?.toInt() ?? 0;
    final isExpired =
        expiresAtMs > 0 && DateTime.now().millisecondsSinceEpoch >= expiresAtMs;
    final isPending = !isExpired &&
        store != null &&
        effectiveRoomId.isNotEmpty &&
        store.isA2UIActionPending(effectiveRoomId, message.seq);

    return ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 380),
      child: Container(
        width: double.infinity,
        padding: const EdgeInsets.fromLTRB(14, 12, 14, 12),
        decoration: BoxDecoration(
          color: AppColors.bgApp,
          borderRadius: BorderRadius.circular(AppRadii.card),
          border: Border.all(color: AppColors.borderHairline),
          boxShadow: const [
            BoxShadow(
              color: Color(0x0F0F172A),
              blurRadius: 8,
              offset: Offset(0, 2),
            ),
          ],
        ),
        child: Material(
          color: Colors.transparent,
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              AnimatedOpacity(
                opacity: isExpired ? 0.72 : (isPending ? 0.65 : 1.0),
                duration: const Duration(milliseconds: 120),
                child: A2UITemplateView(
                  template: template,
                  entity: entity,
                  onJumpToSeq: store?.jumpToMessage,
                  onBotAction: (!isExpired && store != null)
                      ? (name, payload) {
                          if (isPending) return;
                          unawaited(
                            store.triggerMessageA2UIAction(
                              message.seq,
                              name,
                              payload,
                              roomId: effectiveRoomId,
                            ),
                          );
                        }
                      : null,
                ),
              ),
              if (isExpired) ...[
                const SizedBox(height: 6),
                const Text(
                  '已截止',
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w500,
                    color: AppColors.textMuted,
                  ),
                ),
              ] else if (isPending) ...[
                const SizedBox(height: 6),
                const Text(
                  '助手处理中...',
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w500,
                    color: AppColors.textMuted,
                  ),
                ),
              ],
            ],
          ),
        ),
      ),
    );
  }
}

class _VectorPreviewCard extends StatelessWidget {
  const _VectorPreviewCard({
    required this.title,
    required this.bgColor,
    required this.accentColor,
  });

  final String title;
  final Color bgColor;
  final Color accentColor;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.only(top: 8),
      width: 240,
      padding: const EdgeInsets.all(10),
      decoration: BoxDecoration(
        color: bgColor,
        borderRadius: BorderRadius.circular(11),
        border: Border.all(color: AppColors.borderHairline),
      ),
      child: Row(
        children: [
          Container(
            width: 34,
            height: 34,
            decoration: BoxDecoration(
              color: accentColor.withValues(alpha: 0.14),
              borderRadius: BorderRadius.circular(8),
            ),
            alignment: Alignment.center,
            child: LinearIcon(
              LinearIconKind.image,
              size: 16,
              color: accentColor,
            ),
          ),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              title,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w600,
                color: AppColors.textPrimary,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _MicroCapsuleChip extends StatelessWidget {
  const _MicroCapsuleChip({
    required this.store,
    required this.room,
    required this.message,
  });

  final AppStore store;
  final RoomState room;
  final RoomMessage message;

  @override
  Widget build(BuildContext context) {
    final mc = message.microCapsule!;
    if (message.capsuleRevoked) {
      final appName = room.apps[mc.appId]?.name ?? '清单';
      return Container(
        margin: const EdgeInsets.only(top: 5),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
        decoration: BoxDecoration(
          color: Colors.white.withValues(alpha: 0.92),
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: AppColors.borderHairline),
        ),
        child: Text(
          '已撤销收录（原「$appName」）',
          style: const TextStyle(
            fontSize: 11,
            color: AppColors.textMuted,
            decoration: TextDecoration.lineThrough,
          ),
        ),
      );
    }

    return Container(
      margin: const EdgeInsets.only(top: 5),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(
        color: Colors.white.withValues(alpha: 0.92),
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.borderHairline),
      ),
      child: Wrap(
        spacing: 6,
        runSpacing: 4,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              const LinearIcon(
                LinearIconKind.sparkle,
                size: 12,
                color: AppColors.agentAccent,
              ),
              const SizedBox(width: 4),
              Flexible(
                child: Text(
                  mc.text,
                  style: const TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w700,
                    color: AppColors.agentAccent,
                  ),
                ),
              ),
            ],
          ),
          GestureDetector(
            onTap: () => store.openAppDrawer(mc.appId),
            child: const Text(
              '查看',
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w600,
                color: AppColors.bubbleSelf,
              ),
            ),
          ),
          GestureDetector(
            onTap: () =>
                store.undoCapsuleEntity(mc.appId, mc.entityId, message.seq),
            child: const Text(
              '撤销',
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w500,
                color: AppColors.textMuted,
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _StreamingRow extends StatelessWidget {
  const _StreamingRow({
    required this.store,
    required this.room,
    required this.stream,
  });

  final AppStore store;
  final RoomState room;
  final EphemeralStream stream;

  @override
  Widget build(BuildContext context) {
    final botObj = store.findBot(stream.botId);
    final avClass = botObj?.avatarClass ?? 'teal';
    final avText = botObj?.avatarText ?? 'Bot';
    return Padding(
      padding: const EdgeInsets.only(top: 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SelectionContainer.disabled(
            child: Padding(
              padding: const EdgeInsets.only(top: 1),
              child: AvatarBadge(
                text: avText,
                avatarClass: avClass,
                size: 34,
                isBot: true,
              ),
            ),
          ),
          const SizedBox(width: 9),
          Flexible(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                if (room.type == RoomType.group)
                  SelectionContainer.disabled(
                    child: Padding(
                      padding: const EdgeInsets.fromLTRB(4, 0, 4, 4),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(
                            stream.botName,
                            style: const TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: AppColors.textSecondary,
                            ),
                          ),
                          if (botObj != null) ...[
                            const SizedBox(width: 6),
                            _BotOwnerTag(
                              isMine: botObj.ownerUserId == store.actorId,
                              ownerName: store.users[botObj.ownerUserId]
                                      ?.shortName ??
                                  '群友',
                            ),
                          ],
                        ],
                      ),
                    ),
                  ),
                Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 14,
                    vertical: 9,
                  ),
                  decoration: BoxDecoration(
                    color: AppColors.bubbleOther,
                    borderRadius: const BorderRadius.only(
                      topLeft: Radius.circular(AppRadii.bubble),
                      topRight: Radius.circular(AppRadii.bubble),
                      bottomRight: Radius.circular(AppRadii.bubble),
                      bottomLeft: Radius.circular(AppRadii.bubbleTail),
                    ),
                    boxShadow: const [
                      BoxShadow(
                        color: Color(0x0F0F172A),
                        blurRadius: 2,
                        offset: Offset(0, 1),
                      ),
                    ],
                  ),
                  child: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Container(
                        width: 6,
                        height: 6,
                        margin: const EdgeInsets.only(right: 6),
                        decoration: const BoxDecoration(
                          shape: BoxShape.circle,
                          color: AppColors.agentAccent,
                        ),
                      ),
                      Flexible(
                        child: ZeroExfilMarkdownText(
                          text: stream.currentText,
                          isSelf: false,
                          onTapBlockedImageUrl: (url) => store.showToast(
                            '已拦截外部图片自动加载，完整地址：$url',
                          ),
                          onCopyCode: () => store.showToast('已复制代码到剪贴板'),
                        ),
                      ),
                    ],
                  ),
                ),
                SelectionContainer.disabled(
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(2, 4, 2, 0),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        const Text(
                          '实时生成中',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                            color: AppColors.agentAccent,
                          ),
                        ),
                        const SizedBox(width: 8),
                        OutlinedButton(
                          onPressed: () => store.cancelStream(stream.streamId),
                          style: OutlinedButton.styleFrom(
                            backgroundColor: AppColors.surfaceSubtle,
                            foregroundColor: AppColors.textSecondary,
                            side: const BorderSide(
                              color: AppColors.borderHairline,
                            ),
                            padding: const EdgeInsets.symmetric(
                              horizontal: 9,
                              vertical: 2,
                            ),
                            minimumSize: Size.zero,
                            tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                            shape: RoundedRectangleBorder(
                              borderRadius:
                                  BorderRadius.circular(AppRadii.pill),
                            ),
                          ),
                          child: const Text(
                            '停止',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

class _BotOwnerTag extends StatelessWidget {
  const _BotOwnerTag({required this.isMine, required this.ownerName});

  final bool isMine;
  final String ownerName;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
      decoration: BoxDecoration(
        color: isMine ? AppColors.agentTint : const Color(0xFFF5F3FF),
        borderRadius: BorderRadius.circular(6),
      ),
      child: Text(
        isMine ? '我的 Bot' : '$ownerName 的 Bot',
        style: TextStyle(
          fontSize: 10,
          fontWeight: FontWeight.w700,
          color: isMine ? AppColors.agentAccent : const Color(0xFF6D28D9),
        ),
      ),
    );
  }
}
