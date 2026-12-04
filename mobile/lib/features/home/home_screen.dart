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
import '../attendance/clock_in_screen.dart';
import '../field_actions.dart';
import '../incident/defect_screen.dart';
import '../incident/incident_screen.dart';
import '../incident/visitors_screen.dart';
import '../patrol/patrol_screen.dart';
import '../patrol/progress.dart';
import '../sos/sos_alerts_screen.dart';
import '../sync/outbox_screen.dart';
import '../../theme/app_icons.dart';

/// `HH:mm` in the site's time zone (D-013, MOB-9).
String hm(DateTime t) => DateFormat.Hm().format(AppClock.site(t));

/// The unlocked guard's home: today's shift and clock status first, then a
/// running patrol, then the field actions. SOS is always one hold away.
class HomeScreen extends StatelessWidget {
  const HomeScreen({super.key});

  void _open(BuildContext context, Widget screen) => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => screen));

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final session = context.watch<DeviceSession>();
    final actions = context.watch<FieldActions>();
    final guard = session.guard;
    if (guard == null) return const SizedBox.shrink();
    final wide = MediaQuery.sizeOf(context).width >= 900;

    final running = actions.patrol != null;
    final tiles = <Widget>[
      ActionTile(
          icon: AppIcons.octagonAlert,
          color: AppColors.overdue,
          title: s.t('home.incident'),
          subtitle: s.t('home.incidentSub'),
          onTap: () => _open(context, const IncidentScreen())),
      ActionTile(
          icon: AppIcons.wrench,
          color: AppColors.warn,
          title: s.t('home.defect'),
          subtitle: s.t('home.defectSub'),
          onTap: () => _open(context, const DefectScreen())),
      ActionTile(
        icon: AppIcons.idCard,
        color: AppColors.primary,
        title: s.t('home.visitors'),
        subtitle: s.t('home.visitorsSub'),
        badge: actions.visitors.where((v) => v.inside).isEmpty ? null : '${actions.visitors.where((v) => v.inside).length}',
        onTap: () => _open(context, const VisitorsScreen()),
      ),
    ];

    final failed = context.select<Outbox, int>((o) => o.failed);
    final due = actions.patrol == null ? nextDuePatrol(session.guardStatus?.patrolsDue ?? const []) : null;
    final main = ListView(
      padding: EdgeInsets.fromLTRB(wide ? 28 : 16, 20, wide ? 28 : 16, wide ? 28 : 120),
      children: [
        if (session.sosAlerts.isNotEmpty) ...[
          _SosAlertsCard(alerts: session.sosAlerts, canAck: guard.isSupervisor, onOpen: () => _open(context, const SosAlertsScreen())),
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
          _Notice(
            icon: AppIcons.clock,
            color: AppColors.warn,
            title: s.t('home.clockSkew', {'min': AppClock.offset.inMinutes.abs()}),
          ),
          const SizedBox(height: 16),
        ],
        // The one main action: a single, large, ink button.
        SizedBox(
          height: 72,
          child: FilledButton.icon(
            onPressed: () => _open(context, const PatrolScreen()),
            icon: Icon(running ? AppIcons.play : AppIcons.route, size: 24),
            label: Text(running ? '${s.t('home.patrolRunning')} · ${actions.patrol!.route.name}' : s.t('pat.start'),
                overflow: TextOverflow.ellipsis, style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600)),
          ),
        ),
        const SizedBox(height: 16),
        if (due != null) ...[
          DuePatrolCard(due: due, onTap: () => _open(context, const PatrolScreen())),
          const SizedBox(height: 16),
        ],
        const _ShiftCard(),
        const SizedBox(height: 16),
        _Ledger(patrol: actions.patrol),
        const SizedBox(height: 24),
        Text(s.t('home.moreActions'), style: Theme.of(context).textTheme.labelMedium),
        const SizedBox(height: 8),
        for (final t in tiles) Padding(padding: const EdgeInsets.only(bottom: 8), child: t),
      ],
    );

    return Scaffold(
      appBar: AppBar(
        toolbarHeight: 72,
        titleSpacing: wide ? 28 : 16,
        title: Row(children: [
          Avatar(initials: guard.initials, size: 44),
          const SizedBox(width: 12),
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(guard.name, style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600), overflow: TextOverflow.ellipsis),
              Row(children: [
                Flexible(child: _VerifiedBadge(verified: session.guardVerified)),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    [if (guard.isSupervisor) s.t('lock.supervisor'), session.site?.name ?? ''].where((e) => e.isNotEmpty).join(' · '),
                    style: TextStyle(fontSize: 14, color: context.buku.muted, fontWeight: FontWeight.w400),
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
              ]),
            ]),
          ),
        ]),
        actions: [
          const SyncIndicator(),
          const SizedBox(width: 8),
          Padding(
            padding: EdgeInsets.only(right: wide ? 24 : 12),
            child: OutlinedButton.icon(
              style: OutlinedButton.styleFrom(minimumSize: const Size(0, kMinTouch)),
              onPressed: session.lock,
              icon: const Icon(AppIcons.lock, size: 20),
              label: Text(s.t('home.lock')),
            ),
          ),
        ],
        bottom: const PreferredSize(preferredSize: Size.fromHeight(1), child: Divider()),
      ),
      body: wide
          ? Row(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
              Expanded(child: main),
              Container(
                width: 260,
                decoration: BoxDecoration(color: context.buku.surface, border: Border(left: BorderSide(color: context.buku.border))),
                child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
                  const SosButton(),
                  const SizedBox(height: 18),
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 24),
                    child: Text(s.t('sos.confirmBody'), textAlign: TextAlign.center, style: Theme.of(context).textTheme.bodySmall),
                  ),
                ]),
              ),
            ])
          : main,
      floatingActionButtonLocation: FloatingActionButtonLocation.centerFloat,
      floatingActionButton: wide ? null : const SosButton(compact: true),
    );
  }
}

class _ShiftCard extends StatelessWidget {
  const _ShiftCard();

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final session = context.watch<DeviceSession>();
    final actions = context.watch<FieldActions>();
    final st = session.guardStatus;
    final shift = st?.shift;
    final now = AppClock.now();
    final clockedIn = actions.clockedIn;
    final inAt = actions.clock?.open == true ? actions.clock!.clockInAt : st?.openAttendance?.clockInAt;
    final doneShift = st?.shiftAttendance?.clockOutAt != null || (actions.clock != null && !actions.clock!.open);
    final outAt = actions.clock?.clockOutAt ?? st?.shiftAttendance?.clockOutAt;

    String shiftText;
    if (shift == null) {
      shiftText = s.t('home.noShift');
    } else if (shift.isRunning(now) || shift.start.difference(now).inHours < 12) {
      shiftText = s.t('home.shiftNow', {'start': hm(shift.start), 'end': hm(shift.end)});
    } else {
      shiftText =
          s.t('home.nextShift', {'day': DateFormat('EEE d MMM', s.lang).format(AppClock.site(shift.start)), 'start': hm(shift.start), 'end': hm(shift.end)});
    }

    final Color tone;
    final String statusText;
    if (clockedIn) {
      tone = context.buku.ok;
      statusText = s.t('home.clockedIn', {'time': inAt != null ? hm(inAt) : ''});
    } else if (doneShift && outAt != null) {
      tone = context.buku.muted;
      statusText = s.t('home.clockedOut', {'time': hm(outAt)});
    } else {
      tone = context.buku.warn;
      statusText = s.t('home.notClockedIn');
    }

    return SectionCard(
      padding: const EdgeInsets.all(20),
      child: Row(children: [
        IconTile(icon: AppIcons.clock, color: tone, size: 48),
        const SizedBox(width: 16),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(shiftText, style: BukuText.mono(context.buku, size: 20, weight: FontWeight.w600)),
            const SizedBox(height: 6),
            Pill(text: statusText, color: tone, dot: true),
          ]),
        ),
        const SizedBox(width: 16),
        if (clockedIn)
          OutlinedButton.icon(
            onPressed: () => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => const ClockScreen(clockOut: true))),
            icon: const Icon(AppIcons.logOut),
            label: Text(s.t('home.clockOut')),
          )
        else
          FilledButton.icon(
            onPressed: () => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => const ClockScreen(clockOut: false))),
            icon: const Icon(AppIcons.logIn),
            label: Text(s.t('home.clockIn')),
          ),
      ]),
    );
  }
}

/// Today's entries as a ledger: time in mono, checkpoint, how it was recorded.
/// Reads the running patrol on the tablet, so it works offline.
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
    return SectionCard(
      padding: EdgeInsets.zero,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(20, 16, 20, 12),
          child: Row(children: [
            Expanded(child: Text(s.t('home.today'), style: Theme.of(context).textTheme.titleMedium)),
            if (p != null)
              Text(s.t('pat.progress', {'a': p.scans.length, 'n': p.route.checkpoints.length}), style: BukuText.mono(c, size: 16, weight: FontWeight.w600)),
          ]),
        ),
        if (scans.isEmpty)
          Padding(padding: const EdgeInsets.fromLTRB(20, 0, 20, 18), child: Text(s.t('home.patrolSub'), style: Theme.of(context).textTheme.bodySmall))
        else
          for (final x in scans)
            Container(
              constraints: const BoxConstraints(minHeight: kMinTouch),
              padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 8),
              decoration: BoxDecoration(border: Border(top: BorderSide(color: c.border))),
              child: Row(children: [
                Text(hm(x.scannedAt), style: BukuText.mono(c, size: 16)),
                const SizedBox(width: 16),
                Expanded(child: Text(nameOf(x.checkpointId), overflow: TextOverflow.ellipsis, style: Theme.of(context).textTheme.bodyMedium)),
                Icon(x.method == 'qr' ? AppIcons.scanQrCode : AppIcons.camera, size: 20, color: c.muted),
              ]),
            ),
      ]),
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
      child: Pill(
        text: s.t(verified ? 'sec.verified' : 'sec.unverified'),
        color: verified ? AppColors.ok : AppColors.warn,
        icon: verified ? AppIcons.shieldCheck : AppIcons.cloudOff,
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
              Text(title, style: const TextStyle(fontWeight: FontWeight.w600, height: 1.35)),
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
            style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600, color: overdue ? c.overdue : c.text),
          ),
        ),
        Icon(AppIcons.chevronRight, color: c.muted),
      ]),
    );
  }
}

class _SosAlertsCard extends StatelessWidget {
  const _SosAlertsCard({required this.alerts, required this.canAck, required this.onOpen});

  final List<SosAlert> alerts;
  final bool canAck;
  final VoidCallback onOpen;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final a = alerts.first;
    final c = context.buku;
    return SectionCard(
      color: c.sos,
      borderColor: c.sos,
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
      onTap: onOpen,
      child: Row(children: [
        Icon(AppIcons.siren, color: c.sosFg, size: 28),
        const SizedBox(width: 14),
        Expanded(
          child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(s.t('sos.alertBy', {'name': a.guardName ?? '—'}), style: TextStyle(color: c.sosFg, fontWeight: FontWeight.w700, fontSize: 16)),
            Text('${hm(a.firedAt)}${alerts.length > 1 ? ' · +${alerts.length - 1}' : ''}', style: BukuText.mono(c, size: 14, color: c.sosFg)),
          ]),
        ),
        FilledButton(
          style: FilledButton.styleFrom(backgroundColor: c.sosFg, foregroundColor: c.sos, minimumSize: const Size(0, kMinTouch)),
          onPressed: onOpen,
          child: Text(canAck ? s.t('sos.ack') : s.t('common.next')),
        ),
      ]),
    );
  }
}
