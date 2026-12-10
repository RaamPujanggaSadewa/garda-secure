import 'dart:async';

import 'package:flutter/material.dart';
import 'package:provider/provider.dart';

import '../../core/auth/auth_provider.dart';
import '../../l10n/strings.dart';
import '../../shared/models/models.dart';
import '../../shared/widgets/sos_button.dart';
import '../../shared/widgets/sync_indicator.dart';
import '../../shared/widgets/ui.dart';
import '../../theme/app_theme.dart';
import '../../theme/graphite.dart';
import '../../theme/night_desk.dart';
import '../field_actions.dart';
import 'manual_checkin_sheet.dart';
import 'patrol_widgets.dart';
import 'progress.dart';
import 'scan_success.dart';
import 'scanner_screen.dart';
import '../../core/services/location_service.dart';
import '../../core/services/clock.dart';
import '../../theme/app_icons.dart';

/// The running patrol, tuned for a guard walking with the tablet: one big
/// "next checkpoint" card with the scan button, progress, and the route list.
class ActivePatrolView extends StatefulWidget {
  const ActivePatrolView({super.key, required this.patrol, required this.onEnd});

  final ActivePatrol patrol;

  /// Ends the patrol (finished or abandoned); the parent shows the outcome.
  final Future<void> Function({required bool abandoned}) onEnd;

  @override
  State<ActivePatrolView> createState() => _ActivePatrolViewState();
}

class _ActivePatrolViewState extends State<ActivePatrolView> {
  Timer? _tick;
  final _scaffold = GlobalKey<ScaffoldState>();
  PersistentBottomSheetController? _receipt;
  Timer? _receiptTimer;

  @override
  void initState() {
    super.initState();
    // Countdowns and overdue states move with the clock.
    _tick = Timer.periodic(const Duration(seconds: 15), (_) {
      if (mounted) setState(() {});
    });
  }

  @override
  void dispose() {
    _tick?.cancel();
    _receiptTimer?.cancel();
    super.dispose();
  }

  void _closeReceipt() {
    _receiptTimer?.cancel();
    final r = _receipt;
    _receipt = null;
    try {
      r?.close();
    } catch (_) {}
  }

  void _touch() => context.read<DeviceSession>().touch();

  /// Yes/no dialog with large buttons; true when the guard confirms.
  Future<bool> _confirm({required Widget icon, required String title, required String body, required String no, required String yes, Color? yesColor}) async {
    final res = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        icon: icon,
        title: Text(title, textAlign: TextAlign.center),
        content: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 420),
          child: Text(body, textAlign: TextAlign.center, style: BukuText.ui(context.buku, size: 16, height: 1.45, color: context.buku.muted)),
        ),
        actionsPadding: const EdgeInsets.fromLTRB(20, 4, 20, 20),
        actions: [
          Row(children: [
            Expanded(child: OutlinedButton(onPressed: () => Navigator.pop(ctx, false), child: Text(no, textAlign: TextAlign.center))),
            const SizedBox(width: 12),
            Expanded(
              child: FilledButton(
                style: yesColor == null ? null : FilledButton.styleFrom(backgroundColor: yesColor, foregroundColor: context.buku.paper),
                onPressed: () => Navigator.pop(ctx, true),
                child: Text(yes, textAlign: TextAlign.center),
              ),
            ),
          ]),
        ],
      ),
    );
    return res == true;
  }

  Future<void> _scan() async {
    _touch();
    _closeReceipt();
    final res = await Navigator.of(context).push<ScanResult>(MaterialPageRoute(builder: (_) => const ScannerScreen(), fullscreenDialog: true));
    if (!mounted || res == null) return;
    if (res.manual) return _manual();
    await _recorded(res.checkpoint, fix: res.fix, code: res.code);
  }

  Future<void> _manual([Checkpoint? initial]) async {
    final cp = await showManualCheckIn(context, initial: initial);
    if (!mounted) return;
    await _recorded(cp, manual: true);
  }

  Future<void> _recorded(Checkpoint? cp, {Fix? fix, String? code, bool manual = false}) async {
    if (cp == null) return;
    final s = S.of(context);
    final p = context.read<FieldActions>().patrol;
    final scan = p?.scans.where((x) => x.checkpointId == cp.id).firstOrNull;
    if (scan != null) {
      final at = AppClock.site(scan.scannedAt);
      // Not modal: the SOS control and the rest of the screen stay usable, and
      // the finish prompt below is not held up. It closes itself after 6 s.
      _receiptTimer?.cancel();
      _receipt = _scaffold.currentState?.showBottomSheet(
        constraints: const BoxConstraints(maxWidth: 560),
        (ctx) => SafeArea(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            ScanSuccessPanel(checkpoint: cp, at: at, lat: fix?.lat, lng: fix?.lng, ref: code == null ? null : scanRef(code, scan.scannedAt), manual: manual),
            Padding(
              padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
              child: SizedBox(width: double.infinity, child: FilledButton(onPressed: _closeReceipt, child: Text(s.t('common.next')))),
            ),
          ]),
        ),
      );
      _receiptTimer = Timer(const Duration(seconds: 6), _closeReceipt);
      if (!mounted) return;
    } else {
      showMessage(context, s.t('pat.scanned', {'name': cp.name}));
    }
    if (p == null || p.progress(AppClock.now()).next != null) return;
    // Last checkpoint: offer to finish right away.
    final finish = await _confirm(
      icon: Icon(AppIcons.circleCheck, color: context.buku.ok, size: 44),
      title: s.t('pat2.allDone'),
      body: s.t('pat2.allDonePrompt'),
      no: s.t('pat2.later'),
      yes: s.t('pat.finish'),
    );
    if (finish && mounted) await widget.onEnd(abandoned: false);
  }

  Future<void> _finish(PatrolProgress progress) async {
    _touch();
    final left = progress.total - progress.scanned;
    if (left > 0) {
      final s = S.of(context);
      final ok = await _confirm(
        icon: Icon(AppIcons.flag, color: context.buku.overdue, size: 40),
        title: s.t('pat2.finishTitle'),
        body: s.t('pat2.finishLeft', {'n': left}),
        no: s.t('pat2.keepGoing'),
        yes: s.t('pat2.finishYes'),
      );
      if (!ok || !mounted) return;
    }
    await widget.onEnd(abandoned: false);
  }

  Future<void> _abandon() async {
    _touch();
    final s = S.of(context);
    final ok = await _confirm(
      icon: Icon(AppIcons.circleX, color: context.buku.danger, size: 40),
      title: s.t('pat2.abandonTitle'),
      body: s.t('pat2.abandonBody'),
      no: s.t('pat2.keepGoing'),
      yes: s.t('pat2.abandonYes'),
      yesColor: context.buku.danger,
    );
    if (ok && mounted) await widget.onEnd(abandoned: true);
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final now = AppClock.now();
    final patrol = widget.patrol;
    final progress = patrol.progress(now);
    final allDone = progress.next == null;

    final header = _ProgressHeader(patrol: patrol, progress: progress, now: now);
    final next = allDone
        ? _AllDoneCard(onFinish: () => _finish(progress))
        : _NextCard(progress: progress, now: now, onScan: _scan, onManual: () => _manual(progress.next!.checkpoint));

    return Scaffold(
      key: _scaffold,
      backgroundColor: context.buku.paper,
      appBar: AppBar(
        backgroundColor: Nd.shell,
        toolbarHeight: 68,
        shape: const Border(bottom: BorderSide(color: Nd.hair2)),
        title: Row(children: [
          if (MediaQuery.sizeOf(context).width >= 600) ...[CutTag(s.t('nd.live')), const SizedBox(width: 14)],
          Flexible(
              child: Text(patrol.route.name,
                  overflow: TextOverflow.ellipsis,
                  style: BukuText.ui(context.buku, size: MediaQuery.sizeOf(context).width < 600 ? 17 : 20, weight: FontWeight.w600, heading: true))),
        ]),
        actions: [
          const Center(child: SyncIndicator()),
          PopupMenuButton<String>(
            tooltip: '',
            icon: const Icon(AppIcons.ellipsisVertical),
            onOpened: _touch,
            onSelected: (v) {
              if (v == 'abandon') _abandon();
            },
            itemBuilder: (_) => [
              PopupMenuItem(
                value: 'abandon',
                height: 52,
                child: Row(children: [
                  Icon(AppIcons.circleX, color: context.buku.danger),
                  const SizedBox(width: 12),
                  Text(s.t('pat.abandon'), style: BukuText.ui(context.buku, color: context.buku.danger, weight: FontWeight.w600)),
                ]),
              ),
            ],
          ),
          const SizedBox(width: 4),
        ],
      ),
      body: LayoutBuilder(
        builder: (context, c) {
          if (c.maxWidth >= 900) {
            return Padding(
              padding: const EdgeInsets.fromLTRB(24, 20, 24, 20),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Expanded(
                    flex: 5,
                    child: ListView(children: [header, const SizedBox(height: 16), next]),
                  ),
                  const SizedBox(width: 20),
                  Expanded(flex: 6, child: _CheckpointList(progress: progress, now: now, scroll: true)),
                ],
              ),
            );
          }
          return ListView(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 24),
            children: [header, const SizedBox(height: 14), next, const SizedBox(height: 14), _CheckpointList(progress: progress, now: now, scroll: false)],
          );
        },
      ),
      bottomNavigationBar: _BottomBar(allDone: allDone, onFinish: () => _finish(progress)),
    );
  }
}

class _ProgressHeader extends StatelessWidget {
  const _ProgressHeader({required this.patrol, required this.progress, required this.now});

  final ActivePatrol patrol;
  final PatrolProgress progress;
  final DateTime now;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    return NdCard(
      padding: const EdgeInsets.fromLTRB(20, 18, 20, 18),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(children: [
            Expanded(child: NdLabel(s.t('pat2.progressLabel'))),
            Text(s.t('pat2.startedAt', {'time': hhmm(patrol.startedAt)}), style: BukuText.ui(c, size: 14, color: c.muted)),
          ]),
          const SizedBox(height: 10),
          Row(crossAxisAlignment: CrossAxisAlignment.end, children: [
            Text.rich(TextSpan(children: [
              TextSpan(text: '${progress.scanned}', style: BukuText.mono(c, size: 44, weight: FontWeight.w600, color: c.text)),
              TextSpan(text: ' / ${progress.total}', style: BukuText.mono(c, size: 24, weight: FontWeight.w400, color: c.muted)),
            ])),
            const SizedBox(width: 12),
            Expanded(
              child: Padding(
                padding: const EdgeInsets.only(bottom: 6),
                child: Row(mainAxisAlignment: MainAxisAlignment.end, children: [
                  Icon(AppIcons.timer, size: 18, color: c.muted),
                  const SizedBox(width: 6),
                  Flexible(
                    child: Text(s.t('pat2.elapsed', {'t': durationText(s, now.difference(patrol.startedAt))}),
                        overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 16, weight: FontWeight.w600)),
                  ),
                ]),
              ),
            ),
          ]),
          const SizedBox(height: 18),
          PatrolLineBig(
            progress: progress,
            labels: true,
            timeOf: (st) => st.scannedAt != null ? hhmm(st.scannedAt!) : (st.dueAt != null ? hhmm(st.dueAt!) : '—'),
          ),
        ],
      ),
    );
  }
}

class _NextCard extends StatelessWidget {
  const _NextCard({required this.progress, required this.now, required this.onScan, required this.onManual});

  final PatrolProgress progress;
  final DateTime now;
  final VoidCallback onScan;
  final VoidCallback onManual;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final st = progress.next!;
    final due = st.dueAt;
    final overdue = st.status == CpStatus.overdue;
    final left = due == null ? null : minutesLeft(due, now);
    final soon = !overdue && left != null && left <= 3;

    final Tone dueTone = overdue ? Tone.bad : (soon ? Tone.warn : Tone.mute);
    final String dueText = due == null
        ? s.t('pat2.noSla')
        : overdue
            ? s.t('pat.overdue', {'n': minutesOver(due, now)})
            : s.t('pat.dueIn', {'n': left});

    final c = context.buku;
    return Container(
      decoration: BoxDecoration(
        color: c.surface,
        border: Border(
          top: const BorderSide(color: Nd.hair2),
          right: const BorderSide(color: Nd.hair2),
          bottom: const BorderSide(color: Nd.hair2),
          left: BorderSide(color: overdue ? toneColors(Tone.bad).fg : Colors.white, width: 3),
        ),
      ),
      padding: const EdgeInsets.fromLTRB(22, 20, 22, 22),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Row(
            children: [
              CutTag(s.t('pat.next')),
              const SizedBox(width: 12),
              Flexible(
                child: NdLabel(s.t('pat2.nextOf', {'i': progress.nextIndex! + 1, 'n': progress.total})),
              ),
            ],
          ),
          const SizedBox(height: 16),
          Text(st.checkpoint.name,
              style:
                  BukuText.ui(c, size: MediaQuery.sizeOf(context).width < 600 ? 28 : 34, weight: FontWeight.w700, spacing: -0.5, height: 1.1, heading: true)),
          const SizedBox(height: 14),
          Wrap(
            spacing: 12,
            runSpacing: 8,
            crossAxisAlignment: WrapCrossAlignment.center,
            children: [
              StatusBadge(dueText, tone: dueTone, size: 16),
              if (due != null) Text(s.t('pat.due', {'time': hhmm(due)}), style: BukuText.mono(c, size: 15, color: c.muted)),
            ],
          ),
          const SizedBox(height: 22),
          SizedBox(
            height: 76,
            child: FilledButton.icon(
              onPressed: onScan,
              // The screen's one main action: cut corner on Graphite.
              style: FilledButton.styleFrom(
                textStyle: BukuText.ui(context.buku, size: 22, weight: FontWeight.w700, heading: true),
                shape: context.buku.graphite ? const CutCornerBorder() : RoundedRectangleBorder(borderRadius: BorderRadius.circular(16)),
              ),
              icon: const Icon(AppIcons.scanQrCode, size: 32),
              label: Text(s.t('pat.scan')),
            ),
          ),
          const SizedBox(height: 12),
          SizedBox(
            height: 56,
            child: OutlinedButton.icon(
              onPressed: onManual,
              style: OutlinedButton.styleFrom(side: const BorderSide(color: Nd.faint)),
              icon: const Icon(AppIcons.camera),
              label: Text(s.t('pat.manual')),
            ),
          ),
        ],
      ),
    );
  }
}

class _AllDoneCard extends StatelessWidget {
  const _AllDoneCard({required this.onFinish});

  final VoidCallback onFinish;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    return SectionCard(
      padding: const EdgeInsets.all(22),
      color: context.buku.okBg,
      borderColor: context.buku.ok.withValues(alpha: 0.45),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Icon(AppIcons.circleCheck, color: context.buku.ok, size: 56),
          const SizedBox(height: 12),
          Text(s.t('pat2.allDone'), textAlign: TextAlign.center, style: BukuText.ui(context.buku, size: 24, weight: FontWeight.w700, heading: true)),
          const SizedBox(height: 6),
          Text(s.t('pat2.allDoneSub'), textAlign: TextAlign.center, style: Theme.of(context).textTheme.bodyMedium?.copyWith(color: context.buku.muted)),
          const SizedBox(height: 20),
          SizedBox(
            height: 64,
            child: FilledButton.icon(
              onPressed: onFinish,
              style: mainActionStyle(context.buku, textStyle: BukuText.ui(context.buku, size: 19, weight: FontWeight.w700, heading: true)),
              icon: const Icon(AppIcons.flag, size: 26),
              label: Text(s.t('pat.finish')),
            ),
          ),
        ],
      ),
    );
  }
}

class _CheckpointList extends StatelessWidget {
  const _CheckpointList({required this.progress, required this.now, required this.scroll});

  final PatrolProgress progress;
  final DateTime now;
  final bool scroll;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final rows = [
      for (var i = 0; i < progress.items.length; i++) _CheckpointRow(index: i, state: progress.items[i], next: i == progress.nextIndex, now: now),
    ];
    final title = Padding(
      padding: const EdgeInsets.fromLTRB(20, 16, 20, 14),
      child: Row(
        children: [
          Expanded(child: Text(s.t('pat2.checkpoints'), style: BukuText.ui(context.buku, size: 18, weight: FontWeight.w600, heading: true))),
          Text(s.t('pat.points', {'n': progress.total}), style: BukuText.mono(context.buku, size: 14, color: context.buku.muted)),
        ],
      ),
    );
    return NdCard(
      padding: EdgeInsets.zero,
      child: Column(
        mainAxisSize: scroll ? MainAxisSize.max : MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          title,
          const Divider(),
          if (scroll)
            Expanded(child: ListView.separated(itemCount: rows.length, itemBuilder: (_, i) => rows[i], separatorBuilder: (_, __) => const Divider()))
          else
            for (var i = 0; i < rows.length; i++) ...[if (i > 0) const Divider(), rows[i]],
        ],
      ),
    );
  }
}

class _CheckpointRow extends StatelessWidget {
  const _CheckpointRow({required this.index, required this.state, required this.next, required this.now});

  final int index;
  final CheckpointState state;
  final bool next;
  final DateTime now;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final due = state.dueAt;
    final overdue = state.status == CpStatus.overdue;
    final parts = <String>[
      if (state.scannedAt != null) s.t('pat.scannedAt', {'time': hhmm(state.scannedAt!)}),
      if (due != null) s.t('pat.due', {'time': hhmm(due)}) else if (!state.scanned) s.t('pat2.noSla'),
      if (overdue && due != null) s.t('pat.overdue', {'n': minutesOver(due, now)}),
    ];
    final c = context.buku;
    final pills = <Widget>[
      if (state.method == 'manual') CutTag(s.t('pat2.manualBadge'), light: false, size: 11),
      StatusBadge(statusLabel(s, state.status), tone: state.scanned && state.status == CpStatus.onTime ? Tone.ok : toneOf(state.status)),
    ];
    return LayoutBuilder(builder: (context, box) {
      // Narrow screens put the status under the name so names don't wrap.
      final narrow = box.maxWidth < 480;
      return Container(
        decoration: BoxDecoration(
          color: next ? Nd.raised : null,
          border: Border(left: BorderSide(color: next ? (overdue ? toneColors(Tone.bad).fg : Colors.white) : Colors.transparent, width: 3)),
        ),
        padding: const EdgeInsets.fromLTRB(15, 14, 18, 14),
        constraints: const BoxConstraints(minHeight: 72),
        child: Row(
          children: [
            SizedBox(
              width: 34,
              child: Text((index + 1).clamp(0, 99).toString().padLeft(2, '0'), style: BukuText.mono(c, size: 15, weight: FontWeight.w600, color: next ? c.text : c.muted)),
            ),
            CustomPaint(
              size: const Size(22, 18),
              painter: ParallelogramPainter(
                fill: state.scanned ? (state.status == CpStatus.late ? toneColors(Tone.warn).fg : Nd.scanned) : (next ? c.paper : null),
                stroke: state.scanned ? null : (next ? Colors.white : Nd.faint),
                strokeWidth: next ? 2 : 1.5,
              ),
            ),
            const SizedBox(width: 14),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(state.checkpoint.name, style: BukuText.ui(context.buku, size: 16.5, weight: next ? FontWeight.w700 : FontWeight.w600)),
                  const SizedBox(height: 3),
                  Text(
                    parts.join(' · '),
                    style: BukuText.ui(c, size: 14, color: overdue ? toneColors(Tone.bad).fg : c.muted, weight: overdue ? FontWeight.w600 : FontWeight.w400),
                  ),
                  if (narrow) ...[
                    const SizedBox(height: 8),
                    Wrap(spacing: 6, runSpacing: 6, children: pills),
                  ],
                ],
              ),
            ),
            if (!narrow)
              for (final p in pills) ...[const SizedBox(width: 6), p],
          ],
        ),
      );
    });
  }
}

class _BottomBar extends StatelessWidget {
  const _BottomBar({required this.allDone, required this.onFinish});

  final bool allDone;
  final VoidCallback onFinish;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final finish = allDone
        ? FilledButton.icon(
            onPressed: onFinish,
            style: mainActionStyle(context.buku),
            icon: const Icon(AppIcons.flag),
            label: Text(s.t('pat.finish')),
          )
        : OutlinedButton.icon(onPressed: onFinish, icon: const Icon(AppIcons.flag), label: Text(s.t('pat.finish')));
    return PatrolBottomBar(action: finish);
  }
}

/// Bottom bar of the patrol screens: SOS always within reach, plus an
/// optional main action on the right.
class PatrolBottomBar extends StatelessWidget {
  const PatrolBottomBar({super.key, this.action});

  final Widget? action;

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final hint = Text(s.t('sos.hold'), style: BukuText.ui(context.buku, size: 14, color: context.buku.muted, weight: FontWeight.w500));
    return Material(
      color: context.buku.graphite ? Nd.shell : context.buku.surface,
      shape: Border(top: BorderSide(color: context.buku.graphite ? Nd.hair2 : context.buku.border)),
      child: SafeArea(
        top: false,
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 10, 20, 10),
          child: LayoutBuilder(
            builder: (context, c) {
              final wide = c.maxWidth >= 700;
              return Row(
                children: [
                  const SosButton(compact: true),
                  const SizedBox(width: 12),
                  if (action == null)
                    Expanded(child: hint)
                  else if (wide) ...[
                    hint,
                    const Spacer(),
                    SizedBox(width: 340, height: 56, child: action),
                  ] else
                    Expanded(child: SizedBox(height: 56, child: action)),
                ],
              );
            },
          ),
        ),
      ),
    );
  }
}
