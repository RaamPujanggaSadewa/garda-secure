import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../features/patrol/progress.dart';
import 'app_theme.dart';
import 'graphite.dart';

/// "Night Desk" pieces of the Night Watch · Graphite design system
/// (garda-design: index.html, brand.html "Graphic language"), sized for the
/// guard tablet (D-122). Always dark: the tablet screens that use them are
/// wrapped in `GraphiteScope(alwaysDark: true)`.
class Nd {
  /// Graphite 950: the shell (top bar, side rail).
  static const shell = Color(0xFF16191E);

  /// Graphite 800: raised elements (selected row, key pressed).
  static const raised = Color(0xFF2D323A);

  /// Graphite 700: dashed "still to do" segments.
  static const line = Color(0xFF3A404A);

  /// Slate 300: scanned on time.
  static const scanned = Color(0xFFBCC1C9);

  /// Slate 500: faint text and outlines (decorative only, below 4.5:1).
  static const faint = Color(0xFF686F7B);

  /// Hairline: Frost at 6 %.
  static const hair = Color(0x0FE2E9F1);

  /// Hairline on cards: Frost at 8 %.
  static const hair2 = Color(0x14E2E9F1);
}

/// Status tone of a badge (`.badge` in the dashboard): a square dot, a word,
/// a tinted background.
enum Tone { ok, warn, bad, mute, live }

({Color fg, Color bg}) toneColors(Tone t) => switch (t) {
      Tone.ok => (fg: const Color(0xFF5BD08E), bg: const Color(0x2412A150)),
      Tone.warn => (fg: const Color(0xFFF5B547), bg: const Color(0x24E59A0B)),
      Tone.bad => (fg: const Color(0xFFFF7A7C), bg: const Color(0x29E5383B)),
      Tone.mute => (fg: const Color(0xFFBCC1C9), bg: const Color(0x248A93A6)),
      Tone.live => (fg: const Color(0xFFFFFFFF), bg: const Color(0x1FFFFFFF)),
    };

Tone toneOf(CpStatus s) => switch (s) {
      CpStatus.onTime => Tone.mute,
      CpStatus.late => Tone.warn,
      CpStatus.overdue => Tone.bad,
      CpStatus.missed => Tone.bad,
      CpStatus.pending => Tone.mute,
    };

class StatusBadge extends StatelessWidget {
  const StatusBadge(this.text, {super.key, required this.tone, this.size = 14});

  final String text;
  final Tone tone;
  final double size;

  @override
  Widget build(BuildContext context) {
    final t = toneColors(tone);
    return Container(
      padding: EdgeInsets.symmetric(horizontal: size * 0.6, vertical: size * 0.3),
      color: t.bg,
      child: Row(mainAxisSize: MainAxisSize.min, children: [
        StatusSquare(color: t.fg, size: size * 0.45),
        SizedBox(width: size * 0.45),
        Flexible(child: Text(text, overflow: TextOverflow.ellipsis, style: BukuText.ui(context.buku, size: size, weight: FontWeight.w600, color: t.fg))),
      ]),
    );
  }
}

/// Parallelogram label (`Cut Tag`): eyebrows such as LIVE or RONDE 02.
class CutTag extends StatelessWidget {
  const CutTag(this.text, {super.key, this.light = true, this.size = 13});

  final String text;

  /// White tag with graphite text (live); otherwise Graphite 700 with Frost.
  final bool light;
  final double size;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final h = size * 1.9;
    final skew = h / math.tan(55 * math.pi / 180);
    return CustomPaint(
      painter: ParallelogramPainter(fill: light ? Colors.white : Nd.line),
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: skew + 6),
        child: SizedBox(
          height: h,
          child: Align(
            widthFactor: 1,
            child: Text(text.toUpperCase(),
                style: BukuText.mono(c, size: size, weight: FontWeight.w600, color: light ? Nd.shell : c.text).copyWith(letterSpacing: 0.8)),
          ),
        ),
      ),
    );
  }
}

/// Uppercase label with wide tracking (`t-label`).
class NdLabel extends StatelessWidget {
  const NdLabel(this.text, {super.key, this.color, this.size = 13});

  final String text;
  final Color? color;
  final double size;

  @override
  Widget build(BuildContext context) =>
      Text(text.toUpperCase(), style: BukuText.ui(context.buku, size: size, weight: FontWeight.w600, color: color ?? context.buku.muted, spacing: 0.9));
}

/// Flat card: Graphite 900 with a Frost hairline.
class NdCard extends StatelessWidget {
  const NdCard({super.key, required this.child, this.padding = const EdgeInsets.all(20), this.color, this.border});

  final Widget child;
  final EdgeInsets padding;
  final Color? color;
  final Color? border;

  @override
  Widget build(BuildContext context) => Container(
        padding: padding,
        decoration: BoxDecoration(color: color ?? context.buku.surface, border: Border.all(color: border ?? Nd.hair2)),
        child: child,
      );
}

/// Number tile (`.kpi`): a label, a big mono value, a small line under it.
class NdKpi extends StatelessWidget {
  const NdKpi({super.key, required this.label, required this.value, this.sub, this.valueColor, this.trailing});

  final String label;
  final String value;
  final String? sub;
  final Color? valueColor;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    return NdCard(
      padding: const EdgeInsets.fromLTRB(20, 16, 20, 16),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(children: [Expanded(child: NdLabel(label)), if (trailing != null) trailing!]),
        const SizedBox(height: 12),
        Text(value, maxLines: 1, overflow: TextOverflow.ellipsis, style: BukuText.mono(c, size: 30, weight: FontWeight.w600, color: valueColor ?? c.text)),
        if (sub != null) ...[
          const SizedBox(height: 2),
          Text(sub!, maxLines: 2, overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 14, color: c.muted)),
        ],
      ]),
    );
  }
}

/// 55 degree hairlines at low opacity (`Cut Texture`), behind a band.
class CutTexture extends StatelessWidget {
  const CutTexture({super.key, required this.child, this.color = Nd.shell, this.opacity = 0.06, this.gap = 22});

  final Widget child;
  final Color color;
  final double opacity;
  final double gap;

  @override
  Widget build(BuildContext context) => CustomPaint(painter: _CutTexturePainter(color, opacity, gap), child: child);
}

class _CutTexturePainter extends CustomPainter {
  _CutTexturePainter(this.color, this.opacity, this.gap);

  final Color color;
  final double opacity;
  final double gap;

  @override
  void paint(Canvas canvas, Size size) {
    canvas.drawRect(Offset.zero & size, Paint()..color = color);
    final p = Paint()
      ..color = const Color(0xFFE2E9F1).withValues(alpha: opacity)
      ..strokeWidth = 2;
    final run = size.height / math.tan(55 * math.pi / 180);
    for (var x = -run; x < size.width + run; x += gap) {
      canvas.drawLine(Offset(x, size.height), Offset(x + run, 0), p);
    }
  }

  @override
  bool shouldRepaint(_CutTexturePainter o) => o.color != color || o.opacity != opacity || o.gap != gap;
}

/// The Patrol Line at tablet scale (`.pl` in the dashboard): slanted nodes
/// joined by a bar. Scanned on time Slate 300, late amber, missed red, the
/// current checkpoint a white outline with a halo, the rest outlined; solid
/// bar behind, dashed bar ahead. With [labels], each node gets its number,
/// name and time underneath.
class PatrolLineBig extends StatelessWidget {
  const PatrolLineBig({super.key, required this.progress, this.labels = false, this.nodeHeight = 26, this.timeOf});

  final PatrolProgress progress;
  final bool labels;
  final double nodeHeight;

  /// Text under a node (scan time or due time).
  final String Function(CheckpointState s)? timeOf;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final items = progress.items;
    if (items.isEmpty) return const SizedBox.shrink();
    return LayoutBuilder(builder: (context, box) {
      final slot = box.maxWidth / items.length;
      final nodeW = nodeHeight * 0.62;
      // Names need room: on a phone the list below the line carries them.
      final names = slot >= 90;
      return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        SizedBox(
          height: nodeHeight + 12,
          child: CustomPaint(painter: _LinePainter(progress: progress, slot: slot, nodeW: nodeW, nodeH: nodeHeight)),
        ),
        if (labels) ...[
          const SizedBox(height: 10),
          Row(children: [
            for (var i = 0; i < items.length; i++)
              SizedBox(
                width: slot,
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 4),
                  child: Column(children: [
                    Text('${i + 1}'.padLeft(2, '0'),
                        style: BukuText.mono(c, size: 13, weight: FontWeight.w600, color: i == progress.nextIndex ? Colors.white : c.muted)),
                    if (names) ...[
                      const SizedBox(height: 2),
                      Text(items[i].checkpoint.name,
                          maxLines: 2,
                          textAlign: TextAlign.center,
                          overflow: TextOverflow.ellipsis,
                          style: BukuText.ui(c,
                              size: 14,
                              weight: i == progress.nextIndex ? FontWeight.w600 : FontWeight.w400,
                              color: i == progress.nextIndex ? c.text : c.muted,
                              height: 1.2)),
                    ],
                    if (timeOf != null) ...[
                      const SizedBox(height: 2),
                      Text(timeOf!(items[i]), style: BukuText.mono(c, size: 13, weight: FontWeight.w400, color: _labelColor(c, items[i]))),
                    ],
                  ]),
                ),
              ),
          ]),
        ],
      ]);
    });
  }

  Color _labelColor(BukuColors c, CheckpointState s) => switch (s.status) {
        CpStatus.late || CpStatus.overdue => toneColors(Tone.warn).fg,
        CpStatus.missed => toneColors(Tone.bad).fg,
        _ => c.muted,
      };
}

class _LinePainter extends CustomPainter {
  _LinePainter({required this.progress, required this.slot, required this.nodeW, required this.nodeH});

  final PatrolProgress progress;
  final double slot, nodeW, nodeH;

  static const late = Color(0xFFF5B547);
  static const overdue = Color(0xFFF08A4B);
  static const missed = Color(0xFFFF4D50);

  @override
  void paint(Canvas canvas, Size size) {
    final items = progress.items;
    final cy = size.height / 2;
    double cx(int i) => slot * i + slot / 2;
    // Bar: solid up to the last scanned node, dashed after.
    final lastDone = items.lastIndexWhere((s) => s.scanned);
    final solid = Paint()
      ..color = Nd.scanned
      ..strokeWidth = 2;
    final dash = Paint()
      ..color = Nd.line
      ..strokeWidth = 2;
    for (var i = 0; i < items.length - 1; i++) {
      final a = cx(i), b = cx(i + 1);
      if (i < lastDone) {
        canvas.drawLine(Offset(a, cy), Offset(b, cy), solid);
      } else {
        for (var x = a; x < b; x += 9) {
          canvas.drawLine(Offset(x, cy), Offset(math.min(x + 5, b), cy), dash);
        }
      }
    }
    for (var i = 0; i < items.length; i++) {
      final s = items[i];
      final current = i == progress.nextIndex;
      final h = current ? nodeH + 6 : nodeH;
      final w = current ? nodeW + 4 : nodeW;
      final r = Rect.fromCenter(center: Offset(cx(i), cy), width: w + h * 0.7, height: h);
      canvas.save();
      canvas.translate(r.left, r.top);
      final sz = r.size;
      if (current) {
        canvas.drawPath(ParallelogramPainter.pathFor(Size(sz.width + 8, sz.height + 8)).shift(const Offset(-4, -4)), Paint()..color = const Color(0x24FFFFFF));
        const ParallelogramPainter(fill: Color(0xFF16191E), stroke: Colors.white, strokeWidth: 2.5).paint(canvas, sz);
      } else if (s.scanned) {
        ParallelogramPainter(fill: s.status == CpStatus.late ? late : Nd.scanned).paint(canvas, sz);
      } else if (s.status == CpStatus.missed) {
        const ParallelogramPainter(fill: missed).paint(canvas, sz);
      } else if (s.status == CpStatus.overdue) {
        const ParallelogramPainter(fill: Color(0xFF16191E), stroke: overdue, strokeWidth: 2).paint(canvas, sz);
      } else {
        const ParallelogramPainter(fill: Color(0xFF16191E), stroke: Nd.faint, strokeWidth: 1.5).paint(canvas, sz);
      }
      canvas.restore();
    }
  }

  @override
  bool shouldRepaint(_LinePainter o) => true;
}

/// Triangle bullet (`Notch Marker`) for ledger rows.
class NotchMarker extends StatelessWidget {
  const NotchMarker({super.key, this.color = Nd.scanned, this.size = 9});

  final Color color;
  final double size;

  @override
  Widget build(BuildContext context) => CustomPaint(size: Size(size, size * 1.2), painter: _NotchPainter(color));
}

class _NotchPainter extends CustomPainter {
  _NotchPainter(this.color);

  final Color color;

  @override
  void paint(Canvas canvas, Size s) => canvas.drawPath(
      Path()
        ..moveTo(0, 0)
        ..lineTo(s.width, s.height / 2)
        ..lineTo(0, s.height)
        ..close(),
      Paint()..color = color);

  @override
  bool shouldRepaint(_NotchPainter o) => o.color != color;
}

/// The site's local time in big mono figures, for headers.
class NdClock extends StatefulWidget {
  const NdClock({super.key, required this.now, this.date, this.size = 26});

  /// Reads the current site time.
  final DateTime Function() now;

  /// Formats the date line under the time, or null for none.
  final String Function(DateTime)? date;
  final double size;

  @override
  State<NdClock> createState() => _NdClockState();
}

class _NdClockState extends State<NdClock> {
  late final Timer _t = Timer.periodic(const Duration(seconds: 15), (_) => setState(() {}));

  @override
  void dispose() {
    _t.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final now = widget.now();
    String two(int n) => n.toString().padLeft(2, '0');
    return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.end, children: [
      Text('${two(now.hour)}:${two(now.minute)}', style: BukuText.mono(c, size: widget.size, weight: FontWeight.w600, color: c.text)),
      if (widget.date != null) Text(widget.date!(now), style: BukuText.ui(c, size: 13, color: c.muted)),
    ]);
  }
}
