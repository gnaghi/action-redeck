// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Freeze lifecycle and module locations on the results screen, against the fake
// server.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

Future<void> _toResults(Harness h, {String value = '100'}) async {
  final tester = h.tester;
  await h.pair();
  await tester.tap(find.byKey(const Key('attach')));
  await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
  await h.dismissSnack();
  await tester.tap(find.text('Scan'));
  await h.settle();
  await h.enter('value', value);
  await h.dismissSnack();
  await tester.tap(find.byKey(const Key('scan-start')));
  await h.pumpUntil(find.byKey(const Key('round-info')));
  await h.dismissSnack();
  await tester.tap(find.text('Résultats'));
  await h.pumpUntil(find.byKey(const Key('result-0x10000')));
}

void main() {
  testWidgets('freeze from results: create, 428 confirm, removal event, interval, 403',
      (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withFreeze());
    await _toResults(h);

    // Module locations instead of bare addresses.
    expect(find.text('Hades.exe+0x0'), findsOneWidget);
    expect(find.text('Hades.exe+0x4'), findsOneWidget);

    // Multi-select freeze at the current values.
    await tester.longPress(find.byKey(const Key('result-0x10000')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('result-0x10008')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('freeze-selected')));
    await h.pumpUntil(find.byKey(const Key('frozen-0x10008')));
    expect(find.byKey(const Key('frozen-0x10000')), findsOneWidget);
    final req = h.server.freezeRequests.single;
    expect(req['interval_ms'], 100);
    expect(req['confirm'], false);
    expect([for (final i in req['items'] as List) (i as Map)['addr']], ['0x10000', '0x10008']);
    expect([for (final i in req['items'] as List) (i as Map)['value']], ['100', '100']);
    expect((req['items'] as List).first, isNot(contains('size')));
    expect(h.server.freezes.length, 2);

    // Executable region: 428, explicit "I understand", then confirm=true.
    h.server.execAddrs = {'0x10004'};
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('result-0x10004')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-freeze')));
    await h.pumpUntil(find.byKey(const Key('exec-dialog')));
    expect(find.text('0x10004'), findsWidgets);
    expect(
      tester.widget<ButtonStyleButton>(find.byKey(const Key('exec-dialog-confirm'))).onPressed,
      isNull,
    );
    await tester.tap(find.byKey(const Key('exec-ack')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('exec-dialog-confirm')));
    await h.pumpUntil(find.byKey(const Key('frozen-0x10004')));
    expect(h.server.freezeRequests.last['confirm'], true);

    // Unfreeze one from the action sheet (DELETE).
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('result-0x10004')));
    await h.settle();
    expect(find.text('Dégeler'), findsOneWidget);
    await tester.tap(find.byKey(const Key('action-freeze')));
    await h.pumpWhile(() => find.byKey(const Key('frozen-0x10004')).evaluate().isNotEmpty);
    expect(h.server.log.where((l) => l.startsWith('DELETE /api/v1/freeze/')), hasLength(1));

    // The daemon removes the freezes (10 failures): live state + message.
    h.server.dropFreezes('failures');
    await h.pumpUntil(find.text('Gel retiré : 10 écritures de suite ont échoué.'));
    await h.pumpWhile(() => find.byKey(const Key('frozen-0x10000')).evaluate().isNotEmpty);
    expect(h.controller.freezes, isEmpty);

    // Interval from the settings (50 to 5000 ms), sent with the next freeze.
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('open-settings')));
    await h.settle();
    await tester.tap(find.byKey(const Key('setting-freeze-interval')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('freeze-interval')), '20');
    await tester.tap(find.byKey(const Key('freeze-interval-save')));
    await tester.pump();
    expect(find.text('Entre 50 et 5000 ms.'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('freeze-interval')), '250');
    await tester.tap(find.byKey(const Key('freeze-interval-save')));
    await h.settle();
    expect(find.textContaining('Toutes les 250 ms'), findsOneWidget);
    await tester.tap(find.byType(BackButton));
    await h.settle();
    await tester.tap(find.byKey(const Key('result-0x10000')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-freeze')));
    await h.pumpUntil(find.byKey(const Key('frozen-0x10000')));
    expect(h.server.freezeRequests.last['interval_ms'], 250);

    // Anti-cheat module appears: 403 write_guard -> guard dialog.
    h.server.anticheat = ['EasyAntiCheat'];
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('result-0x10008')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-freeze')));
    await h.pumpUntil(find.byKey(const Key('guard-dialog')));
    expect(find.textContaining('EasyAntiCheat'), findsWidgets);
    expect(h.server.freezes.length, 1);

    await h.stop();
  });

  testWidgets('write sheet "freeze this value" reuses the 428 inline confirmation', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withFreeze());
    await _toResults(h);
    h.server.execAddrs = {'0x10000'};
    await tester.tap(find.byKey(const Key('result-0x10000')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-write')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('write-value')), '+999');
    await tester.tap(find.byKey(const Key('write-freeze')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.byKey(const Key('exec-confirm')));
    expect(find.byKey(const Key('exec-badge-0x10000')), findsOneWidget);
    expect(
      tester.widget<ButtonStyleButton>(find.byKey(const Key('write-submit'))).onPressed,
      isNull,
    );
    await tester.tap(find.byKey(const Key('exec-ack')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.text('1 valeur gelée'));
    expect(h.server.writes, isEmpty);
    expect(h.server.freezeRequests.map((r) => r['confirm']), [false, true]);
    expect((h.server.freezeRequests.last['items'] as List).single, containsPair('value', '999'));
    await h.pumpUntil(find.byKey(const Key('frozen-0x10000')));
    await h.stop();
  });
}
