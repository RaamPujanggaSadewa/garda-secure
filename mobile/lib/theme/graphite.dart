import 'dart:math' as math;

import 'package:flutter/material.dart';

import 'app_theme.dart';

/// Screens that already use the Night Watch · Graphite brand (D-121). Like
/// the web's `GRAPHITE_ROUTES` (web D-106), the brand is rolled
/// out screen by screen: a screen opts in by wrapping its subtree in
/// [GraphiteScope]; every other screen keeps Buku Jaga. Dialogs and sheets
/// opened from inside the scope follow it (routes capture the theme).
class GraphiteScope extends StatelessWidget {
  const GraphiteScope({super.key, required this.child, this.alwaysDark = false});

  final Widget child;

  /// Night Desk screens (D-122) are dark whatever the device setting.
  final bool alwaysDark;

  @override
  Widget build(BuildContext context) {
    final dark = alwaysDark || Theme.of(context).brightness == Brightness.dark;
    return Theme(data: dark ? AppTheme.graphiteDark() : AppTheme.graphiteLight(), child: child);
  }
}

/// Size of the 55 degree cut on the top-right corner of the one filled main
/// action (`--cut-corner` in garda-tokens.css).
const double kCutCorner = 10;

/// Sharp rectangle with its top-right corner cut at 55 degrees: the shape of
/// the single filled main action of a Graphite screen.
class CutCornerBorder extends OutlinedBorder {
  const CutCornerBorder({super.side, this.cut = kCutCorner});

  final double cut;

  // 55 degrees from the top edge: the cut runs [cut] along the top and
  // cut * tan(55) down the right edge.
  double get _down => cut * math.tan(55 * math.pi / 180);

  Path _path(Rect r) => Path()
    ..moveTo(r.left, r.top)
    ..lineTo(r.right - cut, r.top)
    ..lineTo(r.right, r.top + math.min(_down, r.height))
    ..lineTo(r.right, r.bottom)
    ..lineTo(r.left, r.bottom)
    ..close();

  @override
  EdgeInsetsGeometry get dimensions => EdgeInsets.all(side.strokeInset);

  @override
  Path getInnerPath(Rect rect, {TextDirection? textDirection}) => _path(rect.deflate(side.strokeInset));

  @override
  Path getOuterPath(Rect rect, {TextDirection? textDirection}) => _path(rect);

  @override
  void paint(Canvas canvas, Rect rect, {TextDirection? textDirection}) {
    if (side.style == BorderStyle.none || side.width == 0) return;
    canvas.drawPath(_path(rect.deflate(side.width / 2)), side.toPaint());
  }

  @override
  CutCornerBorder copyWith({BorderSide? side, double? cut}) => CutCornerBorder(side: side ?? this.side, cut: cut ?? this.cut);

  @override
  ShapeBorder scale(double t) => CutCornerBorder(side: side.scale(t), cut: cut * t);

  @override
  bool operator ==(Object other) => other is CutCornerBorder && other.side == side && other.cut == cut;

  @override
  int get hashCode => Object.hash(side, cut);
}

/// Style for the one filled main action of a screen: the theme's filled
/// button, with the cut corner on Graphite.
ButtonStyle? mainActionStyle(BukuColors c, {TextStyle? textStyle}) {
  if (!c.graphite) return textStyle == null ? null : FilledButton.styleFrom(textStyle: textStyle);
  return FilledButton.styleFrom(shape: const CutCornerBorder(), textStyle: textStyle);
}

/// A 55 degree parallelogram: the node of the Patrol Line.
class ParallelogramPainter extends CustomPainter {
  const ParallelogramPainter({this.fill, this.stroke, this.strokeWidth = 2});

  final Color? fill;
  final Color? stroke;
  final double strokeWidth;

  static Path pathFor(Size s, {double inset = 0}) {
    final dx = (s.height - 2 * inset) / math.tan(55 * math.pi / 180);
    return Path()
      ..moveTo(inset + dx, inset)
      ..lineTo(s.width - inset, inset)
      ..lineTo(s.width - inset - dx, s.height - inset)
      ..lineTo(inset, s.height - inset)
      ..close();
  }

  @override
  void paint(Canvas canvas, Size size) {
    if (fill != null) canvas.drawPath(pathFor(size), Paint()..color = fill!);
    if (stroke != null) {
      canvas.drawPath(
          pathFor(size, inset: strokeWidth / 2),
          Paint()
            ..color = stroke!
            ..style = PaintingStyle.stroke
            ..strokeWidth = strokeWidth
            ..strokeJoin = StrokeJoin.miter);
    }
  }

  @override
  bool shouldRepaint(ParallelogramPainter old) => old.fill != fill || old.stroke != stroke || old.strokeWidth != strokeWidth;
}

/// Square status mark (Graphite has no round dots).
class StatusSquare extends StatelessWidget {
  const StatusSquare({super.key, required this.color, this.size = 8});

  final Color color;
  final double size;

  @override
  Widget build(BuildContext context) => SizedBox(width: size, height: size, child: ColoredBox(color: color));
}
