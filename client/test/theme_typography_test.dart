import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:open_im_client/theme/app_theme.dart';

void main() {
  group('AppTheme typography & font rendering', () {
    test(
      'Windows theme uses Microsoft YaHei primary font before Microsoft YaHei UI and zero letterSpacing',
      () {
        final theme = AppTheme.light(platform: TargetPlatform.windows);
        final bodyMedium = theme.textTheme.bodyMedium!;
        final titleMedium = theme.textTheme.titleMedium!;
        final labelLarge = theme.textTheme.labelLarge!;

        expect(bodyMedium.fontFamily, 'Microsoft YaHei');
        expect(titleMedium.fontFamily, 'Microsoft YaHei');
        expect(labelLarge.fontFamily, 'Microsoft YaHei');
        expect(
          theme.primaryTextTheme.bodyMedium?.fontFamily,
          'Microsoft YaHei',
        );

        final fallbacks = bodyMedium.fontFamilyFallback ?? const <String>[];
        expect(
          fallbacks,
          const <String>[
            'Segoe UI',
            'Microsoft YaHei UI',
            'Noto Sans CJK SC',
            'sans-serif',
          ],
        );

        // Effective resolution chain places Microsoft YaHei strictly before Microsoft YaHei UI.
        final effectiveChain = <String>[
          if (bodyMedium.fontFamily != null) bodyMedium.fontFamily!,
          ...fallbacks,
        ];
        expect(
          effectiveChain.indexOf('Microsoft YaHei'),
          lessThan(effectiveChain.indexOf('Microsoft YaHei UI')),
        );

        // Global fallback list also keeps Microsoft YaHei ahead of Microsoft YaHei UI.
        expect(
          AppTypography.systemCjkFallbacks.indexOf('Microsoft YaHei'),
          lessThan(
            AppTypography.systemCjkFallbacks.indexOf('Microsoft YaHei UI'),
          ),
        );

        // Material 3 English letterSpacing is normalized to 0 for clean CJK spacing.
        expect(bodyMedium.letterSpacing, 0);
        expect(titleMedium.letterSpacing, 0);
        expect(labelLarge.letterSpacing, 0);
      },
    );

    test('macOS theme uses PingFang SC primary font with Apple fallbacks', () {
      final theme = AppTheme.light(platform: TargetPlatform.macOS);
      final bodyMedium = theme.textTheme.bodyMedium!;

      expect(bodyMedium.fontFamily, 'PingFang SC');
      expect(
        bodyMedium.fontFamilyFallback,
        const <String>['SF Pro Text', 'Hiragino Sans GB', 'sans-serif'],
      );
      expect(bodyMedium.letterSpacing, 0);
    });

    test('Linux/Android/Web keep null primary font with clean CJK fallback order', () {
      final linuxTheme = AppTheme.light(platform: TargetPlatform.linux);
      expect(
        AppTypography.primaryFontFamily(platform: TargetPlatform.linux),
        isNull,
      );
      expect(
        AppTypography.primaryFontFamily(platform: TargetPlatform.android),
        isNull,
      );
      expect(
        linuxTheme.textTheme.bodyMedium?.fontFamilyFallback,
        AppTypography.systemCjkFallbacks,
      );
      expect(linuxTheme.textTheme.bodyMedium?.letterSpacing, 0);
      expect(
        AppTypography.primaryFontFamily(
          platform: TargetPlatform.windows,
          isWeb: true,
        ),
        isNull,
      );
      expect(
        AppTypography.fallbackFontFamilies(
          platform: TargetPlatform.windows,
          isWeb: true,
        ),
        AppTypography.systemCjkFallbacks,
      );
    });
  });
}
