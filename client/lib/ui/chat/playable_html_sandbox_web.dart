import 'dart:async';
import 'dart:convert';
import 'dart:js_interop';
import 'dart:js_interop_unsafe';
import 'dart:typed_data';
import 'dart:ui_web' as ui_web;

import 'package:flutter/material.dart';

import '../../services/playable_html_sanitizer.dart';

@JS('document')
external _JsDocument get _document;

@JS('window')
external _JsWindow get _window;

@JS('window.location.origin')
external String get _hostOrigin;

@JS('URL.createObjectURL')
external String _createObjectUrl(_JsBlob blob);

@JS('URL.revokeObjectURL')
external void _revokeObjectUrl(String url);

@JS('Object.is')
external bool _jsObjectIs(JSAny? a, JSAny? b);

extension type _JsStyle._(JSObject _) implements JSObject {
  external set width(String value);
  external set height(String value);
  external set border(String value);
  external set borderRadius(String value);
  external set backgroundColor(String value);
}

extension type _JsElement._(JSObject _) implements JSObject {
  external _JsStyle get style;
  external void setAttribute(String name, String value);
  external void removeAttribute(String name);
  external void addEventListener(String type, JSFunction listener);
  external void removeEventListener(String type, JSFunction listener);
  external void focus();
  external void blur();
  external void remove();
}

extension type _JsDocument._(JSObject _) implements JSObject {
  external _JsElement createElement(String tag);
  external _JsElement? querySelector(String selector);
}

extension type _JsWindow._(JSObject _) implements JSObject {
  external _JsWindow? open(String url, String target, [String features]);
  external set opener(JSAny? value);
  external void focus();
  external void addEventListener(String type, JSFunction listener);
  external void removeEventListener(String type, JSFunction listener);
}

extension type _JsMessageEvent._(JSObject _) implements JSObject {
  external JSAny? get data;
  external JSAny? get source;
}

@JS('Blob')
extension type _JsBlob._(JSObject _) implements JSObject {
  external factory _JsBlob(
    JSArray<JSAny> parts, [
    _BlobPropertyBag options,
  ]);
}

extension type _BlobPropertyBag._(JSObject _) implements JSObject {
  external factory _BlobPropertyBag({String type});
}

extension type _JsIframeElement._(JSObject _) implements _JsElement {
  external set src(String value);
  external set srcdoc(String value);
  external set referrerPolicy(String value);
  external JSAny? get contentWindow;
}

const int _maxExternalTabBlobUrls = 16;
final List<String> _externalTabBlobUrls = <String>[];

bool openPlayableHtmlInBrowserTabImpl({
  required String htmlContent,
  required String title,
}) {
  try {
    final wrapper = buildSandboxedExternalTabHtml(
      htmlContent,
      title: title,
    );
    final bytes = Uint8List.fromList(utf8.encode(wrapper));
    final blob = _JsBlob(
      <JSAny>[bytes.toJS].toJS,
      _BlobPropertyBag(type: 'text/html;charset=utf-8'),
    );
    final blobUrl = _createObjectUrl(blob);
    _externalTabBlobUrls.add(blobUrl);
    if (_externalTabBlobUrls.length > _maxExternalTabBlobUrls) {
      final oldest = _externalTabBlobUrls.removeAt(0);
      try {
        _revokeObjectUrl(oldest);
      } catch (_) {}
    }
    final opened = _window.open(blobUrl, '_blank');
    if (opened == null) return false;
    try {
      opened.opener = null;
    } catch (_) {}
    return true;
  } catch (_) {
    return false;
  }
}

bool openPlayableUrlInBrowserTabImpl(String url) {
  final cleanUrl = sanitizePlayableWebUrl(url);
  if (cleanUrl == null) return false;
  try {
    _window.open(cleanUrl, '_blank', 'noopener,noreferrer');
    return true;
  } catch (_) {
    return false;
  }
}

void restoreFlutterHostFocusImpl() {
  try {
    _window.focus();
    _document.querySelector('flutter-view')?.focus();
  } catch (_) {}
}

int _playableViewCounter = 0;

Widget buildPlayableHtmlPlayerImpl({
  String? htmlContent,
  String? sourceUrl,
  required String title,
  void Function(String text)? onDraftShare,
}) {
  return _WebPlayableHtmlPlayer(
    htmlContent: htmlContent,
    sourceUrl: sourceUrl,
    title: title,
    onDraftShare: onDraftShare,
  );
}

class _WebPlayableHtmlPlayer extends StatefulWidget {
  const _WebPlayableHtmlPlayer({
    this.htmlContent,
    this.sourceUrl,
    required this.title,
    this.onDraftShare,
  });

  final String? htmlContent;
  final String? sourceUrl;
  final String title;
  final void Function(String text)? onDraftShare;

  @override
  State<_WebPlayableHtmlPlayer> createState() => _WebPlayableHtmlPlayerState();
}

class _WebPlayableHtmlPlayerState extends State<_WebPlayableHtmlPlayer> {
  late String _viewType;
  _JsIframeElement? _iframe;
  JSFunction? _loadListener;
  JSFunction? _mouseLeaveListener;
  JSFunction? _messageListener;

  @override
  void initState() {
    super.initState();
    _attachMessageListener();
    _registerFactory();
  }

  void _attachMessageListener() {
    if (_messageListener != null) return;
    _messageListener = ((_JsMessageEvent event) {
      try {
        final callback = widget.onDraftShare;
        if (callback == null || !mounted) return;
        final cw = _iframe?.contentWindow;
        if (cw == null || !_jsObjectIs(event.source, cw)) return;
        final rawData = event.data;
        if (rawData == null || !rawData.isA<JSObject>()) return;
        final obj = rawData as JSObject;
        final rawType = obj.getProperty<JSAny?>('type'.toJS);
        if (rawType == null || !rawType.isA<JSString>()) return;
        if ((rawType as JSString).toDart != 'openim:draft') return;
        final rawText = obj.getProperty<JSAny?>('text'.toJS);
        if (rawText == null || !rawText.isA<JSString>()) return;
        final draftText = parseSandboxDraftMessage(<String, dynamic>{
          'type': 'openim:draft',
          'text': (rawText as JSString).toDart,
        });
        if (draftText != null) {
          callback(draftText);
        }
      } catch (_) {
        // Ignore malformed or unrelated cross-origin postMessage events.
      }
    }).toJS;
    _window.addEventListener('message', _messageListener!);
  }

  void _detachMessageListener() {
    final listener = _messageListener;
    _messageListener = null;
    if (listener != null) {
      try {
        _window.removeEventListener('message', listener);
      } catch (_) {}
    }
  }

  @override
  void didUpdateWidget(covariant _WebPlayableHtmlPlayer oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.htmlContent != widget.htmlContent ||
        oldWidget.sourceUrl != widget.sourceUrl) {
      _cleanupIframe();
      _registerFactory();
    }
  }

  void _cleanupIframe() {
    final iframe = _iframe;
    final loadListener = _loadListener;
    final mouseLeaveListener = _mouseLeaveListener;
    _iframe = null;
    _loadListener = null;
    _mouseLeaveListener = null;
    if (iframe != null) {
      if (loadListener != null) {
        try {
          iframe.removeEventListener('load', loadListener);
        } catch (_) {}
      }
      if (mouseLeaveListener != null) {
        try {
          iframe.removeEventListener('mouseleave', mouseLeaveListener);
        } catch (_) {}
      }
      try {
        iframe.blur();
        iframe.removeAttribute('srcdoc');
        iframe.srcdoc = '';
        iframe.src = 'about:blank';
        iframe.remove();
      } catch (_) {}
    }
    restoreFlutterHostFocusImpl();
    Timer.run(restoreFlutterHostFocusImpl);
  }

  void _registerFactory() {
    _playableViewCounter += 1;
    final viewType = 'openim-playable-play-$_playableViewCounter';
    final cleanUrl = sanitizePlayableWebUrl(widget.sourceUrl);
    final isUrl = cleanUrl != null;
    final safeDoc = isUrl
        ? ''
        : buildSandboxedPlayableHtml(widget.htmlContent ?? '');
    final sandboxPolicy = isUrl
        ? computeUrlIframeSandbox(cleanUrl, hostOrigin: _hostOrigin)
        : 'allow-scripts allow-forms allow-pointer-lock';
    final label = widget.title;

    ui_web.platformViewRegistry.registerViewFactory(viewType, (int viewId) {
      final iframe = _document.createElement('iframe') as _JsIframeElement;
      iframe.setAttribute('sandbox', sandboxPolicy);
      iframe.setAttribute('title', 'playable-html-$label');
      iframe.setAttribute('tabindex', '0');
      iframe.referrerPolicy = 'no-referrer';
      iframe.style.width = '100%';
      iframe.style.height = '100%';
      iframe.style.border = 'none';
      iframe.style.borderRadius = '0';
      iframe.style.backgroundColor = '#0f172a';
      _loadListener = ((JSAny? _) {
        try {
          iframe.focus();
        } catch (_) {}
      }).toJS;
      iframe.addEventListener('load', _loadListener!);
      _mouseLeaveListener = ((JSAny? _) {
        try {
          iframe.blur();
        } catch (_) {}
        restoreFlutterHostFocusImpl();
      }).toJS;
      iframe.addEventListener('mouseleave', _mouseLeaveListener!);
      if (isUrl) {
        iframe.src = cleanUrl;
      } else {
        iframe.srcdoc = safeDoc;
      }
      _iframe = iframe;
      return iframe;
    });
    _viewType = viewType;
  }

  @override
  void dispose() {
    _detachMessageListener();
    _cleanupIframe();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return SizedBox.expand(
      child: HtmlElementView(
        key: ValueKey<String>(_viewType),
        viewType: _viewType,
      ),
    );
  }
}
