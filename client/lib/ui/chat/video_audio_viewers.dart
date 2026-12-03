part of 'media_viewer.dart';

String _formatVideoDuration(int durationMs) {
  final totalSeconds = (durationMs / 1000).round().clamp(1, 35999);
  final mins = totalSeconds ~/ 60;
  final secs = totalSeconds % 60;
  return '$mins:${secs.toString().padLeft(2, '0')}';
}

/// Opens a full-screen dark cinema video player dialog matching [showMediaLightbox].
Future<void> showVideoLightbox(
  BuildContext context, {
  required MediaAttachment attachment,
  required String blobUrl,
  Uint8List? bytes,
  AppStore? store,
  String roomId = '',
}) {
  _VoicePlaybackCoordinator.instance.stop();
  return showDialog<void>(
    context: context,
    barrierColor: Colors.black87,
    builder: (ctx) => _VideoLightboxDialog(
      attachment: attachment,
      blobUrl: blobUrl,
      bytes: bytes,
      store: store,
      roomId: roomId,
    ),
  );
}

class _VideoLightboxDialog extends StatelessWidget {
  const _VideoLightboxDialog({
    required this.attachment,
    required this.blobUrl,
    this.bytes,
    this.store,
    this.roomId = '',
  });

  final MediaAttachment attachment;
  final String blobUrl;
  final Uint8List? bytes;
  final AppStore? store;
  final String roomId;

  @override
  Widget build(BuildContext context) {
    return Dialog(
      backgroundColor: Colors.transparent,
      insetPadding: const EdgeInsets.all(16),
      child: Column(
        children: [
          Row(
            children: [
              Expanded(
                child: Text(
                  '${attachment.filename} · ${attachment.formattedSize}',
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                    color: Colors.white,
                  ),
                ),
              ),
              const SizedBox(width: 12),
              OutlinedButton.icon(
                onPressed: () {
                  final data = bytes;
                  if (data != null) {
                    final ok = triggerBrowserDownload(
                      data,
                      attachment.filename,
                      attachment.contentType,
                    );
                    store?.showToast(
                      ok
                          ? '已保存视频 ${attachment.filename}'
                          : '已准备视频 ${attachment.filename}',
                    );
                  } else {
                    unawaited(_downloadAttachment(store, roomId, attachment));
                  }
                },
                style: OutlinedButton.styleFrom(
                  foregroundColor: Colors.white,
                  side: BorderSide(
                    color: Colors.white.withValues(alpha: 0.35),
                  ),
                  backgroundColor: Colors.white.withValues(alpha: 0.12),
                  padding: const EdgeInsets.symmetric(
                    horizontal: 12,
                    vertical: 6,
                  ),
                  shape: RoundedRectangleBorder(
                    borderRadius: BorderRadius.circular(AppRadii.pill),
                  ),
                ),
                icon: const LinearIcon(
                  LinearIconKind.download,
                  size: 14,
                  color: Colors.white,
                ),
                label: const Text(
                  '保存视频',
                  style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
                ),
              ),
              const SizedBox(width: 8),
              IconButton(
                tooltip: '关闭预览',
                onPressed: () => Navigator.of(context).pop(),
                style: IconButton.styleFrom(
                  backgroundColor: Colors.white.withValues(alpha: 0.14),
                ),
                icon: const LinearIcon(
                  LinearIconKind.close,
                  size: 16,
                  color: Colors.white,
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Expanded(
            child: Center(
              child: ConstrainedBox(
                constraints: const BoxConstraints(
                  maxWidth: 880,
                  maxHeight: 520,
                ),
                child: AspectRatio(
                  aspectRatio: 16 / 9,
                  child: buildInlineVideoPlayer(
                    blobUrl: blobUrl,
                    filename: attachment.filename,
                    autoplay: true,
                    width: 880,
                    height: 495,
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

class MediaVideoBubble extends StatefulWidget {
  const MediaVideoBubble({
    super.key,
    required this.attachment,
    required this.store,
    required this.roomId,
  });

  final MediaAttachment attachment;
  final AppStore? store;
  final String roomId;

  @override
  State<MediaVideoBubble> createState() => _MediaVideoBubbleState();
}

class _MediaVideoBubbleState extends State<MediaVideoBubble> {
  String? _blobUrl;
  bool _hasBytes = false;
  bool _loading = false;
  int? _videoDurationMs;

  @override
  void initState() {
    super.initState();
    _videoDurationMs = widget.attachment.durationMs;
    _prepareVideo();
  }

  @override
  void didUpdateWidget(covariant MediaVideoBubble oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.attachment.artifactId != widget.attachment.artifactId ||
        oldWidget.roomId != widget.roomId) {
      _revokeUrl();
      _hasBytes = false;
      _videoDurationMs = widget.attachment.durationMs;
      _prepareVideo();
    }
  }

  void _revokeUrl() {
    final url = _blobUrl;
    _blobUrl = null;
    if (url != null) {
      revokeMediaBlobUrl(url);
    }
  }

  void _prepareVideo() {
    final cached = widget.store?.cachedArtifactBytes(widget.attachment.artifactId);
    if (cached != null) {
      _applyBytes(cached);
      return;
    }
    if (widget.store != null && widget.roomId.isNotEmpty) {
      _loading = true;
      unawaited(
        widget.store!
            .ensureArtifactCached(widget.roomId, widget.attachment.artifactId)
            .then((bytes) {
          if (!mounted) return;
          setState(() {
            _loading = false;
            if (bytes != null) {
              _applyBytes(bytes);
            }
          });
        }),
      );
    }
  }

  void _applyBytes(Uint8List bytes) {
    _revokeUrl();
    _hasBytes = true;
    _blobUrl = createMediaBlobUrl(bytes, widget.attachment.contentType);
  }

  Future<void> _openTheaterPlayer() async {
    var cached = widget.store?.cachedArtifactBytes(widget.attachment.artifactId);
    if (cached == null && widget.store != null && widget.roomId.isNotEmpty) {
      setState(() => _loading = true);
      cached = await widget.store!.ensureArtifactCached(
        widget.roomId,
        widget.attachment.artifactId,
      );
      if (!mounted) return;
      setState(() {
        _loading = false;
        if (cached != null) {
          _applyBytes(cached);
        }
      });
    }
    if (!mounted) return;
    if (!_hasBytes) {
      widget.store?.showToast('视频尚未准备就绪，请稍候重试', isWarn: true);
      return;
    }
    await showVideoLightbox(
      context,
      attachment: widget.attachment,
      blobUrl: _blobUrl ?? '',
      bytes: cached,
      store: widget.store,
      roomId: widget.roomId,
    );
  }

  @override
  void dispose() {
    _revokeUrl();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final footerText = (_videoDurationMs != null && _videoDurationMs! > 0)
        ? _formatVideoDuration(_videoDurationMs!)
        : widget.attachment.formattedSize;

    return Tooltip(
      message: '点击播放视频',
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: () => unawaited(_openTheaterPlayer()),
          borderRadius: BorderRadius.circular(12),
          child: Container(
            width: 240,
            height: 152,
            decoration: BoxDecoration(
              color: const Color(0xFF0F172A),
              borderRadius: BorderRadius.circular(12),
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
                if (_hasBytes)
                  IgnorePointer(
                    child: buildVideoPreviewPoster(
                      blobUrl: _blobUrl ?? '',
                      onDurationLoaded: (ms) {
                        if (!mounted || ms <= 0 || _videoDurationMs == ms) {
                          return;
                        }
                        setState(() => _videoDurationMs = ms);
                      },
                    ),
                  )
                else
                  Center(
                    child: Text(
                      _loading ? '加载中...' : '视频',
                      style: TextStyle(
                        fontSize: 12,
                        color: Colors.white.withValues(alpha: 0.72),
                      ),
                    ),
                  ),
                Positioned(
                  left: 0,
                  right: 0,
                  bottom: 0,
                  height: 46,
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: [
                          Colors.transparent,
                          Colors.black.withValues(alpha: 0.58),
                        ],
                      ),
                    ),
                  ),
                ),
                Center(
                  child: Container(
                    width: 46,
                    height: 46,
                    decoration: BoxDecoration(
                      color: Colors.black.withValues(alpha: 0.45),
                      shape: BoxShape.circle,
                      border: Border.all(
                        color: Colors.white.withValues(alpha: 0.88),
                        width: 1.5,
                      ),
                    ),
                    alignment: Alignment.center,
                    padding: const EdgeInsets.only(left: 2),
                    child: const LinearIcon(
                      LinearIconKind.play,
                      size: 19,
                      color: Colors.white,
                    ),
                  ),
                ),
                Positioned(
                  right: 10,
                  bottom: 8,
                  child: Text(
                    footerText,
                    style: const TextStyle(
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                      color: Colors.white,
                      shadows: [
                        Shadow(
                          color: Colors.black54,
                          blurRadius: 3,
                        ),
                      ],
                    ),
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
