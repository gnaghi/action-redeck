// Copyright (C) 2026 gnaghi
// SPDX-License-Identifier: GPL-3.0-or-later
//
// French by default, English when the Steam client language is English,
// like the redeck binary.

export type Text = { fr: string; en: string };

// @decky/ui already declares window.LocalizationManager; read it through a
// narrow local view so this file does not redeclare the global.
type LocaleWindow = { LocalizationManager?: { m_rgLocalesToUse?: string[] } };

// steamLanguage reads the Steam UI locale (undocumented global of the
// Steam client; falls back to the browser language of its CEF).
function steamLanguage(): string {
  try {
    const loc = (window as unknown as LocaleWindow).LocalizationManager?.m_rgLocalesToUse?.[0];
    if (typeof loc === "string" && loc !== "") {
      return loc;
    }
  } catch {
    // ignore: use navigator.language
  }
  return typeof navigator !== "undefined" ? navigator.language || "" : "";
}

function isEnglish(lang: string): boolean {
  const l = lang.toLowerCase();
  return l === "en" || l === "english" || l.startsWith("en-") || l.startsWith("en_");
}

const english = isEnglish(steamLanguage());

export function t(fr: string, en: string): string {
  return english ? en : fr;
}

export function tx(text: Text): string {
  return (english ? text.en : text.fr) || text.fr || text.en;
}
