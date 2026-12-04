import 'dart:convert';

import 'package:cryptography/dart.dart';
import 'package:flutter/material.dart';

import '../../l10n/strings.dart';
import '../../shared/models/models.dart';
import '../../theme/app_theme.dart';

/// Short local receipt code of a scan: the first 8 hex characters of
/// SHA-256 over the scanned text and the scan time. It is computed on the
/// tablet (works offline) and only lets the guard tell two scans apart; it is
/// not the server's chain hash (D-078).
String scanRef(String code, DateTime at) {
  final bytes = utf8.encode('${code.trim()}|${at.toUtc().toIso8601String()}');
  final h = const DartSha256().hashSync(bytes).bytes;
  return h.take(4).map((b) => b.toRadixString(16).padLeft(2, '0')).join();
}

String _two(int n) => n.toString().padLeft(2, '0');

/// `HH:mm:ss`, the caller passes the time already in the site's zone.
String clockText(DateTime t) => '${_two(t.hour)}:${_two(t.minute)}:${_two(t.second)}';

/// The mono evidence line: time, GPS, short ref. Parts that do not exist
/// (manual check-in has no QR, GPS can be missing) are left out or marked.
String evidenceLine(S s, {required DateTime at, double? lat, double? lng, String? ref}) {
  final gps = lat == null || lng == null ? s.t('scan.noGps') : '${lat.toStringAsFixed(5)}, ${lng.toStringAsFixed(5)}';
  return [clockText(at), gps, if (ref != null) '${s.t('scan.ref')} $ref'].join('  ·  ');
}

/// Scan success: a check that draws once in 200 ms, the checkpoint name, then
/// the mono time, GPS and ref line fades in. With reduced motion (system
/// "remove animations") everything is shown at once.
class ScanSuccessPanel extends StatefulWidget {
  const ScanSuccessPanel({super.key, required this.checkpoint, required this.at, this.lat, this.lng, this.ref, this.manual = false});

  final Checkpoint checkpoint;
  final DateTime at;
  final double? lat;
  final double? lng;
  final String? ref;
  final bool manual;

  static const drawTime = Duration(milliseconds: 200);

  @override
  State<ScanSuccessPanel> createState() => _ScanSuccessPanelState();
}

class _ScanSuccessPanelState extends State<ScanSuccessPanel> with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(vsync: this, duration: ScanSuccessPanel.drawTime);
  bool _started = false;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (_started) return;
    _started = true;
    if (MediaQuery.disableAnimationsOf(context)) {
      _c.value = 1;
    } else {
      _c.forward();
    }
  }

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final line = evidenceLine(s, at: widget.at, lat: widget.manual ? null : widget.lat, lng: widget.manual ? null : widget.lng, ref: widget.ref);
    return Semantics(
      liveRegion: true,
      label: '${s.t('scan.recorded')}: ${widget.checkpoint.name}. $line',
      child: ExcludeSemantics(
        child: Padding(
          padding: const EdgeInsets.fromLTRB(24, 24, 24, 16),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            AnimatedBuilder(
              animation: _c,
              builder: (_, __) => CustomPaint(size: const Size(72, 72), painter: CheckPainter(progress: _c.value, color: c.ok, ring: c.okBg)),
            ),
            const SizedBox(height: 16),
            Text(s.t('scan.recorded'), style: Theme.of(context).textTheme.bodySmall),
            const SizedBox(height: 4),
            Text(widget.checkpoint.name, textAlign: TextAlign.center, style: Theme.of(context).textTheme.titleLarge),
            const SizedBox(height: 12),
            FadeTransition(
              opacity: CurvedAnimation(parent: _c, curve: Curves.easeOut),
              child: Column(children: [
                Text(line, textAlign: TextAlign.center, style: BukuText.mono(c, size: 16)),
                if (widget.manual) ...[const SizedBox(height: 4), Text(s.t('scan.manual'), style: Theme.of(context).textTheme.bodySmall)],
              ]),
            ),
          ]),
        ),
      ),
    );
  }
}

/// A circle with a check mark; [progress] 0..1 draws the check stroke.
class CheckPainter extends CustomPainter {
  const CheckPainter({required this.progress, required this.color, required this.ring});

  final double progress;
  final Color color;
  final Color ring;

  @override
  void paint(Canvas canvas, Size size) {
    final r = size.width / 2;
    canvas.drawCircle(Offset(r, r), r - 1, Paint()..color = ring);
    canvas.drawCircle(
        Offset(r, r),
        r - 1,
        Paint()
          ..color = color
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.5);
    final a = Offset(size.width * 0.30, size.height * 0.52);
    final b = Offset(size.width * 0.44, size.height * 0.66);
    final e = Offset(size.width * 0.72, size.height * 0.37);
    final full = Path()
      ..moveTo(a.dx, a.dy)
      ..lineTo(b.dx, b.dy)
      ..lineTo(e.dx, e.dy);
    final m = full.computeMetrics().first;
    canvas.drawPath(
      m.extractPath(0, m.length * progress.clamp(0, 1)),
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 3.5
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round,
    );
  }

  @override
  bool shouldRepaint(CheckPainter old) => old.progress != progress || old.color != color || old.ring != ring;
}
