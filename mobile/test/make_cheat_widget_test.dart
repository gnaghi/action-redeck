// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// "Créer un cheat". The game and its values are invented.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:redeck_mobile/src/api/cheats.dart';

import 'support/fake_deck_server.dart';
import 'support/harness.dart';

Finder _key(String k) => find.byKey(Key(k));

const _app = '1145360';
const _all = ['block', 'no_decrease', 'no_increase', 'set', 'multiply'];

Map<String, dynamic> _writer(
  String id, {
  int ups = 0,
  int downs = 0,
  int? shared,
  List<String> effects = _all,
  String? reason,
}) => {
  'id': id,
  'hits': ups + downs + 1,
  'module': 'Hades.exe',
  'offset': '0x1234',
  'ups': ups,
  'downs': downs,
  'last': ups + downs == 0 ? null : {'from': '120', 'to': ups > 0 ? '130' : '95'},
  'shared': shared,
  'effects': effects,
  'reason': ?reason,
};

void _setup(FakeDeckServer s) {
  s.withMakeCheats();
  s.memory['0x5000'] = '120';
  s.watchlists[_app] = [
    {'id': 'w0', 'label': 'Vie', 'type': 'int32', 'addr': '0x5000', 'process_token': 'proc-1'},
  ];
}

Future<void> _open(Harness h) async {
  await h.start(configure: _setup);
  await h.pair();
  await h.pumpUntil(_key('attach'));
  await h.tester.tap(_key('attach'));
  await h.pumpUntil(_key('detach'));
  await h.settle();
  await h.dismissSnack();
  await h.tester.tap(find.text('Suivi'));
  await h.settle();
}

Future<void> _start(Harness h) async {
  await h.tester.tap(_key('watch-menu-w0'));
  await h.settle();
  await h.tester.tap(_key('watch-make-cheat'));
}

/// Scrolls the list of the sheet until [f] is on screen; its button always is.
Future<void> _show(Harness h, Finder f) async {
  final list = find
      .descendant(of: find.byType(BottomSheet), matching: find.byType(Scrollable))
      .first;
  for (final dy in const [-80.0, 80.0]) {
    for (var i = 0; i < 15 && f.evaluate().isEmpty; i++) {
      await h.tester.drag(list, Offset(0, dy));
      await h.settle();
    }
  }
  await h.tester.ensureVisible(f);
  await h.settle();
}

Future<void> _tap(Harness h, Finder f) async {
  await _show(h, f);
  await h.tester.tap(f);
  await h.settle();
}

Future<void> _enter(Harness h, String key, String text) async {
  await _show(h, _key(key));
  await h.tester.enterText(_key(key), text);
  await h.settle();
}

/// Name proposed or typed.
Future<String> _name(Harness h) async {
  await _show(h, _key('make-name'));
  return h.tester.widget<TextField>(_key('make-name')).controller!.text;
}

void main() {
  test('effects: the most useful first, unknown ones ignored', () {
    CheatWriter w(int ups, int downs) => CheatWriter.fromJson(
      _writer('1', ups: ups, downs: downs, effects: [..._all, 'brand_new']),
    )!;
    expect(w(1, 0).effects.first, CheatEffect.multiply);
    expect(w(0, 1).effects.first, CheatEffect.noDecrease);
    expect(w(2, 2).effects.first, CheatEffect.noDecrease);
    expect(w(1, 0).effects, isNot(contains(CheatEffect.noDecrease)));
    expect(CheatWriter.fromJson({'id': 1})!.effects, isEmpty);
    expect(CheatWatch.fromJson('x'), isNull);
  });

  testWidgets('from a value to a cheat that is on, then removed', (tester) async {
    final h = Harness(tester);
    await _open(h);
    await _start(h);
    await h.pumpUntil(_key('make-value'));
    expect(h.server.watchRequests.single, {'addr': '0x5000', 'type': 'int32'});
    expect(find.textContaining('faites changer « Vie »'), findsOneWidget);

    h.server.watchNews({
      'value': '95',
      'writers': [
        _writer('1', reason: 'not_supported', effects: []),
        _writer('2', downs: 1, shared: 3),
      ]
    });
    await h.pumpUntil(_key('writer-2'));
    expect(find.text('Fait baisser la valeur'), findsOneWidget);
    expect(find.text('120 → 95'), findsOneWidget);
    expect(find.text('Modifie aussi 3 autres valeurs'), findsOneWidget);
    expect(find.text("Impossible d'en faire un cheat"), findsOneWidget);
    // What can be used comes first.
    expect(
      tester.getTopLeft(_key('writer-2')).dy,
      lessThan(tester.getTopLeft(_key('writer-1')).dy),
    );

    await tester.tap(_key('writer-2'));
    await h.settle();
    await _show(h, _key('make-shared'));
    expect(await _name(h), 'Vie : ne baisse plus');
    await _tap(h, _key('effect-multiply'));
    expect(await _name(h), 'Vie : gains multipliés');
    await _enter(h, 'effect-number', '1');
    await h.settle();
    expect(tester.widget<FilledButton>(_key('make-create')).onPressed, isNull);
    await _enter(h, 'effect-number', '10');
    await h.settle();
    await _tap(h, _key('make-create'));
    await h.pumpUntil(_key('patch-c1'));
    expect(h.server.madeCheats.single, {
      'watch_id': 'w1',
      'writer': '2',
      'effect': 'multiply',
      'number': '10',
      'label': 'Vie : gains multipliés',
    });
    expect(h.server.watchStops, 1);
    expect(h.server.patchRequests, isEmpty); // made, not turned on
    await h.settle();
    await h.dismissSnack();

    await tester.tap(_key('patch-c1'));
    await h.pumpUntil(_key('patch-confirm-ok'));
    await tester.tap(_key('patch-confirm-ok'));
    await h.pumpWhile(() => h.server.patchStates['c1'] != 'active');
    await h.settle();
    await h.dismissSnack();

    await tester.tap(_key('cheat-delete-c1'));
    await h.settle();
    await tester.tap(_key('cheat-delete-ok'));
    await h.pumpWhile(() => h.server.tables[_app]!.containsKey('made'));
    await h.settle();
    expect(_key('watch-w0'), findsOneWidget);
    await h.stop();
  });

  testWidgets('refusals, the end of the watch, and the end of the game', (tester) async {
    final h = Harness(tester);
    await _open(h);
    h.server.nextCheatError = (409, 'watch_unavailable');
    await _start(h);
    await h.pumpUntil(_key('make-retry'));
    await tester.tap(_key('make-retry'));
    await h.pumpUntil(_key('make-value'));
    h.server.watchNews({
      'running': false,
      'reason': 'too_frequent',
      'writers': [_writer('1', ups: 4, downs: 1, shared: 0)],
    });
    await h.pumpUntil(_key('make-ended'));
    expect(find.text('Fait monter et baisser la valeur'), findsOneWidget);
    expect(find.text('Ne touche que cette valeur'), findsOneWidget);

    // Still usable once the watch is over.
    await tester.tap(_key('writer-1'));
    await h.settle();
    await _tap(h, _key('effect-set'));
    expect(tester.widget<FilledButton>(_key('make-create')).onPressed, isNull);
    await _enter(h, 'effect-number', '99,5');
    await _enter(h, 'make-name', 'Mon cheat');
    await h.settle();
    h.server.nextCheatError = (409, 'no_signature');
    await _tap(h, _key('make-create'));
    await h.pumpUntil(_key('table-error'));
    expect(find.text("Ce cheat n'a pas été créé"), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();

    await tester.tap(_key('make-again'));
    await h.pumpWhile(() => h.server.watchRequests.length < 2);
    await h.settle();
    h.server.restartGame(newPid: 4343);
    await h.pumpUntil(_key('make-error'));
    expect(_key('make-retry'), findsNothing);
    await h.stop();
  });

  testWidgets('a frozen value is released first; leaving stops the watch', (tester) async {
    final h = Harness(tester);
    await _open(h);
    await tester.tap(_key('freeze-w0'));
    await h.pumpWhile(() => h.server.freezes.isEmpty);
    await h.settle();
    await h.dismissSnack();
    await _start(h);
    await h.pumpUntil(_key('make-unfreeze-ok'));
    await tester.tap(_key('make-unfreeze-ok'));
    await h.pumpUntil(_key('make-value'));
    expect(h.server.freezes, isEmpty);
    await tester.tap(find.byType(BackButton));
    await h.pumpWhile(() => h.server.watchStops == 0);
    await h.settle();
    await h.stop();
  });

  testWidgets('from the results: names of the game, and a cheat for each value', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      s.firstScanResults = 3;
      s.valueNames.addAll({
        '0x10000': ('Coins', 'PlayerData'),
        '0x10004': ('RunCoins', 'PlayerData'),
      });
    });
    await h.pair();
    await h.pumpUntil(_key('attach'));
    await tester.tap(_key('attach'));
    await h.pumpUntil(_key('detach'));
    await h.settle();
    await h.dismissSnack();
    await tester.tap(find.text('Scan'));
    await h.settle();
    await h.enter('value', '100');
    await h.dismissSnack();
    await tester.tap(_key('scan-start'));
    await h.pumpUntil(_key('round-info'));
    await h.settle();
    await h.dismissSnack();
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(find.textContaining('RunCoins'));
    expect(
      find.descendant(
        of: _key('result-0x10008-float64'),
        matching: find.textContaining('Hades.exe+0x8'),
      ),
      findsOneWidget,
    ); // without a name

    await tester.tap(_key('result-0x10004-float32'));
    await h.settle();
    expect(find.textContaining('PlayerData  ·  0x10004'), findsOneWidget);
    expect(find.text('Un cheat pour chacune des 3 valeurs'), findsOneWidget);
    await tester.tap(_key('action-cheat-all'));
    await h.pumpUntil(_key('make-step'));
    await h.pumpUntil(_key('make-value'));
    expect(find.text('Valeur 1 sur 3'), findsOneWidget);
    h.server.watchNews({'writers': [_writer('1', ups: 1)]});
    await h.pumpUntil(_key('writer-1'));
    await tester.tap(_key('writer-1'));
    await h.settle();
    await _enter(h, 'effect-number', '10');
    await _tap(h, _key('make-create'));
    await h.pumpWhile(() => h.server.watchRequests.length < 2);
    await h.pumpUntil(_key('make-value'));
    expect(h.server.watchStops, 0); // it would end the new watch
    expect(find.text('Valeur 2 sur 3'), findsOneWidget);
    await h.dismissSnack();
    h.server.watchNews({'writers': [_writer('4', ups: 1)]});
    await h.pumpUntil(_key('writer-4'));
    await tester.tap(_key('writer-4'));
    await h.settle();
    expect(await _name(h), 'RunCoins : gains multipliés');
    await _tap(h, _key('make-create')); // the same choice again
    await h.pumpWhile(() => h.server.watchRequests.length < 3);
    await h.pumpUntil(_key('make-value'));
    await h.dismissSnack();
    await tester.tap(_key('make-skip'));
    await h.pumpUntil(_key('patch-c2'));
    expect(_key('patch-c1'), findsOneWidget);
    expect([for (final m in h.server.madeCheats) '${m['label']} ${m['number']}'],
        ['Coins : gains multipliés 10', 'RunCoins : gains multipliés 10']);
    expect([for (final w in h.server.watchRequests) w['addr']], ['0x10000', '0x10004', '0x10008']);
    await h.settle();
    await h.stop();
  });

  testWidgets('nothing about it with an older Deck', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      _setup(s);
      s.caps.remove('make_cheats');
    });
    await h.pair();
    await h.pumpUntil(_key('attach'));
    await tester.tap(_key('attach'));
    await h.pumpUntil(_key('detach'));
    await h.settle();
    await h.dismissSnack();
    await tester.tap(find.text('Suivi'));
    await h.settle();
    await tester.tap(_key('watch-menu-w0'));
    await h.settle();
    expect(_key('watch-make-cheat'), findsNothing);
    await tester.tapAt(const Offset(5, 5)); // closes the menu
    await h.settle();
    await h.stop();
  });
}
