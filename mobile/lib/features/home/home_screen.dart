import 'dart:async';

import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'package:provider/provider.dart';

import '../../core/auth/auth_provider.dart';
import '../../core/database/sync_service.dart';
import '../../core/services/clock.dart';
import '../../l10n/strings.dart';
import '../../shared/models/models.dart';
import '../../shared/widgets/sos_button.dart';
import '../../shared/widgets/sync_indicator.dart';
import '../../shared/widgets/ui.dart';
import '../../theme/app_theme.dart';
import '../../theme/graphite.dart';
import '../../theme/night_desk.dart';
import '../../shared/widgets/brand.dart';
import '../attendance/clock_in_screen.dart';
import '../field_actions.dart';
import '../incident/defect_screen.dart';
import '../incident/incident_screen.dart';
import '../incident/visitors_screen.dart';
import '../patrol/active_patrol_view.dart' show PatrolBottomBar;
import '../patrol/patrol_screen.dart';
import '../patrol/progress.dart';
import '../sos/sos_alerts_screen.dart';
import '../sync/outbox_screen.dart';
import '../../theme/app_icons.dart';

/// `HH:mm` in the site's time zone (D-013, MOB-9).
String hm(DateTime t) => DateFormat.Hm().format(AppClock.site(t));

/// The unlocked guard's home, in the Night Desk layout of the design system
/// (D-122): a dark header with the post clock, the live round with its Patrol
/// Line and the one main action, shift / checkpoint / queue figures, today's
/// ledger, the report actions, and SOS always one hold away.
class HomeScreen extends StatelessWidget {
  const HomeScreen({super.key});

  @override
  Widget build(BuildContext context) => const GraphiteScope(alwaysDark: true, child: _HomeView());
}

class _HomeView extends StatelessWidget {
  const _HomeView();

  void _open(BuildContext context, Widget screen) => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => screen));

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final session = context.watch<DeviceSession>();
    final actions = context.watch<FieldActions>();
    final guard = session.guard;
    if (guard == null) return const SizedBox.shrink();
    final wide = MediaQuery.sizeOf(context).width >= 900;
    final c = context.buku;

    final failed = context.select<Outbox, int>((o) => o.failed);
    final due = actions.patrol == null ? nextDuePatrol(session.guardStatus?.patrolsDue ?? const []) : null;
    final pad = wide ? 28.0 : 16.0;
    final main = ListView(
      padding: EdgeInsets.fromLTRB(pad, 20, pad, wide ? 28 : 24),
      children: [
        if (session.sosAlerts.isNotEmpty) ...[
          _SosAlertBanner(alerts: session.sosAlerts, canAck: guard.isSupervisor, onOpen: () => _open(context, const SosAlertsScreen())),
          const SizedBox(height: 16),
        ],
        if (failed > 0) ...[
          _Notice(
            icon: AppIcons.circleAlert,
            color: AppColors.danger,
            title: s.t('sync.attention', {'n': failed}),
            body: s.t('sync.attentionSub'),
            onTap: () => _open(context, const OutboxScreen()),
          ),
          const SizedBox(height: 16),
        ],
        if (AppClock.skewed) ...[
          _Notice(icon: AppIcons.clock, color: AppColors.warn, title: s.t('home.clockSkew', {'min': AppClock.offset.inMinutes.abs()})),
          const SizedBox(height: 16),
        ],
        _PatrolHero(patrol: actions.patrol, due: due, wide: wide, onOpen: () => _open(context, const PatrolScreen())),
        const SizedBox(height: 16),
        _Figures(wide: wide, onOutbox: () => _open(context, const OutboxScreen())),
        const SizedBox(height: 16),
        _Ledger(patrol: actions.patrol),
        const SizedBox(height: 28),
        NdLabel(s.t('home.moreActions'), size: 14),
        const SizedBox(height: 10),
        _ReportTiles(wide: wide, visitorsInside: actions.visitors.where((v) => v.inside).length, open: (w) => _open(context, w)),
      ],
    );

    return Scaffold(
      backgroundColor: c.paper,
      body: Column(children: [
        _Header(wide: wide),
        Expanded(
          child: wide
              ? Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                  Expanded(child: main),
                  Container(
                    width: 260,
                    decoration: const BoxDecoration(color: Nd.shell, border: Border(left: BorderSide(color: Nd.hair2))),
                    padding: const EdgeInsets.all(24),
                    child: Column(children: [
                      Align(alignment: Alignment.centerLeft, child: CutTag(s.t('nd.sos'), light: false)),
                      const Spacer(),
                      const SosButton(),
                      const SizedBox(height: 18),
                      Text(s.t('sos.confirmBody'), textAlign: TextAlign.center, style: BukuText.ui(c, size: 14, color: c.muted, height: 1.4)),
                      const Spacer(),
                    ]),
                  ),
                ])
              : main,
        ),
      ]),
      // Phone: SOS sits in its own bar under the content, never on top of it.
      bottomNavigationBar: wide ? null : const PatrolBottomBar(),
    );
  }
}

/// Dark band with the cut texture: wordmark, the acting guard, the post
/// clock, sync state and the lock button.
class _Header extends StatelessWidget {
  const _Header({required this.wide});

  final bool wide;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final session = context.watch<DeviceSession>();
    final guard = session.guard!;
    final who = Row(children: [
      Avatar(initials: guard.initials, size: 44),
      const SizedBox(width: 12),
      Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(guard.name, style: BukuText.ui(c, size: 19, weight: FontWeight.w600, heading: true), overflow: TextOverflow.ellipsis),
          const SizedBox(height: 4),
          Row(children: [
            Flexible(child: _VerifiedBadge(verified: session.guardVerified)),
            const SizedBox(width: 10),
            Flexible(
              child: Text(
                [if (guard.isSupervisor) s.t('lock.supervisor'), session.site?.name ?? ''].where((e) => e.isNotEmpty).join(' · '),
                style: BukuText.ui(c, size: 14, color: c.muted),
                overflow: TextOverflow.ellipsis,
              ),
            ),
          ]),
        ]),
      ),
    ]);
    final lock = wide
        ? OutlinedButton.icon(
            style: OutlinedButton.styleFrom(minimumSize: const Size(0, kMinTouch), side: const BorderSide(color: Nd.faint)),
            onPressed: session.lock,
            icon: const Icon(AppIcons.lock, size: 20),
            label: Text(s.t('home.lock')),
          )
        : Tooltip(
            message: s.t('home.lock'),
            child: OutlinedButton(
              style: OutlinedButton.styleFrom(minimumSize: const Size(kMinTouch, kMinTouch), padding: EdgeInsets.zero, side: const BorderSide(color: Nd.faint)),
              onPressed: session.lock,
              child: Semantics(label: s.t('home.lock'), child: const Icon(AppIcons.lock, size: 22)),
            ),
          );
    return CutTexture(
      child: Container(
        decoration: const BoxDecoration(border: Border(bottom: BorderSide(color: Nd.hair2))),
        child: SafeArea(
          bottom: false,
          child: Padding(
            padding: EdgeInsets.fromLTRB(wide ? 28 : 16, wide ? 14 : 8, wide ? 24 : 12, 14),
            child: wide
                ? Row(children: [
                    const Wordmark(height: 16),
                    Container(width: 1, height: 40, margin: const EdgeInsets.symmetric(horizontal: 20), color: Nd.hair2),
                    Expanded(child: who),
                    NdClock(now: AppClock.siteNow, date: (d) => DateFormat('EEE, d MMM', s.lang).format(d)),
                    Container(width: 1, height: 40, margin: const EdgeInsets.symmetric(horizontal: 18), color: Nd.hair2),
                    const SyncIndicator(),
                    const SizedBox(width: 8),
                    lock,
                  ])
                // Phone: brand, sync and lock on top; the guard gets the
                // full width underneath.
                : Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                    Row(children: [const Wordmark(height: 14), const Spacer(), const SyncIndicator(), const SizedBox(width: 4), lock]),
                    const SizedBox(height: 10),
                    who,
                  ]),
          ),
        ),
      ),
    );
  }
}

/// The live round (or the next one to start): Patrol Line, where the guard
/// is, and the screen's one filled action with the cut corner.
class _PatrolHero extends StatelessWidget {
  const _PatrolHero({required this.patrol, required this.due, required this.wide, required this.onOpen});

  final ActivePatrol? patrol;
  final PatrolDue? due;
  final bool wide;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final p = patrol;
    final progress = p?.progress(AppClock.now());
    final next = progress?.next;

    final button = SizedBox(
      height: 72,
      width: wide ? 340 : double.infinity,
      child: FilledButton.icon(
        style: mainActionStyle(c),
        onPressed: onOpen,
        icon: Icon(p != null ? AppIcons.play : AppIcons.route, size: 24),
        label: Text(p != null ? s.t('home.patrolRunning') : s.t('pat.start'),
            overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 19, weight: FontWeight.w600, color: c.actionFg, heading: true)),
      ),
    );

    final Widget where;
    if (p != null) {
      where = Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        NdLabel(next != null ? '${s.t('pat.next')} · ${s.t('pat2.nextOf', {'i': progress!.nextIndex! + 1, 'n': progress.total})}' : s.t('pat2.allDone')),
        const SizedBox(height: 6),
        Text(next?.checkpoint.name ?? s.t('pat2.allDoneSub'),
            maxLines: 1, overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 26, weight: FontWeight.w700, heading: true, height: 1.15)),
      ]);
    } else {
      final overdue = due?.overdue(AppClock.now()) ?? false;
      where = Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        NdLabel(s.t('home.patrol')),
        const SizedBox(height: 6),
        Text(s.t('home.patrolSub'), style: BukuText.ui(c, size: 26, weight: FontWeight.w700, heading: true, height: 1.15)),
        if (due != null) ...[
          const SizedBox(height: 10),
          StatusBadge(s.t(overdue ? 'home.patrolOverdue' : 'home.patrolDue', {'route': due!.routeName, 'time': hm(due!.dueAt)}),
              tone: overdue ? Tone.warn : Tone.mute),
        ],
      ]);
    }

    return Container(
      decoration: BoxDecoration(
        color: c.surface,
        border: const Border(
            top: BorderSide(color: Nd.hair2),
            right: BorderSide(color: Nd.hair2),
            bottom: BorderSide(color: Nd.hair2),
            left: BorderSide(color: Colors.white, width: 3)),
      ),
      padding: EdgeInsets.fromLTRB(wide ? 26 : 18, 20, wide ? 26 : 18, 22),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Row(children: [
          if (p != null) ...[CutTag(s.t('nd.live')), const SizedBox(width: 12)],
          Expanded(child: NdLabel(p?.route.name ?? s.t('pat.chooseRoute'), color: c.text)),
          if (progress != null)
            Text.rich(TextSpan(children: [
              TextSpan(text: '${progress.scanned}', style: BukuText.mono(c, size: 30, weight: FontWeight.w600, color: c.text)),
              TextSpan(text: ' / ${progress.total}', style: BukuText.mono(c, size: 20, weight: FontWeight.w400, color: c.muted)),
            ])),
        ]),
        if (progress != null) ...[
          const SizedBox(height: 18),
          PatrolLineBig(progress: progress, labels: wide, timeOf: (st) => st.scannedAt != null ? hm(st.scannedAt!) : (st.dueAt != null ? hm(st.dueAt!) : '—')),
        ],
        const SizedBox(height: 22),
        if (wide)
          Row(crossAxisAlignment: CrossAxisAlignment.end, children: [Expanded(child: where), const SizedBox(width: 24), button])
        else ...[
          where,
          const SizedBox(height: 18),
          button,
        ],
      ]),
    );
  }
}

/// Shift, checkpoints and send-queue figures (`.kpi` tiles).
class _Figures extends StatelessWidget {
  const _Figures({required this.wide, required this.onOutbox});

  final bool wide;
  final VoidCallback onOutbox;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final actions = context.watch<FieldActions>();
    final pending = context.select<Outbox, int>((o) => o.pending);
    final failed = context.select<Outbox, int>((o) => o.failed);
    final p = actions.patrol;

    final checkpoints = NdKpi(
      label: s.t('pat2.checkpoints'),
      value: p == null ? '—' : '${p.scans.length}/${p.route.checkpoints.length}',
      sub: p?.route.name ?? s.t('home.patrolSub'),
    );
    final queue = Material(
      color: Colors.transparent,
      child: InkWell(
        onTap: onOutbox,
        child: NdKpi(
          label: s.t('nd.queue'),
          value: '$pending',
          valueColor: failed > 0 ? toneColors(Tone.bad).fg : null,
          sub: failed > 0 ? s.t('sync.failed', {'n': failed}) : (pending == 0 ? s.t('sync.allSent') : s.t('sync.pending', {'n': pending})),
          trailing: Icon(AppIcons.chevronRight, size: 18, color: c.muted),
        ),
      ),
    );
    if (wide) {
      return IntrinsicHeight(
        child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          const Expanded(flex: 2, child: _ShiftTile(stack: false)),
          const SizedBox(width: 12),
          Expanded(child: checkpoints),
          const SizedBox(width: 12),
          Expanded(child: queue),
        ]),
      );
    }
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      const _ShiftTile(stack: true),
      const SizedBox(height: 12),
      IntrinsicHeight(
        child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Expanded(child: checkpoints),
          const SizedBox(width: 12),
          Expanded(child: queue),
        ]),
      ),
    ]);
  }
}

class _ShiftTile extends StatelessWidget {
  const _ShiftTile({required this.stack});

  /// Button under the figures (phone) instead of beside them.
  final bool stack;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final session = context.watch<DeviceSession>();
    final actions = context.watch<FieldActions>();
    final st = session.guardStatus;
    final shift = st?.shift;
    final now = AppClock.now();
    final clockedIn = actions.clockedIn;
    final inAt = actions.clock?.open == true ? actions.clock!.clockInAt : st?.openAttendance?.clockInAt;
    final doneShift = st?.shiftAttendance?.clockOutAt != null || (actions.clock != null && !actions.clock!.open);
    final outAt = actions.clock?.clockOutAt ?? st?.shiftAttendance?.clockOutAt;

    final String value;
    String? when;
    if (shift == null) {
      value = '—';
      when = s.t('home.noShift');
    } else {
      value = '${hm(shift.start)}–${hm(shift.end)}';
      if (!(shift.isRunning(now) || shift.start.difference(now).inHours < 12)) {
        when = DateFormat('EEE d MMM', s.lang).format(AppClock.site(shift.start));
      }
    }

    final Tone tone;
    final String statusText;
    if (clockedIn) {
      tone = Tone.ok;
      statusText = s.t('home.clockedIn', {'time': inAt != null ? hm(inAt) : ''});
    } else if (doneShift && outAt != null) {
      tone = Tone.mute;
      statusText = s.t('home.clockedOut', {'time': hm(outAt)});
    } else {
      tone = Tone.warn;
      statusText = s.t('home.notClockedIn');
    }

    void go(bool out) => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => ClockScreen(clockOut: out)));
    final button = clockedIn
        ? OutlinedButton.icon(onPressed: () => go(true), icon: const Icon(AppIcons.logOut), label: Text(s.t('home.clockOut')))
        : FilledButton.icon(onPressed: () => go(false), icon: const Icon(AppIcons.logIn), label: Text(s.t('home.clockIn')));

    final info = Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      NdLabel(when == null ? s.t('nd.shift') : '${s.t('nd.shift')} · $when'),
      const SizedBox(height: 12),
      Text(value, maxLines: 1, overflow: TextOverflow.ellipsis, style: BukuText.mono(c, size: 30, weight: FontWeight.w600)),
      const SizedBox(height: 8),
      StatusBadge(statusText, tone: tone),
    ]);
    return NdCard(
      padding: const EdgeInsets.fromLTRB(20, 16, 16, 16),
      child: stack
          ? Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [info, const SizedBox(height: 14), SizedBox(height: kMinTouch, child: button)])
          : Row(children: [Expanded(child: info), const SizedBox(width: 12), button]),
    );
  }
}

/// Today's entries as a ledger: time in mono, a notch, the checkpoint, how it
/// was recorded. Reads the running patrol on the tablet, so it works offline.
class _Ledger extends StatelessWidget {
  const _Ledger({required this.patrol});

  final ActivePatrol? patrol;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final p = patrol;
    final scans = p == null ? const <LocalScan>[] : (List.of(p.scans)..sort((a, b) => b.scannedAt.compareTo(a.scannedAt)));
    String nameOf(String id) => p!.route.checkpoints.where((x) => x.id == id).firstOrNull?.name ?? '';
    return NdCard(
      padding: EdgeInsets.zero,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 16, 20, 14),
          child: Row(children: [
            Expanded(child: Text(s.t('home.today'), style: BukuText.ui(c, size: 18, weight: FontWeight.w600, heading: true))),
            if (p != null) Text(s.t('pat.progress', {'a': p.scans.length, 'n': p.route.checkpoints.length}), style: BukuText.mono(c, size: 14, color: c.muted)),
          ]),
        ),
        if (scans.isEmpty)
          Container(
            decoration: const BoxDecoration(border: Border(top: BorderSide(color: Nd.hair2))),
            padding: const EdgeInsets.fromLTRB(20, 16, 20, 18),
            child: Text(s.t('home.patrolSub'), style: BukuText.ui(c, size: 15, color: c.muted)),
          )
        else
          for (final x in scans)
            Container(
              constraints: const BoxConstraints(minHeight: kMinTouch),
              padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 8),
              decoration: const BoxDecoration(border: Border(top: BorderSide(color: Nd.hair2))),
              child: Row(children: [
                SizedBox(width: 58, child: Text(hm(x.scannedAt), style: BukuText.mono(c, size: 16, color: c.muted))),
                const NotchMarker(),
                const SizedBox(width: 14),
                Expanded(child: Text(nameOf(x.checkpointId), overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 16, weight: FontWeight.w500))),
                CutTag(x.method == 'qr' ? 'QR' : s.t('pat2.manualBadge'), light: false, size: 11),
              ]),
            ),
      ]),
    );
  }
}

/// Report actions as flat tiles (three across on the tablet).
class _ReportTiles extends StatelessWidget {
  const _ReportTiles({required this.wide, required this.visitorsInside, required this.open});

  final bool wide;
  final int visitorsInside;
  final void Function(Widget) open;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final tiles = [
      _ReportTile(icon: AppIcons.octagonAlert, title: s.t('home.incident'), sub: s.t('home.incidentSub'), onTap: () => open(const IncidentScreen())),
      _ReportTile(icon: AppIcons.wrench, title: s.t('home.defect'), sub: s.t('home.defectSub'), onTap: () => open(const DefectScreen())),
      _ReportTile(
          icon: AppIcons.idCard,
          title: s.t('home.visitors'),
          sub: s.t('home.visitorsSub'),
          badge: visitorsInside == 0 ? null : '$visitorsInside',
          onTap: () => open(const VisitorsScreen())),
    ];
    if (!wide) return Column(children: [for (final t in tiles) Padding(padding: const EdgeInsets.only(bottom: 10), child: t)]);
    return IntrinsicHeight(
      child: Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        for (var i = 0; i < tiles.length; i++) ...[if (i > 0) const SizedBox(width: 12), Expanded(child: tiles[i])],
      ]),
    );
  }
}

class _ReportTile extends StatelessWidget {
  const _ReportTile({required this.icon, required this.title, required this.sub, required this.onTap, this.badge});

  final IconData icon;
  final String title;
  final String sub;
  final String? badge;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    return Material(
      color: c.surface,
      shape: const Border.fromBorderSide(BorderSide(color: Nd.hair2)),
      child: InkWell(
        onTap: onTap,
        child: ConstrainedBox(
          constraints: const BoxConstraints(minHeight: 72),
          child: Padding(
            padding: const EdgeInsets.all(16),
            child: Row(children: [
              Container(width: 44, height: 44, color: Nd.raised, child: Icon(icon, color: c.text, size: 22)),
              const SizedBox(width: 14),
              Expanded(
                child: Column(mainAxisAlignment: MainAxisAlignment.center, crossAxisAlignment: CrossAxisAlignment.start, children: [
                  Text(title, style: BukuText.ui(c, size: 16, weight: FontWeight.w600)),
                  const SizedBox(height: 2),
                  Text(sub, maxLines: 1, overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 14, color: c.muted)),
                ]),
              ),
              if (badge != null) ...[StatusBadge(badge!, tone: Tone.live, size: 13), const SizedBox(width: 8)],
              Icon(AppIcons.chevronRight, color: c.muted, size: 20),
            ]),
          ),
        ),
      ),
    );
  }
}

/// Whether the acting guard's PIN was confirmed by the server (D-035).
class _VerifiedBadge extends StatelessWidget {
  const _VerifiedBadge({required this.verified});

  final bool verified;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    return Tooltip(
      message: s.t(verified ? 'sec.verifiedTip' : 'sec.unverifiedTip'),
      child: StatusBadge(s.t(verified ? 'sec.verified' : 'sec.unverified'), tone: verified ? Tone.ok : Tone.warn, size: 13),
    );
  }
}

/// Open SOS alerts, as the design system's SOS banner: red tint, red edge, a
/// big mono time, and the one red action with the cut corner.
class _SosAlertBanner extends StatelessWidget {
  const _SosAlertBanner({required this.alerts, required this.canAck, required this.onOpen});

  final List<SosAlert> alerts;
  final bool canAck;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final a = alerts.first;
    final c = context.buku;
    final mins = AppClock.now().difference(a.firedAt).inMinutes;
    String two(int n) => n.toString().padLeft(2, '0');
    final ago = '${two(mins ~/ 60)}:${two(mins % 60)}';
    return Material(
      color: Color.alphaBlend(toneColors(Tone.bad).bg, c.surface),
      shape: Border(left: BorderSide(color: c.sos, width: 4)),
      child: InkWell(
        onTap: onOpen,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(18, 16, 16, 16),
          child: Row(children: [
            Container(width: 52, height: 52, color: c.sos, child: Icon(AppIcons.siren, color: c.sosFg, size: 28)),
            const SizedBox(width: 16),
            Expanded(
              child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                NdLabel('${s.t('sos.alertsTitle')}${alerts.length > 1 ? ' · ${alerts.length}' : ''}', color: toneColors(Tone.bad).fg),
                const SizedBox(height: 4),
                Text(s.t('sos.alertBy', {'name': a.guardName ?? '—'}),
                    maxLines: 1, overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 19, weight: FontWeight.w700, heading: true)),
                Text(hm(a.firedAt), style: BukuText.mono(c, size: 14, color: c.muted)),
              ]),
            ),
            if (MediaQuery.sizeOf(context).width >= 600) ...[
              Column(crossAxisAlignment: CrossAxisAlignment.end, children: [
                Text(ago, style: BukuText.mono(c, size: 30, weight: FontWeight.w600, color: toneColors(Tone.bad).fg)),
                Text(s.t('home.sosAlertsSub', {'n': alerts.length}), style: BukuText.ui(c, size: 13, color: c.muted)),
              ]),
              const SizedBox(width: 18),
            ],
            FilledButton(
              style: FilledButton.styleFrom(
                  backgroundColor: c.sos, foregroundColor: c.sosFg, minimumSize: const Size(0, kMinTouch), shape: const CutCornerBorder()),
              onPressed: onOpen,
              child: Text(canAck ? s.t('sos.ack') : s.t('common.next')),
            ),
          ]),
        ),
      ),
    );
  }
}

/// A warning row on top of the home screen.
class _Notice extends StatelessWidget {
  const _Notice({required this.icon, required this.color, required this.title, this.body, this.onTap});

  final IconData icon;
  final Color color;
  final String title;
  final String? body;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) => SectionCard(
        onTap: onTap,
        color: statusTone(context.buku, color).bg,
        borderColor: statusTone(context.buku, color).fg,
        child: Row(children: [
          IconTile(icon: icon, color: color, size: 44),
          const SizedBox(width: 14),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title, style: BukuText.ui(context.buku, weight: FontWeight.w600, height: 1.35)),
              if (body != null) ...[const SizedBox(height: 2), Text(body!, style: Theme.of(context).textTheme.bodySmall)],
            ]),
          ),
          if (onTap != null) Icon(AppIcons.chevronRight, color: context.buku.muted),
        ]),
      );
}

/// The next scheduled patrol that has not been started (D-035 schedules).
class DuePatrolCard extends StatefulWidget {
  const DuePatrolCard({super.key, required this.due, required this.onTap});

  final PatrolDue due;
  final VoidCallback onTap;

  @override
  State<DuePatrolCard> createState() => _DuePatrolCardState();
}

class _DuePatrolCardState extends State<DuePatrolCard> {
  // Overdue is a function of the clock: re-evaluate it every 30 s.
  Timer? _t;

  @override
  void initState() {
    super.initState();
    _t = Timer.periodic(const Duration(seconds: 30), (_) {
      if (mounted) setState(() {});
    });
  }

  @override
  void dispose() {
    _t?.cancel();
    super.dispose();
  }

  PatrolDue get due => widget.due;
  VoidCallback get onTap => widget.onTap;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final overdue = due.overdue(AppClock.now());
    final c = context.buku;
    final color = overdue ? AppColors.overdue : AppColors.primary;
    return SectionCard(
      onTap: onTap,
      color: overdue ? c.overdueBg : c.surface,
      borderColor: overdue ? c.overdue : c.border,
      child: Row(children: [
        IconTile(icon: overdue ? AppIcons.alarmClock : AppIcons.calendarSync, color: color, size: 44),
        const SizedBox(width: 14),
        Expanded(
          child: Text(
            s.t(overdue ? 'home.patrolOverdue' : 'home.patrolDue', {'route': due.routeName, 'time': hm(due.dueAt)}),
            style: BukuText.ui(c, size: 16, weight: FontWeight.w600, color: overdue ? c.overdue : c.text),
          ),
        ),
        Icon(AppIcons.chevronRight, color: c.muted),
      ]),
    );
  }
}
