// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// The scan screens only offer what GET /capabilities announces.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

void main() {
  testWidgets('modes follow capabilities; between, next "changed", undo, cancel', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      s.caps['first'] = ['exact', 'between'];
      s.caps['next'] = ['exact', 'changed', 'increased_by'];
      s.caps['pause_during_scan'] = false;
    });
    await h.pair();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
    await h.dismissSnack();
    await tester.tap(find.text('Scan'));
    await h.settle();

    expect(find.byKey(const Key('pause-toggle')), findsNothing);
    expect(find.byKey(const Key('cmp-unknown')), findsNothing);
    await tester.tap(find.byKey(const Key('cmp-between')));
    await tester.pump();
    await h.enter('min', '10');
    await h.enter('max', '5');
    await tester.tap(find.byKey(const Key('scan-start')));
    await tester.pump();
    expect(find.text('Min doit être inférieur ou égal à max.'), findsOneWidget);
    expect(h.server.scanRequests, isEmpty);

    // Float type shows the float mode picker.
    await h.tapKey('type-float32');
    await tester.pump();
    await h.reveal(find.byKey(const Key('fm-rounded')));
    expect(find.byKey(const Key('fm-rounded')), findsOneWidget);
    await h.enter('min', '1,5');
    await h.enter('max', '2.5');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.byKey(const Key('round-info')));
    final first = h.server.scanRequests.single;
    expect(first, containsPair('comparison', 'between'));
    expect(first, containsPair('min', '1.5'));
    expect(first, containsPair('max', '2.5'));
    expect(first, containsPair('type', 'float32'));
    expect(first, containsPair('float_mode', 'rounded'));
    expect(first, containsPair('pause', false));

    // Next scan: modes from capabilities only.
    expect(find.byKey(const Key('mode-changed')), findsOneWidget);
    expect(find.byKey(const Key('mode-decreased')), findsNothing);
    await tester.tap(find.byKey(const Key('mode-changed')));
    await tester.pump();
    expect(find.byKey(const Key('value')), findsNothing);
    await h.dismissSnack();
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.textContaining('Tour 2'));
    expect(h.server.scanRequests.last, containsPair('mode', 'changed'));
    expect(h.server.scanRequests.last.containsKey('value'), isFalse);

    // Undo is enabled after two rounds.
    await h.pumpWhile(() => h.controller.session?.canUndo != true);
    await h.dismissSnack();
    await h.reveal(find.byKey(const Key('undo')));
    await tester.tap(find.byKey(const Key('undo')));
    await h.pumpWhile(() => h.controller.session?.round != 1);
    await h.show(find.textContaining('Tour 1'));

    // Cancel a slow scan from the shared progress bar.
    h.server.scanStep = const Duration(seconds: 2);
    await h.tapKey('mode-increased_by');
    await h.enter('value', '0.5');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.byKey(const Key('scan-cancel')));
    await tester.tap(find.byKey(const Key('scan-cancel')));
    await h.pumpUntil(find.text('Scan annulé : résultats précédents conservés.'));
    expect(find.byKey(const Key('scan-progress')), findsNothing);

    await h.stop();
  });
}
