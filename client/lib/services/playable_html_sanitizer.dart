/// Maximum byte size (2 MiB) for inline playable HTML chat artifacts.
/// Larger `.html` files fall back to standard downloadable file attachments.
const int maxPlayableHtmlBytes = 2 * 1024 * 1024;

/// Maximum character length accepted for generic `openim:draft` sandbox
/// `postMessage` payloads and composer draft injection.
const int maxSandboxDraftChars = 1000;

/// Validates a generic `postMessage` payload from an isolated `playable_html` /
/// `playable_url` iframe.
///
/// Accepts ONLY a `Map` whose `type` is `'openim:draft'` and whose `text` is a
/// non-empty `String` of at most [maxSandboxDraftChars] characters.
/// Returns the trimmed draft text, or `null` if rejected.
String? parseSandboxDraftMessage(Object? data) {
  if (data is! Map) return null;
  if (data['type'] != 'openim:draft') return null;
  final rawText = data['text'];
  if (rawText is! String) return null;
  if (rawText.length > maxSandboxDraftChars) return null;
  final trimmed = rawText.trim();
  if (trimmed.isEmpty) return null;
  return trimmed;
}

/// Sandbox CSP for self-contained or CDN-backed playable HTML chat artifacts.
/// Allows external HTTPS/HTTP/WS media, fonts, scripts, styles, and network
/// APIs while keeping `object-src 'none'` and `base-uri 'none'` inside an
/// opaque (`null`) origin iframe without `allow-same-origin`.
const String kPlayableHtmlSandboxCsp =
    "default-src https: http: data: blob: 'unsafe-inline' 'unsafe-eval'; "
    "script-src https: http: data: blob: 'unsafe-inline' 'unsafe-eval'; "
    "style-src https: http: data: blob: 'unsafe-inline'; "
    "img-src https: http: data: blob:; "
    "media-src https: http: data: blob:; "
    "font-src https: http: data: blob:; "
    "connect-src https: http: ws: wss: data: blob:; "
    "worker-src blob: data:; object-src 'none'; base-uri 'none';";

final RegExp _titleTagRegex = RegExp(
  r'<title\b[^>]*>([\s\S]*?)</title>',
  caseSensitive: false,
);
final RegExp _baseTagRegex = RegExp(
  r'<base\b[^>]*>',
  caseSensitive: false,
);
final RegExp _headOpenTagRegex = RegExp(
  r'<head\b[^>]*>',
  caseSensitive: false,
);
final RegExp _htmlOpenTagRegex = RegExp(
  r'<html\b[^>]*>',
  caseSensitive: false,
);
final RegExp _controlCharsRegex = RegExp(r'[\x00-\x1F\x7F]+');
final RegExp _htmlExtSuffixRegex = RegExp(
  r'\.html?$',
  caseSensitive: false,
);

String _truncateRunes(String text, int maxRunes) {
  if (text.runes.length <= maxRunes) return text;
  return String.fromCharCodes(text.runes.take(maxRunes));
}

String _decodeBasicHtmlEntities(String input) {
  return input
      .replaceAll('&amp;', '&')
      .replaceAll('&lt;', '<')
      .replaceAll('&gt;', '>')
      .replaceAll('&quot;', '"')
      .replaceAll('&#39;', "'")
      .replaceAll('&apos;', "'")
      .replaceAll('&nbsp;', ' ');
}

/// Extracts a clean display title from an HTML document's `<title>` tag,
/// falling back to [fallbackFilename] without `.html`/`.htm`.
String extractHtmlTitle(String rawHtml, {required String fallbackFilename}) {
  final match = _titleTagRegex.firstMatch(rawHtml);
  if (match != null) {
    final rawTitle = match.group(1) ?? '';
    final decoded = _decodeBasicHtmlEntities(rawTitle)
        .replaceAll(_controlCharsRegex, ' ')
        .replaceAll(RegExp(r'\s+'), ' ')
        .trim();
    if (decoded.isNotEmpty) {
      return _truncateRunes(decoded, 48);
    }
  }
  final cleanFallback = fallbackFilename
      .replaceFirst(_htmlExtSuffixRegex, '')
      .replaceAll(_controlCharsRegex, ' ')
      .trim();
  if (cleanFallback.isNotEmpty) {
    return _truncateRunes(cleanFallback, 48);
  }
  return '互动网页';
}

/// Validates and normalizes a playable web page URL.
/// Strictly permits `https://` and `http://` URLs with a non-empty host,
/// rejecting `javascript:`, `data:`, `file:`, `vbscript:`, `blob:`, and any
/// URL carrying `oim_ses_` host session tokens.
String? sanitizePlayableWebUrl(String? rawUrl) {
  final trimmed = rawUrl?.trim() ?? '';
  if (trimmed.isEmpty) return null;
  if (_controlCharsRegex.hasMatch(trimmed) || RegExp(r'\s').hasMatch(trimmed)) {
    return null;
  }
  final lower = trimmed.toLowerCase();
  if (lower.contains('oim_ses_')) return null;

  final uri = Uri.tryParse(trimmed);
  if (uri == null) return null;
  if (uri.scheme != 'https' && uri.scheme != 'http') return null;
  if (uri.host.trim().isEmpty) return null;
  return uri.toString();
}

/// Extracts a concise host/authority label (e.g. `arcade.example.com:5173`)
/// for a validated playable URL, or `''` if invalid.
String playableUrlHostLabel(String? rawUrl) {
  final safe = sanitizePlayableWebUrl(rawUrl);
  if (safe == null) return '';
  final uri = Uri.tryParse(safe);
  if (uri == null) return '';
  return uri.authority.isNotEmpty ? uri.authority : uri.host;
}

/// Computes the `sandbox` attribute for a URL-backed interactive web card
/// iframe. Grants `allow-same-origin` ONLY when [safeUrl] is strictly
/// cross-origin from [hostOrigin], so hosted pages can use ES modules and their
/// own storage while Browser Same-Origin Policy keeps `open-im` host credentials
/// isolated; same-origin URLs omit `allow-same-origin`.
String computeUrlIframeSandbox(String safeUrl, {required String hostOrigin}) {
  final uri = Uri.tryParse(safeUrl);
  if (uri == null ||
      (uri.scheme != 'https' && uri.scheme != 'http') ||
      uri.host.trim().isEmpty) {
    return 'allow-scripts allow-forms allow-pointer-lock';
  }
  final targetOrigin = uri.origin.toLowerCase();
  final cleanHostOrigin = hostOrigin.trim().toLowerCase();
  if (cleanHostOrigin.isNotEmpty && targetOrigin != cleanHostOrigin) {
    return 'allow-scripts allow-same-origin allow-forms allow-pointer-lock';
  }
  return 'allow-scripts allow-forms allow-pointer-lock';
}

/// Wraps user/Bot-provided [rawHtml] with an isolated sandbox CSP (allowing
/// external CDN/media/API resources without `allow-same-origin` on the host),
/// strips `<base>` tags, and provides an ephemeral in-memory `localStorage` and
/// `sessionStorage` shim (preventing `SecurityError` inside opaque `null`
/// origins).
String buildSandboxedPlayableHtml(String rawHtml) {
  final stripped = rawHtml.replaceAll(_baseTagRegex, '');

  final shimBuffer = StringBuffer()
    ..write('<meta http-equiv="Content-Security-Policy" content="')
    ..write(kPlayableHtmlSandboxCsp)
    ..write('">')
    ..write('<script>(function(){')
    ..write(
      'function mkStore(){var d=Object.create(null);return{'
      'getItem:function(k){k=String(k);return Object.prototype.hasOwnProperty.call(d,k)?d[k]:null;},'
      'setItem:function(k,v){d[String(k)]=String(v);},'
      'removeItem:function(k){delete d[String(k)];},'
      'clear:function(){d=Object.create(null);},'
      'key:function(i){var ks=Object.keys(d);return i>=0&&i<ks.length?ks[i]:null;},'
      'get length(){return Object.keys(d).length;}'
      '};}',
    )
    ..write(
      '["localStorage","sessionStorage"].forEach(function(n){'
      'var s=mkStore();'
      'try{Object.defineProperty(window,n,{configurable:true,enumerable:true,get:function(){return s;}});}catch(_){}'
      '});',
    )
    ..write(
      "document.addEventListener('pointerdown',function(){try{window.focus();}catch(_){}},true);"
      "document.addEventListener('click',function(){setTimeout(function(){try{var a=document.activeElement;if(!a||a===document.body||a.offsetParent===null){window.focus();}}catch(_){}},0);},true);"
      "if(window.ResizeObserver){try{new ResizeObserver(function(){window.dispatchEvent(new Event('resize'));}).observe(document.documentElement);}catch(_){}}"
      "window.addEventListener('load',function(){setTimeout(function(){window.dispatchEvent(new Event('resize'));},60);});",
    )
    ..write('})();</script>');

  final injection = shimBuffer.toString();

  if (_headOpenTagRegex.hasMatch(stripped)) {
    return stripped.replaceFirstMapped(
      _headOpenTagRegex,
      (m) => '${m.group(0)}$injection',
    );
  }
  if (_htmlOpenTagRegex.hasMatch(stripped)) {
    return stripped.replaceFirstMapped(
      _htmlOpenTagRegex,
      (m) => '${m.group(0)}<head>$injection</head>',
    );
  }
  return '<!doctype html><html><head>$injection</head><body>$stripped</body></html>';
}

String _escapeHtmlEntity(String value) {
  return value
      .replaceAll('&', '&amp;')
      .replaceAll('<', '&lt;')
      .replaceAll('>', '&gt;')
      .replaceAll('"', '&quot;')
      .replaceAll("'", '&#39;');
}

/// Builds a standalone wrapper document for opening [rawHtml] in a separate
/// browser tab while preserving zero-trust origin isolation: the outer wrapper
/// has zero top-level scripts and embeds the sanitized page inside a full-bleed
/// opaque-origin `<iframe sandbox="allow-scripts allow-forms allow-pointer-lock">`.
String buildSandboxedExternalTabHtml(
  String rawHtml, {
  required String title,
}) {
  final cleanTitle = title.replaceAll(_controlCharsRegex, ' ').trim();
  final escapedTitle = _escapeHtmlEntity(
    cleanTitle.isNotEmpty ? cleanTitle : '互动网页',
  );
  final safeDoc = buildSandboxedPlayableHtml(rawHtml);
  final escapedSrcDoc = _escapeHtmlEntity(safeDoc);
  return '<!doctype html>'
      '<html lang="zh-CN">'
      '<head>'
      '<meta charset="utf-8">'
      '<meta name="viewport" content="width=device-width,initial-scale=1">'
      '<title>$escapedTitle</title>'
      '<style>'
      'html,body{margin:0;padding:0;width:100%;height:100%;overflow:hidden;background:#0f172a;}'
      'iframe{position:fixed;inset:0;width:100vw;height:100vh;border:0;background:#0f172a;display:block;}'
      '</style>'
      '</head>'
      '<body>'
      '<iframe sandbox="allow-scripts allow-forms allow-pointer-lock" '
      'referrerpolicy="no-referrer" '
      'title="$escapedTitle" '
      'srcdoc="$escapedSrcDoc"></iframe>'
      '</body>'
      '</html>';
}
