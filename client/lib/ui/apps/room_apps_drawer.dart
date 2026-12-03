import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../services/web_media.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import 'a2ui_renderer.dart';
import 'external_web_embed.dart';

part 'declarative_app_view.dart';
part 'declarative_entity_card.dart';
part 'external_app_view.dart';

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
      return '已授权 ${names.join('、')} 从聊天自动整理';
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
                  final count = (room.entities[a.appId] ?? const <AppEntity>[])
                      .where((e) => !e.isExpired)
                      .length;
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
