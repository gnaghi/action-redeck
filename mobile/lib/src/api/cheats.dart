// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// JSON models of the making of a cheat. Tolerant like models.dart.


import 'json.dart';

/// What a made cheat does.
enum CheatEffect {
  block('block'),
  noDecrease('no_decrease'),
  noIncrease('no_increase'),
  multiply('multiply'),
  set('set');

  const CheatEffect(this.wire);
  final String wire;

  bool get needsNumber => this == multiply || this == set;
}

/// Something of the game that writes the watched value.
class CheatWriter {
  const CheatWriter({
    required this.id,
    this.hits = 0,
    this.ups = 0,
    this.downs = 0,
    this.from,
    this.to,
    this.shared,
    this.effects = const [],
    this.reason,
  });
  final String id;
  final int hits;

  /// Changes of the value it made, by direction.
  final int ups;
  final int downs;

  /// Last change.
  final String? from;
  final String? to;

  /// Other values it writes too; null: not known yet.
  final int? shared;

  /// The most useful first.
  final List<CheatEffect> effects;
  final String? reason;

  static CheatWriter? fromJson(Object? j) {
    if (j is! Map || j['id'] == null) return null;
    final names = asStrings(j['effects']);
    final ups = asInt(j['ups']), downs = asInt(j['downs']);
    // Something that only adds is worth multiplying; the rest is a loss to
    // prevent. "block" suits what only goes one way.
    final order = ups > 0 && downs == 0
        ? const [CheatEffect.multiply, CheatEffect.set, CheatEffect.block, CheatEffect.noIncrease]
        : const [
            CheatEffect.noDecrease,
            CheatEffect.block,
            CheatEffect.set,
            CheatEffect.multiply,
            CheatEffect.noIncrease,
          ];
    final last = j['last'];
    return CheatWriter(
      id: '${j['id']}',
      hits: asInt(j['hits']),
      ups: ups,
      downs: downs,
      from: last is Map ? last['from']?.toString() : null,
      to: last is Map ? last['to']?.toString() : null,
      shared: j['shared'] == null ? null : asInt(j['shared']),
      effects: [for (final e in order) if (names.contains(e.wire)) e],
      reason: j['reason']?.toString(),
    );
  }
}

class CheatWatch {
  const CheatWatch({
    required this.id,
    required this.running,
    this.reason,
    this.value,
    this.writers = const [],
  });
  final String id;
  final bool running;

  /// Why it ended.
  final String? reason;
  final String? value;
  final List<CheatWriter> writers;

  static CheatWatch? fromJson(Object? j) {
    if (j is! Map || j['id'] == null) return null;
    return CheatWatch(
      id: '${j['id']}',
      running: j['running'] == true,
      reason: j['reason']?.toString(),
      value: j['value']?.toString(),
      writers: asList(j['writers'], CheatWriter.fromJson),
    );
  }
}
