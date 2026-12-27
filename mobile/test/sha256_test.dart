// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:convert';
import 'dart:io';

import 'package:redeck_mobile/src/util/sha256.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_deck_server.dart';

String h(String s) => toHex(sha256(utf8.encode(s)));

void main() {
  test('FIPS 180-4 vectors', () {
    expect(h(''), 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855');
    expect(h('abc'), 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
    expect(h('abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq'),
        '248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1');
    expect(toHex(sha256(List.filled(1000000, 0x61))),
        'cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0');
  });

  test('padding boundaries (55, 56, 63, 64 bytes) are consistent', () {
    for (final n in [55, 56, 63, 64, 119, 120]) {
      expect(sha256(List.filled(n, 1)).length, 32);
    }
    expect(h('a' * 64), 'ffe054fe7ae0cb6dc65c3af9b61d5209f439851db43d0ba5997337df154668eb');
  });

  test('fixture certificate fingerprint matches openssl', () {
    final der = pemToDer(File('test/fixtures/server_cert.pem').readAsStringSync());
    // openssl x509 -in server_cert.pem -outform der | sha256sum
    expect(toHex(sha256(der)), 'f494ccff8b00cf12346bac5d7aee5a6aa75e8eff54c0e7d4aa5b5e962eb7ee26');
  });

  test('constantTimeEquals', () {
    expect(constantTimeEquals('abc', 'abc'), isTrue);
    expect(constantTimeEquals('abc', 'abd'), isFalse);
    expect(constantTimeEquals('abc', 'ab'), isFalse);
  });
}
