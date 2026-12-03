import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:open_im_client/main.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/services/open_im_client.dart';
import 'package:open_im_client/services/playable_html_sanitizer.dart';
import 'package:open_im_client/state/app_store.dart';
import 'package:open_im_client/ui/apps/a2ui_renderer.dart';
import 'package:open_im_client/ui/chat/chat_stream_view.dart';
import 'package:open_im_client/ui/chat/media_viewer.dart';
import 'package:open_im_client/ui/chat/playable_html_sandbox.dart';

import 'test_fixtures.dart';

void main() {
  Map<String, dynamic> sampleInlineTemplate() => <String, dynamic>{
        'type': 'Column',
        'gap': 6,
        'children': [
          {
            'type': 'Row',
            'justify': 'between',
            'children': [
              {
                'type': 'Text',
                'value': r'{{$.headline}}',
                'size': 'md',
                'weight': 'bold',
              },
              {
                'type': 'Badge',
                'value': r'{{$.count}} 票',
                'tone': 'accent',
              },
            ],
          },
          {
            'type': 'Progress',
            'value': r'{{$.count}}',
            'max': 10,
            'label': r'当前进度 {{$.count}}/10',
          },
          {
            'type': 'Row',
            'justify': 'between',
            'children': [
              {
                'type': 'Button',
                'label': '投给方案 A',
                'tone': 'accent',
                'action': {
                  'type': 'bot_action',
                  'name': 'vote',
                  'payload': {'option': 'A', 'current': r'{{$.count}}'},
                },
              },
              {
                'type': 'JumpLink',
                'label': '查看原消息',
                'seq': 1,
              },
            ],
          },
        ],
      };

  group('Inline A2UI model & API protocol', () {
    test('EventKind parses a2ui.message_action and a2ui.message_patched as non-visible events', () {
      final actionKind = EventKind.fromWire('a2ui.message_action');
      final patchedKind = EventKind.fromWire('a2ui.message_patched');

      expect(actionKind, EventKind.a2uiMessageAction);
      expect(actionKind.wire, 'a2ui.message_action');
      expect(actionKind.isVisibleMessage, isFalse);

      expect(patchedKind, EventKind.a2uiMessagePatched);
      expect(patchedKind.wire, 'a2ui.message_patched');
      expect(patchedKind.isVisibleMessage, isFalse);
    });

    test('RoomMessage parses payload.a2ui and preserves/replaces/clears it via copyWith', () {
      final template = sampleInlineTemplate();
      final msg = RoomMessage.fromRoomEvent({
        'room_id': 'room_team_dev',
        'seq': 42,
        'event_id': 'ev_42',
        'kind': 'chat.message',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'created_at_ms': 1700000000000,
        'payload': {
          'text': '',
          'a2ui': {
            'template': template,
            'data': {'headline': '周末方案表决', 'count': 1},
          },
        },
      });

      expect(msg.a2ui, isNotNull);
      expect((msg.a2ui!['template'] as Map)['type'], 'Column');
      expect((msg.a2ui!['data'] as Map)['headline'], '周末方案表决');
      expect((msg.a2ui!['data'] as Map)['count'], 1);
      expect(msg.previewText, '[互动卡片]');
      expect(msg.isGroupable, isFalse);

      final preserved = msg.copyWith(text: '补充说明');
      expect(preserved.text, '补充说明');
      expect((preserved.a2ui!['data'] as Map)['count'], 1);

      final patched = msg.copyWith(
        a2ui: {
          'template': template,
          'data': {'headline': '周末方案表决', 'count': 3},
        },
      );
      expect((patched.a2ui!['data'] as Map)['count'], 3);
      // Original message remains immutable.
      expect((msg.a2ui!['data'] as Map)['count'], 1);

      final cleared = patched.copyWith(clearA2ui: true);
      expect(cleared.a2ui, isNull);
    });

    test('OpenImApiClient.triggerMessageAction sends POST /v1/rooms/{roomId}/events/{seq}/action', () async {
      final captured = <http.Request>[];
      final mockHttp = MockClient((request) async {
        captured.add(request);
        return http.Response(
          jsonEncode({'ok': true}),
          200,
          headers: {'content-type': 'application/json'},
        );
      });

      final client = OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        bearerToken: 'tok_test_a2ui',
        httpClient: mockHttp,
      );

      await client.triggerMessageAction(
        'room_team_dev',
        42,
        'vote',
        payload: const {'option': 'A'},
      );

      expect(captured, hasLength(1));
      final req = captured.single;
      expect(req.method, 'POST');
      expect(req.url.path, '/v1/rooms/room_team_dev/events/42/action');
      expect(req.headers['Authorization'], 'Bearer tok_test_a2ui');

      final body = jsonDecode(req.body) as Map<String, dynamic>;
      expect(body['workspace_id'], 'ws_default');
      expect(body['action'], 'vote');
      expect(body['payload'], {'option': 'A'});
      expect(body['client_msg_id'], isA<String>());
      expect((body['client_msg_id'] as String).isNotEmpty, isTrue);
    });
  });

  group('Generic openim:draft validation & AppStore.applySandboxDraft', () {
    test('parseSandboxDraftMessage accepts only valid openim:draft maps <= 1000 chars', () {
      expect(
        parseSandboxDraftMessage({'type': 'openim:draft', 'text': '  hello draft  '}),
        'hello draft',
      );
      final exactMax = 'a' * maxSandboxDraftChars;
      expect(
        parseSandboxDraftMessage({'type': 'openim:draft', 'text': exactMax}),
        exactMax,
      );

      expect(parseSandboxDraftMessage(null), isNull);
      expect(parseSandboxDraftMessage('openim:draft'), isNull);
      expect(parseSandboxDraftMessage(['openim:draft']), isNull);
      expect(
        parseSandboxDraftMessage({'type': 'openim:other', 'text': 'hello'}),
        isNull,
      );
      expect(parseSandboxDraftMessage({'type': 'openim:draft'}), isNull);
      expect(
        parseSandboxDraftMessage({'type': 'openim:draft', 'text': 12345}),
        isNull,
      );
      expect(
        parseSandboxDraftMessage({'type': 'openim:draft', 'text': '   \n\t  '}),
        isNull,
      );
      expect(
        parseSandboxDraftMessage({
          'type': 'openim:draft',
          'text': 'b' * (maxSandboxDraftChars + 1),
        }),
        isNull,
      );
    });

    test('applySandboxDraft populates draft capped at 1000 chars with toast and NEVER sends', () async {
      final httpRequests = <http.Request>[];
      final mockHttp = MockClient((request) async {
        httpRequests.add(request);
        return http.Response('{}', 200);
      });
      final store = createSeededTestStore(
        apiClient: OpenImApiClient(bearerToken: 'tok', httpClient: mockHttp),
        liveSyncEnabled: true,
        initialActiveRoomId: 'room_team_dev',
      );
      addTearDown(store.dispose);

      final initialMsgCount = store.rooms['room_team_dev']!.messages.length;
      var notifyCount = 0;
      store.addListener(() => notifyCount += 1);

      // Whitespace-only input is ignored.
      store.applySandboxDraft('   ');
      expect(store.composerDraftForRoom('room_team_dev'), '');
      expect(store.toast, isNull);
      expect(notifyCount, 0);

      // Valid draft populates composer draft with toast, without sending any message.
      store.applySandboxDraft('  确认一下方案结果  ');
      expect(store.composerDraftForRoom('room_team_dev'), '确认一下方案结果');
      expect(store.toast?.text, '已填入输入框，确认后即可发送');
      expect(store.toast?.isWarn, isFalse);
      expect(store.rooms['room_team_dev']!.messages.length, initialMsgCount);
      expect(httpRequests, isEmpty);
      expect(notifyCount, greaterThanOrEqualTo(1));

      // Over-length text is trimmed and capped cleanly at 1000 chars.
      store.applySandboxDraft('  ${'z' * 1250}  ');
      expect(store.composerDraftForRoom('room_team_dev').length, 1000);
      expect(store.composerDraftForRoom('room_team_dev'), 'z' * 1000);
      expect(store.rooms['room_team_dev']!.messages.length, initialMsgCount);
      expect(httpRequests, isEmpty);
    });
  });

  group('WS a2ui.message_patched state-only invariant', () {
    test('state_only seq=0 a2ui.message_patched updates message in-place without touching lastSeq, oldestSeq, unread, or HTTP sync', () async {
      final httpPaths = <String>[];
      final mockHttp = MockClient((request) async {
        httpPaths.add(request.url.path);
        return http.Response('{}', 200);
      });
      final store = createSeededTestStore(
        apiClient: OpenImApiClient(bearerToken: 'tok', httpClient: mockHttp),
        liveSyncEnabled: true,
        initialActiveRoomId: 'dm_alice',
      );
      addTearDown(store.dispose);

      final template = sampleInlineTemplate();
      final inlineMsg = RoomMessage.fromRoomEvent({
        'room_id': 'room_team_dev',
        'seq': 12,
        'event_id': 'ev_12',
        'kind': 'chat.message',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'created_at_ms': 1700000001000,
        'payload': {
          'text': '',
          'a2ui': {
            'template': template,
            'data': {'headline': '方案确认', 'count': 1},
          },
        },
      });

      final seedRoom = store.rooms['room_team_dev']!;
      store.rooms['room_team_dev'] = seedRoom.copyWith(
        lastSeq: 15,
        oldestSeq: 1,
        lastVisibleSeq: 12,
        readVisibleSeq: 10,
        messages: [...seedRoom.messages, inlineMsg],
      );

      final before = store.rooms['room_team_dev']!;
      expect(before.lastSeq, 15);
      expect(before.oldestSeq, 1);
      expect(before.unread, 2);

      var notifyCount = 0;
      store.addListener(() => notifyCount += 1);

      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'room_team_dev',
        'seq': 0,
        'event_id': 'ev_patch_1',
        'kind': 'a2ui.message_patched',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'created_at_ms': 1700000005000,
        'payload': {
          'target_seq': 12,
          'state_only': true,
          'a2ui': {
            'template': template,
            'data': {'headline': '方案确认（已更新）', 'count': 4},
          },
        },
      });

      await Future<void>.delayed(Duration.zero);

      final after = store.rooms['room_team_dev']!;
      final updatedMsg = after.messages.firstWhere((m) => m.seq == 12);
      expect((updatedMsg.a2ui!['data'] as Map)['headline'], '方案确认（已更新）');
      expect((updatedMsg.a2ui!['data'] as Map)['count'], 4);
      expect(after.lastSeq, 15);
      expect(after.oldestSeq, 1);
      expect(after.lastVisibleSeq, 12);
      expect(after.readVisibleSeq, 10);
      expect(after.unread, 2);
      expect(notifyCount, 1);
      expect(httpPaths, isEmpty);
    });
  });

  group('Widget integration: Inline A2UI bubble & Sandbox Draft composer sync', () {
    Future<void> pumpDesktopApp(WidgetTester tester, AppStore store) async {
      tester.view.physicalSize = const Size(1280, 800);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(() {
        store.dispose();
        tester.view.resetPhysicalSize();
        tester.view.resetDevicePixelRatio();
      });
      await tester.pumpWidget(OpenImApp(store: store));
      await tester.pumpAndSettle();
    }

    testWidgets(
      'renders inline A2UITemplateView in chat bubble, posts /events/{seq}/action on Button tap, and patches live via WS',
      (WidgetTester tester) async {
        final actionRequests = <http.Request>[];
        var shouldFailAction = false;
        final mockHttp = MockClient((request) async {
          if (request.url.path.endsWith('/action')) {
            actionRequests.add(request);
            if (shouldFailAction) {
              return http.Response(
                jsonEncode({'error': 'upstream_unavailable'}),
                500,
                headers: {'content-type': 'application/json'},
              );
            }
            return http.Response(
              jsonEncode({'ok': true}),
              200,
              headers: {'content-type': 'application/json'},
            );
          }
          return http.Response('{}', 200);
        });

        final store = createSeededTestStore(
          apiClient: OpenImApiClient(
            bearerToken: 'tok_widget',
            httpClient: mockHttp,
          ),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        )..isAuthenticated = true;

        final template = sampleInlineTemplate();
        final inlineMsg = RoomMessage.fromRoomEvent({
          'room_id': 'room_team_dev',
          'seq': 12,
          'event_id': 'ev_inline_12',
          'kind': 'chat.message',
          'actor_id': 'mac-assistant',
          'actor_name': '我的 Mac 助手',
          'actor_kind': 'bot',
          'created_at_ms': 1700000001000,
          'payload': {
            'text': '请大家在下方快速确认：',
            'a2ui': {
              'template': template,
              'data': {'headline': '发布窗口确认', 'count': 1},
            },
          },
        });

        final baseRoom = store.rooms['room_team_dev']!;
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          lastSeq: 12,
          oldestSeq: 1,
          lastVisibleSeq: 12,
          readVisibleSeq: 12,
          messages: [...baseRoom.messages, inlineMsg],
        );

        await pumpDesktopApp(tester, store);

        // Both text bubble and inline A2UITemplateView render in ChatStreamView.
        expect(
          find.descendant(
            of: find.byType(ChatStreamView),
            matching: find.text('请大家在下方快速确认：'),
          ),
          findsOneWidget,
        );
        expect(
          find.descendant(
            of: find.byType(ChatStreamView),
            matching: find.byType(A2UITemplateView),
          ),
          findsOneWidget,
        );
        expect(find.text('发布窗口确认'), findsOneWidget);
        expect(find.text('1 票'), findsOneWidget);
        expect(find.text('当前进度 1/10'), findsOneWidget);
        expect(find.text('投给方案 A'), findsOneWidget);

        // Tap bot_action Button -> invokes POST /v1/rooms/room_team_dev/events/12/action.
        await tester.ensureVisible(find.text('投给方案 A'));
        await tester.tap(find.text('投给方案 A'));
        await tester.pumpAndSettle();

        expect(actionRequests, hasLength(1));
        expect(store.toast?.text, '已通知助手处理，请稍候...');
        expect(store.toast?.isWarn, isFalse);
        expect(store.isA2UIActionPending('room_team_dev', 12), isTrue);
        expect(find.text('助手处理中...'), findsOneWidget);
        final req = actionRequests.single;
        expect(req.method, 'POST');
        expect(req.url.path, '/v1/rooms/room_team_dev/events/12/action');
        final body = jsonDecode(req.body) as Map<String, dynamic>;
        expect(body['action'], 'vote');
        expect(body['payload'], {'option': 'A', 'current': 1});

        // Rapid duplicate clicks while pending are debounced (no duplicate POSTs).
        for (var i = 0; i < 4; i++) {
          await tester.tap(find.text('投给方案 A'));
          await tester.pump(const Duration(milliseconds: 50));
        }
        await store.triggerMessageA2UIAction(12, 'vote', const {'option': 'A'});
        expect(actionRequests, hasLength(1));

        // No fake local mutation happened before WS patch arrives.
        expect(find.text('1 票'), findsOneWidget);

        // Receive state_only WS patch -> clears pending immediately and updates card live.
        store.handleWsFrame({
          'room_id': 'room_team_dev',
          'seq': 0,
          'kind': 'a2ui.message_patched',
          'payload': {
            'target_seq': 12,
            'state_only': true,
            'a2ui': {
              'template': template,
              'data': {'headline': '发布窗口确认', 'count': 5},
            },
          },
        });
        await tester.pumpAndSettle();

        expect(store.isA2UIActionPending('room_team_dev', 12), isFalse);
        expect(find.text('助手处理中...'), findsNothing);
        expect(find.text('5 票'), findsOneWidget);
        expect(find.text('当前进度 5/10'), findsOneWidget);
        expect(find.text('1 票'), findsNothing);
        expect(store.rooms['room_team_dev']!.lastSeq, 12);
        expect(store.rooms['room_team_dev']!.oldestSeq, 1);
        expect(store.rooms['room_team_dev']!.unread, 0);

        // JumpLink inside inline card triggers store.jumpToMessage(1).
        await tester.ensureVisible(find.text('查看原消息'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('查看原消息'));
        await tester.pump();
        expect(store.highlightedSeq, 1);
        await tester.pumpAndSettle();

        // Error case clears pending immediately and shows subtle warning toast without mutating local card.
        shouldFailAction = true;
        await tester.ensureVisible(find.text('投给方案 A'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('投给方案 A'));
        await tester.pumpAndSettle();
        expect(store.isA2UIActionPending('room_team_dev', 12), isFalse);
        expect(store.toast?.isWarn, isTrue);
        expect(store.toast?.text, contains('操作失败'));
        expect(find.text('5 票'), findsOneWidget);

        // Fallback cooldown clears automatically after 2s if no WS patch arrives.
        shouldFailAction = false;
        await tester.tap(find.text('投给方案 A'));
        await tester.pumpAndSettle();
        expect(store.isA2UIActionPending('room_team_dev', 12), isTrue);
        await tester.pump(const Duration(seconds: 2));
        await tester.pumpAndSettle();
        expect(store.isA2UIActionPending('room_team_dev', 12), isFalse);

        // Drain toast and highlight timers cleanly.
        await tester.pump(const Duration(seconds: 5));
      },
    );

    testWidgets(
      'applySandboxDraft syncs composer TextField immediately with toast and NEVER auto-sends',
      (WidgetTester tester) async {
        final sentPaths = <String>[];
        final mockHttp = MockClient((request) async {
          sentPaths.add('${request.method} ${request.url.path}');
          return http.Response('{}', 200);
        });

        final store = createSeededTestStore(
          apiClient: OpenImApiClient(
            bearerToken: 'tok_draft',
            httpClient: mockHttp,
          ),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        )..isAuthenticated = true;

        await pumpDesktopApp(tester, store);

        final composerFinder = find.byWidgetPredicate(
          (w) =>
              w is TextField &&
              (w.decoration?.hintText?.contains('聊聊近况') ?? false),
        );
        expect(composerFinder, findsOneWidget);
        final initialField = tester.widget<TextField>(composerFinder);
        expect(initialField.controller?.text, '');

        final beforeMsgCount = store.rooms['room_team_dev']!.messages.length;

        store.applySandboxDraft('  这是来自沙箱的待发送草稿  ');
        await tester.pumpAndSettle();

        final updatedField = tester.widget<TextField>(composerFinder);
        expect(updatedField.controller?.text, '这是来自沙箱的待发送草稿');
        expect(find.text('已填入输入框，确认后即可发送'), findsOneWidget);
        expect(store.rooms['room_team_dev']!.messages.length, beforeMsgCount);
        expect(sentPaths, isEmpty);

        // Drain toast timer cleanly.
        await tester.pump(const Duration(seconds: 4));
      },
    );

    testWidgets(
      'in-app Theater modal onDraftShare closes dialog cleanly and updates composer TextField immediately without auto-sending',
      (WidgetTester tester) async {
        final sentPaths = <String>[];
        final mockHttp = MockClient((request) async {
          sentPaths.add('${request.method} ${request.url.path}');
          return http.Response('{}', 200);
        });

        final store = createSeededTestStore(
          apiClient: OpenImApiClient(
            bearerToken: 'tok_theater_draft',
            httpClient: mockHttp,
          ),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        )..isAuthenticated = true;

        void Function(String text)? capturedDraftCallback;
        debugPlayableHtmlPlayerBuilder = ({
          String? htmlContent,
          String? sourceUrl,
          required String title,
          void Function(String text)? onDraftShare,
        }) {
          capturedDraftCallback = onDraftShare;
          return const Center(child: Text('mock-theater-sandbox'));
        };
        addTearDown(() => debugPlayableHtmlPlayerBuilder = null);

        await pumpDesktopApp(tester, store);

        final composerFinder = find.byWidgetPredicate(
          (w) =>
              w is TextField &&
              (w.decoration?.hintText?.contains('聊聊近况') ?? false),
        );
        expect(composerFinder, findsOneWidget);

        final ctx = tester.element(find.byType(ChatStreamView));
        final future = showPlayableHtmlTheater(
          ctx,
          attachment: const MediaAttachment(
            artifactId: 'art_sandbox_1',
            mediaKind: 'playable_html',
            filename: 'demo.html',
            contentType: 'text/html',
            size: 128,
            url: '/v1/rooms/room_team_dev/artifacts/art_sandbox_1',
            title: '互动页面',
          ),
          htmlContent: '<html><body>demo</body></html>',
          store: store,
        );
        await tester.pumpAndSettle();

        expect(find.text('mock-theater-sandbox'), findsOneWidget);
        expect(capturedDraftCallback, isNotNull);

        // Simulate verified openim:draft postMessage callback from sandboxed iframe.
        capturedDraftCallback!('来自剧场沙箱的草稿内容');
        await tester.pumpAndSettle();
        await future;

        // Dialog closed cleanly and composer updated immediately without losing the draft.
        expect(find.text('mock-theater-sandbox'), findsNothing);
        final updatedField = tester.widget<TextField>(composerFinder);
        expect(updatedField.controller?.text, '来自剧场沙箱的草稿内容');
        expect(store.composerDraftForRoom('room_team_dev'), '来自剧场沙箱的草稿内容');
        expect(find.text('已填入输入框，确认后即可发送'), findsOneWidget);
        expect(sentPaths, isEmpty);

        // Drain toast timer cleanly.
        await tester.pump(const Duration(seconds: 4));
      },
    );

    testWidgets(
      'standalone inline A2UI message (empty text) renders cleanly inside maxWidth 380 card without empty text bubble',
      (WidgetTester tester) async {
        final store = createSeededTestStore(
          initialActiveRoomId: 'room_team_dev',
        );
        final standaloneMsg = RoomMessage.fromRoomEvent({
          'room_id': 'room_team_dev',
          'seq': 20,
          'event_id': 'ev_inline_20',
          'kind': 'chat.message',
          'actor_id': 'mac-assistant',
          'actor_name': '我的 Mac 助手',
          'actor_kind': 'bot',
          'created_at_ms': 1700000009000,
          'payload': {
            'text': '',
            'a2ui': {
              'template': {
                'type': 'Column',
                'gap': 4,
                'children': [
                  {'type': 'Text', 'value': r'{{$.title}}', 'weight': 'bold'},
                  {'type': 'KeyValue', 'label': '状态', 'value': r'{{$.state}}'},
                ],
              },
              'data': {'title': '纯卡片消息', 'state': '运行正常'},
            },
          },
        });
        final baseRoom = store.rooms['room_team_dev']!;
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          lastSeq: 20,
          lastVisibleSeq: 20,
          readVisibleSeq: 20,
          messages: [...baseRoom.messages, standaloneMsg],
        );

        await pumpDesktopApp(tester, store);

        expect(find.text('纯卡片消息'), findsOneWidget);
        expect(find.text('状态: 运行正常'), findsOneWidget);
        final cardWidth = tester.getSize(find.byType(A2UITemplateView)).width;
        expect(cardWidth, lessThanOrEqualTo(380));
        expect(
          find.ancestor(
            of: find.byType(A2UITemplateView),
            matching: find.byWidgetPredicate(
              (w) => w is ConstrainedBox && w.constraints.maxWidth == 380,
            ),
          ),
          findsOneWidget,
        );
      },
    );

    testWidgets(
      'expired inline A2UI card renders 已截止 caption and ignores button action taps',
      (WidgetTester tester) async {
        var actionCalls = 0;
        final mockHttp = MockClient((request) async {
          if (request.url.path.endsWith('/action')) {
            actionCalls += 1;
          }
          return http.Response('{}', 200);
        });
        final store = createSeededTestStore(
          apiClient: OpenImApiClient(bearerToken: 'tok', httpClient: mockHttp),
          initialActiveRoomId: 'room_team_dev',
        );
        final pastMs = DateTime.now().millisecondsSinceEpoch - 5000;
        final expiredMsg = RoomMessage.fromRoomEvent({
          'room_id': 'room_team_dev',
          'seq': 21,
          'event_id': 'ev_inline_21',
          'kind': 'chat.message',
          'actor_id': 'mac-assistant',
          'actor_name': '我的 Mac 助手',
          'actor_kind': 'bot',
          'created_at_ms': 1700000010000,
          'payload': {
            'text': '',
            'a2ui': {
              'expires_at_ms': pastMs,
              'template': {
                'type': 'Column',
                'gap': 4,
                'children': [
                  {'type': 'Text', 'value': r'{{$.title}}', 'weight': 'bold'},
                  {
                    'type': 'Button',
                    'label': '投一票',
                    'action': {'type': 'bot_action', 'name': 'vote'},
                  },
                ],
              },
              'data': {'title': '昨日过期投票'},
            },
          },
        });
        final baseRoom = store.rooms['room_team_dev']!;
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          lastSeq: 21,
          lastVisibleSeq: 21,
          readVisibleSeq: 21,
          messages: [...baseRoom.messages, expiredMsg],
        );

        await pumpDesktopApp(tester, store);

        expect(find.text('昨日过期投票'), findsOneWidget);
        expect(find.text('已截止'), findsOneWidget);

        final voteInkWell = tester.widget<InkWell>(
          find.ancestor(
            of: find.text('投一票'),
            matching: find.byType(InkWell),
          ),
        );
        expect(voteInkWell.onTap, isNull);

        await tester.tap(find.text('投一票'));
        await tester.pump();
        expect(actionCalls, 0);
      },
    );

    testWidgets(
      'live expiry timer flips inline A2UI card to 已截止 cleanly with no leaked timers on dispose',
      (WidgetTester tester) async {
        tester.view.physicalSize = const Size(1280, 800);
        tester.view.devicePixelRatio = 1.0;
        final store = createSeededTestStore(
          initialActiveRoomId: 'room_team_dev',
        );
        addTearDown(() {
          store.dispose();
          tester.view.resetPhysicalSize();
          tester.view.resetDevicePixelRatio();
        });
        final soonMs = DateTime.now().millisecondsSinceEpoch + 250;
        final expiringMsg = RoomMessage.fromRoomEvent({
          'room_id': 'room_team_dev',
          'seq': 22,
          'event_id': 'ev_inline_22',
          'kind': 'chat.message',
          'actor_id': 'mac-assistant',
          'actor_name': '我的 Mac 助手',
          'actor_kind': 'bot',
          'created_at_ms': 1700000011000,
          'payload': {
            'text': '',
            'a2ui': {
              'expires_at_ms': soonMs,
              'template': {
                'type': 'Column',
                'gap': 4,
                'children': [
                  {'type': 'Text', 'value': r'{{$.title}}', 'weight': 'bold'},
                  {
                    'type': 'Button',
                    'label': '限时投票',
                    'action': {'type': 'bot_action', 'name': 'vote'},
                  },
                ],
              },
              'data': {'title': '限时投票卡片'},
            },
          },
        });
        final baseRoom = store.rooms['room_team_dev']!;
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          lastSeq: 22,
          lastVisibleSeq: 22,
          readVisibleSeq: 22,
          messages: [...baseRoom.messages, expiringMsg],
        );

        await tester.pumpWidget(OpenImApp(store: store));
        await tester.pump();
        await tester.pump();

        expect(find.text('限时投票卡片'), findsOneWidget);
        expect(find.text('已截止'), findsNothing);
        final activeInkWell = tester.widget<InkWell>(
          find.ancestor(
            of: find.text('限时投票'),
            matching: find.byType(InkWell),
          ),
        );
        expect(activeInkWell.onTap, isNotNull);

        // Advance both real clock (for DateTime.now()) and fake async clock (for Timer).
        await tester.runAsync(
          () => Future<void>.delayed(const Duration(milliseconds: 300)),
        );
        await tester.pump(const Duration(milliseconds: 300));
        await tester.pumpAndSettle();

        expect(find.text('已截止'), findsOneWidget);
        final expiredInkWell = tester.widget<InkWell>(
          find.ancestor(
            of: find.text('限时投票'),
            matching: find.byType(InkWell),
          ),
        );
        expect(expiredInkWell.onTap, isNull);
      },
    );
  });
}
