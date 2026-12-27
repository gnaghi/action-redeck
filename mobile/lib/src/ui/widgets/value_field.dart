// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../values/value_codec.dart';
import '../texts.dart';

/// Text field validated client-side for a value type.
class ValueField extends StatelessWidget {
  const ValueField({
    super.key,
    required this.controller,
    required this.type,
    required this.label,
    this.allowWildcards = false,
    this.autofocus = false,
    this.extraValidator,
    this.exactSize,
    this.hint,
  });

  final TextEditingController controller;
  final ValueType type;
  final String label;
  final bool allowWildcards;
  final bool autofocus;

  /// Cross-field check (e.g. min <= max), run after the type check.
  final String? Function(String value)? extraValidator;

  /// Required encoded length (string and bytes writes keep the searched
  /// length).
  final int? exactSize;

  /// Placeholder (e.g. a pattern example).
  final String? hint;

  @override
  Widget build(BuildContext context) {
    if (!type.isVariable) return _field(context, typeLabel(context, type.wire));
    // Variable length: live byte counter in the helper line.
    return ValueListenableBuilder<TextEditingValue>(
      valueListenable: controller,
      builder: (context, v, _) {
        final norm = type.isString ? v.text : v.text.trim();
        final n = norm.isEmpty
            ? 0
            : encodedSize(type, type == ValueType.bytes ? _spaced(norm) : norm);
        final t = l10n(context);
        final count = exactSize == null ? t.bytesCount(n) : t.bytesCountOf(n, exactSize!);
        return _field(context, '${typeLabel(context, type.wire)} · $count');
      },
    );
  }

  /// Compact hex ("deadbeef") counted as pairs.
  static String _spaced(String s) {
    if (s.contains(RegExp(r'\s')) || s.length <= 2) return s;
    return [for (var i = 0; i + 1 < s.length; i += 2) s.substring(i, i + 2)].join(' ');
  }

  Widget _field(BuildContext context, String helper) {
    final keyboard = type.isVariable
        ? TextInputType.text
        : TextInputType.numberWithOptions(
            signed: type.isSigned || type.isFloat || type.isAll,
            decimal: type.isFloat || type.isAll,
          );
    return TextFormField(
      controller: controller,
      autofocus: autofocus,
      keyboardType: keyboard,
      style: const TextStyle(fontSize: 20),
      autocorrect: false,
      enableSuggestions: false,
      decoration: InputDecoration(
        labelText: label,
        helperText: helper,
        hintText: hint,
        errorMaxLines: 3,
      ),
      textInputAction: TextInputAction.done,
      validator: (v) {
        final e = validateValue(
          type,
          v ?? '',
          allowWildcards: allowWildcards,
          exactSize: exactSize,
        );
        if (e != null) return valueErrorText(context, type, e, size: exactSize);
        return extraValidator?.call(v ?? '');
      },
    );
  }
}
