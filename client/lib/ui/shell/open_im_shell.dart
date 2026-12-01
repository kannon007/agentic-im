import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import '../apps/room_apps_drawer.dart';
import '../assistant/assistant_center.dart';
import '../auth/auth_screen.dart';
import '../chat/chat_stage.dart';
import '../settings/room_and_bot_drawers.dart';
import '../widgets/avatar_badge.dart';
import '../widgets/new_chat_dialog.dart';
import '../widgets/proto_modal.dart';

/// Responsive 2-tab Pure IM shell matching `prototypes/open-im-prototype.html`:
/// - Desktop (`width >= 900`): `60px` icon rail (`消息`/`助手与托管` + bottom account popover),
///   `280px` room sidebar, main chat canvas (`85%+` focus), and slide-over `380px` right drawer.
/// - Mobile (`width < 900`): full-screen room list or chat stream, bottom 2-tab bar that
///   auto-hides inside an open conversation, and `74%` height bottom-sheet drawer.
class OpenImShell extends StatefulWidget {
  const OpenImShell({super.key, required this.store});

  final AppStore store;

  @override
  State<OpenImShell> createState() => _OpenImShellState();
}

class _OpenImShellState extends State<OpenImShell> {
  bool _accountMenuOpen = false;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: widget.store,
      builder: (context, _) {
        final store = widget.store;
        if (store.liveSyncEnabled && !store.isAuthenticated) {
          return AuthScreen(store: store);
        }
        return LayoutBuilder(
          builder: (context, constraints) {
            final width = constraints.maxWidth;
            final isDesktop = width >= AppBreakpoints.desktop;
            final compactHeaderPills =
                width < AppBreakpoints.compactHeaderPills;
            final activeRoom = store.activeRoom;
            final hasOpenDrawer =
                store.drawerMode != DrawerMode.none && activeRoom != null;

            return Scaffold(
              backgroundColor: AppColors.bgApp,
              body: SafeArea(
                child: Stack(
                  children: [
                    if (isDesktop)
                      Row(
                        children: [
                          _DesktopIconRail(
                            store: store,
                            accountMenuOpen: _accountMenuOpen,
                            onToggleAccountMenu: () {
                              setState(() => _accountMenuOpen = !_accountMenuOpen);
                            },
                            onCloseAccountMenu: () {
                              setState(() => _accountMenuOpen = false);
                            },
                          ),
                          if (store.railTab == RailTab.chats) ...[
                            _RoomSidebar(store: store, isMobile: false),
                            Expanded(
                              child: ChatStage(
                                store: store,
                                isMobile: false,
                                compactHeaderPills: compactHeaderPills,
                              ),
                            ),
                          ] else
                            Expanded(
                              child: AssistantCenterView(
                                store: store,
                                isMobile: false,
                              ),
                            ),
                        ],
                      )
                    else
                      Column(
                        children: [
                          Expanded(
                            child: store.railTab == RailTab.assistant
                                ? AssistantCenterView(
                                    store: store,
                                    isMobile: true,
                                  )
                                : (store.mobileInChat
                                    ? ChatStage(
                                        store: store,
                                        isMobile: true,
                                        compactHeaderPills: true,
                                      )
                                    : _RoomSidebar(
                                        store: store,
                                        isMobile: true,
                                      )),
                          ),
                          if (!(store.railTab == RailTab.chats &&
                              store.mobileInChat))
                            _MobileBottomNav(store: store),
                        ],
                      ),

                    if (_accountMenuOpen && isDesktop)
                      Positioned.fill(
                        child: GestureDetector(
                          behavior: HitTestBehavior.translucent,
                          onTap: () => setState(() => _accountMenuOpen = false),
                          child: const SizedBox.expand(),
                        ),
                      ),
                    if (_accountMenuOpen && isDesktop)
                      Positioned(
                        left: 68,
                        bottom: 16,
                        child: _AccountPopover(
                          store: store,
                          onEditProfileTap: () {
                            setState(() => _accountMenuOpen = false);
                            unawaited(showEditProfileDialog(context, store));
                          },
                          onChangePasswordTap: () {
                            setState(() => _accountMenuOpen = false);
                            unawaited(showChangePasswordDialog(context, store));
                          },
                          onManageTap: () {
                            setState(() => _accountMenuOpen = false);
                            store.switchRailTab(RailTab.assistant);
                          },
                          onLogoutTap: () {
                            setState(() => _accountMenuOpen = false);
                            unawaited(store.logoutAccount());
                          },
                        ),
                      ),

                    // Drawer Backdrop & Sliding Drawer
                    if (hasOpenDrawer)
                      Positioned.fill(
                        left: isDesktop ? 340 : 0,
                        child: GestureDetector(
                          onTap: store.closeDrawer,
                          child: Container(
                            color: const Color(0x2E0F172A),
                          ),
                        ),
                      ),
                    if (hasOpenDrawer && isDesktop)
                      Positioned(
                        top: 0,
                        bottom: 0,
                        right: 0,
                        width: 380,
                        child: Material(
                          color: AppColors.bgApp,
                          elevation: 10,
                          child: Container(
                            decoration: const BoxDecoration(
                              border: Border(
                                left: BorderSide(
                                  color: AppColors.borderHairline,
                                ),
                              ),
                            ),
                            child: _buildDrawerContent(store, activeRoom),
                          ),
                        ),
                      ),
                    if (hasOpenDrawer && !isDesktop)
                      Positioned(
                        left: 0,
                        right: 0,
                        bottom: 0,
                        height: constraints.maxHeight * 0.74,
                        child: Material(
                          color: AppColors.bgApp,
                          elevation: 12,
                          borderRadius: const BorderRadius.vertical(
                            top: Radius.circular(22),
                          ),
                          clipBehavior: Clip.antiAlias,
                          child: Container(
                            decoration: const BoxDecoration(
                              border: Border(
                                top: BorderSide(
                                  color: AppColors.borderHairline,
                                ),
                              ),
                            ),
                            child: Column(
                              children: [
                                Container(
                                  padding: const EdgeInsets.only(top: 8, bottom: 2),
                                  alignment: Alignment.center,
                                  child: Container(
                                    width: 36,
                                    height: 4,
                                    decoration: BoxDecoration(
                                      color: const Color(0xFFD1D5DB),
                                      borderRadius: BorderRadius.circular(2),
                                    ),
                                  ),
                                ),
                                Expanded(
                                  child: _buildDrawerContent(store, activeRoom),
                                ),
                              ],
                            ),
                          ),
                        ),
                      ),

                    if (store.pendingQuickCredentials != null)
                      _QuickCredentialsModalOverlay(
                        store: store,
                        credentials: store.pendingQuickCredentials!,
                      ),

                    // Non-blocking floating toast banner
                    if (store.toast != null)
                      Positioned(
                        bottom: isDesktop ? 82 : 74,
                        right: isDesktop ? 24 : 16,
                        left: isDesktop ? null : 16,
                        child: IgnorePointer(
                          child: Align(
                          alignment: isDesktop
                              ? Alignment.centerRight
                              : Alignment.center,
                          child: Container(
                            constraints: const BoxConstraints(maxWidth: 420),
                            padding: const EdgeInsets.symmetric(
                              horizontal: 14,
                              vertical: 8,
                            ),
                            decoration: BoxDecoration(
                              color: store.toast!.isWarn
                                  ? AppColors.dangerTint
                                  : AppColors.textPrimary,
                              borderRadius: BorderRadius.circular(14),
                              border: store.toast!.isWarn
                                  ? Border.all(color: AppColors.dangerBorder)
                                  : null,
                              boxShadow: const [
                                BoxShadow(
                                  color: Color(0x1F0F172A),
                                  blurRadius: 24,
                                  offset: Offset(0, 8),
                                ),
                              ],
                            ),
                            child: Text(
                              store.toast!.text,
                              textAlign:
                                  isDesktop ? TextAlign.left : TextAlign.center,
                              style: TextStyle(
                                fontSize: 12,
                                fontWeight: FontWeight.w600,
                                color: store.toast!.isWarn
                                    ? AppColors.dangerAccent
                                    : Colors.white,
                                height: 1.45,
                              ),
                            ),
                          ),
                        ),
                        ),
                      ),
                  ],
                ),
              ),
            );
          },
        );
      },
    );
  }

  Widget _buildDrawerContent(AppStore store, RoomState room) {
    switch (store.drawerMode) {
      case DrawerMode.app:
        return RoomAppsDrawer(store: store, room: room);
      case DrawerMode.groupSettings:
        return GroupSettingsDrawer(store: store, room: room);
      case DrawerMode.botProfile:
        return BotProfileDrawer(store: store, room: room);
      case DrawerMode.none:
        return const SizedBox.shrink();
    }
  }
}

class _QuickCredentialsModalOverlay extends StatelessWidget {
  const _QuickCredentialsModalOverlay({
    required this.store,
    required this.credentials,
  });

  final AppStore store;
  final QuickRegisteredCredentials credentials;

  @override
  Widget build(BuildContext context) {
    final copyBundle =
        '用户名：${credentials.username}\n密码：${credentials.passcode}';
    return Positioned.fill(
      child: ColoredBox(
        color: const Color(0x470F172A),
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.all(20),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 400),
              child: Container(
                padding: const EdgeInsets.all(18),
                decoration: BoxDecoration(
                  color: AppColors.bgApp,
                  borderRadius: BorderRadius.circular(16),
                  border: Border.all(color: AppColors.borderHairline),
                  boxShadow: const [
                    BoxShadow(
                      color: Color(0x1F0F172A),
                      blurRadius: 28,
                      offset: Offset(0, 12),
                    ),
                  ],
                ),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    ProtoModalHeader(
                      title: '一键注册成功 · 已绑定当前浏览器',
                      subtitle: '登录凭证已保存在当前浏览器，下次打开将自动恢复登录；也可复制保存用于其他设备登录或随时改密。',
                      onClose: store.dismissQuickCredentials,
                    ),
                    const SizedBox(height: 14),
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: const Color(0xFFF8FAFC),
                        borderRadius: BorderRadius.circular(10),
                        border: Border.all(color: AppColors.borderHairline),
                      ),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          const Text(
                            '用户名',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: AppColors.textSecondary,
                            ),
                          ),
                          const SizedBox(height: 2),
                          SelectableText(
                            credentials.username,
                            style: const TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w700,
                              fontFamily: 'monospace',
                              color: AppColors.textPrimary,
                            ),
                          ),
                          const SizedBox(height: 10),
                          const Text(
                            '初始密码',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: AppColors.textSecondary,
                            ),
                          ),
                          const SizedBox(height: 2),
                          SelectableText(
                            credentials.passcode,
                            style: const TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w700,
                              fontFamily: 'monospace',
                              color: AppColors.textPrimary,
                            ),
                          ),
                        ],
                      ),
                    ),
                    const SizedBox(height: 16),
                    Row(
                      mainAxisAlignment: MainAxisAlignment.end,
                      children: [
                        OutlinedButton(
                          onPressed: () => unawaited(
                            store.copyWithToast(copyBundle, '已复制用户名与密码'),
                          ),
                          child: const Text('复制账号密码'),
                        ),
                        const SizedBox(width: 8),
                        ElevatedButton(
                          onPressed: store.dismissQuickCredentials,
                          child: const Text('开始使用'),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _DesktopIconRail extends StatelessWidget {
  const _DesktopIconRail({
    required this.store,
    required this.accountMenuOpen,
    required this.onToggleAccountMenu,
    required this.onCloseAccountMenu,
  });

  final AppStore store;
  final bool accountMenuOpen;
  final VoidCallback onToggleAccountMenu;
  final VoidCallback onCloseAccountMenu;

  @override
  Widget build(BuildContext context) {
    final user = store.currentUser;
    return Container(
      width: 60,
      decoration: const BoxDecoration(
        color: AppColors.bgRail,
        border: Border(
          right: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      padding: const EdgeInsets.only(top: 14, bottom: 16),
      child: Column(
        children: [
          Container(
            width: 36,
            height: 36,
            margin: const EdgeInsets.only(bottom: 14),
            decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(11),
              gradient: const LinearGradient(
                begin: Alignment.topLeft,
                end: Alignment.bottomRight,
                colors: [AppColors.bubbleSelf, AppColors.agentAccent],
              ),
              boxShadow: const [
                BoxShadow(
                  color: Color(0x332563EB),
                  blurRadius: 10,
                  offset: Offset(0, 3),
                ),
              ],
            ),
            alignment: Alignment.center,
            child: const Text(
              'IM',
              style: TextStyle(
                color: Colors.white,
                fontWeight: FontWeight.w800,
                fontSize: 13,
              ),
            ),
          ),
          _RailTabButton(
            icon: LinearIconKind.chat,
            tooltip: '消息',
            active: store.railTab == RailTab.chats,
            onTap: () {
              onCloseAccountMenu();
              store.switchRailTab(RailTab.chats);
            },
          ),
          const SizedBox(height: 8),
          _RailTabButton(
            icon: LinearIconKind.assistant,
            tooltip: '助手与托管',
            active: store.railTab == RailTab.assistant,
            showDot: true,
            onTap: () {
              onCloseAccountMenu();
              store.switchRailTab(RailTab.assistant);
            },
          ),
          const Spacer(),
          Tooltip(
            message: '当前账号',
            child: Semantics(
              button: true,
              label: '当前账号资料',
              child: Material(
                type: MaterialType.transparency,
                child: InkWell(
                  onTap: onToggleAccountMenu,
                  customBorder: const CircleBorder(),
                  child: Container(
                    padding: const EdgeInsets.all(4),
                    decoration: BoxDecoration(
                      shape: BoxShape.circle,
                      border: Border.all(color: Colors.white, width: 2),
                    ),
                    child: AvatarBadge(
                      text: user.avatarText,
                      avatarClass: user.avatarClass,
                      avatarUrl: user.avatarUrl,
                      size: 34,
                      showOnlineDot: true,
                      online: true,
                    ),
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _RailTabButton extends StatelessWidget {
  const _RailTabButton({
    required this.icon,
    required this.tooltip,
    required this.active,
    required this.onTap,
    this.showDot = false,
  });

  final LinearIconKind icon;
  final String tooltip;
  final bool active;
  final VoidCallback onTap;
  final bool showDot;

  @override
  Widget build(BuildContext context) {
    return Tooltip(
      message: tooltip,
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(11),
        child: Stack(
          clipBehavior: Clip.none,
          children: [
            Container(
              width: 40,
              height: 40,
              decoration: BoxDecoration(
                color: active ? AppColors.bgApp : Colors.transparent,
                borderRadius: BorderRadius.circular(11),
                boxShadow: active
                    ? const [
                        BoxShadow(
                          color: Color(0x0F0F172A),
                          blurRadius: 2,
                          offset: Offset(0, 1),
                        ),
                      ]
                    : null,
              ),
              alignment: Alignment.center,
              child: LinearIcon(
                icon,
                size: 20,
                color:
                    active ? AppColors.bubbleSelf : AppColors.textSecondary,
              ),
            ),
            if (showDot)
              Positioned(
                top: 7,
                right: 7,
                child: Container(
                  width: 7,
                  height: 7,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    color: AppColors.agentAccent,
                    border: Border.all(color: AppColors.bgRail, width: 1.5),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class _AccountPopover extends StatelessWidget {
  const _AccountPopover({
    required this.store,
    required this.onEditProfileTap,
    required this.onChangePasswordTap,
    required this.onManageTap,
    required this.onLogoutTap,
  });

  final AppStore store;
  final VoidCallback onEditProfileTap;
  final VoidCallback onChangePasswordTap;
  final VoidCallback onManageTap;
  final VoidCallback onLogoutTap;

  @override
  Widget build(BuildContext context) {
    return Material(
      elevation: 10,
      borderRadius: BorderRadius.circular(14),
      color: AppColors.bgApp,
      child: Container(
        width: 248,
        padding: const EdgeInsets.all(10),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: AppColors.borderHairline),
        ),
        child: _AccountMenuContent(
          store: store,
          onEditProfileTap: onEditProfileTap,
          onChangePasswordTap: onChangePasswordTap,
          onManageTap: onManageTap,
          onLogoutTap: onLogoutTap,
        ),
      ),
    );
  }
}

class _AccountMenuContent extends StatelessWidget {
  const _AccountMenuContent({
    required this.store,
    required this.onEditProfileTap,
    required this.onChangePasswordTap,
    required this.onManageTap,
    required this.onLogoutTap,
  });

  final AppStore store;
  final VoidCallback onEditProfileTap;
  final VoidCallback onChangePasswordTap;
  final VoidCallback onManageTap;
  final VoidCallback onLogoutTap;

  @override
  Widget build(BuildContext context) {
    final user = store.currentUser;
    final username = user.username ?? store.myUsername;
    final bio = (user.bio ?? store.myBio)?.trim();
    final handleLine = (username != null && username.isNotEmpty)
        ? '@$username'
        : (store.liveSyncEnabled
            ? '${store.actorId} · ${store.wsConnected ? '在线' : '重连中'}'
            : (store.actorId == 'u_me' ? '当前账号已登录' : '群友 / 好友账号'));

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(4, 4, 4, 10),
          margin: const EdgeInsets.only(bottom: 8),
          decoration: const BoxDecoration(
            border: Border(
              bottom: BorderSide(color: AppColors.borderHairline),
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Row(
                children: [
                  AvatarBadge(
                    text: user.avatarText,
                    avatarClass: user.avatarClass,
                    avatarUrl: user.avatarUrl,
                    size: 36,
                  ),
                  const SizedBox(width: 10),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          user.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 13.5,
                            fontWeight: FontWeight.w700,
                            color: AppColors.textPrimary,
                          ),
                        ),
                        Text(
                          handleLine,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(
                            fontSize: 11.5,
                            color: AppColors.textSecondary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ],
              ),
              if (bio != null && bio.isNotEmpty) ...[
                const SizedBox(height: 8),
                Text(
                  bio,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 11.5,
                    color: AppColors.textSecondary,
                    height: 1.4,
                  ),
                ),
              ],
            ],
          ),
        ),
        _AccountActionButton(
          label: '编辑个人资料',
          onPressed: onEditProfileTap,
        ),
        const SizedBox(height: 6),
        _AccountActionButton(
          label: '修改密码',
          onPressed: onChangePasswordTap,
        ),
        const SizedBox(height: 6),
        _AccountActionButton(
          label: '管理我的 Bot 与账号托管',
          onPressed: onManageTap,
        ),
        const SizedBox(height: 8),
        Container(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
          decoration: BoxDecoration(
            color: AppColors.surfaceSubtle,
            borderRadius: BorderRadius.circular(9),
            border: Border.all(color: AppColors.borderHairline),
          ),
          child: Column(
            children: [
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  const Text(
                    '桌面通知',
                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w500),
                  ),
                  CleanToggleSwitch(
                    value: store.desktopNotificationsEnabled,
                    onChanged: () => unawaited(store.toggleDesktopNotifications()),
                  ),
                ],
              ),
              const Padding(
                padding: EdgeInsets.symmetric(vertical: 6),
                child: Divider(height: 1),
              ),
              Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  const Text(
                    '提示音',
                    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w500),
                  ),
                  CleanToggleSwitch(
                    value: store.soundChimeEnabled,
                    onChanged: store.toggleSoundChime,
                  ),
                ],
              ),
            ],
          ),
        ),
        if (store.liveSyncEnabled) ...[
          const SizedBox(height: 6),
          OutlinedButton(
            onPressed: onLogoutTap,
            style: OutlinedButton.styleFrom(
              alignment: Alignment.centerLeft,
              backgroundColor: AppColors.dangerTint,
              foregroundColor: AppColors.dangerAccent,
              side: const BorderSide(color: AppColors.dangerBorder),
              padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(9),
              ),
            ),
            child: const Text(
              '退出登录',
              style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
            ),
          ),
        ],
      ],
    );
  }
}

class _AccountActionButton extends StatelessWidget {
  const _AccountActionButton({
    required this.label,
    required this.onPressed,
  });

  final String label;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return OutlinedButton(
      onPressed: onPressed,
      style: OutlinedButton.styleFrom(
        alignment: Alignment.centerLeft,
        backgroundColor: AppColors.surfaceSubtle,
        foregroundColor: AppColors.textPrimary,
        side: const BorderSide(color: AppColors.borderHairline),
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(9),
        ),
      ),
      child: Text(
        label,
        style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w500),
      ),
    );
  }
}

class _DialogErrorBanner extends StatelessWidget {
  const _DialogErrorBanner(this.message);

  final String message;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      margin: const EdgeInsets.only(bottom: 10),
      decoration: BoxDecoration(
        color: AppColors.dangerTint,
        borderRadius: BorderRadius.circular(8),
        border: Border.all(color: AppColors.dangerBorder),
      ),
      child: Text(
        message,
        style: const TextStyle(
          fontSize: 12,
          color: AppColors.dangerAccent,
        ),
      ),
    );
  }
}

Future<void> showEditProfileDialog(BuildContext context, AppStore store) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _EditProfileDialog(store: store),
  );
}

class _EditProfileDialog extends StatefulWidget {
  const _EditProfileDialog({required this.store});

  final AppStore store;

  @override
  State<_EditProfileDialog> createState() => _EditProfileDialogState();
}

class _EditProfileDialogState extends State<_EditProfileDialog> {
  late final TextEditingController _nameCtrl;
  late final TextEditingController _bioCtrl;
  late final TextEditingController _avatarUrlCtrl;
  bool _saving = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    final user = widget.store.currentUser;
    _nameCtrl = TextEditingController(text: user.name);
    _bioCtrl = TextEditingController(
      text: user.bio ?? widget.store.myBio ?? '',
    );
    _avatarUrlCtrl = TextEditingController(text: user.avatarUrl ?? '');
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    _bioCtrl.dispose();
    _avatarUrlCtrl.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    if (_saving) return;
    final name = _nameCtrl.text.trim();
    if (name.isEmpty) {
      setState(() => _error = '昵称不能为空');
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    final ok = await widget.store.updateMyProfile(
      displayName: name,
      bio: _bioCtrl.text.trim(),
      avatarUrl: _avatarUrlCtrl.text.trim(),
    );
    if (!mounted) return;
    if (ok) {
      Navigator.of(context).pop();
    } else {
      setState(() {
        _saving = false;
        _error = '保存失败，请稍后重试';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 400,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(title: '编辑个人资料'),
          const SizedBox(height: 14),
          if (_error != null) _DialogErrorBanner(_error!),
          ProtoFormField(
            label: '昵称',
            controller: _nameCtrl,
            hintText: '输入显示昵称',
            autofocus: true,
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '个人简介',
            controller: _bioCtrl,
            hintText: '一句话介绍自己（可选）',
            minLines: 2,
            maxLines: 3,
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '头像链接（可选）',
            controller: _avatarUrlCtrl,
            hintText: 'https://...',
          ),
          const SizedBox(height: 18),
          ProtoModalFooter(
            confirmLabel: _saving ? '保存中...' : '保存资料',
            isBusy: _saving,
            onConfirm: _save,
          ),
        ],
      ),
    );
  }
}

Future<void> showChangePasswordDialog(
  BuildContext context,
  AppStore store,
) async {
  await showDialog<void>(
    context: context,
    barrierColor: const Color(0x470F172A),
    builder: (ctx) => _ChangePasswordDialog(store: store),
  );
}

class _ChangePasswordDialog extends StatefulWidget {
  const _ChangePasswordDialog({required this.store});

  final AppStore store;

  @override
  State<_ChangePasswordDialog> createState() => _ChangePasswordDialogState();
}

class _ChangePasswordDialogState extends State<_ChangePasswordDialog> {
  final TextEditingController _currentCtrl = TextEditingController();
  final TextEditingController _nextCtrl = TextEditingController();
  final TextEditingController _confirmCtrl = TextEditingController();
  bool _saving = false;
  String? _error;

  @override
  void dispose() {
    _currentCtrl.dispose();
    _nextCtrl.dispose();
    _confirmCtrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_saving) return;
    final current = _currentCtrl.text;
    final next = _nextCtrl.text;
    final confirm = _confirmCtrl.text;
    if (current.isEmpty) {
      setState(() => _error = '请输入当前密码');
      return;
    }
    if (next.length < 6) {
      setState(() => _error = '新密码长度至少为 6 位');
      return;
    }
    if (next != confirm) {
      setState(() => _error = '两次输入的新密码不一致');
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    final ok = await widget.store.changePassword(
      currentPassword: current,
      newPassword: next,
    );
    if (!mounted) return;
    if (ok) {
      Navigator.of(context).pop();
    } else {
      setState(() {
        _saving = false;
        _error = '当前密码不正确或修改失败';
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 400,
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          const ProtoModalHeader(title: '修改密码'),
          const SizedBox(height: 14),
          if (_error != null) _DialogErrorBanner(_error!),
          ProtoFormField(
            label: '当前密码',
            controller: _currentCtrl,
            hintText: '输入当前使用的密码',
            obscureText: true,
            autofocus: true,
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '新密码',
            controller: _nextCtrl,
            hintText: '至少 6 位',
            obscureText: true,
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '确认新密码',
            controller: _confirmCtrl,
            hintText: '再次输入新密码',
            obscureText: true,
          ),
          const SizedBox(height: 18),
          ProtoModalFooter(
            confirmLabel: _saving ? '提交中...' : '确认修改',
            isBusy: _saving,
            onConfirm: _submit,
          ),
        ],
      ),
    );
  }
}

class _RoomSidebar extends StatefulWidget {
  const _RoomSidebar({required this.store, required this.isMobile});

  final AppStore store;
  final bool isMobile;

  @override
  State<_RoomSidebar> createState() => _RoomSidebarState();
}

class _RoomSidebarState extends State<_RoomSidebar> {
  final TextEditingController _searchCtrl = TextEditingController();

  @override
  void dispose() {
    _searchCtrl.dispose();
    super.dispose();
  }

  void _openMobileAccountSheet(BuildContext context, AppStore store) {
    showModalBottomSheet<void>(
      context: context,
      barrierColor: const Color(0x470F172A),
      backgroundColor: AppColors.bgApp,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (sheetCtx) {
        return SafeArea(
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(16, 10, 16, 20),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Center(
                  child: Container(
                    width: 36,
                    height: 4,
                    margin: const EdgeInsets.only(bottom: 12),
                    decoration: BoxDecoration(
                      color: const Color(0xFFD1D5DB),
                      borderRadius: BorderRadius.circular(2),
                    ),
                  ),
                ),
                _AccountMenuContent(
                  store: store,
                  onEditProfileTap: () {
                    Navigator.of(sheetCtx).pop();
                    unawaited(showEditProfileDialog(context, store));
                  },
                  onChangePasswordTap: () {
                    Navigator.of(sheetCtx).pop();
                    unawaited(showChangePasswordDialog(context, store));
                  },
                  onManageTap: () {
                    Navigator.of(sheetCtx).pop();
                    store.switchRailTab(RailTab.assistant);
                  },
                  onLogoutTap: () {
                    Navigator.of(sheetCtx).pop();
                    unawaited(store.logoutAccount());
                  },
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final q = store.searchQuery.trim().toLowerCase();
    final user = store.currentUser;

    return Container(
      width: widget.isMobile ? double.infinity : 280,
      decoration: BoxDecoration(
        color: AppColors.bgSidebar,
        border: widget.isMobile
            ? null
            : const Border(
                right: BorderSide(color: AppColors.borderHairline),
              ),
      ),
      child: Column(
        children: [
          Container(
            height: 60,
            padding: const EdgeInsets.symmetric(horizontal: 14),
            child: Row(
              children: [
                if (widget.isMobile) ...[
                  Tooltip(
                    message: '当前账号',
                    child: InkWell(
                      onTap: () => _openMobileAccountSheet(context, store),
                      customBorder: const CircleBorder(),
                      child: AvatarBadge(
                        text: user.avatarText,
                        avatarClass: user.avatarClass,
                        avatarUrl: user.avatarUrl,
                        size: 32,
                      ),
                    ),
                  ),
                  const SizedBox(width: 8),
                ],
                Expanded(
                  child: Container(
                    height: 36,
                    padding: const EdgeInsets.symmetric(horizontal: 12),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceInput,
                      borderRadius: BorderRadius.circular(AppRadii.pill),
                    ),
                    child: Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.search,
                          size: 14,
                          color: AppColors.textMuted,
                        ),
                        const SizedBox(width: 8),
                        Expanded(
                          child: TextField(
                            controller: _searchCtrl,
                            onChanged: store.setSearchQuery,
                            style: const TextStyle(
                              fontSize: 13,
                              color: AppColors.textPrimary,
                            ),
                            decoration: const InputDecoration(
                              hintText: '搜索好友、群聊或聊天记录',
                              hintStyle: TextStyle(
                                fontSize: 13,
                                color: AppColors.textMuted,
                              ),
                              filled: false,
                              border: InputBorder.none,
                              enabledBorder: InputBorder.none,
                              focusedBorder: InputBorder.none,
                              disabledBorder: InputBorder.none,
                              isDense: true,
                              contentPadding: EdgeInsets.zero,
                            ),
                          ),
                        ),
                        if (store.searchQuery.isNotEmpty)
                          InkWell(
                            borderRadius: BorderRadius.circular(99),
                            onTap: () {
                              _searchCtrl.clear();
                              store.setSearchQuery('');
                            },
                            child: const Padding(
                              padding: EdgeInsets.all(4),
                              child: LinearIcon(
                                LinearIconKind.close,
                                size: 12,
                                color: AppColors.textMuted,
                              ),
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
                const SizedBox(width: 8),
                Tooltip(
                  message: '发起新群聊',
                  child: InkWell(
                    onTap: () => showNewGroupDialog(context, store),
                    borderRadius: BorderRadius.circular(99),
                    child: Container(
                      width: 34,
                      height: 34,
                      decoration: BoxDecoration(
                        shape: BoxShape.circle,
                        color: AppColors.bgApp,
                        border: Border.all(color: AppColors.borderHairline),
                      ),
                      alignment: Alignment.center,
                      child: const LinearIcon(
                        LinearIconKind.plus,
                        size: 16,
                        color: AppColors.textSecondary,
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
          Padding(
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 8),
            child: Row(
              children: [
                _FilterChip(
                  label: '全部',
                  active: store.sidebarFilter == SidebarFilter.all,
                  onTap: () => store.setSidebarFilter(SidebarFilter.all),
                ),
                const SizedBox(width: 6),
                _FilterChip(
                  label: '未读',
                  active: store.sidebarFilter == SidebarFilter.unread,
                  onTap: () => store.setSidebarFilter(SidebarFilter.unread),
                ),
                const SizedBox(width: 6),
                _FilterChip(
                  label: '我的 Bot',
                  active: store.sidebarFilter == SidebarFilter.bots,
                  onTap: () => store.setSidebarFilter(SidebarFilter.bots),
                ),
              ],
            ),
          ),
          Expanded(
            child: _buildList(store, q),
          ),
        ],
      ),
    );
  }

  Widget _buildList(AppStore store, String q) {
    if (store.sidebarFilter == SidebarFilter.bots) {
      final bots = store.myBots
          .where((b) => q.isEmpty || b.name.toLowerCase().contains(q))
          .toList();
      if (bots.isEmpty) {
        return const Center(
          child: Text(
            '暂无匹配 Bot\n可前往「助手与托管」创建一个',
            textAlign: TextAlign.center,
            style: TextStyle(
              fontSize: 12.5,
              color: AppColors.textMuted,
              height: 1.6,
            ),
          ),
        );
      }
      return ListView.builder(
        padding: const EdgeInsets.fromLTRB(8, 2, 8, 12),
        itemCount: bots.length,
        itemBuilder: (context, index) {
          final b = bots[index];
          final dmRoom = store.rooms.values
              .where((r) => r.type == RoomType.dmBot && r.botId == b.botId)
              .firstOrNull;
          final lastMsg =
              dmRoom != null && dmRoom.messages.isNotEmpty
                  ? dmRoom.messages.last
                  : null;
          final preview = lastMsg != null
              ? lastMsg.previewText
              : (b.online ? '点击发起 1v1 私聊' : '等待凭密钥连入外部程序');
          final time = dmRoom != null
              ? dmRoom.timeLabel
              : (b.enabled ? (b.online ? '在线' : '待接入') : '已停用');
          final isActive =
              !widget.isMobile && dmRoom?.roomId == store.activeRoomId;

          return _RoomListItem(
            avatarText: b.avatarText,
            avatarClass: b.avatarClass,
            isBot: true,
            showOnlineDot: true,
            online: b.enabled && b.online,
            name: b.name,
            timeLabel: time,
            preview: preview,
            unread: 0,
            active: isActive,
            onTap: () => store.openBotDm(b.botId),
          );
        },
      );
    }

    final visible = store.visibleRooms.where((r) {
      final name = store.roomDisplayName(r);
      if (q.isNotEmpty && !name.toLowerCase().contains(q)) return false;
      if (store.sidebarFilter == SidebarFilter.unread && r.unread == 0) {
        return false;
      }
      return true;
    }).toList();

    if (q.isNotEmpty) {
      final hits = store.messageSearchResults;
      return ListView(
        padding: const EdgeInsets.fromLTRB(8, 2, 8, 14),
        children: [
          const Padding(
            padding: EdgeInsets.fromLTRB(10, 6, 10, 4),
            child: Text(
              '会话匹配',
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w700,
                color: AppColors.textMuted,
              ),
            ),
          ),
          if (visible.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              child: Text(
                '无匹配会话',
                style: TextStyle(fontSize: 12, color: AppColors.textMuted),
              ),
            )
          else
            for (final r in visible)
              _RoomListItem(
                avatarText: store.roomAvatarText(r),
                avatarClass: store.roomAvatarClass(r),
                avatarUrl: store.roomAvatarUrl(r),
                isBot: r.type == RoomType.dmBot,
                showOnlineDot: store.isRoomOnline(r) || r.type == RoomType.dmBot,
                online: store.isRoomOnline(r),
                name: store.roomDisplayName(r),
                timeLabel: r.timeLabel,
                preview: r.messages.isNotEmpty
                    ? r.messages.last.previewText
                    : '暂无消息',
                draftText: store.composerDraftForRoom(r.roomId),
                unread: r.unread,
                pinned: r.pinned,
                muted: r.muted,
                active: !widget.isMobile && r.roomId == store.activeRoomId,
                onTap: () => store.selectRoom(r.roomId),
                onTogglePin: () => unawaited(store.toggleRoomPinned(r.roomId)),
                onToggleMute: () => unawaited(store.toggleRoomMuted(r.roomId)),
              ),
          const Padding(
            padding: EdgeInsets.fromLTRB(10, 12, 10, 4),
            child: Text(
              '聊天记录',
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w700,
                color: AppColors.textMuted,
              ),
            ),
          ),
          if (store.searchingMessages && hits.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              child: Text(
                '正在搜索聊天记录...',
                style: TextStyle(fontSize: 12, color: AppColors.textMuted),
              ),
            )
          else if (hits.isEmpty)
            const Padding(
              padding: EdgeInsets.symmetric(horizontal: 10, vertical: 8),
              child: Text(
                '无匹配聊天记录',
                style: TextStyle(fontSize: 12, color: AppColors.textMuted),
              ),
            )
          else
            for (final hit in hits)
              _SearchHitItem(
                hit: hit,
                onTap: () => unawaited(store.openSearchResult(hit)),
              ),
        ],
      );
    }

    if (visible.isEmpty) {
      return Center(
        child: Text(
          store.sidebarFilter == SidebarFilter.unread
              ? '没有未读消息'
              : '没有匹配的会话',
          style: const TextStyle(fontSize: 12.5, color: AppColors.textMuted),
        ),
      );
    }

    return ListView.builder(
      padding: const EdgeInsets.fromLTRB(8, 2, 8, 12),
      itemCount: visible.length,
      itemBuilder: (context, index) {
        final r = visible[index];
        final lastMsg = r.messages.isNotEmpty ? r.messages.last : null;
        final preview = lastMsg != null ? lastMsg.previewText : '暂无消息';
        final isActive = !widget.isMobile && r.roomId == store.activeRoomId;
        final isBotDm = r.type == RoomType.dmBot;

        return _RoomListItem(
          avatarText: store.roomAvatarText(r),
          avatarClass: store.roomAvatarClass(r),
          avatarUrl: store.roomAvatarUrl(r),
          isBot: isBotDm,
          showOnlineDot: store.isRoomOnline(r) || isBotDm,
          online: store.isRoomOnline(r),
          name: store.roomDisplayName(r),
          timeLabel: r.timeLabel,
          preview: preview,
          draftText: store.composerDraftForRoom(r.roomId),
          unread: r.unread,
          pinned: r.pinned,
          muted: r.muted,
          active: isActive,
          onTap: () => store.selectRoom(r.roomId),
          onTogglePin: () => unawaited(store.toggleRoomPinned(r.roomId)),
          onToggleMute: () => unawaited(store.toggleRoomMuted(r.roomId)),
        );
      },
    );
  }
}

class _FilterChip extends StatelessWidget {
  const _FilterChip({
    required this.label,
    required this.active,
    required this.onTap,
  });

  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
        decoration: BoxDecoration(
          color: active ? AppColors.activeTint : Colors.transparent,
          borderRadius: BorderRadius.circular(AppRadii.pill),
        ),
        child: Text(
          label,
          style: TextStyle(
            fontSize: 12,
            fontWeight: FontWeight.w600,
            color: active ? AppColors.bubbleSelf : AppColors.textSecondary,
          ),
        ),
      ),
    );
  }
}

class _SearchHitItem extends StatelessWidget {
  const _SearchHitItem({
    required this.hit,
    required this.onTap,
  });

  final MessageSearchResult hit;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final roomLabel = hit.roomName.isNotEmpty ? hit.roomName : hit.roomId;
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(10),
      child: Container(
        margin: const EdgeInsets.only(bottom: 2),
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
        decoration: BoxDecoration(
          borderRadius: BorderRadius.circular(10),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    roomLabel,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 12.5,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textPrimary,
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                Text(
                  hit.actorName,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 11,
                    color: AppColors.textMuted,
                  ),
                ),
              ],
            ),
            const SizedBox(height: 2),
            Text(
              hit.text,
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(
                fontSize: 12,
                color: AppColors.textSecondary,
                height: 1.35,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _RoomListItem extends StatefulWidget {
  const _RoomListItem({
    required this.avatarText,
    required this.avatarClass,
    this.avatarUrl,
    required this.isBot,
    required this.showOnlineDot,
    required this.online,
    required this.name,
    required this.timeLabel,
    required this.preview,
    this.draftText,
    required this.unread,
    this.pinned = false,
    this.muted = false,
    required this.active,
    required this.onTap,
    this.onTogglePin,
    this.onToggleMute,
  });

  final String avatarText;
  final String avatarClass;
  final String? avatarUrl;
  final bool isBot;
  final bool showOnlineDot;
  final bool online;
  final String name;
  final String timeLabel;
  final String preview;
  final String? draftText;
  final int unread;
  final bool pinned;
  final bool muted;
  final bool active;
  final VoidCallback onTap;
  final VoidCallback? onTogglePin;
  final VoidCallback? onToggleMute;

  @override
  State<_RoomListItem> createState() => _RoomListItemState();
}

class _RoomListItemState extends State<_RoomListItem> {
  bool _hovered = false;

  void _showContextSheet(BuildContext context) {
    if (widget.onTogglePin == null && widget.onToggleMute == null) return;
    showModalBottomSheet<void>(
      context: context,
      barrierColor: const Color(0x470F172A),
      backgroundColor: AppColors.bgApp,
      shape: const RoundedRectangleBorder(
        borderRadius: BorderRadius.vertical(top: Radius.circular(20)),
      ),
      builder: (ctx) => SafeArea(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(14, 10, 14, 16),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Center(
                child: Container(
                  width: 36,
                  height: 4,
                  margin: const EdgeInsets.only(bottom: 10),
                  decoration: BoxDecoration(
                    color: const Color(0xFFD1D5DB),
                    borderRadius: BorderRadius.circular(2),
                  ),
                ),
              ),
              Container(
                padding: const EdgeInsets.fromLTRB(8, 2, 8, 8),
                decoration: const BoxDecoration(
                  border: Border(
                    bottom: BorderSide(color: AppColors.borderHairline),
                  ),
                ),
                child: Text(
                  widget.name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                    color: AppColors.textSecondary,
                  ),
                ),
              ),
              if (widget.onTogglePin != null) ...[
                const SizedBox(height: 8),
                InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: () {
                    Navigator.of(ctx).pop();
                    widget.onTogglePin!();
                  },
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 11,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceSubtle,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.pin,
                          size: 15,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 8),
                        Text(
                          widget.pinned ? '取消置顶' : '置顶会话',
                          style: const TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textPrimary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
              if (widget.onToggleMute != null) ...[
                const SizedBox(height: 6),
                InkWell(
                  borderRadius: BorderRadius.circular(12),
                  onTap: () {
                    Navigator.of(ctx).pop();
                    widget.onToggleMute!();
                  },
                  child: Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 14,
                      vertical: 11,
                    ),
                    decoration: BoxDecoration(
                      color: AppColors.surfaceSubtle,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(color: AppColors.borderHairline),
                    ),
                    child: Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.bellOff,
                          size: 15,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 8),
                        Text(
                          widget.muted ? '取消免打扰' : '消息免打扰',
                          style: const TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w600,
                            color: AppColors.textPrimary,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ],
              const SizedBox(height: 6),
              TextButton(
                onPressed: () => Navigator.of(ctx).pop(),
                child: const Text(
                  '取消',
                  style: TextStyle(
                    fontSize: 14,
                    fontWeight: FontWeight.w600,
                    color: AppColors.textSecondary,
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final hasMenu = widget.onTogglePin != null || widget.onToggleMute != null;
    final bgColor = widget.active
        ? AppColors.activeTint
        : (widget.pinned ? AppColors.surfaceSubtle : Colors.transparent);

    return MouseRegion(
      onEnter: (_) => setState(() => _hovered = true),
      onExit: (_) => setState(() => _hovered = false),
      child: InkWell(
        onTap: widget.onTap,
        onLongPress: hasMenu ? () => _showContextSheet(context) : null,
        borderRadius: BorderRadius.circular(12),
        child: Container(
          margin: const EdgeInsets.only(bottom: 2),
          padding: const EdgeInsets.all(10),
          decoration: BoxDecoration(
            color: bgColor,
            borderRadius: BorderRadius.circular(12),
          ),
          child: Row(
            children: [
              AvatarBadge(
                text: widget.avatarText,
                avatarClass: widget.avatarClass,
                avatarUrl: widget.avatarUrl,
                size: 42,
                isBot: widget.isBot,
                showOnlineDot: widget.showOnlineDot,
                online: widget.online,
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Row(
                            children: [
                              if (widget.pinned) ...[
                                const LinearIcon(
                                  LinearIconKind.pin,
                                  size: 11,
                                  color: AppColors.bubbleSelf,
                                ),
                                const SizedBox(width: 4),
                              ],
                              Flexible(
                                child: Text(
                                  widget.name,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 14,
                                    fontWeight: FontWeight.w600,
                                    color: AppColors.textPrimary,
                                  ),
                                ),
                              ),
                              if (widget.isBot) ...[
                                const SizedBox(width: 5),
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 5,
                                    vertical: 1,
                                  ),
                                  decoration: BoxDecoration(
                                    color: AppColors.agentTint,
                                    borderRadius: BorderRadius.circular(5),
                                  ),
                                  child: const Text(
                                    'Bot',
                                    style: TextStyle(
                                      fontSize: 10,
                                      fontWeight: FontWeight.w700,
                                      color: AppColors.agentAccent,
                                    ),
                                  ),
                                ),
                              ],
                            ],
                          ),
                        ),
                        const SizedBox(width: 6),
                        if (_hovered && hasMenu)
                          PopupMenuButton<String>(
                            tooltip: '会话选项',
                            padding: EdgeInsets.zero,
                            constraints: const BoxConstraints(
                              minWidth: 20,
                              minHeight: 20,
                            ),
                            onSelected: (val) {
                              if (val == 'pin') {
                                widget.onTogglePin?.call();
                              } else if (val == 'mute') {
                                widget.onToggleMute?.call();
                              }
                            },
                            itemBuilder: (_) => [
                              if (widget.onTogglePin != null)
                                PopupMenuItem(
                                  value: 'pin',
                                  height: 36,
                                  child: Text(
                                    widget.pinned ? '取消置顶' : '置顶会话',
                                    style: const TextStyle(fontSize: 12.5),
                                  ),
                                ),
                              if (widget.onToggleMute != null)
                                PopupMenuItem(
                                  value: 'mute',
                                  height: 36,
                                  child: Text(
                                    widget.muted ? '取消免打扰' : '免打扰',
                                    style: const TextStyle(fontSize: 12.5),
                                  ),
                                ),
                            ],
                            child: const Padding(
                              padding: EdgeInsets.symmetric(horizontal: 2),
                              child: LinearIcon(
                                LinearIconKind.more,
                                size: 14,
                                color: AppColors.textSecondary,
                              ),
                            ),
                          )
                        else
                          Text(
                            widget.timeLabel,
                            style: AppTypography.tabularTime,
                          ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Row(
                      children: [
                        Expanded(
                          child: (widget.draftText != null &&
                                  widget.draftText!.trim().isNotEmpty)
                              ? Row(
                                  children: [
                                    const Text(
                                      '[草稿]',
                                      style: TextStyle(
                                        fontSize: 12,
                                        fontWeight: FontWeight.w600,
                                        color: AppColors.gateAccent,
                                      ),
                                    ),
                                    Expanded(
                                      child: Text(
                                        ' ${widget.draftText!.trim()}',
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(
                                          fontSize: 12,
                                          color: AppColors.textSecondary,
                                        ),
                                      ),
                                    ),
                                  ],
                                )
                              : Text(
                                  widget.preview,
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                  style: const TextStyle(
                                    fontSize: 12,
                                    color: AppColors.textSecondary,
                                  ),
                                ),
                        ),
                        if (widget.muted) ...[
                          const SizedBox(width: 5),
                          const LinearIcon(
                            LinearIconKind.bellOff,
                            size: 11.5,
                            color: AppColors.textMuted,
                          ),
                        ],
                        if (widget.unread > 0) ...[
                          const SizedBox(width: 6),
                          Container(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 6,
                              vertical: 1,
                            ),
                            decoration: BoxDecoration(
                              color: widget.muted
                                  ? AppColors.textMuted
                                  : AppColors.bubbleSelf,
                              borderRadius: BorderRadius.circular(AppRadii.pill),
                            ),
                            child: Text(
                              '${widget.unread}',
                              style: const TextStyle(
                                fontSize: 11,
                                fontWeight: FontWeight.w600,
                                color: Colors.white,
                              ),
                            ),
                          ),
                        ],
                      ],
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _MobileBottomNav extends StatelessWidget {
  const _MobileBottomNav({required this.store});

  final AppStore store;

  @override
  Widget build(BuildContext context) {
    final isChats = store.railTab == RailTab.chats;
    return Container(
      height: 58,
      decoration: const BoxDecoration(
        color: AppColors.bgApp,
        border: Border(
          top: BorderSide(color: AppColors.borderHairline),
        ),
      ),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceAround,
        children: [
          _MobileNavItem(
            icon: LinearIconKind.chat,
            label: '消息',
            active: isChats,
            onTap: () => store.switchRailTab(RailTab.chats),
          ),
          _MobileNavItem(
            icon: LinearIconKind.assistant,
            label: '助手与托管',
            active: !isChats,
            onTap: () => store.switchRailTab(RailTab.assistant),
          ),
        ],
      ),
    );
  }
}

class _MobileNavItem extends StatelessWidget {
  const _MobileNavItem({
    required this.icon,
    required this.label,
    required this.active,
    required this.onTap,
  });

  final LinearIconKind icon;
  final String label;
  final bool active;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final color = active ? AppColors.bubbleSelf : AppColors.textSecondary;
    return InkWell(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            LinearIcon(icon, size: 19, color: color),
            const SizedBox(height: 3),
            Text(
              label,
              style: TextStyle(
                fontSize: 11,
                fontWeight: FontWeight.w600,
                color: color,
              ),
            ),
          ],
        ),
      ),
    );
  }
}
