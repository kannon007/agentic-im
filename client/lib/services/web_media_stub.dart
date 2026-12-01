import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../icons/linear_icons.dart';
import 'web_media.dart';

Future<PickedMediaFile?> pickMediaFileImpl({required String accept}) async =>
    null;

VoidCallback registerDropAndPasteImpl({
  required void Function(PickedMediaFile file) onFile,
  required void Function(bool hovering) onDragState,
}) =>
    () {};

String? createMediaBlobUrlImpl(Uint8List bytes, String mimeType) => null;

void revokeMediaBlobUrlImpl(String url) {}

bool triggerBrowserDownloadImpl(
  Uint8List bytes,
  String filename,
  String mimeType,
) =>
    false;

VoiceRecorderController createVoiceRecorderControllerImpl() =>
    _StubVoiceRecorderController();

class _StubVoiceRecorderController implements VoiceRecorderController {
  @override
  bool get isSupported => false;

  @override
  bool get isRecording => false;

  @override
  int get elapsedMs => 0;

  @override
  Future<String?> start() async => '当前运行环境不支持语音录制，请上传音频文件';

  @override
  Future<VoiceRecordResult> stop() async => const VoiceRecordResult(
    error: '当前运行环境不支持语音录制，请上传音频文件',
  );

  @override
  Future<void> cancel() async {}

  @override
  void dispose() {}
}

class _StubVoicePlaybackHandle implements VoicePlaybackHandle {
  @override
  void stop() {}
}

VoicePlaybackHandle? playVoiceBlobUrlImpl(
  String blobUrl, {
  required VoidCallback onEnded,
  required void Function(String message) onError,
}) =>
    _StubVoicePlaybackHandle();

Widget buildVideoPreviewPosterImpl({
  required String blobUrl,
  void Function(int durationMs)? onDurationLoaded,
}) {
  return Container(
    color: const Color(0xFF0F172A),
    alignment: Alignment.center,
    child: const LinearIcon(
      LinearIconKind.video,
      size: 28,
      color: Color(0x55FFFFFF),
    ),
  );
}

Widget buildInlineVideoPlayerImpl({
  required String blobUrl,
  required String filename,
  bool autoplay = false,
  double? width,
  double? height,
}) {
  return Container(
    width: width ?? 240,
    height: height ?? 150,
    decoration: BoxDecoration(
      color: const Color(0xFF0F172A),
      borderRadius: BorderRadius.circular(9),
    ),
    alignment: Alignment.center,
    child: Column(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        Container(
          width: 42,
          height: 42,
          decoration: BoxDecoration(
            color: Colors.white.withValues(alpha: 0.16),
            shape: BoxShape.circle,
          ),
          alignment: Alignment.center,
          child: const LinearIcon(
            LinearIconKind.play,
            size: 18,
            color: Colors.white,
          ),
        ),
        const SizedBox(height: 8),
        const Text(
          '视频播放器',
          style: TextStyle(
            fontSize: 12.5,
            fontWeight: FontWeight.w600,
            color: Colors.white,
          ),
        ),
      ],
    ),
  );
}
