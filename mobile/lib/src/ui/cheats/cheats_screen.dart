// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/art_repository.dart';
import '../../api/tables.dart';
import '../../state/app_controller.dart';
import '../../util/device_files.dart';
import 'table_screen.dart';
import 'table_texts.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/game_art.dart';

/// Cheats tab: the Cheat Engine tables of the current game, stored on the Deck,
/// and their import from the phone.
class CheatsScreen extends StatefulWidget {
  const CheatsScreen({super.key, required this.controller, this.files = const DeviceFiles()});
  final AppController controller;
  final DeviceFiles files;
  @override
  State<CheatsScreen> createState() => _CheatsScreenState();
}

class _CheatsScreenState extends State<CheatsScreen> {
  bool _busy = false;
  bool _pendingAsked = false;

  AppController get c => widget.controller;

  /// Tables can be listed and imported now.
  bool get _ready => c.tablesSupported && c.tables.key != null && c.api != null;

  @override
  void initState() {
    super.initState();
    c.tables.addListener(_changed);
    _changed();
  }

  @override
  void dispose() {
    c.tables.removeListener(_changed);
    super.dispose();
  }

  void _changed() {
    if (!_pendingAsked && _ready) {
      _pendingAsked = true;
      // A file picked just before Android destroyed the app's activity.
      unawaited(_import(widget.files.takePending));
    }
    if (mounted) setState(() {});
  }

  Future<void> _import(Future<PickedFile?> Function() pick) async {
    try {
      final f = await pick();
      if (f == null || !mounted) return; // Cancelled.
      final limits = c.caps?.limits;
      if (limits != null && f.bytes.length > limits.tableBytes) {
        throw const FileException(FileProblem.tooLarge);
      }
      setState(() => _busy = true);
      final name = tableName(f.name);
      final table = await c.tables.import(name.isEmpty ? 'table' : name, f.bytes);
      if (!mounted) return;
      showInfo(
        context,
        l10n(context).cheatsImported(table?.name.isNotEmpty == true ? table!.name : name),
      );
      if (table != null) unawaited(_open(table));
    } on Exception catch (e) {
      if (mounted) await showTableError(context, e, TableOp.import);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _pick() async {
    final max = c.caps?.limits.tables ?? 20;
    if ((c.tables.items?.length ?? 0) >= max) {
      await showTableError(
        context,
        ApiException(status: 409, code: 'full', details: {'max': max}),
        TableOp.import,
      );
      return;
    }
    await _import(() => widget.files.open(maxBytes: c.caps?.limits.tableBytes ?? 2 * 1024 * 1024));
  }

  Future<void> _open(TableSummary s) => Navigator.of(context).push(MaterialPageRoute<void>(
        builder: (_) => TableScreen(controller: c, table: s, files: widget.files),
      ));

  Widget _header() {
    final t = l10n(context);
    final game = c.game;
    return Row(crossAxisAlignment: CrossAxisAlignment.center, children: [
      ClipRRect(
        borderRadius: BorderRadius.circular(12),
        child: SizedBox(
          key: const Key('cheats-capsule'),
          width: 72,
          height: 108,
          child: game == null
              ? const ColoredBox(color: Tokens.surface, child: Icon(Icons.sports_esports, size: 40))
              : GameArt(controller: c, appId: game.appId, kind: ArtKind.capsule),
        ),
      ),
      const SizedBox(width: 16),
      Expanded(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(t.cheatsTitle, style: Theme.of(context).textTheme.headlineSmall),
          const SizedBox(height: 6),
          Text(game?.name ?? t.cheatsNoGame, style: const TextStyle(color: Tokens.text2)),
        ]),
      ),
    ]);
  }

  Widget _updateHint() {
    final t = l10n(context);
    return Card(
      key: const Key('cheats-update'),
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            const Icon(Icons.system_update_alt, color: Tokens.accent),
            const SizedBox(width: 8),
            Expanded(
              child: Text(t.cheatsUpdateTitle, style: Theme.of(context).textTheme.titleMedium),
            ),
          ]),
          const SizedBox(height: 8),
          Text(t.cheatsUpdateBody),
        ]),
      ),
    );
  }

  Widget _tile(TableSummary s) {
    final t = l10n(context);
    return Card(
      child: ListTile(
        key: Key('table-${s.id}'),
        minTileHeight: 72,
        onTap: () => unawaited(_open(s)),
        leading: const Icon(Icons.auto_fix_high, color: Tokens.accent),
        title: Text(
          s.name.isEmpty ? t.tableUnnamed : s.name,
          maxLines: 2,
          overflow: TextOverflow.ellipsis,
        ),
        subtitle: Text([
          if (s.patches > 0) t.tableCountPatches(s.patches),
          if (s.values > 0) t.tableCountValues(s.values),
          if (s.unsupported > 0) t.tableCountUnsupported(s.unsupported),
        ].join(' · ')),
        trailing: const Icon(Icons.chevron_right),
      ),
    );
  }

  List<Widget> _tables() {
    final t = l10n(context);
    final items = c.tables.items;
    if (items == null && c.tables.error == null) {
      return const [
        Padding(
          padding: EdgeInsets.all(24),
          child: Center(child: CircularProgressIndicator()),
        ),
      ];
    }
    return [
      if (c.tables.error != null)
        Card(
          child: ListTile(
            leading: const Icon(Icons.cloud_off_outlined, color: Tokens.warn),
            title: Text(t.cheatsLoadFailed),
            trailing: TextButton(
                key: const Key('tables-retry'),
                onPressed: () => unawaited(c.tables.refresh()),
                child: Text(t.retry)),
          ),
        ),
      if (items != null && items.isEmpty)
        Padding(
          key: const Key('tables-empty'),
          padding: const EdgeInsets.all(16),
          child: Text(t.cheatsNoTables),
        ),
      for (final s in items ?? const <TableSummary>[]) _tile(s),
      if (c.makeCheatsSupported && items != null && !items.any((s) => s.made))
        Padding(
          key: const Key('make-hint'),
          padding: const EdgeInsets.all(16),
          child: Text(t.makeHint, style: const TextStyle(color: Tokens.text2)),
        ),
    ];
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Column(children: [
      Expanded(
        child: RefreshIndicator(
          onRefresh: c.tables.refresh,
          child: ListView(
            physics: const AlwaysScrollableScrollPhysics(),
            padding: const EdgeInsets.all(16),
            children: [
              _header(),
              const SizedBox(height: 16),
              // Nothing before the Deck answered: no update hint by mistake.
              if (c.caps != null && !c.tablesSupported) _updateHint(),
              if (_ready) ..._tables(),
            ],
          ),
        ),
      ),
      // Primary action within thumb reach.
      if (_ready)
        Padding(
          padding: const EdgeInsets.fromLTRB(12, 0, 12, 12),
          child: SizedBox(
            width: double.infinity,
            child: FilledButton.icon(
              key: const Key('table-import'),
              onPressed: _busy ? null : () => unawaited(_pick()),
              icon: _busy
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.file_open_outlined),
              label: Text(_busy ? t.cheatsImporting : t.cheatsImport),
            ),
          ),
        ),
    ]);
  }
}
