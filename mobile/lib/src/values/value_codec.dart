// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:convert';

/// Value types known to this client. Types announced by the server but not
/// listed here are not offered.
enum ValueType {
  int8('int8', 1),
  int16('int16', 2),
  int32('int32', 4),
  int64('int64', 8),
  uint8('uint8', 1),
  uint16('uint16', 2),
  uint32('uint32', 4),
  uint64('uint64', 8),
  float32('float32', 4),
  float64('float64', 8),
  bytes('bytes', 0),
  stringUtf8('string_utf8', 0),
  stringUtf16le('string_utf16le', 0),

  /// Search type "all": one first scan over int8..int64, float32 and float64;
  /// each result then carries its real type. Never used to read, write or
  /// freeze.
  all('all', 0);

  const ValueType(this.wire, this.size);
  final String wire;

  /// Size in bytes; 0 for variable-length types (`bytes`, strings).
  final int size;

  bool get isFloat => this == float32 || this == float64;
  bool get isString => this == stringUtf8 || this == stringUtf16le;

  bool get isAll => this == all;

  /// Variable length: the size comes from the value (bytes, strings).
  bool get isVariable => size == 0 && !isAll;
  bool get isNumeric => !isVariable;
  bool get isInt => isNumeric && !isFloat && !isAll;
  bool get isSigned => this == int8 || this == int16 || this == int32 || this == int64;

  static ValueType? fromWire(String? s) {
    for (final t in values) {
      if (t.wire == s) return t;
    }
    return null;
  }
}

/// Why a value was rejected client-side.
enum ValueError {
  empty,
  notANumber,
  outOfRange,
  notFinite,
  badHex,
  wildcardNotAllowed,
  tooLong,

  /// A `??` wildcard as the first or last byte.
  wildcardEdge,

  /// Encoded length differs from the required one (string/bytes writes).
  lengthMismatch,
}

class ValueException implements Exception {
  ValueException(this.error);
  final ValueError error;
  @override
  String toString() => 'ValueException(${error.name})';
}

/// Maximum `bytes` pattern length (1 to 256 bytes).
const maxBytesLen = 256;

/// String values: 1 to 256 characters, at most 1024 encoded bytes.
const maxStringChars = 256;
const maxStringBytes = 1024;

const _float32Max = 3.4028234663852886e38;

/// Validates [input] for [type] and returns the canonical wire string (the API
/// carries values as strings). Integers accept decimal or 0x-hex and are
/// checked against the exact type range using BigInt (int64/uint64 do not fit
/// in a double). Floats accept ',' as decimal separator. Strings are kept
/// verbatim (spaces are significant). When [exactSize] is given, a
/// variable-length value must encode to exactly that many bytes (string and
/// bytes writes keep the searched length).
String normalizeValue(ValueType type, String input,
    {bool allowWildcards = false, int? exactSize}) {
  if (type.isString) return _normalizeString(type, input, exactSize);
  final s = input.trim();
  if (s.isEmpty) throw ValueException(ValueError.empty);
  if (type == ValueType.bytes) {
    final out = _normalizeBytes(s, allowWildcards);
    if (exactSize != null && encodedSize(type, out) != exactSize) {
      throw ValueException(ValueError.lengthMismatch);
    }
    return out;
  }
  if (type.isFloat) return _normalizeFloat(type, s);
  if (type.isAll) return _normalizeAll(s);
  return _normalizeInt(type, s);
}

/// Values of type "all": `[+-]digits[.digits]` (no hex, no exponent); ',' is
/// accepted as the decimal separator. The digits are kept as typed: the Deck
/// rounds floats to the number of decimals entered.
final _allNumber = RegExp(r'^[+-]?[0-9]+(\.[0-9]+)?$');

String _normalizeAll(String s) {
  final t = s.replaceAll(',', '.');
  if (!_allNumber.hasMatch(t)) throw ValueException(ValueError.notANumber);
  return t.startsWith('+') ? t.substring(1) : t;
}

/// Like [normalizeValue] but returns null instead of throwing.
ValueError? validateValue(ValueType type, String input,
    {bool allowWildcards = false, int? exactSize}) {
  try {
    normalizeValue(type, input, allowWildcards: allowWildcards, exactSize: exactSize);
    return null;
  } on ValueException catch (e) {
    return e.error;
  }
}

final _dec = RegExp(r'^[+-]?[0-9]+$');
final _hex = RegExp(r'^([+-]?)0[xX]([0-9a-fA-F]+)$');

(BigInt, BigInt) intRange(ValueType t) {
  final bits = t.size * 8;
  if (t.isSigned) {
    final half = BigInt.one << (bits - 1);
    return (-half, half - BigInt.one);
  }
  return (BigInt.zero, (BigInt.one << bits) - BigInt.one);
}

String _normalizeInt(ValueType type, String s) {
  BigInt v;
  final hm = _hex.firstMatch(s);
  if (hm != null) {
    v = BigInt.parse(hm[2]!, radix: 16);
    if (hm[1] == '-') v = -v;
  } else if (_dec.hasMatch(s)) {
    v = BigInt.parse(s.startsWith('+') ? s.substring(1) : s);
  } else {
    throw ValueException(ValueError.notANumber);
  }
  final (lo, hi) = intRange(type);
  if (v < lo || v > hi) throw ValueException(ValueError.outOfRange);
  return v.toString();
}

final _float = RegExp(r'^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$');

String _normalizeFloat(ValueType type, String s) {
  final t = s.replaceAll(',', '.');
  if (!_float.hasMatch(t)) throw ValueException(ValueError.notANumber);
  final v = double.tryParse(t);
  if (v == null) throw ValueException(ValueError.notANumber);
  if (!v.isFinite) throw ValueException(ValueError.notFinite);
  if (type == ValueType.float32 && v.abs() > _float32Max) {
    throw ValueException(ValueError.outOfRange);
  }
  // Keep the user's digits (the server parses with full precision); only
  // canonicalize the decimal separator and a leading '+'.
  return t.startsWith('+') ? t.substring(1) : t;
}

final _hexByte = RegExp(r'^[0-9a-fA-F]{2}$');
final _hexRun = RegExp(r'^[0-9a-fA-F?]+$');

String _normalizeBytes(String s, bool allowWildcards) {
  List<String> tokens = s.split(RegExp(r'\s+'));
  // Accept a compact form ("deadbeef") by splitting into pairs.
  if (tokens.length == 1 && tokens[0].length > 2) {
    final c = tokens[0];
    if (c.length.isOdd || !_hexRun.hasMatch(c)) throw ValueException(ValueError.badHex);
    tokens = [for (var i = 0; i < c.length; i += 2) c.substring(i, i + 2)];
  }
  if (tokens.length > maxBytesLen) throw ValueException(ValueError.tooLong);
  final out = <String>[];
  for (final tok in tokens) {
    if (tok == '??') {
      if (!allowWildcards) throw ValueException(ValueError.wildcardNotAllowed);
      out.add('??');
    } else if (_hexByte.hasMatch(tok)) {
      out.add(tok.toLowerCase());
    } else {
      throw ValueException(ValueError.badHex);
    }
  }
  if (out.first == '??' || out.last == '??') throw ValueException(ValueError.wildcardEdge);
  return out.join(' ');
}

String _normalizeString(ValueType type, String s, int? exactSize) {
  if (s.isEmpty) throw ValueException(ValueError.empty);
  if (s.runes.length > maxStringChars) throw ValueException(ValueError.tooLong);
  final n = encodedSize(type, s);
  if (n > maxStringBytes) throw ValueException(ValueError.tooLong);
  if (exactSize != null && n != exactSize) throw ValueException(ValueError.lengthMismatch);
  return s;
}

/// Size in bytes of a (normalized) value of [type]: the type size for
/// numbers, the number of bytes of a pattern, the encoded length of a
/// string (UTF-16LE: 2 bytes per code unit).
int encodedSize(ValueType type, String value) {
  if (type.isNumeric) return type.size;
  if (type == ValueType.bytes) {
    final v = value.trim();
    return v.isEmpty ? 0 : v.split(RegExp(r'\s+')).length;
  }
  if (type == ValueType.stringUtf8) return utf8.encode(value).length;
  return value.length * 2;
}

/// Parses a hex address string ("0x7ffd1234"); null if invalid.
BigInt? parseAddr(String s) {
  final m = RegExp(r'^0[xX]([0-9a-fA-F]{1,16})$').firstMatch(s.trim());
  return m == null ? null : BigInt.parse(m[1]!, radix: 16);
}
