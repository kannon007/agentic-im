part of 'a2ui_renderer.dart';

final RegExp _wholeTemplateExpr = RegExp(r'^\{\{\s*([^}]+?)\s*\}\}$');
final RegExp _inlineTemplateExpr = RegExp(r'\{\{\s*([^}]+?)\s*\}\}');

extension _A2uiExpression on _A2UITemplateViewState {
  // ---------------------------------------------------------------------------
  // Template interpolation & expression evaluation
  // ---------------------------------------------------------------------------

  dynamic _walkPath(dynamic current, List<String> segments) {
    var cursor = current;
    for (final segment in segments) {
      if (cursor == null || segment.isEmpty) return null;
      if (cursor is Map) {
        cursor = cursor[segment];
      } else if (cursor is List) {
        final idx = int.tryParse(segment);
        if (idx == null || idx < 0 || idx >= cursor.length) return null;
        cursor = cursor[idx];
      } else {
        return null;
      }
    }
    return cursor;
  }

  dynamic _resolvePathExpression(String rawExpr, _EvalScope scope) {
    final expr = rawExpr.trim();
    if (expr.isEmpty) return null;
    if (expr == 'status') return widget.entity.status;
    if (expr == 'title') return widget.entity.title;
    if (expr == 'creator_name') return widget.entity.creatorName;
    if (expr == 'source_seq') return widget.entity.sourceSeq;
    if (expr == 'index') return scope.hasItem ? scope.index : null;
    if (expr == 'item') return scope.hasItem ? scope.item : null;
    if (expr.startsWith('item.')) {
      if (!scope.hasItem) return null;
      return _walkPath(scope.item, expr.substring(5).split('.'));
    }
    if (expr == r'$') return widget.entity.fields;
    if (expr.startsWith(r'$.')) {
      return _walkPath(widget.entity.fields, expr.substring(2).split('.'));
    }
    return null;
  }

  bool _looksLikePathExpression(String expr) {
    final trimmed = expr.trim();
    return trimmed == r'$' ||
        trimmed.startsWith(r'$.') ||
        trimmed == 'item' ||
        trimmed.startsWith('item.') ||
        trimmed == 'index' ||
        trimmed == 'status' ||
        trimmed == 'title' ||
        trimmed == 'creator_name' ||
        trimmed == 'source_seq';
  }

  dynamic _resolveDynamic(
    dynamic raw,
    _EvalScope scope, {
    bool allowBarePath = false,
  }) {
    if (raw == null) return null;
    if (raw is String) {
      final trimmed = raw.trim();
      final wholeMatch = _wholeTemplateExpr.firstMatch(trimmed);
      if (wholeMatch != null) {
        return _resolvePathExpression(wholeMatch.group(1)!, scope);
      }
      if (_inlineTemplateExpr.hasMatch(raw)) {
        return _interpolate(raw, scope);
      }
      if (allowBarePath && _looksLikePathExpression(trimmed)) {
        return _resolvePathExpression(trimmed, scope);
      }
      return raw;
    }
    return raw;
  }

  String _stringifyValue(dynamic value) {
    if (value == null) return '';
    if (value is List) {
      return value
          .map((e) => _stringifyValue(e).trim())
          .where((s) => s.isNotEmpty)
          .join(', ');
    }
    return value.toString();
  }

  String _interpolate(dynamic raw, _EvalScope scope) {
    if (raw == null) return '';
    if (raw is! String) return _stringifyValue(raw);
    if (!_inlineTemplateExpr.hasMatch(raw)) return raw;
    return raw.replaceAllMapped(_inlineTemplateExpr, (match) {
      final resolved = _resolvePathExpression(match.group(1)!, scope);
      return _stringifyValue(resolved);
    });
  }

  bool _isTruthy(dynamic value) {
    if (value == null) return false;
    if (value is bool) return value;
    if (value is String) return value.trim().isNotEmpty;
    if (value is Iterable) return value.isNotEmpty;
    if (value is Map) return value.isNotEmpty;
    return true;
  }

  bool _checkWhen(Map<String, dynamic> node, _EvalScope scope) {
    if (!node.containsKey('when') || node['when'] == null) return true;
    final evaluated = _resolveDynamic(
      node['when'],
      scope,
      allowBarePath: true,
    );
    return _isTruthy(evaluated);
  }

  double? _toDouble(dynamic raw, _EvalScope scope) {
    final resolved = _resolveDynamic(raw, scope, allowBarePath: true);
    if (resolved is num) return resolved.toDouble();
    if (resolved is String) {
      final cleaned = resolved.trim().replaceAll(',', '').replaceAll('%', '');
      return double.tryParse(cleaned);
    }
    return null;
  }

  int? _toInt(dynamic raw, _EvalScope scope) {
    final resolved = _resolveDynamic(raw, scope, allowBarePath: true);
    if (resolved is int) return resolved;
    if (resolved is num) return resolved.toInt();
    if (resolved is String) return int.tryParse(resolved.trim());
    return null;
  }


  dynamic _resolveTemplatePayload(dynamic value, _EvalScope scope) {
    if (value is Map) {
      final out = <String, dynamic>{};
      for (final entry in value.entries) {
        out[entry.key.toString()] = _resolveTemplatePayload(entry.value, scope);
      }
      return out;
    }
    if (value is List) {
      return value.map((e) => _resolveTemplatePayload(e, scope)).toList();
    }
    if (value is String) {
      return _resolveDynamic(value, scope);
    }
    return value;
  }

  String? _sanitizeExternalLinkUrl(String rawUrl) {
    final trimmed = rawUrl.trim();
    if (trimmed.isEmpty) return null;
    final lower = trimmed.toLowerCase();
    if (lower.startsWith('javascript:') ||
        lower.startsWith('data:') ||
        lower.startsWith('file:') ||
        lower.startsWith('vbscript:') ||
        lower.startsWith('blob:')) {
      return null;
    }
    final uri = Uri.tryParse(trimmed);
    if (uri == null || uri.host.isEmpty) return null;
    if (uri.scheme != 'https' && uri.scheme != 'http') return null;
    return uri.toString();
  }

}
