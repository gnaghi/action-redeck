// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:math';

import 'package:redeck_mobile/src/util/backoff.dart';
import 'package:redeck_mobile/src/util/log.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('exponential 1..30 s without jitter', () {
    final b = Backoff(jitter: 0);
    final s = [for (var i = 0; i < 8; i++) b.next().inSeconds];
    expect(s, [1, 2, 4, 8, 16, 30, 30, 30]);
    b.reset();
    expect(b.next(), const Duration(seconds: 1));
  });

  test('jitter stays within [1 s, 30 s]', () {
    final b = Backoff(random: Random(1));
    for (var i = 0; i < 200; i++) {
      final d = b.next();
      expect(d.inMilliseconds, inInclusiveRange(1000, 30000));
    }
  });

  test('many attempts do not overflow', () {
    final b = Backoff(jitter: 0);
    for (var i = 0; i < 1000; i++) {
      b.next();
    }
    expect(b.next(), const Duration(seconds: 30));
  });

  test('log redacts registered secrets, bearer headers and t= params', () {
    final out = <String>[];
    Log.sink = out.add;
    const secret = 'S3cr3tTokenValueForTestsOnly_xxxxxxxxxxxxxx';
    Log.addSecret(secret);
    Log.d('token $secret');
    Log.d('Authorization: Bearer abc.def');
    Log.d('redeck://pair?v=1&t=zzz&fp=1');
    expect(out.join('\n'), isNot(contains(secret)));
    expect(out.join('\n'), isNot(contains('abc.def')));
    expect(out.join('\n'), isNot(contains('t=zzz')));
    Log.clearSecrets();
  });
}
