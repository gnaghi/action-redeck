// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:math';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../state/app_controller.dart';
import '../../state/watchlist.dart';
import '../../values/value_codec.dart';
import '../watchlist/freeze_actions.dart';
import '../watchlist/keep_actions.dart';
import '../cheats/make_cheat_screen.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/zero_results_help.dart';
import 'write_sheet.dart';

/// Paginated results with infinite scroll. While visible, the values of the
/// rows on screen are re-read about once a second (POST /read, at most
/// `limits.read_items` rows).
class ResultsScreen extends StatefulWidget {
  const ResultsScreen({super.key, required this.controller, required this.active});
  final AppController controller;

  /// True when this tab is shown and the app is in the foreground.
  final bool active;
  @override
  State<ResultsScreen> createState() => _ResultsScreenState();
}

class _ResultsScreenState extends State<ResultsScreen> {
  static const rowHeight = 72.0;
  static const pageSize = 100;

  /// Upper bound for "write all results" (pages of 500 to collect addresses).
  static const writeAllMax = 10000;

  /// Few enough results to make a cheat of each.
  static const cheatMax = 8;

  /// Above this the results are mostly noise: their names are not asked for.
  static const namesMax = 1000;

  final _scroll = ScrollController();
  final List<ResultItem> _items = [];
  final Map<String, String?> _live = {};
  final Set<String> _selected = {};

  /// Names given by the game, by address.
  final Map<String, ({String name, String object})> _names = {};
  int _total = 0;
  String? _type;
  bool _loading = false;
  bool _refreshing = false;
  int _version = -1;
  Timer? _timer;

  AppController get c => widget.controller;
  int get _pageLimit => min(pageSize, c.caps?.limits.resultsPage ?? 500);

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_onScroll);
    c.addListener(_onController);
    _onController();
    _syncTimer();
  }

  /// Encoded size of bytes/string results (the searched length), null for
  /// numbers. Falls back to the length of the shown value.
  int? _sizeOf(ResultItem it) {
    final vt = _typeOf(it);
    if (vt == null || !vt.isVariable) return null;
    final s = c.scanValueSize;
    if (s != null && s > 0) return s;
    final v = it.value;
    return v == null || v.isEmpty ? null : encodedSize(vt, v);
  }

  String? _currentValue(ResultItem it) {
    final key = _keyOf(it);
    return _live.containsKey(key) ? _live[key] : it.value;
  }

  FreezeRequest? _freezeReq(ResultItem it) {
    final v = _currentValue(it);
    final vt = _typeOf(it);
    if (v == null || vt == null) return null;
    return FreezeRequest(addr: it.addr, type: vt.wire, value: v, size: _sizeOf(it));
  }

  String _labelOf(ResultItem it) => _names[it.addr]?.name ?? it.location ?? it.addr;

  Future<void> _loadNames(List<ResultItem> items) async {
    final api = c.api;
    if (api == null || c.caps?.valueNames != true || _total > namesMax) return;
    final v = _version;
    try {
      final names = await api.names({for (final it in items) it.addr}.toList());
      if (mounted && v == _version) setState(() => _names.addAll(names));
    } on ApiException {
      // Only a help: the address stays.
    }
  }

  /// What a cheat can be made of among [items].
  List<CheatTarget> _cheatTargets(Iterable<ResultItem> items) => [
        if (c.makeCheatsSupported && c.session?.attached == true)
          for (final it in items)
            if (_typeOf(it) case final vt? when vt.isNumeric && !vt.isAll)
              CheatTarget(label: _labelOf(it), addr: it.addr, type: vt.wire),
      ];

  WatchEntry _watchEntry(ResultItem it, ValueType vt) => WatchEntry(
        id: WatchEntry.newId(),
        type: vt.wire,
        label: _labelOf(it),
        size: _sizeOf(it),
        addr: it.addr,
        module: it.module,
        offset: it.offset,
      );

  Future<void> _toggleFreeze(ResultItem it) async {
    final f = c.frozenAt(it.addr, _typeOf(it)?.wire ?? '');
    if (f != null) {
      await unfreezeWithReport(context, c, f.id);
      return;
    }
    final r = _freezeReq(it);
    if (r == null) {
      showInfo(context, l10n(context).resultsUnreadable);
      return;
    }
    await freezeWithGuards(context, c, [r]);
  }

  Future<void> _freezeSelected() async {
    final reqs = [
      for (final it in _selectedItems)
        if (c.frozenAt(it.addr, _typeOf(it)?.wire ?? '') == null) ?_freezeReq(it)
    ];
    if (reqs.isEmpty) return;
    if (await freezeWithGuards(context, c, reqs) && mounted) setState(_selected.clear);
  }

  @override
  void didUpdateWidget(covariant ResultsScreen old) {
    super.didUpdateWidget(old);
    _syncTimer();
    if (widget.active && !old.active && _version == c.resultsVersion) _reloadVisible();
  }

  @override
  void dispose() {
    _timer?.cancel();
    c.removeListener(_onController);
    _scroll.dispose();
    super.dispose();
  }

  void _syncTimer() {
    if (widget.active && _timer == null) {
      _timer = Timer.periodic(const Duration(seconds: 1), (_) => _refreshVisible());
    } else if (!widget.active) {
      _timer?.cancel();
      _timer = null;
    }
  }

  void _onController() {
    if (_version != c.resultsVersion && c.api != null && c.session?.attached == true) {
      _version = c.resultsVersion;
      _items.clear();
      _live.clear();
      _names.clear();
      _selected.clear();
      _total = 0;
      if (_scroll.hasClients) _scroll.jumpTo(0);
      unawaited(_loadMore());
    }
  }

  void _onScroll() {
    if (_scroll.position.pixels > _scroll.position.maxScrollExtent - rowHeight * 10) {
      unawaited(_loadMore());
    }
  }

  Future<void> _loadMore() async {
    if (_loading || c.api == null) return;
    if (_items.isNotEmpty && _items.length >= _total) return;
    _loading = true;
    final v = _version;
    var stale = false;
    try {
      final page = await c.api!.results(offset: _items.length, limit: _pageLimit);
      if (!mounted) return;
      if (v != _version) {
        // The result set changed during the request: load the new one.
        stale = true;
        return;
      }
      setState(() {
        _total = page.total;
        _type = page.type;
        _items.addAll(page.items);
      });
      unawaited(_loadNames(page.items));
    } on ApiException catch (e) {
      if (mounted && e.code != 'no_scan' && e.code != 'no_process') showError(context, e);
      _total = _items.length;
    } finally {
      _loading = false;
      if (mounted) setState(() {});
      if (stale && mounted) unawaited(_loadMore());
    }
  }

  void _reloadVisible() => unawaited(_refreshVisible());

  (int, int) _visibleRange() {
    if (!_scroll.hasClients || _items.isEmpty) return (0, min(_items.length, 20));
    final first = (_scroll.offset / rowHeight).floor().clamp(0, _items.length);
    final count = (_scroll.position.viewportDimension / rowHeight).ceil() + 1;
    return (first, min(_items.length, first + count));
  }

  Future<void> _refreshVisible() async {
    if (_refreshing || !widget.active || c.scan != null || c.api == null || _type == null) return;
    final (a, b) = _visibleRange();
    if (b <= a) return;
    final limit = c.caps?.limits.readItems ?? 200;
    final rows = [
      for (final r in _items.sublist(a, min(b, a + limit)))
        if (_typeOf(r) != null) r
    ];
    if (rows.isEmpty) return;
    _refreshing = true;
    final v = _version;
    try {
      final read = await c.api!.read([
        for (final r in rows) (addr: r.addr, type: _typeOf(r)!.wire, size: _sizeOf(r))
      ]);
      if (!mounted || v != _version) return;
      setState(() {
        // Answers come in the order of the request.
        for (var i = 0; i < read.length && i < rows.length; i++) {
          _live[_keyOf(rows[i])] = read[i].error == null ? read[i].value : null;
        }
      });
    } on ApiException {
      // Transient; the connection indicator shows real outages.
    } finally {
      _refreshing = false;
    }
  }

  ValueType? get _vt => ValueType.fromWire(_type ?? c.session?.type);

  /// Session of type "all": every result carries its own type.
  bool get _isAll => _vt?.isAll ?? false;

  /// Type to read, write, freeze and watch [it] with: its own type in an
  /// "all" session (never "all" itself), the session type otherwise.
  ValueType? _typeOf(ResultItem it) {
    final own = ValueType.fromWire(it.type);
    if (own != null && !own.isAll) return own;
    final vt = _vt;
    return vt == null || vt.isAll ? null : vt;
  }

  /// Identity of a row. An "all" scan can list the same address several
  /// times, once per matching type (8169 is an int16, an int32 and an int64
  /// at the same place): the address alone would select them together.
  String _keyOf(ResultItem it) => _isAll ? '${it.addr}-${it.type}' : it.addr;

  /// Addresses grouped by their type, in a stable order.
  Map<ValueType, List<String>> _groupByType(Iterable<ResultItem> items) {
    final out = <ValueType, List<String>>{};
    for (final it in items) {
      final vt = _typeOf(it);
      if (vt != null) (out[vt] ??= []).add(it.addr);
    }
    return out;
  }

  /// Opens the write sheet for [items]; several types (an "all" session)
  /// are written type by type with the same value.
  Future<void> _writeItems(List<ResultItem> items) async {
    final groups = _groupByType(items);
    if (groups.isEmpty) {
      showInfo(context, l10n(context).resultsUnreadable);
      return;
    }
    final addrs = [for (final g in groups.values) ...g];
    final first = items.firstWhere((e) => _typeOf(e) != null);
    await showWriteSheet(context, c,
        type: groups.keys.first,
        addrs: addrs,
        size: _sizeOf(first),
        groups: groups.length > 1 ? groups : null);
  }

  void _toggleSelected(ResultItem it) {
    final key = _keyOf(it);
    setState(() => _selected.contains(key) ? _selected.remove(key) : _selected.add(key));
  }

  Future<void> _onTap(ResultItem it) async {
    if (_selected.isNotEmpty) return _toggleSelected(it);
    final type = _typeOf(it);
    if (type == null) return;
    final sid = c.sessionId;
    // Computed now: what the sheet offers is what gets done, even if the list
    // changes while it is open.
    final actions = _actions(it, type);
    final run = await showModalBottomSheet<Future<void> Function()>(
      context: context,
      useSafeArea: true,
      isScrollControlled: true,
      builder: (_) => _ActionSheet(header: _actionHeader(it, type), actions: actions),
    );
    if (!mounted || run == null || !_sameSession(sid)) return;
    await run();
  }

  Widget _actionHeader(ResultItem it, ValueType type) {
    final name = _names[it.addr];
    final details = [
      ?name?.object,
      if (it.location != null || name != null) it.addr,
      typeLabel(context, type.wire),
    ].join('  ·  ');
    return ListTile(
      title: name == null ? Text(it.location ?? it.addr, style: mono) : Text(name.name),
      subtitle: Text(details, style: mono),
    );
  }

  List<_Action> _actions(ResultItem it, ValueType type) {
    final t = l10n(context);
    final frozen = c.frozenAt(it.addr, type.wire) != null;
    final one = _cheatTargets([it]);
    // Few results left often change together: offered at once.
    final every = _total > 1 && _total <= cheatMax && _items.length == _total
        ? _cheatTargets(_items)
        : const <CheatTarget>[];
    return [
      // Second step of "Garder après un redémarrage" for values found by hand.
      for (final w in keepWanted(c))
        if (w.entry.type == type.wire)
          _Action(
            'action-keep-${w.entry.id}',
            const Icon(Icons.push_pin, color: Tokens.accent),
            t.keepThisIs(w.entry.label),
            () => keepFoundByHand(context, c, w.search, w.entry, it.addr),
          ),
      _Action(
        'action-write',
        const Icon(Icons.edit),
        t.actionWrite,
        () => showWriteSheet(context, c, type: type, addrs: [it.addr], size: _sizeOf(it)),
      ),
      _Action('action-watch', const Icon(Icons.visibility), t.actionWatch, () async {
        final ok = c.watchlist.add(_watchEntry(it, type));
        showInfo(context, ok ? t.watchAdded : t.watchFull);
      }),
      if (c.freezeSupported)
        _Action(
          'action-freeze',
          Icon(Icons.ac_unit, color: frozen ? Tokens.freeze : null),
          frozen ? t.actionUnfreeze : t.actionFreeze,
          () => _toggleFreeze(it),
        ),
      if (one.isNotEmpty)
        _Action(
          'action-cheat',
          const Icon(Icons.auto_fix_high),
          t.makeAction,
          () => makeCheats(context, c, one),
        ),
      if (every.length > 1)
        _Action(
          'action-cheat-all',
          const Icon(Icons.auto_awesome),
          t.makeAll(every.length),
          () => makeCheats(context, c, every),
          help: t.makeAllHelp,
        ),
    ];
  }

  /// The addresses in hand were read in process [sid]; if the game was
  /// restarted meanwhile, says so instead of using them.
  bool _sameSession(String? sid) {
    try {
      c.checkSession(sid);
      return true;
    } on ApiException catch (e) {
      showError(context, e);
      return false;
    }
  }

  Future<void> _writeAll() async {
    final t = l10n(context);
    if (_vt == null) return;
    if (_total > writeAllMax) {
      showInfo(context, t.resultsWriteAllTooMany(_total, writeAllMax));
      return;
    }
    final all = <ResultItem>[];
    final sid = c.sessionId;
    try {
      showInfo(context, t.resultsLoadingAll);
      final page = c.caps?.limits.resultsPage ?? 500;
      while (all.length < _total) {
        final p = await c.api!.results(offset: all.length, limit: page);
        if (p.items.isEmpty) break;
        all.addAll(p.items);
      }
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
      return;
    }
    if (!mounted || all.isEmpty || !_sameSession(sid)) return;
    ScaffoldMessenger.of(context).hideCurrentSnackBar();
    await _writeItems(all);
  }

  Iterable<ResultItem> get _selectedItems =>
      _items.where((it) => _selected.contains(_keyOf(it)));

  List<CheatTarget> get _selectedTargets => _cheatTargets(_selectedItems);

  Future<void> _writeSelected() async {
    await _writeItems(_selectedItems.toList());
    if (mounted) setState(_selected.clear);
  }

  void _watchSelected() {
    final t = l10n(context);
    var added = 0;
    for (final it in _selectedItems) {
      final vt = _typeOf(it);
      if (vt != null && c.watchlist.add(_watchEntry(it, vt))) added++;
    }
    setState(_selected.clear);
    showInfo(context, added > 0 ? t.watchAddedN(added) : t.watchFull);
  }

  @override
  Widget build(BuildContext context) {
    if (_items.isEmpty) return _empty();
    final selecting = _selected.isNotEmpty;
    return Column(children: [
      _header(selecting),
      Expanded(
        child: ListView.builder(
          key: const Key('results-list'),
          controller: _scroll,
          itemExtent: rowHeight,
          itemCount: _items.length + (_items.length < _total ? 1 : 0),
          itemBuilder: (_, i) => i < _items.length
              ? _row(_items[i], selecting)
              : const Center(child: CircularProgressIndicator()),
        ),
      ),
      if (selecting && _selected.length <= cheatMax && _selectedTargets.length == _selected.length)
        _cheatButton(),
      if (selecting) _selectionBar(),
    ]);
  }

  Widget _empty() {
    final s = c.session;
    final nothingKept = s != null && s.attached && s.round > 0 && s.count == 0;
    if (nothingKept && !_loading && c.scan == null) {
      return ListView(padding: const EdgeInsets.all(12), children: [
        ZeroResultsHelp(controller: c, onRestart: () => c.tabIndex = 1),
      ]);
    }
    return RefreshIndicator(
      onRefresh: () async {
        _version = -1;
        _onController();
      },
      child: ListView(children: [
        SizedBox(
          height: 200,
          child: Center(
            child: _loading ? const CircularProgressIndicator() : Text(l10n(context).resultsNone),
          ),
        ),
      ]),
    );
  }

  Widget _header(bool selecting) {
    final t = l10n(context);
    return Material(
      color: Theme.of(context).colorScheme.surfaceContainerHigh,
      child: SizedBox(
        height: 56,
        child: Row(children: [
          const SizedBox(width: 16),
          Expanded(
            child: Text(
              selecting
                  ? t.resultsSelected(_selected.length)
                  : t.resultsHeader(_total, typeLabel(context, _type ?? '?')),
              key: const Key('results-header'),
              style: Theme.of(context).textTheme.titleMedium,
            ),
          ),
          if (!selecting && widget.active && c.scan == null)
            Padding(
              key: const Key('live-indicator'),
              padding: const EdgeInsets.only(right: 4),
              child: Row(mainAxisSize: MainAxisSize.min, children: [
                const Icon(Icons.circle, size: 8, color: Tokens.accent),
                const SizedBox(width: 4),
                Text(t.resultsLive, style: const TextStyle(color: Tokens.text2, fontSize: 12)),
              ]),
            ),
          if (selecting)
            IconButton(
              tooltip: t.cancel,
              onPressed: () => setState(_selected.clear),
              icon: const Icon(Icons.close),
            )
          else
            PopupMenuButton<String>(
              key: const Key('results-menu'),
              onSelected: (_) => unawaited(_writeAll()),
              itemBuilder: (_) => [PopupMenuItem(value: 'all', child: Text(t.resultsWriteAll))],
            ),
        ]),
      ),
    );
  }

  Widget _row(ResultItem it, bool selecting) {
    final t = l10n(context);
    final key = _keyOf(it);
    final live = _currentValue(it);
    final selected = _selected.contains(key);
    final type = _typeOf(it);
    final frozen = c.frozenAt(it.addr, type?.wire ?? '') != null;
    final label = _labelOf(it);
    // In an "all" session each row shows its real type.
    final where = _isAll ? '$label  ·  ${typeLabel(context, type?.wire ?? '?')}' : label;
    return ListTile(
      key: Key('result-$key'),
      selected: selected,
      onTap: () => _onTap(it),
      onLongPress: () => _toggleSelected(it),
      leading: selecting ? Icon(selected ? Icons.check_box : Icons.check_box_outline_blank) : null,
      title: Text(
        live == null ? t.resultsUnreadable : ((type?.isString ?? false) ? '«$live»' : live),
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
          fontSize: 20,
          fontWeight: FontWeight.w600,
          color: frozen ? Tokens.freeze : null,
        ),
      ),
      subtitle: Text(
        it.prev == null ? where : '$where  ·  ${t.resultsPrev(it.prev!)}',
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: mono,
      ),
      trailing: frozen ? Icon(Icons.ac_unit, key: Key('frozen-$key'), color: Tokens.freeze) : null,
    );
  }

  Widget _cheatButton() {
    final t = l10n(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 8, 12, 0),
      child: SizedBox(
        width: double.infinity,
        child: OutlinedButton.icon(
          key: const Key('cheat-selected'),
          onPressed: () async {
            final targets = _selectedTargets;
            setState(_selected.clear);
            await makeCheats(context, c, targets);
          },
          icon: const Icon(Icons.auto_fix_high),
          label: Text(_selected.length == 1 ? t.makeAction : t.makeAll(_selected.length)),
        ),
      ),
    );
  }

  Widget _selectionBar() {
    final t = l10n(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(12, 8, 12, 12),
      child: Row(children: [
        Expanded(
          child: OutlinedButton.icon(
            key: const Key('watch-selected'),
            onPressed: _vt == null ? null : _watchSelected,
            icon: const Icon(Icons.star_border),
            label: Text(t.resultsWatchSelected),
          ),
        ),
        if (c.freezeSupported) ...[
          const SizedBox(width: 8),
          Expanded(
            child: OutlinedButton.icon(
              key: const Key('freeze-selected'),
              onPressed: _vt == null ? null : _freezeSelected,
              icon: const Icon(Icons.ac_unit),
              label: Text(t.resultsFreezeSelected),
            ),
          ),
        ],
        const SizedBox(width: 8),
        Expanded(
          child: FilledButton.icon(
            key: const Key('write-selected'),
            onPressed: _vt == null ? null : _writeSelected,
            icon: const Icon(Icons.edit),
            label: Text(t.resultsWriteSelected),
          ),
        ),
      ]),
    );
  }
}

/// What can be done with one result. [key] names its row for the tests.
class _Action {
  const _Action(this.key, this.icon, this.title, this.run, {this.help});
  final String key;
  final Widget icon;
  final String title;
  final Future<void> Function() run;
  final String? help;
}

/// Sheet of a result; pops with what to run.
class _ActionSheet extends StatelessWidget {
  const _ActionSheet({required this.header, required this.actions});
  final Widget header;
  final List<_Action> actions;

  @override
  Widget build(BuildContext context) => SafeArea(
        child: SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            header,
            for (final a in actions)
              ListTile(
                key: Key(a.key),
                minTileHeight: 56,
                leading: a.icon,
                title: Text(a.title),
                subtitle: a.help == null ? null : Text(a.help!),
                onTap: () => Navigator.pop(context, a.run),
              ),
          ]),
        ),
      );
}
