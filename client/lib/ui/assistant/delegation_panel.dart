part of 'assistant_center.dart';

class _DelegationSection extends StatelessWidget {
  const _DelegationSection({required this.store});

  final AppStore store;

  @override
  Widget build(BuildContext context) {
    final d = store.currentDelegation;
    final childLocked = !d.enabled;
    final roomEntries =
        store.visibleRooms.where((r) => r.type != RoomType.dmBot).toList();
    final agentOptions = <String>[
      ...store.myBots.map((b) => b.name),
      if (!store.myBots.any((b) => b.name == '个人桌面助手')) '个人桌面助手',
    ];
    final currentAgent = agentOptions.contains(d.agentLabel)
        ? d.agentLabel
        : agentOptions.first;

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          alignment: WrapAlignment.spaceBetween,
          crossAxisAlignment: WrapCrossAlignment.start,
          runSpacing: 12,
          spacing: 14,
          children: [
            ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 560),
              child: const Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                    '个人账号托管',
                    style: TextStyle(
                      fontSize: 20,
                      fontWeight: FontWeight.w800,
                      color: AppColors.textPrimary,
                    ),
                  ),
                  SizedBox(height: 4),
                  Text(
                    '托管不是新联系人，而是授权外部程序以你本人身份看消息、写草稿或替你回复；代发消息强制标注「由助手代回」。',
                    style: TextStyle(
                      fontSize: 13,
                      color: AppColors.textSecondary,
                      height: 1.5,
                    ),
                  ),
                ],
              ),
            ),
            OutlinedButton(
              onPressed: () {
                store.openDelegationKeyModal();
                showKeySetupDialog(context, store);
              },
              style: OutlinedButton.styleFrom(
                backgroundColor: AppColors.bgApp,
                foregroundColor: AppColors.textPrimary,
                side: const BorderSide(color: AppColors.borderHairline),
                padding: const EdgeInsets.symmetric(
                  horizontal: 14,
                  vertical: 10,
                ),
                shape: RoundedRectangleBorder(
                  borderRadius: BorderRadius.circular(9),
                ),
              ),
              child: const Text(
                '查看托管密钥',
                style: TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500),
              ),
            ),
          ],
        ),
        const SizedBox(height: 18),
        _PanelBox(
          child: Column(
            children: [
              _ScopeRow(
                title: '启用个人账号托管',
                subtitle: '关闭后立即暂停所有读取、草稿建议与代回能力',
                isBoldTitle: true,
                trailing: CleanToggleSwitch(
                  value: d.enabled,
                  onChanged: () => store.toggleDelegationField('enabled'),
                ),
              ),
              const Divider(height: 1),
              _ScopeRow(
                title: '代回时显示的助手名称',
                subtitle: '好友与群友将看到「由该助手代回」提示',
                isLast: true,
                trailing: Container(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 9,
                    vertical: 3,
                  ),
                  decoration: BoxDecoration(
                    color: AppColors.surfaceSubtle,
                    borderRadius: BorderRadius.circular(8),
                    border: Border.all(color: AppColors.borderHairline),
                  ),
                  child: DropdownButtonHideUnderline(
                    child: DropdownButton<String>(
                      value: currentAgent,
                      isDense: true,
                      dropdownColor: AppColors.bgApp,
                      elevation: 4,
                      borderRadius: BorderRadius.circular(12),
                      icon: const Icon(
                        Icons.keyboard_arrow_down_rounded,
                        size: 16,
                        color: AppColors.textSecondary,
                      ),
                      iconSize: 16,
                      style: const TextStyle(
                        fontSize: 12,
                        color: AppColors.textPrimary,
                      ),
                      items: agentOptions
                          .map(
                            (name) => DropdownMenuItem(
                              value: name,
                              child: Text(name),
                            ),
                          )
                          .toList(),
                      onChanged: childLocked
                          ? null
                          : (val) {
                              if (val != null) store.setDelegationAgent(val);
                            },
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
        Opacity(
          opacity: childLocked ? 0.52 : 1.0,
          child: _PanelBox(
            child: Column(
              children: [
                _ScopeRow(
                  title: '读取消息做摘要与提醒',
                  subtitle: '只读梳理未读长对话，不会替你发任何消息',
                  trailing: CleanToggleSwitch(
                    value: d.readMessages,
                    enabled: !childLocked,
                    onChanged: () =>
                        store.toggleDelegationField('readMessages'),
                  ),
                ),
                const Divider(height: 1),
                _ScopeRow(
                  title: '在输入框起草回复建议',
                  subtitle: '在聊天框上方生成草稿条，由你点选后才发送',
                  trailing: CleanToggleSwitch(
                    value: d.draftReply,
                    enabled: !childLocked,
                    onChanged: () => store.toggleDelegationField('draftReply'),
                  ),
                ),
                const Divider(height: 1),
                _ScopeRow(
                  title: '白名单会话自动代回',
                  subtitle: '仅允许在下方明确开启的会话中自动代你回复',
                  isLast: true,
                  trailing: CleanToggleSwitch(
                    value: d.replyAllowlist,
                    enabled: !childLocked,
                    onChanged: () =>
                        store.toggleDelegationField('replyAllowlist'),
                  ),
                ),
              ],
            ),
          ),
        ),
        Opacity(
          opacity: (childLocked || !d.replyAllowlist) ? 0.52 : 1.0,
          child: _PanelBox(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const Text(
                  '允许自动代回的白名单会话',
                  style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700),
                ),
                const SizedBox(height: 6),
                for (var i = 0; i < roomEntries.length; i++) ...[
                  if (i > 0) const Divider(height: 1),
                  Padding(
                    padding: const EdgeInsets.symmetric(vertical: 10),
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.spaceBetween,
                      children: [
                        Text(
                          store.roomDisplayName(roomEntries[i]),
                          style: const TextStyle(
                            fontSize: 13,
                            fontWeight: FontWeight.w600,
                          ),
                        ),
                        CleanToggleSwitch(
                          value: d.allowedRooms[roomEntries[i].roomId] ?? false,
                          enabled: !childLocked && d.replyAllowlist,
                          onChanged: () =>
                              store.toggleAllowedRoom(roomEntries[i].roomId),
                        ),
                      ],
                    ),
                  ),
                ],
              ],
            ),
          ),
        ),
        _PanelBox(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              const Row(
                children: [
                  LinearIcon(
                    LinearIconKind.lock,
                    size: 14,
                    color: AppColors.textSecondary,
                  ),
                  SizedBox(width: 6),
                  Text(
                    '不可关闭的信任与安全红线',
                    style: TextStyle(fontSize: 14, fontWeight: FontWeight.w700),
                  ),
                ],
              ),
              const SizedBox(height: 10),
              const _LockedSecurityRow(
                label: '代发消息强制标注「由助手代回」',
                badge: '强制开启',
              ),
              const SizedBox(height: 6),
              const _LockedSecurityRow(
                label: '批准非主人调用 Bot 的确认请求',
                badge: '仅限真人本人',
              ),
              const SizedBox(height: 6),
              const _LockedSecurityRow(
                label: '修改账号或 Bot 密钥、调整群权限',
                badge: '仅限真人本人',
              ),
            ],
          ),
        ),
      ],
    );
  }
}

class _PanelBox extends StatelessWidget {
  const _PanelBox({required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Container(
      margin: const EdgeInsets.only(bottom: 14),
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(16),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x0F0F172A),
            blurRadius: 2,
            offset: Offset(0, 1),
          ),
        ],
      ),
      child: child,
    );
  }
}

class _ScopeRow extends StatelessWidget {
  const _ScopeRow({
    required this.title,
    required this.subtitle,
    required this.trailing,
    this.isBoldTitle = false,
    this.isLast = false,
  });

  final String title;
  final String subtitle;
  final Widget trailing;
  final bool isBoldTitle;
  final bool isLast;

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: EdgeInsets.only(top: 10, bottom: isLast ? 0 : 10),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  title,
                  style: TextStyle(
                    fontSize: isBoldTitle ? 14 : 13.5,
                    fontWeight: isBoldTitle ? FontWeight.w700 : FontWeight.w600,
                  ),
                ),
                const SizedBox(height: 2),
                Text(
                  subtitle,
                  style: const TextStyle(
                    fontSize: 12,
                    color: AppColors.textSecondary,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 12),
          trailing,
        ],
      ),
    );
  }
}

class _LockedSecurityRow extends StatelessWidget {
  const _LockedSecurityRow({required this.label, required this.badge});

  final String label;
  final String badge;

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: BoxDecoration(
        color: AppColors.surfaceSubtle,
        borderRadius: BorderRadius.circular(10),
      ),
      child: Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          Expanded(
            child: Text(
              label,
              style: const TextStyle(
                fontSize: 12.5,
                color: AppColors.textSecondary,
              ),
            ),
          ),
          const SizedBox(width: 8),
          Text(
            badge,
            style: const TextStyle(
              fontSize: 12.5,
              fontWeight: FontWeight.w600,
              color: AppColors.textSecondary,
            ),
          ),
        ],
      ),
    );
  }
}
