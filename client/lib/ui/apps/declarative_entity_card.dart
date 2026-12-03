part of 'room_apps_drawer.dart';

class _EntityCard extends StatelessWidget {
  const _EntityCard({
    super.key,
    required this.store,
    required this.room,
    required this.app,
    required this.item,
    required this.editTitleCtrl,
  });

  final AppStore store;
  final RoomState room;
  final AppSpec app;
  final AppEntity item;
  final TextEditingController editTitleCtrl;

  Widget _buildFieldPill(_ResolvedDisplayField field) {
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2.5),
      decoration: BoxDecoration(
        color: AppColors.surfaceInput,
        borderRadius: BorderRadius.circular(6),
        border: Border.all(color: AppColors.borderHairline),
      ),
      child: Text(
        '${field.label}: ${field.formattedValue}',
        style: const TextStyle(
          fontSize: 11,
          color: AppColors.textSecondary,
          height: 1.3,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final currentStatus = _resolveEntityGroupValue(app, item);
    final resolvedTitle = _resolveEntityTitle(app, item);
    final nextTargets = _resolveNextStates(app, currentStatus);
    final fsmStates = app.states.where((s) => s != '全部').toList();
    final isTerminal = app.transitions.isNotEmpty
        ? nextTargets.isEmpty
        : (fsmStates.isNotEmpty && currentStatus == fsmStates.last);

    final statusBg = isTerminal ? AppColors.surfaceInput : AppColors.agentTint;
    final statusFg =
        isTerminal ? AppColors.textSecondary : AppColors.agentAccent;

    final isEditing = store.editingEntityId == item.entityId;
    final canEdit =
        item.creatorId == store.actorId || room.isAdmin(store.actorId);

    final actionBtns = nextTargets
        .take(3)
        .map(
          (target) => _DrawerMiniButton(
            label: '标$target',
            onTap: () => store.transitionEntity(app.appId, item.entityId, target),
          ),
        )
        .toList();

    final hasItemTemplate = app.itemTemplate != null;
    final displayFields =
        hasItemTemplate ? const <_ResolvedDisplayField>[] : _resolveDisplayFields(app, item);

    return Container(
      margin: const EdgeInsets.only(bottom: 10),
      padding: const EdgeInsets.fromLTRB(13, 12, 13, 12),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x0F0F172A),
            blurRadius: 2,
            offset: Offset(0, 1),
          ),
        ],
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Container(
                padding:
                    const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
                decoration: BoxDecoration(
                  color: statusBg,
                  borderRadius: BorderRadius.circular(AppRadii.pill),
                ),
                child: Text(
                  currentStatus,
                  style: TextStyle(
                    fontSize: 11,
                    fontWeight: FontWeight.w700,
                    color: statusFg,
                  ),
                ),
              ),
              Row(
                mainAxisSize: MainAxisSize.min,
                children: [
                  if (canEdit && !isEditing)
                    GestureDetector(
                      onTap: () {
                        editTitleCtrl.text = resolvedTitle;
                        store.startEditEntity(item.entityId);
                      },
                      child: const Text(
                        '编辑',
                        style: TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w500,
                          color: AppColors.textMuted,
                        ),
                      ),
                    ),
                  if (item.sourceSeq != null) ...[
                    const SizedBox(width: 8),
                    GestureDetector(
                      onTap: () => store.jumpToMessage(item.sourceSeq!),
                      child: const Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          Text(
                            '定位原对话',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: AppColors.bubbleSelf,
                            ),
                          ),
                          SizedBox(width: 3),
                          LinearIcon(
                            LinearIconKind.externalLink,
                            size: 11,
                            color: AppColors.bubbleSelf,
                          ),
                        ],
                      ),
                    ),
                  ],
                ],
              ),
            ],
          ),
          const SizedBox(height: 6),
          if (isEditing) ...[
            TextField(
              controller: editTitleCtrl,
              autofocus: true,
              style: const TextStyle(fontSize: 13),
              decoration: const InputDecoration(
                hintText: '修改内容标题...',
              ),
            ),
            const SizedBox(height: 6),
            Row(
              mainAxisAlignment: MainAxisAlignment.end,
              children: [
                _DrawerMiniButton(
                  label: '取消',
                  onTap: store.cancelEditEntity,
                ),
                const SizedBox(width: 6),
                _DrawerMiniButton(
                  label: '保存',
                  primary: true,
                  onTap: () => store.saveEditEntity(
                    app.appId,
                    item.entityId,
                    editTitleCtrl.text,
                  ),
                ),
              ],
            ),
          ] else if (hasItemTemplate)
            A2UITemplateView(
              template: app.itemTemplate!,
              entity: item,
              onJumpToSeq: store.jumpToMessage,
              onTransition: (target) =>
                  store.transitionEntity(app.appId, item.entityId, target),
              onPatchFields: (fields) =>
                  store.upsertEntityFields(app.appId, item.entityId, fields),
              onBotAction: (name, payload) =>
                  _handleTemplateBotAction(store, app, item, name, payload),
            )
          else ...[
            Text(
              resolvedTitle,
              style: const TextStyle(
                fontSize: 13.5,
                fontWeight: FontWeight.w600,
                color: AppColors.textPrimary,
                height: 1.45,
              ),
            ),
            if (displayFields.isNotEmpty) ...[
              const SizedBox(height: 6),
              Wrap(
                spacing: 5,
                runSpacing: 5,
                children: displayFields.map(_buildFieldPill).toList(),
              ),
            ],
          ],
          const SizedBox(height: 8),
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Expanded(
                child: Text(
                  item.meta,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 11,
                    color: AppColors.textSecondary,
                  ),
                ),
              ),
              if (actionBtns.isNotEmpty) ...[
                const SizedBox(width: 8),
                Wrap(spacing: 5, runSpacing: 4, children: actionBtns),
              ],
            ],
          ),
        ],
      ),
    );
  }
}
