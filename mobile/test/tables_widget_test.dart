// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Cheats tab, import through the system picker channel, on/off cheats with one
// confirmation per table, and refusals in plain words. Every table here is
// invented.

import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:redeck_mobile/src/util/device_files.dart';

import 'support/fake_deck_server.dart';
import 'support/harness.dart';

Finder _key(String k) => find.byKey(Key(k));

const _table = '1145360';

final List<Map<String, dynamic>> _entries = [
  {
    'id': 'g1',
    'label': 'Triches',
    'kind': 'group',
    'children': [
      {'id': 'p1', 'label': 'Invincible', 'kind': 'patch'},
      {'id': 'p2', 'label': 'Sauts infinis', 'kind': 'patch'},
    ],
  },
  {
    'id': 's1',
    'label': 'Capture du joueur',
    'kind': 'unsupported',
    'reason': 'code_injection',
    'detail': 'alloc(newmem,2048)',
    'children': [
      {'id': 'v9', 'label': 'Mana', 'kind': 'value', 'type': 'int32',
        'address': {'symbol': 'inventé', 'offset': '0x0', 'pointer': ['0x10', '0x20']}},
    ],
  },
  {'id': 'v1', 'label': 'Difficulté', 'kind': 'value', 'type': 'int32', 'resolved': '0x10010',
    'choices': [{'value': '0', 'label': 'Facile'}, {'value': '2', 'label': 'Difficile'}],
    'address': {'module': 'hades.EXE', 'offset': '0x10'}},
  {'id': 'v2', 'label': 'Clés', 'kind': 'value', 'type': 'int32', 'resolved': '0x5000',
    'address': {'module': 'hades.exe', 'offset': '0x20', 'pointer': ['0x8', '-0x10']}},
  {'id': 'u1', 'label': 'Aide en ligne', 'kind': 'unsupported', 'reason': 'lua'},
  {'id': 'u2', 'label': 'Mystère', 'kind': 'unsupported', 'reason': 'brand_new_reason'},
];

void _withTable(FakeDeckServer s) {
  s.withTables();
  s.memory.addAll({'0x10010': '2', '0x5000': '7'});
  s.pointerTargets['Hades.exe+0x20|0x8,-0x10'] = '0x5000';
  s.tables[_table] = {
    't0': {
      'name': 'Ma table',
      'entries': _entries,
      'unsupported': [
        {'reason': 'forms', 'detail': '<Form1>'},
      ],
    },
  };
}

/// Mocks the Android side of the picker; returns the received calls.
List<MethodCall> _files(WidgetTester tester, Future<Object?> Function(MethodCall) handler) {
  final calls = <MethodCall>[];
  tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(DeviceFiles.channel, (call) {
    calls.add(call);
    return handler(call);
  });
  addTearDown(
    () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(DeviceFiles.channel, null),
  );
  return calls;
}

Future<void> _attach(Harness h) async {
  await h.pair();
  await h.tester.tap(_key('attach'));
  await h.pumpUntil(_key('detach'));
  await h.settle();
  await h.dismissSnack();
}

Future<void> _openTable(Harness h) async {
  await h.tester.tap(find.text('Cheats'));
  await h.pumpUntil(_key('table-t0'));
  await h.tester.tap(_key('table-t0'));
  await h.pumpUntil(_key('patch-p1'));
  await h.settle();
}

bool _switchOn(WidgetTester tester, String id) =>
    tester.widget<SwitchListTile>(_key('patch-$id')).value;

void main() {
  testWidgets('older daemon: update hint, no import, no request', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withAll());
    await h.pair();
    await tester.tap(find.text('Cheats'));
    await h.settle();
    expect(_key('cheats-update'), findsOneWidget);
    expect(_key('table-import'), findsNothing);
    expect(h.server.log.where((l) => l.contains('/tables/')), isEmpty);
    await h.stop();
  });

  testWidgets('import: cancel, too large, not a table, limit, success opens the table', (
    tester,
  ) async {
    final h = Harness(tester);
    Object? answer;
    final calls = _files(tester, (c) async {
      if (c.method != 'open') return null;
      if (answer is PlatformException) throw answer;
      return answer;
    });
    await h.start(configure: (s) {
      s.withTables();
      s.importEntries = _entries;
    });
    await _attach(h);
    await tester.tap(find.text('Cheats'));
    await h.pumpUntil(_key('tables-empty'));
    // Asked once for a file picked before Android recreated the activity.
    expect(calls.map((c) => c.method), ['takePending']);

    Future<void> import() async {
      await h.dismissSnack();
      await tester.tap(_key('table-import'));
      await h.settle();
    }

    await import(); // Cancelled.
    expect(calls.last.arguments, {'maxBytes': 2097152});
    expect(_key('table-error'), findsNothing);
    expect(h.server.imports, isEmpty);

    answer = PlatformException(code: 'too_large');
    await import();
    expect(find.text('Ce fichier est trop gros pour une table de cheats.'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();

    answer = {'name': 'photo.jpg', 'bytes': Uint8List.fromList(utf8.encode('not xml'))};
    await import();
    await h.pumpUntil(_key('table-error'));
    expect(find.textContaining('pas une table Cheat Engine lisible'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();

    h.server.nextTableError = (400, 'bad_request', {'reason': 'table_limit', 'max': 20});
    await import();
    await h.pumpUntil(_key('table-error'));
    expect(find.textContaining('déjà 20 tables'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();

    final file = Uint8List.fromList(utf8.encode('<?xml version="1.0"?><CheatTable/>'));
    answer = {'name': 'Hadès été.CT', 'bytes': file};
    await import();
    await h.pumpUntil(_key('patch-p1'));
    expect(h.server.imports.last.name, 'Hadès été');
    expect(h.server.imports.last.key, _table);
    expect(h.server.imports.last.body, file);
    await h.dismissSnack();
    await tester.tap(find.byType(BackButton));
    await h.settle();
    expect(find.textContaining('2 cheats à activer · 3 valeurs'), findsOneWidget);
    await h.stop();
  });

  testWidgets('a file picked before the activity was recreated is imported at start', (
    tester,
  ) async {
    final h = Harness(tester);
    _files(
      tester,
      (c) async => c.method == 'takePending'
          ? {'name': 'x.ct', 'bytes': Uint8List.fromList(utf8.encode('<CheatTable/>'))}
          : null,
    );
    await h.start(
      configure: (s) {
        s.withTables();
        s.importEntries = _entries;
      },
    );
    await h.pair();
    await h.pumpWhile(() => h.server.imports.isEmpty);
    await h.pumpUntil(_key('patch-p1'));
    // Not attached: explained, and no switch can be used.
    expect(_key('table-attach-hint'), findsOneWidget);
    expect(tester.widget<SwitchListTile>(_key('patch-p1')).onChanged, isNull);
    await h.stop();
  });

  testWidgets('on/off cheat: one confirmation per table, events, off', (tester) async {
    final h = Harness(tester);
    _files(tester, (_) async => null);
    await h.start(configure: _withTable);
    await _attach(h);
    await _openTable(h);
    expect(_switchOn(tester, 'p1'), isFalse);

    // Refusing the confirmation changes nothing, and it is asked again.
    await tester.tap(_key('patch-p1'));
    await h.settle();
    expect(find.text('Activer « Invincible » ?'), findsOneWidget);
    expect(find.textContaining('sauvegardez votre partie'), findsOneWidget);
    await tester.tap(find.text('Annuler'));
    await h.settle();
    expect(h.server.patchRequests.single['confirm'], isFalse);
    expect(h.server.patchStates, isEmpty);

    await tester.tap(_key('patch-p1'));
    await h.settle();
    await tester.tap(_key('patch-confirm-ok'));
    await h.pumpWhile(() => !_switchOn(tester, 'p1'));
    expect(h.server.patchRequests.last, {'entry': 'p1', 'enabled': true, 'confirm': true});
    await h.settle();
    await h.dismissSnack();

    // Second cheat of the same table: no question.
    await tester.tap(_key('patch-p2'));
    await h.pumpWhile(() => !_switchOn(tester, 'p2'));
    expect(h.server.patchRequests.where((r) => r['entry'] == 'p2').single['confirm'], isTrue);
    expect(_key('patch-confirm'), findsNothing);
    await h.settle();
    await h.dismissSnack();

    await tester.tap(_key('patch-p1'));
    await h.pumpWhile(() => _switchOn(tester, 'p1'));
    expect(h.server.patchRequests.last['enabled'], isFalse);
    await h.settle();

    // Changed by another device, then a failed restore.
    h.server.setPatch(_table, 't0', 'p2', 'inactive', 'disabled');
    await h.pumpWhile(() => _switchOn(tester, 'p2'));
    h.server.setPatch(_table, 't0', 'p2', 'mismatch', 'restore_failed');
    await h.pumpUntil(_key('restore-failed'));
    expect(find.textContaining('Relancez le jeu'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();
    expect(tester.widget<SwitchListTile>(_key('patch-p2')).onChanged, isNull);
    expect(find.textContaining('autre version du jeu'), findsOneWidget);
    await h.stop();
  });

  testWidgets('cheat that adds code: its values appear once the game has filled them', (
    tester,
  ) async {
    final h = Harness(tester);
    _files(tester, (_) async => null);
    Map<String, dynamic> gold(String? resolved) => {
      'id': 'c1',
      'label': 'Trouver le joueur',
      'kind': 'patch',
      'adds_code': true,
      'children': [
        {
          'id': 'v8',
          'label': 'Or',
          'kind': 'value',
          'type': 'int32',
          'resolved': ?resolved,
          'address': {
            'symbol': 'pGold',
            'offset': '0x0',
            'pointer': ['0x40'],
          },
        },
      ],
    };
    void serve(FakeDeckServer s, String? resolved) => s.tables[_table] = {
      't0': {
        'name': 'Ma table',
        'entries': [gold(resolved), _entries.first],
        'unsupported': [],
      },
    };
    await h.start(
      configure: (s) {
        _withTable(s);
        serve(s, null);
      },
    );
    await _attach(h);
    await _openTable(h);
    expect(_key('value-add-v8'), findsNothing);
    await tester.tap(_key('patch-c1'));
    await h.settle();
    await tester.tap(_key('patch-confirm-ok'));
    await h.pumpWhile(() => !_switchOn(tester, 'c1'));
    await h.settle();
    h.server.memory['0x7000'] = '42876';
    serve(h.server, '0x7000'); // the player opened the shop: the pointer is known
    await h.pumpUntil(_key('value-add-v8'));
    await h.pumpUntil(find.textContaining('42876'));
    await h.stop();
  });

  testWidgets('patch left by a killed daemon, shared patch, states with a reason, failed detach', (
    tester,
  ) async {
    final h = Harness(tester);
    _files(tester, (_) async => null);
    await h.start(
      configure: (s) {
        _withTable(s);
        s.patchStates.addAll({'p1': 'active', 'p2': 'active'});
        s.leftoverPatches.add('p1');
        s.sharedPatches = {
          'p1': ['p2'],
        };
      },
    );
    await _attach(h);
    h.controller.tables.setConfirmed('t0'); // Does not cover turning off.
    await _openTable(h);
    await tester.tap(_key('patch-p1'));
    await h.pumpUntil(_key('patch-confirm'));
    expect(find.text('Désactiver « Invincible » ?'), findsOneWidget);
    expect(_switchOn(tester, 'p1'), isTrue); // Not changed before the Deck says so.
    await tester.tap(_key('patch-confirm-ok'));
    await h.pumpWhile(() => _switchOn(tester, 'p1') || _switchOn(tester, 'p2'));
    expect(h.server.patchRequests.map((r) => r['confirm']), [false, true]);
    await h.settle();
    await h.dismissSnack();

    // Not checked yet: asked again until the Deck has looked.
    h.server.patchStates.addAll({'p1': 'unavailable', 'p2': 'mismatch'});
    h.server.patchReasons.addAll({'p1': 'not_checked', 'p2': 'pattern_not_found'});
    await tester.fling(_key('table-list'), const Offset(0, 400), 1000);
    await h.pumpUntil(find.text('Vérification en cours…'));
    expect(find.textContaining('Introuvable dans le jeu'), findsOneWidget);
    h.server.patchStates['p1'] = 'inactive';
    h.server.patchReasons.clear();
    await h.pumpWhile(() => tester.widget<SwitchListTile>(_key('patch-p1')).onChanged == null);

    await h.settle();
    await tester.tap(find.byType(BackButton));
    await h.settle();
    await tester.tap(find.text('Jeu'));
    await h.settle();
    h.server.restoreFailed = 2;
    await tester.tap(_key('detach'));
    await h.pumpUntil(_key('detach-restore-failed'));
    expect(find.textContaining("2 cheats n'ont pas pu être retirés"), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();
    await h.stop();
  });

  testWidgets('refusals are explained without error codes', (tester) async {
    final h = Harness(tester);
    _files(tester, (_) async => null);
    await h.start(configure: _withTable);
    await _attach(h);
    h.controller.tables.setConfirmed('t0');
    await _openTable(h);
    for (final (int status, String code, Map<String, dynamic> details, String text) in [
      (
        409,
        'patch_mismatch',
        {'reason': 'overlap', 'table': 't0', 'entry': 'p2'},
        'que « Sauts infinis »',
      ),
      (
        409,
        'patch_mismatch',
        {'reason': 'overlap', 'table': 'zz', 'entry': 'p2'},
        'Un autre cheat',
      ),
      (409, 'patch_mismatch', {'reason': 'module_not_found'}, 'introuvable dans le jeu'),
      (504, 'timeout', {}, 'trop de temps'),
      (409, 'patch_mismatch', {}, 'faite pour une autre version du jeu'),
      (409, 'pattern_not_found', {}, 'introuvable dans le jeu'),
      (409, 'pattern_ambiguous', {}, 'Plusieurs endroits du jeu'),
      (409, 'scan_running', {}, 'Une recherche est déjà en cours'),
      (410, 'process_lost', {}, "Le jeu s'est arrêté"),
      (409, 'no_process', {}, "Le jeu n'est pas attaché"),
    ]) {
      h.server.nextTableError = (status, code, details);
      await tester.tap(_key('patch-p1'));
      await h.pumpUntil(_key('table-error'));
      expect(find.text("« Invincible » n'a pas été activé"), findsOneWidget);
      expect(find.textContaining(text), findsOneWidget, reason: code);
      expect(find.textContaining(code), findsNothing);
      await tester.tap(find.text('OK'));
      await h.settle();
      expect(_switchOn(tester, 'p1'), isFalse);
    }

    // Anti-cheat: nothing is sent once known.
    h.server.anticheat = ['EasyAntiCheat'];
    await tester.tap(_key('patch-p1'));
    await h.pumpUntil(_key('guard-dialog'));
    expect(find.textContaining('EasyAntiCheat'), findsWidgets);
    await tester.tap(find.text('OK'));
    await h.settle();
    final n = h.server.patchRequests.length;
    await tester.tap(_key('patch-p1'));
    await h.settle();
    expect(_key('guard-dialog'), findsOneWidget);
    expect(find.textContaining('write_guard'), findsNothing);
    expect(h.server.patchRequests, hasLength(n));
    await h.stop();
  });

  testWidgets('values: choices, add with module or pointer; unsupported in plain words', (
    tester,
  ) async {
    final h = Harness(tester);
    _files(tester, (_) async => null);
    await h.start(configure: _withTable);
    await _attach(h);
    await _openTable(h);
    await h.pumpUntil(find.text('Difficile'));
    // A child of an unsupported script stays visible, with the reason.
    expect(
      find.text('Position inconnue : dépend d\'un script non pris en charge.'),
      findsOneWidget,
    );

    await tester.tap(_key('value-add-all'));
    await h.pumpWhile(() => (h.server.watchlists[_table]?.length ?? 0) < 2);
    final list = {for (final e in h.server.watchlists[_table]!) e['label']: e};
    expect(list['Difficulté'], containsPair('module', 'Hades.exe'));
    expect(list['Difficulté'], containsPair('offset', '0x10'));
    expect(list['Difficulté'], containsPair('source', {'table': 't0', 'entry': 'v1'}));
    expect(list['Clés'], containsPair('pointer', ['0x8', '-0x10']));
    expect(list['Clés'], containsPair('module', 'Hades.exe'));
    expect(list['Clés']!.containsKey('addr'), isFalse);
    await h.settle();
    expect(_key('value-add-all'), findsNothing);

    await tester.scrollUntilVisible(
      _key('unsupported'),
      100,
      scrollable: find.byType(Scrollable).last,
    );
    await h.settle();
    await h.dismissSnack();
    expect(find.text('Non pris en charge (4)'), findsOneWidget);
    await tester.tap(find.text('Non pris en charge (4)'));
    await h.settle();
    await tester.drag(_key('table-list'), const Offset(0, -600));
    await h.settle();
    expect(find.text('Script Lua : jamais exécuté.'), findsOneWidget);
    expect(find.textContaining('Fenêtres de Cheat Engine'), findsOneWidget);
    expect(find.textContaining('brand_new_reason'), findsNothing);
    expect(find.textContaining('code_injection'), findsNothing);
    await tester.tap(find.byType(BackButton));
    await h.settle();

    // The pointer value: live, no freeze, written where it leads now.
    await tester.tap(find.text('Suivi'));
    await h.pumpUntil(find.text('7'));
    final id = list['Clés']!['id'];
    expect(_key('freeze-$id'), findsNothing);
    await tester.tap(find.text('Clés'));
    await h.settle();
    h.server.pointerTargets['Hades.exe+0x20|0x8,-0x10'] = '0x6000';
    h.server.memory['0x6000'] = '8';
    expect(_key('write-freeze'), findsNothing);
    await tester.enterText(_key('write-value'), '99');
    await tester.tap(_key('write-submit'));
    await h.pumpWhile(() => h.server.writes.isEmpty);
    expect(h.server.writes.single['addrs'], ['0x6000']);
    await h.stop();
  });

  testWidgets('export and delete', (tester) async {
    final h = Harness(tester);
    final calls = _files(tester, (c) async => c.method == 'save' ? true : null);
    await h.start(configure: _withTable);
    await _attach(h);
    await _openTable(h);
    await tester.tap(_key('table-menu'));
    await h.settle();
    await tester.tap(find.text('Enregistrer une copie (.CT)'));
    await h.pumpUntil(find.text('Fichier enregistré'));
    final args = calls.last.arguments as Map;
    expect(args['name'], 'Ma table.CT');
    expect(utf8.decode(args['bytes'] as Uint8List), '<CheatTable original="t0"/>');
    await h.dismissSnack();

    Future<void> delete() async {
      await tester.tap(_key('table-menu'));
      await h.settle();
      await tester.tap(find.text('Supprimer la table'));
      await h.settle();
      await tester.tap(_key('table-delete-ok'));
    }

    h.server.nextTableError = (409, 'patch_mismatch', {});
    await delete();
    await h.pumpUntil(_key('table-error'));
    expect(find.textContaining('la table est donc conservée'), findsOneWidget);
    await tester.tap(find.text('OK'));
    await h.settle();
    await delete();
    await h.pumpUntil(_key('tables-empty'));
    expect(h.server.tables[_table], isEmpty);
    await h.stop();
  });

  test('file names', () {
    expect(tableName('dossier/Mon jeu v1.2.ct'), 'Mon jeu v1.2');
    expect(tableName('.CT'), '');
    expect(tableName('a\u0000b\n.txt'), 'ab.txt');
    expect(tableName('é' * 100).length, 64);
  });
}
