import 'dart:typed_data';

import 'package:flutter/widgets.dart';

import 'web_media_stub.dart'
    if (dart.library.js_interop) 'web_media_web.dart'
    if (dart.library.io) 'web_media_io.dart' as platform;

/// A locally picked, dropped, pasted, or recorded media payload.
class PickedMediaFile {
  const PickedMediaFile({
    required this.bytes,
    required this.filename,
    required this.contentType,
    this.durationMs,
  });

  final Uint8List bytes;
  final String filename;
  final String contentType;
  final int? durationMs;
}

/// Result of stopping a voice recording, carrying either [file] or [error].
class VoiceRecordResult {
  const VoiceRecordResult({this.file, this.error});

  final PickedMediaFile? file;
  final String? error;
}

/// Handle controlling active WebAudio / HTMLAudio voice playback.
abstract class VoicePlaybackHandle {
  void stop();
}

/// Cross-platform voice recorder controller backed by `MediaRecorder` on Web.
abstract class VoiceRecorderController {
  bool get isSupported;
  bool get isRecording;
  int get elapsedMs;

  /// Starts recording audio. Returns `null` on success, or a user-facing
  /// localized error message if unsupported or permission was denied.
  Future<String?> start();

  /// Stops recording and returns a [VoiceRecordResult] with either the recorded
  /// audio file or a user-facing error message.
  Future<VoiceRecordResult> stop();

  /// Cancels an active recording and discards captured chunks.
  Future<void> cancel();

  void dispose();
}

/// Infers a sensible MIME type from a filename when the browser omits `file.type`.
String inferMimeTypeFromFilename(String filename, [String? providedMime]) {
  final trimmed = (providedMime ?? '').trim();
  if (trimmed.isNotEmpty) return trimmed;
  final lower = filename.toLowerCase();
  if (lower.endsWith('.png')) return 'image/png';
  if (lower.endsWith('.jpg') || lower.endsWith('.jpeg')) return 'image/jpeg';
  if (lower.endsWith('.webp')) return 'image/webp';
  if (lower.endsWith('.gif')) return 'image/gif';
  if (lower.endsWith('.mp4')) return 'video/mp4';
  if (lower.endsWith('.webm')) return 'video/webm';
  if (lower.endsWith('.mp3')) return 'audio/mpeg';
  if (lower.endsWith('.wav')) return 'audio/wav';
  if (lower.endsWith('.ogg') || lower.endsWith('.oga')) return 'audio/ogg';
  if (lower.endsWith('.m4a')) return 'audio/mp4';
  if (lower.endsWith('.pdf')) return 'application/pdf';
  if (lower.endsWith('.html') || lower.endsWith('.htm')) return 'text/html';
  if (lower.endsWith('.txt') || lower.endsWith('.md')) return 'text/plain';
  return 'application/octet-stream';
}

/// Opens the platform file chooser filtered by [accept].
Future<PickedMediaFile?> pickMediaFile({required String accept}) =>
    platform.pickMediaFileImpl(accept: accept);

/// Registers drag-and-drop and clipboard image/file paste listeners.
/// Returns a dispose callback that removes all listeners.
VoidCallback registerDropAndPaste({
  required void Function(PickedMediaFile file) onFile,
  required void Function(bool hovering) onDragState,
}) =>
    platform.registerDropAndPasteImpl(onFile: onFile, onDragState: onDragState);

/// Creates a browser Blob Object URL for authenticated in-memory bytes.
String? createMediaBlobUrl(Uint8List bytes, String mimeType) =>
    platform.createMediaBlobUrlImpl(bytes, mimeType);

/// Revokes a previously created Blob Object URL.
void revokeMediaBlobUrl(String url) => platform.revokeMediaBlobUrlImpl(url);

/// Triggers a clean browser download for an in-memory file payload.
bool triggerBrowserDownload(
  Uint8List bytes,
  String filename,
  String mimeType,
) =>
    platform.triggerBrowserDownloadImpl(bytes, filename, mimeType);

/// Creates a platform [VoiceRecorderController].
VoiceRecorderController createVoiceRecorderController() =>
    platform.createVoiceRecorderControllerImpl();

/// Starts playing a voice [blobUrl] without rendering raw browser controls.
VoicePlaybackHandle? playVoiceBlobUrl(
  String blobUrl, {
  required VoidCallback onEnded,
  required void Function(String message) onError,
}) =>
    platform.playVoiceBlobUrlImpl(blobUrl, onEnded: onEnded, onError: onError);

/// Builds a frameless WeChat-style first-frame video preview poster.
Widget buildVideoPreviewPoster({
  required String blobUrl,
  void Function(int durationMs)? onDurationLoaded,
}) =>
    platform.buildVideoPreviewPosterImpl(
      blobUrl: blobUrl,
      onDurationLoaded: onDurationLoaded,
    );

/// Builds an inline `<video controls>` player on Web or a clean fallback card in VM tests.
Widget buildInlineVideoPlayer({
  required String blobUrl,
  required String filename,
  bool autoplay = false,
  double? width,
  double? height,
}) =>
    platform.buildInlineVideoPlayerImpl(
      blobUrl: blobUrl,
      filename: filename,
      autoplay: autoplay,
      width: width,
      height: height,
    );
