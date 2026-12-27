// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/models.dart';
import '../api/pointers.dart';
import 'watchlist.dart';

/// What the user has to do next for one search.
enum KeepStage {
  /// The Deck has not answered for the current process yet.
  checking,

  /// The game has to be restarted.
  restart,

  /// The game was restarted: some values have to be found again.
  find,

  /// Every value was found again: the paths can be checked.
  verify,

  /// Checked, but the watchlist was not updated (app closed meanwhile).
  convert,

  /// The watchlist was updated here but not saved on the Deck.
  save,

  /// Nothing left to do: the search can be deleted.
  done,

  /// None of its values is in the watchlist any more.
  gone,
}

typedef KeepValue = ({KeepTarget target, WatchEntry? entry});

/// State of one search against the watchlist. Values are matched by entry
/// id: renamed ones are followed, deleted ones ignored, new ones not part of
/// it.
class KeepPlan {
  const KeepPlan(
    this.search,
    this.stage,
    this.open, {
    this.missing = const [],
    this.proven = const {},
  });
  final KeepSearch search;
  final KeepStage stage;

  /// Values still waiting for their permanent address.
  final List<KeepValue> open;

  /// Those whose place in the current process is unknown.
  final List<WatchEntry> missing;

  /// Paths already checked in another process than the first one, which lead
  /// to the known address right now.
  final Map<String, KeepPath> proven;

  /// Current names, or those of the search while the list is not loaded.
  List<String> get names => [for (final v in open) v.entry?.label ?? v.target.label];

  bool covers(String entryId) => open.any((v) => v.target.id == entryId);
}

/// The search running on the Deck.
class KeepRun {
  KeepRun(this.scanId);

  /// Empty until the Deck answered the request.
  String scanId;
  int done = 0;
  int total = 0;
  double? get fraction => total > 0 ? (done / total).clamp(0.0, 1.0) : null;
}

/// End of a search, shown once by the UI.
class KeepOutcome {
  const KeepOutcome({this.search, this.error});
  final KeepSearch? search;
  final ApiException? error;
}

/// Searches for permanent addresses of the current game. They live on the
/// Deck, so the app may be closed between the two steps.
class KeepState extends ChangeNotifier {
  KeepState(this._prefs);
  final SharedPreferences _prefs;

  /// Game with a search under way: shown even while the game is closed.
  static const _keyPref = 'keep.key';

  /// The Deck stops a search after 60 s; longer means its end was missed.
  static const runLimit = Duration(seconds: 75);

  String? _key;
  ApiClient? _api;
  String? _session;
  int _seq = 0;
  bool _disposed = false;

  List<KeepSearch> items = const [];

  /// [items] were read for the current process: `same_process` depends on it.
  bool _fresh = false;

  KeepRun? running;
  KeepOutcome? _outcome;
  Set<String> _before = {};
  Timer? _watchdog;

  /// The guided second step is on (one at a time).
  bool _busy = false;
  bool get busy => _busy;
  set busy(bool v) {
    _busy = v;
    _notify();
  }

  /// Ids of finished searches: their events and the 202 answer cross.
  final List<String> _finished = [];

  String? get key => _key;

  /// [items] is what the Deck says for the current process.
  bool get fresh => _fresh;

  KeepOutcome? takeOutcome() {
    final o = _outcome;
    _outcome = null;
    return o;
  }

  KeepSearch? byId(String id) {
    for (final s in items) {
      if (s.id == id) return s;
    }
    return null;
  }

  /// Shows the searches of [key] (null: no game, the last one with a search
  /// under way). [api] null: not supported by the Deck.
  Future<void> load(String? key, ApiClient? api) async {
    final k = api == null ? null : key ?? _prefs.getString(_keyPref);
    if (k != _key || !identical(api, _api)) {
      items = const [];
      _fresh = false;
      _stopRun();
    } else if (_fresh && running == null) {
      return;
    }
    _key = k;
    _api = api;
    _notify();
    await _refreshQuietly();
  }

  /// The attached process changed (null: none).
  void setSession(String? id) {
    if (id == _session) return;
    _session = id;
    _fresh = false;
    _seq++; // An answer under way describes the previous process.
    _notify();
    if (_api != null && _key != null) unawaited(_refreshQuietly());
  }

  Future<void> _refreshQuietly() async {
    try {
      await refresh();
    } on ApiException {
      // The searches stay on the Deck; read again at the next connection.
    }
  }

  Future<void> refresh() async {
    final api = _api, key = _key;
    if (api == null || key == null) return;
    final seq = ++_seq;
    final list = await api.keepSearches(key);
    if (seq != _seq) return;
    items = list;
    _fresh = true;
    _remember();
    // The end of the running search was missed (screen locked).
    if (running != null) {
      final found = [for (final s in list) if (!_before.contains(s.id)) s];
      if (found.isNotEmpty) return _end(KeepOutcome(search: found.last));
    }
    _notify();
  }

  void _remember() {
    if (items.isNotEmpty) {
      unawaited(_prefs.setString(_keyPref, _key!));
    } else if (_prefs.getString(_keyPref) == _key) {
      unawaited(_prefs.remove(_keyPref));
    }
  }

  (ApiClient, String) _need() {
    final api = _api, key = _key;
    if (api == null || key == null) throw ApiException(status: 0, code: 'network');
    return (api, key);
  }

  /// Step 1: looks for the paths to [targets] (entry → address).
  Future<void> start(Map<WatchEntry, String> targets) async {
    final (api, key) = _need();
    if (running != null) throw ApiException(status: 409, code: 'scan_running');
    final run = _run('');
    try {
      final id = await api.startKeepSearch(key, [
        for (final MapEntry(key: e, value: addr) in targets.entries)
          {
            'id': e.id,
            'label': e.label,
            'type': e.type,
            if (e.type == 'bytes' || e.type.startsWith('string_')) 'size': ?e.size,
            'addr': addr,
          }
      ]);
      if (!identical(running, run)) return; // Its end came first.
      run.scanId = id;
      _notify();
    } on ApiException {
      if (identical(running, run)) _stopRun();
      _notify();
      rethrow;
    }
  }

  KeepRun _run(String scanId) {
    _before = {for (final s in items) s.id};
    _watchdog?.cancel();
    _watchdog = Timer(runLimit, () => unawaited(_overdue()));
    final r = running = KeepRun(scanId);
    _notify();
    return r;
  }

  Future<void> _overdue() async {
    final run = running;
    await _refreshQuietly();
    if (run != null && identical(run, running)) {
      _end(KeepOutcome(error: ApiException(status: 0, code: 'timeout')));
    }
  }

  void _stopRun() {
    _watchdog?.cancel();
    _watchdog = null;
    running = null;
  }

  void _end(KeepOutcome o) {
    if (running case final r? when r.scanId.isNotEmpty) _markFinished(r.scanId);
    _stopRun();
    _outcome = o;
    if (o.search case final s?) _put(s);
    _notify();
  }

  void _put(KeepSearch s) {
    items = [
      for (final i in items) if (i.id != s.id) i,
      s,
    ];
    _remember();
  }

  void _markFinished(String id) {
    _finished.add(id);
    if (_finished.length > 16) _finished.removeAt(0);
  }

  Future<void> cancel() async {
    final (api, key) = _need();
    final run = running;
    if (run == null) return;
    await api.cancelKeepSearch(key);
    if (!identical(run, running)) return;
    // Whatever event the Deck sends about it is old news.
    if (run.scanId.isNotEmpty) _markFinished(run.scanId);
    _stopRun();
    _notify();
  }

  /// `pointer_progress`, `pointer_done` and `pointer_error` events.
  void onEvent(Map<String, dynamic> e) {
    if (_api == null || _key == null) return;
    final id = '${e['scan_id'] ?? ''}';
    if (_finished.contains(id)) return;
    if (e['type'] == 'pointer_progress') {
      // Also a search started before the app was closed.
      final run = running ?? _run(id);
      if (run.scanId.isNotEmpty && run.scanId != id) return;
      run
        ..done = (e['done'] as num?)?.toInt() ?? run.done
        ..total = (e['total'] as num?)?.toInt() ?? run.total;
      _notify();
      return;
    }
    final run = running;
    _markFinished(id);
    if (run == null || (run.scanId.isNotEmpty && run.scanId != id)) {
      unawaited(_refreshQuietly()); // Another device's.
      return;
    }
    final search = e['type'] == 'pointer_done' ? KeepSearch.fromJson(e['search']) : null;
    if (search == null && e['type'] == 'pointer_done') {
      unawaited(_overdue());
      return;
    }
    final error = search == null ? ApiException.fromBody(0, {'error': e['error']}) : null;
    if (error?.code == 'cancelled') {
      _stopRun();
      _notify();
      return;
    }
    _end(KeepOutcome(search: search, error: error));
  }

  /// Step 2: keeps the paths that lead to [targets] (entry id → address).
  Future<KeepSearch> verify(String id, Map<String, String> targets) async {
    final (api, key) = _need();
    final session = _session;
    final s = await api.verifyKeepSearch(
      key,
      id,
      targets,
      processToken: session == null || session.isEmpty || session.startsWith('pid:')
          ? null
          : session,
    );
    if (key == _key && session == _session) {
      _put(s);
      _changed();
    }
    return s;
  }

  Future<void> delete(String id) async {
    final (api, key) = _need();
    try {
      await api.deleteKeepSearch(key, id);
    } on ApiException catch (e) {
      if (e.code != 'not_found') rethrow;
    }
    if (key != _key) return;
    items = [for (final s in items) if (s.id != id) s];
    _remember();
    _changed();
  }

  /// [items] were changed by an answer newer than any list under way.
  void _changed() {
    _seq++;
    _notify();
    if (!_fresh) unawaited(_refreshQuietly());
  }

  /// Where [s] stands, given the watchlist [w] of the same game.
  KeepPlan plan(KeepSearch s, Watchlist w) {
    final known = _session != null && _session!.isNotEmpty && _fresh;
    final wanted = [for (final t in s.targets) if (t.count > 0) t];
    if (!w.ready || w.key != _key) {
      return KeepPlan(s, _session == null ? KeepStage.restart : KeepStage.checking,
          [for (final t in wanted) (target: t, entry: null)]);
    }
    final all = [for (final t in wanted) (target: t, entry: w.byId(t.id))];
    final left = [for (final v in all) if (v.entry != null) v];
    if (left.isEmpty) {
      return KeepPlan(s, wanted.isEmpty ? KeepStage.done : KeepStage.gone, const []);
    }
    final open = [for (final v in left) if (!v.entry!.hasModule) v];
    if (open.isEmpty) return KeepPlan(s, w.saved ? KeepStage.done : KeepStage.save, const []);
    if (_session == null) return KeepPlan(s, KeepStage.restart, open);
    if (!known) return KeepPlan(s, KeepStage.checking, open);
    if (s.sameProcess) {
      final proven = <String, KeepPath>{};
      for (final v in open) {
        if (v.target.rounds < 2) continue; // Never checked after a restart.
        final addr = w.addressOf(v.entry!);
        final path = v.target.best.where((p) => sameHex(p.addr, addr)).firstOrNull;
        if (path != null) proven[v.target.id] = path;
      }
      return KeepPlan(
        s,
        proven.isEmpty ? KeepStage.restart : KeepStage.convert,
        open,
        proven: proven,
      );
    }
    final missing = [for (final v in open) if (w.addressOf(v.entry!) == null) v.entry!];
    return KeepPlan(s, missing.isEmpty ? KeepStage.verify : KeepStage.find, open, missing: missing);
  }

  /// Values the user already declined or that have no permanent address: the
  /// watchlist does not suggest them again.
  Set<String> get dismissed => {...?_prefs.getStringList('keep.dismissed.$_key')};
  void dismiss(Iterable<String> ids) {
    if (_key == null) return;
    unawaited(_prefs.setStringList('keep.dismissed.$_key', {...dismissed, ...ids}.toList()));
    _notify();
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    _watchdog?.cancel();
    super.dispose();
  }
}
