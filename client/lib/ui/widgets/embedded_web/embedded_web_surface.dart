import 'dart:io' show Platform;

import 'package:flutter/material.dart';

import '../../../icons/linear_icons.dart';
import '../../../services/playable_html_sanitizer.dart';
import '../../../theme/app_theme.dart';
import 'embedded_web_apple_android.dart';
import 'embedded_web_linux.dart';
import 'embedded_web_windows.dart';

export 'embedded_web_windows.dart' show prewarmWindowsWebView;

final RegExp _unsafeControlOrSpaceRegex = RegExp(r'[\x00-\x1F\x7F\s]');

/// Strictly permits ONLY `http://`, `https://`, and `about:blank` navigation
/// targets inside native embedded WebViews.
///
/// Rejects `file:`, `javascript:`, `data:`, `vbscript:`, `intent:`,
/// `content:`, `blob:`, and any other non-HTTP(S) scheme.
bool isAllowedNavigationUrl(String url) {
  final trimmed = url.trim();
  if (trimmed.isEmpty) return false;
  if (_unsafeControlOrSpaceRegex.hasMatch(trimmed)) return false;

  final lower = trimmed.toLowerCase();
  if (lower == 'about:blank') return true;

  final uri = Uri.tryParse(trimmed);
  if (uri == null) return false;
  if (uri.scheme != 'http' && uri.scheme != 'https') return false;
  if (uri.host.trim().isEmpty) return false;
  return true;
}

/// Builds a tiny read-only JS shim that intercepts `{type: 'openim:draft', text}`
/// calls to `window.parent.postMessage(...)` (or child-iframe `message` events)
/// on top-level native WebViews and forwards JSON payloads via [forwardCall].
///
/// [forwardCall] receives a local variable `p` holding the JSON string
/// `{"type":"openim:draft","text":...}`. All incoming payloads MUST still be
/// validated on the Dart side via [parseSandboxDraftMessage].
String buildOpenImDraftShimJs(String forwardCall) {
  return '(function(){'
      'if(window.__openimDraftShim)return;'
      'window.__openimDraftShim=1;'
      'function fwd(d){'
      "if(!d||typeof d!=='object'||d.type!=='openim:draft'||typeof d.text!=='string')return false;"
      'try{var p=JSON.stringify({type:"openim:draft",text:d.text});$forwardCall;return true;}catch(_){return false;}'
      '}'
      'var orig=window.postMessage&&window.postMessage.bind(window);'
      'if(orig){window.postMessage=function(m,t,tr){if(fwd(m))return;return orig(m,t,tr);};}'
      "window.addEventListener('message',function(e){if(e&&e.data)fwd(e.data);});"
      '})();';
}

/// Lightweight, cross-platform native in-app WebView surface for interactive
/// HTML artifacts (`playable_html`), web URLs (`playable_url`), and sandboxed
/// external Room Apps (`external_web`).
class EmbeddedWebSurface extends StatefulWidget {
  const EmbeddedWebSurface({
    super.key,
    this.htmlContent,
    this.sourceUrl,
    required this.title,
    this.onDraftShare,
    this.darkBackground = true,
  });

  final String? htmlContent;
  final String? sourceUrl;
  final String title;
  final void Function(String text)? onDraftShare;
  final bool darkBackground;

  @override
  State<EmbeddedWebSurface> createState() => _EmbeddedWebSurfaceState();
}

class _EmbeddedWebSurfaceState extends State<EmbeddedWebSurface> {
  double _progress = 0.0;
  bool _hasFirstLoad = false;

  @override
  void didUpdateWidget(covariant EmbeddedWebSurface oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.htmlContent != widget.htmlContent ||
        oldWidget.sourceUrl != widget.sourceUrl) {
      _progress = 0.0;
      _hasFirstLoad = false;
    }
  }

  void _handleProgress(double value) {
    if (!mounted) return;
    final clamped = value.clamp(0.0, 1.0);
    if ((clamped - _progress).abs() < 0.01 && clamped < 1.0) return;
    setState(() {
      _progress = clamped;
      if (clamped >= 1.0) {
        _hasFirstLoad = true;
      }
    });
  }

  void _handleFirstLoad() {
    if (!mounted || _hasFirstLoad) return;
    setState(() {
      _hasFirstLoad = true;
      _progress = 1.0;
    });
  }

  @override
  Widget build(BuildContext context) {
    if (Platform.environment.containsKey('FLUTTER_TEST')) {
      return EmbeddedWebFallbackCard(
        title: widget.title,
        sourceUrl: widget.sourceUrl,
        darkBackground: widget.darkBackground,
      );
    }

    final Widget? platformView = _buildPlatformWebView();
    if (platformView == null) {
      return EmbeddedWebFallbackCard(
        title: widget.title,
        sourceUrl: widget.sourceUrl,
        darkBackground: widget.darkBackground,
      );
    }

    final bgColor = widget.darkBackground
        ? const Color(0xFF0F172A)
        : Colors.white;
    final showProgress = _progress < 1.0;

    return ColoredBox(
      color: bgColor,
      child: Stack(
        fit: StackFit.expand,
        children: [
          AnimatedOpacity(
            opacity: _hasFirstLoad ? 1.0 : 0.0,
            duration: const Duration(milliseconds: 220),
            curve: Curves.easeOut,
            child: platformView,
          ),
          if (showProgress)
            Positioned(
              left: 0,
              right: 0,
              top: 0,
              child: IgnorePointer(
                child: SizedBox(
                  height: 2.5,
                  child: LinearProgressIndicator(
                    value: _progress > 0.02 ? _progress : null,
                    backgroundColor: Colors.transparent,
                    valueColor: const AlwaysStoppedAnimation<Color>(
                      AppColors.agentAccent,
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget? _buildPlatformWebView() {
    if (Platform.isAndroid || Platform.isIOS || Platform.isMacOS) {
      return AppleAndroidEmbeddedWebView(
        htmlContent: widget.htmlContent,
        sourceUrl: widget.sourceUrl,
        title: widget.title,
        onDraftShare: widget.onDraftShare,
        darkBackground: widget.darkBackground,
        onProgress: _handleProgress,
        onFirstLoad: _handleFirstLoad,
      );
    }
    if (Platform.isWindows) {
      return WindowsEmbeddedWebView(
        htmlContent: widget.htmlContent,
        sourceUrl: widget.sourceUrl,
        title: widget.title,
        onDraftShare: widget.onDraftShare,
        darkBackground: widget.darkBackground,
        onProgress: _handleProgress,
        onFirstLoad: _handleFirstLoad,
      );
    }
    if (Platform.isLinux) {
      return LinuxEmbeddedWebView(
        htmlContent: widget.htmlContent,
        sourceUrl: widget.sourceUrl,
        title: widget.title,
        onDraftShare: widget.onDraftShare,
        darkBackground: widget.darkBackground,
        onProgress: _handleProgress,
        onFirstLoad: _handleFirstLoad,
      );
    }
    return null;
  }
}

/// Safe fallback card shown in VM widget tests or when a native WebView
/// runtime is unavailable.
class EmbeddedWebFallbackCard extends StatelessWidget {
  const EmbeddedWebFallbackCard({
    super.key,
    required this.title,
    this.sourceUrl,
    this.darkBackground = true,
    this.subtitle,
  });

  final String title;
  final String? sourceUrl;
  final bool darkBackground;
  final String? subtitle;

  @override
  Widget build(BuildContext context) {
    final isUrl = sourceUrl != null && sourceUrl!.trim().isNotEmpty;
    final hostLabel = isUrl ? playableUrlHostLabel(sourceUrl) : '';
    final primaryTextColor = darkBackground
        ? Colors.white
        : AppColors.textPrimary;
    final secondaryTextColor = darkBackground
        ? Colors.white.withValues(alpha: 0.78)
        : AppColors.textSecondary;
    final accentColor = darkBackground
        ? const Color(0xFF5EEAD4)
        : AppColors.agentAccent;

    return Container(
      decoration: BoxDecoration(
        gradient: darkBackground
            ? const LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: [Color(0xFF0F172A), Color(0xFF1E293B)],
              )
            : null,
        color: darkBackground ? null : const Color(0xFFF8FAFC),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(
          color: darkBackground
              ? Colors.white.withValues(alpha: 0.14)
              : const Color(0xFFE2E8F0),
        ),
      ),
      padding: const EdgeInsets.all(24),
      alignment: Alignment.center,
      child: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Container(
            width: 52,
            height: 52,
            decoration: BoxDecoration(
              color: AppColors.agentAccent.withValues(alpha: 0.16),
              shape: BoxShape.circle,
              border: Border.all(
                color: AppColors.agentAccent.withValues(alpha: 0.45),
              ),
            ),
            alignment: Alignment.center,
            child: LinearIcon(
              isUrl ? LinearIconKind.link : LinearIconKind.code,
              size: 22,
              color: accentColor,
            ),
          ),
          const SizedBox(height: 12),
          Text(
            title,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            textAlign: TextAlign.center,
            style: TextStyle(
              fontSize: 15.5,
              fontWeight: FontWeight.w700,
              color: primaryTextColor,
            ),
          ),
          if (hostLabel.isNotEmpty) ...[
            const SizedBox(height: 4),
            Text(
              hostLabel,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              textAlign: TextAlign.center,
              style: TextStyle(
                fontSize: 12,
                color: accentColor.withValues(alpha: 0.9),
              ),
            ),
          ],
          const SizedBox(height: 8),
          Text(
            subtitle ?? '内嵌网页沙箱已就绪',
            textAlign: TextAlign.center,
            style: TextStyle(fontSize: 12.5, color: secondaryTextColor),
          ),
        ],
      ),
    );
  }
}
