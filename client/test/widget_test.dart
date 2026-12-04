import 'dart:convert';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:open_im_client/main.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/services/open_im_client.dart';
import 'package:open_im_client/services/playable_html_sanitizer.dart';
import 'package:open_im_client/state/app_store.dart';
import 'package:open_im_client/ui/apps/external_web_embed.dart';
import 'package:open_im_client/ui/apps/room_apps_drawer.dart';
import 'package:open_im_client/ui/chat/chat_stream_view.dart';
import 'package:open_im_client/ui/widgets/avatar_badge.dart';
import 'package:open_im_client/ui/widgets/http_safe_selection_area.dart';

import 'test_fixtures.dart';

void main() {
  String? lastCopiedText;

  setUp(() {
    lastCopiedText = null;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(SystemChannels.platform, (call) async {
      switch (call.method) {
        case 'Clipboard.setData':
          final args = call.arguments as Map<dynamic, dynamic>?;
          lastCopiedText = args?['text'] as String?;
          return null;
        case 'Clipboard.getData':
          return <String, dynamic>{'text': lastCopiedText ?? ''};
        case 'Clipboard.hasStrings':
          return <String, dynamic>{
            'value': lastCopiedText != null && lastCopiedText!.isNotEmpty,
          };
      }
      return null;
    });
  });

  tearDown(() {
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
        .setMockMethodCallHandler(SystemChannels.platform, null);
  });

  Future<void> pumpAtSize(
    WidgetTester tester,
    AppStore store,
    Size size,
  ) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1.0;
    addTearDown(() {
      store.dispose();
      tester.view.resetPhysicalSize();
      tester.view.resetDevicePixelRatio();
    });
    await tester.pumpWidget(OpenImApp(store: store));
    await tester.pumpAndSettle();
  }

  testWidgets('Desktop 1280x800 renders rail, sidebar, and WeChat-clean bubbles',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Sidebar filter pills and seeded conversations
    expect(find.text('全部'), findsOneWidget);
    expect(find.text('未读'), findsOneWidget);
    expect(find.text('我的 Bot'), findsOneWidget);
    expect(find.text('Alice'), findsWidgets);
    expect(find.text('产品研发小群'), findsOneWidget);
    expect(find.text('周末闲置与露营群'), findsOneWidget);

    // Zero read-receipt checkmarks anywhere in the chat stream
    expect(find.byIcon(Icons.done), findsNothing);
    expect(find.byIcon(Icons.done_all), findsNothing);
    expect(find.byIcon(Icons.check), findsNothing);

    // Non-disableable external delegation badge outside bubble
    expect(find.text('由「我的 Mac 助手」代回'), findsOneWidget);

    // 5-minute time divider rule: 10:09 shows once, 10:10 does NOT repeat, 10:12 only in sidebar
    expect(find.text('10:09'), findsOneWidget);
    expect(find.text('10:10'), findsNothing);
    expect(find.text('10:12'), findsOneWidget);

    // Zero pseudo-AI "+ 建应用" button in header
    expect(find.text('+ 建应用'), findsNothing);
  });

  testWidgets(
      'Mobile 390x844 hides bottom nav inside conversation, opens Action Sheet & filters external_web from collect picker',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_weekend');
    await pumpAtSize(tester, store, const Size(390, 844));

    // Bottom 2-tab bar is hidden while inside a conversation
    expect(find.text('助手与托管'), findsNothing);
    // Mobile header folds 3 apps into single `应用 3` pill
    expect(find.text('应用'), findsOneWidget);
    expect(find.text('3'), findsOneWidget);

    // Tap exact message bubble -> opens Action Sheet with 引用回复 / 点个赞 / 收录到群应用
    await tester.tap(find.text('出九五新 HHKB 双模静音版 1350元 箱说全顺丰包邮，想要的群里说一声'));
    await tester.pumpAndSettle();
    expect(find.text('引用回复'), findsOneWidget);
    expect(find.text('点个赞'), findsOneWidget);
    expect(find.text('收录到群应用'), findsOneWidget);

    // Tap 收录到群应用 -> manual-collect picker strictly excludes external_web (露营营地地图)
    await tester.tap(find.text('收录到群应用'));
    await tester.pumpAndSettle();
    expect(find.text('收录到哪个群应用？'), findsOneWidget);
    expect(find.text('闲置清单'), findsOneWidget);
    expect(find.text('露营 AA 记账'), findsOneWidget);
    expect(find.text('露营营地地图'), findsNothing);

    // Close picker and tap back button -> bottom 2-tab nav reappears
    await tester.tap(find.byType(IconButton).last);
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('返回会话列表'));
    await tester.pumpAndSettle();
    expect(find.text('助手与托管'), findsOneWidget);
  });

  testWidgets(
      'Zero-exfil Markdown image rendering blocks NetworkImage and displays safe chip',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    await store.sendMessage(
      '看下这张外链图 ![架构图](https://cdn.example.com/pixel-check.png)',
    );
    await tester.pumpAndSettle();

    // Confirm zero Image / NetworkImage widgets exist in tree
    expect(find.byType(Image), findsNothing);
    expect(find.text('外部图片已拦截自动加载 (cdn.example.com)'), findsOneWidget);

    // Tapping chip reveals full URL safely in toast
    await tester.tap(find.text('外部图片已拦截自动加载 (cdn.example.com)'));
    await tester.pumpAndSettle();
    expect(
      find.text('已拦截外部图片自动加载，完整地址：https://cdn.example.com/pixel-check.png'),
      findsOneWidget,
    );
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Streaming bubble shows stop button and transitions to stopped state',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('dm_mac_assistant');
    await pumpAtSize(tester, store, const Size(1280, 800));

    store.handleWsFrame({
      'plane': 'ephemeral',
      'ephemeral_kind': 'stream',
      'room_id': 'dm_mac_assistant',
      'actor_id': 'mac-assistant',
      'stream_id': 'str_demo',
      'payload': {'text': '正在读取日志...'},
    });
    await tester.pumpAndSettle();

    expect(find.text('实时生成中'), findsOneWidget);
    expect(find.text('停止'), findsOneWidget);

    await tester.tap(find.text('停止'));
    await tester.pumpAndSettle();

    expect(find.text('实时生成中'), findsNothing);
    expect(find.text('已停止生成'), findsOneWidget);
  });

  testWidgets(
      'Multi-app header, top-tab drawer switching, external_web trust banner & declarative undo',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_weekend');
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Desktop >= 3 apps shows first 2 pills + 全部 3
    expect(find.text('闲置清单'), findsOneWidget);
    expect(find.text('露营 AA 记账'), findsOneWidget);
    expect(find.text('全部'), findsNWidgets(2)); // 1 sidebar tab + 1 header pill

    // Open drawer via header pill
    await tester.tap(find.text('闲置清单'));
    await tester.pumpAndSettle();

    // Top-level Multi-App Tab Strip shows all 3 apps including external_web
    expect(find.text('露营营地地图'), findsOneWidget);
    expect(find.text('外部'), findsOneWidget);

    // Switch to external_web tab (ensureVisible handles horizontal tab scrolling)
    await tester.ensureVisible(find.text('露营营地地图'));
    await tester.tap(find.text('露营营地地图'));
    await tester.pumpAndSettle();
    expect(find.textContaining('外部托管 · camp.example.com'), findsOneWidget);
    expect(find.text('隔离沙箱容器运行中'), findsOneWidget);

    // Switch to 露营 AA 记账, add entry & test 1-click Undo
    await tester.ensureVisible(find.text('露营 AA 记账').last);
    await tester.tap(find.text('露营 AA 记账').last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('+ 记一条'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.widgetWithText(TextField, '输入内容标题...'),
      '买矿泉水 30 元',
    );
    await tester.tap(find.text('保存'));
    await tester.pumpAndSettle();
    expect(find.text('买矿泉水 30 元'), findsOneWidget);

    await tester.tap(
      find.descendant(
        of: find.byType(RoomAppsDrawer),
        matching: find.text('撤销'),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('买矿泉水 30 元'), findsNothing);
    expect(find.textContaining('烧烤食材与炭火采购'), findsOneWidget);

    // Verify v2 state and 1-click rollback in declarative drawer
    final weekendRoom = store.rooms['room_weekend']!;
    final campApp = weekendRoom.apps['camp-split']!;
    store.rooms['room_weekend'] = weekendRoom.copyWith(
      apps: {
        ...weekendRoom.apps,
        'camp-split': campApp.copyWith(
          version: 2,
          extraFields: const ['截止时间'],
        ),
      },
      versionHistory: {
        ...weekendRoom.versionHistory,
        'camp-split': [
          AppSpecSnapshot(
            version: 1,
            extraFields: List<String>.from(campApp.extraFields),
          ),
        ],
      },
    );
    store.openAppDrawer('camp-split');
    await tester.pumpAndSettle();
    expect(find.text('v2'), findsOneWidget);
    expect(find.text('回滚上版'), findsOneWidget);
    await tester.tap(find.text('回滚上版'));
    await tester.pumpAndSettle();
    expect(find.text('v1'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('A2UI Owner-Gate enforces expired state and owner-only access',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    // Inject an expired Owner-Gate card
    final room = store.rooms['room_team_dev']!;
    store.rooms['room_team_dev'] = room.copyWith(
      messages: [
        ...room.messages,
        RoomMessage(
          seq: 99,
          actorId: 'system',
          name: '隐私安全确认',
          kind: MessageKind.a2ui,
          timeLabel: '10:30',
          text: '',
          card: A2uiCardData(
            gate: true,
            tag: '需要机主点一下',
            cost: '已超时',
            title: '过期测试卡片',
            desc: '超时后不可批准',
            options: const ['允许这一次', '拒绝'],
            ownerId: 'u_me',
            expiresAtMs: DateTime.now().millisecondsSinceEpoch - 60000,
          ),
        ),
      ],
    );

    await pumpAtSize(tester, store, const Size(1280, 800));
    expect(find.text('该确认请求已超时失效'), findsOneWidget);
    final expiredBtn = tester.widget<ElevatedButton>(
      find.widgetWithText(ElevatedButton, '已过期'),
    );
    expect(expiredBtn.onPressed, isNull);

    // Switch to non-owner Alice -> active Owner-Gate card buttons disabled
    store.switchActor('u_alice');
    await tester.pumpAndSettle();
    expect(find.text('等待 我 确认'), findsWidgets);
  });

  testWidgets(
      'Assistant center cascading switches & non-admin read-only group settings',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Navigate to Assistant & Delegation center
    await tester.tap(find.byTooltip('助手与托管'));
    await tester.pumpAndSettle();
    expect(find.text('我的 Bot'), findsWidgets);

    // Create Bot -> key modal opens -> test reveal & 2-step key rotate
    await tester.tap(find.text('+ 创建新 Bot'));
    await tester.pumpAndSettle();
    await tester.enterText(
      find.widgetWithText(TextField, 'Bot 名称，例如：家庭 NAS 管家'),
      '家庭巡检 Bot',
    );
    await tester.tap(find.text('创建并生成密钥'));
    await tester.pumpAndSettle();
    expect(find.text('家庭巡检 Bot · 专属密钥'), findsOneWidget);
    await tester.tap(find.text('重置密钥'));
    await tester.pumpAndSettle();
    expect(find.text('确认重置？'), findsOneWidget);
    await tester.tap(find.text('确认重置？'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('关闭'));
    await tester.pumpAndSettle();

    // Switch to 账号托管
    await tester.tap(find.text('账号托管'));
    await tester.pumpAndSettle();
    expect(find.text('不可关闭的信任与安全红线'), findsOneWidget);

    // Turning off 读取消息 cascades off 草稿建议 & 白名单代回
    expect(store.currentDelegation.draftReply, isTrue);
    store.toggleDelegationField('readMessages');
    await tester.pumpAndSettle();
    expect(store.currentDelegation.draftReply, isFalse);
    expect(store.currentDelegation.replyAllowlist, isFalse);

    // Switch to non-admin Alice & open Group Settings -> read-only banner visible
    store.switchActor('u_alice');
    store.switchRailTab(RailTab.chats);
    store.selectRoom('room_team_dev');
    store.openGroupSettingsDrawer();
    await tester.pumpAndSettle();
    expect(
      find.textContaining('当前为普通成员视角'),
      findsOneWidget,
    );
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('Account popover, friend DM tab, emoji picker & media cards work cleanly',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Open account popover by tapping bottom-left user avatar
    await tester.tap(find.byTooltip('当前账号'));
    await tester.pumpAndSettle();
    expect(find.text('管理我的 Bot 与账号托管'), findsOneWidget);

    // Dismiss popover via 管理 button or backdrop
    await tester.tapAt(const Offset(500, 100));
    await tester.pumpAndSettle();

    // Open + dialog and switch to 好友私聊 tab -> start DM with Bob
    await tester.tap(find.byTooltip('发起新群聊'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('好友私聊'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Bob').last);
    await tester.pumpAndSettle();
    expect(store.activeRoom?.type, RoomType.dmHuman);

    // Emoji picker inserts emoji & attach menu shows real media upload options + mic button
    await tester.tap(find.byTooltip('插入表情'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('🎉'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('录制语音消息'), findsOneWidget);
    await tester.tap(find.byTooltip('发送附件'));
    await tester.pumpAndSettle();
    expect(find.text('发送图片'), findsOneWidget);
    expect(find.text('发送视频'), findsOneWidget);
    expect(find.text('发送文件'), findsOneWidget);
    expect(find.text('录制语音'), findsOneWidget);
    expect(find.text('上传语音'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase C: image Lightbox, video player, PDF download, voice bubble & upload retry banner',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    // 1x1 valid PNG bytes for Lightbox rendering
    final pngBytes = base64Decode(
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
    );
    await store.uploadAndSendFile(
      pngBytes,
      filename: 'camp_photo.png',
      contentType: 'image/png',
    );
    await tester.pumpAndSettle();

    expect(find.text('camp_photo.png · 70 B'), findsOneWidget);
    expect(find.byType(Image), findsOneWidget);

    // Tap image -> opens full-screen Lightbox with InteractiveViewer & 保存原图
    await tester.tap(find.byType(Image).first);
    await tester.pumpAndSettle();
    expect(find.byType(InteractiveViewer), findsOneWidget);
    expect(find.text('保存原图'), findsOneWidget);
    expect(find.byTooltip('关闭预览'), findsOneWidget);
    await tester.tap(find.byTooltip('关闭预览'));
    await tester.pumpAndSettle();
    expect(find.byType(InteractiveViewer), findsNothing);

    // Video attachment renders clean WeChat preview card -> opens full-screen Video Lightbox
    await store.uploadAndSendFile(
      Uint8List.fromList([0, 0, 0, 24, 102, 116, 121, 112]),
      filename: 'camp_walkthrough.mp4',
      contentType: 'video/mp4',
    );
    await tester.pumpAndSettle();
    expect(find.byTooltip('点击播放视频'), findsOneWidget);
    expect(find.text('Range 校验'), findsNothing);
    await tester.tap(find.byTooltip('点击播放视频'));
    await tester.pumpAndSettle();
    expect(find.text('视频播放器'), findsOneWidget);
    expect(find.text('保存视频'), findsOneWidget);
    await tester.tap(find.byTooltip('关闭预览'));
    await tester.pumpAndSettle();
    expect(find.text('保存视频'), findsNothing);

    // PDF attachment renders download button & triggers download toast
    await store.uploadAndSendFile(
      Uint8List.fromList('%PDF-1.4\n%%EOF\n'.codeUnits),
      filename: 'weekend_plan.pdf',
      contentType: 'application/pdf',
    );
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.text('weekend_plan.pdf'),
      200,
      scrollable: find.descendant(
        of: find.byType(ListView).last,
        matching: find.byType(Scrollable),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('weekend_plan.pdf'), findsOneWidget);
    expect(find.text('PDF'), findsWidgets);
    await tester.tap(find.text('下载').last);
    await tester.pumpAndSettle();
    expect(find.text('已准备文件 weekend_plan.pdf'), findsOneWidget);

    // Voice attachment renders clean WeChat voice bubble (5") & toggles playback
    await store.uploadAndSendFile(
      Uint8List.fromList([1, 2, 3, 4, 5]),
      filename: 'voice_note.webm',
      contentType: 'audio/webm',
      durationMs: 5000,
    );
    await tester.pumpAndSettle();
    await tester.scrollUntilVisible(
      find.text('5"'),
      200,
      scrollable: find.descendant(
        of: find.byType(ListView).last,
        matching: find.byType(Scrollable),
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('5"'), findsOneWidget);
    expect(find.text('语音消息 · 5"'), findsNothing);
    expect(find.text('语音播放就绪'), findsNothing);
    await tester.tap(find.byTooltip('点击播放语音'));
    await tester.pump();
    expect(find.byTooltip('点击暂停语音'), findsOneWidget);
    await tester.tap(find.byTooltip('点击暂停语音'));
    await tester.pump();
    expect(find.byTooltip('点击播放语音'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('Phase C: upload failure shows retry/dismiss banner in composer',
      (WidgetTester tester) async {
    var uploadCalls = 0;
    final mockHttp = MockClient((req) async {
      if (req.url.path == '/v1/rooms/r_up/artifacts' && req.method == 'POST') {
        uploadCalls += 1;
        if (uploadCalls == 1) {
          return http.Response(jsonEncode({'error': 'server busy'}), 500);
        }
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'artifact_id': 'art_retry_1',
              'room_id': 'r_up',
              'filename': 'notes.pdf',
              'content_type': 'application/pdf',
              'size': 8,
              'url': '/v1/rooms/r_up/artifacts/art_retry_1',
            }),
          ),
          201,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (req.url.path == '/v1/rooms/r_up/events' && req.method == 'POST') {
        final body = jsonDecode(req.body) as Map<String, dynamic>;
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'events': [
                {
                  'seq': 10,
                  'kind': 'chat.message',
                  'client_msg_id': body['client_msg_id'],
                  'actor_id': 'u_me',
                  'actor_name': '我',
                  'actor_kind': 'human',
                  'created_at_ms': 1700000000000,
                  'payload': body['payload'] ?? {'text': ''},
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
        bearerToken: 'tok_test',
        httpClient: mockHttp,
      ),
      liveSyncEnabled: true,
      currentUserId: 'u_me',
    );
    store.isAuthenticated = true;
    store.rooms['r_up'] = const RoomState(
      roomId: 'r_up',
      type: RoomType.group,
      name: 'Upload Room',
      avatarText: 'U',
      avatarClass: 'blue',
      ownerId: 'u_me',
    );
    store.selectRoom('r_up');

    await pumpAtSize(tester, store, const Size(1280, 800));

    await store.uploadAndSendFile(
      Uint8List.fromList([1, 2, 3, 4, 5, 6, 7, 8]),
      filename: 'notes.pdf',
      contentType: 'application/pdf',
    );
    await tester.pumpAndSettle();

    expect(find.text('上传失败：notes.pdf'), findsOneWidget);
    expect(find.text('重试上传'), findsOneWidget);

    await tester.tap(find.text('重试上传'));
    await tester.pumpAndSettle();

    expect(uploadCalls, 2);
    expect(find.text('上传失败：notes.pdf'), findsNothing);
    expect(find.text('notes.pdf'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('Draft bar edit/dismiss/send and via_agent_id badge render cleanly',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    store.handleWsFrame({
      'plane': 'ephemeral',
      'ephemeral_kind': 'draft',
      'room_id': 'room_team_dev',
      'actor_id': 'u_me',
      'payload': {'text': '好的，明早九点同步进度', 'agent_name': 'codex-helper'},
    });
    await tester.pumpAndSettle();

    expect(find.text('助手起草回复：「好的，明早九点同步进度」'), findsOneWidget);

    // Edit inserts into composer and dismisses draft bar
    await tester.tap(find.text('编辑'));
    await tester.pumpAndSettle();
    expect(find.text('助手起草回复：「好的，明早九点同步进度」'), findsNothing);
    expect(find.text('好的，明早九点同步进度'), findsOneWidget);

    // Re-inject and test dismiss ('忽略')
    store.handleWsFrame({
      'plane': 'ephemeral',
      'ephemeral_kind': 'draft',
      'room_id': 'room_team_dev',
      'actor_id': 'u_me',
      'payload': {'text': '第二条草稿建议', 'agent_name': 'codex-helper'},
    });
    await tester.pumpAndSettle();
    await tester.tap(find.text('忽略'));
    await tester.pumpAndSettle();
    expect(find.text('助手起草回复：「第二条草稿建议」'), findsNothing);

    // Re-inject and test one-click send ('一键发送') + WS via_agent_id message
    store.handleWsFrame({
      'plane': 'ephemeral',
      'ephemeral_kind': 'draft',
      'room_id': 'room_team_dev',
      'actor_id': 'u_me',
      'payload': {'text': '第三条草稿直接发送', 'agent_name': 'codex-helper'},
    });
    await tester.pumpAndSettle();
    await tester.tap(find.text('一键发送'));
    await tester.pumpAndSettle();
    expect(find.text('第三条草稿直接发送'), findsWidgets);
    expect(find.text('助手起草回复：「第三条草稿直接发送」'), findsNothing);

    store.handleWsFrame({
      'seq': 999,
      'room_id': 'room_team_dev',
      'kind': 'chat.message',
      'actor_id': 'u_alice',
      'actor_name': 'Alice',
      'actor_kind': 'human',
      'via_agent_id': 'Alice 桌面助手',
      'created_at_ms': 1700000005000,
      'payload': {'text': 'WS 托管代回验证'},
    });
    await tester.pumpAndSettle();
    expect(find.text('由「Alice 桌面助手」代回'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('ExternalWebEmbed renders valid sandboxed view and blocks unsafe schemes',
      (WidgetTester tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: Column(
            children: [
              ExternalWebEmbed(
                url: 'https://camp.example.com/map',
                originLabel: 'camp.example.com',
                webContextToken: 'wctx_123.sig',
                height: 140,
              ),
              ExternalWebEmbed(
                url: 'javascript:alert(1)',
                originLabel: 'evil.example',
                height: 140,
              ),
              ExternalWebEmbed(
                url: 'http://127.0.0.1:8093/camp_map.html',
                originLabel: '127.0.0.1',
                allowLanHttp: false,
                height: 140,
              ),
            ],
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    expect(find.textContaining('沙箱预览：camp.example.com'), findsOneWidget);
    expect(find.textContaining('安全拦截'), findsOneWidget);
    expect(find.textContaining('allow_lan_http'), findsOneWidget);
  });

  testWidgets('Bot cards expose one-click connect guide Markdown and connectivity diagnostic',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    await tester.tap(find.byTooltip('助手与托管'));
    await tester.pumpAndSettle();

    expect(find.text('刷新连通状态'), findsOneWidget);
    expect(find.text('接入指南'), findsWidgets);
    expect(find.text('连通诊断'), findsWidgets);

    final firstBot = store.myBots.first;
    final guide = store.buildBotConnectGuide(firstBot);
    expect(guide, contains('# AgenticIM Bot 接入指南（${firstBot.name}）'));
    expect(guide, contains('`${firstBot.botId}`'));
    expect(guide, contains(firstBot.botKey));
    expect(guide, contains('export OPENIM_BOT_KEY="${firstBot.botKey}"'));
    expect(guide, contains('SetEnvironmentVariable("OPENIM_BOT_KEY"'));
    expect(guide, contains('ws://127.0.0.1:8090/v1/ws?workspace_id=ws_default'));
    expect(
      guide,
      contains(
        'https://github.com/kannon007/agentic-im/releases/latest/download/agentic-im-bridge-macos-arm64.tar.gz',
      ),
    );
    expect(
      guide,
      contains(
        'https://github.com/kannon007/agentic-im/releases/latest/download/agentic-im-bridge-windows-amd64.zip',
      ),
    );
    expect(guide, isNot(contains('git clone')));
    expect(guide, isNot(contains('go build')));
    expect(guide, contains('./agentic-bridge daemon'));
    expect(guide, contains('/v1/rooms/{roomId}/events'));
    expect(guide, contains('/v1/bots/${firstBot.botId}/ack'));
    expect(guide, contains('is_owner == false'));

    final keylessGuide = store.buildBotConnectGuide(firstBot.copyWith(botKey: ''));
    expect(keylessGuide, contains('<YOUR_BOT_KEY>'));

    await tester.tap(find.text('接入指南').first);
    await tester.pumpAndSettle();
    expect(find.text('${firstBot.name} · 接入指南'), findsOneWidget);
    expect(find.text('一键复制给 Agent'), findsOneWidget);
    expect(
      find.textContaining('# AgenticIM Bot 接入指南（${firstBot.name}）'),
      findsOneWidget,
    );

    await tester.tap(find.text('一键复制给 Agent'));
    await tester.pumpAndSettle();
    expect(find.textContaining('已复制接入指南 Markdown'), findsOneWidget);

    await tester.tap(find.byTooltip('关闭'));
    await tester.pumpAndSettle();

    await tester.tap(find.text('连通诊断').first);
    await tester.pumpAndSettle();
    expect(find.textContaining('连通诊断：'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'AuthScreen renders for unauthenticated live store, validates & toggles login/register',
      (WidgetTester tester) async {
    final mockHttp = MockClient((request) async {
      if (request.url.path == '/v1/auth/login') {
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'token': 'tok_ui_1',
              'refresh_token': 'rt_ui_1',
              'expires_at': 1893456000,
              'user': {
                'id': 'u_alice',
                'username': 'alice',
                'display_name': 'Alice Lin',
                'bio': '喜欢纯净聊天',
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
      return http.Response('{}', 200);
    });

    final store = AppStore(
      apiClient: OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        httpClient: mockHttp,
      ),
      liveSyncEnabled: true,
      currentUserId: 'u_me',
    );
    await pumpAtSize(tester, store, const Size(1280, 800));

    // AuthScreen is displayed initially
    expect(find.text('AgenticIM'), findsOneWidget);
    expect(find.text('纯净即时通讯'), findsOneWidget);
    expect(find.text('登录'), findsWidgets);
    expect(find.text('注册'), findsOneWidget);

    // Validation: empty username
    await tester.tap(find.widgetWithText(ElevatedButton, '登录'));
    await tester.pumpAndSettle();
    expect(find.text('请输入用户名'), findsOneWidget);

    // Toggle to 注册 mode & test short password validation + invite code expand
    await tester.tap(find.text('注册'));
    await tester.pumpAndSettle();
    expect(find.text('显示昵称（可选）'), findsOneWidget);
    expect(find.text('创建账号并登录'), findsOneWidget);

    await tester.tap(find.text('+ 填写邀请码（可选）'));
    await tester.pumpAndSettle();
    expect(find.text('邀请码（可选）'), findsOneWidget);

    await tester.enterText(find.byType(TextField).at(0), 'alice');
    await tester.enterText(find.byType(TextField).at(2), '123');
    await tester.tap(find.widgetWithText(ElevatedButton, '创建账号并登录'));
    await tester.pumpAndSettle();
    expect(find.text('密码长度至少为 6 位'), findsOneWidget);

    // Switch back to 登录 and log in successfully
    await tester.tap(find.text('登录').first);
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).at(0), 'alice');
    await tester.enterText(find.byType(TextField).at(1), 'secret123');
    await tester.tap(find.widgetWithText(ElevatedButton, '登录'));
    await tester.pumpAndSettle();

    expect(store.isAuthenticated, isTrue);
    expect(find.text('全部'), findsOneWidget);
    expect(find.text('创建账号并登录'), findsNothing);
  });

  testWidgets(
      '_AccountPopover displays @username & bio, edits profile, and logs out back to AuthScreen',
      (WidgetTester tester) async {
    String? patchedDisplayName;
    String? patchedBio;
    var logoutCalled = false;

    final mockHttp = MockClient((request) async {
      if (request.url.path == '/v1/me/profile' && request.method == 'PATCH') {
        final body = jsonDecode(request.body) as Map<String, dynamic>;
        patchedDisplayName = body['display_name'] as String?;
        patchedBio = body['bio'] as String?;
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'user': {
                'id': 'u_alice',
                'username': 'alice',
                'display_name': patchedDisplayName,
                'bio': patchedBio,
                'avatar_url': body['avatar_url'],
              },
            }),
          ),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (request.url.path == '/v1/auth/logout') {
        logoutCalled = true;
        return http.Response('{}', 200);
      }
      return http.Response('{}', 200);
    });

    final store = AppStore(
      apiClient: OpenImApiClient(
        baseUrl: 'http://127.0.0.1:8090',
        bearerToken: 'tok_live',
        refreshToken: 'rt_live',
        httpClient: mockHttp,
      ),
      liveSyncEnabled: true,
      currentUserId: 'u_me',
    );
    store.isAuthenticated = true;
    store.actorId = 'u_alice';
    store.myUsername = 'alice';
    store.myBio = '旧个人简介';
    store.users['u_alice'] = const UserProfile(
      id: 'u_alice',
      name: 'Alice',
      shortName: 'Alice',
      avatarText: 'A',
      avatarClass: 'blue',
      username: 'alice',
      bio: '旧个人简介',
    );

    await pumpAtSize(tester, store, const Size(1280, 800));

    // Open account popover
    await tester.tap(find.byTooltip('当前账号'));
    await tester.pumpAndSettle();

    expect(find.text('@alice'), findsOneWidget);
    expect(find.text('旧个人简介'), findsOneWidget);
    expect(find.text('编辑个人资料'), findsOneWidget);
    expect(find.text('修改密码'), findsOneWidget);
    expect(find.text('退出登录'), findsOneWidget);

    // Open 编辑个人资料 dialog and save
    await tester.tap(find.text('编辑个人资料'));
    await tester.pumpAndSettle();
    expect(find.text('保存资料'), findsOneWidget);

    final dialogFields = find.descendant(
      of: find.byType(Dialog),
      matching: find.byType(TextField),
    );
    await tester.enterText(dialogFields.at(0), 'Alice Updated');
    await tester.enterText(dialogFields.at(1), '新的个人简介');
    await tester.tap(find.text('保存资料'));
    await tester.pumpAndSettle();

    expect(patchedDisplayName, 'Alice Updated');
    expect(patchedBio, '新的个人简介');
    expect(store.currentUser.name, 'Alice Updated');
    expect(store.myBio, '新的个人简介');

    // Re-open account popover and verify updated name/bio & logout
    await tester.tap(find.byTooltip('当前账号'));
    await tester.pumpAndSettle();
    expect(find.text('Alice Updated'), findsOneWidget);
    expect(find.text('新的个人简介'), findsOneWidget);

    await tester.tap(find.text('退出登录'));
    await tester.pumpAndSettle();

    expect(logoutCalled, isTrue);
    expect(store.isAuthenticated, isFalse);
    expect(find.text('纯净即时通讯'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase D: hover does nothing & single right-click opens horizontal pill cleanly',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Measure self bubble width BEFORE hover
    final selfBubble = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.text('去！我已经把装备清单理好了，随时可以出发'),
    );
    final otherBubble = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.text('太好了！你那把折叠椅方便顺路带上不？'),
    );
    expect(selfBubble, findsOneWidget);
    expect(otherBubble, findsOneWidget);
    final bubbleWidthBefore = tester.getSize(selfBubble).width;

    final gesture = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await gesture.addPointer(location: Offset.zero);
    addTearDown(gesture.removePointer);
    await gesture.moveTo(tester.getCenter(selfBubble));
    await tester.pumpAndSettle();

    final menuPill = find.byKey(const ValueKey('desktop_message_menu_pill'));
    Finder menuItem(String label) =>
        find.descendant(of: menuPill, matching: find.text(label));

    // Hover MUST NOT shrink bubble or pop any pill menu
    expect(tester.getSize(selfBubble).width, bubbleWidthBefore);
    expect(menuPill, findsNothing);

    // Single right-click self bubble -> opens horizontal pill immediately
    await tester.tapAt(tester.getCenter(selfBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    expect(menuPill, findsOneWidget);
    expect(menuItem('引用'), findsOneWidget);
    expect(menuItem('复制'), findsOneWidget);
    expect(menuItem('编辑'), findsOneWidget);
    expect(menuItem('撤回'), findsOneWidget);
    expect(menuItem('转发'), findsOneWidget);
    expect(menuItem('多选'), findsOneWidget);

    // Right-click other bubble while first menu is open -> jumps in ONE click
    await tester.tapAt(tester.getCenter(otherBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    expect(menuPill, findsOneWidget);
    expect(menuItem('引用'), findsOneWidget);
    expect(menuItem('编辑'), findsNothing);

    // Left-click empty canvas area outside pill -> dismisses cleanly
    await tester.tapAt(const Offset(500, 120));
    await tester.pumpAndSettle();
    expect(menuPill, findsNothing);

    // Right-click self bubble again & trigger Copy
    await tester.tapAt(tester.getCenter(selfBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    await tester.tap(menuItem('复制'));
    await tester.pumpAndSettle();
    expect(find.text('已复制消息内容'), findsOneWidget);

    // Right-click bubble -> trigger 编辑 -> saves (已编辑)
    await tester.tapAt(tester.getCenter(selfBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    await tester.tap(menuItem('编辑'));
    await tester.pumpAndSettle();
    expect(find.text('编辑消息'), findsOneWidget);
    final editField = find.descendant(
      of: find.byType(Dialog),
      matching: find.byType(TextField),
    );
    await tester.enterText(editField, '去！装备清单已更新');
    await tester.tap(find.text('保存修改'));
    await tester.pumpAndSettle();

    final editedBubble = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.text('去！装备清单已更新'),
    );
    expect(editedBubble, findsOneWidget);
    expect(find.text('(已编辑)'), findsOneWidget);

    // Forward action via single right-click horizontal pill -> opens room picker
    await tester.tapAt(tester.getCenter(editedBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    await tester.tap(menuItem('转发'));
    await tester.pumpAndSettle();
    expect(find.text('转发消息到...'), findsOneWidget);
    await tester.tap(
      find.descendant(
        of: find.byType(Dialog),
        matching: find.text('产品研发小群'),
      ),
    );
    await tester.pumpAndSettle();
    expect(
      store.rooms['room_team_dev']!.messages.last.text,
      '去！装备清单已更新',
    );

    // Multi-select via single right-click horizontal pill
    await tester.tapAt(tester.getCenter(editedBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    await tester.tap(menuItem('多选'));
    await tester.pumpAndSettle();
    expect(find.text('已选 1 条消息'), findsOneWidget);
    expect(find.text('逐条转发'), findsOneWidget);
    expect(find.text('合并转发'), findsOneWidget);
    await tester.tap(find.text('取消'));
    await tester.pumpAndSettle();
    expect(store.multiSelectMode, isFalse);

    // Recall action via single right-click horizontal pill -> centered pill
    await tester.tapAt(tester.getCenter(editedBubble), buttons: kSecondaryMouseButton);
    await tester.pumpAndSettle();
    await tester.tap(menuItem('撤回'));
    await tester.pumpAndSettle();
    expect(editedBubble, findsNothing);
    expect(find.text('我 撤回了一条消息'), findsOneWidget);
    expect(menuPill, findsNothing);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets('Phase D Mobile: tap bubble opens bottom action sheet cleanly at 390x844',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    await pumpAtSize(tester, store, const Size(390, 844));

    final selfBubble = find.text('去！我已经把装备清单理好了，随时可以出发');
    expect(selfBubble, findsOneWidget);
    await tester.tap(selfBubble);
    await tester.pumpAndSettle();

    expect(find.text('引用回复'), findsOneWidget);
    expect(find.text('点个赞'), findsOneWidget);
    expect(find.text('复制'), findsOneWidget);
    expect(find.text('转发'), findsOneWidget);
    expect(find.text('多选'), findsOneWidget);

    await tester.tap(find.text('复制'));
    await tester.pumpAndSettle();
    expect(find.text('已复制消息内容'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase D: lazy history pagination, jump-to-bottom pill, per-room drafts & dual-section search',
      (WidgetTester tester) async {
    final requestedBeforeSeqs = <String?>[];
    final mockHttp = MockClient((req) async {
      if (req.url.path == '/v1/rooms/r_long/sync') {
        final before = req.url.queryParameters['before_seq'];
        requestedBeforeSeqs.add(before);
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'room': {
                'room_id': 'r_long',
                'name': '长历史群',
                'last_seq': 80,
                'last_visible_seq': 80,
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
                for (var i = 1; i <= 5; i++)
                  {
                    'seq': i,
                    'kind': 'chat.message',
                    'actor_id': 'u_alice',
                    'actor_name': 'Alice',
                    'actor_kind': 'human',
                    'created_at_ms': 1700000000000 + i * 1000,
                    'payload': {'text': '早期历史消息 $i'},
                  },
              ],
            }),
          ),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (req.url.path == '/v1/search/messages') {
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'results': [
                {
                  'room_id': 'r_short',
                  'room_name': '短会话',
                  'seq': 2,
                  'actor_id': 'u_alice',
                  'actor_name': 'Alice',
                  'text': '关键词露营账单核对',
                  'kind': 'chat.message',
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
    store.isAuthenticated = true;
    store.users['u_me'] = kTestUsers['u_me']!;
    store.users['u_alice'] = kTestUsers['u_alice']!;
    store.rooms['r_long'] = RoomState(
      roomId: 'r_long',
      type: RoomType.group,
      name: '长历史群',
      avatarText: '长',
      avatarClass: 'blue',
      ownerId: 'u_me',
      members: const ['u_me', 'u_alice'],
      lastSeq: 80,
      lastVisibleSeq: 80,
      readVisibleSeq: 80,
      hasMoreHistory: true,
      oldestSeq: 51,
      messages: [
        for (var i = 51; i <= 80; i++)
          RoomMessage(
            seq: i,
            actorId: i.isEven ? 'u_me' : 'u_alice',
            name: i.isEven ? '我' : 'Alice',
            kind: MessageKind.human,
            timeLabel: '10:${(i % 60).toString().padLeft(2, '0')}',
            text: '第 $i 条消息内容用于滚动高度测试',
          ),
      ],
    );
    store.rooms['r_short'] = const RoomState(
      roomId: 'r_short',
      type: RoomType.group,
      name: '短会话',
      avatarText: '短',
      avatarClass: 'violet',
      ownerId: 'u_me',
      members: ['u_me', 'u_alice'],
      lastSeq: 2,
      lastVisibleSeq: 2,
      readVisibleSeq: 2,
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'u_me',
          name: '我',
          kind: MessageKind.human,
          timeLabel: '09:00',
          text: '开场消息',
        ),
        RoomMessage(
          seq: 2,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          timeLabel: '09:05',
          text: '关键词露营账单核对',
        ),
      ],
    );
    store.selectRoom('r_long');

    await pumpAtSize(tester, store, const Size(1280, 800));

    // Scroll up > 220px -> floating jump-to-bottom pill appears
    final chatList = find.byType(ListView).last;
    await tester.drag(chatList, const Offset(0, 600));
    await tester.pumpAndSettle();
    expect(find.text('回到底部'), findsOneWidget);

    // Incoming message while scrolled up increments newMessagesBelowCount pill
    store.handleWsFrame({
      'seq': 81,
      'room_id': 'r_long',
      'kind': 'chat.message',
      'actor_id': 'u_alice',
      'actor_name': 'Alice',
      'actor_kind': 'human',
      'created_at_ms': 1700000081000,
      'payload': {'text': '最新到达消息 81'},
    });
    await tester.pumpAndSettle();
    expect(find.text('1 条新消息'), findsOneWidget);

    // Clicking pill scrolls back to bottom and clears count
    await tester.tap(find.text('1 条新消息'));
    await tester.pumpAndSettle();
    expect(store.newMessagesBelowCount, 0);
    expect(find.text('1 条新消息'), findsNothing);

    // Scroll to top -> triggers loadOlderMessages automatically & preserves view
    for (var i = 0; i < 6; i++) {
      await tester.drag(chatList, const Offset(0, 800));
      await tester.pumpAndSettle();
    }
    expect(requestedBeforeSeqs, contains('51'));
    expect(store.rooms['r_long']!.messages.any((m) => m.seq == 1), isTrue);

    // Per-room composer draft save & restore + [草稿] sidebar badge
    final composerFinder = find.descendant(
      of: find.byType(Scaffold),
      matching: find.byType(TextField),
    ).last;
    await tester.enterText(composerFinder, '长历史群未发送草稿');
    await tester.pump(const Duration(milliseconds: 250));
    expect(find.text('[草稿]'), findsOneWidget);

    // Switch to 短会话 -> composer clears; switch back -> restores draft
    await tester.tap(find.text('短会话').first);
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(composerFinder).controller?.text, isEmpty);
    await tester.tap(find.text('长历史群').first);
    await tester.pumpAndSettle();
    expect(
      tester.widget<TextField>(composerFinder).controller?.text,
      '长历史群未发送草稿',
    );

    // Dual-section sidebar search (会话匹配 + 聊天记录) & tap hit jumps
    final searchField = find.widgetWithText(TextField, '搜索好友、群聊或聊天记录');
    await tester.enterText(searchField, '露营');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(find.text('会话匹配'), findsOneWidget);
    expect(find.text('聊天记录'), findsOneWidget);
    expect(find.text('关键词露营账单核对'), findsOneWidget);

    await tester.tap(find.text('关键词露营账单核对'));
    await tester.pumpAndSettle();
    expect(store.activeRoomId, 'r_short');
    expect(store.highlightedSeq, 2);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase E TE.1: Contacts modal search, friend request accept/reject, alias & blocklist UI',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.incomingFriendRequests = const [
      FriendRequestEntry(
        requestId: 'req_in_1',
        fromUserId: 'u_carol',
        toUserId: 'u_me',
        fromUsername: 'carol',
        fromDisplayName: 'Carol',
        avatarText: 'C',
        message: '一起讨论产品',
      ),
    ];
    await pumpAtSize(tester, store, const Size(1280, 800));

    await tester.tap(find.byTooltip('发起新群聊'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('好友私聊'));
    await tester.pumpAndSettle();

    // Incoming friend request displays 同意 / 拒绝
    expect(find.text('待处理好友申请 (1)'), findsOneWidget);
    expect(find.text('Carol'), findsOneWidget);
    await tester.tap(find.text('同意'));
    await tester.pumpAndSettle();
    expect(store.friendsList.any((f) => f.userId == 'u_carol'), isTrue);

    // Search users & set alias on Alice
    await tester.enterText(
      find.widgetWithText(TextField, '搜索用户名或 ID 添加好友'),
      'bob',
    );
    await tester.pumpAndSettle();
    expect(find.text('@bob'), findsOneWidget);

    await store.setFriendAlias('u_alice', 'Alice 备注');
    await tester.pumpAndSettle();
    expect(find.text('Alice 备注'), findsWidgets);

    await store.setUserBlocked('u_carol', true);
    await tester.pumpAndSettle();
    expect(find.text('黑名单 (1)'), findsOneWidget);
    await tester.tap(find.text('取消拉黑').last);
    await tester.pumpAndSettle();
    expect(find.text('黑名单 (1)'), findsNothing);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase E TE.2: Group governance drawer, announcement banner, invite code & dissolved state',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Open Group Settings drawer
    await tester.tap(find.byTooltip('群设置与 Bot 权限'));
    await tester.pumpAndSettle();
    expect(find.text('编辑群资料'), findsOneWidget);
    expect(find.text('生成邀请码'), findsOneWidget);
    expect(find.text('+ 拉人入群'), findsOneWidget);

    // Generate invite code
    await tester.tap(find.text('生成邀请码'));
    await tester.pumpAndSettle();
    expect(store.rooms['room_team_dev']!.inviteCode, isNotEmpty);
    expect(find.text('复制'), findsOneWidget);

    // Edit group profile & announcement -> collapsible announcement banner renders
    await tester.tap(find.text('编辑群资料'));
    await tester.pumpAndSettle();
    final fields = find.descendant(
      of: find.byType(Dialog),
      matching: find.byType(TextField),
    );
    await tester.enterText(fields.at(3), '本周五全员代码评审，请提前自测');
    await tester.tap(find.text('保存'));
    await tester.pumpAndSettle();

    expect(find.text('群公告：本周五全员代码评审，请提前自测'), findsOneWidget);
    // Close drawer before interacting with the announcement banner in chat stage
    store.closeDrawer();
    await tester.pumpAndSettle();
    expect(find.text('展开'), findsOneWidget);
    await tester.tap(find.text('展开'));
    await tester.pumpAndSettle();
    expect(find.text('收起'), findsOneWidget);

    // Re-open Group Settings drawer & dissolve group via 2-step confirm -> read-only bar
    store.openGroupSettingsDrawer();
    await tester.pumpAndSettle();
    final dissolveBtn = find.text('解散群聊');
    await tester.scrollUntilVisible(
      dissolveBtn,
      200,
      scrollable: find.descendant(
        of: find.byType(ListView).last,
        matching: find.byType(Scrollable),
      ),
    );
    await tester.tap(dissolveBtn);
    await tester.pumpAndSettle();
    expect(find.text('确认解散？'), findsOneWidget);
    await tester.tap(find.text('确认解散？'));
    await tester.pumpAndSettle();

    expect(find.text('该群聊已解散，仅可查看历史消息'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase E TE.3: Pin/mute, typing indicator, code block copy, safe links & CSV/MD export',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Toggle notification & chime switches in Account popover
    await tester.tap(find.byTooltip('当前账号'));
    await tester.pumpAndSettle();
    expect(find.text('桌面通知'), findsOneWidget);
    expect(find.text('提示音'), findsOneWidget);
    await tester.tapAt(const Offset(500, 100));
    await tester.pumpAndSettle();

    // Pin & mute room_team_dev -> moves to top of visibleRooms
    await store.toggleRoomPinned('room_team_dev');
    await store.toggleRoomMuted('room_team_dev');
    await tester.pumpAndSettle();
    expect(store.visibleRooms.first.roomId, 'room_team_dev');

    // Typing indicator renders cleanly
    store.handleWsFrame({
      'plane': 'ephemeral',
      'room_id': 'room_team_dev',
      'actor_id': 'u_alice',
      'ephemeral_kind': 'typing',
      'payload': {'is_typing': true, 'display_name': 'Alice'},
    });
    await tester.pumpAndSettle();
    expect(find.text('Alice 正在输入…'), findsOneWidget);

    // Code block copy & safe link preview chip (unsafe javascript: blocked)
    await store.sendMessage(
      '查看文档 https://openim.dev/guide 和 [危险](javascript:alert(1))\n```dart\nprint("hello open-im");\n```',
    );
    await tester.pumpAndSettle();
    expect(find.text('复制代码'), findsOneWidget);
    expect(find.text('openim.dev'), findsOneWidget);
    expect(find.text('https://openim.dev/guide'), findsOneWidget);
    expect(find.text('javascript:alert(1)'), findsNothing);

    await tester.tap(find.text('复制代码'));
    await tester.pumpAndSettle();
    expect(find.text('已复制代码到剪贴板'), findsOneWidget);

    // Open declarative app drawer -> 导出 CSV & 导出 Markdown buttons work
    await tester.tap(find.text('群待办清单'));
    await tester.pumpAndSettle();
    expect(find.text('导出 CSV'), findsOneWidget);
    expect(find.text('导出 Markdown'), findsOneWidget);

    await tester.tap(find.text('导出 CSV'));
    await tester.pumpAndSettle();
    expect(find.textContaining('已导出 群待办清单 CSV'), findsOneWidget);

    await tester.tap(find.text('导出 Markdown'));
    await tester.pumpAndSettle();
    expect(find.textContaining('已导出 群待办清单 Markdown'), findsOneWidget);

    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase G PG.1: Generic HTML upload, card render, sandbox theater & reload across desktop and mobile',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    final htmlBytes = Uint8List.fromList(
      utf8.encode(
        '<!doctype html><html><head><title>互动数据看板</title></head>'
        '<body><h1>Ready</h1></body></html>',
      ),
    );
    await store.uploadAndSendFile(
      htmlBytes,
      filename: 'dashboard.html',
      contentType: 'text/html',
    );
    await tester.pumpAndSettle();

    await tester.drag(find.byType(ListView).last, const Offset(0, -350));
    await tester.pumpAndSettle();

    expect(find.text('互动数据看板'), findsWidgets);
    expect(find.text('互动网页'), findsOneWidget);
    expect(find.text('打开网页'), findsOneWidget);
    expect(find.byTooltip('在浏览器新标签页打开'), findsOneWidget);

    const windowKey = ValueKey<String>('playable-html-theater-window');

    // Tapping the card's sibling top-right external-open icon must not open the modal.
    await tester.tap(find.byTooltip('在浏览器新标签页打开'));
    await tester.pumpAndSettle();
    expect(find.byKey(windowKey), findsNothing);

    // Open theater dialog on desktop -> verify adaptive size (> old 960x620) & fullscreen toggle
    await tester.tap(find.text('打开网页'));
    await tester.pumpAndSettle();
    expect(find.byKey(windowKey), findsOneWidget);
    expect(find.byTooltip('关闭预览'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(Dialog),
        matching: find.byTooltip('在浏览器新标签页打开'),
      ),
      findsOneWidget,
    );
    expect(find.byTooltip('下载 HTML 文件'), findsOneWidget);
    expect(find.byTooltip('铺满窗口'), findsOneWidget);
    expect(find.text('独立安全沙箱'), findsNothing);
    expect(find.text('重新加载'), findsNothing);
    expect(find.text('保存网页'), findsNothing);

    final desktopSize = tester.getSize(find.byKey(windowKey));
    expect(desktopSize.width, greaterThan(1100));
    expect(desktopSize.height, greaterThan(700));

    await tester.tap(find.byTooltip('铺满窗口'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('还原窗口'), findsOneWidget);
    expect(tester.getSize(find.byKey(windowKey)), const Size(1280, 800));
    await tester.tap(find.byTooltip('还原窗口'));
    await tester.pumpAndSettle();
    expect(tester.getSize(find.byKey(windowKey)), desktopSize);
    expect(tester.takeException(), isNull);

    // Close theater dialog
    await tester.tap(find.byTooltip('关闭预览'));
    await tester.pumpAndSettle();
    expect(find.byKey(windowKey), findsNothing);

    // Verify zero overflow on 390x844 mobile viewport when opening theater dialog
    tester.view.physicalSize = const Size(390, 844);
    await tester.pumpAndSettle();
    await tester.drag(find.byType(ListView).last, const Offset(0, -400));
    await tester.pumpAndSettle();
    await tester.tap(find.text('打开网页'));
    await tester.pumpAndSettle();
    expect(find.byKey(windowKey), findsOneWidget);
    expect(find.byTooltip('关闭预览'), findsOneWidget);
    expect(find.byTooltip('铺满窗口'), findsOneWidget);
    expect(find.text('独立安全沙箱'), findsNothing);
    expect(tester.takeException(), isNull);
    await tester.tap(find.byTooltip('关闭预览'));
    await tester.pumpAndSettle();

    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase G PG.3: Playable URL modal validates scheme, renders URL card & opens external sandbox',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    // Open attach menu -> tap 互动网址
    await tester.tap(find.byTooltip('发送附件'));
    await tester.pumpAndSettle();
    expect(find.text('互动网址'), findsOneWidget);
    await tester.tap(find.text('互动网址'));
    await tester.pumpAndSettle();
    expect(find.text('发送互动网址'), findsOneWidget);

    final dialogFields = find.descendant(
      of: find.byType(Dialog),
      matching: find.byType(TextField),
    );
    expect(dialogFields, findsNWidgets(2));

    // Reject javascript: scheme inline
    await tester.enterText(dialogFields.at(0), 'javascript:alert(1)');
    await tester.tap(find.text('发送'));
    await tester.pumpAndSettle();
    expect(find.text('请输入有效的 http:// 或 https:// 网址'), findsOneWidget);
    expect(find.text('发送互动网址'), findsOneWidget);

    // Submit valid URL + custom title
    await tester.enterText(dialogFields.at(0), 'https://app.example.com/demo');
    await tester.enterText(dialogFields.at(1), '云端交互演示');
    await tester.tap(find.text('发送'));
    await tester.pumpAndSettle();
    expect(find.text('发送互动网址'), findsNothing);

    await tester.drag(find.byType(ListView).last, const Offset(0, -350));
    await tester.pumpAndSettle();
    expect(find.text('云端交互演示'), findsWidgets);
    expect(find.text('网页链接'), findsOneWidget);
    expect(find.text('app.example.com'), findsWidgets);
    expect(find.text('打开网页'), findsOneWidget);

    const windowKey = ValueKey<String>('playable-html-theater-window');

    // Open theater dialog for URL card
    await tester.tap(find.text('打开网页'));
    await tester.pumpAndSettle();
    expect(find.byKey(windowKey), findsOneWidget);
    expect(find.byTooltip('关闭预览'), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(Dialog),
        matching: find.byTooltip('在浏览器新标签页打开'),
      ),
      findsOneWidget,
    );
    expect(find.byTooltip('下载 HTML 文件'), findsNothing);
    expect(find.byTooltip('铺满窗口'), findsOneWidget);
    expect(find.text('外部沙箱 · app.example.com'), findsNothing);
    expect(find.text('重新加载'), findsNothing);
    expect(find.text('新标签打开'), findsNothing);
    expect(tester.takeException(), isNull);

    await tester.tap(find.byTooltip('关闭预览'));
    await tester.pumpAndSettle();

    // Verify 390x844 mobile viewport renders URL theater cleanly without overflow
    tester.view.physicalSize = const Size(390, 844);
    await tester.pumpAndSettle();
    await tester.drag(find.byType(ListView).last, const Offset(0, -400));
    await tester.pumpAndSettle();
    await tester.tap(find.text('打开网页'));
    await tester.pumpAndSettle();
    expect(find.byKey(windowKey), findsOneWidget);
    expect(find.byTooltip('关闭预览'), findsOneWidget);
    expect(find.text('外部沙箱 · app.example.com'), findsNothing);
    expect(tester.takeException(), isNull);
    await tester.tap(find.byTooltip('关闭预览'));
    await tester.pumpAndSettle();

    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Phase G PG.2: Poster artifact renders Image.memory and >2 MiB HTML falls back to file bubble',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    final posterBytes = base64Decode(
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
    );
    store.cacheArtifactBytesForTest('art_poster_demo', posterBytes);
    store.cacheArtifactBytesForTest(
      'art_html_poster_demo',
      Uint8List.fromList(utf8.encode('<html><title>带封面游戏</title></html>')),
    );

    await store.sendMessage(
      '',
      mediaAttachment: const MediaAttachment(
        artifactId: 'art_html_poster_demo',
        mediaKind: 'playable_html',
        filename: 'poster-game.html',
        contentType: 'text/html',
        size: 128,
        url: '/local/artifacts/art_html_poster_demo',
        title: '带封面游戏',
        posterArtifactId: 'art_poster_demo',
      ),
    );
    await tester.pumpAndSettle();
    expect(find.text('带封面游戏'), findsOneWidget);
    expect(find.byType(Image), findsOneWidget);

    // Oversized > 2 MiB HTML falls back cleanly to standard file bubble
    final bigBytes = Uint8List(maxPlayableHtmlBytes + 64);
    await store.uploadAndSendFile(
      bigBytes,
      filename: 'huge_bundle.html',
      contentType: 'text/html',
    );
    await tester.pumpAndSettle();
    expect(find.text('网页体积超过 2 MB，已按普通文件发送'), findsOneWidget);
    expect(find.text('huge_bundle.html'), findsOneWidget);
    expect(find.text('下载'), findsOneWidget);

    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Invite link & selectable code render in GroupSettingsDrawer',
      (WidgetTester tester) async {
    final previewStore = createSeededTestStore();
    previewStore.selectRoom('room_team_dev');
    await pumpAtSize(tester, previewStore, const Size(1280, 800));
    await tester.tap(find.byTooltip('群设置与 Bot 权限'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('生成邀请码'));
    await tester.pumpAndSettle();

    final code = previewStore.rooms['room_team_dev']!.inviteCode;
    final link = previewStore.buildRoomInviteLink(code);
    expect(find.widgetWithText(SelectionArea, code), findsOneWidget);
    expect(find.widgetWithText(SelectionArea, link), findsOneWidget);
    expect(find.text('复制链接'), findsOneWidget);
    await tester.tap(find.text('复制链接'));
    await tester.pumpAndSettle();
    expect(lastCopiedText, link);
    expect(find.text('已复制群邀请链接'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'AuthScreen shows pending invite banner, 1-click browser registration & credentials modal',
      (WidgetTester tester) async {
    String? joinedCode;
    final mockHttp = MockClient((request) async {
      if (request.url.path == '/v1/auth/register') {
        final body = jsonDecode(request.body) as Map<String, dynamic>;
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'token': 'tok_quick_ui',
              'refresh_token': 'rt_quick_ui',
              'expires_at': 1893456000,
              'user': {
                'id': 'u_quick_ui',
                'username': body['username'],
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
        joinedCode = body['invite_code'] as String?;
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'room': {'room_id': 'room_join_999', 'name': '受邀测试群'},
            }),
          ),
          200,
          headers: {'content-type': 'application/json; charset=utf-8'},
        );
      }
      if (request.url.path == '/v1/rooms/room_join_999/sync') {
        return http.Response.bytes(
          utf8.encode(
            jsonEncode({
              'room': {
                'room_id': 'room_join_999',
                'name': '受邀测试群',
                'members': [
                  {'id': 'u_quick_ui', 'name': '成员', 'kind': 'human'},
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

    final liveStore = AppStore(
      apiClient: OpenImApiClient(
        baseUrl: 'https://im.example.com',
        httpClient: mockHttp,
      ),
      liveSyncEnabled: true,
      currentUserId: 'u_me',
    );
    liveStore.setPendingRoomInviteCode('JOIN999');
    await pumpAtSize(tester, liveStore, const Size(1280, 800));

    expect(
      find.text('受邀加入群聊（邀请码：JOIN999）· 登录后或一键注册自动进群'),
      findsOneWidget,
    );
    expect(find.text('一键注册并绑定当前浏览器'), findsOneWidget);

    await tester.tap(find.text('一键注册并绑定当前浏览器'));
    await tester.pumpAndSettle();

    expect(liveStore.isAuthenticated, isTrue);
    expect(joinedCode, 'JOIN999');
    expect(liveStore.activeRoomId, 'room_join_999');
    expect(find.text('一键注册成功 · 已绑定当前浏览器'), findsOneWidget);
    expect(find.text('复制账号密码'), findsOneWidget);
    expect(
      find.widgetWithText(
        SelectableText,
        liveStore.pendingQuickCredentials!.username,
      ),
      findsOneWidget,
    );

    await tester.tap(find.text('开始使用'));
    await tester.pumpAndSettle();
    expect(find.text('一键注册成功 · 已绑定当前浏览器'), findsNothing);
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Consecutive chat messages render dual-side avatars and fallback initials without hiding gutters',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.rooms['room_team_dev'] = store.rooms['room_team_dev']!.copyWith(
      members: const ['u_me', 'u_alice', 'u_ghost'],
      messages: const [
        RoomMessage(
          seq: 1,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          text: 'df',
          timeLabel: '10:01',
        ),
        RoomMessage(
          seq: 2,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          text: 'ds',
          timeLabel: '10:01',
        ),
        RoomMessage(
          seq: 3,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          text: 'dsf',
          timeLabel: '10:01',
        ),
        RoomMessage(
          seq: 4,
          actorId: 'u_ghost',
          name: 'tester',
          kind: MessageKind.human,
          text: 'd',
          timeLabel: '10:01',
        ),
        RoomMessage(
          seq: 5,
          actorId: 'u_me',
          name: '林深',
          kind: MessageKind.human,
          text: 'self-1',
          timeLabel: '10:02',
        ),
        RoomMessage(
          seq: 6,
          actorId: 'u_me',
          name: '林深',
          kind: MessageKind.human,
          text: 'self-2',
          timeLabel: '10:02',
        ),
      ],
    );
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    final streamAvatars = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.byType(AvatarBadge),
    );
    expect(streamAvatars, findsNWidgets(6));

    // Incoming actor absent from store.users uses uppercased first letter ('T') rather than '我'.
    expect(
      find.descendant(
        of: find.byType(ChatStreamView),
        matching: find.text('T'),
      ),
      findsOneWidget,
    );
    // Only the 2 self bubbles should display '我' in ChatStreamView.
    expect(
      find.descendant(
        of: find.byType(ChatStreamView),
        matching: find.text('我'),
      ),
      findsNWidgets(2),
    );
  });

  testWidgets(
      'Chat messages are mouse-selectable, copyable with Ctrl+C via HttpSafeSelectionArea, and disable selection in multi-select mode',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.rooms['room_team_dev'] = store.rooms['room_team_dev']!.copyWith(
      members: const ['u_me', 'u_alice'],
      messages: const [
        RoomMessage(
          seq: 1,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          text: 'HelloSelectableWorld',
          timeLabel: '10:05',
        ),
      ],
    );
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    expect(
      find.descendant(
        of: find.byType(ChatStreamView),
        matching: find.byType(HttpSafeSelectionArea),
      ),
      findsOneWidget,
    );
    expect(
      find.descendant(
        of: find.byType(ChatStreamView),
        matching: find.byType(SelectionArea),
      ),
      findsOneWidget,
    );

    final msgFinder = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.text('HelloSelectableWorld'),
    );
    final rect = tester.getRect(msgFinder);
    final mouse = await tester.createGesture(kind: PointerDeviceKind.mouse);
    await mouse.addPointer(location: rect.centerLeft + const Offset(2, 0));
    await tester.pump();
    await mouse.down(rect.centerLeft + const Offset(2, 0));
    await mouse.moveTo(rect.centerRight - const Offset(2, 0));
    await mouse.up();
    await tester.pumpAndSettle();

    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyC);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();

    expect(lastCopiedText, 'HelloSelectableWorld');
    expect(find.text('已复制选中内容'), findsOneWidget);

    // Enabling multi-select detaches HttpSafeSelectionArea cleanly.
    store.toggleMultiSelect(1);
    await tester.pumpAndSettle();
    expect(
      find.descendant(
        of: find.byType(ChatStreamView),
        matching: find.byType(HttpSafeSelectionArea),
      ),
      findsNothing,
    );
    await tester.pump(const Duration(seconds: 5));
  });

  testWidgets(
      'Right-clicking a message avatar or non-bubble area on desktop does not crash SelectionArea with a full-screen ErrorWidget',
      (WidgetTester tester) async {
    final store = createSeededTestStore();
    store.rooms['room_team_dev'] = store.rooms['room_team_dev']!.copyWith(
      members: const ['u_me', 'u_alice'],
      messages: const [
        RoomMessage(
          seq: 1,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          text: 'AvatarRightClickSafe',
          timeLabel: '10:06',
        ),
      ],
    );
    store.selectRoom('room_team_dev');
    await pumpAtSize(tester, store, const Size(1280, 800));

    final avatarFinder = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.byType(AvatarBadge),
    );
    expect(avatarFinder, findsWidgets);

    // Right-click directly on the message sender's avatar (outside the bubble GestureDetector).
    await tester.tapAt(
      tester.getCenter(avatarFinder.first),
      buttons: kSecondaryMouseButton,
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.byType(ErrorWidget), findsNothing);

    // Right-click on the sender header name outside the bubble as well.
    final senderHeaderFinder = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.text('Alice'),
    );
    if (senderHeaderFinder.evaluate().isNotEmpty) {
      await tester.tapAt(
        tester.getCenter(senderHeaderFinder.first),
        buttons: kSecondaryMouseButton,
      );
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      expect(find.byType(ErrorWidget), findsNothing);
    }

    // Subsequent right-click on the message bubble still opens the desktop action pill cleanly.
    final bubbleFinder = find.descendant(
      of: find.byType(ChatStreamView),
      matching: find.text('AvatarRightClickSafe'),
    );
    await tester.tapAt(
      tester.getCenter(bubbleFinder),
      buttons: kSecondaryMouseButton,
    );
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.byType(ErrorWidget), findsNothing);
    expect(find.byKey(const ValueKey('desktop_message_menu_pill')), findsOneWidget);
  });
}
