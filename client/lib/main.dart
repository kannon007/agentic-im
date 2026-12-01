import 'dart:async';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show BrowserContextMenu;

import 'services/open_im_client.dart';
import 'state/app_store.dart';
import 'theme/app_theme.dart';
import 'ui/shell/open_im_shell.dart';

const bool _kEnvLive = bool.fromEnvironment('OPENIM_LIVE', defaultValue: false);
const String _kEnvServerUrl = String.fromEnvironment(
  'OPENIM_SERVER_URL',
  defaultValue: OpenImApiClient.defaultDevBaseUrl,
);
const String _kEnvDevUser = String.fromEnvironment(
  'OPENIM_DEV_USER',
  defaultValue: '',
);

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  if (kIsWeb) {
    unawaited(BrowserContextMenu.disableContextMenu());
  }
  runApp(const OpenImApp());
}

/// Root Flutter widget for `AgenticIM` (iOS, Android, Windows, macOS, Linux, Web).
class OpenImApp extends StatefulWidget {
  const OpenImApp({super.key, this.store});

  final AppStore? store;

  @override
  State<OpenImApp> createState() => _OpenImAppState();
}

class _OpenImAppState extends State<OpenImApp> {
  late final AppStore _ownedStore;
  late final bool _ownsStore;

  @override
  void initState() {
    super.initState();
    _ownsStore = widget.store == null;
    if (widget.store != null) {
      _ownedStore = widget.store!;
      return;
    }

    final qp = Uri.base.queryParameters;
    final liveParam = qp['live'];
    final isLive = _kEnvLive || liveParam == '1' || liveParam == 'true';
    if (!isLive) {
      _ownedStore = AppStore();
      return;
    }

    String serverUrl = (qp['server'] != null && qp['server']!.isNotEmpty)
        ? qp['server']!
        : _kEnvServerUrl;
    if ((qp['server'] == null || qp['server']!.isEmpty) &&
        kIsWeb &&
        (_kEnvServerUrl.isEmpty || _kEnvServerUrl == 'auto') &&
        (Uri.base.scheme == 'http' || Uri.base.scheme == 'https')) {
      serverUrl = Uri.base.origin;
    }
    final devUser = (qp['user'] != null && qp['user']!.isNotEmpty)
        ? qp['user']!
        : _kEnvDevUser;
    final joinCode = (qp['join'] ?? '').trim();

    _ownedStore = AppStore(
      apiClient: OpenImApiClient(baseUrl: serverUrl),
      liveSyncEnabled: true,
      seedInitialData: false,
    );
    if (joinCode.isNotEmpty) {
      _ownedStore.setPendingRoomInviteCode(joinCode);
    }
    unawaited(_ownedStore.bootstrapLiveSession(devUserId: devUser));
  }

  @override
  void dispose() {
    if (_ownsStore) {
      _ownedStore.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return MaterialApp(
      title: 'AgenticIM',
      debugShowCheckedModeBanner: false,
      theme: AppTheme.light(),
      home: OpenImShell(store: _ownedStore),
    );
  }
}
