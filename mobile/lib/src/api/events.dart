// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';

import '../pairing/pairing.dart';
import '../util/backoff.dart';
import '../util/log.dart';
import 'api_error.dart';

enum ConnState { idle, connecting, online, offline, unauthorized }

/// WebSocket `/api/v1/events` with automatic reconnect.
///
/// Each attempt first runs [preflight] (the controller re-reads
/// `GET /session` there, which also detects a revoked token: a 401 stops the
/// loop in [ConnState.unauthorized]). The WebSocket then opens with the
/// bearer header on the same pinned HttpClient as the REST calls.
class EventsConnection {
  EventsConnection({
    required this.pairing,
    required this.httpClient,
    required this.preflight,
    Backoff? backoff,
  }) : backoff = backoff ?? Backoff();

  final PairingInfo pairing;
  final HttpClient httpClient;
  final Future<void> Function() preflight;
  final Backoff backoff;

  final ValueNotifier<ConnState> state = ValueNotifier(ConnState.idle);
  final StreamController<Map<String, dynamic>> _events = StreamController.broadcast();
  Stream<Map<String, dynamic>> get events => _events.stream;

  WebSocket? _ws;
  Timer? _retry;
  bool _running = false;
  bool _connecting = false;
  int _generation = 0;

  void start() {
    if (_running) return;
    _running = true;
    unawaited(_connect());
  }

  /// Reconnects now (app resumed, user tapped the indicator...).
  void kick({bool force = false}) {
    if (!_running) {
      start();
      return;
    }
    backoff.reset();
    if (force) _dropSocket();
    if (_ws == null && !_connecting) {
      _retry?.cancel();
      unawaited(_connect());
    }
  }

  Future<void> stop() async {
    _running = false;
    _retry?.cancel();
    _dropSocket();
    state.value = ConnState.idle;
  }

  Future<void> dispose() async {
    await stop();
    await _events.close();
    state.dispose();
  }

  void _dropSocket() {
    _generation++;
    final ws = _ws;
    _ws = null;
    if (ws != null) {
      ws.pingInterval = null; // cancels the ping timer synchronously
      unawaited(ws.close().catchError((_) {}));
    }
  }

  Future<void> _connect() async {
    if (!_running || _connecting) return;
    _connecting = true;
    final gen = ++_generation;
    state.value = ConnState.connecting;
    try {
      await preflight();
      if (!_running || gen != _generation) return;
      final ws = await WebSocket.connect(
        pairing.eventsUri().toString(),
        headers: {HttpHeaders.authorizationHeader: 'Bearer ${pairing.token}'},
        customClient: httpClient,
      ).timeout(const Duration(seconds: 10));
      if (!_running || gen != _generation) {
        unawaited(ws.close());
        return;
      }
      ws.pingInterval = const Duration(seconds: 15);
      _ws = ws;
      backoff.reset();
      state.value = ConnState.online;
      Log.d('events: connected');
      ws.listen(
        (data) {
          if (data is! String) return;
          try {
            final j = jsonDecode(data);
            if (j is Map && !_events.isClosed) _events.add(j.cast<String, dynamic>());
          } on FormatException {
            Log.d('events: bad frame ignored');
          }
        },
        onDone: () => _onLost(gen),
        onError: (Object _) => _onLost(gen),
        cancelOnError: true,
      );
    } on ApiException catch (e) {
      if (e.status == 401) {
        Log.d('events: unauthorized, stop reconnecting');
        _running = false;
        state.value = ConnState.unauthorized;
        return;
      }
      _schedule(gen, e.retryAfter);
    } catch (e) {
      Log.d('events: connect failed (${e.runtimeType})');
      _schedule(gen, null);
    } finally {
      _connecting = false;
    }
  }

  void _onLost(int gen) {
    if (gen != _generation) return;
    _ws?.pingInterval = null;
    _ws = null;
    Log.d('events: connection lost');
    _schedule(gen, null);
  }

  void _schedule(int gen, Duration? atLeast) {
    if (!_running) return;
    state.value = ConnState.offline;
    var d = backoff.next();
    if (atLeast != null && atLeast > d) d = atLeast;
    _retry?.cancel();
    _retry = Timer(d, () => unawaited(_connect()));
  }
}
