// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// A fake `redeck serve` written in Dart (dart:io HttpServer + WebSocket) that
// follows docs/API.md, so the app can be tested without the real daemon. Not a
// reference implementation: only what tests need.

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:redeck_mobile/src/util/sha256.dart';

const fixturesDir = 'test/fixtures';

/// DER bytes of a PEM certificate.
List<int> pemToDer(String pem) {
  final b64 = pem
      .split('\n')
      .where((l) => l.isNotEmpty && !l.startsWith('-----'))
      .join();
  return base64.decode(b64);
}

String fixtureFingerprint(String name) =>
    toHex(sha256(pemToDer(File('$fixturesDir/${name}_cert.pem').readAsStringSync())));

/// Random test token (43 base64url chars, like the daemon's 32 random bytes).
String testToken() {
  final r = Random.secure();
  return base64Url.encode(List.generate(32, (_) => r.nextInt(256))).replaceAll('=', '');
}

/// 1x1 PNG used as test artwork.
final testPng = base64.decode(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

class FakeDeckServer {
  FakeDeckServer({this.tls = true, this.certName = 'server', String? token})
      : token = token ?? testToken();

  final bool tls;
  final String certName;
  final String token;

  late HttpServer _server;
  final List<WebSocket> sockets = [];
  final List<String> log = []; // "METHOD /path"
  final List<Map<String, dynamic>> writes = [];
  final List<Map<String, dynamic>> scanRequests = [];

  // --- configurable state ---
  Map<String, dynamic> caps = {
    'types': ['int8', 'int16', 'int32', 'int64', 'uint8', 'uint16', 'uint32', 'uint64',
      'float32', 'float64', 'bytes'],
    'first': ['exact'],
    'next': ['exact'],
    'float_modes': ['exact', 'rounded', 'extreme', 'truncated'],
    'wildcards': false,
    'freeze': false,
    'pause_during_scan': true,
    'limits': {'results_page': 500, 'read_items': 200, 'write_addrs': 1000},
  };
  Map<String, dynamic>? game = {
    'app_id': '1145360',
    'name': 'Hades',
    'name_source': 'appmanifest',
    'source': 'reaper',
    'processes': [
      {'pid': 4242, 'uid': 1000, 'comm': 'Hades.exe', 'cmdline': 'Z:\\Hades.exe', 'score': 900,
        'reasons': {'threads': 120}, 'attachable': true},
      {'pid': 4100, 'uid': 1000, 'comm': 'wineserver', 'cmdline': 'wineserver', 'score': 50,
        'reasons': {}, 'attachable': false},
    ],
  };

  /// Extra processes of `GET /processes?all=true` (not part of the game).
  List<Map<String, dynamic>> otherProcesses = [
    {'pid': 3000, 'uid': 1000, 'comm': 'steamwebhelper', 'cmdline': 'steamwebhelper', 'score': 0,
      'reasons': {}},
    {'pid': 5000, 'uid': 1000, 'comm': 'mygame', 'cmdline': '/home/deck/mygame', 'score': 0,
      'reasons': {}},
  ];

  /// Comms the attach guard always refuses.
  static const steamClientComms = {'steam', 'steamwebhelper', 'reaper', 'srt-bwrap', 'wineserver'};

  /// serve --allow-any-process.
  bool allowAnyProcess = false;

  /// Next `POST /scan/next` answers 409 scan_running/state_changed and
  /// switches the session type to this value.
  String? nextScanTypeChange;

  /// Next scan ends with a `scan_error` event carrying this error code
  /// (e.g. "storage", reason scratch_space).
  String? scanErrorCode;

  /// `POST /scan/undo` answers 409 no_scan/undo_unavailable.
  bool undoUnavailable = false;

  List<Map<String, dynamic>> get _gameProcs => [
    for (final p in (game?['processes'] as List?) ?? const []) (p as Map).cast<String, dynamic>(),
  ];

  bool _isSteamClient(Map<String, dynamic> p) => steamClientComms.contains(p['comm']);

  bool _isGame(int pid) => _gameProcs.any((p) => p['pid'] == pid);

  Map<String, dynamic>? _proc(int pid) {
    for (final p in [..._gameProcs, ...otherProcesses]) {
      if (p['pid'] == pid) return p;
    }
    return null;
  }

  /// Simulates a stale process list: every entry claims to be attachable,
  /// so the app sends attach requests the guard refuses.
  bool staleAttachable = false;

  bool _attachable(Map<String, dynamic> p) =>
      staleAttachable ||
      !_isSteamClient(p) && (allowAnyProcess || _isGame(p['pid'] as int));
  int? pid;
  String? comm;
  int round = 0;
  bool canUndo = false;
  bool scanRunning = false;
  String? type;
  bool paused = false;
  List<String> results = [];

  /// Results before the last next scan, restored by an undo.
  List<String> _undoResults = [];
  Map<String, String> prev = {};
  final Map<String, String> memory = {};
  int firstScanResults = 250;
  Duration scanStep = const Duration(milliseconds: 20);
  Set<String> execAddrs = {};
  List<String> anticheat = [];
  bool allowAnticheatWrites = false;
  bool get writesBlocked => anticheat.isNotEmpty && !allowAnticheatWrites;
  Map<String, String> failAddrs = {};
  int _scanSeq = 0;
  String? _currentScan;
  bool _cancelRequested = false;

  // --- modules, freezes and watchlists ---

  /// Modules of the attached process (`GET /modules`); results and /read
  /// items inside one carry `module` and `offset`.
  List<Map<String, dynamic>> modules = [
    {'name': 'Hades.exe', 'path': 'Z:\\Hades.exe', 'base': '0x10000', 'size': 0x100},
  ];

  /// False: `GET /modules` answers 404 (older daemon).
  bool modulesEndpoint = true;

  /// Active freezes by id.
  final Map<String, Map<String, dynamic>> freezes = {};
  int freezeInterval = 100;
  final List<Map<String, dynamic>> freezeRequests = [];
  int _freezeSeq = 0;

  /// Stored watchlists by key, with their update time.
  final Map<String, List<Map<String, dynamic>>> watchlists = {};
  final Map<String, String> watchlistUpdated = {};
  final List<Map<String, dynamic>> watchlistPuts = [];
  final List<Map<String, dynamic>> readRequests = [];

  /// Switches the capabilities to strings, comparisons per type, freezes and
  /// watchlists.
  void withFreeze() {
    const numeric = ['int8', 'int16', 'int32', 'int64', 'uint8', 'uint16', 'uint32', 'uint64',
      'float32', 'float64'];
    const first = ['exact', 'between', 'unknown'];
    const next = ['exact', 'changed', 'unchanged', 'increased', 'decreased', 'between',
      'increased_by', 'decreased_by'];
    caps = {
      'types': [...numeric, 'bytes', 'string_utf8', 'string_utf16le'],
      'first': first,
      'next': next,
      'float_modes': ['exact', 'rounded', 'extreme', 'truncated'],
      'relative_types': numeric,
      'wildcards': true,
      'freeze': true,
      'pause_during_scan': true,
      'ignore_case_types': ['string_utf8', 'string_utf16le'],
      'modes_by_type': {
        for (final t in numeric) t: {'first': first, 'next': next},
        for (final t in ['bytes', 'string_utf8', 'string_utf16le'])
          t: {'first': ['exact'], 'next': ['exact', 'changed', 'unchanged']},
      },
      'limits': {'results_page': 500, 'read_items': 200, 'write_addrs': 1000, 'read_size': 1024,
        'freeze_items': 200, 'watchlist_entries': 500},
    };
  }

  // --- tables ---

  /// Tables, on/off cheats, pointers and `process_token`.
  void withTables() {
    withAll();
    caps['tables'] = true;
    caps['patches'] = true;
    caps['pointers'] = true;
    caps['limits'] = {
      ...caps['limits'] as Map,
      'tables': 20,
      'table_bytes': 2097152,
      'locate_known': 8,
    };
  }

  bool get _hasTables => caps['pointers'] == true;

  /// Changes with every (simulated) game process.
  String processToken = 'proc-1';

  /// The game was quit and started again: other process, memory moved. The
  /// app must attach again.
  void restartGame({required int newPid}) {
    final old = pid;
    processToken = 'proc-$newPid';
    ((game!['processes'] as List).first as Map)['pid'] = newPid;
    pid = null;
    comm = null;
    memory.clear();
    freezes.clear();
    patchStates.updateAll((_, s) => 'inactive');
    if (old != null) broadcast({'type': 'process_lost', 'pid': old});
  }

  /// Stored tables: id → tree (wire JSON), per key.
  final Map<String, Map<String, Map<String, dynamic>>> tables = {};

  /// Tree given to the next imported table.
  List<Map<String, dynamic>> importEntries = [];
  final List<({String key, String? name, List<int> body})> imports = [];

  /// Patch entry id → state; absent: inactive.
  final Map<String, String> patchStates = {};
  final Map<String, String> patchReasons = {};
  final List<Map<String, dynamic>> patchRequests = [];

  /// Active patches this daemon did not turn on (a killed one did): turning
  /// them off asks for a confirmation too.
  final Set<String> leftoverPatches = {};

  /// Entries that change the same bytes: they switch together.
  Map<String, List<String>> sharedPatches = {};

  /// `restore_failed` of the next detach.
  int restoreFailed = 0;

  /// Answers of the next patch, locate or import request, by error code.
  (int, String, Map<String, dynamic>)? nextTableError;
  final List<Map<String, dynamic>> locateRequests = [];
  List<Map<String, dynamic>> Function(Map<String, dynamic> body)? onLocate;
  bool locateTruncated = false;

  /// Holds the answer of `/locate` until completed.
  Completer<void>? locateGate;


  /// Where each pointer chain leads: "module+offset|0x10,…" → address.
  final Map<String, String> pointerTargets = {};

  List<Map<String, dynamic>> _withStates(List<Map<String, dynamic>> l) => [
        for (final e in l)
          {
            ...e,
            if (e['children'] is List)
              'children': _withStates((e['children'] as List).cast<Map<String, dynamic>>()),
            if (e['kind'] == 'patch')
              'state': pid == null ? 'unavailable' : patchStates[e['id']] ?? 'inactive',
            if (e['kind'] == 'patch') 'reason': pid == null ? 'no_process' : patchReasons[e['id']],
            if (pid == null) 'resolved': null,
          }
      ];

  Map<String, dynamic> _summary(String id, Map<String, dynamic> t) {
    final n = <String, int>{'value': 0, 'patch': 0, 'unsupported': 0};
    void walk(List<dynamic> l) {
      for (final e in l) {
        n.update((e as Map)['kind'] as String, (v) => v + 1, ifAbsent: () => 1);
        walk(e['children'] as List? ?? const []);
      }
    }

    walk(t['entries'] as List);
    return {
      'id': id,
      'name': t['name'],
      if (t['made'] == true) 'made': true,
      'added_at': '2026-12-24T10:00:00Z',
      'counts': {'values': n['value'], 'patches': n['patch'], 'unsupported': n['unsupported']},
    };
  }

  Future<void> _tables(HttpRequest r, String key, String rest) async {
    if (!_hasTables) return _err(r, 404, 'not_found');
    if (!_keyRe.hasMatch(key)) return _err(r, 400, 'bad_request', details: {'field': 'key'});
    final store = tables.putIfAbsent(key, () => {});
    final failure = nextTableError;
    if (failure != null && r.method != 'GET') {
      nextTableError = null;
      await r.drain<void>();
      return _err(r, failure.$1, failure.$2, details: failure.$3);
    }
    if (rest.isEmpty) {
      if (r.method == 'GET') {
        return _json(r, 200, {'items': [for (final e in store.entries) _summary(e.key, e.value)]});
      }
      final body = [for (final c in await r.toList()) ...c];
      imports.add((key: key, name: r.uri.queryParameters['name'], body: body));
      if (!utf8.decode(body, allowMalformed: true).contains('<CheatTable')) {
        return _err(r, 400, 'bad_request', details: {'reason': 'invalid_table'});
      }
      final id = 't${imports.length}';
      store[id] = {'id': id, 'name': r.uri.queryParameters['name'], 'entries': importEntries};
      return _json(r, 200, _summary(id, store[id]!));
    }
    final parts = rest.split('/');
    final t = store[parts.first];
    if (t == null) return _err(r, 404, 'not_found');
    if (parts.length == 1) {
      if (r.method == 'DELETE') {
        store.remove(parts.first);
        return _json(r, 200, {'removed': true});
      }
      return _json(r, 200, {
        'id': parts.first,
        'unsupported': <Object>[],
        'truncated': false,
        ...t,
        'entries': _withStates((t['entries'] as List).cast<Map<String, dynamic>>()),
      });
    }
    if (parts[1] == 'export') {
      r.response.headers.contentType = ContentType.binary;
      r.response.add(utf8.encode('<CheatTable original="${parts.first}"/>'));
      return r.response.close();
    }
    final b = await _body(r);
    if (pid == null) return _err(r, 409, 'no_process');
    if (parts[1] == 'locate') {
      locateRequests.add(b);
      final gate = locateGate;
      if (gate != null) await gate.future;
      return _json(r, 200, {'matches': onLocate!(b), 'truncated': locateTruncated});
    }
    patchRequests.add({'entry': parts[2], ...b});
    if (writesBlocked) {
      return _err(
        r,
        403,
        'write_guard',
        details: {
          'reasons': [for (final a in anticheat) 'anticheat:$a'],
        },
      );
    }
    final on = b['enabled'] == true;
    if (b['confirm'] != true && (on || leftoverPatches.contains(parts[2]))) {
      return _err(
        r,
        428,
        'confirmation_required',
        details: {
          'reasons': ['exec_region'],
        },
      );
    }
    final state = on ? 'active' : 'inactive';
    leftoverPatches.remove(parts[2]);
    for (final id in [parts[2], ...?sharedPatches[parts[2]]]) {
      setPatch(key, parts.first, id, state, on ? 'enabled' : 'disabled');
    }
    return _json(r, 200, {'state': state});
  }

  /// Changes a patch and tells every client.
  void setPatch(String key, String table, String entry, String state, String reason) {
    patchStates[entry] = state;
    patchReasons.remove(entry);
    broadcast({
      'type': 'patch_state',
      'key': key,
      'table': table,
      'entry': entry,
      'state': state,
      'reason': reason,
    });
  }

  // --- making a cheat ---

  /// Making a cheat from what writes a value.
  void withMakeCheats() {
    withPermanentAddresses();
    caps['make_cheats'] = true;
    caps['value_names'] = true;
  }

  /// Address → (name, object) given by the game.
  final Map<String, (String, String)> valueNames = {};
  Map<String, dynamic>? cheatWatch;
  final List<Map<String, dynamic>> watchRequests = [];
  final List<Map<String, dynamic>> madeCheats = [];
  int watchStops = 0;
  int _watchSeq = 0;

  /// Next request about a cheat (not a GET) answers this error.
  (int, String)? nextCheatError;

  /// The game wrote the value: new state of the watch, told to every client.
  void watchNews(Map<String, dynamic> change) {
    cheatWatch = {...cheatWatch!, ...change};
    broadcast({'type': 'cheat_watch', 'key': '1145360', 'watch': cheatWatch});
  }

  Future<void> _cheats(HttpRequest r, String key, String rest) async {
    if (caps['make_cheats'] != true) return _err(r, 404, 'not_found');
    final failure = nextCheatError;
    if (failure != null) {
      nextCheatError = null;
      await r.drain<void>();
      return _err(r, failure.$1, failure.$2);
    }
    final store = tables.putIfAbsent(key, () => {});
    if (rest == 'watch') {
      if (r.method == 'DELETE') {
        watchStops++;
        return _json(r, 200, {'stopped': true});
      }
      final b = await _body(r);
      watchRequests.add(b);
      cheatWatch = {
        'id': 'w${++_watchSeq}',
        'running': true,
        ...b,
        'value': memory[b['addr']],
        'writers': <Object>[],
      };
      return _json(r, 200, cheatWatch!);
    }
    if (r.method == 'DELETE') {
      (store['made']!['entries'] as List).removeWhere((e) => (e as Map)['id'] == rest);
      if ((store['made']!['entries'] as List).isEmpty) store.remove('made');
      return _json(r, 200, {'removed': true});
    }
    final b = await _body(r);
    madeCheats.add(b);
    final id = 'c${madeCheats.length}';
    final t = store.putIfAbsent(
      'made',
      () => {'name': 'Mes cheats', 'made': true, 'entries': <Map<String, dynamic>>[]},
    );
    (t['entries'] as List).add(<String, dynamic>{
      'id': id,
      'label': b['label'],
      'kind': 'patch',
      'adds_code': true,
    });
    return _json(r, 200, {'table': 'made', 'entry': id});
  }

  // --- permanent addresses ---

  /// Permanent addresses and freezes that follow a path.
  void withPermanentAddresses() {
    withTables();
    caps['pointer_scan'] = true;
    caps['freeze_pointers'] = true;
    caps['limits'] = {...caps['limits'] as Map, 'pointer_targets': 32};
  }

  /// Paths the scan finds for each entry id. Where they lead is in
  /// [pointerTargets].
  Map<String, List<Map<String, dynamic>>> scanPaths = {};

  /// Stored searches per key: `{id, rounds, token, targets: [{id, label,
  /// type, paths}]}`.
  final Map<String, List<Map<String, dynamic>>> searches = {};
  final List<Map<String, dynamic>> pointerScans = [];
  final List<Map<String, dynamic>> verifies = [];

  /// Holds the end of the pointer scan until completed.
  Completer<void>? pointerGate;

  /// Next pointer request (not a GET) answers this error.
  (int, String)? nextPointerError;

  /// Next pointer scan ends with this `pointer_error` code.
  String? pointerScanError;
  int _searchSeq = 0;
  bool pointerCancelled = false;

  Map<String, dynamic> searchJson(Map<String, dynamic> s) => {
        'id': s['id'],
        'created_at': '2026-12-24T10:00:00Z',
        'rounds': s['rounds'],
        'same_process': pid != null && s['token'] == processToken,
        'targets': [
          for (final t in s['targets'] as List)
            {
              'id': (t as Map)['id'],
              'label': t['label'],
              'type': t['type'],
              'count': (t['paths'] as List).length,
              'rounds': t['rounds'] ?? s['rounds'],
              'best': [
                for (final p in (t['paths'] as List).cast<Map<String, dynamic>>().take(5))
                  {...p, 'addr': pid == null ? null : _pathAddr(p), 'value': memory[_pathAddr(p)]}
              ],
            }
        ],
      };

  /// Where a path leads now, or null.
  String? _pathAddr(Map<String, dynamic> i) {
    final p = i['pointer'] as List? ?? const [];
    if (p.isNotEmpty) {
      final base = i['module'] == null ? i['addr'] : '${i['module']}+${i['offset']}';
      return pointerTargets['$base|${p.join(',')}'];
    }
    for (final m in modules) {
      if (m['name'] == i['module']) {
        final addr = int.parse(m['base'] as String) + int.parse(i['offset'] as String);
        return '0x${addr.toRadixString(16)}';
      }
    }
    return null;
  }

  Future<void> _pointers(HttpRequest r, String key, String rest) async {
    if (caps['pointer_scan'] != true) return _err(r, 404, 'not_found');
    final store = searches.putIfAbsent(key, () => []);
    if (r.method == 'GET') return _json(r, 200, {'items': [for (final s in store) searchJson(s)]});
    final b = await _body(r);
    final failure = nextPointerError;
    if (failure != null) {
      nextPointerError = null;
      return _err(r, failure.$1, failure.$2);
    }
    if (rest == 'cancel') {
      pointerCancelled = true;
      return _json(r, 200, {'cancelled': true});
    }
    if (rest.isEmpty) {
      if (pid == null) return _err(r, 409, 'no_process');
      pointerScans.add(b);
      pointerCancelled = false;
      final targets = (b['targets'] as List).cast<Map<String, dynamic>>();
      if (targets.isEmpty || targets.length > 32) return _err(r, 400, 'bad_request');
      final id = 'ptr-${++_scanSeq}';
      final gate = pointerGate;
      unawaited(() async {
        await Future<void>.delayed(scanStep);
        broadcast({'type': 'pointer_progress', 'scan_id': id, 'done': 40, 'total': 100});
        await gate?.future;
        if (pointerCancelled) return;
        final err = pointerScanError;
        if (err != null) {
          pointerScanError = null;
          broadcast({
            'type': 'pointer_error',
            'scan_id': id,
            'error': {'code': err, 'details': <String, Object>{}},
          });
          return;
        }
        final s = {
          'id': 's${++_searchSeq}',
          'rounds': 1,
          'token': processToken,
          'targets': [
            for (final t in targets)
              {
                'id': t['id'],
                'label': t['label'],
                'type': t['type'],
                'paths': scanPaths[t['id']] ?? <Map<String, dynamic>>[],
              },
          ],
        };
        store.add(s);
        broadcast({'type': 'pointer_done', 'scan_id': id, 'search': searchJson(s)});
      }());
      return _json(r, 202, {'scan_id': id});
    }
    final parts = rest.split('/');
    final s = store.where((s) => s['id'] == parts.first).firstOrNull;
    if (s == null) return _err(r, 404, 'not_found');
    if (r.method == 'DELETE') {
      store.remove(s);
      return _json(r, 200, {'removed': true});
    }
    verifies.add(b);
    if (pid == null) return _err(r, 409, 'no_process');
    if (s['token'] == processToken) return _err(r, 409, 'same_process');
    if (b['process_token'] != null && b['process_token'] != processToken) {
      return _err(r, 409, 'process_changed');
    }
    final kept = {
      for (final v in (b['targets'] as List).cast<Map<String, dynamic>>())
        v['id']: [
          for (final t in (s['targets'] as List).cast<Map<String, dynamic>>())
            if (t['id'] == v['id'])
              for (final p in (t['paths'] as List).cast<Map<String, dynamic>>())
                if (_pathAddr(p) == v['addr']) p
        ]
    };
    if (kept.values.every((p) => p.isEmpty)) return _err(r, 409, 'no_path_left');
    for (final t in (s['targets'] as List).cast<Map<String, dynamic>>()) {
      if (kept[t['id']] case final p?) {
        t['paths'] = p;
        t['rounds'] = (t['rounds'] as int? ?? s['rounds'] as int) + 1;
      }
    }
    s['token'] = processToken;
    s['rounds'] = (s['rounds'] as int) + 1;
    return _json(r, 200, searchJson(s));
  }

  /// Next PUTs of a watchlist fail.
  bool failWatchlistPuts = false;

  /// Final address of a /read item, or null when unresolved.
  String? _readAddr(Map<String, dynamic> i) {
    if (!_hasTables && (i.containsKey('pointer') || i.containsKey('module'))) return null;
    final base = i['addr'] as String? ?? '${i['module']}+${i['offset']}';
    final p = i['pointer'];
    return p is List ? pointerTargets['$base|${p.join(',')}'] : base;
  }

  // --- detach and the type "all" ---

  /// `POST /detach` and `session` events after attach/detach.
  void withDetach() {
    caps['detach'] = true;
  }

  /// Adds the type "all" to [withFreeze].
  void withAll() {
    withFreeze();
    withDetach();
    const next = ['exact', 'changed', 'unchanged', 'increased', 'decreased', 'between',
      'increased_by', 'decreased_by'];
    caps['types'] = [...(caps['types'] as List), 'all'];
    (caps['modes_by_type'] as Map)['all'] = {'first': ['exact', 'between'], 'next': next};
  }

  /// Real types given to the results of an "all" first scan, in turn.
  List<String> allResultTypes = ['int32', 'float32', 'float64', 'uint16'];

  /// When set, GET /results returns these items as they are: an "all" scan
  /// lists one address once per matching type.
  List<Map<String, dynamic>>? resultItems;

  /// Real type of each result of an "all" session.
  final Map<String, String> resultTypes = {};
  final List<Map<String, dynamic>> detachRequests = [];

  void _broadcastSession() => broadcast({'type': 'session', 'pid': pid, 'session': session});

  /// `module`/`offset` of [addr] when it is inside a module.
  Map<String, String> locate(String addr) {
    final a = int.parse(addr.substring(2), radix: 16);
    for (final m in modules) {
      final base = int.parse((m['base'] as String).substring(2), radix: 16);
      if (a >= base && a < base + (m['size'] as int)) {
        return {'module': m['name'] as String, 'offset': '0x${(a - base).toRadixString(16)}'};
      }
    }
    return const {};
  }

  List<Map<String, dynamic>> get _freezeList => [
        for (final f in freezes.values)
          {...f, 'writes': f['writes'] ?? 0, 'failures': f['failures'] ?? 0}
      ];

  void broadcastFreezeState([List<Map<String, String>> removed = const []]) =>
      broadcast({'type': 'freeze_state', 'items': _freezeList, 'removed': removed});

  /// Removes every freeze as the daemon would (failures, process_lost...).
  void dropFreezes(String reason) {
    final removed = [for (final id in freezes.keys) {'id': id, 'reason': reason}];
    freezes.clear();
    broadcastFreezeState(removed);
  }

  /// Sets `last_error` on the freeze of [addr] and broadcasts the state.
  void failFreeze(String addr, String error, int failures) {
    for (final f in freezes.values) {
      if (f['addr'] == addr) {
        f['last_error'] = error;
        f['failures'] = failures;
      }
    }
    broadcastFreezeState();
  }

  /// Art kinds the Deck has for the current game (others answer 404).
  Set<String> artKinds = {'hero', 'logo'};

  /// When set, this server also plays the Steam CDN under `/cdn/<appid>/<file>`.
  Set<String> cdnFiles = {};

  int get port => _server.port;

  String get pairingUrl {
    if (!tls) return 'redeck://pair?v=1&h=127.0.0.1&p=$port&t=$token&s=http';
    return 'redeck://pair?v=1&h=127.0.0.1&p=$port&t=$token&fp=${fixtureFingerprint(certName)}';
  }

  Future<void> start() async {
    if (tls) {
      final ctx = SecurityContext()
        ..useCertificateChain('$fixturesDir/${certName}_cert.pem')
        ..usePrivateKey('$fixturesDir/${certName}_key.pem');
      _server = await HttpServer.bindSecure(InternetAddress.loopbackIPv4, 0, ctx);
    } else {
      _server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    }
    _server.listen(_handle);
  }

  Future<void> close() async {
    for (final s in [...sockets]) {
      await s.close();
    }
    await _server.close(force: true);
  }

  /// Drops every WebSocket (simulates a network cut / screen lock).
  Future<void> dropSockets() async {
    for (final s in [...sockets]) {
      await s.close(WebSocketStatus.goingAway);
    }
    sockets.clear();
  }

  Map<String, dynamic> get session => {
        'pid': pid,
        'comm': comm,
        'round': round,
        'count': results.length,
        'can_undo': canUndo,
        'scan_running': scanRunning,
        'type': type,
        'pause_during_scan': paused,
        'allow_any_process': allowAnyProcess,
        if (_hasTables) 'process_token': pid == null ? null : processToken,
        'write_guard': {
          'anticheat': [for (final a in anticheat) 'anticheat:$a'],
          'allow_anticheat_writes': allowAnticheatWrites,
          'writes_blocked': writesBlocked,
        },
      };

  void broadcast(Map<String, dynamic> ev) {
    final msg = jsonEncode({...ev, 'ts': DateTime.now().millisecondsSinceEpoch});
    for (final s in sockets) {
      s.add(msg);
    }
  }

  Future<void> _json(HttpRequest r, int status, Object? body) async {
    r.response.statusCode = status;
    r.response.headers.contentType = ContentType.json;
    r.response.write(jsonEncode(body));
    await r.response.close();
  }

  Future<void> _err(HttpRequest r, int status, String code, {Map<String, dynamic>? details}) =>
      _json(r, status, {
        'error': {
          'code': code,
          'message': {'fr': 'Erreur $code', 'en': 'Error $code'},
          'details': details ?? {},
        }
      });

  Future<Map<String, dynamic>> _body(HttpRequest r) async {
    final text = await utf8.decoder.bind(r).join();
    if (text.isEmpty) return {};
    return (jsonDecode(text) as Map).cast<String, dynamic>();
  }

  Future<void> _handle(HttpRequest r) async {
    final path = r.uri.path;
    log.add('${r.method} $path');
    if (path == '/health') {
      return _json(r, 200, {'status': 'ok', 'api': '1.0-draft', 'version': 'fake'});
    }
    if (path.startsWith('/cdn/')) {
      // Fake public CDN: no auth.
      final file = path.split('/').last;
      if (!cdnFiles.contains(file)) return _err(r, 404, 'not_found');
      r.response.headers.contentType = ContentType('image', 'png');
      r.response.add(testPng);
      return r.response.close();
    }
    if (r.headers.value(HttpHeaders.hostHeader) != '127.0.0.1:$port') {
      return _err(r, 421, 'bad_host');
    }
    final auth = r.headers.value(HttpHeaders.authorizationHeader);
    if (auth != 'Bearer $token') return _err(r, 401, 'unauthorized');
    if (r.uri.queryParameters.containsKey('t') || r.uri.queryParameters.containsKey('token')) {
      return _err(r, 400, 'bad_request'); // tokens never go in URLs
    }

    final fz = RegExp(r'^/api/v1/freeze/([^/]+)$').firstMatch(path);
    if (fz != null && fz[1] != 'clear') {
      if (r.method != 'DELETE') return _err(r, 405, 'bad_request');
      final id = Uri.decodeComponent(fz[1]!);
      if (freezes.remove(id) == null) return _err(r, 404, 'not_found');
      broadcastFreezeState([{'id': id, 'reason': 'removed'}]);
      return _json(r, 200, {'removed': true});
    }
    final wl = RegExp(r'^/api/v1/watchlists/([^/]+)$').firstMatch(path);
    if (wl != null) return _watchlist(r, Uri.decodeComponent(wl[1]!));
    if (_hasTables && RegExp(r'^/api/v1/watchlists/[^/]+/export$').hasMatch(path)) {
      r.response.headers.contentType = ContentType.binary;
      r.response.add(utf8.encode('<CheatTable watchlist="1"/>'));
      return r.response.close();
    }
    final ch = RegExp(r'^/api/v1/cheats/([^/]+)/?(.*)$').firstMatch(path);
    if (ch != null) return _cheats(r, Uri.decodeComponent(ch[1]!), Uri.decodeComponent(ch[2]!));
    final pt = RegExp(r'^/api/v1/pointers/([^/]+)/?(.*)$').firstMatch(path);
    if (pt != null) return _pointers(r, Uri.decodeComponent(pt[1]!), pt[2]!);
    final tb = RegExp(r'^/api/v1/tables/([^/]+)/?(.*)$').firstMatch(path);
    if (tb != null) return _tables(r, Uri.decodeComponent(tb[1]!), Uri.decodeComponent(tb[2]!));

    final art = RegExp(r'^/api/v1/games/([^/]+)/art/([^/]+)$').firstMatch(path);
    if (r.method == 'GET' && art != null) {
      if (!RegExp(r'^[0-9]+$').hasMatch(art[1]!)) return _err(r, 400, 'bad_request');
      if (art[1] != game?['app_id'] || !artKinds.contains(art[2])) return _err(r, 404, 'not_found');
      r.response.headers.contentType = ContentType('image', 'png');
      r.response.headers.set(HttpHeaders.cacheControlHeader, 'max-age=86400');
      r.response.add(testPng);
      return r.response.close();
    }
    try {
      switch ('${r.method} $path') {
        case 'GET /api/v1/events':
          if (!WebSocketTransformer.isUpgradeRequest(r)) return _err(r, 400, 'bad_request');
          final ws = await WebSocketTransformer.upgrade(r);
          sockets.add(ws);
          ws.add(jsonEncode({
            'type': 'hello',
            'ts': DateTime.now().millisecondsSinceEpoch,
            'api': '1.0-draft',
            'session': session,
          }));
          ws.listen((m) {
            final j = jsonDecode(m as String) as Map;
            if (j['type'] == 'ping') ws.add(jsonEncode({'type': 'pong', 'ts': 0}));
            if (j['type'] == 'cancel') _cancelRequested = true;
          }, onDone: () => sockets.remove(ws));
          return;
        case 'GET /api/v1/capabilities':
          return _json(r, 200, {...caps, 'allow_any_process': allowAnyProcess});
        case 'GET /api/v1/game':
          return _json(r, 200, {'game': game});
        case 'GET /api/v1/processes':
          final all = r.uri.queryParameters['all'] == 'true';
          return _json(r, 200, [
            for (final p in [..._gameProcs, if (all) ...otherProcesses])
              {...p, 'attachable': _attachable(p)}
          ]);
        case 'POST /api/v1/attach':
          final b = await _body(r);
          final p = b['pid'] as int;
          final proc = _proc(p);
          if (proc == null) return _err(r, 404, 'not_found');
          if (_isSteamClient(proc)) {
            return _err(r, 403, 'forbidden', details: {'reason': 'steam_client'});
          }
          if (!allowAnyProcess && !_isGame(p)) {
            return _err(r, 403, 'forbidden', details: {'reason': 'not_game_process'});
          }
          pid = p;
          comm = proc['comm'] as String;
          round = 0;
          results = [];
          canUndo = false;
          type = null;
          resultTypes.clear();
          await _json(r, 200, {'pid': p, 'comm': comm, 'attached': true});
          if (caps['detach'] == true) _broadcastSession();
          return;
        case 'POST /api/v1/detach':
          if (caps['detach'] != true) return _err(r, 404, 'not_found');
          detachRequests.add(await _body(r));
          final old = pid;
          if (old == null) return _json(r, 200, {'detached': false});
          if (scanRunning) _cancelRequested = true;
          pid = null;
          comm = null;
          round = 0;
          results = [];
          canUndo = false;
          type = null;
          resultTypes.clear();
          if (freezes.isNotEmpty) dropFreezes('detached');
          await _json(r, 200, {
            'detached': true,
            'pid': old,
            if (restoreFailed > 0) 'restore_failed': restoreFailed,
          });
          _broadcastSession();
          return;
        case 'GET /api/v1/session':
          return _json(r, 200, session);
        case 'POST /api/v1/scan/first':
          return _firstScan(r, await _body(r));
        case 'POST /api/v1/scan/next':
          return _nextScan(r, await _body(r));
        case 'POST /api/v1/scan/cancel':
          final was = scanRunning;
          _cancelRequested = true;
          return _json(r, 200, {'cancelled': was, if (was) 'scan_id': ?_currentScan});
        case 'POST /api/v1/scan/undo':
          if (undoUnavailable) {
            return _err(r, 409, 'no_scan', details: {'reason': 'undo_unavailable'});
          }
          if (!canUndo) return _err(r, 409, 'no_scan', details: {'reason': 'no_history'});
          canUndo = false;
          round = max(0, round - 1);
          results = _undoResults;
          return _json(r, 200, session);
        case 'POST /api/v1/scan/reset':
          results = [];
          round = 0;
          canUndo = false;
          return _json(r, 200, session);
        case 'GET /api/v1/results':
          final off = int.parse(r.uri.queryParameters['offset'] ?? '0');
          final lim = int.parse(r.uri.queryParameters['limit'] ?? '100');
          if (lim > 500 || lim < 1) return _err(r, 400, 'bad_request');
          if (pid == null) return _err(r, 409, 'no_process');
          if (round == 0) return _err(r, 409, 'no_scan');
          final fixed = resultItems;
          if (fixed != null) {
            return _json(r, 200, {
              'total': fixed.length, 'offset': off, 'limit': lim, 'type': type,
              'items': fixed.skip(off).take(lim).toList(),
            });
          }
          final page = results.skip(off).take(lim);
          return _json(r, 200, {
            'total': results.length,
            'offset': off,
            'limit': lim,
            'type': type,
            'items': [
              for (final a in page)
                {
                  'addr': a,
                  'value': memory[a],
                  'prev': ?prev[a],
                  if (type == 'all') 'type': resultTypes[a],
                  ...locate(a),
                }
            ],
          });
        case 'POST /api/v1/names':
          if (caps['value_names'] != true) return _err(r, 404, 'not_found');
          final b = await _body(r);
          return _json(r, 200, {
            'items': [
              for (final a in b['addrs'] as List)
                if (valueNames[a] case (final name, final object))
                  {'addr': a, 'name': name, 'object': object},
            ]
          });
        case 'POST /api/v1/read':
          final b = await _body(r);
          final items = (b['items'] as List).cast<Map<String, dynamic>>();
          if (items.length > 200) return _err(r, 400, 'bad_request');
          if (items.any((i) => i['type'] == 'all')) {
            return _err(r, 400, 'bad_request', details: {'field': 'type'});
          }
          readRequests.addAll(items);
          return _json(r, 200, {
            'items': [
              for (final i in items)
                if (_readAddr(i) case final addr?)
                  {
                    'addr': addr,
                    'type': i['type'],
                    'value': memory[addr],
                    if (memory[addr] == null) 'error': 'efault',
                    if (i['type'] == 'bytes' && i['size'] == null) 'error': 'bad_size',
                    ...locate(addr),
                  }
                else
                  {'addr': i['addr'], 'type': i['type'], 'value': null, 'error': 'unresolved'}
            ]
          });
        case 'POST /api/v1/write':
          return _write(r, await _body(r));
        case 'GET /api/v1/modules':
          if (!modulesEndpoint) return _err(r, 404, 'not_found');
          if (pid == null) return _err(r, 409, 'no_process');
          return _json(r, 200, {'items': modules});
        case 'POST /api/v1/freeze':
          return _freeze(r, await _body(r));
        case 'GET /api/v1/freeze':
          return _json(r, 200, {'interval_ms': freezeInterval, 'items': _freezeList});
        case 'POST /api/v1/freeze/clear':
          final n = freezes.length;
          final removed = [for (final id in freezes.keys) {'id': id, 'reason': 'cleared'}];
          freezes.clear();
          if (n > 0) broadcastFreezeState(removed);
          return _json(r, 200, {'removed': n});
      }
      return _err(r, 404, 'not_found');
    } catch (e) {
      return _err(r, 500, 'internal');
    }
  }

  Future<void> _firstScan(HttpRequest r, Map<String, dynamic> b) async {
    scanRequests.add(b);
    if (pid == null) return _err(r, 409, 'no_process');
    if (scanRunning) return _err(r, 409, 'scan_running');
    if (!(caps['first'] as List).contains(b['comparison'])) return _err(r, 501, 'not_implemented');
    final mbt = caps['modes_by_type'];
    if (mbt is Map &&
        mbt[b['type']] is Map &&
        !((mbt[b['type']] as Map)['first'] as List).contains(b['comparison'])) {
      return _err(r, 400, 'bad_request', details: {'field': 'comparison'});
    }
    if (b['type'] == 'all' && b.containsKey('float_mode')) {
      return _err(r, 400, 'bad_request', details: {'field': 'float_mode'});
    }
    final id = 'scan-${++_scanSeq}';
    final value = b['value'] as String? ?? '0';
    _runScan(r, id, b['pause'] == true, () {
      type = b['type'] as String;
      prev = {};
      resultTypes.clear();
      results = [
        for (var i = 0; i < firstScanResults; i++) '0x${(0x10000 + i * 4).toRadixString(16)}',
      ];
      for (var i = 0; i < results.length; i++) {
        memory[results[i]] = value;
        if (type == 'all') resultTypes[results[i]] = allResultTypes[i % allResultTypes.length];
      }
    });
    return _json(r, 202, {'scan_id': id});
  }

  Future<void> _nextScan(HttpRequest r, Map<String, dynamic> b) async {
    scanRequests.add(b);
    if (pid == null) return _err(r, 409, 'no_process');
    if (round == 0) return _err(r, 409, 'no_scan');
    if (scanRunning) return _err(r, 409, 'scan_running');
    if (!(caps['next'] as List).contains(b['mode'])) return _err(r, 501, 'not_implemented');
    if (nextScanTypeChange != null) {
      type = nextScanTypeChange;
      nextScanTypeChange = null;
      return _err(r, 409, 'scan_running', details: {'reason': 'state_changed'});
    }
    final id = 'scan-${++_scanSeq}';
    _runScan(r, id, b['pause'] == true, () {
      final before = {for (final a in results) a: memory[a] ?? ''};
      _undoResults = results;
      results = results.where((a) => memory[a] == b['value']).toList();
      prev = {for (final a in results) a: before[a]!};
    });
    return _json(r, 202, {'scan_id': id});
  }

  void _runScan(HttpRequest r, String id, bool pause, void Function() apply) {
    scanRunning = true;
    _currentScan = id;
    _cancelRequested = false;
    paused = pause;
    unawaited(() async {
      for (var step = 1; step <= 3; step++) {
        await Future<void>.delayed(scanStep);
        if (_cancelRequested) {
          scanRunning = false;
          broadcast({'type': 'scan_cancelled', 'scan_id': id});
          return;
        }
        // Like the real daemon: no byte progress yet, elapsed time only.
        broadcast({'type': 'scan_progress', 'scan_id': id, 'done_bytes': null, 'total_bytes': 300,
          'elapsed_ms': step * scanStep.inMilliseconds});
      }
      final err = scanErrorCode;
      if (err != null) {
        scanErrorCode = null;
        scanRunning = false;
        _currentScan = null;
        broadcast({
          'type': 'scan_error',
          'scan_id': id,
          'error': {
            'code': err,
            'message': {'fr': 'Erreur $err', 'en': 'Error $err'},
            'details': {if (err == 'storage') 'reason': 'scratch_space'},
          },
        });
        return;
      }
      apply();
      round++;
      canUndo = round > 1;
      scanRunning = false;
      broadcast({
        'type': 'scan_done',
        'scan_id': id,
        'count': results.length,
        'round': round,
        'can_undo': canUndo,
        'duration_ms': 60,
        'paused': pause,
      });
      _currentScan = null;
    }());
  }

  String? get currentScan => _currentScan;

  Future<void> _write(HttpRequest r, Map<String, dynamic> b) async {
    writes.add(b);
    if (b['type'] == 'all') return _err(r, 400, 'bad_request', details: {'field': 'type'});
    final addrs = (b['addrs'] as List?)?.cast<String>() ?? [];
    if (addrs.isEmpty || addrs.length > 1000) return _err(r, 400, 'bad_request');
    if (writesBlocked) {
      return _err(
        r,
        403,
        'write_guard',
        details: {
          'reasons': [for (final a in anticheat) 'anticheat:$a'],
        },
      );
    }
    if (b['confirm'] != true && addrs.any(execAddrs.contains)) {
      return _err(
        r,
        428,
        'confirmation_required',
        details: {
          'reasons': ['exec_region'],
          'addrs': addrs.where(execAddrs.contains).take(64).toList(),
        },
      );
    }
    final failed = <Map<String, String>>[];
    for (final a in addrs) {
      if (failAddrs.containsKey(a)) {
        failed.add({'addr': a, 'reason': failAddrs[a]!});
      } else {
        memory[a] = b['value'] as String;
      }
    }
    final body = {
      'requested': addrs.length,
      'written': addrs.length - failed.length,
      'failed': failed,
    };
    return _json(r, failed.isEmpty ? 200 : 207, body);
  }

  Future<void> _freeze(HttpRequest r, Map<String, dynamic> b) async {
    freezeRequests.add(b);
    if (pid == null) return _err(r, 409, 'no_process');
    final items = [
      for (final i in (b['items'] as List? ?? const []).cast<Map<String, dynamic>>())
        // A path is followed; the answer carries both.
        i.containsKey('module') || i.containsKey('pointer') ? {...i, 'addr': _pathAddr(i)} : i
    ];
    if (caps['freeze_pointers'] != true &&
        items.any((i) => i.containsKey('module') || i.containsKey('pointer'))) {
      return _err(r, 400, 'bad_request');
    }
    final iv = b['interval_ms'];
    if (iv != null && (iv is! int || iv < 50 || iv > 5000)) {
      return _err(r, 400, 'bad_request', details: {'field': 'interval_ms'});
    }
    final fresh = items.where((i) => !freezes.values.any((f) => f['addr'] == i['addr'])).length;
    if (items.isEmpty || items.length > 200 || freezes.length + fresh > 200) {
      return _err(r, 400, 'bad_request', details: {'max': 200});
    }
    for (var i = 0; i < items.length; i++) {
      if (items[i]['type'] == 'all') {
        return _err(r, 400, 'bad_request', details: {'field': 'type', 'index': i});
      }
      if (items[i]['type'] == 'bytes' && (items[i]['value'] as String).contains('??')) {
        return _err(r, 400, 'bad_request', details: {'reason': 'wildcard', 'index': i});
      }
    }
    if (writesBlocked) {
      return _err(
        r,
        403,
        'write_guard',
        details: {
          'reasons': [for (final a in anticheat) 'anticheat:$a'],
        },
      );
    }
    final outside = [for (final i in items) if (!memory.containsKey(i['addr'])) i['addr']];
    if (outside.isNotEmpty) {
      return _err(r, 400, 'bad_request', details: {
        'reason': 'region',
        'failed': [for (final a in outside) {'addr': a, 'reason': 'outside_region'}],
      });
    }
    final exec = [for (final i in items) if (execAddrs.contains(i['addr'])) i['addr']];
    if (b['confirm'] != true && exec.isNotEmpty) {
      return _err(
        r,
        428,
        'confirmation_required',
        details: {
          'reasons': ['exec_region'],
          'addrs': exec,
        },
      );
    }
    if (iv != null) freezeInterval = iv as int;
    final out = <Map<String, dynamic>>[];
    for (final i in items) {
      var id = freezes.entries
          .where((e) => e.value['addr'] == i['addr'])
          .map((e) => e.key)
          .firstOrNull;
      id ??= 'f${++_freezeSeq}';
      final value = (i['value'] as String).startsWith('+')
          ? (i['value'] as String).substring(1)
          : i['value'];
      freezes[id] = {'id': id, 'addr': i['addr'], 'type': i['type'], 'value': value,
        if (i['size'] != null) 'size': i['size'],
        for (final k in const ['module', 'offset', 'pointer']) k: ?i[k]};
      memory[i['addr'] as String] = value as String;
      out.add({...freezes[id]!});
    }
    broadcastFreezeState();
    return _json(r, 200, {'items': out});
  }

  static final _keyRe = RegExp(r'^([0-9]{1,20}|exe-[A-Za-z0-9._-]+)$');
  static const _entryFields = {'id', 'label', 'type', 'size', 'addr', 'module', 'offset', 'freeze'};

  Future<void> _watchlist(HttpRequest r, String key) async {
    if (!_keyRe.hasMatch(key) || key.length > 64) {
      return _err(r, 400, 'bad_request', details: {'field': 'key'});
    }
    Map<String, dynamic> doc() =>
        {'key': key, 'entries': watchlists[key] ?? [], 'updated_at': watchlistUpdated[key]};
    if (r.method == 'GET') return _json(r, 200, doc());
    if (r.method != 'PUT') return _err(r, 405, 'bad_request');
    final b = await _body(r);
    if (failWatchlistPuts) return _err(r, 500, 'internal');
    watchlistPuts.add({'key': key, ...b});
    final entries = b['entries'];
    if (entries is! List || entries.length > 500) {
      return _err(r, 400, 'bad_request', details: {'field': 'entries'});
    }
    final ids = <String>{};
    for (var i = 0; i < entries.length; i++) {
      final e = (entries[i] as Map).cast<String, dynamic>();
      final unknown = e.keys.where(
        (k) =>
            !_entryFields.contains(k) &&
            !(_hasTables && const {'pointer', 'process_token', 'source'}.contains(k)),
      );
      final hasLoc = e['addr'] != null || (e['module'] != null && e['offset'] != null);
      final sizeOk = e['type'] == 'bytes'
          ? e['size'] is int
          : ((e['type'] as String? ?? '').startsWith('string_') || e['size'] == null);
      if (unknown.isNotEmpty ||
          e['id'] is! String ||
          !ids.add(e['id'] as String) ||
          !hasLoc ||
          !sizeOk ||
          (e['module'] == null) != (e['offset'] == null)) {
        return _err(r, 400, 'bad_request', details: {'field': 'entries[$i]', 'index': i});
      }
    }
    watchlists[key] = [for (final e in entries) (e as Map).cast<String, dynamic>()];
    watchlistUpdated[key] = DateTime.now().toUtc().toIso8601String();
    return _json(r, 200, doc());
  }
}
