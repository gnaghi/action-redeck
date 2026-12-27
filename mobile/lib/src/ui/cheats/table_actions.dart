// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:typed_data';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/tables.dart';
import '../../state/app_controller.dart';
import '../../state/watchlist.dart';
import '../../util/device_files.dart';
import '../../values/value_codec.dart';
import '../watchlist/locate_screen.dart';
import 'table_texts.dart';
import '../texts.dart';

/// [e] at [addr] as a watchable value; null if its type cannot be read.
LocatedValue? locatedValue(CtEntry e, String addr) {
  final vt = ValueType.fromWire(e.type);
  if (vt == null || vt.isAll || (vt == ValueType.bytes && e.size == null)) return null;
  return (
    entry: e.id,
    label: e.label,
    type: vt.wire,
    size: vt.isVariable ? e.size : null,
    addr: addr,
  );
}

/// Stores [values] in the watchlist and removes the freezes left on the
/// addresses they replace. Creates no freeze.
Future<LocatedOutcome> storeLocated(AppController c, String table, List<LocatedValue> values,
    {required bool addMissing}) async {
  final w = c.watchlist;
  // A permanent address is kept if it leads to the place just found.
  final entries = {for (final v in values) v.entry};
  for (final e in w.items) {
    if (e.hasPointer && e.source?.table == table && entries.contains(e.source!.entry)) {
      await c.pointerAddress(e);
    }
  }
  final before = {for (final e in w.items) e.id: (w.addressOf(e), c.frozenEntry(e))};
  final r = w.applyLocated(
    table,
    values,
    addMissing: addMissing,
    knownTables: {...c.tables.ids, table},
  );
  for (final e in w.items) {
    final (old, f) = before[e.id] ?? (null, null);
    if (f != null && old != w.addressOf(e)) await c.unfreeze(f.id);
  }
  return r;
}

/// Adds table values whose address the Deck knows. A pointer chain from a
/// module is stored as such (it survives restarts); the others as the
/// address of this session, or `module`+`offset` when inside a module.
Future<LocatedOutcome> addResolved(AppController c, String table, Iterable<CtEntry> entries) async {
  final w = c.watchlist;
  final plain = <LocatedValue>[];
  var added = 0, skipped = 0;
  for (final e in entries) {
    final a = e.address;
    if (e.resolved == null || w.follows(table, e.id, orLost: true)) continue;
    final v = locatedValue(e, e.resolved!);
    if (v == null) continue;
    // The table may spell the module in another case than the Deck.
    final module = a?.module == null ? null : w.moduleName(a!.module!) ?? a.module!;
    if (a == null || a.pointer.isEmpty || module == null) {
      plain.add(v);
    } else if (w.add(WatchEntry(
      id: WatchEntry.newId(),
      type: v.type,
      label: WatchEntry.clampLabel(e.label.isEmpty ? '$module+${a.offset}' : e.label),
      size: v.size,
      module: module,
      offset: a.offset,
      pointer: a.pointer,
      source: WatchSource(table, e.id),
    ))) {
      added++;
    } else {
      skipped++;
    }
  }
  final r = await storeLocated(c, table, plain, addMissing: true);
  return LocatedOutcome(r.updated, r.added + added, r.skipped + skipped);
}

String locatedText(BuildContext context, LocatedOutcome r, {required bool added}) {
  final t = l10n(context);
  return [
    added ? t.valuesAdded(r.added + r.updated) : t.valuesRestored(r.updated),
    if (r.skipped > 0) t.valuesSkipped(r.skipped),
  ].join('\n');
}

/// How [relocate] ended: [impossible] was explained to the user, [left]
/// means the search by value was abandoned.
enum Relocation { found, left, impossible }

/// "Retrouver": finds the entries of the table of [entry] (by default the first
/// stale one) that have to be found again. What the Deck can resolve alone is
/// updated at once; values behind a symbol open the search by value.
Future<Relocation> relocate(BuildContext context, AppController c, {WatchEntry? entry}) async {
  final w = c.watchlist;
  final stale = [for (final e in w.items) if (w.needsFind(e) && e.source != null) e];
  final pick = entry ?? stale.firstOrNull;
  if (pick?.source == null) return Relocation.impossible;
  final sid = c.sessionId;
  final id = pick!.source!.table;
  final CtTable table;
  try {
    table = await c.tables.open(id);
    c.checkSession(sid);
  } on ApiException catch (e) {
    if (context.mounted) await showTableError(context, e, TableOp.open);
    // Without its table a value can only be searched by hand; anything else
    // may work at the next try.
    return e.status == 404 ? Relocation.impossible : Relocation.left;
  }
  final mine = [for (final e in stale) if (e.source!.table == id) ?table.find(e.source!.entry)];
  final direct = [
    for (final e in mine)
      if (e.resolved != null) ?locatedValue(e, e.resolved!)
  ];
  LocatedOutcome? done;
  try {
    if (direct.isNotEmpty) done = await storeLocated(c, id, direct, addMissing: false);
  } on ApiException catch (e) {
    if (context.mounted) await showTableError(context, e, TableOp.open);
    return Relocation.left;
  }
  if (!context.mounted) return Relocation.left;
  final picked = table.find(pick.source!.entry);
  final target = picked != null && picked.locatable
      ? picked
      : (entry == null ? mine.where((e) => e.locatable).firstOrNull : null);
  if (target != null) {
    final symbol = table.locateGroups.entries.firstWhere((g) => g.value.contains(target)).key;
    await openLocate(context, c, table, symbol, addMissing: false);
    final now = w.byId(pick.id);
    return now == null || w.needsFind(now) ? Relocation.left : Relocation.found;
  } else if (done != null && done.updated > 0) {
    showInfo(context, locatedText(context, done, added: false));
    final now = w.byId(pick.id);
    return now == null || w.needsFind(now) ? Relocation.impossible : Relocation.found;
  } else {
    showInfo(
      context,
      picked == null ? l10n(context).tableErrGone : l10n(context).valueNotLocatable,
    );
    return Relocation.impossible;
  }
}

/// "Retrouver les valeurs" for the values of [table] behind [symbol].
Future<void> openLocate(BuildContext context, AppController c, CtTable table, String symbol,
        {required bool addMissing}) =>
    Navigator.of(context).push(MaterialPageRoute<void>(
      builder: (_) => LocateScreen(
        controller: c,
        tableId: table.id,
        symbol: symbol,
        entries: table.locateGroups[symbol] ?? const [],
        addMissing: addMissing,
      ),
    ));

/// Name proposed for an exported file.
String exportFileName(String name) {
  final n = tableName(name).replaceAll(RegExp(r'[<>:"|?*]'), '_');
  return '${n.isEmpty ? 'table' : n}.CT';
}

/// Gets a .CT file from the Deck and saves it where the user wants.
Future<void> exportFile(BuildContext context, DeviceFiles files, String name,
    Future<Uint8List> Function() download) async {
  final t = l10n(context);
  try {
    final bytes = await download();
    final ok = await files.save(name: exportFileName(name), bytes: bytes);
    if (ok && context.mounted) showInfo(context, t.tableExported);
  } on Exception catch (e) {
    if (context.mounted) await showTableError(context, e, TableOp.export);
  }
}
