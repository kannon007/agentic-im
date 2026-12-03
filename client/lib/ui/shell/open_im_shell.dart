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

part 'conversation_sidebar.dart';
part 'conversation_list_item.dart';
part 'shell_rail_and_account.dart';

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
