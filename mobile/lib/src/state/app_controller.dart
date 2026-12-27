// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/api_client.dart';
import '../api/art_repository.dart';
import '../api/api_error.dart';
import '../api/cheats.dart';
import '../api/events.dart';
import '../api/models.dart';
import '../pairing/pairing.dart';
import '../pairing/pairing_store.dart';
import '../util/backoff.dart';
import '../util/log.dart';
import '../values/value_codec.dart';
import 'keep.dart';
import 'tables.dart';
import 'watchlist.dart';

/// Progress of the running scan, driven by WebSocket events.
class ScanProgress {
  ScanProgress({required this.scanId, required this.first});
  final String scanId;
  final bool first;
  /// -1 when unknown.
  int doneBytes = -1;
  int totalBytes = 0;
  int elapsedMs = 0;

  double? get fraction =>
      totalBytes > 0 && doneBytes >= 0 ? (doneBytes / totalBytes).clamp(0.0, 1.0) : null;
}

/// Outcome of the last finished scan, shown once by the UI.
class ScanOutcome {
  const ScanOutcome({required this.kind, this.count, this.paused, this.error});
  final String kind; // done | cancelled | error
  final int? count;
  final bool? paused;
  final ApiException? error;
}

typedef ApiFactory = ApiClient Function(PairingInfo p);

/// Freezes removed by the daemon for a reason the user did not trigger
/// (`freeze_state.removed`), shown once by the UI.
class FreezeNotice {
  const FreezeNotice(this.reasons);
  final List<String> reasons;
}

/// Watchlist key: the AppID, else `exe-<basename>` of the attached process
/// (allowed characters only, 64 at most); null if none.
String? watchlistKey(String? appId, String? comm) {
  if (appId != null && RegExp(r'^[0-9]{1,20}$').hasMatch(appId) && appId != '0') return appId;
  if (comm == null || comm.isEmpty) return null;
  final base = comm.split(RegExp(r'[/\\]')).last;
  var safe = base.replaceAll(RegExp(r'[^A-Za-z0-9._-]'), '_');
  if (safe.isEmpty) return null;
  if (safe.length > 60) safe = safe.substring(0, 60);
  return 'exe-$safe';
}

/// Application state. Plain ChangeNotifier (no state-management package).
class AppController extends ChangeNotifier {
  AppController({
    required this.pairingStore,
    required this.prefs,
    ApiFactory? apiFactory,
    Backoff Function()? backoffFactory,
    this.art,
  })  : _apiFactory = apiFactory ?? ((p) => ApiClient(p)),
        _backoffFactory = backoffFactory ?? (() => Backoff()),
        watchlist = Watchlist(prefs),
        tables = TablesState(prefs),
        keep = KeepState(prefs) {
    keep.addListener(_tidyKeep);
    watchlist.addListener(_tidyKeep);
  }

  final PairingStore pairingStore;
  final SharedPreferences prefs;
  final Watchlist watchlist;
  final TablesState tables;

  /// Searches for permanent addresses.
  final KeepState keep;

  /// Game images (Deck first, then Steam CDN if enabled); null in tests
  /// that do not need images.
  final ArtRepository? art;
  final ApiFactory _apiFactory;
  final Backoff Function() _backoffFactory;

  bool loaded = false;
  PairingInfo? pairing;
  ApiClient? api;
  EventsConnection? _events;
  StreamSubscription<Map<String, dynamic>>? _eventsSub;

  ConnState conn = ConnState.idle;
  Capabilities? caps;
  SessionState? session;
  GameInfo? game;
  bool gameLoaded = false;
  List<Candidate> processes = const [];
  ScanProgress? scan;
  ScanOutcome? lastOutcome;

  /// Write guards seen in 403 write_guard answers (kept until re-attach), in
  /// addition to any `guards` reported by the session.
  final Set<String> seenGuards = {};

  /// Incremented whenever the result set changes (scan done, undo, reset,
  /// attach): the results screen reloads from offset 0.
  int resultsVersion = 0;

  /// Set when the daemon answered 409 no_scan / undo_unavailable: undo stays
  /// disabled until the result set changes.
  bool undoUnavailable = false;

  /// Active freezes on the Deck (`GET /freeze`, `freeze_state`).
  List<FreezeItem> freezes = const [];

  /// Removals to report once (reasons other than the user's own actions).
  FreezeNotice? freezeNotice;

  /// A cheat the Deck could not undo (`patch_state`, reason
  /// restore_failed): the game keeps running modified. Shown once.
  bool restoreFailed = false;

  /// Identity of the attached process: `process_token`, or the PID with an
  /// older Deck. Null when not attached, empty when the Deck cannot tell.
  String? get sessionId {
    final s = session;
    if (s == null || !s.attached) return null;
    return _tokens ? (s.processToken ?? '') : 'pid:${s.pid}';
  }

  /// The Deck knows pointers and `process_token`; an older one refuses them.
  bool get _tokens => caps?.pointers ?? false;

  /// Refuses to go on with addresses read under [id] once the attached
  /// process is another one (a sheet or a dialog stayed open meanwhile).
  void checkSession(String? id) {
    if (id == null || id != sessionId) throw ApiException(status: 0, code: 'session_changed');
  }

  bool get tablesSupported => caps?.tables ?? false;

  /// Key of the lists and tables of the current game.
  String? get gameKey =>
      watchlistKey(game?.appId, session?.attached == true ? session?.comm : null);

  bool get freezeSupported => caps?.freeze ?? false;

  /// The Deck can find addresses that survive a game restart.
  bool get keepSupported => (caps?.pointerScan ?? false) && _tokens;

  /// "Créer un cheat".
  bool get makeCheatsSupported => tablesSupported && (caps?.makeCheats ?? false);

  /// Last news of the watch in progress on the Deck.
  final ValueNotifier<CheatWatch?> cheatWatch = ValueNotifier(null);

  /// Freezes may follow a path.
  bool get freezePointers => freezeSupported && (caps?.freezePointers ?? false);

  bool canFreeze(WatchEntry e) => freezeSupported && (!e.hasPointer || freezePointers);

  /// Freeze of [e] at [value]. With a path, the Deck gets the path and not
  /// [addr], where it leads now.
  FreezeRequest freezeRequest(WatchEntry e, String addr, String value) {
    final path = freezePointers && (e.hasModule || e.hasPointer);
    return FreezeRequest(
      addr: path && !e.hasModule ? e.addr! : addr,
      type: e.type,
      value: value,
      size: e.size,
      module: path ? e.module : null,
      offset: path ? e.offset : null,
      pointer: path ? e.pointer : const [],
    );
  }

  /// Active freeze of [e], along its path or at its current address.
  FreezeItem? frozenEntry(WatchEntry e) {
    for (final f in freezes) {
      if (f.type == e.type && f.follows(e.module, e.offset, e.pointer)) return f;
    }
    final addr = watchlist.addressOf(e);
    return addr == null ? null : frozenAt(addr, e.type);
  }

  FreezeItem? frozenAt(String addr, String type) {
    for (final f in freezes) {
      if (f.addr == addr && f.type == type) return f;
    }
    return null;
  }

  /// Freeze interval sent with each POST /freeze (50 to 5000 ms, 100 by
  /// default; common to all freezes, the last request wins).
  static const freezeIntervalMin = 50, freezeIntervalMax = 5000, freezeIntervalDefault = 100;
  int get freezeIntervalMs => (prefs.getInt('freeze.interval_ms') ?? freezeIntervalDefault)
      .clamp(freezeIntervalMin, freezeIntervalMax);
  set freezeIntervalMs(int v) {
    unawaited(prefs.setInt('freeze.interval_ms', v.clamp(freezeIntervalMin, freezeIntervalMax)));
    notifyListeners();
  }

  /// Encoded size of the last exact bytes/string search: results of these
  /// types are read and written with this length.
  int? get scanValueSize => prefs.getInt('scan.size');

  /// The daemon accepts any process (serve --allow-any-process). The session is
  /// fresher than the capabilities, which are read once.
  bool get allowAnyProcess =>
      session?.allowAnyProcess ?? caps?.allowAnyProcess ?? false;

  /// Undo is offered: the session allows it and the daemon did not report
  /// that the previous state was dropped.
  bool get canUndo => (session?.canUndo ?? false) && !undoUnavailable;

  List<String> get guards => {...?session?.guards, ...seenGuards}.toList();

  /// The daemon refuses writes (anti-cheat, no --allow-anticheat-writes).
  bool get writesBlocked => (session?.writesBlocked ?? false) || seenGuards.isNotEmpty;

  bool get pauseDuringScan => prefs.getBool('scan.pause') ?? false;
  set pauseDuringScan(bool v) {
    unawaited(prefs.setBool('scan.pause', v));
    notifyListeners();
  }

  /// Steam CDN fallback for game images (on by default; the phone then
  /// contacts Valve's CDN with the AppID).
  bool get artCdn => prefs.getBool('art.cdn') ?? true;
  set artCdn(bool v) {
    unawaited(prefs.setBool('art.cdn', v));
    art?.cdnBase = v ? ArtRepository.steamCdn : null;
    notifyListeners();
  }

  /// The user's explicit scan type choice (a type chip was tapped). Without
  /// one, "all" is preselected when the Deck offers it. The key differs from
  /// the `scan.type` of the first versions on purpose: a type chosen before
  /// "all" existed does not hide the new default.
  static const scanTypePref = 'scan.type_choice';
  String? get scanTypeChoice => prefs.getString(scanTypePref);
  void chooseScanType(String wire) {
    unawaited(prefs.setString(scanTypePref, wire));
    _notify();
  }

  /// The daemon offers `POST /detach`.
  bool get detachSupported => caps?.detach ?? false;

  int get tabIndex => prefs.getInt('ui.tab') ?? 0;
  set tabIndex(int v) {
    unawaited(prefs.setInt('ui.tab', v));
    notifyListeners();
  }

  bool _disposed = false;

  Future<void> init() async {
    pairing = await pairingStore.load();
    loaded = true;
    if (pairing != null) _connect();
    _notify();
  }

  Future<void> pair(PairingInfo p) async {
    await _disconnect();
    await pairingStore.save(p);
    pairing = p;
    _connect();
    _notify();
  }

  Future<void> forget() async {
    await _disconnect();
    await pairingStore.clear();
    Log.clearSecrets();
    pairing = null;
    caps = null;
    session = null;
    game = null;
    gameLoaded = false;
    processes = const [];
    scan = null;
    seenGuards.clear();
    undoUnavailable = false;
    freezes = const [];
    conn = ConnState.idle;
    _syncSession();
    unawaited(tables.load(null, null));
    unawaited(keep.load(null, null));
    _notify();
  }

  /// Builds an API client for [p] (also used by the pairing screen to test
  /// the connection before saving).
  ApiClient createApi(PairingInfo p) => _apiFactory(p);

  void _connect() {
    final p = pairing!;
    final client = _apiFactory(p);
    api = client;
    final ev = EventsConnection(
      pairing: p,
      httpClient: client.httpClient,
      preflight: _preflight,
      backoff: _backoffFactory(),
    );
    _events = ev;
    ev.state.addListener(() {
      conn = ev.state.value;
      _notify();
    });
    _eventsSub = ev.events.listen(_onEvent);
    ev.start();
  }

  Future<void> _disconnect() async {
    await _eventsSub?.cancel();
    _eventsSub = null;
    await _events?.dispose();
    _events = null;
    api?.close();
    api = null;
  }

  /// Runs before each WebSocket (re)connection: re-reads the session (the
  /// screen may have been locked) and, the first time, the static data.
  Future<void> _preflight() async {
    final a = api;
    if (a == null) return;
    // Read again at each connection: the daemon may have been updated while
    // the app was open.
    // Before the session: they tell how to identify the process.
    caps = await a.capabilities();
    final changed = _applySession(await a.session());
    await refreshGame(notify: false);
    if (freezeSupported) _quietly(refreshFreezes());
    if (session!.attached && !changed) unawaited(refreshModules());
    _notify();
  }

  /// Stores a fresh session state. When the attached process changed (an
  /// attach or detach here, from another client, or while the screen was
  /// locked), the results, guards and watch addresses of the old process
  /// are dropped. Returns true in that case.
  bool _applySession(SessionState s, {bool force = false}) {
    final before = session;
    // A restarted game can get the same PID: the token tells them apart.
    final changed = force || s.pid != before?.pid || s.processToken != before?.processToken;
    session = s;
    _syncSession();
    if (!s.scanRunning) scan = null;
    if (changed) {
      seenGuards.clear();
      undoUnavailable = false;
      resultsVersion++;
      if (!s.attached) scan = null;
      // Before the game is known, the watchlist key would be the exe name
      // only; refreshGame() syncs it once the game is loaded.
      if (gameLoaded) _syncWatchlist();
      unawaited(refreshModules());
    }
    return changed;
  }

  /// Tells the watchlist which process its addresses must belong to, at once
  /// (before any request about the new process).
  void _syncSession() {
    watchlist.setSession(sessionId, tokens: _tokens);
    keep.setSession(sessionId);
  }

  /// Searches being deleted because every value got its permanent address.
  final Set<String> _tidied = {};

  /// Deletes the searches with nothing left to do, once the watchlist is
  /// saved on the Deck.
  void _tidyKeep() {
    if (keep.busy || keep.running != null) return;
    for (final s in keep.items) {
      if (_tidied.contains(s.id) || keep.plan(s, watchlist).stage != KeepStage.done) continue;
      _tidied.add(s.id);
      unawaited(keep.delete(s.id).catchError((_) {
        _tidied.remove(s.id); // Tried again at the next change.
      }));
    }
  }

  Future<void> refreshGame({bool notify = true}) async {
    final a = api;
    if (a == null) return;
    game = await a.game();
    gameLoaded = true;
    processes = (game?.processes.isNotEmpty ?? false)
        ? game!.processes
        : await a.processes();
    _syncWatchlist();
    if (notify) _notify();
  }

  /// Loads the watchlist of the current game (Deck copy).
  void _syncWatchlist() {
    watchlist.maxItems = caps?.limits.watchlistEntries ?? 500;
    final key = gameKey;
    _lists = Future.wait([
      _lists,
      tables.load(tablesSupported ? key : null, tablesSupported ? api : null),
      keep.load(keepSupported ? key : null, keepSupported ? api : null),
      watchlist.load(key, api, legacyScope: game?.appId ?? session?.comm),
    ]);
  }

  /// Completes when the lists of the current game were read (or failed to).
  Future<void> get listsLoaded => _lists;
  Future<void> _lists = Future.value();

  /// Resolves module-relative watch entries for the attached process.
  Future<void> refreshModules() async {
    final a = api;
    final s = session;
    if (a == null || s == null || !s.attached) {
      watchlist.setModules(null);
      return;
    }
    final id = sessionId;
    List<ModuleInfo>? modules;
    try {
      modules = await a.modules();
    } on ApiException catch (e) {
      // Older daemon without /modules: module entries stay unresolved.
      modules = e.code == 'not_found' ? const [] : null;
    }
    // The answer describes the process of the request, not a newer one.
    if (id == sessionId) watchlist.setModules(modules);
  }

  Future<void> refreshFreezes() async {
    final a = api;
    if (a == null) return;
    freezes = (await a.freezeState()).items;
    _notify();
  }

  /// POST /freeze with the interval of the settings. Throws [ApiException]
  /// (428 confirmation_required, 403 write_guard, 400 region...).
  Future<List<FreezeItem>> freeze(
    List<FreezeRequest> items, {
    bool confirm = false,
  }) async {
    final created = await api!.freeze(items, intervalMs: freezeIntervalMs, confirm: confirm);
    final ids = {for (final f in created) f.id};
    freezes = [
      for (final f in freezes) if (!ids.contains(f.id)) f,
      ...created,
    ];
    _notify();
    _quietly(refreshFreezes());
    return created;
  }

  Future<void> unfreeze(String id) async {
    try {
      await api!.unfreeze(id);
    } on ApiException catch (e) {
      if (e.code != 'not_found') rethrow; // already gone
    }
    freezes = [for (final f in freezes) if (f.id != id) f];
    _notify();
  }

  Future<int> clearFreezes() async {
    final n = await api!.clearFreezes();
    freezes = const [];
    _notify();
    return n;
  }

  /// Where the pointer chain of [e] leads right now (null: nowhere). Writes
  /// ask for it just before sending.
  Future<String?> pointerAddress(WatchEntry e) async {
    final item = watchlist.readItem(e, size: e.size);
    if (item == null) return null;
    final r = await api!.readItems([item]);
    final a = r.isEmpty || r.first.error != null || r.first.addr.isEmpty ? null : r.first.addr;
    watchlist.setPointerAddress(e.id, a);
    return a;
  }

  void clearFreezeNotice() {
    freezeNotice = null;
  }

  Future<List<Candidate>> allProcesses() async => api!.processes(all: true);

  Future<void> refreshSession() async {
    final a = api;
    if (a == null) return;
    _applySession(await a.session());
    _notify();
  }

  void onResume() {
    Log.d('lifecycle: resumed');
    _events?.kick();
    if (pairing != null && api != null) {
      _quietly(refreshSession());
    }
  }

  void retryNow() => _events?.kick(force: true);

  /// Scan ids whose final event was received (bounded).
  final List<String> _finished = [];

  void _markFinished(Object? id) {
    if (id == null) return;
    _finished.add(id.toString());
    if (_finished.length > 16) _finished.removeAt(0);
  }

  void _onEvent(Map<String, dynamic> e) {
    switch (e['type']) {
      // `session` is sent after a detach and an attach, from this phone or
      // another client.
      case 'hello' || 'session':
        if (e['session'] is Map) {
          _applySession(SessionState.fromJson((e['session'] as Map).cast<String, dynamic>()));
        } else if (e['type'] == 'session') {
          _quietly(refreshSession());
        }
      case 'scan_progress':
        _onScanProgress(e);
      case 'scan_done':
        _onScanDone(e);
      case 'scan_cancelled':
        _onScanEnd(e, const ScanOutcome(kind: 'cancelled'));
      case 'scan_error':
        final error = ApiException.fromBody(0, {'error': e['error']});
        _onScanEnd(e, ScanOutcome(kind: 'error', error: error));
      case 'game_started':
        game = GameInfo.fromResponse(e['game']);
        if (game != null) {
          processes = game!.processes;
          _syncWatchlist();
        }
      case 'freeze_state':
        _onFreezeState(FreezeState.fromJson(e));
      case 'pointer_progress' || 'pointer_done' || 'pointer_error':
        keep.onEvent(e);
      case 'cheat_watch':
        cheatWatch.value = CheatWatch.fromJson(e['watch']) ?? cheatWatch.value;
      case 'patch_state':
        tables.onPatchEvent(e);
        // A detach asked here reports the failures itself.
        if (e['reason'] == 'restore_failed' && !_detaching) restoreFailed = true;
      case 'game_stopped':
        game = null;
        _quietly(refreshGame());
      case 'process_lost':
        session = (session ?? const SessionState()).copyWith(clearPid: true);
        scan = null;
        resultsVersion++;
        undoUnavailable = false;
        _syncSession();
        _quietly(refreshSession());
    }
    _notify();
  }

  void _onScanProgress(Map<String, dynamic> e) {
    final s = scan;
    if (s == null || (e['scan_id'] != null && e['scan_id'] != s.scanId)) return;
    // done_bytes is null while the engine has no progress hook: the bar is then
    // indeterminate.
    s.doneBytes = (e['done_bytes'] as num?)?.toInt() ?? -1;
    s.totalBytes = (e['total_bytes'] as num?)?.toInt() ?? s.totalBytes;
    s.elapsedMs = (e['elapsed_ms'] as num?)?.toInt() ?? s.elapsedMs;
  }

  void _onScanDone(Map<String, dynamic> e) {
    final count = (e['count'] as num?)?.toInt();
    session = (session ?? const SessionState()).copyWith(
      count: count,
      round: (e['round'] as num?)?.toInt(),
      canUndo: e['can_undo'] == true,
      scanRunning: false,
    );
    resultsVersion++;
    undoUnavailable = false;
    _onScanEnd(e, ScanOutcome(kind: 'done', count: count, paused: e['paused'] as bool?));
  }

  void _onScanEnd(Map<String, dynamic> e, ScanOutcome outcome) {
    _markFinished(e['scan_id']);
    scan = null;
    lastOutcome = outcome;
    _quietly(refreshSession());
  }

  void _onFreezeState(FreezeState state) {
    freezes = state.items;
    // A detach the user asked for here is not news.
    final ownDetach = _detachAt != null &&
        DateTime.now().difference(_detachAt!) < const Duration(seconds: 30);
    final expected = {'removed', 'cleared', if (ownDetach) 'detached'};
    final reasons = [
      for (final r in state.removed)
        if (!expected.contains(r.reason)) r.reason
    ];
    if (reasons.isNotEmpty) freezeNotice = FreezeNotice(reasons);
  }

  /// Runs [f] in the background; the connection indicator shows real outages.
  void _quietly(Future<void> f) => unawaited(f.catchError((_) {}));

  // ---- Actions (throw ApiException; the UI reports them) ----

  Future<void> attach(int pid) async {
    final a = api!;
    await a.attach(pid);
    // Forced: re-attaching to the same PID also starts a new session.
    _applySession(await a.session(), force: true);
    if (!gameLoaded) _syncWatchlist();
    _notify();
  }

  /// Time of the last detach asked from this phone: its `freeze_state`
  /// removals (reason `detached`) are expected, not reported.
  DateTime? _detachAt;
  bool _detaching = false;

  /// POST /detach: the Deck cancels a running scan, removes the freezes, drops
  /// the results and closes the process; the game is never left paused. Returns
  /// the number of cheats left in the game: only a game restart clears them.
  Future<int> detach() async {
    _detachAt = DateTime.now();
    _detaching = true;
    final int notRestored;
    try {
      notRestored = await api!.detach();
    } finally {
      _detaching = false;
    }
    freezes = const [];
    final cleared = SessionState(
      pauseDuringScan: session?.pauseDuringScan ?? false,
      allowAnyProcess: session?.allowAnyProcess ?? false,
    );
    _applySession(cleared);
    _notify();
    _quietly(refreshSession());
    return notRestored;
  }

  /// "New scan with All" after a scan that kept nothing: resets the results and
  /// preselects the type "all" on the first scan form.
  Future<void> restartWithAll() async {
    await reset();
    chooseScanType('all');
  }

  Future<void> firstScan({
    required String type,
    required String comparison,
    String? value,
    String? min,
    String? max,
    String? floatMode,
    bool? ignoreCase,
  }) async {
    final pause = (caps?.pauseDuringScan ?? false) && pauseDuringScan;
    final id = await api!.firstScan(
        type: type,
        comparison: comparison,
        value: value,
        min: min,
        max: max,
        floatMode: floatMode,
        ignoreCase: ignoreCase,
        pause: pause);
    _rememberSize(type, value);
    _startScan(id, true);
  }

  void _rememberSize(String type, String? value) {
    final vt = ValueType.fromWire(type);
    if (vt == null || !vt.isVariable || value == null) return;
    unawaited(prefs.setInt('scan.size', encodedSize(vt, value)));
  }

  Future<void> nextScan({
    required String mode,
    String? value,
    String? min,
    String? max,
    bool? ignoreCase,
  }) async {
    final pause = (caps?.pauseDuringScan ?? false) && pauseDuringScan;
    final String id;
    try {
      id = await api!.nextScan(
          mode: mode, value: value, min: min, max: max, ignoreCase: ignoreCase, pause: pause);
      if (mode == 'exact') _rememberSize(session?.type ?? '', value);
    } on ApiException catch (e) {
      // Another request changed the session type meanwhile: re-read it so the
      // form shows the current state, then report.
      if (e.code == 'scan_running' && e.reason == 'state_changed') {
        await refreshSession().catchError((_) {});
      }
      rethrow;
    }
    _startScan(id, false);
  }

  void _startScan(String id, bool first) {
    // The final event may arrive on the WebSocket before the 202 answer.
    if (_finished.contains(id)) {
      _notify();
      return;
    }
    scan = ScanProgress(scanId: id, first: first);
    lastOutcome = null;
    session = (session ?? const SessionState()).copyWith(scanRunning: true);
    _notify();
  }

  Future<void> cancelScan() async {
    await api!.cancelScan();
  }

  Future<void> undo() async {
    try {
      await api!.undo();
    } on ApiException catch (e) {
      if (e.code == 'no_scan' && e.reason == 'undo_unavailable') {
        undoUnavailable = true;
        _notify();
      }
      rethrow;
    }
    resultsVersion++;
    await refreshSession();
  }

  Future<void> reset() async {
    await api!.reset();
    undoUnavailable = false;
    resultsVersion++;
    await refreshSession();
  }

  void clearOutcome() {
    lastOutcome = null;
  }

  void noteGuard(ApiException e) {
    if (e.code == 'write_guard') {
      seenGuards.addAll(e.reasons.isEmpty ? ['write_guard'] : e.reasons);
      _notify();
    }
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    unawaited(_disconnect());
    watchlist.dispose();
    tables.dispose();
    keep.dispose();
    art?.close();
    super.dispose();
  }
}
