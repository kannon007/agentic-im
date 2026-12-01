import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;
import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../models/im_models.dart';
import '../../services/playable_html_sanitizer.dart';
import '../../services/web_media.dart';
import '../../state/app_store.dart';
import '../../theme/app_theme.dart';
import 'playable_html_sandbox.dart';

/// Unified rich media attachment renderer for chat bubbles.
class MediaAttachmentView extends StatelessWidget {
  const MediaAttachmentView({
    super.key,
    required this.attachment,
    required this.store,
    required this.roomId,
    required this.isSelf,
    this.samePrev = false,
    this.sameNext = false,
  });

  final MediaAttachment attachment;
  final AppStore? store;
  final String roomId;
  final bool isSelf;
  final bool samePrev;
  final bool sameNext;

  @override
  Widget build(BuildContext context) {
    if (attachment.isImage) {
      return MediaImageBubble(
        attachment: attachment,
        store: store,
        roomId: roomId,
      );
    }
    if (attachment.isVideo) {
      return MediaVideoBubble(
        attachment: attachment,
        store: store,
        roomId: roomId,
      );
    }
    if (attachment.isAudio) {
      return MediaVoiceBubble(
        attachment: attachment,
        store: store,
        roomId: roomId,
        isSelf: isSelf,
        samePrev: samePrev,
        sameNext: sameNext,
      );
    }
    if (attachment.isPlayableHtml) {
      return MediaPlayableHtmlBubble(
        attachment: attachment,
        store: store,
        roomId: roomId,
      );
    }
    return MediaFileBubble(
      attachment: attachment,
      store: store,
      roomId: roomId,
    );
  }
}

Future<void> _downloadAttachment(
  AppStore? store,
  String roomId,
  MediaAttachment attachment,
) async {
  Uint8List? bytes = store?.cachedArtifactBytes(attachment.artifactId);
  if (bytes == null && store != null && roomId.isNotEmpty) {
    bytes = await store.downloadArtifactBytes(roomId, attachment.artifactId);
  }
  if (bytes == null) {
    store?.showToast('文件暂不可下载', isWarn: true);
    return;
  }
  final triggered = triggerBrowserDownload(
    bytes,
    attachment.filename,
    attachment.contentType,
  );
  store?.showToast(
    triggered
        ? '已开始下载 ${attachment.filename}'
        : '已准备文件 ${attachment.filename}',
  );
}

/// Opens a full-screen dark Lightbox with pinch/scroll zoom and original download.
Future<void> showMediaLightbox(
  BuildContext context, {
  required Uint8List bytes,
  required MediaAttachment attachment,
  AppStore? store,
}) {
  return showDialog<void>(
    context: context,
    barrierColor: Colors.black87,
    builder: (ctx) => _MediaLightboxDialog(
      bytes: bytes,
      attachment: attachment,
      store: store,
    ),
  );
}

class _MediaLightboxDialog extends StatelessWidget {
  const _MediaLightboxDialog({
    required this.bytes,
    required this.attachment,
    this.store,
  });

  final Uint8List bytes;
  final MediaAttachment attachment;
  final AppStore? store;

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
                  final ok = triggerBrowserDownload(
                    bytes,
                    attachment.filename,
                    attachment.contentType,
                  );
                  store?.showToast(
                    ok
                        ? '已保存原图 ${attachment.filename}'
                        : '已准备原图 ${attachment.filename}',
                  );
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
                  '保存原图',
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
              child: InteractiveViewer(
                minScale: 0.5,
                maxScale: 4.0,
                child: Image.memory(
                  bytes,
                  fit: BoxFit.contain,
                  errorBuilder: (_, _, _) => Container(
                    padding: const EdgeInsets.all(24),
                    decoration: BoxDecoration(
                      color: const Color(0xFF1E293B),
                      borderRadius: BorderRadius.circular(12),
                    ),
                    child: const Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        LinearIcon(
                          LinearIconKind.image,
                          size: 32,
                          color: Colors.white,
                        ),
                        SizedBox(height: 8),
                        Text(
                          '无法解码图片预览',
                          style: TextStyle(color: Colors.white, fontSize: 13),
                        ),
                      ],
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

class MediaImageBubble extends StatelessWidget {
  const MediaImageBubble({
    super.key,
    required this.attachment,
    required this.store,
    required this.roomId,
  });

  final MediaAttachment attachment;
  final AppStore? store;
  final String roomId;

  @override
  Widget build(BuildContext context) {
    final cached = store?.cachedArtifactBytes(attachment.artifactId);
    if (cached == null && store != null && roomId.isNotEmpty) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        unawaited(store!.ensureArtifactCached(roomId, attachment.artifactId));
      });
    }

    return Container(
      margin: const EdgeInsets.only(top: 6),
      constraints: const BoxConstraints(maxWidth: 240),
      decoration: BoxDecoration(
        color: const Color(0xFFF8FAFC),
        borderRadius: BorderRadius.circular(11),
        border: Border.all(color: AppColors.borderHairline),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          if (cached != null)
            InkWell(
              onTap: () => showMediaLightbox(
                context,
                bytes: cached,
                attachment: attachment,
                store: store,
              ),
              child: Stack(
                children: [
                  Image.memory(
                    cached,
                    width: 240,
                    height: 132,
                    fit: BoxFit.cover,
                    errorBuilder: (_, _, _) => Container(
                      width: 240,
                      height: 92,
                      color: const Color(0xFFE0F2FE),
                      alignment: Alignment.center,
                      child: const LinearIcon(
                        LinearIconKind.image,
                        size: 24,
                        color: AppColors.agentAccent,
                      ),
                    ),
                  ),
                  Positioned(
                    right: 6,
                    bottom: 6,
                    child: Container(
                      padding: const EdgeInsets.all(5),
                      decoration: BoxDecoration(
                        color: Colors.black.withValues(alpha: 0.48),
                        borderRadius: BorderRadius.circular(99),
                      ),
                      child: const LinearIcon(
                        LinearIconKind.zoomIn,
                        size: 12,
                        color: Colors.white,
                      ),
                    ),
                  ),
                ],
              ),
            )
          else
            Container(
              width: 240,
              height: 92,
              color: const Color(0xFFE0F2FE),
              alignment: Alignment.center,
              child: const LinearIcon(
                LinearIconKind.image,
                size: 24,
                color: AppColors.agentAccent,
              ),
            ),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
            child: Row(
              children: [
                Expanded(
                  child: Text(
                    '${attachment.filename} · ${attachment.formattedSize}',
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: const TextStyle(
                      fontSize: 11,
                      fontWeight: FontWeight.w600,
                      color: AppColors.textSecondary,
                    ),
                  ),
                ),
                const SizedBox(width: 6),
                InkWell(
                  onTap: () => _downloadAttachment(store, roomId, attachment),
                  borderRadius: BorderRadius.circular(6),
                  child: const Padding(
                    padding: EdgeInsets.all(2),
                    child: LinearIcon(
                      LinearIconKind.download,
                      size: 13,
                      color: AppColors.textSecondary,
                    ),
                  ),
                ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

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

/// Ensures at most one voice bubble plays at a time across the timeline.
class _VoicePlaybackCoordinator {
  _VoicePlaybackCoordinator._();

  static final _VoicePlaybackCoordinator instance =
      _VoicePlaybackCoordinator._();

  final ValueNotifier<String?> activeArtifactId = ValueNotifier<String?>(null);
  VoicePlaybackHandle? _handle;

  void stop() {
    final handle = _handle;
    _handle = null;
    activeArtifactId.value = null;
    handle?.stop();
  }

  void play(
    String artifactId,
    String blobUrl, {
    required void Function(String message) onError,
  }) {
    stop();
    activeArtifactId.value = artifactId;
    _handle = playVoiceBlobUrl(
      blobUrl,
      onEnded: () {
        if (activeArtifactId.value == artifactId) {
          _handle = null;
          activeArtifactId.value = null;
        }
      },
      onError: (msg) {
        if (activeArtifactId.value == artifactId) {
          _handle = null;
          activeArtifactId.value = null;
        }
        onError(msg);
      },
    );
  }
}

class MediaVoiceBubble extends StatefulWidget {
  const MediaVoiceBubble({
    super.key,
    required this.attachment,
    required this.store,
    required this.roomId,
    required this.isSelf,
    this.samePrev = false,
    this.sameNext = false,
  });

  final MediaAttachment attachment;
  final AppStore? store;
  final String roomId;
  final bool isSelf;
  final bool samePrev;
  final bool sameNext;

  @override
  State<MediaVoiceBubble> createState() => _MediaVoiceBubbleState();
}

class _MediaVoiceBubbleState extends State<MediaVoiceBubble> {
  String? _blobUrl;
  bool _loading = false;
  Timer? _waveTimer;
  int _waveStep = 3;

  bool get _isPlaying =>
      _VoicePlaybackCoordinator.instance.activeArtifactId.value ==
      widget.attachment.artifactId;

  @override
  void initState() {
    super.initState();
    _VoicePlaybackCoordinator.instance.activeArtifactId.addListener(
      _onPlaybackStateChanged,
    );
    _prepareAudio();
  }

  @override
  void didUpdateWidget(covariant MediaVoiceBubble oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.attachment.artifactId != widget.attachment.artifactId ||
        oldWidget.roomId != widget.roomId) {
      if (_VoicePlaybackCoordinator.instance.activeArtifactId.value ==
          oldWidget.attachment.artifactId) {
        _VoicePlaybackCoordinator.instance.stop();
      }
      _revokeUrl();
      _prepareAudio();
    }
  }

  void _onPlaybackStateChanged() {
    if (!mounted) return;
    if (_isPlaying) {
      if (_waveTimer == null) {
        _waveStep = 1;
        _waveTimer = Timer.periodic(const Duration(milliseconds: 340), (_) {
          if (!mounted || !_isPlaying) return;
          setState(() => _waveStep = (_waveStep % 3) + 1);
        });
      }
    } else {
      _waveTimer?.cancel();
      _waveTimer = null;
      _waveStep = 3;
    }
    setState(() {});
  }

  void _revokeUrl() {
    final url = _blobUrl;
    _blobUrl = null;
    if (url != null) {
      revokeMediaBlobUrl(url);
    }
  }

  void _prepareAudio() {
    final cached = widget.store?.cachedArtifactBytes(widget.attachment.artifactId);
    if (cached != null) {
      _revokeUrl();
      _blobUrl = createMediaBlobUrl(cached, widget.attachment.contentType);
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
              _revokeUrl();
              _blobUrl = createMediaBlobUrl(bytes, widget.attachment.contentType);
            }
          });
        }),
      );
    }
  }

  Future<void> _togglePlayback() async {
    if (_isPlaying) {
      _VoicePlaybackCoordinator.instance.stop();
      return;
    }

    if (_blobUrl == null &&
        widget.store != null &&
        widget.roomId.isNotEmpty) {
      setState(() => _loading = true);
      final bytes = await widget.store!.ensureArtifactCached(
        widget.roomId,
        widget.attachment.artifactId,
      );
      if (!mounted) return;
      setState(() {
        _loading = false;
        if (bytes != null) {
          _revokeUrl();
          _blobUrl = createMediaBlobUrl(bytes, widget.attachment.contentType);
        }
      });
    }

    final url = _blobUrl;
    if (url == null) {
      final cached = widget.store?.cachedArtifactBytes(widget.attachment.artifactId);
      if (cached == null) {
        widget.store?.showToast('语音加载失败，请重试', isWarn: true);
        return;
      }
      _blobUrl = createMediaBlobUrl(cached, widget.attachment.contentType);
    }

    _VoicePlaybackCoordinator.instance.play(
      widget.attachment.artifactId,
      _blobUrl ?? '',
      onError: (msg) {
        if (mounted) {
          widget.store?.showToast(msg, isWarn: true);
        }
      },
    );
  }

  @override
  void dispose() {
    _waveTimer?.cancel();
    _VoicePlaybackCoordinator.instance.activeArtifactId.removeListener(
      _onPlaybackStateChanged,
    );
    if (_isPlaying) {
      _VoicePlaybackCoordinator.instance.stop();
    }
    _revokeUrl();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final isSelf = widget.isSelf;
    final durMs = widget.attachment.durationMs;
    final seconds = (durMs != null && durMs > 0)
        ? (durMs / 1000).round().clamp(1, 60)
        : 0;
    final durLabel = seconds > 0 ? '$seconds"' : '语音';
    final bubbleWidth = seconds > 0
        ? (86.0 + (seconds / 60.0) * 124.0).clamp(88.0, 210.0)
        : 98.0;

    final topRight =
        isSelf && widget.samePrev ? AppRadii.bubbleTail : AppRadii.bubble;
    final bottomRight = isSelf ? AppRadii.bubbleTail : AppRadii.bubble;
    final topLeft =
        !isSelf && widget.samePrev ? AppRadii.bubbleTail : AppRadii.bubble;
    final bottomLeft = !isSelf ? AppRadii.bubbleTail : AppRadii.bubble;

    final inkColor = isSelf ? Colors.white : AppColors.textPrimary;
    final activeArcs = _isPlaying ? _waveStep : 3;

    final borderRadius = BorderRadius.only(
      topLeft: Radius.circular(topLeft),
      topRight: Radius.circular(topRight),
      bottomLeft: Radius.circular(bottomLeft),
      bottomRight: Radius.circular(bottomRight),
    );

    return Tooltip(
      message: _isPlaying ? '点击暂停语音' : '点击播放语音',
      child: Material(
        color: Colors.transparent,
        child: InkWell(
          onTap: () => unawaited(_togglePlayback()),
          borderRadius: borderRadius,
          child: Container(
            width: bubbleWidth,
            height: 40,
            padding: const EdgeInsets.symmetric(horizontal: 14),
            decoration: BoxDecoration(
              color: isSelf ? AppColors.bubbleSelf : AppColors.bubbleOther,
              borderRadius: borderRadius,
              border: isSelf
                  ? null
                  : Border.all(color: AppColors.borderHairline),
              boxShadow: [
                BoxShadow(
                  color: isSelf
                      ? const Color(0x3D2563EB)
                      : const Color(0x0F0F172A),
                  blurRadius: isSelf ? 3 : 2,
                  offset: const Offset(0, 1),
                ),
              ],
            ),
            child: Row(
              mainAxisAlignment:
                  isSelf ? MainAxisAlignment.end : MainAxisAlignment.start,
              children: isSelf
                  ? [
                      if (_loading)
                        SizedBox(
                          width: 12,
                          height: 12,
                          child: CircularProgressIndicator(
                            strokeWidth: 1.6,
                            color: inkColor.withValues(alpha: 0.85),
                          ),
                        )
                      else
                        Text(
                          durLabel,
                          style: TextStyle(
                            fontSize: 13.5,
                            fontWeight: FontWeight.w500,
                            color: inkColor,
                          ),
                        ),
                      const SizedBox(width: 8),
                      _WeChatVoiceWaveIcon(
                        color: inkColor,
                        pointLeft: true,
                        activeArcs: activeArcs,
                      ),
                    ]
                  : [
                      _WeChatVoiceWaveIcon(
                        color: inkColor,
                        pointLeft: false,
                        activeArcs: activeArcs,
                      ),
                      const SizedBox(width: 8),
                      if (_loading)
                        SizedBox(
                          width: 12,
                          height: 12,
                          child: CircularProgressIndicator(
                            strokeWidth: 1.6,
                            color: inkColor.withValues(alpha: 0.7),
                          ),
                        )
                      else
                        Text(
                          durLabel,
                          style: TextStyle(
                            fontSize: 13.5,
                            fontWeight: FontWeight.w500,
                            color: inkColor,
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

/// Custom-painted WeChat 3-arc acoustic wave indicator.
class _WeChatVoiceWaveIcon extends StatelessWidget {
  const _WeChatVoiceWaveIcon({
    required this.color,
    required this.pointLeft,
    required this.activeArcs,
  });

  final Color color;
  final bool pointLeft;
  final int activeArcs;

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: 18,
      height: 18,
      child: CustomPaint(
        painter: _WeChatVoiceWavePainter(
          color: color,
          pointLeft: pointLeft,
          activeArcs: activeArcs,
        ),
      ),
    );
  }
}

class _WeChatVoiceWavePainter extends CustomPainter {
  const _WeChatVoiceWavePainter({
    required this.color,
    required this.pointLeft,
    required this.activeArcs,
  });

  final Color color;
  final bool pointLeft;
  final int activeArcs;

  @override
  void paint(Canvas canvas, Size size) {
    final centerY = size.height / 2;
    final originX = pointLeft ? size.width - 3.5 : 3.5;

    final dotPaint = Paint()
      ..color = color
      ..style = PaintingStyle.fill;
    canvas.drawCircle(Offset(originX, centerY), 1.6, dotPaint);

    final startAngle = pointLeft ? 3 * math.pi / 4 : -math.pi / 4;
    const sweepAngle = math.pi / 2;

    const radii = [5.2, 8.8, 12.4];
    for (var i = 0; i < radii.length; i++) {
      if (i + 1 > activeArcs) continue;
      final paint = Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 1.65
        ..strokeCap = StrokeCap.round;
      final r = radii[i];
      canvas.drawArc(
        Rect.fromCircle(center: Offset(originX, centerY), radius: r),
        startAngle,
        sweepAngle,
        false,
        paint,
      );
    }
  }

  @override
  bool shouldRepaint(covariant _WeChatVoiceWavePainter oldDelegate) {
    return oldDelegate.color != color ||
        oldDelegate.pointLeft != pointLeft ||
        oldDelegate.activeArcs != activeArcs;
  }
}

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
    ),
  );
}

class _PlayableHtmlTheaterDialog extends StatefulWidget {
  const _PlayableHtmlTheaterDialog({
    required this.attachment,
    this.htmlContent,
    this.sourceUrl,
    this.store,
  });

  final MediaAttachment attachment;
  final String? htmlContent;
  final String? sourceUrl;
  final AppStore? store;

  @override
  State<_PlayableHtmlTheaterDialog> createState() =>
      _PlayableHtmlTheaterDialogState();
}

class _PlayableHtmlTheaterDialogState
    extends State<_PlayableHtmlTheaterDialog> {
  bool _isFullScreen = false;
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
    FocusManager.instance.primaryFocus?.unfocus();
    Navigator.of(context).pop();
    restoreFlutterHostFocus();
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
