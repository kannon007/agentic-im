part of 'room_apps_drawer.dart';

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
    final items = (room.entities[app.appId] ?? const <AppEntity>[])
        .where((e) => !e.isExpired)
        .toList();
    final effectiveFilter = (store.activeAppFilter != '全部' &&
            !items.any(
              (i) => _resolveEntityGroupValue(app, i) == store.activeAppFilter,
            ))
        ? '全部'
        : store.activeAppFilter;
    final filtered = effectiveFilter == '全部'
        ? items
        : items
            .where((i) => _resolveEntityGroupValue(app, i) == effectiveFilter)
            .toList();
    final visible = _sortAppEntities(app, filtered);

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
                    : items
                        .where((i) => _resolveEntityGroupValue(app, i) == st)
                        .length;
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
                      key: ValueKey('${app.appId}::${item.entityId}'),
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

final RegExp _drawerExplicitSignedNum =
    RegExp(r'([+\-\u2212])\s*(\d+(?:,\d+)*(?:\.\d+)?)');
final RegExp _drawerUnsignedNum = RegExp(r'(\d+(?:,\d+)*(?:\.\d+)?)');

double? _parseSortableNumber(dynamic raw) {
  if (raw == null) return null;
  if (raw is num) return raw.toDouble();
  final text = raw.toString().trim();
  if (text.isEmpty) return null;

  final explicit = _drawerExplicitSignedNum.firstMatch(text);
  if (explicit != null) {
    final sign = explicit.group(1) ?? '';
    final numPart = (explicit.group(2) ?? '').replaceAll(',', '');
    final mag = double.tryParse(numPart);
    if (mag != null) {
      return (sign == '-' || sign == '\u2212') ? -mag : mag;
    }
  }

  final unsigned = _drawerUnsignedNum.firstMatch(text);
  if (unsigned != null) {
    final numPart = (unsigned.group(1) ?? '').replaceAll(',', '');
    return double.tryParse(numPart);
  }
  return null;
}

dynamic _resolveSortableFieldValue(AppSpec app, AppEntity item, String field) {
  if (item.fields.containsKey(field)) return item.fields[field];
  switch (field) {
    case 'title':
      return _resolveEntityTitle(app, item);
    case 'status':
      return _resolveEntityGroupValue(app, item);
    case 'source_seq':
      return item.sourceSeq;
    case 'updated_at_ms':
      return item.updatedAtMs;
    case 'creator_name':
      return item.creatorName;
    default:
      return null;
  }
}

List<AppEntity> _sortAppEntities(AppSpec app, List<AppEntity> source) {
  final field = app.sortByField?.trim() ?? '';
  if (field.isEmpty || source.length <= 1) return source;
  final asc = app.sortByOrder.toLowerCase() == 'asc';
  final isNumber = app.sortByType.toLowerCase() == 'number';

  final sorted = List<AppEntity>.from(source);
  sorted.sort((a, b) {
    final rawA = _resolveSortableFieldValue(app, a, field);
    final rawB = _resolveSortableFieldValue(app, b, field);
    if (isNumber) {
      final numA = _parseSortableNumber(rawA);
      final numB = _parseSortableNumber(rawB);
      if (numA == null && numB == null) return 0;
      if (numA == null) return 1;
      if (numB == null) return -1;
      return asc ? numA.compareTo(numB) : numB.compareTo(numA);
    }
    final strA = _formatEntityFieldValue(rawA);
    final strB = _formatEntityFieldValue(rawB);
    if (strA.isEmpty && strB.isEmpty) return 0;
    if (strA.isEmpty) return 1;
    if (strB.isEmpty) return -1;
    return asc ? strA.compareTo(strB) : strB.compareTo(strA);
  });
  return sorted;
}

void _handleTemplateBotAction(
  AppStore store,
  AppSpec app,
  AppEntity item,
  String name,
  Map<String, dynamic> payload,
) {
  final candidateIds = <String>[...app.writerBots, ...app.maintainerBots];
  BotAccount? targetBot;
  for (final id in candidateIds) {
    final found = store.findBot(id);
    if (found != null) {
      targetBot = found;
      break;
    }
  }
  if (targetBot == null) {
    store.showToast('该群应用未绑定可执行的 Bot', isWarn: true);
    return;
  }
  final title = _resolveEntityTitle(app, item);
  final suffix = payload.isNotEmpty ? ' ${jsonEncode(payload)}' : '';
  final messageText = '@${targetBot.name} [${app.appId}:$name] $title$suffix';
  store.sendMessage(messageText);
  store.showToast('已向 ${targetBot.name} 发送「$name」指令');
}

String _resolveEntityTitle(AppSpec app, AppEntity item) {
  final primaryVal = item.fields[app.primaryTitleField];
  if (primaryVal != null) {
    final text = primaryVal.toString().trim();
    if (text.isNotEmpty) return text;
  }
  return item.title;
}

String _resolveEntityGroupValue(AppSpec app, AppEntity item) {
  final status = item.status.trim();
  if (status.isNotEmpty) return status;
  if (app.groupByField != 'status') {
    final groupVal = item.fields[app.groupByField];
    if (groupVal != null) {
      final text = groupVal.toString().trim();
      if (text.isNotEmpty) return text;
    }
  }
  return item.status;
}

String _formatEntityFieldValue(dynamic raw) {
  if (raw == null) return '';
  if (raw is List) {
    return raw
        .map((e) => e?.toString().trim() ?? '')
        .where((s) => s.isNotEmpty)
        .join(', ');
  }
  return raw.toString().trim();
}

class _ResolvedDisplayField {
  const _ResolvedDisplayField({
    required this.key,
    required this.label,
    required this.formattedValue,
  });

  final String key;
  final String label;
  final String formattedValue;
}

List<_ResolvedDisplayField> _resolveDisplayFields(
  AppSpec app,
  AppEntity item,
) {
  final orderedKeys = <String>[];
  final seen = <String>{};
  if (app.badgeFields.isNotEmpty) {
    for (final k in app.badgeFields) {
      final key = k.trim();
      if (key.isEmpty || !seen.add(key)) continue;
      orderedKeys.add(key);
    }
  } else {
    final excluded = <String>{
      app.primaryTitleField,
      app.groupByField,
      'title',
      'status',
    };
    void addKey(String key) {
      if (key.isEmpty || excluded.contains(key) || !seen.add(key)) return;
      orderedKeys.add(key);
    }

    for (final k in app.fieldOrder) {
      addKey(k);
    }
    for (final k in item.fields.keys) {
      addKey(k);
    }
  }

  final result = <_ResolvedDisplayField>[];
  for (final key in orderedKeys) {
    if (!item.fields.containsKey(key)) continue;
    final raw = item.fields[key];
    final label = app.fieldLabels[key] ?? key;
    final formatted = _formatEntityFieldValue(raw);
    if (formatted.isEmpty) continue;
    result.add(
      _ResolvedDisplayField(
        key: key,
        label: label,
        formattedValue: formatted,
      ),
    );
  }
  return result;
}

List<String> _resolveNextStates(AppSpec app, String currentStatus) {
  final targets = <String>[];
  final seen = <String>{};
  if (app.transitions.isNotEmpty) {
    for (final t in app.transitions) {
      final from = (t['from']?.toString() ?? '').trim();
      final to = (t['to']?.toString() ?? '').trim();
      if (from == currentStatus &&
          to.isNotEmpty &&
          to != currentStatus &&
          seen.add(to)) {
        targets.add(to);
      }
    }
    return targets;
  }
  final fsmStates = app.states.where((s) => s != '全部').toList();
  if (fsmStates.length < 2) return targets;
  final currentIdx = fsmStates.indexOf(currentStatus);
  if (currentIdx >= 0 && currentIdx < fsmStates.length - 1) {
    for (final st in fsmStates.sublist(currentIdx + 1)) {
      if (st.isNotEmpty && st != currentStatus && seen.add(st)) {
        targets.add(st);
      }
    }
  } else if (currentIdx == -1 && currentStatus != fsmStates.last) {
    targets.add(fsmStates.last);
  }
  return targets;
}
