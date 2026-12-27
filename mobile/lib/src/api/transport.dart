// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:io';

import '../pairing/pairing.dart';
import '../util/sha256.dart';

/// SHA-256 of the certificate DER, lowercase hex (same format as the `fp`
/// pairing parameter).
String certFingerprint(X509Certificate cert) => toHex(sha256(cert.der));

/// True if [cert] matches the pinned fingerprint [pinnedHex].
bool fingerprintMatches(X509Certificate cert, String pinnedHex) =>
    constantTimeEquals(certFingerprint(cert), pinnedHex.toLowerCase());

/// Builds the HttpClient used for every request and for the WebSocket.
///
/// HTTPS: the SecurityContext trusts NO root CA, so every server certificate
/// fails normal verification and reaches [HttpClient.badCertificateCallback];
/// the callback accepts it only if the host/port are the paired ones and
/// SHA-256(DER) equals the pinned fingerprint. A certificate that happens to
/// chain to a public CA is therefore never accepted without the pin check.
///
/// HTTP (`s=http` only): plain client, certificates never accepted.
/// Proxies are disabled so the bearer token is never sent to a system proxy.
HttpClient createPinnedClient(PairingInfo p, {void Function(String fp)? onMismatch}) {
  final HttpClient client;
  if (p.secure) {
    client = HttpClient(context: SecurityContext(withTrustedRoots: false));
    final pinned = p.fingerprint!;
    client.badCertificateCallback = (cert, host, port) {
      final ok = host == p.host && port == p.port && fingerprintMatches(cert, pinned);
      if (!ok) onMismatch?.call(certFingerprint(cert));
      return ok;
    };
  } else {
    client = HttpClient();
    client.badCertificateCallback = (_, _, _) => false;
  }
  client.findProxy = (_) => 'DIRECT';
  client.connectionTimeout = const Duration(seconds: 5);
  client.idleTimeout = const Duration(seconds: 15);
  client.userAgent = 'redeck-mobile';
  return client;
}
