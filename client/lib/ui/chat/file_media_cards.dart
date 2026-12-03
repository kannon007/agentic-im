part of 'media_viewer.dart';

class MediaFileBubble extends StatelessWidget {
  const MediaFileBubble({
    super.key,
    required this.attachment,
    required this.store,
    required this.roomId,
  });

  final MediaAttachment attachment;
  final AppStore? store;
  final String roomId;

  String _extensionLabel() {
    final dot = attachment.filename.lastIndexOf('.');
    if (dot >= 0 && dot + 1 < attachment.filename.length) {
      final ext = attachment.filename.substring(dot + 1).toUpperCase();
      return ext.length > 4 ? ext.substring(0, 4) : ext;
    }
    return 'FILE';
  }

  @override
  Widget build(BuildContext context) {
    final ext = _extensionLabel();
    final isPdf = ext == 'PDF' ||
        attachment.contentType.toLowerCase() == 'application/pdf';
    return Container(
      margin: const EdgeInsets.only(top: 6),
      constraints: const BoxConstraints(maxWidth: 260),
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      decoration: BoxDecoration(
        color: const Color(0xFFF8FAFC),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: AppColors.borderHairline),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Container(
            width: 34,
            height: 34,
            decoration: BoxDecoration(
              color: isPdf
                  ? const Color(0xFFFEE2E2)
                  : const Color(0xFFEFF6FF),
              borderRadius: BorderRadius.circular(8),
            ),
            alignment: Alignment.center,
            child: Text(
              ext,
              style: TextStyle(
                fontSize: 10.5,
                fontWeight: FontWeight.w800,
                color: isPdf ? AppColors.dangerAccent : AppColors.bubbleSelf,
              ),
            ),
          ),
          const SizedBox(width: 10),
          Flexible(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  attachment.filename,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 12.5,
                    fontWeight: FontWeight.w600,
                    color: AppColors.textPrimary,
                  ),
                ),
                Text(
                  attachment.formattedSize,
                  style: const TextStyle(
                    fontSize: 11,
                    color: AppColors.textMuted,
                  ),
                ),
              ],
            ),
          ),
          const SizedBox(width: 8),
          OutlinedButton.icon(
            onPressed: () => _downloadAttachment(store, roomId, attachment),
            style: OutlinedButton.styleFrom(
              foregroundColor: AppColors.textPrimary,
              backgroundColor: Colors.white,
              side: const BorderSide(color: AppColors.borderHairline),
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
              minimumSize: Size.zero,
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(8),
              ),
            ),
            icon: const LinearIcon(
              LinearIconKind.download,
              size: 12,
              color: AppColors.textPrimary,
            ),
            label: const Text(
              '下载',
              style: TextStyle(fontSize: 11, fontWeight: FontWeight.w600),
            ),
          ),
        ],
      ),
    );
  }
}

class MediaPlayableHtmlBubble extends StatefulWidget {
  const MediaPlayableHtmlBubble({
    super.key,
    required this.attachment,
    required this.store,
    required this.roomId,
  });

  final MediaAttachment attachment;
  final AppStore? store;
  final String roomId;

  @override
  State<MediaPlayableHtmlBubble> createState() =>
      _MediaPlayableHtmlBubbleState();
}

class _MediaPlayableHtmlBubbleState extends State<MediaPlayableHtmlBubble> {
  bool _loadingHtml = false;
  bool _loadingPoster = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        _ensurePosterLoaded();
      }
    });
  }

  @override
  void didUpdateWidget(covariant MediaPlayableHtmlBubble oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.attachment.posterArtifactId !=
            widget.attachment.posterArtifactId ||
        oldWidget.roomId != widget.roomId) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          _ensurePosterLoaded();
        }
      });
    }
  }

  void _ensurePosterLoaded() {
    final store = widget.store;
    if (store == null || widget.roomId.isEmpty) return;

    final posterId = widget.attachment.posterArtifactId;
    if (posterId != null &&
        posterId.isNotEmpty &&
        store.cachedArtifactBytes(posterId) == null &&
        !_loadingPoster) {
      _loadingPoster = true;
      unawaited(
        store.ensureArtifactCached(widget.roomId, posterId).then((_) {
          if (!mounted) return;
          setState(() => _loadingPoster = false);
        }),
      );
    }
  }

  String? _decodePlayableHtml(Uint8List? bytes) {
    if (bytes == null || bytes.isEmpty) {
      widget.store?.showToast('互动网页尚未准备就绪，请稍候重试', isWarn: true);
      return null;
    }
    if (bytes.length > maxPlayableHtmlBytes) {
      widget.store?.showToast('网页体积超过 2 MB，请保存后在浏览器中打开', isWarn: true);
      return null;
    }
    return utf8.decode(bytes, allowMalformed: true);
  }

  Future<String?> _resolveHtmlContentAsync() async {
    final artifactId = widget.attachment.artifactId;
    var htmlBytes = artifactId.isNotEmpty
        ? widget.store?.cachedArtifactBytes(artifactId)
        : null;
    if (htmlBytes == null &&
        artifactId.isNotEmpty &&
        widget.store != null &&
        widget.roomId.isNotEmpty) {
      if (_loadingHtml) return null;
      setState(() => _loadingHtml = true);
      htmlBytes = await widget.store!.ensureArtifactCached(
        widget.roomId,
        artifactId,
      );
      if (!mounted) return null;
      setState(() => _loadingHtml = false);
    }
    if (!mounted) return null;
    return _decodePlayableHtml(htmlBytes);
  }

  Future<void> _openTheater() async {
    final safeUrl = widget.attachment.safePlayableUrl;
    if (widget.attachment.isPlayableUrl && safeUrl != null) {
      await showPlayableHtmlTheater(
        context,
        attachment: widget.attachment,
        sourceUrl: safeUrl,
        store: widget.store,
      );
      return;
    }

    final htmlContent = await _resolveHtmlContentAsync();
    if (!mounted || htmlContent == null) return;
    await showPlayableHtmlTheater(
      context,
      attachment: widget.attachment,
      htmlContent: htmlContent,
      store: widget.store,
    );
  }

  Future<void> _openInBrowserTab() async {
    final safeUrl = widget.attachment.safePlayableUrl;
    if (widget.attachment.isPlayableUrl && safeUrl != null) {
      _launchPlayableInBrowserTab(
        widget.store,
        url: safeUrl,
        title: widget.attachment.displayTitle,
      );
      return;
    }

    // Launch synchronously from cache when available so browser popup blockers allow the user gesture.
    final cachedBytes = widget.attachment.artifactId.isNotEmpty
        ? widget.store?.cachedArtifactBytes(widget.attachment.artifactId)
        : null;
    final String? htmlContent = (cachedBytes != null)
        ? _decodePlayableHtml(cachedBytes)
        : await _resolveHtmlContentAsync();
    if (!mounted || htmlContent == null) return;
    _launchPlayableInBrowserTab(
      widget.store,
      htmlContent: htmlContent,
      title: widget.attachment.displayTitle,
    );
  }

  @override
  Widget build(BuildContext context) {
    final safeUrl = widget.attachment.safePlayableUrl;
    final isUrl = widget.attachment.isPlayableUrl && safeUrl != null;
    final posterId = widget.attachment.posterArtifactId;
    final posterBytes = (posterId != null && posterId.isNotEmpty)
        ? widget.store?.cachedArtifactBytes(posterId)
        : null;
    final ratio = widget.attachment.aspectRatio ?? (16 / 10);

    Widget buildGradientCover() {
      final accent = isUrl ? const Color(0xFF38BDF8) : const Color(0xFF2DD4BF);
      return DecoratedBox(
        decoration: BoxDecoration(
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: [
              const Color(0xFF0F172A),
              isUrl ? const Color(0xFF172554) : const Color(0xFF134E4A),
              const Color(0xFF1E293B),
            ],
          ),
        ),
        child: Stack(
          fit: StackFit.expand,
          children: [
            Align(
              alignment: Alignment.topRight,
              child: FractionallySizedBox(
                widthFactor: 0.55,
                heightFactor: 0.55,
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: RadialGradient(
                      center: const Alignment(0.6, -0.6),
                      radius: 0.9,
                      colors: [
                        accent.withValues(alpha: 0.24),
                        Colors.transparent,
                      ],
                    ),
                  ),
                ),
              ),
            ),
            if (!isUrl && _loadingHtml)
              Align(
                alignment: Alignment.topLeft,
                child: Padding(
                  padding: const EdgeInsets.only(left: 10, top: 10),
                  child: Text(
                    '正在加载互动网页...',
                    style: TextStyle(
                      fontSize: 11,
                      color: Colors.white.withValues(alpha: 0.78),
                    ),
                  ),
                ),
              ),
          ],
        ),
      );
    }

    final Widget backdrop = posterBytes != null
        ? Image.memory(
            posterBytes,
            fit: BoxFit.cover,
            errorBuilder: (_, _, _) => buildGradientCover(),
          )
        : buildGradientCover();

    return ConstrainedBox(
      constraints: const BoxConstraints(maxWidth: 280),
      child: AspectRatio(
        aspectRatio: ratio,
        child: Container(
          decoration: BoxDecoration(
            color: const Color(0xFF0F172A),
            borderRadius: BorderRadius.circular(12),
            border: Border.all(
              color: Colors.black.withValues(alpha: 0.08),
            ),
            boxShadow: const [
              BoxShadow(
                color: Color(0x180F172A),
                blurRadius: 6,
                offset: Offset(0, 2),
              ),
            ],
          ),
          clipBehavior: Clip.antiAlias,
          child: Stack(
            fit: StackFit.expand,
            children: [
              Positioned.fill(
                child: Tooltip(
                  message: '点击在安全沙箱中打开网页',
                  child: Material(
                    color: Colors.transparent,
                    child: InkWell(
                      onTap: () => unawaited(_openTheater()),
                      child: Stack(
                        fit: StackFit.expand,
                        children: [
                          backdrop,
                          Padding(
                            padding: const EdgeInsets.only(bottom: 24),
                            child: Center(
                              child: Container(
                                width: 42,
                                height: 42,
                                decoration: BoxDecoration(
                                  color: Colors.black.withValues(alpha: 0.44),
                                  shape: BoxShape.circle,
                                  border: Border.all(
                                    color: Colors.white.withValues(alpha: 0.85),
                                    width: 1.5,
                                  ),
                                ),
                                alignment: Alignment.center,
                                padding: const EdgeInsets.only(left: 2),
                                child: const LinearIcon(
                                  LinearIconKind.play,
                                  size: 18,
                                  color: Colors.white,
                                ),
                              ),
                            ),
                          ),
                          Positioned(
                            left: 0,
                            right: 0,
                            bottom: 0,
                            height: 64,
                            child: DecoratedBox(
                              decoration: BoxDecoration(
                                gradient: LinearGradient(
                                  begin: Alignment.topCenter,
                                  end: Alignment.bottomCenter,
                                  colors: [
                                    Colors.transparent,
                                    Colors.black.withValues(alpha: 0.82),
                                  ],
                                ),
                              ),
                            ),
                          ),
                          Positioned(
                            left: 10,
                            right: 10,
                            bottom: 8,
                            child: Row(
                              crossAxisAlignment: CrossAxisAlignment.end,
                              children: [
                                Expanded(
                                  child: Column(
                                    crossAxisAlignment: CrossAxisAlignment.start,
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      Text(
                                        widget.attachment.displayTitle,
                                        maxLines: 1,
                                        overflow: TextOverflow.ellipsis,
                                        style: const TextStyle(
                                          fontSize: 12.5,
                                          fontWeight: FontWeight.w700,
                                          color: Colors.white,
                                          shadows: [
                                            Shadow(
                                              color: Colors.black54,
                                              blurRadius: 3,
                                            ),
                                          ],
                                        ),
                                      ),
                                      const SizedBox(height: 2),
                                      Row(
                                        children: [
                                          Container(
                                            padding: const EdgeInsets.symmetric(
                                              horizontal: 5,
                                              vertical: 1,
                                            ),
                                            decoration: BoxDecoration(
                                              color: AppColors.agentAccent
                                                  .withValues(alpha: 0.35),
                                              borderRadius:
                                                  BorderRadius.circular(4),
                                            ),
                                            child: Text(
                                              isUrl ? '网页链接' : '互动网页',
                                              style: const TextStyle(
                                                fontSize: 9.5,
                                                fontWeight: FontWeight.w600,
                                                color: Color(0xFFCCFBF1),
                                              ),
                                            ),
                                          ),
                                          const SizedBox(width: 6),
                                          Flexible(
                                            child: Text(
                                              isUrl
                                                  ? widget
                                                      .attachment.playableHostLabel
                                                  : widget
                                                      .attachment.formattedSize,
                                              maxLines: 1,
                                              overflow: TextOverflow.ellipsis,
                                              style: TextStyle(
                                                fontSize: 10.5,
                                                color: Colors.white
                                                    .withValues(alpha: 0.78),
                                              ),
                                            ),
                                          ),
                                        ],
                                      ),
                                    ],
                                  ),
                                ),
                                const SizedBox(width: 8),
                                Container(
                                  padding: const EdgeInsets.symmetric(
                                    horizontal: 10,
                                    vertical: 5,
                                  ),
                                  decoration: BoxDecoration(
                                    color: AppColors.bubbleSelf,
                                    borderRadius:
                                        BorderRadius.circular(AppRadii.pill),
                                  ),
                                  child: const Row(
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      LinearIcon(
                                        LinearIconKind.play,
                                        size: 11,
                                        color: Colors.white,
                                      ),
                                      SizedBox(width: 4),
                                      Text(
                                        '打开网页',
                                        style: TextStyle(
                                          fontSize: 11,
                                          fontWeight: FontWeight.w600,
                                          color: Colors.white,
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
                ),
              ),
              Positioned(
                top: 8,
                right: 8,
                child: Tooltip(
                  message: '在浏览器新标签页打开',
                  child: Material(
                    color: Colors.black.withValues(alpha: 0.48),
                    shape: const CircleBorder(),
                    child: InkWell(
                      customBorder: const CircleBorder(),
                      onTap: () => unawaited(_openInBrowserTab()),
                      child: Container(
                        width: 32,
                        height: 32,
                        decoration: BoxDecoration(
                          shape: BoxShape.circle,
                          border: Border.all(
                            color: Colors.white.withValues(alpha: 0.25),
                          ),
                        ),
                        alignment: Alignment.center,
                        child: const LinearIcon(
                          LinearIconKind.externalLink,
                          size: 14,
                          color: Colors.white,
                        ),
                      ),
                    ),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
