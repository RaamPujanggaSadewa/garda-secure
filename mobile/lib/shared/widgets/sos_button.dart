import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:provider/provider.dart';

import '../../core/database/sync_service.dart';
import '../../features/field_actions.dart';
import '../../l10n/strings.dart';
import '../models/models.dart';
import '../../theme/app_theme.dart';
import '../../theme/graphite.dart';
import '../../theme/app_icons.dart';

/// Smallest SOS button (TAQ-52: at least 64 dp).
const double kSosMinSize = 64;

/// Panic button (FR-INC-02). Press and hold for 2 s — a ring fills while
/// holding — so it cannot fire from a stray tap, yet needs no extra dialog in
/// an emergency.
///
/// On the lock screen [asGuard] is the guard who tapped their name: the SOS
/// is raised for them without a PIN (MOB-3).
class SosButton extends StatefulWidget {
  const SosButton({super.key, this.compact = false, this.asGuard});

  final bool compact;
  final RosterGuard? asGuard;

  @override
  State<SosButton> createState() => _SosButtonState();
}

class _SosButtonState extends State<SosButton> with SingleTickerProviderStateMixin {
  late final AnimationController _hold = AnimationController(vsync: this, duration: const Duration(seconds: 2))
    ..addStatusListener((s) {
      if (s == AnimationStatus.completed) _fire();
    });

  Future<void> _fire() async {
    _hold.reset();
    await HapticFeedback.heavyImpact();
    if (!mounted) return;
    unawaited(context.read<FieldActions>().sos(as: widget.asGuard));
  }

  @override
  void dispose() {
    _hold.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final s = S.of(context);
    final c = context.buku;
    final size = widget.compact ? kSosMinSize : 96.0;
    return Semantics(
      button: true,
      label: s.t('sos.hold'),
      onLongPress: _fire,
      child: GestureDetector(
        onTapDown: (_) => _hold.forward(from: 0),
        onTapUp: (_) => _hold.reverse(),
        onTapCancel: () => _hold.reverse(),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            SizedBox(
              width: size,
              height: size,
              child: AnimatedBuilder(
                animation: _hold,
                builder: (context, _) => c.graphite
                    // Graphite (D-121): a sharp red square; the hold fills a
                    // white bar along the bottom edge, left to right.
                    ? Stack(
                        alignment: Alignment.center,
                        children: [
                          SizedBox.square(dimension: size, child: ColoredBox(color: c.sos)),
                          Positioned(
                            left: 0,
                            right: 0,
                            bottom: 0,
                            height: size * 0.09,
                            child: ColoredBox(
                              color: c.sosFg.withValues(alpha: 0.25),
                              child: FractionallySizedBox(
                                alignment: Alignment.centerLeft,
                                widthFactor: _hold.value,
                                child: ColoredBox(color: c.sosFg),
                              ),
                            ),
                          ),
                          Text(s.t('sos.button'), style: BukuText.ui(c, size: size * 0.27, weight: FontWeight.w700, color: c.sosFg, spacing: 1, heading: true)),
                        ],
                      )
                    : Stack(
                        alignment: Alignment.center,
                        children: [
                          Container(
                            width: size,
                            height: size,
                            decoration: BoxDecoration(shape: BoxShape.circle, color: c.sos),
                          ),
                          SizedBox(
                            width: size - 8,
                            height: size - 8,
                            child:
                                CircularProgressIndicator(value: _hold.value, strokeWidth: 5, color: c.sosFg, backgroundColor: c.sosFg.withValues(alpha: 0.25)),
                          ),
                          Text(s.t('sos.button'), style: TextStyle(color: c.sosFg, fontWeight: FontWeight.w700, fontSize: size * 0.26, letterSpacing: 1)),
                        ],
                      ),
              ),
            ),
            if (!widget.compact) ...[
              const SizedBox(height: 8),
              Text(s.t('sos.hold'), style: BukuText.ui(c, size: 16, color: c.muted, weight: FontWeight.w500)),
            ],
          ],
        ),
      ),
    );
  }
}

/// Banner while an SOS from this tablet has not reached the server yet
/// (FR-OFF-04: the guard must see that it is not confirmed). It is an
/// app-wide strip, so it carries the Graphite brand on every screen (D-121).
class SosDeliveryBanner extends StatelessWidget {
  const SosDeliveryBanner({super.key});

  @override
  Widget build(BuildContext context) => const GraphiteScope(child: _SosDeliveryStrip());
}

class _SosDeliveryStrip extends StatelessWidget {
  const _SosDeliveryStrip();

  @override
  Widget build(BuildContext context) {
    final actions = context.watch<FieldActions>();
    final outbox = context.watch<Outbox>();
    // Read from the outbox (persisted), so a waiting or rejected SOS is still
    // shown after an app restart.
    final waiting = outbox.sosPending || actions.sosPreparing;
    final rejected = outbox.sosFailed;
    final notSaved = actions.sosNotSaved;
    final delivered = !waiting && !rejected && !notSaved && actions.sosOutstanding.isNotEmpty;
    if (!waiting && !rejected && !notSaved && !delivered) return const SizedBox.shrink();
    final s = S.of(context);
    final String message;
    if (notSaved) {
      message = s.t('sos.notSaved');
    } else if (waiting && outbox.sosRejected) {
      message = s.t('sos.rejectedRetrying');
    } else if (waiting) {
      message = outbox.online ? s.t('sos.sending') : s.t('sos.notConfirmed');
    } else if (rejected) {
      message = s.t('sos.rejected');
    } else {
      message = s.t('sos.sent');
    }
    final c = context.buku;
    final bg = delivered ? c.okBg : c.sos;
    final fg = delivered ? c.ok : c.sosFg;
    // Compact on purpose: one line, tight padding, so it never takes half of
    // a small screen when several alerts are around. The strip sits above the
    // navigator (MaterialApp.builder), so it brings its own Material for the
    // theme's text style (without it the text fell back to the debug style).
    return Material(
        type: MaterialType.transparency,
        child: Container(
          width: double.infinity,
          decoration: BoxDecoration(color: bg, border: delivered ? Border(bottom: BorderSide(color: c.border)) : null),
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
          child: SafeArea(
            bottom: false,
            child: Row(
              children: [
                Icon(delivered ? AppIcons.circleCheck : AppIcons.siren, color: fg, size: 20),
                const SizedBox(width: 12),
                Expanded(
                  child: Text(
                    message,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: BukuText.ui(c, size: 16, weight: FontWeight.w600, color: fg),
                  ),
                ),
                if (delivered)
                  IconButton(
                    onPressed: actions.dismissSosBanner,
                    icon: Icon(AppIcons.x, color: fg),
                    tooltip: s.t('common.close'),
                  ),
              ],
            ),
          ),
        ));
  }
}
