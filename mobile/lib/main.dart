// Copyright (C) 2026 gnaghi
// SPDX-License-Identifier: GPL-3.0-or-later
//
// Action ReDeck mobile — remote client for the redeck daemon on a Steam Deck.
// This program is free software: you can redistribute it and/or modify it
// under the terms of the GNU General Public License as published by the Free
// Software Foundation, either version 3 of the License, or (at your option)
// any later version. See LICENSE at the repository root.

import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'src/api/art_repository.dart';
import 'src/pairing/pairing_store.dart';
import 'src/state/app_controller.dart';
import 'src/ui/app.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  _registerFontLicenses();
  final prefs = await SharedPreferences.getInstance();
  // On Android, Directory.systemTemp is the app's private cache directory.
  final art = ArtRepository(
    cacheDir: Directory('${Directory.systemTemp.path}/art'),
    cdnBase: (prefs.getBool('art.cdn') ?? true) ? ArtRepository.steamCdn : null,
  );
  final controller = AppController(
    pairingStore: PairingStore(SecureSecretStore(), prefs),
    prefs: prefs,
    art: art,
  );
  await controller.init();
  runApp(RedeckApp(controller: controller));
}

void _registerFontLicenses() {
  for (final f in ['Inter', 'SpaceGrotesk', 'JetBrainsMono']) {
    LicenseRegistry.addLicense(() async* {
      yield LicenseEntryWithLineBreaks(
          [f], await rootBundle.loadString('assets/fonts/$f-OFL.txt'));
    });
  }
}
