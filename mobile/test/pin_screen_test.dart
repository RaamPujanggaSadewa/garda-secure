import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/features/auth/pin_screen.dart';
import 'package:securepatrol/shared/models/models.dart';
import 'package:securepatrol/shared/widgets/sos_button.dart';
import 'package:securepatrol/theme/app_icons.dart';
import 'package:securepatrol/theme/app_theme.dart';

import 'support/harness.dart';
import 'theme_test.dart' show contrast;

/// TAQ-53 review: the lock screen was moved from a navy backdrop to paper, but
/// some message colours stayed pastel (1.3 to 2:1 on paper). Every text the
/// guard must read here has to reach 4.5:1 in both themes.
void main() {
  late Harness h;

  Future<void> open(WidgetTester tester, {required bool dark, Widget? child}) async {
    await tester.runAsync(() async {
      h = await Harness.create();
      h.seedSite(unlocked: false);
    });
    await setSurface(tester, tabletSize);
    await tester.pumpWidget(wrap(h, child ?? const PinScreen(), dark: dark));
    await tester.pump();
  }

  Color colorOf(WidgetTester tester, Finder f) => tester.widget<Text>(f.first).style!.color!;
  double sizeOf(WidgetTester tester, Finder f) => tester.widget<Text>(f.first).style!.fontSize ?? 16;

  for (final dark in [false, true]) {
    final mode = dark ? 'dark' : 'light';
    // A bare PinPanel follows the app theme (Buku Jaga); the PinScreen is
    // a Night Desk screen, always Graphite dark (D-122).
    final c = dark ? BukuColors.dark : BukuColors.light;
    const g = BukuColors.graphiteDark;

    testWidgets('supervisor label: readable, at least 16, with an icon ($mode)', (tester) async {
      await open(tester, dark: dark);
      final label = find.text('Supervisor');
      expect(label, findsWidgets);
      expect(contrast(colorOf(tester, label), g.surface), greaterThanOrEqualTo(4.5));
      expect(sizeOf(tester, label), greaterThanOrEqualTo(16));
      expect(find.byIcon(AppIcons.shieldCheck), findsWidgets, reason: 'a supervisor looks different without relying on colour');
    });

    testWidgets('no PIN set message is readable ($mode)', (tester) async {
      await open(tester, dark: dark, child: const Scaffold(body: PinPanel(guard: RosterGuard(id: 'g-9', name: 'Tanpa Pin'), onCancel: _noop)));
      final msg = find.textContaining('PIN');
      expect(msg, findsWidgets);
      final noPin = find.byWidgetPredicate((w) => w is Text && (w.data ?? '').toLowerCase().contains('belum'));
      expect(contrast(colorOf(tester, noPin), c.paper), greaterThanOrEqualTo(4.5));
      // TAQ-66: a deactivated guard on shift is listed without a PIN and still needs this.
      expect(find.byType(SosButton), findsOneWidget);
    });

    testWidgets('stale roster and error messages are readable ($mode)', (tester) async {
      await open(tester, dark: dark);
      await tester.runAsync(() async => h.session.referenceSyncedAt = DateTime.now().subtract(const Duration(days: 30)));
      await tester
          .pumpWidget(wrap(h, const Scaffold(body: PinPanel(guard: RosterGuard(id: 'g-2', name: 'Agus Pratama', pinHash: 'x'), onCancel: _noop)), dark: dark));
      await tester.pump();
      expect(h.session.rosterStale, isTrue);
      final msg = find.byWidgetPredicate((w) => w is Text && w.style?.color != null && w.style!.fontWeight == FontWeight.w500 && (w.data ?? '').isNotEmpty);
      expect(msg, findsWidgets);
      expect(contrast(colorOf(tester, msg), c.paper), greaterThanOrEqualTo(4.5));
      expect(sizeOf(tester, msg), greaterThanOrEqualTo(16));
    });

    testWidgets('SOS strip text is sosFg on sos ($mode)', (tester) async {
      await open(tester, dark: dark);
      await tester.runAsync(() async => h.session.sosAlerts = [SosAlert(id: 'a', guardId: 'g-1', guardName: 'Budi', firedAt: DateTime.now())]);
      // sosAlerts is a plain field here (the app notifies after a fetch):
      // mount the screen afresh so it reads the new list.
      await tester.pumpWidget(const SizedBox());
      await tester.pumpWidget(wrap(h, const PinScreen(), dark: dark));
      await tester.pump();
      final hint = find.descendant(of: find.byType(PinScreen), matching: find.text('Pilih nama Anda lalu masukkan PIN.'));
      final strip = find.textContaining('·');
      expect(strip, findsWidgets);
      for (final f in [strip, if (hint.evaluate().isNotEmpty) hint]) {
        expect(colorOf(tester, f), g.sosFg);
        expect(contrast(colorOf(tester, f), g.sos), greaterThanOrEqualTo(4.5));
      }
    });

    testWidgets('wide PIN panel is a surface, not the border colour ($mode)', (tester) async {
      await open(tester, dark: dark);
      await tester.tap(find.text('Agus Pratama'));
      await tester.pump();
      final box = find.descendant(of: find.byWidgetPredicate((w) => w is SizedBox && w.width == 380), matching: find.byType(Container)).first;
      expect((tester.widget<Container>(box).decoration! as BoxDecoration).color, g.surface);
    });
  }
}

void _noop() {}
