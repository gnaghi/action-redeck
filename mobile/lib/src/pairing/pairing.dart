// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:io';

/// Why a pairing URL was rejected. Mapped to localized messages by the UI.
enum PairingError {
  notRedeckUrl,
  unsupportedVersion,
  badHost,
  badPort,
  badToken,
  badFingerprint,
  missingFingerprint,
  inconsistentScheme,
}

class PairingException implements Exception {
  PairingException(this.error);
  final PairingError error;
  @override
  String toString() => 'PairingException(${error.name})';
}

/// Connection parameters of the paired Deck.
class PairingInfo {
  const PairingInfo({
    required this.host,
    required this.port,
    required this.token,
    required this.fingerprint,
    required this.secure,
  });

  /// IP literal of the daemon (the certificate SAN is the listen IP).
  final String host;
  final int port;

  /// Bearer token. Never log it (see Log.addSecret).
  final String token;

  /// SHA-256 of the certificate DER, 64 lowercase hex chars; null in
  /// `s=http` mode.
  final String? fingerprint;

  /// false only when the QR explicitly says `s=http` (daemon started with
  /// --insecure-http): the UI then shows a permanent red banner.
  final bool secure;

  Uri baseUri() => Uri(scheme: secure ? 'https' : 'http', host: host, port: port);

  Uri eventsUri() => Uri(
        scheme: secure ? 'wss' : 'ws',
        host: host,
        port: port,
        path: '/api/v1/events',
      );

  @override
  String toString() =>
      'PairingInfo(host: $host, port: $port, secure: $secure, token: ***)';
}

final _token = RegExp(r'^[A-Za-z0-9_-]{43}$');
final _fp = RegExp(r'^[0-9a-f]{64}$');
final _port = RegExp(r'^[0-9]{1,5}$');

/// Parses and validates `redeck://pair?v=1&h=…&p=…&t=…&fp=…[&s=http]`.
/// Unknown extra parameters are ignored (forward compatibility).
PairingInfo parsePairingUrl(String input) {
  final raw = input.trim();
  final Uri uri;
  try {
    uri = Uri.parse(raw);
  } on FormatException {
    throw PairingException(PairingError.notRedeckUrl);
  }
  if (uri.scheme.toLowerCase() != 'redeck' || uri.host.toLowerCase() != 'pair') {
    throw PairingException(PairingError.notRedeckUrl);
  }
  final q = uri.queryParameters;
  if (q['v'] != '1') throw PairingException(PairingError.unsupportedVersion);

  var host = q['h'] ?? '';
  if (host.startsWith('[') && host.endsWith(']')) {
    host = host.substring(1, host.length - 1);
  }
  final addr = InternetAddress.tryParse(host);
  if (addr == null || host.contains('%')) {
    throw PairingException(PairingError.badHost);
  }

  final p = q['p'] ?? '';
  final port = _port.hasMatch(p) ? int.parse(p) : 0;
  if (port < 1 || port > 65535) throw PairingException(PairingError.badPort);

  final token = q['t'] ?? '';
  if (!_token.hasMatch(token)) throw PairingException(PairingError.badToken);

  final s = q['s'];
  final fpRaw = q['fp'];
  if (s == 'http') {
    if (fpRaw != null) throw PairingException(PairingError.inconsistentScheme);
    return PairingInfo(
        host: addr.address, port: port, token: token, fingerprint: null, secure: false);
  }
  if (s != null && s != 'https') {
    throw PairingException(PairingError.inconsistentScheme);
  }
  if (fpRaw == null || fpRaw.isEmpty) {
    throw PairingException(PairingError.missingFingerprint);
  }
  final fp = fpRaw.toLowerCase();
  if (!_fp.hasMatch(fp)) throw PairingException(PairingError.badFingerprint);
  return PairingInfo(
      host: addr.address, port: port, token: token, fingerprint: fp, secure: true);
}
