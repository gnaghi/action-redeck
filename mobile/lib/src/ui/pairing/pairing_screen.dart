// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../api/api_error.dart';
import '../../pairing/pairing.dart';
import '../../state/app_controller.dart';
import 'scanner_page.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/dialogs.dart';
import '../widgets/logo.dart';

/// First screen when no Deck is paired: scan the QR or paste the URL, then
/// check the connection (GET /session) before storing anything.
class PairingScreen extends StatefulWidget {
  const PairingScreen({super.key, required this.controller});
  final AppController controller;

  @override
  State<PairingScreen> createState() => _PairingScreenState();
}

class _PairingScreenState extends State<PairingScreen> {
  final _url = TextEditingController();
  String? _error;
  bool _busy = false;

  @override
  void dispose() {
    _url.dispose();
    super.dispose();
  }

  Future<void> _scan() async {
    final v = await Navigator.of(context).push<String>(
      MaterialPageRoute(builder: (_) => const ScannerPage()),
    );
    if (v != null && mounted) {
      _url.text = v;
      await _submit();
    }
  }

  Future<void> _paste() async {
    final d = await Clipboard.getData(Clipboard.kTextPlain);
    if (d?.text != null) setState(() => _url.text = d!.text!.trim());
  }

  Future<void> _submit() async {
    final t = l10n(context);
    final PairingInfo p;
    try {
      p = parsePairingUrl(_url.text);
    } on PairingException catch (e) {
      setState(() => _error = pairingErrorText(context, e.error));
      return;
    }
    if (!p.secure) {
      final ok = await confirm(
        context,
        icon: const Icon(Icons.no_encryption_gmailerrorred, color: Colors.redAccent),
        title: t.pairInsecureTitle,
        body: t.pairInsecureBody,
        okStyle: FilledButton.styleFrom(backgroundColor: Colors.red.shade800),
        ok: t.pairInsecureAccept,
      );
      if (!ok) return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    final api = widget.controller.createApi(p);
    try {
      await api.session();
      await widget.controller.pair(p);
    } on ApiException catch (e) {
      if (mounted) setState(() => _error = apiErrorText(context, e));
    } finally {
      api.close();
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Scaffold(
      appBar: AppBar(title: Text(t.pairTitle)),
      body: SafeArea(
        child: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            const Logo(),
            const SizedBox(height: 16),
            Text(t.pairIntro, style: Theme.of(context).textTheme.bodyLarge),
            const SizedBox(height: 24),
            FilledButton.icon(
              key: const Key('pair-scan'),
              onPressed: _busy ? null : _scan,
              icon: const Icon(Icons.qr_code_scanner),
              label: Text(t.pairScan),
            ),
            const SizedBox(height: 12),
            Row(children: [
              const Icon(Icons.lock_outline, size: 18, color: Tokens.accent),
              const SizedBox(width: 8),
              Expanded(
                child: Text(t.pairSecureNote, style: const TextStyle(color: Tokens.text2)),
              ),
            ]),
            const SizedBox(height: 24),
            _urlField(),
            const SizedBox(height: 16),
            if (_busy) ...[
              const LinearProgressIndicator(),
              const SizedBox(height: 8),
              Text(t.pairChecking, textAlign: TextAlign.center),
            ] else
              OutlinedButton(
                key: const Key('pair-submit'),
                onPressed: _submit,
                child: Text(t.pairButton),
              ),
          ],
        ),
      ),
    );
  }

  Widget _urlField() {
    final t = l10n(context);
    return TextField(
      key: const Key('pair-url'),
      controller: _url,
      minLines: 2,
      maxLines: 4,
      autocorrect: false,
      enableSuggestions: false,
      keyboardType: TextInputType.url,
      decoration: InputDecoration(
        labelText: t.pairPasteLabel,
        hintText: 'redeck://pair?v=1&h=…',
        errorText: _error,
        errorMaxLines: 4,
        suffixIcon: IconButton(
          tooltip: t.pairPaste,
          icon: const Icon(Icons.content_paste),
          onPressed: _busy ? null : _paste,
        ),
      ),
    );
  }
}
