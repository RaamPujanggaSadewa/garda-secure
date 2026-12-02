import 'package:flutter/material.dart';
import 'package:provider/provider.dart';

import '../../core/database/sync_service.dart';
import '../../features/sync/outbox_screen.dart';
import '../../l10n/strings.dart';
import '../../theme/app_icons.dart';
import '../../theme/app_theme.dart';

/// Sync state as a plain text row: icon, a word, and the time of the last
/// successful send in mono. The state is readable without colour (TAQ-52);
/// the colour only tints the icon. Opens the outbox.
class SyncIndicator extends StatelessWidget {
  const SyncIndicator({super.key, this.onDark = false});

  final bool onDark;

  @override
  Widget build(BuildContext context) {
    final o = context.watch<Outbox>();
    final s = S.of(context);
    // On the dark lock backdrop always use the dark palette.
    final c = onDark ? BukuColors.dark : context.buku;
    final Color color;
    final IconData icon;
    final String text;
    if (o.failed > 0) {
      color = c.danger;
      icon = AppIcons.circleAlert;
      text = s.t('sync.failed', {'n': o.failed});
    } else if (o.pending > 0) {
      color = c.warn;
      icon = o.online ? AppIcons.cloudUpload : AppIcons.cloudOff;
      text = s.t('sync.pending', {'n': o.pending});
    } else if (!o.online) {
      color = c.muted;
      icon = AppIcons.cloudOff;
      text = s.t('common.offline');
    } else {
      color = c.ok;
      icon = AppIcons.cloudCheck;
      text = s.t('common.online');
    }
    final last = o.lastSuccess?.toLocal();
    final time = last == null ? null : '${last.hour.toString().padLeft(2, '0')}:${last.minute.toString().padLeft(2, '0')}';
    return Semantics(
      button: true,
      label: '${s.t('sync.title')}: $text${time == null ? '' : ' $time'}',
      excludeSemantics: true,
      child: Tooltip(
        message: s.t('sync.title'),
        child: InkWell(
          borderRadius: BorderRadius.circular(BukuRadius.small),
          onTap: () => Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => const OutboxScreen())),
          child: ConstrainedBox(
            constraints: const BoxConstraints(minHeight: kMinTouch, minWidth: kMinTouch),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: 8),
              child: Row(mainAxisSize: MainAxisSize.min, children: [
                Icon(icon, size: 20, color: color),
                const SizedBox(width: 8),
                Text(text, style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600, color: c.text)),
                if (time != null) ...[
                  const SizedBox(width: 8),
                  Text(time, style: BukuText.mono(c, size: 14, color: c.muted)),
                ],
              ]),
            ),
          ),
        ),
      ),
    );
  }
}
