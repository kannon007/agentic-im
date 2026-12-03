import 'dart:async';

import 'package:flutter/material.dart';

import '../../services/clipboard_helper.dart';

/// Wraps [SelectionArea] with an [Actions] override for [CopySelectionTextIntent]
/// so `Ctrl+C` / `Cmd+C` (and optional selection context-menu copy) routes through
/// [copyTextToClipboard], which uses synchronous `execCommand('copy')` on plain
/// HTTP origins where `navigator.clipboard.writeText` is unavailable.
class HttpSafeSelectionArea extends StatefulWidget {
  const HttpSafeSelectionArea({
    super.key,
    required this.child,
    this.enableContextMenu = true,
    this.onSelectionChanged,
    this.onCopied,
  });

  final Widget child;
  final bool enableContextMenu;
  final ValueChanged<String>? onSelectionChanged;
  final ValueChanged<String>? onCopied;

  @override
  State<HttpSafeSelectionArea> createState() => _HttpSafeSelectionAreaState();
}

class _HttpSafeSelectionAreaState extends State<HttpSafeSelectionArea> {
  String _selectedText = '';

  void _copySelected() {
    final text = _selectedText;
    if (text.isEmpty) return;
    unawaited(
      copyTextToClipboard(text).then((ok) {
        if (ok && mounted) {
          widget.onCopied?.call(text);
        }
      }),
    );
  }

  Widget _buildContextMenu(
    BuildContext context,
    SelectableRegionState regionState,
  ) {
    final items = regionState.contextMenuButtonItems.map((item) {
      if (item.type == ContextMenuButtonType.copy) {
        return ContextMenuButtonItem(
          type: ContextMenuButtonType.copy,
          label: '复制',
          onPressed: () {
            _copySelected();
            regionState.hideToolbar();
          },
        );
      }
      if (item.type == ContextMenuButtonType.selectAll) {
        return ContextMenuButtonItem(
          type: ContextMenuButtonType.selectAll,
          label: '全选',
          onPressed: item.onPressed,
        );
      }
      return item;
    }).toList();
    return AdaptiveTextSelectionToolbar.buttonItems(
      anchors: regionState.contextMenuAnchors,
      buttonItems: items,
    );
  }

  /// No-op context menu builder used when [HttpSafeSelectionArea.enableContextMenu]
  /// is `false`. Passing `null` to [SelectionArea.contextMenuBuilder] crashes in
  /// Flutter's `SelectableRegionState._showToolbar` (which force-unwraps
  /// `widget.contextMenuBuilder!`) whenever the browser context menu is disabled
  /// and the user right-clicks a non-bubble area (e.g., an avatar or gutter).
  Widget _buildDisabledContextMenu(
    BuildContext context,
    SelectableRegionState regionState,
  ) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (regionState.mounted) {
        regionState.hideToolbar();
      }
    });
    return const SizedBox.shrink();
  }

  @override
  Widget build(BuildContext context) {
    return Actions(
      actions: <Type, Action<Intent>>{
        CopySelectionTextIntent: _HttpSafeCopySelectionAction(
          canCopy: () => _selectedText.isNotEmpty,
          onCopy: _copySelected,
        ),
      },
      child: SelectionArea(
        contextMenuBuilder: widget.enableContextMenu
            ? _buildContextMenu
            : _buildDisabledContextMenu,
        onSelectionChanged: (content) {
          _selectedText = content?.plainText ?? '';
          widget.onSelectionChanged?.call(_selectedText);
        },
        child: widget.child,
      ),
    );
  }
}

class _HttpSafeCopySelectionAction extends Action<CopySelectionTextIntent> {
  _HttpSafeCopySelectionAction({
    required this.canCopy,
    required this.onCopy,
  });

  final bool Function() canCopy;
  final VoidCallback onCopy;

  @override
  bool isEnabled(CopySelectionTextIntent intent) => canCopy();

  @override
  Object? invoke(CopySelectionTextIntent intent) {
    onCopy();
    return null;
  }
}
