// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

void main() {
  testWidgets('anti-cheat allowed by the Deck: banner + explicit ack before writing', (
    tester,
  ) async {
    final h = Harness(tester);
    await h.start(
      configure: (s) {
        s.anticheat = ['EasyAntiCheat'];
        s.allowAnticheatWrites = true;
      },
    );
    await h.pair();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
    expect(find.byKey(const Key('guard-banner')), findsOneWidget);
    expect(find.textContaining('écriture autorisée par le Deck'), findsOneWidget);
    expect(find.text('Anti-cheat'), findsOneWidget);

    await h.dismissSnack();
    await tester.tap(find.text('Scan'));
    await h.settle();
    await h.enter('value', '3');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.byKey(const Key('round-info')));
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(find.byKey(const Key('result-0x10000')));
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('result-0x10000')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-write')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('write-value')), '4');
    expect(
      tester.widget<ButtonStyleButton>(find.byKey(const Key('write-submit'))).onPressed,
      isNull,
    );
    await tester.tap(find.byKey(const Key('guard-ack')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.text('1 adresse écrite'));
    expect(h.server.memory['0x10000'], '4');
    await h.stop();
  });

  testWidgets('game hero + logo from the Deck; Cheats tab update hint', (tester) async {
    final h = Harness(tester);
    await h.start(withArt: true);
    await h.pair();
    await h.pumpUntil(find.byKey(const Key('art-hero')));
    await h.pumpUntil(find.byKey(const Key('art-logo')));
    expect(h.server.log, contains('GET /api/v1/games/1145360/art/hero'));
    await tester.tap(find.text('Cheats'));
    await h.settle();
    expect(find.byKey(const Key('cheats-update')), findsOneWidget);
    expect(find.byKey(const Key('cheats-capsule')), findsOneWidget);
    // Capsule is 404 on the fake Deck and the CDN is disabled in tests.
    expect(h.server.log, contains('GET /api/v1/games/1145360/art/capsule'));
    await h.stop();
  });
}
