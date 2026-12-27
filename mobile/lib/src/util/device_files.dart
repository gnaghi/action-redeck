// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/services.dart';

/// A file chosen by the user.
typedef PickedFile = ({String name, Uint8List bytes});

enum FileProblem { tooLarge, unreadable, notSaved, noPicker }

class FileException implements Exception {
  const FileException(this.problem);
  final FileProblem problem;
  @override
  String toString() => 'FileException(${problem.name})';
}

/// Open/save through the Android system picker (MainActivity.kt). The app has
/// no storage permission: it only sees the document the user picks.
class DeviceFiles {
  const DeviceFiles();
  static const channel = MethodChannel('org.redeck.app/files');

  /// Null when the user cancelled. Reading stops as soon as the file is
  /// larger than [maxBytes].
  Future<PickedFile?> open({required int maxBytes}) => _call(
    () async =>
        _file(await channel.invokeMapMethod<String, Object?>('open', {'maxBytes': maxBytes})),
  );

  /// A file picked while Android had destroyed the activity: the answer goes
  /// to the new one, which has no call waiting. Null when there is none.
  Future<PickedFile?> takePending() async {
    try {
      return await _call(
        () async => _file(await channel.invokeMapMethod<String, Object?>('takePending')),
      );
    } on FileException catch (e) {
      // Not Android, or no picker: there is simply nothing pending.
      if (e.problem == FileProblem.noPicker) return null;
      rethrow;
    }
  }

  /// False when the user cancelled.
  Future<bool> save({required String name, required Uint8List bytes}) => _call(
    () async => await channel.invokeMethod<bool>('save', {'name': name, 'bytes': bytes}) ?? false,
  );

  static PickedFile? _file(Map<String, Object?>? m) {
    final bytes = m?['bytes'];
    if (bytes is! Uint8List) return null;
    return (name: (m!['name'] ?? '').toString(), bytes: bytes);
  }

  static Future<T> _call<T>(Future<T> Function() f) async {
    try {
      return await f();
    } on PlatformException catch (e) {
      throw FileException(switch (e.code) {
        'too_large' => FileProblem.tooLarge,
        'no_picker' => FileProblem.noPicker,
        'write_failed' => FileProblem.notSaved,
        _ => FileProblem.unreadable,
      });
    } on MissingPluginException {
      throw const FileException(FileProblem.noPicker);
    }
  }
}

/// File name without folders, control characters or the .CT extension.
String tableName(String fileName) {
  var n = fileName.split(RegExp(r'[/\\]')).last.replaceAll(RegExp(r'[\x00-\x1f\x7f]'), '').trim();
  n = n.replaceFirst(RegExp(r'\.ct$', caseSensitive: false), '').trim();
  final r = n.runes.toList();
  return r.length <= 64 ? n : String.fromCharCodes(r.take(64)).trim();
}
