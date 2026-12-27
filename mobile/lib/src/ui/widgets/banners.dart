// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../api/events.dart';
import '../texts.dart';
import '../theme.dart';

class StatusBanner extends StatelessWidget {
  const StatusBanner({super.key, required this.text, required this.color, required this.icon});
  final String text;
  final Color color;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: color,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
        child: Row(children: [
          Icon(icon, color: Colors.white),
          const SizedBox(width: 10),
          Expanded(
              child: Text(text,
                  style: const TextStyle(color: Colors.white, fontWeight: FontWeight.w600))),
        ]),
      ),
    );
  }
}

/// Permanent red banner for `s=http` pairings.
class InsecureBanner extends StatelessWidget {
  const InsecureBanner({super.key});
  @override
  Widget build(BuildContext context) => StatusBanner(
        key: const Key('insecure-banner'),
        text: l10n(context).insecureBanner,
        color: Tokens.insecure,
        icon: Icons.no_encryption_gmailerrorred,
      );
}

class GuardBanner extends StatelessWidget {
  const GuardBanner({super.key, required this.reasons, required this.blocked});
  final List<String> reasons;
  final bool blocked;
  @override
  Widget build(BuildContext context) => StatusBanner(
        key: const Key('guard-banner'),
        text: blocked
            ? l10n(context).guardBanner(guardsText(reasons))
            : l10n(context).guardBannerAllowed(guardsText(reasons)),
        color: const Color(0xFF8A4B00),
        icon: Icons.shield_outlined,
      );
}

/// The game is only played online against other players: nothing can be done
/// with it.
class OnlineOnlyBanner extends StatelessWidget {
  const OnlineOnlyBanner({super.key});
  @override
  Widget build(BuildContext context) => StatusBanner(
        key: const Key('online-only-banner'),
        text: l10n(context).onlineOnlyBanner,
        color: Tokens.insecure,
        icon: Icons.block,
      );
}

/// Persistent amber notice: the daemon runs with --allow-any-process, so attach
/// is not limited to the detected game.
class AllowAnyBanner extends StatelessWidget {
  const AllowAnyBanner({super.key});
  @override
  Widget build(BuildContext context) => Material(
        key: const Key('allow-any-banner'),
        color: Tokens.warnBg,
        shape: const Border(bottom: BorderSide(color: Tokens.warn)),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          child: Row(children: [
            const Icon(Icons.warning_amber_rounded, color: Tokens.warn),
            const SizedBox(width: 10),
            Expanded(
                child: Text(l10n(context).allowAnyBanner,
                    style: const TextStyle(color: Tokens.warn, fontWeight: FontWeight.w600))),
          ]),
        ),
      );
}

/// Small, discreet connection indicator for the app bar. Tapping it retries
/// immediately.
class ConnIndicator extends StatelessWidget {
  const ConnIndicator({super.key, required this.state, required this.onTap});
  final ConnState state;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final (color, label) = switch (state) {
      ConnState.online => (Colors.greenAccent, t.connOnline),
      ConnState.connecting => (Colors.amberAccent, t.connConnecting),
      ConnState.offline => (Colors.orangeAccent, t.connOffline),
      ConnState.unauthorized => (Colors.redAccent, t.connUnauthorized),
      ConnState.idle => (Colors.grey, t.connIdle),
    };
    return Tooltip(
      message: label,
      child: IconButton(
        key: const Key('conn-indicator'),
        onPressed: onTap,
        icon: Icon(Icons.circle, size: 14, color: color, semanticLabel: label),
      ),
    );
  }
}
