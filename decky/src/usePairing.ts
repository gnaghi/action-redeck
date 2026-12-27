// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { Dispatch, SetStateAction, useCallback, useEffect, useRef, useState } from "react";

import {
  BACKEND_ERROR,
  Qr,
  StatusRes,
  getPairingQr,
  getPairingState,
  resetPairing,
} from "./backend";
import { showError } from "./common";

const QR_TIMEOUT_MS = 120000;
const PAIRING_POLL_MS = 1000;
const PAIRED_MS = 10000;

// Calls onTick every ms while there is a subject, never twice at the same
// time. Starts over when the subject changes.
// alive() is false once the effect has been cleaned up.
function usePolling(
  subject: object | null,
  ms: number,
  onTick: (alive: () => boolean) => Promise<void>,
) {
  useEffect(() => {
    if (subject === null) {
      return;
    }
    let cancelled = false;
    let inFlight = false;
    const poll = async () => {
      if (inFlight) {
        return;
      }
      inFlight = true;
      try {
        await onTick(() => !cancelled);
      } catch {
        // Backend unreachable: the next tick retries.
      } finally {
        inFlight = false;
      }
    };
    const id = window.setInterval(poll, ms);
    return () => {
      cancelled = true;
      window.clearInterval(id);
    };
  }, [subject, ms, onTick]);
}

// A value that goes back to null after ms, on clear() and on unmount.
function useExpiring<T>(ms: number) {
  const [value, setValue] = useState<T | null>(null);
  const timer = useRef<number | undefined>(undefined);

  const clear = useCallback(() => {
    window.clearTimeout(timer.current);
    timer.current = undefined;
    setValue(null);
  }, []);

  const show = useCallback(
    (v: T) => {
      setValue(v);
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(clear, ms);
    },
    [clear, ms],
  );

  useEffect(() => clear, [clear]);

  return { value, show, clear };
}

// The QR code carries the daemon token: it is shown on demand, hidden again
// after QR_TIMEOUT_MS or when the menu closes, and never logged. While it is
// shown, the backend tells when a phone has paired: the QR code then closes
// and the time of the pairing is shown for PAIRED_MS. Without the daemon's
// state file the backend never reports a pairing.
export function usePairing(
  visible: boolean,
  status: StatusRes | null,
  setStatus: Dispatch<SetStateAction<StatusRes | null>>,
  refresh: () => Promise<void>,
) {
  const { value: qr, show: setQr, clear: hideQr } = useExpiring<Qr>(QR_TIMEOUT_MS);
  // Milliseconds since the epoch.
  const { value: pairedAt, show: setPaired, clear: clearPaired } = useExpiring<number>(PAIRED_MS);
  const [resetting, setResetting] = useState(false);

  useEffect(() => {
    if (!visible) {
      hideQr();
      clearPaired();
    }
  }, [visible, hideQr, clearPaired]);

  const poll = useCallback(
    async (alive: () => boolean) => {
      const res = await getPairingState();
      if (!alive() || !res.ok) {
        return;
      }
      setStatus((s) => (s !== null && s.ok ? { ...s, clients: res.clients } : s));
      if (res.paired && res.paired_at !== null) {
        hideQr();
        setPaired(res.paired_at * 1000);
      }
    },
    [setStatus, hideQr, setPaired],
  );
  usePolling(visible ? qr : null, PAIRING_POLL_MS, poll);

  // The QR code is useless (and stale) once the daemon stops.
  useEffect(() => {
    if (status && (!status.ok || status.active !== "active")) {
      hideQr();
    }
  }, [status, hideQr]);

  const showQr = async () => {
    try {
      const res = await getPairingQr();
      if (!res.ok) {
        showError(res);
        return;
      }
      clearPaired();
      setQr(res);
    } catch {
      showError(BACKEND_ERROR);
    }
  };

  // Replaces the code, which disconnects every phone, and shows the new one.
  const reset = async () => {
    setResetting(true);
    hideQr();
    clearPaired();
    try {
      const res = await resetPairing();
      if (!res.ok) {
        showError(res);
      } else {
        await showQr();
      }
    } catch {
      showError(BACKEND_ERROR);
    } finally {
      setResetting(false);
      await refresh();
    }
  };

  return { qr, pairedAt, resetting, showQr, hideQr, reset };
}

export type Pairing = ReturnType<typeof usePairing>;
