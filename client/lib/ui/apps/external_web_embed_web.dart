import 'dart:js_interop';
import 'dart:ui_web' as ui_web;

import 'package:flutter/material.dart';

@JS('document.createElement')
external _JsIframeElement _createElement(String tag);

@JS('window.open')
external JSAny? _windowOpen(String url, String target, String features);

extension type _JsIframeElement._(JSObject _) implements JSObject {
  external set src(String value);
  external set referrerPolicy(String value);
  external void setAttribute(String name, String value);
  external _JsStyle get style;
}

extension type _JsStyle._(JSObject _) implements JSObject {
  external set width(String value);
  external set height(String value);
  external set border(String value);
  external set borderRadius(String value);
  external set backgroundColor(String value);
}

int _iframeCounter = 0;

Widget buildExternalWebIframe({
  required String safeUrl,
  required String originLabel,
  required bool hasContextToken,
  double height = 260,
}) {
  return _WebSandboxedIframe(
    safeUrl: safeUrl,
    originLabel: originLabel,
    height: height,
  );
}

bool launchExternalWebUrl(String safeUrl) {
  _windowOpen(safeUrl, '_blank', 'noopener,noreferrer');
  return true;
}

class _WebSandboxedIframe extends StatefulWidget {
  const _WebSandboxedIframe({
    required this.safeUrl,
    required this.originLabel,
    required this.height,
  });

  final String safeUrl;
  final String originLabel;
  final double height;

  @override
  State<_WebSandboxedIframe> createState() => _WebSandboxedIframeState();
}

class _WebSandboxedIframeState extends State<_WebSandboxedIframe> {
  late String _viewType;

  @override
  void initState() {
    super.initState();
    _registerFactory();
  }

  @override
  void didUpdateWidget(covariant _WebSandboxedIframe oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.safeUrl != widget.safeUrl) {
      _registerFactory();
    }
  }

  void _registerFactory() {
    _iframeCounter += 1;
    final viewType = 'openim-ext-web-$_iframeCounter';
    final targetUrl = widget.safeUrl;
    final label = widget.originLabel;
    ui_web.platformViewRegistry.registerViewFactory(viewType, (int viewId) {
      final iframe = _createElement('iframe');
      iframe.setAttribute('sandbox', 'allow-scripts allow-forms allow-popups');
      iframe.setAttribute('title', 'external-web-$label');
      iframe.referrerPolicy = 'no-referrer';
      iframe.style.width = '100%';
      iframe.style.height = '100%';
      iframe.style.border = 'none';
      iframe.style.borderRadius = '10px';
      iframe.style.backgroundColor = '#ffffff';
      iframe.src = targetUrl;
      return iframe;
    });
    _viewType = viewType;
  }

  @override
  Widget build(BuildContext context) {
    return ClipRRect(
      borderRadius: BorderRadius.circular(10),
      child: SizedBox(
        height: widget.height,
        child: HtmlElementView(viewType: _viewType),
      ),
    );
  }
}
