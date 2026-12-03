import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';

import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/services/open_im_client.dart';
import 'package:open_im_client/state/app_store.dart';
import 'package:open_im_client/ui/chat/chat_stream_view.dart';

import 'test_fixtures.dart';

void main() {
  group('Real-time micro-capsule merging & read watermark monotonicity', () {
    test(
      'attaches micro-capsule via reply_to_seq fallback without redundant /sync',
      () async {
        final httpPaths = <String>[];
        final mockHttp = MockClient((request) async {
          httpPaths.add(request.url.path);
          return http.Response('{}', 200);
        });
        final store = createSeededTestStore(
          apiClient: OpenImApiClient(bearerToken: 'tok', httpClient: mockHttp),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        );
        addTearDown(store.dispose);

        final room = store.rooms['room_team_dev']!;
        final targetSeq = room.messages.last.seq;

        store.handleWsFrame({
          'workspace_id': 'ws_default',
          'room_id': 'room_team_dev',
          'seq': targetSeq + 1,
          'event_id': 'ev_patch_mc',
          'kind': 'app.state_patched',
          'actor_id': 'bot_helper',
          'actor_name': '助手',
          'actor_kind': 'bot',
          'reply_to_seq': targetSeq,
          'micro_capsule': {
            'app_id': 'team-tasks',
            'entity_id': 'ent_1',
            'text': '已记入清单 · 测试条目',
          },
          'created_at_ms': 1700000100000,
          'payload': {
            'app_id': 'team-tasks',
            'entity_id': 'ent_1',
            'entity': {
              'entity_id': 'ent_1',
              'app_id': 'team-tasks',
              'status': '待处理',
              'fields': {'title': '测试条目'},
              'version': 1,
            },
          },
        });

        await Future<void>.delayed(Duration.zero);

        final updatedRoom = store.rooms['room_team_dev']!;
        final targetMsg =
            updatedRoom.messages.firstWhere((m) => m.seq == targetSeq);
        expect(targetMsg.microCapsule?.text, '已记入清单 · 测试条目');
        expect(httpPaths, isEmpty);
      },
    );

    test(
      'buffers micro-capsule arriving before optimistic message receives server seq and attaches on promotion',
      () async {
        final mockHttp = MockClient((request) async {
          if (request.url.path.endsWith('/events') &&
              request.method == 'POST') {
            final body = jsonDecode(request.body) as Map<String, dynamic>;
            return http.Response(
              jsonEncode({
                'events': [
                  {
                    'workspace_id': 'ws_default',
                    'room_id': 'room_team_dev',
                    'seq': 399,
                    'event_id': 'ev_399',
                    'client_msg_id': body['client_msg_id'],
                    'kind': 'chat.message',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000200000,
                    'payload': {'text': body['text']},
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
          apiClient: OpenImApiClient(bearerToken: 'tok', httpClient: mockHttp),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        );
        addTearDown(store.dispose);

        // Simulate app.state_patched arriving slightly ahead of seq=399 landing
        store.handleWsFrame({
          'workspace_id': 'ws_default',
          'room_id': 'room_team_dev',
          'seq': 400,
          'event_id': 'ev_400',
          'kind': 'app.state_patched',
          'actor_id': 'bot_helper',
          'actor_name': '助手',
          'actor_kind': 'bot',
          'reply_to_seq': 399,
          'micro_capsule': {
            'app_id': 'team-tasks',
            'entity_id': 'ent_399',
            'text': '已自动收录 · 提前到达胶囊',
          },
          'created_at_ms': 1700000201000,
          'payload': {
            'app_id': 'team-tasks',
            'entity_id': 'ent_399',
            'entity': {
              'entity_id': 'ent_399',
              'app_id': 'team-tasks',
              'status': '待处理',
              'source_seq': 399,
              'fields': {'title': '提前到达胶囊'},
              'version': 1,
            },
          },
        });

        await store.sendMessage('测试抢跑消息', targetRoomId: 'room_team_dev');

        final updatedRoom = store.rooms['room_team_dev']!;
        final promoted = updatedRoom.messages.firstWhere((m) => m.seq == 399);
        expect(promoted.microCapsule?.text, '已自动收录 · 提前到达胶囊');
      },
    );

    test(
      'syncSingleRoom never regresses readVisibleSeq backwards to stale summary',
      () async {
        final mockHttp = MockClient((request) async {
          if (request.url.path == '/v1/rooms/room_team_dev/sync') {
            return http.Response(
              jsonEncode({
                'room': {
                  'room_id': 'room_team_dev',
                  'name': '研发协作群',
                  'owner_id': 'u_me',
                  'last_seq': 400,
                  'last_visible_seq': 399,
                  'members': [
                    {
                      'id': 'u_me',
                      'name': '我',
                      'kind': 'human',
                      'is_admin': true,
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
          apiClient: OpenImApiClient(bearerToken: 'tok', httpClient: mockHttp),
          liveSyncEnabled: true,
          initialActiveRoomId: 'room_team_dev',
        );
        addTearDown(store.dispose);

        final room = store.rooms['room_team_dev']!;
        store.rooms['room_team_dev'] = room.copyWith(
          lastSeq: 399,
          lastVisibleSeq: 399,
          readVisibleSeq: 399,
        );

        await store.syncRoomForTest('room_team_dev');

        final after = store.rooms['room_team_dev']!;
        expect(after.readVisibleSeq, 399);
        expect(after.unread, 0);
      },
    );
  });

  group('ChatStreamView Stick-to-Bottom on in-place micro-capsule mutation', () {
    testWidgets(
      'auto-scrolls to keep newly attached micro-capsule visible without refresh',
      (WidgetTester tester) async {
        final store = createSeededTestStore(initialActiveRoomId: 'room_team_dev');
        addTearDown(store.dispose);

        final baseRoom = store.rooms['room_team_dev']!;
        final longHistory = List<RoomMessage>.generate(
          25,
          (i) => RoomMessage(
            seq: i + 1,
            actorId: i.isEven ? 'u_me' : 'u_alice',
            name: i.isEven ? '我' : '林远',
            kind: MessageKind.human,
            timeLabel: '14:30',
            text: '历史消息第 ${i + 1} 条用于撑满滚动视口',
          ),
        );
        store.rooms['room_team_dev'] = baseRoom.copyWith(
          messages: longHistory,
          lastSeq: 25,
          lastVisibleSeq: 25,
          readVisibleSeq: 25,
        );

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: SizedBox(
                width: 600,
                height: 320,
                child: AnimatedBuilder(
                  animation: store,
                  builder: (_, _) => ChatStreamView(
                    store: store,
                    room: store.rooms['room_team_dev']!,
                    isMobile: false,
                  ),
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();

        final scrollableBefore = tester.state<ScrollableState>(
          find.byType(Scrollable).first,
        );
        final extentBefore = scrollableBefore.position.maxScrollExtent;
        expect(extentBefore, greaterThan(0));
        expect(
          (extentBefore - scrollableBefore.position.pixels).abs(),
          lessThanOrEqualTo(2.0),
        );

        // Attach a micro-capsule in-place onto the last message (seq=25) via WS
        store.handleWsFrame({
          'workspace_id': 'ws_default',
          'room_id': 'room_team_dev',
          'seq': 26,
          'event_id': 'ev_26',
          'kind': 'app.state_patched',
          'actor_id': 'bot_helper',
          'actor_name': '助手',
          'actor_kind': 'bot',
          'reply_to_seq': 25,
          'micro_capsule': {
            'app_id': 'team-tasks',
            'entity_id': 'ent_25',
            'text': '已记入今日点股榜 · 中航西飞 ¥20.20 (-0.15%)',
          },
          'created_at_ms': 1700000300000,
          'payload': {
            'app_id': 'team-tasks',
            'entity_id': 'ent_25',
            'entity': {
              'entity_id': 'ent_25',
              'app_id': 'team-tasks',
              'status': '待处理',
              'source_seq': 25,
              'fields': {'title': '中航西飞'},
              'version': 1,
            },
          },
        });

        await tester.pumpAndSettle();

        final scrollableAfter = tester.state<ScrollableState>(
          find.byType(Scrollable).first,
        );
        expect(scrollableAfter.position.maxScrollExtent, greaterThan(extentBefore));
        expect(
          (scrollableAfter.position.maxScrollExtent -
                  scrollableAfter.position.pixels)
              .abs(),
          lessThanOrEqualTo(2.0),
        );
        expect(
          find.text('已记入今日点股榜 · 中航西飞 ¥20.20 (-0.15%)'),
          findsOneWidget,
        );
      },
    );
  });
}
