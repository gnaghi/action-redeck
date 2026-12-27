// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { PanelSection, PanelSectionRow, ToggleField } from "@decky/ui";
import { useState } from "react";

import { BACKEND_ERROR, Status, StatusRes, startDaemon, stopDaemon } from "./backend";
import { InfoRow, showError } from "./common";
import { t, tx } from "./i18n";

function stateLabel(active: string): string {
  switch (active) {
    case "active":
      return t("En marche", "Running");
    case "activating":
      return t("Démarrage…", "Starting…");
    case "deactivating":
      return t("Arrêt…", "Stopping…");
    case "inactive":
      return t("Arrêté", "Stopped");
    case "failed":
      return t(
        "En échec (voir journalctl --user -u redeck)",
        "Failed (see journalctl --user -u redeck)",
      );
    default:
      return t("Inconnu", "Unknown");
  }
}

export function useDaemonSwitch(
  hideQr: () => void,
  setStatus: (status: StatusRes) => void,
  refresh: () => Promise<void>,
) {
  const [busy, setBusy] = useState(false);

  const toggle = async (on: boolean) => {
    setBusy(true);
    hideQr();
    try {
      const res = await (on ? startDaemon() : stopDaemon());
      if (!res.ok) {
        showError(res);
        await refresh();
      } else {
        setStatus(res);
      }
    } catch {
      showError(BACKEND_ERROR);
    } finally {
      setBusy(false);
    }
  };

  return { busy, toggle };
}

type Props = {
  status: Status;
  locked: boolean;
  toggle: (on: boolean) => Promise<void>;
};

export function DaemonSection({ status, locked, toggle }: Props) {
  const running = status.active === "active";
  const refused = status.install_error?.error === "bad_binary" ? status.install_error : null;

  return (
    <PanelSection title={t("Démon", "Daemon")}>
      {refused && (
        <InfoRow
          label={t("Binaire refusé", "Binary refused")}
          description={tx(refused.message)}
        />
      )}
      <PanelSectionRow>
        <ToggleField
          label="Action ReDeck"
          description={stateLabel(status.active)}
          checked={running}
          disabled={!status.installed || !status.unit || locked}
          onChange={toggle}
        />
      </PanelSectionRow>
      {running && status.listen && (
        <InfoRow label={t("Adresse", "Address")} description={status.listen} />
      )}
      {status.clients !== null && (
        <InfoRow label={t("Clients connectés", "Connected clients")}>{status.clients}</InfoRow>
      )}
    </PanelSection>
  );
}
