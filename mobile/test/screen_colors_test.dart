import 'dart:io';

import 'package:bcrypt/bcrypt.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/core/auth/auth_provider.dart';
import 'package:securepatrol/features/incident/defect_screen.dart';
import 'package:securepatrol/features/incident/incident_screen.dart';
import 'package:securepatrol/features/incident/visitors_screen.dart';
import 'package:securepatrol/features/setup/pending_screen.dart';
import 'package:securepatrol/features/setup/setup_screen.dart';
import 'package:securepatrol/shared/models/models.dart';
import 'package:securepatrol/theme/app_icons.dart';

import 'support/harness.dart';
import 'theme_test.dart' show contrast;

/// TAQ-63: the setup and report screens follow the system theme.
void main() {
  test('setup, report and dialog code uses theme tokens, not fixed colours', () {
    // AppColors and BukuColors.light never change with the theme; a literal or
    // Material colour cannot either. For an always-dark panel use
    // BukuColors.dark.
    final fixed = RegExp(r'AppColors|BukuColors\.light|Color\(0x|Color\.from|\bColors\.(?!transparent\b)');
    // Deliberate uses, matched as whole lines. A stale entry fails too.
    final allowed = <String>[
      // statusTone and IconTile map the constants other screens still pass.
      'if (legacy == AppColors.ok || legacy == c.ok) return (fg: c.ok, bg: c.okBg);',
      'if (legacy == AppColors.warn || legacy == c.warn) return (fg: c.warn, bg: c.warnBg);',
      'if (legacy == AppColors.overdue || legacy == c.overdue) return (fg: c.overdue, bg: c.overdueBg);',
      'if (legacy == AppColors.danger || legacy == AppColors.sos || legacy == c.danger) return (fg: c.danger, bg: c.dangerBg);',
      'final isStatus = color == AppColors.ok || color == AppColors.warn || color == AppColors.overdue || color == AppColors.danger || color == AppColors.sos;',
      // Over a photo, not over the theme.
      'color: has ? Colors.black : c.paper,',
      'color: Colors.black54,',
      'child: const Padding(padding: EdgeInsets.all(4), child: Icon(AppIcons.x, size: 16, color: Colors.white))),',
      // The brand panel is ink in both themes.
      'Widget build(BuildContext context) => ColoredBox(color: BukuColors.light.action, child: child);',
    ];
    final files = [
      for (final dir in ['lib/features/setup', 'lib/features/incident', 'lib/features/auth', 'lib/shared/widgets'])
        ...Directory(dir).listSync(recursive: true).whereType<File>(),
      File('lib/features/device/sign_out.dart'),
    ];
    final hits = <String>[];
    final used = <String>{};
    for (final f in files) {
      final lines = f.readAsLinesSync();
      for (var i = 0; i < lines.length; i++) {
        final line = lines[i].trim();
        if (line.startsWith('//') || !fixed.hasMatch(line)) continue;
        if (allowed.contains(line)) {
          used.add(line);
        } else {
          hits.add('${f.path}:${i + 1}: $line');
        }
      }
    }
    expect(hits, isEmpty, reason: hits.join('\n'));
    expect(allowed.where((a) => !used.contains(a)), isEmpty, reason: 'remove allowlist entries that no longer match');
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

  /// Waits for work on real I/O (sqflite, PIN hashing) until [f] shows.
  Future<void> waitFor(WidgetTester tester, Finder f) async {
    // Wall-clock limit: a loaded machine needs longer, not more pumps.
    final waited = Stopwatch()..start();
    while (f.evaluate().isEmpty && waited.elapsed < const Duration(seconds: 30)) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(f, findsWidgets);
    await settle(tester);
  }

  for (final dark in [false, true]) {
    final mode = dark ? 'dark' : 'light';

    testWidgets('supervisor dialog behind "Ganti server" is readable ($mode)', (tester) async {
      await open(tester, const DeviceLoginScreen(), dark: dark);
      // A cheap hash: the seeded cost 12 one takes seconds to reject a PIN.
      final hash = BCrypt.hashpw('4826', BCrypt.gensalt(logRounds: 4));
      h.session.roster = [RosterGuard(id: 'g-1', name: 'Budi Santoso', role: 'supervisor', pinHash: hash)];
      await tester.tap(find.text('Ganti server'));
      await waitFor(tester, find.byType(AlertDialog));
      expectReadable(tester);

      // The one supervisor is preselected. Checked directly as well: a chip
      // paints its fill through Ink, which is easy to miss.
      final chip = tester.widget<ChoiceChip>(find.byType(ChoiceChip));
      expect(chip.selected, isTrue);
      final name = tester.widget<RichText>(find.descendant(of: find.byType(ChoiceChip), matching: find.byType(RichText)));
      final theme = Theme.of(tester.element(find.byType(ChoiceChip)));
      final fill = chip.selectedColor ?? theme.chipTheme.selectedColor ?? theme.colorScheme.secondaryContainer;
      expect(contrast(name.text.style!.color!, fill), greaterThanOrEqualTo(4.5));

      await tester.enterText(find.byKey(const ValueKey('gate-pin')), '999999');
      await tester.pump();
      await tester.tap(find.text('Konfirmasi'));
      await waitFor(tester, find.textContaining('PIN salah'));
      expectReadable(tester);
    });

    testWidgets('supervisor dialog without a supervisor is readable ($mode)', (tester) async {
      await open(tester, const DeviceLoginScreen(), dark: dark);
      h.session.roster = h.session.roster.where((g) => !g.isSupervisor).toList();
      await tester.tap(find.text('Ganti server'));
      await waitFor(tester, find.byType(AlertDialog));
      expect(find.byKey(const ValueKey('gate-user')), findsOneWidget);
      expectReadable(tester);
    });

    testWidgets('sign-out confirm behind "Keluar" is readable ($mode)', (tester) async {
      h = (await tester.runAsync(Harness.create))!;
      h.seedSite();
      h.session.roster = const [];
      h.session.phase = Phase.pending;
      await setSurface(tester, tabletSize);
      await tester.pumpWidget(wrap(h, const PendingScreen(), dark: dark));
      await settle(tester);
      await tester.tap(find.text('Keluar'));
      await waitFor(tester, find.byType(AlertDialog));
      expectReadable(tester);
    });

    testWidgets('blocked-by-queued-data dialog is readable ($mode)', (tester) async {
      await open(tester, const DeviceLoginScreen(), dark: dark);
      await tester.runAsync(() => h.actions.visitorIn(name: 'Andi Wijaya'));
      await tester.tap(find.text('Ganti server'));
      await waitFor(tester, find.byType(AlertDialog));
      expect(find.byIcon(AppIcons.cloudUpload), findsOneWidget);
      expectReadable(tester);
    });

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
        // Chips paint their fill as ink on the Material, not as a box.
        Ink(decoration: final ShapeDecoration d) => d.color,
        Ink(decoration: final BoxDecoration d) => d.color,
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
