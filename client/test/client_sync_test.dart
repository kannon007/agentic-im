import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/services/clipboard_helper.dart';
import 'package:open_im_client/services/open_im_client.dart';
import 'package:open_im_client/services/web_media.dart';
import 'package:open_im_client/services/session_storage.dart';
import 'package:open_im_client/state/app_store.dart';
import 'package:open_im_client/ui/apps/external_web_embed.dart';
import 'package:open_im_client/ui/apps/room_apps_drawer.dart';
import 'package:open_im_client/ui/chat/zero_exfil_markdown_text.dart';

import 'test_fixtures.dart';

void main() {
  group('OpenImApiClient sync & idempotency', () {
    test('postMessage sends Bearer auth and unique client_msg_id', () async {
      final capturedRequests = <http.Request>[];
      final mockHttp = MockClient((request) async {
        capturedRequests.add(request);
        final body = jsonDecode(request.body) as Map<String, dynamic>;
        return http.Response(
          jsonEncode({
            'events': [
              {
                'workspace_id': 'ws_default',
                'room_id': 'room_team_dev',
                'seq': 10,
                'event_id': 'ev_10',
                'client_msg_id': body['client_msg_id'],
                'kind': 'chat.message',
                'actor_id': 'u_me',
                'actor_name': '我',
                'actor_kind': 'human',
                'hop_count': 0,
                'created_at_ms': 1700000000000,
                'payload': {'text': body['text']},
              },
            ],
          }),
          200,
          headers: {'content-type': 'application/json'},
        );
      });

      final client = OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        bearerToken: 'tok_human_test',
        httpClient: mockHttp,
      );

      final events1 = await client.postMessage('room_team_dev', 'hello 1');
      final events2 = await client.postMessage('room_team_dev', 'hello 2');

      expect(capturedRequests, hasLength(2));
      expect(
        capturedRequests[0].headers['Authorization'],
        'Bearer tok_human_test',
      );
      final body1 = jsonDecode(capturedRequests[0].body) as Map<String, dynamic>;
      final body2 = jsonDecode(capturedRequests[1].body) as Map<String, dynamic>;
      expect(body1['client_msg_id'], isA<String>());
      expect((body1['client_msg_id'] as String).isNotEmpty, isTrue);
      expect(body1['client_msg_id'], isNot(equals(body2['client_msg_id'])));
      expect(events1.single.seq, 10);
      expect(events2.single.clientMsgId, body2['client_msg_id']);
    });

    test('getMeSync + syncRoom + markRoomRead syncs user_pts and apps', () async {
      final readCalls = <Map<String, dynamic>>[];
      final mockHttp = MockClient((request) async {
        if (request.url.path == '/v1/me/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'entries': [
                  {
                    'pts': 7,
                    'workspace_id': 'ws_default',
                    'room_id': 'room_team_dev',
                    'last_visible_seq': 5,
                    'last_seq': 6,
                    'read_visible_seq': 3,
                  },
                ],
                'next_pts': 7,
                'has_more': false,
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/rooms/room_team_dev/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'room_team_dev',
                  'name': '产品研发小群',
                  'subtitle': '3 位成员',
                  'last_seq': 6,
                  'last_visible_seq': 5,
                  'members': [
                    {
                      'id': 'u_me',
                      'name': '我',
                      'kind': 'human',
                      'is_admin': true,
                    },
                    {
                      'id': 'mac-assistant',
                      'name': '我的 Mac 助手',
                      'kind': 'bot',
                      'delivery_scope': 'all_messages',
                      'app_capability': 'propose',
                    },
                  ],
                  'apps': {},
                  'app_entities': {},
                },
                'events': [
                  {
                    'workspace_id': 'ws_default',
                    'room_id': 'room_team_dev',
                    'seq': 4,
                    'event_id': 'ev_4',
                    'kind': 'chat.message',
                    'actor_id': 'u_alice',
                    'actor_name': 'Alice',
                    'actor_kind': 'human',
                    'hop_count': 0,
                    'created_at_ms': 1700000001000,
                    'payload': {'text': '新消息 4'},
                  },
                  {
                    'workspace_id': 'ws_default',
                    'room_id': 'room_team_dev',
                    'seq': 6,
                    'event_id': 'ev_6',
                    'kind': 'app.state_patched',
                    'actor_id': 'mac-assistant',
                    'actor_name': '我的 Mac 助手',
                    'actor_kind': 'bot',
                    'hop_count': 1,
                    'created_at_ms': 1700000002000,
                    'payload': {'text': ''},
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/rooms/room_team_dev/read') {
          readCalls.add(jsonDecode(request.body) as Map<String, dynamic>);
          return http.Response('{}', 200);
        }
        return http.Response('not found', 404);
      });

      final client = OpenImApiClient(
        bearerToken: 'tok_me',
        httpClient: mockHttp,
      );
      final store = createSeededTestStore(
        apiClient: client,
        liveSyncEnabled: true,
      );

      await store.syncFromServer();

      expect(store.lastPts, 7);
      final room = store.rooms['room_team_dev']!;
      expect(room.lastSeq, 6);
      expect(room.lastVisibleSeq, 5);
      expect(room.unread, 2);
      expect(room.isAdmin('u_me'), isTrue);
      expect(room.messages.any((m) => m.seq == 4 && m.text == '新消息 4'), isTrue);
      expect(room.messages.any((m) => m.seq == 6), isFalse);

      // Simulate sync_required recovery frame
      store.handleWsFrame({'type': 'sync_required'});
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(store.recoveryCount, 1);

      store.selectRoom('room_team_dev');
      await Future<void>.delayed(Duration.zero);
      expect(store.rooms['room_team_dev']!.unread, 0);
      expect(readCalls.single['read_visible_seq'], 5);
    });
  });

  group('AppStore state invariants', () {
    test('silent events never advance last_visible_seq or unread', () {
      final store = createSeededTestStore();
      store.selectRoom('dm_alice');
      final beforeRoom = store.rooms['room_team_dev']!;
      final beforeVisible = beforeRoom.lastVisibleSeq;
      final beforeUnread = beforeRoom.unread;

      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'room_team_dev',
        'seq': 99,
        'event_id': 'ev_99',
        'kind': 'app.state_patched',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'hop_count': 1,
        'created_at_ms': 1700000005000,
        'payload': {
          'app_id': 'team-tasks',
          'entity': {
            'entity_id': 'tt-1',
            'app_id': 'team-tasks',
            'status': '进行中',
            'source_seq': 1,
            'fields': {'title': '排查登录态超时'},
            'version': 2,
          },
        },
      });

      final afterRoom = store.rooms['room_team_dev']!;
      expect(afterRoom.lastSeq, 99);
      expect(afterRoom.lastVisibleSeq, beforeVisible);
      expect(afterRoom.unread, beforeUnread);
      expect(afterRoom.messages.any((m) => m.seq == 99), isFalse);
      expect(
        afterRoom.entities['team-tasks']
            ?.firstWhere((e) => e.entityId == 'tt-1')
            .status,
        '进行中',
      );
    });

    test(
        'state_only seq=0 app.state_patched patches entity in-memory without touching seq, unread, or HTTP sync',
        () async {
      final httpPaths = <String>[];
      final mockHttp = MockClient((request) async {
        httpPaths.add(request.url.path);
        return http.Response('{}', 200);
      });
      final apiClient = OpenImApiClient(
        bearerToken: 'tok_me',
        httpClient: mockHttp,
      );
      final store = createSeededTestStore(
        apiClient: apiClient,
        liveSyncEnabled: true,
        initialActiveRoomId: 'dm_alice',
      );

      final seedRoom = store.rooms['room_team_dev']!;
      store.rooms['room_team_dev'] = seedRoom.copyWith(
        lastSeq: 12,
        oldestSeq: 1,
        lastVisibleSeq: 10,
        readVisibleSeq: 8,
      );

      final before = store.rooms['room_team_dev']!;
      expect(before.lastSeq, 12);
      expect(before.oldestSeq, 1);
      expect(before.unread, 2);

      var notifyCount = 0;
      store.addListener(() => notifyCount += 1);

      // 1) Update existing entity tt-1 in-place
      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'room_team_dev',
        'seq': 0,
        'event_id': 'ev_state_only_1',
        'kind': 'app.state_patched',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'hop_count': 1,
        'created_at_ms': 1700000008000,
        'payload': {
          'app_id': 'team-tasks',
          'state_only': true,
          'entity': {
            'entity_id': 'tt-1',
            'app_id': 'team-tasks',
            'title': '排查 iOS 弱网重连后登录态偶发超时问题（已修复）',
            'status': '已完成',
            'creator_id': 'u_alice',
            'creator_name': 'Alice',
            'version': 2,
            'fields': {'title': '排查 iOS 弱网重连后登录态偶发超时问题（已修复）'},
          },
        },
      });

      await Future<void>.delayed(Duration.zero);

      final afterUpdate = store.rooms['room_team_dev']!;
      final updatedList = afterUpdate.entities['team-tasks']!;
      expect(updatedList, hasLength(1));
      expect(updatedList.first.entityId, 'tt-1');
      expect(updatedList.first.status, '已完成');
      expect(updatedList.first.version, 2);
      expect(updatedList.first.title, '排查 iOS 弱网重连后登录态偶发超时问题（已修复）');
      expect(afterUpdate.lastSeq, 12);
      expect(afterUpdate.oldestSeq, 1);
      expect(afterUpdate.unread, 2);
      expect(notifyCount, 1);
      expect(httpPaths, isEmpty);

      // 2) Prepend brand-new entity tt-2 in-place
      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'room_team_dev',
        'seq': 0,
        'event_id': 'ev_state_only_2',
        'kind': 'app.state_patched',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'hop_count': 1,
        'created_at_ms': 1700000009000,
        'payload': {
          'app_id': 'team-tasks',
          'state_only': true,
          'entity': {
            'entity_id': 'tt-2',
            'app_id': 'team-tasks',
            'title': '补充 WS 状态补丁单测',
            'status': '进行中',
            'creator_id': 'u_me',
            'version': 1,
          },
        },
      });

      await Future<void>.delayed(Duration.zero);

      final afterInsert = store.rooms['room_team_dev']!;
      final insertedList = afterInsert.entities['team-tasks']!;
      expect(insertedList, hasLength(2));
      expect(insertedList.first.entityId, 'tt-2');
      expect(insertedList.first.status, '进行中');
      expect(afterInsert.lastSeq, 12);
      expect(afterInsert.oldestSeq, 1);
      expect(afterInsert.unread, 2);
      expect(notifyCount, 2);
      expect(httpPaths, isEmpty);
    });

    test(
        'state_only seq=0 deleted=true app.state_patched removes entity immediately without touching seq, unread, or HTTP sync',
        () async {
      final httpPaths = <String>[];
      final mockHttp = MockClient((request) async {
        httpPaths.add(request.url.path);
        return http.Response('{}', 200);
      });
      final apiClient = OpenImApiClient(
        bearerToken: 'tok_me',
        httpClient: mockHttp,
      );
      final store = createSeededTestStore(
        apiClient: apiClient,
        liveSyncEnabled: true,
        initialActiveRoomId: 'dm_alice',
      );

      final seedRoom = store.rooms['room_team_dev']!;
      store.rooms['room_team_dev'] = seedRoom.copyWith(
        lastSeq: 12,
        oldestSeq: 1,
        lastVisibleSeq: 10,
        readVisibleSeq: 8,
      );

      final before = store.rooms['room_team_dev']!;
      expect(before.entities['team-tasks']!.any((e) => e.entityId == 'tt-1'), isTrue);
      expect(before.lastSeq, 12);
      expect(before.oldestSeq, 1);
      expect(before.unread, 2);

      var notifyCount = 0;
      store.addListener(() => notifyCount += 1);

      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'room_team_dev',
        'seq': 0,
        'event_id': 'ev_state_only_del_1',
        'kind': 'app.state_patched',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'hop_count': 1,
        'created_at_ms': 1700000010000,
        'payload': {
          'app_id': 'team-tasks',
          'entity_id': 'tt-1',
          'state_only': true,
          'deleted': true,
        },
      });

      await Future<void>.delayed(Duration.zero);

      final afterDelete = store.rooms['room_team_dev']!;
      final remaining = afterDelete.entities['team-tasks']!;
      expect(remaining.any((e) => e.entityId == 'tt-1'), isFalse);
      expect(remaining, isEmpty);
      expect(afterDelete.lastSeq, 12);
      expect(afterDelete.oldestSeq, 1);
      expect(afterDelete.unread, 2);
      expect(notifyCount, 1);
      expect(httpPaths, isEmpty);
    });

    test('ephemeral stream auto-expires after inactivity timeout & closes on closes_stream_id',
        () async {
      final store = createSeededTestStore(
        streamInactivityTimeout: const Duration(milliseconds: 60),
      );
      store.handleWsFrame({
        'plane': 'ephemeral',
        'ephemeral_kind': 'stream',
        'room_id': 'dm_mac_assistant',
        'actor_id': 'mac-assistant',
        'stream_id': 'str_1',
        'payload': {'text': '正在整理...'},
      });

      expect(store.streamsForRoom('dm_mac_assistant'), hasLength(1));
      await Future<void>.delayed(const Duration(milliseconds: 110));
      expect(store.streamsForRoom('dm_mac_assistant'), isEmpty);

      // Now test atomic close via closes_stream_id
      store.handleWsFrame({
        'plane': 'ephemeral',
        'ephemeral_kind': 'stream',
        'room_id': 'dm_mac_assistant',
        'actor_id': 'mac-assistant',
        'stream_id': 'str_2',
        'payload': {'text': '生成中'},
      });
      expect(store.streamsForRoom('dm_mac_assistant'), hasLength(1));

      store.handleWsFrame({
        'workspace_id': 'ws_default',
        'room_id': 'dm_mac_assistant',
        'seq': 50,
        'event_id': 'ev_50',
        'closes_stream_id': 'str_2',
        'kind': 'chat.message',
        'actor_id': 'mac-assistant',
        'actor_name': '我的 Mac 助手',
        'actor_kind': 'bot',
        'hop_count': 0,
        'created_at_ms': 1700000006000,
        'payload': {'text': '最终完整回复'},
      });
      expect(store.streamsForRoom('dm_mac_assistant'), isEmpty);
      expect(
        store.rooms['dm_mac_assistant']!.messages.last.text,
        '最终完整回复',
      );
    });

    test('isSafeExternalHttpUrl blocks javascript:, data:, file: and allows https',
        () {
      expect(isSafeExternalHttpUrl('https://camp.example.com/map'), isTrue);
      expect(isSafeExternalHttpUrl('http://localhost:3000/app'), isTrue);
      expect(isSafeExternalHttpUrl('javascript:alert(1)'), isFalse);
      expect(isSafeExternalHttpUrl('data:text/html,<script>1</script>'), isFalse);
      expect(isSafeExternalHttpUrl('file:///etc/passwd'), isFalse);
    });

    test('A2uiCardData parses server approval_gate_card & expires_at_ms=0 is not expired',
        () {
      final gateCard = A2uiCardData.fromPayload({
        'surface_type': 'approval_gate_card',
        'title': 'Alice 请求调用',
        'text': '仅机主确认后投递',
        'options': ['允许这一次', '拒绝'],
        'owner_user_id': 'u_me',
        'bot_id': 'mac-assistant',
        'expires_at_ms': 0,
      });
      expect(gateCard.gate, isTrue);
      expect(gateCard.ownerId, 'u_me');
      expect(gateCard.targetBotId, 'mac-assistant');
      expect(gateCard.isExpiredAt(DateTime.now().millisecondsSinceEpoch), isFalse);
      expect(gateCard.canRespond('u_me'), isTrue);
      expect(gateCard.canRespond('u_alice'), isFalse);

      final propCard = A2uiCardData.fromPayload({
        'surface_type': 'app_install_proposal',
        'title': '推荐安装',
        'proposer_bot_id': 'mac-assistant',
        'spec': {'app_id': 'camp-split'},
      });
      expect(propCard.type, 'app_install');
      expect(propCard.templateId, 'camp-split');
      expect(propCard.proposerBotId, 'mac-assistant');
    });

    test('MeSyncResponse parses room summaries & sendMessage preserves reply_to_seq + reactions',
        () async {
      int? capturedReplyToSeq;
      String? lastReactionPath;
      String? lastDmTarget;
      http.Response jsonResp(Object data, [int status = 200]) =>
          http.Response.bytes(
            utf8.encode(jsonEncode(data)),
            status,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
      final mockClient = MockClient((req) async {
        if (req.url.path == '/v1/auth/dev-token') {
          return jsonResp({'token': 'tok_live'});
        }
        if (req.url.path == '/v1/users') {
          return jsonResp({
            'users': [
              {'id': 'u_me', 'name': 'Me', 'kind': 'human', 'online': true},
              {'id': 'u_bob', 'name': 'Bob', 'kind': 'human', 'online': true},
            ],
          });
        }
        if (req.url.path == '/v1/bots') {
          return jsonResp({'bots': []});
        }
        if (req.url.path == '/v1/me/delegation') {
          return jsonResp({'delegations': []});
        }
        if (req.url.path == '/v1/me/sync') {
          return jsonResp({
            'entries': [
              {
                'pts': 5,
                'workspace_id': 'ws_default',
                'room_id': 'r1',
                'last_visible_seq': 3,
                'last_seq': 4,
              },
            ],
            'rooms': [
              {
                'room': {
                  'room_id': 'r1',
                  'last_seq': 4,
                  'last_visible_seq': 3,
                },
                'read_visible_seq': 2,
                'unread_count': 1,
              },
            ],
            'next_pts': 5,
            'has_more': false,
          });
        }
        if (req.url.path == '/v1/rooms') {
          return jsonResp({'rooms': []});
        }
        if (req.url.path == '/v1/rooms/r1/sync') {
          return jsonResp({
            'room': {
              'room_id': 'r1',
              'name': 'Test Room',
              'last_seq': 4,
              'last_visible_seq': 3,
              'members': [
                {'id': 'u_me', 'name': 'Me', 'kind': 'human', 'is_admin': true},
              ],
              'apps': {},
              'app_entities': {},
            },
            'events': [
              {
                'seq': 3,
                'kind': 'chat.message',
                'actor_id': 'u_alice',
                'actor_name': 'Alice',
                'actor_kind': 'human',
                'created_at_ms': 1700000000000,
                'payload': {'text': '原消息'},
              },
            ],
          });
        }
        if (req.url.path == '/v1/rooms/r1/events' && req.method == 'POST') {
          final body = jsonDecode(req.body) as Map<String, dynamic>;
          capturedReplyToSeq = (body['reply_to_seq'] as num?)?.toInt();
          return jsonResp({
            'events': [
              {
                'seq': 5,
                'kind': 'chat.message',
                'client_msg_id': body['client_msg_id'],
                'actor_id': 'u_me',
                'actor_name': '我',
                'actor_kind': 'human',
                'reply_to_seq': capturedReplyToSeq,
                'created_at_ms': 1700000001000,
                'payload': {'text': body['text']},
              },
            ],
          });
        }
        if (req.url.path == '/v1/rooms/r1/events/5/reactions' &&
            req.method == 'POST') {
          lastReactionPath = req.url.path;
          return jsonResp({'action': 'add', 'event': {'seq': 6}});
        }
        if (req.url.path == '/v1/dm' && req.method == 'POST') {
          final body = jsonDecode(req.body) as Map<String, dynamic>;
          lastDmTarget = body['target_id'] as String?;
          return jsonResp({
            'created': true,
            'room': {'room_id': 'dm_u_bob_u_me'},
          }, 201);
        }
        return jsonResp({});
      });

      final api = OpenImApiClient(httpClient: mockClient);
      final store = AppStore(
        apiClient: api,
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      await store.connectDevLive(userId: 'u_me');
      expect(store.rooms['r1']?.readVisibleSeq, 2);
      expect(store.rooms['r1']?.unread, 1);

      store.selectRoom('r1');
      store.setReply(3);
      await store.sendMessage('引用回复内容');
      expect(capturedReplyToSeq, 3);
      expect(store.rooms['r1']!.messages.last.quote?.text, '原消息');

      await store.toggleReaction(5, '👍');
      expect(lastReactionPath, '/v1/rooms/r1/events/5/reactions');
      expect(store.rooms['r1']!.messages.last.reactors['👍'], contains('u_me'));

      final dmRes = await api.createOrOpenDm(targetId: 'u_bob');
      expect(lastDmTarget, 'u_bob');
      expect((dmRes['room'] as Map)['room_id'], 'dm_u_bob_u_me');
      store.dispose();
    });

    test('a2ui.card_answered hydrates on syncRoom reload and live WS', () async {
      final mockClient = MockClient((req) async {
        if (req.url.path == '/v1/rooms/r1/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'r1',
                  'name': 'Reload Room',
                  'last_seq': 12,
                  'last_visible_seq': 10,
                  'members': [
                    {'id': 'u_me', 'name': 'Me', 'kind': 'human', 'is_admin': true},
                  ],
                  'apps': {},
                  'app_entities': {},
                },
                // Intentionally return card_answered before card_created to test ordering
                'events': [
                  {
                    'seq': 11,
                    'kind': 'a2ui.card_answered',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'reply_to_seq': 10,
                    'created_at_ms': 1700000002000,
                    'payload': {
                      'card_seq': 10,
                      'choice': 0,
                      'chosen_label': '批准安装',
                    },
                  },
                  {
                    'seq': 10,
                    'kind': 'a2ui.card_created',
                    'actor_id': 'bot_1',
                    'actor_name': 'Helper Bot',
                    'actor_kind': 'bot',
                    'created_at_ms': 1700000001000,
                    'payload': {
                      'surface_type': 'app_install_proposal',
                      'title': '安装自定义看板',
                      'options': ['批准安装', '暂不'],
                      'state': 'open',
                    },
                  },
                  {
                    'seq': 12,
                    'kind': 'a2ui.card_created',
                    'actor_id': 'bot_1',
                    'actor_name': 'Helper Bot',
                    'actor_kind': 'bot',
                    'created_at_ms': 1700000003000,
                    'payload': {
                      'surface_type': 'decision_card',
                      'title': '待确认事项',
                      'options': ['同意', '拒绝'],
                      'state': 'open',
                    },
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final api = OpenImApiClient(httpClient: mockClient);
      final store = AppStore(
        apiClient: api,
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      final payload = await api.syncRoom('r1', afterSeq: 0);
      expect(payload.events, hasLength(3));
      // Use handleWsFrame / syncFromServer path: seed via _syncSingleRoom
      store.rooms['r1'] = const RoomState(
        roomId: 'r1',
        type: RoomType.group,
        name: 'Reload Room',
        avatarText: 'R',
        avatarClass: 'blue',
        ownerId: 'u_me',
      );
      await store.syncRoomForTest('r1');
      final msg10 = store.rooms['r1']!.messages.firstWhere((m) => m.seq == 10);
      expect(msg10.card?.state, 'decided');
      expect(msg10.card?.chosen, '批准安装');

      // Live WS a2ui.card_answered updates open card seq 12 using choice_idx
      store.handleWsFrame({
        'seq': 13,
        'room_id': 'r1',
        'kind': 'a2ui.card_answered',
        'actor_id': 'u_me',
        'actor_name': '我',
        'actor_kind': 'human',
        'reply_to_seq': 12,
        'created_at_ms': 1700000004000,
        'payload': {'card_seq': 12, 'choice_idx': 1},
      });
      final msg12 = store.rooms['r1']!.messages.firstWhere((m) => m.seq == 12);
      expect(msg12.card?.state, 'decided');
      expect(msg12.card?.chosen, '拒绝');
    });

    test('Live answerCard on app_install_proposal skips local mountTemplateApp and syncs server AppSpec', () async {
      final calledEndpoints = <String>[];
      var answered = false;

      final mockClient = MockClient((req) async {
        calledEndpoints.add('${req.method} ${req.url.path}');
        if (req.url.path == '/v1/rooms/r_app/cards/20/answer' &&
            req.method == 'POST') {
          answered = true;
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'events': [
                  {
                    'seq': 21,
                    'kind': 'a2ui.card_answered',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'reply_to_seq': 20,
                    'created_at_ms': 1700000002000,
                    'payload': {
                      'card_seq': 20,
                      'choice': 0,
                      'chosen_label': '同意安装',
                    },
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/r_app/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'r_app',
                  'name': 'App Room',
                  'last_seq': answered ? 22 : 20,
                  'last_visible_seq': 20,
                  'members': [
                    {'id': 'u_me', 'name': 'Me', 'kind': 'human', 'is_admin': true},
                  ],
                  'apps': answered
                      ? {
                          'custom-bot-tracker': {
                            'runtime': 'declarative',
                            'app_id': 'custom-bot-tracker',
                            'name': '自定义追踪器',
                            'icon': 'tasks',
                            'version': 1,
                            'origin': 'bot_developed',
                            'fsm': {
                              'initial': '待处理',
                              'states': ['待处理', '已完成'],
                            },
                          },
                        }
                      : {},
                  'app_entities': {},
                },
                'events': answered
                    ? [
                        {
                          'seq': 21,
                          'kind': 'a2ui.card_answered',
                          'actor_id': 'u_me',
                          'actor_name': '我',
                          'actor_kind': 'human',
                          'reply_to_seq': 20,
                          'created_at_ms': 1700000002000,
                          'payload': {
                            'card_seq': 20,
                            'choice': 0,
                            'chosen_label': '同意安装',
                          },
                        },
                      ]
                    : [],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final api = OpenImApiClient(httpClient: mockClient);
      final store = AppStore(
        apiClient: api,
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.rooms['r_app'] = RoomState(
        roomId: 'r_app',
        type: RoomType.group,
        name: 'App Room',
        avatarText: 'A',
        avatarClass: 'blue',
        ownerId: 'u_me',
        adminIds: const ['u_me'],
        lastSeq: 20,
        lastVisibleSeq: 20,
        messages: [
          RoomMessage(
            seq: 20,
            eventKind: EventKind.a2uiCardCreated,
            actorId: 'bot_custom',
            name: 'Custom Bot',
            kind: MessageKind.a2ui,
            timeLabel: '10:00',
            text: '',
            card: const A2uiCardData(
              type: 'app_install',
              templateId: 'custom-bot-tracker',
              tag: '群应用提案',
              cost: '仅管理员可批',
              title: '安装自定义追踪器',
              desc: 'Bot 提案安装自定义 AppSpec',
              options: ['同意安装', '暂不'],
              proposerBotId: 'bot_custom',
              state: 'open',
            ),
          ),
        ],
      );
      store.selectRoom('r_app');

      await store.answerCard(20, 0);

      // Must NOT call POST /v1/rooms/r_app/apps (no double mount!)
      expect(calledEndpoints, isNot(contains('POST /v1/rooms/r_app/apps')));
      expect(calledEndpoints, contains('POST /v1/rooms/r_app/cards/20/answer'));
      expect(calledEndpoints, contains('GET /v1/rooms/r_app/sync'));
      expect(store.rooms['r_app']!.apps.containsKey('custom-bot-tracker'), isTrue);
      expect(store.rooms['r_app']!.apps['custom-bot-tracker']!.name, '自定义追踪器');
      final cardMsg = store.rooms['r_app']!.messages.firstWhere((m) => m.seq == 20);
      expect(cardMsg.card?.state, 'decided');
      expect(cardMsg.card?.chosen, '同意安装');
    });

    test('Live ephemeral draft bar adopt/dismiss and via_agent_id attribution', () async {
      final postedTexts = <String>[];
      final mockClient = MockClient((req) async {
        if (req.url.path == '/v1/rooms/r_draft/events' && req.method == 'POST') {
          final body = jsonDecode(req.body) as Map<String, dynamic>;
          postedTexts.add(body['text'] as String);
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'events': [
                  {
                    'seq': 2,
                    'kind': 'chat.message',
                    'client_msg_id': body['client_msg_id'],
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000001000,
                    'payload': {'text': body['text']},
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(httpClient: mockClient),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.delegations['u_me'] = const DelegationConfig(
        userId: 'u_me',
        enabled: false,
        agentLabel: 'codex-helper',
        delegationKey: '',
        readMessages: false,
        draftReply: false,
        replyAllowlist: false,
        allowedRooms: {},
      );
      store.rooms['r_draft'] = const RoomState(
        roomId: 'r_draft',
        type: RoomType.group,
        name: 'Draft Room',
        avatarText: 'D',
        avatarClass: 'blue',
        ownerId: 'u_me',
      );
      store.selectRoom('r_draft');

      // Ephemeral draft frame from WS still surfaces in live mode
      store.handleWsFrame({
        'plane': 'ephemeral',
        'ephemeral_kind': 'draft',
        'room_id': 'r_draft',
        'actor_id': 'u_me',
        'payload': {'text': '收到，我今晚整理好发群里', 'agent_name': 'codex-helper'},
      });
      expect(store.activeDraftForRoom('r_draft')?.text, '收到，我今晚整理好发群里');

      store.dismissDraft('r_draft');
      expect(store.activeDraftForRoom('r_draft'), isNull);

      store.handleWsFrame({
        'plane': 'ephemeral',
        'ephemeral_kind': 'draft',
        'room_id': 'r_draft',
        'actor_id': 'u_me',
        'payload': {'text': '我已确认方案 B', 'agent_name': 'codex-helper'},
      });
      await store.sendDraftReply('r_draft');
      expect(postedTexts, ['我已确认方案 B']);
      expect(store.activeDraftForRoom('r_draft'), isNull);

      // Incoming WS message sent by delegated agent carries via_agent_id
      store.handleWsFrame({
        'seq': 3,
        'room_id': 'r_draft',
        'kind': 'chat.message',
        'actor_id': 'u_alice',
        'actor_name': 'Alice',
        'actor_kind': 'human',
        'via_agent_id': '个人桌面助手',
        'created_at_ms': 1700000002000,
        'payload': {'text': '代回测试消息'},
      });
      expect(store.rooms['r_draft']!.messages.last.viaAgentName, '个人桌面助手');
    });

    test('Bot connect command & connectivity refresh preserve key and report status', () async {
      final mockClient = MockClient((req) async {
        if (req.url.path == '/v1/bots' && req.method == 'GET') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'bots': [
                  {
                    'bot_id': 'bot_alpha',
                    'owner_user_id': 'u_me',
                    'name': 'Alpha Bot',
                    'enabled': true,
                    'online': true,
                    'owner_approval_required': true,
                    'desc': 'Alpha',
                  },
                  {
                    'bot_id': 'bot_beta',
                    'owner_user_id': 'u_me',
                    'name': 'Beta Bot',
                    'enabled': true,
                    'online': false,
                    'owner_approval_required': false,
                    'desc': 'Beta',
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(
          baseUrl: 'http://127.0.0.1:8090',
          httpClient: mockClient,
        ),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.bots.add(
        const BotAccount(
          botId: 'bot_alpha',
          ownerUserId: 'u_me',
          name: 'Alpha Bot',
          avatarText: 'A',
          avatarClass: 'teal',
          botKey: 'fresh_ephemeral_key_123',
          online: false,
        ),
      );

      final alphaGuide = store.buildBotConnectCommand(store.bots.first);
      expect(alphaGuide, contains('# AgenticIM Bot 接入指南（Alpha Bot）'));
      expect(alphaGuide, contains('http://127.0.0.1:8090'));
      expect(alphaGuide, contains('ws://127.0.0.1:8090/v1/ws?workspace_id=ws_default'));
      expect(alphaGuide, contains('bot_alpha'));
      expect(alphaGuide, contains('fresh_ephemeral_key_123'));

      await store.refreshBotConnectivity(targetBotId: 'bot_alpha');
      final alpha = store.findBot('bot_alpha')!;
      final beta = store.findBot('bot_beta')!;
      expect(alpha.online, isTrue);
      // Preserves fresh in-memory key when GET /v1/bots omits bot_key
      expect(alpha.botKey, 'fresh_ephemeral_key_123');
      // Existing bot without in-memory key uses <YOUR_BOT_KEY> placeholder
      final betaGuide = store.buildBotConnectCommand(beta);
      expect(betaGuide, contains('# AgenticIM Bot 接入指南（Beta Bot）'));
      expect(betaGuide, contains('http://127.0.0.1:8090'));
      expect(betaGuide, contains('bot_beta'));
      expect(betaGuide, contains('<YOUR_BOT_KEY>'));
      expect(store.toast?.text, contains('bot_alpha'));
      expect(store.toast?.text, contains('在线'));
    });

    test('buildSafeExternalWebUrl enforces scheme sandbox and blocks oim_ses_ leak', () {
      expect(
        buildSafeExternalWebUrl('javascript:alert(1)', allowLanHttp: true),
        isNull,
      );
      expect(
        buildSafeExternalWebUrl('data:text/html,<h1>x</h1>', allowLanHttp: true),
        isNull,
      );
      expect(
        buildSafeExternalWebUrl('file:///etc/passwd', allowLanHttp: true),
        isNull,
      );
      expect(
        buildSafeExternalWebUrl(
          'http://127.0.0.1:8093/camp_map.html',
          allowLanHttp: false,
        ),
        isNull,
      );
      expect(
        buildSafeExternalWebUrl(
          'http://127.0.0.1:8093/camp_map.html',
          allowLanHttp: true,
          webContextToken: 'wctx_abc.sig123',
        ),
        'http://127.0.0.1:8093/camp_map.html#oim_ctx=wctx_abc.sig123',
      );
      // Never leaks main oim_ses_ session token into fragment
      final noSesUrl = buildSafeExternalWebUrl(
        'https://camp.example.com/map',
        allowLanHttp: false,
        webContextToken: 'oim_ses_secret_should_never_leak',
      );
      expect(noSesUrl, 'https://camp.example.com/map');
      expect(noSesUrl, isNot(contains('oim_ses_')));
    });
  });

  group('Phase B real auth, 401 refresh rotation, session persistence & profile', () {
    test('register, login, 401 -> auto refresh retry, and logout lifecycle', () async {
      final calls = <String>[];
      var profileAttempts = 0;
      final refreshedResults = <AuthSessionResult>[];

      final mockHttp = MockClient((request) async {
        calls.add('${request.method} ${request.url.path}');
        if (request.url.path == '/v1/auth/register') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          expect(body['username'], 'lin');
          expect(body['password'], 'sample-input-123');
          expect(body['display_name'], '小林');
          expect(body['invite_code'], 'INV-2026');
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'token': 'tok_reg_1',
                'refresh_token': 'rt_reg_1',
                'expires_at': 1893456000,
                'user': {
                  'id': 'u_lin',
                  'username': 'lin',
                  'display_name': '小林',
                  'bio': '你好 open-im',
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/auth/login') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          expect(body['username'], 'lin');
          expect(body['password'], 'sample-input-123');
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'token': 'tok_expired',
                'refresh_token': 'rt_login_1',
                'expires_at': 1893456000,
                'user': {
                  'id': 'u_lin',
                  'username': 'lin',
                  'display_name': '小林',
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/me/profile' && request.method == 'GET') {
          profileAttempts += 1;
          final authHeader = request.headers['Authorization'];
          if (authHeader == 'Bearer tok_expired') {
            return http.Response(
              jsonEncode({'error': 'token expired'}),
              401,
              headers: {'content-type': 'application/json'},
            );
          }
          expect(authHeader, 'Bearer tok_rotated_2');
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'user': {
                  'id': 'u_lin',
                  'username': 'lin',
                  'display_name': '小林',
                  'bio': '已刷新资料',
                  'avatar_url': 'https://example.com/a.png',
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/auth/refresh') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          expect(body['refresh_token'], 'rt_login_1');
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'token': 'tok_rotated_2',
                'refresh_token': 'rt_rotated_2',
                'expires_at': 1893459999,
                'user': {
                  'id': 'u_lin',
                  'username': 'lin',
                  'display_name': '小林',
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/auth/logout') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          expect(body['refresh_token'], 'rt_rotated_2');
          return http.Response('{}', 200);
        }
        return http.Response('{}', 404);
      });

      final client = OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        httpClient: mockHttp,
        onTokenRefreshed: refreshedResults.add,
      );

      final reg = await client.register(
        username: 'lin',
        passcode: 'sample-input-123',
        displayName: '小林',
        inviteCode: 'INV-2026',
      );
      expect(reg.token, 'tok_reg_1');
      expect(reg.refreshToken, 'rt_reg_1');
      expect(reg.user.id, 'u_lin');
      expect(reg.user.username, 'lin');
      expect(reg.user.bio, '你好 open-im');

      final login = await client.login(username: 'lin', passcode: 'sample-input-123');
      expect(login.token, 'tok_expired');
      expect(client.bearerToken, 'tok_expired');
      expect(client.refreshToken, 'rt_login_1');

      // 401 triggers single transparent refresh and retries GET /v1/me/profile
      final profile = await client.getMyProfile();
      expect(profileAttempts, 2);
      expect(profile.bio, '已刷新资料');
      expect(profile.avatarUrl, 'https://example.com/a.png');
      expect(client.bearerToken, 'tok_rotated_2');
      expect(client.refreshToken, 'rt_rotated_2');
      expect(refreshedResults, hasLength(1));

      await client.logout(client.refreshToken);
      expect(client.bearerToken, isNull);
      expect(client.refreshToken, isNull);
      expect(calls, [
        'POST /v1/auth/register',
        'POST /v1/auth/login',
        'GET /v1/me/profile',
        'POST /v1/auth/refresh',
        'GET /v1/me/profile',
        'POST /v1/auth/logout',
      ]);
    });

    test('401 without refresh loop fails cleanly when refresh also returns 401', () async {
      var refreshCalls = 0;
      final mockHttp = MockClient((request) async {
        if (request.url.path == '/v1/auth/refresh') {
          refreshCalls += 1;
          return http.Response(jsonEncode({'error': 'invalid refresh'}), 401);
        }
        return http.Response(jsonEncode({'error': 'unauthorized'}), 401);
      });

      final client = OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        bearerToken: 'tok_bad',
        refreshToken: 'rt_bad',
        httpClient: mockHttp,
      );

      await expectLater(
        client.getMyProfile(),
        throwsA(isA<OpenImApiException>().having((e) => e.statusCode, 'code', 401)),
      );
      expect(refreshCalls, 1);
    });

    test('AppStore bootstrapLiveSession restores saved session and logoutAccount clears it', () async {
      final storage = createSessionStorage();
      storage.save(
        const StoredSession(
          token: 'tok_saved_1',
          refreshToken: 'rt_saved_1',
          userId: 'u_lin',
          serverUrl: 'http://127.0.0.1:8090',
          username: 'lin',
          displayName: '小林',
        ),
      );

      final mockHttp = MockClient((request) async {
        if (request.url.path == '/v1/me/profile' && request.method == 'GET') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'user': {
                  'id': 'u_lin',
                  'username': 'lin',
                  'display_name': '小林',
                  'bio': '专注 IM',
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/users') {
          return http.Response(jsonEncode({'users': []}), 200);
        }
        if (request.url.path == '/v1/bots') {
          return http.Response(jsonEncode({'bots': []}), 200);
        }
        if (request.url.path == '/v1/me/delegation') {
          return http.Response(jsonEncode({'delegations': []}), 200);
        }
        if (request.url.path == '/v1/me/sync') {
          return http.Response(
            jsonEncode({'entries': [], 'next_pts': 0, 'has_more': false}),
            200,
          );
        }
        if (request.url.path == '/v1/rooms') {
          return http.Response(jsonEncode({'rooms': []}), 200);
        }
        if (request.url.path == '/v1/auth/logout') {
          return http.Response('{}', 200);
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(
          baseUrl: 'http://127.0.0.1:8090',
          httpClient: mockHttp,
        ),
        sessionStorage: storage,
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      expect(store.isAuthenticated, isFalse);
      await store.bootstrapLiveSession();
      expect(store.isAuthenticated, isTrue);
      expect(store.actorId, 'u_lin');
      expect(store.myUsername, 'lin');
      expect(store.myBio, '专注 IM');

      await store.logoutAccount();
      expect(store.isAuthenticated, isFalse);
      expect(storage.load(), isNull);
    });
  });

  group('Phase C media upload, retry, download & duration_ms payload', () {
    test('uploadAndSendFile uploads voice with duration_ms, handles retry & dismiss, and caches downloads', () async {
      var failNextUpload = true;
      var downloadCalls = 0;
      Map<String, dynamic>? capturedEventBody;

      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/rooms/r_media/artifacts' &&
            req.method == 'POST') {
          if (failNextUpload) {
            return http.Response(jsonEncode({'error': 'upload failed'}), 502);
          }
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'artifact_id': 'art_voice_1',
                'room_id': 'r_media',
                'filename': req.headers['X-Filename'] ?? 'voice.webm',
                'content_type': req.headers['Content-Type'] ?? 'audio/webm',
                'size': req.bodyBytes.length,
                'url': '/v1/rooms/r_media/artifacts/art_voice_1',
              }),
            ),
            201,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/r_media/events' &&
            req.method == 'POST') {
          capturedEventBody = jsonDecode(req.body) as Map<String, dynamic>;
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'events': [
                  {
                    'seq': 30,
                    'kind': 'chat.message',
                    'client_msg_id': capturedEventBody!['client_msg_id'],
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000010000,
                    'payload': capturedEventBody!['payload'],
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/r_media/artifacts/art_remote_9' &&
            req.method == 'GET') {
          downloadCalls += 1;
          return http.Response.bytes([10, 20, 30, 40], 200);
        }
        return http.Response('{}', 404);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(
          baseUrl: 'http://127.0.0.1:8090',
          bearerToken: 'tok_media',
          httpClient: mockHttp,
        ),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.rooms['r_media'] = const RoomState(
        roomId: 'r_media',
        type: RoomType.group,
        name: 'Media Room',
        avatarText: 'M',
        avatarClass: 'blue',
        ownerId: 'u_me',
      );
      store.selectRoom('r_media');

      // 1. Failure retains bytes and populates failedUploadName
      final voiceBytes = Uint8List.fromList([1, 2, 3, 4, 5, 6]);
      await store.uploadAndSendFile(
        voiceBytes,
        filename: 'voice_01.webm',
        contentType: 'audio/webm',
        durationMs: 4200,
      );
      expect(store.failedUploadName, 'voice_01.webm');
      expect(store.uploadingFileName, isNull);
      expect(store.rooms['r_media']!.messages, isEmpty);

      // 2. Retry succeeds and attaches duration_ms + attachment
      failNextUpload = false;
      await store.retryFailedUpload();
      expect(store.failedUploadName, isNull);
      expect(store.rooms['r_media']!.messages, hasLength(1));
      final msg = store.rooms['r_media']!.messages.single;
      expect(msg.mediaAttachment?.isAudio, isTrue);
      expect(msg.mediaAttachment?.durationMs, 4200);
      expect(
        (capturedEventBody?['payload'] as Map<String, dynamic>)['duration_ms'],
        4200,
      );

      // 3. dismissFailedUpload clears failedUploadName after another failure
      failNextUpload = true;
      await store.uploadAndSendFile(
        Uint8List.fromList([7, 8]),
        filename: 'doc.pdf',
        contentType: 'application/pdf',
      );
      expect(store.failedUploadName, 'doc.pdf');
      store.dismissFailedUpload();
      expect(store.failedUploadName, isNull);

      // 4. downloadArtifactBytes fetches once and serves subsequent calls from cache
      final firstDl = await store.downloadArtifactBytes('r_media', 'art_remote_9');
      final secondDl = await store.downloadArtifactBytes('r_media', 'art_remote_9');
      expect(firstDl, Uint8List.fromList([10, 20, 30, 40]));
      expect(secondDl, Uint8List.fromList([10, 20, 30, 40]));
      expect(downloadCalls, 1);
    });
  });

  group('Phase D recall, edit, pagination, search, forward & drafts', () {
    test('chat.recalled & chat.edited hydrate on syncRoom, WS frame, and optimistic rollback',
        () async {
      var failRecall = false;
      var failEdit = false;
      String? recalledPath;
      String? editedPath;
      String? editedBodyText;

      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/rooms/r_d/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'r_d',
                  'name': 'Phase D Room',
                  'last_seq': 5,
                  'last_visible_seq': 3,
                  'members': [
                    {'id': 'u_me', 'name': '我', 'kind': 'human', 'is_admin': true},
                    {'id': 'u_alice', 'name': 'Alice', 'kind': 'human'},
                  ],
                  'apps': {},
                  'app_entities': {},
                },
                'has_more': false,
                'oldest_seq': 1,
                'events': [
                  {
                    'seq': 1,
                    'kind': 'chat.message',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000001000,
                    'payload': {'text': '原始文本 1'},
                  },
                  {
                    'seq': 2,
                    'kind': 'chat.message',
                    'actor_id': 'u_alice',
                    'actor_name': 'Alice',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000002000,
                    'payload': {'text': '将被撤回的文本'},
                  },
                  {
                    'seq': 3,
                    'kind': 'chat.message',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000003000,
                    'payload': {'text': '待编辑文本 3'},
                  },
                  {
                    'seq': 4,
                    'kind': 'chat.recalled',
                    'actor_id': 'u_alice',
                    'actor_name': 'Alice',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000004000,
                    'payload': {'target_seq': 2, 'recalled_by_name': 'Alice'},
                  },
                  {
                    'seq': 5,
                    'kind': 'chat.edited',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000005000,
                    'payload': {
                      'target_seq': 1,
                      'text': '服务端已编辑 1',
                      'edited_at_ms': 1700000005000,
                    },
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/r_d/events/3/recall' &&
            req.method == 'POST') {
          recalledPath = req.url.path;
          if (failRecall) {
            return http.Response(jsonEncode({'error': 'recall forbidden'}), 403);
          }
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'events': [
                  {
                    'seq': 6,
                    'kind': 'chat.recalled',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000006000,
                    'payload': {'target_seq': 3, 'recalled_by_name': '我'},
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/r_d/events/3' &&
            req.method == 'PATCH') {
          editedPath = req.url.path;
          final body = jsonDecode(req.body) as Map<String, dynamic>;
          editedBodyText = body['text'] as String?;
          if (failEdit) {
            return http.Response(jsonEncode({'error': 'edit failed'}), 500);
          }
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'events': [
                  {
                    'seq': 7,
                    'kind': 'chat.edited',
                    'actor_id': 'u_me',
                    'actor_name': '我',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000007000,
                    'payload': {
                      'target_seq': 3,
                      'text': editedBodyText,
                      'edited_at_ms': 1700000007000,
                    },
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(
          baseUrl: 'http://127.0.0.1:8090',
          bearerToken: 'tok_d',
          httpClient: mockHttp,
        ),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.rooms['r_d'] = const RoomState(
        roomId: 'r_d',
        type: RoomType.group,
        name: 'Phase D Room',
        avatarText: 'D',
        avatarClass: 'blue',
        ownerId: 'u_me',
        adminIds: ['u_me'],
      );
      await store.syncRoomForTest('r_d');
      store.selectRoom('r_d');

      final msgs = store.rooms['r_d']!.messages;
      expect(msgs, hasLength(3));
      expect(msgs[0].text, '服务端已编辑 1');
      expect(msgs[0].edited, isTrue);
      expect(msgs[1].recalled, isTrue);
      expect(msgs[1].text, '');
      expect(msgs[1].previewText, '已撤回一条消息');

      // Optimistic edit failure rolls back with warning toast
      failEdit = true;
      await store.editMessage(3, '失败的修改');
      expect(editedPath, '/v1/rooms/r_d/events/3');
      expect(store.rooms['r_d']!.messages[2].text, '待编辑文本 3');
      expect(store.rooms['r_d']!.messages[2].edited, isFalse);
      expect(store.toast?.isWarn, isTrue);

      // Successful edit persists
      failEdit = false;
      await store.editMessage(3, '成功编辑 3');
      expect(editedBodyText, '成功编辑 3');
      expect(store.rooms['r_d']!.messages[2].text, '成功编辑 3');
      expect(store.rooms['r_d']!.messages[2].edited, isTrue);

      // Optimistic recall failure rolls back
      failRecall = true;
      await store.recallMessage(3);
      expect(recalledPath, '/v1/rooms/r_d/events/3/recall');
      expect(store.rooms['r_d']!.messages[2].recalled, isFalse);
      expect(store.rooms['r_d']!.messages[2].text, '成功编辑 3');

      // Successful recall redacts text
      failRecall = false;
      await store.recallMessage(3);
      expect(store.rooms['r_d']!.messages[2].recalled, isTrue);
      expect(store.rooms['r_d']!.messages[2].text, '');

      // Live WS chat.edited & chat.recalled frames
      store.handleWsFrame({
        'seq': 8,
        'room_id': 'r_d',
        'kind': 'chat.edited',
        'actor_id': 'u_me',
        'actor_name': '我',
        'actor_kind': 'human',
        'created_at_ms': 1700000008000,
        'payload': {'target_seq': 1, 'text': 'WS 再次编辑 1'},
      });
      expect(store.rooms['r_d']!.messages[0].text, 'WS 再次编辑 1');

      store.handleWsFrame({
        'seq': 9,
        'room_id': 'r_d',
        'kind': 'chat.recalled',
        'actor_id': 'u_me',
        'actor_name': '我',
        'actor_kind': 'human',
        'created_at_ms': 1700000009000,
        'payload': {'target_seq': 1, 'recalled_by_name': '我'},
      });
      expect(store.rooms['r_d']!.messages[0].recalled, isTrue);
      expect(store.rooms['r_d']!.messages[0].previewText, '已撤回一条消息');
    });

    test('loadOlderMessages paginates before_seq and updates hasMoreHistory/oldestSeq cleanly',
        () async {
      final syncQueries = <Map<String, String>>[];
      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/rooms/r_page/sync') {
          syncQueries.add(req.url.queryParameters);
          final before = int.tryParse(req.url.queryParameters['before_seq'] ?? '');
          if (before == 0) {
            return http.Response.bytes(
              utf8.encode(
                jsonEncode({
                  'room': {
                    'room_id': 'r_page',
                    'name': 'Paginated Room',
                    'last_seq': 100,
                    'last_visible_seq': 100,
                    'members': [
                      {'id': 'u_me', 'name': '我', 'kind': 'human', 'is_admin': true},
                    ],
                    'apps': {},
                    'app_entities': {},
                  },
                  'has_more': true,
                  'oldest_seq': 51,
                  'events': [
                    {
                      'seq': 51,
                      'kind': 'chat.message',
                      'actor_id': 'u_me',
                      'actor_name': '我',
                      'actor_kind': 'human',
                      'created_at_ms': 1700000051000,
                      'payload': {'text': '消息 51'},
                    },
                    {
                      'seq': 100,
                      'kind': 'chat.message',
                      'actor_id': 'u_me',
                      'actor_name': '我',
                      'actor_kind': 'human',
                      'created_at_ms': 1700000100000,
                      'payload': {'text': '消息 100'},
                    },
                  ],
                }),
              ),
              200,
              headers: {'content-type': 'application/json; charset=utf-8'},
            );
          }
          if (before == 51) {
            return http.Response.bytes(
              utf8.encode(
                jsonEncode({
                  'room': {
                    'room_id': 'r_page',
                    'name': 'Paginated Room',
                    'last_seq': 100,
                    'last_visible_seq': 100,
                    'members': [],
                    'apps': {},
                    'app_entities': {},
                  },
                  'has_more': false,
                  'oldest_seq': 1,
                  'events': [
                    {
                      'seq': 1,
                      'kind': 'chat.message',
                      'actor_id': 'u_alice',
                      'actor_name': 'Alice',
                      'actor_kind': 'human',
                      'created_at_ms': 1700000001000,
                      'payload': {'text': '最早消息 1'},
                    },
                  ],
                }),
              ),
              200,
              headers: {'content-type': 'application/json; charset=utf-8'},
            );
          }
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(httpClient: mockHttp),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.rooms['r_page'] = const RoomState(
        roomId: 'r_page',
        type: RoomType.group,
        name: 'Paginated Room',
        avatarText: 'P',
        avatarClass: 'blue',
        ownerId: 'u_me',
        readVisibleSeq: 95,
      );
      await store.syncRoomForTest('r_page');
      expect(syncQueries.last['before_seq'], '0');
      expect(syncQueries.last['limit'], '50');
      expect(store.rooms['r_page']!.hasMoreHistory, isTrue);
      expect(store.rooms['r_page']!.oldestSeq, 51);
      expect(store.rooms['r_page']!.messages.map((m) => m.seq), [51, 100]);

      await store.loadOlderMessages('r_page');
      expect(syncQueries.last['before_seq'], '51');
      expect(syncQueries.last['limit'], '50');
      final room = store.rooms['r_page']!;
      expect(room.hasMoreHistory, isFalse);
      expect(room.oldestSeq, 1);
      expect(room.readVisibleSeq, 95);
      expect(room.messages.map((m) => m.seq), [1, 51, 100]);
    });

    test('searchChatHistory & openSearchResult fetch missing seq and jump', () async {
      String? capturedSearchQ;
      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/search/messages') {
          capturedSearchQ = req.url.queryParameters['q'];
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'results': [
                  {
                    'room_id': 'r_target',
                    'room_name': '露营群',
                    'seq': 12,
                    'actor_id': 'u_alice',
                    'actor_name': 'Alice',
                    'text': '记得带防潮垫和天幕',
                    'kind': 'chat.message',
                    'created_at_ms': 1700000012000,
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/r_target/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'r_target',
                  'name': '露营群',
                  'last_seq': 50,
                  'last_visible_seq': 50,
                  'members': [
                    {'id': 'u_me', 'name': '我', 'kind': 'human'},
                  ],
                  'apps': {},
                  'app_entities': {},
                },
                'has_more': false,
                'oldest_seq': 12,
                'events': [
                  {
                    'seq': 12,
                    'kind': 'chat.message',
                    'actor_id': 'u_alice',
                    'actor_name': 'Alice',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000012000,
                    'payload': {'text': '记得带防潮垫和天幕'},
                  },
                ],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(httpClient: mockHttp),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.rooms['r_other'] = const RoomState(
        roomId: 'r_other',
        type: RoomType.group,
        name: 'Other',
        avatarText: 'O',
        avatarClass: 'blue',
        ownerId: 'u_me',
        members: ['u_me'],
      );
      store.rooms['r_target'] = const RoomState(
        roomId: 'r_target',
        type: RoomType.group,
        name: '露营群',
        avatarText: '露',
        avatarClass: 'amber',
        ownerId: 'u_me',
        members: ['u_me'],
        lastSeq: 50,
        lastVisibleSeq: 50,
        messages: [
          RoomMessage(
            seq: 50,
            actorId: 'u_me',
            name: '我',
            kind: MessageKind.human,
            text: '最新消息',
          ),
        ],
      );
      store.selectRoom('r_other');

      store.searchChatHistory('防潮垫', immediate: true);
      await Future<void>.delayed(const Duration(milliseconds: 20));
      expect(capturedSearchQ, '防潮垫');
      expect(store.messageSearchResults, hasLength(1));

      await store.openSearchResult(store.messageSearchResults.single);
      expect(store.activeRoomId, 'r_target');
      expect(store.highlightedSeq, 12);
      expect(store.rooms['r_target']!.messages.any((m) => m.seq == 12), isTrue);
    });

    test('multiSelect, forwardMessagesToRoom (single & merge) and composerDraftsByRoom',
        () async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);

      // Offline local search
      store.searchChatHistory('折叠椅', immediate: true);
      await Future<void>.delayed(Duration.zero);
      expect(
        store.messageSearchResults.any((r) => r.roomId == 'dm_alice' && r.seq == 3),
        isTrue,
      );

      // Per-room composer drafts
      store.setRoomComposerDraft('dm_alice', '草稿内容 A');
      store.setRoomComposerDraft('room_team_dev', '草稿内容 B');
      expect(store.composerDraftForRoom('dm_alice'), '草稿内容 A');
      expect(store.hasComposerDraft('dm_alice'), isTrue);
      store.setRoomComposerDraft('dm_alice', '   ');
      expect(store.hasComposerDraft('dm_alice'), isFalse);

      // Multi-select & single forward
      store.selectRoom('dm_alice');
      store.toggleMultiSelect(1);
      expect(store.multiSelectMode, isTrue);
      expect(store.selectedMessageSeqs, {1});
      store.toggleSelectMessage(3);
      expect(store.selectedMessageSeqs, {1, 3});

      final beforeWeekendCount = store.rooms['room_weekend']!.messages.length;
      await store.forwardMessagesToRoom(
        store.selectedMessageSeqs.toList(),
        'room_weekend',
        merge: false,
      );
      expect(store.multiSelectMode, isFalse);
      expect(store.selectedMessageSeqs, isEmpty);
      expect(
        store.rooms['room_weekend']!.messages.length,
        beforeWeekendCount + 2,
      );

      // Merge forward
      await store.forwardMessagesToRoom(
        [1, 3],
        'room_team_dev',
        merge: true,
      );
      expect(
        store.rooms['room_team_dev']!.messages.last.text,
        contains('[合并转发 · 来自「Alice」的 2 条消息]'),
      );
    });
  });

  group('Phase E: Social, Group Governance, Preferences, Typing & Export', () {
    test('Two-human group classification fix & Room metadata parsing', () async {
      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/rooms/room_two_humans/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'room_two_humans',
                  'name': '双人项目群',
                  'owner_id': 'u_alice',
                  'avatar_text': '项',
                  'avatar_url': 'https://cdn.example.com/group.png',
                  'announcement': '周五前提交 PR',
                  'invite_code': 'CODE123',
                  'dissolved': false,
                  'is_dm': false,
                  'last_seq': 1,
                  'last_visible_seq': 1,
                  'members': [
                    {'id': 'u_alice', 'name': 'Alice', 'kind': 'human', 'role': 'owner'},
                    {'id': 'u_me', 'name': '我', 'kind': 'human', 'role': 'member'},
                  ],
                  'apps': {},
                  'app_entities': {},
                },
                'events': [],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (req.url.path == '/v1/rooms/dm_u_me_u_bob/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'dm_u_me_u_bob',
                  'name': 'Bob',
                  'is_dm': true,
                  'last_seq': 1,
                  'last_visible_seq': 1,
                  'members': [
                    {'id': 'u_me', 'name': '我', 'kind': 'human'},
                    {'id': 'u_bob', 'name': 'Bob', 'kind': 'human'},
                  ],
                  'apps': {},
                  'app_entities': {},
                },
                'events': [],
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(httpClient: mockHttp),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      await store.syncRoomForTest('room_two_humans');
      await store.syncRoomForTest('dm_u_me_u_bob');

      final grp = store.rooms['room_two_humans']!;
      expect(grp.type, RoomType.group);
      expect(grp.ownerId, 'u_alice');
      expect(grp.avatarText, '项');
      expect(grp.avatarUrl, 'https://cdn.example.com/group.png');
      expect(grp.announcement, '周五前提交 PR');
      expect(grp.inviteCode, 'CODE123');
      expect(grp.dissolved, isFalse);
      expect(grp.isDm, isFalse);

      final dm = store.rooms['dm_u_me_u_bob']!;
      expect(dm.type, RoomType.dmHuman);
      expect(dm.isDm, isTrue);
    });

    test('TE.1 Friends API, alias update, block/unblock & 403 blocked error handling',
        () async {
      final calls = <String>[];
      var blockAlice = false;
      var aliceAlias = '阿丽丝';

      http.Response jsonResp(Object data, [int status = 200]) =>
          http.Response.bytes(
            utf8.encode(jsonEncode(data)),
            status,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );

      final mockHttp = MockClient((req) async {
        calls.add('${req.method} ${req.url.path}');
        if (req.url.path == '/v1/users/search') {
          return jsonResp({
            'users': [
              {
                'user_id': 'u_carol',
                'username': 'carol',
                'display_name': 'Carol',
                'avatar_text': 'C',
                'is_friend': false,
              },
            ],
          });
        }
        if (req.url.path == '/v1/friends' && req.method == 'GET') {
          return jsonResp({
            'friends': [
              {
                'user_id': 'u_alice',
                'username': 'alice',
                'display_name': 'Alice',
                'avatar_text': 'A',
                'alias': aliceAlias,
                'blocked': blockAlice,
              },
            ],
            'incoming_requests': [
              {
                'request_id': 'req_1',
                'from_user_id': 'u_dave',
                'to_user_id': 'u_me',
                'from_username': 'dave',
                'from_display_name': 'Dave',
                'avatar_text': 'D',
                'message': '我是 Dave',
              },
            ],
            'outgoing_requests': [],
            'blocked': blockAlice
                ? [
                    {
                      'user_id': 'u_alice',
                      'username': 'alice',
                      'display_name': 'Alice',
                      'avatar_text': 'A',
                      'blocked': true,
                    },
                  ]
                : [],
          });
        }
        if (req.url.path == '/v1/friends/requests' && req.method == 'POST') {
          return jsonResp({
            'request_id': 'req_out_1',
            'from_user_id': 'u_me',
            'to_user_id': 'u_carol',
            'status': 'pending',
          });
        }
        if (req.url.path == '/v1/friends/requests/req_1/accept') {
          return jsonResp({
            'request': {'request_id': 'req_1', 'status': 'accepted'},
            'room': {'room_id': 'dm_u_me_u_dave'},
          });
        }
        if (req.url.path == '/v1/friends/u_alice' && req.method == 'PATCH') {
          final body = jsonDecode(req.body) as Map<String, dynamic>;
          if (body.containsKey('alias')) {
            aliceAlias = body['alias'] as String;
          }
          if (body.containsKey('blocked')) {
            blockAlice = body['blocked'] as bool;
          }
          return jsonResp({'ok': true});
        }
        if (req.url.path == '/v1/rooms/dm_alice/events' && req.method == 'POST') {
          return jsonResp({'error': 'user is blocked'}, 403);
        }
        return jsonResp({});
      });

      final store = AppStore(
        apiClient: OpenImApiClient(
          bearerToken: 'tok_me',
          httpClient: mockHttp,
        ),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      addTearDown(store.dispose);

      store.rooms['dm_alice'] = const RoomState(
        roomId: 'dm_alice',
        type: RoomType.dmHuman,
        name: 'Alice',
        avatarText: 'A',
        avatarClass: 'violet',
        ownerId: 'u_me',
        members: ['u_me', 'u_alice'],
        isDm: true,
      );
      store.selectRoom('dm_alice');

      await store.refreshFriends();
      expect(store.friendsList, hasLength(1));
      expect(store.incomingFriendRequests, hasLength(1));
      expect(store.roomDisplayName(store.rooms['dm_alice']!), '阿丽丝');

      await store.searchUsers('carol');
      expect(store.userSearchResults.single.userId, 'u_carol');

      await store.sendFriendRequest('u_carol', message: 'hi');
      expect(calls, contains('POST /v1/friends/requests'));

      await store.acceptFriendRequest('req_1');
      expect(calls, contains('POST /v1/friends/requests/req_1/accept'));

      await store.setFriendAlias('u_alice', '大表姐');
      expect(store.roomDisplayName(store.rooms['dm_alice']!), '大表姐');

      await store.setUserBlocked('u_alice', true);
      expect(store.blockedUserIds, contains('u_alice'));

      await store.sendMessage('hello blocked');
      expect(store.rooms['dm_alice']!.messages, isEmpty);
      expect(store.toast?.isWarn, isTrue);
      expect(store.toast?.text, contains('拉黑'));
    });

    test('TE.2 Group governance actions & dissolved read-only enforcement',
        () async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);
      store.selectRoom('room_team_dev');

      await store.updateRoomProfile(
        'room_team_dev',
        name: '核心研发群',
        avatarText: '核',
        announcement: '今晚 8 点发布',
      );
      expect(store.rooms['room_team_dev']!.name, '核心研发群');
      expect(store.rooms['room_team_dev']!.avatarText, '核');
      expect(store.rooms['room_team_dev']!.announcement, '今晚 8 点发布');

      await store.setMemberAdminRole('room_team_dev', 'u_alice', true);
      expect(store.rooms['room_team_dev']!.adminIds, contains('u_alice'));

      final code = await store.generateRoomInviteCode('room_team_dev');
      expect(code, isNotNull);
      expect(code!.isNotEmpty, isTrue);

      await store.kickMemberFromRoom('room_team_dev', 'u_bob');
      expect(store.rooms['room_team_dev']!.members, isNot(contains('u_bob')));

      await store.inviteMembersToRoom('room_team_dev', ['u_bob']);
      expect(store.rooms['room_team_dev']!.members, contains('u_bob'));

      await store.transferRoomOwnership('room_team_dev', 'u_alice');
      expect(store.rooms['room_team_dev']!.ownerId, 'u_alice');

      // Now u_me is non-owner admin -> can leave
      final left = await store.leaveRoom('room_team_dev');
      expect(left, isTrue);
      expect(store.rooms.containsKey('room_team_dev'), isFalse);

      // Switch to room_weekend (u_me is owner) and dissolve it
      store.selectRoom('room_weekend');
      final dissolved = await store.dissolveRoom('room_weekend');
      expect(dissolved, isTrue);
      expect(store.rooms['room_weekend']!.dissolved, isTrue);
      final beforeMsgs = store.rooms['room_weekend']!.messages.length;
      await store.sendMessage('解散后不应发出');
      expect(store.rooms['room_weekend']!.messages.length, beforeMsgs);
      expect(store.toast?.text, contains('已解散'));
    });

    test('TE.3 Pin sorting, mute alert suppression, typing indicator, safe links & CSV/MD export',
        () async {
      final patchedPrefs = <Map<String, dynamic>>[];
      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/preferences/rooms' && req.method == 'GET') {
          return http.Response(
            jsonEncode({
              'preferences': {
                'room_weekend': {'pinned': true, 'muted': false},
                'room_team_dev': {'pinned': false, 'muted': true},
              },
            }),
            200,
          );
        }
        if (req.url.path.endsWith('/preferences') && req.method == 'PATCH') {
          patchedPrefs.add(jsonDecode(req.body) as Map<String, dynamic>);
          return http.Response('{}', 200);
        }
        return http.Response('{}', 200);
      });

      final store = createSeededTestStore(
        apiClient: OpenImApiClient(httpClient: mockHttp),
        liveSyncEnabled: true,
      );
      addTearDown(store.dispose);

      await store.refreshRoomPreferences();
      expect(store.rooms['room_weekend']!.pinned, isTrue);
      expect(store.rooms['room_team_dev']!.muted, isTrue);
      expect(store.visibleRooms.first.roomId, 'room_weekend');

      await store.toggleRoomPinned('room_team_dev');
      expect(patchedPrefs.last['pinned'], isTrue);

      // Notification & chime behavior for non-muted vs muted rooms
      final notified = <String>[];
      store.desktopNotificationsEnabled = true;
      store.soundChimeEnabled = true;
      store.onDesktopNotifyForTest = (t, b) => notified.add('$t:$b');
      store.selectRoom('dm_alice');

      // Muted room (room_team_dev) -> suppressed!
      store.handleWsFrame({
        'seq': 100,
        'room_id': 'room_team_dev',
        'kind': 'chat.message',
        'actor_id': 'u_alice',
        'actor_name': 'Alice',
        'actor_kind': 'human',
        'created_at_ms': 1700000100000,
        'payload': {'text': '静音群消息'},
      });
      expect(notified, isEmpty);
      expect(store.chimeCountForTest, 0);

      // Non-muted different room (room_weekend) -> fires!
      store.handleWsFrame({
        'seq': 100,
        'room_id': 'room_weekend',
        'kind': 'chat.message',
        'actor_id': 'u_bob',
        'actor_name': 'Bob',
        'actor_kind': 'human',
        'created_at_ms': 1700000100000,
        'payload': {'text': '露营出发啦'},
      });
      expect(notified, hasLength(1));
      expect(store.chimeCountForTest, 1);

      // WS ephemeral typing indicator
      store.handleWsFrame({
        'plane': 'ephemeral',
        'room_id': 'dm_alice',
        'actor_id': 'u_alice',
        'ephemeral_kind': 'typing',
        'payload': {'is_typing': true, 'display_name': 'Alice'},
      });
      expect(store.typingIndicatorsForRoom('dm_alice'), hasLength(1));
      expect(store.typingIndicatorsForRoom('dm_alice').single.displayName, 'Alice');

      store.handleWsFrame({
        'plane': 'ephemeral',
        'room_id': 'dm_alice',
        'actor_id': 'u_alice',
        'ephemeral_kind': 'typing',
        'payload': {'is_typing': false, 'display_name': 'Alice'},
      });
      expect(store.typingIndicatorsForRoom('dm_alice'), isEmpty);

      // Safe link extraction filters javascript:, data:, file: and keeps https://
      final extracted = extractSafeExternalLinks(
        '查看 https://openim.dev/docs 和 [恶意](javascript:alert(1)) 以及 data:text/html,hi file:///etc/passwd ![外链图](https://img.example.com/a.png)',
      );
      expect(extracted.map((e) => e.url), ['https://openim.dev/docs']);

      // CSV & Markdown export formatting
      const app = AppSpec(appId: 'team-tasks', name: '群待办清单');
      const entities = [
        AppEntity(
          entityId: 'e1',
          appId: 'team-tasks',
          title: '修补 "引号", 逗号 | 管道',
          status: '进行中',
          creatorId: 'u_me',
          creatorName: '我',
          meta: '今天',
          sourceSeq: 5,
        ),
      ];
      final csv = formatAppEntitiesCsv(app, entities);
      expect(csv, contains('ID,标题,状态,创建人,备注,版本,来源消息序号'));
      expect(csv, contains('"修补 ""引号"", 逗号 | 管道"'));

      final md = formatAppEntitiesMarkdown(app, entities);
      expect(md, contains('# 群待办清单 (v1)'));
      expect(md, contains(r'修补 "引号", 逗号 \| 管道'));
    });

    test('VoiceRecordResult surfaces explicit error on stub stop()', () async {
      final recorder = createVoiceRecorderController();
      expect(recorder.isSupported, isFalse);
      final startErr = await recorder.start();
      expect(startErr, isNotNull);
      final res = await recorder.stop();
      expect(res.file, isNull);
      expect(res.error, isNotNull);
      expect(res.error, isNotEmpty);

      final okRes = VoiceRecordResult(
        file: PickedMediaFile(
          bytes: Uint8List.fromList([1, 2, 3, 4]),
          filename: 'voice_test.webm',
          contentType: 'audio/webm',
          durationMs: 1200,
        ),
      );
      expect(okRes.file?.filename, 'voice_test.webm');
      expect(okRes.error, isNull);
    });

    test(
        'WS system.notice triggers room metadata resync for live announcement & member updates',
        () async {
      var syncCalls = 0;
      final mockHttp = MockClient((req) async {
        if (req.url.path == '/v1/rooms/r_gov_live/sync') {
          syncCalls += 1;
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'r_gov_live',
                  'name': '联机测试群',
                  'owner_id': 'u_alice',
                  'announcement': '最新实时群公告',
                  'members': [
                    {
                      'id': 'u_alice',
                      'name': 'Alice',
                      'kind': 'human',
                      'role': 'owner',
                      'is_admin': true,
                    },
                    {
                      'id': 'u_bob',
                      'name': 'Bob',
                      'kind': 'human',
                      'role': 'member',
                      'is_admin': false,
                    },
                  ],
                  'apps': <String, dynamic>{},
                  'app_entities': <String, dynamic>{},
                  'last_seq': 2,
                  'last_visible_seq': 0,
                },
                'events': <dynamic>[],
                'has_more': false,
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        return http.Response('{}', 200);
      });

      final store = AppStore(
        apiClient: OpenImApiClient(
          baseUrl: 'http://127.0.0.1:8090',
          bearerToken: 'tok_bob',
          httpClient: mockHttp,
        ),
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      )..actorId = 'u_bob';
      store.rooms['r_gov_live'] = const RoomState(
        roomId: 'r_gov_live',
        type: RoomType.group,
        name: '联机测试群',
        avatarText: '联',
        avatarClass: 'blue',
        ownerId: 'u_alice',
        adminIds: ['u_alice'],
        members: ['u_alice', 'u_bob', 'u_charlie'],
        announcement: '',
      );

      store.handleWsFrame({
        'seq': 2,
        'room_id': 'r_gov_live',
        'kind': 'system.notice',
        'actor_id': 'system',
        'actor_name': '系统',
        'actor_kind': 'system',
        'payload': {
          'text': 'Alice 更新了群公告：最新实时群公告',
          'announcement': '最新实时群公告',
        },
        'created_at_ms': 1700000000000,
      });
      await Future<void>.delayed(Duration.zero);
      await Future<void>.delayed(Duration.zero);

      expect(syncCalls, greaterThanOrEqualTo(1));
      expect(store.rooms['r_gov_live']!.announcement, '最新实时群公告');
      expect(store.rooms['r_gov_live']!.members, ['u_alice', 'u_bob']);
    });
  });

  group('Invite link parsing & one-click browser-bound registration', () {
    test('extractInviteCode & buildRoomInviteLink support raw codes and URLs', () {
      expect(AppStore.extractInviteCode('  H5I2W7C6AI '), 'H5I2W7C6AI');
      expect(
        AppStore.extractInviteCode('https://im.example.com/?join=H5I2W7C6AI'),
        'H5I2W7C6AI',
      );
      expect(
        AppStore.extractInviteCode('https://im.example.com/?foo=1&join=ABC123#top'),
        'ABC123',
      );
      expect(AppStore.extractInviteCode('/?join=REL999'), 'REL999');

      final store = AppStore(
        apiClient: OpenImApiClient(baseUrl: 'https://im.example.com'),
        currentUserId: 'u_me',
      );
      expect(
        store.buildRoomInviteLink('H5I2W7C6AI'),
        'https://im.example.com/?join=H5I2W7C6AI',
      );
      expect(store.buildRoomInviteLink(''), '');
    });

    test('quickRegisterBrowserAccount registers, binds session & auto-joins pending invite', () async {
      String? registeredUsername;
      String? registeredPasscode;
      String? joinedInviteCode;

      final mockHttp = MockClient((request) async {
        if (request.url.path == '/v1/auth/register') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          registeredUsername = body['username'] as String?;
          registeredPasscode = body['password'] as String?;
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'token': 'tok_quick_1',
                'refresh_token': 'rt_quick_1',
                'expires_at': 1893456000,
                'user': {
                  'id': 'u_quick_1',
                  'username': registeredUsername,
                  'display_name': body['display_name'],
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/rooms/join-by-code') {
          final body = jsonDecode(request.body) as Map<String, dynamic>;
          joinedInviteCode = body['invite_code'] as String?;
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'room_joined',
                  'name': '邀请群',
                },
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/rooms/room_joined/sync') {
          return http.Response.bytes(
            utf8.encode(
              jsonEncode({
                'room': {
                  'room_id': 'room_joined',
                  'name': '邀请群',
                  'members': [
                    {'id': 'u_quick_1', 'name': 'Quick', 'kind': 'human'},
                  ],
                },
                'events': [],
                'has_more': false,
              }),
            ),
            200,
            headers: {'content-type': 'application/json; charset=utf-8'},
          );
        }
        if (request.url.path == '/v1/users') {
          return http.Response(jsonEncode({'users': []}), 200);
        }
        if (request.url.path == '/v1/bots') {
          return http.Response(jsonEncode({'bots': []}), 200);
        }
        if (request.url.path == '/v1/me/delegation') {
          return http.Response(jsonEncode({'delegations': []}), 200);
        }
        if (request.url.path == '/v1/me/sync') {
          return http.Response(
            jsonEncode({'entries': [], 'next_pts': 0, 'has_more': false}),
            200,
          );
        }
        if (request.url.path == '/v1/rooms') {
          return http.Response(jsonEncode({'rooms': []}), 200);
        }
        return http.Response('{}', 200);
      });

      final storage = createSessionStorage();
      final store = AppStore(
        apiClient: OpenImApiClient(
          baseUrl: 'https://im.example.com',
          httpClient: mockHttp,
        ),
        sessionStorage: storage,
        liveSyncEnabled: true,
        currentUserId: 'u_me',
      );
      store.setPendingRoomInviteCode('https://im.example.com/?join=H5I2W7C6AI');

      final ok = await store.quickRegisterBrowserAccount();
      expect(ok, isTrue);
      expect(store.isAuthenticated, isTrue);
      expect(registeredUsername, matches(RegExp(r'^u_[a-z0-9]{8}$')));
      expect(registeredPasscode, isNotNull);
      expect(registeredPasscode!.length, greaterThanOrEqualTo(12));
      expect(store.pendingQuickCredentials?.username, registeredUsername);
      expect(store.pendingQuickCredentials?.passcode, registeredPasscode);
      expect(storage.load()?.token, 'tok_quick_1');
      expect(storage.load()?.refreshToken, 'rt_quick_1');
      expect(joinedInviteCode, 'H5I2W7C6AI');
      expect(store.pendingRoomInviteCode, isNull);
      expect(store.activeRoomId, 'room_joined');

      store.dismissQuickCredentials();
      expect(store.pendingQuickCredentials, isNull);
      store.dispose();
    });

    test('copyWithToast only shows success toast when clipboard reports true', () async {
      final store = AppStore();
      addTearDown(() {
        debugClipboardCopyOverride = null;
        store.dispose();
      });

      debugClipboardCopyOverride = (_) async => false;
      final okFail = await store.copyWithToast('abc', '已复制');
      expect(okFail, isFalse);
      expect(store.toast?.isWarn, isTrue);
      expect(store.toast?.text, contains('Ctrl+C'));

      debugClipboardCopyOverride = (_) async => true;
      final okPass = await store.copyWithToast('abc', '已复制');
      expect(okPass, isTrue);
      expect(store.toast?.isWarn, isFalse);
      expect(store.toast?.text, '已复制');
    });
  });
}
