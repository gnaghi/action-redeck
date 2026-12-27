// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/foundation.dart';

/// The only logging entry point of the app. Every message goes through
/// [redact] so the pairing token can never reach the console or logcat.
class Log {
  Log._();

  static final Set<String> _secrets = {};

  /// Sink used by [d]; tests may replace it to inspect output.
  static void Function(String) sink = (m) => debugPrint(m);

  /// Registers a secret value (e.g. the bearer token) to mask everywhere.
  static void addSecret(String s) {
    if (s.length >= 4) _secrets.add(s);
  }

  static void clearSecrets() => _secrets.clear();

  static final _bearer = RegExp(r'Bearer\s+\S+', caseSensitive: false);
  static final _tokenParam = RegExp(r'([?&]t=)[^&\s]+');

  static String redact(String msg) {
    var out = msg;
    for (final s in _secrets) {
      out = out.replaceAll(s, '***');
    }
    out = out.replaceAll(_bearer, 'Bearer ***');
    out = out.replaceAllMapped(_tokenParam, (m) => '${m[1]}***');
    return out;
  }

  /// Debug log. Silent in release builds.
  static void d(String msg) {
    if (kReleaseMode) return;
    sink('[redeck] ${redact(msg)}');
  }
}
