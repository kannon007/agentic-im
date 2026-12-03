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

part 'video_audio_viewers.dart';
part 'voice_media_bubble.dart';
part 'playable_theater_modal.dart';
part 'file_media_cards.dart';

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
