// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Quick Access Menu panel of the Action ReDeck Decky plugin: installation,
// update and removal of Action ReDeck from the binary bundled in the plugin,
// daemon on/off, pairing QR code, detected game, selftest and doctor
// warnings. All work is done by the Python backend (main.py), which only
// writes inside the user's home and drives the systemd user unit.

import { PanelSection, PanelSectionRow, staticClasses } from "@decky/ui";
import { definePlugin, useQuickAccessVisible } from "@decky/api";
import { useState } from "react";

import { DaemonSection, useDaemonSwitch } from "./DaemonSection";
import { DoctorSection } from "./DoctorSection";
import { InstalledSection, UpdateSection, WelcomeSection } from "./InstallSections";
import { Logo } from "./Logo";
import { PairingSection } from "./PairingSection";
import { Status } from "./backend";
import { ErrorRow, InfoRow } from "./common";
import { t } from "./i18n";
import { useDoctor, useSelftest } from "./useChecks";
import { InstallAction, useInstall } from "./useInstall";
import { usePairing } from "./usePairing";
import { useStatus } from "./useStatus";

function GameSection({ game }: { game: Status["game"] }) {
  return (
    <PanelSection title={t("Jeu détecté", "Detected game")}>
      <InfoRow
        label={game ? game.name || t("(nom inconnu)", "(unknown name)") : t("Aucun", "None")}
        description={game && game.app_id ? "AppID " + game.app_id : undefined}
      />
      {game && game.online_only ? (
        <InfoRow
          description={t(
            "Jeu uniquement en ligne contre d'autres joueurs : non pris en charge",
            "Game only played online against other players: not supported",
          )}
        />
      ) : null}
    </PanelSection>
  );
}

function Content() {
  const visible = useQuickAccessVisible();
  const { status, setStatus, refresh } = useStatus(visible);
  const pairing = usePairing(visible, status, setStatus, refresh);
  const daemon = useDaemonSwitch(pairing.hideQr, setStatus, refresh);
  const doctor = useDoctor();
  const selftest = useSelftest();
  const [removeData, setRemoveData] = useState(false);

  const beforeAction = (action: InstallAction) => {
    if (action === "uninstall") {
      selftest.clear();
      doctor.clear();
    }
    pairing.hideQr();
  };
  const install = useInstall(visible, beforeAction, refresh);

  if (status === null) {
    return (
      <PanelSection title="Action ReDeck" spinner>
        <InfoRow label={t("Chargement…", "Loading…")} />
      </PanelSection>
    );
  }
  if (!status.ok) {
    return (
      <PanelSection title="Action ReDeck">
        <ErrorRow error={status} />
      </PanelSection>
    );
  }

  const inst = install.inst !== null && install.inst.ok ? install.inst : null;
  const present = inst !== null && (inst.binary_present || inst.unit_present);
  const locked = install.busy !== null;

  return (
    <>
      <PanelSection>
        <PanelSectionRow>
          <Logo />
        </PanelSectionRow>
      </PanelSection>
      {install.inst !== null && !install.inst.ok && (
        <PanelSection title={t("Installation", "Installation")}>
          <ErrorRow error={install.inst} />
        </PanelSection>
      )}
      {inst && !present && <WelcomeSection status={inst} install={install} />}
      {inst && present && inst.update_available && inst.bundled_ok && (
        <UpdateSection status={inst} install={install} />
      )}
      {(inst === null || present) && (
        <>
          <DaemonSection
            status={status}
            locked={daemon.busy || locked}
            toggle={daemon.toggle}
          />
          {status.active === "active" && <PairingSection pairing={pairing} locked={locked} />}
          <GameSection game={status.game} />
          <DoctorSection doctor={doctor} locked={!status.installed || locked} />
        </>
      )}
      {inst && present && (
        <InstalledSection
          status={inst}
          install={install}
          selftest={selftest}
          canTest={status.installed}
          removeData={removeData}
          setRemoveData={setRemoveData}
        />
      )}
      {inst === null && install.message && (
        <PanelSection>
          <InfoRow description={install.message} />
        </PanelSection>
      )}
    </>
  );
}

function Icon() {
  // The sight of the logo, inline to avoid an icon dependency.
  return (
    <svg
      viewBox="0 0 24 24"
      width="1em"
      height="1em"
      fill="none"
      stroke="currentColor"
      strokeWidth={2.5}
    >
      <circle cx="12" cy="12" r="7" />
      <path d="M12 1 V8 M12 16 V23 M1 12 H8 M16 12 H23" />
    </svg>
  );
}

export default definePlugin(() => ({
  name: "Action ReDeck",
  titleView: <div className={staticClasses.Title}>Action ReDeck</div>,
  content: <Content />,
  icon: <Icon />,
}));
