// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../texts.dart';
import '../theme.dart';

/// Asks a yes or no question; closing the dialog is a no. [detail] is shown
/// below [body] in the font of the addresses.
Future<bool> confirm(
  BuildContext context, {
  Key? key,
  Widget? icon,
  String? title,
  required String body,
  String? detail,
  required String ok,
  Key? okKey,
  ButtonStyle? okStyle,
  String? cancel,
}) async {
  final answer = await showDialog<bool>(
    context: context,
    builder: (ctx) => AlertDialog(
      key: key,
      icon: icon,
      title: title == null ? null : Text(title),
      content: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(body),
            if (detail != null) ...[const SizedBox(height: 8), Text(detail, style: mono)],
          ],
        ),
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(ctx, false),
          child: Text(cancel ?? l10n(ctx).cancel),
        ),
        FilledButton(
          key: okKey,
          style: okStyle,
          onPressed: () => Navigator.pop(ctx, true),
          child: Text(ok),
        ),
      ],
    ),
  );
  return answer ?? false;
}

/// Tells something the user has to acknowledge.
Future<void> tell(
  BuildContext context, {
  Key? key,
  Widget? icon,
  String? title,
  required String body,
  TextStyle? style,
}) =>
    showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        key: key,
        icon: icon,
        title: title == null ? null : Text(title),
        content: SingleChildScrollView(child: Text(body, style: style)),
        actions: [
          FilledButton(onPressed: () => Navigator.pop(ctx), child: Text(l10n(ctx).ok)),
        ],
      ),
    );
