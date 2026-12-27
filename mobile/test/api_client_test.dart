// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Transport tests against the Dart fake server over real sockets:
// certificate pinning, auth, error envelope, write outcomes, WebSocket
// events and reconnection.

import 'dart:async';

import 'package:redeck_mobile/src/api/api_client.dart';
import 'package:redeck_mobile/src/api/api_error.dart';
import 'package:redeck_mobile/src/api/events.dart';
import 'package:redeck_mobile/src/pairing/pairing.dart';
import 'package:redeck_mobile/src/util/backoff.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_deck_server.dart';

Matcher apiError(String code, [int? status]) => throwsA(isA<ApiException>()
    .having((e) => e.code, 'code', code)
    .having((e) => e.status, 'status', status ?? anything));

void main() {
  group('pinning (HTTPS)', () {
    late FakeDeckServer server;
    setUp(() async {
      server = FakeDeckServer();
      await server.start();
    });
    tearDown(() => server.close());

    test('accepts the pinned certificate', () async {
      final api = ApiClient(parsePairingUrl(server.pairingUrl));
      final s = await api.session();
      expect(s.attached, isFalse);
      api.close();
    });

    test('rejects a different certificate (wrong fingerprint)', () async {
      final otherFp = fixtureFingerprint('other');
      final url = server.pairingUrl.replaceAll(RegExp(r'fp=[0-9a-f]+'), 'fp=$otherFp');
      final api = ApiClient(parsePairingUrl(url));
      await expectLater(api.session(), apiError('tls_pin_mismatch', 0));
      // Nothing reached the API handler.
      expect(server.log.where((l) => l.contains('/api/')), isEmpty);
      api.close();
    });

    test('WebSocket is pinned too', () async {
      final otherFp = fixtureFingerprint('other');
      final p = parsePairingUrl(
          server.pairingUrl.replaceAll(RegExp(r'fp=[0-9a-f]+'), 'fp=$otherFp'));
      final api = ApiClient(p);
      final ev = EventsConnection(
          pairing: p,
          httpClient: api.httpClient,
          preflight: () async {},
          backoff: Backoff(jitter: 0),
        );
        ev.start();
        await _until(() => ev.state.value == ConnState.offline);
        expect(server.sockets, isEmpty);
        await ev.dispose();
        api.close();
      });

      test('wrong token: 401 with localized server message', () async {
        final url = server.pairingUrl.replaceAll(RegExp(r't=[^&]+'), 't=${testToken()}');
        final api = ApiClient(parsePairingUrl(url));
        try {
          await api.session();
          fail('expected 401');
        } on ApiException catch (e) {
          expect(e.status, 401);
          expect(e.code, 'unauthorized');
          expect(e.messageFor('fr'), 'Erreur unauthorized');
          expect(e.messageFor('en'), 'Error unauthorized');
        }
        api.close();
      });
    });

    group('API (HTTPS)', () {
      late FakeDeckServer server;
      late ApiClient api;
      setUp(() async {
        server = FakeDeckServer();
        await server.start();
        api = ApiClient(parsePairingUrl(server.pairingUrl));
      });
      tearDown(() async {
        api.close();
        await server.close();
      });

      test('capabilities, game, processes', () async {
        final caps = await api.capabilities();
        expect(caps.first, ['exact']);
        expect(caps.limits.writeAddrs, 1000);
        final g = await api.game();
        expect(g!.appId, '1145360');
        expect(g.processes.first.score, 900);
        server.game = null;
        expect(await api.game(), isNull);
      });

      test('scan, results, read, write outcomes', () async {
        await api.attach(4242);
        await expectLater(
          api.firstScan(type: 'int32', comparison: 'between', min: '1', max: '2', pause: false),
          apiError('not_implemented', 501));
      final id = await api.firstScan(
        type: 'int32',
        comparison: 'exact',
        value: '100',
        pause: false,
      );
      expect(id, isNotEmpty);
      await _until(() => !server.scanRunning);
      final page = await api.results(offset: 0, limit: 500);
      expect(page.total, 250);
      expect(page.items.length, 250);
      expect(page.type, 'int32');

      final read = await api.read([
        (addr: page.items[0].addr, type: 'int32', size: null),
        (addr: '0x1', type: 'int32', size: null),
      ]);
      expect(read[0].value, '100');
      expect(read[1].value, isNull);
      expect(read[1].error, 'efault');

      final a = page.items[0].addr, b = page.items[1].addr;
      var o = await api.write(type: 'int32', value: '5', addrs: [a]);
      expect(o.complete, isTrue);

      server.execAddrs = {a};
      await expectLater(
        api.write(type: 'int32', value: '5', addrs: [a]),
        apiError('confirmation_required', 428),
      );
      o = await api.write(type: 'int32', value: '6', addrs: [a], confirm: true);
      expect(o.written, 1);

      server.failAddrs = {b: 'outside_region'};
      o = await api.write(type: 'int32', value: '7', addrs: [a, b], confirm: true);
      expect(o.complete, isFalse);
      expect(o.requested, 2);
      expect(o.written, 1);
      expect(o.failed.single.reason, 'outside_region');

      server.anticheat = ['EasyAntiCheat'];
      try {
        await api.write(type: 'int32', value: '7', addrs: [a]);
        fail('expected write_guard');
      } on ApiException catch (e) {
        expect(e.status, 403);
        expect(e.code, 'write_guard');
        expect(e.reasons, ['anticheat:EasyAntiCheat']);
      }
      expect(() => api.write(type: 'int32', value: '1', addrs: []), throwsArgumentError);
    });

    test('no token in any URL', () async {
      await api.session();
      expect(server.log.every((l) => !l.contains(server.token)), isTrue);
    });
  });

  group('events', () {
    test('hello, scan events, reconnect after drop with session re-read', () async {
      final server = FakeDeckServer();
      await server.start();
      final p = parsePairingUrl(server.pairingUrl);
      final api = ApiClient(p);
      var preflights = 0;
      final ev = EventsConnection(
        pairing: p,
        httpClient: api.httpClient,
        preflight: () async {
          preflights++;
          await api.session();
        },
        backoff: Backoff(
          min: const Duration(milliseconds: 50),
          max: const Duration(milliseconds: 200),
          jitter: 0,
        ),
      );
      final got = <String>[];
      ev.events.listen((e) => got.add(e['type'] as String));
      ev.start();
      await _until(() => got.contains('hello'));
      expect(ev.state.value, ConnState.online);
      expect(preflights, 1);

      await api.attach(4242);
      await api.firstScan(type: 'int32', comparison: 'exact', value: '1', pause: true);
      await _until(() => got.contains('scan_done'));
      expect(got.where((t) => t == 'scan_progress').length, 3);

      await server.dropSockets();
      await _until(() => ev.state.value != ConnState.online);
      await _until(() => ev.state.value == ConnState.online && server.sockets.isNotEmpty);
      expect(preflights, greaterThanOrEqualTo(2));
      expect(got.where((t) => t == 'hello').length, 2);

      await ev.dispose();
      api.close();
      await server.close();
    });

    test('revoked token stops reconnecting in unauthorized state', () async {
      final server = FakeDeckServer();
      await server.start();
      final url = server.pairingUrl.replaceAll(RegExp(r't=[^&]+'), 't=${testToken()}');
      final p = parsePairingUrl(url);
      final api = ApiClient(p);
      final ev = EventsConnection(pairing: p, httpClient: api.httpClient, preflight: api.session);
      ev.start();
      await _until(() => ev.state.value == ConnState.unauthorized);
      expect(server.sockets, isEmpty);
      await ev.dispose();
      api.close();
      await server.close();
    });

    test('plain HTTP mode (s=http)', () async {
      final server = FakeDeckServer(tls: false);
      await server.start();
      final p = parsePairingUrl(server.pairingUrl);
      expect(p.secure, isFalse);
      final api = ApiClient(p);
      final ev = EventsConnection(pairing: p, httpClient: api.httpClient, preflight: api.session);
      final got = <String>[];
      ev.events.listen((e) => got.add(e['type'] as String));
      ev.start();
      await _until(() => got.contains('hello'));
      await ev.dispose();
      api.close();
      await server.close();
    });
  });
}

Future<void> _until(bool Function() cond, {Duration timeout = const Duration(seconds: 10)}) async {
  final end = DateTime.now().add(timeout);
  while (!cond()) {
    if (DateTime.now().isAfter(end)) throw TimeoutException('condition not met');
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}
