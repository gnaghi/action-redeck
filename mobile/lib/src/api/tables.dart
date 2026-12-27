// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// JSON models of the Cheat Engine tables. Tolerant like models.dart: unknown
// fields are ignored, an unknown kind is "unsupported" and an unknown patch
// state is "unavailable".

import 'json.dart';

/// One table of the game (`GET /tables/{key}` items).
class TableSummary {
  const TableSummary({
    required this.id,
    required this.name,
    this.values = 0,
    this.patches = 0,
    this.unsupported = 0,
    this.made = false,
  });
  final String id;
  final String name;
  final int values;
  final int patches;
  final int unsupported;

  /// The cheats made with the app: they can be removed one by one.
  final bool made;

  static TableSummary? fromJson(Object? j) {
    if (j is! Map || j['id'] == null) return null;
    final c = j['counts'] is Map ? j['counts'] as Map : const {};
    return TableSummary(
      id: j['id'].toString(),
      name: asString(j['name']) ?? '',
      values: asInt(c['values']),
      patches: asInt(c['patches']),
      unsupported: asInt(c['unsupported']),
      made: j['made'] == true,
    );
  }
}

enum CtKind { group, value, patch, unsupported }

/// State of a patch in the memory of the game.
enum PatchState {
  inactive,
  active,
  mismatch,
  unavailable;

  static PatchState fromWire(Object? s) => switch (s) {
        'inactive' => inactive,
        'active' => active,
        'mismatch' => mismatch,
        _ => unavailable,
      };
}

class CtAddress {
  const CtAddress({this.module, this.symbol, this.offset = '0x0', this.pointer = const []});
  final String? module;
  final String? symbol;

  /// "0x…" or "-0x…".
  final String offset;

  /// Evaluation order (first dereference first).
  final List<String> pointer;

  static CtAddress? fromJson(Object? j) {
    if (j is! Map) return null;
    String? name(Object? v) => v == null || v.toString().isEmpty ? null : v.toString();
    return CtAddress(
      module: name(j['module']),
      symbol: name(j['symbol']),
      offset: asString(j['offset']) ?? '0x0',
      pointer: asStrings(j['pointer']),
    );
  }
}

/// One entry of the tree of a table.
class CtEntry {
  const CtEntry({
    required this.id,
    required this.label,
    required this.kind,
    this.children = const [],
    this.type,
    this.size,
    this.choices = const {},
    this.address,
    this.resolved,
    this.state = PatchState.unavailable,
    this.reason,
    this.detail,
    this.addsCode = false,
  });
  final String id;
  final String label;
  final CtKind kind;
  final List<CtEntry> children;
  final String? type;
  final int? size;

  /// Drop-down list of the table: value → label.
  final Map<String, String> choices;
  final CtAddress? address;

  /// Current address in the attached process, when the Deck knows it.
  final String? resolved;
  final PatchState state;

  /// Why it is unsupported, or why the patch is in this [state].
  final String? reason;
  final String? detail;

  /// An on/off cheat with code of its own: while it is on, its variables have
  /// an address, and the game may take a moment to fill them.
  final bool addsCode;

  /// The address hangs on a symbol nobody has located: only a search by
  /// value (`/locate`) can find it.
  bool get needsLocate => kind == CtKind.value && address?.symbol != null && resolved == null;

  /// Usable in `/locate`: exactly one dereference right under the symbol
  /// (anything else does not fit in one memory block).
  bool get locatable =>
      needsLocate &&
      type != null &&
      address!.pointer.length == 1 &&
      RegExp(r'^-?0[xX]0+$').hasMatch(address!.offset);

  /// Label of [value]: its choice in the drop-down list, or the value.
  String display(String value) {
    final c = choices[value];
    if (c != null) return c;
    final n = num.tryParse(value);
    if (n != null) {
      for (final e in choices.entries) {
        if (num.tryParse(e.key) == n) return e.value;
      }
    }
    return value;
  }

  CtEntry withState(String id, PatchState s) => id != this.id && children.isEmpty
      ? this
      : CtEntry(
          id: this.id,
          label: label,
          kind: kind,
          children: [for (final c in children) c.withState(id, s)],
          type: type,
          size: size,
          choices: choices,
          address: address,
          resolved: resolved,
          state: id == this.id ? s : state,
          // The reason explained the previous state.
          reason: id == this.id ? null : reason,
          detail: detail,
          addsCode: addsCode,
        );

  static CtEntry? fromJson(Object? j) {
    if (j is! Map || j['id'] == null) return null;
    final resolved = asString(j['resolved']);
    return CtEntry(
      id: j['id'].toString(),
      label: asString(j['label']) ?? '',
      kind: switch (j['kind']) {
        'group' => CtKind.group,
        'value' => CtKind.value,
        'patch' => CtKind.patch,
        _ => CtKind.unsupported,
      },
      children: asList(j['children'], CtEntry.fromJson),
      type: asString(j['type']),
      size: j['size'] is num && asInt(j['size']) > 0 ? asInt(j['size']) : null,
      choices: {
        if (j['choices'] is List)
          for (final c in j['choices'] as List)
            if (c is Map) '${c['value'] ?? ''}': '${c['label'] ?? ''}'
      },
      address: CtAddress.fromJson(j['address']),
      resolved: resolved == null || resolved.isEmpty ? null : resolved,
      state: PatchState.fromWire(j['state']),
      reason: asString(j['reason']),
      detail: asString(j['detail']),
      addsCode: j['adds_code'] == true,
    );
  }
}

/// Table-level element that is kept but not used (`unsupported`).
class CtIssue {
  const CtIssue(this.reason, [this.detail]);
  final String reason;
  final String? detail;
}

/// `GET /tables/{key}/{id}`.
class CtTable {
  const CtTable({
    required this.id,
    required this.name,
    this.entries = const [],
    this.unsupported = const [],
    this.truncated = false,
  });
  final String id;
  final String name;
  final List<CtEntry> entries;
  final List<CtIssue> unsupported;

  /// The Deck did not send every entry (very large table).
  final bool truncated;

  /// Every entry, parents before children.
  Iterable<CtEntry> get all sync* {
    Iterable<CtEntry> walk(List<CtEntry> l) sync* {
      for (final e in l) {
        yield e;
        yield* walk(e.children);
      }
    }

    yield* walk(entries);
  }

  CtEntry? find(String id) {
    for (final e in all) {
      if (e.id == id) return e;
    }
    return null;
  }

  /// Entries to search by value, grouped by symbol, in table order.
  Map<String, List<CtEntry>> get locateGroups {
    // Symbols ignore case; the first spelling names the group.
    final names = <String, String>{};
    final out = <String, List<CtEntry>>{};
    for (final e in all) {
      if (!e.locatable) continue;
      final s = e.address!.symbol!;
      (out[names.putIfAbsent(s.toLowerCase(), () => s)] ??= []).add(e);
    }
    return out;
  }

  CtTable withPatchState(String entry, PatchState s) => CtTable(
        id: id,
        name: name,
        entries: [for (final e in entries) e.withState(entry, s)],
        unsupported: unsupported,
        truncated: truncated,
      );

  factory CtTable.fromJson(Json j) => CtTable(
        id: asString(j['id']) ?? '',
        name: asString(j['name']) ?? '',
        entries: asList(j['entries'], CtEntry.fromJson),
        unsupported: [
          if (j['unsupported'] is List)
            for (final i in j['unsupported'] as List)
              if (i is Map) CtIssue(asString(i['reason']) ?? '', asString(i['detail']))
        ],
        truncated: j['truncated'] == true,
      );
}

/// One value of a candidate place found by `/locate`.
class LocatedItem {
  const LocatedItem({required this.entry, required this.addr, this.value});
  final String entry;
  final String addr;
  final String? value;
}

class LocateMatch {
  const LocateMatch(this.items, {this.score = 0});
  final List<LocatedItem> items;

  /// Share of plausible values, 0 to 1.
  final double score;
}

/// `POST /tables/{key}/{id}/locate` (at most 10 matches, best first).
class LocateResult {
  const LocateResult({this.matches = const [], this.truncated = false});
  final List<LocateMatch> matches;
  final bool truncated;

  /// The match to propose without asking anything more: the only one, or the
  /// only sensible one. Games keep copies of a value (for the screen, for a
  /// save) whose neighbours are garbage: seen on a real game, 1.0 against
  /// 0.45. Too few values make the score meaningless.
  LocateMatch? get obvious {
    if (matches.isEmpty) return null;
    final best = matches.first;
    if (matches.length == 1) return truncated ? null : best;
    return best.items.length >= 4 && best.score >= 0.99 && matches[1].score <= 0.6 ? best : null;
  }

  factory LocateResult.fromJson(Json j) => LocateResult(
        matches: [
          if (j['matches'] is List)
            for (final m in j['matches'] as List)
              if (m is Map)
                LocateMatch([
                  if (m['items'] is List)
                    for (final i in m['items'] as List)
                      if (i is Map && i['entry'] != null && i['addr'] != null)
                        LocatedItem(
                          entry: '${i['entry']}',
                          addr: '${i['addr']}',
                          value: asString(i['value']),
                        ),
                ], score: m['score'] is num ? (m['score'] as num).toDouble() : 0)
        ],
        truncated: j['truncated'] == true,
      );
}
