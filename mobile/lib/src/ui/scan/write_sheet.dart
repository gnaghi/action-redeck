// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:math';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../state/app_controller.dart';
import '../../state/watchlist.dart';
import '../../values/value_codec.dart';
import '../widgets/guard_dialogs.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/value_field.dart';

/// Opens the write sheet for an explicit list of addresses: there is no "write
/// everything" form. Large lists are sent in batches of at most
/// `limits.write_addrs`.
Future<void> showWriteSheet(
  BuildContext context,
  AppController c, {
  required ValueType type,
  required List<String> addrs,
  int? size,
  String? watchId,
  Map<ValueType, List<String>>? groups,
}) {
  assert(!type.isAll, 'never write with type "all"');
  return showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (_) => WriteSheet(
        controller: c,
        type: type,
        addrs: addrs,
        size: size,
        watchId: watchId,
        groups: groups),
  );
}

class WriteSheet extends StatefulWidget {
  const WriteSheet({
    super.key,
    required this.controller,
    required this.type,
    required this.addrs,
    this.size,
    this.watchId,
    this.groups,
  });
  final AppController controller;
  final ValueType type;
  final List<String> addrs;

  /// Encoded length of bytes/string targets: a new value must keep it.
  final int? size;

  /// Watch entry being edited: a freeze made here is remembered in it.
  final String? watchId;

  /// Results of an "all" scan with several real types: each group is written
  /// (or frozen) with its own type; [addrs] lists them all and the value must
  /// be valid for every type.
  final Map<ValueType, List<String>>? groups;
  @override
  State<WriteSheet> createState() => _WriteSheetState();
}

class _WriteSheetState extends State<WriteSheet> {
  final _form = GlobalKey<FormState>();
  final _value = TextEditingController();
  bool _busy = false;
  bool _guardAck = false;

  /// Set after a 428: the inline warning box is shown and the next write is
  /// sent with confirm=true once "I understand" is checked.
  bool _execPending = false;
  bool _execAck = false;
  Set<String> _execAddrs = {};

  /// "Freeze this value" switch (POST /freeze instead of /write).
  bool _freeze = false;

  /// Process the addresses were read in: nothing is sent to another one.
  late final String? _session = c.sessionId;

  WatchEntry? get _entry => widget.watchId == null ? null : c.watchlist.byId(widget.watchId!);

  /// A pointer chain leads elsewhere when the game moves its data: only a
  /// Deck that follows it at each write can freeze it.
  bool get _canFreeze =>
      c.freezeSupported &&
      (_entry == null || c.canFreeze(_entry!)) &&
      widget.addrs.length <= (c.caps?.limits.freezeItems ?? 200);

  AppController get c => widget.controller;

  Map<ValueType, List<String>> get _groups => widget.groups ?? {widget.type: widget.addrs};

  /// Type of the value field: a float type if any (decimal keyboard), the
  /// other types are checked by [_otherTypesCheck].
  ValueType get _fieldType {
    for (final t in _groups.keys) {
      if (t.isFloat) return t;
    }
    return _groups.keys.first;
  }

  String? _otherTypesCheck(String v) {
    for (final t in _groups.keys) {
      if (t == _fieldType) continue;
      final e = validateValue(t, v, exactSize: t.isVariable ? widget.size : null);
      if (e != null) return valueErrorText(context, t, e, size: widget.size);
    }
    return null;
  }

  @override
  void initState() {
    super.initState();
    _session; // Fixed when the sheet opens.
  }

  @override
  void dispose() {
    _value.dispose();
    super.dispose();
  }

  Future<void> _showPartial(WriteOutcome o) async {
    final t = l10n(context);
    await showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        key: const Key('partial-dialog'),
        title: Text(t.writePartialTitle),
        content: SizedBox(
          width: double.maxFinite,
          child: ListView(
            shrinkWrap: true,
            children: [
              Text(t.writePartialBody(o.written, o.requested)),
              const SizedBox(height: 8),
              for (final f in o.failed.take(100))
                Text('${f.addr}  ${writeReasonLabel(context, f.reason)}', style: mono),
            ],
          ),
        ),
        actions: [FilledButton(onPressed: () => Navigator.pop(ctx), child: Text(t.ok))],
      ),
    );
  }

  /// Answer to a 428: shows the warning inline. The user must tick "I
  /// understand" before the request is sent again.
  void _askExec(ApiException e, List<String> sent) => setState(() {
        _execPending = true;
        _execAck = false;
        _execAddrs = (e.addrs ?? sent).toSet();
      });

  void _close(String message) {
    final messenger = ScaffoldMessenger.maybeOf(context);
    Navigator.of(context).pop();
    messenger?.showSnackBar(SnackBar(content: Text(message)));
  }

  Future<void> _submitFreeze(Map<ValueType, String> values) async {
    final confirm = _execPending && _execAck;
    setState(() => _busy = true);
    try {
      c.checkSession(_session);
      final entry = _entry;
      final created = await c.freeze([
        if (entry != null)
          c.freezeRequest(entry, widget.addrs.single, values[widget.type]!)
        else
          for (final g in _groups.entries)
            for (final a in g.value)
              FreezeRequest(
                addr: a,
                type: g.key.wire,
                value: values[g.key]!,
                size: g.key.isVariable ? widget.size : null,
              )
      ], confirm: confirm);
      if (widget.watchId != null && created.isNotEmpty) {
        c.watchlist.setFreezeValue(widget.watchId!, created.first.value);
      }
      if (!mounted) return;
      _close(l10n(context).freezeDone(created.length));
    } on ApiException catch (e) {
      if (!mounted) return;
      if (e.code == 'confirmation_required' && !confirm) {
        _askExec(e, widget.addrs);
      } else {
        await showWriteError(context, c, e);
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    final values = {
      for (final t in _groups.keys)
        t: normalizeValue(t, _value.text, exactSize: t.isVariable ? widget.size : null)
    };
    if (_freeze && _canFreeze) return _submitFreeze(values);
    setState(() => _busy = true);
    try {
      final outcome = await _write(values, confirm: _execPending && _execAck);
      if (outcome == null || !mounted) return;
      if (!outcome.complete) await _showPartial(outcome);
      if (!mounted) return;
      _close(l10n(context).writeDone(outcome.written));
    } on ApiException catch (e) {
      if (mounted) await showWriteError(context, c, e);
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  /// Writes [values] batch by batch; null when the Deck wants a confirmation
  /// first.
  Future<WriteOutcome?> _write(Map<ValueType, String> values, {required bool confirm}) async {
    final batch = c.caps?.limits.writeAddrs ?? 1000;
    final groups = await _targets();
    final chunks = [
      for (final g in groups.entries)
        for (var i = 0; i < g.value.length; i += batch)
          (type: g.key, addrs: g.value.sublist(i, min(i + batch, g.value.length)))
    ];
    var requested = 0, written = 0;
    final failed = <WriteFailure>[];
    for (final chunk in chunks) {
      final WriteOutcome o;
      try {
        c.checkSession(_session);
        o = await c.api!.write(
          type: chunk.type.wire,
          value: values[chunk.type]!,
          addrs: chunk.addrs,
          confirm: confirm,
        );
      } on ApiException catch (e) {
        if (e.code != 'confirmation_required' || confirm) rethrow;
        // The write is sent again from the first batch: rewriting the same
        // value is harmless.
        _askExec(e, chunk.addrs);
        return null;
      }
      requested += o.requested;
      written += o.written;
      failed.addAll(o.failed);
    }
    return WriteOutcome(requested: requested, written: written, failed: failed);
  }

  /// Addresses to write, by type. A pointer chain is followed just before.
  Future<Map<ValueType, List<String>>> _targets() async {
    final entry = _entry;
    if (entry == null || !entry.hasPointer) return _groups;
    c.checkSession(_session);
    final addr = await c.pointerAddress(entry);
    if (addr == null) throw ApiException(status: 0, code: 'unresolved');
    return {widget.type: [addr]};
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final types = [for (final type in _groups.keys) typeLabel(context, type.wire)].join(', ');
    return Padding(
      padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
      child: Form(
        key: _form,
        child: ListView(
          shrinkWrap: true,
          padding: const EdgeInsets.all(16),
          children: [
            Text(t.writeTitle, style: Theme.of(context).textTheme.headlineSmall),
            const SizedBox(height: 4),
            Text(t.writeTarget(widget.addrs.length, types)),
            const SizedBox(height: 8),
            _addresses(),
            const SizedBox(height: 16),
            ValueField(
              key: const Key('write-value'),
              controller: _value,
              type: _fieldType,
              label: t.writeNewValue,
              autofocus: true,
              exactSize: _fieldType.isVariable ? widget.size : null,
              extraValidator: _groups.length > 1 ? _otherTypesCheck : null,
            ),
            if (_canFreeze) _freezeSwitch(),
            if (_execPending) ...[
              const SizedBox(height: 12),
              ExecWarningBox(
                ack: _execAck,
                onAck: (v) => setState(() => _execAck = v),
                body: _freeze ? t.freezeExecBody : t.writeExecBody,
              ),
            ],
            if (c.guards.isNotEmpty) ..._guardWarning(),
            const SizedBox(height: 16),
            _submitButton(),
          ],
        ),
      ),
    );
  }

  /// The first addresses; those in executable memory carry a badge.
  Widget _addresses() => Wrap(spacing: 8, runSpacing: 4, children: [
        for (final a in widget.addrs.take(6))
          Row(mainAxisSize: MainAxisSize.min, children: [
            Text(a, style: mono.copyWith(color: Tokens.text2)),
            if (_execAddrs.contains(a)) ...[
              const SizedBox(width: 4),
              Container(
                key: Key('exec-badge-$a'),
                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                decoration: BoxDecoration(
                  color: Tokens.warnBg,
                  border: Border.all(color: Tokens.warn),
                  borderRadius: BorderRadius.circular(6),
                ),
                child: const Text('EXEC', style: TextStyle(color: Tokens.warn, fontSize: 11)),
              ),
            ],
          ]),
        if (widget.addrs.length > 6) Text('…', style: mono.copyWith(color: Tokens.text2)),
      ]);

  Widget _freezeSwitch() {
    final t = l10n(context);
    return SwitchListTile(
      key: const Key('write-freeze'),
      contentPadding: EdgeInsets.zero,
      secondary: Icon(Icons.ac_unit, color: _freeze ? Tokens.freeze : null),
      value: _freeze,
      onChanged: _busy
          ? null
          : (v) => setState(() {
                _freeze = v;
                // A 428 answer is per request kind: ask again.
                _execPending = false;
                _execAck = false;
              }),
      title: Text(t.writeFreeze),
      subtitle: Text(t.writeFreezeHint(c.freezeIntervalMs)),
    );
  }

  /// Anti-cheat found: writes are blocked, or need the user's word.
  List<Widget> _guardWarning() {
    final t = l10n(context);
    final blocked = c.writesBlocked;
    return [
      const SizedBox(height: 12),
      Text(
        t.guardBanner(guardsText(c.guards)),
        style: TextStyle(color: blocked ? Tokens.warn : Colors.orangeAccent),
      ),
      if (!blocked)
        CheckboxListTile(
          key: const Key('guard-ack'),
          contentPadding: EdgeInsets.zero,
          value: _guardAck,
          onChanged: (v) => setState(() => _guardAck = v ?? false),
          title: Text(t.writeGuardConfirm),
        ),
    ];
  }

  Widget _submitButton() {
    final t = l10n(context);
    final guarded = c.writesBlocked || (c.guards.isNotEmpty && !_guardAck);
    final label = _freeze
        ? (_execPending ? t.freezeExecConfirm : t.freezeButton)
        : (_execPending ? t.writeExecConfirm : t.writeButton);
    return FilledButton.icon(
      key: const Key('write-submit'),
      onPressed: _busy || guarded || (_execPending && !_execAck) ? null : _submit,
      icon: _busy
          ? const SizedBox(
              width: 18,
              height: 18,
              child: CircularProgressIndicator(strokeWidth: 2),
            )
          : Icon(_freeze ? Icons.ac_unit : Icons.edit),
      label: Text(label),
    );
  }
}
