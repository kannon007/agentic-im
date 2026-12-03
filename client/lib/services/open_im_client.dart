import 'dart:async';
import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:http/http.dart' as http;

import '../models/im_models.dart';
import 'ws_transport.dart';

part 'open_im_api_endpoints.dart';
part 'open_im_api_social.dart';
part 'open_im_ws_client.dart';

class OpenImApiException implements Exception {
  const OpenImApiException(this.statusCode, this.message);

  final int statusCode;
  final String message;

  @override
  String toString() => 'OpenImApiException($statusCode): $message';
}

/// Generates unique client-side idempotency keys (`client_msg_id`).
class ClientMsgIdGenerator {
  ClientMsgIdGenerator({Random? random}) : _random = random ?? Random();

  final Random _random;
  int _counter = 0;

  String next({DateTime? now}) {
    _counter += 1;
    final ts = (now ?? DateTime.now()).millisecondsSinceEpoch.toRadixString(36);
    final seq = _counter.toRadixString(36).padLeft(3, '0');
    final suffix = _random.nextInt(0xFFFFFF).toRadixString(16).padLeft(6, '0');
    return 'cm_${ts}_${seq}_$suffix';
  }
}

/// Validates external URLs for `external_web` mounts and Markdown chips.
/// Rejects `javascript:`, `data:`, `file:`, and non-http(s) schemes.
bool isSafeExternalHttpUrl(String raw) {
  final trimmed = raw.trim();
  if (trimmed.isEmpty) return false;
  final lower = trimmed.toLowerCase();
  if (lower.startsWith('javascript:') ||
      lower.startsWith('data:') ||
      lower.startsWith('file:')) {
    return false;
  }
  final uri = Uri.tryParse(trimmed);
  if (uri == null) return false;
  return (uri.scheme == 'https' || uri.scheme == 'http') && uri.host.isNotEmpty;
}

/// Real HTTP REST client for `open-im-server` v1 endpoints.
class OpenImApiClient {
  OpenImApiClient({
    this.baseUrl = defaultDevBaseUrl,
    this.workspaceId = 'ws_default',
    this.bearerToken,
    this.refreshToken,
    this.onTokenRefreshed,
    http.Client? httpClient,
    ClientMsgIdGenerator? idGenerator,
  }) : _http = httpClient ?? http.Client(),
       _idGen = idGenerator ?? ClientMsgIdGenerator();

  static const String defaultDevBaseUrl = 'http://127.0.0.1:8090';

  final String baseUrl;
  final String workspaceId;
  final http.Client _http;
  final ClientMsgIdGenerator _idGen;
  String? bearerToken;
  String? refreshToken;
  FutureOr<void> Function(AuthSessionResult refreshed)? onTokenRefreshed;
  Completer<bool>? _refreshInFlight;

  Uri _uri(String path, [Map<String, String>? query]) {
    final normalizedBase =
        baseUrl.endsWith('/') ? baseUrl.substring(0, baseUrl.length - 1) : baseUrl;
    final normalizedPath = path.startsWith('/') ? path : '/$path';
    final base = Uri.parse('$normalizedBase$normalizedPath');
    if (query == null || query.isEmpty) return base;
    return base.replace(queryParameters: query);
  }

  Map<String, String> _headers() {
    final headers = <String, String>{
      'Content-Type': 'application/json; charset=utf-8',
      'Accept': 'application/json',
    };
    final tok = bearerToken;
    if (tok != null && tok.isNotEmpty) {
      headers['Authorization'] = 'Bearer $tok';
    }
    return headers;
  }

  Future<bool> _tryRefreshOnce() async {
    final existing = _refreshInFlight;
    if (existing != null) {
      return existing.future;
    }
    final rt = refreshToken;
    if (rt == null || rt.isEmpty) {
      return false;
    }
    final completer = Completer<bool>();
    _refreshInFlight = completer;
    try {
      final refreshed = await refreshSession(rt);
      final ok = refreshed.token.isNotEmpty;
      completer.complete(ok);
      return ok;
    } catch (_) {
      completer.complete(false);
      return false;
    } finally {
      if (identical(_refreshInFlight, completer)) {
        _refreshInFlight = null;
      }
    }
  }

  Future<http.Response> _sendWithRefresh(
    Future<http.Response> Function() send, {
    required bool allowRefresh,
  }) async {
    var res = await send();
    if (res.statusCode == 401 &&
        allowRefresh &&
        refreshToken != null &&
        refreshToken!.isNotEmpty) {
      final refreshed = await _tryRefreshOnce();
      if (refreshed) {
        res = await send();
      }
    }
    return res;
  }

  Future<Map<String, dynamic>> _request(
    String method,
    String path, {
    Map<String, String>? query,
    Map<String, dynamic>? body,
    bool allowRefresh = true,
  }) async {
    final uri = _uri(path, query);
    final encoded = body != null ? jsonEncode(body) : null;
    final res = await _sendWithRefresh(
      () {
        switch (method) {
          case 'GET':
            return _http.get(uri, headers: _headers());
          case 'POST':
            return _http.post(uri, headers: _headers(), body: encoded);
          case 'PUT':
            return _http.put(uri, headers: _headers(), body: encoded);
          case 'PATCH':
            return _http.patch(uri, headers: _headers(), body: encoded);
          case 'DELETE':
            return _http.delete(uri, headers: _headers(), body: encoded);
          default:
            throw ArgumentError('Unsupported HTTP method: $method');
        }
      },
      allowRefresh: allowRefresh,
    );
    final rawText = res.bodyBytes.isNotEmpty ? utf8.decode(res.bodyBytes) : '';
    Map<String, dynamic> map = <String, dynamic>{};
    if (rawText.isNotEmpty) {
      try {
        final decoded = jsonDecode(rawText);
        if (decoded is Map<String, dynamic>) {
          map = decoded;
        } else {
          map = <String, dynamic>{'data': decoded};
        }
      } catch (_) {
        map = <String, dynamic>{'error': rawText};
      }
    }
    if (res.statusCode < 200 || res.statusCode >= 300) {
      final errMsg = (map['error'] as String?) ?? 'HTTP ${res.statusCode}';
      throw OpenImApiException(res.statusCode, errMsg);
    }
    return map;
  }

  Future<String> devLogin(String userId) async {
    final res = await _request(
      'POST',
      '/v1/auth/dev-token',
      body: {'user_id': userId},
      allowRefresh: false,
    );
    final token = (res['token'] as String?) ?? '';
    if (token.isNotEmpty) {
      bearerToken = token;
    }
    return token;
  }

  AuthSessionResult _applyAuthResult(Map<String, dynamic> res) {
    final session = AuthSessionResult.fromJson(res);
    if (session.token.isNotEmpty) {
      bearerToken = session.token;
    }
    if (session.refreshToken.isNotEmpty) {
      refreshToken = session.refreshToken;
    }
    return session;
  }

  Future<AuthSessionResult> register({
    required String username,
    required String passcode,
    String? displayName,
    String? inviteCode,
  }) async {
    final res = await _request(
      'POST',
      '/v1/auth/register',
      body: {
        'username': username,
        'password': passcode,
        if (displayName != null && displayName.isNotEmpty)
          'display_name': displayName,
        if (inviteCode != null && inviteCode.isNotEmpty)
          'invite_code': inviteCode,
      },
      allowRefresh: false,
    );
    return _applyAuthResult(res);
  }

  Future<AuthSessionResult> login({
    required String username,
    required String passcode,
  }) async {
    final res = await _request(
      'POST',
      '/v1/auth/login',
      body: {
        'username': username,
        'password': passcode,
      },
      allowRefresh: false,
    );
    return _applyAuthResult(res);
  }

  Future<AuthSessionResult> refreshSession(String refreshToken) async {
    final res = await _request(
      'POST',
      '/v1/auth/refresh',
      body: {'refresh_token': refreshToken},
      allowRefresh: false,
    );
    final session = _applyAuthResult(res);
    await onTokenRefreshed?.call(session);
    return session;
  }

  Future<void> logout(String? refreshToken) async {
    try {
      await _request(
        'POST',
        '/v1/auth/logout',
        body: {
          if (refreshToken != null && refreshToken.isNotEmpty)
            'refresh_token': refreshToken,
        },
        allowRefresh: false,
      );
    } finally {
      bearerToken = null;
      this.refreshToken = null;
    }
  }

  Future<UserProfile> getMyProfile() async {
    final res = await _request('GET', '/v1/me/profile');
    final userMap = (res['user'] as Map<String, dynamic>?) ?? res;
    return UserProfile.fromJson(userMap);
  }

  Future<UserProfile> updateMyProfile({
    String? displayName,
    String? avatarUrl,
    String? bio,
  }) async {
    final res = await _request(
      'PATCH',
      '/v1/me/profile',
      body: {
        'display_name': ?displayName,
        'avatar_url': ?avatarUrl,
        'bio': ?bio,
      },
    );
    final userMap = (res['user'] as Map<String, dynamic>?) ?? res;
    return UserProfile.fromJson(userMap);
  }

  Future<void> changePassword({
    required String currentPassword,
    required String newPassword,
  }) async {
    await _request(
      'POST',
      '/v1/me/password',
      body: {
        'current_password': currentPassword,
        'new_password': newPassword,
      },
    );
  }

  Future<MeSyncResponse> getMeSync({int afterPts = 0, int limit = 100}) async {
    final res = await _request(
      'GET',
      '/v1/me/sync',
      query: {
        'after_pts': '$afterPts',
        'limit': '$limit',
        'workspace_id': workspaceId,
      },
    );
    return MeSyncResponse.fromJson(res);
  }

  void dispose() {
    _http.close();
  }
}
