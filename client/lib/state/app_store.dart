import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';

import '../models/im_models.dart';
import '../services/clipboard_helper.dart';
import '../services/open_im_client.dart';
import '../services/playable_html_sanitizer.dart';
import '../services/session_storage.dart';
import '../services/web_notify.dart';

part 'app_store_apps.dart';
part 'app_store_auth.dart';
part 'app_store_bots.dart';
part 'app_store_media.dart';
part 'app_store_messaging.dart';
part 'app_store_rooms.dart';
part 'app_store_search.dart';
part 'app_store_social.dart';
part 'app_store_sync.dart';
part 'app_store_ws.dart';

enum RailTab { chats, assistant }

enum AssistantSubTab { bots, delegation }

enum SidebarFilter { all, unread, bots }

enum DrawerMode { none, app, groupSettings, botProfile }

class KeyModalTarget {
  const KeyModalTarget.bot(this.botId) : isDelegation = false;
  const KeyModalTarget.delegation()
      : isDelegation = true,
        botId = null;

  final bool isDelegation;
  final String? botId;
}

class AppTemplateDef {
  const AppTemplateDef({
    required this.id,
    required this.icon,
    required this.name,
    required this.states,
  });

  final String id;
  final String icon;
  final String name;
  final List<String> states;

  AppSpec toSpec({List<String> writerBots = const [], String origin = 'admin_manual'}) {
    return AppSpec(
      appId: id,
      name: name,
      runtime: AppRuntime.declarative,
      icon: icon,
      version: 1,
      origin: origin,
      states: states,
      writerBots: writerBots,
      maintainerBots: writerBots,
    );
  }
}

const Map<String, AppTemplateDef> kOfficialAppTemplates = {
  'team-tasks': AppTemplateDef(
    id: 'team-tasks',
    icon: 'tasks',
    name: '群待办清单',
    states: ['全部', '待处理', '进行中', '已完成'],
  ),
  'secondhand-board': AppTemplateDef(
    id: 'secondhand-board',
    icon: 'pin',
    name: '闲置清单',
    states: ['全部', '在售', '已预订', '已出'],
  ),
  'camp-split': AppTemplateDef(
    id: 'camp-split',
    icon: 'split',
    name: '露营 AA 记账',
    states: ['全部', '待结算', '已结清'],
  ),
  'group-vote': AppTemplateDef(
    id: 'group-vote',
    icon: 'vote',
    name: '群投票',
    states: ['全部', '进行中', '已截止'],
  ),
};

class ToastNotification {
  const ToastNotification({required this.text, this.isWarn = false});

  final String text;
  final bool isWarn;
}

/// Auto-generated credentials created during one-click browser registration.
class QuickRegisteredCredentials {
  const QuickRegisteredCredentials({
    required this.username,
    required this.passcode,
    required this.displayName,
  });

  final String username;
  final String passcode;
  final String displayName;
}

/// Reactive application store synchronizing local UI state with `OpenImApiClient`
/// and `OpenImWsClient`. Starts empty by default; optional initial state maps
/// are accepted for dependency injection in unit and widget tests.
class AppStore extends ChangeNotifier {
  AppStore({
    OpenImApiClient? apiClient,
    SessionStorage? sessionStorage,
    this.liveSyncEnabled = false,
    this.streamInactivityTimeout = const Duration(seconds: 15),
    String? currentUserId,
    String? initialActiveRoomId,
    Map<String, UserProfile>? users,
    List<BotAccount>? bots,
    Map<String, RoomState>? rooms,
    Map<String, DelegationConfig>? delegations,
    List<FriendEntry>? friends,
    Map<String, DraftSuggestion>? draftsByRoom,
  })  : _apiClient = apiClient ?? OpenImApiClient(),
        _sessionStorage = sessionStorage ?? createSessionStorage(),
        _idGen = ClientMsgIdGenerator(),
        isAuthenticated = !liveSyncEnabled,
        actorId = currentUserId ?? '',
        activeRoomId = initialActiveRoomId ??
            ((rooms != null && rooms.isNotEmpty) ? rooms.keys.first : '') {
    _apiClient.onTokenRefreshed = _handleTokenRefreshed;
    if (users != null) {
      this.users.addAll(users);
    }
    if (bots != null) {
      this.bots.addAll(bots);
    }
    if (rooms != null) {
      this.rooms.addAll(rooms);
    }
    if (delegations != null) {
      this.delegations.addAll(delegations);
    }
    if (friends != null) {
      friendsList = List<FriendEntry>.from(friends);
    }
    if (draftsByRoom != null) {
      this.draftsByRoom.addAll(draftsByRoom);
    }
  }

  final OpenImApiClient _apiClient;
  final SessionStorage _sessionStorage;
  final ClientMsgIdGenerator _idGen;
  final bool liveSyncEnabled;
  final Duration streamInactivityTimeout;

  // Auth & Profile state
  bool isAuthenticated;
  bool authBusy = false;
  String? authError;
  String? refreshToken;
  String? myBio;
  String? myUsername;
  String? pendingRoomInviteCode;
  QuickRegisteredCredentials? pendingQuickCredentials;

  OpenImWsClient? _wsClient;
  int _lastPts = 0;
  int _recoveryCount = 0;
  int _optimisticSeqCounter = 0;
  final Map<String, MeSyncRoomSummary> _roomSummaries =
      <String, MeSyncRoomSummary>{};
  final Map<String, Uint8List> _artifactBytesCache = <String, Uint8List>{};
  final Map<String, Future<Uint8List?>> _artifactInFlight =
      <String, Future<Uint8List?>>{};
  String? uploadingFileName;
  double uploadProgress = 0.0;
  String? failedUploadName;
  Uint8List? _failedUploadBytes;
  String? _failedUploadMime;
  int? _failedDurationMs;
  String? _failedUploadRoomId;
  final Map<String, ({int expiresAt, Map<String, dynamic> claims, String token})>
      externalWebContexts =
      <String, ({int expiresAt, Map<String, dynamic> claims, String token})>{};

  // Navigation & UI state
  RailTab railTab = RailTab.chats;
  AssistantSubTab assistantTab = AssistantSubTab.bots;
  SidebarFilter sidebarFilter = SidebarFilter.all;
  String searchQuery = '';
  String actorId;
  String activeRoomId;
  bool mobileInChat = true;
  DrawerMode drawerMode = DrawerMode.none;
  String? activeAppId;
  String activeAppFilter = '全部';
  int? highlightedSeq;
  int? replyToSeq;
  bool showAddEntityForm = false;
  String? editingEntityId;
  String? confirmDeleteBotId;
  bool confirmRotateKey = false;
  bool revealKey = false;
  KeyModalTarget? activeKeyModalTarget;
  ToastNotification? toast;
  Timer? _toastTimer;
  Timer? _highlightTimer;
  Timer? _searchDebounceTimer;
  Timer? _draftNotifyTimer;
  int _searchGeneration = 0;

  // Phase D: Multi-select, scoped search, per-room drafts & unread scroll pill
  bool multiSelectMode = false;
  final Set<int> selectedMessageSeqs = <int>{};
  List<MessageSearchResult> messageSearchResults = <MessageSearchResult>[];
  bool searchingMessages = false;
  final Map<String, String> composerDraftsByRoom = <String, String>{};
  int _composerDraftRevision = 0;
  int get composerDraftRevision => _composerDraftRevision;
  int newMessagesBelowCount = 0;
  bool isChatScrolledUp = false;

  // Inline A2UI per-(roomId, seq) action in-flight / cooldown guard
  static const Duration a2uiActionCooldown = Duration(seconds: 2);
  final Set<String> pendingA2UIActionKeys = <String>{};
  final Map<String, Timer> _pendingA2UIActionTimers = <String, Timer>{};
  final Map<String, int> _pendingA2UIActionEpochs = <String, int>{};
  int _a2uiActionEpoch = 0;

  static String a2uiActionKey(String roomId, int seq) => '$roomId:$seq';

  bool isA2UIActionPending(String roomId, int seq) =>
      pendingA2UIActionKeys.contains(a2uiActionKey(roomId, seq));

  // Phase E: Social / Friends, Preferences, Typing & Notifications
  List<FriendEntry> friendsList = <FriendEntry>[];
  List<FriendRequestEntry> incomingFriendRequests = <FriendRequestEntry>[];
  List<FriendRequestEntry> outgoingFriendRequests = <FriendRequestEntry>[];
  List<FriendEntry> blockedUsers = <FriendEntry>[];
  List<UserSearchEntry> userSearchResults = <UserSearchEntry>[];
  bool searchingUsers = false;
  bool friendsLoading = false;
  final Map<String, String> contactAliases = <String, String>{};
  final Set<String> blockedUserIds = <String>{};
  final Map<String, RoomPreference> roomPreferences = <String, RoomPreference>{};
  final Map<String, Map<String, TypingIndicator>> typingByRoom =
      <String, Map<String, TypingIndicator>>{};
  final Map<String, Timer> _typingExpiryTimers = <String, Timer>{};
  DateTime? _lastTypingSentAt;
  String? _lastTypingRoomId;
  bool _wasTypingSent = false;
  bool desktopNotificationsEnabled = false;
  bool soundChimeEnabled = true;
  @visibleForTesting
  void Function(String title, String body)? onDesktopNotifyForTest;
  @visibleForTesting
  int chimeCountForTest = 0;
  @visibleForTesting
  bool? forceDocumentHiddenForTest;

  // Domain state
  final Map<String, UserProfile> users = <String, UserProfile>{};
  final List<BotAccount> bots = <BotAccount>[];
  final Map<String, DelegationConfig> delegations = <String, DelegationConfig>{};
  final Map<String, RoomState> rooms = <String, RoomState>{};
  final Map<String, EphemeralStream> activeStreams = <String, EphemeralStream>{};
  final Map<String, Timer> _streamTimers = <String, Timer>{};
  final Map<String, DraftSuggestion> draftsByRoom = <String, DraftSuggestion>{};
  final Set<String> _dismissedDraftRooms = <String>{};
  final Map<String, Map<String, int>> offlineMissedByBot =
      <String, Map<String, int>>{};
  final Set<String> _seenClientMsgIds = <String>{};
  final Map<String, Map<int, MicroCapsule>> _pendingMicroCapsules =
      <String, Map<int, MicroCapsule>>{};

  int get lastPts => _lastPts;
  int get recoveryCount => _recoveryCount;
  bool get wsConnected => _wsClient?.isConnected ?? false;
  OpenImApiClient get apiClient => _apiClient;

  void _emit() => notifyListeners();

  // --- Computed views ---

  UserProfile get currentUser =>
      users[actorId] ??
      UserProfile(
        id: actorId,
        name: actorId.isNotEmpty ? actorId : '未登录',
        shortName: actorId.isNotEmpty ? actorId : '我',
        avatarText: actorId.isNotEmpty
            ? actorId.substring(0, 1).toUpperCase()
            : '?',
        avatarClass: 'blue',
      );

  RoomState? get activeRoom => rooms[activeRoomId];

  DelegationConfig get currentDelegation {
    return delegations[actorId] ??
        DelegationConfig(
          userId: actorId,
          enabled: false,
          agentLabel: '个人桌面助手',
          delegationKey: 'delegation-key-$actorId',
          readMessages: true,
          draftReply: false,
          replyAllowlist: false,
          allowedRooms: const {},
        );
  }

  List<RoomState> get visibleRooms {
    final list = rooms.values.where((r) {
      if (r.type == RoomType.dmBot) {
        return r.botOwnerId == actorId;
      }
      return r.members.contains(actorId);
    }).toList();
    list.sort((a, b) {
      if (a.pinned != b.pinned) {
        return a.pinned ? -1 : 1;
      }
      return b.lastActiveTs.compareTo(a.lastActiveTs);
    });
    return list;
  }

  List<BotAccount> get myBots =>
      bots.where((b) => b.ownerUserId == actorId).toList();

  BotAccount? findBot(String? botId) {
    if (botId == null) return null;
    for (final b in bots) {
      if (b.botId == botId) return b;
    }
    return null;
  }

  String userDisplayName(String userId) {
    final alias = contactAliases[userId]?.trim() ?? '';
    if (alias.isNotEmpty) return alias;
    return users[userId]?.shortName ?? userId;
  }

  String roomDisplayName(RoomState r) {
    if (r.type == RoomType.dmHuman) {
      final peerId = r.members.firstWhere(
        (id) => id != actorId,
        orElse: () => r.members.isNotEmpty ? r.members.first : '',
      );
      final alias = contactAliases[peerId]?.trim() ?? '';
      if (alias.isNotEmpty) return alias;
      return users[peerId]?.name ?? r.name;
    }
    if (r.type == RoomType.dmBot) {
      return findBot(r.botId)?.name ?? r.name;
    }
    return r.name;
  }

  String roomAvatarText(RoomState r) {
    if (r.type == RoomType.dmHuman) {
      final peerId = r.members.firstWhere(
        (id) => id != actorId,
        orElse: () => r.members.isNotEmpty ? r.members.first : '',
      );
      return users[peerId]?.avatarText ?? r.avatarText;
    }
    if (r.type == RoomType.dmBot) {
      return findBot(r.botId)?.avatarText ?? r.avatarText;
    }
    return r.avatarText;
  }

  String roomAvatarClass(RoomState r) {
    if (r.type == RoomType.dmHuman) {
      final peerId = r.members.firstWhere(
        (id) => id != actorId,
        orElse: () => r.members.isNotEmpty ? r.members.first : '',
      );
      return users[peerId]?.avatarClass ?? r.avatarClass;
    }
    if (r.type == RoomType.dmBot) {
      return findBot(r.botId)?.avatarClass ?? r.avatarClass;
    }
    return r.avatarClass;
  }

  String? roomAvatarUrl(RoomState r) {
    if (r.type == RoomType.dmHuman) {
      final peerId = r.members.firstWhere(
        (id) => id != actorId,
        orElse: () => r.members.isNotEmpty ? r.members.first : '',
      );
      return users[peerId]?.avatarUrl ?? r.avatarUrl;
    }
    if (r.type == RoomType.dmBot) {
      return null;
    }
    return r.avatarUrl;
  }

  bool isRoomOnline(RoomState r) {
    if (r.type == RoomType.dmBot) {
      final b = findBot(r.botId);
      return b != null && b.enabled && b.online;
    }
    return true;
  }

  ({String text, bool isPrivacyHighlight}) roomSubtitle(RoomState r) {
    if (r.type == RoomType.dmHuman) {
      final d = currentDelegation;
      return (
        text: d.enabled && d.draftReply ? '在线 · 已开启草稿建议' : '在线',
        isPrivacyHighlight: false,
      );
    }
    if (r.type == RoomType.dmBot) {
      final b = findBot(r.botId);
      final text = b == null || !b.enabled
          ? '已停用'
          : (b.online ? '在线 · 凭密钥已接入' : '等待凭密钥接入');
      return (text: text, isPrivacyHighlight: false);
    }
    final activeInRoom = r.botsInRoom
        .map((rb) => (rb: rb, bot: findBot(rb.botId)))
        .where((e) => e.bot != null && e.bot!.enabled)
        .toList();
    final allMsgCount = activeInRoom
        .where((e) => e.rb.deliveryScope == DeliveryScope.allMessages)
        .length;
    var sub = '${r.members.length} 位成员';
    if (allMsgCount > 0) {
      sub += ' · $allMsgCount 个 Bot 可读全群消息';
    } else if (activeInRoom.isNotEmpty) {
      sub += ' · ${activeInRoom.length} 个群内 Bot（仅被 @ 可见）';
    } else {
      sub += ' · 暂无群内 Bot';
    }
    return (text: sub, isPrivacyHighlight: allMsgCount > 0);
  }

  DraftSuggestion? activeDraftForRoom(String roomId) {
    if (_dismissedDraftRooms.contains(roomId)) return null;
    final draft = draftsByRoom[roomId];
    if (draft == null) return null;
    if (draft.fromEphemeralWs) return draft;
    final d = currentDelegation;
    if (!d.enabled || !d.readMessages || !d.draftReply) return null;
    return draft;
  }

  List<EphemeralStream> streamsForRoom(String roomId) {
    return activeStreams.values.where((s) => s.roomId == roomId).toList();
  }


  /// Extracts the `join` room invite code from either a raw code or full invite URL.
  static String extractInviteCode(String raw) {
    final trimmed = raw.trim();
    if (trimmed.isEmpty) return '';
    final uri = Uri.tryParse(trimmed);
    if (uri != null) {
      final joinCode = (uri.queryParameters['join'] ?? '').trim();
      if (joinCode.isNotEmpty) {
        return joinCode;
      }
    }
    return trimmed;
  }

  void switchActor(String nextActorId) {
    actorId = nextActorId;
    drawerMode = DrawerMode.none;
    replyToSeq = null;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    confirmDeleteBotId = null;
    if (!visibleRooms.any((r) => r.roomId == activeRoomId) &&
        visibleRooms.isNotEmpty) {
      activeRoomId = visibleRooms.first.roomId;
    }
    notifyListeners();
  }

  /// Copies [text] via the platform clipboard helper and only shows [successMessage]
  /// when the underlying copy succeeds.
  Future<bool> copyWithToast(String text, String successMessage) async {
    final ok = await copyTextToClipboard(text);
    if (ok) {
      showToast(successMessage);
    } else {
      showToast('自动复制受浏览器限制，请手动选中后按 Ctrl+C', isWarn: true);
    }
    return ok;
  }

  void showToast(String text, {bool isWarn = false}) {
    _toastTimer?.cancel();
    toast = ToastNotification(text: text, isWarn: isWarn);
    notifyListeners();
    _toastTimer = Timer(
      Duration(milliseconds: text.length > 26 ? 4500 : 3000),
      () {
        toast = null;
        notifyListeners();
      },
    );
  }

  void _appendSystemNotice(String roomId, String text) {
    final r = rooms[roomId];
    if (r == null) return;
    final now = DateTime.now();
    final timeStr =
        '${now.hour.toString().padLeft(2, '0')}:${now.minute.toString().padLeft(2, '0')}';
    final seq = _nextSeq(r);
    // Note: system.notice does NOT advance lastVisibleSeq!
    rooms[roomId] = r.copyWith(
      messages: [
        ...r.messages,
        RoomMessage(
          seq: seq,
          actorId: 'system',
          name: '系统',
          kind: MessageKind.system,
          dayGroup: '今天',
          text: text,
          timeLabel: timeStr,
        ),
      ],
      lastSeq: seq,
    );
  }

  int _nextSeq(RoomState r) {
    if (r.messages.isEmpty) return r.lastSeq + 1;
    var maxSeq = r.lastSeq;
    for (final m in r.messages) {
      if (m.seq > maxSeq) maxSeq = m.seq;
    }
    return maxSeq + 1;
  }

  @override
  void dispose() {
    _toastTimer?.cancel();
    _highlightTimer?.cancel();
    _searchDebounceTimer?.cancel();
    _draftNotifyTimer?.cancel();
    for (final t in _streamTimers.values) {
      t.cancel();
    }
    _streamTimers.clear();
    for (final t in _typingExpiryTimers.values) {
      t.cancel();
    }
    _typingExpiryTimers.clear();
    for (final t in _pendingA2UIActionTimers.values) {
      t.cancel();
    }
    _pendingA2UIActionTimers.clear();
    pendingA2UIActionKeys.clear();
    _pendingA2UIActionEpochs.clear();
    unawaited(_wsClient?.dispose());
    super.dispose();
  }
}
