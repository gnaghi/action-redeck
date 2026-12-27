// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Text scans (UTF-8/UTF-16, ignore case), byte patterns with ?? wildcards, and
// pickers driven by modes_by_type.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

Future<void> _attachToScan(Harness h) async {
  final tester = h.tester;
  await h.pair();
  await tester.tap(find.byKey(const Key('attach')));
  await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
  await h.dismissSnack();
  await tester.tap(find.text('Scan'));
  await h.settle();
}

void main() {
  testWidgets('text scan UTF-16 with ignore case, decoded results, same-length write',
      (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withFreeze());
    await _attachToScan(h);

    await h.tapKey('type-text');
    await tester.pump();
    expect(find.byKey(const Key('enc-string_utf8')), findsOneWidget);
    await h.tapKey('enc-string_utf16le');
    await tester.pump();
    // Strings: exact only (modes_by_type), no comparison picker.
    expect(find.byKey(const Key('cmp-between')), findsNothing);
    await h.tapKey('ignore-case');
    await tester.pump();
    await h.enter('value', 'Joker');
    await tester.pump();
    expect(find.textContaining('10 octets'), findsOneWidget);
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.byKey(const Key('round-info')));
    final req = h.server.scanRequests.single;
    expect(req['type'], 'string_utf16le');
    expect(req['value'], 'Joker');
    expect(req['ignore_case'], true);
    expect(req['comparison'], 'exact');
    expect(req.containsKey('float_mode'), isFalse);

    // Next scan: exact/changed/unchanged only; exact keeps the length.
    expect(find.byKey(const Key('mode-changed')), findsOneWidget);
    expect(find.byKey(const Key('mode-increased')), findsNothing);
    await h.enter('value', 'Jok');
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await tester.pump();
    expect(
      find.text('La valeur doit faire exactement 10 octets (longueur recherchée).'),
      findsOneWidget,
    );
    expect(h.server.scanRequests, hasLength(1));

    // Results: decoded text, read with the searched size.
    await tester.tap(find.text('Résultats'));
    await h.pumpUntil(find.text('250 résultats · texte UTF-16'));
    expect(find.text('«Joker»'), findsWidgets);
    await h.pumpWhile(() => h.server.readRequests.isEmpty);
    expect(h.server.readRequests.first['size'], 10);
    expect(h.server.readRequests.first['type'], 'string_utf16le');

    // Write: a different encoded length is refused client-side.
    await tester.tap(find.byKey(const Key('result-0x10000')));
    await h.settle();
    await tester.tap(find.byKey(const Key('action-write')));
    await h.settle();
    await tester.enterText(find.byKey(const Key('write-value')), 'Clowns');
    await tester.tap(find.byKey(const Key('write-submit')));
    await tester.pump();
    expect(
      find.text('La valeur doit faire exactement 10 octets (longueur recherchée).'),
      findsOneWidget,
    );
    expect(h.server.writes, isEmpty);
    await tester.enterText(find.byKey(const Key('write-value')), 'Clown');
    await tester.tap(find.byKey(const Key('write-submit')));
    await h.pumpUntil(find.text('1 adresse écrite'));
    expect(h.server.writes.single['value'], 'Clown');
    expect(h.server.writes.single['type'], 'string_utf16le');

    await h.stop();
  });

  testWidgets('byte pattern with ?? wildcards: edge validation, request', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.withFreeze());
    await _attachToScan(h);

    await h.tapKey('type-bytes');
    await tester.pump();
    expect(find.text('ex. 48 8B ?? ?? 05 (?? = n\'importe quel octet)'), findsOneWidget);
    expect(find.byKey(const Key('ignore-case')), findsNothing);
    await h.enter('value', '?? 8b 05');
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await tester.pump();
    expect(find.text('Le premier et le dernier octet ne peuvent pas être des jokers « ?? ».'),
        findsOneWidget);
    await h.enter('value', List.filled(257, 'aa').join(' '));
    await tester.tap(find.byKey(const Key('scan-start')));
    await tester.pump();
    expect(find.text('Motif trop long (256 octets au plus).'), findsOneWidget);
    expect(h.server.scanRequests, isEmpty);

    await h.enter('value', '48 8B ?? ?? 05');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.byKey(const Key('round-info')));
    expect(h.server.scanRequests.single['value'], '48 8b ?? ?? 05');
    expect(h.server.scanRequests.single['type'], 'bytes');
    expect(h.server.scanRequests.single.containsKey('ignore_case'), isFalse);
    await h.stop();
  });

  testWidgets('older daemon: texte tile disabled, pattern modes from the fallback', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      s.caps['first'] = ['exact', 'between', 'unknown'];
      s.caps['next'] = ['exact', 'changed', 'unchanged', 'increased'];
    });
    await _attachToScan(h);
    final text = tester.widget<ChoiceChip>(find.byKey(const Key('type-text')));
    expect(text.onSelected, isNull);
    await h.tapKey('type-bytes');
    await tester.pump();
    // No modes_by_type: bytes only get exact.
    expect(find.byKey(const Key('cmp-between')), findsNothing);
    await h.tapKey('type-int32');
    await tester.pump();
    expect(find.byKey(const Key('cmp-between')), findsOneWidget);
    await h.stop();
  });
}
