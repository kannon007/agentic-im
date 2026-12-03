part of 'a2ui_renderer.dart';

extension _A2uiActions on _A2UITemplateViewState {
  // 11. JumpLink
  Widget? _buildJumpLink(Map<String, dynamic> node, _EvalScope scope) {
    final seq = _toInt(node['seq'], scope);
    if (seq == null || seq <= 0) return null;
    final rawLabel = _interpolate(node['label'], scope).trim();
    final label = rawLabel.isNotEmpty ? rawLabel : '定位原对话';

    return GestureDetector(
      onTap: () => widget.onJumpToSeq?.call(seq),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            label,
            style: const TextStyle(
              fontSize: 11,
              fontWeight: FontWeight.w600,
              color: AppColors.bubbleSelf,
            ),
          ),
          const SizedBox(width: 3),
          const LinearIcon(
            LinearIconKind.externalLink,
            size: 11,
            color: AppColors.bubbleSelf,
          ),
        ],
      ),
    );
  }

  // 12. Button
  Widget? _buildButton(Map<String, dynamic> node, _EvalScope scope) {
    final label = _interpolate(node['label'], scope).trim();
    if (label.isEmpty) return null;

    final action = node['action'];
    VoidCallback? onTap;
    if (action is Map) {
      final actionType = (action['type']?.toString() ?? '').trim();
      if (actionType == 'transition') {
        final target = _interpolate(action['to'], scope).trim();
        if (target.isNotEmpty && widget.onTransition != null) {
          onTap = () => widget.onTransition?.call(target);
        }
      } else if (actionType == 'jump_to_seq') {
        final seq = _toInt(action['seq'], scope);
        if (seq != null && seq > 0 && widget.onJumpToSeq != null) {
          onTap = () => widget.onJumpToSeq?.call(seq);
        }
      } else if (actionType == 'patch') {
        final rawFields = action['fields'];
        if (rawFields is Map && rawFields.isNotEmpty) {
          final resolved =
              _resolveTemplatePayload(rawFields, scope) as Map<String, dynamic>;
          if (resolved.isNotEmpty && widget.onPatchFields != null) {
            onTap = () => widget.onPatchFields?.call(resolved);
          }
        }
      } else if (actionType == 'bot_action') {
        final name = _interpolate(action['name'], scope).trim();
        if (name.isNotEmpty && widget.onBotAction != null) {
          final rawPayload = action['payload'];
          final payload = rawPayload is Map
              ? _resolveTemplatePayload(rawPayload, scope)
                  as Map<String, dynamic>
              : <String, dynamic>{};
          onTap = () => widget.onBotAction?.call(name, payload);
        }
      }
    }

    final style = _resolveStyle(
      node,
      scope,
      fallback: _TonePalette.defaultTone,
    );
    final effectiveVariant =
        style.variant ?? (style.tone == 'accent' ? 'solid' : 'soft');
    final vc = _resolveVariantColors(style.palette, effectiveVariant);
    final radius = _resolveRadius(style.radius, defaultRadius: 7.0);
    final fontSize = _resolveFontSize(style.size, defaultSize: 11.5);
    final fontWeight = _resolveFontWeight(
      style.weight,
      defaultWeight: FontWeight.w600,
    );

    return SelectionContainer.disabled(
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(radius),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 4),
          decoration: BoxDecoration(
            color: vc.bg,
            borderRadius: BorderRadius.circular(radius),
            border: vc.borderColor != null
                ? Border.all(color: vc.borderColor!)
                : null,
          ),
          child: Text(
            label,
            style: TextStyle(
              fontSize: fontSize,
              fontWeight: fontWeight,
              color: vc.fg,
              height: 1.25,
            ),
          ),
        ),
      ),
    );
  }

  // 13. ExternalLink
  Widget? _buildExternalLink(Map<String, dynamic> node, _EvalScope scope) {
    final rawUrl = _interpolate(node['url'], scope);
    final safeUrl = _sanitizeExternalLinkUrl(rawUrl);
    if (safeUrl == null) return null;

    final rawLabel = _interpolate(node['label'], scope).trim();
    final uri = Uri.tryParse(safeUrl);
    final label = rawLabel.isNotEmpty
        ? rawLabel
        : (uri != null && uri.host.isNotEmpty ? uri.host : safeUrl);

    final style = _resolveStyle(
      node,
      scope,
      fallback: _TonePalette.accent,
    );
    final fontSize = _resolveFontSize(style.size, defaultSize: 11.5);
    final fontWeight = _resolveFontWeight(
      style.weight,
      defaultWeight: FontWeight.w600,
    );

    return InkWell(
      onTap: () {
        if (widget.onOpenExternalUrl != null) {
          widget.onOpenExternalUrl!(safeUrl);
        } else {
          openExternalWebWindow(safeUrl);
        }
      },
      borderRadius: BorderRadius.circular(6),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 1),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              label,
              style: TextStyle(
                fontSize: fontSize,
                fontWeight: fontWeight,
                color: style.palette.fg,
              ),
            ),
            const SizedBox(width: 3),
            LinearIcon(
              LinearIconKind.externalLink,
              size: 11,
              color: style.palette.fg,
            ),
          ],
        ),
      ),
    );
  }

}
