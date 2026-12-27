// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

/// Error returned by the daemon or a transport failure (code `network` /
/// `tls_pin_mismatch`, status 0).
class ApiException implements Exception {
  ApiException({
    required this.status,
    required this.code,
    this.messageFr,
    this.messageEn,
    this.details = const {},
    this.retryAfter,
  });

  final int status;
  final String code;
  final String? messageFr;
  final String? messageEn;
  final Map<String, dynamic> details;
  final Duration? retryAfter;

  /// `details.reason`, or null.
  String? get reason => details['reason']?.toString();

  List<String> get reasons {
    final r = details['reasons'];
    return r is List ? [for (final e in r) e.toString()] : const [];
  }

  /// Addresses that need a confirmation (428), or null when not listed.
  List<String>? get addrs {
    final a = details['addrs'];
    return a is List ? [for (final e in a) e.toString()] : null;
  }

  /// Server message in the requested language, falling back to the other.
  String? messageFor(String languageCode) =>
      languageCode == 'en' ? (messageEn ?? messageFr) : (messageFr ?? messageEn);

  static ApiException fromBody(int status, Object? body, {Duration? retryAfter}) {
    if (body is Map && body['error'] is Map) {
      final e = body['error'] as Map;
      final msg = e['message'];
      final details = e['details'];
      return ApiException(
        status: status,
        code: e['code']?.toString() ?? 'http_$status',
        messageFr: msg is Map ? msg['fr']?.toString() : msg?.toString(),
        messageEn: msg is Map ? msg['en']?.toString() : msg?.toString(),
        details: details is Map ? details.cast<String, dynamic>() : const {},
        retryAfter: retryAfter,
      );
    }
    return ApiException(status: status, code: 'http_$status', retryAfter: retryAfter);
  }

  @override
  String toString() => 'ApiException($status, $code)';
}
