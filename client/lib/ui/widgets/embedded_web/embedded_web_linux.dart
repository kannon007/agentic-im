import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../../services/playable_html_sanitizer.dart';
import 'embedded_web_surface.dart';

/// Native in-app WebView bridge for Linux GTK3 `WebKit2GTK` overlay via
/// `MethodChannel('openim/linux_webview')`.
class LinuxEmbeddedWebView extends StatefulWidget {
  const LinuxEmbeddedWebView({
    super.key,
    this.htmlContent,
    this.sourceUrl,
    required this.title,
    this.onDraftShare,
    this.darkBackground = true,
    this.onProgress,
    this.onFirstLoad,
  });

  final String? htmlContent;
  final String? sourceUrl;
  final String title;
  final void Function(String text)? onDraftShare;
  final bool darkBackground;
  final void Function(double progress)? onProgress;
  final VoidCallback? onFirstLoad;

  @override
  State<LinuxEmbeddedWebView> createState() => _LinuxEmbeddedWebViewState();
}

class _LinuxEmbeddedWebViewState extends State<LinuxEmbeddedWebView>
    with WidgetsBindingObserver {
  static const MethodChannel _channel = MethodChannel('openim/linux_webview');
  static int _nextViewId = 1;
  static bool _handlerRegistered = false;
  static final Map<int, _LinuxEmbeddedWebViewState> _instances =
      <int, _LinuxEmbeddedWebViewState>{};

  late final int _viewId;
  final GlobalKey _surfaceKey = GlobalKey();
  Rect? _lastRect;
  bool _created = false;
  bool _pluginMissing = false;
  bool _hasError = false;

  static void _ensureChannelHandler() {
    if (_handlerRegistered) return;
    _handlerRegistered = true;
    _channel.setMethodCallHandler((MethodCall call) async {
      final args = call.arguments;
      if (args is! Map) return null;
      final id = args['id'];
      if (id is! int) return null;
      final state = _instances[id];
      if (state == null || !state.mounted) return null;

      switch (call.method) {
        case 'onDraft':
          state._handleIncomingDraft(args);
          break;
        case 'onProgress':
          state._handleIncomingProgress(args);
          break;
      }
      return null;
    });
  }

  @override
  void initState() {
    super.initState();
    _viewId = _nextViewId++;
    _ensureChannelHandler();
    _instances[_viewId] = this;
    WidgetsBinding.instance.addObserver(this);
    unawaited(_createNativeView());
  }

  @override
  void didUpdateWidget(covariant LinuxEmbeddedWebView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if ((oldWidget.htmlContent != widget.htmlContent ||
            oldWidget.sourceUrl != widget.sourceUrl) &&
        _created) {
      unawaited(_loadCurrentContent());
    }
    _scheduleRectSync();
  }

  @override
  void didChangeMetrics() {
    _scheduleRectSync();
  }

  Future<void> _createNativeView() async {
    try {
      await _channel.invokeMethod<void>('create', <String, dynamic>{
        'id': _viewId,
      });
      if (!mounted) {
        unawaited(_disposeNativeView());
        return;
      }
      _created = true;
      await _syncRectNow();
      await _channel.invokeMethod<void>('setVisible', <String, dynamic>{
        'id': _viewId,
        'visible': true,
      });
      await _loadCurrentContent();
    } on MissingPluginException {
      if (mounted) {
        setState(() => _pluginMissing = true);
      }
    } catch (_) {
      if (mounted) {
        setState(() => _hasError = true);
      }
    }
  }

  Future<void> _loadCurrentContent() async {
    if (!_created || !mounted) return;
    try {
      final rawUrl = widget.sourceUrl?.trim();
      if (rawUrl != null && rawUrl.isNotEmpty) {
        final cleanUrl = sanitizePlayableWebUrl(rawUrl);
        if (cleanUrl == null || !isAllowedNavigationUrl(cleanUrl)) {
          if (mounted) setState(() => _hasError = true);
          return;
        }
        await _channel.invokeMethod<void>('loadUrl', <String, dynamic>{
          'id': _viewId,
          'url': cleanUrl,
        });
        return;
      }

      final html = widget.htmlContent;
      if (html != null && html.isNotEmpty) {
        await _channel.invokeMethod<void>('loadHtml', <String, dynamic>{
          'id': _viewId,
          'html': buildSandboxedPlayableHtml(html),
        });
        return;
      }

      if (mounted) setState(() => _hasError = true);
    } on MissingPluginException {
      if (mounted) setState(() => _pluginMissing = true);
    } catch (_) {
      if (mounted) setState(() => _hasError = true);
    }
  }

  void _scheduleRectSync() {
    if (!_created || _pluginMissing || !mounted) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      unawaited(_syncRectNow());
    });
  }

  Future<void> _syncRectNow() async {
    if (!_created || _pluginMissing || !mounted) return;
    final box = _surfaceKey.currentContext?.findRenderObject() as RenderBox?;
    if (box == null || !box.hasSize || !box.attached) return;
    final topLeft = box.localToGlobal(Offset.zero);
    final size = box.size;
    final rect = Rect.fromLTWH(
      topLeft.dx,
      topLeft.dy,
      size.width,
      size.height,
    );
    if (_lastRect == rect) return;
    _lastRect = rect;
    try {
      await _channel.invokeMethod<void>('setRect', <String, dynamic>{
        'id': _viewId,
        'x': rect.left,
        'y': rect.top,
        'width': rect.width,
        'height': rect.height,
      });
    } on MissingPluginException {
      if (mounted) setState(() => _pluginMissing = true);
    } catch (_) {
      // Ignore transient layout sync errors.
    }
  }

  void _handleIncomingDraft(Map<dynamic, dynamic> args) {
    final callback = widget.onDraftShare;
    if (callback == null || !mounted) return;
    final draft = parseSandboxDraftMessage(<String, dynamic>{
      'type': 'openim:draft',
      'text': args['text'],
    });
    if (draft != null) {
      callback(draft);
    }
  }

  void _handleIncomingProgress(Map<dynamic, dynamic> args) {
    if (!mounted) return;
    final raw = args['progress'];
    if (raw is! num) return;
    final progress = raw.toDouble().clamp(0.0, 1.0);
    widget.onProgress?.call(progress);
    if (progress >= 1.0) {
      widget.onFirstLoad?.call();
    }
  }

  Future<void> _disposeNativeView() async {
    if (!_created) return;
    _created = false;
    try {
      await _channel.invokeMethod<void>('setVisible', <String, dynamic>{
        'id': _viewId,
        'visible': false,
      });
      await _channel.invokeMethod<void>('dispose', <String, dynamic>{
        'id': _viewId,
      });
    } catch (_) {
      // Ignore plugin errors during teardown.
    }
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _instances.remove(_viewId);
    unawaited(_disposeNativeView());
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_pluginMissing || _hasError) {
      return EmbeddedWebFallbackCard(
        title: widget.title,
        sourceUrl: widget.sourceUrl,
        darkBackground: widget.darkBackground,
        subtitle: _pluginMissing
            ? 'Linux WebKit2GTK 插件未就绪'
            : '无法加载该网页内容',
      );
    }

    _scheduleRectSync();
    return NotificationListener<ScrollNotification>(
      onNotification: (ScrollNotification _) {
        _scheduleRectSync();
        return false;
      },
      child: LayoutBuilder(
        builder: (BuildContext context, BoxConstraints constraints) {
          _scheduleRectSync();
          return SizedBox.expand(
            key: _surfaceKey,
            child: ColoredBox(
              color: widget.darkBackground
                  ? const Color(0xFF0F172A)
                  : Colors.white,
            ),
          );
        },
      ),
    );
  }
}
