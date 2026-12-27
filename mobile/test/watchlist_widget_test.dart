// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Watchlists stored on the Deck: one-time migration of the local list, round
// trip with module+offset, resolution through /modules, saved freezes never
// re-applied automatically.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

Future<void> _attachAndScan(Harness h) async {
  final tester = h.tester;
  await tester.tap(find.byKey(const Key('attach')));
  await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
  await h.dismissSnack();
  await tester.tap(find.text('Scan'));
  await h.settle();
  await h.enter('value', '100');
  await h.dismissSnack();
  await tester.tap(find.byKey(const Key('scan-start')));
  await h.pumpUntil(find.byKey(const Key('round-info')));
  await h.dismissSnack();
}

void main() {
  testWidgets('migration of the local list, add from results, freeze saved in the entry',
      (tester) async {
    final h = Harness(tester);
    final legacy = jsonEncode([
      {'addr': '0x10008', 'type': 'int32', 'label': 'Or'}
    ]);
    await h.start(configure: (s) => s.withFreeze(), initialPrefs: {'watch.1145360': legacy});
    await h.pair();

    // The Deck had nothing for this AppID: the local list is uploaded once.
    await h.pumpWhile(() => h.server.watchlistPuts.isEmpty);
    final put = h.server.watchlistPuts.single;
    expect(put['key'], '1145360');
    final migrated = (put['entries'] as List).single as Map;
    expect(migrated['label'], 'Or');
    expect(migrated['addr'], '0x10008');
    expect(migrated['type'], 'int32');
    expect(migrated['id'], isA<String>());
    // Local copy kept as a backup.
    expect(h.controller.prefs.getString('watch.1145360'), legacy);
    expect(h.controller.prefs.getString('watchd.backup.1145360'), isNotNull);

    await _attachAndScan(h);

    // A bare address from an earlier session is not trusted.
    await tester.tap(find.text('Suivi'));
    await h.settle();
    final id = migrated['id'] as String;
    await h.pumpUntil(find.byKey(Key('unresolved-$id')));
    expect(find.text('Liste enregistrée sur le Deck'), findsOneWidget);
    // ...unless the user accepts it for this session.
    await tester.tap(find.byKey(Key('watch-menu-$id')));
    await h.settle();
    await tester.tap(find.text('Utiliser 0x10008 pour cette session'));
    await h.settle();
    await tester.tap(find.byKey(const Key('use-saved-ok')));
    await h.settle();
    expect(find.byKey(Key('unresolved-$id')), findsNothing);
    await h.pumpUntil(find.text('100'));

    // Add from the results: saved with module+offset.
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(find.byKey(const Key('result-0x10004')));
    await tester.tap(find.byKey(const Key('result-0x10004')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-watch')));
    await h.pumpWhile(() => h.server.watchlistPuts.length < 2);
    final added = (h.server.watchlistPuts.last['entries'] as List).last as Map;
    expect(added['module'], 'Hades.exe');
    expect(added['offset'], '0x4');
    expect(added['addr'], '0x10004');
    expect(added['label'], 'Hades.exe+0x4');
    expect(added.containsKey('size'), isFalse);

    // Freeze from the watchlist: remembered in the entry.
    await h.dismissSnack();
    await tester.tap(find.text('Suivi'));
    await h.settle();
    final newId = added['id'] as String;
    expect(find.text('Hades.exe+0x4 · int32'), findsOneWidget);
    await h.pumpWhile(() => find.text('100').evaluate().length < 2);
    await tester.tap(find.byKey(Key('freeze-$newId')));
    await h.pumpUntil(find.text('Gelée à 100'));
    expect(h.server.freezes.values.single['addr'], '0x10004');
    await h.pumpWhile(() => !h.server.watchlistPuts.any((p) =>
        (p['entries'] as List).any((e) => (e as Map)['id'] == newId && e['freeze'] != null)));
    expect(((h.server.watchlists['1145360']!.last)['freeze'] as Map)['value'], '100');

    // Freeze error state from freeze_state.
    h.server.failFreeze('0x10004', 'efault', 3);
    await h.pumpUntil(find.text('Gel en échec : adresse illisible (3/10)'));

    // "Tout dégeler" clears the Deck and the saved values.
    await tester.tap(find.byKey(const Key('unfreeze-all')));
    await h.pumpWhile(() => h.server.freezes.isNotEmpty);
    await h.pumpWhile(() => h.server.watchlists['1145360']!.last['freeze'] != null);
    await h.pumpWhile(() => find.byKey(const Key('unfreeze-all')).evaluate().isNotEmpty);

    // Removing an entry saves the list.
    await tester.tap(find.byKey(Key('watch-menu-$id')));
    await h.settle();
    await tester.tap(find.text('Retirer'));
    await h.pumpWhile(() => h.server.watchlists['1145360']!.length != 1);

    await h.stop();
  });

  testWidgets('Deck list: module+offset resolved, unresolved entry, saved freeze not re-applied',
      (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      s.withFreeze();
      s.memory['0x10010'] = '50';
      s.watchlists['1145360'] = [
        {'id': 'a', 'label': 'Vie', 'type': 'int32', 'module': 'Hades.exe', 'offset': '0x10',
          'freeze': {'value': '999'}},
        {'id': 'b', 'label': 'Mana', 'type': 'int32', 'module': 'Other.dll', 'offset': '0x0'},
      ];
      s.watchlistUpdated['1145360'] = '2026-12-23T10:00:00Z';
    });
    await h.pair();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
    await h.dismissSnack();
    await tester.tap(find.text('Suivi'));
    await h.settle();

    await h.pumpUntil(find.text('50'));
    expect(find.text('Vie'), findsOneWidget);
    expect(find.text('Hades.exe+0x10 · int32'), findsOneWidget);
    expect(find.byKey(const Key('unresolved-b')), findsOneWidget);
    expect(find.byKey(const Key('unresolved-a')), findsNothing);
    // Read at base + offset.
    expect(h.server.readRequests.any((r) => r['addr'] == '0x10010'), isTrue);
    // Nothing was frozen or uploaded on load.
    expect(h.server.freezeRequests, isEmpty);
    expect(h.server.watchlistPuts, isEmpty);

    // "Regeler" is an explicit user action.
    await tester.tap(find.byKey(const Key('refreeze-a')));
    await h.pumpUntil(find.text('Gelée à 999'));
    final item = (h.server.freezeRequests.single['items'] as List).single as Map;
    expect(item['addr'], '0x10010');
    expect(item['value'], '999');

    await h.stop();
  });
}
