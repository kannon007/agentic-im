import 'dart:io';

import 'package:path_provider/path_provider.dart';

import 'session_storage.dart';

const String _kSessionFileName = 'open_im_session_v1.json';

bool get _isFlutterTest => Platform.environment.containsKey('FLUTTER_TEST');

File? _sessionFile;
String? _cachedRaw;
bool _initialized = false;

/// Resolves the platform support directory once at startup and preloads any
/// persisted session JSON into memory for synchronous [SessionStorage] access.
Future<void> initPlatformSessionStorage() async {
  if (_initialized || _isFlutterTest) return;
  _initialized = true;
  try {
    final dir = await getApplicationSupportDirectory();
    final file = File('${dir.path}${Platform.pathSeparator}$_kSessionFileName');
    _sessionFile = file;
    if (await file.exists()) {
      _cachedRaw = await file.readAsString();
    }
  } catch (_) {
    _sessionFile = null;
    _cachedRaw = null;
  }
}

SessionStorage createPlatformSessionStorage() {
  if (_isFlutterTest) {
    return _MemoryIoSessionStorage();
  }
  return _FileSessionStorage();
}

class _FileSessionStorage implements SessionStorage {
  @override
  StoredSession? load() => StoredSession.decode(_cachedRaw);

  @override
  void save(StoredSession session) {
    final encoded = session.encode();
    _cachedRaw = encoded;
    final file = _sessionFile;
    if (file == null) return;
    try {
      if (!file.parent.existsSync()) {
        file.parent.createSync(recursive: true);
      }
      file.writeAsStringSync(encoded, flush: true);
    } catch (_) {
      // Ignore filesystem write failures; in-memory cache remains updated.
    }
  }

  @override
  void clear() {
    _cachedRaw = null;
    final file = _sessionFile;
    if (file == null) return;
    try {
      if (file.existsSync()) {
        file.deleteSync();
      }
    } catch (_) {
      // Ignore filesystem delete failures.
    }
  }
}

class _MemoryIoSessionStorage implements SessionStorage {
  String? _raw;

  @override
  StoredSession? load() => StoredSession.decode(_raw);

  @override
  void save(StoredSession session) {
    _raw = session.encode();
  }

  @override
  void clear() {
    _raw = null;
  }
}
