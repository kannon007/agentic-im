part of 'chat_stage.dart';

class _ComposerArea extends StatelessWidget {
  const _ComposerArea({
    required this.store,
    required this.room,
    required this.isMobile,
    required this.controller,
    required this.focusNode,
    required this.draft,
    required this.replyTarget,
    required this.activeQuickMenu,
    required this.isMentionPickerOpen,
    required this.mentionCandidates,
    required this.mentionSelectedIndex,
    required this.isRecordingVoice,
    required this.recordingDurationMs,
    required this.onToggleMenu,
    required this.onCloseMenu,
    required this.onToggleMentionPicker,
    required this.onDismissMentionPicker,
    required this.onSelectMention,
    required this.onMoveMentionSelection,
    required this.onAcceptMentionSelection,
    required this.onHoverMentionIndex,
    required this.onSend,
    required this.onInsertText,
    required this.onPickMedia,
    required this.onOpenPlayableUrlModal,
    required this.onToggleVoiceRecord,
    required this.onFinishVoiceRecord,
    required this.onCancelVoiceRecord,
  });

  final AppStore store;
  final RoomState room;
  final bool isMobile;
  final TextEditingController controller;
  final FocusNode focusNode;
  final DraftSuggestion? draft;
  final RoomMessage? replyTarget;
  final _QuickMenuType? activeQuickMenu;
  final bool isMentionPickerOpen;
  final List<MentionCandidate> mentionCandidates;
  final int mentionSelectedIndex;
  final bool isRecordingVoice;
  final int recordingDurationMs;
  final void Function(_QuickMenuType type) onToggleMenu;
  final VoidCallback onCloseMenu;
  final VoidCallback onToggleMentionPicker;
  final VoidCallback onDismissMentionPicker;
  final ValueChanged<MentionCandidate> onSelectMention;
  final ValueChanged<int> onMoveMentionSelection;
  final VoidCallback onAcceptMentionSelection;
  final ValueChanged<int> onHoverMentionIndex;
  final VoidCallback onSend;
  final void Function(String value, {bool append}) onInsertText;
  final void Function(String accept) onPickMedia;
  final VoidCallback onOpenPlayableUrlModal;
  final VoidCallback onToggleVoiceRecord;
  final VoidCallback onFinishVoiceRecord;
  final VoidCallback onCancelVoiceRecord;

  String _formatRecordingDuration(int ms) {
    final totalSec = (ms ~/ 1000).clamp(0, 36000);
    final min = totalSec ~/ 60;
    final sec = totalSec % 60;
    return '$min:${sec.toString().padLeft(2, '0')}';
  }

  @override
  Widget build(BuildContext context) {
    final hint = room.type == RoomType.dmBot
        ? '给「${store.roomDisplayName(room)}」发消息...'
        : (room.type == RoomType.dmHuman
            ? '给 ${store.roomDisplayName(room)} 发消息...'
            : '聊聊近况，或 @Bot 帮大家整理...');

    return Padding(
      padding: EdgeInsets.fromLTRB(
        isMobile ? 10 : 18,
        4,
        isMobile ? 10 : 18,
        isMobile ? 12 : 14,
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (store.uploadingFileName != null)
            Container(
              margin: const EdgeInsets.only(bottom: 8),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: AppColors.bgApp,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: AppColors.borderHairline),
              ),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                mainAxisSize: MainAxisSize.min,
                children: [
                  Text(
                    '正在上传 ${store.uploadingFileName}...',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 12,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textPrimary,
                    ),
                  ),
                  const SizedBox(height: 6),
                  ClipRRect(
                    borderRadius: BorderRadius.circular(99),
                    child: LinearProgressIndicator(
                      value: store.uploadProgress > 0
                          ? store.uploadProgress
                          : null,
                      minHeight: 4,
                      backgroundColor: AppColors.surfaceInput,
                      color: AppColors.bubbleSelf,
                    ),
                  ),
                ],
              ),
            ),
          if (store.failedUploadName != null)
            Container(
              margin: const EdgeInsets.only(bottom: 8),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: const Color(0xFFFEF2F2),
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: const Color(0xFFFECACA)),
              ),
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      '上传失败：${store.failedUploadName}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: AppColors.dangerAccent,
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                  ElevatedButton(
                    onPressed: store.retryFailedUpload,
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.dangerAccent,
                      foregroundColor: Colors.white,
                      elevation: 0,
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 4,
                      ),
                      minimumSize: Size.zero,
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                      ),
                    ),
                    child: const Text(
                      '重试上传',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                  const SizedBox(width: 6),
                  IconButton(
                    tooltip: '关闭失败提示',
                    padding: EdgeInsets.zero,
                    constraints:
                        const BoxConstraints(minWidth: 24, minHeight: 24),
                    onPressed: store.dismissFailedUpload,
                    icon: const LinearIcon(
                      LinearIconKind.close,
                      size: 13,
                      color: AppColors.dangerAccent,
                    ),
                  ),
                ],
              ),
            ),
          if (isRecordingVoice)
            Container(
              margin: const EdgeInsets.only(bottom: 8),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: AppColors.bgApp,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: const Color(0xFFFECACA)),
              ),
              child: Row(
                children: [
                  Container(
                    width: 8,
                    height: 8,
                    decoration: const BoxDecoration(
                      color: AppColors.dangerAccent,
                      shape: BoxShape.circle,
                    ),
                  ),
                  const SizedBox(width: 8),
                  Expanded(
                    child: Text(
                      '正在录音 ${_formatRecordingDuration(recordingDurationMs)}',
                      style: const TextStyle(
                        fontSize: 12.5,
                        fontWeight: FontWeight.w600,
                        color: AppColors.textPrimary,
                      ),
                    ),
                  ),
                  OutlinedButton(
                    onPressed: onCancelVoiceRecord,
                    style: OutlinedButton.styleFrom(
                      foregroundColor: AppColors.textSecondary,
                      side: const BorderSide(color: AppColors.borderHairline),
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 4,
                      ),
                      minimumSize: Size.zero,
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                      ),
                    ),
                    child: const Text('取消', style: TextStyle(fontSize: 11)),
                  ),
                  const SizedBox(width: 6),
                  ElevatedButton(
                    onPressed: onFinishVoiceRecord,
                    style: ElevatedButton.styleFrom(
                      backgroundColor: AppColors.bubbleSelf,
                      foregroundColor: Colors.white,
                      elevation: 0,
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 4,
                      ),
                      minimumSize: Size.zero,
                      tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      shape: RoundedRectangleBorder(
                        borderRadius: BorderRadius.circular(8),
                      ),
                    ),
                    child: const Text(
                      '完成发送',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ],
              ),
            ),
          if (draft != null)
            Container(
              margin: const EdgeInsets.only(bottom: 8),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
              decoration: BoxDecoration(
                color: Colors.white.withValues(alpha: 0.96),
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: const Color(0xFFDBEAFE)),
                boxShadow: const [
                  BoxShadow(
                    color: Color(0x0F0F172A),
                    blurRadius: 2,
                    offset: Offset(0, 1),
                  ),
                ],
              ),
              child: Wrap(
                spacing: 10,
                runSpacing: 6,
                alignment: WrapAlignment.spaceBetween,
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
                          '助手起草回复：「${draft!.text}」',
                          style: const TextStyle(
                            fontSize: 12,
                            color: AppColors.textPrimary,
                          ),
                        ),
                      ),
                    ],
                  ),
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      ElevatedButton(
                        onPressed: () => store.sendDraftReply(room.roomId),
                        style: ElevatedButton.styleFrom(
                          backgroundColor: AppColors.bubbleSelf,
                          foregroundColor: Colors.white,
                          elevation: 0,
                          padding: const EdgeInsets.symmetric(
                            horizontal: 10,
                            vertical: 4,
                          ),
                          minimumSize: Size.zero,
                          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(8),
                          ),
                        ),
                        child: const Text(
                          '一键发送',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                      ),
                      const SizedBox(width: 6),
                      OutlinedButton(
                        onPressed: () {
                          final draftText = draft!.text;
                          store.dismissDraft(room.roomId);
                          onInsertText(draftText);
                        },
                        style: OutlinedButton.styleFrom(
                          foregroundColor: AppColors.textPrimary,
                          backgroundColor: AppColors.surfaceSubtle,
                          side: const BorderSide(
                            color: AppColors.borderHairline,
                          ),
                          padding: const EdgeInsets.symmetric(
                            horizontal: 9,
                            vertical: 4,
                          ),
                          minimumSize: Size.zero,
                          tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                          shape: RoundedRectangleBorder(
                            borderRadius: BorderRadius.circular(8),
                          ),
                        ),
                        child: const Text(
                          '编辑',
                          style: TextStyle(fontSize: 11),
                        ),
                      ),
                      const SizedBox(width: 6),
                      GestureDetector(
                        onTap: () => store.dismissDraft(room.roomId),
                        child: const Text(
                          '忽略',
                          style: TextStyle(
                            fontSize: 11,
                            color: AppColors.textMuted,
                            fontWeight: FontWeight.w500,
                          ),
                        ),
                      ),
                    ],
                  ),
                ],
              ),
            ),
          if (replyTarget != null)
            Container(
              margin: const EdgeInsets.only(bottom: 6),
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
              decoration: BoxDecoration(
                color: AppColors.bgApp,
                borderRadius: BorderRadius.circular(10),
                border: const Border(
                  left: BorderSide(width: 3, color: AppColors.bubbleSelf),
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
                children: [
                  Expanded(
                    child: Text(
                      '回复 ${replyTarget!.name}：${replyTarget!.previewText}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(
                        fontSize: 12,
                        color: AppColors.textSecondary,
                      ),
                    ),
                  ),
                  IconButton(
                    padding: EdgeInsets.zero,
                    constraints:
                        const BoxConstraints(minWidth: 24, minHeight: 24),
                    onPressed: store.clearReply,
                    icon: const LinearIcon(
                      LinearIconKind.close,
                      size: 13,
                      color: AppColors.textMuted,
                    ),
                  ),
                ],
              ),
            ),
          if (isMentionPickerOpen)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: ChatMentionPicker(
                candidates: mentionCandidates,
                selectedIndex: mentionSelectedIndex,
                onSelect: onSelectMention,
                onClose: onDismissMentionPicker,
                onHoverIndex: onHoverMentionIndex,
              ),
            )
          else if (activeQuickMenu != null)
            Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: _QuickMenuPopup(
                store: store,
                room: room,
                type: activeQuickMenu!,
                onClose: onCloseMenu,
                onInsertText: onInsertText,
                onPickMedia: onPickMedia,
                onOpenPlayableUrlModal: onOpenPlayableUrlModal,
                onStartVoice: onToggleVoiceRecord,
              ),
            ),
          Container(
            padding: const EdgeInsets.fromLTRB(10, 6, 8, 6),
            decoration: BoxDecoration(
              color: AppColors.bgApp,
              borderRadius: BorderRadius.circular(22),
              border: Border.all(color: AppColors.borderHairline),
              boxShadow: const [
                BoxShadow(
                  color: Color(0x0D0F172A),
                  blurRadius: 10,
                  offset: Offset(0, 2),
                ),
              ],
            ),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.end,
              children: [
                _ComposerToolButton(
                  icon: LinearIconKind.plus,
                  tooltip: '发送附件',
                  onTap: () => onToggleMenu(_QuickMenuType.attach),
                ),
                _ComposerToolButton(
                  icon: LinearIconKind.at,
                  tooltip: '提及成员或 Bot (@)',
                  active: isMentionPickerOpen,
                  onTap: onToggleMentionPicker,
                ),
                _ComposerToolButton(
                  icon: LinearIconKind.smile,
                  tooltip: '插入表情',
                  onTap: () => onToggleMenu(_QuickMenuType.emoji),
                ),
                if (room.type != RoomType.dmHuman)
                  _ComposerToolButton(
                    icon: LinearIconKind.slash,
                    tooltip: '快捷指令 (/)',
                    onTap: () => onToggleMenu(_QuickMenuType.slash),
                  ),
                _ComposerToolButton(
                  icon: isRecordingVoice
                      ? LinearIconKind.stopSquare
                      : LinearIconKind.mic,
                  tooltip: isRecordingVoice ? '结束并发送语音' : '录制语音消息',
                  active: isRecordingVoice,
                  activeColor: AppColors.dangerAccent,
                  onTap: onToggleVoiceRecord,
                ),
                const SizedBox(width: 4),
                Expanded(
                  child: GestureDetector(
                    behavior: HitTestBehavior.opaque,
                    onTap: () => focusNode.requestFocus(),
                    child: Focus(
                      skipTraversal: true,
                      onKeyEvent: (node, event) {
                        final composing = isImeComposing(controller.value);
                        if (isMentionPickerOpen && !composing) {
                          final key = event.logicalKey;
                          if (event is KeyDownEvent ||
                              event is KeyRepeatEvent) {
                            if (key == LogicalKeyboardKey.arrowDown) {
                              onMoveMentionSelection(1);
                              return KeyEventResult.handled;
                            }
                            if (key == LogicalKeyboardKey.arrowUp) {
                              onMoveMentionSelection(-1);
                              return KeyEventResult.handled;
                            }
                          }
                          if (event is KeyDownEvent) {
                            if ((key == LogicalKeyboardKey.enter ||
                                    key == LogicalKeyboardKey.numpadEnter) &&
                                !HardwareKeyboard.instance.isShiftPressed) {
                              if (mentionCandidates.isNotEmpty) {
                                onAcceptMentionSelection();
                              } else {
                                onDismissMentionPicker();
                              }
                              return KeyEventResult.handled;
                            }
                            if (key == LogicalKeyboardKey.tab) {
                              if (mentionCandidates.isNotEmpty) {
                                onAcceptMentionSelection();
                                return KeyEventResult.handled;
                              }
                            }
                            if (key == LogicalKeyboardKey.escape) {
                              onDismissMentionPicker();
                              return KeyEventResult.handled;
                            }
                          }
                        }
                        if (event is KeyDownEvent &&
                            !composing &&
                            (event.logicalKey == LogicalKeyboardKey.enter ||
                                event.logicalKey ==
                                    LogicalKeyboardKey.numpadEnter) &&
                            !HardwareKeyboard.instance.isShiftPressed) {
                          onSend();
                          return KeyEventResult.handled;
                        }
                        return KeyEventResult.ignored;
                      },
                      child: Semantics(
                        textField: true,
                        label: hint,
                        child: TextField(
                          controller: controller,
                          focusNode: focusNode,
                          minLines: 1,
                          maxLines: 4,
                          style: const TextStyle(
                            fontSize: 14,
                            height: 1.4,
                            color: AppColors.textPrimary,
                          ),
                          decoration: InputDecoration(
                            hintText: hint,
                            hintStyle: const TextStyle(
                              fontSize: 14,
                              color: AppColors.textMuted,
                            ),
                            filled: false,
                            border: InputBorder.none,
                            enabledBorder: InputBorder.none,
                            focusedBorder: InputBorder.none,
                            disabledBorder: InputBorder.none,
                            isDense: true,
                            contentPadding: const EdgeInsets.symmetric(
                              horizontal: 4,
                              vertical: 8,
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                ),
                const SizedBox(width: 4),
                InkWell(
                  onTap: onSend,
                  borderRadius: BorderRadius.circular(99),
                  child: Container(
                    width: 34,
                    height: 34,
                    decoration: const BoxDecoration(
                      shape: BoxShape.circle,
                      color: AppColors.bubbleSelf,
                    ),
                    alignment: Alignment.center,
                    child: const LinearIcon(
                      LinearIconKind.send,
                      size: 15,
                      color: Colors.white,
                      strokeWidth: 2.0,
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

class _ComposerToolButton extends StatelessWidget {
  const _ComposerToolButton({
    required this.icon,
    required this.tooltip,
    required this.onTap,
    this.active = false,
    this.activeColor = AppColors.bubbleSelf,
  });

  final LinearIconKind icon;
  final String tooltip;
  final VoidCallback onTap;
  final bool active;
  final Color activeColor;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(99),
        child: SizedBox(
          width: 30,
          height: 32,
          child: Center(
            child: LinearIcon(
              icon,
              size: 16,
              color: active ? activeColor : AppColors.textSecondary,
            ),
          ),
        ),
      ),
    );
  }
}
