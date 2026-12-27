// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/cheats.dart';
import '../../api/tables.dart';
import '../../state/app_controller.dart';
import '../../state/watchlist.dart';
import '../../values/value_codec.dart';
import '../watchlist/freeze_actions.dart';
import '../widgets/guard_dialogs.dart';
import 'table_screen.dart';
import 'table_texts.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/dialogs.dart';

/// A cheat can be made from [e]: a number whose place is known now.
bool canMakeCheat(AppController c, WatchEntry e) =>
    c.makeCheatsSupported &&
    c.session?.attached == true &&
    (ValueType.fromWire(e.type)?.isNumeric ?? false) &&
    ValueType.fromWire(e.type)?.isAll != true &&
    c.watchlist.addressOf(e) != null;

/// A value to make a cheat of.
class CheatTarget {
  const CheatTarget({required this.label, required this.addr, required this.type});
  final String label;
  final String addr;
  final String type;
}

/// Opens "Créer un cheat" for [e].
Future<void> makeCheat(BuildContext context, AppController c, WatchEntry e) async {
  final addr = c.watchlist.addressOf(e);
  if (addr == null) return;
  final target = CheatTarget(label: e.label.isEmpty ? addr : e.label, addr: addr, type: e.type);
  await makeCheats(context, c, [target],
      onUnfrozen: () => c.watchlist.setFreezeValue(e.id, null));
}

/// Opens "Créer un cheat" for [targets], one after the other. A frozen value
/// never moves: the freeze goes first, if the user agrees.
Future<void> makeCheats(BuildContext context, AppController c, List<CheatTarget> targets,
    {VoidCallback? onUnfrozen}) async {
  final t = l10n(context);
  if (targets.isEmpty) return;
  if (!await passGuards(context, c)) return;
  for (final x in targets) {
    if (!context.mounted) return;
    final frozen = c.frozenAt(x.addr, x.type);
    if (frozen == null) continue;
    final ok = await confirm(
      context,
      key: const Key('make-unfreeze'),
      body: t.makeUnfreeze(x.label),
      okKey: const Key('make-unfreeze-ok'),
      ok: t.actionUnfreeze,
    );
    if (!ok || !context.mounted || !await unfreezeWithReport(context, c, frozen.id)) return;
    onUnfrozen?.call();
  }
  if (!context.mounted) return;
  await Navigator.of(context).push(MaterialPageRoute<void>(
    builder: (_) => MakeCheatScreen(controller: c, targets: targets),
  ));
}

/// The user plays, the Deck tells what changes the value, and one of these
/// becomes an on/off cheat.
class MakeCheatScreen extends StatefulWidget {
  const MakeCheatScreen({super.key, required this.controller, required this.targets});
  final AppController controller;
  final List<CheatTarget> targets;
  @override
  State<MakeCheatScreen> createState() => _MakeCheatScreenState();
}

class _MakeCheatScreenState extends State<MakeCheatScreen> {
  CheatWatch? _watch;
  Object? _error;
  bool _starting = false;
  bool _making = false;
  bool _left = false;
  String? _session;

  int _index = 0;

  /// Last choice: proposed again for the next value.
  _Choice? _last;

  /// Table and entry of the last cheat made.
  (String, String)? _made;

  AppController get c => widget.controller;
  CheatTarget get _target => widget.targets[_index];
  bool get _more => _index + 1 < widget.targets.length;

  @override
  void initState() {
    super.initState();
    _session = c.sessionId;
    c.cheatWatch.addListener(_onWatch);
    c.addListener(_onController);
    unawaited(_start());
  }

  @override
  void dispose() {
    _left = true;
    c.cheatWatch.removeListener(_onWatch);
    c.removeListener(_onController);
    _stop();
    super.dispose();
  }

  void _stop() {
    final api = c.api, key = c.gameKey;
    if (_watch?.running == true && api != null && key != null) {
      unawaited(api.stopCheatWatch(key).catchError((_) {}));
    }
  }

  void _onWatch() {
    final w = c.cheatWatch.value;
    if (w != null && w.id == _watch?.id && mounted) setState(() => _watch = w);
  }

  /// The address only holds for the process it was found in.
  void _onController() {
    if (_session == c.sessionId || !mounted) return;
    _session = c.sessionId;
    setState(() {
      _watch = null;
      _error = ApiException(status: 409, code: 'process_lost');
    });
  }

  Future<void> _start() async {
    final api = c.api, key = c.gameKey;
    if (_starting) return;
    setState(() {
      _starting = true;
      _error = null;
      _watch = null;
    });
    try {
      if (api == null || key == null) throw ApiException(status: 0, code: 'network');
      final w = await api.startCheatWatch(key, _target.addr, _target.type);
      _watch = w;
      if (_left) return _stop(); // left meanwhile
      // Events may have come before the answer.
      final last = c.cheatWatch.value;
      if (last != null && last.id == w.id) _watch = last;
    } on ApiException catch (e) {
      _error = e;
    } finally {
      _starting = false;
      if (mounted) setState(() {});
    }
  }

  Future<void> _pick(CheatWriter w) async {
    final t = l10n(context);
    final choice = await showModalBottomSheet<_Choice>(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (_) => _EffectSheet(label: _target.label, writer: w, last: _last),
    );
    final api = c.api, key = c.gameKey, watch = _watch;
    if (choice == null || !mounted || api == null || key == null || watch == null) return;
    setState(() => _making = true);
    try {
      _made = await api.makeCheat(key,
          watchId: watch.id,
          writer: w.id,
          effect: choice.effect,
          number: choice.number,
          label: choice.name);
      if (!mounted) return;
      _last = choice;
      showInfo(context, t.makeDone(choice.name));
      _next();
    } on ApiException catch (e) {
      if (mounted) await showTableError(context, e, TableOp.make, title: t.makeRefused);
    } finally {
      if (mounted) setState(() => _making = false);
    }
  }

  /// Goes to the next value, or to the cheats made.
  void _next() {
    if (_more) {
      // The Deck ends the previous watch itself; a stop sent now could end
      // the new one.
      setState(() => _index++);
      unawaited(_start());
      return;
    }
    _stop();
    _watch = null;
    unawaited(_finish());
  }

  Future<void> _finish() async {
    final t = l10n(context);
    final made = _made;
    if (made == null) {
      Navigator.of(context).pop();
      return;
    }
    try {
      await c.tables.refresh();
    } on ApiException {
      // The table is opened anyway.
    }
    if (!mounted) return;
    final TableSummary? summary = c.tables.items?.where((x) => x.id == made.$1).firstOrNull;
    await Navigator.of(context).pushReplacement(MaterialPageRoute<void>(
      builder: (_) => TableScreen(
          controller: c,
          table: summary ?? TableSummary(id: made.$1, name: t.makeTable, made: true),
          highlight: made.$2),
    ));
  }

  Widget _writer(CheatWriter w) {
    final t = l10n(context);
    final usable = w.effects.isNotEmpty;
    final (title, icon, color) = switch ((w.ups > 0, w.downs > 0)) {
      (true, true) => (t.makeBoth, Icons.swap_vert, Tokens.accent),
      (true, false) => (t.makeUp, Icons.trending_up, Tokens.accent),
      (false, true) => (t.makeDown, Icons.trending_down, Tokens.warn),
      _ => (t.makeSame, Icons.drag_handle, Tokens.text2),
    };
    return Card(
      key: Key('writer-${w.id}'),
      margin: const EdgeInsets.fromLTRB(12, 8, 12, 0),
      child: ListTile(
        minTileHeight: 72,
        enabled: usable && !_making,
        onTap: () => unawaited(_pick(w)),
        leading: Icon(icon, color: usable ? color : null),
        title: Text(title),
        subtitle: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          if (w.from != null && w.to != null) Text('${w.from} → ${w.to}', style: mono),
          Text(t.makeHits(w.hits)),
          if (!usable)
            Text(
              w.reason == 'own_code' ? t.makeOwn : t.makeUnusable,
              style: const TextStyle(color: Tokens.warn),
            )
          else if ((w.shared ?? 0) > 0)
            Text(t.makeShared(w.shared!), style: const TextStyle(color: Tokens.warn))
          else if (w.shared == 0)
            Text(t.makeAlone),
        ]),
        trailing: usable ? const Icon(Icons.chevron_right) : null,
      ),
    );
  }

  @override
  Widget build(BuildContext context) => Scaffold(
        appBar: AppBar(title: Text(l10n(context).makeTitle)),
        body: SafeArea(
          child: ListView(
            key: const Key('make-list'),
            padding: const EdgeInsets.only(bottom: 24),
            children: [
              if (widget.targets.length > 1) _stepBar(),
              _header(),
              if (_error != null) ..._errorPart() else ..._watchPart(),
            ],
          ),
        ),
      );

  Widget _stepBar() {
    final t = l10n(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 8, 0),
      child: Row(children: [
        Expanded(
          child: Text(
            t.makeStep(_index + 1, widget.targets.length),
            key: const Key('make-step'),
            style: const TextStyle(color: Tokens.text2),
          ),
        ),
        TextButton(
          key: const Key('make-skip'),
          onPressed: _starting || _making ? null : _next,
          child: Text(_more ? t.makeSkip : t.makeFinish),
        ),
      ]),
    );
  }

  Widget _header() {
    final value = _watch?.value;
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
      child: Row(children: [
        Expanded(
          child: Text(_target.label, style: Theme.of(context).textTheme.headlineSmall),
        ),
        if (value != null)
          Text(
            value,
            key: const Key('make-value'),
            style: const TextStyle(fontSize: 24, fontWeight: FontWeight.w600),
          ),
      ]),
    );
  }

  List<Widget> _errorPart() {
    final gone = _session == null || (_error as ApiException).code == 'process_lost';
    return [
      Padding(
        key: const Key('make-error'),
        padding: const EdgeInsets.all(16),
        child: Text(
          tableErrorText(context, _error!, TableOp.make),
          style: const TextStyle(color: Tokens.warn),
        ),
      ),
      if (!gone) _startButton('make-retry', l10n(context).retry),
    ];
  }

  Widget _startButton(String key, String label) => Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: OutlinedButton(
          key: Key(key),
          onPressed: () => unawaited(_start()),
          child: Text(label),
        ),
      );

  /// What to do, then what the Deck saw so far.
  List<Widget> _watchPart() {
    final t = l10n(context);
    final w = _watch;
    // What moved the value first, then what cannot be used.
    int rank(CheatWriter x) => x.effects.isEmpty ? 2 : (x.ups + x.downs == 0 ? 1 : 0);
    final writers = [...?w?.writers]..sort((a, b) => rank(a) - rank(b));
    return [
      Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16),
        child: Text(
          writers.isEmpty ? t.makePlay(_target.label) : t.makeChoose,
          key: const Key('make-help'),
        ),
      ),
      const SizedBox(height: 12),
      if (_starting || w?.running == true || _making)
        const LinearProgressIndicator(minHeight: 2),
      if (w != null && !w.running) ...[
        Padding(
          padding: const EdgeInsets.fromLTRB(16, 12, 16, 4),
          child: Text(
            w.reason == 'too_frequent' ? t.makeTooFrequent : t.makeEnded,
            key: const Key('make-ended'),
            style: const TextStyle(color: Tokens.text2),
          ),
        ),
        _startButton('make-again', t.makeAgain),
      ],
      for (final x in writers) _writer(x),
    ];
  }
}

class _Choice {
  const _Choice(this.effect, this.number, this.name);
  final CheatEffect effect;
  final String number;
  final String name;
}

class _EffectSheet extends StatefulWidget {
  const _EffectSheet({required this.label, required this.writer, this.last});
  final String label;
  final CheatWriter writer;
  final _Choice? last;
  @override
  State<_EffectSheet> createState() => _EffectSheetState();
}

class _EffectSheetState extends State<_EffectSheet> {
  late CheatEffect _effect = widget.writer.effects.contains(widget.last?.effect)
      ? widget.last!.effect
      : widget.writer.effects.first;
  late final _factor = TextEditingController(text: _lastNumber(CheatEffect.multiply) ?? '2');
  late final _value = TextEditingController(text: _lastNumber(CheatEffect.set) ?? '');
  final _name = TextEditingController();

  /// The proposed name follows the choice until the user types one.
  bool _named = false;

  String? _lastNumber(CheatEffect e) => widget.last?.effect == e ? widget.last!.number : null;

  void _propose() {
    if (!_named) _name.text = '${widget.label} : ${_title(_effect).toLowerCase()}';
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _propose();
  }

  @override
  void dispose() {
    _factor.dispose();
    _value.dispose();
    _name.dispose();
    super.dispose();
  }

  String _title(CheatEffect e) {
    final t = l10n(context);
    return switch (e) {
      CheatEffect.block => t.effectBlock,
      CheatEffect.noDecrease => t.effectNoDecrease,
      CheatEffect.noIncrease => t.effectNoIncrease,
      CheatEffect.multiply => t.effectMultiply,
      CheatEffect.set => t.effectSet,
    };
  }

  String _help(CheatEffect e) {
    final t = l10n(context);
    return switch (e) {
      CheatEffect.block => t.effectBlockHelp,
      CheatEffect.noDecrease => t.effectNoDecreaseHelp,
      CheatEffect.noIncrease => t.effectNoIncreaseHelp,
      CheatEffect.multiply => t.effectMultiplyHelp,
      CheatEffect.set => t.effectSetHelp,
    };
  }

  /// The number to send, or null when it is not valid.
  String? get _number {
    switch (_effect) {
      case CheatEffect.multiply:
        final n = int.tryParse(_factor.text.trim());
        return n == null || n < 2 || n > 1000 ? null : '$n';
      case CheatEffect.set:
        final s = _value.text.trim().replaceAll(',', '.');
        return num.tryParse(s) == null ? null : s;
      default:
        return '';
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final number = _number;
    final name = _name.text.trim();
    final shared = widget.writer.shared ?? 0;
    return Padding(
      padding: EdgeInsets.fromLTRB(16, 16, 16, 12 + MediaQuery.viewInsetsOf(context).bottom),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(t.makeWhat, style: Theme.of(context).textTheme.headlineSmall),
          Flexible(
            child: ListView(shrinkWrap: true, children: [
              if (shared > 0)
                Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: Text(
                    t.makeSharedHelp(shared),
                    key: const Key('make-shared'),
                    style: const TextStyle(color: Tokens.warn),
                  ),
                ),
              _effects(),
              if (_effect.needsNumber) _numberField(),
              const SizedBox(height: 8),
              TextField(
                key: const Key('make-name'),
                controller: _name,
                maxLength: 100,
                decoration: InputDecoration(labelText: t.makeName),
                onChanged: (_) => setState(() => _named = true),
              ),
            ]),
          ),
          const SizedBox(height: 8),
          FilledButton.icon(
            key: const Key('make-create'),
            onPressed: number == null || name.isEmpty
                ? null
                : () => Navigator.pop(context, _Choice(_effect, number, name)),
            icon: const Icon(Icons.auto_fix_high),
            label: Text(t.makeCreate),
          ),
        ],
      ),
    );
  }

  Widget _effects() => RadioGroup<CheatEffect>(
        groupValue: _effect,
        onChanged: (v) => setState(() {
          _effect = v ?? _effect;
          _propose();
        }),
        child: Column(children: [
          for (final e in widget.writer.effects)
            RadioListTile<CheatEffect>(
              key: Key('effect-${e.wire}'),
              contentPadding: EdgeInsets.zero,
              value: e,
              title: Text(_title(e)),
              subtitle: Text(_help(e)),
            ),
        ]),
      );

  Widget _numberField() {
    final t = l10n(context);
    final factor = _effect == CheatEffect.multiply;
    return Padding(
      padding: const EdgeInsets.only(bottom: 12),
      child: TextField(
        key: const Key('effect-number'),
        controller: factor ? _factor : _value,
        keyboardType: const TextInputType.numberWithOptions(decimal: true, signed: true),
        decoration: InputDecoration(
          labelText: factor ? t.effectFactor : t.effectValue,
          helperText: factor ? t.effectFactorHelp : null,
        ),
        onChanged: (_) => setState(() {}),
      ),
    );
  }
}
