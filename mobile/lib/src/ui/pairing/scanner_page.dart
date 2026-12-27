// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';
import 'package:mobile_scanner/mobile_scanner.dart';

import '../texts.dart';

/// Camera QR scanner; pops with the first `redeck://` value found.
class ScannerPage extends StatefulWidget {
  const ScannerPage({super.key});
  @override
  State<ScannerPage> createState() => _ScannerPageState();
}

class _ScannerPageState extends State<ScannerPage> {
  final _controller = MobileScannerController(formats: const [BarcodeFormat.qrCode]);
  bool _done = false;
  bool _wrong = false;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _onDetect(BarcodeCapture capture) {
    if (_done) return;
    for (final b in capture.barcodes) {
      final v = b.rawValue;
      if (v == null) continue;
      if (v.trim().toLowerCase().startsWith('redeck://')) {
        _done = true;
        Navigator.of(context).pop(v.trim());
        return;
      }
      if (!_wrong) setState(() => _wrong = true);
    }
  }

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    return Scaffold(
      appBar: AppBar(title: Text(t.scannerTitle)),
      body: Stack(children: [
        MobileScanner(controller: _controller, onDetect: _onDetect),
        Align(
          alignment: Alignment.bottomCenter,
          child: Container(
            width: double.infinity,
            color: Colors.black54,
            padding: const EdgeInsets.all(16),
            child: Text(_wrong ? t.scannerNotRedeck : t.scannerHint,
                textAlign: TextAlign.center, style: const TextStyle(fontSize: 16)),
          ),
        ),
      ]),
    );
  }
}
