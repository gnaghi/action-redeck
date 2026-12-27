// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../state/app_controller.dart';
import '../../values/value_codec.dart';
import '../texts.dart';
import '../widgets/dialogs.dart';
import '../widgets/type_help.dart';
import '../widgets/value_field.dart';
import '../widgets/zero_results_help.dart';

const _knownFirst = ['exact', 'between', 'unknown'];
const _knownNext = [
  'exact',
  'changed',
  'unchanged',
  'increased',
  'decreased',
  'between',
  'increased_by',
  'decreased_by',
];
const _valueModes = {'exact', 'increased_by', 'decreased_by'};

/// New scan when there are no results, next scan otherwise. Every option
/// shown comes from GET /capabilities.
class ScanScreen extends StatefulWidget {
  const ScanScreen({super.key, required this.controller, required this.onGoToGame});
  final AppController controller;
  final VoidCallback onGoToGame;
  @override
  State<ScanScreen> createState() => _ScanScreenState();
}

class _ScanScreenState extends State<ScanScreen> {
  final _form = GlobalKey<FormState>();
  final _value = TextEditingController();
  final _min = TextEditingController();
  final _max = TextEditingController();
  String? _comparison;
  String? _mode;
  bool _busy = false;

  AppController get c => widget.controller;

  @override
  void dispose() {
    _value.dispose();
    _min.dispose();
    _max.dispose();
    super.dispose();
  }

  List<ValueType> get _types => [
        for (final w in c.caps?.types ?? const <String>[]) ?ValueType.fromWire(w)
      ];

  /// Number and bytes tiles; strings are grouped under one "texte" tile.
  List<ValueType> get _plainTypes => [for (final t in _types) if (!t.isString) t];
  List<ValueType> get _stringTypes => [for (final t in _types) if (t.isString) t];

  List<String> _firstModes(ValueType type) =>
      [for (final m in _knownFirst) if (c.caps?.firstFor(type.wire).contains(m) ?? false) m];
  List<String> _nextModes(ValueType type) =>
      [for (final m in _knownNext) if (c.caps?.nextFor(type.wire).contains(m) ?? false) m];

  /// What the user picked in [modes] if the Deck still offers it, else the first.
  static String? _current(List<String> modes, String? picked) =>
      modes.contains(picked) ? picked : modes.firstOrNull;

  bool get _wildcards => c.caps?.wildcards ?? false;

  bool _ignoreCaseOffered(ValueType type) => c.caps?.ignoreCaseFor(type.wire) ?? false;
  bool get _ignoreCase => c.prefs.getBool('scan.ignore_case') ?? false;

  /// Required encoded length of a next exact value for bytes and strings.
  int? _nextSize(ValueType type) => type.isVariable ? c.scanValueSize : null;

  void _selectText() {
    final strings = _stringTypes;
    if (strings.isEmpty) return;
    final saved = ValueType.fromWire(c.prefs.getString('scan.string_type'));
    final pick = saved != null && strings.contains(saved) ? saved : strings.first;
    c.chooseScanType(pick.wire);
  }

  /// The user's last explicit choice, else "all" when offered, else int32.
  ValueType get _type {
    final saved = ValueType.fromWire(c.scanTypeChoice);
    final types = _types;
    if (saved != null && types.contains(saved)) return saved;
    if (types.contains(ValueType.all)) return ValueType.all;
    if (types.contains(ValueType.int32)) return ValueType.int32;
    return types.isEmpty ? ValueType.int32 : types.first;
  }

  String? get _floatMode {
    final modes = c.caps?.floatModes ?? const <String>[];
    if (modes.isEmpty) return null;
    final saved = c.prefs.getString('scan.float_mode');
    if (saved != null && modes.contains(saved)) return saved;
    return modes.contains('rounded') ? 'rounded' : modes.first;
  }

  Future<void> _run(Future<void> Function() f) async {
    setState(() => _busy = true);
    try {
      await f();
    } on ApiException catch (e) {
      if (mounted) showError(context, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// Validator of the max field: min must be <= max.
  String? _minMaxCheck(ValueType type) {
    try {
      final lo = normalizeValue(type, _min.text);
      final hi = normalizeValue(type, _max.text);
      final bad = type.isFloat || type.isAll
          ? double.parse(lo) > double.parse(hi)
          : (type.isInt && BigInt.parse(lo) > BigInt.parse(hi));
      return bad ? l10n(context).valErrMinMax : null;
    } on ValueException {
      return null; // the field validators report it
    }
  }

  Future<void> _startFirst(String comparison) async {
    final type = _type;
    if (!_form.currentState!.validate()) return;
    await _run(() => c.firstScan(
          type: type.wire,
          comparison: comparison,
          value: comparison == 'exact'
              ? normalizeValue(type, _value.text, allowWildcards: _wildcards)
              : null,
          min: comparison == 'between' ? normalizeValue(type, _min.text) : null,
          max: comparison == 'between' ? normalizeValue(type, _max.text) : null,
          floatMode: type.isFloat ? _floatMode : null,
          ignoreCase: _ignoreCaseOffered(type) && comparison == 'exact' ? _ignoreCase : null,
        ));
  }

  Future<void> _startNext(ValueType type, String mode) async {
    if (!_form.currentState!.validate()) return;
    await _run(() => c.nextScan(
          mode: mode,
          value: _valueModes.contains(mode)
              ? normalizeValue(type, _value.text,
                  allowWildcards: _wildcards && mode == 'exact',
                  exactSize: mode == 'exact' ? _nextSize(type) : null)
              : null,
          min: mode == 'between' ? normalizeValue(type, _min.text) : null,
          max: mode == 'between' ? normalizeValue(type, _max.text) : null,
          ignoreCase: _ignoreCaseOffered(type) && mode == 'exact' ? _ignoreCase : null,
        ));
  }

  Widget _ignoreCaseToggle(ValueType type) {
    if (!_ignoreCaseOffered(type)) return const SizedBox.shrink();
    final t = l10n(context);
    return SwitchListTile(
      key: const Key('ignore-case'),
      contentPadding: EdgeInsets.zero,
      value: _ignoreCase,
      onChanged: c.scan != null
          ? null
          : (v) => setState(() => unawaited(c.prefs.setBool('scan.ignore_case', v))),
      title: Text(t.scanIgnoreCase),
      subtitle: Text(t.scanIgnoreCaseHint),
    );
  }

  /// Type tiles: numbers, bytes, and one "texte" tile (disabled while the
  /// Deck offers no string type) with its encoding choice.
  Widget _typePicker(ValueType type) {
    final t = l10n(context);
    final strings = _stringTypes;
    final disabled = _busy || c.scan != null;
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Wrap(spacing: 8, runSpacing: 8, children: [
        for (final v in _plainTypes)
          ChoiceChip(
            key: Key('type-${v.wire}'),
            label: Text(typeLabel(context, v.wire)),
            selected: v == type,
            onSelected: disabled ? null : (_) => setState(() => c.chooseScanType(v.wire)),
          ),
        ChoiceChip(
          key: const Key('type-text'),
          avatar: const Icon(Icons.text_fields, size: 18),
          label: Text(t.typeText),
          selected: type.isString,
          onSelected: disabled || strings.isEmpty ? null : (_) => setState(_selectText),
        ),
      ]),
      if (type.isString && strings.length > 1) ...[
        const SizedBox(height: 12),
        Wrap(spacing: 8, children: [
          for (final v in strings)
            ChoiceChip(
              key: Key('enc-${v.wire}'),
              label: Text(v == ValueType.stringUtf8 ? 'UTF-8' : 'UTF-16'),
              selected: v == type,
              onSelected: disabled
                  ? null
                  : (_) => setState(() {
                        c.chooseScanType(v.wire);
                        unawaited(c.prefs.setString('scan.string_type', v.wire));
                      }),
            ),
        ]),
      ],
    ]);
  }

  Widget _valueField(ValueType type, {required bool allowWildcards, int? exactSize}) {
    final t = l10n(context);
    final bytesHint = _wildcards ? t.scanBytesHintWildcards : t.scanBytesHint;
    return ValueField(
      key: const Key('value'),
      controller: _value,
      type: type,
      label: type.isString ? t.scanText : t.scanValue,
      allowWildcards: allowWildcards,
      exactSize: exactSize,
      hint: type == ValueType.bytes ? bytesHint : null,
    );
  }

  /// One chip per comparison, mode or rounding; [keyPrefix] names them for the
  /// tests.
  Widget _chips(String keyPrefix, List<String> items, String? selected,
      String Function(String) label, void Function(String) onSel) {
    return Wrap(spacing: 8, runSpacing: 8, children: [
      for (final i in items)
        ChoiceChip(
          key: Key('$keyPrefix-$i'),
          label: Text(label(i)),
          selected: i == selected,
          onSelected: _busy || c.scan != null ? null : (_) => setState(() => onSel(i)),
        ),
    ]);
  }

  Widget _section(String title, Widget child, {Widget? action}) => Padding(
        padding: const EdgeInsets.only(bottom: 20),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            Text(title, style: Theme.of(context).textTheme.titleSmall),
            ?action,
          ]),
          const SizedBox(height: 8),
          child,
        ]),
      );

  Widget _minMaxFields(ValueType type) {
    final t = l10n(context);
    return Row(children: [
      Expanded(
        child: ValueField(
          key: const Key('min'),
          controller: _min,
          type: type,
          label: t.scanMin,
        ),
      ),
      const SizedBox(width: 12),
      Expanded(
        child: ValueField(
          key: const Key('max'),
          controller: _max,
          type: type,
          label: t.scanMax,
          extraValidator: (_) => _minMaxCheck(type),
        ),
      ),
    ]);
  }

  Widget _pauseToggle() {
    if (c.caps?.pauseDuringScan != true) return const SizedBox.shrink();
    final t = l10n(context);
    return SwitchListTile(
      key: const Key('pause-toggle'),
      contentPadding: EdgeInsets.zero,
      value: c.pauseDuringScan,
      onChanged: c.scan != null ? null : (v) => setState(() => c.pauseDuringScan = v),
      title: Text(t.scanPause),
      subtitle: Text(t.scanPauseHint),
    );
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final s = c.session;
    if (s == null || !s.attached) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Text(t.needAttach, textAlign: TextAlign.center),
            const SizedBox(height: 16),
            FilledButton(onPressed: widget.onGoToGame, child: Text(t.goToGame)),
          ]),
        ),
      );
    }
    final hasResults = s.round > 0;
    return Form(
      key: _form,
      child: Column(children: [
        Expanded(child: hasResults ? _nextForm(s.type, s.round, s.count) : _firstForm()),
        _bottomBar(hasResults),
      ]),
    );
  }

  Widget _firstForm() {
    final t = l10n(context);
    final type = _type;
    final comps = _firstModes(type);
    final comparison = _current(comps, _comparison);
    // Own key: the two forms must not share their scroll position.
    return ListView(key: const Key('first-form'), padding: const EdgeInsets.all(16), children: [
      Text(t.newScanTitle, style: Theme.of(context).textTheme.headlineSmall),
      const SizedBox(height: 16),
      _section(t.scanType, _typePicker(type), action: const TypeHelpButton()),
      if (comps.length > 1)
        _section(
          t.scanComparison,
          _chips('cmp', comps, comparison, (m) => comparisonLabel(context, m),
              (m) => _comparison = m),
        ),
      if (type.isAll && _types.any((v) => !v.isAll && _firstModes(v).contains('unknown')))
        Padding(
          padding: const EdgeInsets.only(bottom: 16),
          child: Text(t.scanAllNoUnknown, key: const Key('all-no-unknown')),
        ),
      if (comps.isEmpty) Text(t.noModes),
      if (comparison == 'exact')
        _section(t.scanValue, _valueField(type, allowWildcards: _wildcards)),
      if (comparison == 'exact') _ignoreCaseToggle(type),
      if (comparison == 'between') _section('${t.scanMin} / ${t.scanMax}', _minMaxFields(type)),
      if (type.isFloat && _floatMode != null)
        _section(
          t.scanFloatMode,
          _chips('fm', c.caps!.floatModes, _floatMode, (m) => floatModeLabel(context, m),
              (m) => unawaited(c.prefs.setString('scan.float_mode', m))),
        ),
      _pauseToggle(),
    ]);
  }

  Widget _nextForm(String? typeWire, int round, int count) {
    final t = l10n(context);
    final type = ValueType.fromWire(typeWire) ?? _type;
    final modes = _nextModes(type);
    final mode = _current(modes, _mode);
    return ListView(key: const Key('next-form'), padding: const EdgeInsets.all(16), children: [
      Text(t.nextScanTitle, style: Theme.of(context).textTheme.headlineSmall),
      const SizedBox(height: 4),
      Text(t.scanRound(round, count, typeLabel(context, type.wire)), key: const Key('round-info')),
      const SizedBox(height: 16),
      if (count == 0 && c.scan == null) ...[
        ZeroResultsHelp(controller: c, busy: _busy, run: _run),
        const SizedBox(height: 16),
      ],
      if (modes.isEmpty) Text(t.noModes),
      if (modes.length > 1)
        _section(
          t.scanComparison,
          _chips('mode', modes, mode, (m) => nextModeLabel(context, m), (m) => _mode = m),
        ),
      if (_valueModes.contains(mode))
        _section(
          t.scanValue,
          _valueField(
            type,
            allowWildcards: _wildcards && mode == 'exact',
            exactSize: mode == 'exact' ? _nextSize(type) : null,
          ),
        ),
      if (mode == 'exact') _ignoreCaseToggle(type),
      if (mode == 'between') _section('${t.scanMin} / ${t.scanMax}', _minMaxFields(type)),
      _pauseToggle(),
      const SizedBox(height: 8),
      _undoAndReset(),
    ]);
  }

  Widget _undoAndReset() {
    final t = l10n(context);
    final idle = !_busy && c.scan == null;
    return Row(children: [
      Expanded(
        child: OutlinedButton.icon(
          key: const Key('undo'),
          onPressed: c.canUndo && idle ? () => _run(c.undo) : null,
          icon: const Icon(Icons.undo),
          label: Text(t.scanUndo),
        ),
      ),
      const SizedBox(width: 12),
      Expanded(
        child: OutlinedButton.icon(
          key: const Key('reset'),
          onPressed: idle ? _confirmReset : null,
          icon: const Icon(Icons.restart_alt),
          label: Text(t.scanNew),
        ),
      ),
    ]);
  }

  Future<void> _confirmReset() async {
    final t = l10n(context);
    final ok = await confirm(context, body: t.scanResetConfirm, ok: t.scanReset);
    if (ok) await _run(c.reset);
  }

  Widget _bottomBar(bool next) {
    final t = l10n(context);
    final scan = c.scan;
    if (scan != null) return const SizedBox.shrink(); // progress bar is in the shell
    final type = next ? (ValueType.fromWire(c.session?.type) ?? _type) : _type;
    final action =
        next ? _current(_nextModes(type), _mode) : _current(_firstModes(type), _comparison);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
      child: SizedBox(
        width: double.infinity,
        child: FilledButton.icon(
          key: const Key('scan-start'),
          onPressed: action == null || _busy
              ? null
              : () => next ? _startNext(type, action) : _startFirst(action),
          icon: const Icon(Icons.search),
          label: Text(t.scanStart),
        ),
      ),
    );
  }
}
