// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_client.dart';
import '../../api/api_error.dart';
import '../../api/tables.dart';
import '../../state/app_controller.dart';
import '../../values/value_codec.dart';
import '../cheats/table_actions.dart';
import '../cheats/table_texts.dart';
import '../texts.dart';
import '../theme.dart';

/// One "I can see this value" row.
class _Known {
  _Known([this.entry]);
  CtEntry? entry;
  final text = TextEditingController();
}

/// "Retrouver les valeurs": the player types one or two numbers shown by the
/// game, the Deck finds the whole block, the player checks the preview and
/// every value goes to the watchlist (or, with [addMissing] false, only
/// replaces the addresses of entries already there).
class LocateScreen extends StatefulWidget {
  const LocateScreen({
    super.key,
    required this.controller,
    required this.tableId,
    required this.symbol,
    required this.entries,
    required this.addMissing,
  });
  final AppController controller;
  final String tableId;
  final String symbol;
  final List<CtEntry> entries;
  final bool addMissing;
  @override
  State<LocateScreen> createState() => _LocateScreenState();
}

class _LocateScreenState extends State<LocateScreen> {
  final _form = GlobalKey<FormState>();

  /// Values a player can read on screen and type: numbers.
  late final List<CtEntry> _choices = [
    for (final e in widget.entries)
      if (ValueType.fromWire(e.type) case final vt? when vt.isNumeric && !vt.isAll) e
  ];
  late final List<_Known> _known = [_Known(_choices.length == 1 ? _choices.single : null)];
  RequestCancel? _running;
  LocateResult? _result;
  LocateMatch? _chosen;
  Object? _error;

  /// Process the shown matches were found in.
  String? _session;
  bool _saving = false;

  AppController get c => widget.controller;

  @override
  void dispose() {
    _running?.cancel(); // The Deck stops searching when nobody listens.
    for (final k in _known) {
      k.text.dispose();
    }
    super.dispose();
  }

  /// Any edit makes the shown matches obsolete.
  void _edited() {
    if (_result == null && _error == null) return;
    setState(() {
      _result = null;
      _chosen = null;
      _error = null;
    });
  }

  /// Games write 8 127 with (thin, no-break) spaces.
  static String _clean(String s) => s.replaceAll(RegExp(r'[\s\u00a0\u202f\u2009]'), '');

  Future<void> _search() async {
    if (!_form.currentState!.validate()) return;
    FocusScope.of(context).unfocus();
    final cancel = RequestCancel();
    final sid = c.sessionId;
    setState(() {
      _running = cancel;
      _result = null;
      _chosen = null;
      _error = null;
    });
    LocateResult? result;
    Object? error;
    try {
      if (sid == null) throw ApiException(status: 0, code: 'no_process');
      result = await c.tables.locate(
          widget.tableId,
          widget.symbol,
          [
            for (final k in _known)
              (
                entry: k.entry!.id,
                value: normalizeValue(ValueType.fromWire(k.entry!.type)!, _clean(k.text.text)),
              )
          ],
          cancel);
      c.checkSession(sid);
    } on ApiException catch (e) {
      result = null;
      error = e;
    }
    if (!mounted || cancel.cancelled && !(error is ApiException && error.code == 'timeout')) {
      if (mounted) setState(() => _running = null);
      return;
    }
    setState(() {
      _running = null;
      _session = sid;
      _error = error;
      _result = result;
      if (result?.obvious case final match?) {
        _chosen = match;
      } else if (result != null && result.matches.isNotEmpty && _canAddRow && _known.length == 1) {
        _known.add(_Known()); // The next step: a second value.
      }
    });
  }

  bool get _canAddRow {
    final max = c.caps?.limits.locateKnown ?? 8;
    return _known.length < max && _known.length < _choices.length;
  }

  CtEntry? _entry(String id) {
    for (final e in widget.entries) {
      if (e.id == id) return e;
    }
    return null;
  }

  /// Values of [m] in the order of the table.
  List<(CtEntry, LocatedItem)> _values(LocateMatch m) => [
        for (final i in m.items)
          if (_entry(i.entry) case final e?) (e, i)
      ];

  Future<void> _use() async {
    final values = [
      for (final (e, i) in _values(_chosen!)) ?locatedValue(e, i.addr)
    ];
    final messenger = ScaffoldMessenger.of(context);
    final nav = Navigator.of(context);
    setState(() => _saving = true);
    try {
      c.checkSession(_session);
      final r = await storeLocated(c, widget.tableId, values, addMissing: widget.addMissing);
      if (!mounted) return;
      final text = locatedText(context, r, added: widget.addMissing);
      nav.popUntil((route) => route.isFirst);
      c.tabIndex = 3;
      messenger
        ..hideCurrentSnackBar()
        ..showSnackBar(SnackBar(content: Text(text)));
    } on ApiException catch (e) {
      if (!mounted) return;
      setState(() {
        _result = null;
        _chosen = null;
        _error = e;
      });
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  void _removeRow(int i) {
    final k = _known[i];
    setState(() => _known.removeAt(i));
    _edited();
    // The field still uses the controller in this frame.
    WidgetsBinding.instance.addPostFrameCallback((_) => k.text.dispose());
  }

  Widget _knownRow(int i) {
    final k = _known[i];
    return Card(
      key: ObjectKey(k),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [
            Expanded(child: _entryPicker(i, k)),
            if (_known.length > 1)
              IconButton(
                key: Key('known-remove-$i'),
                tooltip: l10n(context).locateRemoveKnown,
                onPressed: _running != null ? null : () => _removeRow(i),
                icon: const Icon(Icons.close),
              ),
          ]),
          const SizedBox(height: 12),
          _numberField(i, k),
        ]),
      ),
    );
  }

  Widget _entryPicker(int i, _Known k) {
    final t = l10n(context);
    return DropdownButtonFormField<CtEntry>(
      key: Key('known-entry-$i'),
      initialValue: k.entry,
      isExpanded: true,
      decoration: InputDecoration(labelText: t.locateWhich, errorMaxLines: 2),
      items: [
        for (final e in _choices)
          DropdownMenuItem(
            value: e,
            child: Text(_labelOf(e), overflow: TextOverflow.ellipsis),
          )
      ],
      onChanged: _running != null
          ? null
          : (v) {
              k.entry = v;
              _edited();
            },
      validator: (v) {
        if (v == null) return t.locatePick;
        return _known.any((o) => o != k && o.entry == v) ? t.locateTwice : null;
      },
    );
  }

  Widget _numberField(int i, _Known k) {
    final t = l10n(context);
    return TextFormField(
      key: Key('known-value-$i'),
      controller: k.text,
      enabled: _running == null,
      keyboardType: const TextInputType.numberWithOptions(signed: true, decimal: true),
      autocorrect: false,
      enableSuggestions: false,
      style: const TextStyle(fontSize: 20),
      textInputAction: TextInputAction.search,
      decoration: InputDecoration(labelText: t.locateNumber, errorMaxLines: 3),
      onChanged: (_) => _edited(),
      onFieldSubmitted: (_) => _search(),
      validator: (v) {
        final type = ValueType.fromWire(k.entry?.type) ?? ValueType.float64;
        return switch (validateValue(type, _clean(v ?? ''))) {
          null => null,
          ValueError.empty => t.valErrEmpty,
          _ => t.valErrNumber,
        };
      },
    );
  }

  static String _labelOf(CtEntry e) => e.label.isEmpty ? e.id : e.label;

  static String _valueOf(CtEntry e, LocatedItem i) => i.value == null ? '—' : e.display(i.value!);

  Widget _note(String text, {Color? color, IconData? icon, Key? key}) => Padding(
        key: key,
        padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 8),
        child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          if (icon != null) ...[Icon(icon, color: color), const SizedBox(width: 10)],
          Expanded(child: Text(text, style: TextStyle(color: color))),
        ]),
      );

  Widget _preview(LocateMatch m) {
    final t = l10n(context);
    final single = _result!.matches.length == 1 && !_result!.truncated;
    final children = [
      _note(
        identical(m, _result!.obvious) ? t.locateOne : t.locateChosen,
        color: Tokens.accent,
        icon: Icons.check_circle_outline,
      ),
      Card(
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
          child: Column(children: [
            for (final (e, i) in _values(m))
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 6),
                child: Row(children: [
                  Expanded(child: Text(_labelOf(e))),
                  const SizedBox(width: 12),
                  Flexible(
                    child: Text(_valueOf(e, i),
                        key: Key('preview-${e.id}'),
                        textAlign: TextAlign.end,
                        style: const TextStyle(fontSize: 18, fontWeight: FontWeight.w600)),
                  ),
                ]),
              ),
          ]),
        ),
      ),
      if (!single)
        TextButton(
            key: const Key('locate-back'),
            onPressed: () => setState(() => _chosen = null),
            child: Text(t.locateBack)),
    ];
    return Column(
      key: const Key('locate-preview'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: children,
    );
  }

  List<Widget> _candidates(LocateResult r) {
    final t = l10n(context);
    return [
      if (_known.length < _choices.length || _known.length > 1)
        _note(
          t.locateMany,
          color: Tokens.warn,
          icon: Icons.help_outline,
          key: const Key('locate-many'),
        ),
      _note(t.locateManyPick),
      for (final (n, m) in r.matches.indexed)
        Card(
          child: ListTile(
            key: Key('candidate-$n'),
            onTap: () => setState(() => _chosen = m),
            title: Text(t.locateCandidate(n + 1)),
            subtitle: Text(
              [for (final (e, i) in _values(m)) '${_labelOf(e)} ${_valueOf(e, i)}'].join(' · '),
              maxLines: 4,
              overflow: TextOverflow.ellipsis,
            ),
            trailing: const Icon(Icons.chevron_right),
          ),
        ),
      if (r.truncated) _note(t.locateManyMore),
    ];
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: Text(l10n(context).locateTitle)),
        body: SafeArea(
          child: Column(children: [
            Expanded(
              child: Form(
                key: _form,
                child: SingleChildScrollView(
                  key: const Key('locate-list'),
                  padding: const EdgeInsets.all(12),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: _content(),
                  ),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(12, 8, 12, 12),
              child: SizedBox(width: double.infinity, child: _mainButton()),
            ),
          ]),
        ),
      );

  List<Widget> _content() {
    final t = l10n(context);
    final running = _running != null;
    final result = _result;
    final chosen = _chosen;
    return [
      _note(t.locateIntro),
      if (result != null && result.matches.isEmpty)
        _note(
          t.locateNone,
          color: Tokens.warn,
          icon: Icons.search_off,
          key: const Key('locate-none'),
        ),
      if (_error != null)
        _note(
          tableErrorText(context, _error!, TableOp.locate),
          color: Tokens.warn,
          icon: Icons.error_outline,
          key: const Key('locate-error'),
        ),
      for (var i = 0; i < _known.length; i++) _knownRow(i),
      if (_canAddRow && !running)
        Align(
          alignment: Alignment.centerLeft,
          child: TextButton.icon(
            key: const Key('known-add'),
            onPressed: () => setState(() => _known.add(_Known())),
            icon: const Icon(Icons.add),
            label: Text(t.locateAddKnown),
          ),
        ),
      if (running) ...[
        const SizedBox(height: 12),
        const LinearProgressIndicator(),
        _note(t.locateSearching),
      ],
      if (chosen != null)
        _preview(chosen)
      else if (result != null && result.matches.isNotEmpty)
        ..._candidates(result),
    ];
  }

  /// The next step: stop the search, use the match, or search.
  Widget _mainButton() {
    final t = l10n(context);
    if (_running != null) {
      return OutlinedButton.icon(
        key: const Key('locate-cancel'),
        onPressed: () => _running?.cancel(),
        icon: const Icon(Icons.stop),
        label: Text(t.cancel),
      );
    }
    if (_chosen case final chosen?) {
      final n = _values(chosen).length;
      return FilledButton.icon(
        key: const Key('locate-use'),
        onPressed: _saving ? null : () => unawaited(_use()),
        icon: const Icon(Icons.visibility),
        label: Text(widget.addMissing ? t.valueAddAll(n) : t.locateUse(n)),
      );
    }
    return FilledButton.icon(
      key: const Key('locate-search'),
      onPressed: () => unawaited(_search()),
      icon: const Icon(Icons.search),
      label: Text(t.locateSearch),
    );
  }
}
