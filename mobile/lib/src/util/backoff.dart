// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:math';

/// Exponential reconnect delay: 1 s, 2 s, 4 s, ... capped at 30 s. Optional
/// jitter spreads reconnects but never leaves the [min, max] window.
class Backoff {
  Backoff({
    this.min = const Duration(seconds: 1),
    this.max = const Duration(seconds: 30),
    this.jitter = 0.2,
    Random? random,
  }) : _random = random ?? Random();

  final Duration min;
  final Duration max;

  /// Fraction (0..1) of the delay randomly added or removed.
  final double jitter;
  final Random _random;
  int _attempt = 0;

  /// Delay before the next attempt; advances the attempt counter.
  Duration next() {
    final base = min.inMilliseconds * pow(2, _attempt.clamp(0, 30));
    _attempt++;
    var ms = base.toDouble();
    if (ms > max.inMilliseconds) ms = max.inMilliseconds.toDouble();
    if (jitter > 0) {
      ms += ms * jitter * (_random.nextDouble() * 2 - 1);
    }
    ms = ms.clamp(min.inMilliseconds.toDouble(), max.inMilliseconds.toDouble());
    return Duration(milliseconds: ms.round());
  }

  void reset() => _attempt = 0;
}
