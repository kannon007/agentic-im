import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../theme/app_theme.dart';
import 'external_web_embed.dart';

part 'a2ui_expression.dart';
part 'a2ui_style.dart';
part 'a2ui_actions.dart';

/// Clean, reusable 13-component A2UI template renderer driven by
/// `AppSpec.surface.item_template`.
///
/// Zero domain hardcoding: renders arbitrary declarative node trees against an
/// [AppEntity] with `{{...}}` template interpolation, `when` conditional
/// visibility, unified `style` tokens, recursion depth guard (`<= 8`), and
/// safe unknown-node fallback.
class A2UITemplateView extends StatefulWidget {
  const A2UITemplateView({
    super.key,
    required this.template,
    required this.entity,
    this.onJumpToSeq,
    this.onTransition,
    this.onPatchFields,
    this.onBotAction,
    this.onOpenExternalUrl,
  });

  final Map<String, dynamic> template;
  final AppEntity entity;
  final void Function(int seq)? onJumpToSeq;
  final void Function(String targetState)? onTransition;
  final void Function(Map<String, dynamic> fields)? onPatchFields;
  final void Function(String name, Map<String, dynamic> payload)? onBotAction;
  final void Function(String url)? onOpenExternalUrl;

  @override
  State<A2UITemplateView> createState() => _A2UITemplateViewState();
}

class _EvalScope {
  const _EvalScope({
    this.hasItem = false,
    this.item,
    this.index,
  });

  final bool hasItem;
  final dynamic item;
  final int? index;

  static const _EvalScope root = _EvalScope();
}


class _A2UITemplateViewState extends State<A2UITemplateView> {
  static const int _maxDepth = 8;
  static const int _maxRepeatItems = 100;

  final Map<String, bool> _expandedStates = <String, bool>{};

  @override
  void didUpdateWidget(covariant A2UITemplateView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.entity.entityId != widget.entity.entityId) {
      _expandedStates.clear();
    }
  }

  @override
  Widget build(BuildContext context) {
    final rendered = _buildNode(
      widget.template,
      _EvalScope.root,
      depth: 0,
      nodePath: 'root',
    );
    return rendered ?? const SizedBox.shrink();
  }


  // ---------------------------------------------------------------------------
  // Recursive 13-component dispatcher
  // ---------------------------------------------------------------------------

  Widget? _buildNode(
    dynamic rawNode,
    _EvalScope scope, {
    required int depth,
    required String nodePath,
  }) {
    if (depth > _maxDepth || rawNode is! Map) return null;
    final node = Map<String, dynamic>.from(rawNode);
    if (!_checkWhen(node, scope)) return null;

    final type = (node['type']?.toString() ?? '').trim();
    switch (type) {
      case 'Column':
        return _buildColumn(node, scope, depth: depth, nodePath: nodePath);
      case 'Row':
        return _buildRow(node, scope, depth: depth, nodePath: nodePath);
      case 'Wrap':
        return _buildWrap(node, scope, depth: depth, nodePath: nodePath);
      case 'Expandable':
        return _buildExpandable(node, scope, depth: depth, nodePath: nodePath);
      case 'Repeat':
        return _buildRepeat(node, scope, depth: depth, nodePath: nodePath);
      case 'Text':
        return _buildText(node, scope);
      case 'Badge':
        return _buildBadge(node, scope);
      case 'Progress':
        return _buildProgress(node, scope);
      case 'KeyValue':
        return _buildKeyValue(node, scope);
      case 'Divider':
        return _buildDivider();
      case 'JumpLink':
        return _buildJumpLink(node, scope);
      case 'Button':
        return _buildButton(node, scope);
      case 'ExternalLink':
        return _buildExternalLink(node, scope);
      default:
        return null;
    }
  }

  // 1. Column
  Widget? _buildColumn(
    Map<String, dynamic> node,
    _EvalScope scope, {
    required int depth,
    required String nodePath,
  }) {
    final rawChildren = node['children'];
    if (rawChildren is! List || rawChildren.isEmpty) return null;
    final gap = (_toDouble(node['gap'], scope) ?? 6.0).clamp(0.0, 48.0);
    final align = _parseCrossAxisAlignment(
      node['align']?.toString(),
      defaultValue: CrossAxisAlignment.stretch,
    );

    final built = <Widget>[];
    for (var i = 0; i < rawChildren.length; i++) {
      final child = _buildNode(
        rawChildren[i],
        scope,
        depth: depth + 1,
        nodePath: '$nodePath/c$i',
      );
      if (child != null) built.add(child);
    }
    if (built.isEmpty) return null;

    final spaced = <Widget>[];
    for (var i = 0; i < built.length; i++) {
      if (i > 0 && gap > 0) spaced.add(SizedBox(height: gap));
      spaced.add(built[i]);
    }
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: align,
      children: spaced,
    );
  }

  // 2. Row
  Widget? _buildRow(
    Map<String, dynamic> node,
    _EvalScope scope, {
    required int depth,
    required String nodePath,
  }) {
    final rawChildren = node['children'];
    if (rawChildren is! List || rawChildren.isEmpty) return null;
    final gap = (_toDouble(node['gap'], scope) ?? 6.0).clamp(0.0, 48.0);
    final justify = _parseMainAxisAlignment(node['justify']?.toString());
    final align = _parseCrossAxisAlignment(
      node['align']?.toString(),
      defaultValue: CrossAxisAlignment.center,
    );

    final built = <Widget>[];
    for (var i = 0; i < rawChildren.length; i++) {
      final rawChild = rawChildren[i];
      final child = _buildNode(
        rawChild,
        scope,
        depth: depth + 1,
        nodePath: '$nodePath/r$i',
      );
      if (child == null) continue;
      final childType =
          rawChild is Map ? (rawChild['type']?.toString() ?? '').trim() : '';
      if (childType == 'Text' || childType == 'Progress') {
        built.add(Flexible(fit: FlexFit.loose, child: child));
      } else {
        built.add(child);
      }
    }
    if (built.isEmpty) return null;

    final spaced = <Widget>[];
    for (var i = 0; i < built.length; i++) {
      if (i > 0 && gap > 0) spaced.add(SizedBox(width: gap));
      spaced.add(built[i]);
    }
    return Row(
      mainAxisAlignment: justify,
      crossAxisAlignment: align,
      children: spaced,
    );
  }

  // 3. Wrap
  Widget? _buildWrap(
    Map<String, dynamic> node,
    _EvalScope scope, {
    required int depth,
    required String nodePath,
  }) {
    final rawChildren = node['children'];
    if (rawChildren is! List || rawChildren.isEmpty) return null;
    final gap = (_toDouble(node['gap'], scope) ?? 6.0).clamp(0.0, 48.0);
    final runGap = (_toDouble(node['run_gap'], scope) ?? gap).clamp(0.0, 48.0);

    final built = <Widget>[];
    for (var i = 0; i < rawChildren.length; i++) {
      final child = _buildNode(
        rawChildren[i],
        scope,
        depth: depth + 1,
        nodePath: '$nodePath/w$i',
      );
      if (child != null) built.add(child);
    }
    if (built.isEmpty) return null;

    return Wrap(
      spacing: gap,
      runSpacing: runGap,
      crossAxisAlignment: WrapCrossAlignment.center,
      children: built,
    );
  }

  // 4. Expandable
  Widget? _buildExpandable(
    Map<String, dynamic> node,
    _EvalScope scope, {
    required int depth,
    required String nodePath,
  }) {
    final defaultOpen = node['default_open'] == true;
    final isOpen = _expandedStates.putIfAbsent(nodePath, () => defaultOpen);

    final rawSummary = node['summary'];
    Widget? summaryWidget;
    if (rawSummary is Map) {
      summaryWidget = _buildNode(
        rawSummary,
        scope,
        depth: depth + 1,
        nodePath: '$nodePath/sum',
      );
    } else if (rawSummary != null) {
      final summaryText = _interpolate(rawSummary, scope).trim();
      if (summaryText.isNotEmpty) {
        summaryWidget = Text(
          summaryText,
          style: const TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: AppColors.textSecondary,
          ),
        );
      }
    }
    if (summaryWidget == null) return null;

    Widget? contentWidget;
    if (isOpen) {
      final rawContent = node['content'];
      if (rawContent is Map) {
        contentWidget = _buildNode(
          rawContent,
          scope,
          depth: depth + 1,
          nodePath: '$nodePath/cnt',
        );
      } else if (rawContent is List) {
        final children = <Widget>[];
        for (var i = 0; i < rawContent.length; i++) {
          final child = _buildNode(
            rawContent[i],
            scope,
            depth: depth + 1,
            nodePath: '$nodePath/cnt$i',
          );
          if (child != null) children.add(child);
        }
        if (children.isNotEmpty) {
          contentWidget = Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (var i = 0; i < children.length; i++) ...[
                if (i > 0) const SizedBox(height: 5),
                children[i],
              ],
            ],
          );
        }
      }
    }

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        InkWell(
          onTap: () {
            setState(() {
              _expandedStates[nodePath] = !isOpen;
            });
          },
          borderRadius: BorderRadius.circular(8),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 2),
            child: Row(
              children: [
                Expanded(child: summaryWidget),
                const SizedBox(width: 4),
                Icon(
                  isOpen
                      ? Icons.keyboard_arrow_up_rounded
                      : Icons.keyboard_arrow_down_rounded,
                  size: 16,
                  color: AppColors.textMuted,
                ),
              ],
            ),
          ),
        ),
        if (isOpen && contentWidget != null)
          Container(
            margin: const EdgeInsets.only(top: 6),
            padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 7),
            decoration: BoxDecoration(
              color: AppColors.bgSidebar,
              borderRadius: BorderRadius.circular(8),
              border: Border.all(color: AppColors.borderHairline),
            ),
            child: contentWidget,
          ),
      ],
    );
  }

  // 5. Repeat
  Widget? _buildRepeat(
    Map<String, dynamic> node,
    _EvalScope scope, {
    required int depth,
    required String nodePath,
  }) {
    final resolvedList = _resolveDynamic(
      node['each'],
      scope,
      allowBarePath: true,
    );
    final itemTemplate = node['item'] ?? node['template'];
    if (resolvedList is! List || resolvedList.isEmpty) {
      final emptyText = _interpolate(node['empty_text'], scope).trim();
      if (emptyText.isEmpty) return null;
      return Text(
        emptyText,
        style: const TextStyle(
          fontSize: 11.5,
          color: AppColors.textMuted,
        ),
      );
    }
    if (itemTemplate is! Map) return null;

    final gap = (_toDouble(node['gap'], scope) ?? 5.0).clamp(0.0, 32.0);
    final limit = resolvedList.length > _maxRepeatItems
        ? _maxRepeatItems
        : resolvedList.length;
    final built = <Widget>[];
    for (var i = 0; i < limit; i++) {
      final child = _buildNode(
        itemTemplate,
        _EvalScope(hasItem: true, item: resolvedList[i], index: i),
        depth: depth + 1,
        nodePath: '$nodePath/i$i',
      );
      if (child != null) built.add(child);
    }
    if (built.isEmpty) return null;

    final overflowCount = resolvedList.length - _maxRepeatItems;
    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (var i = 0; i < built.length; i++) ...[
          if (i > 0 && gap > 0) SizedBox(height: gap),
          built[i],
        ],
        if (overflowCount > 0) ...[
          if (gap > 0) SizedBox(height: gap),
          Text(
            '还有 $overflowCount 项未展开',
            style: const TextStyle(
              fontSize: 11,
              color: AppColors.textMuted,
            ),
          ),
        ],
      ],
    );
  }

  // 6. Text
  Widget? _buildText(Map<String, dynamic> node, _EvalScope scope) {
    final valueExpr = node['value'] ?? node['text'] ?? node['label'];
    final rawValue = _resolveDynamic(valueExpr, scope);
    final text = _interpolate(valueExpr, scope);
    if (text.isEmpty) return null;

    final style = _resolveStyle(
      node,
      scope,
      valueForSign: rawValue ?? text,
      fallback: _TonePalette.defaultTone,
    );
    final fontSize = _resolveFontSize(style.size, defaultSize: 13.5);
    final fontWeight = _resolveFontWeight(
      style.weight,
      defaultWeight: FontWeight.w400,
    );
    final maxLines = _toInt(node['max_lines'], scope);

    if (style.variant != null) {
      final vc = _resolveVariantColors(style.palette, style.variant!);
      final radius = _resolveRadius(style.radius, defaultRadius: 6.0);
      final isGhost = style.variant == 'ghost';
      return Container(
        padding: isGhost
            ? EdgeInsets.zero
            : const EdgeInsets.symmetric(horizontal: 7, vertical: 2.5),
        decoration: BoxDecoration(
          color: vc.bg,
          borderRadius: BorderRadius.circular(radius),
          border:
              vc.borderColor != null ? Border.all(color: vc.borderColor!) : null,
        ),
        child: Text(
          text,
          maxLines: (maxLines != null && maxLines > 0) ? maxLines : null,
          overflow:
              (maxLines != null && maxLines > 0) ? TextOverflow.ellipsis : null,
          style: TextStyle(
            fontSize: fontSize,
            fontWeight: fontWeight,
            color: vc.fg,
            height: 1.4,
          ),
        ),
      );
    }

    return Text(
      text,
      maxLines: (maxLines != null && maxLines > 0) ? maxLines : null,
      overflow:
          (maxLines != null && maxLines > 0) ? TextOverflow.ellipsis : null,
      style: TextStyle(
        fontSize: fontSize,
        fontWeight: fontWeight,
        color: style.palette.fg,
        height: 1.4,
      ),
    );
  }

  // 7. Badge
  Widget? _buildBadge(Map<String, dynamic> node, _EvalScope scope) {
    final valueExpr = node['value'] ?? node['text'] ?? node['label'];
    final rawValue = _resolveDynamic(valueExpr, scope);
    final text = _interpolate(valueExpr, scope).trim();
    if (text.isEmpty) return null;

    final style = _resolveStyle(
      node,
      scope,
      valueForSign: rawValue ?? text,
      fallback: _TonePalette.muted,
    );
    final vc = _resolveVariantColors(style.palette, style.variant ?? 'soft');
    final radius = _resolveRadius(style.radius, defaultRadius: 6.0);
    final fontSize = _resolveFontSize(style.size, defaultSize: 11.0);
    final fontWeight = _resolveFontWeight(
      style.weight,
      defaultWeight: FontWeight.w600,
    );

    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2.5),
      decoration: BoxDecoration(
        color: vc.bg,
        borderRadius: BorderRadius.circular(radius),
        border:
            vc.borderColor != null ? Border.all(color: vc.borderColor!) : null,
      ),
      child: Text(
        text,
        style: TextStyle(
          fontSize: fontSize,
          fontWeight: fontWeight,
          color: vc.fg,
          height: 1.3,
        ),
      ),
    );
  }

  // 8. Progress
  Widget _buildProgress(Map<String, dynamic> node, _EvalScope scope) {
    final value = _toDouble(node['value'], scope) ?? 0.0;
    final max = _toDouble(node['max'], scope) ?? 100.0;
    final ratio = max > 0 ? (value / max).clamp(0.0, 1.0) : 0.0;
    final label = _interpolate(node['label'], scope).trim();
    final style = _resolveStyle(
      node,
      scope,
      valueForSign: value,
      fallback: _TonePalette.accent,
    );

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (label.isNotEmpty) ...[
          Text(
            label,
            style: const TextStyle(
              fontSize: 11,
              fontWeight: FontWeight.w500,
              color: AppColors.textSecondary,
              height: 1.3,
            ),
          ),
          const SizedBox(height: 4),
        ],
        ClipRRect(
          borderRadius: BorderRadius.circular(AppRadii.pill),
          child: LinearProgressIndicator(
            value: ratio,
            minHeight: 6,
            backgroundColor: AppColors.surfaceInput,
            valueColor: AlwaysStoppedAnimation<Color>(style.palette.bar),
          ),
        ),
      ],
    );
  }

  // 9. KeyValue
  Widget? _buildKeyValue(Map<String, dynamic> node, _EvalScope scope) {
    final label = _interpolate(node['label'], scope).trim();
    final rawValue = _resolveDynamic(node['value'], scope);
    final value = _interpolate(node['value'], scope).trim();
    if (value.isEmpty) return null;

    final style = _resolveStyle(
      node,
      scope,
      valueForSign: rawValue ?? value,
      fallback: _TonePalette.muted,
    );
    final vc = _resolveVariantColors(style.palette, style.variant ?? 'soft');
    final radius = _resolveRadius(style.radius, defaultRadius: 6.0);
    final fontSize = _resolveFontSize(style.size, defaultSize: 11.0);
    final fontWeight = _resolveFontWeight(
      style.weight,
      defaultWeight: FontWeight.w500,
    );

    final displayText = label.isNotEmpty ? '$label: $value' : value;
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2.5),
      decoration: BoxDecoration(
        color: vc.bg,
        borderRadius: BorderRadius.circular(radius),
        border:
            vc.borderColor != null ? Border.all(color: vc.borderColor!) : null,
      ),
      child: Text(
        displayText,
        style: TextStyle(
          fontSize: fontSize,
          fontWeight: fontWeight,
          color: vc.fg,
          height: 1.3,
        ),
      ),
    );
  }

  // 10. Divider
  Widget _buildDivider() {
    return const Padding(
      padding: EdgeInsets.symmetric(vertical: 2),
      child: Divider(
        height: 1,
        thickness: 1,
        color: AppColors.borderHairline,
      ),
    );
  }
}
