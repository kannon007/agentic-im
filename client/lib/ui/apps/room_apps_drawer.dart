import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../services/web_media.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import 'external_web_embed.dart';

String _csvEscape(String value) {
  final normalized = value.replaceAll('\r\n', '\n').replaceAll('\r', '\n');
  if (normalized.contains(',') ||
      normalized.contains('"') ||
      normalized.contains('\n')) {
    return '"${normalized.replaceAll('"', '""')}"';
  }
  return normalized;
}

String _mdEscape(String value) {
  return value
      .replaceAll('\r\n', ' ')
      .replaceAll('\n', ' ')
      .replaceAll('|', r'\|')
      .trim();
}

/// Formats [entities] for a declarative [app] as clean RFC 4180 CSV (without BOM;
/// callers may prepend `\uFEFF` for Excel UTF-8 compatibility).
String formatAppEntitiesCsv(AppSpec app, List<AppEntity> entities) {
  final buf = StringBuffer()
    ..writeln('ID,标题,状态,创建人,备注,版本,来源消息序号');
  for (final e in entities) {
    final creator = e.creatorName.isNotEmpty ? e.creatorName : e.creatorId;
    buf.writeln(
      [
        _csvEscape(e.entityId),
        _csvEscape(e.title),
        _csvEscape(e.status),
        _csvEscape(creator),
        _csvEscape(e.meta),
        '${e.version}',
        e.sourceSeq?.toString() ?? '',
      ].join(','),
    );
  }
  return buf.toString();
}

/// Formats [entities] for a declarative [app] as a clean Markdown table.
String formatAppEntitiesMarkdown(AppSpec app, List<AppEntity> entities) {
  final buf = StringBuffer()
    ..writeln('# ${app.name} (v${app.version})')
    ..writeln()
    ..writeln('| 标题 | 状态 | 创建人 | 备注 |')
    ..writeln('| --- | --- | --- | --- |');
  for (final e in entities) {
    final creator = e.creatorName.isNotEmpty ? e.creatorName : e.creatorId;
    buf.writeln(
      '| ${_mdEscape(e.title)} | ${_mdEscape(e.status)} | ${_mdEscape(creator)} | ${_mdEscape(e.meta)} |',
    );
  }
  return buf.toString();
}

/// Multi-app drawer supporting both `declarative` AppSpec views and sandboxed
/// `external_web` hosted app views, with top-level Multi-App Tab Strip strictly
/// above the active app header and zero duplicate close buttons.
class RoomAppsDrawer extends StatefulWidget {
  const RoomAppsDrawer({
    super.key,
    required this.store,
    required this.room,
  });

  final AppStore store;
  final RoomState room;

  @override
  State<RoomAppsDrawer> createState() => _RoomAppsDrawerState();
}

class _RoomAppsDrawerState extends State<RoomAppsDrawer> {
  final TextEditingController _addTitleCtrl = TextEditingController();
  final TextEditingController _editTitleCtrl = TextEditingController();

  @override
  void dispose() {
    _addTitleCtrl.dispose();
    _editTitleCtrl.dispose();
    super.dispose();
  }

  String _computeAppDesc(RoomState r, AppSpec app) {
    final names = app.writerBots
        .map((id) => widget.store.findBot(id))
        .where((b) => b != null)
        .map((b) => '「${b!.name}」')
        .toList();
    if (names.isNotEmpty) {
      final extra =
          app.appId == 'secondhand-board' ? ' · 仅原发布者可标已出' : '';
      return '已授权 ${names.join('、')} 从聊天自动整理$extra';
    }
    return '暂未授权自动写入 Bot，可右键或点击消息手动收录';
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final room = widget.room;
    final app = store.activeAppId != null ? room.apps[store.activeAppId] : null;
    if (app == null) {
      return const SizedBox.shrink();
    }

    final admin = room.isAdmin(store.actorId);
    final appsList = room.apps.values.toList();
    final hasTopTabs = appsList.length >= 2;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (hasTopTabs)
          _DrawerMultiAppTabStrip(
            apps: appsList,
            room: room,
            activeAppId: app.appId,
            showAdminShortcut: admin && room.type == RoomType.group,
            onSelectApp: store.openAppDrawer,
            onOpenGroupSettings: store.openGroupSettingsDrawer,
            onClose: store.closeDrawer,
          ),
        if (app.isExternalWeb)
          Expanded(
            child: _ExternalWebAppBody(
              store: store,
              room: room,
              app: app,
              admin: admin,
              showCloseButton: !hasTopTabs,
            ),
          )
        else
          Expanded(
            child: _DeclarativeAppBody(
              store: store,
              room: room,
              app: app,
              admin: admin,
              showCloseButton: !hasTopTabs,
              descText: _computeAppDesc(room, app),
              addTitleCtrl: _addTitleCtrl,
              editTitleCtrl: _editTitleCtrl,
            ),
          ),
      ],
    );
  }
}

class _DrawerMultiAppTabStrip extends StatelessWidget {
  const _DrawerMultiAppTabStrip({
    required this.apps,
    required this.room,
    required this.activeAppId,
    required this.showAdminShortcut,
    required this.onSelectApp,
    required this.onOpenGroupSettings,
    required this.onClose,
  });

  final List<AppSpec> apps;
  final RoomState room;
  final String activeAppId;
  final bool showAdminShortcut;
  final void Function(String appId) onSelectApp;
  final VoidCallback onOpenGroupSettings;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.fromLTRB(10, 0, 8, 0),
      decoration: const BoxDecoration(
        color: AppColors.bgSidebar,
        border: Border(
          bottom: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      child: Row(
        children: [
          Expanded(
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Row(
                children: apps.map((a) {
                  final active = a.appId == activeAppId;
                  final count = (room.entities[a.appId] ?? const []).length;
                  return InkWell(
                    onTap: () => onSelectApp(a.appId),
                    child: Container(
                      padding: const EdgeInsets.fromLTRB(2, 11, 2, 9),
                      margin: const EdgeInsets.only(right: 12),
                      decoration: BoxDecoration(
                        border: Border(
                          bottom: BorderSide(
                            width: 2,
                            color: active
                                ? AppColors.bubbleSelf
                                : Colors.transparent,
                          ),
                        ),
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          LinearIcon(
                            appLinearIconForKey(a.icon),
                            size: 13,
                            color: active
                                ? AppColors.bubbleSelf
                                : AppColors.textSecondary,
                          ),
                          const SizedBox(width: 4),
                          Text(
                            a.name,
                            style: TextStyle(
                              fontSize: 12.5,
                              fontWeight:
                                  active ? FontWeight.w700 : FontWeight.w600,
                              color: active
                                  ? AppColors.bubbleSelf
                                  : AppColors.textSecondary,
                            ),
                          ),
                          const SizedBox(width: 3),
                          if (a.isExternalWeb)
                            Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 5,
                                vertical: 1,
                              ),
                              decoration: BoxDecoration(
                                color: AppColors.agentTint,
                                borderRadius: BorderRadius.circular(99),
                              ),
                              child: const Text(
                                '外部',
                                style: TextStyle(
                                  fontSize: 10,
                                  fontWeight: FontWeight.w700,
                                  color: AppColors.agentAccent,
                                ),
                              ),
                            )
                          else
                            Container(
                              padding: const EdgeInsets.symmetric(
                                horizontal: 5,
                                vertical: 1,
                              ),
                              decoration: BoxDecoration(
                                color: active
                                    ? const Color(0xFFDBEAFE)
                                    : const Color(0xFFEEF0F3),
                                borderRadius: BorderRadius.circular(99),
                              ),
                              child: Text(
                                '$count',
                                style: TextStyle(
                                  fontSize: 10.5,
                                  fontWeight: FontWeight.w700,
                                  color: active
                                      ? AppColors.bubbleSelf
                                      : AppColors.textSecondary,
                                ),
                              ),
                            ),
                        ],
                      ),
                    ),
                  );
                }).toList(),
              ),
            ),
          ),
          if (showAdminShortcut) ...[
            _DrawerMiniButton(
              label: '+',
              tooltip: '添加或管理群应用',
              onTap: onOpenGroupSettings,
            ),
            const SizedBox(width: 4),
          ],
          _DrawerMiniIconButton(
            icon: LinearIconKind.close,
            tooltip: '关闭',
            onTap: onClose,
          ),
        ],
      ),
    );
  }
}

class _DeclarativeAppBody extends StatelessWidget {
  const _DeclarativeAppBody({
    required this.store,
    required this.room,
    required this.app,
    required this.admin,
    required this.showCloseButton,
    required this.descText,
    required this.addTitleCtrl,
    required this.editTitleCtrl,
  });

  final AppStore store;
  final RoomState room;
  final AppSpec app;
  final bool admin;
  final bool showCloseButton;
  final String descText;
  final TextEditingController addTitleCtrl;
  final TextEditingController editTitleCtrl;

  @override
  Widget build(BuildContext context) {
    final items = room.entities[app.appId] ?? const <AppEntity>[];
    final effectiveFilter = (store.activeAppFilter != '全部' &&
            !items.any((i) => i.status == store.activeAppFilter))
        ? '全部'
        : store.activeAppFilter;
    final visible = effectiveFilter == '全部'
        ? items
        : items.where((i) => i.status == effectiveFilter).toList();

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 10),
          decoration: const BoxDecoration(
            color: AppColors.bgApp,
            border: Border(
              bottom: BorderSide(color: AppColors.borderHairline),
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            LinearIcon(
                              appLinearIconForKey(app.icon),
                              size: 15,
                              color: AppColors.textPrimary,
                            ),
                            const SizedBox(width: 5),
                            Flexible(
                              child: Text(
                                app.name,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 15,
                                  fontWeight: FontWeight.w700,
                                  color: AppColors.textPrimary,
                                ),
                              ),
                            ),
                            const SizedBox(width: 5),
                            Text(
                              'v${app.version}',
                              style: const TextStyle(
                                fontSize: 11,
                                fontWeight: FontWeight.w600,
                                color: AppColors.textMuted,
                              ),
                            ),
                          ],
                        ),
                        const SizedBox(height: 3),
                        Text(
                          descText,
                          style: const TextStyle(
                            fontSize: 11,
                            color: AppColors.textSecondary,
                            height: 1.4,
                          ),
                        ),
                      ],
                    ),
                  ),
                  const SizedBox(width: 8),
                  Wrap(
                    spacing: 6,
                    children: [
                      if (app.version > 1 && admin)
                        _DrawerMiniButton(
                          label: '回滚上版',
                          onTap: () => store.rollbackAppVersion(app.appId),
                        ),
                      _DrawerMiniButton(
                        label: '+ 记一条',
                        primary: true,
                        onTap: store.toggleAddEntityForm,
                      ),
                      _DrawerMiniButton(
                        label: '撤销',
                        onTap: () => store.undoAppPatch(app.appId),
                      ),
                      if (showCloseButton)
                        _DrawerMiniIconButton(
                          icon: LinearIconKind.close,
                          tooltip: '关闭',
                          onTap: store.closeDrawer,
                        ),
                    ],
                  ),
                ],
              ),
              const SizedBox(height: 8),
              Wrap(
                spacing: 6,
                runSpacing: 6,
                children: [
                  _DrawerMiniButton(
                    label: '导出 CSV',
                    icon: LinearIconKind.download,
                    onTap: () {
                      final csv = formatAppEntitiesCsv(app, items);
                      final bytes = Uint8List.fromList(
                        utf8.encode('\uFEFF$csv'),
                      );
                      triggerBrowserDownload(
                        bytes,
                        '${app.appId}_export.csv',
                        'text/csv;charset=utf-8',
                      );
                      store.showToast('已导出 ${app.name} CSV（${items.length} 条）');
                    },
                  ),
                  _DrawerMiniButton(
                    label: '导出 Markdown',
                    icon: LinearIconKind.download,
                    onTap: () {
                      final md = formatAppEntitiesMarkdown(app, items);
                      final bytes = Uint8List.fromList(utf8.encode(md));
                      triggerBrowserDownload(
                        bytes,
                        '${app.appId}_export.md',
                        'text/markdown;charset=utf-8',
                      );
                      store.showToast(
                        '已导出 ${app.name} Markdown（${items.length} 条）',
                      );
                    },
                  ),
                ],
              ),
            ],
          ),
        ),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 10),
          decoration: const BoxDecoration(
            color: AppColors.bgApp,
            border: Border(
              bottom: BorderSide(color: AppColors.borderHairline),
            ),
          ),
          child: SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(
              children: app.states.map((st) {
                final cnt = st == '全部'
                    ? items.length
                    : items.where((i) => i.status == st).length;
                if (st != '全部' && cnt == 0) return const SizedBox.shrink();
                final active = effectiveFilter == st;
                return Padding(
                  padding: const EdgeInsets.only(right: 6),
                  child: InkWell(
                    onTap: () => store.setAppFilter(st),
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 11,
                        vertical: 5,
                      ),
                      decoration: BoxDecoration(
                        color: active
                            ? AppColors.textPrimary
                            : AppColors.surfaceInput,
                        borderRadius: BorderRadius.circular(AppRadii.pill),
                      ),
                      child: Text(
                        '$st $cnt',
                        style: TextStyle(
                          fontSize: 12,
                          fontWeight: FontWeight.w600,
                          color:
                              active ? Colors.white : AppColors.textSecondary,
                        ),
                      ),
                    ),
                  ),
                );
              }).toList(),
            ),
          ),
        ),
        Expanded(
          child: ColoredBox(
            color: AppColors.bgSidebar,
            child: ListView(
              padding: const EdgeInsets.all(14),
              children: [
                if (store.showAddEntityForm)
                  Container(
                    margin: const EdgeInsets.only(bottom: 10),
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: AppColors.bgApp,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Text(
                          '手动添加到「${app.name}」',
                          style: const TextStyle(
                            fontSize: 12,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        const SizedBox(height: 8),
                        TextField(
                          controller: addTitleCtrl,
                          style: const TextStyle(fontSize: 13),
                          decoration: const InputDecoration(
                            hintText: '输入内容标题...',
                          ),
                        ),
                        const SizedBox(height: 8),
                        Row(
                          mainAxisAlignment: MainAxisAlignment.end,
                          children: [
                            _DrawerMiniButton(
                              label: '取消',
                              onTap: store.toggleAddEntityForm,
                            ),
                            const SizedBox(width: 6),
                            _DrawerMiniButton(
                              label: '保存',
                              primary: true,
                              onTap: () {
                                final title = addTitleCtrl.text;
                                addTitleCtrl.clear();
                                store.createManualEntity(app.appId, title);
                              },
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                if (visible.isEmpty)
                  const Padding(
                    padding: EdgeInsets.symmetric(vertical: 42, horizontal: 16),
                    child: Text(
                      '暂无条目\n可由群主授权的 Bot 自动整理，或点击上方「+ 记一条」',
                      textAlign: TextAlign.center,
                      style: TextStyle(
                        fontSize: 12.5,
                        color: AppColors.textMuted,
                        height: 1.6,
                      ),
                    ),
                  )
                else
                  ...visible.map((item) {
                    return _EntityCard(
                      store: store,
                      room: room,
                      app: app,
                      item: item,
                      editTitleCtrl: editTitleCtrl,
                    );
                  }),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

class _EntityCard extends StatelessWidget {
  const _EntityCard({
    required this.store,
    required this.room,
    required this.app,
    required this.item,
    required this.editTitleCtrl,
  });

  final AppStore store;
  final RoomState room;
  final AppSpec app;
  final AppEntity item;
  final TextEditingController editTitleCtrl;

  @override
  Widget build(BuildContext context) {
    final isDone = item.status == '已出' ||
        item.status == '已完成' ||
        item.status == '已结清' ||
        item.status == '已截止';
    final isWarn = item.status.contains('确认');
    final statusBg = isWarn
        ? AppColors.gateTint
        : (isDone ? AppColors.surfaceInput : AppColors.agentTint);
    final statusFg = isWarn
        ? AppColors.gateAccent
        : (isDone ? AppColors.textSecondary : AppColors.agentAccent);

    final isEditing = store.editingEntityId == item.entityId;
    final canEdit =
        item.creatorId == store.actorId || room.isAdmin(store.actorId);

    final actionBtns = <Widget>[];
    if (app.appId == 'secondhand-board') {
      if (item.status == '在售') {
        actionBtns.addAll([
          _DrawerMiniButton(
            label: '预订',
            onTap: () =>
                store.transitionEntity(app.appId, item.entityId, '已预订'),
          ),
          _DrawerMiniButton(
            label: '标为已出',
            onTap: () =>
                store.transitionEntity(app.appId, item.entityId, '已出'),
          ),
        ]);
      } else if (item.status == '已预订') {
        actionBtns.addAll([
          _DrawerMiniButton(
            label: '取消预订',
            onTap: () =>
                store.transitionEntity(app.appId, item.entityId, '在售'),
          ),
          _DrawerMiniButton(
            label: '标为已出',
            onTap: () =>
                store.transitionEntity(app.appId, item.entityId, '已出'),
          ),
        ]);
      }
    } else if (app.states.length >= 2) {
      final terminal = app.states.last;
      if (item.status != terminal) {
        actionBtns.add(
          _DrawerMiniButton(
            label: '标$terminal',
            onTap: () =>
                store.transitionEntity(app.appId, item.entityId, terminal),
          ),
        );
      }
    }

    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.fromLTRB(13, 12, 13, 12),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x0F0F172A),
            blurRadius: 2,
            offset: Offset(0, 1),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                decoration: BoxDecoration(
                  color: statusBg,
                  borderRadius: BorderRadius.circular(AppRadii.pill),
                ),
                child: Text(
                  item.status,
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w700,
                    color: statusFg,
                  ),
                ),
              ),
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (canEdit && !isEditing)
                    GestureDetector(
                      onTap: () {
                        editTitleCtrl.text = item.title;
                        store.startEditEntity(item.entityId);
                      },
                      child: const Text(
                        '编辑',
                        style: TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w500,
                          color: AppColors.textMuted,
                        ),
                      ),
                    ),
                  if (item.sourceSeq != null) ...[
                    const SizedBox(width: 8),
                    GestureDetector(
                      onTap: () => store.jumpToMessage(item.sourceSeq!),
                      child: const Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(
                            '定位原对话',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: AppColors.bubbleSelf,
                            ),
                          ),
                          SizedBox(width: 3),
                          LinearIcon(
                            LinearIconKind.externalLink,
                            size: 11,
                            color: AppColors.bubbleSelf,
                          ),
                        ],
                      ),
                    ),
                  ],
                ],
              ),
            ],
          ),
          const SizedBox(height: 6),
          if (isEditing) ...[
            TextField(
              controller: editTitleCtrl,
              autofocus: true,
              style: const TextStyle(fontSize: 13),
              decoration: const InputDecoration(
                hintText: '修改内容标题...',
              ),
            ),
            const SizedBox(height: 6),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                _DrawerMiniButton(
                  label: '取消',
                  onTap: store.cancelEditEntity,
                ),
                const SizedBox(width: 6),
                _DrawerMiniButton(
                  label: '保存',
                  primary: true,
                  onTap: () => store.saveEditEntity(
                    app.appId,
                    item.entityId,
                    editTitleCtrl.text,
                  ),
                ),
              ],
            ),
          ] else
            Text(
              item.title,
              style: const TextStyle(
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
                color: AppColors.textPrimary,
                height: 1.45,
              ),
            ),
          if (app.extraFields.isNotEmpty) ...[
            const SizedBox(height: 6),
            Wrap(
              spacing: 5,
              runSpacing: 4,
              children: app.extraFields
                  .map(
                    (f) => Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 6,
                        vertical: 2,
                      ),
                      decoration: BoxDecoration(
                        color: AppColors.surfaceInput,
                        borderRadius: BorderRadius.circular(5),
                      ),
                      child: Text(
                        f,
                        style: const TextStyle(
                          fontSize: 10.5,
                          color: AppColors.textSecondary,
                        ),
                      ),
                    ),
                  )
                  .toList(),
            ),
          ],
          const SizedBox(height: 8),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Expanded(
                child: Text(
                  item.meta,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 11,
                    color: AppColors.textSecondary,
                  ),
                ),
              ),
              if (actionBtns.isNotEmpty)
                Wrap(spacing: 5, children: actionBtns),
            ],
          ),
        ],
      ),
    );
  }
}

class _ExternalWebAppBody extends StatelessWidget {
  const _ExternalWebAppBody({
    required this.store,
    required this.room,
    required this.app,
    required this.admin,
    required this.showCloseButton,
  });

  final AppStore store;
  final RoomState room;
  final AppSpec app;
  final bool admin;
  final bool showCloseButton;

  @override
  Widget build(BuildContext context) {
    final ext = app.externalWeb;
    final originLabel = ext?.originLabel ?? '外部站点';
    final url = ext?.url ?? '';
    final allowLanHttp = ext?.allowLanHttp ?? false;
    final extCtx = store.externalWebContexts['${room.roomId}::${app.appId}'];
    final nowSec = DateTime.now().millisecondsSinceEpoch ~/ 1000;
    final remainingSec =
        extCtx != null && extCtx.expiresAt > nowSec
            ? extCtx.expiresAt - nowSec
            : null;
    final ttlLabel = extCtx == null
        ? 'TTL 300s'
        : (remainingSec != null ? 'TTL ${remainingSec}s' : '上下文已过期');

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 10),
          decoration: const BoxDecoration(
            color: AppColors.bgApp,
            border: Border(
              bottom: BorderSide(color: AppColors.borderHairline),
            ),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.link,
                          size: 14,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 6),
                        Flexible(
                          child: Text(
                            app.name,
                            style: const TextStyle(
                              fontSize: 15,
                              fontWeight: FontWeight.w700,
                              color: AppColors.textPrimary,
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Wrap(
                      spacing: 6,
                      runSpacing: 4,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const LinearIcon(
                              LinearIconKind.link,
                              size: 12,
                              color: AppColors.agentAccent,
                            ),
                            const SizedBox(width: 4),
                            Flexible(
                              child: Text(
                                '外部托管 · $originLabel · v${app.version}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                  color: AppColors.agentAccent,
                                ),
                              ),
                            ),
                          ],
                        ),
                        Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 6,
                            vertical: 1,
                          ),
                          decoration: BoxDecoration(
                            color: AppColors.agentTint,
                            borderRadius: BorderRadius.circular(AppRadii.pill),
                            border: Border.all(color: AppColors.agentBorder),
                          ),
                          child: Text(
                            ttlLabel,
                            style: const TextStyle(
                              fontSize: 10,
                              fontWeight: FontWeight.w600,
                              color: AppColors.agentAccent,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _DrawerMiniButton(
                    label: '外部打开',
                    icon: LinearIconKind.externalLink,
                    onTap: () async {
                      await store.mintExternalWebContext(app.appId);
                      final latestCtx = store
                          .externalWebContexts['${room.roomId}::${app.appId}'];
                      final safeUrl = buildSafeExternalWebUrl(
                        url,
                        allowLanHttp: allowLanHttp,
                        webContextToken: latestCtx?.token,
                      );
                      if (safeUrl == null) {
                        store.showToast(
                          '安全拦截：外部应用链接协议不受信任',
                          isWarn: true,
                        );
                        return;
                      }
                      openExternalWebWindow(safeUrl);
                      store.showToast(
                        '将在独立沙箱窗口打开 $originLabel（仅带短效签名群上下文）',
                      );
                    },
                  ),
                  if (showCloseButton) ...[
                    const SizedBox(width: 6),
                    _DrawerMiniIconButton(
                      icon: LinearIconKind.close,
                      tooltip: '关闭',
                      onTap: store.closeDrawer,
                    ),
                  ],
                ],
              ),
            ],
          ),
        ),
        Expanded(
          child: ColoredBox(
            color: AppColors.bgSidebar,
            child: ListView(
              padding: const EdgeInsets.all(14),
              children: [
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: AppColors.agentTint,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(color: AppColors.agentBorder),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Row(
                        children: [
                          LinearIcon(
                            LinearIconKind.lock,
                            size: 13,
                            color: AppColors.agentAccent,
                          ),
                          SizedBox(width: 5),
                          Text(
                            '隔离沙箱容器运行中',
                            style: TextStyle(
                              fontSize: 12,
                              fontWeight: FontWeight.w700,
                              color: AppColors.agentAccent,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(
                        '平台不托管此应用源码；仅传入当前群最小签名身份（${store.currentUser.shortName} · ${admin ? '管理员' : '成员'}），不包含主账号凭证，也无法读取其他群聊。',
                        style: const TextStyle(
                          fontSize: 11.5,
                          color: AppColors.textSecondary,
                          height: 1.5,
                        ),
                      ),
                      if (extCtx != null) ...[
                        const SizedBox(height: 6),
                        Text(
                          '已签发短效上下文：$ttlLabel · claims=${extCtx.claims.keys.join(',')}',
                          style: const TextStyle(
                            fontSize: 10.5,
                            fontWeight: FontWeight.w600,
                            color: AppColors.agentAccent,
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
                if (app.pendingWritebackConfirm) ...[
                  const SizedBox(height: 10),
                  Container(
                    padding: const EdgeInsets.all(12),
                    decoration: BoxDecoration(
                      color: const Color(0xFFFFFDF7),
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: AppColors.gateBorder),
                    ),
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        const Text(
                          '确认外部应用请求发言',
                          style: TextStyle(
                            fontSize: 12.5,
                            fontWeight: FontWeight.w700,
                          ),
                        ),
                        const SizedBox(height: 4),
                        Text(
                          '「$originLabel」请求以你的名义向本群发送：已标记本周露营集合点（北岸草坪 3 号营位）。',
                          style: const TextStyle(
                            fontSize: 12,
                            color: AppColors.textSecondary,
                          ),
                        ),
                        const SizedBox(height: 8),
                        Row(
                          mainAxisAlignment: MainAxisAlignment.end,
                          children: [
                            _DrawerMiniButton(
                              label: '取消',
                              onTap: () =>
                                  store.cancelExternalWebWriteback(app.appId),
                            ),
                            const SizedBox(width: 6),
                            _DrawerMiniButton(
                              label: '确认发送到群聊',
                              primary: true,
                              onTap: () =>
                                  store.confirmExternalWebWriteback(app.appId),
                            ),
                          ],
                        ),
                      ],
                    ),
                  ),
                ],
                const SizedBox(height: 10),
                Container(
                  decoration: BoxDecoration(
                    color: AppColors.bgApp,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(color: AppColors.borderHairline),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 12,
                          vertical: 8,
                        ),
                        decoration: const BoxDecoration(
                          color: Color(0xFFF8FAFC),
                          borderRadius: BorderRadius.vertical(
                            top: Radius.circular(12),
                          ),
                          border: Border(
                            bottom: BorderSide(color: AppColors.borderHairline),
                          ),
                        ),
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            Expanded(
                              child: Text(
                                url,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 11,
                                  color: AppColors.textSecondary,
                                ),
                              ),
                            ),
                            const Text(
                              '外部站点',
                              style: TextStyle(
                                fontSize: 11,
                                color: AppColors.textSecondary,
                              ),
                            ),
                          ],
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.all(14),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            ExternalWebEmbed(
                              url: url,
                              originLabel: originLabel,
                              allowLanHttp: allowLanHttp,
                              webContextToken: extCtx?.token,
                              height: 260,
                            ),
                            const SizedBox(height: 10),
                            Row(
                              mainAxisAlignment: MainAxisAlignment.spaceBetween,
                              children: [
                                const Flexible(
                                  child: Text(
                                    '沙箱隔离 · 仅带短效上下文',
                                    style: TextStyle(
                                      fontSize: 12,
                                      color: AppColors.textSecondary,
                                    ),
                                  ),
                                ),
                                _DrawerMiniButton(
                                  label: '请求向群里发一条消息',
                                  onTap: () => store
                                      .requestExternalWebWriteback(app.appId),
                                ),
                              ],
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

class _DrawerMiniButton extends StatelessWidget {
  const _DrawerMiniButton({
    required this.label,
    required this.onTap,
    this.primary = false,
    this.tooltip,
    this.icon,
  });

  final String label;
  final VoidCallback onTap;
  final bool primary;
  final String? tooltip;
  final LinearIconKind? icon;

  @override
  Widget build(BuildContext context) {
    final child = InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
        decoration: BoxDecoration(
          color: primary ? AppColors.pillActiveBg : AppColors.surfaceSubtle,
          borderRadius: BorderRadius.circular(AppRadii.pill),
          border: Border.all(
            color: primary
                ? AppColors.pillActiveBorder
                : AppColors.borderHairline,
          ),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              label,
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w600,
                color: primary ? AppColors.bubbleSelf : AppColors.textSecondary,
              ),
            ),
            if (icon != null) ...[
              const SizedBox(width: 4),
              LinearIcon(
                icon!,
                size: 11,
                color: primary ? AppColors.bubbleSelf : AppColors.textSecondary,
              ),
            ],
          ],
        ),
      ),
    );
    return tooltip != null ? Tooltip(message: tooltip!, child: child) : child;
  }
}

class _DrawerMiniIconButton extends StatelessWidget {
  const _DrawerMiniIconButton({
    required this.icon,
    required this.tooltip,
    required this.onTap,
  });

  final LinearIconKind icon;
  final String tooltip;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(AppRadii.pill),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
          decoration: BoxDecoration(
            color: AppColors.surfaceSubtle,
            borderRadius: BorderRadius.circular(AppRadii.pill),
            border: Border.all(color: AppColors.borderHairline),
          ),
          child: LinearIcon(icon, size: 13, color: AppColors.textSecondary),
        ),
      ),
    );
  }
}

// Fix dart syntax typo (`===` -> `==`) checked right away in Dart analyzer!
