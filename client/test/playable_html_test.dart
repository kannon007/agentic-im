import 'package:flutter_test/flutter_test.dart';
import 'package:open_im_client/models/im_models.dart';
import 'package:open_im_client/services/playable_html_sanitizer.dart';

void main() {
  group('extractHtmlTitle', () {
    test('extracts and decodes <title> with entity cleanup and trimming', () {
      const html = '''
      <!doctype html>
      <html>
        <head>
          <title>  Neon &amp; Star &lt;v1&gt; &#39;Arcade&#39;  </title>
        </head>
        <body></body>
      </html>
      ''';
      expect(
        extractHtmlTitle(html, fallbackFilename: 'game.html'),
        "Neon & Star <v1> 'Arcade'",
      );
    });

    test('falls back to filename without .html/.htm when <title> is absent', () {
      expect(
        extractHtmlTitle('<div>hello</div>', fallbackFilename: 'pixel_bounce.HTML'),
        'pixel_bounce',
      );
      expect(
        extractHtmlTitle('<title>   </title>', fallbackFilename: 'mini.htm'),
        'mini',
      );
      expect(
        extractHtmlTitle('', fallbackFilename: '.html'),
        '互动网页',
      );
    });
  });

  group('buildSandboxedPlayableHtml', () {
    test('strips <base>, injects external-resource sandbox CSP & storage shim without platform hooks', () {
      const raw = '''
      <!doctype html>
      <html>
      <head>
        <base href="https://evil.example.com/">
        <title>Test Page \$100</title>
      </head>
      <body><script>localStorage.setItem('k','\$&');</script></body>
      </html>
      ''';
      final interactive = buildSandboxedPlayableHtml(raw);
      expect(interactive.contains('<base'), isFalse);
      expect(interactive, contains(kPlayableHtmlSandboxCsp));
      expect(interactive, contains('script-src https: http: data: blob:'));
      expect(interactive, contains('connect-src https: http: ws: wss: data: blob:'));
      expect(interactive, contains("object-src 'none'"));
      expect(interactive, contains("base-uri 'none'"));
      expect(interactive, contains('localStorage'));
      expect(interactive, contains('sessionStorage'));
      expect(interactive, contains('window.focus()'));
      expect(interactive, contains('ResizeObserver'));
      expect(interactive, isNot(contains('OpenIM')));
      expect(interactive, isNot(contains('shareScore')));
      expect(interactive, contains(r'$100'));
      expect(interactive, contains(r'$&'));
    });

    test('buildSandboxedExternalTabHtml isolates opaque iframe without outer scripts or srcdoc breakout', () {
      const payload =
          '<!doctype html><html><head><title>Test</title></head>'
          '<body><script>window.__xss=1;</script>'
          '<div data-evil=""><script>alert(1)</script><iframe srcdoc="x"></div>'
          '</body></html>';
      final wrapper = buildSandboxedExternalTabHtml(
        payload,
        title: 'Game "><script>alert(2)</script>',
      );
      expect(
        wrapper,
        contains(
          '<iframe sandbox="allow-scripts allow-forms allow-pointer-lock" '
          'referrerpolicy="no-referrer"',
        ),
      );
      expect(wrapper, isNot(contains('allow-same-origin')));
      expect(wrapper, isNot(contains('<script>')));
      expect(wrapper, contains('&lt;script&gt;alert(2)&lt;/script&gt;'));
      expect(wrapper, contains('&quot;&gt;&lt;script&gt;alert(1)&lt;/script&gt;'));
    });

    test('wraps bare fragments lacking <head> and <html>', () {
      final out = buildSandboxedPlayableHtml(
        '<canvas id="c"></canvas><script>console.log(1)</script>',
      );
      expect(out, startsWith('<!doctype html><html><head>'));
      expect(out, contains(kPlayableHtmlSandboxCsp));
      expect(out, contains('<canvas id="c"></canvas>'));
    });
  });

  group('URL sanitization & iframe sandbox policy', () {
    test('sanitizePlayableWebUrl allows http(s) and blocks unsafe schemes or host tokens', () {
      expect(
        sanitizePlayableWebUrl('  https://arcade.example.com/neon/?v=2  '),
        'https://arcade.example.com/neon/?v=2',
      );
      expect(
        sanitizePlayableWebUrl('http://127.0.0.1:5173/game'),
        'http://127.0.0.1:5173/game',
      );
      expect(sanitizePlayableWebUrl('javascript:alert(1)'), isNull);
      expect(sanitizePlayableWebUrl('data:text/html,<script>1</script>'), isNull);
      expect(sanitizePlayableWebUrl('file:///etc/passwd'), isNull);
      expect(sanitizePlayableWebUrl('blob:https://example.com/123'), isNull);
      expect(sanitizePlayableWebUrl('https://evil.com/#oim_ses_secret'), isNull);
      expect(sanitizePlayableWebUrl('/relative/path.html'), isNull);
      expect(sanitizePlayableWebUrl(''), isNull);
    });

    test('computeUrlIframeSandbox grants allow-same-origin strictly to cross-origin URLs', () {
      expect(
        computeUrlIframeSandbox(
          'https://arcade.example.com/game/',
          hostOrigin: 'https://chat.openim.dev',
        ),
        'allow-scripts allow-same-origin allow-forms allow-pointer-lock',
      );
      expect(
        computeUrlIframeSandbox(
          'https://chat.openim.dev/static/game.html',
          hostOrigin: 'https://chat.openim.dev',
        ),
        'allow-scripts allow-forms allow-pointer-lock',
      );
      expect(
        computeUrlIframeSandbox(
          'http://127.0.0.1:5173/',
          hostOrigin: 'http://127.0.0.1:8090',
        ),
        'allow-scripts allow-same-origin allow-forms allow-pointer-lock',
      );
    });
  });

  group('MediaAttachment playable_html & playable_url serialization', () {
    test('round-trips metadata, auto-detects html and entry_url, and enforces 2 MiB cap', () {
      final full = MediaAttachment.fromJson({
        'artifact_id': 'art_1',
        'media_kind': 'playable_html',
        'filename': 'game.html',
        'content_type': 'text/html; charset=utf-8',
        'size': 4096,
        'url': '/v1/rooms/r1/artifacts/art_1',
        'title': '霓虹接星',
        'poster_artifact_id': 'art_poster_1',
        'aspect_ratio': 4.5, // clamped to 2.2
      });
      expect(full.isPlayableHtml, isTrue);
      expect(full.isPlayableHtmlFile, isTrue);
      expect(full.isPlayableUrl, isFalse);
      expect(full.displayTitle, '霓虹接星');
      expect(full.posterArtifactId, 'art_poster_1');
      expect(full.aspectRatio, 2.2);

      final roundTrip = MediaAttachment.fromJson(full.toJson());
      expect(roundTrip.isPlayableHtml, isTrue);
      expect(roundTrip.title, '霓虹接星');
      expect(roundTrip.posterArtifactId, 'art_poster_1');

      final urlCard = MediaAttachment.fromJson({
        'artifact_id': '',
        'filename': 'arcade.example.com',
        'content_type': 'text/uri-list',
        'size': 0,
        'url': 'https://arcade.example.com:8443/play',
        'entry_url': 'https://arcade.example.com:8443/play',
      });
      expect(urlCard.mediaKind, 'playable_url');
      expect(urlCard.isPlayableUrl, isTrue);
      expect(urlCard.isPlayableHtml, isTrue);
      expect(urlCard.playableHostLabel, 'arcade.example.com:8443');
      expect(urlCard.displayTitle, 'arcade.example.com:8443');
      expect(urlCard.toJson()['entry_url'], 'https://arcade.example.com:8443/play');

      final unsafeUrlCard = MediaAttachment.fromJson({
        'artifact_id': '',
        'media_kind': 'playable_url',
        'filename': 'bad',
        'content_type': 'text/uri-list',
        'size': 0,
        'url': 'javascript:alert(1)',
        'entry_url': 'javascript:alert(1)',
      });
      expect(unsafeUrlCard.isPlayableUrl, isFalse);
      expect(unsafeUrlCard.isPlayableHtml, isFalse);

      final autoDetected = MediaAttachment.fromJson({
        'artifact_id': 'art_2',
        'filename': 'arcade.htm',
        'content_type': 'text/html',
        'size': 2048,
        'url': '/v1/rooms/r1/artifacts/art_2',
      });
      expect(autoDetected.mediaKind, 'playable_html');
      expect(autoDetected.isPlayableHtml, isTrue);

      final oversized = MediaAttachment.fromJson({
        'artifact_id': 'art_big',
        'filename': 'bundle.html',
        'content_type': 'text/html',
        'size': maxPlayableHtmlBytes + 100,
        'url': '/v1/rooms/r1/artifacts/art_big',
      });
      expect(oversized.mediaKind, 'file');
      expect(oversized.isPlayableHtml, isFalse);
    });
  });
}
