import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/theme/app_theme.dart';

/// WCAG relative luminance contrast ratio.
double contrast(Color a, Color b) {
  double lum(Color c) {
    double ch(double v) => v <= 0.03928 ? v / 12.92 : math.pow((v + 0.055) / 1.055, 2.4).toDouble();
    return 0.2126 * ch(c.r) + 0.7152 * ch(c.g) + 0.0722 * ch(c.b);
  }

  final l1 = lum(a), l2 = lum(b);
  return (math.max(l1, l2) + 0.05) / (math.min(l1, l2) + 0.05);
}

void main() {
  final themes = {'light': AppTheme.light(), 'dark': AppTheme.dark()};

  test('palette matches the Buku Jaga tokens (TAQ-42)', () {
    expect(BukuColors.light.paper, const Color(0xFFF5F2EA));
    expect(BukuColors.light.surface, const Color(0xFFFFFDF8));
    expect(BukuColors.light.text, const Color(0xFF15181E));
    expect(BukuColors.light.action, const Color(0xFF1B2A4A));
    expect(BukuColors.light.sos, const Color(0xFFC01B2C));
    expect(BukuColors.dark.paper, const Color(0xFF0E1116));
    expect(BukuColors.dark.surface, const Color(0xFF161A21));
    expect(BukuColors.dark.text, const Color(0xFFECE9E1));
    expect(BukuColors.dark.action, const Color(0xFFECE9E1));
    expect(BukuColors.dark.actionFg, const Color(0xFF0E1116));
    expect(BukuColors.dark.sos, const Color(0xFFD6293B));
  });

  for (final e in themes.entries) {
    final name = e.key;
    final t = e.value;
    final c = t.extension<BukuColors>()!;

    group('$name theme', () {
      test('is wired to ThemeData, not generated from a seed', () {
        expect(t.brightness, name == 'dark' ? Brightness.dark : Brightness.light);
        expect(t.scaffoldBackgroundColor, c.paper);
        expect(t.colorScheme.surface, c.surface);
        expect(t.colorScheme.primary, c.action);
        expect(t.colorScheme.onPrimary, c.actionFg);
        expect(t.colorScheme.error, c.danger);
        expect(t.colorScheme.outline, c.border);
      });

      test('uses IBM Plex Sans, with a Plex Mono helper', () {
        expect(t.textTheme.bodyMedium!.fontFamily, 'IBM Plex Sans');
        expect(t.appBarTheme.titleTextStyle!.fontFamily, 'IBM Plex Sans');
        expect(BukuText.mono(c).fontFamily, 'IBM Plex Mono');
        expect(BukuText.mono(c).fontFeatures, contains(const FontFeature.tabularFigures()));
      });

      test('body text is at least 16 and captions at least 14', () {
        expect(t.textTheme.bodyLarge!.fontSize, greaterThanOrEqualTo(16));
        expect(t.textTheme.bodyMedium!.fontSize, greaterThanOrEqualTo(16));
        expect(t.textTheme.bodySmall!.fontSize, greaterThanOrEqualTo(14));
        expect(t.textTheme.labelLarge!.fontSize, greaterThanOrEqualTo(16));
      });

      test('touch targets are at least 56 dp', () {
        expect(t.filledButtonTheme.style!.minimumSize!.resolve({})!.height, greaterThanOrEqualTo(56));
        expect(t.outlinedButtonTheme.style!.minimumSize!.resolve({})!.height, greaterThanOrEqualTo(56));
        expect(t.textButtonTheme.style!.minimumSize!.resolve({})!.height, greaterThanOrEqualTo(56));
        expect(t.iconButtonTheme.style!.minimumSize!.resolve({})!.height, greaterThanOrEqualTo(56));
        expect(t.materialTapTargetSize, MaterialTapTargetSize.padded);
        expect(t.listTileTheme.minVerticalPadding, isNotNull);
      });

      test('shape: 6 dp inputs and buttons, 10 dp flat cards with a border', () {
        final card = t.cardTheme.shape as RoundedRectangleBorder;
        expect(card.borderRadius, BorderRadius.circular(10));
        expect(card.side.color, c.border);
        expect(t.cardTheme.elevation, 0);
        final input = t.inputDecorationTheme.border as OutlineInputBorder;
        expect(input.borderRadius, BorderRadius.circular(6));
        final btn = t.filledButtonTheme.style!.shape!.resolve({}) as RoundedRectangleBorder;
        expect(btn.borderRadius, BorderRadius.circular(6));
        expect(t.appBarTheme.elevation, 0);
      });

      test('filled buttons are ink (paper in dark) with the action foreground', () {
        final s = t.filledButtonTheme.style!;
        expect(s.backgroundColor!.resolve({}), c.action);
        expect(s.foregroundColor!.resolve({}), c.actionFg);
      });

      test('focus is a 2 px ink ring', () {
        final f = t.inputDecorationTheme.focusedBorder as OutlineInputBorder;
        expect(f.borderSide.width, 2);
        expect(f.borderSide.color, c.focus);
      });

      test('text, status and SOS pairs reach 4.5:1', () {
        final pairs = <String, List<Color>>{
          'text/paper': [c.text, c.paper],
          'text/surface': [c.text, c.surface],
          'muted/paper': [c.muted, c.paper],
          'muted/surface': [c.muted, c.surface],
          'action': [c.actionFg, c.action],
          'ok': [c.ok, c.okBg],
          'warn': [c.warn, c.warnBg],
          'overdue': [c.overdue, c.overdueBg],
          'danger': [c.danger, c.dangerBg],
          'sos': [c.sosFg, c.sos],
          'ok/surface': [c.ok, c.surface],
          'danger/surface': [c.danger, c.surface],
        };
        pairs.forEach((k, v) => expect(contrast(v[0], v[1]), greaterThanOrEqualTo(4.5), reason: '$name $k'));
        expect(contrast(c.borderStrong, c.surface), greaterThanOrEqualTo(3.0), reason: '$name strong border');
      });
    });
  }

  test('pubspec bundles IBM Plex and no longer Inter', () {
    final p = File('pubspec.yaml').readAsStringSync();
    expect(p, contains('family: IBM Plex Sans'));
    expect(p, contains('family: IBM Plex Mono'));
    expect(p, isNot(contains('Inter')));
    expect(Directory('assets/fonts').listSync().map((f) => f.path), isNot(contains(contains('Inter-'))));
  });
}
