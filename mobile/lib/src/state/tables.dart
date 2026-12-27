// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/api_client.dart';
import '../api/api_error.dart';
import '../api/tables.dart';

/// Cheat Engine tables of the current game, stored on the Deck. The key is the
/// one of the watchlist.
class TablesState extends ChangeNotifier {
  TablesState(this._prefs);
  final SharedPreferences _prefs;

  String? _key;
  ApiClient? _api;
  int _seq = 0;
  bool _disposed = false;

  /// Null until the Deck answered.
  List<TableSummary>? items;
  ApiException? error;
  bool loading = false;

  /// Trees already opened, by table id; patch states follow `patch_state`.
  final Map<String, CtTable> _trees = {};

  String? get key => _key;
  CtTable? tree(String id) => _trees[id];

  /// Tables known to be on the Deck.
  Set<String> get ids => {for (final t in items ?? const <TableSummary>[]) t.id};

  /// Shows the tables of [key]; both null while there is no game or when the
  /// Deck has no table support.
  Future<void> load(String? key, ApiClient? api) async {
    if (key == _key && identical(api, _api) && (loading || (items != null && error == null))) {
      return;
    }
    if (key != _key || !identical(api, _api)) {
      items = null;
      _trees.clear();
    }
    _key = key;
    _api = api;
    await refresh();
  }

  Future<void> refresh() async {
    final seq = ++_seq;
    final api = _api, key = _key;
    if (api == null || key == null) {
      items = null;
      error = null;
      loading = false;
      _notify();
      return;
    }
    loading = true;
    _notify();
    try {
      final list = await api.tables(key);
      if (seq != _seq) return;
      items = list;
      error = null;
    } on ApiException catch (e) {
      if (seq != _seq) return;
      error = e;
    }
    loading = false;
    _notify();
  }

  /// The Deck and the game, or an error the screens know how to explain.
  (ApiClient, String) _need() {
    final api = _api, key = _key;
    if (api == null || key == null) throw ApiException(status: 0, code: 'network');
    return (api, key);
  }

  /// Reads the tree of [id] again (addresses and patch states).
  Future<CtTable> open(String id) async {
    final (api, key) = _need();
    final t = await api.table(key, id);
    if (key == _key) {
      _trees[id] = t;
      _notify();
    }
    return t;
  }

  Future<TableSummary?> import(String name, Uint8List file) async {
    final (api, key) = _need();
    final t = await api.importTable(key, name, file);
    if (key == _key) await refresh();
    return t;
  }

  Future<void> delete(String id) async {
    final (api, key) = _need();
    await api.deleteTable(key, id);
    _trees.remove(id);
    unawaited(_prefs.remove(_confirmKey(id)));
    await refresh();
  }

  /// Removes one cheat made with the app; the Deck undoes it first.
  Future<void> deleteCheat(String entry) async {
    final (api, key) = _need();
    await api.deleteCheat(key, entry);
    await refresh();
  }

  Future<Uint8List> export(String id) async {
    final (api, key) = _need();
    return api.exportTable(key, id);
  }

  Future<LocateResult> locate(String id, String symbol, List<({String entry, String value})> known,
      RequestCancel cancel) async {
    final (api, key) = _need();
    return api.locate(key, id, symbol: symbol, known: known, cancel: cancel);
  }

  /// Turns the cheat [entry] on or off; returns its new state.
  Future<PatchState> setPatch(
    String id,
    String entry, {
    required bool enabled,
    required bool confirm,
  }) async {
    final (api, key) = _need();
    final s = await api.setPatch(key, id, entry, enabled: enabled, confirm: confirm);
    _setState(key, id, entry, s);
    return s;
  }

  void onPatchEvent(Map<String, dynamic> e) => _setState(
    e['key']?.toString(),
    e['table']?.toString() ?? '',
    e['entry']?.toString() ?? '',
    PatchState.fromWire(e['state']),
  );

  void _setState(String? key, String id, String entry, PatchState s) {
    final t = _trees[id];
    if (key != _key || t == null) return;
    _trees[id] = t.withPatchState(entry, s);
    _notify();
  }

  String _confirmKey(String id) => 'table.confirmed.$_key.$id';

  /// The user read and accepted what an on/off cheat does, for this table.
  bool confirmed(String id) => _prefs.getBool(_confirmKey(id)) ?? false;
  void setConfirmed(String id) => unawaited(_prefs.setBool(_confirmKey(id), true));

  void _notify() {
    if (!_disposed) notifyListeners();
  }

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }
}
