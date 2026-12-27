// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:redeck_mobile/src/api/api_error.dart';
import 'package:redeck_mobile/src/api/models.dart';
import 'package:redeck_mobile/src/state/app_controller.dart';
import 'package:redeck_mobile/src/state/watchlist.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  test('attachable and allow_any_process parsing', () {
    expect(Candidate.fromJson({'pid': 1, 'attachable': false}).attachable, isFalse);
    expect(Candidate.fromJson({'pid': 1, 'attachable': true}).attachable, isTrue);
    // Older daemon without the field: the daemon still enforces the guard.
    expect(Candidate.fromJson({'pid': 1}).attachable, isTrue);
    expect(SessionState.fromJson({'allow_any_process': true}).allowAnyProcess, isTrue);
    expect(SessionState.fromJson({}).allowAnyProcess, isFalse);
    expect(SessionState.fromJson({'allow_any_process': true}).copyWith(round: 2).allowAnyProcess,
        isTrue);
    expect(Capabilities.fromJson({'allow_any_process': true}).allowAnyProcess, isTrue);
  });

  test('error reason', () {
    final e = ApiException.fromBody(403, {
      'error': {'code': 'forbidden', 'details': {'reason': 'steam_client'}}
    });
    expect(e.code, 'forbidden');
    expect(e.reason, 'steam_client');
    expect(ApiException.fromBody(409, {'error': {'code': 'no_scan'}}).reason, isNull);
  });

  test('modes_by_type, ignore_case_types and fallback', () {
    final c = Capabilities.fromJson({
      'first': ['exact', 'between', 'unknown'],
      'next': ['exact', 'changed', 'unchanged', 'increased'],
      'modes_by_type': {
        'string_utf8': {'first': ['exact'], 'next': ['exact', 'changed']},
      },
      'ignore_case_types': ['string_utf8'],
      'limits': {'read_size': 1024, 'freeze_items': 200, 'watchlist_entries': 500},
    });
    expect(c.firstFor('string_utf8'), ['exact']);
    expect(c.nextFor('string_utf8'), ['exact', 'changed']);
    expect(c.firstFor('int32'), ['exact', 'between', 'unknown']);
    // Patterns without a per-type entry: exact / changed / unchanged only.
    expect(c.firstFor('bytes'), ['exact']);
    expect(c.nextFor('bytes'), ['exact', 'changed', 'unchanged']);
    expect(c.ignoreCaseFor('string_utf8'), isTrue);
    expect(c.ignoreCaseFor('int32'), isFalse);
    expect(c.limits.freezeItems, 200);
    expect(c.limits.watchlistEntries, 500);
  });

  test('module location, freeze state, modules', () {
    expect(moduleLocation('Balatro.exe', '0x1a2f30'), 'Balatro.exe+0x1A2F30');
    expect(moduleLocation(null, '0x1'), isNull);
    expect(moduleLocation('a.so', 'zz'), isNull);
    expect(
      ResultItem.fromJson({'addr': '0x1', 'module': 'a.so', 'offset': '0x10'}).location,
      'a.so+0x10',
    );
    final st = FreezeState.fromJson({
      'interval_ms': 100,
      'items': [
        {
          'id': 'f1',
          'addr': '0x10',
          'type': 'int32',
          'value': '1',
          'last_error': 'efault',
          'writes': 3,
          'failures': 2,
        },
        {'bad': true},
      ],
      'removed': [
        {'id': 'f2', 'reason': 'failures'}
      ],
    });
    expect(st.items.single.lastError, 'efault');
    expect(st.items.single.failures, 2);
    expect(st.removed.single.reason, 'failures');
    final m = ModuleInfo.fromJson({
      'name': 'x.dll',
      'path': '/p',
      'base': '0x140000000',
      'size': 4096,
    })!;
    expect(m.base, BigInt.parse('140000000', radix: 16));
    expect(m.size, BigInt.from(4096));
  });

  test('watchlist key', () {
    expect(watchlistKey('1145360', 'Hades.exe'), '1145360');
    expect(watchlistKey('0', 'Hades.exe'), 'exe-Hades.exe');
    expect(watchlistKey(null, 'my game!.exe'), 'exe-my_game_.exe');
    expect(watchlistKey('', 'C:\\Games\\Foo.exe'), 'exe-Foo.exe');
    expect(watchlistKey(null, null), isNull);
    expect(watchlistKey(null, 'a' * 100)!.length, 64);
  });

  test('watch entry wire form', () {
    const n = WatchEntry(id: 'a', type: 'int32', label: 'x', size: 4, addr: '0x1');
    expect(n.toJson(), {'id': 'a', 'label': 'x', 'type': 'int32', 'addr': '0x1'});
    const s = WatchEntry(
      id: 'b',
      type: 'string_utf8',
      label: 'y',
      size: 5,
      module: 'm.so',
      offset: '0x2',
      freezeValue: 'abcde',
    );
    expect(s.toJson(), {
      'id': 'b',
      'label': 'y',
      'type': 'string_utf8',
      'size': 5,
      'module': 'm.so',
      'offset': '0x2',
      'freeze': {'value': 'abcde'},
    });
    // Local entry of an older app, without id.
    final old = WatchEntry.fromJson({'addr': '0x10', 'type': 'int32', 'label': 'Or'})!;
    expect(old.id, isNotEmpty);
    expect(WatchEntry.fromJson({'type': 'int32'}), isNull);
    expect(WatchEntry.clampLabel('é' * 70).runes.length, 64);
  });
}
