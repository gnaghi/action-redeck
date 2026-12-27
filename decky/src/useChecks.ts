// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import { useState } from "react";

import { BACKEND_ERROR, DoctorRes, SelftestRes, runDoctor, runSelftest } from "./backend";

export function useDoctor() {
  const [result, setResult] = useState<DoctorRes | null>(null);
  const [busy, setBusy] = useState(false);

  const run = async () => {
    setBusy(true);
    try {
      setResult(await runDoctor());
    } catch {
      setResult(BACKEND_ERROR);
    } finally {
      setBusy(false);
    }
  };

  return { result, busy, run, clear: () => setResult(null) };
}

export function useSelftest() {
  const [result, setResult] = useState<SelftestRes | null>(null);
  const [busy, setBusy] = useState(false);

  const run = async () => {
    setBusy(true);
    try {
      setResult(await runSelftest());
    } catch {
      setResult(BACKEND_ERROR);
    } finally {
      setBusy(false);
    }
  };

  return { result, busy, run, clear: () => setResult(null) };
}

export type DoctorCheckup = ReturnType<typeof useDoctor>;
export type EngineTest = ReturnType<typeof useSelftest>;
