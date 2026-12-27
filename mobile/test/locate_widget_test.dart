// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// "Retrouver les valeurs" and watch entries of a previous game session. Every
// table here is invented.

import 'dart:async';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:redeck_mobile/src/api/api_client.dart';
import 'package:redeck_mobile/src/api/api_error.dart';
import 'package:redeck_mobile/src/pairing/pairing.dart';
import 'package:redeck_mobile/src/state/watchlist.dart';

import 'support/fake_deck_server.dart';
import 'support/harness.dart';

Finder _key(String k) => find.byKey(Key(k));

const _app = '1145360';
const _labels = ['Or', 'Vie', 'Magie', 'Force', 'Chance'];

/// Block of the player: one float64 every 8 bytes.
List<Map<String, dynamic>> _block(int base, List<String> values) => [
      for (var i = 0; i < _labels.length; i++)
        {'entry': 'e$i', 'addr': '0x${(base + i * 8).toRadixString(16)}', 'value': values[i]}
    ];

void _place(FakeDeckServer s, int base, List<String> values) {
  for (final i in _block(base, values)) {
    s.memory[i['addr'] as String] = i['value'] as String;
  }
}

const _values = ['8127', '320', '45', '12', '3'];

void _table(FakeDeckServer s) {
  s.withTables();
  s.tables[_app] = {
    't0': {
      'name': 'Table inventée',
      'entries': [
        {'id': 'p1', 'label': 'Invincible', 'kind': 'patch'},
        for (var i = 0; i < _labels.length; i++)
          {'id': 'e$i', 'label': _labels[i], 'kind': 'value', 'type': 'float64',
            'address': {
              'symbol': 'joueur',
              'offset': '0x0',
              'pointer': ['0x${(i * 8).toRadixString(16)}'],
            },
          },
      ],
    },
  };
  _place(s, 0x900000, _values);
  s.onLocate = (_) => [
        {'score': 1.0, 'items': _block(0x900000, _values)}
      ];
}

Map<String, dynamic> _saved(
  int i, {
  String? token = 'proc-old',
  bool source = true,
  String? freeze,
}) => {
  'id': 'w$i',
  'label': _labels[i],
  'type': 'float64',
  'addr': '0x${(0x700000 + i * 8).toRadixString(16)}',
  'process_token': ?token,
  if (source) 'source': {'table': 't0', 'entry': 'e$i'},
  if (freeze != null) 'freeze': {'value': freeze},
};

Future<void> _attach(Harness h) async {
  await h.pair();
  await _reattach(h);
}

Future<void> _reattach(Harness h) async {
  await h.pumpUntil(_key('attach'));
  await h.tester.tap(_key('attach'));
  await h.pumpUntil(_key('detach'));
  await h.settle();
  await h.dismissSnack();
}

Future<void> _choose(Harness h, int row, String label) async {
  await h.tester.tap(_key('known-entry-$row'));
  await h.settle();
  await h.tester.tap(find.text(label).last);
  await h.settle();
}

Future<void> _search(Harness h) async {
  await h.settle(); // An edit brings the button back.
  await h.tester.tap(_key('locate-search'));
  await h.settle();
}

List<Map<String, dynamic>> _list(Harness h) => h.server.watchlists[_app] ?? [];

void main() {
  testWidgets('find by one value, add all, restart the game, find again in place', (tester) async {
    final h = Harness(tester);
    await h.start(configure: _table);
    await _attach(h);
    await tester.tap(find.text('Cheats'));
    await h.pumpUntil(_key('table-t0'));
    await tester.tap(_key('table-t0'));
    await h.pumpUntil(_key('locate-joueur'));
    await h.settle();
    await tester.tap(_key('locate-joueur'));
    await h.settle();

    // Nothing is sent without a choice and a number.
    await _search(h);
    expect(find.text('Choisissez une valeur.'), findsOneWidget);
    await _choose(h, 0, 'Or');
    await tester.enterText(_key('known-value-0'), '8\u202f127'); // As games write it.
    await _search(h);
    await h.pumpUntil(_key('locate-preview'));
    expect(h.server.locateRequests.single, {
      'symbol': 'joueur',
      'known': [
        {'entry': 'e0', 'value': '8127'}
      ],
    });
    expect(tester.widget<Text>(_key('preview-e1')).data, '320');
    expect(find.text('Ajouter les 5 valeurs au suivi'), findsOneWidget);

    await tester.tap(_key('locate-use'));
    await h.pumpWhile(() => _list(h).length != 5);
    await h.settle();
    expect(h.controller.tabIndex, 3);
    expect(_list(h).first, containsPair('process_token', 'proc-1'));
    expect(_list(h).first, containsPair('source', {'table': 't0', 'entry': 'e0'}));
    expect(_list(h).first, containsPair('addr', '0x900000'));
    await h.pumpUntil(find.text('8127'));
    await h.dismissSnack();

    // The user renames and freezes; then the game restarts.
    final before = _list(h).map((e) => e['id']).toList();
    h.controller.watchlist.rename(before[1] as String, 'Points de vie');
    await tester.tap(_key('freeze-${before[1]}'));
    await h.pumpWhile(() => _list(h)[1]['freeze'] == null);
    await h.settle();
    await h.dismissSnack();
    final writesBefore = h.server.freezeRequests.length;
    h.server.restartGame(newPid: 4343);
    // Old addresses are readable and hold unrelated zeros.
    _place(h.server, 0x900000, ['0', '0', '0', '0', '0']);
    const now = ['9000', '100', '45', '12', '3'];
    _place(h.server, 0xa00000, now);
    h.server.onLocate = (_) => [
          {'score': 1.0, 'items': _block(0xa00000, now)}
        ];
    await h.pumpWhile(() => h.controller.session?.attached == true);
    unawaited(h.controller.refreshGame());
    await tester.tap(find.text('Jeu'));
    await h.settle();
    await _reattach(h);
    h.server.readRequests.clear();
    await tester.tap(find.text('Suivi'));
    await h.pumpUntil(_key('watch-stale-banner'));
    await h.settle(iterations: 30);
    expect(find.text('Partie précédente'), findsAtLeast(4)); // Banner and visible rows.
    expect(h.controller.watchlist.items.every(h.controller.watchlist.isStale), isTrue);
    expect(find.text('0'), findsNothing);
    expect(h.server.readRequests, isEmpty);
    expect(tester.widget<IconButton>(_key('freeze-${before[0]}')).onPressed, isNull);

    await tester.tap(_key('stale-find'));
    await h.pumpUntil(_key('known-entry-0'));
    await h.settle();
    await _choose(h, 0, 'Vie');
    await tester.enterText(_key('known-value-0'), '100');
    await _search(h);
    await h.pumpUntil(_key('locate-use'));
    expect(find.text('Utiliser ces 5 valeurs'), findsOneWidget);
    await tester.tap(_key('locate-use'));
    await h.pumpWhile(() => _list(h).any((e) => e['process_token'] != 'proc-4343'));
    await h.pumpUntil(find.text('9000'));
    expect(_key('watch-stale-banner'), findsNothing);
    expect(_list(h).map((e) => e['id']), before);
    expect(_list(h)[1]['label'], 'Points de vie');
    expect(_list(h)[1]['addr'], '0xa00008');
    expect((_list(h)[1]['freeze'] as Map)['value'], '320');
    // The freeze is offered again, never re-enabled.
    expect(h.server.freezeRequests, hasLength(writesBefore));
    expect(h.server.freezes, isEmpty);
    expect(find.text('Regeler à 320'), findsOneWidget);
    await h.stop();
  });

  testWidgets('one sensible place among copies is proposed at once', (tester) async {
    final h = Harness(tester);
    await h.start(configure: _table);
    await _attach(h);
    h.server.onLocate = (_) => [
          {'score': 1.0, 'items': _block(0x900000, _values)},
          {
            'score': 0.45,
            'items': _block(0x910000, const ['8127', '1.17e-315', '0', '1', '2.5e-315']),
          },
        ];
    await tester.tap(find.text('Cheats'));
    await h.pumpUntil(_key('table-t0'));
    await tester.tap(_key('table-t0'));
    await h.pumpUntil(_key('locate-joueur'));
    await h.settle();
    await tester.tap(_key('locate-joueur'));
    await h.settle();
    await _choose(h, 0, 'Or');
    await tester.enterText(_key('known-value-0'), '8127');
    await _search(h);
    await h.pumpUntil(_key('locate-preview'));
    expect(find.textContaining('Trouvé'), findsOneWidget);
    expect(_key('known-entry-1'), findsNothing);
    // The other places stay reachable.
    await tester.ensureVisible(_key('locate-back'));
    await tester.tap(_key('locate-back'));
    await h.settle();
    expect(_key('candidate-1'), findsOneWidget);
    await h.stop();
  });

  testWidgets('several places: second value or pick; nothing found; errors', (tester) async {
    final h = Harness(tester);
    await h.start(configure: _table);
    await _attach(h);
    const other = ['8127', '1', '1', '1', '1'];
    h.server.onLocate = (b) => [
          {'score': 1.0, 'items': _block(0x900000, _values)},
          if ((b['known'] as List).length == 1) {'score': 0.8, 'items': _block(0x910000, other)},
        ];
    await tester.tap(find.text('Cheats'));
    await h.pumpUntil(_key('table-t0'));
    await tester.tap(_key('table-t0'));
    await h.pumpUntil(_key('locate-joueur'));
    await h.settle();
    await tester.tap(_key('locate-joueur'));
    await h.settle();
    await _choose(h, 0, 'Or');
    await tester.enterText(_key('known-value-0'), '8127');
    await _search(h);
    await h.pumpUntil(_key('locate-many'));
    expect(find.textContaining('Ajoutez une deuxième valeur'), findsOneWidget);

    // Picking by eye shows the preview, and it can be left again.
    await tester.ensureVisible(_key('candidate-1'));
    await tester.tap(_key('candidate-1'));
    await h.settle();
    expect(tester.widget<Text>(_key('preview-e1')).data, '1');
    await tester.ensureVisible(_key('locate-back'));
    await tester.tap(_key('locate-back'));
    await h.settle();

    // The second row is ready; the same value twice is refused.
    await tester.ensureVisible(_key('known-entry-1'));
    await _choose(h, 1, 'Or');
    await tester.enterText(_key('known-value-1'), '320');
    await _search(h);
    expect(find.text('Cette valeur est déjà choisie.'), findsWidgets);
    await _choose(h, 1, 'Vie');
    await _search(h);
    await h.pumpUntil(_key('locate-preview'));
    expect(h.server.locateRequests.last['known'], hasLength(2));

    h.server.onLocate = (_) => [];
    await tester.enterText(_key('known-value-1'), '321');
    await _search(h);
    await h.pumpUntil(_key('locate-none'));

    h.server.nextTableError = (409, 'scan_running', {});
    await _search(h);
    await h.pumpUntil(_key('locate-error'));
    expect(find.textContaining('Une recherche est déjà en cours'), findsOneWidget);
    expect(find.textContaining('scan_running'), findsNothing);

    h.server.nextTableError = (409, 'scan_running', {'reason': 'locate_running'});
    await _search(h);
    await h.pumpUntil(find.textContaining('cherche déjà des valeurs'));
    h.server.nextTableError = (504, 'timeout', {});
    await _search(h);
    await h.pumpUntil(find.textContaining('La recherche a pris trop de temps'));

    // Leaving stops the search on the Deck.
    h.server.locateGate = Completer<void>();
    await _search(h);
    expect(_key('locate-cancel'), findsOneWidget);
    final n = h.server.locateRequests.length;
    await tester.tap(_key('locate-cancel'));
    await h.pumpUntil(_key('locate-search'));
    expect(_key('locate-error'), findsNothing);
    expect(h.server.locateRequests, hasLength(n));
    h.server.locateGate!.complete();
    h.server.locateGate = null;

    // A game restarted under the preview: nothing is stored.
    h.server.onLocate = (_) => [
          {'score': 1.0, 'items': _block(0x900000, _values)}
        ];
    await _search(h);
    await h.pumpUntil(_key('locate-use'));
    h.server.processToken = 'proc-2';
    h.server.broadcast({'type': 'session', 'pid': 4242, 'session': h.server.session});
    await h.pumpWhile(() => h.controller.sessionId != 'proc-2');
    await tester.tap(_key('locate-use'));
    await h.pumpUntil(_key('locate-error'));
    expect(find.textContaining('Le jeu a été relancé'), findsOneWidget);
    expect(_list(h), isEmpty);
    await h.stop();
  });

  testWidgets('stale entries: no read, write or freeze by any path', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _table(s);
      s.memory.addAll({
        for (var i = 0; i < 3; i++) '0x${(0x700000 + i * 8).toRadixString(16)}': '0',
      });
      s.memory['0x10010'] = '50';
      s.watchlists[_app] = [
        {'id': 'm', 'label': 'Module', 'type': 'int32', 'module': 'Hades.exe', 'offset': '0x10'},
        _saved(0, freeze: '5'),
        _saved(1, token: null, source: false), // Saved by app 0.5.
        _saved(2, token: 'proc-1'),
      ];
    });
    await _attach(h);
    await tester.tap(find.text('Suivi'));
    await h.pumpUntil(find.text('50')); // module+offset is never stale.
    await h.settle(iterations: 20);
    expect(_key('stale-w0'), findsOneWidget);
    expect(_key('stale-w1'), findsOneWidget);
    expect(_key('stale-w2'), findsNothing);
    expect(_key('stale-m'), findsNothing);
    expect(_key('watch-unresolved-banner'), findsNothing);
    expect({for (final r in h.server.readRequests) r['addr']}, {'0x700010', '0x10010'});
    expect(_key('refreeze-w0'), findsNothing);
    expect(tester.widget<IconButton>(_key('freeze-w0')).onPressed, isNull);

    // Not even on the user's word (unlike with an older Deck).
    final w = h.controller.watchlist;
    w.useSavedAddresses(['w0', 'w1']);
    expect(w.addressOf(w.byId('w0')!), isNull);
    expect(w.readItem(w.byId('w1')!), isNull);

    await tester.drag(find.text('Module'), const Offset(0, -250));
    await h.settle();
    await tester.tap(find.text('Vie'));
    await h.settle();
    expect(_key('stale-dialog'), findsOneWidget);
    expect(_key('write-value'), findsNothing);
    await tester.tap(find.text('OK'));
    await h.settle();

    // A write sheet left open across a restart sends nothing.
    await tester.tap(find.text('Magie'));
    await h.settle();
    await tester.enterText(_key('write-value'), '7');
    h.server.processToken = 'proc-2';
    h.server.broadcast({'type': 'session', 'pid': 4242, 'session': h.server.session});
    await h.pumpUntil(_key('stale-w2'));
    await tester.tap(_key('write-submit'));
    await h.settle();
    expect(find.textContaining('Rien n\'a été envoyé'), findsOneWidget);
    await tester.tap(_key('write-freeze'));
    await tester.pump();
    await tester.tap(_key('write-submit'));
    await h.settle();
    expect(h.server.writes, isEmpty);
    expect(h.server.freezeRequests, isEmpty);
    await tester.tapAt(const Offset(20, 60));
    await h.settle();
    await h.dismissSnack();

    await tester.drag(find.text('Magie'), const Offset(0, 400));
    await h.settle();
    // Entries without a table can be removed together.
    await tester.tap(_key('stale-remove'));
    await h.settle();
    await tester.tap(_key('stale-remove-ok'));
    await h.pumpWhile(() => _list(h).length != 3);
    expect(_list(h).map((e) => e['id']), ['m', 'w0', 'w2']);

    // The table is gone: said in plain words.
    h.server.tables[_app]!.clear();
    await tester.tap(_key('stale-find'));
    await h.pumpUntil(_key('table-error'));
    expect(find.textContaining('n\'est plus sur le Deck'), findsOneWidget);
    await h.stop();
  });

  testWidgets('English, small screen, large text: nothing overflows', (tester) async {
    final h = Harness(tester);
    await h.start(configure: _table, locale: const Locale('en'));
    await _attach(h);
    tester.view.physicalSize = const Size(720, 1280);
    tester.view.devicePixelRatio = 2;
    tester.platformDispatcher.textScaleFactorTestValue = 1.3;
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await h.settle();
    await tester.tap(find.text('Cheats'));
    await h.pumpUntil(_key('table-t0'));
    await tester.tap(_key('table-t0'));
    await h.pumpUntil(_key('locate-joueur'));
    await h.settle();
    await tester.tap(_key('locate-joueur'));
    await h.settle();
    await _choose(h, 0, 'Or');
    await tester.enterText(_key('known-value-0'), '8127');
    await _search(h);
    await h.pumpUntil(_key('locate-use'));
    await tester.tap(_key('locate-use'));
    await h.pumpWhile(() => _list(h).length != 5);
    h.server.processToken = 'proc-2';
    h.server.broadcast({'type': 'session', 'pid': 4242, 'session': h.server.session});
    await h.pumpUntil(_key('stale-find'));
    expect(find.text('Previous session'), findsWidgets);
    await h.stop();
  });

  test('cancelling a search closes the connection', () async {
    final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    final received = Completer<void>(), closed = Completer<void>();
    server.listen((s) => s.listen((_) {
          if (!received.isCompleted) received.complete();
        }, onDone: closed.complete, onError: (_) {}));
    final pairing =
        parsePairingUrl('redeck://pair?v=1&h=127.0.0.1&p=${server.port}&t=${testToken()}&s=http');
    final api = ApiClient(pairing);
    final cancel = RequestCancel();
    final answer = expectLater(
        api.locate('1', 't', symbol: 's', known: [(entry: 'e', value: '1')], cancel: cancel),
        throwsA(isA<ApiException>()));
    await received.future;
    cancel.cancel();
    await answer;
    await closed.future.timeout(const Duration(seconds: 5));
    api.close();
    await server.close();
  });

  test('an older Deck gets no pointer, process_token or source', () {
    final e = WatchEntry.fromJson(_saved(0))!;
    expect(e.toJson()['source'], {'table': 't0', 'entry': 'e0'});
    expect(e.toJson()['process_token'], 'proc-old');
    expect(e.toJson(pointers: false).keys, {'id', 'label', 'type', 'addr'});
  });

  testWidgets('old entries without source are recognized by label and type', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _table(s);
      s.watchlists[_app] = [
        _saved(0, token: null, source: false, freeze: '5'),
        {..._saved(1), 'source': {'table': 'gone', 'entry': 'zz'}},
        {..._saved(2, token: null, source: false), 'label': 'Autre'},
      ];
    });
    await _attach(h);
    final w = h.controller.watchlist;
    await h.pumpWhile(() => w.items.length != 3 || h.controller.tables.items == null);
    final r = w.applyLocated('t0', [
      for (var i = 0; i < 3; i++)
        (
          entry: 'e$i',
          label: _labels[i],
          type: 'float64',
          size: null,
          addr: '0x${(0x900000 + i * 8).toRadixString(16)}',
        ),
    ], addMissing: true, knownTables: {'t0'});
    expect((r.updated, r.added, r.skipped), (2, 1, 0));
    expect(w.byId('w0')!.addr, '0x900000');
    expect(w.byId('w0')!.freezeValue, '5');
    expect(w.byId('w1')!.source!.table, 't0');
    expect(w.isStale(w.byId('w2')!), isTrue);
    await h.settle();

    // A daemon updated from an older one does not trust a PID either.
    expect(() => h.controller.checkSession('pid:4242'), throwsA(isA<ApiException>()));
    await h.stop();
  });
}
