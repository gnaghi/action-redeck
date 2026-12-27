// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import '../util/log.dart';
import 'api_client.dart';

/// Game artwork kinds.
enum ArtKind {
  hero('hero', 'library_hero.jpg'),
  logo('logo', 'logo.png'),
  capsule('capsule', 'library_600x900.jpg'),
  header('header', 'header.jpg');

  const ArtKind(this.wire, this.cdnFile);
  final String wire;
  final String cdnFile;
}

/// Loads game images: first from the Deck (`GET /api/v1/games/{appid}/art/
/// {kind}`, pinned client, works offline), then, on 404 and for Steam AppIDs
/// only, from the public Steam CDN (normal TLS validation, no credentials).
/// Images are cached on disk per AppID (app cache directory).
class ArtRepository {
  ArtRepository({
    required this.cacheDir,
    this.cdnBase,
    HttpClient? cdnClient,
    this.maxAge = const Duration(days: 7),
  }) : _cdn = cdnClient ?? _defaultCdnClient();

  /// Root of the on-disk cache, e.g. `<app cache>/art`.
  final Directory cacheDir;

  /// `https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/`
  /// by default; null disables the CDN fallback (user setting).
  Uri? cdnBase;
  final Duration maxAge;
  final HttpClient _cdn;
  final Map<String, Future<Uint8List?>> _inflight = {};

  static final Uri steamCdn =
      Uri.parse('https://shared.akamai.steamstatic.com/store_item_assets/steam/apps/');

  /// The daemon serves at most 8 MiB.
  static const maxBytes = 8 * 1024 * 1024;

  static HttpClient _defaultCdnClient() => HttpClient()
    ..connectionTimeout = const Duration(seconds: 5)
    ..userAgent = 'redeck-mobile';

  static final _digits = RegExp(r'^[0-9]{1,20}$');

  /// Steam AppIDs are 0 < id < 2^31 (non-Steam shortcuts are larger).
  static bool isSteamAppId(String id) {
    if (!_digits.hasMatch(id)) return false;
    final v = BigInt.parse(id);
    return v > BigInt.zero && v < (BigInt.one << 31);
  }

  void close() => _cdn.close(force: true);

  /// Returns the image bytes or null when unavailable.
  Future<Uint8List?> load(ApiClient? api, String appId, ArtKind kind) {
    if (!_digits.hasMatch(appId)) return Future.value(null);
    final key = '$appId/${kind.wire}';
    // Note: the callback must not return the removed Future (whenComplete
    // would wait on itself).
    return _inflight[key] ??= _load(api, appId, kind).whenComplete(() {
      _inflight.remove(key);
    });
  }

  Future<Uint8List?> _load(ApiClient? api, String appId, ArtKind kind) async {
    final file = File('${cacheDir.path}/$appId/${kind.wire}');
    try {
      if (await file.exists()) {
        final age = DateTime.now().difference(await file.lastModified());
        final bytes = await file.readAsBytes();
        if (age < maxAge && isImage(bytes)) return bytes;
      }
    } on FileSystemException {
      // Ignore a broken cache entry.
    }
    Uint8List? bytes;
    if (api != null) bytes = await _fromDeck(api, appId, kind);
    if (bytes == null && cdnBase != null && isSteamAppId(appId)) {
      bytes = await _fromCdn(appId, kind);
    }
    if (bytes != null) {
      try {
        await file.parent.create(recursive: true);
        await file.writeAsBytes(bytes, flush: true);
      } on FileSystemException {
        // Cache is best effort.
      }
    }
    return bytes;
  }

  Future<Uint8List?> _fromDeck(ApiClient api, String appId, ArtKind kind) async {
    try {
      final req = await api.httpClient
          .getUrl(api.pairing.baseUri().replace(path: '/api/v1/games/$appId/art/${kind.wire}'))
          .timeout(const Duration(seconds: 10));
      req.headers.set(HttpHeaders.authorizationHeader, 'Bearer ${api.pairing.token}');
      final resp = await req.close().timeout(const Duration(seconds: 10));
      return await _read(resp);
    } catch (e) {
      Log.d('art: deck ${kind.wire} unavailable (${e.runtimeType})');
      return null;
    }
  }

  Future<Uint8List?> _fromCdn(String appId, ArtKind kind) async {
    try {
      final uri = cdnBase!.resolve('$appId/${kind.cdnFile}');
      final req = await _cdn.getUrl(uri).timeout(const Duration(seconds: 10));
      final resp = await req.close().timeout(const Duration(seconds: 10));
      return await _read(resp);
    } catch (e) {
      Log.d('art: cdn ${kind.wire} unavailable (${e.runtimeType})');
      return null;
    }
  }

  Future<Uint8List?> _read(HttpClientResponse resp) async {
    if (resp.statusCode != 200 || resp.contentLength > maxBytes) {
      await resp.drain<void>();
      return null;
    }
    final b = BytesBuilder(copy: false);
    await for (final chunk in resp) {
      b.add(chunk);
      if (b.length > maxBytes) return null;
    }
    final bytes = b.takeBytes();
    return isImage(bytes) ? bytes : null;
  }

  /// JPEG, PNG or WebP magic bytes (never hand arbitrary data to the decoder).
  static bool isImage(List<int> b) {
    if (b.length < 12) return false;
    final jpeg = b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF;
    final png = b[0] == 0x89 && b[1] == 0x50 && b[2] == 0x4E && b[3] == 0x47;
    final webp = b[0] == 0x52 && b[1] == 0x49 && b[2] == 0x46 && b[3] == 0x46 &&
        b[8] == 0x57 && b[9] == 0x45 && b[10] == 0x42 && b[11] == 0x50;
    return jpeg || png || webp;
  }
}
