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

const Map<String, UserProfile> kDemoUsers = {
  'u_me': UserProfile(
    id: 'u_me',
    name: '我 (机主)',
    shortName: '我',
    avatarText: '我',
    avatarClass: 'blue',
  ),
  'u_alice': UserProfile(
    id: 'u_alice',
    name: 'Alice',
    shortName: 'Alice',
    avatarText: 'A',
    avatarClass: 'violet',
    username: 'alice',
  ),
  'u_bob': UserProfile(
    id: 'u_bob',
    name: 'Bob',
    shortName: 'Bob',
    avatarText: 'B',
    avatarClass: 'amber',
    username: 'bob',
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
/// and `OpenImWsClient`, seeded cleanly for preview and widget tests without fake AI.
class AppStore extends ChangeNotifier {
  AppStore({
    OpenImApiClient? apiClient,
    SessionStorage? sessionStorage,
    this.liveSyncEnabled = false,
    this.streamInactivityTimeout = const Duration(seconds: 15),
    bool seedInitialData = true,
  })  : _apiClient = apiClient ?? OpenImApiClient(),
        _sessionStorage = sessionStorage ?? createSessionStorage(),
        _idGen = ClientMsgIdGenerator(),
        isAuthenticated = !liveSyncEnabled {
    _apiClient.onTokenRefreshed = _handleTokenRefreshed;
    if (seedInitialData) {
      _seedPreviewData();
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
  String actorId = 'u_me';
  String activeRoomId = 'dm_alice';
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
  int newMessagesBelowCount = 0;
  bool isChatScrolledUp = false;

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
  final Map<String, UserProfile> users = Map<String, UserProfile>.from(kDemoUsers);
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

  int get lastPts => _lastPts;
  int get recoveryCount => _recoveryCount;
  bool get wsConnected => _wsClient?.isConnected ?? false;
  OpenImApiClient get apiClient => _apiClient;

  Uint8List? cachedArtifactBytes(String artifactId) =>
      _artifactBytesCache[artifactId];

  @visibleForTesting
  void cacheArtifactBytesForTest(String artifactId, Uint8List bytes) {
    if (artifactId.isEmpty) return;
    _artifactBytesCache[artifactId] = bytes;
    notifyListeners();
  }

  Future<Uint8List?> ensureArtifactCached(
    String roomId,
    String artifactId,
  ) async {
    final existing = _artifactBytesCache[artifactId];
    if (existing != null) return existing;
    if (!liveSyncEnabled || artifactId.isEmpty || roomId.isEmpty) return null;
    final inFlight = _artifactInFlight[artifactId];
    if (inFlight != null) return inFlight;

    final future = () async {
      try {
        final res = await _apiClient.downloadArtifactBytes(roomId, artifactId);
        _artifactBytesCache[artifactId] = res.bytes;
        notifyListeners();
        return res.bytes;
      } catch (_) {
        return null;
      } finally {
        _artifactInFlight.remove(artifactId);
      }
    }();
    _artifactInFlight[artifactId] = future;
    return future;
  }

  Future<Uint8List?> downloadArtifactBytes(
    String roomId,
    String artifactId,
  ) async {
    final cached = _artifactBytesCache[artifactId];
    if (cached != null) return cached;
    return ensureArtifactCached(roomId, artifactId);
  }

  void _seedPreviewData() {
    bots.addAll(const [
      BotAccount(
        botId: 'mac-assistant',
        ownerUserId: 'u_me',
        name: '我的 Mac 助手',
        avatarText: 'Mac',
        avatarClass: 'teal',
        botKey: 'demo-key-mac-assistant-01',
        enabled: true,
        online: true,
        ownerApprovalRequired: true,
        desc: '帮我处理电脑文件、代码检查与群清单整理',
      ),
      BotAccount(
        botId: 'autoloop-ci',
        ownerUserId: 'u_me',
        name: '代码巡检 Bot',
        avatarText: 'CI',
        avatarClass: 'slate',
        botKey: 'demo-key-autoloop-ci-02',
        enabled: true,
        online: true,
        ownerApprovalRequired: true,
        desc: '遇到拿不准的 PR 合并或回滚时发卡片找我拍板',
      ),
      BotAccount(
        botId: 'cloud-translator',
        ownerUserId: 'u_me',
        name: '翻译小助手',
        avatarText: '译',
        avatarClass: 'blue',
        botKey: 'demo-key-translator-03',
        enabled: true,
        online: true,
        ownerApprovalRequired: false,
        desc: '无害工具型 Bot，关闭确认门控供全群直接 @ 使用',
      ),
      BotAccount(
        botId: 'alice-notes',
        ownerUserId: 'u_alice',
        name: 'Alice 的备忘助手',
        avatarText: '备',
        avatarClass: 'violet',
        botKey: 'demo-key-alice-notes-04',
        enabled: true,
        online: true,
        ownerApprovalRequired: true,
        desc: 'Alice 自管的私人行程与备忘整理 Bot',
      ),
    ]);

    delegations['u_me'] = const DelegationConfig(
      userId: 'u_me',
      enabled: true,
      agentLabel: '我的 Mac 助手',
      delegationKey: 'demo-delegation-key-u_me-01',
      readMessages: true,
      draftReply: true,
      replyAllowlist: true,
      allowedRooms: {
        'dm_alice': true,
        'room_team_dev': false,
        'room_weekend': true,
      },
    );
    delegations['u_alice'] = const DelegationConfig(
      userId: 'u_alice',
      enabled: false,
      agentLabel: 'Alice 的备忘助手',
      delegationKey: 'demo-delegation-key-u_alice-01',
      readMessages: true,
      draftReply: false,
      replyAllowlist: false,
      allowedRooms: {
        'dm_alice': false,
        'room_team_dev': false,
        'room_weekend': false,
      },
    );

    final nowMs = DateTime.now().millisecondsSinceEpoch;

    rooms['dm_alice'] = const RoomState(
      roomId: 'dm_alice',
      type: RoomType.dmHuman,
      name: 'Alice',
      avatarText: 'A',
      avatarClass: 'violet',
      ownerId: 'u_me',
      adminIds: ['u_me', 'u_alice'],
      members: ['u_me', 'u_alice'],
      timeLabel: '10:12',
      lastActiveTs: 1005,
      lastSeq: 3,
      lastVisibleSeq: 3,
      readVisibleSeq: 3,
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          dayGroup: '今天',
          text: '这周六去露营吗？我看天气预报说晴天',
          timeLabel: '10:09',
        ),
        RoomMessage(
          seq: 2,
          actorId: 'u_me',
          name: '我',
          kind: MessageKind.human,
          dayGroup: '今天',
          viaAgentName: '我的 Mac 助手',
          text: '去！我已经把装备清单理好了，随时可以出发',
          timeLabel: '10:10',
        ),
        RoomMessage(
          seq: 3,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          dayGroup: '今天',
          text: '太好了！你那把折叠椅方便顺路带上不？',
          timeLabel: '10:12',
        ),
      ],
    );

    draftsByRoom['dm_alice'] = const DraftSuggestion(
      roomId: 'dm_alice',
      agentName: '我的 Mac 助手',
      text: '带呀，我后备箱放得下，周五晚对一下出发时间',
    );

    rooms['dm_mac_assistant'] = const RoomState(
      roomId: 'dm_mac_assistant',
      type: RoomType.dmBot,
      botId: 'mac-assistant',
      botOwnerId: 'u_me',
      ownerId: 'u_me',
      adminIds: ['u_me'],
      members: ['u_me'],
      name: '我的 Mac 助手',
      avatarText: 'Mac',
      avatarClass: 'teal',
      timeLabel: '10:08',
      lastActiveTs: 1004,
      lastSeq: 3,
      lastVisibleSeq: 3,
      readVisibleSeq: 3,
      botsInRoom: [
        RoomBotConfig(
          botId: 'mac-assistant',
          deliveryScope: DeliveryScope.allMessages,
        ),
      ],
      apps: {
        'personal-todos': AppSpec(
          appId: 'personal-todos',
          name: '交代的事项',
          icon: 'sparkle',
          states: ['全部', '待确认', '处理中', '已完成'],
          writerBots: ['mac-assistant'],
        ),
      },
      entities: {
        'personal-todos': [
          AppEntity(
            entityId: 'pt-1',
            appId: 'personal-todos',
            title: 'PR #48 检查已全部通过，等你确认是否合并',
            status: '待确认',
            creatorId: 'mac-assistant',
            meta: '我的 Mac 助手 · 刚刚',
            sourceSeq: 3,
          ),
          AppEntity(
            entityId: 'pt-2',
            appId: 'personal-todos',
            title: '把桌面那份合作方案转成 PDF 发过来',
            status: '已完成',
            creatorId: 'u_me',
            meta: '我的 Mac 助手 · 09:45',
            sourceSeq: 1,
          ),
        ],
      },
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'u_me',
          name: '我',
          kind: MessageKind.human,
          dayGroup: '今天',
          text: '帮我把桌面那份合作方案转成 PDF，顺便看看刚刚 PR #48 跑通没',
          timeLabel: '09:42',
          microCapsule: MicroCapsule(
            appId: 'personal-todos',
            entityId: 'pt-2',
            text: '由「我的 Mac 助手」收录到「交代的事项」',
          ),
        ),
        RoomMessage(
          seq: 2,
          actorId: 'mac-assistant',
          name: '我的 Mac 助手',
          kind: MessageKind.bot,
          dayGroup: '今天',
          text: 'PDF 已经导出并发给你了。PR #48 刚才也跑完了所有检查，改动在网关重连的 3 个文件，一切正常。',
          fileCard: FileAttachment(
            ext: 'PDF',
            name: '合作方案_v2.pdf',
            size: '2.4 MB',
          ),
          timeLabel: '10:06',
        ),
        RoomMessage(
          seq: 3,
          actorId: 'mac-assistant',
          name: '我的 Mac 助手',
          kind: MessageKind.a2ui,
          dayGroup: '今天',
          timeLabel: '10:08',
          text: '',
          card: A2uiCardData(
            gate: false,
            tag: '等待你确认',
            cost: '刚刚',
            title: 'PR #48 检查已全部通过，现在帮你合并吗？',
            desc: '点完后我会在你电脑上接着完成合并与线上检查，不用一直守在终端前。',
            options: ['立即合并', '先放着'],
            ownerId: 'u_me',
          ),
        ),
      ],
    );

    rooms['dm_alice_notes'] = const RoomState(
      roomId: 'dm_alice_notes',
      type: RoomType.dmBot,
      botId: 'alice-notes',
      botOwnerId: 'u_alice',
      ownerId: 'u_alice',
      adminIds: ['u_alice'],
      members: ['u_alice'],
      name: 'Alice 的备忘助手',
      avatarText: '备',
      avatarClass: 'violet',
      timeLabel: '09:15',
      lastActiveTs: 998,
      lastSeq: 1,
      lastVisibleSeq: 1,
      readVisibleSeq: 1,
      botsInRoom: [
        RoomBotConfig(
          botId: 'alice-notes',
          deliveryScope: DeliveryScope.allMessages,
        ),
      ],
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'alice-notes',
          name: 'Alice 的备忘助手',
          kind: MessageKind.bot,
          dayGroup: '今天',
          text: '早上好 Alice，今天周六露营前需要我帮你提醒带哪些装备吗？',
          timeLabel: '09:15',
        ),
      ],
    );

    rooms['room_team_dev'] = RoomState(
      roomId: 'room_team_dev',
      type: RoomType.group,
      ownerId: 'u_me',
      adminIds: const ['u_me'],
      members: const ['u_me', 'u_alice', 'u_bob'],
      name: '产品研发小群',
      avatarText: '研',
      avatarClass: 'blue',
      timeLabel: '09:55',
      lastActiveTs: 1003,
      lastSeq: 3,
      lastVisibleSeq: 3,
      readVisibleSeq: 2,
      botsInRoom: const [
        RoomBotConfig(
          botId: 'mac-assistant',
          deliveryScope: DeliveryScope.allMessages,
          appCapability: AppCapability.propose,
        ),
      ],
      apps: const {
        'team-tasks': AppSpec(
          appId: 'team-tasks',
          name: '群待办清单',
          runtime: AppRuntime.declarative,
          icon: 'tasks',
          origin: 'bot_developed',
          states: ['全部', '待处理', '进行中', '已完成'],
          writerBots: ['mac-assistant'],
        ),
        'group-vote': AppSpec(
          appId: 'group-vote',
          name: '群投票',
          runtime: AppRuntime.declarative,
          icon: 'vote',
          origin: 'admin_manual',
          states: ['全部', '进行中', '已截止'],
          writerBots: ['mac-assistant'],
        ),
      },
      entities: const {
        'team-tasks': [
          AppEntity(
            entityId: 'tt-1',
            appId: 'team-tasks',
            title: '排查 iOS 弱网重连后登录态偶发超时问题',
            status: '待处理',
            creatorId: 'u_alice',
            meta: 'Alice 提出 · 刚刚',
            sourceSeq: 1,
          ),
        ],
        'group-vote': [
          AppEntity(
            entityId: 'gv-1',
            appId: 'group-vote',
            title: '本周五技术分享主题：A. 弱网重连方案 / B. 客户端性能优化',
            status: '进行中',
            creatorId: 'u_me',
            meta: '我发起 · 进行中',
          ),
        ],
      },
      messages: [
        const RoomMessage(
          seq: 1,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          dayGroup: '今天',
          text: '刚刚测试发现 iOS 在弱网重连后登录态偶尔会超时，大家记得今天排查跟进一下',
          timeLabel: '09:30',
          reactors: {
            '👍': ['u_me', 'u_bob'],
          },
          microCapsule: MicroCapsule(
            appId: 'team-tasks',
            entityId: 'tt-1',
            text: '由「我的 Mac 助手」收录到「群待办清单」',
          ),
        ),
        const RoomMessage(
          seq: 2,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          dayGroup: '今天',
          text: '@我的 Mac 助手 帮我查一下最近一次构建日志有没有报错',
          timeLabel: '09:54',
        ),
        RoomMessage(
          seq: 3,
          actorId: 'system',
          name: '隐私安全确认',
          kind: MessageKind.a2ui,
          dayGroup: '今天',
          timeLabel: '09:55',
          text: '',
          card: A2uiCardData(
            gate: true,
            tag: '需要机主点一下',
            cost: '仅机主可确认',
            title: 'Alice 想让你的「我的 Mac 助手」查一下构建日志，允许吗？',
            desc: '你开启了非主人调用确认，仅你本人点允许后才会投递给该 Bot。',
            options: const ['允许这一次', '拒绝'],
            ownerId: 'u_me',
            targetBotId: 'mac-assistant',
            requesterId: 'u_alice',
            requestText: '帮我查一下最近一次构建日志有没有报错',
            expiresAtMs: nowMs + 30 * 60 * 1000,
          ),
        ),
      ],
    );

    rooms['room_weekend'] = const RoomState(
      roomId: 'room_weekend',
      type: RoomType.group,
      ownerId: 'u_me',
      adminIds: ['u_me'],
      members: ['u_me', 'u_alice', 'u_bob'],
      name: '周末闲置与露营群',
      avatarText: '闲',
      avatarClass: 'amber',
      timeLabel: '09:20',
      lastActiveTs: 1002,
      lastSeq: 3,
      lastVisibleSeq: 3,
      readVisibleSeq: 1,
      botsInRoom: [
        RoomBotConfig(
          botId: 'mac-assistant',
          deliveryScope: DeliveryScope.allMessages,
          appCapability: AppCapability.writeOnly,
        ),
      ],
      apps: {
        'secondhand-board': AppSpec(
          appId: 'secondhand-board',
          name: '闲置清单',
          runtime: AppRuntime.declarative,
          icon: 'pin',
          origin: 'bot_developed',
          states: ['全部', '在售', '已预订', '已出'],
          writerBots: ['mac-assistant'],
        ),
        'camp-split': AppSpec(
          appId: 'camp-split',
          name: '露营 AA 记账',
          runtime: AppRuntime.declarative,
          icon: 'split',
          origin: 'bot_developed',
          states: ['全部', '待结算', '已结清'],
          writerBots: ['mac-assistant'],
        ),
        'ext-camp-map': AppSpec(
          appId: 'ext-camp-map',
          name: '露营营地地图',
          runtime: AppRuntime.externalWeb,
          icon: 'link',
          origin: 'admin_manual',
          states: ['全部'],
          externalWeb: ExternalWebConfig(
            url: 'https://camp.example.com/map',
            originLabel: 'camp.example.com',
          ),
        ),
      },
      entities: {
        'secondhand-board': [
          AppEntity(
            entityId: 'sh-1',
            appId: 'secondhand-board',
            title: '九五新 HHKB 双模静音版（箱说全顺丰包邮）',
            status: '在售',
            creatorId: 'u_alice',
            meta: '¥1350 · Alice 发布',
            sourceSeq: 1,
          ),
        ],
        'camp-split': [
          AppEntity(
            entityId: 'cs-1',
            appId: 'camp-split',
            title: '烧烤食材与炭火采购（3 人 AA）',
            status: '待结算',
            creatorId: 'u_bob',
            meta: '¥240 · Bob 垫付',
            sourceSeq: 3,
          ),
          AppEntity(
            entityId: 'cs-2',
            appId: 'camp-split',
            title: '北岸草坪营位与天幕租赁',
            status: '已结清',
            creatorId: 'u_me',
            meta: '¥360 · 已均摊结清',
          ),
        ],
      },
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'u_alice',
          name: 'Alice',
          kind: MessageKind.human,
          dayGroup: '昨天',
          text: '出九五新 HHKB 双模静音版 1350元 箱说全顺丰包邮，想要的群里说一声',
          timeLabel: '20:15',
          productSvgPreview: true,
          microCapsule: MicroCapsule(
            appId: 'secondhand-board',
            entityId: 'sh-1',
            text: '由「我的 Mac 助手」收录到「闲置清单」· ¥1350',
          ),
        ),
        RoomMessage(
          seq: 2,
          actorId: 'u_me',
          name: '我',
          kind: MessageKind.human,
          dayGroup: '昨天',
          quote: QuotedMessage(
            name: 'Alice',
            text: '出九五新 HHKB 双模静音版 1350元...',
          ),
          text: '成色不错啊，周末露营带过来我摸摸看',
          timeLabel: '20:18',
          reactors: {
            '😄': ['u_alice'],
          },
        ),
        RoomMessage(
          seq: 3,
          actorId: 'u_bob',
          name: 'Bob',
          kind: MessageKind.human,
          dayGroup: '今天',
          text: '刚把露营烧烤食材和炭火买齐了，一共 240 元，晚点大家 AA 一下',
          timeLabel: '09:20',
          microCapsule: MicroCapsule(
            appId: 'camp-split',
            entityId: 'cs-1',
            text: '由「我的 Mac 助手」收录到「露营 AA 记账」· ¥240',
          ),
        ),
      ],
    );

    friendsList = const [
      FriendEntry(
        userId: 'u_alice',
        username: 'alice',
        displayName: 'Alice',
        avatarText: 'A',
        dmRoomId: 'dm_alice',
      ),
      FriendEntry(
        userId: 'u_bob',
        username: 'bob',
        displayName: 'Bob',
        avatarText: 'B',
      ),
    ];
  }

  // --- Computed views ---

  UserProfile get currentUser =>
      users[actorId] ??
      const UserProfile(
        id: 'u_me',
        name: '我 (机主)',
        shortName: '我',
        avatarText: '我',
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
        orElse: () => r.members.isNotEmpty ? r.members.first : 'u_alice',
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
        orElse: () => r.members.isNotEmpty ? r.members.first : 'u_alice',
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
        orElse: () => r.members.isNotEmpty ? r.members.first : 'u_alice',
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
        orElse: () => r.members.isNotEmpty ? r.members.first : 'u_alice',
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

  // --- Auth, Session Persistence & Profile Lifecycle ---

  void clearAuthError() {
    if (authError != null) {
      authError = null;
      notifyListeners();
    }
  }

  String _friendlyAuthError(Object err) {
    if (err is OpenImApiException) {
      return err.message;
    }
    return err.toString();
  }

  void _persistSession(UserProfile profile) {
    final tok = _apiClient.bearerToken ?? '';
    final rt = refreshToken ?? _apiClient.refreshToken ?? '';
    if (tok.isEmpty && rt.isEmpty) return;
    _sessionStorage.save(
      StoredSession(
        token: tok,
        refreshToken: rt,
        userId: profile.id.isNotEmpty ? profile.id : actorId,
        serverUrl: _apiClient.baseUrl,
        username: profile.username ?? myUsername ?? '',
        displayName: profile.name,
      ),
    );
  }

  void _handleTokenRefreshed(AuthSessionResult refreshed) {
    if (refreshed.refreshToken.isNotEmpty) {
      refreshToken = refreshed.refreshToken;
    }
    final existing = users[actorId];
    final merged = refreshed.user.id.isNotEmpty
        ? refreshed.user
        : (existing ?? currentUser);
    if (merged.id.isNotEmpty) {
      users[merged.id] = merged;
    }
    _persistSession(merged);
  }

  Future<void> _completeAuthSession(AuthSessionResult session) async {
    final resolvedUser = session.user.id.isNotEmpty
        ? session.user
        : UserProfile(
            id: actorId,
            name: session.user.name,
            shortName: session.user.shortName,
            avatarText: session.user.avatarText,
            avatarClass: session.user.avatarClass,
            username: session.user.username,
            avatarUrl: session.user.avatarUrl,
            bio: session.user.bio,
          );
    if (resolvedUser.id.isNotEmpty) {
      actorId = resolvedUser.id;
    }
    refreshToken = session.refreshToken.isNotEmpty
        ? session.refreshToken
        : _apiClient.refreshToken;
    myUsername = resolvedUser.username;
    myBio = resolvedUser.bio;
    users[actorId] = resolvedUser;
    _persistSession(resolvedUser);
    isAuthenticated = true;
    await _hydrateLiveWorkspace();
  }

  /// Stores a pending room invite code (or invite link) parsed from `?join=...`.
  void setPendingRoomInviteCode(String? raw) {
    final code = extractInviteCode(raw ?? '');
    pendingRoomInviteCode = code.isEmpty ? null : code;
  }

  Future<void> _consumePendingRoomInviteIfReady() async {
    final code = pendingRoomInviteCode?.trim() ?? '';
    if (!isAuthenticated || code.isEmpty) return;
    pendingRoomInviteCode = null;
    replaceBrowserUrlCleanJoinParam();
    await joinRoomByInviteCode(code);
  }

  Future<void> bootstrapLiveSession({String? devUserId}) async {
    if (!liveSyncEnabled) return;
    final trimmedDev = devUserId?.trim() ?? '';
    if (trimmedDev.isNotEmpty) {
      await connectDevLive(userId: trimmedDev);
      return;
    }

    final saved = _sessionStorage.load();
    if (saved == null ||
        (saved.token.isEmpty && saved.refreshToken.isEmpty) ||
        (saved.serverUrl.isNotEmpty && saved.serverUrl != _apiClient.baseUrl)) {
      isAuthenticated = false;
      authBusy = false;
      notifyListeners();
      return;
    }

    authBusy = true;
    authError = null;
    notifyListeners();

    _apiClient.bearerToken = saved.token.isNotEmpty ? saved.token : null;
    _apiClient.refreshToken =
        saved.refreshToken.isNotEmpty ? saved.refreshToken : null;
    refreshToken = _apiClient.refreshToken;

    try {
      if ((_apiClient.bearerToken == null || _apiClient.bearerToken!.isEmpty) &&
          saved.refreshToken.isNotEmpty) {
        await _apiClient.refreshSession(saved.refreshToken);
      }
      final rawProfile = await _apiClient.getMyProfile();
      final profile = rawProfile.id.isNotEmpty
          ? rawProfile
          : rawProfile.copyWith(
              username: rawProfile.username ?? saved.username,
            );
      actorId = profile.id.isNotEmpty
          ? profile.id
          : (saved.userId.isNotEmpty ? saved.userId : actorId);
      myUsername = profile.username ??
          (saved.username.isNotEmpty ? saved.username : null);
      myBio = profile.bio;
      users[actorId] = profile.id.isNotEmpty
          ? profile
          : UserProfile(
              id: actorId,
              name: profile.name,
              shortName: profile.shortName,
              avatarText: profile.avatarText,
              avatarClass: profile.avatarClass,
              username: myUsername,
              avatarUrl: profile.avatarUrl,
              bio: profile.bio,
            );
      _persistSession(users[actorId]!);
      isAuthenticated = true;
      await _hydrateLiveWorkspace();
    } catch (_) {
      _sessionStorage.clear();
      _apiClient.bearerToken = null;
      _apiClient.refreshToken = null;
      refreshToken = null;
      isAuthenticated = false;
    } finally {
      authBusy = false;
      notifyListeners();
    }
  }

  Future<bool> registerAccount({
    required String username,
    required String passcode,
    String? displayName,
    String? inviteCode,
  }) async {
    if (!liveSyncEnabled) return false;
    authBusy = true;
    authError = null;
    notifyListeners();
    try {
      final session = await _apiClient.register(
        username: username.trim(),
        passcode: passcode,
        displayName: displayName?.trim(),
        inviteCode: inviteCode?.trim(),
      );
      await _completeAuthSession(session);
      return true;
    } catch (e) {
      authError = _friendlyAuthError(e);
      isAuthenticated = false;
      return false;
    } finally {
      authBusy = false;
      notifyListeners();
    }
  }

  Future<bool> loginAccount({
    required String username,
    required String passcode,
  }) async {
    if (!liveSyncEnabled) return false;
    authBusy = true;
    authError = null;
    notifyListeners();
    try {
      final session = await _apiClient.login(
        username: username.trim(),
        passcode: passcode,
      );
      await _completeAuthSession(session);
      return true;
    } catch (e) {
      authError = _friendlyAuthError(e);
      isAuthenticated = false;
      return false;
    } finally {
      authBusy = false;
      notifyListeners();
    }
  }

  static ({String username, String passcode, String displayName})
      _generateRandomCredentials() {
    final rng = Random.secure();
    const lower = 'abcdefghijkmnpqrstuvwxyz23456789';
    const upper = 'ABCDEFGHJKLMNPQRSTUVWXYZ';
    const digits = '23456789';
    const allChars = 'abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789';

    String pick(String alphabet, int count) {
      final buf = StringBuffer();
      for (var i = 0; i < count; i++) {
        buf.write(alphabet[rng.nextInt(alphabet.length)]);
      }
      return buf.toString();
    }

    final suffix = pick(lower, 8);
    final username = 'u_$suffix';
    final displayName = '成员_${suffix.substring(0, 4).toUpperCase()}';

    final pwChars = <String>[
      upper[rng.nextInt(upper.length)],
      lower[rng.nextInt(lower.length)],
      digits[rng.nextInt(digits.length)],
      ...List<String>.generate(
        9,
        (_) => allChars[rng.nextInt(allChars.length)],
      ),
    ];
    for (var i = pwChars.length - 1; i > 0; i--) {
      final j = rng.nextInt(i + 1);
      final tmp = pwChars[i];
      pwChars[i] = pwChars[j];
      pwChars[j] = tmp;
    }
    return (
      username: username,
      passcode: pwChars.join(),
      displayName: displayName,
    );
  }

  /// Registers a random account and binds its persistent session to this browser.
  Future<bool> quickRegisterBrowserAccount({String? inviteCode}) async {
    if (!liveSyncEnabled) return false;
    authBusy = true;
    authError = null;
    notifyListeners();
    try {
      for (var attempt = 0; attempt < 3; attempt++) {
        final creds = _generateRandomCredentials();
        try {
          final session = await _apiClient.register(
            username: creds.username,
            passcode: creds.passcode,
            displayName: creds.displayName,
            inviteCode: inviteCode?.trim(),
          );
          await _completeAuthSession(session);
          pendingQuickCredentials = QuickRegisteredCredentials(
            username: creds.username,
            passcode: creds.passcode,
            displayName: creds.displayName,
          );
          showToast('已自动注册并绑定当前浏览器');
          return true;
        } on OpenImApiException catch (e) {
          if (e.statusCode == 409 && attempt < 2) {
            continue;
          }
          rethrow;
        }
      }
      return false;
    } catch (e) {
      authError = _friendlyAuthError(e);
      isAuthenticated = false;
      return false;
    } finally {
      authBusy = false;
      notifyListeners();
    }
  }

  void dismissQuickCredentials() {
    if (pendingQuickCredentials == null) return;
    pendingQuickCredentials = null;
    notifyListeners();
  }

  Future<void> logoutAccount() async {
    final rt = refreshToken ?? _apiClient.refreshToken;
    try {
      await _apiClient.logout(rt);
    } catch (_) {
      // Clear local session regardless of server network errors.
    }
    await _wsClient?.dispose();
    _wsClient = null;
    _sessionStorage.clear();
    _apiClient.bearerToken = null;
    _apiClient.refreshToken = null;
    refreshToken = null;
    myBio = null;
    myUsername = null;
    authError = null;
    authBusy = false;
    pendingQuickCredentials = null;
    drawerMode = DrawerMode.none;
    activeAppId = null;
    replyToSeq = null;
    rooms.clear();
    bots.clear();
    delegations.clear();
    activeStreams.clear();
    for (final t in _streamTimers.values) {
      t.cancel();
    }
    _streamTimers.clear();
    draftsByRoom.clear();
    _dismissedDraftRooms.clear();
    _roomSummaries.clear();
    _seenClientMsgIds.clear();
    _lastPts = 0;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    messageSearchResults = <MessageSearchResult>[];
    searchingMessages = false;
    composerDraftsByRoom.clear();
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    friendsList = <FriendEntry>[];
    incomingFriendRequests = <FriendRequestEntry>[];
    outgoingFriendRequests = <FriendRequestEntry>[];
    blockedUsers = <FriendEntry>[];
    userSearchResults = <UserSearchEntry>[];
    contactAliases.clear();
    blockedUserIds.clear();
    roomPreferences.clear();
    typingByRoom.clear();
    for (final t in _typingExpiryTimers.values) {
      t.cancel();
    }
    _typingExpiryTimers.clear();
    _lastTypingSentAt = null;
    _lastTypingRoomId = null;
    _wasTypingSent = false;
    _searchDebounceTimer?.cancel();
    _draftNotifyTimer?.cancel();
    isAuthenticated = false;
    notifyListeners();
  }

  Future<bool> updateMyProfile({
    String? displayName,
    String? avatarUrl,
    String? bio,
  }) async {
    final previous = users[actorId];
    final previousBio = myBio;
    final trimmedName = displayName?.trim();
    final base = currentUser;
    final nextName = (trimmedName != null && trimmedName.isNotEmpty)
        ? trimmedName
        : base.name;
    final optimistic = base.copyWith(
      name: nextName,
      shortName: nextName,
      avatarText: nextName.isNotEmpty ? nextName.substring(0, 1) : base.avatarText,
      avatarUrl: avatarUrl?.trim() ?? base.avatarUrl,
      bio: bio?.trim() ?? base.bio,
    );
    users[actorId] = optimistic;
    myBio = optimistic.bio;
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast('个人资料已更新');
      return true;
    }

    try {
      final resUser = await _apiClient.updateMyProfile(
        displayName: trimmedName,
        avatarUrl: avatarUrl?.trim(),
        bio: bio?.trim(),
      );
      final resolved = resUser.id.isNotEmpty
          ? resUser
          : optimistic.copyWith(
              username: resUser.username ?? myUsername,
              avatarUrl: resUser.avatarUrl ?? optimistic.avatarUrl,
              bio: resUser.bio ?? optimistic.bio,
            );
      users[actorId] = resolved;
      myBio = resolved.bio;
      if (resolved.username != null && resolved.username!.isNotEmpty) {
        myUsername = resolved.username;
      }
      _persistSession(resolved);
      showToast('个人资料已更新');
      notifyListeners();
      return true;
    } catch (e) {
      if (previous != null) {
        users[actorId] = previous;
      }
      myBio = previousBio;
      notifyListeners();
      showToast('更新资料失败：${_friendlyAuthError(e)}', isWarn: true);
      return false;
    }
  }

  Future<bool> changePassword({
    required String currentPassword,
    required String newPassword,
  }) async {
    if (!liveSyncEnabled) {
      showToast('密码已更新（预览模式）');
      return true;
    }
    try {
      await _apiClient.changePassword(
        currentPassword: currentPassword,
        newPassword: newPassword,
      );
      showToast('密码已修改');
      return true;
    } catch (e) {
      showToast('修改密码失败：${_friendlyAuthError(e)}', isWarn: true);
      return false;
    }
  }

  // --- Server Sync & WebSocket Frame Ingestion ---

  Future<void> _hydrateLiveWorkspace() async {
    if (!delegations.containsKey(actorId)) {
      delegations[actorId] = DelegationConfig(
        userId: actorId,
        enabled: false,
        agentLabel: 'assistant-primary',
        delegationKey: '',
        readMessages: true,
        draftReply: false,
        replyAllowlist: false,
        allowedRooms: const {},
      );
    }
    try {
      final rawUsers = await _apiClient.listUsers();
      for (final u in rawUsers) {
        final id = (u['id'] as String?) ?? '';
        final kind = (u['kind'] as String?) ?? 'human';
        final name = (u['name'] as String?) ?? id;
        if (id.isNotEmpty && kind != 'bot') {
          final existing = users[id];
          users[id] = UserProfile(
            id: id,
            name: existing?.name ?? name,
            shortName: existing?.shortName ?? name,
            avatarText: (existing != null && existing.avatarText.trim().isNotEmpty)
                ? existing.avatarText
                : avatarInitialForName(name),
            avatarClass: existing?.avatarClass ?? avatarClassForActorId(id),
            username: existing?.username ?? (u['username'] as String?),
            avatarUrl: existing?.avatarUrl ?? (u['avatar_url'] as String?),
            bio: existing?.bio ?? (u['bio'] as String?),
          );
        }
      }
    } catch (_) {}
    try {
      final serverBots = await _apiClient.listBots();
      if (serverBots.isNotEmpty) {
        _mergeServerBots(serverBots);
      }
    } catch (_) {}
    try {
      final delRes = await _apiClient.getDelegation();
      final list = (delRes['delegations'] as List<dynamic>?) ?? const [];
      if (list.isNotEmpty && list.first is Map<String, dynamic>) {
        final d = list.first as Map<String, dynamic>;
        final scopes = ((d['scopes'] as List<dynamic>?) ?? const [])
            .map((e) => e.toString())
            .toSet();
        final allowedList =
            ((d['allowed_room_ids'] as List<dynamic>?) ?? const [])
                .map((e) => e.toString());
        final allowedMap = <String, bool>{
          for (final rid in allowedList) rid: true,
        };
        delegations[actorId] = DelegationConfig(
          userId: actorId,
          enabled: (d['enabled'] as bool?) ?? false,
          agentLabel: (d['agent_id'] as String?) ?? 'assistant-primary',
          delegationKey: currentDelegation.delegationKey,
          readMessages: scopes.contains('read:messages'),
          draftReply: scopes.contains('draft:reply'),
          replyAllowlist: scopes.contains('reply:allowlist'),
          allowedRooms: allowedMap,
        );
      }
    } catch (_) {}
    await refreshFriends();
    await refreshRoomPreferences();
    await syncFromServer();
    await _consumePendingRoomInviteIfReady();
    if (!rooms.containsKey(activeRoomId) && rooms.isNotEmpty) {
      activeRoomId = rooms.keys.first;
    }
    notifyListeners();
    unawaited(_ensureWsConnected());
  }

  Future<void> _ensureWsConnected() async {
    if (!liveSyncEnabled) return;
    _wsClient ??= OpenImWsClient(
      apiClient: _apiClient,
      onFrame: handleWsFrame,
      onReconnect: () => unawaited(syncFromServer()),
    );
    await _wsClient!.connect();
  }

  Future<void> connectDevLive({String userId = 'u_me'}) async {
    if (!liveSyncEnabled) return;
    actorId = userId;
    try {
      await _apiClient.devLogin(userId);
      isAuthenticated = true;
      await _hydrateLiveWorkspace();
    } catch (e) {
      showToast('连接服务端失败：$e', isWarn: true);
    }
  }

  @visibleForTesting
  Future<void> syncRoomForTest(String roomId) => _syncSingleRoom(roomId);

  Future<void> _syncSingleRoom(String roomId) async {
    if (!liveSyncEnabled) return;
    try {
      final existing = rooms[roomId];
      final after = existing?.lastSeq ?? 0;
      final isInitial =
          existing == null || existing.messages.isEmpty || after == 0;
      final payload = isInitial
          ? await _apiClient.syncRoom(
              roomId,
              afterSeq: 0,
              beforeSeq: 0,
              limit: 50,
            )
          : await _apiClient.syncRoom(roomId, afterSeq: after);
      _mergeRoomSync(payload, isInitialOrPrepend: isInitial);
      notifyListeners();
    } catch (_) {
      // Ignore transient room refresh failure.
    }
  }

  Future<void> loadOlderMessages(String roomId) async {
    final r = rooms[roomId];
    if (r == null || r.loadingHistory || !r.hasMoreHistory) return;
    var cursor = r.oldestSeq;
    if (cursor <= 0) {
      for (final m in r.messages) {
        if (m.seq > 0 && (cursor == 0 || m.seq < cursor)) {
          cursor = m.seq;
        }
      }
    }
    if (cursor <= 1) {
      rooms[roomId] = r.copyWith(hasMoreHistory: false);
      notifyListeners();
      return;
    }

    rooms[roomId] = r.copyWith(loadingHistory: true);
    notifyListeners();

    if (!liveSyncEnabled) {
      rooms[roomId] = rooms[roomId]!.copyWith(
        loadingHistory: false,
        hasMoreHistory: false,
      );
      notifyListeners();
      return;
    }

    try {
      final payload = await _apiClient.syncRoom(
        roomId,
        afterSeq: 0,
        beforeSeq: cursor,
        limit: 50,
      );
      _mergeRoomSync(payload, isInitialOrPrepend: true, isPrepend: true);
      final latest = rooms[roomId];
      if (latest != null) {
        rooms[roomId] = latest.copyWith(
          loadingHistory: false,
          hasMoreHistory: payload.events.isNotEmpty && payload.hasMore,
        );
      }
      notifyListeners();
    } catch (e) {
      final latest = rooms[roomId];
      if (latest != null) {
        rooms[roomId] = latest.copyWith(loadingHistory: false);
      }
      showToast('加载历史消息失败：$e', isWarn: true);
    }
  }

  Future<void> syncFromServer() async {
    var hasMore = true;
    final touchedRooms = <String>{};
    while (hasMore) {
      final meSync = await _apiClient.getMeSync(afterPts: _lastPts);
      _roomSummaries.addAll(meSync.roomSummaries);
      for (final sid in meSync.roomSummaries.keys) {
        touchedRooms.add(sid);
      }
      for (final entry in meSync.entries) {
        touchedRooms.add(entry.roomId);
        final existing = rooms[entry.roomId];
        var sum = _roomSummaries[entry.roomId];
        if (sum == null && entry.readVisibleSeq > 0) {
          sum = MeSyncRoomSummary(
            roomId: entry.roomId,
            readVisibleSeq: entry.readVisibleSeq,
            unreadCount: entry.lastVisibleSeq > entry.readVisibleSeq
                ? entry.lastVisibleSeq - entry.readVisibleSeq
                : 0,
            lastSeq: entry.lastSeq,
            lastVisibleSeq: entry.lastVisibleSeq,
          );
          _roomSummaries[entry.roomId] = sum;
        }
        if (existing != null) {
          rooms[entry.roomId] = existing.copyWith(
            lastSeq: entry.lastSeq,
            lastVisibleSeq: entry.lastVisibleSeq,
            readVisibleSeq: sum?.readVisibleSeq ?? existing.readVisibleSeq,
          );
        }
      }
      if (meSync.nextPts > _lastPts) {
        _lastPts = meSync.nextPts;
      }
      hasMore = meSync.hasMore;
      if (meSync.entries.isEmpty) break;
    }

    try {
      final listed = await _apiClient.listRooms();
      for (final r in listed) {
        final rid = r['room_id'] as String? ?? '';
        if (rid.isNotEmpty) touchedRooms.add(rid);
      }
    } catch (_) {
      if (touchedRooms.isEmpty) rethrow;
    }

    for (final rid in touchedRooms) {
      final existing = rooms[rid];
      final after = existing?.lastSeq ?? 0;
      final isInitial =
          existing == null || existing.messages.isEmpty || after == 0;
      final payload = isInitial
          ? await _apiClient.syncRoom(
              rid,
              afterSeq: 0,
              beforeSeq: 0,
              limit: 50,
            )
          : await _apiClient.syncRoom(rid, afterSeq: after);
      _mergeRoomSync(payload, isInitialOrPrepend: isInitial);
    }
    if (!rooms.containsKey(activeRoomId) && rooms.isNotEmpty) {
      activeRoomId = rooms.keys.first;
    }
    notifyListeners();
  }

  void _applyEventToTimeline(
    List<RoomMessage> timeline,
    RoomMessage ev,
  ) {
    if (ev.eventKind == EventKind.chatRecalled) {
      final targetSeq =
          (ev.rawPayload['target_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      if (targetSeq != null && targetSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          final target = timeline[idx];
          final recalledByName =
              (ev.rawPayload['recalled_by_name'] as String?) ??
                  (ev.name.isNotEmpty ? ev.name : target.name);
          timeline[idx] = target.copyWith(
            text: '',
            recalled: true,
            recalledByName: recalledByName,
            clearMedia: true,
            clearFileCard: true,
            clearQuote: true,
          );
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.chatEdited) {
      final targetSeq =
          (ev.rawPayload['target_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      final newText = (ev.rawPayload['text'] as String?) ??
          (ev.rawPayload['new_text'] as String?) ??
          ev.text;
      final editedAtMs = (ev.rawPayload['edited_at_ms'] as num?)?.toInt() ??
          (ev.createdAtMs > 0
              ? ev.createdAtMs
              : DateTime.now().millisecondsSinceEpoch);
      if (targetSeq != null && targetSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          timeline[idx] = timeline[idx].copyWith(
            text: newText,
            edited: true,
            editedAtMs: editedAtMs,
          );
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.chatReaction) {
      final targetSeq = (ev.rawPayload['target_seq'] as num?)?.toInt();
      final emoji = (ev.rawPayload['emoji'] as String?) ?? '';
      final action = (ev.rawPayload['action'] as String?) ?? 'add';
      if (targetSeq != null && targetSeq > 0 && emoji.isNotEmpty) {
        final idx = timeline.indexWhere((m) => m.seq == targetSeq);
        if (idx >= 0) {
          final target = timeline[idx];
          final nextReactors = <String, List<String>>{};
          for (final entry in target.reactors.entries) {
            nextReactors[entry.key] = List<String>.from(entry.value);
          }
          final list = nextReactors[emoji] ?? <String>[];
          if (action == 'remove') {
            list.remove(ev.actorId);
          } else if (!list.contains(ev.actorId)) {
            list.add(ev.actorId);
          }
          nextReactors[emoji] = list;
          timeline[idx] = target.copyWith(reactors: nextReactors);
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.appStatePatched) {
      final mc = ev.microCapsule;
      final ent = ev.rawPayload['entity'];
      final sourceSeq =
          ent is Map<String, dynamic> ? (ent['source_seq'] as num?)?.toInt() : null;
      if (mc != null && sourceSeq != null && sourceSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == sourceSeq);
        if (idx >= 0) {
          timeline[idx] = timeline[idx].copyWith(
            microCapsule: mc,
            capsuleRevoked: false,
          );
        }
      }
      return;
    }

    if (ev.eventKind == EventKind.a2uiCardAnswered) {
      final cardSeq =
          (ev.rawPayload['card_seq'] as num?)?.toInt() ?? ev.replyToSeq;
      final choiceIdx = (ev.rawPayload['choice'] as num?)?.toInt() ??
          (ev.rawPayload['choice_idx'] as num?)?.toInt();
      final chosenFromPayload = (ev.rawPayload['chosen_label'] as String?) ??
          (ev.rawPayload['chosen'] is String
              ? ev.rawPayload['chosen'] as String
              : null);
      if (cardSeq != null && cardSeq > 0) {
        final idx = timeline.indexWhere((m) => m.seq == cardSeq);
        if (idx >= 0 && timeline[idx].card != null) {
          final card = timeline[idx].card!;
          final chosen = (chosenFromPayload != null &&
                  chosenFromPayload.isNotEmpty)
              ? chosenFromPayload
              : (choiceIdx != null &&
                      choiceIdx >= 0 &&
                      choiceIdx < card.options.length
                  ? card.options[choiceIdx]
                  : card.chosen);
          timeline[idx] = timeline[idx].copyWith(
            card: card.copyWith(state: 'decided', chosen: chosen),
          );
        }
      }
      return;
    }

    if (!ev.isTimelineVisible) {
      return;
    }

    var hydrated = ev;
    if (hydrated.viaAgentName != null && hydrated.viaAgentName!.isNotEmpty) {
      final bot = findBot(hydrated.viaAgentName);
      if (bot != null) {
        hydrated = hydrated.copyWith(viaAgentName: bot.name);
      }
    }
    if (hydrated.quote == null && hydrated.replyToSeq != null) {
      final qm = timeline.where((m) => m.seq == hydrated.replyToSeq).firstOrNull;
      if (qm != null) {
        final rawQ = qm.text.isNotEmpty ? qm.text : (qm.card?.title ?? '');
        hydrated = hydrated.copyWith(
          quote: QuotedMessage(
            name: qm.name,
            text: rawQ.length > 26 ? '${rawQ.substring(0, 26)}...' : rawQ,
          ),
        );
      }
    }

    if (hydrated.clientMsgId != null && hydrated.clientMsgId!.isNotEmpty) {
      final optIdx =
          timeline.indexWhere((m) => m.clientMsgId == hydrated.clientMsgId);
      if (optIdx >= 0) {
        final prev = timeline[optIdx];
        timeline[optIdx] = hydrated.copyWith(
          mediaAttachment: hydrated.mediaAttachment ?? prev.mediaAttachment,
        );
        return;
      }
    }

    if (!timeline.any((m) => m.seq == hydrated.seq)) {
      timeline.add(hydrated);
    }
  }

  void _mergeRoomSync(
    RoomSyncPayload payload, {
    bool isInitialOrPrepend = false,
    bool isPrepend = false,
  }) {
    final existing = rooms[payload.roomId];
    final currentMessages =
        List<RoomMessage>.from(existing?.messages ?? const <RoomMessage>[]);
    final sortedEvents = List<RoomMessage>.from(payload.events)
      ..sort((a, b) => a.seq.compareTo(b.seq));
    for (final ev in sortedEvents) {
      _applyEventToTimeline(currentMessages, ev);
    }
    currentMessages.sort((a, b) => a.seq.compareTo(b.seq));

    var minPositiveSeq = 0;
    for (final m in currentMessages) {
      if (m.seq > 0 && (minPositiveSeq == 0 || m.seq < minPositiveSeq)) {
        minPositiveSeq = m.seq;
      }
    }
    var resolvedOldestSeq = payload.oldestSeq > 0
        ? payload.oldestSeq
        : (minPositiveSeq > 0 ? minPositiveSeq : (existing?.oldestSeq ?? 0));
    if (existing != null &&
        existing.oldestSeq > 0 &&
        resolvedOldestSeq > 0 &&
        existing.oldestSeq < resolvedOldestSeq) {
      resolvedOldestSeq = existing.oldestSeq;
    }
    final resolvedHasMore = isPrepend
        ? (payload.events.isNotEmpty && payload.hasMore)
        : (isInitialOrPrepend
            ? payload.hasMore
            : (existing?.hasMoreHistory ?? payload.hasMore));

    final memberIds = <String>[];
    final adminIds = <String>[];
    String? ownerFromMember;
    final roomBots = <RoomBotConfig>[];
    for (final m in payload.members) {
      final id = (m['id'] as String?) ?? (m['user_id'] as String?) ?? '';
      if (id.isEmpty) continue;
      final kind = (m['kind'] as String?) ?? 'human';
      final name = (m['name'] as String?) ?? (m['display_name'] as String?) ?? id;
      if (kind == 'bot') {
        roomBots.add(
          RoomBotConfig(
            botId: id,
            deliveryScope:
                DeliveryScope.fromWire(m['delivery_scope'] as String?),
            appCapability:
                AppCapability.fromWire(m['app_capability'] as String?),
          ),
        );
        if (!bots.any((b) => b.botId == id)) {
          bots.add(
            BotAccount(
              botId: id,
              ownerUserId: (m['owner_user_id'] as String?) ?? '',
              name: name,
              avatarText: name.substring(0, 1),
              avatarClass: 'teal',
              enabled: true,
              online: (m['online'] as bool?) ?? true,
              ownerApprovalRequired:
                  (m['owner_approval_required'] as bool?) ?? true,
            ),
          );
        }
      } else {
        memberIds.add(id);
        final role = (m['role'] as String?) ?? '';
        if (role == 'owner') {
          ownerFromMember = id;
        }
        if ((m['is_admin'] as bool?) == true ||
            role == 'admin' ||
            role == 'owner') {
          adminIds.add(id);
        }
        if (!users.containsKey(id)) {
          users[id] = UserProfile(
            id: id,
            name: name,
            shortName: name,
            avatarText: avatarInitialForName(name),
            avatarClass: avatarClassForActorId(id),
            avatarUrl: m['avatar_url'] as String?,
          );
        }
      }
    }

    final resolvedRoomType =
        (memberIds.length <= 1 && roomBots.length == 1 && !payload.isDm)
            ? RoomType.dmBot
            : ((payload.isDm || payload.roomId.startsWith('dm_'))
                ? RoomType.dmHuman
                : RoomType.group);
    final resolvedOwnerId = payload.ownerId.isNotEmpty
        ? payload.ownerId
        : (ownerFromMember ??
            existing?.ownerId ??
            (adminIds.isNotEmpty
                ? adminIds.first
                : (memberIds.isNotEmpty ? memberIds.first : actorId)));
    final resolvedAvatarText = payload.avatarText.isNotEmpty
        ? payload.avatarText
        : (existing?.avatarText ??
            (payload.name.isNotEmpty ? payload.name.substring(0, 1) : '群'));
    final pref = roomPreferences[payload.roomId];

    rooms[payload.roomId] = RoomState(
      roomId: payload.roomId,
      type: existing?.type ?? resolvedRoomType,
      name: payload.name.isNotEmpty ? payload.name : (existing?.name ?? payload.roomId),
      avatarText: resolvedAvatarText,
      avatarClass: existing?.avatarClass ?? 'blue',
      avatarUrl: payload.avatarUrl ?? existing?.avatarUrl,
      ownerId: resolvedOwnerId,
      adminIds: adminIds.isNotEmpty
          ? adminIds
          : (existing?.adminIds ?? [resolvedOwnerId]),
      members: memberIds.isNotEmpty ? memberIds : (existing?.members ?? []),
      botId: existing?.botId ?? (roomBots.length == 1 ? roomBots.first.botId : null),
      botOwnerId: existing?.botOwnerId,
      announcement: payload.announcement,
      inviteCode: payload.inviteCode.isNotEmpty
          ? payload.inviteCode
          : (existing?.inviteCode ?? ''),
      dissolved: payload.dissolved || (existing?.dissolved ?? false),
      isDm: payload.isDm ||
          payload.roomId.startsWith('dm_') ||
          (existing?.isDm ?? false),
      pinned: pref?.pinned ?? existing?.pinned ?? false,
      muted: pref?.muted ?? existing?.muted ?? false,
      timeLabel: currentMessages.isNotEmpty
          ? currentMessages.last.timeLabel
          : (existing?.timeLabel ?? '刚刚'),
      lastActiveTs: existing?.lastActiveTs ?? DateTime.now().millisecondsSinceEpoch,
      lastSeq: max(existing?.lastSeq ?? 0, payload.lastSeq),
      lastVisibleSeq: max(existing?.lastVisibleSeq ?? 0, payload.lastVisibleSeq),
      readVisibleSeq: isPrepend
          ? (existing?.readVisibleSeq ?? 0)
          : (_roomSummaries[payload.roomId]?.readVisibleSeq ??
              existing?.readVisibleSeq ??
              0),
      botsInRoom: payload.members.isNotEmpty
          ? roomBots
          : (existing?.botsInRoom ?? []),
      apps: payload.apps,
      entities: payload.entities,
      patchHistory: existing?.patchHistory ?? const {},
      versionHistory: existing?.versionHistory ?? const {},
      messages: currentMessages,
      hasMoreHistory: resolvedHasMore,
      oldestSeq: resolvedOldestSeq,
      loadingHistory: existing?.loadingHistory ?? false,
    );
  }

  /// Handles incoming WebSocket JSON frames:
  /// - `{"type": "sync_required"}`: triggers incremental recovery.
  /// - Ephemeral frames (`plane == "ephemeral"`): `stream`, `cancel`, `draft`.
  /// - Persisted `RoomEvent` frames (`seq` + `kind`).
  void handleWsFrame(Map<String, dynamic> frame) {
    if (frame['type'] == 'sync_required') {
      _recoveryCount += 1;
      if (liveSyncEnabled) {
        unawaited(syncFromServer());
      }
      notifyListeners();
      return;
    }

    if (frame['plane'] == 'ephemeral') {
      _handleEphemeralFrame(frame);
      return;
    }

    if (frame.containsKey('seq') && frame.containsKey('room_id')) {
      final eventKind = EventKind.fromWire(frame['kind'] as String?);
      final msg = RoomMessage.fromRoomEvent(frame);
      final rid = frame['room_id'] as String? ?? '';
      final roomUnknown = rooms[rid] == null;
      _ingestRoomEvent(rid, msg, eventKind);
      if (eventKind == EventKind.systemNotice && rooms[rid] != null) {
        final payload = frame['payload'];
        if (payload is Map<String, dynamic>) {
          var updated = rooms[rid]!;
          var changed = false;
          if (payload.containsKey('announcement') &&
              payload['announcement'] is String) {
            updated = updated.copyWith(
              announcement: payload['announcement'] as String,
            );
            changed = true;
          }
          if (payload['dissolved'] == true && !updated.dissolved) {
            updated = updated.copyWith(dissolved: true);
            changed = true;
          }
          if (changed) {
            rooms[rid] = updated;
            notifyListeners();
          }
        }
      }
      if (liveSyncEnabled &&
          (roomUnknown ||
              eventKind == EventKind.systemNotice ||
              eventKind == EventKind.appInstalled ||
              eventKind == EventKind.appUpgraded ||
              eventKind == EventKind.appRolledBack ||
              eventKind == EventKind.appStatePatched ||
              eventKind == EventKind.appStateReverted)) {
        unawaited(_syncSingleRoom(rid));
      }
    }
  }

  void _handleEphemeralFrame(Map<String, dynamic> frame) {
    final kind = frame['ephemeral_kind'] as String?;
    final rid = frame['room_id'] as String? ?? '';
    final botId = frame['actor_id'] as String? ?? '';
    final streamId = frame['stream_id'] as String? ?? '';
    final payload = (frame['payload'] as Map<String, dynamic>?) ?? const {};

    switch (kind) {
      case 'stream':
        if (streamId.isEmpty || rid.isEmpty) return;
        final existing = activeStreams[streamId];
        final delta = payload['delta'] as String? ?? '';
        final replaceText = payload['text'] as String?;
        final nextText = replaceText ??
            '${existing?.currentText ?? ''}$delta';
        final botName = findBot(botId)?.name ??
            (payload['actor_name'] as String?) ??
            botId;
        activeStreams[streamId] = EphemeralStream(
          streamId: streamId,
          roomId: rid,
          botId: botId,
          botName: botName,
          currentText: nextText,
          lastUpdatedMs: DateTime.now().millisecondsSinceEpoch,
        );
        _armStreamInactivityTimer(streamId);
        notifyListeners();
      case 'cancel':
        if (streamId.isEmpty) return;
        _expireOrRemoveStream(streamId);
      case 'draft':
        if (rid.isEmpty) return;
        final text = (payload['text'] as String?) ?? '';
        if (text.isEmpty) return;
        final agentName = (payload['agent_name'] as String?) ??
            currentDelegation.agentLabel;
        draftsByRoom[rid] = DraftSuggestion(
          roomId: rid,
          text: text,
          agentName: agentName,
          fromEphemeralWs: true,
        );
        _dismissedDraftRooms.remove(rid);
        notifyListeners();
      case 'typing':
        final typingActorId = frame['actor_id'] as String? ?? '';
        if (rid.isEmpty ||
            typingActorId.isEmpty ||
            typingActorId == actorId) {
          return;
        }
        final isTyping = (payload['is_typing'] as bool?) ?? true;
        final timerKey = '$rid::$typingActorId';
        _typingExpiryTimers.remove(timerKey)?.cancel();
        if (!isTyping) {
          final roomTyping = typingByRoom[rid];
          if (roomTyping != null && roomTyping.remove(typingActorId) != null) {
            if (roomTyping.isEmpty) typingByRoom.remove(rid);
            notifyListeners();
          }
          return;
        }
        final rawDisplayName = (payload['display_name'] as String?) ?? '';
        final displayName = rawDisplayName.trim().isNotEmpty
            ? rawDisplayName.trim()
            : userDisplayName(typingActorId);
        final roomMap = typingByRoom.putIfAbsent(
          rid,
          () => <String, TypingIndicator>{},
        );
        roomMap[typingActorId] = TypingIndicator(
          actorId: typingActorId,
          displayName: displayName,
          expiresAtMs: DateTime.now().millisecondsSinceEpoch + 4000,
        );
        _typingExpiryTimers[timerKey] = Timer(const Duration(seconds: 4), () {
          _typingExpiryTimers.remove(timerKey);
          final map = typingByRoom[rid];
          if (map != null && map.remove(typingActorId) != null) {
            if (map.isEmpty) typingByRoom.remove(rid);
            notifyListeners();
          }
        });
        notifyListeners();
    }
  }

  void _armStreamInactivityTimer(String streamId) {
    _streamTimers[streamId]?.cancel();
    _streamTimers[streamId] = Timer(streamInactivityTimeout, () {
      _expireOrRemoveStream(streamId);
    });
  }

  void _expireOrRemoveStream(String streamId) {
    _streamTimers.remove(streamId)?.cancel();
    if (activeStreams.remove(streamId) != null) {
      notifyListeners();
    }
  }

  void _ingestRoomEvent(String roomId, RoomMessage msg, EventKind eventKind) {
    final r = rooms[roomId];
    if (r == null) return;

    if (msg.clientMsgId != null &&
        msg.clientMsgId!.isNotEmpty &&
        _seenClientMsgIds.contains('${roomId}_${msg.clientMsgId}')) {
      return;
    }
    if (msg.clientMsgId != null && msg.clientMsgId!.isNotEmpty) {
      _seenClientMsgIds.add('${roomId}_${msg.clientMsgId}');
    }

    if (msg.closesStreamId != null && msg.closesStreamId!.isNotEmpty) {
      _streamTimers.remove(msg.closesStreamId!)?.cancel();
      activeStreams.remove(msg.closesStreamId!);
    }

    final messages = List<RoomMessage>.from(r.messages);
    _applyEventToTimeline(messages, msg);
    messages.sort((a, b) => a.seq.compareTo(b.seq));

    var nextLastVisible = r.lastVisibleSeq;
    var nextReadVisible = r.readVisibleSeq;
    if (eventKind.isVisibleMessage && msg.seq > nextLastVisible) {
      nextLastVisible = msg.seq;
      final isViewing = railTab == RailTab.chats && activeRoomId == roomId;
      if (isViewing || msg.actorId == actorId) {
        nextReadVisible = nextLastVisible;
      }
      if (isViewing && msg.actorId != actorId && isChatScrolledUp) {
        newMessagesBelowCount += 1;
      }
    }

    rooms[roomId] = r.copyWith(
      messages: messages,
      lastSeq: msg.seq > r.lastSeq ? msg.seq : r.lastSeq,
      lastVisibleSeq: nextLastVisible,
      readVisibleSeq: nextReadVisible,
      timeLabel: eventKind.isVisibleMessage && msg.timeLabel.isNotEmpty
          ? msg.timeLabel
          : r.timeLabel,
      lastActiveTs: eventKind.isVisibleMessage
          ? DateTime.now().millisecondsSinceEpoch
          : r.lastActiveTs,
    );

    if (eventKind.isVisibleMessage &&
        msg.actorId != actorId &&
        !r.muted &&
        !msg.recalled) {
      final isDifferentRoom =
          railTab != RailTab.chats || activeRoomId != roomId;
      final hidden = forceDocumentHiddenForTest ?? isDocumentHidden;
      if (isDifferentRoom || hidden) {
        if (soundChimeEnabled) {
          chimeCountForTest += 1;
          playNotificationChime();
        }
        if (desktopNotificationsEnabled) {
          final title = roomDisplayName(r);
          final body = '${msg.name}: ${msg.previewText}';
          onDesktopNotifyForTest?.call(title, body);
          showDesktopNotification(title: title, body: body, tag: roomId);
        }
      }
    }

    notifyListeners();
  }

  // --- Navigation & Shell Actions ---

  void switchRailTab(RailTab tab) {
    railTab = tab;
    drawerMode = DrawerMode.none;
    if (tab == RailTab.chats) {
      mobileInChat = false;
    }
    notifyListeners();
  }

  void switchAssistantTab(AssistantSubTab tab) {
    assistantTab = tab;
    notifyListeners();
  }

  void setSidebarFilter(SidebarFilter filter) {
    sidebarFilter = filter;
    notifyListeners();
  }

  void setSearchQuery(String query) {
    searchQuery = query;
    searchChatHistory(query);
  }

  void searchChatHistory(
    String query, {
    String? roomId,
    bool immediate = false,
  }) {
    _searchDebounceTimer?.cancel();
    final q = query.trim();
    if (q.isEmpty) {
      _searchGeneration += 1;
      messageSearchResults = <MessageSearchResult>[];
      searchingMessages = false;
      notifyListeners();
      return;
    }
    if (immediate) {
      searchingMessages = true;
      notifyListeners();
      unawaited(_executeSearch(q, roomId: roomId));
      return;
    }
    searchingMessages = true;
    notifyListeners();
    _searchDebounceTimer = Timer(const Duration(milliseconds: 220), () {
      unawaited(_executeSearch(q, roomId: roomId));
    });
  }

  Future<void> _executeSearch(String q, {String? roomId}) async {
    final gen = ++_searchGeneration;
    if (liveSyncEnabled) {
      try {
        final hits =
            await _apiClient.searchMessages(q, roomId: roomId, limit: 50);
        if (gen != _searchGeneration) return;
        messageSearchResults = hits.map((h) {
          if (h.roomName.isNotEmpty) return h;
          final r = rooms[h.roomId];
          return MessageSearchResult(
            roomId: h.roomId,
            roomName: r != null ? roomDisplayName(r) : h.roomId,
            seq: h.seq,
            actorId: h.actorId,
            actorName: h.actorName,
            text: h.text,
            kind: h.kind,
            createdAtMs: h.createdAtMs,
          );
        }).toList();
      } catch (_) {
        if (gen != _searchGeneration) return;
        messageSearchResults = _searchLocalRooms(q, roomId: roomId);
      } finally {
        if (gen == _searchGeneration) {
          searchingMessages = false;
          notifyListeners();
        }
      }
      return;
    }

    messageSearchResults = _searchLocalRooms(q, roomId: roomId);
    searchingMessages = false;
    notifyListeners();
  }

  List<MessageSearchResult> _searchLocalRooms(String q, {String? roomId}) {
    final qLower = q.toLowerCase();
    final results = <MessageSearchResult>[];
    final targetRooms = roomId != null
        ? (rooms[roomId] != null ? [rooms[roomId]!] : const <RoomState>[])
        : visibleRooms;
    for (final r in targetRooms) {
      final rName = roomDisplayName(r);
      for (final m in r.messages.reversed) {
        if (m.recalled || m.kind == MessageKind.system) continue;
        final preview = m.previewText;
        if (preview.isEmpty) continue;
        if (preview.toLowerCase().contains(qLower) ||
            m.name.toLowerCase().contains(qLower)) {
          results.add(
            MessageSearchResult(
              roomId: r.roomId,
              roomName: rName,
              seq: m.seq,
              actorId: m.actorId,
              actorName: m.name,
              text: preview,
              kind: m.eventKind.wire,
              createdAtMs: m.createdAtMs,
            ),
          );
          if (results.length >= 50) return results;
        }
      }
    }
    return results;
  }

  Future<void> openSearchResult(MessageSearchResult hit) async {
    if (!rooms.containsKey(hit.roomId) && liveSyncEnabled) {
      await _syncSingleRoom(hit.roomId);
    }
    if (!rooms.containsKey(hit.roomId)) return;
    selectRoom(hit.roomId);

    final room = rooms[hit.roomId];
    final hasHit = room?.messages.any((m) => m.seq == hit.seq) ?? false;
    if (!hasHit && liveSyncEnabled && hit.seq > 0) {
      try {
        final payload = await _apiClient.syncRoom(
          hit.roomId,
          afterSeq: 0,
          beforeSeq: hit.seq + 25,
          limit: 50,
        );
        _mergeRoomSync(payload, isInitialOrPrepend: true, isPrepend: true);
      } catch (_) {
        // Fallback silently if sync fails.
      }
    }
    jumpToMessage(hit.seq);
  }

  void selectRoom(String roomId, {bool enterMobileChat = true}) {
    final r = rooms[roomId];
    if (r == null) return;
    activeRoomId = roomId;
    railTab = RailTab.chats;
    drawerMode = DrawerMode.none;
    replyToSeq = null;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    if (enterMobileChat) {
      mobileInChat = true;
    }
    markRoomRead(roomId);
    notifyListeners();
  }

  void mobileBackToList() {
    mobileInChat = false;
    drawerMode = DrawerMode.none;
    notifyListeners();
  }

  void markRoomRead(String roomId) {
    final r = rooms[roomId];
    if (r == null) return;
    if (r.readVisibleSeq >= r.lastVisibleSeq) return;
    rooms[roomId] = r.copyWith(readVisibleSeq: r.lastVisibleSeq);
    if (liveSyncEnabled) {
      unawaited(_apiClient.markRoomRead(roomId, r.lastVisibleSeq));
    }
  }

  void openAppDrawer(String appId) {
    activeAppId = appId;
    activeAppFilter = '全部';
    showAddEntityForm = false;
    editingEntityId = null;
    drawerMode = DrawerMode.app;
    final app = rooms[activeRoomId]?.apps[appId];
    if (liveSyncEnabled && app != null && app.isExternalWeb) {
      unawaited(mintExternalWebContext(appId));
    }
    notifyListeners();
  }

  void openGroupSettingsDrawer() {
    drawerMode = DrawerMode.groupSettings;
    notifyListeners();
  }

  void openBotProfileDrawer() {
    confirmDeleteBotId = null;
    drawerMode = DrawerMode.botProfile;
    notifyListeners();
  }

  void closeDrawer() {
    drawerMode = DrawerMode.none;
    showAddEntityForm = false;
    editingEntityId = null;
    confirmDeleteBotId = null;
    notifyListeners();
  }

  void setAppFilter(String status) {
    activeAppFilter = status;
    notifyListeners();
  }

  void jumpToMessage(int seq) {
    highlightedSeq = seq;
    drawerMode = DrawerMode.none;
    notifyListeners();
    _highlightTimer?.cancel();
    _highlightTimer = Timer(const Duration(milliseconds: 2200), () {
      highlightedSeq = null;
      notifyListeners();
    });
  }

  // --- Messaging Actions ---

  void setReply(int seq) {
    replyToSeq = seq;
    notifyListeners();
  }

  void clearReply() {
    replyToSeq = null;
    notifyListeners();
  }

  void dismissDraft(String roomId) {
    _dismissedDraftRooms.add(roomId);
    draftsByRoom.remove(roomId);
    notifyListeners();
  }

  Future<void> sendDraftReply(String roomId) async {
    final draft = draftsByRoom[roomId];
    if (draft == null) return;
    _dismissedDraftRooms.add(roomId);
    draftsByRoom.remove(roomId);
    if (activeRoomId != roomId && rooms.containsKey(roomId)) {
      activeRoomId = roomId;
    }
    await sendMessage(
      draft.text,
      viaAgentName: liveSyncEnabled ? null : draft.agentName,
    );
  }

  Future<void> sendMessage(
    String rawText, {
    String? viaAgentName,
    FileAttachment? fileCard,
    MediaAttachment? mediaAttachment,
    String? imagePreviewLabel,
    int? durationMs,
    String? targetRoomId,
  }) async {
    final text = rawText.trim();
    if (text.isEmpty && mediaAttachment == null && fileCard == null) return;
    final r = rooms[targetRoomId ?? activeRoomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法发送消息', isWarn: true);
      return;
    }

    clearComposerTyping(r.roomId);

    final now = DateTime.now();
    final timeStr =
        '${now.hour.toString().padLeft(2, '0')}:${now.minute.toString().padLeft(2, '0')}';
    final seq = liveSyncEnabled ? (--_optimisticSeqCounter) : _nextSeq(r);
    final clientMsgId = _idGen.next(now: now);

    final targetReplySeq = replyToSeq;
    QuotedMessage? quote;
    if (targetReplySeq != null) {
      final qm = r.messages.where((m) => m.seq == targetReplySeq).firstOrNull;
      if (qm != null) {
        final rawQ = qm.previewText;
        quote = QuotedMessage(
          name: qm.name,
          text: rawQ.length > 26 ? '${rawQ.substring(0, 26)}...' : rawQ,
        );
      }
      replyToSeq = null;
    }

    final msg = RoomMessage(
      seq: seq,
      clientMsgId: clientMsgId,
      actorId: actorId,
      name: currentUser.shortName,
      kind: MessageKind.human,
      dayGroup: '今天',
      timeLabel: timeStr,
      createdAtMs: now.millisecondsSinceEpoch,
      text: text,
      viaAgentName: viaAgentName,
      quote: quote,
      fileCard: fileCard,
      mediaAttachment: mediaAttachment,
      imagePreviewLabel: imagePreviewLabel,
      replyToSeq: targetReplySeq,
    );

    _seenClientMsgIds.add('${r.roomId}_$clientMsgId');
    final nextVisible =
        liveSyncEnabled ? r.lastVisibleSeq : r.lastVisibleSeq + 1;
    rooms[r.roomId] = r.copyWith(
      messages: [...r.messages, msg],
      lastSeq: liveSyncEnabled ? r.lastSeq : seq,
      lastVisibleSeq: nextVisible,
      readVisibleSeq: nextVisible,
      timeLabel: timeStr,
      lastActiveTs: now.millisecondsSinceEpoch,
    );
    notifyListeners();

    if (liveSyncEnabled) {
      try {
        final serverEvents = await _apiClient.postMessage(
          r.roomId,
          text,
          clientMsgId: clientMsgId,
          replyToSeq: targetReplySeq,
          extraPayload: mediaAttachment != null
              ? {
                  'attachment': mediaAttachment.toJson(),
                  'duration_ms': ?durationMs,
                }
              : null,
        );
        final latest = rooms[r.roomId];
        if (latest != null && serverEvents.isNotEmpty) {
          final merged = List<RoomMessage>.from(latest.messages);
          var maxSeq = latest.lastSeq;
          var maxVisible = latest.lastVisibleSeq;
          for (final sev in serverEvents) {
            _applyEventToTimeline(merged, sev);
            if (sev.seq > maxSeq) maxSeq = sev.seq;
            if (sev.eventKind.isVisibleMessage && sev.seq > maxVisible) {
              maxVisible = sev.seq;
            }
          }
          merged.sort((a, b) => a.seq.compareTo(b.seq));
          rooms[r.roomId] = latest.copyWith(
            messages: merged,
            lastSeq: maxSeq,
            lastVisibleSeq: maxVisible,
            readVisibleSeq: maxVisible,
          );
          notifyListeners();
        }
      } catch (e) {
        if (e is OpenImApiException && e.statusCode == 403) {
          final latest = rooms[r.roomId];
          if (latest != null) {
            rooms[r.roomId] = latest.copyWith(
              messages: latest.messages
                  .where((m) => m.clientMsgId != clientMsgId)
                  .toList(),
            );
            notifyListeners();
          }
          final msgLower = e.message.toLowerCase();
          showToast(
            msgLower.contains('block')
                ? '发送失败：对方已将你拉黑或已被你拉黑'
                : '发送失败：${e.message}',
            isWarn: true,
          );
        } else {
          showToast('发送失败：$e', isWarn: true);
        }
      }
    }
  }

  Future<void> uploadAndSendFile(
    Uint8List bytes, {
    required String filename,
    required String contentType,
    int? durationMs,
    String? targetRoomId,
  }) async {
    final roomId = targetRoomId ?? activeRoomId;
    final r = rooms[roomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法发送文件', isWarn: true);
      return;
    }
    if (bytes.isEmpty) {
      showToast('所选文件为空，无法上传', isWarn: true);
      return;
    }

    final cleanName = filename.trim().isNotEmpty ? filename.trim() : 'attachment';
    final rawMime = contentType.trim().isNotEmpty
        ? contentType.trim()
        : 'application/octet-stream';
    final lowerName = cleanName.toLowerCase();
    final lowerRawCt = rawMime.toLowerCase();
    final isHtmlFile = lowerRawCt.startsWith('text/html') ||
        lowerName.endsWith('.html') ||
        lowerName.endsWith('.htm');
    final cleanMime = (isHtmlFile && rawMime == 'application/octet-stream')
        ? 'text/html'
        : rawMime;
    final lowerCt = cleanMime.toLowerCase();

    late final String mediaKind;
    String? extractedHtmlTitle;
    if (lowerCt.startsWith('image/')) {
      mediaKind = 'image';
    } else if (lowerCt.startsWith('video/')) {
      mediaKind = 'video';
    } else if (lowerCt.startsWith('audio/')) {
      mediaKind = 'voice';
    } else if (isHtmlFile) {
      if (bytes.length <= maxPlayableHtmlBytes) {
        mediaKind = 'playable_html';
        final decodedHtml = utf8.decode(bytes, allowMalformed: true);
        extractedHtmlTitle = extractHtmlTitle(
          decodedHtml,
          fallbackFilename: cleanName,
        );
      } else {
        mediaKind = 'file';
        showToast('网页体积超过 2 MB，已按普通文件发送');
      }
    } else {
      mediaKind = 'file';
    }

    uploadingFileName = cleanName;
    uploadProgress = 0.25;
    failedUploadName = null;
    _failedUploadBytes = null;
    _failedUploadMime = null;
    _failedDurationMs = null;
    _failedUploadRoomId = null;
    notifyListeners();

    if (!liveSyncEnabled) {
      final localId = 'local_${_idGen.next()}';
      _artifactBytesCache[localId] = bytes;
      final att = MediaAttachment(
        artifactId: localId,
        mediaKind: mediaKind,
        filename: cleanName,
        contentType: cleanMime,
        size: bytes.length,
        url: '/local/artifacts/$localId',
        durationMs: durationMs,
        title: extractedHtmlTitle,
      );
      uploadingFileName = null;
      uploadProgress = 0.0;
      await sendMessage(
        '',
        mediaAttachment: att,
        durationMs: durationMs,
        targetRoomId: roomId,
      );
      return;
    }

    try {
      final uploaded = await _apiClient.uploadArtifact(
        roomId,
        bytes,
        filename: cleanName,
        contentType: cleanMime,
      );
      uploadProgress = 0.75;
      notifyListeners();

      final normalized = MediaAttachment(
        artifactId: uploaded.artifactId,
        mediaKind: mediaKind,
        filename: uploaded.filename.isNotEmpty ? uploaded.filename : cleanName,
        contentType:
            uploaded.contentType.isNotEmpty ? uploaded.contentType : cleanMime,
        size: uploaded.size > 0 ? uploaded.size : bytes.length,
        url: uploaded.url,
        durationMs: durationMs ?? uploaded.durationMs,
        title: extractedHtmlTitle,
      );
      _artifactBytesCache[normalized.artifactId] = bytes;
      uploadingFileName = null;
      uploadProgress = 0.0;

      await sendMessage(
        '',
        mediaAttachment: normalized,
        durationMs: durationMs,
        targetRoomId: roomId,
      );
    } catch (e) {
      uploadingFileName = null;
      uploadProgress = 0.0;
      failedUploadName = cleanName;
      _failedUploadBytes = bytes;
      _failedUploadMime = cleanMime;
      _failedDurationMs = durationMs;
      _failedUploadRoomId = roomId;
      showToast('上传失败：$e', isWarn: true);
    }
  }

  Future<void> retryFailedUpload() async {
    final bytes = _failedUploadBytes;
    final filename = failedUploadName;
    final mime = _failedUploadMime;
    if (bytes == null || filename == null || mime == null) return;
    final duration = _failedDurationMs;
    final roomId = _failedUploadRoomId;
    await uploadAndSendFile(
      bytes,
      filename: filename,
      contentType: mime,
      durationMs: duration,
      targetRoomId: roomId,
    );
  }

  void dismissFailedUpload() {
    failedUploadName = null;
    _failedUploadBytes = null;
    _failedUploadMime = null;
    _failedDurationMs = null;
    _failedUploadRoomId = null;
    notifyListeners();
  }

  Future<bool> sendPlayableUrl({
    required String url,
    String? title,
    String? posterArtifactId,
    double? aspectRatio,
    String? caption,
    String? targetRoomId,
  }) async {
    final safeUrl = sanitizePlayableWebUrl(url);
    if (safeUrl == null) {
      showToast('请输入有效的 http:// 或 https:// 网址', isWarn: true);
      return false;
    }
    final roomId = targetRoomId ?? activeRoomId;
    final r = rooms[roomId];
    if (r == null) return false;
    if (r.dissolved) {
      showToast('该群聊已解散，无法发送消息', isWarn: true);
      return false;
    }
    final hostLabel = playableUrlHostLabel(safeUrl);
    final cleanTitle = title?.trim();
    final cleanPoster = posterArtifactId?.trim();
    final att = MediaAttachment(
      artifactId: '',
      mediaKind: 'playable_url',
      filename: hostLabel.isNotEmpty ? hostLabel : 'playable-url',
      contentType: 'text/uri-list',
      size: 0,
      url: safeUrl,
      entryUrl: safeUrl,
      title: (cleanTitle != null && cleanTitle.isNotEmpty) ? cleanTitle : null,
      posterArtifactId:
          (cleanPoster != null && cleanPoster.isNotEmpty) ? cleanPoster : null,
      aspectRatio: (aspectRatio != null && aspectRatio.isFinite)
          ? aspectRatio.clamp(0.5, 2.2)
          : 1.6,
    );
    await sendMessage(
      caption ?? '',
      mediaAttachment: att,
      targetRoomId: roomId,
    );
    return true;
  }

  void cancelStream(String streamId) {
    final s = activeStreams[streamId];
    if (s == null) return;
    _streamTimers.remove(streamId)?.cancel();
    activeStreams.remove(streamId);

    final r = rooms[s.roomId];
    if (r != null) {
      final now = DateTime.now();
      final timeStr =
          '${now.hour.toString().padLeft(2, '0')}:${now.minute.toString().padLeft(2, '0')}';
      final seq = _nextSeq(r);
      final stoppedMsg = RoomMessage(
        seq: seq,
        actorId: s.botId,
        name: s.botName,
        kind: MessageKind.bot,
        dayGroup: '今天',
        timeLabel: timeStr,
        createdAtMs: now.millisecondsSinceEpoch,
        text: s.currentText,
        stopped: true,
      );
      final nextVis = r.lastVisibleSeq + 1;
      rooms[r.roomId] = r.copyWith(
        messages: [...r.messages, stoppedMsg],
        lastSeq: seq,
        lastVisibleSeq: nextVis,
        readVisibleSeq: r.roomId == activeRoomId ? nextVis : r.readVisibleSeq,
      );
    }

    if (liveSyncEnabled) {
      _wsClient?.sendCancel(
        roomId: s.roomId,
        actorId: actorId,
        streamId: streamId,
        targetBotId: s.botId,
      );
    }
    notifyListeners();
  }

  void setChatScrolledUp(bool scrolledUp) {
    if (isChatScrolledUp == scrolledUp &&
        (scrolledUp || newMessagesBelowCount == 0)) {
      return;
    }
    isChatScrolledUp = scrolledUp;
    if (!scrolledUp) {
      newMessagesBelowCount = 0;
    }
    notifyListeners();
  }

  void clearNewMessagesBelowCount() {
    if (newMessagesBelowCount == 0 && !isChatScrolledUp) return;
    newMessagesBelowCount = 0;
    isChatScrolledUp = false;
    notifyListeners();
  }

  String composerDraftForRoom(String roomId) =>
      composerDraftsByRoom[roomId] ?? '';

  bool hasComposerDraft(String roomId) =>
      (composerDraftsByRoom[roomId] ?? '').trim().isNotEmpty;

  void setRoomComposerDraft(String roomId, String text) {
    final wasEmpty = (composerDraftsByRoom[roomId] ?? '').trim().isEmpty;
    final isNowEmpty = text.trim().isEmpty;
    if (isNowEmpty) {
      if (!composerDraftsByRoom.containsKey(roomId)) return;
      composerDraftsByRoom.remove(roomId);
      _draftNotifyTimer?.cancel();
      if (!wasEmpty) {
        notifyListeners();
      }
      return;
    }
    if (composerDraftsByRoom[roomId] == text) return;
    composerDraftsByRoom[roomId] = text;
    if (wasEmpty) {
      _draftNotifyTimer?.cancel();
      notifyListeners();
    } else {
      _draftNotifyTimer?.cancel();
      _draftNotifyTimer = Timer(const Duration(milliseconds: 200), () {
        notifyListeners();
      });
    }
  }

  void toggleMultiSelect([int? initialSeq]) {
    if (multiSelectMode) {
      exitMultiSelect();
      return;
    }
    multiSelectMode = true;
    selectedMessageSeqs.clear();
    if (initialSeq != null) {
      selectedMessageSeqs.add(initialSeq);
    }
    notifyListeners();
  }

  void toggleSelectMessage(int seq) {
    if (!multiSelectMode) {
      multiSelectMode = true;
    }
    if (selectedMessageSeqs.contains(seq)) {
      selectedMessageSeqs.remove(seq);
    } else {
      selectedMessageSeqs.add(seq);
    }
    notifyListeners();
  }

  void exitMultiSelect() {
    if (!multiSelectMode && selectedMessageSeqs.isEmpty) return;
    multiSelectMode = false;
    selectedMessageSeqs.clear();
    notifyListeners();
  }

  Future<void> forwardMessagesToRoom(
    List<int> seqs,
    String targetRoomId, {
    bool merge = false,
  }) async {
    final srcRoom = rooms[activeRoomId];
    final dstRoom = rooms[targetRoomId];
    if (srcRoom == null || dstRoom == null || seqs.isEmpty) return;
    final seqSet = seqs.toSet();
    final items = srcRoom.messages
        .where(
          (m) =>
              seqSet.contains(m.seq) &&
              !m.recalled &&
              m.kind != MessageKind.system,
        )
        .toList()
      ..sort((a, b) => a.seq.compareTo(b.seq));
    if (items.isEmpty) {
      showToast('没有可转发的有效消息', isWarn: true);
      return;
    }

    if (merge) {
      final header =
          '[合并转发 · 来自「${roomDisplayName(srcRoom)}」的 ${items.length} 条消息]';
      final lines =
          items.map((m) => '${m.name}: ${m.previewText}').join('\n');
      await sendMessage('$header\n$lines', targetRoomId: targetRoomId);
    } else {
      for (final m in items) {
        if (m.mediaAttachment != null) {
          await sendMessage(
            m.text,
            mediaAttachment: m.mediaAttachment,
            durationMs: m.mediaAttachment!.durationMs,
            targetRoomId: targetRoomId,
          );
        } else if (m.fileCard != null) {
          await sendMessage(
            m.text.isNotEmpty ? m.text : '[转发文件] ${m.fileCard!.name}',
            fileCard: m.fileCard,
            targetRoomId: targetRoomId,
          );
        } else {
          await sendMessage(m.previewText, targetRoomId: targetRoomId);
        }
      }
    }
    exitMultiSelect();
    showToast('已转发到「${roomDisplayName(dstRoom)}」');
  }

  Future<void> recallMessage(int seq) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    if (msg.recalled) return;
    if (msg.actorId != actorId && !r.isAdmin(actorId)) {
      showToast('仅发送者或群管理员可撤回该消息', isWarn: true);
      return;
    }

    final updated = List<RoomMessage>.from(r.messages);
    updated[idx] = msg.copyWith(
      text: '',
      recalled: true,
      recalledByName: currentUser.shortName,
      clearMedia: true,
      clearFileCard: true,
      clearQuote: true,
    );
    rooms[r.roomId] = r.copyWith(messages: updated);
    notifyListeners();

    if (liveSyncEnabled && seq > 0) {
      try {
        final events = await _apiClient.recallMessage(r.roomId, seq);
        if (events.isNotEmpty) {
          final latest = rooms[r.roomId];
          if (latest != null) {
            final merged = List<RoomMessage>.from(latest.messages);
            for (final sev in events) {
              _applyEventToTimeline(merged, sev);
            }
            rooms[r.roomId] = latest.copyWith(messages: merged);
            notifyListeners();
          }
        }
      } catch (e) {
        final latest = rooms[r.roomId];
        if (latest != null) {
          final rolled = List<RoomMessage>.from(latest.messages);
          final rIdx = rolled.indexWhere((m) => m.seq == seq);
          if (rIdx >= 0) {
            rolled[rIdx] = msg;
            rooms[r.roomId] = latest.copyWith(messages: rolled);
            notifyListeners();
          }
        }
        showToast('撤回失败：$e', isWarn: true);
      }
    }
  }

  Future<void> editMessage(int seq, String newText) async {
    final trimmed = newText.trim();
    if (trimmed.isEmpty) {
      showToast('消息内容不能为空', isWarn: true);
      return;
    }
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    if (msg.recalled) return;
    if (msg.actorId != actorId) {
      showToast('仅可编辑自己发送的消息', isWarn: true);
      return;
    }
    if (trimmed == msg.text) return;

    final updated = List<RoomMessage>.from(r.messages);
    updated[idx] = msg.copyWith(
      text: trimmed,
      edited: true,
      editedAtMs: DateTime.now().millisecondsSinceEpoch,
    );
    rooms[r.roomId] = r.copyWith(messages: updated);
    notifyListeners();

    if (liveSyncEnabled && seq > 0) {
      try {
        final events = await _apiClient.editMessage(r.roomId, seq, trimmed);
        if (events.isNotEmpty) {
          final latest = rooms[r.roomId];
          if (latest != null) {
            final merged = List<RoomMessage>.from(latest.messages);
            for (final sev in events) {
              _applyEventToTimeline(merged, sev);
            }
            rooms[r.roomId] = latest.copyWith(messages: merged);
            notifyListeners();
          }
        }
      } catch (e) {
        final latest = rooms[r.roomId];
        if (latest != null) {
          final rolled = List<RoomMessage>.from(latest.messages);
          final rIdx = rolled.indexWhere((m) => m.seq == seq);
          if (rIdx >= 0) {
            rolled[rIdx] = msg;
            rooms[r.roomId] = latest.copyWith(messages: rolled);
            notifyListeners();
          }
        }
        showToast('编辑失败：$e', isWarn: true);
      }
    }
  }

  Future<void> toggleReaction(int seq, String emoji) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    final nextReactors = <String, List<String>>{};
    for (final entry in msg.reactors.entries) {
      nextReactors[entry.key] = List<String>.from(entry.value);
    }
    final list = nextReactors[emoji] ?? <String>[];
    if (list.contains(actorId)) {
      list.remove(actorId);
    } else {
      list.add(actorId);
    }
    nextReactors[emoji] = list;
    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[idx] = msg.copyWith(reactors: nextReactors);
    rooms[r.roomId] = r.copyWith(messages: updatedMessages);
    notifyListeners();
    if (liveSyncEnabled && seq > 0) {
      try {
        await _apiClient.toggleReaction(r.roomId, seq, emoji);
      } catch (e) {
        showToast('表态同步失败：$e', isWarn: true);
        unawaited(_syncSingleRoom(r.roomId));
      }
    }
  }

  // --- A2UI Cards ---

  Future<void> answerCard(int seq, int choiceIdx) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final idx = r.messages.indexWhere((m) => m.seq == seq);
    if (idx < 0) return;
    final msg = r.messages[idx];
    final card = msg.card;
    if (card == null || card.state != 'open') return;

    final nowMs = DateTime.now().millisecondsSinceEpoch;
    if (card.isExpiredAt(nowMs)) {
      showToast('该确认请求已过期', isWarn: true);
      notifyListeners();
      return;
    }
    if (!card.canRespond(actorId)) {
      showToast('仅机主本人可以确认或批准此卡片', isWarn: true);
      return;
    }

    final chosen = (choiceIdx >= 0 && choiceIdx < card.options.length)
        ? card.options[choiceIdx]
        : '';
    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[idx] = msg.copyWith(
      card: card.copyWith(state: 'decided', chosen: chosen),
    );
    rooms[r.roomId] = r.copyWith(messages: updatedMessages);

    if (liveSyncEnabled) {
      notifyListeners();
      try {
        await _apiClient.answerCard(r.roomId, seq, choiceIdx);
        await _syncSingleRoom(r.roomId);
        if (!rooms.containsKey(r.roomId)) {
          await syncFromServer();
        }
        if (card.gate) {
          if (choiceIdx == 0) {
            final bot = findBot(card.targetBotId);
            showToast('已允许，已投递给「${bot?.name ?? 'Bot'}」处理');
          } else {
            showToast('已拒绝此次调用');
          }
        } else if (card.type == 'app_install') {
          if (choiceIdx == 0) {
            showToast('已批准安装群应用');
          } else {
            rooms[r.roomId] = rooms[r.roomId]!
                .copyWith(proactiveProposalCooldown: card.proactive);
            showToast(
              card.proactive
                  ? '已忽略推荐，该 Bot 7 天内不再重复推荐此类应用'
                  : '已忽略此次群应用挂载',
            );
          }
        }
      } catch (e) {
        final currentRoom = rooms[r.roomId];
        if (currentRoom != null) {
          final reverted = List<RoomMessage>.from(currentRoom.messages);
          final rIdx = reverted.indexWhere((m) => m.seq == seq);
          if (rIdx >= 0) {
            reverted[rIdx] = msg;
            rooms[r.roomId] = currentRoom.copyWith(messages: reverted);
          }
        }
        showToast('确认请求失败：$e', isWarn: true);
        await _syncSingleRoom(r.roomId);
      }
      notifyListeners();
      return;
    }

    if (card.gate) {
      if (choiceIdx == 0) {
        final bot = findBot(card.targetBotId);
        showToast('已允许，已投递给「${bot?.name ?? 'Bot'}」处理');
      } else {
        _appendSystemNotice(r.roomId, '机主已拒绝此次外部 Bot 调用请求');
        showToast('已拒绝此次调用');
      }
    } else if (card.type == 'app_install' && card.templateId != null) {
      if (choiceIdx == 0) {
        mountTemplateApp(
          card.templateId!,
          preferredBotId: card.proposerBotId,
          origin: 'bot_developed',
        );
      } else {
        rooms[r.roomId] = rooms[r.roomId]!
            .copyWith(proactiveProposalCooldown: card.proactive);
        showToast(
          card.proactive
              ? '已忽略推荐，该 Bot 7 天内不再重复推荐此类应用'
              : '已忽略此次群应用挂载',
        );
      }
    }
    notifyListeners();
  }

  // --- Room Apps (Declarative + External Web) ---

  void toggleAddEntityForm() {
    showAddEntityForm = !showAddEntityForm;
    notifyListeners();
  }

  void startEditEntity(String entityId) {
    editingEntityId = entityId;
    notifyListeners();
  }

  void cancelEditEntity() {
    editingEntityId = null;
    notifyListeners();
  }

  void collectMessageIntoApp(int seq, String appId) {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final app = r.apps[appId];
    if (app == null || app.isExternalWeb) return;
    final mIdx = r.messages.indexWhere((m) => m.seq == seq);
    if (mIdx < 0) return;
    final m = r.messages[mIdx];

    final currentList = List<AppEntity>.from(r.entities[appId] ?? const []);
    if (currentList.any((e) => e.sourceSeq == seq)) {
      showToast('这条消息已经收录在「${app.name}」中了', isWarn: true);
      return;
    }

    final eid = 'm-$seq-${DateTime.now().millisecondsSinceEpoch % 1000}';
    final initialStatus = app.states.length > 1 ? app.states[1] : '待处理';
    final entity = AppEntity(
      entityId: eid,
      appId: appId,
      title: m.text.isNotEmpty ? m.text : (m.card?.title ?? '对话记录'),
      status: initialStatus,
      creatorId: actorId,
      creatorName: currentUser.shortName,
      meta: '${currentUser.shortName} 手动收录 · 原发 ${m.name}',
      sourceSeq: seq,
    );
    currentList.insert(0, entity);

    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = currentList;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    final listHist = List<AppPatchRecord>.from(nextHistory[appId] ?? const []);
    listHist.add(
      AppPatchRecord(
        op: 'create',
        entityId: eid,
        sourceSeq: seq,
        actorId: actorId,
      ),
    );
    nextHistory[appId] = listHist;

    final updatedMessages = List<RoomMessage>.from(r.messages);
    updatedMessages[mIdx] = m.copyWith(
      microCapsule: MicroCapsule(
        appId: appId,
        entityId: eid,
        text: '已手动收录到「${app.name}」',
      ),
      capsuleRevoked: false,
    );

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
      messages: updatedMessages,
    );
    showToast('已收录到「${app.name}」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .upsertAppEntity(
              r.roomId,
              appId,
              entity,
              expectedVersion: 0,
              microCapsuleText: '已手动收录到「${app.name}」',
            )
            .catchError((Object e) {
          showToast('收录同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    notifyListeners();
  }

  void createManualEntity(String appId, String rawTitle) {
    final title = rawTitle.trim();
    if (title.isEmpty) {
      showToast('请先输入条目内容', isWarn: true);
      return;
    }
    final r = rooms[activeRoomId];
    if (r == null) return;
    final app = r.apps[appId];
    if (app == null || app.isExternalWeb) return;

    final eid = 'man-${DateTime.now().millisecondsSinceEpoch % 100000}';
    final initialStatus = app.states.length > 1 ? app.states[1] : '待处理';
    final entity = AppEntity(
      entityId: eid,
      appId: appId,
      title: title,
      status: initialStatus,
      creatorId: actorId,
      creatorName: currentUser.shortName,
      meta: '${currentUser.shortName} 手动添加 · 刚刚',
    );
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = [entity, ...?(nextEntities[appId])];

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = [
      ...?(nextHistory[appId]),
      AppPatchRecord(op: 'create', entityId: eid, actorId: actorId),
    ];

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
    );
    showAddEntityForm = false;
    showToast('已添加到群应用');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.upsertAppEntity(r.roomId, appId, entity, expectedVersion: 0).catchError((Object e) {
          showToast('添加同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    notifyListeners();
  }

  void saveEditEntity(String appId, String entityId, String rawTitle) {
    final title = rawTitle.trim();
    if (title.isEmpty) {
      showToast('标题不能为空', isWarn: true);
      return;
    }
    final r = rooms[activeRoomId];
    if (r == null) return;
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    final idx = list.indexWhere((e) => e.entityId == entityId);
    if (idx < 0) return;

    final prev = list[idx];
    final nextEnt = prev.copyWith(title: title, version: prev.version + 1);
    list[idx] = nextEnt;
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = [
      ...?(nextHistory[appId]),
      AppPatchRecord(
        op: 'edit',
        entityId: entityId,
        prevTitle: prev.title,
        actorId: actorId,
      ),
    ];

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
    );
    editingEntityId = null;
    showToast('已更新条目内容');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .upsertAppEntity(
              r.roomId,
              appId,
              prev.copyWith(title: title),
              expectedVersion: prev.version,
            )
            .catchError((Object e) {
          showToast('编辑同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    notifyListeners();
  }

  void transitionEntity(String appId, String entityId, String nextStatus) {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    final idx = list.indexWhere((e) => e.entityId == entityId);
    if (idx < 0) return;

    final item = list[idx];
    if (appId == 'secondhand-board' &&
        nextStatus == '已出' &&
        actorId != item.creatorId) {
      showToast('仅原发布者本人可将闲置标为「已出」', isWarn: true);
      return;
    }

    list[idx] = item.copyWith(status: nextStatus, version: item.version + 1);
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = [
      ...?(nextHistory[appId]),
      AppPatchRecord(
        op: 'transition',
        entityId: entityId,
        prevStatus: item.status,
        actorId: actorId,
      ),
    ];

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
    );
    showToast('已更新状态为「$nextStatus」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .transitionEntity(
              r.roomId,
              appId,
              entityId,
              nextStatus,
              expectedVersion: item.version,
            )
            .catchError((Object e) {
          showToast('状态流转失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
          return <String, dynamic>{};
        }),
      );
    }
    notifyListeners();
  }

  Future<void> undoAppPatch(String appId) async {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final hist = List<AppPatchRecord>.from(r.patchHistory[appId] ?? const []);
    if (hist.isEmpty) {
      if (liveSyncEnabled) {
        try {
          await _apiClient.undoApp(r.roomId, appId);
          await _syncSingleRoom(r.roomId);
          showToast('已从服务端撤销最近一次修改');
        } catch (e) {
          showToast('暂无可撤销的操作：$e', isWarn: true);
        }
        return;
      }
      showToast('暂无可撤销的操作', isWarn: true);
      return;
    }

    final last = hist.removeLast();
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    var messages = List<RoomMessage>.from(r.messages);

    if (last.op == 'create') {
      list.removeWhere((e) => e.entityId == last.entityId);
      if (last.sourceSeq != null) {
        messages = messages.map((m) {
          if (m.seq == last.sourceSeq) {
            return m.copyWith(capsuleRevoked: true);
          }
          return m;
        }).toList();
      }
      showToast('已撤销最近一条新增记录');
    } else if (last.op == 'transition' && last.prevStatus != null) {
      final idx = list.indexWhere((e) => e.entityId == last.entityId);
      if (idx >= 0) {
        list[idx] = list[idx].copyWith(status: last.prevStatus);
      }
      showToast('已恢复状态为「${last.prevStatus}」');
    } else if (last.op == 'edit' && last.prevTitle != null) {
      final idx = list.indexWhere((e) => e.entityId == last.entityId);
      if (idx >= 0) {
        list[idx] = list[idx].copyWith(title: last.prevTitle);
      }
      showToast('已撤销标题修改');
    }

    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;
    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = hist;
    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
      messages: messages,
    );
    if (liveSyncEnabled) {
      unawaited(_apiClient.undoApp(r.roomId, appId));
    }
    notifyListeners();
  }

  void undoCapsuleEntity(String appId, String entityId, int msgSeq) {
    final r = rooms[activeRoomId];
    if (r == null) return;
    final mIdx = r.messages.indexWhere((m) => m.seq == msgSeq);
    if (mIdx < 0) return;
    final m = r.messages[mIdx];

    if (actorId != m.actorId && !r.isAdmin(actorId)) {
      showToast('仅原消息发送者或群主可撤销此收录', isWarn: true);
      return;
    }

    final targetId = entityId.isNotEmpty
        ? entityId
        : (m.microCapsule?.entityId ?? '');
    final list = List<AppEntity>.from(r.entities[appId] ?? const []);
    list.removeWhere(
      (e) => e.entityId == targetId || (targetId.isEmpty && e.sourceSeq == msgSeq),
    );
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities);
    nextEntities[appId] = list;

    final nextHistory = Map<String, List<AppPatchRecord>>.from(r.patchHistory);
    nextHistory[appId] = (nextHistory[appId] ?? const [])
        .where((p) => p.entityId != targetId)
        .toList();

    final messages = List<RoomMessage>.from(r.messages);
    messages[mIdx] = m.copyWith(capsuleRevoked: true);

    rooms[r.roomId] = r.copyWith(
      entities: nextEntities,
      patchHistory: nextHistory,
      messages: messages,
    );
    showToast('已精准撤销该条收录');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.undoApp(r.roomId, appId).catchError((Object e) {
          showToast('撤销同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    notifyListeners();
  }

  void upgradeAppVersion(String appId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) return;
    final app = r.apps[appId];
    if (app == null || app.isExternalWeb) return;

    final nextVersionHistory =
        Map<String, List<AppSpecSnapshot>>.from(r.versionHistory);
    nextVersionHistory[appId] = [
      ...?(nextVersionHistory[appId]),
      AppSpecSnapshot(
        version: app.version,
        extraFields: List<String>.from(app.extraFields),
      ),
    ];

    final nextApp = app.copyWith(
      version: app.version + 1,
      extraFields: [...app.extraFields, '截止时间'],
    );
    final nextApps = Map<String, AppSpec>.from(r.apps);
    nextApps[appId] = nextApp;

    rooms[r.roomId] = r.copyWith(
      apps: nextApps,
      versionHistory: nextVersionHistory,
    );
    _appendSystemNotice(
      r.roomId,
      '授权 Bot 将「${app.name}」只增不毁升级至 v${nextApp.version}（新增：截止时间）',
    );
    showToast('已升级「${app.name}」至 v${nextApp.version}');
    if (liveSyncEnabled) {
      final specMap = nextApp.toJson();
      final fields = List<Map<String, dynamic>>.from(
        (specMap['fields'] as List<dynamic>? ?? const [])
            .whereType<Map<String, dynamic>>(),
      )..add({
          'key': 'due_date',
          'label': '截止时间',
          'type': 'string',
        });
      specMap['fields'] = fields;
      unawaited(
        _apiClient.upgradeApp(r.roomId, appId, AppSpec.fromJson(specMap)).catchError((Object e) {
          showToast('升级同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    openAppDrawer(appId);
  }

  Future<void> rollbackAppVersion(String appId) async {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) return;
    final app = r.apps[appId];
    if (app == null) return;
    final snaps = List<AppSpecSnapshot>.from(r.versionHistory[appId] ?? const []);
    if (snaps.isEmpty) {
      if (liveSyncEnabled) {
        try {
          await _apiClient.rollbackApp(r.roomId, appId);
          await _syncSingleRoom(r.roomId);
          showToast('已从服务端回滚应用版本');
        } catch (e) {
          showToast('回滚失败：$e', isWarn: true);
        }
        return;
      }
      showToast('暂无可回滚的历史版本', isWarn: true);
      return;
    }
    final prev = snaps.removeLast();
    final nextApps = Map<String, AppSpec>.from(r.apps);
    nextApps[appId] = app.copyWith(
      version: prev.version,
      extraFields: prev.extraFields,
    );
    final nextVersionHistory =
        Map<String, List<AppSpecSnapshot>>.from(r.versionHistory);
    nextVersionHistory[appId] = snaps;

    rooms[r.roomId] = r.copyWith(
      apps: nextApps,
      versionHistory: nextVersionHistory,
    );
    _appendSystemNotice(r.roomId, '群主已将「${app.name}」回滚至 v${prev.version}');
    showToast('已回滚至 v${prev.version}');
    if (liveSyncEnabled) {
      try {
        await _apiClient.rollbackApp(r.roomId, appId);
      } catch (e) {
        showToast('回滚同步失败：$e', isWarn: true);
        await _syncSingleRoom(r.roomId);
      }
    }
    notifyListeners();
  }

  void mountTemplateApp(
    String templateId, {
    String? preferredBotId,
    String origin = 'admin_manual',
  }) {
    final r = rooms[activeRoomId];
    final tpl = kOfficialAppTemplates[templateId];
    if (r == null || tpl == null) return;
    if (!r.isAdmin(actorId) && origin != 'bot_developed') {
      showToast('仅群主可添加群应用', isWarn: true);
      return;
    }
    if (r.apps.containsKey(templateId)) {
      openAppDrawer(templateId);
      return;
    }
    final writerId = preferredBotId ??
        (r.botsInRoom.isNotEmpty ? r.botsInRoom.first.botId : null);
    final spec = tpl.toSpec(
      writerBots: writerId != null && writerId.isNotEmpty ? [writerId] : [],
      origin: origin,
    );
    final nextApps = Map<String, AppSpec>.from(r.apps)..[templateId] = spec;
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities)
      ..putIfAbsent(templateId, () => const []);
    rooms[r.roomId] = r.copyWith(apps: nextApps, entities: nextEntities);
    _appendSystemNotice(
      r.roomId,
      origin == 'bot_developed'
          ? '授权 Bot 已创建并挂载群应用「${tpl.name}」(v1)'
          : '群主为本群添加了「${tpl.name}」',
    );
    showToast('已添加群应用「${tpl.name}」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.installApp(r.roomId, spec).catchError((Object e) {
          showToast('安装同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    openAppDrawer(templateId);
  }

  bool mountExternalWebApp(String rawName, String rawUrl) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可挂载外部托管应用', isWarn: true);
      return false;
    }
    final name = rawName.trim();
    final url = rawUrl.trim();
    if (name.isEmpty || url.isEmpty) {
      showToast('请填写应用名称和外部托管链接', isWarn: true);
      return false;
    }
    if (!isSafeExternalHttpUrl(url)) {
      showToast('安全拦截：仅支持 https:// 或本地开发 http:// 链接', isWarn: true);
      return false;
    }
    final uri = Uri.parse(url);
    final hostLabel = uri.host.isNotEmpty ? uri.host : '外部站点';
    final id = 'ext-${DateTime.now().millisecondsSinceEpoch % 10000}';
    final spec = AppSpec(
      appId: id,
      name: name,
      runtime: AppRuntime.externalWeb,
      icon: 'link',
      version: 1,
      origin: 'admin_manual',
      states: const ['全部'],
      externalWeb: ExternalWebConfig(
        url: url,
        originLabel: hostLabel,
        allowLanHttp: uri.scheme == 'http',
      ),
    );
    final nextApps = Map<String, AppSpec>.from(r.apps)..[id] = spec;
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    _appendSystemNotice(r.roomId, '群主挂载了外部托管应用「$name」（$hostLabel）');
    showToast('已挂载外部应用「$name」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.installApp(r.roomId, spec).catchError((Object e) {
          showToast('外部应用挂载同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    openAppDrawer(id);
    return true;
  }

  void removeRoomApp(String appId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可移除群应用', isWarn: true);
      return;
    }
    final app = r.apps[appId];
    if (app == null) return;
    final nextApps = Map<String, AppSpec>.from(r.apps)..remove(appId);
    final nextEntities = Map<String, List<AppEntity>>.from(r.entities)
      ..remove(appId);
    rooms[r.roomId] = r.copyWith(apps: nextApps, entities: nextEntities);
    if (activeAppId == appId) {
      activeAppId = nextApps.keys.firstOrNull;
    }
    showToast('已移除群应用「${app.name}」');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.deleteRoomApp(r.roomId, appId).catchError((Object e) {
          showToast('移除同步失败：$e', isWarn: true);
          unawaited(_syncSingleRoom(r.roomId));
        }),
      );
    }
    notifyListeners();
  }

  void requestExternalWebWriteback(String appId) {
    final r = rooms[activeRoomId];
    final app = r?.apps[appId];
    if (r == null || app == null) return;
    final nextApps = Map<String, AppSpec>.from(r.apps)
      ..[appId] = app.copyWith(pendingWritebackConfirm: true);
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    notifyListeners();
  }

  void cancelExternalWebWriteback(String appId) {
    final r = rooms[activeRoomId];
    final app = r?.apps[appId];
    if (r == null || app == null) return;
    final nextApps = Map<String, AppSpec>.from(r.apps)
      ..[appId] = app.copyWith(pendingWritebackConfirm: false);
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    notifyListeners();
  }

  void confirmExternalWebWriteback(String appId) {
    final r = rooms[activeRoomId];
    final app = r?.apps[appId];
    if (r == null || app == null) return;
    final nextApps = Map<String, AppSpec>.from(r.apps)
      ..[appId] = app.copyWith(pendingWritebackConfirm: false);
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    closeDrawer();
    sendMessage('已确认从「${app.name}」同步：本周露营集合点已标记在北岸草坪 3 号营位');
  }

  // --- Room Bot & Settings Governance ---

  void setAppWriterBot(String appId, String? botId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可授权群应用写入权限', isWarn: true);
      return;
    }
    final app = r.apps[appId];
    if (app == null) return;
    final writers = (botId != null && botId.isNotEmpty) ? [botId] : <String>[];
    final nextApps = Map<String, AppSpec>.from(r.apps)
      ..[appId] = app.copyWith(writerBots: writers);
    rooms[r.roomId] = r.copyWith(apps: nextApps);
    showToast(writers.isNotEmpty ? '已更新群应用写入授权' : '已暂停自动写入');
    if (liveSyncEnabled) {
      unawaited(
        _apiClient
            .updateAppConfig(r.roomId, appId, authorizedWriterBots: writers)
            .catchError((Object e) {
          showToast('写入授权同步失败：$e', isWarn: true);
        }),
      );
    }
    notifyListeners();
  }

  void setBotDeliveryScope(String botId, DeliveryScope scope) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可调整 Bot 接收范围', isWarn: true);
      return;
    }
    final idx = r.botsInRoom.indexWhere((b) => b.botId == botId);
    final bot = findBot(botId);
    if (idx < 0 || bot == null) return;

    if (scope == DeliveryScope.allMessages &&
        r.botsInRoom[idx].deliveryScope != DeliveryScope.allMessages) {
      final currentCount = r.botsInRoom.where((x) {
        final xb = findBot(x.botId);
        return xb != null &&
            xb.enabled &&
            x.deliveryScope == DeliveryScope.allMessages &&
            x.botId != botId;
      }).length;
      if (currentCount >= 3) {
        showToast('每个群最多允许 3 个 Bot 阅读全群消息', isWarn: true);
        return;
      }
    }

    final currentCap = r.botsInRoom[idx].appCapability;
    final nextBots = List<RoomBotConfig>.from(r.botsInRoom);
    nextBots[idx] = nextBots[idx].copyWith(deliveryScope: scope);
    rooms[r.roomId] = r.copyWith(botsInRoom: nextBots);
    final notice = scope == DeliveryScope.allMessages
        ? '群主已允许「${bot.name}」阅读本群全部消息'
        : '群主已将「${bot.name}」设为仅被 @ 时收到消息';
    _appendSystemNotice(r.roomId, notice);
    showToast(notice);
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.updateRoomBot(
          r.roomId,
          botId,
          deliveryScope: scope,
          appCapability: currentCap,
        ),
      );
    }
    notifyListeners();
  }

  void setBotAppCapability(String botId, AppCapability cap) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可分配 Bot 群应用权限', isWarn: true);
      return;
    }
    final idx = r.botsInRoom.indexWhere((b) => b.botId == botId);
    final bot = findBot(botId);
    if (idx < 0 || bot == null) return;

    final currentScope = r.botsInRoom[idx].deliveryScope;
    final nextBots = List<RoomBotConfig>.from(r.botsInRoom);
    nextBots[idx] = nextBots[idx].copyWith(appCapability: cap);
    rooms[r.roomId] = r.copyWith(botsInRoom: nextBots);
    final notice = '群主将「${bot.name}」的群应用权限设为「${cap.label}」';
    _appendSystemNotice(r.roomId, notice);
    showToast(notice);
    if (liveSyncEnabled) {
      unawaited(
        _apiClient.updateRoomBot(
          r.roomId,
          botId,
          deliveryScope: currentScope,
          appCapability: cap,
        ),
      );
    }
    notifyListeners();
  }

  void inviteBotToRoom(String botId) {
    final r = rooms[activeRoomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主可拉入 Bot', isWarn: true);
      return;
    }
    final bot = findBot(botId);
    if (bot == null || r.botsInRoom.any((rb) => rb.botId == botId)) return;

    rooms[r.roomId] = r.copyWith(
      botsInRoom: [
        ...r.botsInRoom,
        RoomBotConfig(botId: botId),
      ],
    );
    _appendSystemNotice(
      r.roomId,
      '群主拉入了「${bot.name}」（默认仅被 @ 时收到消息 · 无群应用权限）',
    );
    showToast('已拉入「${bot.name}」');
    if (liveSyncEnabled) {
      unawaited(_apiClient.inviteBotToRoom(r.roomId, botId));
    }
    notifyListeners();
  }

  void removeBotFromRoom(String botId) {
    final r = rooms[activeRoomId];
    final bot = findBot(botId);
    if (r == null || bot == null) return;
    if (!r.isAdmin(actorId) && bot.ownerUserId != actorId) {
      showToast('仅群主或该 Bot 主人可移出', isWarn: true);
      return;
    }

    offlineMissedByBot[botId]?.remove(r.roomId);
    final nextApps = <String, AppSpec>{};
    for (final entry in r.apps.entries) {
      nextApps[entry.key] = entry.value.copyWith(
        writerBots:
            entry.value.writerBots.where((id) => id != botId).toList(),
      );
    }
    rooms[r.roomId] = r.copyWith(
      botsInRoom: r.botsInRoom.where((rb) => rb.botId != botId).toList(),
      apps: nextApps,
    );
    _appendSystemNotice(r.roomId, '已将「${bot.name}」移出本群');
    showToast('已将「${bot.name}」移出群聊');
    if (liveSyncEnabled) {
      unawaited(_apiClient.removeBotFromRoom(r.roomId, botId));
    }
    notifyListeners();
  }

  // --- Bot Lifecycle & Delegation Management ---

  Future<BotAccount?> createBot(String rawName, {String rawDesc = ''}) async {
    final name = rawName.trim();
    if (name.isEmpty) {
      showToast('请先输入 Bot 名称', isWarn: true);
      return null;
    }
    final desc = rawDesc.trim().isNotEmpty
        ? rawDesc.trim()
        : '已签发专属密钥，外部程序凭密钥连入后即可对话或进群';

    if (liveSyncEnabled) {
      try {
        final created = await _apiClient.createBot(name, desc: desc);
        final bot = created.copyWith(desc: desc);
        bots.removeWhere((b) => b.botId == bot.botId);
        bots.add(bot);
        activeKeyModalTarget = KeyModalTarget.bot(bot.botId);
        revealKey = true;
        confirmRotateKey = false;
        showToast('已创建 Bot「$name」，请妥善保存一次性密钥');
        notifyListeners();
        return bot;
      } catch (e) {
        showToast('创建 Bot 失败：$e', isWarn: true);
        return null;
      }
    }

    final id = 'bot-${DateTime.now().millisecondsSinceEpoch % 10000}';
    final bot = BotAccount(
      botId: id,
      ownerUserId: actorId,
      name: name,
      avatarText: name.substring(0, 1),
      avatarClass: 'teal',
      botKey: 'demo-key-$id-${(DateTime.now().millisecondsSinceEpoch % 1000).toString().padLeft(3, '0')}',
      enabled: true,
      online: false,
      ownerApprovalRequired: true,
      desc: desc,
    );
    bots.add(bot);
    activeKeyModalTarget = KeyModalTarget.bot(id);
    revealKey = true;
    confirmRotateKey = false;
    showToast('已创建 Bot「$name」，等待外部程序凭密钥接入');
    notifyListeners();
    return bot;
  }

  Future<void> openBotDm(String botId) async {
    final existing = rooms.values
        .where((r) => r.type == RoomType.dmBot && r.botId == botId)
        .firstOrNull;
    if (existing != null) {
      selectRoom(existing.roomId);
      return;
    }
    final b = findBot(botId);
    if (b == null) return;
    if (liveSyncEnabled) {
      try {
        final res = await _apiClient.createOrOpenDm(
          targetId: botId,
          targetName: b.name,
          targetKind: 'bot',
        );
        final roomMap = (res['room'] as Map<String, dynamic>?) ?? res;
        final rid = (roomMap['room_id'] as String?) ?? '';
        if (rid.isNotEmpty) {
          await _syncSingleRoom(rid);
          selectRoom(rid);
          return;
        }
      } catch (e) {
        showToast('打开 Bot 私聊失败：$e', isWarn: true);
        return;
      }
    }
    final id = 'dm_$botId';
    rooms[id] = RoomState(
      roomId: id,
      type: RoomType.dmBot,
      botId: botId,
      botOwnerId: b.ownerUserId,
      ownerId: b.ownerUserId,
      adminIds: [b.ownerUserId],
      members: [b.ownerUserId],
      name: b.name,
      avatarText: b.avatarText,
      avatarClass: b.avatarClass,
      timeLabel: '刚刚',
      lastActiveTs: DateTime.now().millisecondsSinceEpoch,
      lastSeq: 1,
      lastVisibleSeq: b.online ? 1 : 0,
      readVisibleSeq: b.online ? 1 : 0,
      botsInRoom: [
        RoomBotConfig(
          botId: botId,
          deliveryScope: DeliveryScope.allMessages,
        ),
      ],
      messages: [
        b.online
            ? RoomMessage(
                seq: 1,
                actorId: botId,
                name: b.name,
                kind: MessageKind.bot,
                dayGroup: '今天',
                text: '你好，我是 ${b.name}，有需要随时吩咐。',
                timeLabel: '刚刚',
              )
            : RoomMessage(
                seq: 1,
                actorId: 'system',
                name: '系统',
                kind: MessageKind.system,
                dayGroup: '今天',
                text: '已创建与「${b.name}」的私聊，外部程序凭密钥连入后即可开始对话',
                timeLabel: '刚刚',
              ),
      ],
    );
    selectRoom(id);
  }

  Future<void> startHumanDm(String rawTargetId, {String? rawTargetName}) async {
    final targetId = rawTargetId.trim();
    if (targetId.isEmpty || targetId == actorId) {
      showToast('请选择或输入有效的对方 ID', isWarn: true);
      return;
    }
    final targetName =
        (rawTargetName != null && rawTargetName.trim().isNotEmpty)
            ? rawTargetName.trim()
            : (users[targetId]?.shortName ?? targetId);

    final existing = rooms.values
        .where(
          (r) =>
              r.type == RoomType.dmHuman &&
              r.members.contains(actorId) &&
              r.members.contains(targetId),
        )
        .firstOrNull;
    if (existing != null) {
      selectRoom(existing.roomId);
      return;
    }

    if (liveSyncEnabled) {
      try {
        final res = await _apiClient.createOrOpenDm(
          targetId: targetId,
          targetName: targetName,
          targetKind: 'human',
        );
        final roomMap = (res['room'] as Map<String, dynamic>?) ?? res;
        final rid = (roomMap['room_id'] as String?) ?? '';
        if (rid.isNotEmpty) {
          await _syncSingleRoom(rid);
          selectRoom(rid);
          return;
        }
      } catch (e) {
        if (e is OpenImApiException && e.statusCode == 403) {
          showToast(
            e.message.toLowerCase().contains('block')
                ? '无法发起私聊：对方已将你拉黑或已被你拉黑'
                : '发起私聊失败：${e.message}',
            isWarn: true,
          );
        } else {
          showToast('发起私聊失败：$e', isWarn: true);
        }
        return;
      }
    }

    final id = 'dm_${actorId}_$targetId';
    rooms[id] = RoomState(
      roomId: id,
      type: RoomType.dmHuman,
      ownerId: actorId,
      adminIds: [actorId],
      members: [actorId, targetId],
      name: targetName,
      avatarText: targetName.substring(0, 1),
      avatarClass: 'violet',
      timeLabel: '刚刚',
      lastActiveTs: DateTime.now().millisecondsSinceEpoch,
      lastSeq: 0,
      messages: const [],
    );
    users.putIfAbsent(
      targetId,
      () => UserProfile(
        id: targetId,
        name: targetName,
        shortName: targetName,
        avatarText: targetName.substring(0, 1),
        avatarClass: 'violet',
      ),
    );
    selectRoom(id);
  }

  Future<void> mintExternalWebContext(String appId) async {
    final r = rooms[activeRoomId];
    if (r == null || !liveSyncEnabled) return;
    final cacheKey = '${r.roomId}::$appId';
    try {
      final res = await _apiClient.mintWebContext(r.roomId, appId);
      final rawTok = (res['token'] as String?) ?? '';
      final safeTok = rawTok.startsWith('oim_ses_') ? '' : rawTok;
      final exp = (res['expires_at'] as num?)?.toInt() ?? 0;
      final claims = (res['claims'] as Map<String, dynamic>?) ?? const {};
      externalWebContexts[cacheKey] = (
        expiresAt: exp,
        claims: claims,
        token: safeTok,
      );
      notifyListeners();
    } catch (_) {}
  }

  void _mergeServerBots(List<BotAccount> serverBots) {
    final existingKeys = <String, String>{
      for (final b in bots)
        if (b.botKey.isNotEmpty) b.botId: b.botKey,
    };
    final seenIds = <String>{};
    final merged = <BotAccount>[];
    for (final sb in serverBots) {
      seenIds.add(sb.botId);
      final key = sb.botKey.isNotEmpty ? sb.botKey : (existingKeys[sb.botId] ?? '');
      merged.add(key.isNotEmpty ? sb.copyWith(botKey: key) : sb);
    }
    // Preserve room-referenced bots owned by other members if not returned in /v1/bots.
    for (final existing in bots) {
      if (!seenIds.contains(existing.botId) && existing.ownerUserId != actorId) {
        merged.add(existing);
      }
    }
    bots
      ..clear()
      ..addAll(merged);
  }

  /// Builds a ready-to-run `starter-bot` CLI command for the given [bot].
  /// Uses `<YOUR_BOT_KEY>` placeholder unless a fresh key was returned in-session.
  String buildBotConnectCommand(BotAccount bot) {
    final keyToken = bot.botKey.isNotEmpty ? bot.botKey : '<YOUR_BOT_KEY>';
    final serverUrl = _apiClient.baseUrl;
    return 'cd bridges/starter-bot && go run . -server $serverUrl -bot-id ${bot.botId} -bot-key $keyToken';
  }

  /// Calls `GET /v1/bots` in live mode and reports Bot connectivity status.
  Future<void> refreshBotConnectivity({String? targetBotId}) async {
    if (!liveSyncEnabled) {
      if (targetBotId != null) {
        final b = findBot(targetBotId);
        if (b != null) {
          showToast(
            '连通诊断：「${b.name}」(${b.botId}) ${b.online ? '在线 · 已连接' : '离线 · 等待接入'}',
          );
        }
      } else {
        final onlineCount = myBots.where((b) => b.online).length;
        showToast('已刷新连通状态：$onlineCount/${myBots.length} 个 Bot 在线');
      }
      return;
    }

    try {
      final serverBots = await _apiClient.listBots();
      _mergeServerBots(serverBots);
      if (targetBotId != null) {
        final b = findBot(targetBotId);
        if (b != null) {
          showToast(
            '连通诊断：「${b.name}」(${b.botId}) ${b.online ? '在线 · 已连接' : '离线 · 等待凭密钥接入'}',
          );
        } else {
          showToast('未在服务端找到 Bot ($targetBotId)', isWarn: true);
        }
      } else {
        final onlineCount = myBots.where((b) => b.online).length;
        showToast('已刷新连通状态：$onlineCount/${myBots.length} 个 Bot 在线');
      }
      notifyListeners();
    } catch (e) {
      showToast('刷新连通状态失败：$e', isWarn: true);
    }
  }

  void toggleBotGate(String botId) {
    final idx = bots.indexWhere((b) => b.botId == botId);
    if (idx < 0 || bots[idx].ownerUserId != actorId) return;
    final next = !bots[idx].ownerApprovalRequired;
    bots[idx] = bots[idx].copyWith(ownerApprovalRequired: next);
    showToast(next ? '已开启：群友调用需你确认' : '已关闭：群友可直接调用该 Bot');
    if (liveSyncEnabled) {
      unawaited(_apiClient.updateBot(botId, ownerApprovalRequired: next));
    }
    notifyListeners();
  }

  void toggleBotEnabled(String botId) {
    final idx = bots.indexWhere((b) => b.botId == botId);
    if (idx < 0 || bots[idx].ownerUserId != actorId) return;
    final next = !bots[idx].enabled;
    bots[idx] = bots[idx].copyWith(enabled: next);
    if (!next) {
      for (final s in activeStreams.values.where((s) => s.botId == botId).toList()) {
        _expireOrRemoveStream(s.streamId);
      }
    }
    showToast(next ? '已启用「${bots[idx].name}」' : '已停用「${bots[idx].name}」');
    if (liveSyncEnabled) {
      unawaited(_apiClient.updateBot(botId, enabled: next));
    }
    notifyListeners();
  }

  bool deleteBot(String botId) {
    final idx = bots.indexWhere((b) => b.botId == botId);
    if (idx < 0 || bots[idx].ownerUserId != actorId) return false;
    if (confirmDeleteBotId != botId) {
      confirmDeleteBotId = botId;
      notifyListeners();
      return false;
    }
    final botName = bots[idx].name;
    confirmDeleteBotId = null;
    bots.removeAt(idx);
    offlineMissedByBot.remove(botId);

    for (final rid in rooms.keys.toList()) {
      final r = rooms[rid]!;
      if (r.type == RoomType.dmBot && r.botId == botId) {
        rooms.remove(rid);
        continue;
      }
      final nextApps = <String, AppSpec>{};
      for (final e in r.apps.entries) {
        nextApps[e.key] = e.value.copyWith(
          writerBots: e.value.writerBots.where((id) => id != botId).toList(),
        );
      }
      rooms[rid] = r.copyWith(
        botsInRoom: r.botsInRoom.where((rb) => rb.botId != botId).toList(),
        apps: nextApps,
      );
    }

    if (!rooms.containsKey(activeRoomId) && visibleRooms.isNotEmpty) {
      activeRoomId = visibleRooms.first.roomId;
      drawerMode = DrawerMode.none;
    }
    showToast('已永久删除「$botName」');
    if (liveSyncEnabled) {
      unawaited(_apiClient.deleteBot(botId));
    }
    notifyListeners();
    return true;
  }

  void openBotKeyModal(String botId) {
    activeKeyModalTarget = KeyModalTarget.bot(botId);
    revealKey = false;
    confirmRotateKey = false;
    notifyListeners();
  }

  void openDelegationKeyModal() {
    activeKeyModalTarget = const KeyModalTarget.delegation();
    revealKey = false;
    confirmRotateKey = false;
    notifyListeners();
  }

  void toggleRevealKey() {
    revealKey = !revealKey;
    notifyListeners();
  }

  String maskKey(String raw) {
    if (raw.length < 10) return '••••••••';
    return '${raw.substring(0, 9)}••••••••${raw.substring(raw.length - 4)}';
  }

  String? activeKeyRaw() {
    final t = activeKeyModalTarget;
    if (t == null) return null;
    if (!t.isDelegation) {
      return findBot(t.botId)?.botKey;
    }
    return currentDelegation.delegationKey;
  }

  Future<void> rotateActiveKey() async {
    if (!confirmRotateKey) {
      confirmRotateKey = true;
      notifyListeners();
      return;
    }
    final t = activeKeyModalTarget;
    if (t == null) return;

    if (liveSyncEnabled) {
      try {
        if (!t.isDelegation && t.botId != null) {
          final realKey = await _apiClient.rotateBotKey(t.botId!);
          final idx = bots.indexWhere((b) => b.botId == t.botId);
          if (idx >= 0 && realKey.isNotEmpty) {
            bots[idx] = bots[idx].copyWith(botKey: realKey);
          }
        } else {
          final realKey = await _apiClient.rotateDelegationKey();
          if (realKey.isNotEmpty) {
            delegations[actorId] =
                currentDelegation.copyWith(delegationKey: realKey);
          }
        }
        confirmRotateKey = false;
        revealKey = true;
        showToast('已重置密钥，旧密钥立即失效');
        notifyListeners();
      } catch (e) {
        showToast('重置密钥失败：$e', isWarn: true);
      }
      return;
    }

    final suffix =
        (DateTime.now().millisecondsSinceEpoch % 10000).toString().padLeft(4, '0');
    if (!t.isDelegation && t.botId != null) {
      final idx = bots.indexWhere((b) => b.botId == t.botId);
      if (idx >= 0) {
        bots[idx] = bots[idx].copyWith(
          botKey: 'demo-key-${t.botId}-$suffix',
        );
      }
    } else {
      final d = currentDelegation;
      delegations[actorId] = d.copyWith(
        delegationKey: 'demo-delegation-key-$actorId-$suffix',
      );
    }
    confirmRotateKey = false;
    revealKey = true;
    showToast('已重置密钥，旧密钥立即失效');
    notifyListeners();
  }

  String _delegationAgentWireId(String label) {
    final matched = bots.where((b) => b.name == label || b.botId == label).firstOrNull;
    if (matched != null) return matched.botId;
    return label.trim().isNotEmpty ? label.trim() : 'assistant-primary';
  }

  void setDelegationAgent(String label) {
    final d = currentDelegation.copyWith(agentLabel: label);
    delegations[actorId] = d;
    showToast('代回助手已切换为「$label」');
    if (liveSyncEnabled) {
      final effectiveScopes = d.scopes.isNotEmpty ? d.scopes : const ['read:messages'];
      unawaited(
        _apiClient.updateDelegation(
          enabled: d.enabled && d.scopes.isNotEmpty,
          agentId: _delegationAgentWireId(d.agentLabel),
          scopes: effectiveScopes,
          allowedRoomIds: d.allowedRoomIds,
        ),
      );
    }
    notifyListeners();
  }

  void toggleDelegationField(String field) {
    var d = currentDelegation;
    if (field != 'enabled' && !d.enabled) {
      showToast('请先打开「启用个人账号托管」总开关', isWarn: true);
      return;
    }
    if ((field == 'draftReply' || field == 'replyAllowlist') &&
        !(field == 'draftReply' ? d.draftReply : d.replyAllowlist) &&
        !d.readMessages) {
      showToast('请先开启「读取消息做摘要与提醒」', isWarn: true);
      return;
    }

    switch (field) {
      case 'enabled':
        d = d.copyWith(enabled: !d.enabled);
      case 'readMessages':
        final nextRead = !d.readMessages;
        d = d.copyWith(
          readMessages: nextRead,
          draftReply: nextRead ? d.draftReply : false,
          replyAllowlist: nextRead ? d.replyAllowlist : false,
        );
        if (!nextRead) {
          showToast('已关闭读取消息，已同步暂停草稿与自动代回');
        }
      case 'draftReply':
        d = d.copyWith(draftReply: !d.draftReply);
      case 'replyAllowlist':
        d = d.copyWith(replyAllowlist: !d.replyAllowlist);
    }
    delegations[actorId] = d;
    if (liveSyncEnabled) {
      final scopes = d.scopes;
      final wireScopes = scopes.isNotEmpty ? scopes : const ['read:messages'];
      final wireEnabled = d.enabled && scopes.isNotEmpty;
      unawaited(
        _apiClient.updateDelegation(
          enabled: wireEnabled,
          agentId: _delegationAgentWireId(d.agentLabel),
          scopes: wireScopes,
          allowedRoomIds: d.allowedRoomIds,
        ),
      );
    }
    notifyListeners();
  }

  void toggleAllowedRoom(String roomId) {
    final d = currentDelegation;
    if (!d.enabled || !d.replyAllowlist) return;
    final nextMap = Map<String, bool>.from(d.allowedRooms);
    nextMap[roomId] = !(nextMap[roomId] ?? false);
    final updated = d.copyWith(allowedRooms: nextMap);
    delegations[actorId] = updated;
    if (liveSyncEnabled) {
      final wireScopes =
          updated.scopes.isNotEmpty ? updated.scopes : const ['read:messages'];
      unawaited(
        _apiClient.updateDelegation(
          enabled: updated.enabled,
          agentId: _delegationAgentWireId(updated.agentLabel),
          scopes: wireScopes,
          allowedRoomIds: updated.allowedRoomIds,
        ),
      );
    }
    notifyListeners();
  }

  Future<void> createRoom(String rawName, {List<String>? memberIds}) async {
    final name = rawName.trim();
    if (name.isEmpty) {
      showToast('请先输入群名称', isWarn: true);
      return;
    }
    final resolvedMembers = <String>{
      actorId,
      ...(memberIds ??
          (liveSyncEnabled
              ? const <String>[]
              : const <String>['u_alice'])),
    }.toList();
    final id = 'room_${DateTime.now().millisecondsSinceEpoch % 10000}';
    rooms[id] = RoomState(
      roomId: id,
      type: RoomType.group,
      name: name,
      avatarText: name.substring(0, 1),
      avatarClass: 'blue',
      ownerId: actorId,
      adminIds: [actorId],
      members: resolvedMembers,
      timeLabel: '刚刚',
      lastActiveTs: DateTime.now().millisecondsSinceEpoch,
      lastSeq: 1,
      messages: [
        RoomMessage(
          seq: 1,
          actorId: 'system',
          name: '系统',
          kind: MessageKind.system,
          dayGroup: '今天',
          text: '${currentUser.shortName} 创建了群聊「$name」',
          timeLabel: '刚刚',
        ),
      ],
    );
    selectRoom(id);
    if (liveSyncEnabled) {
      try {
        await _apiClient.createRoom(
          name: name,
          roomId: id,
          memberIds: resolvedMembers,
        );
        await _syncSingleRoom(id);
      } catch (e) {
        showToast('建群失败：$e', isWarn: true);
      }
    }
  }

  // --- TE.1 Social, Friends & Blocklist ---

  Future<void> refreshFriends() async {
    if (!liveSyncEnabled) return;
    friendsLoading = true;
    notifyListeners();
    try {
      final snap = await _apiClient.getFriends();
      friendsList = snap.friends;
      incomingFriendRequests = snap.incomingRequests;
      outgoingFriendRequests = snap.outgoingRequests;
      blockedUsers = snap.blocked;
      contactAliases.clear();
      for (final f in snap.friends) {
        if (f.alias != null && f.alias!.trim().isNotEmpty) {
          contactAliases[f.userId] = f.alias!.trim();
        }
        _mergeFriendUserProfile(f);
      }
      blockedUserIds
        ..clear()
        ..addAll(snap.blocked.map((b) => b.userId))
        ..addAll(snap.friends.where((f) => f.blocked).map((f) => f.userId));
    } catch (_) {
      // Ignore if server doesn't expose friends endpoint yet.
    } finally {
      friendsLoading = false;
      notifyListeners();
    }
  }

  void _mergeFriendUserProfile(FriendEntry f) {
    final existing = users[f.userId];
    final name = f.displayName.isNotEmpty
        ? f.displayName
        : (f.username.isNotEmpty ? f.username : f.userId);
    users[f.userId] = UserProfile(
      id: f.userId,
      name: name,
      shortName: name,
      avatarText: f.avatarText.isNotEmpty
          ? f.avatarText
          : avatarInitialForName(name),
      avatarClass: existing?.avatarClass ?? avatarClassForActorId(f.userId),
      username: f.username.isNotEmpty ? f.username : existing?.username,
      avatarUrl: f.avatarUrl ?? existing?.avatarUrl,
      bio: f.bio ?? existing?.bio,
    );
  }

  Future<void> searchUsers(String rawQuery) async {
    final q = rawQuery.trim();
    if (q.isEmpty) {
      userSearchResults = <UserSearchEntry>[];
      searchingUsers = false;
      notifyListeners();
      return;
    }
    searchingUsers = true;
    notifyListeners();

    if (!liveSyncEnabled) {
      final qLower = q.toLowerCase();
      final friendMap = {for (final f in friendsList) f.userId: f};
      userSearchResults = users.values
          .where((u) => u.id != actorId)
          .where(
            (u) =>
                u.id.toLowerCase().contains(qLower) ||
                u.name.toLowerCase().contains(qLower) ||
                (u.username?.toLowerCase().contains(qLower) ?? false),
          )
          .map((u) {
            final friend = friendMap[u.id];
            final outReq = outgoingFriendRequests
                .where((r) => r.toUserId == u.id)
                .firstOrNull;
            final inReq = incomingFriendRequests
                .where((r) => r.fromUserId == u.id)
                .firstOrNull;
            return UserSearchEntry(
              userId: u.id,
              username: u.username ?? u.id,
              displayName: u.name,
              avatarText: u.avatarText,
              avatarUrl: u.avatarUrl,
              bio: u.bio,
              isFriend: friend != null,
              alias: contactAliases[u.id] ?? friend?.alias,
              blocked: blockedUserIds.contains(u.id),
              pendingRequestId: outReq?.requestId ?? inReq?.requestId,
              pendingDirection: outReq != null
                  ? 'outgoing'
                  : (inReq != null ? 'incoming' : null),
            );
          })
          .toList();
      searchingUsers = false;
      notifyListeners();
      return;
    }

    try {
      userSearchResults = await _apiClient.searchUsers(q);
    } catch (e) {
      showToast('搜索用户失败：$e', isWarn: true);
    } finally {
      searchingUsers = false;
      notifyListeners();
    }
  }

  Future<bool> sendFriendRequest(
    String targetUserId, {
    String message = '',
  }) async {
    final tid = targetUserId.trim();
    if (tid.isEmpty || tid == actorId) return false;
    if (!liveSyncEnabled) {
      final target = users[tid];
      if (!outgoingFriendRequests.any((r) => r.toUserId == tid)) {
        outgoingFriendRequests = [
          ...outgoingFriendRequests,
          FriendRequestEntry(
            requestId: 'req_${DateTime.now().millisecondsSinceEpoch % 10000}',
            fromUserId: actorId,
            toUserId: tid,
            toDisplayName: target?.name ?? tid,
            avatarText: target?.avatarText ?? '?',
            message: message,
          ),
        ];
      }
      showToast('已发送好友申请');
      notifyListeners();
      return true;
    }

    try {
      await _apiClient.sendFriendRequest(tid, message: message);
      showToast('已发送好友申请');
      await refreshFriends();
      return true;
    } catch (e) {
      showToast('发送好友申请失败：$e', isWarn: true);
      return false;
    }
  }

  Future<void> acceptFriendRequest(String requestId) async {
    if (!liveSyncEnabled) {
      final req = incomingFriendRequests
          .where((r) => r.requestId == requestId)
          .firstOrNull;
      if (req == null) return;
      incomingFriendRequests = incomingFriendRequests
          .where((r) => r.requestId != requestId)
          .toList();
      if (!friendsList.any((f) => f.userId == req.fromUserId)) {
        final name = req.fromDisplayName.isNotEmpty
            ? req.fromDisplayName
            : req.fromUserId;
        friendsList = [
          ...friendsList,
          FriendEntry(
            userId: req.fromUserId,
            username: req.fromUsername,
            displayName: name,
            avatarText: req.avatarText,
          ),
        ];
        users.putIfAbsent(
          req.fromUserId,
          () => UserProfile(
            id: req.fromUserId,
            name: name,
            shortName: name,
            avatarText: req.avatarText,
            avatarClass: 'violet',
            username: req.fromUsername,
          ),
        );
      }
      showToast('已同意好友申请');
      notifyListeners();
      return;
    }

    try {
      final res = await _apiClient.acceptFriendRequest(requestId);
      final roomMap = res['room'] as Map<String, dynamic>?;
      final rid = (roomMap?['room_id'] as String?) ?? '';
      if (rid.isNotEmpty) {
        await _syncSingleRoom(rid);
      }
      await refreshFriends();
      showToast('已同意好友申请');
    } catch (e) {
      showToast('同意好友申请失败：$e', isWarn: true);
    }
  }

  Future<void> rejectFriendRequest(String requestId) async {
    if (!liveSyncEnabled) {
      incomingFriendRequests = incomingFriendRequests
          .where((r) => r.requestId != requestId)
          .toList();
      showToast('已拒绝好友申请');
      notifyListeners();
      return;
    }
    try {
      await _apiClient.rejectFriendRequest(requestId);
      await refreshFriends();
      showToast('已拒绝好友申请');
    } catch (e) {
      showToast('拒绝好友申请失败：$e', isWarn: true);
    }
  }

  Future<bool> setFriendAlias(String userId, String rawAlias) async {
    final alias = rawAlias.trim();
    if (alias.isEmpty) {
      contactAliases.remove(userId);
    } else {
      contactAliases[userId] = alias;
    }
    friendsList = friendsList
        .map((f) => f.userId == userId ? f.copyWith(alias: alias) : f)
        .toList();
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast(alias.isEmpty ? '已清除备注名' : '已更新备注名为「$alias」');
      return true;
    }

    try {
      await _apiClient.updateFriend(userId, alias: alias);
      await refreshFriends();
      showToast(alias.isEmpty ? '已清除备注名' : '已更新备注名为「$alias」');
      return true;
    } catch (e) {
      showToast('更新备注失败：$e', isWarn: true);
      await refreshFriends();
      return false;
    }
  }

  Future<bool> setUserBlocked(String userId, bool blocked) async {
    if (blocked) {
      blockedUserIds.add(userId);
      final friend =
          friendsList.where((f) => f.userId == userId).firstOrNull;
      if (friend != null && !blockedUsers.any((b) => b.userId == userId)) {
        blockedUsers = [...blockedUsers, friend.copyWith(blocked: true)];
      } else if (friend == null &&
          !blockedUsers.any((b) => b.userId == userId)) {
        final u = users[userId];
        blockedUsers = [
          ...blockedUsers,
          FriendEntry(
            userId: userId,
            username: u?.username ?? userId,
            displayName: u?.name ?? userId,
            avatarText: u?.avatarText ?? '?',
            blocked: true,
          ),
        ];
      }
      friendsList = friendsList
          .map((f) => f.userId == userId ? f.copyWith(blocked: true) : f)
          .toList();
    } else {
      blockedUserIds.remove(userId);
      blockedUsers = blockedUsers.where((b) => b.userId != userId).toList();
      friendsList = friendsList
          .map((f) => f.userId == userId ? f.copyWith(blocked: false) : f)
          .toList();
    }
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast(blocked ? '已拉黑该用户' : '已取消拉黑');
      return true;
    }

    try {
      await _apiClient.updateFriend(userId, blocked: blocked);
      await refreshFriends();
      showToast(blocked ? '已拉黑该用户' : '已取消拉黑');
      return true;
    } catch (e) {
      showToast('操作失败：$e', isWarn: true);
      await refreshFriends();
      return false;
    }
  }

  Future<bool> removeFriend(String userId) async {
    friendsList = friendsList.where((f) => f.userId != userId).toList();
    contactAliases.remove(userId);
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast('已删除好友');
      return true;
    }

    try {
      await _apiClient.removeFriend(userId);
      await refreshFriends();
      showToast('已删除好友');
      return true;
    } catch (e) {
      showToast('删除好友失败：$e', isWarn: true);
      await refreshFriends();
      return false;
    }
  }

  // --- TE.2 Group Lifecycle Governance ---

  void _applyRoomMap(String roomId, Map<String, dynamic> roomMap) {
    final existing = rooms[roomId];
    if (existing == null) return;
    final rawMembers = roomMap['members'] as List<dynamic>?;
    final nextMembers = <String>[];
    final nextAdmins = <String>[];
    if (rawMembers != null) {
      for (final m in rawMembers) {
        if (m is Map<String, dynamic>) {
          final id = (m['id'] as String?) ?? (m['user_id'] as String?) ?? '';
          final kind = (m['kind'] as String?) ?? 'human';
          if (id.isNotEmpty && kind != 'bot') {
            nextMembers.add(id);
            final role = (m['role'] as String?) ?? '';
            if ((m['is_admin'] as bool?) == true ||
                role == 'admin' ||
                role == 'owner') {
              nextAdmins.add(id);
            }
          }
        }
      }
    }
    final nextName = (roomMap['name'] as String?) ?? '';
    final nextAvatarText = (roomMap['avatar_text'] as String?) ?? '';
    final nextOwner = (roomMap['owner_id'] as String?) ?? '';
    final nextAnnouncement = roomMap['announcement'] as String?;
    final nextInviteCode = roomMap['invite_code'] as String?;
    final nextDissolved = roomMap['dissolved'] as bool?;
    rooms[roomId] = existing.copyWith(
      name: nextName.isNotEmpty ? nextName : existing.name,
      avatarText: nextAvatarText.isNotEmpty ? nextAvatarText : existing.avatarText,
      avatarUrl: (roomMap['avatar_url'] as String?) ?? existing.avatarUrl,
      ownerId: nextOwner.isNotEmpty ? nextOwner : existing.ownerId,
      adminIds: nextAdmins.isNotEmpty ? nextAdmins : existing.adminIds,
      members: nextMembers.isNotEmpty ? nextMembers : existing.members,
      announcement: nextAnnouncement ?? existing.announcement,
      inviteCode: nextInviteCode ?? existing.inviteCode,
      dissolved: nextDissolved ?? existing.dissolved,
    );
  }

  Future<bool> updateRoomProfile(
    String roomId, {
    String? name,
    String? subtitle,
    String? avatarText,
    String? avatarUrl,
    String? announcement,
  }) async {
    final r = rooms[roomId];
    if (r == null || !r.isAdmin(actorId)) {
      showToast('仅群主或管理员可修改群资料', isWarn: true);
      return false;
    }
    if (r.dissolved) {
      showToast('群聊已解散，无法修改', isWarn: true);
      return false;
    }
    final nextName = (name != null && name.trim().isNotEmpty)
        ? name.trim()
        : r.name;
    final nextAvatarText = (avatarText != null && avatarText.trim().isNotEmpty)
        ? avatarText.trim()
        : (name != null && name.trim().isNotEmpty
            ? name.trim().substring(0, 1)
            : r.avatarText);
    rooms[roomId] = r.copyWith(
      name: nextName,
      avatarText: nextAvatarText,
      avatarUrl: avatarUrl?.trim(),
      announcement: announcement ?? r.announcement,
    );
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast('群资料已更新');
      return true;
    }

    try {
      final res = await _apiClient.updateRoomProfile(
        roomId,
        name: name?.trim(),
        subtitle: subtitle?.trim(),
        avatarText: avatarText?.trim(),
        avatarUrl: avatarUrl?.trim(),
        announcement: announcement,
      );
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      } else {
        await _syncSingleRoom(roomId);
      }
      showToast('群资料已更新');
      notifyListeners();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      notifyListeners();
      showToast('更新群资料失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> inviteMembersToRoom(
    String roomId,
    List<String> userIds,
  ) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved || userIds.isEmpty) return false;
    final toAdd = userIds.where((id) => !r.members.contains(id)).toList();
    if (toAdd.isEmpty) return true;

    rooms[roomId] = r.copyWith(members: [...r.members, ...toAdd]);
    final names = toAdd.map(userDisplayName).join('、');
    _appendSystemNotice(roomId, '${currentUser.shortName} 邀请了 $names 加入群聊');
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast('已拉入 ${toAdd.length} 位成员');
      return true;
    }

    try {
      final res = await _apiClient.addRoomMembers(roomId, toAdd);
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      await _syncSingleRoom(roomId);
      showToast('已拉入 ${toAdd.length} 位成员');
      notifyListeners();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      notifyListeners();
      showToast('拉人入群失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> kickMemberFromRoom(String roomId, String memberId) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved) return false;
    if (memberId == r.ownerId) {
      showToast('不能移出群主', isWarn: true);
      return false;
    }
    if (!r.isAdmin(actorId) ||
        (!r.isOwner(actorId) && r.adminIds.contains(memberId))) {
      showToast('权限不足，无法移出该成员', isWarn: true);
      return false;
    }

    final memberName = userDisplayName(memberId);
    rooms[roomId] = r.copyWith(
      members: r.members.where((id) => id != memberId).toList(),
      adminIds: r.adminIds.where((id) => id != memberId).toList(),
    );
    _appendSystemNotice(roomId, '$memberName 已被移出群聊');
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast('已将 $memberName 移出群聊');
      return true;
    }

    try {
      final res = await _apiClient.removeRoomMember(roomId, memberId);
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      showToast('已将 $memberName 移出群聊');
      notifyListeners();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      notifyListeners();
      showToast('移出成员失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> setMemberAdminRole(
    String roomId,
    String memberId,
    bool makeAdmin,
  ) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved) return false;
    if (!r.isOwner(actorId)) {
      showToast('仅群主可设置管理员', isWarn: true);
      return false;
    }
    if (memberId == r.ownerId) return false;

    final nextAdmins = List<String>.from(r.adminIds);
    if (makeAdmin) {
      if (!nextAdmins.contains(memberId)) nextAdmins.add(memberId);
    } else {
      nextAdmins.remove(memberId);
    }
    rooms[roomId] = r.copyWith(adminIds: nextAdmins);
    final memberName = userDisplayName(memberId);
    _appendSystemNotice(
      roomId,
      makeAdmin ? '$memberName 已被设为群管理员' : '已取消 $memberName 的群管理员权限',
    );
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast(makeAdmin ? '已设为管理员' : '已取消管理员');
      return true;
    }

    try {
      final res = await _apiClient.updateRoomMemberRole(
        roomId,
        memberId,
        makeAdmin ? 'admin' : 'member',
      );
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      showToast(makeAdmin ? '已设为管理员' : '已取消管理员');
      notifyListeners();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      notifyListeners();
      showToast('设置管理员失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> transferRoomOwnership(
    String roomId,
    String targetUserId,
  ) async {
    final r = rooms[roomId];
    if (r == null || r.dissolved) return false;
    if (!r.isOwner(actorId)) {
      showToast('仅群主可转让群主身份', isWarn: true);
      return false;
    }
    if (targetUserId == r.ownerId || !r.members.contains(targetUserId)) {
      return false;
    }
    final nextAdmins = <String>{...r.adminIds, targetUserId}.toList();
    rooms[roomId] = r.copyWith(ownerId: targetUserId, adminIds: nextAdmins);
    final targetName = userDisplayName(targetUserId);
    _appendSystemNotice(roomId, '群主已将群转让给 $targetName');
    notifyListeners();

    if (!liveSyncEnabled) {
      showToast('已将群主转让给 $targetName');
      return true;
    }

    try {
      final res = await _apiClient.transferRoomOwner(roomId, targetUserId);
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      showToast('已将群主转让给 $targetName');
      notifyListeners();
      return true;
    } catch (e) {
      rooms[roomId] = r;
      notifyListeners();
      showToast('转让群主失败：$e', isWarn: true);
      return false;
    }
  }

  Future<String?> generateRoomInviteCode(String roomId) async {
    final r = rooms[roomId];
    if (r == null || !r.isAdmin(actorId) || r.dissolved) {
      showToast('仅群主或管理员可生成邀请码', isWarn: true);
      return null;
    }
    if (!liveSyncEnabled) {
      final code =
          'GRP${(roomId.hashCode.abs() + DateTime.now().millisecondsSinceEpoch % 1000).toRadixString(36).toUpperCase()}';
      rooms[roomId] = r.copyWith(inviteCode: code);
      showToast('已生成群邀请码：$code');
      notifyListeners();
      return code;
    }

    try {
      final res = await _apiClient.generateRoomInviteCode(roomId);
      final code = (res['invite_code'] as String?) ??
          ((res['room'] as Map<String, dynamic>?)?['invite_code'] as String?) ??
          '';
      final roomMap = res['room'] as Map<String, dynamic>?;
      if (roomMap != null) {
        _applyRoomMap(roomId, roomMap);
      }
      if (code.isNotEmpty && rooms[roomId] != null) {
        rooms[roomId] = rooms[roomId]!.copyWith(inviteCode: code);
      }
      showToast('已生成群邀请码：$code');
      notifyListeners();
      return code;
    } catch (e) {
      showToast('生成邀请码失败：$e', isWarn: true);
      return null;
    }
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

  /// Builds a shareable Web link containing `?join=<inviteCode>`.
  String buildRoomInviteLink(String inviteCode) {
    final code = inviteCode.trim();
    if (code.isEmpty) return '';
    if (kIsWeb &&
        (Uri.base.scheme == 'http' || Uri.base.scheme == 'https') &&
        Uri.base.host.isNotEmpty) {
      return Uri(
        scheme: Uri.base.scheme,
        host: Uri.base.host,
        port: Uri.base.hasPort ? Uri.base.port : null,
        path: '/',
        queryParameters: <String, String>{'join': code},
      ).toString();
    }
    final apiUri = Uri.tryParse(_apiClient.baseUrl);
    if (apiUri != null &&
        (apiUri.scheme == 'http' || apiUri.scheme == 'https') &&
        apiUri.host.isNotEmpty) {
      return Uri(
        scheme: apiUri.scheme,
        host: apiUri.host,
        port: apiUri.hasPort ? apiUri.port : null,
        path: '/',
        queryParameters: <String, String>{'join': code},
      ).toString();
    }
    return code;
  }

  Future<bool> joinRoomByInviteCode(String rawCode) async {
    final code = extractInviteCode(rawCode);
    if (code.isEmpty) {
      showToast('请输入群邀请码或邀请链接', isWarn: true);
      return false;
    }
    if (!liveSyncEnabled) {
      final match = rooms.values
          .where((r) => r.inviteCode.toUpperCase() == code.toUpperCase())
          .firstOrNull;
      if (match != null) {
        if (!match.members.contains(actorId)) {
          rooms[match.roomId] = match.copyWith(
            members: [...match.members, actorId],
          );
          _appendSystemNotice(
            match.roomId,
            '${currentUser.shortName} 通过邀请码加入了群聊',
          );
        }
        selectRoom(match.roomId);
        mobileInChat = true;
        showToast('已加入群聊「${match.name}」');
        return true;
      }
      showToast('未找到匹配的群邀请码', isWarn: true);
      return false;
    }

    try {
      final res = await _apiClient.joinRoomByCode(code);
      final roomMap = (res['room'] as Map<String, dynamic>?) ?? res;
      final rid = (roomMap['room_id'] as String?) ?? '';
      if (rid.isNotEmpty) {
        await _syncSingleRoom(rid);
        selectRoom(rid);
        mobileInChat = true;
        showToast('已加入群聊');
        return true;
      }
      return false;
    } catch (e) {
      showToast('加群失败：$e', isWarn: true);
      return false;
    }
  }

  Future<bool> leaveRoom(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return false;
    if (r.isOwner(actorId) && !r.dissolved) {
      showToast('群主需先转让群主或解散群聊后才能退出', isWarn: true);
      return false;
    }

    if (liveSyncEnabled) {
      try {
        await _apiClient.leaveRoom(roomId);
      } catch (e) {
        showToast('退出群聊失败：$e', isWarn: true);
        return false;
      }
    }

    rooms.remove(roomId);
    drawerMode = DrawerMode.none;
    if (activeRoomId == roomId) {
      activeRoomId = visibleRooms.isNotEmpty ? visibleRooms.first.roomId : '';
    }
    showToast('已退出群聊「${r.name}」');
    notifyListeners();
    return true;
  }

  Future<bool> dissolveRoom(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return false;
    if (!r.isOwner(actorId)) {
      showToast('仅群主可解散群聊', isWarn: true);
      return false;
    }
    if (r.dissolved) return true;

    if (liveSyncEnabled) {
      try {
        final res = await _apiClient.dissolveRoom(roomId);
        final roomMap = res['room'] as Map<String, dynamic>?;
        if (roomMap != null) {
          _applyRoomMap(roomId, roomMap);
        }
      } catch (e) {
        showToast('解散群聊失败：$e', isWarn: true);
        return false;
      }
    }

    rooms[roomId] = (rooms[roomId] ?? r).copyWith(dissolved: true);
    _appendSystemNotice(roomId, '群主已解散该群聊，历史消息仍可只读查看');
    showToast('群聊「${r.name}」已解散');
    notifyListeners();
    return true;
  }

  // --- TE.3 Pin/Mute Preferences, Typing Indicator & Notifications ---

  Future<void> refreshRoomPreferences() async {
    if (!liveSyncEnabled) return;
    try {
      final prefs = await _apiClient.getRoomPreferences();
      roomPreferences
        ..clear()
        ..addAll(prefs);
      for (final entry in prefs.entries) {
        final r = rooms[entry.key];
        if (r != null) {
          rooms[entry.key] = r.copyWith(
            pinned: entry.value.pinned,
            muted: entry.value.muted,
          );
        }
      }
      notifyListeners();
    } catch (_) {
      // Ignore if server doesn't expose preferences endpoint yet.
    }
  }

  Future<void> toggleRoomPinned(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return;
    final nextPinned = !r.pinned;
    rooms[roomId] = r.copyWith(pinned: nextPinned);
    roomPreferences[roomId] =
        (roomPreferences[roomId] ?? const RoomPreference())
            .copyWith(pinned: nextPinned);
    notifyListeners();
    showToast(nextPinned ? '已置顶会话' : '已取消置顶');

    if (liveSyncEnabled) {
      try {
        await _apiClient.updateRoomPreferences(roomId, pinned: nextPinned);
      } catch (e) {
        showToast('同步置顶设置失败：$e', isWarn: true);
      }
    }
  }

  Future<void> toggleRoomMuted(String roomId) async {
    final r = rooms[roomId];
    if (r == null) return;
    final nextMuted = !r.muted;
    rooms[roomId] = r.copyWith(muted: nextMuted);
    roomPreferences[roomId] =
        (roomPreferences[roomId] ?? const RoomPreference())
            .copyWith(muted: nextMuted);
    notifyListeners();
    showToast(nextMuted ? '已开启消息免打扰' : '已关闭消息免打扰');

    if (liveSyncEnabled) {
      try {
        await _apiClient.updateRoomPreferences(roomId, muted: nextMuted);
      } catch (e) {
        showToast('同步免打扰设置失败：$e', isWarn: true);
      }
    }
  }

  Future<void> toggleDesktopNotifications() async {
    final next = !desktopNotificationsEnabled;
    if (next && isDesktopNotifySupported) {
      final perm = await requestNotificationPermission();
      if (perm == 'denied') {
        desktopNotificationsEnabled = false;
        showToast('浏览器已拒绝桌面通知权限，请在地址栏权限设置中允许', isWarn: true);
        notifyListeners();
        return;
      }
    }
    desktopNotificationsEnabled = next;
    showToast(next ? '已开启桌面通知' : '已关闭桌面通知');
    notifyListeners();
  }

  void toggleSoundChime() {
    soundChimeEnabled = !soundChimeEnabled;
    showToast(soundChimeEnabled ? '已开启新消息提示音' : '已关闭新消息提示音');
    notifyListeners();
  }

  List<TypingIndicator> typingIndicatorsForRoom(String roomId) {
    final map = typingByRoom[roomId];
    if (map == null || map.isEmpty) return const <TypingIndicator>[];
    final now = DateTime.now().millisecondsSinceEpoch;
    return map.values.where((t) => t.expiresAtMs > now).toList();
  }

  void notifyComposerTyping(String roomId, String text) {
    if (!liveSyncEnabled || !isAuthenticated) return;
    final r = rooms[roomId];
    if (r == null || r.dissolved) return;

    if (text.trim().isEmpty) {
      clearComposerTyping(roomId);
      return;
    }

    final now = DateTime.now();
    if (_wasTypingSent &&
        _lastTypingRoomId == roomId &&
        _lastTypingSentAt != null &&
        now.difference(_lastTypingSentAt!) < const Duration(seconds: 2)) {
      return;
    }
    _lastTypingSentAt = now;
    _lastTypingRoomId = roomId;
    _wasTypingSent = true;
    _wsClient?.sendTyping(
      roomId: roomId,
      actorId: actorId,
      isTyping: true,
      displayName: currentUser.shortName,
    );
  }

  void clearComposerTyping(String roomId) {
    if (!_wasTypingSent) return;
    final targetRoom = _lastTypingRoomId ?? roomId;
    _wasTypingSent = false;
    _lastTypingSentAt = null;
    _lastTypingRoomId = null;
    if (!liveSyncEnabled) return;
    _wsClient?.sendTyping(
      roomId: targetRoom,
      actorId: actorId,
      isTyping: false,
      displayName: currentUser.shortName,
    );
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
    unawaited(_wsClient?.dispose());
    super.dispose();
  }
}
