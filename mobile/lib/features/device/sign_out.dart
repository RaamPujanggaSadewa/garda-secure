import 'package:flutter/material.dart';
import 'package:provider/provider.dart';

import '../../core/auth/auth_provider.dart';
import '../../l10n/strings.dart';
import '../../theme/app_icons.dart';
import '../../theme/app_theme.dart';
import '../auth/supervisor_gate.dart';
import '../sync/outbox_screen.dart';

/// Signs the device out (MOB-2): refused while items are queued, then a
/// supervisor PIN or the device password, then a confirmation. With
/// [gate] false (a never-approved tablet without roster) the approval step
/// is skipped — there is nothing on it to protect.
Future<void> protectedSignOut(BuildContext context, {bool gate = true}) async {
  final s = S.of(context);
  final session = context.read<DeviceSession>();
  final n = await session.db.outboxCount();
  if (!context.mounted) return;
  if (n > 0) {
    await showOutboxBlocked(context, s.t('dev.signOutBlocked', {'n': n}));
    return;
  }
  if (gate && !await requireSupervisor(context)) return;
  if (!context.mounted) return;
  final ok = await showDialog<bool>(
    context: context,
    builder: (c) => AlertDialog(
      content: Text(s.t('dev.signOutConfirm')),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c, false), child: Text(s.t('common.cancel'))),
        FilledButton(style: FilledButton.styleFrom(backgroundColor: c.buku.danger), onPressed: () => Navigator.pop(c, true), child: Text(s.t('dev.signOut'))),
      ],
    ),
  );
  if (ok != true || !context.mounted) return;
  final nav = Navigator.of(context);
  try {
    await session.signOutDevice();
    if (nav.canPop()) nav.popUntil((r) => r.isFirst);
  } on OutboxNotEmpty catch (e) {
    if (context.mounted) await showOutboxBlocked(context, s.t('dev.signOutBlocked', {'n': e.count}));
  }
}

/// Explains that queued items block the action, with a way to the outbox.
Future<void> showOutboxBlocked(BuildContext context, String text) async {
  final s = S.of(context);
  final open = await showDialog<bool>(
    context: context,
    builder: (c) => AlertDialog(
      icon: Icon(AppIcons.cloudUpload, color: c.buku.warn, size: 36),
      content: Text(text, style: const TextStyle(height: 1.45)),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c, false), child: Text(s.t('common.close'))),
        FilledButton(onPressed: () => Navigator.pop(c, true), child: Text(s.t('dev.openOutbox'))),
      ],
    ),
  );
  if (open == true && context.mounted) {
    await Navigator.of(context).push(MaterialPageRoute<void>(builder: (_) => const OutboxScreen()));
  }
}
