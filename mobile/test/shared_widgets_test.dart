import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:securepatrol/shared/widgets/brand.dart';
import 'package:securepatrol/shared/widgets/sos_button.dart';
import 'package:securepatrol/shared/widgets/sync_indicator.dart';
import 'package:securepatrol/shared/widgets/ui.dart';
import 'package:securepatrol/theme/app_icons.dart';
import 'package:securepatrol/theme/app_theme.dart';

import 'support/harness.dart';
import 'theme_test.dart' show contrast;

void main() {
  late Harness h;
  setUp(() async {
    h = await Harness.create();
    h.seedSite(unlocked: false);
  });
  tearDown(() => h.dispose());

  test('one icon set: no Material Icons.* anywhere in lib (TAQ-52)', () {
    final bad = <String>[];
    for (final f in Directory('lib').listSync(recursive: true).whereType<File>().where((f) => f.path.endsWith('.dart'))) {
      final lines = f.readAsLinesSync();
      for (var i = 0; i < lines.length; i++) {
        if (RegExp(r'\bIcons\.[a-z]').hasMatch(lines[i])) bad.add('${f.path}:${i + 1}');
      }
    }
    expect(bad, isEmpty);
  });

  test('no gradients or shadows in the shared widgets', () {
    for (final f in Directory('lib/shared/widgets').listSync().whereType<File>()) {
      final src = f.readAsStringSync();
      expect(src.contains('Gradient'), isFalse, reason: f.path);
      expect(src.contains('BoxShadow'), isFalse, reason: f.path);
    }
  });

  for (final dark in [false, true]) {
    final mode = dark ? 'dark' : 'light';
    final c = dark ? BukuColors.dark : BukuColors.light;

    testWidgets('SOS button is at least 64 dp, 4.5:1 ($mode)', (tester) async {
      await tester.pumpWidget(wrap(h, const Center(child: SosButton(compact: true)), dark: dark));
      final size = tester.getSize(find.byType(SosButton));
      expect(size.width, greaterThanOrEqualTo(kSosMinSize));
      expect(size.height, greaterThanOrEqualTo(kSosMinSize));
      expect(contrast(c.sos, c.sosFg), greaterThanOrEqualTo(4.5));
      expect(contrast(c.sos, c.paper), greaterThanOrEqualTo(3.0));
    });

    testWidgets('sync state is text plus the last-send time in mono ($mode)', (tester) async {
      h.outbox.lastSuccess = DateTime(2026, 12, 2, 9, 5).toUtc();
      await tester.pumpWidget(wrap(h, const Scaffold(body: Center(child: SyncIndicator())), dark: dark));
      final text = tester.widgetList<Text>(find.descendant(of: find.byType(SyncIndicator), matching: find.byType(Text))).toList();
      expect(text.length, 2, reason: 'a word and a time');
      expect(text.first.data, anyOf('Online', 'Offline'));
      expect(text.last.style!.fontFamily, BukuText.monoFamily);
      expect(tester.getSize(find.byType(SyncIndicator)).height, greaterThanOrEqualTo(kMinTouch));
    });

    testWidgets('pill keeps a word and a dot or icon, radius 6, status tokens ($mode)', (tester) async {
      await tester.pumpWidget(wrap(h, const Center(child: Pill(text: 'Terlambat', color: AppColors.overdue, dot: true)), dark: dark));
      final box = tester.widget<Container>(find.descendant(of: find.byType(Pill), matching: find.byType(Container)).first);
      final deco = box.decoration! as BoxDecoration;
      expect(deco.color, c.overdueBg);
      expect(deco.borderRadius, BorderRadius.circular(BukuRadius.small));
      expect(tester.widget<Text>(find.text('Terlambat')).style!.color, c.overdue);
      expect(contrast(c.overdue, c.overdueBg), greaterThanOrEqualTo(4.5));
    });

    testWidgets('card is flat: radius 10, 1 px border ($mode)', (tester) async {
      await tester.pumpWidget(wrap(h, const Center(child: SectionCard(child: Text('x'))), dark: dark));
      final m = tester.widget<Material>(find.descendant(of: find.byType(SectionCard), matching: find.byType(Material)).first);
      final shape = m.shape! as RoundedRectangleBorder;
      expect(shape.borderRadius, BorderRadius.circular(BukuRadius.card));
      expect(shape.side.color, c.border);
      expect(m.elevation, 0);
    });
  }

  testWidgets('icon tile has no tinted square, brand mark is flat ink', (tester) async {
    await tester.pumpWidget(wrap(h, const Column(children: [IconTile(icon: AppIcons.route, color: AppColors.ok), BrandMark()])));
    expect(find.descendant(of: find.byType(IconTile), matching: find.byType(DecoratedBox)), findsNothing);
    final deco = tester.widget<Container>(find.descendant(of: find.byType(BrandMark), matching: find.byType(Container)).first).decoration! as BoxDecoration;
    expect(deco.gradient, isNull);
    expect(deco.boxShadow, isNull);
  });
}
