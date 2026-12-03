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
import '../apps/a2ui_renderer.dart';
import '../apps/external_web_embed.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/bot_and_app_dialogs.dart';
import '../widgets/http_safe_selection_area.dart';
import '../widgets/proto_modal.dart';
import 'media_viewer.dart';
import 'zero_exfil_markdown_text.dart';

part 'chat_message_row.dart';
part 'chat_message_cards.dart';
part 'chat_message_menus.dart';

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
  bool _stickToBottom = true;
  int? _lastJumpedHighlightSeq;
  String? _lastRoomId;
  double _prevMaxScrollExtent = 0.0;
  double _prevPixels = 0.0;
  bool _pendingPreservePrepend = false;
  String _selectedStreamText = '';
  int _lastStreamCount = 0;
  int _lastStreamTextLen = 0;

  bool _didTailMessageMutate(RoomMessage? prev, RoomMessage? next) {
    if (prev == null || next == null) return false;
    if (prev.seq != next.seq) return true;
    return prev.microCapsule != next.microCapsule ||
        prev.capsuleRevoked != next.capsuleRevoked ||
        prev.text != next.text ||
        prev.recalled != next.recalled ||
        prev.edited != next.edited ||
        prev.a2ui != next.a2ui ||
        prev.reactors != next.reactors ||
        prev.card != next.card;
  }

  @override
  void initState() {
    super.initState();
    _lastRoomId = widget.room.roomId;
    final initialStreams = widget.store.streamsForRoom(widget.room.roomId);
    _lastStreamCount = initialStreams.length;
    _lastStreamTextLen = initialStreams.fold<int>(
      0,
      (sum, s) => sum + s.currentText.length,
    );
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
    final curStreams = widget.store.streamsForRoom(widget.room.roomId);
    final curStreamCount = curStreams.length;
    final curStreamTextLen = curStreams.fold<int>(
      0,
      (sum, s) => sum + s.currentText.length,
    );
    final streamsExpanded = !roomChanged &&
        (curStreamCount != _lastStreamCount ||
            curStreamTextLen != _lastStreamTextLen);
    _lastStreamCount = curStreamCount;
    _lastStreamTextLen = curStreamTextLen;

    final prepended = !roomChanged &&
        oldMsgs.isNotEmpty &&
        newMsgs.length > oldMsgs.length &&
        newMsgs.first.seq < oldMsgs.first.seq;

    final appended = !roomChanged &&
        newMsgs.length > oldMsgs.length &&
        (oldMsgs.isEmpty || newMsgs.last.seq != oldMsgs.last.seq);

    final tailMutated = !roomChanged &&
        !prepended &&
        oldMsgs.isNotEmpty &&
        newMsgs.isNotEmpty &&
        _didTailMessageMutate(oldMsgs.last, newMsgs.last);

    if (roomChanged) {
      _lastRoomId = widget.room.roomId;
      _messageKeys.clear();
      _showJumpToBottom = false;
      _stickToBottom = true;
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
    } else if (appended || tailMutated || streamsExpanded) {
      final wasNearBottom = _scrollCtrl.hasClients &&
          (_scrollCtrl.position.maxScrollExtent - _scrollCtrl.position.pixels) <=
              140;
      if ((_stickToBottom || wasNearBottom) &&
          widget.store.highlightedSeq == null) {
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
    if (distFromBottom <= 40) {
      _stickToBottom = true;
    } else if (distFromBottom > 80) {
      _stickToBottom = false;
    }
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
    _stickToBottom = true;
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
