// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../theme.dart';

/// Amber card of a list: an icon with [title], and what to do about it.
class WarnCard extends StatelessWidget {
  const WarnCard({
    super.key,
    required this.icon,
    required this.title,
    this.titleStyle,
    this.bottom = 12,
    required this.children,
  });
  final IconData icon;
  final String title;
  final TextStyle? titleStyle;

  /// Space below the last child.
  final double bottom;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) => Card(
        color: Tokens.warnBg,
        margin: const EdgeInsets.fromLTRB(12, 8, 12, 0),
        child: Padding(
          padding: EdgeInsets.fromLTRB(16, 12, 16, bottom),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Row(children: [
              Icon(icon, color: Tokens.warn),
              const SizedBox(width: 8),
              Expanded(child: Text(title, style: titleStyle)),
            ]),
            ...children,
          ]),
        ),
      );
}
