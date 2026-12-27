// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:io';

import 'package:redeck_mobile/src/api/api_client.dart';
import 'package:redeck_mobile/src/api/art_repository.dart';
import 'package:redeck_mobile/src/api/events.dart';
import 'package:redeck_mobile/src/pairing/pairing_store.dart';
import 'package:redeck_mobile/src/state/app_controller.dart';
import 'package:redeck_mobile/src/ui/app.dart';
import 'package:redeck_mobile/src/util/backoff.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_deck_server.dart';
import 'memory_secret_store.dart';

/// Widget-test harness: real fake server on loopback (started outside the
/// fake-async zone), app with in-memory secret store and mock prefs.
class Harness {
  Harness(this.tester);
  final WidgetTester tester;
  late FakeDeckServer server;
  late AppController controller;
  late MemorySecretStore secrets;
  Directory? artDir;

  Future<void> start({bool tls = true, Locale locale = const Locale('fr'),
      void Function(FakeDeckServer)? configure, bool withArt = false,
      Map<String, Object> initialPrefs = const {}}) async {
    // flutter_test installs a mock HttpClient that answers 400 to everything;
    // these tests use real sockets to the loopback fake server.
    HttpOverrides.global = null;
    // Typical phone: 1080x2400 px at 2.75 -> ~393x873 dp.
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    await tester.runAsync(() async {
      server = FakeDeckServer(tls: tls);
      configure?.call(server);
      await server.start();
    });
    ArtRepository? art;
    if (withArt) {
      await tester.runAsync(() async {
        artDir = await Directory.systemTemp.createTemp('art_widget');
      });
      art = ArtRepository(cacheDir: artDir!);
    }
    SharedPreferences.setMockInitialValues(initialPrefs);
    final prefs = await SharedPreferences.getInstance();
    secrets = MemorySecretStore();
    controller = AppController(
      pairingStore: PairingStore(secrets, prefs),
      prefs: prefs,
      backoffFactory: () => Backoff(jitter: 0),
      // The fake clock of widget tests runs ahead of real I/O: no timeout.
      apiFactory: (p) => ApiClient(p, timeout: const Duration(days: 1)),
      art: art,
    );
    await controller.init();
    await tester.pumpWidget(RedeckApp(controller: controller, locale: locale));
  }

  /// Lets real I/O progress and pumps frames until [finder] matches.
  Future<void> pumpUntil(Finder finder, {int maxIterations = 300}) async {
    for (var i = 0; i < maxIterations; i++) {
      if (finder.evaluate().isNotEmpty) return;
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
      await tester.pump(const Duration(milliseconds: 50));
    }
    throw TestFailure('Timed out waiting for $finder');
  }

  Future<void> pumpWhile(bool Function() cond, {int maxIterations = 300}) async {
    for (var i = 0; i < maxIterations; i++) {
      if (!cond()) return;
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
      await tester.pump(const Duration(milliseconds: 50));
    }
    throw TestFailure('Timed out');
  }

  /// Like pumpAndSettle, but lets real I/O progress (pumpAndSettle alone
  /// spins forever while a request to the fake server is pending).
  Future<void> settle({int iterations = 12}) async {
    for (var i = 0; i < iterations; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 5)));
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  /// Scrolls the visible list until [finder] is on screen.
  Future<void> reveal(Finder finder) async {
    await tester.dragUntilVisible(
        finder, find.byType(Scrollable).first, const Offset(0, -120));
    await tester.pump();
  }

  /// Brings a form field or chip of the visible tab on screen, scrolling
  /// down then up (lists only build what is near the viewport).
  Future<void> show(Finder finder) async {
    final list = find.byType(Scrollable).first;
    for (final dy in const [-120.0, 120.0]) {
      for (var i = 0; i < 15 && finder.evaluate().isEmpty; i++) {
        await tester.drag(list, Offset(0, dy), warnIfMissed: false);
        await tester.pump();
      }
    }
    await Scrollable.ensureVisible(tester.element(finder), alignment: 0.5);
    await tester.pump();
  }

  Future<void> tapKey(String key) async {
    await show(find.byKey(Key(key)));
    await tester.tap(find.byKey(Key(key)));
    await tester.pump();
  }

  Future<void> enter(String key, String text) async {
    await show(find.byKey(Key(key)));
    await tester.enterText(find.byKey(Key(key)), text);
  }

  /// Removes any snack bar (they float above the primary bottom button).
  /// Lets pending I/O finish first: an action may still be about to show
  /// its confirmation (e.g. attach shows it after the session refresh).
  Future<void> dismissSnack() async {
    for (var i = 0; i < 3; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 5)));
      await tester.pump();
    }
    final scaffolds = find.byType(Scaffold);
    if (scaffolds.evaluate().isEmpty) return;
    // Drop the queue, then the current one without its exit animation.
    ScaffoldMessenger.of(tester.element(scaffolds.first))
      ..clearSnackBars()
      ..removeCurrentSnackBar();
    await tester.pump();
  }

  Future<void> pair() async {
    await tester.enterText(find.byKey(const Key('pair-url')), server.pairingUrl);
    await tester.tap(find.byKey(const Key('pair-submit')));
    // Not the process tile: under a tall banner it is off screen, not built.
    await pumpWhile(
      () => !controller.gameLoaded || find.byKey(const Key('attach')).evaluate().isEmpty,
    );
    // Wait for the WebSocket too: its `hello` carries the session, and if
    // it arrived during a later attach it would show "attached" before the
    // attach action finished (and its confirmation snack came late).
    await pumpWhile(() => controller.conn != ConnState.online);
  }

  Future<void> stop() async {
    await tester.pumpWidget(const SizedBox());
    await tester.runAsync(() async {
      controller.dispose();
      await Future<void>.delayed(const Duration(milliseconds: 50));
      await server.close();
      await artDir?.delete(recursive: true);
    });
    await tester.pump(const Duration(seconds: 10));
  }
}
