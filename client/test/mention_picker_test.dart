import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/state/app_store.dart';
import 'package:open_im_client/theme/app_theme.dart';
import 'package:open_im_client/ui/chat/chat_mention_picker.dart';
import 'package:open_im_client/ui/chat/chat_stage.dart';

import 'test_fixtures.dart';

Widget _wrapStage(AppStore store) {
  return MaterialApp(
    theme: AppTheme.light(),
    home: Scaffold(
      body: SizedBox(
        width: 960,
        height: 720,
        child: ChatStage(
          store: store,
          isMobile: false,
          compactHeaderPills: false,
        ),
      ),
    ),
  );
}

void main() {
  group('detectMentionTrigger', () {
    test('triggers at start of input with empty or non-empty query', () {
      const v1 = TextEditingValue(
        text: '@',
        selection: TextSelection.collapsed(offset: 1),
      );
      final t1 = detectMentionTrigger(v1);
      expect(t1, isNotNull);
      expect(t1!.atOffset, 0);
      expect(t1.cursorOffset, 1);
      expect(t1.query, '');

      const v2 = TextEditingValue(
        text: '@Alice',
        selection: TextSelection.collapsed(offset: 6),
      );
      final t2 = detectMentionTrigger(v2);
      expect(t2, isNotNull);
      expect(t2!.atOffset, 0);
      expect(t2.cursorOffset, 6);
      expect(t2.query, 'Alice');
    });

    test('triggers after space, newline, and tab', () {
      const afterSpace = TextEditingValue(
        text: 'hello @bo',
        selection: TextSelection.collapsed(offset: 9),
      );
      final tSpace = detectMentionTrigger(afterSpace);
      expect(tSpace, const MentionTrigger(atOffset: 6, cursorOffset: 9, query: 'bo'));

      const afterNewline = TextEditingValue(
        text: 'line1\n@mac',
        selection: TextSelection.collapsed(offset: 10),
      );
      final tNewline = detectMentionTrigger(afterNewline);
      expect(
        tNewline,
        const MentionTrigger(atOffset: 6, cursorOffset: 10, query: 'mac'),
      );

      const afterTab = TextEditingValue(
        text: 'hi\t@',
        selection: TextSelection.collapsed(offset: 4),
      );
      final tTab = detectMentionTrigger(afterTab);
      expect(tTab, const MentionTrigger(atOffset: 3, cursorOffset: 4, query: ''));
    });

    test('ignores emails and mid-word @ characters', () {
      const email = TextEditingValue(
        text: 'foo@bar.com',
        selection: TextSelection.collapsed(offset: 11),
      );
      expect(detectMentionTrigger(email), isNull);

      const partialEmail = TextEditingValue(
        text: 'send to foo@bar',
        selection: TextSelection.collapsed(offset: 15),
      );
      expect(detectMentionTrigger(partialEmail), isNull);
    });

    test('returns null when query contains whitespace or exceeds 32 chars', () {
      const withSpace = TextEditingValue(
        text: '@alice hello',
        selection: TextSelection.collapsed(offset: 12),
      );
      expect(detectMentionTrigger(withSpace), isNull);

      final exact32 = '@${'a' * 32}';
      final t32 = detectMentionTrigger(
        TextEditingValue(
          text: exact32,
          selection: TextSelection.collapsed(offset: exact32.length),
        ),
      );
      expect(t32, isNotNull);
      expect(t32!.query.length, 32);

      final tooLong33 = '@${'a' * 33}';
      expect(
        detectMentionTrigger(
          TextEditingValue(
            text: tooLong33,
            selection: TextSelection.collapsed(offset: tooLong33.length),
          ),
        ),
        isNull,
      );
    });

    test('returns null during IME composition or non-collapsed selection', () {
      const composing = TextEditingValue(
        text: '@ni',
        selection: TextSelection.collapsed(offset: 3),
        composing: TextRange(start: 1, end: 3),
      );
      expect(detectMentionTrigger(composing), isNull);

      const rangeSelection = TextEditingValue(
        text: '@alice',
        selection: TextSelection(baseOffset: 1, extentOffset: 6),
      );
      expect(detectMentionTrigger(rangeSelection), isNull);
    });
  });

  group('buildMentionCandidates & filterMentionCandidates', () {
    test('lists enabled bots first then other human members excluding self', () {
      final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
      // Add a disabled bot to the room to ensure it is filtered out.
      store.bots.add(
        const BotAccount(
          botId: 'disabled-bot',
          ownerUserId: 'u_me',
          name: '停用助手',
          avatarText: '停',
          avatarClass: 'slate',
          enabled: false,
        ),
      );
      final room = store.activeRoom!.copyWith(
        botsInRoom: [
          ...store.activeRoom!.botsInRoom,
          const RoomBotConfig(botId: 'disabled-bot'),
        ],
      );

      final candidates = buildMentionCandidates(store, room);
      expect(candidates.map((c) => c.id).toList(), [
        'bot:mac-assistant',
        'user:u_alice',
        'user:u_bob',
      ]);
      expect(candidates.first.isBot, isTrue);
      expect(candidates[1].isBot, isFalse);
    });

    test('filters case-insensitively by displayName, alias, and username', () {
      final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
      store.contactAliases['u_bob'] = '设计小王';
      final candidates = buildMentionCandidates(store, store.activeRoom!);

      expect(
        filterMentionCandidates(candidates, 'MAC').map((c) => c.id),
        ['bot:mac-assistant'],
      );
      expect(
        filterMentionCandidates(candidates, 'ali').map((c) => c.id),
        ['user:u_alice'],
      );
      expect(
        filterMentionCandidates(candidates, '小王').map((c) => c.id),
        ['user:u_bob'],
      );
      expect(
        filterMentionCandidates(candidates, 'bob').map((c) => c.id),
        ['user:u_bob'],
      );
      expect(filterMentionCandidates(candidates, 'no-such-user'), isEmpty);
    });
  });

  group('applyMentionSelection', () {
    test('replaces only @query span and preserves surrounding text', () {
      const value = TextEditingValue(
        text: '请 @al 帮忙看下这个 PR',
        selection: TextSelection.collapsed(offset: 5),
      );
      final trigger = detectMentionTrigger(value);
      expect(trigger, isNotNull);

      final next = applyMentionSelection(
        value,
        displayName: 'Alice',
        trigger: trigger,
      );
      expect(next.text, '请 @Alice  帮忙看下这个 PR');
      expect(next.selection, const TextSelection.collapsed(offset: 9));
    });

    test('inserts at current cursor when triggered manually without @', () {
      const value = TextEditingValue(
        text: '前面后面',
        selection: TextSelection.collapsed(offset: 2),
      );
      final next = applyMentionSelection(
        value,
        displayName: 'Bob',
        trigger: null,
      );
      expect(next.text, '前面@Bob 后面');
      expect(next.selection, const TextSelection.collapsed(offset: 7));
    });
  });

  group('ChatStage mention picker widget interactions', () {
    testWidgets('auto-opens on @, filters live, and replaces range on tap', (
      tester,
    ) async {
      final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
      addTearDown(store.dispose);
      await tester.pumpWidget(_wrapStage(store));

      final textFieldFinder = find.byType(TextField);
      await tester.tap(textFieldFinder);
      await tester.pump();

      await tester.enterText(textFieldFinder, '帮我看下 @al');
      await tester.pump();

      expect(find.byKey(const ValueKey('chat_mention_picker')), findsOneWidget);
      expect(find.byKey(const ValueKey('mention_candidate_user:u_alice')), findsOneWidget);
      expect(find.byKey(const ValueKey('mention_candidate_user:u_bob')), findsNothing);

      await tester.tap(find.byKey(const ValueKey('mention_candidate_user:u_alice')));
      await tester.pump();

      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);
      final tf = tester.widget<TextField>(textFieldFinder);
      expect(tf.controller!.text, '帮我看下 @Alice ');
      expect(tf.controller!.selection.baseOffset, '帮我看下 @Alice '.length);
      await tester.pump(const Duration(milliseconds: 250));
    });

    testWidgets('does not auto-open in a 1:1 room with no mentionable candidates', (
      tester,
    ) async {
      final store = createSeededTestStore(initialActiveRoomId: 'dm_mac_assistant');
      addTearDown(store.dispose);
      // Disable the only bot in this 1:1 bot DM so there are 0 candidates.
      final idx = store.bots.indexWhere((b) => b.botId == 'mac-assistant');
      store.bots[idx] = store.bots[idx].copyWith(enabled: false);

      await tester.pumpWidget(_wrapStage(store));

      final textFieldFinder = find.byType(TextField);
      await tester.tap(textFieldFinder);
      await tester.pump();

      await tester.enterText(textFieldFinder, '@');
      await tester.pump();

      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);
      await tester.pump(const Duration(milliseconds: 250));
    });

    testWidgets('supports ArrowDown/ArrowUp wrap, Enter/Tab accept without sending, and Escape dismiss', (
      tester,
    ) async {
      final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
      addTearDown(store.dispose);
      final initialMsgCount = store.activeRoom!.messages.length;
      await tester.pumpWidget(_wrapStage(store));

      final textFieldFinder = find.byType(TextField);
      await tester.tap(textFieldFinder);
      await tester.pump();

      // Candidates in room_team_dev: [0: 我的 Mac 助手, 1: Alice, 2: Bob]
      await tester.enterText(textFieldFinder, '@');
      await tester.pump();
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsOneWidget);

      // ArrowUp wraps from index 0 to index 2 (Bob)
      await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
      await tester.pump();

      // Enter accepts Bob without sending the message
      await tester.sendKeyEvent(LogicalKeyboardKey.enter);
      await tester.pump();

      final tf = tester.widget<TextField>(textFieldFinder);
      expect(tf.controller!.text, '@Bob ');
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);
      expect(store.activeRoom!.messages.length, initialMsgCount);

      // Type another '@' -> ArrowDown moves from index 0 to index 1 (Alice) -> Tab accepts
      await tester.enterText(textFieldFinder, '@Bob @');
      await tester.pump();
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsOneWidget);

      await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
      await tester.pump();
      await tester.sendKeyEvent(LogicalKeyboardKey.tab);
      await tester.pump();

      expect(tf.controller!.text, '@Bob @Alice ');
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);

      // Type '@' then press Escape -> dismisses and stays dismissed for same '@'
      await tester.enterText(textFieldFinder, '@Bob @Alice @');
      await tester.pump();
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsOneWidget);

      await tester.sendKeyEvent(LogicalKeyboardKey.escape);
      await tester.pump();
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);

      // Typing more query chars at the same dismissed '@' does not reopen
      await tester.enterText(textFieldFinder, '@Bob @Alice @a');
      await tester.pump();
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);

      // Starting a new '@' after a space reopens the picker
      await tester.enterText(textFieldFinder, '@Bob @Alice @a @');
      await tester.pump();
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsOneWidget);
      await tester.pump(const Duration(milliseconds: 250));
    });

    testWidgets('toolbar @ button opens mention picker and inserts at cursor preserving text', (
      tester,
    ) async {
      final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
      addTearDown(store.dispose);
      await tester.pumpWidget(_wrapStage(store));

      final textFieldFinder = find.byType(TextField);
      await tester.tap(textFieldFinder);
      await tester.pump();

      final tf = tester.widget<TextField>(textFieldFinder);
      tf.controller!.value = const TextEditingValue(
        text: '请看这里',
        selection: TextSelection.collapsed(offset: 2),
      );
      await tester.pump();

      await tester.tap(find.byTooltip('提及成员或 Bot (@)'));
      await tester.pump();

      expect(find.byKey(const ValueKey('chat_mention_picker')), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('mention_candidate_bot:mac-assistant')));
      await tester.pump();

      expect(tf.controller!.text, '请看@我的 Mac 助手 这里');
      expect(find.byKey(const ValueKey('chat_mention_picker')), findsNothing);
      await tester.pump(const Duration(milliseconds: 250));
    });
  });
}
