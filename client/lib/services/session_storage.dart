import 'dart:convert';

import 'session_storage_stub.dart'
    if (dart.library.js_interop) 'session_storage_web.dart'
    if (dart.library.io) 'session_storage_io.dart';

/// Persisted live authentication session snapshot.
class StoredSession {
  const StoredSession({
    required this.token,
    required this.refreshToken,
    required this.userId,
    required this.serverUrl,
    this.username = '',
    this.displayName = '',
  });

  final String token;
  final String refreshToken;
  final String userId;
  final String serverUrl;
  final String username;
  final String displayName;

  Map<String, dynamic> toJson() => <String, dynamic>{
        'token': token,
        'refresh_token': refreshToken,
        'user_id': userId,
        'server_url': serverUrl,
        'username': username,
        'display_name': displayName,
      };

  String encode() => jsonEncode(toJson());

  static StoredSession? decode(String? raw) {
    if (raw == null || raw.trim().isEmpty) return null;
    try {
      final decoded = jsonDecode(raw);
      if (decoded is! Map<String, dynamic>) return null;
      final token = (decoded['token'] as String?) ?? '';
      final refreshToken = (decoded['refresh_token'] as String?) ?? '';
      final userId = (decoded['user_id'] as String?) ?? '';
      final serverUrl = (decoded['server_url'] as String?) ?? '';
      if (token.isEmpty && refreshToken.isEmpty) return null;
      return StoredSession(
        token: token,
        refreshToken: refreshToken,
        userId: userId,
        serverUrl: serverUrl,
        username: (decoded['username'] as String?) ?? '',
        displayName: (decoded['display_name'] as String?) ?? '',
      );
    } catch (_) {
      return null;
    }
  }
}

/// Platform-agnostic session storage abstraction.
abstract class SessionStorage {
  StoredSession? load();
  void save(StoredSession session);
  void clear();
}

Future<void> initSessionStorage() => initPlatformSessionStorage();

SessionStorage createSessionStorage() => createPlatformSessionStorage();
