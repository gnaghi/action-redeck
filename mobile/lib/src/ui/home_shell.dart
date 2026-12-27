// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/events.dart';
import '../state/app_controller.dart';
import 'cheats/cheats_screen.dart';
import 'game_screen.dart';
import 'watchlist/keep_actions.dart';
import 'scan/results_screen.dart';
import 'scan/scan_screen.dart';
import 'settings_screen.dart';
import 'texts.dart';
import 'theme.dart';
import 'watchlist/watchlist_screen.dart';
import 'widgets/banners.dart';
import 'widgets/dialogs.dart';

/// Main shell: bottom navigation (thumb zone), connection indicator,
/// security banners and the scan progress bar shared by all tabs.
class HomeShell extends StatefulWidget {
  const HomeShell({super.key, required this.controller, required this.foreground});
  final AppController controller;
  final bool foreground;
  @override
  State<HomeShell> createState() => _HomeShellState();
}

class _HomeShellState extends State<HomeShell> {
  AppController get c => widget.controller;

  @override
  void initState() {
    super.initState();
    c.addListener(_onChange);
    c.keep.addListener(_onKeep);
  }

  @override
  void dispose() {
    c.removeListener(_onChange);
    c.keep.removeListener(_onKeep);
    super.dispose();
  }

  void _onKeep() {
    final o = c.keep.takeOutcome();
    if (o == null) return;
    _afterFrame(() => unawaited(showKeepOutcome(context, c, o)));
    // The phone may be idle: no other frame is certain to come.
    WidgetsBinding.instance.ensureVisualUpdate();
  }

  /// Shows the news of the controller, each once, after the current frame.
  void _onChange() {
    if (c.freezeNotice case final notice?) {
      c.clearFreezeNotice();
      _afterFrame(() => showInfo(context, freezeRemovalText(context, notice.reasons)));
    }
    if (c.restoreFailed) {
      c.restoreFailed = false;
      _afterFrame(() => unawaited(tell(
            context,
            key: const Key('restore-failed'),
            icon: const Icon(Icons.warning_amber, color: Tokens.warn),
            body: l10n(context).patchRestoreFailed,
          )));
    }
    if (c.lastOutcome case final outcome?) {
      c.clearOutcome();
      _afterFrame(() => showInfo(context, _outcomeText(outcome)));
    }
    setState(() {});
  }

  void _afterFrame(VoidCallback f) => WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) f();
      });

  String _outcomeText(ScanOutcome o) {
    final t = l10n(context);
    return switch (o.kind) {
      'done' => o.paused == true ? t.scanDonePaused(o.count ?? 0) : t.scanDone(o.count ?? 0),
      'cancelled' => t.scanCancelled,
      _ => t.scanFailed(o.error == null ? '?' : apiErrorText(context, o.error!)),
    };
  }

  Future<void> _cancel() async {
    try {
      await c.cancelScan();
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final tab = c.tabIndex.clamp(0, 4);
    final scan = c.scan;
    final fg = widget.foreground;
    return Scaffold(
      appBar: AppBar(
        title: Text(c.game?.name.isNotEmpty == true ? c.game!.name : t.appTitle,
            overflow: TextOverflow.ellipsis),
        actions: [
          ConnIndicator(state: c.conn, onTap: c.retryNow),
          IconButton(
            key: const Key('open-settings'),
            tooltip: t.settings,
            icon: const Icon(Icons.settings),
            onPressed: () => Navigator.of(context).push(
              MaterialPageRoute<void>(builder: (_) => SettingsScreen(controller: c)),
            ),
          ),
        ],
      ),
      body: Column(children: [
        if (c.pairing?.secure == false) const InsecureBanner(),
        if (c.conn == ConnState.unauthorized)
          StatusBanner(
            text: t.connUnauthorized,
            color: Colors.red.shade900,
            icon: Icons.key_off,
          ),
        Expanded(
          child: IndexedStack(index: tab, children: [
            GameScreen(controller: c),
            ScanScreen(controller: c, onGoToGame: () => c.tabIndex = 0),
            ResultsScreen(controller: c, active: fg && tab == 2),
            WatchlistScreen(controller: c, active: fg && tab == 3),
            CheatsScreen(controller: c),
          ]),
        ),
        if (scan != null) _progress(scan),
      ]),
      bottomNavigationBar: NavigationBar(
        selectedIndex: tab,
        onDestinationSelected: (i) => c.tabIndex = i,
        destinations: [
          NavigationDestination(icon: const Icon(Icons.sports_esports), label: t.navGame),
          NavigationDestination(icon: const Icon(Icons.search), label: t.navScan),
          NavigationDestination(icon: const Icon(Icons.list_alt), label: t.navResults),
          NavigationDestination(icon: const Icon(Icons.visibility), label: t.navWatch),
          NavigationDestination(icon: const Icon(Icons.auto_fix_high), label: t.navCheats),
        ],
      ),
    );
  }

  Widget _progress(ScanProgress scan) {
    final t = l10n(context);
    return Material(
      key: const Key('scan-progress'),
      color: Theme.of(context).colorScheme.surfaceContainerHighest,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 8, 8, 8),
        child: Row(children: [
          Expanded(
            child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(scan.elapsedMs > 0
                  ? '${t.scanRunning}  ${(scan.elapsedMs / 1000).round()} s'
                  : t.scanRunning),
              const SizedBox(height: 6),
              LinearProgressIndicator(value: scan.fraction),
            ]),
          ),
          const SizedBox(width: 8),
          TextButton.icon(
            key: const Key('scan-cancel'),
            onPressed: _cancel,
            icon: const Icon(Icons.stop),
            label: Text(t.scanCancel),
          ),
        ]),
      ),
    );
  }
}
