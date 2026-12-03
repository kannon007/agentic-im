part of 'chat_stage.dart';

class _QuickMenuPopup extends StatelessWidget {
  const _QuickMenuPopup({
    required this.store,
    required this.room,
    required this.type,
    required this.onClose,
    required this.onInsertText,
    required this.onPickMedia,
    required this.onOpenPlayableUrlModal,
    required this.onStartVoice,
  });

  final AppStore store;
  final RoomState room;
  final _QuickMenuType type;
  final VoidCallback onClose;
  final void Function(String value, {bool append}) onInsertText;
  final void Function(String accept) onPickMedia;
  final VoidCallback onOpenPlayableUrlModal;
  final VoidCallback onStartVoice;

  @override
  Widget build(BuildContext context) {
    final chips = <Widget>[];
    if (type == _QuickMenuType.attach) {
      chips.addAll([
        _QuickChip(
          icon: LinearIconKind.image,
          label: '发送图片',
          onTap: () => onPickMedia('image/png,image/jpeg,image/webp,image/gif'),
        ),
        _QuickChip(
          icon: LinearIconKind.video,
          label: '发送视频',
          onTap: () => onPickMedia('video/mp4,video/webm'),
        ),
        _QuickChip(
          icon: LinearIconKind.file,
          label: '发送文件',
          onTap: () => onPickMedia('*/*'),
        ),
        _QuickChip(
          icon: LinearIconKind.code,
          label: '互动网页',
          onTap: () => onPickMedia('.html,.htm,text/html'),
        ),
        _QuickChip(
          icon: LinearIconKind.link,
          label: '互动网址',
          onTap: onOpenPlayableUrlModal,
        ),
        _QuickChip(
          icon: LinearIconKind.mic,
          label: '录制语音',
          onTap: onStartVoice,
        ),
        _QuickChip(
          icon: LinearIconKind.play,
          label: '上传语音',
          onTap: () => onPickMedia('.wav,.webm,.ogg,.mp3,audio/*'),
        ),
      ]);
    } else if (type == _QuickMenuType.emoji) {
      const emojis = ['👍', '😄', '🎉', '🔥', '❤️', '👌', '🚀', '🤔'];
      for (final e in emojis) {
        chips.add(
          _QuickChip(
            label: e,
            onTap: () => onInsertText(e, append: true),
          ),
        );
      }
    } else if (type == _QuickMenuType.at) {
      final activeBots = room.botsInRoom
          .map((rb) => store.findBot(rb.botId))
          .where((b) => b != null && b.enabled)
          .cast<BotAccount>()
          .toList();
      for (final b in activeBots) {
        chips.add(
          _QuickChip(
            label: '@${b.name}',
            onTap: () => onInsertText('@${b.name} '),
          ),
        );
      }
      for (final uid in room.members.where((id) => id != store.actorId)) {
        final u = store.users[uid];
        if (u != null) {
          chips.add(
            _QuickChip(
              label: '@${u.shortName}',
              onTap: () => onInsertText('@${u.shortName} '),
            ),
          );
        }
      }
      if (chips.isEmpty) {
        chips.add(
          _QuickChip(
            label: '当前会话无可提及对象',
            onTap: onClose,
          ),
        );
      }
    } else if (type == _QuickMenuType.slash) {
      if (room.type == RoomType.group) {
        if (room.isAdmin(store.actorId) && room.botsInRoom.isNotEmpty) {
          final firstBot = store.findBot(room.botsInRoom.first.botId);
          if (firstBot != null) {
            chips.add(
              _QuickChip(
                label: '让群内 Bot 创建群应用',
                onTap: () => onInsertText('@${firstBot.name} 帮群里建一个待办清单'),
              ),
            );
          }
        }
        if (chips.isEmpty) {
          chips.add(
            _QuickChip(
              label: '暂无快捷指令',
              onTap: onClose,
            ),
          );
        }
      } else if (room.type == RoomType.dmBot) {
        chips.addAll([
          _QuickChip(
            label: '总结今天未读重点',
            onTap: () => onInsertText('帮我总结今天各群里的重点事项'),
          ),
          _QuickChip(
            label: '检查近期任务进度',
            onTap: () => onInsertText('帮我看看最近任务清单进度'),
          ),
        ]);
      }
    }

    return Container(
      padding: const EdgeInsets.all(6),
      decoration: BoxDecoration(
        color: AppColors.bgApp,
        borderRadius: BorderRadius.circular(12),
        border: Border.all(color: AppColors.borderHairline),
        boxShadow: const [
          BoxShadow(
            color: Color(0x1E0F172A),
            blurRadius: 20,
            offset: Offset(0, 8),
          ),
        ],
      ),
      child: Wrap(spacing: 6, runSpacing: 6, children: chips),
    );
  }
}

class _QuickChip extends StatelessWidget {
  const _QuickChip({
    this.icon,
    required this.label,
    required this.onTap,
  });

  final LinearIconKind? icon;
  final String label;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(AppRadii.pill),
      child: Container(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
        decoration: BoxDecoration(
          color: AppColors.surfaceSubtle,
          borderRadius: BorderRadius.circular(AppRadii.pill),
          border: Border.all(color: AppColors.borderHairline),
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (icon != null) ...[
              LinearIcon(icon!, size: 13, color: AppColors.textPrimary),
              const SizedBox(width: 5),
            ],
            Text(
              label,
              style: const TextStyle(
                fontSize: 12,
                fontWeight: FontWeight.w600,
                color: AppColors.textPrimary,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _SendPlayableUrlDialog extends StatefulWidget {
  const _SendPlayableUrlDialog({required this.store});

  final AppStore store;

  @override
  State<_SendPlayableUrlDialog> createState() => _SendPlayableUrlDialogState();
}

class _SendPlayableUrlDialogState extends State<_SendPlayableUrlDialog> {
  final TextEditingController _urlCtrl = TextEditingController();
  final TextEditingController _titleCtrl = TextEditingController();
  String? _urlError;
  bool _sending = false;

  @override
  void dispose() {
    _urlCtrl.dispose();
    _titleCtrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_sending) return;
    final safeUrl = sanitizePlayableWebUrl(_urlCtrl.text);
    if (safeUrl == null) {
      setState(() => _urlError = '请输入有效的 http:// 或 https:// 网址');
      return;
    }
    setState(() {
      _urlError = null;
      _sending = true;
    });
    final ok = await widget.store.sendPlayableUrl(
      url: safeUrl,
      title: _titleCtrl.text,
    );
    if (!mounted) return;
    if (ok) {
      Navigator.of(context).pop();
    } else {
      setState(() => _sending = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return ProtoDialogShell(
      maxWidth: 420,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          const ProtoModalHeader(
            title: '发送互动网址',
            subtitle: '输入互动网页地址（支持加载外部资源，在独立沙箱中打开）',
          ),
          const SizedBox(height: 14),
          ProtoFormField(
            label: '网页地址',
            controller: _urlCtrl,
            hintText: 'https://example.com/page/',
            autofocus: true,
            errorText: _urlError,
            keyboardType: TextInputType.url,
            textInputAction: TextInputAction.next,
            onChanged: (_) {
              if (_urlError != null) {
                setState(() => _urlError = null);
              }
            },
          ),
          const SizedBox(height: 12),
          ProtoFormField(
            label: '卡片标题（可选）',
            controller: _titleCtrl,
            hintText: '例如：互动演示 / 实用工具 / 小游戏',
            textInputAction: TextInputAction.done,
            onSubmitted: (_) => unawaited(_submit()),
          ),
          const SizedBox(height: 16),
          ProtoModalFooter(
            confirmLabel: '发送',
            isBusy: _sending,
            onConfirm: () => unawaited(_submit()),
          ),
        ],
      ),
    );
  }
}
