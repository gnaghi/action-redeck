// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../state/app_controller.dart';
import '../../state/watchlist.dart';
import '../../util/device_files.dart';
import '../../values/value_codec.dart';
import 'freeze_actions.dart';
import 'keep_actions.dart';
import '../cheats/make_cheat_screen.dart';
import '../cheats/table_actions.dart';
import '../texts.dart';
import '../theme.dart';
import 'watchlist_dialogs.dart';
import '../widgets/dialogs.dart';
import '../widgets/warn_card.dart';
import '../scan/write_sheet.dart';

/// Watchlist of the current game, stored on the Deck, with live values (POST
/// /read, ~1 s) and freeze toggles.
class WatchlistScreen extends StatefulWidget {
  const WatchlistScreen({
    super.key,
    required this.controller,
    required this.active,
    this.files = const DeviceFiles(),
  });
  final AppController controller;
  final bool active;
  final DeviceFiles files;
  @override
  State<WatchlistScreen> createState() => _WatchlistScreenState();
}

class _WatchlistScreenState extends State<WatchlistScreen> {
  /// Live value per entry id.
  final Map<String, String?> _live = {};
  Timer? _timer;
  bool _refreshing = false;
  bool _relocating = false;

  /// Process the live values were read in.
  String? _liveSession;

  AppController get c => widget.controller;
  Watchlist get w => c.watchlist;

  @override
  void initState() {
    super.initState();
    w.addListener(_changed);
    c.keep.addListener(_changed);
    _sync();
  }

  @override
  void didUpdateWidget(covariant WatchlistScreen old) {
    super.didUpdateWidget(old);
    _sync();
  }

  @override
  void dispose() {
    _timer?.cancel();
    w.removeListener(_changed);
    c.keep.removeListener(_changed);
    super.dispose();
  }

  void _changed() {
    if (mounted) setState(() {});
  }

  /// Live values by entry and address: a value read at another address (or
  /// in another process) is never shown for the new one.
  String _liveKey(WatchEntry e) => '${e.id}@${w.addressOf(e)}';

  void _dropOldValues() {
    if (_liveSession == c.sessionId) return;
    _liveSession = c.sessionId;
    _live.clear();
  }

  void _sync() {
    if (widget.active && _timer == null) {
      unawaited(_refresh());
      _timer = Timer.periodic(const Duration(seconds: 1), (_) => _refresh());
    } else if (!widget.active) {
      _timer?.cancel();
      _timer = null;
    }
  }

  Future<void> _refresh() async {
    _dropOldValues();
    final sid = c.sessionId;
    final entries = [for (final e in w.items) if (w.readItem(e) != null) e];
    if (_refreshing ||
        entries.isEmpty ||
        c.api == null ||
        c.session?.attached != true ||
        c.scan != null) {
      return;
    }
    _refreshing = true;
    try {
      final limit = c.caps?.limits.readItems ?? 200;
      final got = <String, String?>{};
      for (var i = 0; i < entries.length; i += limit) {
        await _readChunk(entries.sublist(i, min(entries.length, i + limit)), sid, got);
        if (!mounted || sid != c.sessionId) return;
      }
      setState(() => _live.addAll(got));
    } on ApiException {
      // Transient.
    } finally {
      _refreshing = false;
    }
  }

  /// Reads [entries] into [got], unless the process [sid] is gone meanwhile.
  Future<void> _readChunk(
      List<WatchEntry> entries, String? sid, Map<String, String?> got) async {
    final maxSize = c.caps?.limits.readSize ?? 1024;
    // Built together with the requests: the list may change meanwhile.
    final chunk = [
      for (final e in entries)
        if (w.readItem(e, size: e.size == null ? null : min(e.size!, maxSize)) case final item?)
          (e, _liveKey(e), item)
    ];
    final res = await c.api!.readItems([for (final (_, _, item) in chunk) item]);
    if (!mounted || sid != c.sessionId) return;
    for (var j = 0; j < res.length && j < chunk.length; j++) {
      final (e, key, _) = chunk[j];
      final r = res[j];
      final value = r.error == null ? r.value : null;
      if (!e.hasPointer) {
        got[key] = value;
        continue;
      }
      w.setPointerAddress(e.id, r.error == null && r.addr.isNotEmpty ? r.addr : null);
      got[_liveKey(e)] = value; // The key holds the address just read.
    }
  }

  Future<void> _addManual() async {
    final t = l10n(context);
    final sid = c.sessionId;
    if (sid == null) {
      showInfo(context, t.needAttach);
      return;
    }
    // Numbers only: bytes and strings need a length, taken from a scan.
    final types = [
      for (final wire in c.caps?.types ?? const <String>[])
        if (ValueType.fromWire(wire) case final vt? when vt.isNumeric && !vt.isAll) vt
    ];
    final entry = await showDialog<ManualEntry>(
      context: context,
      builder: (_) => ManualEntryDialog(types: types),
    );
    if (entry == null || !mounted) return;
    if (sid != c.sessionId) {
      showInfo(context, t.errSessionChanged);
      return;
    }
    final added = w.add(WatchEntry(
      id: WatchEntry.newId(),
      addr: entry.addr,
      type: entry.type.wire,
      label: entry.label.isEmpty ? entry.addr : entry.label,
    ));
    if (!added) showInfo(context, t.watchFull);
  }

  Future<void> _freezeEntry(WatchEntry e, String addr, String value) async {
    final ok = await freezeWithGuards(context, c, [c.freezeRequest(e, addr, value)]);
    if (ok) {
      final f = c.frozenEntry(e);
      w.setFreezeValue(e.id, f?.value ?? value);
    }
  }

  Future<void> _toggleFreeze(WatchEntry e) async {
    final f = c.frozenEntry(e);
    if (f != null) {
      if (await unfreezeWithReport(context, c, f.id)) w.setFreezeValue(e.id, null);
      return;
    }
    final addr = w.addressOf(e);
    if (addr == null) return;
    final v = _live[_liveKey(e)];
    if (v == null) {
      showInfo(context, l10n(context).resultsUnreadable);
      return;
    }
    await _freezeEntry(e, addr, v);
  }

  Future<void> _unfreezeAll() async {
    final t = l10n(context);
    try {
      final n = await c.clearFreezes();
      for (final e in w.items) {
        if (e.freezeValue != null) w.setFreezeValue(e.id, null);
      }
      if (mounted) showInfo(context, t.freezeCleared(n));
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    }
  }

  Widget _syncLine() {
    final t = l10n(context);
    final (text, color, icon) = switch (w.sync) {
      WatchSync.synced => (t.watchSynced, Tokens.text2, Icons.cloud_done_outlined),
      WatchSync.syncing => (t.watchSyncing, Tokens.text2, Icons.cloud_sync_outlined),
      WatchSync.error => (t.watchSyncError, Tokens.warn, Icons.cloud_off_outlined),
      WatchSync.local => (t.watchLocal, Tokens.text2, Icons.phone_android),
    };
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 8, 8, 0),
      child: Row(children: [
        Icon(icon, size: 16, color: color),
        const SizedBox(width: 6),
        Expanded(
          child: Text(
            text,
            key: const Key('watch-sync'),
            style: TextStyle(color: color, fontSize: 13),
          ),
        ),
        if (w.sync == WatchSync.error)
          TextButton(
            key: const Key('watch-sync-retry'),
            onPressed: () => unawaited(w.retry()),
            child: Text(t.retry),
          ),
        if (c.freezes.isNotEmpty)
          TextButton.icon(
            key: const Key('unfreeze-all'),
            onPressed: _unfreezeAll,
            icon: const Icon(Icons.ac_unit, color: Tokens.freeze, size: 18),
            label: Text(t.freezeClearAll),
          ),
      ]),
    );
  }

  /// Shown as "adresse non résolue" (same rule as the row status).
  bool _unresolved(WatchEntry e) =>
      w.addressOf(e) == null &&
      c.session?.attached == true &&
      !_previous(e) &&
      !w.isLost(e) &&
      !e.hasPointer &&
      (w.resolutionKnown || !e.hasModule);

  /// "Partie précédente": the Deck tells this process from the one the address
  /// was taken in.
  bool _previous(WatchEntry e) => w.tokens && w.isStale(e);

  /// Unresolved entries whose saved address could be used. Only with an older
  /// Deck, which cannot tell game sessions apart.
  List<WatchEntry> get _usable =>
      w.tokens ? const [] : [for (final e in w.items) if (_unresolved(e) && e.addr != null) e];

  /// Explains the risk of addresses from another game session and asks before
  /// using them.
  Future<void> _confirmUseSaved(List<WatchEntry> entries) async {
    if (entries.isEmpty) return;
    final t = l10n(context);
    final one = entries.length == 1 ? entries.single : null;
    final ok = await confirm(
      context,
      key: const Key('use-saved-confirm'),
      title: t.watchUseRiskTitle,
      body: t.watchUseRiskBody,
      detail: one == null ? null : '${one.label} · ${one.addr}',
      okKey: const Key('use-saved-ok'),
      ok: one == null ? t.watchUseAllConfirm(entries.length) : t.watchUseSavedAddr(one.addr!),
    );
    if (ok && mounted) w.useSavedAddresses([for (final e in entries) e.id]);
  }

  Widget _unresolvedBanner(List<WatchEntry> usable) {
    final t = l10n(context);
    return WarnCard(
      key: const Key('watch-unresolved-banner'),
      icon: Icons.link_off,
      title: t.watchUnresolvedCount(usable.length),
      bottom: 8,
      children: [
        const SizedBox(height: 4),
        Align(
          alignment: Alignment.centerRight,
          child: TextButton(
            key: const Key('watch-use-all'),
            style: TextButton.styleFrom(minimumSize: const Size(48, 48)),
            onPressed: () => _confirmUseSaved(usable),
            child: Text(t.watchUseAll),
          ),
        ),
      ],
    );
  }

  Future<void> _relocate([WatchEntry? e]) async {
    if (_relocating) return;
    // Part of "Garder après un redémarrage": goes on to its end.
    final search = e == null ? null : keepSearchOf(c, e);
    if (search != null) return continueKeep(context, c, search.id);
    setState(() => _relocating = true);
    try {
      await relocate(context, c, entry: e);
    } finally {
      if (mounted) setState(() => _relocating = false);
    }
  }

  Future<void> _onStaleTap(WatchEntry e) async {
    if (e.source != null || keepSearchOf(c, e) != null) return _relocate(e);
    final t = l10n(context);
    await tell(
      context,
      key: const Key('stale-dialog'),
      title: t.stalePrevious,
      body: '${t.staleExplain}\n\n${t.staleNoSource(1)}',
    );
  }

  Future<void> _removeStale(List<WatchEntry> entries) async {
    final t = l10n(context);
    final ok = await confirm(
      context,
      body: t.staleRemoveConfirm(entries.length),
      okKey: const Key('stale-remove-ok'),
      ok: t.watchRemove,
    );
    if (ok) w.removeAll({for (final e in entries) e.id});
  }

  Widget _lostStatus(WatchEntry e) {
    final t = l10n(context);
    return Column(
      key: Key('lost-${e.id}'),
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(t.keepLost, style: const TextStyle(color: Tokens.warn, fontSize: 13)),
        if (e.source != null)
          TextButton(
            key: Key('lost-find-${e.id}'),
            style: TextButton.styleFrom(padding: EdgeInsets.zero),
            onPressed: _relocating ? null : () => unawaited(_relocate(e)),
            child: Text(t.staleFind),
          ),
      ],
    );
  }

  /// The game was restarted: nothing is read or changed at the old places.
  Widget _staleBanner(List<WatchEntry> stale) {
    final t = l10n(context);
    final lost = [for (final e in stale) if (e.source == null) e];
    return WarnCard(
      key: const Key('watch-stale-banner'),
      icon: Icons.history,
      title: t.stalePrevious,
      titleStyle: const TextStyle(color: Tokens.warn, fontWeight: FontWeight.w700),
      children: [
        const SizedBox(height: 6),
        Text(t.staleBanner(stale.length)),
        if (lost.length < stale.length) ...[
          const SizedBox(height: 10),
          FilledButton.icon(
            key: const Key('stale-find'),
            onPressed: _relocating ? null : () => unawaited(_relocate()),
            icon: const Icon(Icons.travel_explore),
            label: Text(t.staleFind),
          ),
        ],
        if (lost.isNotEmpty) ...[
          const SizedBox(height: 8),
          Text(t.staleNoSource(lost.length), style: const TextStyle(color: Tokens.text2)),
          Align(
            alignment: Alignment.centerRight,
            child: TextButton(
              key: const Key('stale-remove'),
              onPressed: () => unawaited(_removeStale(lost)),
              child: Text(t.staleRemove(lost.length)),
            ),
          ),
        ],
      ],
    );
  }

  Future<void> _export() {
    final game = c.game?.name ?? '';
    return exportFile(context, widget.files, game.isEmpty ? w.key : game,
        () => c.api!.exportWatchlist(w.key));
  }

  /// What there is to say about [e] below its address, if anything.
  Widget? _status(WatchEntry e, FreezeItem? frozen) {
    final t = l10n(context);
    Text warn(String key, String text) => Text(
          text,
          key: Key('$key-${e.id}'),
          style: const TextStyle(color: Tokens.warn, fontSize: 13),
        );

    if (_previous(e)) return warn('stale', t.stalePrevious);
    if (_unresolved(e)) return warn('unresolved', t.watchUnresolved);
    if (w.isLost(e)) return _lostStatus(e);
    if (frozen?.lastError case final error?) {
      return warn(
        'freeze-error',
        t.freezeFailing(freezeErrorLabel(context, error), frozen!.failures),
      );
    }
    if (frozen != null) {
      return Text(
        t.freezeActive(frozen.value),
        style: const TextStyle(color: Tokens.freeze, fontSize: 13),
      );
    }
    final addr = w.addressOf(e);
    final saved = e.freezeValue;
    if (saved == null || addr == null || !c.canFreeze(e)) return null;
    return Align(
      alignment: Alignment.centerLeft,
      child: TextButton.icon(
        key: Key('refreeze-${e.id}'),
        style: TextButton.styleFrom(padding: EdgeInsets.zero, minimumSize: const Size(48, 40)),
        onPressed: () => _freezeEntry(e, addr, saved),
        icon: const Icon(Icons.ac_unit, size: 18, color: Tokens.freeze),
        label: Text(t.freezeAgain(saved)),
      ),
    );
  }

  /// Opens the write sheet, or whatever finds the address of [e] first.
  void _onTap(WatchEntry e, ValueType type) {
    final addr = w.addressOf(e);
    if (_previous(e)) {
      unawaited(_onStaleTap(e));
    } else if (addr != null) {
      showWriteSheet(context, c, type: type, addrs: [addr], size: e.size, watchId: e.id);
    } else if (_usable.contains(e)) {
      // Saved address: offer it for this session.
      unawaited(_confirmUseSaved([e]));
    } else if (w.isLost(e) && e.source != null) {
      unawaited(_relocate(e));
    } else {
      final t = l10n(context);
      showInfo(context, c.session?.attached == true ? t.errUnresolved : t.needAttach);
    }
  }

  Future<void> _onMenu(WatchEntry e, FreezeItem? frozen, String action) async {
    switch (action) {
      case 'rename':
        final label = await askLabel(context, e.label);
        if (label != null && label.isNotEmpty) w.rename(e.id, label);
      case 'remove':
        if (frozen != null) await unfreezeWithReport(context, c, frozen.id);
        w.remove(e.id);
      case 'relocate':
        await _relocate(e);
      case 'keep':
        await startKeep(context, c, keepGroup(c, e));
      case 'cheat':
        await makeCheat(context, c, e);
      case 'use-addr':
        await _confirmUseSaved([e]);
    }
  }

  List<PopupMenuEntry<String>> _menu(WatchEntry e) {
    final t = l10n(context);
    final previous = _previous(e);
    return [
      PopupMenuItem(value: 'rename', child: Text(t.watchRename)),
      if (!previous && canMakeCheat(c, e))
        PopupMenuItem(
          key: const Key('watch-make-cheat'),
          value: 'cheat',
          child: Text(t.makeAction),
        ),
      if (canKeep(c, e) && c.keep.running == null)
        PopupMenuItem(value: 'keep', child: Text(t.keepAction)),
      if ((previous || w.isLost(e)) && e.source != null)
        PopupMenuItem(value: 'relocate', child: Text(t.staleFind)),
      if (_usable.contains(e))
        PopupMenuItem(value: 'use-addr', child: Text(t.watchUseSavedAddr(e.addr!))),
      PopupMenuItem(value: 'remove', child: Text(t.watchRemove)),
    ];
  }

  String _liveText(WatchEntry e) {
    if (w.addressOf(e) == null) return '—';
    final key = _liveKey(e);
    if (!_live.containsKey(key)) return '…';
    final live = _live[key];
    if (live == null) return l10n(context).resultsUnreadable;
    return (ValueType.fromWire(e.type)?.isString ?? false) ? '«$live»' : live;
  }

  Widget _row(WatchEntry e) {
    final type = ValueType.fromWire(e.type);
    final frozen = _previous(e) ? null : c.frozenEntry(e);
    final where = e.location ?? e.addr ?? '?';
    return ListTile(
      key: Key('watch-${e.id}'),
      minTileHeight: 72,
      onTap: type == null ? null : () => _onTap(e, type),
      title: Text(
        e.label.isEmpty ? where : e.label,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
      ),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(
            '$where · ${typeLabel(context, e.type)}',
            key: Key('watch-where-${e.id}'),
            style: mono,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
          ),
          ?_status(e, frozen),
        ],
      ),
      trailing: _trailing(e, frozen),
    );
  }

  Widget _trailing(WatchEntry e, FreezeItem? frozen) {
    final t = l10n(context);
    final color = frozen != null ? Tokens.freeze : null;
    final canToggle =
        c.session?.attached == true && (w.addressOf(e) != null || frozen != null);
    return Row(mainAxisSize: MainAxisSize.min, children: [
      ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 110),
        child: Text(
          _liveText(e),
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(fontSize: 20, fontWeight: FontWeight.w600, color: color),
        ),
      ),
      if (c.canFreeze(e))
        IconButton(
          key: Key('freeze-${e.id}'),
          tooltip: frozen != null ? t.actionUnfreeze : t.actionFreeze,
          onPressed: canToggle ? () => _toggleFreeze(e) : null,
          icon: Icon(Icons.ac_unit, color: color),
        ),
      PopupMenuButton<String>(
        key: Key('watch-menu-${e.id}'),
        onSelected: (action) => _onMenu(e, frozen, action),
        itemBuilder: (_) => _menu(e),
      ),
    ]);
  }

  Widget _bottomBar() {
    final t = l10n(context);
    final items = w.items;
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 0, 12, 12),
      child: Row(children: [
        Expanded(
          child: OutlinedButton.icon(
            onPressed: items.length >= w.maxItems ? null : _addManual,
            icon: const Icon(Icons.add),
            label: Text(t.watchAddManual),
          ),
        ),
        if (c.tablesSupported && items.isNotEmpty) ...[
          const SizedBox(width: 8),
          IconButton.outlined(
            key: const Key('watch-export'),
            tooltip: t.watchExport,
            style: IconButton.styleFrom(minimumSize: const Size(56, 56)),
            onPressed: w.sync == WatchSync.synced ? () => unawaited(_export()) : null,
            icon: const Icon(Icons.save_alt),
          ),
        ],
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final items = w.items;
    final usable = _usable;
    final stale = [for (final e in items) if (_previous(e) && keepSearchOf(c, e) == null) e];
    // In the list, so that they never squeeze it out of a small screen.
    final banners = [
      ...keepCards(context, c),
      if (usable.isNotEmpty) _unresolvedBanner(usable),
      if (stale.isNotEmpty) _staleBanner(stale),
    ];
    return Column(children: [
      _syncLine(),
      Expanded(
        child: items.isEmpty && banners.isEmpty
            ? Center(
                child: Padding(
                  padding: const EdgeInsets.all(24),
                  child: Text(l10n(context).watchEmpty, textAlign: TextAlign.center),
                ),
              )
            : ListView.builder(
                itemCount: banners.length + items.length,
                itemBuilder: (_, i) =>
                    i < banners.length ? banners[i] : _row(items[i - banners.length]),
              ),
      ),
      _bottomBar(),
    ]);
  }
}
