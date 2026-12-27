// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// "Garder après un redémarrage" (permanent addresses). The game, its table and
// its values are invented.

import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:redeck_mobile/src/api/models.dart';
import 'package:redeck_mobile/src/api/pointers.dart';
import 'package:redeck_mobile/src/state/watchlist.dart';

import 'support/fake_deck_server.dart';
import 'support/harness.dart';

Finder _key(String k) => find.byKey(Key(k));

const _app = '1145360';
const _labels = ['Or', 'Vie', 'Magie', 'Force', 'Chance'];
const _n = 5;

String _addr(int base, int i) => '0x${(base + i * 8).toRadixString(16)}';

/// Path of value [i]; the first one of each list is the right one.
Map<String, dynamic> _path(int i, {String base = '0x40'}) => {
      'module': 'Hades.exe',
      'offset': base,
      'pointer': ['0x2c', '0x${(0xa68 + i * 8).toRadixString(16)}'],
    };
String _pathKey(int i, {String base = '0x40'}) =>
    'Hades.exe+$base|0x2c,0x${(0xa68 + i * 8).toRadixString(16)}';

/// The game puts its values at [base]; the right paths follow.
void _place(FakeDeckServer s, int base, List<String> values, {bool paths = true}) {
  for (var i = 0; i < _n; i++) {
    s.memory[_addr(base, i)] = values[i];
    if (paths) s.pointerTargets[_pathKey(i)] = _addr(base, i);
  }
  s.onLocate = (_) => [
    {
      'score': 1.0,
      'items': [
        for (var i = 0; i < _n; i++) {'entry': 'e$i', 'addr': _addr(base, i), 'value': values[i]},
      ],
    },
  ];
}

const _v1 = ['8127', '320', '45', '12', '3'];
const _v2 = ['9000', '100', '46', '13', '4'];

Map<String, dynamic> _saved(int i, {bool source = true, String token = 'proc-1', String? freeze}) =>
    {
      'id': 'w$i',
      'label': _labels[i],
      'type': 'float64',
      'addr': _addr(0x900000, i),
      'process_token': token,
      if (source) 'source': {'table': 't0', 'entry': 'e$i'},
      if (freeze != null) 'freeze': {'value': freeze},
    };

void _setup(FakeDeckServer s) {
  s.withPermanentAddresses();
  s.tables[_app] = {
    't0': {
      'name': 'Table inventée',
      'entries': [
        for (var i = 0; i < _n; i++)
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
  s.watchlists[_app] = [for (var i = 0; i < _n; i++) _saved(i)];
  _place(s, 0x900000, _v1);
  for (var i = 0; i < _n; i++) {
    // A second path that only works in the first session.
    s.scanPaths['w$i'] = [_path(i, base: '0x80'), _path(i)];
    s.pointerTargets[_pathKey(i, base: '0x80')] = _addr(0x900000, i);
  }
}

/// A search as stored after step 1, made in process proc-1.
Map<String, dynamic> _search({int rounds = 1, String token = 'proc-1'}) => {
      'id': 's9',
      'rounds': rounds,
      'token': token,
      'targets': [
        for (var i = 0; i < _n; i++)
          {'id': 'w$i', 'label': _labels[i], 'type': 'float64', 'paths': [_path(i)]}
      ],
    };

/// The game was restarted: values elsewhere, old places readable and zero.
void _restart(FakeDeckServer s) {
  s.restartGame(newPid: 4343);
  _place(s, 0x900000, ['0', '0', '0', '0', '0'], paths: false);
  s.pointerTargets.clear();
  _place(s, 0xa00000, _v2);
}

Future<void> _attach(Harness h) async {
  await h.pumpUntil(_key('attach'));
  await h.tester.tap(_key('attach'));
  await h.pumpUntil(_key('detach'));
  await h.settle();
  await h.dismissSnack();
}

Future<void> _watch(Harness h) async {
  await h.tester.tap(find.text('Suivi'));
  await h.settle();
}

Future<void> _ok(Harness h) async {
  await h.tester.tap(find.text('OK'));
  await h.settle();
}

/// Types one number in "Retrouver" and accepts the preview.
Future<void> _locate(Harness h, String label, String value) async {
  await h.pumpUntil(_key('known-entry-0'));
  await h.settle();
  await h.tester.tap(_key('known-entry-0'));
  await h.settle();
  await h.tester.tap(find.text(label).last);
  await h.settle();
  await h.tester.enterText(_key('known-value-0'), value);
  await h.settle();
  await h.tester.tap(_key('locate-search'));
  await h.pumpUntil(_key('locate-use'));
  await h.tester.tap(_key('locate-use'));
}

List<Map<String, dynamic>> _list(Harness h) => h.server.watchlists[_app] ?? [];
List<Map<String, dynamic>> _searches(Harness h) => h.server.searches[_app] ?? [];

void main() {
  testWidgets('from start to end: search, restart, one number, live for ever', (tester) async {
    final h = Harness(tester);
    await h.start(configure: _setup);
    await h.pair();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(_key('keep-offer'));
    final gate = h.server.pointerGate = Completer<void>();
    await tester.tap(_key('keep-offer-go'));
    await h.settle();
    expect(_key('keep-explain'), findsOneWidget);
    expect(find.text('Garder ces 5 valeurs'), findsOneWidget);
    await tester.tap(_key('keep-start'));
    await h.pumpWhile(() => (h.controller.keep.running?.done ?? 0) == 0);
    await h.settle();
    expect(tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value, 0.4);
    expect(_key('keep-offer'), findsNothing);
    final sent = (h.server.pointerScans.single['targets'] as List).cast<Map<String, dynamic>>();
    expect(sent, hasLength(_n));
    expect(sent.first, {'id': 'w0', 'label': 'Or', 'type': 'float64', 'addr': '0x900000'});
    gate.complete();
    h.server.pointerGate = null;
    await h.pumpUntil(_key('keep-step1'));
    await _ok(h);
    expect(find.text('1 redémarrage à faire'), findsOneWidget);

    // Told apart from a real restart, before anything is asked.
    await tester.tap(_key('keep-go-s1'));
    await h.pumpUntil(_key('keep-error'));
    expect(find.text('Le jeu n\'a pas encore été relancé'), findsOneWidget);
    expect(h.server.verifies, isEmpty);
    await _ok(h);

    // Meanwhile: renamed, deleted, added.
    final w = h.controller.watchlist;
    w.rename('w1', 'Points de vie');
    w.setFreezeValue('w0', '9999');
    w.remove('w4');
    await h.pumpWhile(() => _list(h).length != 4 || !w.saved);

    _restart(h.server);
    await h.pumpWhile(() => h.controller.session?.attached == true);
    unawaited(h.controller.refreshGame());
    await h.settle();
    h.server.readRequests.clear();
    // One tap: attaches, asks for one number, finishes.
    await tester.tap(_key('keep-go-s1'));
    await _locate(h, 'Or', '9000');
    await h.pumpUntil(_key('keep-done'));
    expect(find.textContaining('4 valeurs s\'afficheront'), findsOneWidget);
    expect((h.server.verifies.single['targets'] as List), [
      for (var i = 0; i < 4; i++) {'id': 'w$i', 'addr': _addr(0xa00000, i)}
    ]);
    expect(h.server.verifies.single['process_token'], 'proc-4343');
    // One save for all the addresses; identity kept.
    expect(
      h.server.watchlistPuts.where(
        (p) => (p['entries'] as List).any((e) => (e as Map)['module'] != null),
      ),
      hasLength(1),
    );
    expect(_list(h)[1], {
      'id': 'w1',
      'label': 'Points de vie',
      'type': 'float64',
      ..._path(1),
      'source': {'table': 't0', 'entry': 'e1'},
    });
    expect(_list(h)[0]['freeze'], {'value': '9999'});
    expect(_list(h).any((e) => e.containsKey('addr') || e.containsKey('process_token')), isFalse);
    expect(h.server.freezeRequests, isEmpty);
    await _ok(h);
    await h.pumpWhile(() => _searches(h).isNotEmpty);
    await h.pumpUntil(find.text('9000'));
    expect(_key('keep-offer'), findsNothing);

    // The next restart asks nothing.
    h.server.restartGame(newPid: 4444);
    h.server.pointerTargets.clear();
    _place(h.server, 0xb00000, ['777', '78', '79', '80', '81']);
    await h.pumpWhile(() => h.controller.session?.attached == true);
    unawaited(h.controller.refreshGame());
    await h.dismissSnack();
    await tester.tap(find.text('Jeu'));
    await h.settle();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(find.text('777'));
    expect(find.text('78'), findsOneWidget);
    expect(_key('watch-stale-banner'), findsNothing);
    await h.stop();
  });

  testWidgets('app closed between the steps, game closed, then a value without a path', (
    tester,
  ) async {
    final h = Harness(tester);
    await h.start(
      configure: (s) {
        _setup(s);
        final x = _search();
        ((x['targets'] as List)[3] as Map)['paths'] = [
          _path(3, base: '0x80'),
        ]; // Lost at the restart.
        s.searches[_app] = [x];
        _restart(s);
      },
      initialPrefs: {'keep.key': _app},
    );
    final game = h.server.game;
    h.server.game = null;
    await tester.enterText(_key('pair-url'), h.server.pairingUrl);
    await tester.tap(_key('pair-submit'));
    await h.pumpWhile(() => h.controller.keep.items.isEmpty);
    await _watch(h);
    // The pending restart stays visible while the game is closed.
    expect(_key('keep-card-s9'), findsOneWidget);
    expect(find.textContaining('Or, Vie, Magie'), findsOneWidget);
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-no-game'));
    await _ok(h);

    h.server.game = game;
    await tester.tap(_key('keep-go-s9'));
    await _locate(h, 'Vie', '100');
    await h.pumpUntil(_key('keep-done'));
    expect(find.textContaining('Pas d\'adresse permanente trouvée pour : Force'), findsOneWidget);
    expect(_list(h).where((e) => e.containsKey('module')), hasLength(4));
    expect(_list(h)[3], containsPair('addr', _addr(0xa00000, 3)));
    await _ok(h);
    await h.pumpWhile(() => _searches(h).isNotEmpty);
    expect(_key('keep-offer'), findsNothing); // Not suggested again.
    await h.stop();
  });

  testWidgets('a failed save loses nothing, here or after closing the app', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      s.searches[_app] = [_search()];
      _restart(s);
    });
    await h.pair();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(find.text('Étape 2 sur 2'));
    expect(_key('watch-stale-banner'), findsNothing); // One button, not two.
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('known-entry-0'));
    // Leaving changes nothing.
    await tester.tap(find.byType(BackButton));
    await h.settle();
    expect(h.server.verifies, isEmpty);
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('known-entry-0'));
    final before = _list(h);
    h.server.failWatchlistPuts = true;
    await _locate(h, 'Or', '9000');
    await h.pumpUntil(_key('keep-done'));
    expect(find.textContaining('Pas encore enregistré'), findsWidgets);
    expect(_list(h), before);
    await _ok(h);
    expect(_searches(h), hasLength(1));
    h.server.failWatchlistPuts = false;
    await tester.tap(_key('watch-sync-retry'));
    await h.pumpWhile(() => !_list(h).every((e) => e.containsKey('module')));
    await h.pumpWhile(() => _searches(h).isNotEmpty);
    await h.stop();
  });

  testWidgets('checked but not saved when the app was closed: finishes alone', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      _restart(s);
      s.searches[_app] = [_search(rounds: 2, token: 'proc-4343')];
      s.watchlists[_app] = [
        for (var i = 0; i < _n; i++) {..._saved(i, token: 'proc-4343'), 'addr': _addr(0xa00000, i)}
      ];
    });
    await h.pair();
    await _attach(h);
    await _watch(h);
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-done'));
    expect(h.server.verifies, isEmpty);
    expect(_list(h).every((e) => e.containsKey('module')), isTrue);
    await _ok(h);
    await h.pumpWhile(() => _searches(h).isNotEmpty);
    await h.stop();
  });

  testWidgets('wrong places, or a restart meanwhile: the search and the list are kept', (
    tester,
  ) async {
    final h = Harness(tester);
    await h.start(
      configure: (s) {
        _setup(s);
        _restart(s);
        s.searches[_app] = [_search()];
        // Found again in this process, but not where the values really are.
        s.watchlists[_app] = [for (var i = 0; i < _n; i++) _saved(i, token: 'proc-4343')];
      },
    );
    await h.pair();
    await _attach(h);
    await _watch(h);
    final before = _list(h);
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-error'));
    expect(find.textContaining('Aucune valeur n\'est à la place attendue'), findsOneWidget);
    await _ok(h);
    expect(_list(h), before);
    expect(
      ((_searches(h).single as Map)['targets'] as List).every(
        (t) => ((t as Map)['paths'] as List).length == 1,
      ),
      isTrue,
    );

    h.server.nextPointerError = (409, 'process_changed');
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-error'));
    expect(find.textContaining('Le jeu a redémarré entre-temps'), findsOneWidget);
    await _ok(h);
    expect(_list(h), before);

    // The right places, then it works.
    for (var i = 0; i < _n; i++) {
      h.controller.watchlist.relocateEntry('w$i', _addr(0xa00000, i));
    }
    await h.settle();
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-done'));
    expect(_list(h).every((e) => e.containsKey('module')), isTrue);
    await _ok(h);
    await h.stop();
  });

  testWidgets('found by hand: scan, then "C\'est …"; the others can wait', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      s.watchlists[_app] = [_saved(0, source: false), _saved(1, source: false)];
      s.searches[_app] = [_search()];
      _restart(s);
    });
    await h.pair();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(_key('keep-go-s9'));
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-scan'));
    expect(find.textContaining('Or (float64 (double))'), findsOneWidget);
    await tester.tap(_key('keep-scan-go'));
    await h.settle();
    expect(h.controller.tabIndex, 1);

    h.server.resultItems = [
      {'addr': _addr(0xa00000, 0), 'value': '9000'},
      {'addr': _addr(0xa00000, 1), 'value': '100'},
    ];
    unawaited(h.controller.firstScan(type: 'float64', comparison: 'exact', value: '9000'));
    await h.pumpWhile(() => h.server.round == 0 || h.controller.scan != null);
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(_key('result-0xa00000'));
    await h.dismissSnack();
    await tester.tap(_key('result-0xa00000'));
    await h.settle();
    expect(_key('action-keep-w1'), findsOneWidget);
    await tester.tap(_key('action-keep-w0'));
    await h.settle();
    expect(find.textContaining('Il en reste 1'), findsOneWidget);
    expect(h.server.verifies, isEmpty);

    // Finishing without the other one: it takes another restart.
    await _watch(h);
    await tester.tap(_key('keep-go-s9'));
    await h.pumpUntil(_key('keep-partial'));
    await tester.tap(_key('keep-partial-ok'));
    await h.pumpUntil(_key('keep-done'));
    await _ok(h);
    expect(_list(h)[0], containsPair('module', 'Hades.exe'));
    expect(_list(h)[1], containsPair('addr', _addr(0x900000, 1)));
    await h.pumpUntil(find.text('1 redémarrage à faire'));
    expect(_searches(h), hasLength(1));

    // Giving up asks first, and leaves the watchlist alone.
    await tester.tap(_key('keep-close'));
    await h.settle();
    await tester.tap(_key('keep-abandon-ok'));
    await h.pumpWhile(() => _searches(h).isNotEmpty);
    expect(_list(h), hasLength(2));
    await h.stop();
  });

  testWidgets('step 1: cancel, errors, no path at all, an end missed while offline', (
    tester,
  ) async {
    final h = Harness(tester);
    await h.start(configure: _setup);
    await h.pair();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(_key('keep-offer'));
    Future<void> start() async {
      await tester.tap(_key('keep-offer-go'));
      await h.settle();
      await tester.tap(_key('keep-start'));
    }

    h.server.pointerGate = Completer<void>();
    await start();
    await h.pumpUntil(_key('keep-running'));
    await h.settle();
    await tester.tap(_key('keep-cancel'));
    await h.pumpWhile(() => _key('keep-running').evaluate().isNotEmpty);
    expect(_searches(h), isEmpty);
    h.server.pointerGate!.complete();
    h.server.pointerGate = null;
    await h.settle();

    h.server.nextPointerError = (409, 'scan_running');
    await start();
    await h.pumpUntil(_key('keep-error'));
    expect(find.textContaining('Une recherche est déjà en cours'), findsOneWidget);
    await _ok(h);
    h.server.pointerScanError = 'too_large';
    await start();
    await h.pumpUntil(_key('keep-error'));
    expect(find.textContaining('too_large'), findsNothing);
    await _ok(h);

    // The connection drops, the search ends meanwhile.
    final gate = h.server.pointerGate = Completer<void>();
    await start();
    await h.pumpUntil(_key('keep-running'));
    await h.settle();
    await tester.runAsync(() async {
      await h.server.dropSockets();
      gate.complete();
    });
    h.server.pointerGate = null;
    await h.pumpUntil(_key('keep-step1'));
    await _ok(h);
    await tester.tap(_key('keep-close'));
    await h.settle();
    await tester.tap(_key('keep-abandon-ok'));
    await h.pumpUntil(_key('keep-offer'));

    h.server.scanPaths = {};
    await start();
    await h.pumpUntil(_key('keep-none'));
    await _ok(h);
    await h.pumpWhile(() => _searches(h).isNotEmpty);
    expect(_key('keep-offer'), findsNothing);
    // Still possible on demand, for one entry or the whole table.
    await tester.tap(_key('watch-menu-w0'));
    await h.settle();
    expect(find.text('Garder après un redémarrage'), findsOneWidget);
    await h.stop();
  });

  testWidgets('permanent values: freeze by path; lost: message and Retrouver, no zero', (
    tester,
  ) async {
    final h = Harness(tester);
    await h.start(
      configure: (s) {
        _setup(s);
        s.watchlists[_app] = [
          {
            'id': 'w0',
            'label': 'Or',
            'type': 'float64',
            ..._path(0),
            'source': {'table': 't0', 'entry': 'e0'},
          },
        ];
      },
    );
    await h.pair();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(find.text('8127'));
    await tester.tap(_key('freeze-w0'));
    await h.pumpUntil(find.text('Gelée à 8127'));
    final item = ((h.server.freezeRequests.single['items'] as List).single as Map)
        .cast<String, dynamic>();
    expect(item, {..._path(0), 'type': 'float64', 'value': '8127'});
    // The Deck follows the value; the row still knows its freeze.
    final f = h.server.freezes.values.single;
    f['addr'] = '0xc00000';
    f['last_error'] = 'unresolved';
    f['failures'] = 2;
    h.server.pointerTargets[_pathKey(0)] = '0xc00000';
    h.server.memory['0xc00000'] = '8127';
    h.server.broadcastFreezeState();
    await h.pumpUntil(find.textContaining('introuvable pour le moment (2/10)'));
    await tester.tap(_key('freeze-w0'));
    await h.pumpWhile(() => h.server.freezes.isNotEmpty);

    // From the write sheet too.
    await h.dismissSnack();
    await tester.tap(find.text('Or'));
    await h.settle();
    await tester.enterText(_key('write-value'), '5');
    await tester.tap(_key('write-freeze'));
    await tester.pump();
    await tester.tap(_key('write-submit'));
    await h.pumpWhile(() => h.server.freezeRequests.length < 2);
    final again = ((h.server.freezeRequests.last['items'] as List).single as Map)
        .cast<String, dynamic>();
    expect(again, {..._path(0), 'type': 'float64', 'value': '5'});
    await h.settle();
    await tester.tap(_key('freeze-w0'));
    await h.pumpWhile(() => h.server.freezes.isNotEmpty);
    await h.dismissSnack();

    // Another version of the game.
    h.server.pointerTargets.clear();
    await h.pumpUntil(_key('lost-w0'));
    expect(find.text('—'), findsOneWidget);
    expect(find.text('0'), findsNothing);
    expect(tester.widget<IconButton>(_key('freeze-w0')).onPressed, isNull);
    await tester.tap(_key('lost-find-w0'));
    await _locate(h, 'Or', '8127');
    await h.pumpWhile(() => _list(h).single['addr'] != '0x900000');
    expect(_list(h).single.containsKey('pointer'), isFalse);
    await h.pumpUntil(_key('keep-offer')); // Can be kept again.
    await h.stop();
  });

  testWidgets('finding values that are permanent already keeps them so', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      s.watchlists[_app] = [
        {
          'id': 'w0',
          'label': 'Or',
          'type': 'float64',
          ..._path(0),
          'source': {'table': 't0', 'entry': 'e0'},
        },
        _saved(1, token: 'proc-0'),
      ];
    });
    await h.pair();
    await _attach(h);
    await _watch(h);
    await tester.tap(_key('stale-find'));
    await _locate(h, 'Or', '8127');
    await h.pumpWhile(() => _list(h)[1]['process_token'] != 'proc-1');
    expect(_list(h)[0], containsPair('pointer', _path(0)['pointer']));
    await h.stop();
  });

  testWidgets('older Deck: nothing is offered or asked', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      s.withTables();
    });
    await h.pair();
    await _attach(h);
    await _watch(h);
    await h.pumpUntil(find.text('8127'));
    expect(_key('keep-offer'), findsNothing);
    await tester.tap(_key('watch-menu-w0'));
    await h.settle();
    expect(find.text('Garder après un redémarrage'), findsNothing);
    expect(h.server.log.where((l) => l.contains('/pointers/')), isEmpty);
    await h.stop();
  });

  testWidgets('English, small screen, large text: nothing overflows', (tester) async {
    final h = Harness(tester);
    await h.start(
        locale: const Locale('en'),
        configure: (s) {
          _setup(s);
          s.searches[_app] = [_search()];
        });
    await h.pair();
    await _attach(h);
    tester.view.physicalSize = const Size(720, 1280);
    tester.view.devicePixelRatio = 2;
    tester.platformDispatcher.textScaleFactorTestValue = 1.3;
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await h.settle();
    await tester.tap(find.text('Watchlist'));
    await h.pumpUntil(find.text('1 restart to do'));
    await tester.tap(_key('keep-close'));
    await h.settle();
    await tester.tap(_key('keep-abandon-ok'));
    await h.pumpUntil(_key('keep-offer-go'));
    await tester.tap(_key('keep-offer-go'));
    await h.settle();
    expect(find.text('Keep these 5 values'), findsOneWidget);
    await h.stop();
  });

  test('a value inside the program itself has a path without steps', () {
    final p = KeepPath.fromJson({'module': 'Jeu.exe', 'offset': '0x40', 'addr': '0x10040'})!;
    expect(p.pointer, isEmpty);
    final e = WatchEntry.fromJson(_saved(0, freeze: '5'))!.permanent(p);
    expect(e.toJson(), {
      'id': 'w0',
      'label': 'Or',
      'type': 'float64',
      'module': 'Jeu.exe',
      'offset': '0x40',
      'freeze': {'value': '5'},
      'source': {'table': 't0', 'entry': 'e0'},
    });
    expect(KeepPath.fromJson({'module': 'Jeu.exe', 'offset': 'x'}), isNull);
  });

  test('freeze requests carry the path, never its address', () {
    const r = FreezeRequest(
      addr: '0x1',
      type: 'int32',
      value: '5',
      module: 'Jeu.exe',
      offset: '0x40',
      pointer: ['0x8'],
    );
    expect(r.toJson(), {
      'module': 'Jeu.exe',
      'offset': '0x40',
      'pointer': ['0x8'],
      'type': 'int32',
      'value': '5',
    });
    final f = FreezeItem.fromJson({
      'id': 'f1',
      'addr': null,
      'module': 'jeu.exe',
      'offset': '0x040',
      'pointer': ['0x08'],
    })!;
    expect(f.follows('Jeu.exe', '0x40', ['0x8']), isTrue);
    expect(f.follows('Jeu.exe', '0x40', ['0x9']), isFalse);
    expect(f.follows(null, null, const []), isFalse);
  });
}
