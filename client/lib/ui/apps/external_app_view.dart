part of 'room_apps_drawer.dart';

class _ExternalWebAppBody extends StatelessWidget {
  const _ExternalWebAppBody({
    required this.store,
    required this.room,
    required this.app,
    required this.admin,
    required this.showCloseButton,
  });

  final AppStore store;
  final RoomState room;
  final AppSpec app;
  final bool admin;
  final bool showCloseButton;

  @override
  Widget build(BuildContext context) {
    final ext = app.externalWeb;
    final originLabel = ext?.originLabel ?? '外部站点';
    final url = ext?.url ?? '';
    final allowLanHttp = ext?.allowLanHttp ?? false;
    final extCtx = store.externalWebContexts['${room.roomId}::${app.appId}'];
    final nowSec = DateTime.now().millisecondsSinceEpoch ~/ 1000;
    final remainingSec =
        extCtx != null && extCtx.expiresAt > nowSec
            ? extCtx.expiresAt - nowSec
            : null;
    final ttlLabel = extCtx == null
        ? 'TTL 300s'
        : (remainingSec != null ? 'TTL ${remainingSec}s' : '上下文已过期');

    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Container(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 10),
          decoration: const BoxDecoration(
            color: AppColors.bgApp,
            border: Border(
              bottom: BorderSide(color: AppColors.borderHairline),
            ),
          ),
          child: Row(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        const LinearIcon(
                          LinearIconKind.link,
                          size: 14,
                          color: AppColors.textPrimary,
                        ),
                        const SizedBox(width: 6),
                        Flexible(
                          child: Text(
                            app.name,
                            style: const TextStyle(
                              fontSize: 15,
                              fontWeight: FontWeight.w700,
                              color: AppColors.textPrimary,
                            ),
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 3),
                    Wrap(
                      spacing: 6,
                      runSpacing: 4,
                      crossAxisAlignment: WrapCrossAlignment.center,
                      children: [
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const LinearIcon(
                              LinearIconKind.link,
                              size: 12,
                              color: AppColors.agentAccent,
                            ),
                            const SizedBox(width: 4),
                            Flexible(
                              child: Text(
                                '外部托管 · $originLabel · v${app.version}',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 11,
                                  fontWeight: FontWeight.w600,
                                  color: AppColors.agentAccent,
                                ),
                              ),
                            ),
                          ],
                        ),
                        Container(
                          padding: const EdgeInsets.symmetric(
                            horizontal: 6,
                            vertical: 1,
                          ),
                          decoration: BoxDecoration(
                            color: AppColors.agentTint,
                            borderRadius: BorderRadius.circular(AppRadii.pill),
                            border: Border.all(color: AppColors.agentBorder),
                          ),
                          child: Text(
                            ttlLabel,
                            style: const TextStyle(
                              fontSize: 10,
                              fontWeight: FontWeight.w600,
                              color: AppColors.agentAccent,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ],
                ),
              ),
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  _DrawerMiniButton(
                    label: '外部打开',
                    icon: LinearIconKind.externalLink,
                    onTap: () async {
                      await store.mintExternalWebContext(app.appId);
                      final latestCtx = store
                          .externalWebContexts['${room.roomId}::${app.appId}'];
                      final safeUrl = buildSafeExternalWebUrl(
                        url,
                        allowLanHttp: allowLanHttp,
                        webContextToken: latestCtx?.token,
                      );
                      if (safeUrl == null) {
                        store.showToast(
                          '安全拦截：外部应用链接协议不受信任',
                          isWarn: true,
                        );
                        return;
                      }
                      openExternalWebWindow(safeUrl);
                      store.showToast(
                        '将在独立沙箱窗口打开 $originLabel（仅带短效签名群上下文）',
                      );
                    },
                  ),
                  if (showCloseButton) ...[
                    const SizedBox(width: 6),
                    _DrawerMiniIconButton(
                      icon: LinearIconKind.close,
                      tooltip: '关闭',
                      onTap: store.closeDrawer,
                    ),
                  ],
                ],
              ),
            ],
          ),
        ),
        Expanded(
          child: ColoredBox(
            color: AppColors.bgSidebar,
            child: ListView(
              padding: const EdgeInsets.all(14),
              children: [
                Container(
                  padding: const EdgeInsets.all(12),
                  decoration: BoxDecoration(
                    color: AppColors.agentTint,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(color: AppColors.agentBorder),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      const Row(
                        children: [
                          LinearIcon(
                            LinearIconKind.lock,
                            size: 13,
                            color: AppColors.agentAccent,
                          ),
                          SizedBox(width: 5),
                          Text(
                            '隔离沙箱容器运行中',
                            style: TextStyle(
                              fontSize: 12,
                              fontWeight: FontWeight.w700,
                              color: AppColors.agentAccent,
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 4),
                      Text(
                        '平台不托管此应用源码；仅传入当前群最小签名身份（${store.currentUser.shortName} · ${admin ? '管理员' : '成员'}），不包含主账号凭证，也无法读取其他群聊。',
                        style: const TextStyle(
                          fontSize: 11.5,
                          color: AppColors.textSecondary,
                          height: 1.5,
                        ),
                      ),
                      if (extCtx != null) ...[
                        const SizedBox(height: 6),
                        Text(
                          '已签发短效上下文：$ttlLabel · claims=${extCtx.claims.keys.join(',')}',
                          style: const TextStyle(
                            fontSize: 10.5,
                            fontWeight: FontWeight.w600,
                            color: AppColors.agentAccent,
                          ),
                        ),
                      ],
                    ],
                  ),
                ),
                const SizedBox(height: 10),
                Container(
                  decoration: BoxDecoration(
                    color: AppColors.bgApp,
                    borderRadius: BorderRadius.circular(12),
                    border: Border.all(color: AppColors.borderHairline),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 12,
                          vertical: 8,
                        ),
                        decoration: const BoxDecoration(
                          color: Color(0xFFF8FAFC),
                          borderRadius: BorderRadius.vertical(
                            top: Radius.circular(12),
                          ),
                          border: Border(
                            bottom: BorderSide(color: AppColors.borderHairline),
                          ),
                        ),
                        child: Row(
                          mainAxisAlignment: MainAxisAlignment.spaceBetween,
                          children: [
                            Expanded(
                              child: Text(
                                url,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(
                                  fontSize: 11,
                                  color: AppColors.textSecondary,
                                ),
                              ),
                            ),
                            const Text(
                              '外部站点',
                              style: TextStyle(
                                fontSize: 11,
                                color: AppColors.textSecondary,
                              ),
                            ),
                          ],
                        ),
                      ),
                      Padding(
                        padding: const EdgeInsets.all(14),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            ExternalWebEmbed(
                              url: url,
                              originLabel: originLabel,
                              allowLanHttp: allowLanHttp,
                              webContextToken: extCtx?.token,
                              height: 260,
                            ),
                            const SizedBox(height: 10),
                            const Text(
                              '沙箱隔离 · 仅带短效上下文',
                              style: TextStyle(
                                fontSize: 12,
                                color: AppColors.textSecondary,
                              ),
                            ),
                          ],
                        ),
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}
