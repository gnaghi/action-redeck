// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../pairing/pairing.dart';
import '../state/app_controller.dart';
import 'texts.dart';
import 'theme.dart';
import 'widgets/dialogs.dart';
import 'widgets/logo.dart';

class SettingsScreen extends StatelessWidget {
  const SettingsScreen({super.key, required this.controller});
  final AppController controller;

  @override
  Widget build(BuildContext context) {
    return ListenableBuilder(
      listenable: controller,
      builder: (context, _) => _build(context),
    );
  }

  Widget _build(BuildContext context) {
    final t = l10n(context);
    final p = controller.pairing;
    return Scaffold(
      appBar: AppBar(title: Text(t.settings)),
      body: ListView(padding: const EdgeInsets.all(12), children: [
        if (p != null) _deckCard(context, p),
        if (controller.allowAnyProcess) _allowAnyCard(context),
        const SizedBox(height: 16),
        FilledButton.icon(
          key: const Key('forget'),
          style: FilledButton.styleFrom(backgroundColor: Colors.red.shade900),
          onPressed: () => _forget(context),
          icon: const Icon(Icons.link_off),
          label: Text(t.settingsForget),
        ),
        const SizedBox(height: 16),
        SwitchListTile(
          key: const Key('setting-pause'),
          value: controller.pauseDuringScan,
          onChanged: (v) => controller.pauseDuringScan = v,
          title: Text(t.settingsPauseDefault),
        ),
        if (controller.freezeSupported)
          ListTile(
            key: const Key('setting-freeze-interval'),
            leading: const Icon(Icons.ac_unit, color: Tokens.freeze),
            title: Text(t.settingsFreezeInterval),
            subtitle: Text(t.settingsFreezeIntervalValue(controller.freezeIntervalMs)),
            onTap: () => _editInterval(context),
          ),
        SwitchListTile(
          key: const Key('setting-cdn'),
          value: controller.artCdn,
          onChanged: (v) => controller.artCdn = v,
          title: Text(t.settingsArtCdn),
          subtitle: Text(t.settingsArtCdnHint),
        ),
        const SizedBox(height: 8),
        ListTile(title: Text(t.settingsAbout), subtitle: Text(t.settingsAboutBody)),
        ListTile(
          leading: const Icon(Icons.description_outlined),
          title: Text(t.settingsLicenses),
          onTap: () => showLicensePage(
            context: context,
            applicationName: t.appTitle,
            applicationIcon: const Padding(
              padding: EdgeInsets.symmetric(vertical: 12),
              child: Logo(width: 200),
            ),
          ),
        ),
        const SizedBox(height: 24),
        const Logo(width: 200),
        const SizedBox(height: 24),
      ]),
    );
  }

  Widget _deckCard(BuildContext context, PairingInfo p) {
    final t = l10n(context);
    final security = p.secure ? t.settingsSecure : t.settingsInsecure;
    final fp = p.fingerprint;
    return Card(
      child: Column(children: [
        ListTile(
          leading: Icon(
            p.secure ? Icons.lock : Icons.no_encryption_gmailerrorred,
            color: p.secure ? null : Colors.redAccent,
          ),
          title: Text(t.settingsDeck),
          subtitle: Text('${p.host}:${p.port}\n$security'),
          isThreeLine: true,
        ),
        if (fp != null)
          ListTile(
            // Shortened, enough to compare with the output of `redeck serve`.
            subtitle: Text(
              t.settingsFingerprint('${fp.substring(0, 16)}…${fp.substring(56)}'),
              style: mono,
            ),
          ),
      ]),
    );
  }

  Widget _allowAnyCard(BuildContext context) {
    final t = l10n(context);
    return Card(
      key: const Key('settings-allow-any'),
      color: Tokens.warnBg,
      shape: RoundedRectangleBorder(
        side: const BorderSide(color: Tokens.warn),
        borderRadius: BorderRadius.circular(12),
      ),
      child: ListTile(
        leading: const Icon(Icons.warning_amber_rounded, color: Tokens.warn),
        title: Text(t.settingsAllowAny, style: const TextStyle(color: Tokens.warn)),
        subtitle: Text(t.settingsAllowAnyHint),
      ),
    );
  }

  Future<void> _forget(BuildContext context) async {
    final t = l10n(context);
    if (!await confirm(context, body: t.settingsForgetConfirm, ok: t.ok)) return;
    await controller.forget();
    if (context.mounted) Navigator.of(context).popUntil((r) => r.isFirst);
  }

  Future<void> _editInterval(BuildContext context) async {
    final ms = await showDialog<int>(
      context: context,
      builder: (_) => _IntervalDialog(initial: controller.freezeIntervalMs),
    );
    if (ms != null) controller.freezeIntervalMs = ms;
  }
}

/// Freeze interval editor (owns its text controller, disposed with it).
class _IntervalDialog extends StatefulWidget {
  const _IntervalDialog({required this.initial});
  final int initial;
  @override
  State<_IntervalDialog> createState() => _IntervalDialogState();
}

class _IntervalDialogState extends State<_IntervalDialog> {
  late final _ctrl = TextEditingController(text: '${widget.initial}');
  final _form = GlobalKey<FormState>();

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  int? _parse(String? v) {
    final n = int.tryParse((v ?? '').trim());
    final valid = n != null &&
        n >= AppController.freezeIntervalMin &&
        n <= AppController.freezeIntervalMax;
    return valid ? n : null;
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return AlertDialog(
      title: Text(t.settingsFreezeInterval),
      content: Form(
        key: _form,
        child: TextFormField(
          key: const Key('freeze-interval'),
          controller: _ctrl,
          autofocus: true,
          keyboardType: TextInputType.number,
          decoration: const InputDecoration(suffixText: 'ms'),
          validator: (v) => _parse(v) == null ? t.settingsFreezeIntervalInvalid : null,
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(context), child: Text(t.cancel)),
        FilledButton(
          key: const Key('freeze-interval-save'),
          onPressed: () {
            if (_form.currentState!.validate()) Navigator.pop(context, _parse(_ctrl.text));
          },
          child: Text(t.save),
        ),
      ],
    );
  }
}
