import 'dart:io';

import 'package:flutter/material.dart';

import '../../theme/app_theme.dart';
import '../../theme/app_icons.dart';

/// Flat card: 1 px border, radius 10, no shadow (TAQ-42).
class SectionCard extends StatelessWidget {
  const SectionCard({super.key, required this.child, this.padding = const EdgeInsets.all(18), this.color, this.borderColor, this.onTap});

  final Widget child;
  final EdgeInsets padding;
  final Color? color;
  final Color? borderColor;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final body = Padding(padding: padding, child: child);
    return Material(
      color: color ?? context.buku.surface,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(context.buku.cardRadius), side: BorderSide(color: borderColor ?? context.buku.border)),
      clipBehavior: Clip.antiAlias,
      child: onTap == null ? body : InkWell(onTap: onTap, child: body),
    );
  }
}

/// Maps a legacy status colour (the light-only `AppColors` constants that
/// screens still pass) to the active theme's status pair, so pills and icons
/// follow dark mode. Unknown colours fall back to the ink text colour.
({Color fg, Color bg}) statusTone(BukuColors c, Color legacy) {
  if (legacy == AppColors.ok || legacy == c.ok) return (fg: c.ok, bg: c.okBg);
  if (legacy == AppColors.warn || legacy == c.warn) return (fg: c.warn, bg: c.warnBg);
  if (legacy == AppColors.overdue || legacy == c.overdue) return (fg: c.overdue, bg: c.overdueBg);
  if (legacy == AppColors.danger || legacy == AppColors.sos || legacy == c.danger) return (fg: c.danger, bg: c.dangerBg);
  return (fg: c.text, bg: c.paper);
}

/// Monochrome icon (TAQ-42: ink, no tinted tile). [color] is kept for old
/// call sites and only picks a status colour when it is one; the glyph is
/// otherwise the text colour.
class IconTile extends StatelessWidget {
  const IconTile({super.key, required this.icon, required this.color, this.size = 44});

  final IconData icon;
  final Color color;
  final double size;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final tone = statusTone(c, color);
    final isStatus = color == AppColors.ok || color == AppColors.warn || color == AppColors.overdue || color == AppColors.danger || color == AppColors.sos;
    return SizedBox(width: size, height: size, child: Icon(icon, color: isStatus ? tone.fg : c.text, size: size * 0.55));
  }
}

/// Big touch target on the home screen.
class ActionTile extends StatelessWidget {
  const ActionTile(
      {super.key,
      required this.icon,
      required this.title,
      required this.subtitle,
      required this.color,
      required this.onTap,
      this.badge,
      this.highlight = false});

  final IconData icon;
  final String title;
  final String subtitle;
  final Color color;
  final VoidCallback onTap;
  final String? badge;
  final bool highlight;

  @override
  Widget build(BuildContext context) {
    return SectionCard(
      onTap: onTap,
      borderColor: highlight ? context.buku.action : null,
      child: Row(
        children: [
          // Graphite: an action is not a status, so its icon is neutral.
          IconTile(icon: icon, color: context.buku.graphite ? context.buku.text : color, size: 52),
          const SizedBox(width: 16),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(title, style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 2),
                Text(subtitle, style: Theme.of(context).textTheme.bodySmall, maxLines: 2, overflow: TextOverflow.ellipsis),
              ],
            ),
          ),
          if (badge != null) ...[
            const SizedBox(width: 8),
            Pill(text: badge!, color: color),
          ],
          const SizedBox(width: 4),
          Icon(AppIcons.chevronRight, color: context.buku.muted),
        ],
      ),
    );
  }
}

/// Small status label: radius 6, muted status colours, always a word (and a
/// dot or icon), never colour alone.
class Pill extends StatelessWidget {
  const Pill({super.key, required this.text, required this.color, this.icon, this.dot = false});

  final String text;
  final Color color;
  final IconData? icon;
  final bool dot;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    final tone = statusTone(c, color);
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
      decoration: BoxDecoration(color: tone.bg, borderRadius: BorderRadius.circular(c.radius)),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (dot) ...[
            // Graphite status dots are squares.
            Container(width: 8, height: 8, decoration: BoxDecoration(color: tone.fg, shape: c.graphite ? BoxShape.rectangle : BoxShape.circle)),
            const SizedBox(width: 6),
          ],
          if (icon != null) ...[
            Icon(icon, size: 16, color: tone.fg),
            const SizedBox(width: 4),
          ],
          Flexible(child: Text(text, overflow: TextOverflow.ellipsis, style: BukuText.ui(c, size: 14, weight: FontWeight.w600, color: tone.fg))),
        ],
      ),
    );
  }
}

/// Initials avatar.
class Avatar extends StatelessWidget {
  const Avatar({super.key, required this.initials, this.size = 48, this.color});

  final String initials;
  final double size;
  final Color? color;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    // Graphite: a sharp square in one neutral tone (colour is status only).
    final tint = c.graphite ? null : color;
    return Container(
      width: size,
      height: size,
      alignment: Alignment.center,
      decoration: BoxDecoration(
          color: tint == null ? c.paper : tint.withValues(alpha: 0.12),
          shape: c.graphite ? BoxShape.rectangle : BoxShape.circle,
          border: tint == null ? Border.all(color: c.graphite ? c.border : c.borderStrong) : null),
      child: Text(initials, style: BukuText.ui(c, size: size * 0.36, weight: FontWeight.w600, color: tint ?? c.text, heading: c.graphite)),
    );
  }
}

/// Page header used at the top of form screens.
class ScreenIntro extends StatelessWidget {
  const ScreenIntro({super.key, required this.icon, required this.color, required this.title, this.subtitle});

  final IconData icon;
  final Color color;
  final String title;
  final String? subtitle;

  @override
  Widget build(BuildContext context) {
    final tt = Theme.of(context).textTheme;
    return Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        IconTile(icon: icon, color: color, size: 48),
        const SizedBox(width: 14),
        Expanded(
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(title, style: tt.titleLarge),
              if (subtitle != null) ...[const SizedBox(height: 4), Text(subtitle!, style: tt.bodySmall)],
            ],
          ),
        ),
      ],
    );
  }
}

/// Centered constrained column so tablet layouts don't stretch edge to edge.
class Constrained extends StatelessWidget {
  const Constrained({super.key, required this.child, this.maxWidth = 760});

  final Widget child;
  final double maxWidth;

  @override
  Widget build(BuildContext context) => Center(child: ConstrainedBox(constraints: BoxConstraints(maxWidth: maxWidth), child: child));
}

/// Square photo thumbnail with remove / add states.
class PhotoThumb extends StatelessWidget {
  const PhotoThumb({super.key, this.path, this.onTap, this.onRemove, this.label, this.size = 96});

  final String? path;
  final VoidCallback? onTap;
  final VoidCallback? onRemove;
  final String? label;
  final double size;

  @override
  Widget build(BuildContext context) {
    final has = path != null;
    final c = context.buku;
    return SizedBox(
      width: size,
      height: size,
      child: Stack(
        children: [
          Positioned.fill(
            child: Material(
              color: has ? Colors.black : c.paper,
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(c.cardRadius),
                side: BorderSide(color: has ? c.border : c.borderStrong),
              ),
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                onTap: onTap,
                child: has
                    ? Image.file(File(path!), fit: BoxFit.cover, errorBuilder: (_, __, ___) => Icon(AppIcons.imageOff, color: c.muted))
                    : Column(
                        mainAxisAlignment: MainAxisAlignment.center,
                        children: [
                          Icon(AppIcons.camera, color: c.text, size: 28),
                          if (label != null) ...[
                            const SizedBox(height: 4),
                            Padding(
                              padding: const EdgeInsets.symmetric(horizontal: 6),
                              child: Text(label!, textAlign: TextAlign.center, style: TextStyle(fontSize: 14, color: c.text, fontWeight: FontWeight.w600)),
                            ),
                          ],
                        ],
                      ),
              ),
            ),
          ),
          if (has && onRemove != null)
            Positioned(
              top: 4,
              right: 4,
              child: Material(
                color: Colors.black54,
                shape: const CircleBorder(),
                child: InkWell(
                    customBorder: const CircleBorder(),
                    onTap: onRemove,
                    child: const Padding(padding: EdgeInsets.all(4), child: Icon(AppIcons.x, size: 16, color: Colors.white))),
              ),
            ),
        ],
      ),
    );
  }
}

/// Choice chips for a small set of options (selected = ink).
class ChoiceRow<T> extends StatelessWidget {
  const ChoiceRow({super.key, required this.options, required this.value, required this.onChanged, required this.label});

  final List<T> options;
  final T? value;
  final ValueChanged<T> onChanged;
  final String Function(T) label;

  @override
  Widget build(BuildContext context) {
    final c = context.buku;
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        for (final o in options)
          ChoiceChip(
            label: Text(label(o)),
            selected: o == value,
            onSelected: (_) => onChanged(o),
            labelStyle: TextStyle(fontSize: 16, fontWeight: FontWeight.w600, color: o == value ? c.actionFg : c.text),
            selectedColor: c.action,
            backgroundColor: c.surface,
            side: BorderSide(color: o == value ? Colors.transparent : c.borderStrong),
            shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(c.radius)),
            showCheckmark: false,
            materialTapTargetSize: MaterialTapTargetSize.padded,
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 14),
          ),
      ],
    );
  }
}

/// Field label above a control.
class FieldLabel extends StatelessWidget {
  const FieldLabel(this.text, {super.key, this.optional});

  final String text;
  final String? optional;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(bottom: 8),
        child: Text.rich(TextSpan(children: [
          TextSpan(text: text, style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600, color: context.buku.text)),
          if (optional != null) TextSpan(text: '  ($optional)', style: TextStyle(fontSize: 14, color: context.buku.muted)),
        ])),
      );
}

void showMessage(BuildContext context, String text, {bool error = false}) {
  ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(
      content: Row(children: [
        Icon(error ? AppIcons.circleAlert : AppIcons.circleCheck, color: context.buku.actionFg),
        const SizedBox(width: 10),
        Expanded(child: Text(text)),
      ]),
    ));
}
