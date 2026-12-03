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
  group('Real-time entity patching & read watermark monotonicity', () {
    test(
      'WS app.state_patched with entity updates room entities in memory without redundant /sync',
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
          'event_id': 'ev_patch_entity',
          'kind': 'app.state_patched',
          'actor_id': 'bot_helper',
          'actor_name': '助手',
          'actor_kind': 'bot',
          'reply_to_seq': targetSeq,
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
        final patched = updatedRoom.entities['team-tasks']
            ?.where((e) => e.entityId == 'ent_1')
            .firstOrNull;
        expect(patched, isNotNull);
        expect(patched!.title, '测试条目');
        expect(patched.status, '待处理');
        expect(httpPaths, isEmpty);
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

  group('ChatStreamView Stick-to-Bottom on replies & in-place tail mutations', () {
    testWidgets(
      'auto-scrolls on both a new quoted Bot reply and an in-place reaction added to the last message',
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

        // 1) New quoted Bot reply (reply_to_seq = 25) arrives via WS
        store.handleWsFrame({
          'workspace_id': 'ws_default',
          'room_id': 'room_team_dev',
          'seq': 26,
          'event_id': 'ev_26',
          'kind': 'chat.message',
          'actor_id': 'bot_helper',
          'actor_name': '助手',
          'actor_kind': 'bot',
          'reply_to_seq': 25,
          'created_at_ms': 1700000300000,
          'payload': {
            'text': '已记入清单：测试条目（待处理）',
          },
        });

        await tester.pumpAndSettle();

        final scrollableAfterReply = tester.state<ScrollableState>(
          find.byType(Scrollable).first,
        );
        final extentAfterReply = scrollableAfterReply.position.maxScrollExtent;
        expect(extentAfterReply, greaterThan(extentBefore));
        expect(
          (extentAfterReply - scrollableAfterReply.position.pixels).abs(),
          lessThanOrEqualTo(2.0),
        );
        expect(find.text('已记入清单：测试条目（待处理）'), findsOneWidget);

        // 2) In-place tail mutation: reaction added to the last message (seq=26) via WS
        store.handleWsFrame({
          'workspace_id': 'ws_default',
          'room_id': 'room_team_dev',
          'seq': 27,
          'event_id': 'ev_27',
          'kind': 'chat.reaction',
          'actor_id': 'u_alice',
          'actor_name': '林远',
          'actor_kind': 'human',
          'created_at_ms': 1700000305000,
          'payload': {
            'target_seq': 26,
            'emoji': '👍',
            'action': 'add',
          },
        });

        await tester.pumpAndSettle();

        final scrollableAfterReaction = tester.state<ScrollableState>(
          find.byType(Scrollable).first,
        );
        expect(
          scrollableAfterReaction.position.maxScrollExtent,
          greaterThan(extentAfterReply),
        );
        expect(
          (scrollableAfterReaction.position.maxScrollExtent -
                  scrollableAfterReaction.position.pixels)
              .abs(),
          lessThanOrEqualTo(2.0),
        );
        expect(find.text('👍 1'), findsOneWidget);
      },
    );
  });
}
