// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../state/app_controller.dart';
import '../widgets/guard_dialogs.dart';
import '../texts.dart';

/// Freezes [items] at the given values with the write guards of the Deck:
/// anti-cheat confirmation or refusal, 428 executable region confirmation, then
/// POST /freeze again with `confirm:true`. Returns true when the freezes were
/// created.
Future<bool> freezeWithGuards(
  BuildContext context,
  AppController c,
  List<FreezeRequest> items,
) async {
  final t = l10n(context);
  if (items.isEmpty) return false;
  // The dialogs below take time: the addresses only hold for this process.
  final sid = c.sessionId;
  final max = c.caps?.limits.freezeItems ?? 200;
  if (items.length + c.freezes.length > max) {
    showInfo(context, t.freezeTooMany(max));
    return false;
  }
  if (!await passGuards(context, c) || !context.mounted) return false;
  var confirm = false;
  while (true) {
    try {
      c.checkSession(sid);
      final created = await c.freeze(items, confirm: confirm);
      if (context.mounted) showInfo(context, t.freezeDone(created.length));
      return true;
    } on ApiException catch (e) {
      if (!context.mounted) return false;
      if (e.code == 'confirmation_required' && !confirm) {
        final addrs = e.addrs ?? [for (final i in items) i.addr];
        if (!await showExecConfirmDialog(context, addrs: addrs)) return false;
        if (!context.mounted) return false;
        confirm = true;
        continue;
      }
      await showWriteError(context, c, e);
      return false;
    }
  }
}

/// Removes one freeze, reporting errors.
Future<bool> unfreezeWithReport(BuildContext context, AppController c, String id) async {
  try {
    await c.unfreeze(id);
    return true;
  } on ApiException catch (e) {
    if (context.mounted) showError(context, e);
    return false;
  }
}
