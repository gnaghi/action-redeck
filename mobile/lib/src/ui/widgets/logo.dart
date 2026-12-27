// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../texts.dart';

/// The logo of the app, no wider than [width].
class Logo extends StatelessWidget {
  const Logo({super.key, this.width = 320});
  final double width;

  @override
  Widget build(BuildContext context) => Center(
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: width),
          child: AspectRatio(
            aspectRatio: 1200 / 720,
            child: ClipRRect(
              borderRadius: BorderRadius.circular(8),
              child: Image.asset(
                'assets/images/logo.png',
                semanticLabel: l10n(context).appTitle,
              ),
            ),
          ),
        ),
      );
}
