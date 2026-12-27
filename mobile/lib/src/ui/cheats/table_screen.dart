// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/tables.dart';
import '../../state/app_controller.dart';
import '../../util/device_files.dart';
import '../../values/value_codec.dart';
import '../widgets/guard_dialogs.dart';
import 'table_actions.dart';
import 'table_texts.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/dialogs.dart';

/// One table: on/off cheats, values, and what cannot be used with the reason in
/// plain words.
class TableScreen extends StatefulWidget {
  const TableScreen({
    super.key,
    required this.controller,
    required this.table,
    this.files = const DeviceFiles(),
    this.highlight,
  });
  final AppController controller;
  final TableSummary table;

  /// Entry just made, shown first.
  final String? highlight;
  final DeviceFiles files;
  @override
  State<TableScreen> createState() => _TableScreenState();
}

class _TableScreenState extends State<TableScreen> {
  /// Larger tables open with their groups closed.
  static const _openAllMax = 60;

  /// Values read at each load: enough for what fits on a few screens.
  static const _readMax = 200;

  Object? _error;
  bool _loading = false;
  bool _deleted = false;

  /// Groups the user toggled away from their default state.
  final Set<String> _toggled = {};
  final Set<String> _busyPatches = {};

  /// Value of each resolved entry at the last load.
  Map<String, String> _values = {};
  String? _session;

  /// The Deck checks patterns for a few seconds per request: the tree is
  /// asked again while some cheats are not checked, a bounded number of times.
  static const _recheckMax = 12;
  int _rechecks = 0;

  /// Reloads left while the game fills the variables of a cheat just enabled.
  static const _captureMax = 15;
  int _captures = 0;
  Timer? _recheck;

  AppController get c => widget.controller;
  String get _id => widget.table.id;
  String get _name => widget.table.name;

  @override
  void initState() {
    super.initState();
    _session = c.sessionId;
    c.addListener(_onController);
    unawaited(_load());
  }

  @override
  void dispose() {
    _recheck?.cancel();
    c.removeListener(_onController);
    super.dispose();
  }

  /// Attach, detach or game restart: addresses and patch states change.
  void _onController() {
    if (_session == c.sessionId) return;
    _session = c.sessionId;
    _values = {};
    _rechecks = 0;
    unawaited(_load());
  }

  Future<void> _load() async {
    if (_deleted) return;
    final sid = _session;
    setState(() => _loading = true);
    try {
      final table = await c.tables.open(_id);
      if (!mounted || sid != _session) return;
      setState(() => _error = null);
      _scheduleReload(table);
      await _read(table, sid);
    } on ApiException catch (e) {
      if (mounted && sid == _session) setState(() => _error = e);
    } finally {
      if (mounted && sid == _session) setState(() => _loading = false);
    }
  }

  /// Loads again while the Deck still checks patterns, or while the game fills
  /// the variables of a cheat just enabled.
  void _scheduleReload(CtTable table) {
    void reloadIn(int seconds) {
      _recheck?.cancel();
      _recheck = Timer(Duration(seconds: seconds), () => unawaited(_load()));
    }

    final all = table.all;
    _recheck?.cancel();
    if (_rechecks < _recheckMax &&
        all.any((e) => e.kind == CtKind.patch && e.reason == 'not_checked')) {
      _rechecks++;
      reloadIn(1);
    }
    if (_captures > 0 &&
        all.any((e) => e.needsLocate) &&
        all.any((e) => e.addsCode && e.state == PatchState.active)) {
      _captures--;
      reloadIn(2);
    }
  }

  Future<void> _read(CtTable table, String? sid) async {
    if (sid == null) return;
    final entries = [
      for (final e in table.all)
        if (e.kind == CtKind.value && _canAdd(e)) e
    ].take(min(_readMax, c.caps?.limits.readItems ?? _readMax)).toList();
    if (entries.isEmpty) return;
    try {
      final maxSize = c.caps?.limits.readSize ?? 1024;
      final got = await c.api!.read([
        for (final e in entries)
          (
            addr: e.resolved!,
            type: e.type!,
            size: ValueType.fromWire(e.type)!.isVariable && e.size != null
                ? min(e.size!, maxSize)
                : null
          )
      ]);
      if (!mounted || sid != _session) return;
      setState(() => _values = {
            for (var i = 0; i < got.length && i < entries.length; i++)
              if (got[i].error == null) entries[i].id: ?got[i].value
          });
    } on ApiException {
      // The addresses are enough to go on; values come back on refresh.
    }
  }

  Future<bool> _confirm(String title, String body, String ok) => confirm(
        context,
        key: const Key('patch-confirm'),
        title: title,
        body: body,
        okKey: const Key('patch-confirm-ok'),
        ok: ok,
      );

  /// Answer to a 428. Turning on: explained once per table, then
  /// `confirm:true` is sent directly. Turning off only asks for a cheat left
  /// in the game by a daemon that was killed, and then always.
  Future<bool> _confirmPatch(CtEntry e, bool on) async {
    final t = l10n(context);
    if (!on) {
      return _confirm(
          t.patchOffConfirmTitle(e.label), t.patchOffConfirmBody, t.patchOffConfirmOk);
    }
    final ok = await _confirm(t.patchConfirmTitle(e.label), t.patchConfirmBody, t.patchConfirmOk);
    if (ok) c.tables.setConfirmed(_id);
    return ok;
  }

  /// Asks the Deck, a second time once the user confirmed; null when the user
  /// did not, or left.
  Future<PatchState?> _setPatch(CtEntry e, bool on, String? sid) async {
    var confirmed = on && c.tables.confirmed(_id);
    while (true) {
      c.checkSession(sid);
      try {
        return await c.tables.setPatch(_id, e.id, enabled: on, confirm: confirmed);
      } on ApiException catch (err) {
        if (err.code != 'confirmation_required' || confirmed || !mounted) rethrow;
        if (!await _confirmPatch(e, on) || !mounted) return null;
        confirmed = true;
      }
    }
  }

  /// Turns a cheat on or off. The switch only follows the state given by the
  /// Deck: one request can change several entries (shared patches).
  Future<void> _toggle(CtEntry e, bool on) async {
    final t = l10n(context);
    final sid = c.sessionId;
    if (on) {
      if (!await passGuards(context, c) || !mounted) return;
    }
    setState(() => _busyPatches.add(e.id));
    try {
      final s = await _setPatch(e, on, sid);
      if (s == null) return;
      if (mounted && (s == PatchState.active) == on) {
        showInfo(context, on ? t.patchEnabled(e.label) : t.patchDisabled(e.label));
      }
      if (mounted && e.addsCode) {
        _captures = on ? _captureMax : 0;
        unawaited(_load());
      }
    } on ApiException catch (err) {
      if (!mounted) return;
      if (err.code == 'write_guard') {
        c.noteGuard(err);
        await showGuardDialog(context, err);
      } else {
        final other = c.tables.tree('${err.details['table']}')?.find('${err.details['entry']}');
        await showTableError(context, err, on ? TableOp.patchOn : TableOp.patchOff,
            title: on ? t.patchRefusedTitle(e.label) : t.patchNotDisabledTitle(e.label),
            overlap: other?.label);
        if (mounted) unawaited(_load()); // Show the real state.
      }
    } finally {
      if (mounted) setState(() => _busyPatches.remove(e.id));
    }
  }

  Future<void> _add(Iterable<CtEntry> entries) async {
    final sid = _session;
    try {
      c.checkSession(sid);
      final r = await addResolved(c, _id, entries);
      if (mounted) showInfo(context, locatedText(context, r, added: true));
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    }
  }

  Future<void> _export() =>
      exportFile(context, widget.files, _name, () => c.tables.export(_id));

  Future<void> _delete() async {
    final t = l10n(context);
    final ok = await confirm(
      context,
      key: const Key('table-delete-confirm'),
      title: t.tableDeleteTitle(_name),
      body: t.tableDeleteBody,
      okKey: const Key('table-delete-ok'),
      ok: t.tableDelete,
    );
    if (!ok || !mounted) return;
    try {
      _deleted = true;
      await c.tables.delete(_id);
      if (!mounted) return;
      final messenger = ScaffoldMessenger.of(context);
      Navigator.of(context).pop();
      messenger.showSnackBar(SnackBar(content: Text(t.tableDeleted)));
    } on ApiException catch (e) {
      _deleted = false;
      if (mounted) await showTableError(context, e, TableOp.delete);
      if (mounted) unawaited(_load());
    }
  }

  /// Removes one cheat made with the app.
  Future<void> _deleteCheat(CtEntry e) async {
    final t = l10n(context);
    final ok = await confirm(
      context,
      key: const Key('cheat-delete-confirm'),
      body: t.makeDelete(e.label),
      okKey: const Key('cheat-delete-ok'),
      ok: t.tableDelete,
    );
    if (!ok || !mounted) return;
    try {
      final last = (c.tables.tree(_id)?.entries.length ?? 0) <= 1;
      _deleted = last;
      await c.tables.deleteCheat(e.id);
      if (!mounted) return;
      if (last) {
        Navigator.of(context).pop();
      } else {
        await _load();
      }
    } on ApiException catch (err) {
      _deleted = false;
      if (mounted) await showTableError(context, err, TableOp.delete);
      if (mounted) unawaited(_load());
    }
  }

  bool _usable(CtEntry e) =>
      e.kind == CtKind.patch || e.kind == CtKind.value || e.children.any(_usable);

  bool _isOpen(CtEntry e, bool openAll) => openAll != _toggled.contains(e.id);

  /// Visible rows: entries with something usable below them.
  List<(CtEntry, int)> _rows(CtTable table, bool openAll) {
    final out = <(CtEntry, int)>[];
    void walk(List<CtEntry> l, int depth) {
      for (final e in l) {
        if (!_usable(e)) continue;
        out.add((e, depth));
        final isHeader = e.kind == CtKind.group || e.kind == CtKind.unsupported;
        if (!isHeader || _isOpen(e, openAll)) walk(e.children, depth + 1);
      }
    }

    walk(table.entries, 0);
    return out;
  }

  Widget _groupRow(CtEntry e, double indent, bool openAll) => ListTile(
        key: Key('group-${e.id}'),
        contentPadding: EdgeInsets.only(left: 16 + indent, right: 16),
        minTileHeight: 52,
        onTap: () => setState(
            () => _toggled.contains(e.id) ? _toggled.remove(e.id) : _toggled.add(e.id)),
        title: Text(e.label, style: Theme.of(context).textTheme.titleSmall),
        trailing: Icon(_isOpen(e, openAll) ? Icons.expand_less : Icons.expand_more),
      );

  (String, Color) _patchStatus(CtEntry e, bool attached) {
    final t = l10n(context);
    if (!attached) return (t.patchUnavailable, Tokens.text2);
    return switch ((e.state, e.reason)) {
      (PatchState.active, _) => (t.patchOn, Tokens.accent),
      (PatchState.inactive, _) => (t.patchOff, Tokens.text2),
      (PatchState.mismatch, 'pattern_not_found') => (t.patchPattern, Tokens.warn),
      (PatchState.mismatch, 'pattern_ambiguous') => (t.patchAmbiguous, Tokens.warn),
      (PatchState.mismatch, _) => (t.patchMismatch, Tokens.warn),
      (PatchState.unavailable, 'not_checked') => (t.patchNotChecked, Tokens.text2),
      (PatchState.unavailable, 'permission_denied') => (t.tableErrPermission, Tokens.text2),
      (PatchState.unavailable, _) => (t.patchNotFound, Tokens.text2),
    };
  }

  Widget _patchRow(CtEntry e, double indent) {
    final t = l10n(context);
    final attached = c.session?.attached == true;
    final busy = _busyPatches.contains(e.id);
    final on = e.state == PatchState.active;
    final usable = attached && c.caps?.patches == true && (on || e.state == PatchState.inactive);
    final (text, color) = _patchStatus(e, attached);
    final row = SwitchListTile(
      key: Key('patch-${e.id}'),
      selected: e.id == widget.highlight,
      contentPadding: EdgeInsets.only(left: 16 + indent, right: 16),
      value: on && attached,
      onChanged: usable && !busy ? (v) => unawaited(_toggle(e, v)) : null,
      secondary: busy
          ? const SizedBox(width: 24, height: 24, child: CircularProgressIndicator(strokeWidth: 2))
          : Icon(Icons.auto_fix_high, color: on && attached ? Tokens.accent : null),
      title: Text(e.label),
      subtitle: Text(text, key: Key('patch-state-${e.id}'), style: TextStyle(color: color)),
    );
    if (!widget.table.made) return row;
    return Row(children: [
      Expanded(child: row),
      IconButton(
        key: Key('cheat-delete-${e.id}'),
        tooltip: t.tableDelete,
        onPressed: busy ? null : () => unawaited(_deleteCheat(e)),
        icon: const Icon(Icons.delete_outline),
      ),
    ]);
  }

  /// The address of [e] is known and its value can be read.
  static bool _canAdd(CtEntry e) => e.resolved != null && locatedValue(e, e.resolved!) != null;

  Widget _valueRow(CtEntry e, double indent) {
    final t = l10n(context);
    final watched = c.watchlist.follows(_id, e.id);
    final v = _values[e.id];
    final sub = switch (e) {
      _ when watched => t.valueWatched,
      _ when e.locatable => t.valueSearchable,
      _ when e.needsLocate => t.valueNotLocatable,
      _ when e.resolved == null && c.session?.attached == true => t.watchUnresolved,
      _ => null,
    };
    return ListTile(
      key: Key('value-${e.id}'),
      contentPadding: EdgeInsets.only(left: 16 + indent, right: 8),
      minTileHeight: 56,
      title: Text(e.label),
      subtitle: sub == null
          ? null
          : Text(
              sub,
              style: TextStyle(color: watched ? Tokens.accent : Tokens.text2, fontSize: 13),
            ),
      trailing: Row(mainAxisSize: MainAxisSize.min, children: [
        if (v != null)
          ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 130),
            child: Text(e.display(v),
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600)),
          ),
        if (watched)
          const SizedBox(width: 48, height: 48, child: Icon(Icons.check, color: Tokens.accent))
        else if (_canAdd(e))
          IconButton(
            key: Key('value-add-${e.id}'),
            tooltip: t.actionWatch,
            onPressed: () => unawaited(_add([e])),
            icon: const Icon(Icons.add),
          ),
      ]),
    );
  }

  Widget _locateCard(CtTable table, String symbol, List<CtEntry> entries) {
    final t = l10n(context);
    final done = entries.every((e) => c.watchlist.follows(_id, e.id));
    final names = [for (final e in entries.take(4)) if (e.label.isNotEmpty) e.label].join(', ');
    void find() => unawaited(openLocate(context, c, table, symbol, addMissing: true));
    return Card(
      key: Key('locate-card-$symbol'),
      margin: const EdgeInsets.fromLTRB(12, 8, 12, 4),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Text(
            entries.length > 4 ? '$names…' : names,
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const SizedBox(height: 6),
          Text(done ? t.locateCardDone : t.locateCardBody(entries.length)),
          const SizedBox(height: 12),
          if (done) ...[
            FilledButton.icon(
              key: const Key('locate-see-watch'),
              onPressed: () => _goToTab(3),
              icon: const Icon(Icons.visibility),
              label: Text(t.locateSeeWatch),
            ),
            TextButton(key: Key('locate-$symbol'), onPressed: find, child: Text(t.locateAgain)),
          ] else
            FilledButton.icon(
              key: Key('locate-$symbol'),
              onPressed: c.session?.attached == true ? find : null,
              icon: const Icon(Icons.travel_explore),
              label: Text(t.locateTitle),
            ),
        ]),
      ),
    );
  }

  Widget _unsupported(List<(String, CtIssue)> issues) {
    final t = l10n(context);
    return Card(
      margin: const EdgeInsets.fromLTRB(12, 12, 12, 24),
      clipBehavior: Clip.antiAlias,
      child: ExpansionTile(
        key: const Key('unsupported'),
        shape: const Border(),
        title: Text(t.tableUnsupportedTitle(issues.length)),
        childrenPadding: const EdgeInsets.only(bottom: 8),
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 8),
            child: Text(t.tableUnsupportedHint, style: const TextStyle(color: Tokens.text2)),
          ),
          for (final (label, i) in issues.take(200))
            ListTile(
              title: label.isEmpty ? null : Text(label),
              subtitle: Text(ctReasonText(context, i.reason)),
              onTap: i.detail == null || i.detail!.isEmpty
                  ? null
                  : () => tell(
                        context,
                        title: t.tableUnsupportedLine,
                        body: i.detail!,
                        style: mono,
                      ),
            ),
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Scaffold(
      appBar: AppBar(
        title: Text(_name.isEmpty ? t.tableUnnamed : _name, overflow: TextOverflow.ellipsis),
        actions: [
          PopupMenuButton<String>(
            key: const Key('table-menu'),
            onSelected: (v) => unawaited(v == 'export' ? _export() : _delete()),
            itemBuilder: (_) => [
              PopupMenuItem(value: 'export', child: Text(t.tableExport)),
              PopupMenuItem(value: 'delete', child: Text(t.tableDelete)),
            ],
          ),
        ],
      ),
      body: SafeArea(
        child: ListenableBuilder(
          listenable: Listenable.merge([c, c.tables, c.watchlist]),
          builder: (context, _) => _body(context),
        ),
      ),
    );
  }

  Widget _notLoaded() {
    final t = l10n(context);
    if (_error == null) return const Center(child: CircularProgressIndicator());
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          Text(tableErrorText(context, _error!, TableOp.open), textAlign: TextAlign.center),
          const SizedBox(height: 16),
          FilledButton(
            onPressed: _loading ? null : () => unawaited(_load()),
            child: Text(t.retry),
          ),
        ]),
      ),
    );
  }

  Widget _attachHint() {
    final t = l10n(context);
    return Card(
      key: const Key('table-attach-hint'),
      margin: const EdgeInsets.fromLTRB(12, 8, 12, 4),
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(t.tableAttachHint),
          TextButton(
            key: const Key('table-go-game'),
            onPressed: () => _goToTab(0),
            child: Text(t.goToGame),
          ),
        ]),
      ),
    );
  }

  void _goToTab(int tab) {
    Navigator.of(context).popUntil((r) => r.isFirst);
    c.tabIndex = tab;
  }

  /// What is shown above the rows of [table].
  List<Widget> _top(CtTable table, List<CtEntry> all, {required bool nothingUsable}) {
    final t = l10n(context);
    final attached = c.session?.attached == true;
    final toAdd = [
      for (final e in all)
        if (e.kind == CtKind.value && _canAdd(e) && !c.watchlist.follows(_id, e.id)) e
    ];
    Widget note(String text) => Padding(padding: const EdgeInsets.all(16), child: Text(text));
    return [
      if (_loading) const LinearProgressIndicator(minHeight: 2) else const SizedBox(height: 2),
      if (!attached) _attachHint(),
      if (attached && c.caps?.patches != true && all.any((e) => e.kind == CtKind.patch))
        note(t.tablePatchesHint),
      if (table.truncated) note(t.tableTruncated),
      for (final g in table.locateGroups.entries) _locateCard(table, g.key, g.value),
      if (toAdd.length > 1)
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
          child: OutlinedButton.icon(
            key: const Key('value-add-all'),
            onPressed: () => unawaited(_add(toAdd)),
            icon: const Icon(Icons.playlist_add),
            label: Text(t.valueAddAll(toAdd.length)),
          ),
        ),
      if (nothingUsable) note(t.tableNothingUsable),
    ];
  }

  Widget _row(CtEntry e, int depth, bool openAll) {
    final indent = min(depth, 4) * 12.0;
    return switch (e.kind) {
      CtKind.patch => _patchRow(e, indent),
      CtKind.value => _valueRow(e, indent),
      _ => _groupRow(e, indent, openAll),
    };
  }

  Widget _body(BuildContext context) {
    final table = c.tables.tree(_id);
    if (table == null) return _notLoaded();
    final all = table.all.toList();
    final openAll = all.length <= _openAllMax;
    final rows = _rows(table, openAll);
    final top = _top(table, all, nothingUsable: rows.isEmpty);
    final issues = <(String, CtIssue)>[
      for (final e in all)
        if (e.kind == CtKind.unsupported) (e.label, CtIssue(e.reason ?? '', e.detail)),
      for (final i in table.unsupported) ('', i),
    ];
    return RefreshIndicator(
      onRefresh: () {
        _rechecks = 0;
        return _load();
      },
      child: ListView.builder(
        key: const Key('table-list'),
        physics: const AlwaysScrollableScrollPhysics(),
        itemCount: top.length + rows.length + (issues.isEmpty ? 0 : 1),
        itemBuilder: (_, i) {
          if (i < top.length) return top[i];
          if (i - top.length >= rows.length) return _unsupported(issues);
          final (e, depth) = rows[i - top.length];
          return _row(e, depth, openAll);
        },
      ),
    );
  }
}
