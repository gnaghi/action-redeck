// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// JSON models of the HTTP API (docs/API.md). Parsing is tolerant: unknown
// fields are ignored and missing optional fields get neutral defaults.

import 'json.dart';

export 'json.dart' show Json;

class Limits {
  const Limits({
    this.resultsPage = 500,
    this.readItems = 200,
    this.writeAddrs = 1000,
    this.readSize = 1024,
    this.freezeItems = 200,
    this.watchlistEntries = 500,
    this.tables = 20,
    this.tableBytes = 2 * 1024 * 1024,
    this.locateKnown = 8,
    this.pointerTargets = 32,
  });
  final int resultsPage;
  final int readItems;
  final int writeAddrs;

  /// Largest `size` of a /read item.
  final int readSize;
  final int freezeItems;
  final int watchlistEntries;

  /// Tables per game, bytes of one table, known values of one `/locate`.
  final int tables;
  final int tableBytes;
  final int locateKnown;

  /// Values of one search for permanent addresses.
  final int pointerTargets;

  factory Limits.fromJson(Object? j) {
    if (j is! Map) return const Limits();
    return Limits(
      resultsPage: asInt(j['results_page'], 500).clamp(1, 500),
      readItems: asInt(j['read_items'], 200).clamp(1, 200),
      writeAddrs: asInt(j['write_addrs'], 1000).clamp(1, 1000),
      readSize: asInt(j['read_size'], 1024).clamp(1, 1024),
      freezeItems: asInt(j['freeze_items'], 200).clamp(1, 200),
      watchlistEntries: asInt(j['watchlist_entries'], 500).clamp(1, 500),
      tables: asInt(j['tables'], 20).clamp(1, 1000),
      tableBytes: asInt(j['table_bytes'], 2 * 1024 * 1024).clamp(1, 8 * 1024 * 1024),
      locateKnown: asInt(j['locate_known'], 8).clamp(1, 8),
      pointerTargets: asInt(j['pointer_targets'], 32).clamp(1, 32),
    );
  }
}

/// Comparisons accepted by one type (`modes_by_type`).
class TypeModes {
  const TypeModes({required this.first, required this.next});
  final List<String> first;
  final List<String> next;
}

class Capabilities {
  const Capabilities({
    required this.types,
    required this.first,
    required this.next,
    required this.floatModes,
    required this.wildcards,
    required this.freeze,
    required this.pauseDuringScan,
    required this.limits,
    this.allowAnyProcess = false,
    this.modesByType = const {},
    this.ignoreCaseTypes = const [],
    this.detach = false,
    this.tables = false,
    this.patches = false,
    this.pointers = false,
    this.pointerScan = false,
    this.freezePointers = false,
    this.makeCheats = false,
    this.valueNames = false,
  });
  final List<String> types;
  final List<String> first;
  final List<String> next;
  final List<String> floatModes;
  final bool wildcards;
  final bool freeze;
  final bool pauseDuringScan;
  final Limits limits;

  /// The daemon runs with --allow-any-process.
  final bool allowAnyProcess;

  /// Per-type comparisons; empty with an older daemon.
  final Map<String, TypeModes> modesByType;

  /// Types accepting `ignore_case` (strings, ASCII only).
  final List<String> ignoreCaseTypes;

  /// `POST /detach` exists.
  final bool detach;

  /// Cheat Engine tables, their on/off cheats, and pointer chains with
  /// `process_token`.
  final bool tables;
  final bool patches;
  final bool pointers;

  /// Search for permanent addresses, and freezes that follow a path.
  final bool pointerScan;
  final bool freezePointers;

  /// The Deck can tell what writes a value and make a cheat of it.
  final bool makeCheats;

  /// `POST /names`: what the game itself calls a value.
  final bool valueNames;

  /// Fallback without `modes_by_type`: patterns (bytes, strings) only support
  /// exact first scans and exact/changed/unchanged next scans (the Deck refuses
  /// other comparisons on bytes).
  static bool _isPattern(String type) => type == 'bytes' || type.startsWith('string_');

  /// First-scan comparisons offered for [type].
  List<String> firstFor(String type) {
    final m = modesByType[type];
    if (m != null) return m.first;
    // "all" never supports an unknown first scan.
    if (type == 'all') return [for (final c in first) if (c == 'exact' || c == 'between') c];
    if (_isPattern(type)) return [for (final c in first) if (c == 'exact') c];
    return first;
  }

  /// Next-scan modes offered for [type].
  List<String> nextFor(String type) {
    final m = modesByType[type];
    if (m != null) return m.next;
    if (_isPattern(type)) {
      return [for (final c in next) if (c == 'exact' || c == 'changed' || c == 'unchanged') c];
    }
    return next;
  }

  bool ignoreCaseFor(String type) => ignoreCaseTypes.contains(type);

  factory Capabilities.fromJson(Json j) => Capabilities(
        types: asStrings(j['types']),
        first: asStrings(j['first']),
        next: asStrings(j['next']),
        floatModes: asStrings(j['float_modes']),
        wildcards: asBool(j['wildcards']),
        freeze: asBool(j['freeze']),
        pauseDuringScan: asBool(j['pause_during_scan']),
        limits: Limits.fromJson(j['limits']),
        allowAnyProcess: asBool(j['allow_any_process']),
        modesByType: j['modes_by_type'] is Map
            ? {
                for (final e in (j['modes_by_type'] as Map).entries)
                  if (e.value is Map)
                    e.key.toString(): TypeModes(
                      first: asStrings((e.value as Map)['first']),
                      next: asStrings((e.value as Map)['next']),
                    )
              }
            : const {},
        ignoreCaseTypes: asStrings(j['ignore_case_types']),
        detach: asBool(j['detach']),
        tables: asBool(j['tables']),
        patches: asBool(j['patches']),
        pointers: asBool(j['pointers']),
        pointerScan: asBool(j['pointer_scan']),
        freezePointers: asBool(j['freeze_pointers']),
        makeCheats: asBool(j['make_cheats']),
        valueNames: asBool(j['value_names']),
      );
}

/// "0x1f" or "-0x1f"; null when malformed.
BigInt? parseHex(String? s) {
  final m = RegExp(r'^(-?)0[xX]([0-9a-fA-F]{1,16})$').firstMatch(s ?? '');
  if (m == null) return null;
  final v = BigInt.parse(m[2]!, radix: 16);
  return m[1]!.isEmpty ? v : -v;
}

/// Same number whatever its spelling ("0x0A" and "0xa").
bool sameHex(String? a, String? b) {
  final x = parseHex(a);
  return x != null && x == parseHex(b);
}

/// "Balatro.exe+0x1A2F30" for a module-relative location, or null.
String? moduleLocation(String? module, String? offset) {
  if (module == null || module.isEmpty || offset == null) return null;
  final m = RegExp(r'^(-?)0[xX]([0-9a-fA-F]+)$').firstMatch(offset);
  if (m == null) return null;
  // "$process" is the main module of the game.
  final name = module == r'$process' ? 'exe' : module;
  return '$name${m[1]!.isEmpty ? '+' : '-'}0x${m[2]!.toUpperCase()}';
}

class Candidate {
  const Candidate({
    required this.pid,
    required this.comm,
    required this.cmdline,
    required this.score,
    required this.reasons,
    this.attachable = true,
  });
  final int pid;
  final String comm;
  final String cmdline;
  final int score;
  final Map<String, int> reasons;

  /// Accepted by the attach guard. Missing field (older daemon) counts as
  /// attachable: the daemon enforces the guard anyway.
  final bool attachable;

  factory Candidate.fromJson(Json j) => Candidate(
        pid: asInt(j['pid']),
        comm: asString(j['comm']) ?? '',
        cmdline: asString(j['cmdline']) ?? '',
        score: asInt(j['score']),
        reasons: j['reasons'] is Map
            ? {
                for (final e in (j['reasons'] as Map).entries)
                  e.key.toString(): asInt(e.value)
              }
            : const {},
        attachable: j['attachable'] != false,
      );
}

/// Highest-scoring attachable process (the server sorts, but do not rely on
/// it). Refused processes are never picked.
Candidate? bestCandidate(Iterable<Candidate> list) {
  Candidate? best;
  for (final p in list) {
    if (p.attachable && (best == null || p.score > best.score)) best = p;
  }
  return best;
}

class GameInfo {
  const GameInfo({
    required this.appId,
    required this.name,
    required this.source,
    required this.processes,
    this.onlineOnly = false,
  });

  /// AppID as a string (may exceed 2^53 for non-Steam shortcuts).
  final String appId;
  final String name;
  final String source;
  final List<Candidate> processes;

  /// Only played online against other players: the daemon refuses to attach.
  final bool onlineOnly;

  /// Accepts either the bare Game object or `{"game": Game|null}`.
  static GameInfo? fromResponse(Object? j) {
    if (j is! Map) return null;
    if (j.containsKey('game')) return fromResponse(j['game']);
    if (!j.containsKey('app_id') && !j.containsKey('name')) return null;
    return GameInfo.fromJson(j.cast<String, dynamic>());
  }

  factory GameInfo.fromJson(Json j) => GameInfo(
        appId: asString(j['app_id']) ?? '',
        name: asString(j['name']) ?? '',
        source: asString(j['source']) ?? '',
        processes: j['processes'] is List
            ? [
                for (final p in j['processes'] as List)
                  if (p is Map) Candidate.fromJson(p.cast<String, dynamic>())
              ]
            : const [],
        onlineOnly: asBool(j['online_only']),
      );
}

class SessionState {
  const SessionState({
    this.pid,
    this.comm,
    this.round = 0,
    this.count = 0,
    this.canUndo = false,
    this.scanRunning = false,
    this.type,
    this.pauseDuringScan = false,
    this.guards = const [],
    this.writesBlocked = false,
    this.allowAnyProcess = false,
    this.processToken,
  });
  final int? pid;
  final String? comm;
  final int round;
  final int count;
  final bool canUndo;
  final bool scanRunning;
  final String? type;
  final bool pauseDuringScan;

  /// Anti-cheat reasons from `session.write_guard.anticheat`, e.g. "anticheat:EasyAntiCheat".
  final List<String> guards;

  /// Writes refused by the daemon (anti-cheat without
  /// --allow-anticheat-writes).
  final bool writesBlocked;

  /// The daemon runs with --allow-any-process.
  final bool allowAnyProcess;

  /// Opaque identity of the attached process: another value after every game
  /// restart. Null when not attached.
  final String? processToken;

  bool get attached => pid != null && pid! > 0;

  factory SessionState.fromJson(Json j) => SessionState(
    pid: j['pid'] == null ? null : asInt(j['pid']),
    comm: asString(j['comm']),
    round: asInt(j['round']),
    count: asInt(j['count']),
    canUndo: asBool(j['can_undo']),
    scanRunning: asBool(j['scan_running']),
    type: asString(j['type']),
    pauseDuringScan: asBool(j['pause_during_scan']),
    guards: j['write_guard'] is Map ? asStrings((j['write_guard'] as Map)['anticheat']) : const [],
    writesBlocked: j['write_guard'] is Map && (j['write_guard'] as Map)['writes_blocked'] == true,
    allowAnyProcess: asBool(j['allow_any_process']),
    processToken: asString(j['process_token']),
  );

  SessionState copyWith({
    int? round,
    int? count,
    bool? canUndo,
    bool? scanRunning,
    bool clearPid = false,
  }) =>
      SessionState(
        pid: clearPid ? null : pid,
        comm: clearPid ? null : comm,
        round: round ?? this.round,
        count: count ?? this.count,
        canUndo: canUndo ?? this.canUndo,
        scanRunning: scanRunning ?? this.scanRunning,
        type: clearPid ? null : type,
        pauseDuringScan: pauseDuringScan,
        guards: guards,
        writesBlocked: writesBlocked,
        allowAnyProcess: allowAnyProcess,
        processToken: clearPid ? null : processToken,
      );
}

class ResultItem {
  const ResultItem({
    required this.addr,
    this.value,
    this.prev,
    this.module,
    this.offset,
    this.type,
  });
  final String addr;
  final String? value;
  final String? prev;

  /// Real type of this result, e.g. "int32", "uint16", "float64": never "all".
  /// Null with a daemon older than this field.
  final String? type;

  /// Module containing the address and offset in it ("0x…").
  final String? module;
  final String? offset;

  String? get location => moduleLocation(module, offset);

  factory ResultItem.fromJson(Json j) => ResultItem(
        addr: asString(j['addr']) ?? '',
        value: asString(j['value']),
        prev: asString(j['prev']),
        module: asString(j['module']),
        offset: asString(j['offset']),
        type: asString(j['type']),
      );
}

class ResultsPage {
  const ResultsPage({
    required this.total,
    required this.type,
    required this.items,
  });
  final int total;
  final String? type;
  final List<ResultItem> items;

  factory ResultsPage.fromJson(Json j) => ResultsPage(
        total: asInt(j['total']),
        type: asString(j['type']),
        items: j['items'] is List
            ? [
                for (final i in j['items'] as List)
                  if (i is Map) ResultItem.fromJson(i.cast<String, dynamic>())
              ]
            : const [],
      );
}

class ReadItem {
  const ReadItem({
    required this.addr,
    required this.type,
    this.value,
    this.error,
    this.module,
    this.offset,
  });
  final String addr;
  final String type;
  final String? value;
  final String? error;
  final String? module;
  final String? offset;

  factory ReadItem.fromJson(Json j) => ReadItem(
        addr: asString(j['addr']) ?? '',
        type: asString(j['type']) ?? '',
        value: asString(j['value']),
        error: j['error'] == null
            ? null
            : (j['error'] is Map
                ? asString((j['error'] as Map)['code']) ?? 'error'
                : asString(j['error'])),
        module: asString(j['module']),
        offset: asString(j['offset']),
      );
}

/// A module of the attached process (`GET /modules`).
class ModuleInfo {
  const ModuleInfo({required this.name, required this.base, required this.size});
  final String name;
  final BigInt base;
  final BigInt size;

  static ModuleInfo? fromJson(Object? j) {
    if (j is! Map) return null;
    final base = _hexBig(j['base']);
    if (base == null || j['name'] == null) return null;
    final size = j['size'];
    return ModuleInfo(
      name: j['name'].toString(),
      base: base,
      size: size is int
          ? BigInt.from(size)
          : (_hexBig(size) ?? BigInt.tryParse('${size ?? 0}') ?? BigInt.zero),
    );
  }
}

BigInt? _hexBig(Object? v) {
  if (v is int) return BigInt.from(v);
  final m = RegExp(r'^0[xX]([0-9a-fA-F]{1,16})$').firstMatch('${v ?? ''}');
  return m == null ? null : BigInt.parse(m[1]!, radix: 16);
}

/// One value to freeze: at a fixed address, or along a path the Deck follows at
/// each write.
class FreezeRequest {
  const FreezeRequest({
    required this.addr,
    required this.type,
    required this.value,
    this.size,
    this.module,
    this.offset,
    this.pointer = const [],
  });

  /// Fixed address, or base of [pointer]. With a [module], where the path
  /// leads now: shown to the user, never sent.
  final String addr;
  final String type;
  final String value;
  final int? size;
  final String? module;
  final String? offset;
  final List<String> pointer;

  Json toJson() => {
        if (module == null) 'addr': addr,
        'module': ?module,
        if (module != null) 'offset': offset,
        if (pointer.isNotEmpty) 'pointer': pointer,
        'type': type,
        'value': value,
        'size': ?size,
      };
}

/// One frozen value (`GET /freeze` items).
class FreezeItem {
  const FreezeItem({
    required this.id,
    required this.addr,
    required this.type,
    required this.value,
    this.size,
    this.lastError,
    this.failures = 0,
    this.module,
    this.offset,
    this.pointer = const [],
  });
  final String id;

  /// Empty while a path leads nowhere.
  final String addr;
  final String type;
  final String value;
  final int? size;

  /// efault | outside_region | guard | exec_region | permission_denied |
  /// unresolved.
  final String? lastError;

  /// Consecutive failures (the daemon removes the entry at 10).
  final int failures;

  /// Path followed at each write.
  final String? module;
  final String? offset;
  final List<String> pointer;

  /// This freeze follows the same path.
  bool follows(String? module, String? offset, List<String> pointer) =>
      this.module != null &&
      this.module!.toLowerCase() == module?.toLowerCase() &&
      sameHex(this.offset, offset) &&
      this.pointer.length == pointer.length &&
      pointer.indexed.every((p) => sameHex(p.$2, this.pointer[p.$1]));

  static FreezeItem? fromJson(Object? j) {
    if (j is! Map || j['id'] == null || (j['addr'] == null && j['module'] == null)) return null;
    return FreezeItem(
      id: j['id'].toString(),
      addr: asString(j['addr']) ?? '',
      type: asString(j['type']) ?? '',
      value: asString(j['value']) ?? '',
      size: j['size'] == null ? null : asInt(j['size']),
      lastError: asString(j['last_error']),
      failures: asInt(j['failures']),
      module: asString(j['module']),
      offset: asString(j['offset']),
      pointer: asStrings(j['pointer']),
    );
  }
}

/// A freeze removed by the daemon (`freeze_state.removed`).
class FreezeRemoval {
  const FreezeRemoval(this.id, this.reason);
  final String id;

  /// removed | cleared | failures | process_lost | detached | game_changed |
  /// write_guard | shutdown | internal.
  final String reason;
}

/// `GET /freeze` or a `freeze_state` event.
class FreezeState {
  const FreezeState({this.items = const [], this.removed = const []});
  final List<FreezeItem> items;
  final List<FreezeRemoval> removed;

  factory FreezeState.fromJson(Json j) => FreezeState(
        items: asList(j['items'], FreezeItem.fromJson),
        removed: j['removed'] is List
            ? [
                for (final r in j['removed'] as List)
                  if (r is Map) FreezeRemoval(asString(r['id']) ?? '', asString(r['reason']) ?? '')
              ]
            : const [],
      );
}

class WriteFailure {
  const WriteFailure(this.addr, this.reason);
  final String addr;
  final String reason;
}

class WriteOutcome {
  const WriteOutcome({required this.requested, required this.written, required this.failed});
  final int requested;
  final int written;
  final List<WriteFailure> failed;

  bool get complete => failed.isEmpty && written == requested;

  factory WriteOutcome.fromJson(Json j) => WriteOutcome(
        requested: asInt(j['requested']),
        written: asInt(j['written']),
        failed: j['failed'] is List
            ? [
                for (final f in j['failed'] as List)
                  if (f is Map)
                    WriteFailure(asString(f['addr']) ?? '', asString(f['reason']) ?? '')
              ]
            : const [],
      );
}
