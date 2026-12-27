// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../state/app_controller.dart';
import '../texts.dart';
import '../theme.dart';

/// Help shown when a next scan kept nothing: what to try, with "new scan with
/// All" and "undo" when available.
class ZeroResultsHelp extends StatelessWidget {
  const ZeroResultsHelp({
    super.key,
    required this.controller,
    this.busy = false,
    this.run,
    this.onRestart,
  });
  final AppController controller;
  final bool busy;

  /// Runs an action and reports its errors; a plain try/catch otherwise.
  final Future<void> Function(Future<void> Function())? run;

  /// Called after a successful "new scan" (e.g. to show the Scan tab).
  final VoidCallback? onRestart;

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final c = controller;
    final hasAll = c.caps?.types.contains('all') ?? false;
    final idle = !busy && c.scan == null;

    Future<void> go(Future<void> Function() f, {bool restart = false}) async {
      Future<void> body() async {
        await f();
        if (restart) onRestart?.call();
      }

      if (run != null) return run!(body);
      try {
        await body();
      } on ApiException catch (e) {
        if (context.mounted) showError(context, e);
      }
    }

    return Card(
      key: const Key('zero-help'),
      color: Tokens.warnBg,
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [
            const Icon(Icons.search_off, color: Tokens.warn),
            const SizedBox(width: 8),
            Expanded(child: Text(t.zeroTitle, style: Theme.of(context).textTheme.titleMedium)),
          ]),
          const SizedBox(height: 8),
          Text(t.zeroBody),
          const SizedBox(height: 12),
          FilledButton.icon(
            key: Key(hasAll ? 'zero-new-all' : 'zero-new'),
            style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(48)),
            onPressed: idle ? () => go(hasAll ? c.restartWithAll : c.reset, restart: true) : null,
            icon: const Icon(Icons.restart_alt),
            label: Text(hasAll ? t.zeroNewAll : t.scanNew),
          ),
          if (c.canUndo) ...[
            const SizedBox(height: 8),
            OutlinedButton.icon(
              key: const Key('zero-undo'),
              style: OutlinedButton.styleFrom(minimumSize: const Size.fromHeight(48)),
              onPressed: idle ? () => go(c.undo) : null,
              icon: const Icon(Icons.undo),
              label: Text(t.zeroUndo),
            ),
          ],
        ]),
      ),
    );
  }
}
