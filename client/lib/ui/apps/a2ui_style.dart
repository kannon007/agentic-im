part of 'a2ui_renderer.dart';

class _TonePalette {
  const _TonePalette({
    required this.fg,
    required this.bg,
    required this.border,
    required this.bar,
  });

  final Color fg;
  final Color bg;
  final Color border;
  final Color bar;

  static const _TonePalette defaultTone = _TonePalette(
    fg: AppColors.textPrimary,
    bg: AppColors.surfaceInput,
    border: AppColors.borderHairline,
    bar: AppColors.textPrimary,
  );

  static const _TonePalette muted = _TonePalette(
    fg: AppColors.textSecondary,
    bg: AppColors.surfaceSubtle,
    border: AppColors.borderHairline,
    bar: AppColors.textMuted,
  );

  static const _TonePalette accent = _TonePalette(
    fg: AppColors.bubbleSelf,
    bg: AppColors.pillActiveBg,
    border: AppColors.pillActiveBorder,
    bar: AppColors.bubbleSelf,
  );

  static const _TonePalette red = _TonePalette(
    fg: Color(0xFFDC2626),
    bg: Color(0xFFFEF2F2),
    border: Color(0xFFFECACA),
    bar: Color(0xFFDC2626),
  );

  static const _TonePalette green = _TonePalette(
    fg: Color(0xFF059669),
    bg: Color(0xFFECFDF5),
    border: Color(0xFFA7F3D0),
    bar: Color(0xFF059669),
  );

  static const _TonePalette amber = _TonePalette(
    fg: AppColors.gateAccent,
    bg: AppColors.gateTint,
    border: AppColors.gateBorder,
    bar: AppColors.gateAccent,
  );
}

class _ResolvedStyle {
  const _ResolvedStyle({
    required this.palette,
    this.tone,
    this.variant,
    this.size,
    this.weight,
    this.radius,
  });

  final _TonePalette palette;
  final String? tone;
  final String? variant;
  final String? size;
  final String? weight;
  final String? radius;
}

final RegExp _explicitSignedNumberPattern =
    RegExp(r'([+\-\u2212])\s*(\d+(?:,\d+)*(?:\.\d+)?)');
final RegExp _unsignedNumberPattern =
    RegExp(r'(\d+(?:,\d+)*(?:\.\d+)?)');

extension _A2uiStyle on _A2UITemplateViewState {
  // ---------------------------------------------------------------------------
  // Tone, sign & unified style resolution
  // ---------------------------------------------------------------------------

  int _detectDeltaSign(dynamic raw) {
    if (raw == null) return 0;
    if (raw is num) {
      if (raw > 0) return 1;
      if (raw < 0) return -1;
      return 0;
    }
    final text = raw.toString().trim();
    if (text.isEmpty) return 0;

    final explicitMatch = _explicitSignedNumberPattern.firstMatch(text);
    if (explicitMatch != null) {
      final signToken = explicitMatch.group(1) ?? '';
      final numPart = (explicitMatch.group(2) ?? '').replaceAll(',', '');
      final parsed = double.tryParse(numPart);
      if (parsed != null) {
        if (parsed == 0) return 0;
        if (signToken == '-' || signToken == '\u2212') return -1;
        return 1;
      }
    }

    final unsignedMatch = _unsignedNumberPattern.firstMatch(text);
    if (unsignedMatch != null) {
      final numPart = (unsignedMatch.group(1) ?? '').replaceAll(',', '');
      final parsed = double.tryParse(numPart);
      if (parsed != null) {
        if (parsed == 0) return 0;
        return 1;
      }
    }

    if (text.startsWith('+')) return 1;
    if (text.startsWith('-') || text.startsWith('\u2212')) return -1;
    return 0;
  }

  _TonePalette _paletteForTone(
    String? tone, {
    String? toneBySign,
    dynamic valueForSign,
    _TonePalette fallback = _TonePalette.defaultTone,
  }) {
    final signMode = (toneBySign ?? '').trim();
    if (signMode == 'red_up' || signMode == 'green_up') {
      final sign = _detectDeltaSign(valueForSign);
      if (sign != 0) {
        if (signMode == 'red_up') {
          return sign > 0 ? _TonePalette.red : _TonePalette.green;
        }
        return sign > 0 ? _TonePalette.green : _TonePalette.red;
      }
    }
    switch ((tone ?? '').trim()) {
      case 'muted':
        return _TonePalette.muted;
      case 'accent':
        return _TonePalette.accent;
      case 'red':
        return _TonePalette.red;
      case 'green':
        return _TonePalette.green;
      case 'amber':
        return _TonePalette.amber;
      case 'default':
        return _TonePalette.defaultTone;
      default:
        return fallback;
    }
  }

  String? _nonEmptyString(dynamic raw) {
    final s = raw?.toString().trim() ?? '';
    return s.isEmpty ? null : s;
  }

  _ResolvedStyle _resolveStyle(
    Map<String, dynamic> node,
    _EvalScope scope, {
    dynamic valueForSign,
    _TonePalette fallback = _TonePalette.defaultTone,
  }) {
    final rawStyle = node['style'];
    final styleMap = rawStyle is Map
        ? Map<String, dynamic>.from(rawStyle)
        : const <String, dynamic>{};

    final tone = _nonEmptyString(styleMap['tone'] ?? node['tone']);
    final toneBySign =
        _nonEmptyString(styleMap['tone_by_sign'] ?? node['tone_by_sign']);
    final variant = _nonEmptyString(styleMap['variant'] ?? node['variant']);
    final size = _nonEmptyString(styleMap['size'] ?? node['size']);
    final weight = _nonEmptyString(styleMap['weight'] ?? node['weight']);
    final radius = _nonEmptyString(styleMap['radius'] ?? node['radius']);

    final hasSignSource = styleMap.containsKey('sign_source') ||
        node.containsKey('sign_source');
    final rawSignSource = styleMap.containsKey('sign_source')
        ? styleMap['sign_source']
        : node['sign_source'];
    dynamic effectiveSignValue = valueForSign;
    if (hasSignSource && rawSignSource != null) {
      final evaluated = _resolveDynamic(
        rawSignSource,
        scope,
        allowBarePath: true,
      );
      effectiveSignValue = evaluated ?? _interpolate(rawSignSource, scope);
    }

    final palette = _paletteForTone(
      tone,
      toneBySign: toneBySign,
      valueForSign: effectiveSignValue,
      fallback: fallback,
    );

    return _ResolvedStyle(
      palette: palette,
      tone: tone,
      variant: variant,
      size: size,
      weight: weight,
      radius: radius,
    );
  }

  double _resolveRadius(String? radiusToken, {double defaultRadius = 6.0}) {
    switch ((radiusToken ?? '').trim()) {
      case 'sm':
        return 6.0;
      case 'md':
        return 10.0;
      case 'pill':
        return 999.0;
      default:
        return defaultRadius;
    }
  }

  double _resolveFontSize(String? sizeToken, {required double defaultSize}) {
    switch ((sizeToken ?? '').trim()) {
      case 'xs':
        return 11.0;
      case 'sm':
        return 12.0;
      case 'md':
        return 13.5;
      case 'lg':
        return 15.0;
      default:
        return defaultSize;
    }
  }

  FontWeight _resolveFontWeight(
    String? weightToken, {
    required FontWeight defaultWeight,
  }) {
    switch ((weightToken ?? '').trim()) {
      case 'normal':
        return FontWeight.w400;
      case 'medium':
        return FontWeight.w500;
      case 'semibold':
        return FontWeight.w600;
      case 'bold':
        return FontWeight.w700;
      default:
        return defaultWeight;
    }
  }

  ({Color bg, Color fg, Color? borderColor}) _resolveVariantColors(
    _TonePalette palette,
    String variant,
  ) {
    switch (variant.trim()) {
      case 'solid':
        return (bg: palette.bar, fg: Colors.white, borderColor: null);
      case 'outline':
        return (bg: Colors.transparent, fg: palette.fg, borderColor: palette.fg);
      case 'ghost':
        return (bg: Colors.transparent, fg: palette.fg, borderColor: null);
      case 'soft':
      default:
        return (bg: palette.bg, fg: palette.fg, borderColor: palette.border);
    }
  }

  // ---------------------------------------------------------------------------
  // Alignment helpers
  // ---------------------------------------------------------------------------

  CrossAxisAlignment _parseCrossAxisAlignment(
    String? raw, {
    required CrossAxisAlignment defaultValue,
  }) {
    switch ((raw ?? '').trim()) {
      case 'start':
        return CrossAxisAlignment.start;
      case 'center':
        return CrossAxisAlignment.center;
      case 'end':
        return CrossAxisAlignment.end;
      case 'stretch':
        return CrossAxisAlignment.stretch;
      default:
        return defaultValue;
    }
  }

  MainAxisAlignment _parseMainAxisAlignment(String? raw) {
    switch ((raw ?? '').trim()) {
      case 'center':
        return MainAxisAlignment.center;
      case 'end':
        return MainAxisAlignment.end;
      case 'between':
      case 'space_between':
        return MainAxisAlignment.spaceBetween;
      case 'around':
      case 'space_around':
        return MainAxisAlignment.spaceAround;
      case 'evenly':
      case 'space_evenly':
        return MainAxisAlignment.spaceEvenly;
      case 'start':
      default:
        return MainAxisAlignment.start;
    }
  }
}
