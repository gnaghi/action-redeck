// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Main flows against the Dart fake server (real HTTPS + WebSocket on
// loopback with the test-only fixture certificate).

import 'package:redeck_mobile/src/api/events.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

void main() {
  testWidgets('pair -> attach -> first scan -> results -> write with exec confirmation',
      (tester) async {
    final h = Harness(tester);
    await h.start();
    expect(find.text('Appairer un Steam Deck'), findsOneWidget);

    await h.pair();
    // Token and fingerprint went to the secret store, not to prefs.
    expect(h.secrets.values['redeck.token'], h.server.token);
    expect(
      h.controller.prefs.getKeys().any(
        (k) => (h.controller.prefs.get(k)).toString().contains(h.server.token),
      ),
      isFalse,
    );
    await h.pumpUntil(find.text('Hades'));
    expect(find.text('Recommandé'), findsOneWidget);
    expect(find.text('Attacher à Hades.exe (4242)'), findsOneWidget);

    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
    expect(h.controller.conn, ConnState.online);

    // New scan with the pause toggle.
    await tester.tap(find.text('Scan'));
    await h.settle();
    expect(find.text('Nouveau scan'), findsWidgets);
    // Only "exact" is in the capabilities: no comparison picker.
    expect(find.byKey(const Key('cmp-between')), findsNothing);
    await h.tapKey('pause-toggle');
    await h.enter('value', '99999999999');
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await tester.pump();
    expect(find.textContaining('Hors limites pour int32'), findsOneWidget);
    await h.enter('value', '100');
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.text('Scan terminé : 250 résultats (jeu mis en pause pendant le scan)'));
    final req = h.server.scanRequests.last;
    expect(req['type'], 'int32');
    expect(req['comparison'], 'exact');
    expect(req['value'], '100');
    expect(req['pause'], true);
    expect(req['float_mode'], isNull);
    // The scan screen switched to "next scan".
    await h.pumpUntil(find.byKey(const Key('round-info')));

    // Results.
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(find.text('250 résultats · int32'));
    expect(find.byKey(const Key('result-0x10000')), findsOneWidget);

    // Write with executable-region confirmation (428 then confirm=true).
    h.server.execAddrs = {'0x10000'};
    await tester.tap(find.byKey(const Key('result-0x10000')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-write')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('write-value')), '999');
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.byKey(const Key('exec-confirm')));
    expect(find.byKey(const Key('exec-badge-0x10000')), findsOneWidget);
    // The button stays disabled until "I understand" is ticked.
    expect(
      tester.widget<ButtonStyleButton>(find.byKey(const Key('write-submit'))).onPressed,
      isNull,
    );
    await tester.tap(find.byKey(const Key('exec-ack')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.text('1 adresse écrite'));
    expect(h.server.writes.length, 2);
    expect(h.server.writes[0]['confirm'], false);
    expect(h.server.writes[1]['confirm'], true);
    expect(h.server.writes[1]['addrs'], ['0x10000']);
    expect(h.server.memory['0x10000'], '999');

    // The visible rows are refreshed (~1 s) and show the new value.
    await h.pumpUntil(find.text('999'));

    await h.stop();
  });

  testWidgets('anti-cheat write_guard and partial write', (tester) async {
    final h = Harness(tester);
    await h.start(locale: const Locale('en'));
    expect(find.text('Pair a Steam Deck'), findsOneWidget);
    await h.pair();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.text('Attached to Hades.exe (PID 4242)'));
    await tester.tap(find.text('Scan'));
    await h.settle();
    await h.enter('value', '7');
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.text('Scan done: 250 results'));
    await tester.tap(find.text('Results'));
    await h.pumpUntil(find.byKey(const Key('result-0x10004')));

    // Multi-select two rows, partial write (207).
    h.server.failAddrs = {'0x10004': 'outside_region'};
    await tester.longPress(find.byKey(const Key('result-0x10000')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('result-0x10004')));
    await tester.pump();
    expect(find.text('2 selected'), findsOneWidget);
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('write-selected')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('write-value')), '1');
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.byKey(const Key('partial-dialog')));
    expect(find.text('1 of 2 addresses written. Failures:'), findsOneWidget);
    expect(find.textContaining('outside a writable region'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();

    // Anti-cheat: 403 write_guard -> reason dialog, then permanent banner.
    h.server.anticheat = ['EasyAntiCheat'];
    await tester.tap(find.byKey(const Key('result-0x10008')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-write')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('write-value')), '1');
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.byKey(const Key('guard-dialog')));
    expect(find.textContaining('EasyAntiCheat'), findsWidgets);
    await tester.tap(find.text('OK'));
    await h.settle();
    // Once a guard is known, writing needs an explicit client-side ack.
    final submit = tester.widget<ButtonStyleButton>(find.byKey(const Key('write-submit')));
    expect(submit.onPressed, isNull);
    await tester.tapAt(const Offset(10, 10)); // dismiss the sheet
    await h.settle();
    await tester.tap(find.text('Game'));
    await h.settle();
    expect(find.byKey(const Key('guard-banner')), findsOneWidget);

    await h.stop();
  });

  testWidgets('insecure http pairing shows the red banner', (tester) async {
    final h = Harness(tester);
    await h.start(tls: false);
    await tester.enterText(find.byKey(const Key('pair-url')), h.server.pairingUrl);
    await tester.tap(find.byKey(const Key('pair-submit')));
    await h.settle();
    expect(find.text('Connexion non chiffrée'), findsOneWidget);
    await tester.tap(find.text('Continuer sans chiffrement'));
    await h.pumpUntil(find.byKey(const Key('attach')));
    expect(find.byKey(const Key('insecure-banner')), findsOneWidget);
    await h.stop();
  });

  testWidgets('pin mismatch and bad URL are reported, nothing stored', (tester) async {
    final h = Harness(tester);
    await h.start();
    await tester.enterText(find.byKey(const Key('pair-url')), 'https://example.org');
    await tester.tap(find.byKey(const Key('pair-submit')));
    await tester.pump();
    expect(find.text("Ce n'est pas une URL d'appairage redeck://pair."), findsOneWidget);

    final wrong = h.server.pairingUrl.replaceAll(RegExp(r'fp=[0-9a-f]+'), 'fp=${'0' * 64}');
    await tester.enterText(find.byKey(const Key('pair-url')), wrong);
    await tester.tap(find.byKey(const Key('pair-submit')));
    await h.pumpUntil(find.textContaining('ne correspond pas'));
    expect(h.secrets.values, isEmpty);
    expect(h.controller.pairing, isNull);
    await h.stop();
  });

  testWidgets('reconnects after a drop and on resume, re-reading the session', (tester) async {
    final h = Harness(tester);
    await h.start();
    await h.pair();
    await h.pumpWhile(() => h.controller.conn != ConnState.online);
    final before = h.server.log.where((l) => l == 'GET /api/v1/session').length;

    await tester.runAsync(() => h.server.dropSockets());
    await h.pumpWhile(() => h.controller.conn == ConnState.online);
    // Backoff 1 s (fake clock advanced by the pump loop), then reconnect.
    await h.pumpWhile(() => h.controller.conn != ConnState.online);
    expect(h.server.log.where((l) => l == 'GET /api/v1/session').length, greaterThan(before));

    // Screen lock: background then resume triggers a session re-read.
    final n = h.server.log.where((l) => l == 'GET /api/v1/session').length;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await tester.pump();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.hidden);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await h.pumpWhile(() => h.server.log.where((l) => l == 'GET /api/v1/session').length == n);

    // Forget the Deck -> back to pairing, secrets wiped.
    await tester.tap(find.byKey(const Key('open-settings')));
    await h.settle();
    await tester.tap(find.byKey(const Key('forget')));
    await h.settle();
    await tester.tap(find.text('OK'));
    await h.pumpUntil(find.byKey(const Key('pair-url')));
    expect(h.secrets.values, isEmpty);
    await h.stop();
  });
}
