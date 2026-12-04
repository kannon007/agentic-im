import 'package:flutter/material.dart';

import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../widgets/avatar_badge.dart';

/// Represents an active `@query` mention span detected before the collapsed cursor.
class MentionTrigger {
  const MentionTrigger({
    required this.atOffset,
    required this.cursorOffset,
    required this.query,
  });

  final int atOffset;
  final int cursorOffset;
  final String query;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is MentionTrigger &&
          atOffset == other.atOffset &&
          cursorOffset == other.cursorOffset &&
          query == other.query;

  @override
  int get hashCode => Object.hash(atOffset, cursorOffset, query);
}

/// A mentionable target (enabled room Bot or another human member) in the room.
class MentionCandidate {
  const MentionCandidate({
    required this.id,
    required this.displayName,
    required this.insertName,
    required this.avatarText,
    required this.avatarClass,
    this.avatarUrl,
    this.isBot = false,
    this.online = false,
    this.subtitle,
    this.searchTerms = const <String>[],
  });

  final String id;
  final String displayName;
  final String insertName;
  final String avatarText;
  final String avatarClass;
  final String? avatarUrl;
  final bool isBot;
  final bool online;
  final String? subtitle;
  final List<String> searchTerms;
}

/// Returns true when the IME is currently composing text.
bool isImeComposing(TextEditingValue value) =>
    value.composing.isValid && !value.composing.isCollapsed;

bool _isMentionWhitespace(int codeUnit) =>
    codeUnit == 0x20 || // space
    codeUnit == 0x09 || // tab
    codeUnit == 0x0A || // LF
    codeUnit == 0x0D || // CR
    codeUnit == 0x3000; // ideographic space

/// Parses [value] before the collapsed cursor to detect an active `@query` span.
///
/// Returns `null` when:
/// - IME composition is active
/// - selection is invalid or not collapsed
/// - `@` is not at start of text or preceded by whitespace (e.g. `foo@bar.com`)
/// - query contains whitespace/newline or exceeds [maxQueryLength] chars
MentionTrigger? detectMentionTrigger(
  TextEditingValue value, {
  int maxQueryLength = 32,
}) {
  if (isImeComposing(value)) return null;
  final selection = value.selection;
  if (!selection.isValid || !selection.isCollapsed) return null;

  final cursor = selection.baseOffset;
  final text = value.text;
  if (cursor <= 0 || cursor > text.length) return null;

  var atOffset = -1;
  for (var i = cursor - 1; i >= 0; i--) {
    final cu = text.codeUnitAt(i);
    if (cu == 0x40 /* '@' */) {
      atOffset = i;
      break;
    }
    if (_isMentionWhitespace(cu)) {
      return null;
    }
    if (cursor - i > maxQueryLength) {
      return null;
    }
  }
  if (atOffset < 0) return null;

  // '@' must be at start of input or preceded by whitespace.
  if (atOffset > 0 && !_isMentionWhitespace(text.codeUnitAt(atOffset - 1))) {
    return null;
  }

  final query = text.substring(atOffset + 1, cursor);
  if (query.length > maxQueryLength) return null;

  return MentionTrigger(
    atOffset: atOffset,
    cursorOffset: cursor,
    query: query,
  );
}

/// Collects mentionable candidates in [room]: enabled bots first, then other
/// human members (excluding [AppStore.actorId]).
List<MentionCandidate> buildMentionCandidates(AppStore store, RoomState room) {
  final candidates = <MentionCandidate>[];
  final seenBotIds = <String>{};

  for (final rb in room.botsInRoom) {
    if (!seenBotIds.add(rb.botId)) continue;
    final bot = store.findBot(rb.botId);
    if (bot == null || !bot.enabled) continue;
    final desc = bot.desc.trim();
    candidates.add(
      MentionCandidate(
        id: 'bot:${bot.botId}',
        displayName: bot.name,
        insertName: bot.name,
        avatarText: bot.avatarText,
        avatarClass: bot.avatarClass,
        isBot: true,
        online: bot.online,
        subtitle: desc.isNotEmpty ? desc : null,
        searchTerms: <String>[bot.name, bot.botId],
      ),
    );
  }

  final seenUserIds = <String>{};
  for (final uid in room.members) {
    if (uid == store.actorId || !seenUserIds.add(uid)) continue;
    final user = store.users[uid];
    if (user == null) continue;
    final alias = store.contactAliases[uid]?.trim() ?? '';
    final effectiveName = alias.isNotEmpty
        ? alias
        : (user.shortName.isNotEmpty ? user.shortName : user.name);

    String? subtitle;
    if (room.type == RoomType.group && room.isOwner(uid)) {
      subtitle = '群主';
    } else if (room.type == RoomType.group && room.isAdmin(uid)) {
      subtitle = '管理员';
    } else if (alias.isNotEmpty && user.name.isNotEmpty && user.name != alias) {
      subtitle = user.name;
    } else if (user.username != null && user.username!.trim().isNotEmpty) {
      subtitle = '@${user.username!.trim()}';
    }

    final terms = <String>[
      effectiveName,
      if (user.name.isNotEmpty) user.name,
      if (user.shortName.isNotEmpty) user.shortName,
      if (alias.isNotEmpty) alias,
      if (user.username != null && user.username!.trim().isNotEmpty)
        user.username!.trim(),
    ];

    candidates.add(
      MentionCandidate(
        id: 'user:${user.id}',
        displayName: effectiveName,
        insertName: effectiveName,
        avatarText: user.avatarText,
        avatarClass: user.avatarClass,
        avatarUrl: user.avatarUrl,
        isBot: false,
        subtitle: subtitle,
        searchTerms: terms,
      ),
    );
  }

  return candidates;
}

/// Case-insensitively filters [candidates] by [query] across display name,
/// shortName, alias, and username while preserving original (bots-first) order.
List<MentionCandidate> filterMentionCandidates(
  List<MentionCandidate> candidates,
  String query,
) {
  final q = query.trim().toLowerCase();
  if (q.isEmpty) return candidates;
  return candidates.where((c) {
    if (c.displayName.toLowerCase().contains(q)) return true;
    for (final term in c.searchTerms) {
      if (term.toLowerCase().contains(q)) return true;
    }
    return false;
  }).toList();
}

/// Replaces only the `@query` span (or inserts at the current cursor when
/// [trigger] is `null`) with `@<displayName> ` and places the cursor right
/// after the trailing space, preserving all surrounding text.
TextEditingValue applyMentionSelection(
  TextEditingValue value, {
  required String displayName,
  MentionTrigger? trigger,
}) {
  final insertion = '@$displayName ';
  final text = value.text;
  int start;
  int end;
  if (trigger != null &&
      trigger.atOffset >= 0 &&
      trigger.cursorOffset >= trigger.atOffset &&
      trigger.cursorOffset <= text.length) {
    start = trigger.atOffset;
    end = trigger.cursorOffset;
  } else if (value.selection.isValid) {
    start = value.selection.start.clamp(0, text.length);
    end = value.selection.end.clamp(0, text.length);
  } else {
    start = text.length;
    end = text.length;
  }
  final nextText = text.replaceRange(start, end, insertion);
  final nextOffset = start + insertion.length;
  return TextEditingValue(
    text: nextText,
    selection: TextSelection.collapsed(offset: nextOffset),
    composing: TextRange.empty,
  );
}

/// Encapsulates `@` mention trigger detection, manual toggle, Escape dismissal,
/// keyboard selection index, and candidate filtering for [ChatStage].
class MentionPickerController {
  MentionTrigger? trigger;
  bool manualOpen = false;
  int? dismissedAtOffset;
  int selectedIndex = 0;
  String lastText = '';

  bool get hasActiveSession => trigger != null || manualOpen;

  void reset({String currentText = ''}) {
    trigger = null;
    manualOpen = false;
    dismissedAtOffset = null;
    selectedIndex = 0;
    lastText = currentText;
  }

  /// Synchronizes mention state against [value] in [room].
  ({bool changed, bool closeOtherMenus}) syncInput(
    TextEditingValue value, {
    required AppStore store,
    required RoomState? room,
  }) {
    final textChanged = value.text != lastText;
    lastText = value.text;
    if (room == null) {
      final had = hasActiveSession || dismissedAtOffset != null;
      reset(currentText: value.text);
      return (changed: had, closeOtherMenus: false);
    }
    final next = detectMentionTrigger(value);
    if (next == null) {
      final closeManual = manualOpen && textChanged;
      final had = trigger != null || dismissedAtOffset != null || closeManual;
      trigger = null;
      dismissedAtOffset = null;
      if (closeManual) manualOpen = false;
      return (changed: had, closeOtherMenus: false);
    }
    if (dismissedAtOffset != null && dismissedAtOffset != next.atOffset) {
      dismissedAtOffset = null;
    }
    if (dismissedAtOffset == next.atOffset) {
      final had = trigger != null;
      trigger = null;
      return (changed: had, closeOtherMenus: false);
    }
    final filtered = filterMentionCandidates(
      buildMentionCandidates(store, room),
      next.query,
    );
    final prevQuery = trigger?.query;
    final prevAt = trigger?.atOffset;
    final resolved = filtered.isNotEmpty ? next : null;
    final queryChanged = prevQuery != next.query || prevAt != next.atOffset;
    if (resolved != null) {
      manualOpen = false;
    }
    trigger = resolved;
    if (queryChanged) {
      selectedIndex = 0;
    } else if (filtered.isNotEmpty && selectedIndex >= filtered.length) {
      selectedIndex = filtered.length - 1;
    }
    return (changed: true, closeOtherMenus: resolved != null);
  }

  List<MentionCandidate> visibleCandidates(AppStore store, RoomState room) {
    if (!hasActiveSession) return const <MentionCandidate>[];
    final all = buildMentionCandidates(store, room);
    return trigger != null ? filterMentionCandidates(all, trigger!.query) : all;
  }

  bool isOpenFor(List<MentionCandidate> candidates) =>
      manualOpen || (trigger != null && candidates.isNotEmpty);

  int clampedIndex(int count) =>
      count <= 0 ? 0 : selectedIndex.clamp(0, count - 1);

  void toggleManual(TextEditingValue value) {
    if (hasActiveSession) {
      dismiss();
      return;
    }
    dismissedAtOffset = null;
    trigger = detectMentionTrigger(value);
    manualOpen = true;
    selectedIndex = 0;
  }

  void dismiss() {
    if (trigger != null) {
      dismissedAtOffset = trigger!.atOffset;
    }
    trigger = null;
    manualOpen = false;
    selectedIndex = 0;
  }

  void moveSelection(int delta, int count) {
    if (count <= 0) return;
    selectedIndex = (selectedIndex + delta) % count;
    if (selectedIndex < 0) selectedIndex += count;
  }

  TextEditingValue accept(TextEditingValue value, MentionCandidate candidate) {
    final nextValue = applyMentionSelection(
      value,
      displayName: candidate.insertName,
      trigger: trigger,
    );
    reset(currentText: nextValue.text);
    return nextValue;
  }
}

/// WeChat-desktop-style vertical scrollable `@` mention picker popup.
class ChatMentionPicker extends StatefulWidget {
  const ChatMentionPicker({
    super.key,
    required this.candidates,
    required this.selectedIndex,
    required this.onSelect,
    required this.onClose,
    this.onHoverIndex,
  });

  final List<MentionCandidate> candidates;
  final int selectedIndex;
  final ValueChanged<MentionCandidate> onSelect;
  final VoidCallback onClose;
  final ValueChanged<int>? onHoverIndex;

  @override
  State<ChatMentionPicker> createState() => _ChatMentionPickerState();
}

class _ChatMentionPickerState extends State<ChatMentionPicker> {
  static const double _itemExtent = 44.0;
  static const double _maxHeight = 220.0;
  final ScrollController _scrollController = ScrollController();

  @override
  void didUpdateWidget(covariant ChatMentionPicker oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (widget.selectedIndex != oldWidget.selectedIndex &&
        widget.candidates.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) => _ensureSelectedVisible());
    }
  }

  void _ensureSelectedVisible() {
    if (!mounted || !_scrollController.hasClients) return;
    final count = widget.candidates.length;
    if (count == 0) return;
    final idx = widget.selectedIndex.clamp(0, count - 1);
    final itemTop = idx * _itemExtent;
    final itemBottom = itemTop + _itemExtent;
    final viewportTop = _scrollController.offset;
    final viewportBottom =
        viewportTop + _scrollController.position.viewportDimension;
    if (itemTop < viewportTop) {
      _scrollController.jumpTo(itemTop);
    } else if (itemBottom > viewportBottom) {
      final maxScroll = _scrollController.position.maxScrollExtent;
      final target = (itemBottom - _scrollController.position.viewportDimension)
          .clamp(0.0, maxScroll);
      _scrollController.jumpTo(target);
    }
  }

  @override
  void dispose() {
    _scrollController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final candidates = widget.candidates;
    final safeIndex =
        candidates.isEmpty ? -1 : widget.selectedIndex.clamp(0, candidates.length - 1);

    return Container(
      key: const ValueKey('chat_mention_picker'),
      constraints: const BoxConstraints(maxHeight: _maxHeight),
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
      child: candidates.isEmpty
          ? InkWell(
              onTap: widget.onClose,
              borderRadius: BorderRadius.circular(12),
              child: const Padding(
                padding: EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                child: Text(
                  '当前会话无可提及对象',
                  style: TextStyle(
                    fontSize: 12.5,
                    color: AppColors.textMuted,
                    fontWeight: FontWeight.w500,
                  ),
                ),
              ),
            )
          : ClipRRect(
              borderRadius: BorderRadius.circular(12),
              child: Scrollbar(
                controller: _scrollController,
                child: ListView.builder(
                  controller: _scrollController,
                  shrinkWrap: true,
                  padding: const EdgeInsets.symmetric(vertical: 4),
                  itemCount: candidates.length,
                  itemExtent: _itemExtent,
                  itemBuilder: (context, index) {
                    final candidate = candidates[index];
                    final isSelected = index == safeIndex;
                    return _MentionCandidateRow(
                      candidate: candidate,
                      isSelected: isSelected,
                      onTap: () => widget.onSelect(candidate),
                      onHover: () => widget.onHoverIndex?.call(index),
                    );
                  },
                ),
              ),
            ),
    );
  }
}

class _MentionCandidateRow extends StatelessWidget {
  const _MentionCandidateRow({
    required this.candidate,
    required this.isSelected,
    required this.onTap,
    required this.onHover,
  });

  final MentionCandidate candidate;
  final bool isSelected;
  final VoidCallback onTap;
  final VoidCallback onHover;

  @override
  Widget build(BuildContext context) {
    return MouseRegion(
      onEnter: (_) => onHover(),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 1),
        child: Material(
          color: isSelected ? AppColors.activeTint : Colors.transparent,
          borderRadius: BorderRadius.circular(8),
          child: InkWell(
            key: ValueKey('mention_candidate_${candidate.id}'),
            borderRadius: BorderRadius.circular(8),
            onTap: onTap,
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 10),
              child: Row(
                children: [
                  AvatarBadge(
                    text: candidate.avatarText,
                    avatarClass: candidate.avatarClass,
                    avatarUrl: candidate.avatarUrl,
                    size: 28,
                    isBot: candidate.isBot,
                    showOnlineDot: candidate.isBot,
                    online: candidate.online,
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Row(
                      children: [
                        Flexible(
                          child: Text(
                            candidate.displayName,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 13,
                              fontWeight: isSelected
                                  ? FontWeight.w600
                                  : FontWeight.w500,
                              color: AppColors.textPrimary,
                            ),
                          ),
                        ),
                        if (candidate.isBot) ...[
                          const SizedBox(width: 6),
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 6,
                              vertical: 1.5,
                            ),
                            decoration: BoxDecoration(
                              color: AppColors.agentTint,
                              borderRadius: BorderRadius.circular(AppRadii.pill),
                              border: Border.all(color: AppColors.agentBorder),
                            ),
                            child: const Text(
                              'Bot',
                              style: TextStyle(
                                fontSize: 10.5,
                                fontWeight: FontWeight.w600,
                                color: AppColors.agentAccent,
                                height: 1.2,
                              ),
                            ),
                          ),
                        ],
                        if (candidate.subtitle != null &&
                            candidate.subtitle!.isNotEmpty) ...[
                          const SizedBox(width: 8),
                          Flexible(
                            child: Text(
                              candidate.subtitle!,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: const TextStyle(
                                fontSize: 11.5,
                                color: AppColors.textMuted,
                              ),
                            ),
                          ),
                        ],
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
