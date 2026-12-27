// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// The methods of the Python backend (class Plugin in main.py) and their results.

import { callable } from "@decky/api";

import { Text } from "./i18n";

export type ErrorResult = { ok: false; error: string; message: Text };

export type ResetRes = { ok: true; restarted: boolean } | ErrorResult;

export type Status = {
  ok: true;
  installed: boolean;
  install_error: ErrorResult | null;
  unit: boolean;
  active: string;
  listen: string | null;
  game: { name: string | null; app_id: string | null; online_only: boolean } | null;
  clients: number | null;
};

export type Qr = { ok: true; svg: string; listen: string | null };

// paired_at: seconds since the epoch (UTC), set when paired is true.
export type PairingState = {
  ok: true;
  paired: boolean;
  paired_at: number | null;
  clients: number | null;
};

export type DoctorCheck = {
  id: string;
  status: "warn" | "fail";
  summary: Text;
  hint: Text | null;
};

export type Doctor = {
  ok: true;
  version: string | null;
  counts: { ok: number; warn: number; fail: number; info: number };
  checks: DoctorCheck[];
};

export type InstallStatus = {
  ok: true;
  installed: boolean;
  binary_present: boolean;
  binary_error: ErrorResult | null;
  unit_present: boolean;
  installed_version: string | null;
  bundled_ok: boolean;
  bundled_error: ErrorResult | null;
  bundled_version: string | null;
  binary_differs: boolean;
  unit_differs: boolean;
  update_available: boolean;
  active: string;
  restarted?: boolean;
};

export type Uninstalled = { ok: true; removed: string[]; kept: string[]; warnings: string[] };

export type SelftestStep = { id: string | null; status: string | null; summary: Text };

export type Selftest = {
  ok: true;
  passed: boolean;
  version: string | null;
  total: number;
  passed_steps: number;
  failed: SelftestStep[];
};

export type StatusRes = Status | ErrorResult;
export type InstallRes = InstallStatus | ErrorResult;
export type UninstallRes = Uninstalled | ErrorResult;
export type SelftestRes = Selftest | ErrorResult;
export type QrRes = Qr | ErrorResult;
export type PairingStateRes = PairingState | ErrorResult;
export type DoctorRes = Doctor | ErrorResult;

export const getStatus = callable<[], StatusRes>("get_status");
export const startDaemon = callable<[], StatusRes>("start_daemon");
export const stopDaemon = callable<[], StatusRes>("stop_daemon");
export const getPairingQr = callable<[], QrRes>("get_pairing_qr");
export const resetPairing = callable<[], ResetRes>("reset_pairing");
export const getPairingState = callable<[], PairingStateRes>("get_pairing_state");
export const runDoctor = callable<[], DoctorRes>("run_doctor");
export const getInstallStatus = callable<[], InstallRes>("get_install_status");
export const installRedeck = callable<[], InstallRes>("install_redeck");
export const uninstallRedeck = callable<[boolean], UninstallRes>("uninstall_redeck");
export const runSelftest = callable<[], SelftestRes>("run_selftest");

// Shown when the call itself fails.
export const BACKEND_ERROR: ErrorResult = {
  ok: false,
  error: "backend",
  message: { fr: "Backend injoignable.", en: "Backend unreachable." },
};
