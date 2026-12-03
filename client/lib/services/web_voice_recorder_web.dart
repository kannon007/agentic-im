part of 'web_media_web.dart';

@JS('navigator')
external _JsNavigator? get _navigator;

@JS('MediaRecorder.isTypeSupported')
external bool _mediaRecorderIsTypeSupported(String mimeType);

extension type _JsNavigator._(JSObject _) implements JSObject {
  external _JsMediaDevices? get mediaDevices;
}

extension type _JsMediaDevices._(JSObject _) implements JSObject {
  external JSPromise<_JsMediaStream> getUserMedia(
    _MediaStreamConstraints constraints,
  );
}

extension type _MediaStreamConstraints._(JSObject _) implements JSObject {
  external factory _MediaStreamConstraints({bool audio});
}

extension type _JsMediaStream._(JSObject _) implements JSObject {
  external JSArray<_JsMediaStreamTrack> getTracks();
}

extension type _JsMediaStreamTrack._(JSObject _) implements JSObject {
  external void stop();
}

@JS('MediaRecorder')
extension type _JsMediaRecorder._(JSObject _) implements JSObject {
  external factory _JsMediaRecorder(
    _JsMediaStream stream, [
    _MediaRecorderOptions options,
  ]);
  external void start([int timeslice]);
  external void stop();
  external String get state;
  external String get mimeType;
  external set ondataavailable(JSFunction? fn);
  external set onstop(JSFunction? fn);
  external set onerror(JSFunction? fn);
}

extension type _MediaRecorderOptions._(JSObject _) implements JSObject {
  external factory _MediaRecorderOptions({String mimeType});
}

extension type _JsBlobEvent._(JSObject _) implements JSObject {
  external _JsBlob? get data;
}

VoiceRecorderController createVoiceRecorderControllerImpl() =>
    _WebVoiceRecorderController();

class _WebVoiceRecorderController implements VoiceRecorderController {
  _JsMediaStream? _stream;
  _JsMediaRecorder? _recorder;
  final List<JSAny> _chunks = <JSAny>[];
  DateTime? _startedAt;
  bool _recording = false;

  static String _audioExtensionForMime(String baseMime) {
    final lower = baseMime.toLowerCase();
    if (lower.contains('ogg')) return 'ogg';
    if (lower.contains('mp4') || lower.contains('m4a')) return 'm4a';
    if (lower.contains('mpeg') || lower.contains('mp3')) return 'mp3';
    if (lower.contains('wav')) return 'wav';
    return 'webm';
  }

  @override
  bool get isSupported =>
      _navigator?.mediaDevices != null &&
      globalContext.has('MediaRecorder');

  @override
  bool get isRecording => _recording;

  @override
  int get elapsedMs => _startedAt == null
      ? 0
      : DateTime.now().difference(_startedAt!).inMilliseconds;

  void _releaseStream() {
    final stream = _stream;
    _stream = null;
    if (stream != null) {
      for (final track in stream.getTracks().toDart) {
        track.stop();
      }
    }
  }

  @override
  Future<String?> start() async {
    if (!isSupported) {
      return '当前浏览器不支持语音录制（需 HTTPS 或 localhost 环境）';
    }
    if (_recording) return null;
    _chunks.clear();

    try {
      final stream = await _navigator!.mediaDevices!
          .getUserMedia(_MediaStreamConstraints(audio: true))
          .toDart;
      _stream = stream;

      const preferred = 'audio/webm;codecs=opus';
      final recorder = _mediaRecorderIsTypeSupported(preferred)
          ? _JsMediaRecorder(
              stream,
              _MediaRecorderOptions(mimeType: preferred),
            )
          : (_mediaRecorderIsTypeSupported('audio/webm')
              ? _JsMediaRecorder(
                  stream,
                  _MediaRecorderOptions(mimeType: 'audio/webm'),
                )
              : _JsMediaRecorder(stream));

      recorder.ondataavailable = ((_JsBlobEvent event) {
        final data = event.data;
        if (data != null && data.size > 0) {
          _chunks.add(data);
        }
      }).toJS;

      _recorder = recorder;
      _startedAt = DateTime.now();
      _recording = true;
      recorder.start(250);
      return null;
    } catch (_) {
      _recording = false;
      _startedAt = null;
      _releaseStream();
      return '无法开启麦克风，请检查浏览器录音权限或设备连接';
    }
  }

  @override
  Future<VoiceRecordResult> stop() async {
    final recorder = _recorder;
    if (!_recording || recorder == null) {
      return const VoiceRecordResult(error: '当前未在录音中');
    }

    final durationMs = elapsedMs.clamp(100, 3600000);
    final completer = Completer<VoiceRecordResult>();
    Timer? stopTimeout;

    void finish(VoiceRecordResult res) {
      stopTimeout?.cancel();
      stopTimeout = null;
      _chunks.clear();
      _releaseStream();
      if (!completer.isCompleted) {
        completer.complete(res);
      }
    }

    stopTimeout = Timer(const Duration(seconds: 5), () {
      debugPrint('VoiceRecorder stop() timed out after 5s');
      finish(const VoiceRecordResult(error: '录音结束超时，请检查麦克风设备或改用“上传语音”'));
    });

    recorder.onstop = ((JSAny? _) {
      unawaited(() async {
        try {
          if (_chunks.isEmpty) {
            debugPrint('VoiceRecorder onstop with 0 chunks');
            finish(const VoiceRecordResult(error: '未采集到音频数据，请确认麦克风权限与设备可用'));
            return;
          }
          final rawMime = recorder.mimeType.trim();
          final baseMime = rawMime.isEmpty
              ? 'audio/webm'
              : rawMime.split(';').first.trim();
          // Materialize a genuine native JSArray (never .cast<JSAny>().toJS, which
          // passes a Dart CastList wrapper that breaks `new Blob(...)` in dart2js).
          final jsChunks = List<JSAny>.of(_chunks).toJS;
          final blob = _JsBlob(
            jsChunks,
            _BlobPropertyBag(type: baseMime),
          );
          final buffer = await blob.arrayBuffer().toDart;
          final bytes = buffer.toDart.asUint8List();
          if (bytes.isEmpty) {
            debugPrint('VoiceRecorder produced 0-byte blob');
            finish(const VoiceRecordResult(error: '未采集到音频数据，请确认麦克风权限与设备可用'));
            return;
          }
          final ext = _audioExtensionForMime(baseMime);
          final ts = DateTime.now().millisecondsSinceEpoch;
          finish(
            VoiceRecordResult(
              file: PickedMediaFile(
                bytes: bytes,
                filename: 'voice_$ts.$ext',
                contentType: baseMime,
                durationMs: durationMs,
              ),
            ),
          );
        } catch (e, st) {
          debugPrint('VoiceRecorder onstop failed: $e\n$st');
          finish(VoiceRecordResult(error: '处理录音数据失败：$e'));
        }
      }());
    }).toJS;

    recorder.onerror = ((JSAny? err) {
      debugPrint('VoiceRecorder onerror: $err');
      finish(const VoiceRecordResult(error: '录音采集异常，请重试或改用“上传语音”'));
    }).toJS;

    _recording = false;
    _startedAt = null;
    _recorder = null;
    try {
      if (recorder.state != 'inactive') {
        recorder.stop();
      } else {
        finish(const VoiceRecordResult(error: '录音器已提前停止，未能保存音频'));
      }
    } catch (e, st) {
      debugPrint('VoiceRecorder recorder.stop() failed: $e\n$st');
      finish(VoiceRecordResult(error: '停止录音失败：$e'));
    }
    return completer.future;
  }

  @override
  Future<void> cancel() async {
    final recorder = _recorder;
    _recording = false;
    _startedAt = null;
    _recorder = null;
    if (recorder != null) {
      recorder.ondataavailable = null;
      recorder.onstop = null;
      recorder.onerror = null;
      try {
        recorder.stop();
      } catch (_) {}
    }
    _chunks.clear();
    _releaseStream();
  }

  @override
  void dispose() {
    unawaited(cancel());
  }
}

class _WebVoicePlaybackHandle implements VoicePlaybackHandle {
  _WebVoicePlaybackHandle(this._el);

  _JsMediaElement? _el;

  @override
  void stop() {
    final el = _el;
    _el = null;
    if (el != null) {
      try {
        el.onended = null;
        el.onerror = null;
        el.pause();
        el.removeAttribute('src');
        el.load();
      } catch (_) {}
    }
  }
}

VoicePlaybackHandle? playVoiceBlobUrlImpl(
  String blobUrl, {
  required VoidCallback onEnded,
  required void Function(String message) onError,
}) {
  if (blobUrl.isEmpty) {
    onError('音频尚未就绪');
    return null;
  }
  final el = _document.createElement('audio') as _JsMediaElement;
  el.preload = 'auto';
  var stopped = false;

  void cleanup() {
    if (stopped) return;
    stopped = true;
    el.onended = null;
    el.onerror = null;
    try {
      el.pause();
      el.removeAttribute('src');
      el.load();
    } catch (_) {}
  }

  el.onended = ((JSAny? _) {
    cleanup();
    onEnded();
  }).toJS;

  el.onerror = ((JSAny? err) {
    debugPrint('VoicePlayback audio onerror: $err');
    cleanup();
    onError('语音解码或播放失败');
  }).toJS;

  el.src = blobUrl;
  try {
    final p = el.play();
    if (p != null) {
      unawaited(
        p.toDart.catchError((Object e) {
          if (!stopped) {
            debugPrint('VoicePlayback play() rejected: $e');
            cleanup();
            onError('无法播放语音：$e');
          }
          return null;
        }),
      );
    }
  } catch (e) {
    debugPrint('VoicePlayback play() threw: $e');
    cleanup();
    onError('无法播放语音：$e');
    return null;
  }
  return _WebVoicePlaybackHandle(el);
}
