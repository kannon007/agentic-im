part of 'app_store.dart';

extension AppStoreMedia on AppStore {
  Uint8List? cachedArtifactBytes(String artifactId) =>
      _artifactBytesCache[artifactId];

  @visibleForTesting
  void cacheArtifactBytesForTest(String artifactId, Uint8List bytes) {
    if (artifactId.isEmpty) return;
    _artifactBytesCache[artifactId] = bytes;
    _emit();
  }

  Future<Uint8List?> ensureArtifactCached(
    String roomId,
    String artifactId,
  ) async {
    final existing = _artifactBytesCache[artifactId];
    if (existing != null) return existing;
    if (!liveSyncEnabled || artifactId.isEmpty || roomId.isEmpty) return null;
    final inFlight = _artifactInFlight[artifactId];
    if (inFlight != null) return inFlight;

    final future = () async {
      try {
        final res = await _apiClient.downloadArtifactBytes(roomId, artifactId);
        _artifactBytesCache[artifactId] = res.bytes;
        _emit();
        return res.bytes;
      } catch (_) {
        return null;
      } finally {
        _artifactInFlight.remove(artifactId);
      }
    }();
    _artifactInFlight[artifactId] = future;
    return future;
  }

  Future<Uint8List?> downloadArtifactBytes(
    String roomId,
    String artifactId,
  ) async {
    final cached = _artifactBytesCache[artifactId];
    if (cached != null) return cached;
    return ensureArtifactCached(roomId, artifactId);
  }


  Future<void> uploadAndSendFile(
    Uint8List bytes, {
    required String filename,
    required String contentType,
    int? durationMs,
    String? targetRoomId,
  }) async {
    final roomId = targetRoomId ?? activeRoomId;
    final r = rooms[roomId];
    if (r == null) return;
    if (r.dissolved) {
      showToast('该群聊已解散，无法发送文件', isWarn: true);
      return;
    }
    if (bytes.isEmpty) {
      showToast('所选文件为空，无法上传', isWarn: true);
      return;
    }

    final cleanName = filename.trim().isNotEmpty ? filename.trim() : 'attachment';
    final rawMime = contentType.trim().isNotEmpty
        ? contentType.trim()
        : 'application/octet-stream';
    final lowerName = cleanName.toLowerCase();
    final lowerRawCt = rawMime.toLowerCase();
    final isHtmlFile = lowerRawCt.startsWith('text/html') ||
        lowerName.endsWith('.html') ||
        lowerName.endsWith('.htm');
    final cleanMime = (isHtmlFile && rawMime == 'application/octet-stream')
        ? 'text/html'
        : rawMime;
    final lowerCt = cleanMime.toLowerCase();

    late final String mediaKind;
    String? extractedHtmlTitle;
    if (lowerCt.startsWith('image/')) {
      mediaKind = 'image';
    } else if (lowerCt.startsWith('video/')) {
      mediaKind = 'video';
    } else if (lowerCt.startsWith('audio/')) {
      mediaKind = 'voice';
    } else if (isHtmlFile) {
      if (bytes.length <= maxPlayableHtmlBytes) {
        mediaKind = 'playable_html';
        final decodedHtml = utf8.decode(bytes, allowMalformed: true);
        extractedHtmlTitle = extractHtmlTitle(
          decodedHtml,
          fallbackFilename: cleanName,
        );
      } else {
        mediaKind = 'file';
        showToast('网页体积超过 2 MB，已按普通文件发送');
      }
    } else {
      mediaKind = 'file';
    }

    uploadingFileName = cleanName;
    uploadProgress = 0.25;
    failedUploadName = null;
    _failedUploadBytes = null;
    _failedUploadMime = null;
    _failedDurationMs = null;
    _failedUploadRoomId = null;
    _emit();

    if (!liveSyncEnabled) {
      final localId = 'local_${_idGen.next()}';
      _artifactBytesCache[localId] = bytes;
      final att = MediaAttachment(
        artifactId: localId,
        mediaKind: mediaKind,
        filename: cleanName,
        contentType: cleanMime,
        size: bytes.length,
        url: '/local/artifacts/$localId',
        durationMs: durationMs,
        title: extractedHtmlTitle,
      );
      uploadingFileName = null;
      uploadProgress = 0.0;
      await sendMessage(
        '',
        mediaAttachment: att,
        durationMs: durationMs,
        targetRoomId: roomId,
      );
      return;
    }

    try {
      final uploaded = await _apiClient.uploadArtifact(
        roomId,
        bytes,
        filename: cleanName,
        contentType: cleanMime,
      );
      uploadProgress = 0.75;
      _emit();

      final normalized = MediaAttachment(
        artifactId: uploaded.artifactId,
        mediaKind: mediaKind,
        filename: uploaded.filename.isNotEmpty ? uploaded.filename : cleanName,
        contentType:
            uploaded.contentType.isNotEmpty ? uploaded.contentType : cleanMime,
        size: uploaded.size > 0 ? uploaded.size : bytes.length,
        url: uploaded.url,
        durationMs: durationMs ?? uploaded.durationMs,
        title: extractedHtmlTitle,
      );
      _artifactBytesCache[normalized.artifactId] = bytes;
      uploadingFileName = null;
      uploadProgress = 0.0;

      await sendMessage(
        '',
        mediaAttachment: normalized,
        durationMs: durationMs,
        targetRoomId: roomId,
      );
    } catch (e) {
      uploadingFileName = null;
      uploadProgress = 0.0;
      failedUploadName = cleanName;
      _failedUploadBytes = bytes;
      _failedUploadMime = cleanMime;
      _failedDurationMs = durationMs;
      _failedUploadRoomId = roomId;
      showToast('上传失败：$e', isWarn: true);
    }
  }

  Future<void> retryFailedUpload() async {
    final bytes = _failedUploadBytes;
    final filename = failedUploadName;
    final mime = _failedUploadMime;
    if (bytes == null || filename == null || mime == null) return;
    final duration = _failedDurationMs;
    final roomId = _failedUploadRoomId;
    await uploadAndSendFile(
      bytes,
      filename: filename,
      contentType: mime,
      durationMs: duration,
      targetRoomId: roomId,
    );
  }

  void dismissFailedUpload() {
    failedUploadName = null;
    _failedUploadBytes = null;
    _failedUploadMime = null;
    _failedDurationMs = null;
    _failedUploadRoomId = null;
    _emit();
  }

  Future<bool> sendPlayableUrl({
    required String url,
    String? title,
    String? posterArtifactId,
    double? aspectRatio,
    String? caption,
    String? targetRoomId,
  }) async {
    final safeUrl = sanitizePlayableWebUrl(url);
    if (safeUrl == null) {
      showToast('请输入有效的 http:// 或 https:// 网址', isWarn: true);
      return false;
    }
    final roomId = targetRoomId ?? activeRoomId;
    final r = rooms[roomId];
    if (r == null) return false;
    if (r.dissolved) {
      showToast('该群聊已解散，无法发送消息', isWarn: true);
      return false;
    }
    final hostLabel = playableUrlHostLabel(safeUrl);
    final cleanTitle = title?.trim();
    final cleanPoster = posterArtifactId?.trim();
    final att = MediaAttachment(
      artifactId: '',
      mediaKind: 'playable_url',
      filename: hostLabel.isNotEmpty ? hostLabel : 'playable-url',
      contentType: 'text/uri-list',
      size: 0,
      url: safeUrl,
      entryUrl: safeUrl,
      title: (cleanTitle != null && cleanTitle.isNotEmpty) ? cleanTitle : null,
      posterArtifactId:
          (cleanPoster != null && cleanPoster.isNotEmpty) ? cleanPoster : null,
      aspectRatio: (aspectRatio != null && aspectRatio.isFinite)
          ? aspectRatio.clamp(0.5, 2.2)
          : 1.6,
    );
    await sendMessage(
      caption ?? '',
      mediaAttachment: att,
      targetRoomId: roomId,
    );
    return true;
  }
}
