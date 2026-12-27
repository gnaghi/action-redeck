// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../api/api_error.dart';
import '../api/art_repository.dart';
import '../api/models.dart';
import '../state/app_controller.dart';
import 'texts.dart';
import 'theme.dart';
import 'widgets/banners.dart';
import 'widgets/dialogs.dart';
import 'widgets/game_art.dart';

/// Current game, candidate processes and attach.
class GameScreen extends StatefulWidget {
  const GameScreen({super.key, required this.controller});
  final AppController controller;
  @override
  State<GameScreen> createState() => _GameScreenState();
}

class _GameScreenState extends State<GameScreen> {
  int? _selected;
  List<Candidate>? _all;
  bool _busy = false;

  AppController get c => widget.controller;

  List<Candidate> get _list => _all ?? c.processes;

  Candidate? get _best => bestCandidate(_list);

  Future<void> _run(Future<void> Function() f) async {
    setState(() => _busy = true);
    try {
      await f();
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// The process to attach: the one picked by the user, else the best.
  Candidate? get _target {
    final pid = _selected ?? _best?.pid;
    Candidate? target;
    for (final p in _list) {
      if (p.pid == pid && p.attachable) target = p;
    }
    return target;
  }

  int? get _attachedPid => c.session?.attached == true ? c.session!.pid : null;

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final game = c.game;
    final guards = c.guards;
    final list = _list;
    return Column(children: [
      if (c.allowAnyProcess) const AllowAnyBanner(),
      if (game?.onlineOnly == true) const OnlineOnlyBanner(),
      if (guards.isNotEmpty) GuardBanner(reasons: guards, blocked: c.writesBlocked),
      Expanded(
        child: RefreshIndicator(
          onRefresh: () => _run(() async {
            _all = null;
            await c.refreshGame();
          }),
          child: ListView(
            padding: const EdgeInsets.fromLTRB(12, 0, 12, 24),
            children: [
              if (game == null)
                const _NoGame()
              else
                _GameHeader(controller: c, game: game, guards: guards),
              _AttachState(session: c.session),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
                child: Text(t.gameProcesses, style: Theme.of(context).textTheme.titleMedium),
              ),
              if (list.isEmpty)
                Padding(padding: const EdgeInsets.all(16), child: Text(t.gameNoProcesses)),
              for (final p in list) _processCard(p),
              const SizedBox(height: 8),
              TextButton.icon(
                key: const Key('show-all'),
                onPressed: _busy ? null : _showAll,
                icon: const Icon(Icons.list),
                label: Text(t.gameShowAll),
              ),
            ],
          ),
        ),
      ),
      _bottomBar(),
    ]);
  }

  Future<void> _showAll() => _run(() async {
        final all = await c.allProcesses();
        if (mounted) setState(() => _all = all);
      });

  Widget _processCard(Candidate p) {
    final selected = p.pid == _target?.pid;
    return Card(
      color: selected ? Theme.of(context).colorScheme.secondaryContainer : null,
      child: ListTile(
        key: Key('proc-${p.pid}'),
        minTileHeight: 64,
        enabled: p.attachable,
        onTap: p.attachable ? () => setState(() => _selected = p.pid) : null,
        leading: Icon(switch (p.attachable) {
          false => Icons.block,
          true => selected ? Icons.radio_button_checked : Icons.radio_button_unchecked,
        }),
        title: Text('${p.comm}  ·  ${p.pid}'),
        subtitle: Text(
          _processInfo(p),
          key: Key('proc-reason-${p.pid}'),
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
        ),
        trailing: _processChip(p),
      ),
    );
  }

  String _processInfo(Candidate p) {
    final t = l10n(context);
    if (p.attachable) {
      final score = t.gameScore(p.score);
      return p.cmdline.isEmpty ? score : '$score · ${p.cmdline}';
    }
    if (c.game?.onlineOnly == true && c.processes.any((g) => g.pid == p.pid)) {
      return t.procNotAttachableOnline;
    }
    // Only a bool is sent. A refused process of the game itself, or any refusal
    // under --allow-any-process, is the Steam client or its runtime; otherwise
    // it is outside the detected game.
    return c.allowAnyProcess || c.processes.any((g) => g.pid == p.pid)
        ? t.procNotAttachableSteam
        : t.procNotAttachableGame;
  }

  Widget? _processChip(Candidate p) {
    final t = l10n(context);
    if (p.pid == _attachedPid) {
      return Chip(
        key: Key('proc-attached-${p.pid}'),
        avatar: const Icon(Icons.link, size: 18, color: Tokens.accent),
        label: Text(t.gameAttachedChip),
      );
    }
    return identical(p, _best) && _list.length > 1 ? Chip(label: Text(t.gameRecommended)) : null;
  }

  /// Primary action within thumb reach.
  Widget _bottomBar() {
    final t = l10n(context);
    final target = _target;
    final attachedPid = _attachedPid;
    // Detach replaces attach once attached; attaching to another process stays
    // possible when the user picks it explicitly.
    final canDetach = attachedPid != null && c.detachSupported;
    final other = _selected != null && target != null && target.pid != attachedPid;
    final offerAttach = !canDetach || other;
    final style = FilledButton.styleFrom(minimumSize: const Size.fromHeight(48));
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 0, 12, 12),
      child: Row(children: [
        if (canDetach)
          Expanded(
            child: FilledButton.tonalIcon(
              key: const Key('detach'),
              style: style,
              onPressed: _busy ? null : () => _detach(c.session!),
              icon: const Icon(Icons.link_off),
              label: Text(t.gameDetach, overflow: TextOverflow.ellipsis),
            ),
          ),
        if (canDetach && offerAttach) const SizedBox(width: 8),
        if (offerAttach)
          Expanded(
            child: FilledButton.icon(
              key: const Key('attach'),
              style: style,
              onPressed: target == null || _busy ? null : () => _attach(target.pid),
              icon: const Icon(Icons.link),
              label: Text(
                target == null ? t.gameNotAttached : t.gameAttach(target.comm, target.pid),
                overflow: TextOverflow.ellipsis,
              ),
            ),
          ),
      ]),
    );
  }

  Future<void> _attach(int pid) => _run(() async {
        await c.attach(pid);
        if (!mounted) return;
        setState(() => _selected = null);
        showInfo(context, l10n(context).gameAttachDone);
      });

  /// Detach, after a confirmation when freezes would be removed or a scan
  /// cancelled.
  Future<void> _detach(SessionState s) async {
    final t = l10n(context);
    final freezes = c.freezes.length;
    final scanning = c.scan != null || s.scanRunning;
    if (freezes > 0 || scanning) {
      final ok = await confirm(
        context,
        key: const Key('detach-confirm'),
        title: t.gameDetachConfirmTitle(s.comm ?? '?'),
        body: [
          if (freezes > 0) t.gameDetachConfirmFreezes(freezes),
          if (scanning) t.gameDetachConfirmScan,
        ].join('\n'),
        okKey: const Key('detach-confirm-ok'),
        ok: t.gameDetach,
      );
      if (!ok || !mounted) return;
    }
    await _run(() async {
      final notRestored = await c.detach();
      if (!mounted) return;
      setState(() => _selected = null);
      if (notRestored > 0) {
        await tell(
          context,
          key: const Key('detach-restore-failed'),
          icon: const Icon(Icons.warning_amber, color: Tokens.warn),
          body: t.detachRestoreFailed(notRestored),
        );
      } else {
        showInfo(context, t.gameDetachDone);
      }
    });
  }
}

class _NoGame extends StatelessWidget {
  const _NoGame();

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(t.gameNone, style: Theme.of(context).textTheme.titleLarge),
          const SizedBox(height: 4),
          Text(t.gameNoneHint),
        ]),
      ),
    );
  }
}

/// Attached / not attached, clearly visible.
class _AttachState extends StatelessWidget {
  const _AttachState({required this.session});
  final SessionState? session;

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final s = session;
    final attached = s?.attached == true;
    return Card(
      key: Key(attached ? 'attach-state-on' : 'attach-state-off'),
      color: attached ? Tokens.accent.withValues(alpha: 0.14) : null,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(12),
        side: BorderSide(color: attached ? Tokens.accent : Tokens.border2),
      ),
      child: ListTile(
        minTileHeight: 64,
        leading: Icon(attached ? Icons.link : Icons.link_off,
            color: attached ? Tokens.accent : Tokens.text2),
        title: Text(attached ? t.gameAttached(s!.comm ?? '?', s.pid!) : t.gameNotAttached),
        subtitle: Text(attached ? t.gameAttachedHint : t.gameNotAttachedHint),
      ),
    );
  }
}

/// Full-width hero banner (236 dp) with the logo over it, then name, AppID and
/// detection source.
class _GameHeader extends StatelessWidget {
  const _GameHeader({required this.controller, required this.game, required this.guards});
  final AppController controller;
  final GameInfo game;
  final List<String> guards;

  String get _name => game.name.isEmpty ? '?' : game.name;

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      SizedBox(key: const Key('game-hero'), height: 236, child: _hero(context)),
      Padding(
        padding: const EdgeInsets.fromLTRB(4, 12, 4, 4),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(
            _name,
            key: const Key('game-name'),
            style: Theme.of(context).textTheme.headlineSmall,
          ),
          const SizedBox(height: 4),
          Text(
            '${t.gameAppId(game.appId)}  ·  ${t.gameSource(game.source)}',
            style: const TextStyle(color: Tokens.text2),
          ),
          if (guards.isNotEmpty) ...[
            const SizedBox(height: 8),
            Chip(
              avatar: const Icon(Icons.shield_outlined, size: 18, color: Tokens.warn),
              label: Text(t.gameChipAnticheat, style: const TextStyle(color: Tokens.warn)),
              backgroundColor: Tokens.warnBg,
              side: const BorderSide(color: Tokens.warn),
            ),
          ],
        ]),
      ),
    ]);
  }

  /// Banner, a gradient that keeps the logo readable, and the logo (or the
  /// name of the game while there is none).
  Widget _hero(BuildContext context) => ClipRRect(
        borderRadius: const BorderRadius.vertical(bottom: Radius.circular(16)),
        child: Stack(fit: StackFit.expand, children: [
          GameArt(controller: controller, appId: game.appId, kind: ArtKind.hero),
          const DecoratedBox(
            decoration: BoxDecoration(
              gradient: LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: [Color(0x000E1116), Color(0xCC0E1116)],
                stops: [0.45, 1.0],
              ),
            ),
          ),
          Positioned(
            left: 16,
            right: 96,
            bottom: 16,
            height: 84,
            child: GameArt(
              controller: controller,
              appId: game.appId,
              kind: ArtKind.logo,
              fit: BoxFit.contain,
              alignment: Alignment.bottomLeft,
              placeholder: Align(
                alignment: Alignment.bottomLeft,
                child: Text(
                  _name,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: Theme.of(context).textTheme.headlineMedium,
                ),
              ),
            ),
          ),
        ]),
      );
}
