import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/core/auth/auth_provider.dart';
import 'package:securepatrol/features/incident/defect_screen.dart';
import 'package:securepatrol/features/incident/incident_screen.dart';
import 'package:securepatrol/features/incident/visitors_screen.dart';
import 'package:securepatrol/features/setup/pending_screen.dart';
import 'package:securepatrol/features/setup/setup_screen.dart';
import 'package:securepatrol/theme/app_icons.dart';

import 'support/harness.dart';
import 'theme_test.dart' show contrast;

/// TAQ-63: the setup and report screens follow the system theme.
void main() {
  test('setup and report screens use theme tokens, not fixed colours', () {
    // AppColors is light-only; a literal or Material colour cannot follow the
    // theme either. For an always-dark panel use BukuColors.dark.
    final fixed = RegExp(r'AppColors|Color\(0x|Color\.from|\bColors\.(?!transparent\b)');
    final hits = <String>[];
    for (final dir in ['lib/features/setup', 'lib/features/incident']) {
      for (final f in Directory(dir).listSync(recursive: true).whereType<File>()) {
        final lines = f.readAsLinesSync();
        for (var i = 0; i < lines.length; i++) {
          if (fixed.hasMatch(lines[i])) hits.add('${f.path}:${i + 1}: ${lines[i].trim()}');
        }
      }
    }
    expect(hits, isEmpty, reason: hits.join('\n'));
  });

  late Harness h;

  Future<void> open(WidgetTester tester, Widget screen, {required bool dark, Size size = tabletSize}) async {
    h = (await tester.runAsync(Harness.create))!;
    h.seedSite();
    await setSurface(tester, size);
    await tester.pumpWidget(wrap(h, screen, dark: dark));
    await tester.pump(const Duration(milliseconds: 300));
  }

  /// Lets taps, theme animations and dialog transitions finish. Not
  /// pumpAndSettle: the pending screen spins for ever.
  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 8; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> tap(WidgetTester tester, Finder f) async {
    await tester.ensureVisible(f);
    await tester.pump();
    await tester.tap(f);
    await settle(tester);
  }

  for (final dark in [false, true]) {
    final mode = dark ? 'dark' : 'light';

    for (final (shape, size) in [('tablet', tabletSize), ('phone', phoneSize)]) {
      testWidgets('server setup is readable ($mode, $shape)', (tester) async {
        await open(tester, const ServerSetupScreen(), dark: dark, size: size);
        await tap(tester, find.byIcon(AppIcons.chevronDown));
        expectReadable(tester);
      });
    }

    testWidgets('device sign-in and its error box are readable ($mode)', (tester) async {
      await open(tester, const DeviceLoginScreen(), dark: dark);
      for (var i = 0; i < 3; i++) {
        await tester.enterText(find.byType(TextField).at(i), 'x');
      }
      await tester.tap(find.byType(FilledButton));
      for (var i = 0; i < 20 && find.byIcon(AppIcons.circleAlert).evaluate().isEmpty; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(find.byIcon(AppIcons.circleAlert), findsOneWidget, reason: 'sign-in against no server shows the error box');
      await settle(tester);
      expectReadable(tester);
    });

    for (final phase in [Phase.pending, Phase.revoked]) {
      testWidgets('${phase.name} screen is readable ($mode)', (tester) async {
        h = (await tester.runAsync(Harness.create))!;
        h.seedSite();
        h.session.phase = phase;
        await setSurface(tester, tabletSize);
        await tester.pumpWidget(wrap(h, const PendingScreen(), dark: dark));
        await settle(tester);
        expectReadable(tester);
      });
    }

    testWidgets('incident form is readable at every severity ($mode)', (tester) async {
      await open(tester, const IncidentScreen(), dark: dark);
      expectReadable(tester);
      await tap(tester, find.text('Penyusupan'));
      for (final severity in ['Rendah', 'Sedang', 'Tinggi', 'Kritis']) {
        await tap(tester, find.text(severity));
        expectReadable(tester);
      }
      await tap(tester, find.byIcon(AppIcons.x));
      expect(find.byType(AlertDialog), findsOneWidget);
      expectReadable(tester);
    });

    testWidgets('defect form is readable ($mode)', (tester) async {
      await open(tester, const DefectScreen(), dark: dark);
      expectReadable(tester);
      await tap(tester, find.text('Lampu'));
      expectReadable(tester);
    });

    testWidgets('visitor form is readable ($mode)', (tester) async {
      await open(tester, const VisitorInScreen(), dark: dark);
      expectReadable(tester);
      await tester.enterText(find.byType(TextField).first, 'Andi Wijaya');
      await settle(tester);
      expectReadable(tester);
    });

    testWidgets('visitor log is readable, empty and filled ($mode)', (tester) async {
      await open(tester, const VisitorsScreen(), dark: dark);
      expectReadable(tester);
      await tester.runAsync(() async {
        await h.actions.visitorIn(name: 'Andi Wijaya', plate: 'B 1 A', host: 'Ibu Sari', purpose: 'Antar barang');
        await h.actions.visitorIn(name: 'Siti Aminah');
        await h.actions.visitorOut(h.actions.visitors.firstWhere((v) => v.name == 'Siti Aminah'));
      });
      await settle(tester);
      expect(find.text('Siti Aminah'), findsOneWidget);
      expectReadable(tester);
      await tap(tester, find.text('Catat keluar'));
      expect(find.byType(AlertDialog), findsOneWidget);
      expectReadable(tester);
    });
  }
}

/// Every painted text needs 4.5:1 against what is behind it, every icon 3:1
/// (WCAG non-text). Disabled buttons are exempt, as in WCAG.
void expectReadable(WidgetTester tester) {
  final bad = <String>{};
  var checked = 0;
  for (final element in find.byType(RichText).evaluate()) {
    var hidden = false;
    final layers = <Color>[];
    element.visitAncestorElements((a) {
      final w = a.widget;
      if ((w is ButtonStyleButton && !w.enabled) || (w is Opacity && w.opacity == 0) || (w is AnimatedOpacity && w.opacity == 0)) {
        hidden = true;
        return false;
      }
      if (w is FadeTransition && w.opacity.value == 0) {
        hidden = true;
        return false;
      }
      final color = switch (w) {
        ColoredBox() => w.color,
        PhysicalModel() => w.color,
        PhysicalShape() => w.color,
        DecoratedBox(decoration: final BoxDecoration d) => d.color,
        DecoratedBox(decoration: final ShapeDecoration d) => d.color,
        _ => null,
      };
      if (color != null && color.a > 0 && (layers.isEmpty || layers.last.a < 1)) layers.add(color);
      return true;
    });
    if (hidden) continue;
    final bg = layers.reversed.fold<Color>(const Color(0xFFFF00FF), (below, top) => Color.alphaBlend(top, below));

    void walk(InlineSpan span, TextStyle inherited) {
      if (span is! TextSpan) return;
      final style = inherited.merge(span.style);
      final text = span.text?.trim() ?? '';
      if (text.isNotEmpty) {
        checked++;
        final isIcon = text.runes.length == 1 && text.runes.first >= 0xE000 && text.runes.first <= 0xF8FF;
        final ratio = contrast(Color.alphaBlend(style.color!, bg), bg);
        if (ratio < (isIcon ? 3.0 : 4.5)) {
          final what = isIcon ? 'icon U+${text.runes.first.toRadixString(16)}' : '"$text"';
          bad.add('$what ${ratio.toStringAsFixed(2)}:1 (${_hex(style.color!)} on ${_hex(bg)})');
        }
      }
      for (final child in span.children ?? const <InlineSpan>[]) {
        walk(child, style);
      }
    }

    walk((element.widget as RichText).text, const TextStyle());
  }
  expect(checked, greaterThan(3), reason: 'the screen rendered');
  expect(bad, isEmpty, reason: bad.join('\n'));
}

String _hex(Color c) => '#${c.toARGB32().toRadixString(16).padLeft(8, '0')}';
