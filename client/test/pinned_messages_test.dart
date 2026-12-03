import 'dart:convert';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:open_im_client/main.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/services/open_im_client.dart';
import 'package:open_im_client/state/app_store.dart';

import 'test_fixtures.dart';

void main() {
  group('PinnedMessage model & API protocol', () {
    test('EventKind parses room.pins_updated as non-visible event', () {
      final kind = EventKind.fromWire('room.pins_updated');
      expect(kind, EventKind.roomPinsUpdated);
      expect(kind.wire, 'room.pins_updated');
      expect(kind.isVisibleMessage, isFalse);
    });

    test('PinnedMessage & RoomSyncPayload parse pinned_messages and RoomState preserves them', () {
      final payload = RoomSyncPayload.fromJson({
        'room': {
          'room_id': 'room_team_dev',
          'name': '研发协作群',
          'last_seq': 42,
          'last_visible_seq': 40,
          'pinned_messages': [
            {
              'seq': 39,
              'label': '本周发布计划',
              'pinned_by': 'u_me',
              'pinned_by_name': '我',
              'pinned_at_ms': 1700000005000,
            },
            {
              'seq': 12,
              'label': '架构评审结论',
              'pinned_by': 'bot_dev',
              'pinned_by_name': '研发助手',
              'pinned_at_ms': 1700000001000,
            },
          ],
        },
        'events': const [],
      });

      expect(payload.pinnedMessages, hasLength(2));
      expect(payload.pinnedMessages[0].seq, 39);
      expect(payload.pinnedMessages[0].label, '本周发布计划');
      expect(payload.pinnedMessages[0].pinnedBy, 'u_me');
      expect(payload.pinnedMessages[0].pinnedByName, '我');
      expect(payload.pinnedMessages[0].pinnedAtMs, 1700000005000);
      expect(payload.pinnedMessages[1].seq, 12);

      final room = RoomState(
        roomId: 'room_team_dev',
        type: RoomType.group,
        name: '研发协作群',
        avatarText: '研',
        avatarClass: 'blue',
        ownerId: 'u_me',
        pinnedMessages: payload.pinnedMessages,
      );
      expect(room.isMessagePinned(39), isTrue);
      expect(room.isMessagePinned(12), isTrue);
      expect(room.isMessagePinned(99), isFalse);

      final copied = room.copyWith(name: '研发大群');
      expect(copied.pinnedMessages, hasLength(2));
      expect(copied.pinnedMessages.first.seq, 39);
    });

    test('OpenImApiClient.pinMessage & unpinMessage call /v1/rooms/{id}/pins endpoints', () async {
      final captured = <http.Request>[];
      final mockHttp = MockClient((request) async {
        captured.add(request);
        if (request.method == 'POST') {
          return http.Response(
            jsonEncode({
              'pinned_messages': [
                {
                  'seq': 15,
                  'label': '核心决议',
                  'pinned_by': 'u_me',
                  'pinned_by_name': '我',
                  'pinned_at_ms': 1700000010000,
                },
              ],
            }),
            200,
            headers: {'content-type': 'application/json'},
          );
        }
        return http.Response(
          jsonEncode({'pinned_messages': []}),
          200,
          headers: {'content-type': 'application/json'},
        );
      });

      final client = OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        bearerToken: 'tok_pin',
        httpClient: mockHttp,
      );

      final pinned = await client.pinMessage(
        'room_team_dev',
        15,
        label: '核心决议',
      );
      expect(pinned, hasLength(1));
      expect(pinned.single.seq, 15);
      expect(pinned.single.label, '核心决议');

      final postReq = captured[0];
      expect(postReq.method, 'POST');
      expect(postReq.url.path, '/v1/rooms/room_team_dev/pins');
      expect(postReq.headers['Authorization'], 'Bearer tok_pin');
      final body = jsonDecode(postReq.body) as Map<String, dynamic>;
      expect(body['workspace_id'], 'ws_default');
      expect(body['seq'], 15);
      expect(body['label'], '核心决议');

      final afterUnpin = await client.unpinMessage('room_team_dev', 15);
      expect(afterUnpin, isEmpty);

      final delReq = captured[1];
      expect(delReq.method, 'DELETE');
      expect(delReq.url.path, '/v1/rooms/room_team_dev/pins/15');
      expect(delReq.url.queryParameters['workspace_id'], 'ws_default');
    });
  });

  group('WS room.pins_updated state-only invariant & sync preservation', () {
    test('seq=0 state_only room.pins_updated updates pins in-place with 0 lastSeq/unread/HTTP mutation', () async {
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

      final seedRoom = store.rooms['room_team_dev']!;
      store.rooms['room_team_dev'] = seedRoom.copyWith(
        lastSeq: 20,
        oldestSeq: 1,
        lastVisibleSeq: 18,
        readVisibleSeq: 15,
      );

      var notifyCount = 0;
      store.addListener(() => notifyCount += 1);

      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'room_team_dev',
        'seq': 0,
        'event_id': 'ev_pin_1',
        'kind': 'room.pins_updated',
        'actor_id': 'u_me',
        'actor_kind': 'human',
        'created_at_ms': 1700000011000,
        'payload': {
          'state_only': true,
          'pinned_messages': [
            {
              'seq': 2,
              'label': '关键置顶消息',
              'pinned_by': 'u_me',
              'pinned_by_name': '我',
              'pinned_at_ms': 1700000011000,
            },
          ],
        },
      });

      await Future<void>.delayed(Duration.zero);

      final after = store.rooms['room_team_dev']!;
      expect(after.pinnedMessages, hasLength(1));
      expect(after.pinnedMessages.single.seq, 2);
      expect(after.pinnedMessages.single.label, '关键置顶消息');
      expect(after.lastSeq, 20);
      expect(after.oldestSeq, 1);
      expect(after.lastVisibleSeq, 18);
      expect(after.readVisibleSeq, 15);
      expect(after.unread, 3);
      expect(notifyCount, 1);
      expect(httpPaths, isEmpty);
    });

    test('syncFromServer preserves room pinned_messages from server room payload', () async {
      final mockHttp = MockClient((request) async {
        if (request.url.path == '/v1/me/sync') {
          return http.Response(
            jsonEncode({
              'entries': const [],
              'room_summaries': const {},
              'next_pts': 1,
              'has_more': false,
            }),
            200,
            headers: {'content-type': 'application/json'},
          );
        }
        if (request.url.path == '/v1/rooms') {
          return http.Response(
            jsonEncode({
              'rooms': [
                {'room_id': 'room_team_dev'},
              ],
            }),
            200,
            headers: {'content-type': 'application/json'},
          );
        }
        if (request.url.path == '/v1/rooms/room_team_dev/sync') {
          return http.Response(
            jsonEncode({
              'room': {
                'room_id': 'room_team_dev',
                'name': '研发协作群',
                'owner_id': 'u_me',
                'last_seq': 5,
                'last_visible_seq': 5,
                'members': [
                  {'actor_id': 'u_me', 'name': '我', 'role': 'owner', 'is_admin': true},
                ],
                'pinned_messages': [
                  {
                    'seq': 3,
                    'label': '同步恢复的置顶消息',
                    'pinned_by': 'u_me',
                    'pinned_by_name': '我',
                    'pinned_at_ms': 1700000020000,
                  },
                ],
              },
              'events': const [],
            }),
            200,
            headers: {'content-type': 'application/json'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = createSeededTestStore(
        apiClient: OpenImApiClient(bearerToken: 'tok_sync', httpClient: mockHttp),
        liveSyncEnabled: true,
        initialActiveRoomId: 'room_team_dev',
      );
      addTearDown(store.dispose);

      await store.syncFromServer();
      final room = store.rooms['room_team_dev']!;
      expect(room.pinnedMessages, hasLength(1));
      expect(room.pinnedMessages.single.seq, 3);
      expect(room.pinnedMessages.single.label, '同步恢复的置顶消息');
    });
  });

  group('Widget integration: Pinned Message Banner & bubble menu pin/unpin', () {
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
      'Pin Banner renders on WS update, supports click-to-jump, multi-pin cycle, admin unpin, and admin context menu pin',
      (WidgetTester tester) async {
        final requests = <http.Request>[];
        final mockHttp = MockClient((request) async {
          requests.add(request);
          if (request.method == 'DELETE' &&
              request.url.path == '/v1/rooms/room_team_dev/pins/2') {
            return http.Response(
              jsonEncode({
                'pinned_messages': [
                  {
                    'seq': 1,
                    'label': '第一条置顶',
                    'pinned_by': 'u_me',
                    'pinned_by_name': '我',
                    'pinned_at_ms': 1700000001000,
                  },
                ],
              }),
              200,
              headers: {'content-type': 'application/json'},
            );
          }
          if (request.method == 'POST' &&
              request.url.path == '/v1/rooms/room_team_dev/pins') {
            final body = jsonDecode(request.body) as Map<String, dynamic>;
            final seq = (body['seq'] as num).toInt();
            return http.Response(
              jsonEncode({
                'pinned_messages': [
                  {
                    'seq': seq,
                    'label': body['label'] ?? '消息 #$seq',
                    'pinned_by': 'u_me',
                    'pinned_by_name': '我',
                    'pinned_at_ms': 1700000030000,
                  },
                ],
              }),
              200,
              headers: {'content-type': 'application/json'},
            );
          }
          return http.Response('{}', 200);
        });

        final store = createSeededTestStore(
          apiClient: OpenImApiClient(
            bearerToken: 'tok_pin_ui',
            httpClient: mockHttp,
          ),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        )..isAuthenticated = true;

        await pumpDesktopApp(tester, store);

        // Initially hidden when room has no pinned messages.
        expect(find.byKey(const ValueKey('pinned_message_banner')), findsNothing);

        // Deliver WS room.pins_updated with 2 pinned items (newest first).
        store.handleWsFrame({
          'room_id': 'room_team_dev',
          'seq': 0,
          'kind': 'room.pins_updated',
          'payload': {
            'state_only': true,
            'pinned_messages': [
              {
                'seq': 2,
                'label': '最新置顶公告',
                'pinned_by': 'u_me',
                'pinned_by_name': '我',
                'pinned_at_ms': 1700000009000,
              },
              {
                'seq': 1,
                'label': '第一条置顶',
                'pinned_by': 'u_me',
                'pinned_by_name': '我',
                'pinned_at_ms': 1700000001000,
              },
            ],
          },
        });
        await tester.pumpAndSettle();

        expect(find.byKey(const ValueKey('pinned_message_banner')), findsOneWidget);
        expect(find.text('最新置顶公告'), findsOneWidget);
        expect(find.text('1/2'), findsOneWidget);

        // Click banner label -> jumps to seq 2.
        await tester.tap(find.byKey(const ValueKey('pinned_banner_jump_2')));
        await tester.pump();
        expect(store.highlightedSeq, 2);

        // Tap 1/2 cycle pill -> switches to 2/2 and shows second pin.
        await tester.tap(find.byKey(const ValueKey('pinned_banner_cycle')));
        await tester.pumpAndSettle();
        expect(find.text('2/2'), findsOneWidget);
        expect(find.text('第一条置顶'), findsOneWidget);

        // Cycle back to 1/2 and tap admin unpin × button for seq 2.
        await tester.tap(find.byKey(const ValueKey('pinned_banner_cycle')));
        await tester.pumpAndSettle();
        expect(find.text('最新置顶公告'), findsOneWidget);

        await tester.tap(find.byKey(const ValueKey('pinned_banner_unpin_2')));
        await tester.pumpAndSettle();

        expect(
          requests.any(
            (r) =>
                r.method == 'DELETE' &&
                r.url.path == '/v1/rooms/room_team_dev/pins/2',
          ),
          isTrue,
        );
        expect(find.text('第一条置顶'), findsOneWidget);
        expect(find.text('1/2'), findsNothing);

        // Right-click a non-pinned message bubble -> admin sees '置顶消息' and can pin it.
        final targetMsg = store.rooms['room_team_dev']!.messages
            .firstWhere((m) => m.seq > 1 && m.text.isNotEmpty);
        final msgFinder = find.text(targetMsg.text).first;
        await tester.ensureVisible(msgFinder);
        await tester.pumpAndSettle();
        await tester.tap(msgFinder, buttons: kSecondaryButton);
        await tester.pumpAndSettle();

        expect(find.text('置顶消息'), findsOneWidget);
        await tester.tap(find.text('置顶消息'));
        await tester.pumpAndSettle();

        expect(
          requests.any(
            (r) =>
                r.method == 'POST' &&
                r.url.path == '/v1/rooms/room_team_dev/pins',
          ),
          isTrue,
        );
        expect(store.rooms['room_team_dev']!.isMessagePinned(targetMsg.seq), isTrue);

        // Drain highlight and toast timers cleanly.
        await tester.pump(const Duration(seconds: 5));
      },
    );

    testWidgets(
      'Non-admin sees Pin Banner and can click-to-jump, but does NOT see unpin × or bubble pin action',
      (WidgetTester tester) async {
        final store = createSeededTestStore(
          initialActiveRoomId: 'room_team_dev',
        )..isAuthenticated = true;

        final baseRoom = store.rooms['room_team_dev']!;
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          ownerId: 'u_other_owner',
          adminIds: const ['u_other_owner'],
          pinnedMessages: const [
            PinnedMessage(
              seq: 1,
              label: '管理员置顶的消息',
              pinnedBy: 'u_other_owner',
              pinnedByName: '群主',
              pinnedAtMs: 1700000005000,
            ),
          ],
        );

        await pumpDesktopApp(tester, store);

        expect(find.byKey(const ValueKey('pinned_message_banner')), findsOneWidget);
        expect(find.text('管理员置顶的消息'), findsOneWidget);
        expect(find.byKey(const ValueKey('pinned_banner_unpin_1')), findsNothing);

        // Non-admin can still jump to pinned message.
        await tester.tap(find.byKey(const ValueKey('pinned_banner_jump_1')));
        await tester.pump();
        expect(store.highlightedSeq, 1);

        // Right-clicking a bubble does NOT expose 置顶消息 / 取消置顶 to non-admin.
        final targetMsg = store.rooms['room_team_dev']!.messages
            .firstWhere((m) => m.seq > 0 && m.text.isNotEmpty);
        final msgFinder = find.text(targetMsg.text).first;
        await tester.ensureVisible(msgFinder);
        await tester.pumpAndSettle();
        await tester.tap(msgFinder, buttons: kSecondaryButton);
        await tester.pumpAndSettle();

        expect(find.byKey(const ValueKey('desktop_message_menu_pill')), findsOneWidget);
        expect(find.text('置顶消息'), findsNothing);
        expect(find.text('取消置顶'), findsNothing);

        // Drain highlight timer cleanly.
        await tester.pump(const Duration(seconds: 4));
      },
    );

    testWidgets(
      'hides expired PinnedMessage automatically while keeping active pins visible',
      (WidgetTester tester) async {
        final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
        final baseRoom = store.rooms['room_team_dev']!;
        final now = DateTime.now().millisecondsSinceEpoch;
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          pinnedMessages: [
            PinnedMessage(
              seq: 1,
              label: '昨天已过期的置顶',
              pinnedBy: 'u_me',
              pinnedByName: '我',
              pinnedAtMs: now - 86400000,
              expiresAtMs: now - 1000,
            ),
            PinnedMessage(
              seq: 2,
              label: '今天有效的置顶',
              pinnedBy: 'u_me',
              pinnedByName: '我',
              pinnedAtMs: now - 1000,
              expiresAtMs: now + 3600000,
            ),
          ],
        );

        await pumpDesktopApp(tester, store);

        expect(find.byKey(const ValueKey('pinned_message_banner')), findsOneWidget);
        expect(find.text('今天有效的置顶'), findsOneWidget);
        expect(find.text('昨天已过期的置顶'), findsNothing);

        // When all pins are expired, banner disappears completely.
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          pinnedMessages: [
            PinnedMessage(
              seq: 1,
              label: '已过期置顶',
              pinnedBy: 'u_me',
              pinnedByName: '我',
              pinnedAtMs: now - 86400000,
              expiresAtMs: now - 1000,
            ),
          ],
        );
        store.notifyListeners();
        await tester.pumpAndSettle();

        expect(find.byKey(const ValueKey('pinned_message_banner')), findsNothing);
      },
    );
  });
}
