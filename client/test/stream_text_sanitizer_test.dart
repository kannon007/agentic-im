import 'package:flutter_test/flutter_test.dart';
import 'package:open_im_client/ui/chat/stream_text_sanitizer.dart';

void main() {
  group('sanitizeStreamingDisplayText', () {
    test('returns empty string for empty or whitespace input', () {
      expect(sanitizeStreamingDisplayText(''), '');
      expect(sanitizeStreamingDisplayText('  \n\t  '), '');
    });

    test('preserves normal prose and non-protocol code blocks', () {
      const prose = '点击开始后，在 15 秒内观察模拟 K 线并买卖。';
      expect(sanitizeStreamingDisplayText(prose), prose);

      const code = 'Python:\n```python\nprint("hi")\n```\n\nGo:\n```go\nfmt.Println("hi")\n```';
      expect(sanitizeStreamingDisplayText(code), code);
    });

    test('suppresses open and closed openim-playable-html blocks while preserving caption', () {
      const openHtml =
          '点击开始后，在 15 秒内观察模拟 K 线并买卖...\n\n```openim-playable-html\n<!DOCTYPE html>\n<html><head><title>K线</title></head>';
      expect(
        sanitizeStreamingDisplayText(openHtml),
        '点击开始后，在 15 秒内观察模拟 K 线并买卖...\n\n正在生成互动网页…',
      );

      const closedHtml =
          '```OPENIM-PLAYABLE-HTML\n<!DOCTYPE html>\n<html><body>ok</body></html>\n```';
      expect(sanitizeStreamingDisplayText(closedHtml), '正在生成互动网页…');
    });

    test('suppresses open and closed openim-playable-url and openim-a2ui blocks', () {
      const openUrl =
          '推荐体验：\n\n```openim-playable-url\n{"url":"https://example.com"';
      expect(
        sanitizeStreamingDisplayText(openUrl),
        '推荐体验：\n\n正在生成互动网页卡片…',
      );

      const openA2ui =
          '请投票：\n\n```openim-a2ui\n{"template":{"type":"column"';
      expect(
        sanitizeStreamingDisplayText(openA2ui),
        '请投票：\n\n正在生成交互卡片…',
      );

      const closedA2ui =
          '```openim-a2ui\n{"template":{"type":"text"}}\n```\n\n请确认。';
      expect(
        sanitizeStreamingDisplayText(closedA2ui),
        '正在生成交互卡片…\n\n请确认。',
      );
    });

    test('handles html fence distinction between full documents and small snippets', () {
      const openDocTag = '预览：\n```html\n<!doctype html>';
      expect(sanitizeStreamingDisplayText(openDocTag), '预览：\n\n正在生成互动网页…');

      const openStyleTag = '```html\n<style>body{margin:0}</style>';
      expect(sanitizeStreamingDisplayText(openStyleTag), '正在生成互动网页…');

      const openMultiLine = '预览：\n```html\n<div class="app">\n  <canvas id="c"></canvas>';
      expect(sanitizeStreamingDisplayText(openMultiLine), '预览：\n\n正在生成互动网页…');

      const openSingleSnippet = '示例：\n```html\n<div class="btn">Hi</div>';
      expect(sanitizeStreamingDisplayText(openSingleSnippet), openSingleSnippet);

      const closedSmallSnippet =
          '写法如下：\n\n```html\n<div class="card">\n  <p>Hello</p>\n</div>\n```';
      expect(sanitizeStreamingDisplayText(closedSmallSnippet), closedSmallSnippet);

      const closedFullDoc =
          '已生成：\n\n```html\n<!DOCTYPE html>\n<html><body>Hi</body></html>\n```';
      expect(sanitizeStreamingDisplayText(closedFullDoc), '已生成：\n\n正在生成互动网页…');
    });

    test('does not misparse protocol fence inside 4-backtick outer markdown block', () {
      const nested =
          '示例：\n````markdown\n```openim-playable-html\n<!DOCTYPE html>\n<html></html>\n```\n````';
      expect(sanitizeStreamingDisplayText(nested), nested);
    });
  });
}
