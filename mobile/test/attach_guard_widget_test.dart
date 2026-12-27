// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Attach guard and refusals of the Deck: refused processes, --allow-any-process
// notice, state_changed, storage and undo_unavailable.

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/harness.dart';

const _notGameFr = "Ce processus n'appartient pas au jeu détecté";
const _steamFr = 'Le client Steam et son environnement';

Future<void> _attachAndFirstScan(Harness h) async {
  final tester = h.tester;
  await tester.tap(find.byKey(const Key('attach')));
  await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
  await h.dismissSnack();
  await tester.tap(find.text('Scan'));
  await h.settle();
  await h.enter('value', '100');
  await tester.tap(find.byKey(const Key('scan-start')));
  await h.pumpUntil(find.byKey(const Key('round-info')));
  await h.dismissSnack();
}

/// Opens the full process list and waits for it (its tiles may be off
/// screen, hence not built: wait for the request, then let it render).
Future<void> _showAll(Harness h) async {
  await h.reveal(find.byKey(const Key('show-all')));
  await h.tester.tap(find.byKey(const Key('show-all')));
  await h.pumpWhile(() => !h.server.log.contains('GET /api/v1/processes'));
  await h.settle();
}

void main() {
  testWidgets('a game only played online against others cannot be attached', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      s.game!['online_only'] = true;
      for (final p in s.game!['processes'] as List) {
        p['attachable'] = false;
      }
    });
    await h.pair();
    expect(find.byKey(const Key('online-only-banner')), findsOneWidget);
    expect(find.text("Jeu en ligne contre d'autres joueurs : toujours refusé"), findsWidgets);
    expect(tester.widget<FilledButton>(find.byKey(const Key('attach'))).onPressed, isNull);
    await h.stop();
  });

  testWidgets('refused processes are greyed, never preselected, not selectable', (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) {
      // The refused runtime process has the best score: it must still not
      // be preselected.
      (s.game!['processes'] as List)[1]['score'] = 2000;
    });
    await h.pair();
    expect(find.text('Attacher à Hades.exe (4242)'), findsOneWidget);
    expect(find.text('Client Steam ou runtime : toujours refusé'), findsOneWidget);
    final tile = tester.widget<ListTile>(find.byKey(const Key('proc-4100')));
    expect(tile.enabled, isFalse);
    await h.tapKey('proc-4100');
    await tester.pump();
    expect(find.text('Attacher à Hades.exe (4242)'), findsOneWidget);
    expect(find.byKey(const Key('allow-any-banner')), findsNothing);

    // Full list: processes outside the game are greyed too.
    await _showAll(h);
    for (final pid in [3000, 5000]) {
      await h.reveal(find.byKey(Key('proc-$pid')));
      expect((tester.widget<Text>(find.byKey(Key('proc-reason-$pid')))).data,
          'Hors du jeu détecté : attache refusée');
    }
    await tester.tap(find.byKey(const Key('proc-5000')));
    await tester.pump();
    expect(find.text('Attacher à Hades.exe (4242)'), findsOneWidget);
    expect(h.server.log.where((l) => l == 'POST /api/v1/attach'), isEmpty);
    await h.stop();
  });

  testWidgets('403 forbidden: precise FR messages for not_game_process and steam_client',
      (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.staleAttachable = true);
    await h.pair();
    await _showAll(h);

    await h.reveal(find.byKey(const Key('proc-5000')));
    await tester.tap(find.byKey(const Key('proc-5000')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.textContaining(_notGameFr));
    expect(find.textContaining('redeck serve --allow-any-process'), findsOneWidget);
    expect(h.controller.session?.attached, isFalse);
    await h.dismissSnack();

    await h.reveal(find.byKey(const Key('proc-3000')));
    await tester.tap(find.byKey(const Key('proc-3000')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.textContaining(_steamFr));
    expect(find.textContaining('Erreur forbidden'), findsNothing);
    await h.stop();
  });

  testWidgets('403 forbidden in English', (tester) async {
    final h = Harness(tester);
    await h.start(locale: const Locale('en'), configure: (s) => s.staleAttachable = true);
    await h.pair();
    await _showAll(h);
    await h.reveal(find.byKey(const Key('proc-5000')));
    await tester.tap(find.byKey(const Key('proc-5000')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.textContaining('not part of the detected game'));
    expect(find.textContaining('--allow-any-process'), findsOneWidget);
    await h.stop();
  });

  testWidgets('allow_any_process: amber notice on Game and Settings, any process attachable',
      (tester) async {
    final h = Harness(tester);
    await h.start(configure: (s) => s.allowAnyProcess = true);
    await h.pair();
    await h.pumpUntil(find.byKey(const Key('allow-any-banner')));
    expect(find.textContaining("Le démon accepte n'importe quel processus"), findsOneWidget);

    await _showAll(h);
    // steamwebhelper is still refused; mygame is now attachable.
    await h.reveal(find.byKey(const Key('proc-3000')));
    expect((tester.widget<Text>(find.byKey(const Key('proc-reason-3000')))).data,
        'Client Steam ou runtime : toujours refusé');
    await h.reveal(find.byKey(const Key('proc-5000')));
    expect((tester.widget<Text>(find.byKey(const Key('proc-reason-5000')))).data,
        startsWith('score'));
    await tester.tap(find.byKey(const Key('proc-5000')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpWhile(() => h.controller.session?.pid != 5000);
    expect(h.controller.session?.comm, 'mygame');
    expect(find.byKey(const Key('allow-any-banner')), findsOneWidget);

    await tester.tap(find.byKey(const Key('open-settings')));
    await h.settle();
    expect(find.byKey(const Key('settings-allow-any')), findsOneWidget);
    expect(find.text("Le démon accepte n'importe quel processus"), findsOneWidget);
    await h.stop();
  });

  testWidgets('no allow-any notice in Settings by default', (tester) async {
    final h = Harness(tester);
    await h.start();
    await h.pair();
    await tester.tap(find.byKey(const Key('open-settings')));
    await h.settle();
    expect(find.byKey(const Key('settings-allow-any')), findsNothing);
    await h.stop();
  });

  testWidgets('409 scan_running/state_changed re-reads the session', (tester) async {
    final h = Harness(tester);
    await h.start();
    await h.pair();
    await _attachAndFirstScan(h);
    expect(find.text('Tour 1 : 250 résultats (int32)'), findsOneWidget);

    h.server.nextScanTypeChange = 'float32';
    await h.enter('value', '100');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.textContaining('La session a changé pendant la préparation du scan'));
    await h.pumpUntil(find.text('Tour 1 : 250 résultats (float32 (float))'));
    expect(h.controller.session?.type, 'float32');
    expect(h.controller.scan, isNull);
    await h.stop();
  });

  testWidgets('storage (scratch_space) scan error shows the disk-space message', (tester) async {
    final h = Harness(tester);
    await h.start();
    await h.pair();
    await tester.tap(find.byKey(const Key('attach')));
    await h.pumpUntil(find.text('Attaché à Hades.exe (PID 4242)'));
    await h.dismissSnack();
    await tester.tap(find.text('Scan'));
    await h.settle();
    h.server.scanErrorCode = 'storage';
    await h.enter('value', '100');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.textContaining('Pas assez de place sur le Deck pour ce scan'));
    expect(find.textContaining('Libérez de l\'espace disque sur le Deck'), findsOneWidget);
    expect(find.textContaining('Erreur storage'), findsNothing);
    expect(find.byKey(const Key('scan-progress')), findsNothing);
    await h.stop();
  });

  testWidgets('undo_unavailable: message, undo disabled until the next scan', (tester) async {
    final h = Harness(tester);
    await h.start();
    await h.pair();
    await _attachAndFirstScan(h);
    await h.enter('value', '100');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.textContaining('Tour 2'));
    await h.pumpWhile(() => h.controller.session?.canUndo != true);
    await h.dismissSnack();

    h.server.undoUnavailable = true;
    await h.reveal(find.byKey(const Key('undo')));
    await tester.tap(find.byKey(const Key('undo')));
    await h.pumpUntil(find.textContaining('Annulation impossible après un très gros scan'));
    // The session still says can_undo; the app keeps the button disabled.
    expect(h.controller.session?.canUndo, isTrue);
    expect(tester.widget<OutlinedButton>(find.byKey(const Key('undo'))).onPressed, isNull);

    // A new scan clears the flag.
    h.server.undoUnavailable = false;
    await h.dismissSnack();
    await h.enter('value', '100');
    await tester.tap(find.byKey(const Key('scan-start')));
    await h.pumpUntil(find.textContaining('Tour 3'));
    await h.pumpWhile(() => h.controller.session?.canUndo != true);
    await tester.pump();
    expect(tester.widget<OutlinedButton>(find.byKey(const Key('undo'))).onPressed, isNotNull);
    await h.stop();
  });
}
