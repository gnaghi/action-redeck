// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:redeck_mobile/src/pairing/pairing.dart';
import 'package:flutter_test/flutter_test.dart';

// Dummy values for tests only (not real secrets).
const tok = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA';
const fp = '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef';

Matcher throwsPairing(PairingError e) =>
    throwsA(isA<PairingException>().having((x) => x.error, 'error', e));

void main() {
  test('valid HTTPS URL', () {
    final p = parsePairingUrl('redeck://pair?v=1&h=192.0.2.17&p=7342&t=$tok&fp=$fp');
    expect(p.host, '192.0.2.17');
    expect(p.port, 7342);
    expect(p.token, tok);
    expect(p.fingerprint, fp);
    expect(p.secure, isTrue);
    expect(p.baseUri().toString(), 'https://192.0.2.17:7342');
    expect(p.eventsUri().toString(), 'wss://192.0.2.17:7342/api/v1/events');
  });

  test('surrounding whitespace, uppercase fp, extra params, s=https', () {
    final p = parsePairingUrl(
        '  redeck://pair?v=1&h=10.0.0.2&p=1&t=$tok&fp=${fp.toUpperCase()}&s=https&future=x \n');
    expect(p.fingerprint, fp);
    expect(p.port, 1);
  });

  test('insecure http mode', () {
    final p = parsePairingUrl('redeck://pair?v=1&h=192.0.2.17&p=7342&t=$tok&s=http');
    expect(p.secure, isFalse);
    expect(p.fingerprint, isNull);
    expect(p.baseUri().scheme, 'http');
    expect(p.eventsUri().scheme, 'ws');
  });

  test('IPv6 host', () {
    final p = parsePairingUrl('redeck://pair?v=1&h=fd00::17&p=7342&t=$tok&fp=$fp');
    expect(p.baseUri().toString(), 'https://[fd00::17]:7342');
  });

  test('toString never contains the token', () {
    final p = parsePairingUrl('redeck://pair?v=1&h=10.0.0.2&p=7342&t=$tok&fp=$fp');
    expect(p.toString(), isNot(contains(tok)));
  });

  group('rejections', () {
    final cases = <String, PairingError>{
      'https://pair?v=1': PairingError.notRedeckUrl,
      'redeck://other?v=1&h=10.0.0.2&p=7342&t=$tok&fp=$fp': PairingError.notRedeckUrl,
      'not a url at all': PairingError.notRedeckUrl,
      'redeck://pair?v=2&h=10.0.0.2&p=7342&t=$tok&fp=$fp': PairingError.unsupportedVersion,
      'redeck://pair?h=10.0.0.2&p=7342&t=$tok&fp=$fp': PairingError.unsupportedVersion,
      'redeck://pair?v=1&h=deck.local&p=7342&t=$tok&fp=$fp': PairingError.badHost,
      'redeck://pair?v=1&h=999.1.1.1&p=7342&t=$tok&fp=$fp': PairingError.badHost,
      'redeck://pair?v=1&p=7342&t=$tok&fp=$fp': PairingError.badHost,
      'redeck://pair?v=1&h=10.0.0.2&p=0&t=$tok&fp=$fp': PairingError.badPort,
      'redeck://pair?v=1&h=10.0.0.2&p=65536&t=$tok&fp=$fp': PairingError.badPort,
      'redeck://pair?v=1&h=10.0.0.2&p=-1&t=$tok&fp=$fp': PairingError.badPort,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=short&fp=$fp': PairingError.badToken,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=${tok}A&fp=$fp': PairingError.badToken,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&fp=$fp': PairingError.badToken,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=$tok': PairingError.missingFingerprint,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=$tok&fp=abcd': PairingError.badFingerprint,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=$tok&fp=${'z' * 64}': PairingError.badFingerprint,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=$tok&fp=$fp&s=http': PairingError.inconsistentScheme,
      'redeck://pair?v=1&h=10.0.0.2&p=7342&t=$tok&fp=$fp&s=ftp': PairingError.inconsistentScheme,
    };
    cases.forEach((url, err) {
      test('$err: ${url.replaceAll(tok, 'TOKEN')}', () {
        expect(() => parsePairingUrl(url), throwsPairing(err));
      });
    });
  });
}
