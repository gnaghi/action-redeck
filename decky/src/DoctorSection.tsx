// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { ButtonItem, PanelSection, PanelSectionRow } from "@decky/ui";

import { DoctorCheck, DoctorRes } from "./backend";
import { ErrorRow, InfoRow } from "./common";
import { t, tx } from "./i18n";
import { DoctorCheckup } from "./useChecks";

function CheckRow({ check }: { check: DoctorCheck }) {
  return (
    <InfoRow
      label={(check.status === "fail" ? "FAIL " : "WARN ") + check.id}
      description={tx(check.summary) + (check.hint ? " → " + tx(check.hint) : "")}
    />
  );
}

function DoctorResult({ result }: { result: DoctorRes }) {
  if (!result.ok) {
    return <ErrorRow error={result} />;
  }
  if (result.checks.length === 0) {
    return (
      <InfoRow
        label={t("Aucun problème", "No problem")}
        description={`${result.counts.ok} ok, ${result.counts.info} info`}
      />
    );
  }
  return (
    <>
      {result.checks.map((c) => (
        <CheckRow key={c.id} check={c} />
      ))}
    </>
  );
}

export function DoctorSection({ doctor, locked }: { doctor: DoctorCheckup; locked: boolean }) {
  return (
    <PanelSection title={t("Diagnostic", "Diagnostics")} spinner={doctor.busy}>
      <PanelSectionRow>
        <ButtonItem layout="below" onClick={doctor.run} disabled={doctor.busy || locked}>
          {t("Lancer redeck doctor", "Run redeck doctor")}
        </ButtonItem>
      </PanelSectionRow>
      {doctor.result && <DoctorResult result={doctor.result} />}
    </PanelSection>
  );
}
