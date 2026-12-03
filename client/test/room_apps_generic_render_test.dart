import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/state/app_store.dart';
import 'package:open_im_client/ui/apps/a2ui_renderer.dart';
import 'package:open_im_client/ui/apps/room_apps_drawer.dart';

import 'test_fixtures.dart';

void main() {
  group('AppSpec generic schema & item_template parsing', () {
    test('parses arbitrary fields, surface.item_template, and fsm transitions and round-trips toJson', () {
      final raw = <String, dynamic>{
        'runtime': 'declarative',
        'app_id': 'sensor-fleet',
        'name': '实验室传感器监控',
        'icon': 'list',
        'version': 2,
        'origin': 'bot_developed',
        'fields': [
          {'key': 'node_name', 'label': '节点名称', 'type': 'string'},
          {'key': 'phase', 'label': '运行阶段', 'type': 'enum'},
          {'key': 'temp_c', 'label': '温度(°C)', 'type': 'number'},
          {'key': 'zone', 'label': '所在区域', 'type': 'string'},
          {'key': 'firmware', 'label': '固件版本', 'type': 'string'},
        ],
        'fsm': {
          'initial': '巡检中',
          'states': ['巡检中', '正常', '告警', '已下线'],
          'transitions': [
            {
              'from': '巡检中',
              'to': '正常',
              'allowed_actors': ['any_member'],
            },
            {
              'from': '巡检中',
              'to': '告警',
              'allowed_actors': ['any_member'],
            },
            {
              'from': '告警',
              'to': '已下线',
              'allowed_actors': ['room_admin'],
            },
          ],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'node_name',
          'group_by_field': 'phase',
          'badge_fields': ['zone', 'temp_c'],
          'sort_by': {
            'field': 'temp_c',
            'order': 'desc',
            'type': 'number',
          },
          'item_template': {
            'type': 'Column',
            'gap': 6,
            'children': [
              {'type': 'Text', 'value': r'{{$.node_name}}', 'weight': 'semibold'},
              {'type': 'KeyValue', 'label': '区域', 'value': r'{{$.zone}}'},
            ],
          },
        },
      };

      final spec = AppSpec.fromJson(raw);
      expect(spec.appId, 'sensor-fleet');
      expect(spec.primaryTitleField, 'node_name');
      expect(spec.groupByField, 'phase');
      expect(spec.badgeFields, ['zone', 'temp_c']);
      expect(spec.fieldOrder, [
        'node_name',
        'phase',
        'temp_c',
        'zone',
        'firmware',
      ]);
      expect(spec.fieldLabels, {
        'node_name': '节点名称',
        'phase': '运行阶段',
        'temp_c': '温度(°C)',
        'zone': '所在区域',
        'firmware': '固件版本',
      });
      expect(spec.itemTemplate, isNotNull);
      expect(spec.itemTemplate!['type'], 'Column');
      expect((spec.itemTemplate!['children'] as List).length, 2);
      expect(spec.sortByField, 'temp_c');
      expect(spec.sortByOrder, 'desc');
      expect(spec.sortByType, 'number');
      expect(spec.transitions.length, 3);
      expect(spec.transitions[0]['to'], '正常');
      expect(spec.transitions[1]['to'], '告警');

      // copyWith and toJson round-trip cleanly
      final copied = spec.copyWith(version: 3);
      final roundTripped = AppSpec.fromJson(copied.toJson());
      expect(roundTripped.version, 3);
      expect(roundTripped.primaryTitleField, 'node_name');
      expect(roundTripped.groupByField, 'phase');
      expect(roundTripped.badgeFields, ['zone', 'temp_c']);
      expect(roundTripped.fieldOrder, spec.fieldOrder);
      expect(roundTripped.fieldLabels, spec.fieldLabels);
      expect(roundTripped.itemTemplate, isNotNull);
      expect(roundTripped.itemTemplate!['type'], 'Column');
      expect((roundTripped.itemTemplate!['children'] as List).length, 2);
      expect(roundTripped.sortByField, 'temp_c');
      expect(roundTripped.sortByOrder, 'desc');
      expect(roundTripped.sortByType, 'number');
      expect(roundTripped.transitions.length, 3);
    });
  });

  group('A2UITemplateView 12-component renderer', () {
    testWidgets(
        'renders all 12 components, interpolation, tone_by_sign, Expandable, Repeat, JumpLink, Button, and when',
        (WidgetTester tester) async {
      final jumpedSeqs = <int>[];
      final transitionedTargets = <String>[];

      final entity = AppEntity(
        entityId: 'ent_a2ui_1',
        appId: 'generic-app',
        title: '缓存架构升级',
        status: '讨论中',
        creatorId: 'u_alice',
        creatorName: 'Alice',
        sourceSeq: 99,
        fields: const {
          'summary_title': '缓存架构升级 v2',
          'nested': {'region': 'ap-east-1'},
          'red_up_pos': '+4.2%',
          'red_up_neg': '-1.8%',
          'green_up_pos': '+12.5%',
          'green_up_neg': '-3.1%',
          'flat_delta': '0.0%',
          'progress_val': 75,
          'owner_note': '已完成压测',
          'empty_note': '',
          'flag_false': false,
          'empty_list': <dynamic>[],
          'empty_map': <String, dynamic>{},
          'entries': [
            {
              'name': '成员A',
              'note': '负责压测基线',
              'delta': '+8.5%',
              'source_seq': 12,
            },
            {
              'name': '成员B',
              'note': '评估内存占用',
              'delta': '-2.3%',
              'source_seq': 18,
            },
          ],
        },
      );

      final template = <String, dynamic>{
        'type': 'Column',
        'gap': 6,
        'children': [
          {
            'type': 'Row',
            'justify': 'between',
            'children': [
              {
                'type': 'Text',
                'value': r'{{$.summary_title}}',
                'size': 'md',
                'weight': 'bold',
              },
              {
                'type': 'Text',
                'value': '{{creator_name}} · {{status}} · #{{source_seq}}',
                'size': 'xs',
                'tone': 'muted',
              },
            ],
          },
          {
            'type': 'Wrap',
            'gap': 6,
            'run_gap': 6,
            'children': [
              {
                'type': 'Badge',
                'value': r'{{$.red_up_pos}}',
                'tone_by_sign': 'red_up',
              },
              {
                'type': 'Badge',
                'value': r'{{$.red_up_neg}}',
                'tone_by_sign': 'red_up',
              },
              {
                'type': 'Badge',
                'value': r'{{$.green_up_pos}}',
                'tone_by_sign': 'green_up',
              },
              {
                'type': 'Badge',
                'value': r'{{$.green_up_neg}}',
                'tone_by_sign': 'green_up',
              },
              {
                'type': 'Badge',
                'value': r'{{$.flat_delta}}',
                'tone_by_sign': 'red_up',
              },
              {
                'type': 'KeyValue',
                'label': '区域',
                'value': r'{{$.nested.region}}',
                'tone': 'accent',
              },
            ],
          },
          {
            'type': 'Progress',
            'value': r'{{$.progress_val}}',
            'max': 100,
            'label': r'完成度 {{$.progress_val}}%',
            'tone': 'green',
          },
          {'type': 'Divider'},
          // Conditional visibility tests
          {
            'type': 'Text',
            'value': r'可见备注: {{$.owner_note}}',
            'when': r'{{$.owner_note}}',
            'size': 'sm',
          },
          {
            'type': 'Text',
            'value': '不应显示-空字符串',
            'when': r'{{$.empty_note}}',
          },
          {
            'type': 'Text',
            'value': '不应显示-null',
            'when': r'{{$.missing_key}}',
          },
          {
            'type': 'Text',
            'value': '不应显示-false',
            'when': r'{{$.flag_false}}',
          },
          {
            'type': 'Text',
            'value': '不应显示-空数组',
            'when': r'{{$.empty_list}}',
          },
          {
            'type': 'Text',
            'value': '不应显示-空对象',
            'when': r'{{$.empty_map}}',
          },
          // Unknown component safely ignored
          {
            'type': 'UnknownWidgetType',
            'value': '不应崩溃',
          },
          // Expandable + Repeat + JumpLink
          {
            'type': 'Expandable',
            'default_open': false,
            'summary': {
              'type': 'Text',
              'value': '展开查看参与记录',
              'size': 'sm',
              'weight': 'semibold',
              'tone': 'accent',
            },
            'content': {
              'type': 'Repeat',
              'each': r'{{$.entries}}',
              'item': {
                'type': 'Row',
                'justify': 'between',
                'gap': 6,
                'children': [
                  {
                    'type': 'Text',
                    'value': '#{{index}} {{item.name}} - {{item.note}}',
                    'size': 'xs',
                  },
                  {
                    'type': 'Badge',
                    'value': '{{item.delta}}',
                    'tone_by_sign': 'red_up',
                  },
                  {
                    'type': 'JumpLink',
                    'label': '跳至#{{item.source_seq}}',
                    'seq': '{{item.source_seq}}',
                  },
                ],
              },
            },
          },
          // Empty Repeat shows empty_text
          {
            'type': 'Repeat',
            'each': r'{{$.empty_list}}',
            'empty_text': '暂无子项',
            'item': {'type': 'Text', 'value': '{{item}}'},
          },
          // Buttons: transition and jump_to_seq
          {
            'type': 'Row',
            'gap': 6,
            'children': [
              {
                'type': 'Button',
                'label': '推进至已定稿',
                'tone': 'accent',
                'action': {'type': 'transition', 'to': '已定稿'},
              },
              {
                'type': 'Button',
                'label': '定位主消息',
                'tone': 'default',
                'action': {'type': 'jump_to_seq', 'seq': '{{source_seq}}'},
              },
            ],
          },
        ],
      };

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: Padding(
                padding: const EdgeInsets.all(12),
                child: A2UITemplateView(
                  template: template,
                  entity: entity,
                  onJumpToSeq: jumpedSeqs.add,
                  onTransition: transitionedTargets.add,
                ),
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Top-level interpolation & nested path
      expect(find.text('缓存架构升级 v2'), findsOneWidget);
      expect(find.text('Alice · 讨论中 · #99'), findsOneWidget);
      expect(find.text('区域: ap-east-1'), findsOneWidget);

      // Progress & Divider
      expect(find.text('完成度 75%'), findsOneWidget);
      expect(find.byType(LinearProgressIndicator), findsOneWidget);
      expect(find.byType(Divider), findsOneWidget);

      // Badge tone_by_sign colors
      Color? textColorOf(String label) =>
          tester.widget<Text>(find.text(label)).style?.color;

      // red_up: positive -> red, negative -> green
      expect(textColorOf('+4.2%'), const Color(0xFFDC2626));
      expect(textColorOf('-1.8%'), const Color(0xFF059669));
      // green_up: positive -> green, negative -> red
      expect(textColorOf('+12.5%'), const Color(0xFF059669));
      expect(textColorOf('-3.1%'), const Color(0xFFDC2626));
      // zero -> neutral
      expect(textColorOf('0.0%'), isNot(const Color(0xFFDC2626)));
      expect(textColorOf('0.0%'), isNot(const Color(0xFF059669)));

      // Conditional `when` visibility
      expect(find.text('可见备注: 已完成压测'), findsOneWidget);
      expect(find.text('不应显示-空字符串'), findsNothing);
      expect(find.text('不应显示-null'), findsNothing);
      expect(find.text('不应显示-false'), findsNothing);
      expect(find.text('不应显示-空数组'), findsNothing);
      expect(find.text('不应显示-空对象'), findsNothing);

      // Empty Repeat fallback text
      expect(find.text('暂无子项'), findsOneWidget);

      // Expandable initially collapsed
      expect(find.text('展开查看参与记录'), findsOneWidget);
      expect(find.text('#0 成员A - 负责压测基线'), findsNothing);
      expect(find.text('#1 成员B - 评估内存占用'), findsNothing);

      // Tap Expandable summary to expand
      await tester.tap(find.text('展开查看参与记录'));
      await tester.pumpAndSettle();

      expect(find.text('#0 成员A - 负责压测基线'), findsOneWidget);
      expect(find.text('#1 成员B - 评估内存占用'), findsOneWidget);
      expect(find.text('+8.5%'), findsOneWidget);
      expect(find.text('-2.3%'), findsOneWidget);
      expect(textColorOf('+8.5%'), const Color(0xFFDC2626));
      expect(textColorOf('-2.3%'), const Color(0xFF059669));

      // Tap JumpLink inside Repeat item
      await tester.tap(find.text('跳至#18'));
      await tester.pumpAndSettle();
      expect(jumpedSeqs, [18]);

      // Tap again to collapse
      await tester.tap(find.text('展开查看参与记录'));
      await tester.pumpAndSettle();
      expect(find.text('#0 成员A - 负责压测基线'), findsNothing);

      // Tap transition Button & jump_to_seq Button
      await tester.tap(find.text('推进至已定稿'));
      await tester.pumpAndSettle();
      expect(transitionedTargets, ['已定稿']);

      await tester.tap(find.text('定位主消息'));
      await tester.pumpAndSettle();
      expect(jumpedSeqs, [18, 99]);
    });

    testWidgets('guards max recursion depth safely without crashing',
        (WidgetTester tester) async {
      Map<String, dynamic> nested = {
        'type': 'Text',
        'value': '过深节点应被截断',
      };
      for (var i = 0; i < 12; i++) {
        nested = {
          'type': 'Column',
          'children': [nested],
        };
      }

      const entity = AppEntity(
        entityId: 'deep_1',
        appId: 'deep-app',
        title: 'Deep',
        status: 'open',
        creatorId: 'u1',
      );

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: A2UITemplateView(
              template: nested,
              entity: entity,
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('过深节点应被截断'), findsNothing);
    });

    testWidgets(
        'supports prefixed tone_by_sign, unified style variants/radius/sign_source, ExternalLink safety, and patch/bot_action buttons',
        (WidgetTester tester) async {
      final openedUrls = <String>[];
      final patchedList = <Map<String, dynamic>>[];
      final botActions = <(String, Map<String, dynamic>)>[];

      const entity = AppEntity(
        entityId: 'ent_style_1',
        appId: 'market-watch',
        title: '标的行情',
        status: '观察中',
        creatorId: 'u_alice',
        fields: {
          'up_text': '今日涨跌: +0.51%',
          'down_text': '今日涨跌: -3.89%',
          'zero_text': '今日涨跌: +0.00%',
          'raw_delta': '-2.40%',
          'label_only': '当前回撤',
          'doc_url': 'https://example.com/report?id=42',
          'evil_js': 'javascript:alert(1)',
          'evil_data': 'data:text/html,<h1>x</h1>',
          'evil_file': 'file:///etc/passwd',
        },
      );

      final template = <String, dynamic>{
        'type': 'Column',
        'gap': 6,
        'children': [
          {
            'type': 'Text',
            'value': r'{{$.up_text}}',
            'tone_by_sign': 'red_up',
          },
          {
            'type': 'Text',
            'value': r'{{$.down_text}}',
            'tone_by_sign': 'red_up',
          },
          {
            'type': 'Text',
            'value': r'{{$.zero_text}}',
            'tone_by_sign': 'red_up',
          },
          {
            'type': 'Badge',
            'value': '实心胶囊',
            'style': {
              'tone_by_sign': 'red_up',
              'sign_source': r'{{$.up_text}}',
              'variant': 'solid',
              'radius': 'pill',
            },
          },
          {
            'type': 'KeyValue',
            'label': '状态',
            'value': r'{{$.label_only}}',
            'style': {
              'tone_by_sign': 'red_up',
              'sign_source': r'{{$.raw_delta}}',
              'variant': 'outline',
              'radius': 'md',
            },
          },
          {
            'type': 'Badge',
            'value': '幽灵样式',
            'style': {
              'tone': 'accent',
              'variant': 'ghost',
            },
          },
          {
            'type': 'ExternalLink',
            'label': '查看研报',
            'url': r'{{$.doc_url}}',
          },
          {
            'type': 'ExternalLink',
            'label': '危险JS链接',
            'url': r'{{$.evil_js}}',
          },
          {
            'type': 'ExternalLink',
            'label': '危险Data链接',
            'url': r'{{$.evil_data}}',
          },
          {
            'type': 'ExternalLink',
            'label': '危险File链接',
            'url': r'{{$.evil_file}}',
          },
          {
            'type': 'Row',
            'gap': 6,
            'children': [
              {
                'type': 'Button',
                'label': '加星标',
                'action': {
                  'type': 'patch',
                  'fields': {'starred': true, 'note': r'来自 {{$.label_only}}'},
                },
              },
              {
                'type': 'Button',
                'label': '触发刷新',
                'action': {
                  'type': 'bot_action',
                  'name': 'refresh_quote',
                  'payload': {'source': r'{{$.raw_delta}}'},
                },
              },
            ],
          },
        ],
      };

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: A2UITemplateView(
                template: template,
                entity: entity,
                onOpenExternalUrl: openedUrls.add,
                onPatchFields: patchedList.add,
                onBotAction: (name, payload) => botActions.add((name, payload)),
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      // Prefixed signed strings under red_up
      expect(
        tester.widget<Text>(find.text('今日涨跌: +0.51%')).style?.color,
        const Color(0xFFDC2626),
      );
      expect(
        tester.widget<Text>(find.text('今日涨跌: -3.89%')).style?.color,
        const Color(0xFF059669),
      );
      final zeroColor =
          tester.widget<Text>(find.text('今日涨跌: +0.00%')).style?.color;
      expect(zeroColor, isNot(const Color(0xFFDC2626)));
      expect(zeroColor, isNot(const Color(0xFF059669)));

      // style: solid + pill + sign_source (+0.51% -> red solid bg + white text)
      final solidText = tester.widget<Text>(find.text('实心胶囊'));
      expect(solidText.style?.color, Colors.white);
      final solidContainer = tester.widget<Container>(
        find.ancestor(of: find.text('实心胶囊'), matching: find.byType(Container)).first,
      );
      final solidDeco = solidContainer.decoration! as BoxDecoration;
      expect(solidDeco.color, const Color(0xFFDC2626));
      expect(solidDeco.borderRadius, BorderRadius.circular(999));

      // style: outline + md + sign_source (-2.40% -> green outline + transparent bg)
      final outlineText = tester.widget<Text>(find.text('状态: 当前回撤'));
      expect(outlineText.style?.color, const Color(0xFF059669));
      final outlineContainer = tester.widget<Container>(
        find
            .ancestor(of: find.text('状态: 当前回撤'), matching: find.byType(Container))
            .first,
      );
      final outlineDeco = outlineContainer.decoration! as BoxDecoration;
      expect(outlineDeco.color, Colors.transparent);
      expect(outlineDeco.border, isNotNull);
      expect(outlineDeco.borderRadius, BorderRadius.circular(10));

      // style: ghost -> transparent bg + no border
      final ghostContainer = tester.widget<Container>(
        find.ancestor(of: find.text('幽灵样式'), matching: find.byType(Container)).first,
      );
      final ghostDeco = ghostContainer.decoration! as BoxDecoration;
      expect(ghostDeco.color, Colors.transparent);
      expect(ghostDeco.border, isNull);

      // ExternalLink: https renders & opens; dangerous schemes blocked
      expect(find.text('查看研报'), findsOneWidget);
      expect(find.text('危险JS链接'), findsNothing);
      expect(find.text('危险Data链接'), findsNothing);
      expect(find.text('危险File链接'), findsNothing);

      await tester.tap(find.text('查看研报'));
      await tester.pumpAndSettle();
      expect(openedUrls, ['https://example.com/report?id=42']);

      // Button patch & bot_action
      await tester.tap(find.text('加星标'));
      await tester.pumpAndSettle();
      expect(patchedList.length, 1);
      expect(patchedList.first['starred'], true);
      expect(patchedList.first['note'], '来自 当前回撤');

      await tester.tap(find.text('触发刷新'));
      await tester.pumpAndSettle();
      expect(botActions.length, 1);
      expect(botActions.first.$1, 'refresh_quote');
      expect(botActions.first.$2['source'], '-2.40%');
    });

    testWidgets('caps Repeat rendered items at 100 and shows overflow hint',
        (WidgetTester tester) async {
      final items = List<String>.generate(120, (i) => 'item-$i');
      final entity = AppEntity(
        entityId: 'ent_repeat_cap',
        appId: 'repeat-cap-app',
        title: 'Repeat Cap',
        status: 'open',
        creatorId: 'u_alice',
        fields: {'items': items},
      );

      final template = <String, dynamic>{
        'type': 'Repeat',
        'each': r'{{$.items}}',
        'item': {
          'type': 'Text',
          'value': '{{item}}',
        },
      };

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: A2UITemplateView(
                template: template,
                entity: entity,
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('item-0'), findsOneWidget);
      expect(find.text('item-99'), findsOneWidget);
      expect(find.text('item-100'), findsNothing);
      expect(find.text('item-119'), findsNothing);
      expect(find.text('还有 20 项未展开'), findsOneWidget);
    });
  });

  group('RoomAppsDrawer template & fallback rendering', () {
    Widget buildDrawerHarness(AppStore store, RoomState room) {
      return MaterialApp(
        home: Scaffold(
          body: SizedBox(
            width: 420,
            height: 760,
            child: AnimatedBuilder(
              animation: store,
              builder: (context, _) {
                final currentRoom = store.rooms[room.roomId] ?? room;
                return RoomAppsDrawer(store: store, room: currentRoom);
              },
            ),
          ),
        ),
      );
    }

    testWidgets(
        'renders RoomAppsDrawer card via surface.item_template with Expandable, Repeat, and Button transition',
        (WidgetTester tester) async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);

      final spec = AppSpec.fromJson({
        'runtime': 'declarative',
        'app_id': 'sprint-review',
        'name': '迭代评审项',
        'fields': [
          {'key': 'topic', 'label': '议题', 'type': 'string'},
          {'key': 'stage', 'label': '阶段', 'type': 'enum'},
          {'key': 'change', 'label': '波动', 'type': 'string'},
          {'key': 'participants', 'label': '参与人', 'type': 'array'},
        ],
        'fsm': {
          'initial': '讨论中',
          'states': ['讨论中', '已定稿'],
          'transitions': [
            {
              'from': '讨论中',
              'to': '已定稿',
              'allowed_actors': ['any_member'],
            },
          ],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'topic',
          'group_by_field': 'stage',
          'item_template': {
            'type': 'Column',
            'gap': 6,
            'children': [
              {
                'type': 'Row',
                'justify': 'between',
                'children': [
                  {
                    'type': 'Text',
                    'value': r'{{$.topic}}',
                    'size': 'md',
                    'weight': 'semibold',
                  },
                  {
                    'type': 'Badge',
                    'value': r'{{$.change}}',
                    'tone_by_sign': 'red_up',
                  },
                ],
              },
              {
                'type': 'Expandable',
                'summary': '参与人明细',
                'content': {
                  'type': 'Repeat',
                  'each': r'{{$.participants}}',
                  'item': {
                    'type': 'Row',
                    'justify': 'between',
                    'children': [
                      {'type': 'Text', 'value': '{{item.name}}', 'size': 'xs'},
                      {
                        'type': 'JumpLink',
                        'label': '来源#{{item.source_seq}}',
                        'seq': '{{item.source_seq}}',
                      },
                    ],
                  },
                },
              },
              {
                'type': 'Button',
                'label': '模板内定稿',
                'tone': 'accent',
                'action': {'type': 'transition', 'to': '已定稿'},
              },
            ],
          },
        },
      });

      final entity = AppEntity(
        entityId: 'sp_1',
        appId: 'sprint-review',
        title: '缓存架构升级',
        status: '讨论中',
        creatorId: store.actorId,
        meta: '记录 Bot',
        fields: const {
          'topic': '缓存架构升级',
          'change': '+6.4%',
          'participants': [
            {'name': 'A', 'source_seq': 12},
            {'name': 'B', 'source_seq': 18},
          ],
        },
      );

      final baseRoom = store.rooms['room_team_dev']!;
      final customRoom = baseRoom.copyWith(
        apps: {'sprint-review': spec},
        entities: {
          'sprint-review': [entity],
        },
      );
      store.rooms['room_team_dev'] = customRoom;
      store.selectRoom('room_team_dev');
      store.openAppDrawer('sprint-review');

      await tester.pumpWidget(buildDrawerHarness(store, customRoom));
      await tester.pumpAndSettle();

      expect(find.text('缓存架构升级'), findsOneWidget);
      expect(find.text('+6.4%'), findsOneWidget);
      expect(
        tester.widget<Text>(find.text('+6.4%')).style?.color,
        const Color(0xFFDC2626),
      );
      expect(find.text('参与人明细'), findsOneWidget);
      expect(find.text('来源#12'), findsNothing);

      // Expand inside drawer card
      await tester.tap(find.text('参与人明细'));
      await tester.pumpAndSettle();
      expect(find.text('A'), findsOneWidget);
      expect(find.text('B'), findsOneWidget);
      expect(find.text('来源#12'), findsOneWidget);
      expect(find.text('来源#18'), findsOneWidget);

      // Trigger transition via template Button
      await tester.tap(find.text('模板内定稿'));
      await tester.pumpAndSettle();
      final updated =
          store.rooms['room_team_dev']!.entities['sprint-review']!.first;
      expect(updated.status, '已定稿');
      expect(updated.fields['stage'], '已定稿');
      await tester.pump(const Duration(seconds: 4));
    });

    testWidgets(
        'fallback rendering without item_template renders arbitrary schema fields, title, and multi-branch FSM transitions',
        (WidgetTester tester) async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);

      final bookSpec = AppSpec.fromJson({
        'runtime': 'declarative',
        'app_id': 'book-club',
        'name': '读书会书单',
        'icon': 'list',
        'version': 1,
        'fields': [
          {'key': 'book_name', 'label': '书名', 'type': 'string'},
          {'key': 'reading_phase', 'label': '进度', 'type': 'enum'},
          {'key': 'author', 'label': '作者', 'type': 'string'},
          {'key': 'rating', 'label': '评分', 'type': 'number'},
          {'key': 'notes', 'label': '短评', 'type': 'string'},
          {'key': 'blank_field', 'label': '空白字段', 'type': 'string'},
        ],
        'fsm': {
          'initial': '阅读中',
          'states': ['阅读中', '推荐', '弃坑'],
          'transitions': [
            {
              'from': '阅读中',
              'to': '推荐',
              'allowed_actors': ['any_member'],
            },
            {
              'from': '阅读中',
              'to': '弃坑',
              'allowed_actors': ['any_member'],
            },
          ],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'book_name',
          'group_by_field': 'reading_phase',
        },
      });

      final entity = AppEntity(
        entityId: 'bk_1',
        appId: 'book-club',
        title: 'fallback-title-should-not-win',
        status: '阅读中',
        creatorId: store.actorId,
        creatorName: 'Alice',
        meta: 'Alice · 刚刚',
        fields: const {
          'book_name': 'Designing Data-Intensive Applications',
          'reading_phase': '阅读中',
          'author': 'Martin Kleppmann',
          'rating': 9.6,
          'notes': '分布式系统必读',
          'blank_field': '   ',
          'isbn': '978-1449373320',
        },
      );

      final baseRoom = store.rooms['room_team_dev']!;
      final customRoom = baseRoom.copyWith(
        apps: {'book-club': bookSpec},
        entities: {
          'book-club': [entity],
        },
      );
      store.rooms['room_team_dev'] = customRoom;
      store.selectRoom('room_team_dev');
      store.openAppDrawer('book-club');

      await tester.pumpWidget(buildDrawerHarness(store, customRoom));
      await tester.pumpAndSettle();

      // Primary title resolved from surface.primary_title_field
      expect(find.text('Designing Data-Intensive Applications'), findsOneWidget);
      expect(find.text('fallback-title-should-not-win'), findsNothing);

      // Non-empty fields rendered as label: value (and ad-hoc field falls back to key: value)
      expect(find.text('评分: 9.6'), findsOneWidget);
      expect(find.text('作者: Martin Kleppmann'), findsOneWidget);
      expect(find.text('短评: 分布式系统必读'), findsOneWidget);
      expect(find.text('isbn: 978-1449373320'), findsOneWidget);

      // Empty/whitespace field and primary/group fields excluded from badge pills
      expect(find.textContaining('空白字段:'), findsNothing);
      expect(find.textContaining('书名:'), findsNothing);
      expect(find.textContaining('进度:'), findsNothing);

      // Meta preserved at bottom left
      expect(find.text('Alice · 刚刚'), findsOneWidget);

      // Both outgoing FSM transitions from '阅读中' render as action buttons
      expect(find.text('标推荐'), findsOneWidget);
      expect(find.text('标弃坑'), findsOneWidget);

      // Tapping a transition button updates entity state AND reflected UI
      await tester.tap(find.text('标推荐'));
      await tester.pumpAndSettle();
      final transitioned =
          store.rooms['room_team_dev']!.entities['book-club']!.first;
      expect(transitioned.status, '推荐');
      expect(transitioned.fields['reading_phase'], '推荐');
      expect(find.text('推荐'), findsOneWidget);
      expect(find.text('阅读中'), findsNothing);
      expect(find.text('推荐 1'), findsOneWidget);
      expect(find.text('阅读中 1'), findsNothing);
      expect(find.text('标推荐'), findsNothing);
      expect(find.text('标弃坑'), findsNothing);

      // Inline editing updates both item.title and fields[primary_title_field]
      await tester.tap(find.text('编辑'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'DDIA (2nd Edition)');
      await tester.tap(find.text('保存'));
      await tester.pumpAndSettle();
      final edited = store.rooms['room_team_dev']!.entities['book-club']!.first;
      expect(edited.title, 'DDIA (2nd Edition)');
      expect(edited.fields['book_name'], 'DDIA (2nd Edition)');
      expect(find.text('DDIA (2nd Edition)'), findsOneWidget);
      expect(find.text('Designing Data-Intensive Applications'), findsNothing);
      await tester.pump(const Duration(seconds: 4));
    });

    testWidgets('caps outgoing FSM buttons to 3 and hides actions on terminal state',
        (WidgetTester tester) async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);

      final sensorSpec = AppSpec.fromJson({
        'runtime': 'declarative',
        'app_id': 'sensor-fleet',
        'name': '传感器巡检',
        'fields': [
          {'key': 'title', 'label': '设备', 'type': 'string'},
          {'key': 'status', 'label': '状态', 'type': 'enum'},
          {'key': 'temp_c', 'label': '温度', 'type': 'number'},
          {'key': 'humidity', 'label': '湿度', 'type': 'string'},
        ],
        'fsm': {
          'initial': '巡检中',
          'states': ['巡检中', '正常', '告警', '维护', '退役'],
          'transitions': [
            {'from': '巡检中', 'to': '正常', 'allowed_actors': ['any_member']},
            {'from': '巡检中', 'to': '告警', 'allowed_actors': ['any_member']},
            {'from': '巡检中', 'to': '维护', 'allowed_actors': ['any_member']},
            {'from': '巡检中', 'to': '退役', 'allowed_actors': ['any_member']},
          ],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'title',
          'group_by_field': 'status',
          'badge_fields': ['temp_c', 'humidity'],
        },
      });

      final activeSensor = AppEntity(
        entityId: 'sn_1',
        appId: 'sensor-fleet',
        title: '冷库 B2 探头',
        status: '巡检中',
        creatorId: store.actorId,
        meta: '巡检 Bot',
        fields: const {
          'title': '冷库 B2 探头',
          'temp_c': -18.4,
          'humidity': '42%',
        },
      );
      final retiredSensor = AppEntity(
        entityId: 'sn_2',
        appId: 'sensor-fleet',
        title: '旧仓库 A1 探头',
        status: '退役',
        creatorId: store.actorId,
        meta: '巡检 Bot',
        fields: const {
          'title': '旧仓库 A1 探头',
          'temp_c': 21.0,
        },
      );

      final baseRoom = store.rooms['room_team_dev']!;
      final customRoom = baseRoom.copyWith(
        apps: {'sensor-fleet': sensorSpec},
        entities: {
          'sensor-fleet': [activeSensor, retiredSensor],
        },
      );
      store.rooms['room_team_dev'] = customRoom;
      store.selectRoom('room_team_dev');
      store.openAppDrawer('sensor-fleet');

      await tester.pumpWidget(buildDrawerHarness(store, customRoom));
      await tester.pumpAndSettle();

      expect(find.text('温度: -18.4'), findsOneWidget);
      expect(find.text('湿度: 42%'), findsOneWidget);
      expect(find.text('温度: 21.0'), findsOneWidget);

      // First 3 valid transitions shown; 4th capped
      expect(find.text('标正常'), findsOneWidget);
      expect(find.text('标告警'), findsOneWidget);
      expect(find.text('标维护'), findsOneWidget);
      expect(find.text('标退役'), findsNothing);
    });

    testWidgets('strict badge_fields whitelist hides non-listed fields on fallback card face',
        (WidgetTester tester) async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);

      final spec = AppSpec.fromJson({
        'runtime': 'declarative',
        'app_id': 'lab-inventory',
        'name': '器材清单',
        'fields': [
          {'key': 'item_name', 'label': '器材', 'type': 'string'},
          {'key': 'phase', 'label': '状态', 'type': 'enum'},
          {'key': 'rack', 'label': '机柜', 'type': 'string'},
          {'key': 'power_w', 'label': '功耗', 'type': 'string'},
          {'key': 'secret_note', 'label': '内部备注', 'type': 'string'},
        ],
        'fsm': {
          'initial': '在用',
          'states': ['在用', '报修'],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'item_name',
          'group_by_field': 'phase',
          'badge_fields': ['power_w', 'rack'],
        },
      });

      final entity = AppEntity(
        entityId: 'eq_1',
        appId: 'lab-inventory',
        title: '示波器 A1',
        status: '在用',
        creatorId: store.actorId,
        meta: '运维 Bot',
        fields: const {
          'item_name': '示波器 A1',
          'phase': '在用',
          'rack': 'R-04',
          'power_w': '120W',
          'secret_note': '不应出现在折叠卡面',
          'adhoc_extra': '隐藏附加字段',
        },
      );

      final baseRoom = store.rooms['room_team_dev']!;
      final customRoom = baseRoom.copyWith(
        apps: {'lab-inventory': spec},
        entities: {
          'lab-inventory': [entity],
        },
      );
      store.rooms['room_team_dev'] = customRoom;
      store.selectRoom('room_team_dev');
      store.openAppDrawer('lab-inventory');

      await tester.pumpWidget(buildDrawerHarness(store, customRoom));
      await tester.pumpAndSettle();

      expect(find.text('功耗: 120W'), findsOneWidget);
      expect(find.text('机柜: R-04'), findsOneWidget);
      // Non-whitelisted schema and ad-hoc fields must be hidden
      expect(find.textContaining('内部备注:'), findsNothing);
      expect(find.textContaining('adhoc_extra:'), findsNothing);
    });

    testWidgets(
        'surface.sort_by (type: number, order: desc) sorts signed percentage strings cleanly',
        (WidgetTester tester) async {
      final store = createSeededTestStore();
      addTearDown(store.dispose);

      final spec = AppSpec.fromJson({
        'runtime': 'declarative',
        'app_id': 'watchlist',
        'name': '自选榜单',
        'fields': [
          {'key': 'name', 'label': '名称', 'type': 'string'},
          {'key': 'change', 'label': '今日涨跌', 'type': 'string'},
        ],
        'fsm': {
          'initial': '关注',
          'states': ['关注'],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'name',
          'group_by_field': 'status',
          'sort_by': {
            'field': 'change',
            'order': 'desc',
            'type': 'number',
          },
          'item_template': {
            'type': 'Row',
            'justify': 'between',
            'children': [
              {'type': 'Text', 'value': r'{{$.name}}', 'weight': 'semibold'},
              {
                'type': 'Badge',
                'value': r'{{$.change}}',
                'tone_by_sign': 'red_up',
              },
            ],
          },
        },
      });

      final entities = [
        AppEntity(
          entityId: 'w_low',
          appId: 'watchlist',
          title: '标的C',
          status: '关注',
          creatorId: store.actorId,
          fields: const {'name': '标的C', 'change': '-3.89%'},
        ),
        AppEntity(
          entityId: 'w_mid',
          appId: 'watchlist',
          title: '标的B',
          status: '关注',
          creatorId: store.actorId,
          fields: const {'name': '标的B', 'change': '-3.86%'},
        ),
        AppEntity(
          entityId: 'w_high',
          appId: 'watchlist',
          title: '标的A',
          status: '关注',
          creatorId: store.actorId,
          fields: const {'name': '标的A', 'change': '+0.51%'},
        ),
      ];

      final baseRoom = store.rooms['room_team_dev']!;
      final customRoom = baseRoom.copyWith(
        apps: {'watchlist': spec},
        entities: {'watchlist': entities},
      );
      store.rooms['room_team_dev'] = customRoom;
      store.selectRoom('room_team_dev');
      store.openAppDrawer('watchlist');

      await tester.pumpWidget(buildDrawerHarness(store, customRoom));
      await tester.pumpAndSettle();

      final yHigh = tester.getTopLeft(find.text('+0.51%')).dy;
      final yMid = tester.getTopLeft(find.text('-3.86%')).dy;
      final yLow = tester.getTopLeft(find.text('-3.89%')).dy;

      expect(yHigh, lessThan(yMid));
      expect(yMid, lessThan(yLow));
    });

    testWidgets('hides expired AppEntity while keeping active entities visible', (
      WidgetTester tester,
    ) async {
      final store = createSeededTestStore();
      final spec = AppSpec.fromJson({
        'app_id': 'ttl-board',
        'name': '限时看板',
        'runtime': 'declarative',
        'version': 1,
        'fields': [
          {'key': 'title', 'label': '标题', 'type': 'string', 'required': true},
        ],
        'fsm': {
          'initial': 'open',
          'states': ['open'],
        },
        'surface': {
          'layout': 'card_list',
          'primary_title_field': 'title',
        },
      });
      final now = DateTime.now().millisecondsSinceEpoch;
      final entities = [
        AppEntity(
          entityId: 'ent_expired',
          appId: 'ttl-board',
          title: '昨日已过期条目',
          status: 'open',
          creatorId: store.actorId,
          expiresAtMs: now - 5000,
        ),
        AppEntity(
          entityId: 'ent_active',
          appId: 'ttl-board',
          title: '今日有效条目',
          status: 'open',
          creatorId: store.actorId,
          expiresAtMs: now + 3600000,
        ),
      ];

      final baseRoom = store.rooms['room_team_dev']!;
      final customRoom = baseRoom.copyWith(
        apps: {'ttl-board': spec},
        entities: {'ttl-board': entities},
      );
      store.rooms['room_team_dev'] = customRoom;
      store.selectRoom('room_team_dev');
      store.openAppDrawer('ttl-board');

      await tester.pumpWidget(buildDrawerHarness(store, customRoom));
      await tester.pumpAndSettle();

      expect(find.text('今日有效条目'), findsOneWidget);
      expect(find.text('昨日已过期条目'), findsNothing);
    });
  });
}
