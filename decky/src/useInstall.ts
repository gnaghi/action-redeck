// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { useCallback, useEffect, useState } from "react";

import {
  BACKEND_ERROR,
  InstallRes,
  InstallStatus,
  Uninstalled,
  getInstallStatus,
  installRedeck,
  uninstallRedeck,
} from "./backend";
import { showError, toast, versionLabel } from "./common";
import { t, tx } from "./i18n";

export type InstallAction = "install" | "update" | "uninstall";

function installedMessage(kind: "install" | "update", res: InstallStatus): string {
  let msg =
    kind === "install"
      ? t("Action ReDeck installé", "Action ReDeck installed")
      : t("Action ReDeck mis à jour", "Action ReDeck updated");
  msg += " (" + versionLabel(res.installed_version) + ").";
  if (res.restarted) {
    msg += " " + t(
      "Démon redémarré : l'application se reconnecte seule.",
      "Daemon restarted: the app reconnects on its own.",
    );
  }
  return msg;
}

function uninstalledMessage(withData: boolean, res: Uninstalled): string {
  let msg = t("Action ReDeck désinstallé.", "Action ReDeck uninstalled.");
  msg += withData
    ? " " + t("Données supprimées.", "Data deleted.")
    : " " + t("Données conservées.", "Data kept.");
  if (res.kept.length > 0) {
    msg +=
      " " +
      t(
        "Conservés (non créés par Action ReDeck) : ",
        "Kept (not created by Action ReDeck): ",
      ) +
      res.kept.join(", ");
  }
  return msg;
}

// State of the installation and the actions on it. onStart(action) runs
// before each action, onDone() after it, even when it failed.
export function useInstall(
  visible: boolean,
  onStart: (action: InstallAction) => void,
  onDone: () => Promise<void>,
) {
  const [inst, setInst] = useState<InstallRes | null>(null);
  // The action that runs.
  const [busy, setBusy] = useState<InstallAction | null>(null);
  const [message, setMessage] = useState<string | null>(null);

  const refreshInstall = useCallback(async () => {
    try {
      setInst(await getInstallStatus());
    } catch {
      setInst(BACKEND_ERROR);
    }
  }, []);

  // Hashes and runs "redeck version": once per opening, not polled.
  useEffect(() => {
    if (visible) {
      refreshInstall();
    }
  }, [visible, refreshInstall]);

  const begin = (action: InstallAction) => {
    setBusy(action);
    setMessage(null);
    onStart(action);
  };

  const install = async (kind: "install" | "update") => {
    begin(kind);
    try {
      const res = await installRedeck();
      if (!res.ok) {
        showError(res);
        setMessage(tx(res.message));
        await refreshInstall();
        return;
      }
      setInst(res);
      const msg = installedMessage(kind, res);
      toast(msg);
      setMessage(msg);
    } catch {
      showError(BACKEND_ERROR);
    } finally {
      setBusy(null);
      await onDone();
    }
  };

  const uninstall = async (withData: boolean) => {
    begin("uninstall");
    try {
      const res = await uninstallRedeck(withData);
      if (!res.ok) {
        showError(res);
        setMessage(tx(res.message));
        return;
      }
      toast(t("Action ReDeck désinstallé.", "Action ReDeck uninstalled."));
      setMessage(uninstalledMessage(withData, res));
    } catch {
      showError(BACKEND_ERROR);
    } finally {
      setBusy(null);
      await refreshInstall();
      await onDone();
    }
  };

  return { inst, busy, message, install, uninstall };
}

export type Install = ReturnType<typeof useInstall>;
