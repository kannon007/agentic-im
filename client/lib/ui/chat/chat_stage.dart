import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../services/playable_html_sanitizer.dart';
import '../../services/web_media.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/proto_modal.dart';
import 'chat_mention_picker.dart';
import 'chat_stream_view.dart';

part 'chat_header.dart';
part 'chat_composer.dart';
part 'chat_composer_menus.dart';

enum _QuickMenuType { attach, emoji, slash }

class ChatStage extends StatefulWidget {
  const ChatStage({
    super.key,
    required this.store,
    required this.isMobile,
    required this.compactHeaderPills,
  });

  final AppStore store;
  final bool isMobile;
  final bool compactHeaderPills;

  @override
  State<ChatStage> createState() => _ChatStageState();
}

class _ChatStageState extends State<ChatStage> {
  final TextEditingController _inputCtrl = TextEditingController();
  final FocusNode _inputFocus = FocusNode();
  final VoiceRecorderController _voiceRecorder =
      createVoiceRecorderController();
  VoidCallback? _disposeDropAndPaste;
  Timer? _recordingTimer;
  _QuickMenuType? _quickMenu;
  bool _isDraggingFile = false;
  bool _isRecordingVoice = false;
  bool _finishingVoice = false;
  int _recordingDurationMs = 0;
  late String _boundRoomId;
  late int _lastDraftRevision;
  bool _restoringDraft = false;
  final MentionPickerController _mentionCtrl = MentionPickerController();

  @override
  void initState() {
    super.initState();
    _boundRoomId = widget.store.activeRoomId;
    _lastDraftRevision = widget.store.composerDraftRevision;
    final initialDraft = widget.store.composerDraftForRoom(_boundRoomId);
    if (initialDraft.isNotEmpty) {
      _inputCtrl.value = TextEditingValue(
        text: initialDraft,
        selection: TextSelection.collapsed(offset: initialDraft.length),
      );
    }
    _mentionCtrl.lastText = _inputCtrl.text;
    _inputCtrl.addListener(_onInputChanged);
    widget.store.addListener(_syncRoomDraftIfChanged);
    _disposeDropAndPaste = registerDropAndPaste(
      onFile: _handlePickedFile,
      onDragState: (hovering) {
        if (mounted && _isDraggingFile != hovering) {
          setState(() => _isDraggingFile = hovering);
        }
      },
    );
  }

  @override
  void didUpdateWidget(covariant ChatStage oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.store != widget.store) {
      oldWidget.store.removeListener(_syncRoomDraftIfChanged);
      widget.store.addListener(_syncRoomDraftIfChanged);
    }
    _syncRoomDraftIfChanged();
  }

  void _onInputChanged() {
    if (_restoringDraft) return;
    widget.store.setRoomComposerDraft(_boundRoomId, _inputCtrl.text);
    widget.store.notifyComposerTyping(_boundRoomId, _inputCtrl.text);
    final res = _mentionCtrl.syncInput(
      _inputCtrl.value,
      store: widget.store,
      room: widget.store.activeRoom,
    );
    if (res.closeOtherMenus) _quickMenu = null;
    if (res.changed && mounted) setState(() {});
  }

  void _selectMentionCandidate(MentionCandidate candidate) {
    final nextValue = _mentionCtrl.accept(_inputCtrl.value, candidate);
    _inputCtrl.value = nextValue;
    setState(() => _quickMenu = null);
    _inputFocus.requestFocus();
  }

  void _syncRoomDraftIfChanged() {
    final currentRoomId = widget.store.activeRoomId;
    final currentRevision = widget.store.composerDraftRevision;
    final roomChanged = currentRoomId != _boundRoomId;
    final draftForced = currentRevision != _lastDraftRevision;
    if (!roomChanged && !draftForced) return;

    if (roomChanged) {
      widget.store.setRoomComposerDraft(_boundRoomId, _inputCtrl.text);
      _boundRoomId = currentRoomId;
    }
    _lastDraftRevision = currentRevision;

    final nextDraft = widget.store.composerDraftForRoom(currentRoomId);
    if (_inputCtrl.text != nextDraft) {
      _restoringDraft = true;
      _inputCtrl.value = TextEditingValue(
        text: nextDraft,
        selection: TextSelection.collapsed(offset: nextDraft.length),
      );
      _restoringDraft = false;
    }
    final hadMention =
        _mentionCtrl.hasActiveSession || _mentionCtrl.dismissedAtOffset != null;
    _mentionCtrl.reset(currentText: _inputCtrl.text);
    if (draftForced && mounted) {
      _inputFocus.requestFocus();
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          _inputFocus.requestFocus();
        }
      });
    }
    if ((_quickMenu != null || hadMention) && mounted) {
      setState(() => _quickMenu = null);
    }
  }

  @override
  void dispose() {
    widget.store.removeListener(_syncRoomDraftIfChanged);
    _inputCtrl.removeListener(_onInputChanged);
    _disposeDropAndPaste?.call();
    _recordingTimer?.cancel();
    _voiceRecorder.dispose();
    _inputCtrl.dispose();
    _inputFocus.dispose();
    super.dispose();
  }

  Future<void> _handlePickedFile(PickedMediaFile file) async {
    if (!mounted) return;
    await widget.store.uploadAndSendFile(
      file.bytes,
      filename: file.filename,
      contentType: file.contentType,
      durationMs: file.durationMs,
    );
  }

  Future<void> _pickAndSend(String accept) async {
    setState(() => _quickMenu = null);
    final picked = await pickMediaFile(accept: accept);
    if (picked != null && mounted) {
      await _handlePickedFile(picked);
    }
  }

  Future<void> _openSendPlayableUrlModal() async {
    setState(() => _quickMenu = null);
    await showDialog<void>(
      context: context,
      builder: (_) => _SendPlayableUrlDialog(store: widget.store),
    );
  }

  Future<void> _startVoiceRecording() async {
    if (_finishingVoice) return;
    setState(() => _quickMenu = null);
    if (_isRecordingVoice) {
      await _finishVoiceRecording();
      return;
    }
    final err = await _voiceRecorder.start();
    if (!mounted) return;
    if (err != null) {
      widget.store.showToast(err, isWarn: true);
      return;
    }
    _recordingTimer?.cancel();
    setState(() {
      _isRecordingVoice = true;
      _recordingDurationMs = 0;
    });
    _recordingTimer = Timer.periodic(const Duration(milliseconds: 200), (_) {
      if (!mounted || !_isRecordingVoice) return;
      setState(() => _recordingDurationMs = _voiceRecorder.elapsedMs);
    });
  }

  Future<void> _finishVoiceRecording() async {
    if (_finishingVoice) return;
    _finishingVoice = true;
    _recordingTimer?.cancel();
    _recordingTimer = null;
    try {
      final result = await _voiceRecorder.stop();
      if (mounted) {
        setState(() {
          _isRecordingVoice = false;
          _recordingDurationMs = 0;
        });
      }
      if (result.file != null) {
        await _handlePickedFile(result.file!);
      } else if (mounted) {
        widget.store.showToast(
          result.error ?? '语音录制失败，请重试或改用“上传语音”',
          isWarn: true,
        );
      }
    } finally {
      _finishingVoice = false;
    }
  }

  Future<void> _cancelVoiceRecording() async {
    _recordingTimer?.cancel();
    _recordingTimer = null;
    await _voiceRecorder.cancel();
    if (mounted) {
      setState(() {
        _isRecordingVoice = false;
        _recordingDurationMs = 0;
      });
    }
  }

  void _send() {
    final text = _inputCtrl.text.trim();
    if (text.isEmpty) return;
    _mentionCtrl.reset();
    _inputCtrl.clear();
    setState(() => _quickMenu = null);
    widget.store.sendMessage(text);
  }

  void _insertText(String value, {bool append = false}) {
    final nextText = append ? '${_inputCtrl.text}$value' : value;
    _mentionCtrl.reset(currentText: nextText);
    _inputCtrl.text = nextText;
    _inputCtrl.selection = TextSelection.collapsed(offset: nextText.length);
    setState(() => _quickMenu = null);
    _inputFocus.requestFocus();
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final room = store.activeRoom;
    if (room == null) {
      return const ColoredBox(
        color: AppColors.bgChatCanvas,
        child: Center(
          child: Text(
            '请选择一个会话开始聊天',
            style: TextStyle(fontSize: 13, color: AppColors.textMuted),
          ),
        ),
      );
    }

    final sub = store.roomSubtitle(room);
    final draft = store.activeDraftForRoom(room.roomId);
    final replyTarget = store.replyToSeq != null
        ? room.messages.where((m) => m.seq == store.replyToSeq).firstOrNull
        : null;
    final mentionCandidates = _mentionCtrl.visibleCandidates(store, room);
    final isMentionPickerOpen = _mentionCtrl.isOpenFor(mentionCandidates);
    final clampedMentionIndex =
        _mentionCtrl.clampedIndex(mentionCandidates.length);

    return ColoredBox(
      color: AppColors.bgChatCanvas,
      child: Stack(
        children: [
          Column(
            children: [
              _ChatHeader(
                store: store,
                room: room,
                subtitle: sub.text,
                isPrivacyHighlight: sub.isPrivacyHighlight,
                isMobile: widget.isMobile,
                compactPills: widget.isMobile || widget.compactHeaderPills,
              ),
              if (room.pinnedMessages.any((p) => !p.isExpired))
                _PinnedMessageBanner(
                  store: store,
                  room: room,
                  isMobile: widget.isMobile,
                ),
              if (room.type == RoomType.group &&
                  room.announcement.trim().isNotEmpty)
                _GroupAnnouncementBanner(
                  announcement: room.announcement.trim(),
                  isMobile: widget.isMobile,
                ),
              Expanded(
                child: ChatStreamView(
                  store: store,
                  room: room,
                  isMobile: widget.isMobile,
                ),
              ),
              if (store.typingIndicatorsForRoom(room.roomId).isNotEmpty)
                _TypingIndicatorRow(
                  typers: store.typingIndicatorsForRoom(room.roomId),
                  isMobile: widget.isMobile,
                ),
              if (room.dissolved)
                _DissolvedNoticeBar(isMobile: widget.isMobile)
              else if (store.multiSelectMode)
                _MultiSelectBar(store: store, isMobile: widget.isMobile)
              else
                _ComposerArea(
                  store: store,
                  room: room,
                  isMobile: widget.isMobile,
                  controller: _inputCtrl,
                  focusNode: _inputFocus,
                  draft: draft,
                  replyTarget: replyTarget,
                  activeQuickMenu: _quickMenu,
                  isMentionPickerOpen: isMentionPickerOpen,
                  mentionCandidates: mentionCandidates,
                  mentionSelectedIndex: clampedMentionIndex,
                  isRecordingVoice: _isRecordingVoice,
                  recordingDurationMs: _recordingDurationMs,
                  onToggleMenu: (type) {
                    setState(() {
                      _mentionCtrl.dismiss();
                      _quickMenu = _quickMenu == type ? null : type;
                    });
                  },
                  onCloseMenu: () => setState(() => _quickMenu = null),
                  onToggleMentionPicker: () {
                    setState(() {
                      _quickMenu = null;
                      _mentionCtrl.toggleManual(_inputCtrl.value);
                    });
                    if (_mentionCtrl.hasActiveSession) {
                      _inputFocus.requestFocus();
                    }
                  },
                  onDismissMentionPicker: () =>
                      setState(() => _mentionCtrl.dismiss()),
                  onSelectMention: _selectMentionCandidate,
                  onMoveMentionSelection: (delta) => setState(
                    () => _mentionCtrl.moveSelection(
                      delta,
                      mentionCandidates.length,
                    ),
                  ),
                  onAcceptMentionSelection: () {
                    if (mentionCandidates.isNotEmpty) {
                      _selectMentionCandidate(
                        mentionCandidates[clampedMentionIndex],
                      );
                    }
                  },
                  onHoverMentionIndex: (idx) {
                    if (_mentionCtrl.selectedIndex != idx) {
                      setState(() => _mentionCtrl.selectedIndex = idx);
                    }
                  },
                  onSend: _send,
                  onInsertText: (v, {bool append = false}) =>
                      _insertText(v, append: append),
                  onPickMedia: _pickAndSend,
                  onOpenPlayableUrlModal: _openSendPlayableUrlModal,
                  onToggleVoiceRecord: _startVoiceRecording,
                  onFinishVoiceRecord: _finishVoiceRecording,
                  onCancelVoiceRecord: _cancelVoiceRecording,
                ),
            ],
          ),
          if (_isDraggingFile)
            Positioned.fill(
              child: IgnorePointer(
                child: Container(
                  color: AppColors.bubbleSelf.withValues(alpha: 0.08),
                  alignment: Alignment.center,
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 24,
                      vertical: 18,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.bgApp,
                      borderRadius: BorderRadius.circular(16),
                      border: Border.all(
                        color: AppColors.bubbleSelf,
                        width: 1.5,
                      ),
                      boxShadow: const [
                        BoxShadow(
                          color: Color(0x1A0F172A),
                          blurRadius: 16,
                          offset: Offset(0, 6),
                        ),
                      ],
                    ),
                    child: const Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        LinearIcon(
                          LinearIconKind.file,
                          size: 28,
                          color: AppColors.bubbleSelf,
                        ),
                        SizedBox(height: 8),
                        Text(
                          '松开鼠标即可上传并发送文件',
                          style: TextStyle(
                            fontSize: 13.5,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textPrimary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }
}

class _PinnedMessageBanner extends StatefulWidget {
  const _PinnedMessageBanner({
    required this.store,
    required this.room,
    required this.isMobile,
  });

  final AppStore store;
  final RoomState room;
  final bool isMobile;

  @override
  State<_PinnedMessageBanner> createState() => _PinnedMessageBannerState();
}

class _PinnedMessageBannerState extends State<_PinnedMessageBanner> {
  static final int _maxTimerWindowMs = const Duration(hours: 24).inMilliseconds;
  int _activeIndex = 0;
  Timer? _expiryTimer;

  @override
  void initState() {
    super.initState();
    _scheduleExpiryTimer();
  }

  @override
  void didUpdateWidget(covariant _PinnedMessageBanner oldWidget) {
    super.didUpdateWidget(oldWidget);
    final oldPins = oldWidget.room.pinnedMessages.where((p) => !p.isExpired).toList();
    final newPins = widget.room.pinnedMessages.where((p) => !p.isExpired).toList();
    final oldTopSeq = oldPins.firstOrNull?.seq;
    final newTopSeq = newPins.firstOrNull?.seq;
    if (oldWidget.room.roomId != widget.room.roomId || oldTopSeq != newTopSeq) {
      _activeIndex = 0;
    } else if (_activeIndex >= newPins.length) {
      _activeIndex = 0;
    }
    _scheduleExpiryTimer();
  }

  void _scheduleExpiryTimer() {
    _expiryTimer?.cancel();
    _expiryTimer = null;
    final now = DateTime.now().millisecondsSinceEpoch;
    int? soonestDiffMs;
    for (final pin in widget.room.pinnedMessages) {
      if (pin.expiresAtMs <= 0) continue;
      final diffMs = pin.expiresAtMs - now;
      if (diffMs > 0 && diffMs <= _maxTimerWindowMs) {
        if (soonestDiffMs == null || diffMs < soonestDiffMs) {
          soonestDiffMs = diffMs;
        }
      }
    }
    if (soonestDiffMs == null) return;
    _expiryTimer = Timer(Duration(milliseconds: soonestDiffMs + 1), () {
      if (!mounted) return;
      setState(() {});
      _scheduleExpiryTimer();
    });
  }

  @override
  void dispose() {
    _expiryTimer?.cancel();
    _expiryTimer = null;
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final pins = widget.room.pinnedMessages.where((p) => !p.isExpired).toList();
    if (pins.isEmpty) return const SizedBox.shrink();
    final safeIdx = _activeIndex.clamp(0, pins.length - 1);
    final pin = pins[safeIdx];
    final labelText =
        pin.label.trim().isNotEmpty ? pin.label.trim() : '置顶消息 #${pin.seq}';
    final canUnpin =
        widget.room.isAdmin(widget.store.actorId) && !widget.room.dissolved;

    return Container(
      key: const ValueKey('pinned_message_banner'),
      width: double.infinity,
      padding: EdgeInsets.symmetric(
        horizontal: widget.isMobile ? 12 : 18,
        vertical: 7,
      ),
      decoration: const BoxDecoration(
        color: AppColors.bgApp,
        border: Border(
          bottom: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      child: Row(
        children: [
          const LinearIcon(
            LinearIconKind.pin,
            size: 13.5,
            color: AppColors.bubbleSelf,
          ),
          const SizedBox(width: 8),
          Expanded(
            child: InkWell(
              key: ValueKey('pinned_banner_jump_${pin.seq}'),
              borderRadius: BorderRadius.circular(6),
              onTap: () => unawaited(widget.store.jumpToPinnedMessage(pin.seq)),
              child: Padding(
                padding: const EdgeInsets.symmetric(vertical: 1),
                child: Text(
                  labelText,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w500,
                    color: AppColors.textPrimary,
                    height: 1.3,
                  ),
                ),
              ),
            ),
          ),
          if (pins.length > 1) ...[
            const SizedBox(width: 8),
            Tooltip(
              message: '切换置顶消息',
              child: InkWell(
                key: const ValueKey('pinned_banner_cycle'),
                borderRadius: BorderRadius.circular(AppRadii.pill),
                onTap: () {
                  setState(() {
                    _activeIndex = (safeIdx + 1) % pins.length;
                  });
                },
                child: Container(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                  decoration: BoxDecoration(
                    color: AppColors.surfaceInput,
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                    border: Border.all(color: AppColors.borderHairline),
                  ),
                  child: Text(
                    '${safeIdx + 1}/${pins.length}',
                    style: const TextStyle(
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textSecondary,
                      fontFeatures: [FontFeature.tabularFigures()],
                    ),
                  ),
                ),
              ),
            ),
          ],
          if (canUnpin) ...[
            const SizedBox(width: 6),
            Tooltip(
              message: '取消置顶',
              child: InkWell(
                key: ValueKey('pinned_banner_unpin_${pin.seq}'),
                borderRadius: BorderRadius.circular(6),
                onTap: () => unawaited(widget.store.unpinRoomMessage(pin.seq)),
                child: const Padding(
                  padding: EdgeInsets.all(3),
                  child: LinearIcon(
                    LinearIconKind.close,
                    size: 13,
                    color: AppColors.textMuted,
                  ),
                ),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _GroupAnnouncementBanner extends StatefulWidget {
  const _GroupAnnouncementBanner({
    required this.announcement,
    required this.isMobile,
  });

  final String announcement;
  final bool isMobile;

  @override
  State<_GroupAnnouncementBanner> createState() =>
      _GroupAnnouncementBannerState();
}

class _GroupAnnouncementBannerState extends State<_GroupAnnouncementBanner> {
  bool _expanded = false;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: () => setState(() => _expanded = !_expanded),
      child: Container(
        width: double.infinity,
        padding: EdgeInsets.symmetric(
          horizontal: widget.isMobile ? 12 : 18,
          vertical: 8,
        ),
        decoration: const BoxDecoration(
          color: AppColors.gateTint,
          border: Border(
            bottom: BorderSide(color: AppColors.gateBorder),
          ),
        ),
        child: Row(
          crossAxisAlignment: _expanded
              ? CrossAxisAlignment.start
              : CrossAxisAlignment.center,
          children: [
            const Padding(
              padding: EdgeInsets.only(top: 1),
              child: LinearIcon(
                LinearIconKind.megaphone,
                size: 13.5,
                color: AppColors.gateAccent,
              ),
            ),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                '群公告：${widget.announcement}',
                maxLines: _expanded ? null : 1,
                overflow:
                    _expanded ? TextOverflow.visible : TextOverflow.ellipsis,
                style: const TextStyle(
                  fontSize: 12,
                  fontWeight: FontWeight.w600,
                  color: Color(0xFF92400E),
                  height: 1.45,
                ),
              ),
            ),
            const SizedBox(width: 8),
            Text(
              _expanded ? '收起' : '展开',
              style: const TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w600,
                color: AppColors.gateAccent,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _TypingIndicatorRow extends StatelessWidget {
  const _TypingIndicatorRow({
    required this.typers,
    required this.isMobile,
  });

  final List<TypingIndicator> typers;
  final bool isMobile;

  @override
  Widget build(BuildContext context) {
    final names = typers.map((t) => t.displayName).take(3).join('、');
    final suffix = typers.length > 3 ? ' 等 ${typers.length} 人' : '';
    return Padding(
      padding: EdgeInsets.fromLTRB(
        isMobile ? 14 : 22,
        2,
        isMobile ? 14 : 22,
        2,
      ),
      child: Align(
        alignment: Alignment.centerLeft,
        child: Text(
          '$names$suffix 正在输入…',
          style: const TextStyle(
            fontSize: 11.5,
            fontWeight: FontWeight.w500,
            color: AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

class _DissolvedNoticeBar extends StatelessWidget {
  const _DissolvedNoticeBar({required this.isMobile});

  final bool isMobile;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: EdgeInsets.fromLTRB(
        isMobile ? 10 : 18,
        6,
        isMobile ? 10 : 18,
        isMobile ? 12 : 14,
      ),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
      decoration: BoxDecoration(
        color: AppColors.surfaceInput,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: AppColors.borderHairline),
      ),
      child: const Row(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          LinearIcon(
            LinearIconKind.lock,
            size: 14,
            color: AppColors.textMuted,
          ),
          SizedBox(width: 6),
          Text(
            '该群聊已解散，仅可查看历史消息',
            style: TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
              color: AppColors.textSecondary,
            ),
          ),
        ],
      ),
    );
  }
}
