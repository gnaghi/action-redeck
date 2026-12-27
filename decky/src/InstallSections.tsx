// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Installation, update and removal of Action ReDeck.

import {
  ButtonItem,
  ConfirmModal,
  PanelSection,
  PanelSectionRow,
  ToggleField,
  showModal,
} from "@decky/ui";

import { InstallStatus, SelftestRes } from "./backend";
import { ErrorRow, InfoRow, versionLabel } from "./common";
import { t, tx } from "./i18n";
import { EngineTest } from "./useChecks";
import { Install } from "./useInstall";

type SectionProps = { status: InstallStatus; install: Install };

function welcomeText(status: InstallStatus): string {
  if (!status.bundled_ok) {
    return status.bundled_error ? tx(status.bundled_error.message) : "";
  }
  const version = versionLabel(status.bundled_version);
  return t(
    "Le plugin contient Action ReDeck " +
      version +
      ". L'installation copie le programme dans ~/redeck et son service dans ~/.config/systemd/user : rien hors de votre dossier personnel, aucun mot de passe.",
    "The plugin contains Action ReDeck " +
      version +
      ". Installing copies the program into ~/redeck and its service into ~/.config/systemd/user: nothing outside your home folder, no password.",
  );
}

export function WelcomeSection({ status, install }: SectionProps) {
  const installing = install.busy === "install";
  return (
    <PanelSection title={t("Bienvenue", "Welcome")} spinner={installing}>
      <InfoRow
        label={t("Action ReDeck n'est pas installé", "Action ReDeck is not installed")}
        description={welcomeText(status)}
      />
      <PanelSectionRow>
        <ButtonItem
          layout="below"
          onClick={() => install.install("install")}
          disabled={!status.bundled_ok || install.busy !== null}
        >
          {installing
            ? t("Installation…", "Installing…")
            : t("Installer Action ReDeck", "Install Action ReDeck")}
        </ButtonItem>
      </PanelSectionRow>
      {install.message && <InfoRow description={install.message} />}
    </PanelSection>
  );
}

function updateLabel(status: InstallStatus): string {
  if (!status.installed) {
    return t("Installation incomplète", "Incomplete installation");
  }
  if (!status.binary_differs || status.installed_version === status.bundled_version) {
    return t("Mise à jour disponible (fichiers modifiés)", "Update available (changed files)");
  }
  const from = versionLabel(status.installed_version);
  const to = versionLabel(status.bundled_version);
  return t("Mise à jour disponible", "Update available") + " (" + from + " → " + to + ")";
}

export function UpdateSection({ status, install }: SectionProps) {
  const updating = install.busy === "update";
  const action = status.installed
    ? t("Mettre à jour", "Update")
    : t("Réparer l'installation", "Repair the installation");
  return (
    <PanelSection title={t("Mise à jour", "Update")} spinner={updating}>
      <InfoRow
        label={updateLabel(status)}
        description={
          status.active === "active"
            ? t(
                "Le démon sera redémarré ; l'application reste appairée.",
                "The daemon will be restarted; the app stays paired.",
              )
            : undefined
        }
      />
      <PanelSectionRow>
        <ButtonItem
          layout="below"
          onClick={() => install.install("update")}
          disabled={install.busy !== null}
        >
          {updating ? t("Mise à jour…", "Updating…") : action}
        </ButtonItem>
      </PanelSectionRow>
    </PanelSection>
  );
}

function SelftestResult({ result }: { result: SelftestRes }) {
  if (!result.ok) {
    return <ErrorRow error={result} />;
  }
  const label = result.passed
    ? t("Moteur OK", "Engine OK")
    : t("Échec du selftest", "Selftest failed");
  const description = result.passed
    ? t(
        "Recherche, écriture, pause et reprise fonctionnent sur ce Deck.",
        "Search, write, pause and resume work on this Deck.",
      )
    : result.failed.map((s) => (s.id || "?") + " : " + tx(s.summary)).join(" ; ");
  return (
    <InfoRow
      label={label + ` (${result.passed_steps}/${result.total})`}
      description={description}
    />
  );
}

function confirmUninstall(withData: boolean, onConfirm: () => void) {
  showModal(
    <ConfirmModal
      strTitle={t("Désinstaller Action ReDeck ?", "Uninstall Action ReDeck?")}
      strDescription={
        withData
          ? t(
              "Le démon est arrêté, puis ~/redeck et le service sont supprimés, ainsi que les données d'Action ReDeck : configuration (clé API Steam comprise), certificat TLS (l'application devra être ré-appairée), listes de suivi et fichiers temporaires. Les autres fichiers sont conservés.",
              "The daemon is stopped, then ~/redeck and the service are removed, along with Action ReDeck's data: configuration (Steam API key included), TLS certificate (the app will have to pair again), watch lists and temporary files. Other files are kept.",
            )
          : t(
              "Le démon est arrêté, puis ~/redeck et le service sont supprimés. Vos données (configuration, certificat, listes de suivi) sont conservées pour une réinstallation.",
              "The daemon is stopped, then ~/redeck and the service are removed. Your data (configuration, certificate, watch lists) is kept for a reinstall.",
            )
      }
      strOKButtonText={t("Désinstaller", "Uninstall")}
      strCancelButtonText={t("Annuler", "Cancel")}
      bDestructiveWarning={withData}
      onOK={onConfirm}
    />,
  );
}

type RemoveRowsProps = {
  install: Install;
  removeData: boolean;
  setRemoveData: (on: boolean) => void;
};

function RemoveRows({ install, removeData, setRemoveData }: RemoveRowsProps) {
  const uninstallClick = () =>
    confirmUninstall(removeData, () => {
      install.uninstall(removeData);
    });
  return (
    <>
      <PanelSectionRow>
        <ToggleField
          label={t("Supprimer aussi les données", "Also delete the data")}
          description={t(
            "Configuration, certificat, listes de suivi. Désactivé : elles sont conservées.",
            "Configuration, certificate, watch lists. Off: they are kept.",
          )}
          checked={removeData}
          disabled={install.busy !== null}
          onChange={setRemoveData}
        />
      </PanelSectionRow>
      <PanelSectionRow>
        <ButtonItem layout="below" onClick={uninstallClick} disabled={install.busy !== null}>
          {install.busy === "uninstall"
            ? t("Désinstallation…", "Uninstalling…")
            : t("Désinstaller Action ReDeck", "Uninstall Action ReDeck")}
        </ButtonItem>
      </PanelSectionRow>
    </>
  );
}

type InstalledProps = SectionProps & {
  selftest: EngineTest;
  canTest: boolean;
  removeData: boolean;
  setRemoveData: (on: boolean) => void;
};

export function InstalledSection(props: InstalledProps) {
  const { status, install, selftest } = props;
  return (
    <PanelSection
      title={t("Installation", "Installation")}
      spinner={install.busy === "uninstall" || selftest.busy}
    >
      <InfoRow label={t("Version installée", "Installed version")}>
        {status.binary_present ? versionLabel(status.installed_version) : t("aucune", "none")}
      </InfoRow>
      {status.bundled_ok && (
        <InfoRow label={t("Version du plugin", "Plugin's version")}>
          {versionLabel(status.bundled_version)}
        </InfoRow>
      )}
      {install.message && <InfoRow description={install.message} />}
      <PanelSectionRow>
        <ButtonItem
          layout="below"
          onClick={selftest.run}
          disabled={selftest.busy || !props.canTest || install.busy !== null}
        >
          {selftest.busy
            ? t("Test en cours…", "Testing…")
            : t("Tester le moteur (selftest)", "Test the engine (selftest)")}
        </ButtonItem>
      </PanelSectionRow>
      {selftest.result && <SelftestResult result={selftest.result} />}
      <RemoveRows
        install={install}
        removeData={props.removeData}
        setRemoveData={props.setRemoveData}
      />
    </PanelSection>
  );
}
