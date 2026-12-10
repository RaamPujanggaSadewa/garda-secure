// Every screen of the tablet app, on a 10" tablet (1280x800) and a phone
// (400x860), light and dark. Not part of `flutter test test/`:
//   flutter test screenshots/catalog_shots_test.dart --update-goldens
// writes screenshots/out/catalog/<tablet|phone>/<light|dark>/NN_name.png.
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:provider/provider.dart';
import 'package:securepatrol/core/auth/auth_provider.dart';
import 'package:securepatrol/core/database/sync_service.dart';
import 'package:securepatrol/core/services/clock.dart';
import 'package:securepatrol/core/services/location_service.dart';
import 'package:securepatrol/core/services/photo_service.dart';
import 'package:securepatrol/features/attendance/clock_in_screen.dart';
import 'package:securepatrol/features/auth/pin_screen.dart';
import 'package:securepatrol/features/auth/supervisor_gate.dart';
import 'package:securepatrol/features/device/device_info_screen.dart';
import 'package:securepatrol/features/field_actions.dart';
import 'package:securepatrol/features/home/home_screen.dart';
import 'package:securepatrol/features/incident/defect_screen.dart';
import 'package:securepatrol/features/incident/incident_screen.dart';
import 'package:securepatrol/features/incident/visitors_screen.dart';
import 'package:securepatrol/features/patrol/patrol_screen.dart';
import 'package:securepatrol/features/patrol/progress.dart';
import 'package:securepatrol/features/patrol/scan_success.dart';
import 'package:securepatrol/features/patrol/scanner_screen.dart';
import 'package:securepatrol/features/setup/pending_screen.dart';
import 'package:securepatrol/features/setup/setup_screen.dart';
import 'package:securepatrol/features/sos/sos_alerts_screen.dart';
import 'package:securepatrol/features/sync/outbox_screen.dart';
import 'package:securepatrol/shared/models/models.dart';
import 'package:securepatrol/shared/widgets/sos_button.dart';
import 'package:securepatrol/theme/app_theme.dart';

import '../test/support/harness.dart';

class _FixedLocation extends LocationService {
  @override
  Future<Fix?> current({Duration timeout = const Duration(seconds: 8)}) async => const Fix(-6.29431, 107.15302, 8);

  @override
  Fix? lastKnown() => const Fix(-6.29431, 107.15302, 8);
}

typedef Act = Future<void> Function(WidgetTester t, bool phone);

void main() {
  late Harness h;
  late FieldActions actions;
  late DateTime now;

  setUpAll(() async {
    await loadAppFonts();
    h = await Harness.create();
    h.seedSite();
    AppClock.setSiteZone('Asia/Jakarta');
    now = AppClock.now();
    final hour = now.subtract(Duration(minutes: now.minute, seconds: now.second, milliseconds: now.millisecond, microseconds: now.microsecond));
    final shiftStart = hour.subtract(const Duration(hours: 3));
    h.session.guardVerified = true;
    h.session.guardStatus = GuardStatus(
      shift: Shift(id: 'sh-1', start: shiftStart, end: shiftStart.add(const Duration(hours: 8))),
      patrolsDue: [
        PatrolDue(routeId: 'r-1', routeName: 'Patroli Keliling Gudang', dueAt: hour.add(const Duration(hours: 1))),
        PatrolDue(routeId: 'r-2', routeName: 'Patroli Malam Perimeter', dueAt: hour.add(const Duration(hours: 10))),
      ],
    );
    h.outbox.lastSuccess = now.subtract(const Duration(minutes: 1));
    actions = FieldActions(session: h.session, outbox: h.outbox, db: h.db, location: _FixedLocation(), photos: PhotoService());
  });

  ActivePatrol patrol({bool all = false}) {
    final start = now.subtract(const Duration(minutes: 45));
    return ActivePatrol(sessionId: 's-1', route: h.session.routes.first, startedAt: start, scans: [
      LocalScan(checkpointId: 'c-1', scannedAt: now.subtract(const Duration(minutes: 37))),
      LocalScan(checkpointId: 'c-2', scannedAt: now.subtract(const Duration(minutes: 20)), method: all ? 'qr' : 'manual'),
      if (all) ...[
        LocalScan(checkpointId: 'c-3', scannedAt: now.subtract(const Duration(minutes: 12))),
        LocalScan(checkpointId: 'c-4', scannedAt: now.subtract(const Duration(minutes: 6))),
        LocalScan(checkpointId: 'c-5', scannedAt: now.subtract(const Duration(minutes: 1))),
      ],
    ]);
  }

  /// Resets the shared state to "guard unlocked, clocked in, nothing running".
  void reset() {
    h.session.phase = Phase.unlocked;
    h.session.sosAlerts = const [];
    actions.patrol = null;
    actions.sosPreparing = false;
    actions.clock = ClockState(attendanceId: 'a-1', clockInAt: now.subtract(const Duration(hours: 3, minutes: 8)));
    actions.visitors = const [];
    h.outbox.online = true;
  }

  Widget app(Widget screen, bool dark) => MultiProvider(
        providers: [
          ChangeNotifierProvider<DeviceSession>.value(value: h.session),
          ChangeNotifierProvider<Outbox>.value(value: h.outbox),
          ChangeNotifierProvider<FieldActions>.value(value: actions),
          ChangeNotifierProvider.value(value: h.push),
        ],
        child: MaterialApp(
          debugShowCheckedModeBanner: false,
          theme: dark ? AppTheme.dark() : AppTheme.light(),
          locale: const Locale('id'),
          supportedLocales: const [Locale('id'), Locale('en')],
          localizationsDelegates: GlobalMaterialLocalizations.delegates,
          // The SOS delivery strip sits above every screen, as in app.dart.
          home: Column(children: [const SosDeliveryBanner(), Expanded(child: screen)]),
        ),
      );

  Future<void> frames(WidgetTester t) async {
    for (var i = 0; i < 6; i++) {
      await t.pump(const Duration(milliseconds: 100));
    }
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 50)));
    await t.pump(const Duration(milliseconds: 100));
  }

  void mockScanner(WidgetTester t) {
    final m = t.binding.defaultBinaryMessenger;
    m.setMockMethodCallHandler(const MethodChannel('dev.steenbakker.mobile_scanner/scanner/event'), (_) async => null);
    m.setMockMethodCallHandler(const MethodChannel('dev.steenbakker.mobile_scanner/scanner/method'), (_) => Completer<Object?>().future);
    addTearDown(() {
      m.setMockMethodCallHandler(const MethodChannel('dev.steenbakker.mobile_scanner/scanner/event'), null);
      m.setMockMethodCallHandler(const MethodChannel('dev.steenbakker.mobile_scanner/scanner/method'), null);
    });
  }

  void screen(String id, Widget Function() build, {FutureOr<void> Function()? setup, Act? act, bool scanner = false}) {
    for (final phone in [false, true]) {
      for (final dark in [false, true]) {
        final form = phone ? 'phone' : 'tablet';
        final mode = dark ? 'dark' : 'light';
        testWidgets('$id $form $mode', (t) async {
          reset();
          if (setup != null) await t.runAsync(() async => await setup());
          if (scanner) mockScanner(t);
          await setSurface(t, phone ? phoneSize : tabletSize);
          await t.pumpWidget(app(build(), dark));
          await frames(t);
          if (act != null) {
            await act(t, phone);
            await frames(t);
          }
          await expectLater(find.byType(MaterialApp), matchesGoldenFile('out/catalog/$form/$mode/$id.png'));
          await t.pumpWidget(const SizedBox());
          await t.pump(const Duration(seconds: 1));
        });
      }
    }
  }

  // Before sign-in.
  screen('01_server_setup', () => const ServerSetupScreen(), setup: () => h.session.phase = Phase.setup);
  screen('02_device_login', () => const DeviceLoginScreen(), setup: () => h.session.phase = Phase.login);
  screen('03_waiting_for_approval', () => const PendingScreen(), setup: () => h.session.phase = Phase.pending);
  // Lock.
  screen('04_lock_pick_name', () => const PinScreen(), setup: () => h.session.phase = Phase.locked);
  screen('05_lock_enter_pin', () => const PinScreen(), setup: () => h.session.phase = Phase.locked, act: (t, _) async {
    await t.tap(find.text('Agus Pratama'));
  });
  // Home.
  screen('06_home', () => const HomeScreen(), setup: () => actions.patrol = patrol());
  screen('07_home_sos_alert', () => const HomeScreen(), setup: () {
    actions.patrol = patrol();
    h.session.sosAlerts = [
      SosAlert(id: 'sos-1', guardId: 'g-4', guardName: 'Rina Wulandari', firedAt: now.subtract(const Duration(minutes: 3)), gpsLat: -6.2944, gpsLng: 107.1531),
    ];
    actions.sosPreparing = true;
    h.outbox.online = false;
  });
  // Attendance.
  screen('08_clock_in', () => const ClockScreen(clockOut: false), setup: () => actions.clock = null);
  screen('09_clock_out', () => const ClockScreen(clockOut: true));
  // Patrol.
  screen('10_patrol_pick_route', () => const PatrolScreen());
  screen('11_patrol_running', () => const PatrolScreen(), setup: () => actions.patrol = patrol());
  screen('12_patrol_scan_qr', () => const ScannerScreen(), setup: () => actions.patrol = patrol(), scanner: true);
  screen('13_patrol_scan_success', () {
    final cp = h.session.routes.first.checkpoints[2];
    final at = AppClock.site(now);
    return Scaffold(
      body: Align(
        alignment: Alignment.bottomCenter,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 560),
          child: Material(child: ScanSuccessPanel(checkpoint: cp, at: at, lat: -6.29431, lng: 107.15302, ref: scanRef('SP1:gudang', now))),
        ),
      ),
    );
  });
  screen('14_patrol_manual_checkin', () => const PatrolScreen(), setup: () => actions.patrol = patrol(), act: (t, _) async {
    await t.tap(find.text('Tanpa QR (foto)'));
  });
  screen('15_patrol_finish_early', () => const PatrolScreen(), setup: () => actions.patrol = patrol(), act: (t, _) async {
    await t.tap(find.text('Selesaikan patroli').last);
  });
  screen('16_patrol_all_scanned', () => const PatrolScreen(), setup: () => actions.patrol = patrol(all: true));
  screen('17_patrol_summary', () => const PatrolScreen(), setup: () => actions.patrol = patrol(all: true), act: (t, _) async {
    await t.tap(find.text('Selesaikan patroli').last);
    await t.pump();
    await t.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 300)));
  });
  // Reports.
  screen('18_incident', () => const IncidentScreen(), act: (t, _) async {
    await t.tap(find.text('Penyusupan'));
    await t.tap(find.text('Tinggi'));
  });
  screen('19_defect', () => const DefectScreen(), act: (t, _) async {
    await t.tap(find.text('Lampu'));
  });
  screen('20_visitors', () => const VisitorsScreen(), setup: () {
    final n = DateTime.now().toUtc();
    actions.visitors = [
      LocalVisitor(id: 'v1', name: 'Andi Wijaya', entryAt: n.subtract(const Duration(minutes: 25)), plate: 'B 9123 KXT', host: 'Bpk. Hartono (Gudang)', purpose: 'Antar barang'),
      LocalVisitor(id: 'v2', name: 'Siti Rahmawati', entryAt: n.subtract(const Duration(hours: 2, minutes: 10)), host: 'HRD', purpose: 'Wawancara kerja'),
      LocalVisitor(
          id: 'v3',
          name: 'Rudi Hermawan',
          entryAt: n.subtract(const Duration(hours: 5)),
          exitAt: n.subtract(const Duration(hours: 3, minutes: 40)),
          plate: 'T 1777 BE',
          host: 'Ibu Lestari',
          purpose: 'Rapat vendor'),
    ];
  });
  screen('21_visitor_check_in', () => const VisitorInScreen());
  // SOS, sync, device.
  screen('22_sos_alerts', () => const SosAlertsScreen(), setup: () {
    h.session.sosAlerts = [
      SosAlert(id: 'sos-1', guardId: 'g-4', guardName: 'Rina Wulandari', firedAt: now.subtract(const Duration(minutes: 3)), gpsLat: -6.2944, gpsLng: 107.1531),
      SosAlert(id: 'sos-2', guardId: 'g-5', guardName: 'Joko Susilo', firedAt: now.subtract(const Duration(minutes: 11))),
    ];
  });
  screen('23_tablet_info', () => const DeviceInfoScreen());
  screen('24_supervisor_approval', () => const Scaffold(body: SupervisorGateDialog()));
  // Last on purpose: the queued items stay in the outbox.
  screen('25_outbox', () => const OutboxScreen(), setup: () async {
    h.outbox.online = false;
    if (h.outbox.pending + h.outbox.failed > 0) return;
    await h.outbox.enqueue(OutboxOp(id: 'o1', kind: 'clock_in', method: 'POST', path: '/x', guardId: 'g-1', guardToken: 't', label: 'Budi Santoso', body: const {}), send: false);
    await h.outbox.enqueue(OutboxOp(id: 'o2', kind: 'scan', method: 'POST', path: '/x', guardId: 'g-1', guardToken: 't', label: 'Gerbang Utama', body: const {}), send: false);
    await h.outbox.enqueue(OutboxOp(id: 'o3', kind: 'incident', method: 'POST', path: '/x', guardId: 'g-1', guardToken: 't', label: 'Penyusupan', body: const {}), send: false);
    await h.db.db.update('outbox', {'last_code': 'network', 'last_error': 'offline', 'attempts': 2});
    await h.outbox.refreshCounts();
  });
}
