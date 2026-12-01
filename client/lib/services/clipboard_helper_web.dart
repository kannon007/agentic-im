import 'dart:js_interop';

@JS('window.isSecureContext')
external bool? get _isSecureContext;

@JS('navigator.clipboard')
external _JsClipboard? get _navigatorClipboard;

@JS('document')
external _JsDocument? get _document;

@JS('window.history')
external _JsHistory? get _history;

extension type _JsClipboard._(JSObject _) implements JSObject {
  external JSPromise<JSAny?> writeText(String text);
}

extension type _JsDocument._(JSObject _) implements JSObject {
  external _JsElement? get body;
  external _JsElement? get activeElement;
  external _JsTextareaElement createElement(String tag);
  external bool execCommand(String command);
}

extension type _JsElement._(JSObject _) implements JSObject {
  external void appendChild(_JsElement node);
  external void remove();
  external void focus();
}

extension type _JsTextareaElement._(JSObject _) implements _JsElement {
  external set value(String v);
  external set readOnly(bool v);
  external _JsStyle get style;
  external void select();
  external void setSelectionRange(int start, int end);
}

extension type _JsStyle._(JSObject _) implements JSObject {
  external set position(String v);
  external set top(String v);
  external set left(String v);
  external set opacity(String v);
  external set width(String v);
  external set height(String v);
  external set fontSize(String v);
}

extension type _JsHistory._(JSObject _) implements JSObject {
  external void replaceState(JSAny? data, String unused, String url);
}

bool _syncExecCommandCopy(String text) {
  final doc = _document;
  final body = doc?.body;
  if (doc == null || body == null) return false;

  final prevFocused = doc.activeElement;
  final ta = doc.createElement('textarea');
  try {
    ta.value = text;
    ta.readOnly = true;
    ta.style.position = 'fixed';
    ta.style.top = '0';
    ta.style.left = '-9999px';
    ta.style.opacity = '0';
    ta.style.width = '1px';
    ta.style.height = '1px';
    // Prevent iOS Safari zoom when focusing off-screen textarea.
    ta.style.fontSize = '16px';
    body.appendChild(ta);
    ta.focus();
    ta.select();
    ta.setSelectionRange(0, text.length);
    return doc.execCommand('copy');
  } catch (_) {
    return false;
  } finally {
    try {
      ta.remove();
    } catch (_) {}
    try {
      prevFocused?.focus();
    } catch (_) {}
  }
}

Future<bool> platformCopyTextToClipboard(String text) async {
  // Check secure context synchronously before any await so execCommand preserves
  // user gesture activation on plain HTTP origins.
  final secure = _isSecureContext == true;
  final clip = _navigatorClipboard;
  if (!secure || clip == null) {
    return _syncExecCommandCopy(text);
  }
  try {
    await clip.writeText(text).toDart;
    return true;
  } catch (_) {
    return _syncExecCommandCopy(text);
  }
}

void platformReplaceBrowserUrlCleanJoinParam() {
  try {
    final base = Uri.base;
    if (!base.queryParameters.containsKey('join')) return;
    final remaining = Map<String, String>.from(base.queryParameters)
      ..remove('join');
    final cleaned = Uri(
      scheme: base.scheme,
      userInfo: base.userInfo,
      host: base.host,
      port: base.hasPort ? base.port : null,
      path: base.path,
      queryParameters: remaining.isEmpty ? null : remaining,
      fragment: base.hasFragment ? base.fragment : null,
    );
    _history?.replaceState(null, '', cleaned.toString());
  } catch (_) {
    // Ignore history API errors in restricted contexts.
  }
}
