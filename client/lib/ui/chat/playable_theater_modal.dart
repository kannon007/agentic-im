part of 'media_viewer.dart';

bool _launchPlayableInBrowserTab(
  AppStore? store, {
  String? url,
  String? htmlContent,
  required String title,
}) {
  final cleanUrl = sanitizePlayableWebUrl(url);
  final ok = cleanUrl != null
      ? openPlayableUrlInBrowserTab(cleanUrl)
      : openPlayableHtmlInBrowserTab(
          htmlContent: htmlContent ?? '',
          title: title,
        );
  if (!ok) {
    store?.showToast(
      cleanUrl != null
          ? '无法打开新标签页，请检查浏览器弹窗拦截或复制链接打开'
          : '无法打开新标签页，请检查浏览器弹窗拦截或下载后打开',
      isWarn: true,
    );
  }
  return ok;
}

/// Opens the isolated sandbox theater overlay for either a single HTML file
/// ([htmlContent]) or an external web URL ([sourceUrl]).
Future<void> showPlayableHtmlTheater(
  BuildContext context, {
  required MediaAttachment attachment,
  String? htmlContent,
  String? sourceUrl,
  AppStore? store,
  void Function(String text)? onDraftShare,
}) {
  assert(
    (sourceUrl != null && sourceUrl.trim().isNotEmpty) ||
        (htmlContent != null && htmlContent.isNotEmpty),
  );
  _VoicePlaybackCoordinator.instance.stop();
  return showDialog<void>(
    context: context,
    barrierDismissible: true,
    barrierColor: Colors.black87,
    builder: (ctx) => _PlayableHtmlTheaterDialog(
      attachment: attachment,
      htmlContent: htmlContent,
      sourceUrl: sourceUrl,
      store: store,
      onDraftShare: onDraftShare,
    ),
  );
}

class _PlayableHtmlTheaterDialog extends StatefulWidget {
  const _PlayableHtmlTheaterDialog({
    required this.attachment,
    this.htmlContent,
    this.sourceUrl,
    this.store,
    this.onDraftShare,
  });

  final MediaAttachment attachment;
  final String? htmlContent;
  final String? sourceUrl;
  final AppStore? store;
  final void Function(String text)? onDraftShare;

  @override
  State<_PlayableHtmlTheaterDialog> createState() =>
      _PlayableHtmlTheaterDialogState();
}

class _PlayableHtmlTheaterDialogState
    extends State<_PlayableHtmlTheaterDialog> {
  bool _isFullScreen = false;
  bool _closing = false;
  String? _inlineNotice;
  bool _inlineNoticeWarn = false;
  Timer? _inlineNoticeTimer;

  bool get _isUrlMode => sanitizePlayableWebUrl(widget.sourceUrl) != null;

  @override
  void dispose() {
    _inlineNoticeTimer?.cancel();
    restoreFlutterHostFocus();
    super.dispose();
  }

  void _showInlineNotice(String text, {bool isWarn = false}) {
    _inlineNoticeTimer?.cancel();
    setState(() {
      _inlineNotice = text;
      _inlineNoticeWarn = isWarn;
    });
    _inlineNoticeTimer = Timer(const Duration(milliseconds: 3500), () {
      if (mounted) {
        setState(() => _inlineNotice = null);
      }
    });
  }

  void _closeTheater() {
    if (_closing || !mounted) return;
    _closing = true;
    FocusManager.instance.primaryFocus?.unfocus();
    Navigator.of(context).pop();
    restoreFlutterHostFocus();
  }

  void _handleSandboxDraftShare(String text) {
    if (_closing || !mounted) return;
    _closeTheater();
    if (widget.onDraftShare != null) {
      widget.onDraftShare!(text);
    } else {
      widget.store?.applySandboxDraft(text);
    }
  }

  void _openInBrowser() {
    final ok = _launchPlayableInBrowserTab(
      widget.store,
      url: widget.sourceUrl,
      htmlContent: widget.htmlContent,
      title: widget.attachment.displayTitle,
    );
    if (ok) {
      _showInlineNotice('已在浏览器新标签页打开');
    } else {
      _showInlineNotice(
        _isUrlMode
            ? '浏览器拦截了新标签页弹窗，请允许弹窗后重试'
            : '浏览器拦截了新标签页弹窗，请允许弹窗或点击右侧下载按钮本地打开',
        isWarn: true,
      );
    }
  }

  void _downloadHtml() {
    final content = widget.htmlContent;
    if (content == null || content.isEmpty) return;
    final rawName = widget.attachment.filename.trim();
    final filename = rawName.isEmpty
        ? '${widget.attachment.displayTitle}.html'
        : (rawName.toLowerCase().endsWith('.html') ||
                rawName.toLowerCase().endsWith('.htm')
            ? rawName
            : '$rawName.html');
    final bytes = Uint8List.fromList(utf8.encode(content));
    final ok = triggerBrowserDownload(
      bytes,
      filename,
      'text/html; charset=utf-8',
    );
    final notice = ok ? '已开始下载 $filename' : '已准备文件 $filename';
    widget.store?.showToast(notice);
    _showInlineNotice(notice);
  }

  @override
  Widget build(BuildContext context) {
    final size = MediaQuery.sizeOf(context);
    final compact = size.width < 680;
    final double maxAvailW = math.max(240.0, size.width - (compact ? 16.0 : 32.0));
    final double maxAvailH = math.max(240.0, size.height - (compact ? 20.0 : 32.0));
    final double modalW = _isFullScreen
        ? size.width
        : (compact
            ? maxAvailW
            : math.min(maxAvailW, math.max(640.0, size.width * 0.92)).clamp(240.0, 1440.0));
    final double modalH = _isFullScreen
        ? size.height
        : (compact
            ? maxAvailH
            : math.min(maxAvailH, math.max(480.0, size.height * 0.90)).clamp(240.0, 960.0));
    final double radius = _isFullScreen ? 0.0 : 14.0;

    final hostLabel = widget.attachment.playableHostLabel;
    final titleLine = _isUrlMode
        ? (hostLabel.isNotEmpty && hostLabel != widget.attachment.displayTitle
            ? '${widget.attachment.displayTitle} · $hostLabel'
            : widget.attachment.displayTitle)
        : '${widget.attachment.displayTitle} · ${widget.attachment.formattedSize}';

    return Dialog(
      backgroundColor: Colors.transparent,
      elevation: 0,
      insetPadding: _isFullScreen
          ? EdgeInsets.zero
          : EdgeInsets.all(compact ? 8 : 16),
      child: SizedBox(
        key: const ValueKey<String>('playable-html-theater-window'),
        width: modalW,
        height: modalH,
        child: DecoratedBox(
          decoration: BoxDecoration(
            color: const Color(0xFF0F172A),
            borderRadius: BorderRadius.circular(radius),
            border: _isFullScreen
                ? null
                : Border.all(color: Colors.white.withValues(alpha: 0.14)),
            boxShadow: _isFullScreen
                ? null
                : const [
                    BoxShadow(
                      color: Color(0x88000000),
                      blurRadius: 32,
                      offset: Offset(0, 12),
                    ),
                  ],
          ),
          child: ClipRRect(
            borderRadius: BorderRadius.circular(radius),
            child: Column(
              children: [
                MouseRegion(
                  onEnter: (_) => restoreFlutterHostFocus(),
                  child: Listener(
                    behavior: HitTestBehavior.translucent,
                    onPointerDown: (_) => restoreFlutterHostFocus(),
                    child: Container(
                      height: 46,
                      padding: const EdgeInsets.only(left: 14, right: 6),
                      decoration: BoxDecoration(
                        color: const Color(0xFF0F172A),
                        border: Border(
                          bottom: BorderSide(
                            color: Colors.white.withValues(alpha: 0.10),
                          ),
                        ),
                      ),
                      child: Row(
                    children: [
                      Expanded(
                        child: Text(
                          titleLine,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                            fontSize: compact ? 13 : 13.5,
                            fontWeight: FontWeight.w600,
                            color: Colors.white,
                          ),
                        ),
                      ),
                      const SizedBox(width: 8),
                      if (compact)
                        IconButton(
                          tooltip: '在浏览器新标签页打开',
                          onPressed: _openInBrowser,
                          visualDensity: VisualDensity.compact,
                          icon: const LinearIcon(
                            LinearIconKind.externalLink,
                            size: 16,
                            color: Colors.white,
                          ),
                        )
                      else
                        Tooltip(
                          message: '在浏览器新标签页打开',
                          child: OutlinedButton.icon(
                            onPressed: _openInBrowser,
                            style: OutlinedButton.styleFrom(
                              foregroundColor: Colors.white,
                              side: BorderSide(
                                color: Colors.white.withValues(alpha: 0.25),
                              ),
                              backgroundColor:
                                  Colors.white.withValues(alpha: 0.08),
                              padding: const EdgeInsets.symmetric(
                                horizontal: 10,
                                vertical: 4,
                              ),
                              minimumSize: const Size(0, 30),
                              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                              shape: RoundedRectangleBorder(
                                borderRadius:
                                    BorderRadius.circular(AppRadii.pill),
                              ),
                            ),
                            icon: const LinearIcon(
                              LinearIconKind.externalLink,
                              size: 13,
                              color: Colors.white,
                            ),
                            label: const Text(
                              '浏览器打开',
                              style: TextStyle(
                                fontSize: 12,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ),
                      if (!_isUrlMode) ...[
                        const SizedBox(width: 2),
                        IconButton(
                          tooltip: '下载 HTML 文件',
                          onPressed: _downloadHtml,
                          visualDensity: VisualDensity.compact,
                          icon: const LinearIcon(
                            LinearIconKind.download,
                            size: 16,
                            color: Colors.white,
                          ),
                        ),
                      ],
                      const SizedBox(width: 2),
                      IconButton(
                        tooltip: _isFullScreen ? '还原窗口' : '铺满窗口',
                        onPressed: () =>
                            setState(() => _isFullScreen = !_isFullScreen),
                        visualDensity: VisualDensity.compact,
                        icon: LinearIcon(
                          _isFullScreen
                              ? LinearIconKind.minimize
                              : LinearIconKind.maximize,
                          size: 15,
                          color: Colors.white,
                        ),
                      ),
                      const SizedBox(width: 2),
                      IconButton(
                        tooltip: '关闭预览',
                        onPressed: _closeTheater,
                        visualDensity: VisualDensity.compact,
                        icon: const LinearIcon(
                          LinearIconKind.close,
                          size: 16,
                          color: Colors.white,
                        ),
                      ),
                    ],
                  ),
                    ),
                  ),
                ),
                if (_inlineNotice != null)
                  Container(
                    width: double.infinity,
                    padding: const EdgeInsets.symmetric(
                      horizontal: 12,
                      vertical: 6,
                    ),
                    decoration: BoxDecoration(
                      color: _inlineNoticeWarn
                          ? const Color(0xFF451A03)
                          : const Color(0xFF0F292E),
                      border: Border(
                        bottom: BorderSide(
                          color: (_inlineNoticeWarn
                                  ? const Color(0xFFF59E0B)
                                  : const Color(0xFF2DD4BF))
                              .withValues(alpha: 0.35),
                        ),
                      ),
                    ),
                    child: Text(
                      _inlineNotice!,
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w500,
                        color: _inlineNoticeWarn
                            ? const Color(0xFFFDE68A)
                            : const Color(0xFF99F6E4),
                      ),
                    ),
                  ),
                Expanded(
                  child: buildPlayableHtmlPlayer(
                    htmlContent: widget.htmlContent,
                    sourceUrl: widget.sourceUrl,
                    title: widget.attachment.displayTitle,
                    onDraftShare: _handleSandboxDraftShare,
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
