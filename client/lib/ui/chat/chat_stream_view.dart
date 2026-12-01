import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../services/clipboard_helper.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../a2ui/a2ui_card_widget.dart';
import '../apps/external_web_embed.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/bot_and_app_dialogs.dart';
import '../widgets/http_safe_selection_area.dart';
import '../widgets/proto_modal.dart';
import 'media_viewer.dart';
import 'zero_exfil_markdown_text.dart';

int? _parseClockMinutes(String timeStr) {
  final m = RegExp(r'^(\d{1,2}):(\d{2})$').firstMatch(timeStr.trim());
  if (m == null) return null;
  final h = int.tryParse(m.group(1)!);
  final min = int.tryParse(m.group(2)!);
  if (h == null || min == null) return null;
  return h * 60 + min;
}

String _formatDividerLabel(String day, String timeStr) {
  final t = timeStr.trim();
  if (day.isNotEmpty && day != '今天') {
    return t.isNotEmpty ? '$day $t' : day;
  }
  return t.isNotEmpty ? t : '今天';
}

/// Computes centered whisper-quiet time divider labels per message index
/// when the day changes or the gap is `>= 5` minutes.
List<String?> computeTimeDividers(List<RoomMessage> messages) {
  final labels = List<String?>.filled(messages.length, null);
  String? lastDay;
  int? lastMin;

  for (var i = 0; i < messages.length; i++) {
    final m = messages[i];
    final day = m.dayGroup.isNotEmpty ? m.dayGroup : '今天';
    final curMin = _parseClockMinutes(m.timeLabel);
    if (m.kind == MessageKind.system) {
      if (day != lastDay) {
        labels[i] = day;
        lastDay = day;
      }
      continue;
    }
    final needDivider = day != lastDay ||
        (curMin != null &&
            lastMin != null &&
            (curMin - lastMin).abs() >= 5) ||
        (lastMin == null && curMin != null);
    if (needDivider) {
      labels[i] = _formatDividerLabel(day, m.timeLabel);
    }
    lastDay = day;
    if (curMin != null) {
      lastMin = curMin;
    }
  }
  return labels;
}

/// WeChat ultra-clean message stream:
/// - Zero read-receipt checkmarks and zero timestamps inside bubbles
/// - Centered muted tabular-nums time dividers between >= 5m or day-change groups
/// - 4px tight grouping with convergent corners for consecutive same-actor bubbles
/// - External non-disableable `由「...」代回` badge & streaming `停止` controls
class ChatStreamView extends StatefulWidget {
  const ChatStreamView({
    super.key,
    required this.store,
    required this.room,
    required this.isMobile,
  });

  final AppStore store;
  final RoomState room;
  final bool isMobile;

  @override
  State<ChatStreamView> createState() => _ChatStreamViewState();
}

class _ChatStreamViewState extends State<ChatStreamView> {
  final ScrollController _scrollCtrl = ScrollController();
  final Map<int, GlobalKey> _messageKeys = <int, GlobalKey>{};
  bool _showJumpToBottom = false;
  int? _lastJumpedHighlightSeq;
  String? _lastRoomId;
  double _prevMaxScrollExtent = 0.0;
  double _prevPixels = 0.0;
  bool _pendingPreservePrepend = false;
  String _selectedStreamText = '';

  @override
  void initState() {
    super.initState();
    _lastRoomId = widget.room.roomId;
    _scrollCtrl.addListener(_onScroll);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      if (widget.store.highlightedSeq != null) {
        _scrollToSeq(widget.store.highlightedSeq!);
      } else if (_scrollCtrl.hasClients) {
        _scrollCtrl.jumpTo(_scrollCtrl.position.maxScrollExtent);
      }
    });
  }

  @override
  void didUpdateWidget(covariant ChatStreamView oldWidget) {
    super.didUpdateWidget(oldWidget);
    final roomChanged = oldWidget.room.roomId != widget.room.roomId;
    final oldMsgs = oldWidget.room.messages;
    final newMsgs = widget.room.messages;

    final prepended = !roomChanged &&
        oldMsgs.isNotEmpty &&
        newMsgs.length > oldMsgs.length &&
        newMsgs.first.seq < oldMsgs.first.seq;

    final appended = !roomChanged &&
        newMsgs.length > oldMsgs.length &&
        (oldMsgs.isEmpty || newMsgs.last.seq != oldMsgs.last.seq);

    if (roomChanged) {
      _lastRoomId = widget.room.roomId;
      _messageKeys.clear();
      _showJumpToBottom = false;
      _pendingPreservePrepend = false;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || !_scrollCtrl.hasClients) return;
        final hl = widget.store.highlightedSeq;
        if (hl != null) {
          _scrollToSeq(hl);
        } else {
          _scrollCtrl.jumpTo(_scrollCtrl.position.maxScrollExtent);
        }
      });
    } else if (prepended || _pendingPreservePrepend) {
      final capturedExtent = _prevMaxScrollExtent;
      final capturedPixels = _prevPixels;
      _pendingPreservePrepend = false;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (!mounted || !_scrollCtrl.hasClients) return;
        final delta = _scrollCtrl.position.maxScrollExtent - capturedExtent;
        if (delta > 0) {
          _scrollCtrl.jumpTo(
            (capturedPixels + delta).clamp(
              0.0,
              _scrollCtrl.position.maxScrollExtent,
            ),
          );
        }
      });
    } else if (appended) {
      final wasNearBottom = _scrollCtrl.hasClients &&
          (_scrollCtrl.position.maxScrollExtent - _scrollCtrl.position.pixels) <=
              140;
      if (wasNearBottom) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (!mounted || !_scrollCtrl.hasClients) return;
          _scrollCtrl.jumpTo(_scrollCtrl.position.maxScrollExtent);
        });
      }
    }

    final hl = widget.store.highlightedSeq;
    if (hl != null && hl != _lastJumpedHighlightSeq) {
      _lastJumpedHighlightSeq = hl;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) _scrollToSeq(hl);
      });
    } else if (hl == null) {
      _lastJumpedHighlightSeq = null;
    }

    final shouldShow = (_scrollCtrl.hasClients &&
            (_scrollCtrl.position.maxScrollExtent - _scrollCtrl.position.pixels) >
                220) ||
        widget.store.newMessagesBelowCount > 0;
    if (shouldShow != _showJumpToBottom) {
      setState(() => _showJumpToBottom = shouldShow);
    }
  }

  @override
  void dispose() {
    _scrollCtrl.removeListener(_onScroll);
    _scrollCtrl.dispose();
    super.dispose();
  }

  void _onScroll() {
    if (!_scrollCtrl.hasClients) return;
    final pos = _scrollCtrl.position;
    _prevMaxScrollExtent = pos.maxScrollExtent;
    _prevPixels = pos.pixels;

    final distFromBottom = pos.maxScrollExtent - pos.pixels;
    final scrolledUp = distFromBottom > 220;
    widget.store.setChatScrolledUp(scrolledUp);

    final shouldShow = scrolledUp || widget.store.newMessagesBelowCount > 0;
    if (shouldShow != _showJumpToBottom && mounted) {
      setState(() => _showJumpToBottom = shouldShow);
    }

    if (pos.pixels <= 80 &&
        widget.room.hasMoreHistory &&
        !widget.room.loadingHistory) {
      _triggerLoadOlder();
    }
  }

  void _triggerLoadOlder() {
    if (_scrollCtrl.hasClients) {
      _prevMaxScrollExtent = _scrollCtrl.position.maxScrollExtent;
      _prevPixels = _scrollCtrl.position.pixels;
      _pendingPreservePrepend = true;
    }
    unawaited(widget.store.loadOlderMessages(widget.room.roomId));
  }

  void _scrollToBottom() {
    widget.store.clearNewMessagesBelowCount();
    if (_showJumpToBottom) {
      setState(() => _showJumpToBottom = false);
    }
    if (!_scrollCtrl.hasClients) return;
    unawaited(
      _scrollCtrl.animateTo(
        _scrollCtrl.position.maxScrollExtent,
        duration: const Duration(milliseconds: 240),
        curve: Curves.easeOutCubic,
      ),
    );
  }

  void _scrollToSeq(int seq) {
    final key = _messageKeys[seq];
    final ctx = key?.currentContext;
    if (ctx != null) {
      unawaited(
        Scrollable.ensureVisible(
          ctx,
          alignment: 0.35,
          duration: const Duration(milliseconds: 220),
          curve: Curves.easeOutCubic,
        ),
      );
      return;
    }
    final msgs = widget.room.messages;
    final idx = msgs.indexWhere((m) => m.seq == seq);
    if (idx < 0 || !_scrollCtrl.hasClients || msgs.isEmpty) return;
    final ratio = idx / msgs.length;
    final targetOffset =
        (ratio * _scrollCtrl.position.maxScrollExtent).clamp(
      0.0,
      _scrollCtrl.position.maxScrollExtent,
    );
    _scrollCtrl.jumpTo(targetOffset);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final retryCtx = _messageKeys[seq]?.currentContext;
      if (retryCtx != null) {
        unawaited(
          Scrollable.ensureVisible(
            retryCtx,
            alignment: 0.35,
            duration: const Duration(milliseconds: 180),
          ),
        );
      }
    });
  }

  GlobalKey _keyForSeq(int seq) {
    return _messageKeys.putIfAbsent(seq, GlobalKey.new);
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final isMobile = widget.isMobile;
    final messages = room.messages;
    final dividers = computeTimeDividers(messages);
    final streams = store.streamsForRoom(room.roomId);
    final hasHistoryHeader = room.hasMoreHistory || room.loadingHistory;
    final headerOffset = hasHistoryHeader ? 1 : 0;
    final totalCount = headerOffset + messages.length + streams.length;
    final showPill = _showJumpToBottom || store.newMessagesBelowCount > 0;
    final pillLabel = store.newMessagesBelowCount > 0
        ? '${store.newMessagesBelowCount} 条新消息'
        : '回到底部';

    if (_lastRoomId != room.roomId) {
      _lastRoomId = room.roomId;
    }

    final listView = ListView.builder(
      controller: _scrollCtrl,
      padding: EdgeInsets.fromLTRB(
        isMobile ? 12 : 22,
        isMobile ? 16 : 26,
        isMobile ? 12 : 22,
        14,
      ),
      itemCount: totalCount,
      itemBuilder: (context, index) {
        if (hasHistoryHeader && index == 0) {
          return SelectionContainer.disabled(
            child: Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Center(
                child: room.loadingHistory
                    ? const Padding(
                        padding: EdgeInsets.symmetric(vertical: 6),
                        child: Text(
                          '加载更早消息中...',
                          style: TextStyle(
                            fontSize: 11.5,
                            color: AppColors.textMuted,
                          ),
                        ),
                      )
                    : InkWell(
                        onTap: _triggerLoadOlder,
                        borderRadius: BorderRadius.circular(AppRadii.pill),
                        child: Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 12,
                            vertical: 5,
                          ),
                          decoration: BoxDecoration(
                            color: Colors.white.withValues(alpha: 0.85),
                            borderRadius: BorderRadius.circular(AppRadii.pill),
                            border: Border.all(
                              color: AppColors.borderHairline,
                            ),
                          ),
                          child: const Text(
                            '加载更早消息',
                            style: TextStyle(
                              fontSize: 11.5,
                              fontWeight: FontWeight.w600,
                              color: AppColors.bubbleSelf,
                            ),
                          ),
                        ),
                      ),
              ),
            ),
          );
        }

        final msgIndex = index - headerOffset;
        if (msgIndex >= messages.length) {
          final stream = streams[msgIndex - messages.length];
          return _StreamingRow(
            store: store,
            room: room,
            stream: stream,
          );
        }

        final m = messages[msgIndex];
        final divider = dividers[msgIndex];

        final prev = msgIndex > 0 ? messages[msgIndex - 1] : null;
        final next =
            msgIndex + 1 < messages.length ? messages[msgIndex + 1] : null;
        final day = m.dayGroup.isNotEmpty ? m.dayGroup : '今天';
        final prevDay = prev != null
            ? (prev.dayGroup.isNotEmpty ? prev.dayGroup : '今天')
            : null;
        final nextDay = next != null
            ? (next.dayGroup.isNotEmpty ? next.dayGroup : '今天')
            : null;
        final canChain = !m.recalled &&
            (m.kind == MessageKind.human || m.kind == MessageKind.bot);
        final samePrev = canChain &&
            divider == null &&
            prev != null &&
            prevDay == day &&
            prev.isGroupable &&
            prev.actorId == m.actorId;
        final sameNext = canChain &&
            m.isGroupable &&
            next != null &&
            dividers[msgIndex + 1] == null &&
            nextDay == day &&
            !next.recalled &&
            (next.kind == MessageKind.human || next.kind == MessageKind.bot) &&
            next.actorId == m.actorId;

        return Column(
          key: _keyForSeq(m.seq),
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (divider != null)
              SelectionContainer.disabled(
                child: Padding(
                  padding: const EdgeInsets.only(top: 8, bottom: 8),
                  child: Center(
                    child: Text(
                      divider,
                      style: AppTypography.tabularTime,
                    ),
                  ),
                ),
              ),
            if (m.recalled)
              _RecalledMessagePill(
                isSelf: m.actorId == store.actorId,
                actorName: m.recalledByName ??
                    (store.users[m.actorId]?.shortName ?? m.name),
              )
            else if (m.kind == MessageKind.system)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 4),
                child: Center(
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 4,
                    ),
                    decoration: BoxDecoration(
                      color: Colors.white.withValues(alpha: 0.72),
                      borderRadius: BorderRadius.circular(AppRadii.pill),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Text(
                      m.text,
                      textAlign: TextAlign.center,
                      style: const TextStyle(
                        fontSize: 11.5,
                        color: AppColors.textSecondary,
                        height: 1.45,
                      ),
                    ),
                  ),
                ),
              )
            else
              Padding(
                padding: EdgeInsets.only(top: samePrev ? 4 : 10),
                child: _MessageRow(
                  store: store,
                  room: room,
                  message: m,
                  isMobile: isMobile,
                  samePrev: samePrev,
                  sameNext: sameNext,
                  selectedText: _selectedStreamText,
                ),
              ),
          ],
        );
      },
    );

    return Stack(
      children: [
        if (store.multiSelectMode)
          listView
        else
          HttpSafeSelectionArea(
            enableContextMenu: isMobile,
            onSelectionChanged: (text) => _selectedStreamText = text,
            onCopied: (_) => store.showToast('已复制选中内容'),
            child: listView,
          ),
        if (showPill)
          Positioned(
            right: isMobile ? 14 : 22,
            bottom: 14,
            child: SelectionContainer.disabled(
              child: Material(
                color: Colors.transparent,
                child: InkWell(
                  onTap: _scrollToBottom,
                  borderRadius: BorderRadius.circular(AppRadii.pill),
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 7,
                    ),
                    decoration: BoxDecoration(
                      color: store.newMessagesBelowCount > 0
                          ? AppColors.bubbleSelf
                          : AppColors.bgApp,
                      borderRadius: BorderRadius.circular(AppRadii.pill),
                      border: Border.all(
                        color: store.newMessagesBelowCount > 0
                            ? AppColors.bubbleSelf
                            : AppColors.borderHairline,
                      ),
                      boxShadow: const [
                        BoxShadow(
                          color: Color(0x1A0F172A),
                          blurRadius: 10,
                          offset: Offset(0, 3),
                        ),
                      ],
                    ),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        LinearIcon(
                          LinearIconKind.arrowDown,
                          size: 13,
                          color: store.newMessagesBelowCount > 0
                              ? Colors.white
                              : AppColors.bubbleSelf,
                        ),
                        const SizedBox(width: 4),
                        Text(
                          pillLabel,
                          style: TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w600,
                            color: store.newMessagesBelowCount > 0
                                ? Colors.white
                                : AppColors.bubbleSelf,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
      ],
    );
  }
}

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
    final standaloneMedia = message.text.isEmpty &&
        message.quote == null &&
        message.fileCard == null &&
        !message.productSvgPreview &&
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

    return Container(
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
          if (message.productSvgPreview)
            _VectorPreviewCard(
              title: 'HHKB Professional HYBRID Type-S · 实拍卡片',
              bgColor: const Color(0xFFEEF2F7),
              accentColor: const Color(0xFF1F2937),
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
