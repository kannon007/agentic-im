part of 'im_models.dart';

enum AppRuntime {
  declarative('declarative'),
  externalWeb('external_web');

  const AppRuntime(this.wire);
  final String wire;

  static AppRuntime fromWire(String? raw) {
    return raw == 'external_web'
        ? AppRuntime.externalWeb
        : AppRuntime.declarative;
  }
}

class ExternalWebConfig {
  const ExternalWebConfig({
    required this.url,
    required this.originLabel,
    this.displayMode = 'drawer',
    this.contextClaims = const <String>[
      'room_id',
      'app_id',
      'user_id',
      'role',
      'theme',
    ],
    this.allowLanHttp = false,
    this.linkedBotId,
  });

  final String url;
  final String originLabel;
  final String displayMode;
  final List<String> contextClaims;
  final bool allowLanHttp;
  final String? linkedBotId;

  factory ExternalWebConfig.fromJson(Map<String, dynamic> json) {
    return ExternalWebConfig(
      url: (json['url'] as String?) ?? '',
      originLabel: (json['origin_label'] as String?) ?? '',
      displayMode: (json['display_mode'] as String?) ?? 'drawer',
      contextClaims: ((json['context_claims'] as List<dynamic>?) ?? const [])
          .map((e) => e.toString())
          .toList(),
      allowLanHttp: (json['allow_lan_http'] as bool?) ?? false,
      linkedBotId: json['linked_bot_id'] as String?,
    );
  }

  Map<String, dynamic> toJson() => {
    'url': url,
    'origin_label': originLabel,
    'display_mode': displayMode,
    'context_claims': contextClaims,
    'allow_lan_http': allowLanHttp,
    if (linkedBotId != null && linkedBotId!.isNotEmpty)
      'linked_bot_id': linkedBotId,
  };
}

class AppSpecSnapshot {
  const AppSpecSnapshot({
    required this.version,
    required this.extraFields,
  });

  final int version;
  final List<String> extraFields;
}

class AppSpec {
  const AppSpec({
    required this.appId,
    required this.name,
    this.runtime = AppRuntime.declarative,
    this.icon = 'tasks',
    this.description = '',
    this.version = 1,
    this.origin = 'admin_manual',
    this.states = const <String>['全部', '待处理', '进行中', '已完成'],
    this.writerBots = const <String>[],
    this.maintainerBots = const <String>[],
    this.extraFields = const <String>[],
    this.fieldLabels = const <String, String>{},
    this.fieldOrder = const <String>[],
    this.fieldTypes = const <String, String>{},
    this.primaryTitleField = 'title',
    this.groupByField = 'status',
    this.badgeFields = const <String>[],
    this.itemTemplate,
    this.sortByField,
    this.sortByOrder = 'desc',
    this.sortByType = 'string',
    this.transitions = const <Map<String, dynamic>>[],
    this.externalWeb,
    this.pendingWritebackConfirm = false,
  });

  final String appId;
  final String name;
  final AppRuntime runtime;
  final String icon;
  final String description;
  final int version;
  final String origin;
  final List<String> states;
  final List<String> writerBots;
  final List<String> maintainerBots;
  final List<String> extraFields;
  final Map<String, String> fieldLabels;
  final List<String> fieldOrder;
  final Map<String, String> fieldTypes;
  final String primaryTitleField;
  final String groupByField;
  final List<String> badgeFields;
  final Map<String, dynamic>? itemTemplate;
  final String? sortByField;
  final String sortByOrder;
  final String sortByType;
  final List<Map<String, dynamic>> transitions;
  final ExternalWebConfig? externalWeb;
  final bool pendingWritebackConfirm;

  bool get isExternalWeb => runtime == AppRuntime.externalWeb;

  AppSpec copyWith({
    String? name,
    int? version,
    List<String>? states,
    List<String>? writerBots,
    List<String>? extraFields,
    Map<String, String>? fieldLabels,
    List<String>? fieldOrder,
    Map<String, String>? fieldTypes,
    String? primaryTitleField,
    String? groupByField,
    List<String>? badgeFields,
    Map<String, dynamic>? itemTemplate,
    String? sortByField,
    String? sortByOrder,
    String? sortByType,
    List<Map<String, dynamic>>? transitions,
    bool? pendingWritebackConfirm,
  }) {
    return AppSpec(
      appId: appId,
      name: name ?? this.name,
      runtime: runtime,
      icon: icon,
      description: description,
      version: version ?? this.version,
      origin: origin,
      states: states ?? List<String>.from(this.states),
      writerBots: writerBots ?? List<String>.from(this.writerBots),
      maintainerBots: List<String>.from(maintainerBots),
      extraFields: extraFields ?? List<String>.from(this.extraFields),
      fieldLabels: fieldLabels ?? Map<String, String>.from(this.fieldLabels),
      fieldOrder: fieldOrder ?? List<String>.from(this.fieldOrder),
      fieldTypes: fieldTypes ?? Map<String, String>.from(this.fieldTypes),
      primaryTitleField: primaryTitleField ?? this.primaryTitleField,
      groupByField: groupByField ?? this.groupByField,
      badgeFields: badgeFields ?? List<String>.from(this.badgeFields),
      itemTemplate: itemTemplate != null
          ? _deepCopyJsonMap(itemTemplate)
          : (this.itemTemplate != null
              ? _deepCopyJsonMap(this.itemTemplate!)
              : null),
      sortByField: sortByField ?? this.sortByField,
      sortByOrder: sortByOrder ?? this.sortByOrder,
      sortByType: sortByType ?? this.sortByType,
      transitions: transitions ??
          this.transitions
              .map((t) => Map<String, dynamic>.from(t))
              .toList(),
      externalWeb: externalWeb,
      pendingWritebackConfirm:
          pendingWritebackConfirm ?? this.pendingWritebackConfirm,
    );
  }

  factory AppSpec.fromJson(Map<String, dynamic> json) {
    final runtime = AppRuntime.fromWire(json['runtime'] as String?);
    final fsm = json['fsm'] as Map<String, dynamic>?;
    final rawStates = (fsm?['states'] as List<dynamic>?) ?? const [];
    final states = <String>['全部', ...rawStates.map((e) => e.toString())];
    final rawTransitions = (fsm?['transitions'] as List<dynamic>?) ?? const [];
    final transitions = <Map<String, dynamic>>[];
    for (final t in rawTransitions) {
      if (t is Map) {
        transitions.add(Map<String, dynamic>.from(t));
      }
    }
    final extMap = json['external_web'] as Map<String, dynamic>?;
    final fields = (json['fields'] as List<dynamic>?) ?? const [];
    final fieldLabels = <String, String>{};
    final fieldOrder = <String>[];
    final fieldTypes = <String, String>{};
    for (final f in fields) {
      if (f is Map) {
        final key = (f['key'] as String? ?? '').trim();
        if (key.isEmpty) continue;
        final label = (f['label'] as String? ?? '').trim();
        final type = (f['type'] as String? ?? '').trim();
        if (!fieldLabels.containsKey(key)) {
          fieldOrder.add(key);
        }
        fieldLabels[key] = label.isNotEmpty ? label : key;
        if (type.isNotEmpty) {
          fieldTypes[key] = type;
        }
      }
    }
    final surface = json['surface'] as Map<String, dynamic>?;
    final rawPrimary =
        (surface?['primary_title_field'] as String? ?? '').trim();
    final rawGroupBy = (surface?['group_by_field'] as String? ?? '').trim();
    final rawBadges = (surface?['badge_fields'] as List<dynamic>?) ?? const [];
    final badgeFields = rawBadges
        .map((e) => e.toString().trim())
        .where((e) => e.isNotEmpty)
        .toList();
    final rawItemTemplate = surface?['item_template'];
    final itemTemplate =
        rawItemTemplate is Map ? _deepCopyJsonMap(rawItemTemplate) : null;
    final rawSortBy = surface?['sort_by'];
    String? sortByField;
    var sortByOrder = 'desc';
    var sortByType = 'string';
    if (rawSortBy is Map) {
      final f = (rawSortBy['field']?.toString() ?? '').trim();
      if (f.isNotEmpty) sortByField = f;
      final o = (rawSortBy['order']?.toString() ?? '').trim().toLowerCase();
      if (o == 'asc' || o == 'desc') sortByOrder = o;
      final t = (rawSortBy['type']?.toString() ?? '').trim().toLowerCase();
      if (t == 'number' || t == 'string') sortByType = t;
    } else if (rawSortBy is String && rawSortBy.trim().isNotEmpty) {
      sortByField = rawSortBy.trim();
    }
    return AppSpec(
      appId: (json['app_id'] as String?) ?? '',
      name: (json['name'] as String?) ?? '',
      runtime: runtime,
      icon: (json['icon'] as String?) ??
          (runtime == AppRuntime.externalWeb ? 'link' : 'tasks'),
      description: (json['description'] as String?) ?? '',
      version: (json['version'] as num?)?.toInt() ?? 1,
      origin: (json['origin'] as String?) ?? 'admin_manual',
      states: states.length > 1 ? states : const <String>['全部', '待处理', '已完成'],
      writerBots: ((json['authorized_writer_bots'] as List<dynamic>?) ??
              const [])
          .map((e) => e.toString())
          .toList(),
      maintainerBots:
          ((json['maintainer_bots'] as List<dynamic>?) ?? const [])
              .map((e) => e.toString())
              .toList(),
      fieldLabels: fieldLabels,
      fieldOrder: fieldOrder,
      fieldTypes: fieldTypes,
      primaryTitleField: rawPrimary.isNotEmpty ? rawPrimary : 'title',
      groupByField: rawGroupBy.isNotEmpty ? rawGroupBy : 'status',
      badgeFields: badgeFields,
      itemTemplate: itemTemplate,
      sortByField: sortByField,
      sortByOrder: sortByOrder,
      sortByType: sortByType,
      transitions: transitions,
      externalWeb:
          extMap != null ? ExternalWebConfig.fromJson(extMap) : null,
    );
  }

  Map<String, dynamic> toJson() {
    if (isExternalWeb && externalWeb != null) {
      return {
        'runtime': 'external_web',
        'app_id': appId,
        'name': name,
        'icon': icon,
        'description': description,
        'version': version,
        'origin': origin,
        'external_web': externalWeb!.toJson(),
      };
    }
    final fsmStates = states.where((s) => s != '全部').toList();
    final serializedFields = fieldOrder.isNotEmpty
        ? fieldOrder.map((key) {
            final type =
                fieldTypes[key] ?? (key == groupByField ? 'enum' : 'string');
            return <String, dynamic>{
              'key': key,
              'label': fieldLabels[key] ?? key,
              'type': type,
              if (key == primaryTitleField || key == groupByField)
                'required': true,
              if (key == groupByField && type == 'enum') 'options': fsmStates,
            };
          }).toList()
        : <Map<String, dynamic>>[
            {
              'key': primaryTitleField,
              'label': fieldLabels[primaryTitleField] ?? '内容',
              'type': fieldTypes[primaryTitleField] ?? 'string',
              'required': true,
            },
            {
              'key': groupByField,
              'label': fieldLabels[groupByField] ?? '状态',
              'type': fieldTypes[groupByField] ?? 'enum',
              'required': true,
              'options': fsmStates,
            },
          ];
    final serializedTransitions = transitions.isNotEmpty
        ? transitions.map((t) => Map<String, dynamic>.from(t)).toList()
        : <Map<String, dynamic>>[
            if (fsmStates.length >= 2)
              {
                'from': fsmStates.first,
                'to': fsmStates.last,
                'allowed_actors': ['any_member', 'authorized_bot'],
              },
          ];
    return {
      'runtime': 'declarative',
      'app_id': appId,
      'name': name,
      'icon': icon,
      'description': description,
      'version': version,
      'origin': origin,
      'entity_name': name,
      'fields': serializedFields,
      'fsm': {
        'initial': fsmStates.isNotEmpty ? fsmStates.first : '待处理',
        'states': fsmStates,
        'transitions': serializedTransitions,
      },
      'rbac': {
        'create': ['any_member', 'authorized_bot'],
        'delete': ['creator', 'room_admin'],
      },
      'authorized_writer_bots': writerBots,
      'maintainer_bots': maintainerBots,
      'surface': {
        'layout': 'list',
        'group_by_field': groupByField,
        'primary_title_field': primaryTitleField,
        if (badgeFields.isNotEmpty)
          'badge_fields': List<String>.from(badgeFields),
        if (itemTemplate != null)
          'item_template': _deepCopyJsonMap(itemTemplate!),
        if (sortByField != null && sortByField!.isNotEmpty)
          'sort_by': {
            'field': sortByField,
            'order': sortByOrder,
            'type': sortByType,
          },
      },
    };
  }
}

class AppEntity {
  const AppEntity({
    required this.entityId,
    required this.appId,
    required this.title,
    required this.status,
    required this.creatorId,
    this.creatorName = '',
    this.meta = '',
    this.sourceSeq,
    this.version = 1,
    this.fields = const <String, dynamic>{},
    this.updatedAtMs = 0,
    this.expiresAtMs = 0,
  });

  final String entityId;
  final String appId;
  final String title;
  final String status;
  final String creatorId;
  final String creatorName;
  final String meta;
  final int? sourceSeq;
  final int version;
  final Map<String, dynamic> fields;
  final int updatedAtMs;
  final int expiresAtMs;

  bool get isExpired =>
      expiresAtMs > 0 && DateTime.now().millisecondsSinceEpoch >= expiresAtMs;

  AppEntity copyWith({
    String? title,
    String? status,
    String? meta,
    int? version,
    Map<String, dynamic>? fields,
    int? expiresAtMs,
  }) {
    return AppEntity(
      entityId: entityId,
      appId: appId,
      title: title ?? this.title,
      status: status ?? this.status,
      creatorId: creatorId,
      creatorName: creatorName,
      meta: meta ?? this.meta,
      sourceSeq: sourceSeq,
      version: version ?? this.version,
      fields: fields ?? Map<String, dynamic>.from(this.fields),
      updatedAtMs: updatedAtMs,
      expiresAtMs: expiresAtMs ?? this.expiresAtMs,
    );
  }

  factory AppEntity.fromJson(Map<String, dynamic> json) {
    final fields = (json['fields'] as Map<String, dynamic>?) ?? const {};
    final creatorName = (json['creator_name'] as String?) ?? '';
    return AppEntity(
      entityId: (json['entity_id'] as String?) ?? '',
      appId: (json['app_id'] as String?) ?? '',
      title: (fields['title'] as String?) ??
          (json['title'] as String?) ??
          '',
      status: (json['status'] as String?) ?? '',
      creatorId: (json['creator_id'] as String?) ?? '',
      creatorName: creatorName,
      meta: (json['meta'] as String?) ??
          (creatorName.isNotEmpty ? creatorName : ''),
      sourceSeq: (json['source_seq'] as num?)?.toInt(),
      version: (json['version'] as num?)?.toInt() ?? 1,
      fields: Map<String, dynamic>.from(fields),
      updatedAtMs: (json['updated_at_ms'] as num?)?.toInt() ?? 0,
      expiresAtMs: (json['expires_at_ms'] as num?)?.toInt() ?? 0,
    );
  }

  Map<String, dynamic> toJson() => {
    'entity_id': entityId,
    'app_id': appId,
    'creator_id': creatorId,
    'creator_name': creatorName,
    'status': status,
    'fields': {'title': title, ...fields},
    if (sourceSeq != null) 'source_seq': sourceSeq,
    'version': version,
    if (expiresAtMs > 0) 'expires_at_ms': expiresAtMs,
  };
}

class AppPatchRecord {
  const AppPatchRecord({
    required this.op,
    required this.entityId,
    this.prevStatus,
    this.prevTitle,
    this.sourceSeq,
    required this.actorId,
  });

  final String op; // 'create' | 'transition' | 'edit'
  final String entityId;
  final String? prevStatus;
  final String? prevTitle;
  final int? sourceSeq;
  final String actorId;
}
