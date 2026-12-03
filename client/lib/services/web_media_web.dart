import 'dart:async';
import 'dart:js_interop';
import 'dart:js_interop_unsafe';
import 'dart:typed_data';
import 'dart:ui_web' as ui_web;

import 'package:flutter/material.dart';

import 'web_media.dart';

part 'web_voice_recorder_web.dart';

@JS('document')
external _JsDocument get _document;

@JS('window')
external _JsEventTarget get _window;

@JS('URL.createObjectURL')
external String _createObjectUrl(_JsBlob blob);

@JS('URL.revokeObjectURL')
external void _revokeObjectUrl(String url);

extension type _JsDocument._(JSObject _) implements JSObject {
  external _JsElement createElement(String tag);
  external _JsElement? get body;
  external void addEventListener(String type, JSFunction listener);
  external void removeEventListener(String type, JSFunction listener);
}

extension type _JsEventTarget._(JSObject _) implements JSObject {
  external void addEventListener(String type, JSFunction listener);
  external void removeEventListener(String type, JSFunction listener);
}

extension type _JsStyle._(JSObject _) implements JSObject {
  external set display(String value);
  external set width(String value);
  external set height(String value);
  external set borderRadius(String value);
  external set backgroundColor(String value);
  external set objectFit(String value);
  external set pointerEvents(String value);
}

extension type _JsElement._(JSObject _) implements JSObject {
  external _JsStyle get style;
  external void appendChild(_JsElement child);
  external void remove();
  external void setAttribute(String name, String value);
  external void removeAttribute(String name);
  external void addEventListener(String type, JSFunction listener);
  external void removeEventListener(String type, JSFunction listener);
}

extension type _JsInputElement._(JSObject _) implements _JsElement {
  external set type(String value);
  external set accept(String value);
  external _JsFileList? get files;
  external void click();
}

extension type _JsAnchorElement._(JSObject _) implements _JsElement {
  external set href(String value);
  external set download(String value);
  external void click();
}

extension type _JsMediaElement._(JSObject _) implements _JsElement {
  external set src(String value);
  external set controls(bool value);
  external set preload(String value);
  external set muted(bool value);
  external set autoplay(bool value);
  external double get duration;
  external set currentTime(double value);
  external JSPromise<JSAny?>? play();
  external void pause();
  external void load();
  external set onended(JSFunction? fn);
  external set onerror(JSFunction? fn);
  external set onloadedmetadata(JSFunction? fn);
}

@JS('Blob')
extension type _JsBlob._(JSObject _) implements JSObject {
  external factory _JsBlob(
    JSArray<JSAny> parts, [
    _BlobPropertyBag options,
  ]);
  external JSPromise<JSArrayBuffer> arrayBuffer();
  external String get type;
  external int get size;
}

extension type _BlobPropertyBag._(JSObject _) implements JSObject {
  external factory _BlobPropertyBag({String type});
}

extension type _JsFile._(JSObject _) implements _JsBlob {
  external String get name;
}

extension type _JsFileList._(JSObject _) implements JSObject {
  external int get length;
  external _JsFile? item(int index);
}

extension type _JsDataTransferItem._(JSObject _) implements JSObject {
  external String get kind;
  external _JsFile? getAsFile();
}

extension type _JsDataTransferItemList._(JSObject _) implements JSObject {
  external int get length;
}

extension type _JsDataTransfer._(JSObject _) implements JSObject {
  external _JsFileList? get files;
  external _JsDataTransferItemList? get items;
  external JSArray<JSString>? get types;
}

extension type _JsEvent._(JSObject _) implements JSObject {
  external void preventDefault();
  external JSAny? get relatedTarget;
}

extension type _JsDragEvent._(JSObject _) implements _JsEvent {
  external _JsDataTransfer? get dataTransfer;
}

extension type _JsClipboardEvent._(JSObject _) implements _JsEvent {
  external _JsDataTransfer? get clipboardData;
}

Future<PickedMediaFile?> _readJsFile(_JsFile file, {String? fallbackName}) async {
  try {
    final buffer = await file.arrayBuffer().toDart;
    final bytes = buffer.toDart.asUint8List();
    final rawName = file.name.trim();
    final filename = rawName.isNotEmpty
        ? rawName
        : (fallbackName ??
            'attachment_${DateTime.now().millisecondsSinceEpoch}');
    final mime = inferMimeTypeFromFilename(filename, file.type);
    return PickedMediaFile(
      bytes: bytes,
      filename: filename,
      contentType: mime,
    );
  } catch (_) {
    return null;
  }
}

Future<PickedMediaFile?> pickMediaFileImpl({required String accept}) async {
  final body = _document.body;
  if (body == null) return null;

  final input = _document.createElement('input') as _JsInputElement;
  input.type = 'file';
  input.accept = accept;
  input.style.display = 'none';
  body.appendChild(input);

  final completer = Completer<PickedMediaFile?>();
  Timer? focusFallbackTimer;
  late final JSFunction onChange;
  late final JSFunction onCancel;
  late final JSFunction onWindowFocus;

  void finish(PickedMediaFile? result) {
    focusFallbackTimer?.cancel();
    input.removeEventListener('change', onChange);
    input.removeEventListener('cancel', onCancel);
    _window.removeEventListener('focus', onWindowFocus);
    input.remove();
    if (!completer.isCompleted) {
      completer.complete(result);
    }
  }

  onChange = ((JSAny? _) {
    focusFallbackTimer?.cancel();
    final files = input.files;
    final file = (files != null && files.length > 0) ? files.item(0) : null;
    if (file == null) {
      finish(null);
      return;
    }
    unawaited(_readJsFile(file).then(finish));
  }).toJS;

  onCancel = ((JSAny? _) {
    finish(null);
  }).toJS;

  onWindowFocus = ((JSAny? _) {
    focusFallbackTimer?.cancel();
    focusFallbackTimer = Timer(const Duration(milliseconds: 350), () {
      if (!completer.isCompleted) {
        final files = input.files;
        if (files == null || files.length == 0) {
          finish(null);
        }
      }
    });
  }).toJS;

  input.addEventListener('change', onChange);
  input.addEventListener('cancel', onCancel);
  _window.addEventListener('focus', onWindowFocus);
  input.click();

  return completer.future;
}

VoidCallback registerDropAndPasteImpl({
  required void Function(PickedMediaFile file) onFile,
  required void Function(bool hovering) onDragState,
}) {
  var dragDepth = 0;

  bool hasFiles(_JsDataTransfer? dt) {
    if (dt == null) return false;
    final types = dt.types;
    if (types == null) return true;
    return types.toDart.any((t) => t.toDart == 'Files');
  }

  final onDragEnter = ((_JsDragEvent event) {
    if (!hasFiles(event.dataTransfer)) return;
    event.preventDefault();
    dragDepth += 1;
    if (dragDepth == 1) {
      onDragState(true);
    }
  }).toJS;

  final onDragOver = ((_JsDragEvent event) {
    if (!hasFiles(event.dataTransfer)) return;
    event.preventDefault();
  }).toJS;

  final onDragLeave = ((_JsDragEvent event) {
    if (dragDepth > 0) {
      dragDepth -= 1;
    }
    if (dragDepth == 0 || event.relatedTarget == null) {
      dragDepth = 0;
      onDragState(false);
    }
  }).toJS;

  final onDrop = ((_JsDragEvent event) {
    event.preventDefault();
    dragDepth = 0;
    onDragState(false);
    final files = event.dataTransfer?.files;
    if (files == null || files.length == 0) return;
    for (var i = 0; i < files.length; i++) {
      final f = files.item(i);
      if (f != null) {
        unawaited(
          _readJsFile(f).then((picked) {
            if (picked != null) onFile(picked);
          }),
        );
      }
    }
  }).toJS;

  final onPaste = ((_JsClipboardEvent event) {
    final cd = event.clipboardData;
    if (cd == null) return;
    final files = cd.files;
    if (files != null && files.length > 0) {
      for (var i = 0; i < files.length; i++) {
        final f = files.item(i);
        if (f != null) {
          final fallbackName =
              'pasted_${DateTime.now().millisecondsSinceEpoch}.png';
          unawaited(
            _readJsFile(f, fallbackName: fallbackName).then((picked) {
              if (picked != null) onFile(picked);
            }),
          );
        }
      }
      return;
    }
    final items = cd.items;
    if (items == null || items.length == 0) return;
    for (var i = 0; i < items.length; i++) {
      final rawItem = (items as JSObject).getProperty<JSAny?>(i.toJS);
      if (rawItem == null || !rawItem.isA<JSObject>()) continue;
      final item = rawItem as _JsDataTransferItem;
      if (item.kind == 'file') {
        final f = item.getAsFile();
        if (f != null) {
          final fallbackName =
              'pasted_${DateTime.now().millisecondsSinceEpoch}.png';
          unawaited(
            _readJsFile(f, fallbackName: fallbackName).then((picked) {
              if (picked != null) onFile(picked);
            }),
          );
        }
      }
    }
  }).toJS;

  _window.addEventListener('dragenter', onDragEnter);
  _window.addEventListener('dragover', onDragOver);
  _window.addEventListener('dragleave', onDragLeave);
  _window.addEventListener('drop', onDrop);
  _document.addEventListener('paste', onPaste);

  return () {
    _window.removeEventListener('dragenter', onDragEnter);
    _window.removeEventListener('dragover', onDragOver);
    _window.removeEventListener('dragleave', onDragLeave);
    _window.removeEventListener('drop', onDrop);
    _document.removeEventListener('paste', onPaste);
  };
}

String? createMediaBlobUrlImpl(Uint8List bytes, String mimeType) {
  final blob = _JsBlob(
    <JSAny>[bytes.toJS].toJS,
    _BlobPropertyBag(type: mimeType),
  );
  return _createObjectUrl(blob);
}

void revokeMediaBlobUrlImpl(String url) {
  if (url.startsWith('blob:')) {
    _revokeObjectUrl(url);
  }
}

bool triggerBrowserDownloadImpl(
  Uint8List bytes,
  String filename,
  String mimeType,
) {
  final url = createMediaBlobUrlImpl(bytes, mimeType);
  if (url == null) return false;
  final anchor = _document.createElement('a') as _JsAnchorElement;
  anchor.href = url;
  anchor.download = filename;
  anchor.style.display = 'none';
  _document.body?.appendChild(anchor);
  anchor.click();
  Timer(const Duration(seconds: 1), () {
    anchor.remove();
    revokeMediaBlobUrlImpl(url);
  });
  return true;
}

int _mediaElementCounter = 0;

Widget buildVideoPreviewPosterImpl({
  required String blobUrl,
  void Function(int durationMs)? onDurationLoaded,
}) {
  return _WebHtmlMediaPlayer(
    blobUrl: blobUrl,
    posterOnly: true,
    autoplay: false,
    onDurationLoaded: onDurationLoaded,
  );
}

Widget buildInlineVideoPlayerImpl({
  required String blobUrl,
  required String filename,
  bool autoplay = false,
  double? width,
  double? height,
}) {
  return _WebHtmlMediaPlayer(
    blobUrl: blobUrl,
    posterOnly: false,
    autoplay: autoplay,
    width: width,
    height: height,
  );
}

class _WebHtmlMediaPlayer extends StatefulWidget {
  const _WebHtmlMediaPlayer({
    required this.blobUrl,
    this.posterOnly = false,
    this.autoplay = false,
    this.onDurationLoaded,
    this.width,
    this.height,
  });

  final String blobUrl;
  final bool posterOnly;
  final bool autoplay;
  final void Function(int durationMs)? onDurationLoaded;
  final double? width;
  final double? height;

  @override
  State<_WebHtmlMediaPlayer> createState() => _WebHtmlMediaPlayerState();
}

class _WebHtmlMediaPlayerState extends State<_WebHtmlMediaPlayer> {
  late String _viewType;
  _JsMediaElement? _element;

  @override
  void initState() {
    super.initState();
    _register();
  }

  @override
  void didUpdateWidget(covariant _WebHtmlMediaPlayer oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.blobUrl != widget.blobUrl ||
        oldWidget.posterOnly != widget.posterOnly) {
      _cleanupElement();
      _register();
    }
  }

  void _cleanupElement() {
    final el = _element;
    _element = null;
    if (el != null) {
      try {
        el.onloadedmetadata = null;
        el.onended = null;
        el.onerror = null;
        el.pause();
        el.removeAttribute('src');
        el.load();
      } catch (_) {}
    }
  }

  void _register() {
    _mediaElementCounter += 1;
    final viewType = 'openim-media-video-$_mediaElementCounter';
    final src = widget.blobUrl;
    final posterOnly = widget.posterOnly;
    final autoplay = widget.autoplay;
    final onDurationLoaded = widget.onDurationLoaded;
    ui_web.platformViewRegistry.registerViewFactory(viewType, (int viewId) {
      final el = _document.createElement('video') as _JsMediaElement;
      el.preload = 'metadata';
      el.setAttribute('playsinline', 'true');
      el.style.backgroundColor = '#0f172a';
      if (posterOnly) {
        el.controls = false;
        el.muted = true;
        el.style.objectFit = 'cover';
        el.style.pointerEvents = 'none';
        el.onloadedmetadata = ((JSAny? _) {
          try {
            final d = el.duration;
            if (d.isFinite && d > 0) {
              onDurationLoaded?.call((d * 1000).round());
              if (d > 0.1) {
                el.currentTime = 0.05;
              }
            }
          } catch (_) {}
        }).toJS;
      } else {
        el.controls = true;
        el.autoplay = autoplay;
        el.style.objectFit = 'contain';
        el.style.borderRadius = '12px';
      }
      el.style.borderRadius = '12px';
      el.style.width = '100%';
      el.style.height = '100%';
      if (src.isNotEmpty) {
        el.src = src;
        if (!posterOnly && autoplay) {
          try {
            el.play()?.toDart.ignore();
          } catch (_) {}
        }
      }
      _element = el;
      return el;
    });
    _viewType = viewType;
  }

  @override
  void dispose() {
    _cleanupElement();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    // Key HtmlElementView by _viewType and avoid ClipRRect around Web
    // PlatformViews so CanvasKit/Skwasm never misaligns the DOM slot.
    final child = HtmlElementView(
      key: ValueKey<String>(_viewType),
      viewType: _viewType,
    );
    if (widget.width == null && widget.height == null) {
      return SizedBox.expand(child: child);
    }
    return SizedBox(
      width: widget.width ?? double.infinity,
      height: widget.height,
      child: child,
    );
  }
}
