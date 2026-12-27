// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { ButtonItem, ConfirmModal, PanelSection, PanelSectionRow, showModal } from "@decky/ui";

import { Qr } from "./backend";
import { InfoRow } from "./common";
import { t } from "./i18n";
import { Pairing } from "./usePairing";

function hhmm(ms: number): string {
  const d = new Date(ms);
  const pad = (n: number) => (n < 10 ? "0" : "") + n;
  return pad(d.getHours()) + ":" + pad(d.getMinutes());
}

// svgDataUri turns the SVG returned by the backend into an <img> source:
// an image cannot run scripts, unlike markup injected in the DOM.
function svgDataUri(svg: string): string {
  const bytes = new TextEncoder().encode(svg);
  let bin = "";
  bytes.forEach((b) => (bin += String.fromCharCode(b)));
  return "data:image/svg+xml;base64," + btoa(bin);
}

function confirmReset(onConfirm: () => void) {
  showModal(
    <ConfirmModal
      strTitle={t("Changer le code d'appairage ?", "Change the pairing code?")}
      strDescription={t(
        "Tous les téléphones appairés perdent l'accès et devront scanner le nouveau QR code. Le démon redémarre : les gels et les patchs actifs s'arrêtent.",
        "Every paired phone loses access and will have to scan the new QR code. The daemon restarts: active freezes and patches stop.",
      )}
      strOKButtonText={t("Changer", "Change")}
      strCancelButtonText={t("Annuler", "Cancel")}
      onOK={onConfirm}
    />,
  );
}

function QrRows({ qr, onHide }: { qr: Qr; onHide: () => void }) {
  const frame = {
    display: "flex",
    justifyContent: "center",
    background: "#fff",
    padding: "8px",
  };
  return (
    <>
      <PanelSectionRow>
        <div style={frame}>
          <img src={svgDataUri(qr.svg)} style={{ width: "100%", imageRendering: "pixelated" }} />
        </div>
      </PanelSectionRow>
      <InfoRow
        description={t(
          "Scannez-le avec l'application Action ReDeck. Ne le montrez à personne : il donne accès au démon.",
          "Scan it with the Action ReDeck app. Show it to nobody: it grants access to the daemon.",
        )}
      />
      <PanelSectionRow>
        <ButtonItem layout="below" onClick={onHide}>
          {t("Masquer le QR code", "Hide the QR code")}
        </ButtonItem>
      </PanelSectionRow>
    </>
  );
}

export function PairingSection({ pairing, locked }: { pairing: Pairing; locked: boolean }) {
  const { qr, pairedAt } = pairing;
  let rows;
  if (qr !== null) {
    rows = <QrRows qr={qr} onHide={pairing.hideQr} />;
  } else if (pairedAt !== null) {
    rows = (
      <InfoRow
        label={t("Appairé", "Paired")}
        description={t("Téléphone appairé à ", "Phone paired at ") + hhmm(pairedAt) + "."}
      />
    );
  } else {
    rows = (
      <PanelSectionRow>
        <ButtonItem layout="below" onClick={pairing.showQr}>
          {t("Afficher le QR code", "Show the QR code")}
        </ButtonItem>
        <ButtonItem
          layout="below"
          onClick={() => confirmReset(pairing.reset)}
          disabled={pairing.resetting || locked}
        >
          {t("Ré-appairer (nouveau code)", "Re-pair (new code)")}
        </ButtonItem>
      </PanelSectionRow>
    );
  }
  return <PanelSection title={t("Appairage", "Pairing")}>{rows}</PanelSection>;
}
