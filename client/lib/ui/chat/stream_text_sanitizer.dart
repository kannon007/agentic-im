const String _placeholderPlayableHtml = '正在生成互动网页…';
const String _placeholderPlayableUrl = '正在生成互动网页卡片…';
const String _placeholderA2ui = '正在生成交互卡片…';

final RegExp _htmlDocTagRegex = RegExp(
  r'(?:<!doctype|<html\b)',
  caseSensitive: false,
);
final RegExp _htmlOpenDocTagRegex = RegExp(
  r'(?:<!doctype|<html\b|<head\b|<style\b|<body\b)',
  caseSensitive: false,
);

/// Suppresses raw protocol fenced blocks (open or closed) in live streaming
/// display text so even third-party BYO-Bots that bypass `agentic-bridge` never
/// flash raw HTML or protocol JSON in `_StreamingRow`.
String sanitizeStreamingDisplayText(String raw) {
  if (raw.trim().isEmpty) {
    return '';
  }

  final normalized = raw.replaceAll('\r\n', '\n');
  final lines = normalized.split('\n');

  final segments = <_StreamSegment>[];
  final textBuf = <String>[];
  var replaced = false;

  void flushText() {
    if (textBuf.isEmpty) return;
    segments.add(_StreamSegment(text: textBuf.join('\n')));
    textBuf.clear();
  }

  var inFence = false;
  var fenceTicks = 0;
  var fenceLang = '';
  final fenceLines = <String>[];

  for (final line in lines) {
    if (!inFence) {
      final open = _parseFenceOpenLine(line);
      if (open != null) {
        inFence = true;
        fenceTicks = open.ticks;
        fenceLang = open.lang;
        fenceLines
          ..clear()
          ..add(line);
        continue;
      }
      textBuf.add(line);
      continue;
    }

    if (_isFenceCloseLine(line, fenceTicks)) {
      final body = fenceLines.length > 1 ? fenceLines.sublist(1).join('\n') : '';
      final placeholder = _protocolBlockPlaceholder(
        fenceLang,
        body,
        isOpen: false,
      );
      if (placeholder != null) {
        flushText();
        segments.add(_StreamSegment(text: placeholder, isPlaceholder: true));
        replaced = true;
      } else {
        textBuf
          ..addAll(fenceLines)
          ..add(line);
      }
      inFence = false;
      fenceTicks = 0;
      fenceLang = '';
      fenceLines.clear();
      continue;
    }

    fenceLines.add(line);
  }

  if (inFence) {
    final body = fenceLines.length > 1 ? fenceLines.sublist(1).join('\n') : '';
    final placeholder = _protocolBlockPlaceholder(
      fenceLang,
      body,
      isOpen: true,
    );
    if (placeholder != null) {
      flushText();
      segments.add(_StreamSegment(text: placeholder, isPlaceholder: true));
      replaced = true;
    } else {
      textBuf.addAll(fenceLines);
    }
  }

  if (!replaced) {
    return raw;
  }
  flushText();

  final out = <String>[];
  for (final seg in segments) {
    final trimmed = seg.text.trim();
    if (trimmed.isEmpty) continue;
    if (seg.isPlaceholder && out.isNotEmpty && out.last == trimmed) {
      continue;
    }
    out.add(trimmed);
  }
  return out.join('\n\n');
}

class _StreamSegment {
  const _StreamSegment({required this.text, this.isPlaceholder = false});

  final String text;
  final bool isPlaceholder;
}

class _FenceOpen {
  const _FenceOpen({required this.ticks, required this.lang});

  final int ticks;
  final String lang;
}

_FenceOpen? _parseFenceOpenLine(String line) {
  var start = 0;
  while (start < line.length &&
      (line.codeUnitAt(start) == 0x20 || line.codeUnitAt(start) == 0x09)) {
    start++;
  }
  if (line.length - start < 3 || line.codeUnitAt(start) != 0x60) {
    return null;
  }
  var end = start;
  while (end < line.length && line.codeUnitAt(end) == 0x60) {
    end++;
  }
  final ticks = end - start;
  if (ticks < 3) {
    return null;
  }
  final rest = line.substring(end);
  if (rest.contains('`')) {
    return null;
  }
  final trimmed = rest.trim();
  final lang =
      trimmed.isEmpty ? '' : trimmed.split(RegExp(r'\s+')).first.toLowerCase();
  return _FenceOpen(ticks: ticks, lang: lang);
}

bool _isFenceCloseLine(String line, int minTicks) {
  final trimmed = line.trim();
  if (trimmed.length < minTicks) {
    return false;
  }
  for (var i = 0; i < trimmed.length; i++) {
    if (trimmed.codeUnitAt(i) != 0x60) {
      return false;
    }
  }
  return true;
}

String? _protocolBlockPlaceholder(
  String lang,
  String body, {
  required bool isOpen,
}) {
  switch (lang) {
    case 'openim-playable-html':
      return _placeholderPlayableHtml;
    case 'openim-playable-url':
      return _placeholderPlayableUrl;
    case 'openim-a2ui':
      return _placeholderA2ui;
    case 'html':
      if (_htmlDocTagRegex.hasMatch(body)) {
        return _placeholderPlayableHtml;
      }
      if (isOpen &&
          (_countEffectiveBodyLines(body) >= 2 ||
              _htmlOpenDocTagRegex.hasMatch(body))) {
        return _placeholderPlayableHtml;
      }
      return null;
  }
  if (isOpen && lang.startsWith('openim-')) {
    if (lang.startsWith('openim-playable-u')) {
      return _placeholderPlayableUrl;
    }
    if (lang.startsWith('openim-a2')) {
      return _placeholderA2ui;
    }
    return _placeholderPlayableHtml;
  }
  return null;
}

int _countEffectiveBodyLines(String body) {
  var end = body.length;
  while (end > 0 && body.codeUnitAt(end - 1) == 0x0A) {
    end--;
  }
  if (end == 0) {
    return 0;
  }
  var lines = 1;
  for (var i = 0; i < end; i++) {
    if (body.codeUnitAt(i) == 0x0A) {
      lines++;
    }
  }
  return lines;
}
