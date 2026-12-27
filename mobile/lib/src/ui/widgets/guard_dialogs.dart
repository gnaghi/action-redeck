// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Confirmation UI shared by writes and freezes: executable-region warning
// (428 confirmation_required) and anti-cheat guard (403 write_guard).

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../state/app_controller.dart';
import '../texts.dart';
import '../theme.dart';
import 'dialogs.dart';

/// Warning box of a 428 answer with its "I understand" checkbox.
class ExecWarningBox extends StatelessWidget {
  const ExecWarningBox({super.key, required this.ack, required this.onAck, required this.body});
  final bool ack;
  final ValueChanged<bool> onAck;
  final String body;

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Material(
      key: const Key('exec-confirm'),
      color: Tokens.warnBg,
      shape: RoundedRectangleBorder(
        side: const BorderSide(color: Tokens.warn),
        borderRadius: BorderRadius.circular(14),
      ),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                const Icon(Icons.warning_amber, color: Tokens.warn),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                    t.writeExecTitle,
                    style: const TextStyle(color: Tokens.warn, fontWeight: FontWeight.w700),
                  ),
                ),
              ],
            ),
            const SizedBox(height: 6),
            Text(body),
            CheckboxListTile(
              key: const Key('exec-ack'),
              contentPadding: EdgeInsets.zero,
              value: ack,
              onChanged: (v) => onAck(v ?? false),
              title: Text(t.writeExecAck),
            ),
          ],
        ),
      ),
    );
  }
}

/// Dialog version of [ExecWarningBox] (quick freeze actions). Returns true
/// once the user ticked "I understand" and confirmed.
Future<bool> showExecConfirmDialog(BuildContext context, {required List<String> addrs}) async {
  final t = l10n(context);
  var ack = false;
  final ok = await showDialog<bool>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, setD) => AlertDialog(
        key: const Key('exec-dialog'),
        content: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              for (final a in addrs.take(6)) Text(a, style: mono.copyWith(color: Tokens.text2)),
              if (addrs.length > 6) Text('…', style: mono.copyWith(color: Tokens.text2)),
              const SizedBox(height: 8),
              ExecWarningBox(ack: ack, onAck: (v) => setD(() => ack = v), body: t.freezeExecBody),
            ],
          ),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: Text(t.cancel)),
          FilledButton(
            key: const Key('exec-dialog-confirm'),
            onPressed: ack ? () => Navigator.pop(ctx, true) : null,
            child: Text(t.freezeExecConfirm),
          ),
        ],
      ),
    ),
  );
  return ok == true;
}

/// 403 write_guard: the Deck refused (anti-cheat).
Future<void> showGuardDialog(BuildContext context, ApiException e) {
  final t = l10n(context);
  final reasons = e.reasons.isEmpty ? [e.code] : e.reasons;
  final server = e.messageFor(Localizations.localeOf(context).languageCode) ?? '';
  return tell(
    context,
    key: const Key('guard-dialog'),
    icon: const Icon(Icons.shield_outlined, color: Colors.redAccent),
    title: t.writeGuardTitle,
    body: [t.writeGuardBody(guardsText(reasons)), if (server.isNotEmpty) server].join('\n\n'),
  );
}

/// Before anything that changes the game: explains the refusal when the Deck
/// blocks writes, asks when it found an anti-cheat but lets them through.
Future<bool> passGuards(BuildContext context, AppController c) async {
  if (c.writesBlocked) {
    await showGuardDialog(
      context,
      ApiException(status: 403, code: 'write_guard', details: {'reasons': c.guards}),
    );
    return false;
  }
  return c.guards.isEmpty || await confirmAnticheat(context, c.guards);
}

/// Reports a refused write or freeze.
Future<void> showWriteError(BuildContext context, AppController c, ApiException e) async {
  if (e.code != 'write_guard') return showError(context, e);
  c.noteGuard(e);
  await showGuardDialog(context, e);
}

/// Anti-cheat detected but writes allowed by the daemon: explicit
/// confirmation before acting (same rule as the write sheet).
Future<bool> confirmAnticheat(BuildContext context, List<String> guards) async {
  final t = l10n(context);
  var ack = false;
  final ok = await showDialog<bool>(
    context: context,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, setD) => AlertDialog(
        key: const Key('anticheat-dialog'),
        icon: const Icon(Icons.shield_outlined, color: Tokens.warn),
        content: Column(mainAxisSize: MainAxisSize.min, children: [
          Text(t.guardBanner(guardsText(guards)), style: const TextStyle(color: Tokens.warn)),
          CheckboxListTile(
            key: const Key('guard-ack'),
            contentPadding: EdgeInsets.zero,
            value: ack,
            onChanged: (v) => setD(() => ack = v ?? false),
            title: Text(t.writeGuardConfirm),
          ),
        ]),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: Text(t.cancel)),
          FilledButton(
            key: const Key('anticheat-confirm'),
            onPressed: ack ? () => Navigator.pop(ctx, true) : null,
            child: Text(t.ok),
          ),
        ],
      ),
    ),
  );
  return ok == true;
}
