import 'package:flutter/foundation.dart' show defaultTargetPlatform, kIsWeb;
import 'package:flutter/material.dart';

/// Modern Pure Light design tokens locked to `docs/PRODUCT_AND_UI_SPEC.md`
/// and `prototypes/open-im-prototype.html`.
abstract final class AppColors {
  static const Color bgApp = Color(0xFFFFFFFF);
  static const Color bgRail = Color(0xFFF5F6F8);
  static const Color bgSidebar = Color(0xFFFAFAFB);
  static const Color bgChatCanvas = Color(0xFFF4F6F9);
  static const Color borderHairline = Color(0xFFECEEF2);

  static const Color textPrimary = Color(0xFF111827);
  static const Color textSecondary = Color(0xFF6B7280);
  static const Color textMuted = Color(0xFF9CA3AF);

  static const Color bubbleSelf = Color(0xFF2563EB);
  static const Color bubbleSelfHover = Color(0xFF1D4ED8);
  static const Color bubbleOther = Color(0xFFFFFFFF);

  static const Color agentAccent = Color(0xFF0D9488);
  static const Color agentTint = Color(0xFFF0FDFA);
  static const Color agentBorder = Color(0xFFCCFBF1);

  static const Color gateAccent = Color(0xFFD97706);
  static const Color gateTint = Color(0xFFFFFBEB);
  static const Color gateBorder = Color(0xFFFDE68A);

  static const Color dangerAccent = Color(0xFFDC2626);
  static const Color dangerTint = Color(0xFFFEF2F2);
  static const Color dangerBorder = Color(0xFFFECACA);

  static const Color activeTint = Color(0xFFEBF2FE);
  static const Color pillActiveBg = Color(0xFFEFF6FF);
  static const Color pillActiveBorder = Color(0xFFBFDBFE);

  static const Color onlineGreen = Color(0xFF10B981);
  static const Color surfaceInput = Color(0xFFF3F4F6);
  static const Color surfaceSubtle = Color(0xFFF9FAFB);

  static const Color violet = Color(0xFF7C3AED);
  static const Color slate = Color(0xFF334155);
}

abstract final class AppRadii {
  static const double bubble = 18.0;
  static const double bubbleTail = 6.0;
  static const double card = 14.0;
  static const double pill = 999.0;
  static const double panel = 16.0;
}

abstract final class AppBreakpoints {
  /// Screens with width >= 900px use Desktop rail + sidebar + canvas layout.
  static const double desktop = 900.0;

  /// Header app pills fold into a single `应用 N` pill below 1020px.
  static const double compactHeaderPills = 1020.0;
}

abstract final class AppTypography {
  /// Windows fallback stack after primary `Microsoft YaHei`.
  static const List<String> windowsFallbacks = <String>[
    'Segoe UI',
    'Microsoft YaHei UI',
    'Noto Sans CJK SC',
    'sans-serif',
  ];

  /// Apple (macOS/iOS) fallback stack after primary `PingFang SC`.
  static const List<String> appleFallbacks = <String>[
    'SF Pro Text',
    'Hiragino Sans GB',
    'sans-serif',
  ];

  /// Native system CJK sans-serif stack with zero external network font loads.
  /// Keeps `Microsoft YaHei` ahead of `Microsoft YaHei UI` for balanced CJK metrics.
  static const List<String> systemCjkFallbacks = <String>[
    'PingFang SC',
    'SF Pro Text',
    'Microsoft YaHei',
    'Microsoft YaHei UI',
    'Noto Sans CJK SC',
    'Segoe UI',
    'sans-serif',
  ];

  static String? primaryFontFamily({
    TargetPlatform? platform,
    bool isWeb = kIsWeb,
  }) {
    if (isWeb) return null;
    final effectivePlatform = platform ?? defaultTargetPlatform;
    switch (effectivePlatform) {
      case TargetPlatform.windows:
        return 'Microsoft YaHei';
      case TargetPlatform.macOS:
      case TargetPlatform.iOS:
        return 'PingFang SC';
      case TargetPlatform.android:
      case TargetPlatform.linux:
      case TargetPlatform.fuchsia:
        return null;
    }
  }

  static List<String> fallbackFontFamilies({
    TargetPlatform? platform,
    bool isWeb = kIsWeb,
  }) {
    if (isWeb) return systemCjkFallbacks;
    final effectivePlatform = platform ?? defaultTargetPlatform;
    switch (effectivePlatform) {
      case TargetPlatform.windows:
        return windowsFallbacks;
      case TargetPlatform.macOS:
      case TargetPlatform.iOS:
        return appleFallbacks;
      case TargetPlatform.android:
      case TargetPlatform.linux:
      case TargetPlatform.fuchsia:
        return systemCjkFallbacks;
    }
  }

  static const TextStyle tabularTime = TextStyle(
    fontSize: 11,
    fontWeight: FontWeight.w500,
    color: AppColors.textMuted,
    letterSpacing: 0,
    fontFeatures: <FontFeature>[FontFeature.tabularFigures()],
    fontFamilyFallback: systemCjkFallbacks,
  );
}

class AppTheme {
  static const Color _borderSoft = Color(0xFFD1D5DB);
  static const Color _surfaceSubtle = Color(0xFFF9FAFB);
  static const Color _textSecondary = Color(0xFF6B7280);
  static const Color _textMuted = Color(0xFF9CA3AF);

  static TextStyle? _normalizeTextStyle(TextStyle? style) {
    return style?.copyWith(letterSpacing: 0);
  }

  static ThemeData light({TargetPlatform? platform}) {
    final effectivePlatform = platform ?? defaultTargetPlatform;
    final primaryFont = AppTypography.primaryFontFamily(
      platform: effectivePlatform,
    );
    final fallbacks = AppTypography.fallbackFontFamilies(
      platform: effectivePlatform,
    );

    final rawTextTheme = ThemeData(
      useMaterial3: true,
      brightness: Brightness.light,
      platform: effectivePlatform,
      fontFamily: primaryFont,
      fontFamilyFallback: fallbacks,
    ).textTheme.apply(
      bodyColor: AppColors.textPrimary,
      displayColor: AppColors.textPrimary,
      fontFamily: primaryFont,
      fontFamilyFallback: fallbacks,
    );

    final baseTextTheme = TextTheme(
      displayLarge: _normalizeTextStyle(rawTextTheme.displayLarge),
      displayMedium: _normalizeTextStyle(rawTextTheme.displayMedium),
      displaySmall: _normalizeTextStyle(rawTextTheme.displaySmall),
      headlineLarge: _normalizeTextStyle(rawTextTheme.headlineLarge),
      headlineMedium: _normalizeTextStyle(rawTextTheme.headlineMedium),
      headlineSmall: _normalizeTextStyle(rawTextTheme.headlineSmall),
      titleLarge: _normalizeTextStyle(rawTextTheme.titleLarge),
      titleMedium: _normalizeTextStyle(rawTextTheme.titleMedium),
      titleSmall: _normalizeTextStyle(rawTextTheme.titleSmall),
      bodyLarge: _normalizeTextStyle(rawTextTheme.bodyLarge),
      bodyMedium: _normalizeTextStyle(rawTextTheme.bodyMedium),
      bodySmall: _normalizeTextStyle(rawTextTheme.bodySmall),
      labelLarge: _normalizeTextStyle(rawTextTheme.labelLarge),
      labelMedium: _normalizeTextStyle(rawTextTheme.labelMedium),
      labelSmall: _normalizeTextStyle(rawTextTheme.labelSmall),
    );

    final softBorder = OutlineInputBorder(
      borderRadius: BorderRadius.circular(10),
      borderSide: const BorderSide(color: _borderSoft, width: 1),
    );
    final focusBorder = OutlineInputBorder(
      borderRadius: BorderRadius.circular(10),
      borderSide: const BorderSide(color: AppColors.bubbleSelf, width: 1.5),
    );
    final errorBorder = OutlineInputBorder(
      borderRadius: BorderRadius.circular(10),
      borderSide: const BorderSide(color: AppColors.dangerAccent, width: 1.2),
    );

    return ThemeData(
      useMaterial3: true,
      brightness: Brightness.light,
      platform: effectivePlatform,
      fontFamily: primaryFont,
      fontFamilyFallback: fallbacks,
      scaffoldBackgroundColor: AppColors.bgChatCanvas,
      colorScheme: const ColorScheme.light(
        primary: AppColors.bubbleSelf,
        secondary: AppColors.agentAccent,
        surface: AppColors.bgApp,
        surfaceContainerLowest: AppColors.bgApp,
        surfaceContainerLow: _surfaceSubtle,
        surfaceContainer: Color(0xFFF3F4F6),
        surfaceContainerHigh: Color(0xFFF3F4F6),
        surfaceContainerHighest: AppColors.bgApp,
        error: AppColors.dangerAccent,
        outline: _borderSoft,
        outlineVariant: AppColors.borderHairline,
        onPrimary: Colors.white,
        onSurface: AppColors.textPrimary,
        onSurfaceVariant: _textSecondary,
      ),
      textTheme: baseTextTheme,
      dividerTheme: const DividerThemeData(
        color: AppColors.borderHairline,
        thickness: 1,
        space: 1,
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: AppColors.bgApp,
        surfaceTintColor: Colors.transparent,
        elevation: 16,
        shadowColor: const Color(0x260F172A),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(16),
          side: const BorderSide(color: AppColors.borderHairline, width: 1),
        ),
        insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 20),
        titleTextStyle: const TextStyle(
          fontSize: 15,
          fontWeight: FontWeight.w700,
          color: AppColors.textPrimary,
          height: 1.35,
        ),
        contentTextStyle: const TextStyle(
          fontSize: 12.5,
          color: _textSecondary,
          height: 1.5,
        ),
      ),
      bottomSheetTheme: const BottomSheetThemeData(
        backgroundColor: AppColors.bgApp,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.vertical(top: Radius.circular(18)),
        ),
      ),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: AppColors.bgApp,
        isDense: true,
        contentPadding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
        hintStyle: const TextStyle(fontSize: 13, color: _textMuted),
        labelStyle: const TextStyle(
          fontSize: 12.5,
          fontWeight: FontWeight.w500,
          color: _textSecondary,
        ),
        floatingLabelBehavior: FloatingLabelBehavior.auto,
        border: softBorder,
        enabledBorder: softBorder,
        focusedBorder: focusBorder,
        errorBorder: errorBorder,
        focusedErrorBorder: errorBorder,
        disabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(10),
          borderSide: const BorderSide(color: AppColors.borderHairline, width: 1),
        ),
      ),
      elevatedButtonTheme: ElevatedButtonThemeData(
        style: ElevatedButton.styleFrom(
          backgroundColor: AppColors.bubbleSelf,
          foregroundColor: Colors.white,
          elevation: 0,
          shadowColor: Colors.transparent,
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
          minimumSize: const Size(0, 34),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
          textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          backgroundColor: AppColors.bubbleSelf,
          foregroundColor: Colors.white,
          elevation: 0,
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
          minimumSize: const Size(0, 34),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
          textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          backgroundColor: _surfaceSubtle,
          foregroundColor: AppColors.textPrimary,
          side: const BorderSide(color: AppColors.borderHairline, width: 1),
          elevation: 0,
          padding: const EdgeInsets.symmetric(horizontal: 13, vertical: 9),
          minimumSize: const Size(0, 34),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
          textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: _textSecondary,
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          minimumSize: const Size(0, 34),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
          textStyle: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w500),
        ),
      ),
      chipTheme: ChipThemeData(
        backgroundColor: _surfaceSubtle,
        selectedColor: const Color(0xFFEFF6FF),
        checkmarkColor: AppColors.bubbleSelf,
        side: const BorderSide(color: AppColors.borderHairline, width: 1),
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(9)),
        labelStyle: const TextStyle(fontSize: 12, color: AppColors.textPrimary),
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
      ),
      popupMenuTheme: PopupMenuThemeData(
        color: AppColors.bgApp,
        surfaceTintColor: Colors.transparent,
        elevation: 8,
        shadowColor: const Color(0x1F0F172A),
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(12),
          side: const BorderSide(color: AppColors.borderHairline, width: 1),
        ),
        textStyle: const TextStyle(
          fontSize: 12.5,
          fontWeight: FontWeight.w500,
          color: AppColors.textPrimary,
        ),
      ),
      checkboxTheme: CheckboxThemeData(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(5)),
        side: const BorderSide(color: _borderSoft, width: 1.4),
        fillColor: WidgetStateProperty.resolveWith(
          (states) => states.contains(WidgetState.selected)
              ? AppColors.bubbleSelf
              : Colors.transparent,
        ),
        checkColor: WidgetStateProperty.all(Colors.white),
      ),
      tooltipTheme: TooltipThemeData(
        waitDuration: const Duration(milliseconds: 450),
        padding: const EdgeInsets.symmetric(horizontal: 9, vertical: 5),
        decoration: BoxDecoration(
          color: const Color(0xE6111827),
          borderRadius: BorderRadius.circular(8),
        ),
        textStyle: const TextStyle(
          fontSize: 11.5,
          fontWeight: FontWeight.w500,
          color: Colors.white,
        ),
      ),
      dividerColor: AppColors.borderHairline,
      scrollbarTheme: ScrollbarThemeData(
        thickness: WidgetStateProperty.all(6),
        radius: const Radius.circular(99),
        thumbColor: WidgetStateProperty.resolveWith((states) {
          if (states.contains(WidgetState.hovered) ||
              states.contains(WidgetState.dragged)) {
            return const Color(0x470F172A);
          }
          return const Color(0x260F172A);
        }),
        trackColor: WidgetStateProperty.all(Colors.transparent),
      ),
    );
  }
}

/// Maps prototype avatar class names (`blue`, `violet`, `teal`, `amber`, `slate`)
/// to deterministic avatar colors.
Color avatarColorForClass(String avatarClass) {
  switch (avatarClass) {
    case 'teal':
      return AppColors.agentAccent;
    case 'violet':
      return AppColors.violet;
    case 'amber':
      return AppColors.gateAccent;
    case 'slate':
      return AppColors.slate;
    case 'blue':
    default:
      return AppColors.bubbleSelf;
  }
}
