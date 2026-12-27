// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../state/watchlist.dart';
import '../../values/value_codec.dart';
import '../texts.dart';
import '../theme.dart';

/// Asks for the name of an entry; null when cancelled.
Future<String?> askLabel(BuildContext context, String initial) async {
  final t = l10n(context);
  final ctrl = TextEditingController(text: initial);
  final r = await showDialog<String>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text(t.watchRename),
      content: TextField(
        controller: ctrl,
        autofocus: true,
        maxLength: WatchEntry.maxLabel,
        decoration: InputDecoration(labelText: t.watchLabel),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(ctx), child: Text(t.cancel)),
        FilledButton(
          onPressed: () => Navigator.pop(ctx, ctrl.text.trim()),
          child: Text(t.save),
        ),
      ],
    ),
  );
  ctrl.dispose();
  return r;
}

/// An address typed by the user; [label] may be empty.
typedef ManualEntry = ({String addr, ValueType type, String label});

/// Form for an address the user knows. [types]: value types to choose from.
class ManualEntryDialog extends StatefulWidget {
  const ManualEntryDialog({super.key, required this.types});
  final List<ValueType> types;
  @override
  State<ManualEntryDialog> createState() => _ManualEntryDialogState();
}

class _ManualEntryDialogState extends State<ManualEntryDialog> {
  final _form = GlobalKey<FormState>();
  final _addr = TextEditingController();
  final _label = TextEditingController();
  late ValueType _type = widget.types.contains(ValueType.int32)
      ? ValueType.int32
      : (widget.types.firstOrNull ?? ValueType.int32);

  @override
  void dispose() {
    _addr.dispose();
    _label.dispose();
    super.dispose();
  }

  void _save() {
    if (!_form.currentState!.validate()) return;
    final ManualEntry entry = (
      addr: '0x${parseAddr(_addr.text)!.toRadixString(16)}',
      type: _type,
      label: _label.text.trim(),
    );
    Navigator.pop(context, entry);
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return AlertDialog(
      title: Text(t.watchAddManual),
      content: Form(
        key: _form,
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          TextFormField(
            controller: _addr,
            decoration: InputDecoration(labelText: t.watchAddr),
            style: mono,
            validator: (v) => parseAddr(v ?? '') == null ? t.watchAddrInvalid : null,
          ),
          const SizedBox(height: 12),
          DropdownButtonFormField<ValueType>(
            initialValue: _type,
            isExpanded: true,
            decoration: InputDecoration(labelText: t.scanType),
            items: [
              for (final x in widget.types)
                DropdownMenuItem(value: x, child: Text(typeLabel(context, x.wire))),
            ],
            onChanged: (v) => setState(() => _type = v ?? _type),
          ),
          const SizedBox(height: 12),
          TextField(
            controller: _label,
            maxLength: WatchEntry.maxLabel,
            decoration: InputDecoration(labelText: t.watchLabel),
          ),
        ]),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: Text(t.cancel)),
        FilledButton(onPressed: _save, child: Text(t.save)),
      ],
    );
  }
}
