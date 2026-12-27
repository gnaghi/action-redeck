// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../api/api_error.dart';
import '../pairing/pairing.dart';
import '../values/value_codec.dart';

AppLocalizations l10n(BuildContext c) => AppLocalizations.of(c);

/// Localized text for an API/transport error: the server's message in the UI
/// language when present, else a local fallback.
String apiErrorText(BuildContext context, Object error) {
  final t = l10n(context);
  if (error is! ApiException) return t.errGeneric(error.runtimeType.toString());
  // Cases the app explains itself: a precise local message with the next step
  // beats the server's generic one.
  switch ((error.code, error.reason)) {
    case ('forbidden', 'not_game_process'):
      return t.errForbiddenNotGame;
    case ('forbidden', 'steam_client'):
      return t.errForbiddenSteam;
    case ('forbidden', _):
      final s = error.messageFor(Localizations.localeOf(context).languageCode);
      return s == null || s.isEmpty ? t.errForbidden : s;
    case ('session_changed', _):
      return t.errSessionChanged;
    case ('unresolved', _):
      return t.errUnresolved;
    case ('storage', _):
      return t.errStorage;
    case ('no_scan', 'undo_unavailable'):
      return t.errUndoUnavailable;
    case ('scan_running', 'state_changed'):
      return t.errStateChanged;
    case ('bad_request', 'region'):
      return t.errFreezeRegion;
    case ('bad_request', 'wildcard'):
      return t.errFreezeWildcard;
  }
  final lang = Localizations.localeOf(context).languageCode;
  final server = error.messageFor(lang);
  if (server != null && server.isNotEmpty) return server;
  switch (error.code) {
    case 'network':
      return t.errNetwork;
    case 'timeout':
      return t.errTimeout;
    case 'tls_pin_mismatch':
      return t.errPinMismatch;
    case 'tls':
      return t.errTls;
    case 'bad_response':
      return t.errBadResponse;
    case 'unauthorized':
    case 'http_401':
      return t.errUnauthorized;
  }
  return t.errGeneric(error.code);
}

void showError(BuildContext context, Object error) {
  final m = ScaffoldMessenger.maybeOf(context);
  m?.hideCurrentSnackBar();
  m?.showSnackBar(SnackBar(content: Text(apiErrorText(context, error))));
}

void showInfo(BuildContext context, String text) {
  final m = ScaffoldMessenger.maybeOf(context);
  m?.hideCurrentSnackBar();
  m?.showSnackBar(SnackBar(content: Text(text), duration: const Duration(seconds: 3)));
}

String pairingErrorText(BuildContext context, PairingError e) {
  final t = l10n(context);
  return switch (e) {
    PairingError.notRedeckUrl => t.pairErrNotRedeck,
    PairingError.unsupportedVersion => t.pairErrVersion,
    PairingError.badHost => t.pairErrHost,
    PairingError.badPort => t.pairErrPort,
    PairingError.badToken => t.pairErrToken,
    PairingError.badFingerprint => t.pairErrFingerprint,
    PairingError.missingFingerprint => t.pairErrMissingFp,
    PairingError.inconsistentScheme => t.pairErrScheme,
  };
}

String valueErrorText(BuildContext context, ValueType type, ValueError e, {int? size}) {
  final t = l10n(context);
  switch (e) {
    case ValueError.empty:
      return t.valErrEmpty;
    case ValueError.notANumber:
      return type.isAll ? t.valErrAll : t.valErrNumber;
    case ValueError.outOfRange:
      if (type.isInt) {
        final (lo, hi) = intRange(type);
        return t.valErrRange(type.wire, lo.toString(), hi.toString());
      }
      return t.valErrRangeFloat(type.wire);
    case ValueError.notFinite:
      return t.valErrFinite;
    case ValueError.badHex:
      return t.valErrHex;
    case ValueError.wildcardNotAllowed:
      return t.valErrWildcard;
    case ValueError.tooLong:
      return type.isString ? t.valErrTooLongText : t.valErrTooLong;
    case ValueError.wildcardEdge:
      return t.valErrWildcardEdge;
    case ValueError.lengthMismatch:
      return t.valErrLength(size ?? 0);
  }
}

/// Short name of a value type ("texte UTF-16" for strings). Floats carry the
/// Cheat Engine names in parentheses.
String typeLabel(BuildContext context, String wire) {
  final t = l10n(context);
  return switch (wire) {
    'string_utf8' => t.typeTextUtf8,
    'string_utf16le' => t.typeTextUtf16,
    'bytes' => t.typeBytes,
    'float32' => 'float32 (float)',
    'float64' => 'float64 (double)',
    'all' => t.typeAll,
    _ => wire,
  };
}

/// `last_error` of a freeze.
String freezeErrorLabel(BuildContext context, String e) {
  final t = l10n(context);
  return switch (e) {
    'efault' => t.reasonEfault,
    'outside_region' => t.reasonOutside,
    'guard' => t.reasonGuard,
    'exec_region' => t.freezeErrExec,
    'permission_denied' => t.freezeErrPermission,
    'unresolved' => t.freezeErrUnresolved,
    _ => e,
  };
}

/// Message for freezes removed by the daemon (`freeze_state.removed`).
String freezeRemovalText(BuildContext context, List<String> reasons) {
  final t = l10n(context);
  final lines = <String>{
    for (final r in reasons)
      switch (r) {
        'failures' => t.freezeRemovedFailures,
        'process_lost' => t.freezeRemovedProcessLost,
        'detached' => t.freezeRemovedDetached,
        'game_changed' => t.freezeRemovedGameChanged,
        'write_guard' => t.freezeRemovedGuard,
        'shutdown' => t.freezeRemovedShutdown,
        _ => t.freezeRemovedOther,
      }
  };
  return lines.join('\n');
}

String comparisonLabel(BuildContext context, String c) {
  final t = l10n(context);
  return switch (c) {
    'exact' => t.cmpExact,
    'between' => t.cmpBetween,
    'unknown' => t.cmpUnknown,
    _ => c,
  };
}

String nextModeLabel(BuildContext context, String m) {
  final t = l10n(context);
  return switch (m) {
    'exact' => t.modeExact,
    'changed' => t.modeChanged,
    'unchanged' => t.modeUnchanged,
    'increased' => t.modeIncreased,
    'decreased' => t.modeDecreased,
    'between' => t.modeBetween,
    'increased_by' => t.modeIncreasedBy,
    'decreased_by' => t.modeDecreasedBy,
    _ => m,
  };
}

String floatModeLabel(BuildContext context, String m) {
  final t = l10n(context);
  return switch (m) {
    'exact' => t.fmExact,
    'rounded' => t.fmRounded,
    'extreme' => t.fmExtreme,
    'truncated' => t.fmTruncated,
    _ => m,
  };
}

String writeReasonLabel(BuildContext context, String r) {
  final t = l10n(context);
  return switch (r) {
    'efault' => t.reasonEfault,
    'guard' => t.reasonGuard,
    'outside_region' => t.reasonOutside,
    _ => r,
  };
}

/// Human form of guard reasons: "anticheat:EasyAntiCheat" → "EasyAntiCheat".
String guardsText(List<String> reasons) => reasons
    .map((r) => r.startsWith('anticheat:') ? r.substring('anticheat:'.length) : r)
    .join(', ');
