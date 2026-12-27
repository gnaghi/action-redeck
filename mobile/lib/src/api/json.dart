// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

typedef Json = Map<String, dynamic>;

// Tolerant readers of JSON values: a missing or malformed value gives a neutral
// default.

String? asString(Object? v) => v?.toString();

int asInt(Object? v, [int def = 0]) =>
    v is int ? v : (v is num ? v.toInt() : int.tryParse('${v ?? ''}') ?? def);

bool asBool(Object? v) => v == true;

List<String> asStrings(Object? v) => v is List ? [for (final e in v) e.toString()] : const [];

/// The items of [v] that [parse] understands; empty when [v] is not a list.
List<T> asList<T>(Object? v, T? Function(Object?) parse) =>
    v is List ? [for (final e in v) ?parse(e)] : const [];
