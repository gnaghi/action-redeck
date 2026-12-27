// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// JSON models of the search for permanent addresses. Tolerant like models.dart.

import 'json.dart';
import 'models.dart';


/// A path from a module of the game to a value: it holds after a restart.
class KeepPath {
  const KeepPath({required this.module, required this.offset, this.pointer = const [], this.addr});
  final String module;
  final String offset;

  /// Evaluation order, like the `pointer` of a watch entry.
  final List<String> pointer;

  /// Where it leads in the attached process.
  final String? addr;

  static KeepPath? fromJson(Object? j) {
    if (j is! Map) return null;
    final module = '${j['module'] ?? ''}', offset = '${j['offset'] ?? ''}';
    if (module.isEmpty || parseHex(offset) == null) return null;
    final pointer = asStrings(j['pointer']);
    if (pointer.any((o) => parseHex(o) == null)) return null;
    return KeepPath(module: module, offset: offset, pointer: pointer, addr: j['addr']?.toString());
  }
}

class KeepTarget {
  const KeepTarget({
    required this.id,
    required this.label,
    this.type = '',
    this.count = 0,
    this.rounds = 1,
    this.best = const [],
  });

  /// Id of the watch entry.
  final String id;

  /// Name of the entry when the search was made.
  final String label;
  final String type;

  /// Paths left; 0: none leads to this value every time.
  final int count;

  /// Different processes its own paths were checked in; 1: never confirmed.
  final int rounds;
  final List<KeepPath> best;

  /// [rounds]: of the whole search, for a Deck that does not tell it per value.
  static KeepTarget? fromJson(Object? j, {int rounds = 1}) {
    if (j is! Map || j['id'] == null) return null;
    return KeepTarget(
      id: j['id'].toString(),
      label: '${j['label'] ?? ''}',
      type: '${j['type'] ?? ''}',
      count: asInt(j['count']),
      rounds: j['rounds'] == null ? rounds : asInt(j['rounds']),
      best: asList(j['best'], KeepPath.fromJson),
    );
  }
}

/// One stored search (`GET /pointers/{key}` items).
class KeepSearch {
  const KeepSearch({
    required this.id,
    this.rounds = 1,
    this.sameProcess = true,
    this.targets = const [],
  });
  final String id;

  /// Different processes the paths were checked in; 1: never confirmed.
  final int rounds;

  /// The attached process is the one of the last check: the game has not
  /// been restarted since.
  final bool sameProcess;
  final List<KeepTarget> targets;

  KeepTarget? target(String id) {
    for (final t in targets) {
      if (t.id == id) return t;
    }
    return null;
  }

  static KeepSearch? fromJson(Object? j) {
    if (j is! Map || j['id'] == null) return null;
    final rounds = asInt(j['rounds']);
    return KeepSearch(
      id: j['id'].toString(),
      rounds: rounds,
      sameProcess: j['same_process'] == true,
      targets: j['targets'] is List
          ? [for (final t in j['targets'] as List) ?KeepTarget.fromJson(t, rounds: rounds)]
          : const [],
    );
  }
}
