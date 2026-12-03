part of 'chat_stream_view.dart';

class _RecalledMessagePill extends StatelessWidget {
  const _RecalledMessagePill({
    required this.isSelf,
    required this.actorName,
  });

  final bool isSelf;
  final String actorName;

  @override
  Widget build(BuildContext context) {
    final label = isSelf ? '我 撤回了一条消息' : '$actorName 撤回了一条消息';
    return SelectionContainer.disabled(
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Center(
          child: Container(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
            decoration: BoxDecoration(
              color: Colors.white.withValues(alpha: 0.72),
              borderRadius: BorderRadius.circular(AppRadii.pill),
              border: Border.all(color: AppColors.borderHairline),
            ),
            child: Text(
              label,
              style: const TextStyle(
                fontSize: 11.5,
                color: AppColors.textMuted,
                height: 1.4,
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _MessageRow extends StatefulWidget {
  const _MessageRow({
    required this.store,
    required this.room,
    required this.message,
    required this.isMobile,
    required this.samePrev,
    required this.sameNext,
    this.selectedText = '',
  });

  final AppStore store;
  final RoomState room;
  final RoomMessage message;
  final bool isMobile;
  final bool samePrev;
  final bool sameNext;
  final String selectedText;

  @override
  State<_MessageRow> createState() => _MessageRowState();
}

class _MessageRowState extends State<_MessageRow> {
  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final m = widget.message;
    final isSelf = m.actorId == store.actorId;
    final botObj = store.findBot(m.actorId);
    final isBot = m.kind == MessageKind.bot || botObj != null;
    final senderUser = store.users[m.actorId];
    final alias = store.contactAliases[m.actorId]?.trim() ?? '';
    final displayName = isBot
        ? (botObj?.name ?? m.name)
        : (alias.isNotEmpty ? alias : (senderUser?.shortName ?? m.name));

    final trimmedDisplay = displayName.trim();
    final fallbackInitial = avatarInitialForName(
      trimmedDisplay.isNotEmpty ? trimmedDisplay : m.name,
    );
    final avClass = isBot
        ? (botObj?.avatarClass ?? 'teal')
        : (senderUser?.avatarClass ?? avatarClassForActorId(m.actorId));
    final avText = isBot
        ? (botObj?.avatarText ?? fallbackInitial)
        : ((senderUser != null && senderUser.avatarText.trim().isNotEmpty)
            ? senderUser.avatarText
            : fallbackInitial);
    final avUrl = isBot ? null : senderUser?.avatarUrl;
    final isGateShield = m.actorId == 'system' && m.kind == MessageKind.a2ui;
    final isHighlighted = store.highlightedSeq == m.seq;

    final showSenderHeader = !isSelf &&
        !widget.samePrev &&
        (room.type == RoomType.group || m.kind == MessageKind.a2ui);

    final reactionsEntries = m.reactors.entries
        .where((e) => e.value.isNotEmpty)
        .toList();
    final isMultiSelect = store.multiSelectMode && !m.recalled;
    final isSelected =
        isMultiSelect && store.selectedMessageSeqs.contains(m.seq);

    return GestureDetector(
      behavior: HitTestBehavior.translucent,
      onTap: isMultiSelect ? () => store.toggleSelectMessage(m.seq) : null,
      child: AnimatedContainer(
          duration: const Duration(milliseconds: 250),
          padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
          decoration: BoxDecoration(
            borderRadius: BorderRadius.circular(12),
            color: isHighlighted
                ? AppColors.agentAccent.withValues(alpha: 0.12)
                : (isSelected
                    ? AppColors.activeTint.withValues(alpha: 0.7)
                    : Colors.transparent),
            border: isHighlighted
                ? Border.all(
                    color: AppColors.agentAccent.withValues(alpha: 0.35),
                  )
                : null,
          ),
          child: Row(
            mainAxisAlignment:
                isSelf ? MainAxisAlignment.end : MainAxisAlignment.start,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              if (isMultiSelect) ...[
                Padding(
                  padding: const EdgeInsets.only(right: 8, top: 8),
                  child: Container(
                    width: 20,
                    height: 20,
                    decoration: BoxDecoration(
                      color: isSelected
                          ? AppColors.bubbleSelf
                          : AppColors.bgApp,
                      borderRadius: BorderRadius.circular(6),
                      border: Border.all(
                        color: isSelected
                            ? AppColors.bubbleSelf
                            : AppColors.textMuted,
                        width: 1.5,
                      ),
                    ),
                    alignment: Alignment.center,
                    child: isSelected
                        ? const LinearIcon(
                            LinearIconKind.check,
                            size: 13,
                            color: Colors.white,
                            strokeWidth: 2.2,
                          )
                        : null,
                  ),
                ),
              ],
              if (!isSelf) ...[
                SelectionContainer.disabled(
                  child: Padding(
                    padding: const EdgeInsets.only(top: 1),
                    child: AvatarBadge(
                      text: avText,
                      avatarClass: avClass,
                      avatarUrl: avUrl,
                      size: 34,
                      isBot: isBot,
                      isGateShield: isGateShield,
                    ),
                  ),
                ),
                const SizedBox(width: 9),
              ],
              Flexible(
                child: Column(
                  crossAxisAlignment: isSelf
                      ? CrossAxisAlignment.end
                      : CrossAxisAlignment.start,
                  children: [
                    if (showSenderHeader)
                      SelectionContainer.disabled(
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(4, 0, 4, 4),
                          child: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Text(
                                displayName,
                                style: const TextStyle(
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                  color: AppColors.textSecondary,
                                ),
                              ),
                              if (isBot && botObj != null) ...[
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
                    if (m.kind == MessageKind.a2ui && m.card != null)
                      ConstrainedBox(
                        constraints: BoxConstraints(
                          maxWidth: widget.isMobile ? 310 : 540,
                        ),
                        child: A2uiCardWidget(
                          card: m.card!,
                          currentActorId: store.actorId,
                          ownerDisplayName:
                              store.users[m.card!.ownerId]?.shortName ?? '机主',
                          onChoose: (idx) => store.answerCard(m.seq, idx),
                        ),
                      )
                    else
                      ConstrainedBox(
                        constraints: BoxConstraints(
                          maxWidth: widget.isMobile ? 310 : 540,
                        ),
                        child: GestureDetector(
                          onTap: isMultiSelect
                              ? () => store.toggleSelectMessage(m.seq)
                              : (widget.isMobile
                                  ? () => _showMobileActionSheet(
                                        context,
                                        store,
                                        room,
                                        m,
                                      )
                                  : null),
                          onSecondaryTapUp: (!widget.isMobile &&
                                  !isMultiSelect &&
                                  !m.recalled)
                              ? (details) => _DesktopMessageMenuOverlay.show(
                                    context,
                                    details.globalPosition,
                                    store,
                                    room,
                                    m,
                                    selectedText: widget.selectedText,
                                  )
                              : null,
                          child: _WeChatCleanBubble(
                            message: m,
                            isSelf: isSelf,
                            samePrev: widget.samePrev,
                            sameNext: widget.sameNext,
                            store: store,
                            roomId: room.roomId,
                            onTapBlockedImageUrl: (url) => store.showToast(
                              '已拦截外部图片自动加载，完整地址：$url',
                            ),
                          ),
                        ),
                      ),
                    if ((m.viaAgentName != null &&
                            m.viaAgentName!.isNotEmpty) ||
                        m.stopped ||
                        m.edited)
                      SelectionContainer.disabled(
                        child: Padding(
                          padding: const EdgeInsets.fromLTRB(2, 4, 2, 0),
                          child: Wrap(
                            spacing: 6,
                            runSpacing: 4,
                            crossAxisAlignment: WrapCrossAlignment.center,
                            children: [
                              if (m.viaAgentName != null &&
                                  m.viaAgentName!.isNotEmpty)
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 7,
                                    vertical: 2,
                                  ),
                                  decoration: BoxDecoration(
                                    color: AppColors.agentTint,
                                    borderRadius:
                                        BorderRadius.circular(AppRadii.pill),
                                    border: Border.all(
                                      color: AppColors.agentBorder,
                                    ),
                                  ),
                                  child: Row(
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      const LinearIcon(
                                        LinearIconKind.sparkle,
                                        size: 11,
                                        color: AppColors.agentAccent,
                                      ),
                                      const SizedBox(width: 4),
                                      Text(
                                        '由「${m.viaAgentName}」代回',
                                        style: const TextStyle(
                                          fontSize: 10.5,
                                          fontWeight: FontWeight.w600,
                                          color: AppColors.agentAccent,
                                        ),
                                      ),
                                    ],
                                  ),
                                ),
                              if (m.edited)
                                const Text(
                                  '(已编辑)',
                                  style: TextStyle(
                                    fontSize: 10.5,
                                    fontWeight: FontWeight.w500,
                                    color: AppColors.textMuted,
                                  ),
                                ),
                              if (m.stopped)
                                const Text(
                                  '已停止生成',
                                  style: TextStyle(
                                    fontSize: 10.5,
                                    fontWeight: FontWeight.w500,
                                    color: AppColors.textMuted,
                                  ),
                                ),
                            ],
                          ),
                        ),
                      ),
                    if (reactionsEntries.isNotEmpty)
                      SelectionContainer.disabled(
                        child: Padding(
                          padding: const EdgeInsets.only(top: 4),
                          child: Wrap(
                            spacing: 4,
                            runSpacing: 4,
                            children: reactionsEntries.map((entry) {
                              final reacted =
                                  entry.value.contains(store.actorId);
                              return GestureDetector(
                                onTap: () =>
                                    store.toggleReaction(m.seq, entry.key),
                                child: Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 7,
                                    vertical: 2,
                                  ),
                                  decoration: BoxDecoration(
                                    color: reacted
                                        ? AppColors.pillActiveBg
                                        : AppColors.bgApp,
                                    borderRadius:
                                        BorderRadius.circular(AppRadii.pill),
                                    border: Border.all(
                                      color: reacted
                                          ? AppColors.pillActiveBorder
                                          : AppColors.borderHairline,
                                    ),
                                  ),
                                  child: Text(
                                    '${entry.key} ${entry.value.length}',
                                    style: TextStyle(
                                      fontSize: 11,
                                      fontWeight: reacted
                                          ? FontWeight.w600
                                          : FontWeight.w400,
                                      color: reacted
                                          ? AppColors.bubbleSelf
                                          : AppColors.textPrimary,
                                    ),
                                  ),
                                ),
                              );
                            }).toList(),
                          ),
                        ),
                      ),
                    if (m.microCapsule != null)
                      SelectionContainer.disabled(
                        child: _MicroCapsuleChip(
                          store: store,
                          room: room,
                          message: m,
                        ),
                      ),
                  ],
                ),
              ),
              if (isSelf) ...[
                const SizedBox(width: 9),
                SelectionContainer.disabled(
                  child: Padding(
                    padding: const EdgeInsets.only(top: 1),
                    child: AvatarBadge(
                      text: avText,
                      avatarClass: avClass,
                      avatarUrl: avUrl,
                      size: 34,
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

class _WeChatCleanBubble extends StatelessWidget {
  const _WeChatCleanBubble({
    required this.message,
    required this.isSelf,
    required this.samePrev,
    required this.sameNext,
    required this.onTapBlockedImageUrl,
    this.store,
    this.roomId,
  });

  final RoomMessage message;
  final bool isSelf;
  final bool samePrev;
  final bool sameNext;
  final void Function(String url) onTapBlockedImageUrl;
  final AppStore? store;
  final String? roomId;

  @override
  Widget build(BuildContext context) {
    final rawA2ui = message.a2ui;
    final hasInlineA2ui = rawA2ui != null && rawA2ui['template'] is Map;
    final hasOtherBubbleContent = message.text.isNotEmpty ||
        message.quote != null ||
        message.fileCard != null ||
        message.imagePreviewLabel != null ||
        message.mediaAttachment != null;

    if (hasInlineA2ui && !hasOtherBubbleContent) {
      return _InlineA2uiCard(
        message: message,
        a2ui: rawA2ui,
        store: store,
        roomId: roomId,
      );
    }

    final standaloneMedia = !hasInlineA2ui &&
        message.text.isEmpty &&
        message.quote == null &&
        message.fileCard == null &&
        message.imagePreviewLabel == null &&
        message.mediaAttachment != null;
    if (standaloneMedia &&
        (message.mediaAttachment!.isAudio ||
            message.mediaAttachment!.isVideo ||
            message.mediaAttachment!.isPlayableHtml)) {
      return MediaAttachmentView(
        attachment: message.mediaAttachment!,
        store: store,
        roomId: roomId ?? '',
        isSelf: isSelf,
        samePrev: samePrev,
        sameNext: sameNext,
      );
    }

    final topRight =
        isSelf && samePrev ? AppRadii.bubbleTail : AppRadii.bubble;
    final bottomRight = isSelf
        ? AppRadii.bubbleTail
        : AppRadii.bubble;
    final topLeft =
        !isSelf && samePrev ? AppRadii.bubbleTail : AppRadii.bubble;
    final bottomLeft = !isSelf
        ? AppRadii.bubbleTail
        : AppRadii.bubble;

    final bubble = Container(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
      decoration: BoxDecoration(
        color: isSelf ? AppColors.bubbleSelf : AppColors.bubbleOther,
        borderRadius: BorderRadius.only(
          topLeft: Radius.circular(topLeft),
          topRight: Radius.circular(topRight),
          bottomLeft: Radius.circular(bottomLeft),
          bottomRight: Radius.circular(bottomRight),
        ),
        boxShadow: [
          BoxShadow(
            color: isSelf
                ? const Color(0x3D2563EB)
                : const Color(0x0F0F172A),
            blurRadius: isSelf ? 3 : 2,
            offset: const Offset(0, 1),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (message.quote != null)
            Container(
              margin: const EdgeInsets.only(bottom: 6),
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              decoration: BoxDecoration(
                color: isSelf
                    ? Colors.white.withValues(alpha: 0.14)
                    : AppColors.surfaceInput,
                borderRadius: BorderRadius.circular(6),
                border: Border(
                  left: BorderSide(
                    width: 2.5,
                    color: isSelf
                        ? Colors.white.withValues(alpha: 0.55)
                        : AppColors.bubbleSelf,
                  ),
                ),
              ),
              child: Text(
                '${message.quote!.name}：${message.quote!.text}',
                style: TextStyle(
                  fontSize: 12,
                  color: isSelf
                      ? Colors.white.withValues(alpha: 0.92)
                      : AppColors.textSecondary,
                ),
              ),
            ),
          if (message.text.isNotEmpty)
            ZeroExfilMarkdownText(
              text: message.text,
              isSelf: isSelf,
              onTapBlockedImageUrl: onTapBlockedImageUrl,
              onCopyCode: () => store?.showToast('已复制代码到剪贴板'),
              onTapSafeLink: (url) {
                final opened = openExternalWebWindow(url);
                if (!opened) {
                  if (store != null) {
                    unawaited(store!.copyWithToast(url, '已复制安全链接：$url'));
                  } else {
                    unawaited(copyTextToClipboard(url));
                  }
                }
              },
            ),
          if (message.fileCard != null && message.mediaAttachment == null)
            Container(
              margin: const EdgeInsets.only(top: 8),
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              decoration: BoxDecoration(
                color: const Color(0xFFF8FAFC),
                borderRadius: BorderRadius.circular(10),
                border: Border.all(color: AppColors.borderHairline),
              ),
              child: Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  Container(
                    width: 34,
                    height: 34,
                    decoration: BoxDecoration(
                      color: const Color(0xFFFEE2E2),
                      borderRadius: BorderRadius.circular(8),
                    ),
                    alignment: Alignment.center,
                    child: Text(
                      message.fileCard!.ext,
                      style: const TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w800,
                        color: AppColors.dangerAccent,
                      ),
                    ),
                  ),
                  const SizedBox(width: 10),
                  Flexible(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          message.fileCard!.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 12.5,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textPrimary,
                          ),
                        ),
                        Text(
                          '${message.fileCard!.size} · 已就绪',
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
          if (message.mediaAttachment != null)
            MediaAttachmentView(
              attachment: message.mediaAttachment!,
              store: store,
              roomId: roomId ?? '',
              isSelf: isSelf,
            ),
          if (message.imagePreviewLabel != null)
            _VectorPreviewCard(
              title: message.imagePreviewLabel!,
              bgColor: const Color(0xFFE0F2FE),
              accentColor: AppColors.agentAccent,
            ),
        ],
      ),
    );

    if (!hasInlineA2ui) {
      return bubble;
    }

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment:
          isSelf ? CrossAxisAlignment.end : CrossAxisAlignment.start,
      children: [
        bubble,
        const SizedBox(height: 6),
        _InlineA2uiCard(
          message: message,
          a2ui: rawA2ui,
          store: store,
          roomId: roomId,
        ),
      ],
    );
  }
}
