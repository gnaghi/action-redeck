// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../api/art_repository.dart';
import '../../state/app_controller.dart';
import '../theme.dart';

/// A game image (hero, logo, capsule, header) loaded through
/// [ArtRepository]; shows [placeholder] while loading or when unavailable.
class GameArt extends StatefulWidget {
  const GameArt({
    super.key,
    required this.controller,
    required this.appId,
    required this.kind,
    this.fit = BoxFit.cover,
    this.placeholder,
    this.alignment = Alignment.center,
  });
  final AppController controller;
  final String appId;
  final ArtKind kind;
  final BoxFit fit;
  final Widget? placeholder;
  final Alignment alignment;

  @override
  State<GameArt> createState() => _GameArtState();
}

class _GameArtState extends State<GameArt> {
  Future<Uint8List?>? _future;

  @override
  void initState() {
    super.initState();
    _start();
  }

  @override
  void didUpdateWidget(covariant GameArt old) {
    super.didUpdateWidget(old);
    if (old.appId != widget.appId || old.kind != widget.kind) _start();
  }

  void _start() {
    final repo = widget.controller.art;
    _future = repo?.load(widget.controller.api, widget.appId, widget.kind);
  }

  @override
  Widget build(BuildContext context) {
    final ph = widget.placeholder ?? const ColoredBox(color: Tokens.surface);
    return FutureBuilder<Uint8List?>(
      future: _future,
      builder: (context, snap) {
        final bytes = snap.data;
        if (bytes == null) return ph;
        return Image.memory(
          bytes,
          key: Key('art-${widget.kind.wire}'),
          fit: widget.fit,
          alignment: widget.alignment,
          gaplessPlayback: true,
          errorBuilder: (_, _, _) => ph,
        );
      },
    );
  }
}
