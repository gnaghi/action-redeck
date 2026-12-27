// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:redeck_mobile/src/values/value_codec.dart';
import 'package:flutter_test/flutter_test.dart';

String n(ValueType t, String s, {bool w = false, int? exactSize}) =>
    normalizeValue(t, s, allowWildcards: w, exactSize: exactSize);
ValueError? v(ValueType t, String s, {bool w = false, int? exactSize}) =>
    validateValue(t, s, allowWildcards: w, exactSize: exactSize);

void main() {
  group('integers', () {
    test('int8 bounds', () {
      expect(n(ValueType.int8, '-128'), '-128');
      expect(n(ValueType.int8, '127'), '127');
      expect(v(ValueType.int8, '128'), ValueError.outOfRange);
      expect(v(ValueType.int8, '-129'), ValueError.outOfRange);
    });
    test('uint8/16/32 bounds', () {
      expect(n(ValueType.uint8, '255'), '255');
      expect(v(ValueType.uint8, '256'), ValueError.outOfRange);
      expect(v(ValueType.uint8, '-1'), ValueError.outOfRange);
      expect(n(ValueType.uint16, '65535'), '65535');
      expect(n(ValueType.uint32, '4294967295'), '4294967295');
      expect(v(ValueType.uint32, '4294967296'), ValueError.outOfRange);
      expect(n(ValueType.int32, '-2147483648'), '-2147483648');
      expect(v(ValueType.int32, '2147483648'), ValueError.outOfRange);
    });
    test('int64 bounds (beyond 2^53)', () {
      expect(n(ValueType.int64, '9223372036854775807'), '9223372036854775807');
      expect(n(ValueType.int64, '-9223372036854775808'), '-9223372036854775808');
      expect(v(ValueType.int64, '9223372036854775808'), ValueError.outOfRange);
      expect(v(ValueType.int64, '-9223372036854775809'), ValueError.outOfRange);
      expect(n(ValueType.int64, '9007199254740993'), '9007199254740993');
    });
    test('uint64 bounds as BigInt', () {
      expect(n(ValueType.uint64, '18446744073709551615'), '18446744073709551615');
      expect(v(ValueType.uint64, '18446744073709551616'), ValueError.outOfRange);
      expect(v(ValueType.uint64, '-1'), ValueError.outOfRange);
      expect(n(ValueType.uint64, '0xFFFFFFFFFFFFFFFF'), '18446744073709551615');
    });
    test('formats', () {
      expect(n(ValueType.int32, ' +42 '), '42');
      expect(n(ValueType.int32, '0x10'), '16');
      expect(n(ValueType.int32, '-0x10'), '-16');
      expect(n(ValueType.int32, '007'), '7');
      expect(v(ValueType.int32, ''), ValueError.empty);
      expect(v(ValueType.int32, '1.5'), ValueError.notANumber);
      expect(v(ValueType.int32, '1e3'), ValueError.notANumber);
      expect(v(ValueType.int32, 'abc'), ValueError.notANumber);
      expect(v(ValueType.int32, '1 000'), ValueError.notANumber);
    });
  });

  group('floats', () {
    test('accepts dot and comma', () {
      expect(n(ValueType.float32, '3.5'), '3.5');
      expect(n(ValueType.float32, '3,5'), '3.5');
      expect(n(ValueType.float64, '-1e-3'), '-1e-3');
      expect(n(ValueType.float64, '+.5'), '.5');
      expect(n(ValueType.float64, '10'), '10');
    });
    test('rejects NaN, infinity, garbage', () {
      expect(v(ValueType.float32, 'NaN'), ValueError.notANumber);
      expect(v(ValueType.float32, 'Infinity'), ValueError.notANumber);
      expect(v(ValueType.float64, '1e400'), ValueError.notFinite);
      expect(v(ValueType.float32, '1.2.3'), ValueError.notANumber);
      expect(v(ValueType.float32, '0x10'), ValueError.notANumber);
    });
    test('float32 range', () {
      expect(n(ValueType.float32, '3.4e38'), '3.4e38');
      expect(v(ValueType.float32, '3.5e38'), ValueError.outOfRange);
      expect(n(ValueType.float64, '3.5e38'), '3.5e38');
    });
  });

  group('bytes', () {
    test('spaced and compact forms', () {
      expect(n(ValueType.bytes, 'DE ad  BE ef'), 'de ad be ef');
      expect(n(ValueType.bytes, 'deadbeef'), 'de ad be ef');
      expect(n(ValueType.bytes, '0a'), '0a');
    });
    test('invalid', () {
      expect(v(ValueType.bytes, 'dea'), ValueError.badHex);
      expect(v(ValueType.bytes, 'zz'), ValueError.badHex);
      expect(v(ValueType.bytes, 'de a'), ValueError.badHex);
      expect(v(ValueType.bytes, List.filled(maxBytesLen + 1, '00').join(' ')), ValueError.tooLong);
    });
    test('wildcards only when allowed, never all wildcards', () {
      expect(v(ValueType.bytes, 'de ?? ef'), ValueError.wildcardNotAllowed);
      expect(n(ValueType.bytes, 'de ?? ef', w: true), 'de ?? ef');
      expect(v(ValueType.bytes, '?? ??', w: true), ValueError.wildcardEdge);
    });
    test('wildcard pattern edges and length', () {
      expect(v(ValueType.bytes, '?? de', w: true), ValueError.wildcardEdge);
      expect(v(ValueType.bytes, 'de ??', w: true), ValueError.wildcardEdge);
      expect(v(ValueType.bytes, '??', w: true), ValueError.wildcardEdge);
      expect(n(ValueType.bytes, 'de????ef', w: true), 'de ?? ?? ef');
      expect(n(ValueType.bytes, List.filled(256, 'aa').join(' ')).split(' ').length, 256);
      expect(v(ValueType.bytes, List.filled(257, 'aa').join(' ')), ValueError.tooLong);
      expect(encodedSize(ValueType.bytes, 'de ?? ef'), 3);
      expect(v(ValueType.bytes, 'de ad', exactSize: 3), ValueError.lengthMismatch);
      expect(n(ValueType.bytes, 'de ad be', exactSize: 3), 'de ad be');
    });
  });

  group('strings', () {
    test('verbatim, encoded sizes', () {
      expect(n(ValueType.stringUtf8, ' Joker '), ' Joker ');
      expect(encodedSize(ValueType.stringUtf8, 'é'), 2);
      expect(encodedSize(ValueType.stringUtf16le, 'é'), 2);
      expect(encodedSize(ValueType.stringUtf16le, 'Joker'), 10);
      expect(encodedSize(ValueType.stringUtf16le, '😀'), 4);
      expect(ValueType.stringUtf8.isInt, isFalse);
      expect(ValueType.stringUtf8.isVariable, isTrue);
    });
    test('limits', () {
      expect(v(ValueType.stringUtf8, ''), ValueError.empty);
      expect(v(ValueType.stringUtf8, 'a' * 256), isNull);
      expect(v(ValueType.stringUtf8, 'a' * 257), ValueError.tooLong);
      // 256 characters stay within 1024 bytes in both encodings.
      expect(v(ValueType.stringUtf8, '😀' * 256), isNull);
      expect(v(ValueType.stringUtf16le, '😀' * 256), isNull);
      expect(v(ValueType.stringUtf16le, '😀' * 257), ValueError.tooLong);
    });
    test('same encoded length for writes', () {
      expect(v(ValueType.stringUtf8, 'abc', exactSize: 3), isNull);
      expect(v(ValueType.stringUtf8, 'abcd', exactSize: 3), ValueError.lengthMismatch);
      expect(v(ValueType.stringUtf8, 'é', exactSize: 1), ValueError.lengthMismatch);
      expect(v(ValueType.stringUtf16le, 'ab', exactSize: 4), isNull);
    });
  });

  test('type all: plain decimal numbers, digits kept as typed', () {
    String n(String s) => normalizeValue(ValueType.all, s);
    expect(n('8169'), '8169');
    expect(n('+12,50'), '12.50');
    expect(n('-7.5'), '-7.5');
    for (final bad in ['0x10', '1e3', 'abc', '1.', '1.2.3']) {
      expect(validateValue(ValueType.all, bad), ValueError.notANumber, reason: bad);
    }
    expect(ValueType.all.isVariable, isFalse);
    expect(ValueType.all.isInt, isFalse);
  });

  test('parseAddr', () {
    expect(parseAddr('0x7ffd1234'), BigInt.parse('7ffd1234', radix: 16));
    expect(parseAddr('7ffd1234'), isNull);
    expect(parseAddr('0x'), isNull);
    expect(parseAddr('0x12345678901234567'), isNull);
  });

  test('fromWire ignores unknown types', () {
    expect(ValueType.fromWire('uint64'), ValueType.uint64);
    expect(ValueType.fromWire('utf8'), isNull);
    expect(ValueType.fromWire('string_utf16le'), ValueType.stringUtf16le);
  });
}
