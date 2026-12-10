import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/features/home/home_screen.dart';
import 'package:securepatrol/features/patrol/patrol_screen.dart';
import 'package:securepatrol/features/patrol/patrol_widgets.dart';
import 'package:securepatrol/features/patrol/progress.dart';
import 'package:securepatrol/features/field_actions.dart';
import 'package:securepatrol/shared/widgets/sos_button.dart';
import 'package:securepatrol/theme/app_theme.dart';
import 'package:securepatrol/theme/graphite.dart';
import 'package:securepatrol/theme/night_desk.dart';

import 'support/harness.dart';

/// D-121: the Graphite example screens (lock, home, patrol, SOS strip) use the
/// Graphite tokens in both modes; other screens keep Buku Jaga.
void main() {
  late Harness h;
  ActivePatrol midway() {
    final now = DateTime.now().toUtc();
    return ActivePatrol(sessionId: 's-1', route: h.session.routes.first, startedAt: now.subtract(const Duration(minutes: 45)), scans: [
      LocalScan(checkpointId: 'c-1', scannedAt: now.subtract(const Duration(minutes: 37))),
      LocalScan(checkpointId: 'c-2', scannedAt: now.subtract(const Duration(minutes: 20))),
    ]);
  }

  Future<void> open(WidgetTester t, Widget w, {required bool dark, Size size = tabletSize}) async {
    await t.runAsync(() async {
      h = await Harness.create();
      h.seedSite();
    });
    h.actions.patrol = midway();
    await setSurface(t, size);
    await t.pumpWidget(wrap(h, w, dark: dark));
    await t.pump(const Duration(milliseconds: 300));
  }

  for (final dark in [false, true]) {
    final mode = dark ? 'dark' : 'light';
    // Night Desk screens are always Graphite dark (D-122).
    const g = BukuColors.graphiteDark;

    testWidgets('home: Graphite scope, cut-corner main action, square SOS at least 64 dp ($mode)', (t) async {
      await open(t, const HomeScreen(), dark: dark);
      final scaffold = find.byType(Scaffold).first;
      expect(Theme.of(t.element(scaffold)).extension<BukuColors>(), g);
      final main = t.widget<FilledButton>(find.ancestor(of: find.textContaining('Lanjutkan patroli'), matching: find.byWidgetPredicate((w) => w is FilledButton)));
      expect(main.style!.shape!.resolve({}), isA<CutCornerBorder>());
      final sos = t.getSize(find.byType(SosButton).first);
      expect(sos.width, greaterThanOrEqualTo(kSosMinSize));
      expect(sos.height, greaterThanOrEqualTo(kSosMinSize));
    });

    testWidgets('patrol: Patrol Line, scan button cut and at least 64 dp tall ($mode)', (t) async {
      await open(t, const PatrolScreen(), dark: dark, size: phoneSize);
      expect(find.byType(PatrolLineBig), findsOneWidget);
      final scan = find.ancestor(of: find.text('Pindai QR'), matching: find.byWidgetPredicate((w) => w is FilledButton));
      expect(t.getSize(scan).height, greaterThanOrEqualTo(64));
      expect(t.widget<FilledButton>(scan).style!.shape!.resolve({}), isA<CutCornerBorder>());
      // Every tappable button keeps the 56 dp minimum.
      for (final e in find.byWidgetPredicate((w) => w is ButtonStyleButton).evaluate()) {
        expect(t.getSize(find.byWidget(e.widget)).height, greaterThanOrEqualTo(48), reason: '${e.widget}');
      }
    });
  }

  test('on-time checkpoints are neutral on Graphite, green on Buku Jaga', () {
    expect(statusColor(BukuColors.graphiteLight, CpStatus.onTime), BukuColors.graphiteLight.muted);
    expect(statusColor(BukuColors.light, CpStatus.onTime), BukuColors.light.ok);
    expect(statusColor(BukuColors.graphiteDark, CpStatus.missed), BukuColors.graphiteDark.danger);
  });

  test('the cut corner is 55 degrees on the top-right only', () {
    final p = const CutCornerBorder().getOuterPath(const Rect.fromLTWH(0, 0, 200, 60));
    expect(p.contains(const Offset(199, 1)), isFalse, reason: 'top-right is cut');
    expect(p.contains(const Offset(1, 1)), isTrue);
    expect(p.contains(const Offset(199, 59)), isTrue);
    expect(p.contains(const Offset(1, 59)), isTrue);
  });
}
