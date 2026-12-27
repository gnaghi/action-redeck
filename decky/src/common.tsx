// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Small helpers shared by the sections of the panel.

import { Field, PanelSectionRow } from "@decky/ui";
import { toaster } from "@decky/api";
import { ReactNode } from "react";

import { ErrorResult } from "./backend";
import { t, tx } from "./i18n";

export function toast(body: string) {
  toaster.toast({ title: "Action ReDeck", body });
}

export function showError(res: ErrorResult) {
  toast(tx(res.message));
}

export function versionLabel(v: string | null): string {
  return v || t("version inconnue", "unknown version");
}

type InfoRowProps = { label?: string; description?: string; children?: ReactNode };

export function InfoRow({ label, description, children }: InfoRowProps) {
  return (
    <PanelSectionRow>
      <Field label={label} description={description}>
        {children}
      </Field>
    </PanelSectionRow>
  );
}

export function ErrorRow({ error }: { error: ErrorResult }) {
  return <InfoRow label={t("Erreur", "Error")} description={tx(error.message)} />;
}
