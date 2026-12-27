// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Detach, type "all", help after an empty scan, type labels, saved addresses
// accepted all at once.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:redeck_mobile/src/api/models.dart';

import 'support/fake_deck_server.dart';
import 'support/harness.dart';

Finder _key(String k) => find.byKey(Key(k));

Future<void> _attach(Harness h) async {
  await h.pair();
  await h.tester.tap(_key('attach'));
  await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
  // The WebSocket event can show the state before the action has finished.
  await h.settle();
  await h.dismissSnack();
}

Future<void> _scan(Harness h, String value) async {
  await h.tester.tap(find.text('Scan'));
  await h.settle();
  await h.enter('value', value);
  await h.dismissSnack();
  await h.tester.tap(_key('scan-start'));
  await h.pumpUntil(_key('round-info'));
  await h.dismissSnack();
}

void main() {
  testWidgets('detach replaces attach, then attach comes back', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withAll());
    await h.pair();
    expect(_key('attach-state-off'), findsOneWidget);
    expect(_key('detach'), findsNothing);
    await tester.tap(_key('attach'));
    await h.pumpUntil(_key('detach'));
    await h.settle();
    await h.dismissSnack();
    expect(_key('attach-state-on'), findsOneWidget);
    expect(_key('attach'), findsNothing);

    // No freeze, no scan: no confirmation.
    await tester.tap(_key('detach'));
    await h.pumpUntil(_key('attach-state-off'));
    expect(h.server.detachRequests, hasLength(1));
    expect(h.server.pid, isNull);
    await h.pumpUntil(_key('attach'));
    expect(_key('detach'), findsNothing);
    await h.stop();
  });

  testWidgets('confirmation with active freezes', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      s.withAll();
      s.memory['0x10000'] = '1';
    });
    await _attach(h);
    unawaited(
      h.controller.freeze([const FreezeRequest(addr: '0x10000', type: 'int32', value: '1')]),
    );
    await h.pumpWhile(() => h.controller.freezes.isEmpty);
    await h.settle();

    await tester.tap(_key('detach'));
    await h.settle();
    expect(find.text('Le gel actif sera retiré.'), findsOneWidget);
    await tester.tap(find.text('Annuler'));
    await h.settle();
    expect(h.server.detachRequests, isEmpty);

    await tester.tap(_key('detach'));
    await h.settle();
    await tester.tap(_key('detach-confirm-ok'));
    await h.pumpUntil(_key('attach-state-off'));
    expect(h.server.freezes, isEmpty);
    expect(h.controller.freezes, isEmpty);
    await h.stop();
  });

  testWidgets('older daemon without detach keeps the attach button', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withFreeze());
    await _attach(h);
    expect(_key('detach'), findsNothing);
    expect(_key('attach'), findsOneWidget);
    await h.stop();
  });

  testWidgets('"all" by default, real type on each result and in writes', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withAll());
    await _attach(h);
    await tester.tap(find.text('Scan'));
    await h.settle();
    expect(tester.widget<ChoiceChip>(_key('type-all')).selected, isTrue);
    expect(_key('cmp-unknown'), findsNothing);
    // Cheat Engine names and help.
    expect(find.text('float32 (float)'), findsOneWidget);
    expect(find.text('float64 (double)'), findsOneWidget);
    await h.tapKey('type-help');
    await h.settle();
    expect(find.textContaining('int32 = entier 4 octets'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();

    await _scan(h, '8169');
    expect(h.server.scanRequests.single, containsPair('type', 'all'));
    expect(h.server.scanRequests.single.containsKey('float_mode'), isFalse);

    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(_key('result-0x10008-float64'));
    expect(find.textContaining('float64 (double)'), findsWidgets);
    await tester.tap(_key('result-0x10008-float64'));
    await h.settle();
    await tester.tap(_key('action-write'));
    await h.settle();
    await tester.enterText(_key('write-value'), '12.5');
    await tester.tap(_key('write-submit'));
    await h.pumpWhile(() => h.server.writes.isEmpty);
    expect(h.server.writes.single, containsPair('type', 'float64'));
    expect(h.server.writes.single['addrs'], ['0x10008']);
    // Live reads never use "all" either.
    await h.pumpWhile(() => h.server.readRequests.isEmpty);
    expect(h.server.readRequests.where((r) => r['type'] == 'all'), isEmpty);
    await h.stop();
  });

  testWidgets('one address under several types gives independent rows', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      s.withAll();
      s.resultItems = [
        for (final ty in ['int32', 'int64', 'int16'])
          {'addr': '0x10000', 'value': '8169', 'type': ty},
      ];
    });
    await _attach(h);
    await _scan(h, '8169');
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(_key('result-0x10000-int32'));
    expect(_key('result-0x10000-int64'), findsOneWidget);

    await tester.longPress(_key('result-0x10000-int16'));
    await h.settle();
    expect(tester.widget<ListTile>(_key('result-0x10000-int16')).selected, isTrue);
    expect(tester.widget<ListTile>(_key('result-0x10000-int32')).selected, isFalse);
    expect(tester.widget<ListTile>(_key('result-0x10000-int64')).selected, isFalse);
    await tester.tap(_key('write-selected'));
    await h.settle();
    await tester.enterText(_key('write-value'), '5');
    await tester.tap(_key('write-submit'));
    await h.pumpWhile(() => h.server.writes.isEmpty);
    await h.settle();
    expect(h.server.writes, hasLength(1));
    expect(h.server.writes.single, containsPair('type', 'int16'));
    await h.stop();
  });

  testWidgets('empty next scan shows help, undo and new scan with all', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withAll());
    await _attach(h);
    await tester.tap(find.text('Scan'));
    await h.settle();
    await h.tapKey('type-int32');
    await _scan(h, '100');
    expect(_key('zero-help'), findsNothing);

    Future<void> emptyNext() async {
      await h.enter('value', '55');
      await h.dismissSnack();
      await tester.tap(_key('scan-start'));
      await h.pumpUntil(_key('zero-help'));
      await h.dismissSnack();
    }

    await emptyNext();
    await h.tapKey('zero-undo');
    await h.pumpWhile(() => h.controller.session?.round != 1);
    await h.show(find.textContaining('Tour 1'));
    expect(_key('zero-help'), findsNothing);
    expect(h.controller.session?.count, 250);
    expect(h.server.log, contains('POST /api/v1/scan/undo'));

    await h.settle();
    await emptyNext();
    await h.tapKey('zero-new-all');
    await h.pumpUntil(find.text('Nouveau scan'));
    await h.settle();
    await h.show(_key('type-all'));
    expect(tester.widget<ChoiceChip>(_key('type-all')).selected, isTrue);
    await h.stop();
  });

  void savedEntries(FakeDeckServer s) {
    s.withAll();
    s.watchlists['1145360'] = [
      for (final (id, addr) in [('a', '0x10000'), ('b', '0x10004'), ('c', '0x10008')])
        {'id': id, 'label': id.toUpperCase(), 'type': 'int32', 'addr': addr},
    ];
    s.watchlistUpdated['1145360'] = '2026-12-23T10:00:00Z';
  }

  testWidgets('tap uses one saved address, the banner uses all', (tester) async {
    final h = Harness(tester);
    await h.start(configure: savedEntries);
    await _attach(h);
    await tester.tap(find.text('Suivi'));
    await h.pumpUntil(_key('watch-unresolved-banner'));
    expect(find.textContaining('3 entrées non résolues'), findsOneWidget);

    await tester.tap(find.text('A'));
    await h.settle();
    expect(find.text('A · 0x10000'), findsOneWidget);
    await tester.tap(_key('use-saved-ok'));
    await h.settle();
    expect(_key('unresolved-a'), findsNothing);
    expect(_key('unresolved-b'), findsOneWidget);

    // Cancelling changes nothing.
    await tester.tap(_key('watch-use-all'));
    await h.settle();
    await tester.tap(find.text('Annuler'));
    await h.settle();
    expect(_key('unresolved-b'), findsOneWidget);

    await tester.tap(_key('watch-use-all'));
    await h.settle();
    await tester.tap(find.text('Utiliser les 2 adresses'));
    await h.settle();
    expect(_key('watch-unresolved-banner'), findsNothing);
    expect(_key('unresolved-c'), findsNothing);
    expect(h.server.writes, isEmpty);
    await h.stop();
  });
}
