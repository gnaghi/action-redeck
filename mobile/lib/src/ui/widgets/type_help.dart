// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../texts.dart';
import 'dialogs.dart';

/// Info button explaining the value types: integer sizes, signed vs unsigned,
/// float32/float64 = float/double, "all".
class TypeHelpButton extends StatelessWidget {
  const TypeHelpButton({super.key});

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return IconButton(
      key: const Key('type-help'),
      tooltip: t.typeHelpTitle,
      icon: const Icon(Icons.info_outline, size: 20),
      onPressed: () => tell(
        context,
        key: const Key('type-help-dialog'),
        title: t.typeHelpTitle,
        body: t.typeHelpBody,
      ),
    );
  }
}
