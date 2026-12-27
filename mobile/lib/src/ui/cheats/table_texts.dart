// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../util/device_files.dart';
import '../texts.dart';
import '../widgets/dialogs.dart';

/// What was being done with a table: the same refusal needs another
/// explanation depending on it.
enum TableOp { list, open, import, export, delete, patchOn, patchOff, locate, make }

/// Plain-words explanation of a refusal, with the next step. Never shows an
/// error code.
///
/// [overlap]: label of the active cheat in the way, when known.
String tableErrorText(BuildContext context, Object error, TableOp op, {String? overlap}) {
  final t = l10n(context);
  if (error is FileException) {
    return switch (error.problem) {
      FileProblem.tooLarge => t.tableErrTooLarge,
      FileProblem.unreadable => t.tableErrUnreadable,
      FileProblem.notSaved => t.tableErrNotSaved,
      FileProblem.noPicker => t.tableErrNoPicker,
    };
  }
  if (error is! ApiException) return t.tableErrGeneric;
  final e = error;
  if (op == TableOp.locate && (e.code == 'timeout' || e.status == 408 || e.status == 504)) {
    return t.locateErrTimeout;
  }
  final patching = op == TableOp.patchOn || op == TableOp.patchOff;
  if (patching && e.code == 'timeout') return t.patchErrTimeout;
  switch (e.code) {
    case 'network' ||
          'timeout' ||
          'tls' ||
          'tls_pin_mismatch' ||
          'bad_response' ||
          'unauthorized' ||
          'session_changed' ||
          'unresolved':
      return apiErrorText(context, e);
    case 'scan_running':
      return e.reason == 'locate_running' ? t.locateErrBusy : t.tableErrScan;
    case 'no_process':
      return t.tableErrNotAttached;
    case 'process_lost':
      return t.tableErrProcessLost;
    case 'permission_denied':
      return t.tableErrPermission;
  }
  if (op == TableOp.delete && e.status == 409) return t.tableErrDelete;
  switch ((e.code, e.reason)) {
    case ('patch_mismatch', 'overlap'):
      return overlap == null || overlap.isEmpty
          ? t.patchErrOverlapOther
          : t.patchErrOverlap(overlap);
    case ('patch_mismatch', 'module_not_found'):
      return t.patchErrNotFound;
    case ('patch_mismatch', 'restore_failed'):
      return t.patchRestoreFailed;
    case ('patch_mismatch', 'shared_memory'):
      return t.patchErrShared;
  }
  switch (e.code) {
    case 'patch_mismatch':
      return op == TableOp.patchOff ? t.patchErrMismatchOff : t.patchErrMismatch;
    case 'pattern_not_found':
      return op == TableOp.patchOff ? t.patchErrMismatchOff : t.patchErrNotFound;
    case 'pattern_ambiguous':
      return t.patchErrAmbiguous;
    case 'not_found' || 'http_404':
      return t.tableErrGone;
  }
  if (op == TableOp.import) {
    final max = e.details['max'];
    if (e.status == 413 || e.details.containsKey('max_bytes') || e.reason == 'table_too_large') {
      return t.tableErrTooLarge;
    }
    if (max is num) return t.tableErrTooMany(max.toInt());
    if (e.status == 400 || e.status == 415 || e.status == 422) return t.tableErrInvalid;
  }
  if (op == TableOp.locate && e.status == 400) return t.locateErrRefused;
  final server = e.messageFor(Localizations.localeOf(context).languageCode);
  return server == null || server.isEmpty ? t.tableErrGeneric : server;
}

/// Reason codes of table entries, in plain words.
String ctReasonText(BuildContext context, String? reason) {
  final t = l10n(context);
  return switch (reason) {
    'code_injection' => t.reasonCtInjection,
    'lua' => t.reasonCtLua,
    'asm_instruction' => t.reasonCtAsm,
    'unknown_symbol' => t.reasonCtSymbol,
    'no_original' => t.reasonCtNoOriginal,
    'custom_type' || 'binary_type' => t.reasonCtType,
    'syntax' => t.reasonCtSyntax,
    'too_large' => t.reasonCtTooLarge,
    'forms' => t.reasonCtForms,
    'structures' => t.reasonCtStructures,
    'files' => t.reasonCtFiles,
    'symbols' => t.reasonCtSymbols,
    'code_list' => t.reasonCtCodeList,
    _ => t.reasonCtUnknown,
  };
}

/// Refusals are explained in a dialog: a snack bar is gone before a
/// two-sentence explanation is read.
Future<void> showTableError(BuildContext context, Object error, TableOp op,
        {String? title, String? overlap}) =>
    tell(
      context,
      key: const Key('table-error'),
      title: title,
      body: tableErrorText(context, error, op, overlap: overlap),
    );
