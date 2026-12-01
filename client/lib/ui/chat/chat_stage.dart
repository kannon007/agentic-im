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
import 'chat_stream_view.dart';

enum _QuickMenuType { attach, at, emoji, slash }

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
  bool _restoringDraft = false;

  @override
  void initState() {
    super.initState();
    _boundRoomId = widget.store.activeRoomId;
    final initialDraft = widget.store.composerDraftForRoom(_boundRoomId);
    if (initialDraft.isNotEmpty) {
      _inputCtrl.value = TextEditingValue(
        text: initialDraft,
        selection: TextSelection.collapsed(offset: initialDraft.length),
      );
    }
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
  }

  void _syncRoomDraftIfChanged() {
    final currentRoomId = widget.store.activeRoomId;
    if (currentRoomId == _boundRoomId) return;
    widget.store.setRoomComposerDraft(_boundRoomId, _inputCtrl.text);
    _boundRoomId = currentRoomId;
    final nextDraft = widget.store.composerDraftForRoom(currentRoomId);
    _restoringDraft = true;
    _inputCtrl.value = TextEditingValue(
      text: nextDraft,
      selection: TextSelection.collapsed(offset: nextDraft.length),
    );
    _restoringDraft = false;
    if (_quickMenu != null && mounted) {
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
    _inputCtrl.clear();
    setState(() => _quickMenu = null);
    widget.store.sendMessage(text);
  }

  void _insertText(String value, {bool append = false}) {
    final nextText = append ? '${_inputCtrl.text}$value' : value;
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
                  isRecordingVoice: _isRecordingVoice,
                  recordingDurationMs: _recordingDurationMs,
                  onToggleMenu: (type) {
                    setState(() {
                      _quickMenu = _quickMenu == type ? null : type;
                    });
                  },
                  onCloseMenu: () => setState(() => _quickMenu = null),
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

class _ChatHeader extends StatelessWidget {
  const _ChatHeader({
    required this.store,
    required this.room,
    required this.subtitle,
    required this.isPrivacyHighlight,
    required this.isMobile,
    required this.compactPills,
  });

  final AppStore store;
  final RoomState room;
  final String subtitle;
  final bool isPrivacyHighlight;
  final bool isMobile;
  final bool compactPills;

  @override
  Widget build(BuildContext context) {
    final appsList = room.apps.values.toList();

    return Container(
      height: 60,
      padding: EdgeInsets.symmetric(horizontal: isMobile ? 12 : 18),
      decoration: const BoxDecoration(
        color: AppColors.bgApp,
        border: Border(
          bottom: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      child: Row(
        children: [
          if (isMobile) ...[
            IconButton(
              padding: EdgeInsets.zero,
              constraints: const BoxConstraints(minWidth: 28, minHeight: 28),
              onPressed: store.mobileBackToList,
              icon: const LinearIcon(
                LinearIconKind.back,
                size: 20,
                color: AppColors.bubbleSelf,
                strokeWidth: 2.2,
              ),
              tooltip: '返回会话列表',
            ),
            const SizedBox(width: 6),
          ],
          AvatarBadge(
            text: store.roomAvatarText(room),
            avatarClass: store.roomAvatarClass(room),
            avatarUrl: store.roomAvatarUrl(room),
            size: 34,
            isBot: room.type == RoomType.dmBot,
          ),
          const SizedBox(width: 10),
          Expanded(
            child: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  store.roomDisplayName(room),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 15,
                    fontWeight: FontWeight.w700,
                    color: AppColors.textPrimary,
                  ),
                ),
                Text(
                  isMobile
                      ? subtitle.replaceFirst(' 个 Bot 可读全群消息', ' Bot 可读全群')
                      : subtitle,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: isMobile ? 11 : 12,
                    fontWeight:
                        isPrivacyHighlight ? FontWeight.w600 : FontWeight.w400,
                    color: isPrivacyHighlight
                        ? AppColors.agentAccent
                        : AppColors.textSecondary,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              ..._buildAppPills(appsList),
              if (room.type == RoomType.group ||
                  room.type == RoomType.dmBot) ...[
                if (appsList.isNotEmpty) const SizedBox(width: 6),
                _HeaderMoreButton(
                  active: (room.type == RoomType.group &&
                          store.drawerMode == DrawerMode.groupSettings) ||
                      (room.type == RoomType.dmBot &&
                          store.drawerMode == DrawerMode.botProfile),
                  tooltip: room.type == RoomType.group
                      ? '群设置与 Bot 权限'
                      : 'Bot 资料与安全设置',
                  onTap: () {
                    if (room.type == RoomType.group) {
                      if (store.drawerMode == DrawerMode.groupSettings) {
                        store.closeDrawer();
                      } else {
                        store.openGroupSettingsDrawer();
                      }
                    } else {
                      if (store.drawerMode == DrawerMode.botProfile) {
                        store.closeDrawer();
                      } else {
                        store.openBotProfileDrawer();
                      }
                    }
                  },
                ),
              ],
            ],
          ),
        ],
      ),
    );
  }

  List<Widget> _buildAppPills(List<AppSpec> appsList) {
    if (appsList.isEmpty) return const <Widget>[];
    if (appsList.length == 1) {
      final app = appsList.first;
      final countLabel = app.isExternalWeb
          ? '外部'
          : '${(room.entities[app.appId] ?? const []).length}';
      final isActive =
          store.drawerMode == DrawerMode.app && store.activeAppId == app.appId;
      return [
        _AppHeaderPill(
          icon: appLinearIconForKey(app.icon),
          label: app.name,
          countLabel: countLabel,
          active: isActive,
          compact: isMobile,
          onTap: () =>
              isActive ? store.closeDrawer() : store.openAppDrawer(app.appId),
        ),
      ];
    }

    if (compactPills) {
      final isAnyOpen = store.drawerMode == DrawerMode.app;
      final targetAppId = (store.activeAppId != null &&
              room.apps.containsKey(store.activeAppId))
          ? store.activeAppId!
          : appsList.first.appId;
      return [
        _AppHeaderPill(
          icon: LinearIconKind.apps,
          label: '应用',
          countLabel: '${appsList.length}',
          active: isAnyOpen,
          compact: true,
          onTap: () =>
              isAnyOpen ? store.closeDrawer() : store.openAppDrawer(targetAppId),
        ),
      ];
    }

    final pills = <Widget>[];
    for (final app in appsList.take(2)) {
      final countLabel = app.isExternalWeb
          ? '外部'
          : '${(room.entities[app.appId] ?? const []).length}';
      final isActive =
          store.drawerMode == DrawerMode.app && store.activeAppId == app.appId;
      if (pills.isNotEmpty) pills.add(const SizedBox(width: 6));
      pills.add(
        _AppHeaderPill(
          icon: appLinearIconForKey(app.icon),
          label: app.name,
          countLabel: countLabel,
          active: isActive,
          compact: false,
          onTap: () =>
              isActive ? store.closeDrawer() : store.openAppDrawer(app.appId),
        ),
      );
    }

    if (appsList.length >= 3) {
      final activeIdx =
          appsList.indexWhere((a) => a.appId == store.activeAppId);
      final isOverflowActive =
          store.drawerMode == DrawerMode.app && activeIdx >= 2;
      pills.add(const SizedBox(width: 6));
      pills.add(
        _AppHeaderPill(
          icon: LinearIconKind.apps,
          label: '全部',
          countLabel: '${appsList.length}',
          active: isOverflowActive,
          compact: false,
          onTap: () => isOverflowActive
              ? store.closeDrawer()
              : store.openAppDrawer(appsList[2].appId),
        ),
      );
    }
    return pills;
  }
}

class _AppHeaderPill extends StatelessWidget {
  const _AppHeaderPill({
    required this.icon,
    required this.label,
    required this.countLabel,
    required this.active,
    required this.compact,
    required this.onTap,
  });

  final LinearIconKind icon;
  final String label;
  final String countLabel;
  final bool active;
  final bool compact;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        height: 30,
        padding: EdgeInsets.symmetric(horizontal: compact ? 9 : 11),
        decoration: BoxDecoration(
          color: active ? AppColors.pillActiveBg : AppColors.bgApp,
          borderRadius: BorderRadius.circular(AppRadii.pill),
          border: Border.all(
            color: active
                ? AppColors.pillActiveBorder
                : AppColors.borderHairline,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            LinearIcon(
              icon,
              size: 14,
              color: active ? AppColors.bubbleSelf : AppColors.textPrimary,
            ),
            const SizedBox(width: 5),
            Text(
              label,
              style: TextStyle(
                fontSize: compact ? 11.5 : 12,
                fontWeight: FontWeight.w600,
                color: active ? AppColors.bubbleSelf : AppColors.textPrimary,
              ),
            ),
            const SizedBox(width: 5),
            Container(
              padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
              decoration: BoxDecoration(
                color: active
                    ? const Color(0xFFDBEAFE)
                    : AppColors.surfaceInput,
                borderRadius: BorderRadius.circular(99),
              ),
              child: Text(
                countLabel,
                style: TextStyle(
                  fontSize: 11,
                  fontWeight: FontWeight.w700,
                  color: active
                      ? AppColors.bubbleSelf
                      : AppColors.textSecondary,
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _HeaderMoreButton extends StatelessWidget {
  const _HeaderMoreButton({
    required this.active,
    required this.tooltip,
    required this.onTap,
  });

  final bool active;
  final String tooltip;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(99),
        child: Container(
          width: 30,
          height: 30,
          decoration: BoxDecoration(
            shape: BoxShape.circle,
            color: active ? AppColors.pillActiveBg : AppColors.bgApp,
            border: Border.all(
              color: active
                  ? AppColors.pillActiveBorder
                  : AppColors.borderHairline,
            ),
          ),
          alignment: Alignment.center,
          child: LinearIcon(
            LinearIconKind.more,
            size: 16,
            color: active ? AppColors.bubbleSelf : AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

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
    required this.isRecordingVoice,
    required this.recordingDurationMs,
    required this.onToggleMenu,
    required this.onCloseMenu,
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
  final bool isRecordingVoice;
  final int recordingDurationMs;
  final void Function(_QuickMenuType type) onToggleMenu;
  final VoidCallback onCloseMenu;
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
          if (activeQuickMenu != null)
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
                  onTap: () => onToggleMenu(_QuickMenuType.at),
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
                        if (event is KeyDownEvent &&
                            event.logicalKey == LogicalKeyboardKey.enter &&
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

class _QuickMenuPopup extends StatelessWidget {
  const _QuickMenuPopup({
    required this.store,
    required this.room,
    required this.type,
    required this.onClose,
    required this.onInsertText,
    required this.onPickMedia,
    required this.onOpenPlayableUrlModal,
    required this.onStartVoice,
  });

  final AppStore store;
  final RoomState room;
  final _QuickMenuType type;
  final VoidCallback onClose;
  final void Function(String value, {bool append}) onInsertText;
  final void Function(String accept) onPickMedia;
  final VoidCallback onOpenPlayableUrlModal;
  final VoidCallback onStartVoice;

  @override
  Widget build(BuildContext context) {
    final chips = <Widget>[];
    if (type == _QuickMenuType.attach) {
      chips.addAll([
        _QuickChip(
          icon: LinearIconKind.image,
          label: '发送图片',
          onTap: () => onPickMedia('image/png,image/jpeg,image/webp,image/gif'),
        ),
        _QuickChip(
          icon: LinearIconKind.video,
          label: '发送视频',
          onTap: () => onPickMedia('video/mp4,video/webm'),
        ),
        _QuickChip(
          icon: LinearIconKind.file,
          label: '发送文件',
          onTap: () => onPickMedia('*/*'),
        ),
        _QuickChip(
          icon: LinearIconKind.code,
          label: '互动网页',
          onTap: () => onPickMedia('.html,.htm,text/html'),
        ),
        _QuickChip(
          icon: LinearIconKind.link,
          label: '互动网址',
          onTap: onOpenPlayableUrlModal,
        ),
        _QuickChip(
          icon: LinearIconKind.mic,
          label: '录制语音',
          onTap: onStartVoice,
        ),
        _QuickChip(
          icon: LinearIconKind.play,
          label: '上传语音',
          onTap: () => onPickMedia('.wav,.webm,.ogg,.mp3,audio/*'),
        ),
      ]);
    } else if (type == _QuickMenuType.emoji) {
      const emojis = ['👍', '😄', '🎉', '🔥', '❤️', '👌', '🚀', '🤔'];
      for (final e in emojis) {
        chips.add(
          _QuickChip(
            label: e,
            onTap: () => onInsertText(e, append: true),
          ),
        );
      }
    } else if (type == _QuickMenuType.at) {
      final activeBots = room.botsInRoom
          .map((rb) => store.findBot(rb.botId))
          .where((b) => b != null && b.enabled)
          .cast<BotAccount>()
          .toList();
      for (final b in activeBots) {
        chips.add(
          _QuickChip(
            label: '@${b.name}',
            onTap: () => onInsertText('@${b.name} '),
          ),
        );
      }
      for (final uid in room.members.where((id) => id != store.actorId)) {
        final u = store.users[uid];
        if (u != null) {
          chips.add(
            _QuickChip(
              label: '@${u.shortName}',
              onTap: () => onInsertText('@${u.shortName} '),
            ),
          );
        }
      }
      if (chips.isEmpty) {
        chips.add(
          _QuickChip(
            label: '当前会话无可提及对象',
            onTap: onClose,
          ),
        );
      }
    } else if (type == _QuickMenuType.slash) {
      if (room.type == RoomType.group) {
        chips.add(
          _QuickChip(
            label: '发一条闲置信息',
            onTap: () => onInsertText('出九新 AirPods Pro 900元 包邮'),
          ),
        );
        if (room.isAdmin(store.actorId) && room.botsInRoom.isNotEmpty) {
          final firstBot = store.findBot(room.botsInRoom.first.botId);
          if (firstBot != null) {
            chips.add(
              _QuickChip(
                label: '让群内 Bot 建记账',
                onTap: () => onInsertText('@${firstBot.name} 建一个露营 AA 记账'),
              ),
            );
          }
        }
      } else if (room.type == RoomType.dmBot) {
        chips.addAll([
          _QuickChip(
            label: '总结今天未读重点',
            onTap: () => onInsertText('帮我总结今天各群里的重点事项'),
          ),
          _QuickChip(
            label: '检查近期任务进度',
            onTap: () => onInsertText('帮我看看最近任务清单进度'),
          ),
        ]);
      }
    }

    return Container(
      padding: const EdgeInsets.all(6),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x1E0F172A),
            blurRadius: 20,
            offset: Offset(0, 8),
          ),
        ],
      ),
      child: Wrap(spacing: 6, runSpacing: 6, children: chips),
    );
  }
}

class _QuickChip extends StatelessWidget {
  const _QuickChip({
    this.icon,
    required this.label,
    required this.onTap,
  });

  final LinearIconKind? icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: AppColors.surfaceSubtle,
          borderRadius: BorderRadius.circular(AppRadii.pill),
          border: Border.all(color: AppColors.borderHairline),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (icon != null) ...[
              LinearIcon(icon!, size: 13, color: AppColors.textPrimary),
              const SizedBox(width: 5),
            ],
            Text(
              label,
              style: const TextStyle(
                fontSize: 12,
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

class _MultiSelectBar extends StatelessWidget {
  const _MultiSelectBar({
    required this.store,
    required this.isMobile,
  });

  final AppStore store;
  final bool isMobile;

  @override
  Widget build(BuildContext context) {
    final count = store.selectedMessageSeqs.length;
    final seqs = store.selectedMessageSeqs.toList();
    return Container(
      margin: EdgeInsets.fromLTRB(
        isMobile ? 10 : 18,
        6,
        isMobile ? 10 : 18,
        isMobile ? 12 : 14,
      ),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(18),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x0D0F172A),
            blurRadius: 10,
            offset: Offset(0, 2),
          ),
        ],
      ),
      child: Wrap(
        spacing: 8,
        runSpacing: 8,
        alignment: WrapAlignment.spaceBetween,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Text(
            '已选 $count 条消息',
            style: const TextStyle(
              fontSize: 13,
              fontWeight: FontWeight.w600,
              color: AppColors.textPrimary,
            ),
          ),
          Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              OutlinedButton(
                onPressed: count > 0
                    ? () => showForwardRoomPickerDialog(
                          context,
                          store,
                          seqs,
                          merge: false,
                        )
                    : null,
                style: OutlinedButton.styleFrom(
                  foregroundColor: AppColors.bubbleSelf,
                  side: const BorderSide(color: AppColors.pillActiveBorder),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                  ),
                ),
                child: const Text(
                  '逐条转发',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: 8),
              ElevatedButton(
                onPressed: count > 0
                    ? () => showForwardRoomPickerDialog(
                          context,
                          store,
                          seqs,
                          merge: true,
                        )
                    : null,
                style: ElevatedButton.styleFrom(
                  backgroundColor: AppColors.bubbleSelf,
                  foregroundColor: Colors.white,
                  elevation: 0,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                  ),
                ),
                child: const Text(
                  '合并转发',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: 8),
              TextButton(
                onPressed: store.exitMultiSelect,
                style: TextButton.styleFrom(
                  foregroundColor: AppColors.textSecondary,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 10,
                    vertical: 6,
                  ),
                  minimumSize: Size.zero,
                  tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                ),
                child: const Text(
                  '取消',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
            ],
          ),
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

class _SendPlayableUrlDialog extends StatefulWidget {
  const _SendPlayableUrlDialog({required this.store});

  final AppStore store;

  @override
  State<_SendPlayableUrlDialog> createState() => _SendPlayableUrlDialogState();
}

class _SendPlayableUrlDialogState extends State<_SendPlayableUrlDialog> {
  final TextEditingController _urlCtrl = TextEditingController();
  final TextEditingController _titleCtrl = TextEditingController();
  String? _urlError;
  bool _sending = false;

  @override
  void dispose() {
    _urlCtrl.dispose();
    _titleCtrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_sending) return;
    final safeUrl = sanitizePlayableWebUrl(_urlCtrl.text);
    if (safeUrl == null) {
      setState(() => _urlError = '请输入有效的 http:// 或 https:// 网址');
      return;
    }
    setState(() {
      _urlError = null;
      _sending = true;
    });
    final ok = await widget.store.sendPlayableUrl(
      url: safeUrl,
      title: _titleCtrl.text,
    );
    if (!mounted) return;
    if (ok) {
      Navigator.of(context).pop();
    } else {
      setState(() => _sending = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 420,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          const ProtoModalHeader(
            title: '发送互动网址',
            subtitle: '输入互动网页地址（支持加载外部资源，在独立沙箱中打开）',
          ),
          const SizedBox(height: 14),
          ProtoFormField(
            label: '网页地址',
            controller: _urlCtrl,
            hintText: 'https://example.com/page/',
            autofocus: true,
            errorText: _urlError,
            keyboardType: TextInputType.url,
            textInputAction: TextInputAction.next,
            onChanged: (_) {
              if (_urlError != null) {
                setState(() => _urlError = null);
              }
            },
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '卡片标题（可选）',
            controller: _titleCtrl,
            hintText: '例如：互动演示 / 实用工具 / 小游戏',
            textInputAction: TextInputAction.done,
            onSubmitted: (_) => unawaited(_submit()),
          ),
          const SizedBox(height: 16),
          ProtoModalFooter(
            confirmLabel: '发送',
            isBusy: _sending,
            onConfirm: () => unawaited(_submit()),
          ),
        ],
      ),
    );
  }
}
