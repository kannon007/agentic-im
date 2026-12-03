import 'dart:convert';
import 'dart:io' show Platform;

import 'package:flutter/foundation.dart';
import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:webview_flutter/webview_flutter.dart';

import '../../../services/playable_html_sanitizer.dart';
import 'embedded_web_surface.dart';

/// Native in-app WebView backed by `webview_flutter` for Android, iOS, and macOS.
class AppleAndroidEmbeddedWebView extends StatefulWidget {
  const AppleAndroidEmbeddedWebView({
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
  State<AppleAndroidEmbeddedWebView> createState() =>
      _AppleAndroidEmbeddedWebViewState();
}

class _AppleAndroidEmbeddedWebViewState
    extends State<AppleAndroidEmbeddedWebView> {
  static const String _draftChannelName = 'openimDraft';

  late final WebViewController _controller;
  bool _hasError = false;

  @override
  void initState() {
    super.initState();
    _initController();
  }

  void _initController() {
    final bgColor = widget.darkBackground
        ? const Color(0xFF0F172A)
        : Colors.white;
    final controller = WebViewController()
      ..setJavaScriptMode(JavaScriptMode.unrestricted)
      ..setBackgroundColor(bgColor)
      ..addJavaScriptChannel(
        _draftChannelName,
        onMessageReceived: _handleDraftMessage,
      )
      ..setNavigationDelegate(
        NavigationDelegate(
          onProgress: (int progress) {
            widget.onProgress?.call(progress / 100.0);
          },
          onPageFinished: (String _) {
            _injectDraftShim();
            widget.onProgress?.call(1.0);
            widget.onFirstLoad?.call();
          },
          onNavigationRequest: (NavigationRequest request) {
            if (isAllowedNavigationUrl(request.url)) {
              return NavigationDecision.navigate;
            }
            return NavigationDecision.prevent;
          },
        ),
      );

    _controller = controller;
    _loadCurrentContent();
  }

  @override
  void didUpdateWidget(covariant AppleAndroidEmbeddedWebView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.htmlContent != widget.htmlContent ||
        oldWidget.sourceUrl != widget.sourceUrl) {
      _hasError = false;
      _loadCurrentContent();
    }
  }

  Future<void> _loadCurrentContent() async {
    try {
      final rawUrl = widget.sourceUrl?.trim();
      if (rawUrl != null && rawUrl.isNotEmpty) {
        final cleanUrl = sanitizePlayableWebUrl(rawUrl);
        if (cleanUrl == null || !isAllowedNavigationUrl(cleanUrl)) {
          if (mounted) setState(() => _hasError = true);
          return;
        }
        await _controller.loadRequest(Uri.parse(cleanUrl));
        return;
      }

      final html = widget.htmlContent;
      if (html != null && html.isNotEmpty) {
        await _controller.loadHtmlString(
          buildSandboxedPlayableHtml(html),
          baseUrl: 'about:blank',
        );
        return;
      }

      if (mounted) setState(() => _hasError = true);
    } catch (_) {
      if (mounted) setState(() => _hasError = true);
    }
  }

  Future<void> _injectDraftShim() async {
    try {
      await _controller.runJavaScript(
        buildOpenImDraftShimJs(
          'window.$_draftChannelName&&window.$_draftChannelName.postMessage(p)',
        ),
      );
    } catch (_) {
      // Ignore JS injection errors if the WebView navigated away or disposed.
    }
  }

  void _handleDraftMessage(JavaScriptMessage message) {
    final callback = widget.onDraftShare;
    if (callback == null || !mounted) return;
    try {
      final decoded = jsonDecode(message.message);
      final draft = parseSandboxDraftMessage(decoded);
      if (draft != null) {
        callback(draft);
      }
    } catch (_) {
      // Ignore malformed draft payloads.
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_hasError) {
      return EmbeddedWebFallbackCard(
        title: widget.title,
        sourceUrl: widget.sourceUrl,
        darkBackground: widget.darkBackground,
        subtitle: '无法加载该网页内容',
      );
    }

    final gestureRecognizers = (Platform.isAndroid || Platform.isIOS)
        ? <Factory<OneSequenceGestureRecognizer>>{
            Factory<OneSequenceGestureRecognizer>(
              () => EagerGestureRecognizer(),
            ),
          }
        : const <Factory<OneSequenceGestureRecognizer>>{};

    return WebViewWidget(
      controller: _controller,
      gestureRecognizers: gestureRecognizers,
    );
  }
}
