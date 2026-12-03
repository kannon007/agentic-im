part of 'media_viewer.dart';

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
