import 'dart:async';

import 'package:flutter/material.dart';

import '../../icons/linear_icons.dart';
import '../../services/clipboard_helper.dart';
import '../../services/open_im_client.dart';
import '../../theme/app_theme.dart';
import '../apps/external_web_embed.dart';

/// Parsed segment inside a message body.
sealed class MessageTextSegment {
  const MessageTextSegment();
}

class PlainTextSegment extends MessageTextSegment {
  const PlainTextSegment(this.text);
  final String text;
}

class BlockedExternalImageSegment extends MessageTextSegment {
  const BlockedExternalImageSegment({
    required this.alt,
    required this.url,
    required this.host,
  });

  final String alt;
  final String url;
  final String host;
}

class CodeBlockSegment extends MessageTextSegment {
  const CodeBlockSegment({
    required this.language,
    required this.code,
  });

  final String language;
  final String code;
}

class SafeExternalLink {
  const SafeExternalLink({
    required this.url,
    required this.host,
    this.label,
  });

  final String url;
  final String host;
  final String? label;
}

final RegExp _fencedCodePattern = RegExp(
  r'```([a-zA-Z0-9_+\-]*)[ \t]*\r?\n?([\s\S]*?)```',
  multiLine: true,
);
final RegExp _markdownImagePattern = RegExp(r'!\[([^\]]*)\]\(([^)\s]+)\)');
final RegExp _markdownLinkPattern = RegExp(r'\[([^\]]+)\]\(([^)\s]+)\)');
final RegExp _rawHttpUrlPattern = RegExp(
  r'''https?://[^\s<>\[\]()"`'，。！？、；：]+''',
  caseSensitive: false,
);

List<MessageTextSegment> _parseInlineSegments(String chunk) {
  if (chunk.isEmpty) return const <MessageTextSegment>[];
  final segments = <MessageTextSegment>[];
  var lastIndex = 0;

  for (final match in _markdownImagePattern.allMatches(chunk)) {
    if (match.start > lastIndex) {
      segments.add(PlainTextSegment(chunk.substring(lastIndex, match.start)));
    }
    final full = match.group(0)!;
    final alt = match.group(1) ?? '';
    final url = match.group(2) ?? '';
    final uri = Uri.tryParse(url);
    final isHttp = uri != null &&
        (uri.scheme.toLowerCase() == 'https' ||
            uri.scheme.toLowerCase() == 'http');
    if (isHttp) {
      final host = uri.host.isNotEmpty ? uri.host : '外部站点';
      segments.add(BlockedExternalImageSegment(alt: alt, url: url, host: host));
    } else {
      segments.add(PlainTextSegment(full));
    }
    lastIndex = match.end;
  }

  if (lastIndex < chunk.length) {
    segments.add(PlainTextSegment(chunk.substring(lastIndex)));
  }
  return segments;
}

/// Splits message text into fenced code blocks, plain segments, and intercepted
/// external `![alt](https://...)` image chips so the client NEVER auto-fetches
/// third-party tracking images.
List<MessageTextSegment> parseMessageTextSegments(String raw) {
  if (raw.isEmpty) return const <MessageTextSegment>[];
  final segments = <MessageTextSegment>[];
  var lastIndex = 0;

  for (final match in _fencedCodePattern.allMatches(raw)) {
    if (match.start > lastIndex) {
      segments.addAll(_parseInlineSegments(raw.substring(lastIndex, match.start)));
    }
    final lang = (match.group(1) ?? '').trim();
    var code = match.group(2) ?? '';
    if (code.endsWith('\n')) {
      code = code.substring(0, code.length - 1);
    }
    segments.add(CodeBlockSegment(language: lang, code: code));
    lastIndex = match.end;
  }

  if (lastIndex < raw.length) {
    segments.addAll(_parseInlineSegments(raw.substring(lastIndex)));
  }
  return segments;
}

/// Extracts safe `http://` / `https://` links outside fenced code blocks and
/// outside intercepted `![alt](url)` image markdown, strictly filtering out
/// `javascript:`, `data:`, `file:` schemes.
List<SafeExternalLink> extractSafeExternalLinks(String raw) {
  if (raw.isEmpty) return const <SafeExternalLink>[];
  final withoutCode = raw.replaceAll(_fencedCodePattern, ' ');
  final withoutImages = withoutCode.replaceAll(_markdownImagePattern, ' ');

  final seen = <String>{};
  final links = <SafeExternalLink>[];

  void tryAdd(String candidate, {String? label}) {
    var cleaned = candidate.trim();
    while (cleaned.isNotEmpty &&
        (cleaned.endsWith('.') ||
            cleaned.endsWith(',') ||
            cleaned.endsWith(';') ||
            cleaned.endsWith(')'))) {
      cleaned = cleaned.substring(0, cleaned.length - 1);
    }
    if (!isSafeExternalHttpUrl(cleaned)) return;
    if (!seen.add(cleaned)) return;
    final uri = Uri.tryParse(cleaned);
    if (uri == null || uri.host.isEmpty) return;
    links.add(
      SafeExternalLink(
        url: cleaned,
        host: uri.host,
        label: label,
      ),
    );
  }

  final withoutMdLinks = withoutImages.replaceAllMapped(_markdownLinkPattern, (m) {
    final label = (m.group(1) ?? '').trim();
    final url = (m.group(2) ?? '').trim();
    tryAdd(url, label: label.isNotEmpty ? label : null);
    return ' ';
  });

  for (final match in _rawHttpUrlPattern.allMatches(withoutMdLinks)) {
    tryAdd(match.group(0) ?? '');
    if (links.length >= 3) break;
  }

  return links.take(3).toList();
}

/// Zero-Exfil Markdown text renderer: never uses `Image.network` or `NetworkImage`.
/// - External Markdown images render as clickable `外部图片已拦截自动加载 (<host>)` chips.
/// - Fenced code blocks render in a dark/tinted monospace block with a `复制代码` button.
/// - Safe `http(s)://` links render compact clickable link preview chips.
class ZeroExfilMarkdownText extends StatelessWidget {
  const ZeroExfilMarkdownText({
    super.key,
    required this.text,
    required this.isSelf,
    required this.onTapBlockedImageUrl,
    this.onCopyCode,
    this.onTapSafeLink,
  });

  final String text;
  final bool isSelf;
  final void Function(String url) onTapBlockedImageUrl;
  final VoidCallback? onCopyCode;
  final void Function(String url)? onTapSafeLink;

  @override
  Widget build(BuildContext context) {
    final segments = parseMessageTextSegments(text);
    final safeLinks = extractSafeExternalLinks(text);
    final textColor = isSelf ? Colors.white : AppColors.textPrimary;

    final hasCodeBlock = segments.any((s) => s is CodeBlockSegment);

    if (!hasCodeBlock && safeLinks.isEmpty) {
      return _buildInlineRichText(segments, textColor);
    }

    // Group consecutive inline segments between code blocks
    final children = <Widget>[];
    final inlineBuf = <MessageTextSegment>[];

    void flushInline() {
      if (inlineBuf.isEmpty) return;
      final hasVisibleText = inlineBuf.any(
        (s) => s is! PlainTextSegment || s.text.trim().isNotEmpty,
      );
      if (hasVisibleText) {
        if (children.isNotEmpty) {
          children.add(const SizedBox(height: 6));
        }
        children.add(_buildInlineRichText(List.of(inlineBuf), textColor));
      }
      inlineBuf.clear();
    }

    for (final seg in segments) {
      if (seg is CodeBlockSegment) {
        flushInline();
        if (children.isNotEmpty) {
          children.add(const SizedBox(height: 6));
        }
        children.add(
          _CodeBlockCard(
            segment: seg,
            onCopyCode: onCopyCode,
          ),
        );
      } else {
        inlineBuf.add(seg);
      }
    }
    flushInline();

    if (safeLinks.isNotEmpty) {
      if (children.isNotEmpty) {
        children.add(const SizedBox(height: 6));
      }
      children.add(
        Wrap(
          spacing: 6,
          runSpacing: 6,
          children: safeLinks
              .map(
                (link) => _SafeLinkPreviewChip(
                  link: link,
                  isSelf: isSelf,
                  onTap: () {
                    if (!isSafeExternalHttpUrl(link.url)) return;
                    if (onTapSafeLink != null) {
                      onTapSafeLink!(link.url);
                    } else {
                      openExternalWebWindow(link.url);
                    }
                  },
                ),
              )
              .toList(),
        ),
      );
    }

    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      children: children,
    );
  }

  Widget _buildInlineRichText(
    List<MessageTextSegment> segments,
    Color textColor,
  ) {
    if (segments.length == 1 && segments.first is PlainTextSegment) {
      return Text(
        (segments.first as PlainTextSegment).text,
        style: TextStyle(
          fontSize: 14,
          height: 1.5,
          color: textColor,
        ),
      );
    }

    return Text.rich(
      TextSpan(
        style: TextStyle(
          fontSize: 14,
          height: 1.5,
          color: textColor,
        ),
        children: [
          for (final seg in segments)
            if (seg is PlainTextSegment)
              TextSpan(text: seg.text)
            else if (seg is BlockedExternalImageSegment)
              WidgetSpan(
                alignment: PlaceholderAlignment.middle,
                child: SelectionContainer.disabled(
                  child: Padding(
                    padding: const EdgeInsets.symmetric(vertical: 2),
                    child: GestureDetector(
                      onTap: () => onTapBlockedImageUrl(seg.url),
                      child: Container(
                        padding: const EdgeInsets.symmetric(
                          horizontal: 9,
                          vertical: 3,
                        ),
                        decoration: BoxDecoration(
                          color: isSelf
                              ? Colors.white.withValues(alpha: 0.2)
                              : AppColors.surfaceInput,
                          borderRadius: BorderRadius.circular(AppRadii.pill),
                          border: Border.all(
                            color: isSelf
                                ? Colors.white.withValues(alpha: 0.35)
                                : AppColors.borderHairline,
                          ),
                        ),
                        child: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            LinearIcon(
                              LinearIconKind.link,
                              size: 12,
                              color: isSelf
                                  ? Colors.white
                                  : AppColors.textSecondary,
                            ),
                            const SizedBox(width: 4),
                            Flexible(
                              child: Text(
                                '外部图片已拦截自动加载 (${seg.host})',
                                style: TextStyle(
                                  fontSize: 12,
                                  fontWeight: FontWeight.w600,
                                  color: isSelf
                                      ? Colors.white
                                      : AppColors.textSecondary,
                                ),
                              ),
                            ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              ),
        ],
      ),
    );
  }
}

class _CodeBlockCard extends StatelessWidget {
  const _CodeBlockCard({
    required this.segment,
    this.onCopyCode,
  });

  final CodeBlockSegment segment;
  final VoidCallback? onCopyCode;

  @override
  Widget build(BuildContext context) {
    final langLabel = segment.language.isNotEmpty ? segment.language : 'code';
    return Container(
      width: double.infinity,
      decoration: BoxDecoration(
        color: const Color(0xFF0F172A),
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: const Color(0xFF1E293B)),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        mainAxisSize: MainAxisSize.min,
        children: [
          SelectionContainer.disabled(
            child: Container(
              padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 5),
              decoration: const BoxDecoration(
                color: Color(0xFF1E293B),
                borderRadius: BorderRadius.vertical(top: Radius.circular(9)),
              ),
              child: Row(
                mainAxisAlignment: MainAxisAlignment.spaceBetween,
                children: [
                  Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      const LinearIcon(
                        LinearIconKind.code,
                        size: 12,
                        color: Color(0xFF94A3B8),
                      ),
                      const SizedBox(width: 5),
                      Text(
                        langLabel,
                        style: const TextStyle(
                          fontSize: 11,
                          fontWeight: FontWeight.w600,
                          color: Color(0xFFCBD5E1),
                        ),
                      ),
                    ],
                  ),
                  InkWell(
                    borderRadius: BorderRadius.circular(6),
                    onTap: () {
                      unawaited(() async {
                        final ok = await copyTextToClipboard(segment.code);
                        if (ok) {
                          onCopyCode?.call();
                        }
                      }());
                    },
                    child: const Padding(
                      padding: EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        children: [
                          LinearIcon(
                            LinearIconKind.copy,
                            size: 11.5,
                            color: Color(0xFFE2E8F0),
                          ),
                          SizedBox(width: 4),
                          Text(
                            '复制代码',
                            style: TextStyle(
                              fontSize: 11,
                              fontWeight: FontWeight.w600,
                              color: Color(0xFFE2E8F0),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ],
              ),
            ),
          ),
          Padding(
            padding: const EdgeInsets.all(10),
            child: SingleChildScrollView(
              scrollDirection: Axis.horizontal,
              child: Text(
                segment.code,
                style: const TextStyle(
                  fontFamily: 'monospace',
                  fontSize: 12.5,
                  height: 1.45,
                  color: Color(0xFFF8FAFC),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _SafeLinkPreviewChip extends StatelessWidget {
  const _SafeLinkPreviewChip({
    required this.link,
    required this.isSelf,
    required this.onTap,
  });

  final SafeExternalLink link;
  final bool isSelf;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final bg = isSelf
        ? Colors.white.withValues(alpha: 0.16)
        : AppColors.surfaceSubtle;
    final borderColor = isSelf
        ? Colors.white.withValues(alpha: 0.3)
        : AppColors.borderHairline;
    final fg = isSelf ? Colors.white : AppColors.bubbleSelf;
    final subFg = isSelf
        ? Colors.white.withValues(alpha: 0.8)
        : AppColors.textSecondary;

    return SelectionContainer.disabled(
      child: InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(9),
        child: Container(
          constraints: const BoxConstraints(maxWidth: 300),
          padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 6),
          decoration: BoxDecoration(
            color: bg,
            borderRadius: BorderRadius.circular(9),
            border: Border.all(color: borderColor),
          ),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              LinearIcon(
                LinearIconKind.externalLink,
                size: 13,
                color: fg,
              ),
              const SizedBox(width: 6),
              Flexible(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Text(
                      link.label != null && link.label!.isNotEmpty
                          ? '${link.label} · ${link.host}'
                          : link.host,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 11.5,
                        fontWeight: FontWeight.w600,
                        color: fg,
                      ),
                    ),
                    Text(
                      link.url,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 10.5,
                        color: subFg,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
