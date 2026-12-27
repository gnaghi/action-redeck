// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import '../../l10n/app_localizations.dart';
import '../state/app_controller.dart';
import 'home_shell.dart';
import 'pairing/pairing_screen.dart';
import 'theme.dart';

/// Root widget. French is the default; English is used when the device
/// language is English.
class RedeckApp extends StatefulWidget {
  const RedeckApp({super.key, required this.controller, this.locale});
  final AppController controller;

  /// Forces a locale (tests).
  final Locale? locale;

  @override
  State<RedeckApp> createState() => _RedeckAppState();
}

class _RedeckAppState extends State<RedeckApp> {
  late final AppLifecycleListener _lifecycle;
  bool _foreground = true;

  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_rebuild);
    // Screen lock / background: stop periodic reads; on resume reconnect the
    // WebSocket immediately and re-read the session.
    _lifecycle = AppLifecycleListener(
      onResume: () {
        setState(() => _foreground = true);
        widget.controller.onResume();
      },
      onHide: () => setState(() => _foreground = false),
    );
  }

  @override
  void dispose() {
    _lifecycle.dispose();
    widget.controller.removeListener(_rebuild);
    super.dispose();
  }

  void _rebuild() => setState(() {});

  @override
  Widget build(BuildContext context) {
    final c = widget.controller;
    final Widget home;
    if (!c.loaded) {
      home = const Scaffold(body: Center(child: CircularProgressIndicator()));
    } else if (c.pairing == null) {
      home = PairingScreen(controller: c);
    } else {
      home = HomeShell(controller: c, foreground: _foreground);
    }
    return MaterialApp(
      onGenerateTitle: (ctx) => AppLocalizations.of(ctx).appTitle,
      theme: buildTheme(),
      darkTheme: buildTheme(),
      themeMode: ThemeMode.dark,
      locale: widget.locale,
      supportedLocales: AppLocalizations.supportedLocales,
      localizationsDelegates: const [
        AppLocalizations.delegate,
        GlobalMaterialLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
      ],
      localeResolutionCallback: (locale, supported) =>
          locale?.languageCode == 'en' ? const Locale('en') : const Locale('fr'),
      home: home,
    );
  }
}
