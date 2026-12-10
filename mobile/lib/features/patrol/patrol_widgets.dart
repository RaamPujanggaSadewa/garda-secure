import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../../l10n/strings.dart';
import '../../theme/app_theme.dart';
import '../../theme/graphite.dart';
import 'progress.dart';
import '../../core/services/clock.dart';
import '../../theme/app_icons.dart';

/// Wall-clock time `HH:mm` in the site's time zone (MOB-9).
String hhmm(DateTime t) {
  final l = AppClock.site(t);
  return '${l.hour.toString().padLeft(2, '0')}:${l.minute.toString().padLeft(2, '0')}';
}

/// "23 mnt" or "1 j 05 mnt".
String durationText(S s, Duration d) {
  final m = math.max(0, d.inMinutes);
  if (m < 60) return s.t('common.minutes', {'n': m});
  return s.t('pat2.hm', {'h': m ~/ 60, 'm': (m % 60).toString().padLeft(2, '0')});
}

/// Whole minutes left before [due] (rounded up, so "sisa 1 mnt" until it passes).
int minutesLeft(DateTime due, DateTime now) => math.max(0, (due.difference(now).inSeconds / 60).ceil());

/// Whole minutes past [due], at least 1.
int minutesOver(DateTime due, DateTime now) => math.max(1, now.difference(due).inMinutes);

/// Status colour of a checkpoint. Graphite (D-121) keeps colour for what
/// needs attention: a checkpoint scanned on time is neutral gray.
Color statusColor(BukuColors c, CpStatus st) => switch (st) {
      CpStatus.onTime => c.graphite ? c.muted : c.ok,
      CpStatus.late => c.warn,
      CpStatus.overdue => c.overdue,
      CpStatus.missed => c.danger,
      CpStatus.pending => c.muted,
    };

String statusLabel(S s, CpStatus st) => s.t(switch (st) {
      CpStatus.onTime => 'pat.st.on_time',
      CpStatus.late => 'pat.st.late',
      CpStatus.overdue => 'pat.st.overdue',
      CpStatus.missed => 'pat.st.missed',
      CpStatus.pending => 'pat.st.pending',
    });

/// One segment per checkpoint: green on time, amber late, orange overdue,
/// red missed, grey pending; the next checkpoint is brand-tinted.
class SegmentedProgress extends StatelessWidget {
  const SegmentedProgress({super.key, required this.progress, this.height = 12});

  final PatrolProgress progress;
  final double height;

  @override
  Widget build(BuildContext context) {
    final items = progress.items;
    if (items.isEmpty) return SizedBox(height: height);
    if (context.buku.graphite) return PatrolLine(progress: progress);
    return Row(
      children: [
        for (var i = 0; i < items.length; i++) ...[
          if (i > 0) const SizedBox(width: 5),
          Expanded(
            child: Container(
              height: height,
              decoration: BoxDecoration(
                color: _color(context.buku, items[i], i == progress.nextIndex),
                borderRadius: BorderRadius.circular(height / 2),
              ),
            ),
          ),
        ],
      ],
    );
  }

  Color _color(BukuColors c, CheckpointState st, bool next) {
    if (st.status == CpStatus.pending) return next ? c.borderStrong : c.border;
    return statusColor(c, st.status);
  }
}

/// Numbered circle (or check) in front of a checkpoint row.
class CheckpointMarker extends StatelessWidget {
  const CheckpointMarker({super.key, required this.index, required this.state, this.next = false, this.size = 38});

  final int index;
  final CheckpointState state;
  final bool next;
  final double size;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final scanned = state.scanned;
    final color =
        scanned ? statusColor(c, state.status) : (state.status == CpStatus.overdue ? context.buku.overdue : (next ? context.buku.action : context.buku.muted));
    if (c.graphite) {
      // Graphite: a sharp square. Scanned = filled in its status colour (gray
      // when on time); the next checkpoint is outlined in the active colour,
      // the rest outlined in the border colour.
      final edge = scanned ? color : (state.status == CpStatus.overdue ? c.overdue : (next ? c.action : c.borderStrong));
      return Container(
        width: size,
        height: size,
        alignment: Alignment.center,
        decoration: BoxDecoration(color: scanned ? color : c.surface, border: Border.all(color: edge, width: next ? 2.5 : 1.5)),
        child: scanned
            ? Icon(AppIcons.check, color: c.paper, size: size * 0.6)
            : Text('${index + 1}', style: BukuText.mono(c, size: size * 0.4, weight: FontWeight.w600, color: next || state.status == CpStatus.overdue ? edge : c.muted)),
      );
    }
    final filled = scanned || next;
    return Container(
      width: size,
      height: size,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        shape: BoxShape.circle,
        color: filled ? color : context.buku.surface,
        border: Border.all(color: color, width: 2),
      ),
      child: scanned
          ? Icon(AppIcons.check, color: c.paper, size: size * 0.6)
          : Text('${index + 1}', style: TextStyle(fontWeight: FontWeight.w700, fontSize: size * 0.4, color: filled ? c.paper : color)),
    );
  }
}

/// The Patrol Line of the Graphite brand (D-121): one thin line with a 55
/// degree parallelogram node per checkpoint. Scanned on time is neutral gray,
/// late amber, overdue orange, missed red; the next checkpoint is outlined in
/// the active colour (graphite on light, white on dark), the rest outlined in
/// the border colour. The node's shape, not only its colour, tells done from
/// open (filled vs outlined).
class PatrolLine extends StatelessWidget {
  const PatrolLine({super.key, required this.progress, this.nodeHeight = 18});

  final PatrolProgress progress;
  final double nodeHeight;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final items = progress.items;
    final s = S.of(context);
    return Semantics(
      label: s.t('pat.progress', {'a': progress.scanned, 'n': progress.total}),
      excludeSemantics: true,
      child: SizedBox(
        height: nodeHeight + 4,
        child: LayoutBuilder(builder: (context, box) {
          // Nodes shrink on long routes so the line never overflows.
          final slot = box.maxWidth / items.length;
          final w = math.min(nodeHeight * 1.9, slot - 4).clamp(6.0, 40.0);
          return Stack(alignment: Alignment.centerLeft, children: [
            Positioned(left: 0, right: 0, top: (nodeHeight + 4) / 2 - 1, height: 2, child: ColoredBox(color: c.border)),
            Row(children: [
              for (var i = 0; i < items.length; i++)
                SizedBox(
                  width: slot,
                  child: Align(
                    alignment: i == 0 ? Alignment.centerLeft : (i == items.length - 1 ? Alignment.centerRight : Alignment.center),
                    child: CustomPaint(size: Size(w, nodeHeight), painter: _node(c, items[i], i == progress.nextIndex)),
                  ),
                ),
            ]),
          ]);
        }),
      ),
    );
  }

  ParallelogramPainter _node(BukuColors c, CheckpointState st, bool next) {
    if (st.scanned || st.status == CpStatus.missed) return ParallelogramPainter(fill: statusColor(c, st.status));
    if (st.status == CpStatus.overdue) return ParallelogramPainter(fill: c.overdueBg, stroke: c.overdue, strokeWidth: 2.5);
    if (next) return ParallelogramPainter(fill: c.surface, stroke: c.action, strokeWidth: 2.5);
    return ParallelogramPainter(fill: c.surface, stroke: c.borderStrong, strokeWidth: 1.5);
  }
}
