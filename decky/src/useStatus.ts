// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { useCallback, useEffect, useState } from "react";

import { BACKEND_ERROR, StatusRes, getStatus } from "./backend";

const POLL_MS = 5000;

// Status of the daemon, polled only while the Quick Access Menu is open.
export function useStatus(visible: boolean) {
  const [status, setStatus] = useState<StatusRes | null>(null);

  const refresh = useCallback(async () => {
    try {
      setStatus(await getStatus());
    } catch {
      setStatus(BACKEND_ERROR);
    }
  }, []);

  useEffect(() => {
    if (!visible) {
      return;
    }
    refresh();
    const id = window.setInterval(refresh, POLL_MS);
    return () => window.clearInterval(id);
  }, [visible, refresh]);

  return { status, setStatus, refresh };
}
