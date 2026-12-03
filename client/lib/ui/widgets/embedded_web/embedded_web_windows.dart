import 'dart:async';
import 'dart:convert';
import 'dart:io' show Directory, Platform;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:path_provider/path_provider.dart';
import 'package:webview_windows/webview_windows.dart';

import '../../../services/playable_html_sanitizer.dart';
import 'embedded_web_surface.dart';

Future<void>? _windowsWebViewEnvFuture;

/// Pre-initializes the shared Windows WebView2 environment once with an
/// isolated profile directory so the first embedded WebView opens smoothly.
Future<void> prewarmWindowsWebView() {
  return WindowsEmbeddedWebView.prewarmWindowsWebView();
}

/// Native in-app WebView backed by `webview_windows` (WebView2 Flutter Texture).
class WindowsEmbeddedWebView extends StatefulWidget {
  const WindowsEmbeddedWebView({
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

  /// Pre-initializes the WebView2 environment once using an isolated
  /// application-support / temp userData folder.
  static Future<void> prewarmWindowsWebView() {
    if (!Platform.isWindows || Platform.environment.containsKey('FLUTTER_TEST')) {
      return Future<void>.value();
    }
    return _windowsWebViewEnvFuture ??= _initWindowsEnvironment();
  }

  static Future<void> _initWindowsEnvironment() async {
    try {
      Directory baseDir;
      try {
        baseDir = await getApplicationSupportDirectory();
      } catch (_) {
        baseDir = Directory.systemTemp;
      }
      final profileDir = Directory(
        '${baseDir.path}${Platform.pathSeparator}openim_webview2_profile',
      );
      if (!profileDir.existsSync()) {
        await profileDir.create(recursive: true);
      }
      await WebviewController.initializeEnvironment(
        userDataPath: profileDir.path,
      );
    } on PlatformException {
      // Environment was already initialized or WebView2 runtime unavailable.
    } on MissingPluginException {
      // Running in an environment without the native Windows plugin registered.
    } catch (_) {
      // Allow controller.initialize() to surface any remaining runtime error.
    }
  }

  @override
  State<WindowsEmbeddedWebView> createState() => _WindowsEmbeddedWebViewState();
}

class _WindowsEmbeddedWebViewState extends State<WindowsEmbeddedWebView> {
  final WebviewController _controller = WebviewController();
  StreamSubscription<dynamic>? _webMessageSub;
  StreamSubscription<String>? _urlSub;
  StreamSubscription<LoadingState>? _loadingStateSub;

  bool _initStarted = false;
  bool _initialized = false;
  bool _hasError = false;
  String? _errorDetail;

  @override
  void initState() {
    super.initState();
    unawaited(_initWebView());
  }

  @override
  void didUpdateWidget(covariant WindowsEmbeddedWebView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if ((oldWidget.htmlContent != widget.htmlContent ||
            oldWidget.sourceUrl != widget.sourceUrl) &&
        _initialized) {
      unawaited(_loadCurrentContent());
    }
  }

  Future<void> _initWebView() async {
    try {
      await WindowsEmbeddedWebView.prewarmWindowsWebView();
      if (!mounted) return;
      _initStarted = true;
      await _controller.initialize();
      if (!mounted) return;

      final bgColor = widget.darkBackground
          ? const Color(0xFF0F172A)
          : Colors.white;
      await _controller.setBackgroundColor(bgColor);
      await _controller.setPopupWindowPolicy(WebviewPopupWindowPolicy.deny);
      await _controller.addScriptToExecuteOnDocumentCreated(
        buildOpenImDraftShimJs(
          'window.chrome&&window.chrome.webview&&window.chrome.webview.postMessage(p)',
        ),
      );

      _webMessageSub = _controller.webMessage.listen(
        _handleWebMessage,
        onError: (_) {},
      );
      _urlSub = _controller.url.listen(_handleUrlChanged, onError: (_) {});
      _loadingStateSub = _controller.loadingState.listen(
        _handleLoadingState,
        onError: (_) {},
      );

      _initialized = true;
      await _loadCurrentContent();
      if (mounted) setState(() {});
    } on PlatformException catch (e) {
      if (mounted) {
        setState(() {
          _hasError = true;
          _errorDetail = e.message;
        });
      }
    } on MissingPluginException {
      if (mounted) {
        setState(() {
          _hasError = true;
          _errorDetail = '未检测到 Windows WebView2 插件';
        });
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          _hasError = true;
          _errorDetail = 'Windows WebView2 初始化失败';
        });
      }
    }
  }

  Future<void> _loadCurrentContent() async {
    if (!_initialized || !mounted) return;
    try {
      final rawUrl = widget.sourceUrl?.trim();
      if (rawUrl != null && rawUrl.isNotEmpty) {
        final cleanUrl = sanitizePlayableWebUrl(rawUrl);
        if (cleanUrl == null || !isAllowedNavigationUrl(cleanUrl)) {
          if (mounted) {
            setState(() {
              _hasError = true;
              _errorDetail = '已拦截不安全的网页地址';
            });
          }
          return;
        }
        await _controller.loadUrl(cleanUrl);
        return;
      }

      final html = widget.htmlContent;
      if (html != null && html.isNotEmpty) {
        await _controller.loadStringContent(buildSandboxedPlayableHtml(html));
        return;
      }

      if (mounted) {
        setState(() {
          _hasError = true;
          _errorDetail = '无有效网页内容';
        });
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          _hasError = true;
          _errorDetail = '加载网页内容失败';
        });
      }
    }
  }

  void _handleWebMessage(dynamic raw) {
    final callback = widget.onDraftShare;
    if (callback == null || !mounted) return;
    try {
      final Object? payload = raw is String ? jsonDecode(raw) : raw;
      final draft = parseSandboxDraftMessage(payload);
      if (draft != null) {
        callback(draft);
      }
    } catch (_) {
      // Ignore non-JSON or unrelated WebView2 messages.
    }
  }

  void _handleUrlChanged(String url) {
    if (!_initialized || !mounted) return;
    if (url.isEmpty || isAllowedNavigationUrl(url)) return;
    unawaited(_controller.stop());
    unawaited(_controller.loadUrl('about:blank'));
  }

  void _handleLoadingState(LoadingState state) {
    if (!mounted) return;
    switch (state) {
      case LoadingState.none:
        break;
      case LoadingState.loading:
        widget.onProgress?.call(0.35);
        break;
      case LoadingState.navigationCompleted:
        widget.onProgress?.call(1.0);
        widget.onFirstLoad?.call();
        break;
    }
  }

  @override
  void dispose() {
    unawaited(_webMessageSub?.cancel());
    unawaited(_urlSub?.cancel());
    unawaited(_loadingStateSub?.cancel());
    if (_initStarted) {
      unawaited(_controller.dispose().catchError((_) {}));
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_hasError) {
      return EmbeddedWebFallbackCard(
        title: widget.title,
        sourceUrl: widget.sourceUrl,
        darkBackground: widget.darkBackground,
        subtitle: _errorDetail ?? '请确认系统已安装 Microsoft Edge WebView2 Runtime',
      );
    }
    if (!_initialized) {
      return ColoredBox(
        color: widget.darkBackground ? const Color(0xFF0F172A) : Colors.white,
      );
    }
    return Webview(_controller);
  }
}
