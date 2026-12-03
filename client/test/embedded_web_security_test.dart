import 'package:flutter_test/flutter_test.dart';
import 'package:open_im_client/ui/widgets/embedded_web/embedded_web_surface.dart';

void main() {
  group('isAllowedNavigationUrl', () {
    test('allows https://, http://, and about:blank', () {
      expect(isAllowedNavigationUrl('https://example.com'), isTrue);
      expect(
        isAllowedNavigationUrl('https://sub.example.com:8443/path?a=1#frag'),
        isTrue,
      );
      expect(isAllowedNavigationUrl('http://localhost:8080/app'), isTrue);
      expect(isAllowedNavigationUrl('about:blank'), isTrue);
      expect(isAllowedNavigationUrl('ABOUT:BLANK'), isTrue);
      expect(isAllowedNavigationUrl('  https://example.com/ok  '), isTrue);
    });

    test('rejects javascript:, file:, data:, intent:, content:, and malformed URLs', () {
      expect(isAllowedNavigationUrl('javascript:alert(1)'), isFalse);
      expect(isAllowedNavigationUrl('JAVASCRIPT:void(0)'), isFalse);
      expect(isAllowedNavigationUrl('file:///etc/passwd'), isFalse);
      expect(isAllowedNavigationUrl('file:///C:/Windows/win.ini'), isFalse);
      expect(isAllowedNavigationUrl('data:text/html,<script>alert(1)</script>'), isFalse);
      expect(isAllowedNavigationUrl('intent://scan/#Intent;scheme=zxing;end'), isFalse);
      expect(isAllowedNavigationUrl('content://com.example.provider/secret'), isFalse);
      expect(isAllowedNavigationUrl('blob:https://example.com/1234'), isFalse);
      expect(isAllowedNavigationUrl('vbscript:msgbox(1)'), isFalse);
      expect(isAllowedNavigationUrl(''), isFalse);
      expect(isAllowedNavigationUrl('   '), isFalse);
      expect(isAllowedNavigationUrl('https://'), isFalse);
      expect(isAllowedNavigationUrl('https://example.com/has space'), isFalse);
      expect(isAllowedNavigationUrl('https://example.com/\nnewline'), isFalse);
    });
  });

  group('buildOpenImDraftShimJs', () {
    test('returns non-empty JS referencing openim:draft and forwardCall', () {
      const forward = 'window.chrome.webview.postMessage(p)';
      final js = buildOpenImDraftShimJs(forward);

      expect(js, isNotEmpty);
      expect(js, contains('openim:draft'));
      expect(js, contains(forward));
    });
  });
}
