// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/json.dart';
import '../api/models.dart';
import '../api/pointers.dart';
import '../util/log.dart';

/// Table entry a watched value was found from: lets the app find it again after
/// a game restart.
class WatchSource {
  const WatchSource(this.table, this.entry);
  final String table;
  final String entry;

  @override
  bool operator ==(Object other) =>
      other is WatchSource && other.table == table && other.entry == entry;
  @override
  int get hashCode => Object.hash(table, entry);
}

/// A value located in the current process.
typedef LocatedValue = ({String entry, String label, String type, int? size, String addr});

class LocatedOutcome {
  const LocatedOutcome(this.updated, this.added, this.skipped);
  final int updated;
  final int added;

  /// Not added: the watchlist is full.
  final int skipped;
}

/// One watched value. A saved location is either `module`+`offset` (survives a
/// game restart) or a bare `addr` (valid for the session it was taken in only).
class WatchEntry {
  const WatchEntry({
    required this.id,
    required this.type,
    required this.label,
    this.size,
    this.addr,
    this.module,
    this.offset,
    this.freezeValue,
    this.pointer = const [],
    this.processToken,
    this.source,
  });

  final String id;
  final String type;
  final String label;

  /// Bytes of a `bytes` or string value; null for numbers.
  final int? size;
  final String? addr;
  final String? module;
  final String? offset;

  /// Value of a saved freeze. Never re-applied automatically: the user taps
  /// "Regeler".
  final String? freezeValue;

  /// Pointer chain from `module`+`offset` or `addr`, evaluation order; the
  /// Deck follows it at each read.
  final List<String> pointer;

  /// Process in which [addr] was valid.
  final String? processToken;
  final WatchSource? source;

  bool get hasPointer => pointer.isNotEmpty;
  bool get hasModule => module != null && offset != null;
  String? get location => moduleLocation(module, offset);

  static const maxLabel = 64;

  static final _idChars = RegExp(r'^[A-Za-z0-9._:-]{1,64}$');
  static int _seq = 0;

  /// New unique entry id (`[A-Za-z0-9._:-]`, ≤ 64 bytes).
  static String newId() =>
      'w${DateTime.now().microsecondsSinceEpoch.toRadixString(36)}${(_seq++).toRadixString(36)}';

  static String clampLabel(String l) {
    final r = l.runes.toList();
    return r.length <= maxLabel ? l : String.fromCharCodes(r.take(maxLabel));
  }

  /// Wire form. The Deck refuses unknown fields, and `size` for anything but
  /// bytes and strings. [pointers]: false for an older Deck, which knows
  /// neither pointers, `process_token` nor `source`.
  Map<String, dynamic> toJson({bool pointers = true}) => {
        'id': id,
        'label': clampLabel(label),
        'type': type,
        if (size != null && (type == 'bytes' || type.startsWith('string_'))) 'size': size,
        'addr': ?addr,
        if (hasModule) 'module': module,
        if (hasModule) 'offset': offset,
        if (freezeValue != null) 'freeze': {'value': freezeValue},
        if (pointers && hasPointer) 'pointer': pointer,
        if (pointers && addr != null) 'process_token': ?processToken,
        if (pointers && source != null) 'source': {'table': source!.table, 'entry': source!.entry},
      };

  /// Parses a Deck entry or a local one (including the first local format
  /// `{addr, type, label}` without id).
  static WatchEntry? fromJson(Object? j) {
    if (j is! Map) return null;
    final type = j['type'];
    if (type is! String) return null;
    final addr = j['addr'] is String ? j['addr'] as String : null;
    final module = j['module'] is String ? j['module'] as String : null;
    final offset = j['offset'] is String ? j['offset'] as String : null;
    if (addr == null && (module == null || offset == null)) return null;
    final rawId = j['id'];
    final fz = j['freeze'];
    final src = j['source'];
    return WatchEntry(
      id: rawId is String && _idChars.hasMatch(rawId) ? rawId : newId(),
      type: type,
      label: clampLabel((j['label'] ?? '').toString()),
      size: j['size'] is num ? (j['size'] as num).toInt() : null,
      addr: addr,
      module: module,
      offset: offset,
      freezeValue: fz is Map && fz['value'] != null ? fz['value'].toString() : null,
      pointer: asStrings(j['pointer']),
      processToken: j['process_token']?.toString(),
      source: src is Map && src['table'] != null && src['entry'] != null
          ? WatchSource(src['table'].toString(), src['entry'].toString())
          : null,
    );
  }

  /// The same entry at an address found in process [token].
  WatchEntry relocated(String addr, String token, [WatchSource? source]) => WatchEntry(
        id: id,
        type: type,
        label: label,
        size: size,
        addr: addr,
        freezeValue: freezeValue,
        processToken: token,
        source: source ?? this.source,
      );

  /// The same entry along a path that holds after a restart: the address of
  /// this session is dropped.
  WatchEntry permanent(KeepPath p) => WatchEntry(
        id: id,
        type: type,
        label: label,
        size: size,
        module: p.module,
        offset: p.offset,
        pointer: p.pointer,
        freezeValue: freezeValue,
        source: source,
      );

  WatchEntry copyWith(
          {String? label,
          String? freezeValue,
          bool clearFreeze = false,
          String? module,
          String? offset,
          String? processToken}) =>
      WatchEntry(
        id: id,
        type: type,
        label: label ?? this.label,
        size: size,
        addr: addr,
        module: module ?? this.module,
        offset: offset ?? this.offset,
        pointer: pointer,
        processToken: processToken ?? this.processToken,
        source: source,
        freezeValue: clearFreeze ? null : (freezeValue ?? this.freezeValue),
      );
}

enum WatchSync { local, syncing, synced, error }

/// Watchlist of the current game, stored on the Deck (`/watchlists/{key}`) with
/// a local copy in the preferences (offline cache).
///
/// Key: the AppID, or `exe-<basename>` for a game without one. The older local
/// list (`watch.<appid|comm>`) is uploaded once if the Deck has nothing for
/// that key, and is left in place as a backup.
class Watchlist extends ChangeNotifier {
  Watchlist(this._prefs);
  final SharedPreferences _prefs;

  /// Updated from `limits.watchlist_entries`.
  int maxItems = 500;

  String _key = '_none';
  ApiClient? _api;
  List<WatchEntry> _items = [];
  WatchSync sync = WatchSync.local;

  /// Resolved address per entry id (null: unresolved).
  final Map<String, String?> _resolved = {};

  /// Process the Deck is attached to: its `process_token`, or "pid:N" with
  /// an older Deck (null: not attached, empty: attached but unknown).
  String? _session;

  /// The Deck stores `process_token` with the entries.
  bool tokens = false;

  /// Older Deck only: entry id → session its bare `addr` was taken in.
  Map<String, String> _localSessions = {};

  /// Last address of each pointer chain in the current session.
  final Map<String, String?> _pointerAddrs = {};
  int _loadSeq = 0;

  /// The Deck list of the current key was read this session: only then may
  /// a PUT replace it (never overwrite entries the app has not seen).
  bool _remoteLoaded = false;

  bool _pushing = false;
  Future<void>? _pushed;
  bool _dirty = false;
  bool _disposed = false;

  String get key => _key;
  List<WatchEntry> get items => List.unmodifiable(_items);

  /// The Deck's list is known, so changes can be saved there.
  bool get ready => _remoteLoaded;

  /// Everything shown is on the Deck.
  bool get saved => _remoteLoaded && !_dirty && !_pushing && sync == WatchSync.synced;

  /// True once module addresses were looked up for the current process.
  bool get resolutionKnown => _modules != null;

  String get _cacheKey => 'watchd.$_key';
  String get _sessionKey => 'watchd.session.$_key';
  String get _migratedKey => 'watchd.migrated.$_key';

  /// Address to read/write for [e] in the current session, or null (stale or
  /// unresolved). Every write and freeze of an entry goes through it.
  String? addressOf(WatchEntry e) => _resolved[e.id];

  WatchEntry? byId(String id) {
    for (final e in _items) {
      if (e.id == id) return e;
    }
    return null;
  }

  /// Switches to [key] (null: no game), loads the local copy, then the
  /// Deck's list through [api] (migrating the legacy local list once).
  Future<void> load(String? key, ApiClient? api, {String? legacyScope}) async {
    final k = key ?? '_none';
    final same = k == _key && identical(api, _api);
    _api = api;
    if (same && sync != WatchSync.error && sync != WatchSync.local) return;
    // Changes not saved yet: sent again, never replaced by the older list.
    if (same && _remoteLoaded && _dirty) return retry();
    final seq = ++_loadSeq;
    if (k != _key) {
      _key = k;
      _items = _readList(_prefs.getString(_cacheKey)) ?? [];
      _localSessions = _readSessions();
      _resolved.clear();
      _pointerAddrs.clear();
      _remoteLoaded = false;
    }
    // Older local list, used until the Deck answers (and for migration).
    final legacy = legacyScope == null ? null : _readList(_prefs.getString('watch.$legacyScope'));
    if (_items.isEmpty &&
        legacy != null &&
        legacy.isNotEmpty &&
        _prefs.getBool(_migratedKey) != true) {
      _items = legacy;
    }
    _reresolve();
    _notify();
    if (api == null || k == '_none') {
      sync = WatchSync.local;
      _notify();
      return;
    }
    sync = WatchSync.syncing;
    _notify();
    try {
      final (remote, _) = await api.getWatchlist(k);
      if (seq != _loadSeq) return;
      final entries = [for (final e in remote) ?WatchEntry.fromJson(e)];
      if (entries.isEmpty && _items.isNotEmpty && _prefs.getBool(_migratedKey) != true) {
        final stored = await _migrate(k, api);
        if (seq != _loadSeq) return;
        _items = stored;
        Log.d('watchlist: migrated ${_items.length} local entries to the Deck');
      } else {
        _items = entries;
      }
      await _prefs.setBool(_migratedKey, true);
      _remoteLoaded = true;
      _writeCache();
      sync = WatchSync.synced;
    } on ApiException catch (e) {
      if (seq != _loadSeq) return;
      // Older daemon without watchlists, or Deck unreachable: local copy.
      sync = e.code == 'not_found' ? WatchSync.local : WatchSync.error;
    }
    _reresolve();
    _notify();
  }

  /// One-time migration of the local list to the Deck, with a local backup.
  /// Entries the Deck would refuse (bytes without a length) stay in the backup
  /// only. Returns what the Deck stored.
  Future<List<WatchEntry>> _migrate(String key, ApiClient api) async {
    await _prefs.setString('watchd.backup.$key', jsonEncode([for (final e in _items) e.toJson()]));
    final (stored, _) = await api.putWatchlist(key, [
      for (final e in _items)
        if (e.type != 'bytes' || e.size != null) e.toJson(pointers: tokens)
    ]);
    return [for (final e in stored) ?WatchEntry.fromJson(e)];
  }

  /// Retries the Deck synchronization after an error.
  Future<void> retry() async {
    if (_api == null) return;
    if (_remoteLoaded) {
      // The Deck list was loaded: the local state is the latest.
      _dirty = true;
      await _push();
    } else {
      await load(_key == '_none' ? null : _key, _api);
    }
  }

  /// Declares the process the Deck is attached to: [id] identifies it (null:
  /// not attached), [tokens] tells whether the Deck stores `process_token`.
  /// Synchronous on purpose: from here on, no address of another process is
  /// handed out, even while the modules are being read again.
  void setSession(String? id, {required bool tokens}) {
    if (id == _session && tokens == this.tokens) return;
    _session = id;
    this.tokens = tokens;
    _modules = null;
    _pointerAddrs.clear();
    _reresolve();
    _notify();
  }

  /// Modules of the current process (null: lookup failed or no process).
  void setModules(List<ModuleInfo>? modules) {
    _modules = modules;
    _reresolve();
    _notify();
  }

  List<ModuleInfo>? _modules;

  /// Process in which the bare address of [e] was valid. With an older Deck
  /// the list cannot carry it: it stays on this phone.
  String? _sessionOf(WatchEntry e) => tokens ? e.processToken : _localSessions[e.id];

  /// The saved position of [e] belongs to another run of the game: not read,
  /// not written, not frozen until it is found again.
  bool isStale(WatchEntry e) =>
      !e.hasModule && _session != null && (_session!.isEmpty || _sessionOf(e) != _session);

  /// A permanent address that leads nowhere in the current process: no save
  /// loaded yet, or another version of the game.
  bool isLost(WatchEntry e) {
    if (_session == null || !tokens || isStale(e)) return false;
    if (e.hasPointer) return _pointerAddrs.containsKey(e.id) && _pointerAddrs[e.id] == null;
    return e.hasModule && _modules != null && _resolved[e.id] == null;
  }

  /// [e] has to be found again before it can be used.
  bool needsFind(WatchEntry e) => isStale(e) || isLost(e);

  void _reresolve() {
    _resolved.clear();
    for (final e in _items) {
      if (_session == null) continue;
      if (e.hasPointer) {
        // Only the Deck follows pointers: known after the first /read.
        if (!isStale(e)) _resolved[e.id] = _pointerAddrs[e.id];
        continue;
      }
      String? a;
      if (e.hasModule && _modules != null) a = _resolveModule(e);
      if (a == null && e.addr != null && _session!.isNotEmpty && _sessionOf(e) == _session) {
        a = e.addr;
      }
      _resolved[e.id] = a;
    }
  }

  /// `/read` item of [e] in the current session, or null when it must not be
  /// read (stale) or cannot be (unresolved).
  Json? readItem(WatchEntry e, {int? size}) {
    final Json base;
    if (e.hasPointer) {
      if (_session == null || isStale(e)) return null;
      base = e.hasModule ? {'module': e.module, 'offset': e.offset} : {'addr': e.addr};
      base['pointer'] = e.pointer;
    } else {
      final a = addressOf(e);
      if (a == null) return null;
      base = {'addr': a};
    }
    return {...base, 'type': e.type, 'size': ?size};
  }

  /// Remembers where the pointer chain of [id] leads now (null: nowhere).
  void setPointerAddress(String id, String? addr) {
    if (_pointerAddrs.containsKey(id) && _pointerAddrs[id] == addr) return;
    _pointerAddrs[id] = addr;
    _reresolve();
    _notify();
  }

  String? _resolveModule(WatchEntry e) {
    final off = RegExp(r'^(-?)0[xX]([0-9a-fA-F]{1,16})$').firstMatch(e.offset!);
    if (off == null) return null;
    for (final m in _modules!) {
      if (m.name == e.module) {
        final o = BigInt.parse(off[2]!, radix: 16);
        final a = off[1]!.isEmpty ? m.base + o : m.base - o;
        return a.isNegative ? null : '0x${a.toRadixString(16)}';
      }
    }
    return null;
  }

  /// Real name of the module a table calls [name] (Windows ignores case);
  /// null when it is not loaded.
  String? moduleName(String name) {
    for (final m in _modules ?? const <ModuleInfo>[]) {
      if (m.name.toLowerCase() == name.toLowerCase()) return m.name;
    }
    return null;
  }

  /// The list already has [addr] for [type]. A saved address of another run
  /// of the game does not count: it is another value.
  bool contains(String addr, String type) => _items.any((e) =>
      e.type == type &&
      (_resolved[e.id] == addr || (e.addr == addr && !e.hasPointer && !isStale(e))));

  /// Adds an entry taken in the current session (its bare `addr` is valid
  /// for this process). Returns false if the list is full or already has it.
  bool add(WatchEntry e) {
    if (_items.length >= maxItems) return false;
    if (e.addr != null && !e.hasPointer && contains(e.addr!, e.type)) return false;
    if (!e.hasModule && !e.hasPointer && e.addr != null) e = _withModule(e);
    if (e.addr != null && _session != null && _session!.isNotEmpty) {
      if (tokens) {
        e = e.copyWith(processToken: _session);
      } else {
        _localSessions[e.id] = _session!;
      }
    }
    _items = [..._items, e];
    if (!tokens) _writeSessions();
    _save();
    return true;
  }

  /// Fills module+offset from the known modules when the Deck did not
  /// (manual entry, older daemon), so the entry survives a restart.
  WatchEntry _withModule(WatchEntry e) {
    final mods = _modules;
    final m = RegExp(r'^0[xX]([0-9a-fA-F]{1,16})$').firstMatch(e.addr!);
    if (mods == null || m == null) return e;
    final a = BigInt.parse(m[1]!, radix: 16);
    for (final mod in mods) {
      if (a >= mod.base && a < mod.base + mod.size) {
        return e.copyWith(module: mod.name, offset: '0x${(a - mod.base).toRadixString(16)}');
      }
    }
    return e;
  }

  /// Older Deck only: accepts the saved bare addresses of [ids] for the current
  /// session, on the user's word. A Deck with `process_token` knows better:
  /// there, a stale address is never used again.
  void useSavedAddresses(Iterable<String> ids) {
    if (_session == null || tokens) return;
    for (final id in ids) {
      _localSessions[id] = _session!;
    }
    _writeSessions();
    _reresolve();
    _notify();
  }

  /// Stores values just found in the current process ("Retrouver les
  /// valeurs"). An entry that comes from the same table entry gets the new
  /// address in place and keeps its id, label, size and saved freeze value;
  /// the others are added when [addMissing] is set. [knownTables]: tables
  /// still on the Deck; an entry without source, or whose table is gone, is
  /// recognized by its label and type. Freezes nothing.
  LocatedOutcome applyLocated(String table, List<LocatedValue> values,
      {required bool addMissing, required Set<String> knownTables}) {
    if (_session == null || _session!.isEmpty) return const LocatedOutcome(0, 0, 0);
    var updated = 0, added = 0, skipped = 0;
    final items = [..._items];
    final taken = <String>{};
    for (final v in values) {
      final source = WatchSource(table, v.entry);
      final label = WatchEntry.clampLabel(v.label);
      var found = [for (var i = 0; i < items.length; i++) if (items[i].source == source) i];
      if (found.isEmpty) {
        final free = [for (final e in items) if (!taken.contains(e.id)) e];
        final match = _matchLocated(free, v, knownTables);
        if (match != null) found = [items.indexOf(match)];
      }
      for (final i in found) {
        taken.add(items[i].id);
        // A permanent address that leads to the same place is worth more.
        if (items[i].source == source &&
            items[i].hasModule &&
            sameHex(_resolved[items[i].id], v.addr)) {
          continue;
        }
        _pointerAddrs.remove(items[i].id);
        items[i] = _withModule(items[i].relocated(v.addr, _session!, source));
      }
      updated += found.length;
      if (found.isNotEmpty || !addMissing) continue;
      if (items.length >= maxItems) {
        skipped++;
        continue;
      }
      final e = _withModule(WatchEntry(
        id: WatchEntry.newId(),
        type: v.type,
        label: label.isEmpty ? v.addr : label,
        size: v.size,
        addr: v.addr,
        processToken: _session,
        source: source,
      ));
      taken.add(e.id);
      items.add(e);
      added++;
    }
    if (updated + added > 0) {
      _items = items;
      _save();
    }
    return LocatedOutcome(updated, added, skipped);
  }

  /// The entry of [entries] that is [v] although it does not come from the same
  /// table entry: a lost one with its label, else one already at its address.
  WatchEntry? _matchLocated(
      List<WatchEntry> entries, LocatedValue v, Set<String> knownTables) {
    final label = WatchEntry.clampLabel(v.label);
    bool orphan(WatchEntry e) =>
        (e.source == null || !knownTables.contains(e.source!.table)) &&
        isStale(e) &&
        label.isNotEmpty &&
        e.label == label &&
        e.type == v.type;
    bool here(WatchEntry e) =>
        e.source == null &&
        !e.hasPointer &&
        e.type == v.type &&
        _resolved[e.id] == v.addr;
    return entries.where(orphan).firstOrNull ?? entries.where(here).firstOrNull;
  }

  /// The user found the value of [id] at [addr] in the current process.
  void relocateEntry(String id, String addr) {
    if (_session == null || _session!.isEmpty) return;
    _pointerAddrs.remove(id);
    _update(id, (e) => _withModule(e.relocated(addr, _session!)));
  }

  /// Gives each entry of [paths] its permanent address, in one save. True
  /// when the Deck stored it; otherwise the change stays here, unsaved, and
  /// [retry] sends it again.
  Future<bool> makePermanent(Map<String, KeepPath> paths) async {
    if (!_remoteLoaded) throw ApiException(status: 0, code: 'network');
    final key = _key;
    _items = [
      for (final e in _items)
        if (paths[e.id] case final p? when !e.hasModule) e.permanent(p) else e
    ];
    paths.keys.forEach(_pointerAddrs.remove);
    _save();
    await _push();
    return key == _key && saved;
  }

  /// A valid (not stale) entry follows [entry] of [table]. [orLost]: also
  /// when its permanent address leads nowhere for now.
  bool follows(String table, String entry, {bool orLost = false}) {
    final s = WatchSource(table, entry);
    return _items.any((e) => e.source == s && !isStale(e) && (orLost || !isLost(e)));
  }

  void remove(String id) {
    _items = [for (final e in _items) if (e.id != id) e];
    if (_localSessions.remove(id) != null) _writeSessions();
    _save();
  }

  /// Removes several entries at once (one save).
  void removeAll(Set<String> ids) {
    _items = [for (final e in _items) if (!ids.contains(e.id)) e];
    _save();
  }

  void rename(String id, String label) =>
      _update(id, (e) => e.copyWith(label: WatchEntry.clampLabel(label)));

  /// Remembers (or forgets with null) the frozen value of [id].
  void setFreezeValue(String id, String? value) => _update(
      id, (e) => value == null ? e.copyWith(clearFreeze: true) : e.copyWith(freezeValue: value));

  void _update(String id, WatchEntry Function(WatchEntry) f) {
    if (byId(id) == null) return;
    _items = [
      for (final e in _items)
        if (e.id == id) f(e) else e
    ];
    _save();
  }

  void _save() {
    _writeCache();
    _reresolve();
    _notify();
    if (_api != null && _key != '_none' && _remoteLoaded) {
      _dirty = true;
      unawaited(_push());
    }
  }

  /// Sends the whole list (PUT replaces it); serialized, the latest state
  /// always wins.
  Future<void> _push() {
    if (_pushing) return _pushed ?? Future.value();
    return _pushed = _pushAll();
  }

  Future<void> _pushAll() async {
    _pushing = true;
    try {
      while (_dirty && _api != null) {
        _dirty = false;
        final key = _key;
        sync = WatchSync.syncing;
        _notify();
        try {
          await _api!.putWatchlist(key, [for (final e in _items) e.toJson(pointers: tokens)]);
          sync = WatchSync.synced;
        } on ApiException catch (e) {
          Log.d('watchlist: save failed (${e.code})');
          sync = WatchSync.error;
          _dirty = true;
          break;
        }
      }
    } finally {
      _pushing = false;
      _notify();
    }
  }

  void _writeCache() {
    unawaited(_prefs.setString(_cacheKey, jsonEncode([for (final e in _items) e.toJson()])));
  }

  List<WatchEntry>? _readList(String? raw) {
    if (raw == null) return null;
    try {
      final list = jsonDecode(raw);
      if (list is List) return [for (final e in list) ?WatchEntry.fromJson(e)];
    } on FormatException {
      return null;
    }
    return null;
  }

  Map<String, String> _readSessions() {
    final raw = _prefs.getString(_sessionKey);
    if (raw == null) return {};
    try {
      final m = jsonDecode(raw);
      if (m is Map) {
        // App 0.5 stored the bare PID.
        return {
          for (final e in m.entries)
            e.key.toString(): e.value is int ? 'pid:${e.value}' : e.value.toString()
        };
      }
    } on FormatException {
      // Ignored: addresses are then treated as unresolved.
    }
    return {};
  }

  void _writeSessions() {
    final ids = {for (final e in _items) e.id};
    _localSessions.removeWhere((k, _) => !ids.contains(k));
    unawaited(_prefs.setString(_sessionKey, jsonEncode(_localSessions)));
  }

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}
