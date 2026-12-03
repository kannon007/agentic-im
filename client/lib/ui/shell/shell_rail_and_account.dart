part of 'open_im_shell.dart';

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
            : (store.actorId.isNotEmpty ? store.actorId : '当前账号已登录'));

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
