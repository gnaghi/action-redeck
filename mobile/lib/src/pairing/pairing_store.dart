// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'pairing.dart';

/// Key/value store for secrets (token, pinned fingerprint).
abstract class SecretStore {
  Future<String?> read(String key);
  Future<void> write(String key, String value);
  Future<void> delete(String key);
}

/// Android Keystore-backed implementation.
class SecureSecretStore implements SecretStore {
  SecureSecretStore([FlutterSecureStorage? storage])
      : _s = storage ?? const FlutterSecureStorage();
  final FlutterSecureStorage _s;

  @override
  Future<String?> read(String key) => _s.read(key: key);
  @override
  Future<void> write(String key, String value) => _s.write(key: key, value: value);
  @override
  Future<void> delete(String key) => _s.delete(key: key);
}

/// One paired Deck: token + fingerprint in the secret store, host/port/scheme
/// in shared_preferences (not secret).
class PairingStore {
  PairingStore(this._secrets, this._prefs);
  final SecretStore _secrets;
  final SharedPreferences _prefs;

  static const _kToken = 'redeck.token';
  static const _kFp = 'redeck.fingerprint';
  static const _kHost = 'pair.host';
  static const _kPort = 'pair.port';
  static const _kSecure = 'pair.secure';

  Future<PairingInfo?> load() async {
    final host = _prefs.getString(_kHost);
    final port = _prefs.getInt(_kPort);
    final secure = _prefs.getBool(_kSecure);
    if (host == null || port == null || secure == null) return null;
    final token = await _secrets.read(_kToken);
    final fp = await _secrets.read(_kFp);
    if (token == null || (secure && fp == null)) return null;
    return PairingInfo(
        host: host, port: port, token: token, fingerprint: fp, secure: secure);
  }

  Future<void> save(PairingInfo p) async {
    await _secrets.write(_kToken, p.token);
    if (p.fingerprint != null) {
      await _secrets.write(_kFp, p.fingerprint!);
    } else {
      await _secrets.delete(_kFp);
    }
    await _prefs.setString(_kHost, p.host);
    await _prefs.setInt(_kPort, p.port);
    await _prefs.setBool(_kSecure, p.secure);
  }

  Future<void> clear() async {
    await _secrets.delete(_kToken);
    await _secrets.delete(_kFp);
    await _prefs.remove(_kHost);
    await _prefs.remove(_kPort);
    await _prefs.remove(_kSecure);
  }
}
