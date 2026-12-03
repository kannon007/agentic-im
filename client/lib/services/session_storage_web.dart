import 'dart:js_interop';

import 'session_storage.dart';

Future<void> initPlatformSessionStorage() async {}

SessionStorage createPlatformSessionStorage() => _WebSessionStorage();

@JS('window.localStorage')
external _JsStorage? get _localStorage;

extension type _JsStorage._(JSObject _) implements JSObject {
  external String? getItem(String key);
  external void setItem(String key, String value);
  external void removeItem(String key);
}

class _WebSessionStorage implements SessionStorage {
  static const String _storageKey = 'open_im_session_v1';

  @override
  StoredSession? load() {
    try {
      final raw = _localStorage?.getItem(_storageKey);
      return StoredSession.decode(raw);
    } catch (_) {
      return null;
    }
  }

  @override
  void save(StoredSession session) {
    try {
      _localStorage?.setItem(_storageKey, session.encode());
    } catch (_) {
      // Ignore storage quota or private browsing errors.
    }
  }

  @override
  void clear() {
    try {
      _localStorage?.removeItem(_storageKey);
    } catch (_) {
      // Ignore storage access errors.
    }
  }
}
