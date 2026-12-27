// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';

/// Colours of the app.
class Tokens {
  Tokens._();
  static const bg = Color(0xFF0E1116);
  static const surface = Color(0xFF171B22);
  static const surface2 = Color(0xFF12161C);
  static const surface3 = Color(0xFF0F1318);
  static const border = Color(0xFF232A35);
  static const border2 = Color(0xFF2C3440);
  static const text = Color(0xFFE6EAF0);
  static const text2 = Color(0xFF9AA4B2);
  static const accent = Color(0xFF3DD6B5);
  static const onAccent = Color(0xFF06231C);
  static const freeze = Color(0xFF7AA7FF);
  static const warn = Color(0xFFF5A524);
  static const warnBg = Color(0xFF2A2110);
  static const danger = Color(0xFFFF9B9B);
  static const insecure = Color(0xFFB00020);
}

const _titleFont = 'SpaceGrotesk';
const _bodyFont = 'Inter';
const monoFont = 'JetBrainsMono';

/// Variable fonts: the weight is set through the `wght` axis.
List<FontVariation> wght(double w) => [FontVariation('wght', w)];

const _radius = BorderRadius.all(Radius.circular(14));
const _bigButton = Size(64, 56);

const _scheme = ColorScheme(
  brightness: Brightness.dark,
  primary: Tokens.accent,
  onPrimary: Tokens.onAccent,
  secondary: Tokens.accent,
  onSecondary: Tokens.onAccent,
  secondaryContainer: Color(0xFF173A33),
  onSecondaryContainer: Tokens.text,
  tertiary: Tokens.freeze,
  onTertiary: Tokens.bg,
  error: Tokens.danger,
  onError: Tokens.bg,
  surface: Tokens.bg,
  onSurface: Tokens.text,
  onSurfaceVariant: Tokens.text2,
  surfaceContainerLowest: Tokens.surface3,
  surfaceContainerLow: Tokens.surface2,
  surfaceContainer: Tokens.surface,
  surfaceContainerHigh: Tokens.surface,
  surfaceContainerHighest: Color(0xFF1D222B),
  outline: Tokens.border2,
  outlineVariant: Tokens.border,
);

final _filledButtons = FilledButtonThemeData(
  style: FilledButton.styleFrom(
    minimumSize: _bigButton,
    backgroundColor: Tokens.accent,
    foregroundColor: Tokens.onAccent,
    shape: const RoundedRectangleBorder(borderRadius: _radius),
    textStyle: TextStyle(fontSize: 17, fontFamily: _bodyFont, fontVariations: wght(650)),
  ),
);

final _outlinedButtons = OutlinedButtonThemeData(
  style: OutlinedButton.styleFrom(
    minimumSize: _bigButton,
    foregroundColor: Tokens.text,
    side: const BorderSide(color: Tokens.border2),
    shape: const RoundedRectangleBorder(borderRadius: _radius),
  ),
);

const _inputs = InputDecorationTheme(
  filled: true,
  fillColor: Tokens.surface2,
  border: OutlineInputBorder(borderRadius: _radius, borderSide: BorderSide(color: Tokens.border)),
  enabledBorder:
      OutlineInputBorder(borderRadius: _radius, borderSide: BorderSide(color: Tokens.border)),
  focusedBorder: OutlineInputBorder(
    borderRadius: _radius,
    borderSide: BorderSide(color: Tokens.accent, width: 2),
  ),
  contentPadding: EdgeInsets.symmetric(horizontal: 16, vertical: 18),
);

final _chips = ChipThemeData(
  backgroundColor: Tokens.surface,
  selectedColor: Tokens.accent,
  secondarySelectedColor: Tokens.accent,
  checkmarkColor: Tokens.onAccent,
  side: const BorderSide(color: Tokens.border2),
  shape: const RoundedRectangleBorder(borderRadius: BorderRadius.all(Radius.circular(12))),
  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 10),
  labelStyle: const TextStyle(fontSize: 15, color: Tokens.text),
  secondaryLabelStyle: const TextStyle(fontSize: 15, color: Tokens.onAccent),
);

final _navigationBar = NavigationBarThemeData(
  backgroundColor: Tokens.surface,
  indicatorColor: Tokens.accent,
  iconTheme: WidgetStateProperty.resolveWith((s) => IconThemeData(
      color: s.contains(WidgetState.selected) ? Tokens.onAccent : Tokens.text2)),
  labelTextStyle: WidgetStateProperty.resolveWith((s) => TextStyle(
      fontSize: 12,
      color: s.contains(WidgetState.selected) ? Tokens.accent : Tokens.text2,
      fontVariations: wght(s.contains(WidgetState.selected) ? 650 : 500))),
);

final _switches = SwitchThemeData(
  thumbColor: WidgetStateProperty.resolveWith(
      (s) => s.contains(WidgetState.selected) ? Tokens.onAccent : Tokens.text2),
  trackColor: WidgetStateProperty.resolveWith(
      (s) => s.contains(WidgetState.selected) ? Tokens.accent : Tokens.surface2),
);

TextTheme _texts(TextTheme base) {
  TextStyle? title(TextStyle? s, double w) =>
      s?.copyWith(fontFamily: _titleFont, fontVariations: wght(w), color: Tokens.text);
  return base.apply(bodyColor: Tokens.text, displayColor: Tokens.text).copyWith(
        headlineMedium: title(base.headlineMedium, 700),
        headlineSmall: title(base.headlineSmall, 700),
        titleLarge: title(base.titleLarge, 600),
        titleMedium: title(base.titleMedium, 600),
        titleSmall: base.titleSmall
            ?.copyWith(color: Tokens.text2, fontVariations: wght(600), letterSpacing: 0.4),
      );
}

/// Dark theme, large touch targets (>= 48 dp, primary actions 56 dp) for
/// one-handed use.
ThemeData buildTheme() {
  final base = ThemeData(brightness: Brightness.dark, fontFamily: _bodyFont);
  final text = _texts(base.textTheme);
  return base.copyWith(
    colorScheme: _scheme,
    scaffoldBackgroundColor: Tokens.bg,
    textTheme: text,
    materialTapTargetSize: MaterialTapTargetSize.padded,
    appBarTheme: AppBarTheme(
      backgroundColor: Tokens.bg,
      foregroundColor: Tokens.text,
      elevation: 0,
      titleTextStyle: text.titleLarge,
    ),
    cardTheme: const CardThemeData(
      color: Tokens.surface,
      elevation: 0,
      margin: EdgeInsets.symmetric(vertical: 6),
      shape: RoundedRectangleBorder(borderRadius: _radius, side: BorderSide(color: Tokens.border)),
    ),
    filledButtonTheme: _filledButtons,
    outlinedButtonTheme: _outlinedButtons,
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(minimumSize: const Size(48, 48), foregroundColor: Tokens.accent),
    ),
    inputDecorationTheme: _inputs,
    listTileTheme: const ListTileThemeData(minVerticalPadding: 12, iconColor: Tokens.text2),
    chipTheme: _chips,
    navigationBarTheme: _navigationBar,
    snackBarTheme: const SnackBarThemeData(behavior: SnackBarBehavior.floating),
    dividerColor: Tokens.border,
    switchTheme: _switches,
  );
}

const mono = TextStyle(fontFamily: monoFont, fontFeatures: [FontFeature.tabularFigures()]);
