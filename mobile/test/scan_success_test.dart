import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/features/home/home_screen.dart';
import 'package:securepatrol/features/patrol/scan_success.dart';
import 'package:securepatrol/shared/models/models.dart';

import 'support/harness.dart';

const _cp = Checkpoint(id: 'c1', name: 'Gerbang Utama');
final _at = DateTime(2026, 12, 2, 9, 5, 7);

Widget _panel(Harness h, {bool reduce = false, bool dark = false, bool manual = false}) => wrap(
      h,
      Builder(
        builder: (c) => MediaQuery(
          data: MediaQuery.of(c).copyWith(disableAnimations: reduce),
          child: Scaffold(body: ScanSuccessPanel(checkpoint: _cp, at: _at, lat: -6.2, lng: 106.81666, ref: scanRef('SP1:abc', _at), manual: manual)),
        ),
      ),
      dark: dark,
    );

double _progress(WidgetTester t) => (t.widget<CustomPaint>(find.descendant(of: find.byType(ScanSuccessPanel), matching: find.byType(CustomPaint)).first).painter! as CheckPainter).progress;

void main() {
  late Harness h;
  setUp(() async => h = await Harness.create());
  tearDown(() => h.dispose());

  test('scanRef is 8 hex chars, stable, and differs per scan', () {
    final a = scanRef('SP1:abc', _at);
    expect(a, matches(RegExp(r'^[0-9a-f]{8}$')));
    expect(scanRef('SP1:abc', _at), a);
    expect(scanRef('SP1:abc', _at.add(const Duration(seconds: 1))), isNot(a));
    expect(scanRef('SP1:xyz', _at), isNot(a));
  });

  for (final dark in [false, true]) {
    testWidgets('shows name, time, GPS and short ref in mono (${dark ? 'dark' : 'light'})', (tester) async {
      await tester.pumpWidget(_panel(h, dark: dark));
      await tester.pump(ScanSuccessPanel.drawTime);
      expect(find.text('Gerbang Utama'), findsOneWidget);
      final line = tester.widget<Text>(find.textContaining('09:05:07'));
      expect(line.data, contains('-6.20000, 106.81666'));
      expect(line.data, contains('Kode lokal ${scanRef('SP1:abc', _at)}'));
      expect(line.style!.fontFamily, 'IBM Plex Mono');
      expect(line.style!.fontSize, greaterThanOrEqualTo(16));
    });
  }

  testWidgets('the check draws once over 200 ms', (tester) async {
    await tester.pumpWidget(_panel(h));
    expect(_progress(tester), 0);
    await tester.pump(const Duration(milliseconds: 100));
    expect(_progress(tester), inExclusiveRange(0, 1));
    await tester.pump(const Duration(milliseconds: 100));
    expect(_progress(tester), 1);
    await tester.pump(const Duration(seconds: 2));
    expect(_progress(tester), 1, reason: 'no looping');
  });

  testWidgets('reduced motion shows the finished check at once', (tester) async {
    await tester.pumpWidget(_panel(h, reduce: true));
    expect(_progress(tester), 1);
  });

  testWidgets('manual check-in has no GPS or ref, and says so', (tester) async {
    await tester.pumpWidget(wrap(h, Scaffold(body: ScanSuccessPanel(checkpoint: _cp, at: _at, manual: true))));
    await tester.pump(ScanSuccessPanel.drawTime);
    expect(find.textContaining('GPS belum ada'), findsOneWidget);
    expect(find.text('Dicatat manual'), findsOneWidget);
  });

  for (final dark in [false, true]) {
    testWidgets('home has one big start button, one tap from the guard home (${dark ? 'dark' : 'light'})', (tester) async {
      await tester.runAsync(() async {
        h.seedSite();
      });
      await setSurface(tester, tabletSize);
      await tester.pumpWidget(wrap(h, const HomeScreen(), dark: dark));
      await tester.pump();
      final start = find.widgetWithText(FilledButton, 'Mulai patroli');
      expect(start, findsOneWidget);
      expect(tester.getSize(start).height, greaterThanOrEqualTo(64));
      expect(find.text('Hari ini'), findsOneWidget);
    });
  }
}
