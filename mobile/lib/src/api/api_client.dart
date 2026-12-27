// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import '../pairing/pairing.dart';
import '../util/log.dart';
import 'api_error.dart';
import 'cheats.dart';
import 'json.dart';
import 'models.dart';
import 'pointers.dart';
import 'tables.dart';
import 'transport.dart';

/// Lets a screen give up a running request: the connection is closed, which is
/// how the Deck learns that nobody waits for the answer.
class RequestCancel {
  bool _cancelled = false;
  void Function()? _abort;
  bool get cancelled => _cancelled;
  void cancel() {
    _cancelled = true;
    _abort?.call();
  }
}

/// Thin JSON client for /api/v1 over dart:io (no http package).
class ApiClient {
  ApiClient(this.pairing, {HttpClient? client, this.timeout = const Duration(seconds: 10)}) {
    _client = client ??
        createPinnedClient(pairing, onMismatch: (_) => _pinMismatch = true);
    Log.addSecret(pairing.token);
  }

  final PairingInfo pairing;
  final Duration timeout;
  late final HttpClient _client;
  bool _pinMismatch = false;

  /// Maximum response body accepted (protects against a runaway server).
  static const maxBody = 16 * 1024 * 1024;

  HttpClient get httpClient => _client;

  void close() => _client.close(force: true);

  Future<(int, Object?)> _send(String method, String path,
      {Map<String, String>? query, Object? body, Duration? timeout, RequestCancel? cancel}) async {
    final (status, bytes) =
        await _sendBytes(method, path, query: query, body: body, timeout: timeout, cancel: cancel);
    try {
      final text = utf8.decode(bytes);
      return (status, text.trim().isEmpty ? null : jsonDecode(text));
    } on FormatException {
      throw ApiException(status: 0, code: 'bad_response');
    }
  }

  /// [body]: a `Uint8List` is sent as it is, anything else as JSON.
  Future<(int, Uint8List)> _sendBytes(String method, String path,
      {Map<String, String>? query, Object? body, Duration? timeout, RequestCancel? cancel}) async {
    // Path segments (watchlist keys, table and entry ids) are encoded by the
    // callers: Uri.replace keeps valid escapes.
    final uri = pairing.baseUri().replace(path: path, queryParameters: query);
    _pinMismatch = false;
    final c = cancel ?? RequestCancel();
    try {
      return await _doSend(method, uri, body, c).timeout(timeout ?? this.timeout, onTimeout: () {
        c.cancel();
        throw TimeoutException(null);
      });
    } on ApiException {
      rethrow;
    } on TimeoutException {
      throw ApiException(status: 0, code: 'timeout');
    } on HandshakeException {
      throw ApiException(status: 0, code: _pinMismatch ? 'tls_pin_mismatch' : 'tls');
    } on SocketException {
      throw ApiException(status: 0, code: 'network');
    } on HttpException {
      throw ApiException(status: 0, code: 'network');
    } on FormatException {
      throw ApiException(status: 0, code: 'bad_response');
    }
  }

  Future<(int, Uint8List)> _doSend(
    String method,
    Uri uri,
    Object? body,
    RequestCancel cancel,
  ) async {
    final req = await _client.openUrl(method, uri);
    cancel._abort = req.abort;
    if (cancel.cancelled) req.abort();
    req.headers.set(HttpHeaders.authorizationHeader, 'Bearer ${pairing.token}');
    req.headers.set(HttpHeaders.acceptHeader, 'application/json');
    if (body is Uint8List) {
      req.headers.contentType = ContentType.binary;
      req.contentLength = body.length;
      req.add(body);
    } else if (body != null) {
      final bytes = utf8.encode(jsonEncode(body));
      req.headers.contentType = ContentType.json;
      req.contentLength = bytes.length;
      req.add(bytes);
    }
    final resp = await req.close();
    final chunks = BytesBuilder(copy: false);
    await for (final c in resp) {
      chunks.add(c);
      if (chunks.length > maxBody) throw ApiException(status: 0, code: 'bad_response');
    }
    final bytes = chunks.takeBytes();
    final status = resp.statusCode;
    Log.d('$method ${uri.path} -> $status');
    if (status >= 200 && status < 300) return (status, bytes);
    final text = utf8.decode(bytes);
    final Object? json = text.trim().isEmpty ? null : jsonDecode(text);
    final ra = int.tryParse(resp.headers.value(HttpHeaders.retryAfterHeader) ?? '');
    throw ApiException.fromBody(
      status,
      json,
      retryAfter: ra == null ? null : Duration(seconds: ra),
    );
  }

  Json _obj(Object? j) => j is Map ? j.cast<String, dynamic>() : <String, dynamic>{};

  Future<Capabilities> capabilities() async =>
      Capabilities.fromJson(_obj((await _send('GET', '/api/v1/capabilities')).$2));

  Future<GameInfo?> game() async =>
      GameInfo.fromResponse((await _send('GET', '/api/v1/game')).$2);

  Future<List<Candidate>> processes({bool all = false}) async {
    final (_, j) = await _send('GET', '/api/v1/processes', query: {'all': '$all'});
    final list = j is List ? j : (j is Map ? (j['processes'] ?? j['items']) : null);
    if (list is! List) return const [];
    return [
      for (final e in list)
        if (e is Map) Candidate.fromJson(e.cast<String, dynamic>())
    ];
  }

  Future<void> attach(int pid) async {
    await _send('POST', '/api/v1/attach', body: {'pid': pid});
  }

  /// POST /detach; idempotent. Returns the number of cheats the Deck could not
  /// undo.
  Future<int> detach() async {
    final (_, j) = await _send('POST', '/api/v1/detach', body: const <String, dynamic>{});
    return asInt(_obj(j)['restore_failed']);
  }

  Future<SessionState> session() async =>
      SessionState.fromJson(_obj((await _send('GET', '/api/v1/session')).$2));

  Future<String> firstScan({
    required String type,
    required String comparison,
    String? value,
    String? min,
    String? max,
    String? floatMode,
    bool? ignoreCase,
    required bool pause,
  }) async {
    final body = <String, dynamic>{
      'type': type,
      'comparison': comparison,
      'value': ?value,
      'min': ?min,
      'max': ?max,
      'float_mode': ?floatMode,
      'ignore_case': ?ignoreCase,
      'pause': pause,
    };
    final (_, j) = await _send('POST', '/api/v1/scan/first', body: body);
    return _obj(j)['scan_id']?.toString() ?? '';
  }

  Future<String> nextScan({
    required String mode,
    String? value,
    String? min,
    String? max,
    bool? ignoreCase,
    required bool pause,
  }) async {
    final body = <String, dynamic>{
      'mode': mode,
      'value': ?value,
      'min': ?min,
      'max': ?max,
      'ignore_case': ?ignoreCase,
      'pause': pause,
    };
    final (_, j) = await _send('POST', '/api/v1/scan/next', body: body);
    return _obj(j)['scan_id']?.toString() ?? '';
  }

  Future<void> cancelScan() async {
    await _send('POST', '/api/v1/scan/cancel');
  }

  Future<void> undo() async {
    await _send('POST', '/api/v1/scan/undo');
  }

  Future<void> reset() async {
    await _send('POST', '/api/v1/scan/reset');
  }

  Future<ResultsPage> results({int offset = 0, int limit = 100}) async {
    final (_, j) = await _send('GET', '/api/v1/results',
        query: {'offset': '$offset', 'limit': '${limit.clamp(1, 500)}'});
    return ResultsPage.fromJson(_obj(j));
  }

  /// POST /read. `size` is required for `bytes` and optional for strings; leave
  /// it null for numbers.
  Future<List<ReadItem>> read(List<({String addr, String type, int? size})> items) => readItems([
        for (final i in items) {'addr': i.addr, 'type': i.type, 'size': ?i.size}
      ]);

  /// POST /read with full items: `module`+`offset` and `pointer` are accepted
  /// besides `addr`, the answer carries the final address.
  Future<List<ReadItem>> readItems(List<Json> items) async {
    if (items.isEmpty) return const [];
    final (_, j) = await _send('POST', '/api/v1/read', body: {'items': items});
    final list = _obj(j)['items'];
    if (list is! List) return const [];
    return [
      for (final e in list)
        if (e is Map) ReadItem.fromJson(e.cast<String, dynamic>())
    ];
  }

  /// Names the game gives to the values at [addrs]; the others are absent.
  Future<Map<String, ({String name, String object})>> names(List<String> addrs) async {
    if (addrs.isEmpty) return const {};
    final list = _obj((await _send('POST', '/api/v1/names', body: {'addrs': addrs})).$2)['items'];
    return {
      if (list is List)
        for (final e in list)
          if (e is Map && e['name'] is String && (e['name'] as String).isNotEmpty)
            '${e['addr']}': (name: e['name'] as String, object: '${e['object'] ?? ''}'),
    };
  }

  /// POST /write. 200 and 207 both return a [WriteOutcome]; 428 and 403
  /// surface as [ApiException] (`confirmation_required`, `write_guard`).
  Future<WriteOutcome> write({
    required String type,
    required String value,
    required List<String> addrs,
    bool confirm = false,
  }) async {
    if (addrs.isEmpty) throw ArgumentError('addrs must not be empty');
    try {
      final (_, j) = await _send('POST', '/api/v1/write',
          body: {'type': type, 'value': value, 'addrs': addrs, 'confirm': confirm});
      final o = _obj(j);
      // 207 may be a bare outcome or wrapped in the error envelope.
      if (o['error'] is Map && (o['error'] as Map)['details'] is Map) {
        return WriteOutcome.fromJson(
            ((o['error'] as Map)['details'] as Map).cast<String, dynamic>());
      }
      if (!o.containsKey('requested')) {
        return WriteOutcome(requested: addrs.length, written: addrs.length, failed: const []);
      }
      return WriteOutcome.fromJson(o);
    } on ApiException catch (e) {
      if (e.code == 'partial_write' && e.details.containsKey('requested')) {
        return WriteOutcome.fromJson(e.details);
      }
      rethrow;
    }
  }

  // ---- Freeze, modules, watchlists ----

  /// POST /freeze (all or nothing). 428 / 403 / 400 surface as
  /// [ApiException] like a write.
  Future<List<FreezeItem>> freeze(
    List<FreezeRequest> items, {
    int? intervalMs,
    bool confirm = false,
  }) async {
    final (_, j) = await _send('POST', '/api/v1/freeze', body: {
      'items': [for (final i in items) i.toJson()],
      'interval_ms': ?intervalMs,
      'confirm': confirm,
    });
    return asList(_obj(j)['items'], FreezeItem.fromJson);
  }

  Future<FreezeState> freezeState() async =>
      FreezeState.fromJson(_obj((await _send('GET', '/api/v1/freeze')).$2));

  Future<void> unfreeze(String id) async {
    await _send('DELETE', '/api/v1/freeze/${Uri.encodeComponent(id)}');
  }

  Future<int> clearFreezes() async {
    final (_, j) = await _send('POST', '/api/v1/freeze/clear');
    return asInt(_obj(j)['removed']);
  }

  Future<List<ModuleInfo>> modules() async {
    final (_, j) = await _send('GET', '/api/v1/modules');
    return asList(_obj(j)['items'], ModuleInfo.fromJson);
  }

  /// GET /watchlists/{key}: `(entries, updated_at)`; empty list when the
  /// Deck never stored one.
  Future<(List<Json>, String?)> getWatchlist(String key) async {
    final (_, j) = await _send('GET', '/api/v1/watchlists/${Uri.encodeComponent(key)}');
    return _watchlist(j);
  }

  Future<(List<Json>, String?)> putWatchlist(String key, List<Json> entries) async {
    final (_, j) = await _send('PUT', '/api/v1/watchlists/${Uri.encodeComponent(key)}',
        body: {'entries': entries});
    return _watchlist(j);
  }

  /// Watchlist as a .CT file built by the Deck.
  Future<Uint8List> exportWatchlist(String key) async =>
      (await _sendBytes('GET', '/api/v1/watchlists/${Uri.encodeComponent(key)}/export')).$2;

  // ---- Cheat Engine tables ----

  static String _table(String key, [String? id]) {
    final base = '/api/v1/tables/${Uri.encodeComponent(key)}';
    return id == null ? base : '$base/${Uri.encodeComponent(id)}';
  }

  Future<List<TableSummary>> tables(String key) async {
    final (_, j) = await _send('GET', _table(key));
    return asList(_obj(j)['items'], TableSummary.fromJson);
  }

  Future<CtTable> table(String key, String id) async => CtTable.fromJson({
    ..._obj((await _send('GET', _table(key, id), timeout: _slow)).$2),
    'id': id,
  });

  /// Uploads a .CT file as it is; the Deck parses and checks it.
  Future<TableSummary?> importTable(String key, String name, Uint8List file) async {
    final (_, j) = await _send(
      'POST',
      _table(key),
      query: {'name': name},
      body: file,
      timeout: _slow,
    );
    return TableSummary.fromJson(j);
  }

  Future<void> deleteTable(String key, String id) async {
    await _send('DELETE', _table(key, id), timeout: _slow);
  }

  /// The original file, unchanged.
  Future<Uint8List> exportTable(String key, String id) async =>
      (await _sendBytes('GET', '${_table(key, id)}/export', timeout: _slow)).$2;

  /// Turns an on/off cheat on or off. Neither bytes nor addresses are ever
  /// sent: the Deck takes them from the table.
  Future<PatchState> setPatch(String key, String id, String entry,
      {required bool enabled, required bool confirm}) async {
    final (_, j) = await _send('POST', '${_table(key, id)}/patches/${Uri.encodeComponent(entry)}',
        body: {'enabled': enabled, 'confirm': confirm}, timeout: _slow);
    return PatchState.fromWire(_obj(j)['state']);
  }

  /// Read-only search of the block of [symbol] from known values; up to 30 s
  /// on the Deck, stopped when [cancel] closes the connection.
  Future<LocateResult> locate(String key, String id,
      {required String symbol,
      required List<({String entry, String value})> known,
      RequestCancel? cancel}) async {
    final (_, j) = await _send('POST', '${_table(key, id)}/locate',
        body: {
          'symbol': symbol,
          'known': [for (final k in known) {'entry': k.entry, 'value': k.value}],
        },
        timeout: _slow,
        cancel: cancel);
    return LocateResult.fromJson(_obj(j));
  }

  // ---- Permanent addresses ----

  static String _pointers(String key, [String? rest]) =>
      '/api/v1/pointers/${Uri.encodeComponent(key)}${rest == null ? '' : '/$rest'}';

  Future<List<KeepSearch>> keepSearches(String key) async {
    final (_, j) = await _send('GET', _pointers(key));
    return asList(_obj(j)['items'], KeepSearch.fromJson);
  }

  /// Starts a search; its progress and its end come as `pointer_*` events.
  Future<String> startKeepSearch(String key, List<Json> targets) async {
    final (_, j) = await _send('POST', _pointers(key), body: {'targets': targets});
    return _obj(j)['scan_id']?.toString() ?? '';
  }

  Future<void> cancelKeepSearch(String key) async {
    await _send('POST', _pointers(key, 'cancel'));
  }

  /// Keeps only the paths that lead to [targets] (entry id → address) in the
  /// attached process.
  /// [processToken]: process the addresses were found in; the Deck refuses
  /// them for another one.
  Future<KeepSearch> verifyKeepSearch(String key, String id, Map<String, String> targets,
      {String? processToken}) async {
    final (_, j) = await _send('POST', _pointers(key, '${Uri.encodeComponent(id)}/verify'),
        body: {
          'targets': [for (final t in targets.entries) {'id': t.key, 'addr': t.value}],
          'process_token': ?processToken,
        },
        timeout: _slow);
    return KeepSearch.fromJson(j) ?? (throw ApiException(status: 0, code: 'bad_response'));
  }

  Future<void> deleteKeepSearch(String key, String id) async {
    await _send('DELETE', _pointers(key, Uri.encodeComponent(id)));
  }

  // ---- Making a cheat ----

  static String _cheats(String key, String rest) =>
      '/api/v1/cheats/${Uri.encodeComponent(key)}$rest';

  /// Watches what writes the value at [addr]; the news come as `cheat_watch`
  /// events.
  Future<CheatWatch> startCheatWatch(String key, String addr, String type) async {
    final (_, j) = await _send('POST', _cheats(key, '/watch'), body: {'addr': addr, 'type': type});
    return CheatWatch.fromJson(j) ?? (throw ApiException(status: 0, code: 'bad_response'));
  }

  Future<void> stopCheatWatch(String key) async {
    await _send('DELETE', _cheats(key, '/watch'));
  }

  /// Returns the table and the entry of the new cheat, which is off.
  Future<(String, String)> makeCheat(String key,
      {required String watchId,
      required String writer,
      required CheatEffect effect,
      required String number,
      required String label}) async {
    final (_, j) = await _send('POST', _cheats(key, ''),
        body: {
          'watch_id': watchId,
          'writer': writer,
          'effect': effect.wire,
          'number': number,
          'label': label,
        },
        timeout: _slow);
    final o = _obj(j);
    return ('${o['table']}', '${o['entry']}');
  }

  Future<void> deleteCheat(String key, String entry) async {
    await _send('DELETE', _cheats(key, '/${Uri.encodeComponent(entry)}'), timeout: _slow);
  }

  /// Longer than the 30 s the Deck gives itself.
  Duration get _slow =>
      timeout > const Duration(seconds: 40) ? timeout : const Duration(seconds: 40);

  (List<Json>, String?) _watchlist(Object? j) {
    final o = _obj(j);
    final list = o['entries'];
    return (
      list is List ? [for (final e in list) if (e is Map) e.cast<String, dynamic>()] : <Json>[],
      o['updated_at']?.toString(),
    );
  }
}
