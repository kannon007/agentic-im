import 'session_storage.dart';

Future<void> initPlatformSessionStorage() async {}

SessionStorage createPlatformSessionStorage() => _MemorySessionStorage();

class _MemorySessionStorage implements SessionStorage {
  static const String _storageKey = 'open_im_session_v1';
  final Map<String, String> _memory = <String, String>{};

  @override
  StoredSession? load() => StoredSession.decode(_memory[_storageKey]);

  @override
  void save(StoredSession session) {
    _memory[_storageKey] = session.encode();
  }

  @override
  void clear() {
    _memory.remove(_storageKey);
  }
}
