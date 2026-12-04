import 'dart:async';

import 'package:flutter/foundation.dart' show kIsWeb;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show BrowserContextMenu;
import 'package:flutter_localizations/flutter_localizations.dart';

import 'services/open_im_client.dart';
import 'services/session_storage.dart';
import 'state/app_store.dart';
import 'theme/app_theme.dart';
import 'ui/shell/open_im_shell.dart';

const String _kEnvServerUrl = String.fromEnvironment(
  'OPENIM_SERVER_URL',
  defaultValue: '',
);
const String _kEnvDevUser = String.fromEnvironment(
  'OPENIM_DEV_USER',
  defaultValue: '',
);

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await initSessionStorage();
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
    final queryServer = (qp['server'] ?? '').trim();
    final envServer = _kEnvServerUrl.trim();

    String serverUrl;
    if (queryServer.isNotEmpty) {
      serverUrl = queryServer;
    } else if (envServer.isNotEmpty && envServer != 'auto') {
      serverUrl = envServer;
    } else if (kIsWeb &&
        (Uri.base.scheme == 'http' || Uri.base.scheme == 'https')) {
      serverUrl = Uri.base.origin;
    } else {
      final savedServerUrl = !kIsWeb
          ? (createSessionStorage().load()?.serverUrl.trim() ?? '')
          : '';
      serverUrl = savedServerUrl.isNotEmpty
          ? savedServerUrl
          : OpenImApiClient.defaultDevBaseUrl;
    }

    final devUser = (qp['user'] != null && qp['user']!.isNotEmpty)
        ? qp['user']!
        : _kEnvDevUser;
    final joinCode = (qp['join'] ?? '').trim();

    _ownedStore = AppStore(
      apiClient: OpenImApiClient(baseUrl: serverUrl),
      liveSyncEnabled: true,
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
      locale: const Locale('zh', 'CN'),
      supportedLocales: const <Locale>[
        Locale('zh', 'CN'),
        Locale('en', 'US'),
      ],
      localizationsDelegates: GlobalMaterialLocalizations.delegates,
      theme: AppTheme.light(),
      home: OpenImShell(store: _ownedStore),
    );
  }
}
