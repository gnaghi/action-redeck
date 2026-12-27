// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:io';

import 'package:redeck_mobile/src/api/api_client.dart';
import 'package:redeck_mobile/src/api/art_repository.dart';
import 'package:redeck_mobile/src/pairing/pairing.dart';
import 'package:flutter_test/flutter_test.dart';

import 'support/fake_deck_server.dart';

void main() {
  late FakeDeckServer deck;
  late FakeDeckServer cdn;
  late Directory tmp;
  late ApiClient api;

  setUp(() async {
    deck = FakeDeckServer();
    await deck.start();
    cdn = FakeDeckServer(tls: false);
    await cdn.start();
    tmp = await Directory.systemTemp.createTemp('art_test');
    api = ApiClient(parsePairingUrl(deck.pairingUrl));
  });
  tearDown(() async {
    api.close();
    await deck.close();
    await cdn.close();
    await tmp.delete(recursive: true);
  });

  ArtRepository repo({bool withCdn = true}) => ArtRepository(
        cacheDir: tmp,
        cdnBase: withCdn ? Uri.parse('http://127.0.0.1:${cdn.port}/cdn/') : null,
      );

  test('served by the Deck (pinned, bearer), then from the disk cache', () async {
    final r = repo();
    final b = await r.load(api, '1145360', ArtKind.hero);
    expect(b, testPng);
    expect(deck.log, contains('GET /api/v1/games/1145360/art/hero'));
    deck.log.clear();
    final again = await r.load(api, '1145360', ArtKind.hero);
    expect(again, testPng);
    expect(deck.log, isEmpty);
    expect(File('${tmp.path}/1145360/hero').existsSync(), isTrue);
    r.close();
  });

  test('404 on the Deck falls back to the CDN for Steam AppIDs', () async {
    cdn.cdnFiles = {'library_600x900.jpg'};
    final r = repo();
    expect(await r.load(api, '1145360', ArtKind.capsule), testPng);
    expect(cdn.log, contains('GET /cdn/1145360/library_600x900.jpg'));
    // Non-Steam shortcut IDs (>= 2^31) never go to the CDN.
    cdn.log.clear();
    expect(await r.load(api, '3000000000', ArtKind.capsule), isNull);
    expect(cdn.log, isEmpty);
    r.close();
  });

  test('CDN disabled by the user: nothing fetched outside the Deck', () async {
    cdn.cdnFiles = {'header.jpg'};
    final r = repo(withCdn: false);
    expect(await r.load(api, '1145360', ArtKind.header), isNull);
    expect(cdn.log, isEmpty);
    r.close();
  });

  test('non-numeric AppID is not requested; non-image bytes rejected', () async {
    final r = repo();
    expect(await r.load(api, '../etc', ArtKind.hero), isNull);
    expect(deck.log, isEmpty);
    expect(ArtRepository.isImage(List.filled(20, 0x41)), isFalse);
    expect(ArtRepository.isImage(testPng), isTrue);
    r.close();
  });

  test('isSteamAppId', () {
    expect(ArtRepository.isSteamAppId('1145360'), isTrue);
    expect(ArtRepository.isSteamAppId('0'), isFalse);
    expect(ArtRepository.isSteamAppId('2147483648'), isFalse);
    expect(ArtRepository.isSteamAppId('12a'), isFalse);
  });
}
