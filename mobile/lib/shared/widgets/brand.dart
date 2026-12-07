import 'package:flutter/material.dart';

import '../../theme/app_theme.dart';

/// App mark: a single-colour ledger seal (square, radius 10, an inner ring and
/// a mono "G"), same idea as the web mark. No gradient, no shadow, no image.
class BrandMark extends StatelessWidget {
  const BrandMark({super.key, this.size = 44, this.onDark = false});

  final double size;

  /// Draw paper on ink even in the light theme (for the dark lock backdrop).
  final bool onDark;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final fill = onDark ? BukuColors.dark.action : c.action;
    final fg = onDark ? BukuColors.dark.actionFg : c.actionFg;
    return ExcludeSemantics(
      child: Container(
        width: size,
        height: size,
        alignment: Alignment.center,
        decoration: BoxDecoration(color: fill, borderRadius: BorderRadius.circular(BukuRadius.card)),
        child: Container(
          width: size * 0.72,
          height: size * 0.72,
          alignment: Alignment.center,
          decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: fg, width: 1.5)),
          child: Text('G', style: BukuText.mono(c, size: size * 0.36, weight: FontWeight.w600, color: fg)),
        ),
      ),
    );
  }
}

/// Flat ink panel behind setup and lock screens (no gradient or glow). It is
/// dark in both themes, so text on it stays paper-coloured.
class BrandBackdrop extends StatelessWidget {
  const BrandBackdrop({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => ColoredBox(color: BukuColors.light.action, child: child);
}
