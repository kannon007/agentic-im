import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:path_provider/path_provider.dart';

import '../icons/linear_icons.dart';
import 'web_media.dart';

bool get _isFlutterTest => Platform.environment.containsKey('FLUTTER_TEST');

bool get _isDesktop =>
    Platform.isWindows || Platform.isMacOS || Platform.isLinux;

FileType _fileTypeForAccept(String accept) {
  final normalized = accept.trim().toLowerCase();
  if (normalized.isEmpty || normalized == '*/*' || normalized.contains(',')) {
    return FileType.any;
  }
  if (normalized.startsWith('image/')) return FileType.image;
  if (normalized.startsWith('video/')) return FileType.video;
  if (normalized.startsWith('audio/')) return FileType.audio;
  return FileType.any;
}

String _sanitizeFilename(String filename) {
  final base = filename.trim().split(RegExp(r'[/\\]')).last.trim();
  if (base.isEmpty || base == '.' || base == '..') {
    return 'download_${DateTime.now().millisecondsSinceEpoch}';
  }
  return base;
}

File _uniqueTargetFile(Directory dir, String filename) {
  final sep = Platform.pathSeparator;
  var candidate = File('${dir.path}$sep$filename');
  if (!candidate.existsSync()) return candidate;
  final dot = filename.lastIndexOf('.');
  final stem = dot > 0 ? filename.substring(0, dot) : filename;
  final ext = dot > 0 ? filename.substring(dot) : '';
  for (var i = 1; i <= 999; i++) {
    candidate = File('${dir.path}$sep${stem}_$i$ext');
    if (!candidate.existsSync()) return candidate;
  }
  return File(
    '${dir.path}$sep${stem}_${DateTime.now().millisecondsSinceEpoch}$ext',
  );
}

Future<PickedMediaFile?> pickMediaFileImpl({required String accept}) async {
  if (_isFlutterTest) return null;
  try {
    final result = await FilePicker.platform.pickFiles(
      type: _fileTypeForAccept(accept),
      withData: true,
    );
    if (result == null || result.files.isEmpty) return null;
    final picked = result.files.first;
    Uint8List? bytes = picked.bytes;
    final path = picked.path;
    if (bytes == null && path != null && path.isNotEmpty) {
      bytes = await File(path).readAsBytes();
    }
    if (bytes == null) return null;
    final rawName = picked.name.trim();
    final filename = rawName.isNotEmpty
        ? rawName
        : 'attachment_${DateTime.now().millisecondsSinceEpoch}';
    return PickedMediaFile(
      bytes: bytes,
      filename: filename,
      contentType: inferMimeTypeFromFilename(filename),
    );
  } catch (e) {
    debugPrint('pickMediaFileImpl failed: $e');
    return null;
  }
}

VoidCallback registerDropAndPasteImpl({
  required void Function(PickedMediaFile file) onFile,
  required void Function(bool hovering) onDragState,
}) =>
    () {};

String? createMediaBlobUrlImpl(Uint8List bytes, String mimeType) => null;

void revokeMediaBlobUrlImpl(String url) {}

Future<void> _saveFileAsync(Uint8List bytes, String filename) async {
  try {
    final safeName = _sanitizeFilename(filename);
    if (_isDesktop) {
      final outputPath = await FilePicker.platform.saveFile(
        fileName: safeName,
      );
      if (outputPath == null || outputPath.isEmpty) return;
      await File(outputPath).writeAsBytes(bytes, flush: true);
      return;
    }
    Directory? dir;
    try {
      dir = await getDownloadsDirectory();
    } catch (_) {
      dir = null;
    }
    dir ??= await getApplicationDocumentsDirectory();
    final target = _uniqueTargetFile(dir, safeName);
    await target.writeAsBytes(bytes, flush: true);
  } catch (e) {
    debugPrint('triggerBrowserDownloadImpl failed: $e');
  }
}

bool triggerBrowserDownloadImpl(
  Uint8List bytes,
  String filename,
  String mimeType,
) {
  if (_isFlutterTest) return false;
  unawaited(_saveFileAsync(bytes, filename));
  return true;
}

VoiceRecorderController createVoiceRecorderControllerImpl() =>
    _IoVoiceRecorderController();

class _IoVoiceRecorderController implements VoiceRecorderController {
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

class _IoVoicePlaybackHandle implements VoicePlaybackHandle {
  @override
  void stop() {}
}

VoicePlaybackHandle? playVoiceBlobUrlImpl(
  String blobUrl, {
  required VoidCallback onEnded,
  required void Function(String message) onError,
}) =>
    _IoVoicePlaybackHandle();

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
