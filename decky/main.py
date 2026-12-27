# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright (C) 2026 gnaghi

"""Decky Loader backend of the Action ReDeck plugin.

The plugin drives the systemd *user* unit redeck.service, runs
read-only redeck subcommands (pair, game, doctor, version) and the
self-contained "redeck selftest" (which only touches a child process
of its own). It never reads or writes the memory of any other process
and refuses to work as root.

It also installs, updates and uninstalls redeck for the user from the
files bundled in the plugin zip (bin/redeck, bin/redeck.service,
bin/VERSION, checked against bin/SHA256SUMS):
  ~/redeck/redeck                       static binary (0755, dir 0700)
  ~/.config/systemd/user/redeck.service   user unit (0644)
Nothing is written outside $HOME, no sudo, no pacman. Decky extracts the
zip as root and may drop the exec bit: the bundled binary is never run
from the plugin folder, only copied (its version comes from bin/VERSION).

Decky runs this file in a child of the root plugin_loader service, after
setuid/setgid to the user owning ~/homebrew (plugin.json has no "root"
flag), with HOME and USER set but without XDG_RUNTIME_DIR nor
DBUS_SESSION_BUS_ADDRESS, and with the LD_LIBRARY_PATH of the frozen
loader. Every command therefore gets an explicit, minimal environment.

While the QR code is shown, the frontend polls get_pairing_state, which
reads the daemon's local state file $XDG_RUNTIME_DIR/redeck/status.json
(connected clients, time of the last authenticated request; no token,
no client address) to close the QR code once a phone has paired.

Secrets: the pairing QR code carries the daemon token. Its SVG goes from
"redeck pair --json" to the frontend only; the raw URL is never read
here, and no command output is ever logged.

Standard library only (Decky's embedded Python); tested with unittest.
"""

import asyncio
import calendar
import errno
import hashlib
import json
import os
import pwd
import re
import shutil
import stat
import time

try:  # Provided by Decky Loader at runtime; absent in unit tests.
    import decky  # type: ignore
except ImportError:  # pragma: no cover - replaced by a stub in tests
    decky = None

UNIT = "redeck.service"
SYSTEMCTL = "/usr/bin/systemctl"
SAFE_PATH = "/usr/bin:/bin"

# Timeouts in seconds.
T_SYSTEMCTL = 20
T_PAIR = 5
T_GAME = 10
T_DOCTOR = 60
T_VERSION = 5
T_SELFTEST = 120

# Files of the plugin zip, next to this file (see scripts/package-decky.sh).
BUNDLE_DIR = os.path.join(os.path.dirname(os.path.abspath(__file__)), "bin")
SUMS_FILE = "SHA256SUMS"
BUNDLE_FILES = ("redeck", UNIT, "VERSION")

# What "uninstall with data" removes, relative to ~/.config/redeck and
# ~/.local/share/redeck: only the files redeck itself writes or reads
# there. Anything else found in these folders is kept and reported.
CONFIG_FILES = ("config.json", "pairing.txt", "token", "tls/cert.pem", "tls/key.pem")
CONFIG_DIRS = ("tls",)
DATA_TREES = ("watchlists", "scratch")

_VERSION_RE = re.compile(r"^[0-9A-Za-z.+_~-]{1,64}$")

# After a start, serve writes its pairing file once it listens: wait for it
# so that the status returned by start already has the listen address.
PAIR_WAIT = 3.0
PAIR_POLL = 0.2

# States of the unit in which the daemon runs or is about to.
RUNNING_STATES = ("active", "activating", "reloading")
UNIT_STATES = RUNNING_STATES + ("inactive", "failed", "deactivating")

# Upper bound for any command output read into memory.
MAX_OUTPUT = 1 << 20

# Local state file written by "redeck serve", relative to
# $XDG_RUNTIME_DIR. It is a few dozen bytes: anything larger is refused
# unread.
STATE_FILE = os.path.join("redeck", "status.json")
MAX_STATE = 4096
MAX_CLIENTS = 1 << 16

# RFC 3339 date-time as written by Go's time.RFC3339 / RFC3339Nano.
_RFC3339_RE = re.compile(
    r"^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(\.\d{1,9})?"
    r"(?:([Zz])|([+-])(\d{2}):(\d{2}))$", re.ASCII)


def _log(level, msg):
    """Logs a fixed message; never pass command output or secrets."""
    if decky is not None:
        getattr(decky.logger, level)(msg)


def _err(code, fr, en):
    return {"ok": False, "error": code, "message": {"fr": fr, "en": en}}


async def run_command(argv, env, timeout):
    """Runs argv without a shell; returns (returncode, stdout, stderr).

    returncode is None on timeout (the process is killed)."""
    proc = await asyncio.create_subprocess_exec(
        *argv,
        stdin=asyncio.subprocess.DEVNULL,
        stdout=asyncio.subprocess.PIPE,
        stderr=asyncio.subprocess.PIPE,
        env=env,
        start_new_session=True,
    )
    try:
        out, err = await asyncio.wait_for(proc.communicate(), timeout)
    except asyncio.TimeoutError:
        try:
            proc.kill()
        except ProcessLookupError:
            pass
        await proc.wait()
        return None, b"", b""
    return proc.returncode, out[:MAX_OUTPUT], err[:MAX_OUTPUT]


class Control:
    """redeck control logic, independent of Decky (testable).

    runner: async (argv, env, timeout) -> (rc|None, stdout, stderr).
    sleep, clock: asyncio.sleep and time.monotonic (test hooks).
    wallclock: time.time, compared with the daemon's UTC timestamps.
    runtime_dir: $XDG_RUNTIME_DIR of the user (default /run/user/<uid>).
    """

    def __init__(self, uid=None, home=None, runner=run_command, lstat=os.lstat,
                 sleep=asyncio.sleep, clock=time.monotonic, bundle_dir=BUNDLE_DIR,
                 systemctl=SYSTEMCTL, wallclock=time.time, runtime_dir=None):
        self.uid = os.getuid() if uid is None else uid
        if home is None:
            home = pwd.getpwuid(self.uid).pw_dir
        self.home = home
        self.runner = runner
        self.lstat = lstat
        self.sleep = sleep
        self.clock = clock
        self.bundle_dir = bundle_dir
        self.systemctl = systemctl
        self.wallclock = wallclock
        if runtime_dir is None:
            runtime_dir = "/run/user/%d" % self.uid
        self.runtime_dir = runtime_dir
        self.state_file = os.path.join(self.runtime_dir, STATE_FILE)
        # Wall-clock time the current QR code was handed to the frontend.
        self._qr_t0 = None
        self.bindir = os.path.join(home, "redeck")
        self.binary = os.path.join(self.bindir, "redeck")
        self.unit_dir = os.path.join(home, ".config", "systemd", "user")
        self.unit_path = os.path.join(self.unit_dir, UNIT)
        self.wants_link = os.path.join(self.unit_dir, "default.target.wants", UNIT)
        self.config_dir = os.path.join(home, ".config", "redeck")
        self.data_dir = os.path.join(home, ".local", "share", "redeck")
        self._lock = asyncio.Lock()
        self._bundle_cache = None

    # Environment -------------------------------------------------------

    def env(self):
        """Minimal environment of the user session for systemctl --user."""
        try:
            user = pwd.getpwuid(self.uid).pw_name
        except KeyError:
            user = str(self.uid)
        runtime = self.runtime_dir
        return {
            "PATH": SAFE_PATH,
            "HOME": self.home,
            "USER": user,
            "LOGNAME": user,
            "XDG_RUNTIME_DIR": runtime,
            "DBUS_SESSION_BUS_ADDRESS": "unix:path=%s/bus" % runtime,
            "LANG": "C.UTF-8",
        }

    def refuse_root(self):
        if self.uid == 0:
            return _err("root",
                        "Le backend tourne en root : refusé (le plugin ne doit pas avoir le drapeau root).",
                        "The backend runs as root: refused (the plugin must not have the root flag).")
        return None

    def binary_problem(self):
        """Returns None if ~/redeck/redeck is a regular executable file
        owned by the user and not writable by others, else an error."""
        try:
            st = self.lstat(self.binary)
        except FileNotFoundError:
            return _err("not_installed",
                        "Action ReDeck n'est pas installé (~/redeck/redeck absent).",
                        "Action ReDeck is not installed (~/redeck/redeck missing).")
        except OSError:
            return _err("not_installed", "~/redeck/redeck illisible.",
                        "~/redeck/redeck is unreadable.")
        if (not stat.S_ISREG(st.st_mode) or st.st_uid != self.uid
                or st.st_mode & 0o022 or not st.st_mode & 0o100):
            return _err("bad_binary",
                        "~/redeck/redeck doit être un fichier exécutable à vous, non modifiable par les autres.",
                        "~/redeck/redeck must be an executable file you own, not writable by others.")
        return None

    def unit_installed(self):
        try:
            return stat.S_ISREG(self.lstat(self.unit_path).st_mode)
        except OSError:
            return False

    # systemd -------------------------------------------------------------

    async def is_active(self):
        argv = [self.systemctl, "--user", "is-active", UNIT]
        rc, out, _ = await self.runner(argv, self.env(), T_SYSTEMCTL)
        if rc is None:
            return "unknown"
        state = out.decode("utf-8", "replace").strip()
        return state if state in UNIT_STATES else "unknown"

    async def _systemctl(self, verb, unit=True):
        argv = [self.systemctl, "--user", verb] + ([UNIT] if unit else [])
        rc, _, err = await self.runner(argv, self.env(), T_SYSTEMCTL)
        if rc == 0:
            return None
        if rc is None:
            _log("warning", "systemctl --user %s timed out" % verb)
            return _err("timeout", "systemctl ne répond pas.", "systemctl does not answer.")
        # systemctl's own message (unit names, D-Bus errors) holds no secret.
        reason = err.decode("utf-8", "replace")[:300].strip()
        _log("warning", "systemctl --user %s failed (%d): %s" % (verb, rc, reason))
        return _err("systemctl", "Échec de systemctl --user %s (code %d)." % (verb, rc),
                    "systemctl --user %s failed (status %d)." % (verb, rc))

    async def start(self):
        bad = self.refuse_root() or self.binary_problem()
        if bad:
            return bad
        if not self.unit_installed():
            return _err("no_unit",
                        "Unité systemd absente : touchez « Installer Action ReDeck ».",
                        "systemd unit missing: press \u201cInstall Action ReDeck\u201d.")
        async with self._lock:
            bad = await self._systemctl("start")
            if bad:
                return bad
            _log("info", "redeck.service started")
        await self._wait_pairing()
        return await self.status()

    async def _wait_pairing(self):
        """Polls "redeck pair" every PAIR_POLL s for at most PAIR_WAIT s
        until the daemon has written its pairing file; True if it has."""
        deadline = self.clock() + PAIR_WAIT
        while True:
            if await self._pair() is not None:
                return True
            if self.clock() >= deadline:
                _log("info", "pairing file not written yet after start")
                return False
            await self.sleep(PAIR_POLL)

    async def stop(self):
        bad = self.refuse_root()
        if bad:
            return bad
        async with self._lock:
            bad = await self._systemctl("stop")
            if bad:
                return bad
            _log("info", "redeck.service stopped")
        return await self.status()

    # redeck subcommands -------------------------------------------------

    async def _redeck_json(self, args, timeout):
        """Runs ~/redeck/redeck args; returns (rc, parsed JSON or None)."""
        rc, out, _ = await self.runner([self.binary] + args, self.env(), timeout)
        if rc != 0:
            return rc, None
        try:
            return rc, json.loads(out.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            return rc, None

    async def _pair(self):
        rc, data = await self._redeck_json(["pair", "--json"], T_PAIR)
        if rc == 0 and isinstance(data, dict) and isinstance(data.get("svg"), str):
            return data
        return None

    async def pairing_qr(self):
        """Returns {"ok", "svg", "listen"}; the raw URL is never returned."""
        bad = self.refuse_root() or self.binary_problem()
        if bad:
            return bad
        data = await self._pair()
        if data is None or not data["svg"].startswith("<svg"):
            return _err("no_pairing",
                        "Pas de QR code : démarrez le démon (ou il tourne dans un terminal, qui l'affiche).",
                        "No QR code: start the daemon (or it runs in a terminal, which shows it).")
        self._qr_t0 = self.wallclock()
        return {"ok": True, "svg": data["svg"], "listen": _str(data.get("listen"))}

    async def reset_pairing(self):
        """Replaces the pairing token: every phone has to pair again. The
        daemon is restarted when it runs, so that the old one stops working."""
        bad = self.refuse_root() or self.binary_problem()
        if bad:
            return bad
        async with self._lock:
            rc, _, _ = await self.runner([self.binary, "pair", "--reset"], self.env(), T_PAIR)
            if rc != 0:
                return _err("reset",
                            "Le code d'appairage n'a pas pu être changé : l'ancien reste valable.",
                            "The pairing code could not be changed: the old one still works.")
            running = await self.is_active() in RUNNING_STATES
            if running:
                for verb in ("stop", "start"):
                    bad = await self._systemctl(verb)
                    if bad:
                        return bad
            self._qr_t0 = None
            _log("info", "pairing code replaced")
        if running:
            await self._wait_pairing()
        return {"ok": True, "restarted": running}

    def daemon_state(self):
        """Reads the daemon's local state file; returns
        {"clients": int|None, "last_auth_at": float|None} or None when the
        file is absent, unsafe or invalid (then the panel behaves as if
        the daemon did not write it).

        The file must be a regular file owned by the user, not writable by
        others, in a directory owned by the user, and at most MAX_STATE
        bytes; symbolic links are not followed."""
        if not self._state_dir_safe():
            return None
        raw = self._read_state_file()
        if raw is None or len(raw) > MAX_STATE:
            return None
        try:
            data = json.loads(raw.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            return None
        if not isinstance(data, dict):
            return None
        last = data.get("last_auth_at")
        return {
            "clients": _client_count(data.get("clients")),
            "last_auth_at": _parse_rfc3339(last) if isinstance(last, str) else None,
        }

    def _state_dir_safe(self):
        try:
            st = os.lstat(os.path.dirname(self.state_file))
        except OSError:
            return False
        return (stat.S_ISDIR(st.st_mode) and st.st_uid == self.uid
                and not st.st_mode & 0o022)

    def _read_state_file(self):
        """At most MAX_STATE + 1 bytes of the state file, or None when it
        is not a regular file only the user can write."""
        try:
            if not stat.S_ISREG(os.lstat(self.state_file).st_mode):
                return None
            flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK | os.O_CLOEXEC
            fd = os.open(self.state_file, flags)
        except OSError:
            return None
        try:
            # Checked again on the open file: it may have been swapped
            # between lstat and open.
            st = os.fstat(fd)
            if (not stat.S_ISREG(st.st_mode) or st.st_uid != self.uid
                    or st.st_mode & 0o022 or st.st_size > MAX_STATE):
                return None
            return os.read(fd, MAX_STATE + 1)
        except OSError:
            return None
        finally:
            os.close(fd)

    def pairing_state(self):
        """Polled (~1 s) by the frontend while the QR code is shown.

        paired is True once the daemon has served an authenticated request
        after the QR code was shown (last_auth_at > t0); paired_at is then
        that time (seconds since the epoch, formatted locally by the
        frontend). Without a readable state file: paired False, clients
        None (the panel keeps its previous behaviour)."""
        bad = self.refuse_root()
        if bad:
            return bad
        state = self.daemon_state()
        res = {"ok": True, "paired": False, "paired_at": None,
               "clients": state["clients"] if state else None}
        t0 = self._qr_t0
        last = state["last_auth_at"] if state else None
        if t0 is not None and last is not None and last > t0:
            res["paired"] = True
            res["paired_at"] = last
            # Reported once per QR code.
            self._qr_t0 = None
            _log("info", "pairing detected from the daemon state file")
        return res

    async def game(self):
        rc, data = await self._redeck_json(["game", "--json", "--no-web"], T_GAME)
        if rc != 0 or not isinstance(data, dict):
            return None
        # Only the title and AppID: candidates carry command lines.
        return {
            "name": _str(data.get("name")),
            "app_id": _str(data.get("app_id")),
            "online_only": data.get("online_only") is True,
        }

    async def status(self):
        bad = self.refuse_root()
        if bad:
            return bad
        binary_err = self.binary_problem()
        res = {
            "ok": True,
            "installed": binary_err is None,
            "install_error": binary_err,
            "unit": self.unit_installed(),
            "active": await self.is_active(),
            "listen": None,
            "game": None,
            # From the daemon's local state file; None without it.
            "clients": None,
        }
        if binary_err is not None:
            return res
        if res["active"] == "active":
            data = await self._pair()
            if data is not None:
                res["listen"] = _str(data.get("listen"))
            # A file left by a crashed daemon is ignored when stopped.
            state = self.daemon_state()
            if state is not None:
                res["clients"] = state["clients"]
        res["game"] = await self.game()
        return res

    async def doctor(self):
        """Failing and warning checks of "redeck doctor --json --no-web"."""
        bad = self.refuse_root() or self.binary_problem()
        if bad:
            return bad
        rc, data = await self._redeck_json(["doctor", "--json", "--no-web"], T_DOCTOR)
        if rc != 0 or not _has_list(data, "checks"):
            return _err("doctor", "redeck doctor a échoué.", "redeck doctor failed.")
        checks = []
        counts = {"ok": 0, "warn": 0, "fail": 0, "info": 0}
        for c in data["checks"]:
            if not isinstance(c, dict):
                continue
            st = c.get("status")
            if st in counts:
                counts[st] += 1
            if st in ("warn", "fail"):
                checks.append(_doctor_check(c))
        return {"ok": True, "version": _str(data.get("version")),
                "counts": counts, "checks": checks}

    # Installation ----------------------------------------------------------

    def _bundle(self):
        """Checks the files bundled in the plugin against bin/SHA256SUMS.

        Returns {"ok", "version", "sha256", "unit_sha256", "error"}; cached
        once valid (the plugin folder only changes with a plugin update,
        which reloads this backend)."""
        if self._bundle_cache is not None:
            return self._bundle_cache
        digests, error = self._bundle_digests()
        if error is not None:
            return {"ok": False, "version": None, "sha256": None,
                    "unit_sha256": None, "error": error}
        self._bundle_cache = {
            "ok": True,
            "version": self._bundle_version(),
            "sha256": digests["redeck"],
            "unit_sha256": digests[UNIT],
            "error": None,
        }
        return self._bundle_cache

    def _bundle_digests(self):
        """Returns ({name: hex} of BUNDLE_FILES, None) or (None, error)."""
        sums = _read_sums(os.path.join(self.bundle_dir, SUMS_FILE))
        if sums is None:
            return None, _err(
                "bundle_missing",
                "Le plugin ne contient pas Action ReDeck (bin/SHA256SUMS absent) : réinstallez le zip complet.",
                "The plugin does not contain Action ReDeck (bin/SHA256SUMS missing): reinstall the full zip.")
        digests = {}
        for name in BUNDLE_FILES:
            digest = _sha256_or_none(os.path.join(self.bundle_dir, name))
            if digest is None:
                return None, _err(
                    "bundle_missing",
                    "Fichier manquant dans le plugin : bin/%s. Réinstallez le zip complet." % name,
                    "File missing from the plugin: bin/%s. Reinstall the full zip." % name)
            if sums.get(name) != digest:
                _log("error", "bundled file bin/%s does not match SHA256SUMS" % name)
                return None, _err(
                    "bundle_corrupt",
                    "bin/%s ne correspond pas à SHA256SUMS : zip corrompu, réinstallez le plugin." % name,
                    "bin/%s does not match SHA256SUMS: corrupt zip, reinstall the plugin." % name)
            digests[name] = digest
        return digests, None

    def _bundle_version(self):
        try:
            with open(os.path.join(self.bundle_dir, "VERSION"), "r", encoding="utf-8") as f:
                version = f.read(128).strip()
        except (OSError, UnicodeDecodeError):
            return None
        return version if _VERSION_RE.match(version) else None

    async def installed_version(self):
        """Version printed by "~/redeck/redeck version", or None."""
        if self.binary_problem() is not None:
            return None
        rc, out, _ = await self.runner([self.binary, "version"], self.env(), T_VERSION)
        if rc != 0:
            return None
        return _parse_version(out)

    async def install_status(self):
        bad = self.refuse_root()
        if bad:
            return bad
        bundle = self._bundle()
        binary_err = self.binary_problem()
        present = binary_err is None or binary_err["error"] != "not_installed"
        unit = self.unit_installed()
        inst_sha = _sha256_or_none(self.binary) if present else None
        unit_sha = _sha256_or_none(self.unit_path) if unit else None
        installed = binary_err is None and unit
        unit_differs = bundle["ok"] and unit and unit_sha != bundle["unit_sha256"]
        binary_differs = bundle["ok"] and present and inst_sha != bundle["sha256"]
        # Something installed differs from the bundle: install() fixes it.
        outdated = binary_differs or unit_differs or (bundle["ok"] and not installed)
        return {
            "ok": True,
            "installed": installed,
            "binary_present": present,
            "binary_error": binary_err,
            "unit_present": unit,
            "installed_version": await self.installed_version(),
            "installed_sha256": inst_sha,
            "bundled_ok": bundle["ok"],
            "bundled_error": bundle["error"],
            "bundled_version": bundle["version"],
            "bundled_sha256": bundle["sha256"],
            "binary_differs": binary_differs,
            "unit_differs": unit_differs,
            "update_available": (present or unit) and outdated,
            "active": await self.is_active(),
        }

    def _check_home_dir(self, path, create, mode):
        """Makes sure path is a real directory of the user inside HOME
        (created with mode if create and missing). Returns an error or None."""
        home = os.path.realpath(self.home)
        shown = self._tilde(path)
        try:
            st = os.lstat(path)
        except FileNotFoundError:
            if not create:
                return None
            try:
                os.makedirs(path, mode)
            except OSError:
                return _err("mkdir", "Impossible de créer %s." % shown,
                            "Cannot create %s." % shown)
            st = os.lstat(path)
        except OSError:
            return _err("bad_dir", "%s illisible." % shown, "%s is unreadable." % shown)
        real = os.path.realpath(path)
        if real != home and not real.startswith(home + os.sep):
            return _err("outside_home",
                        "%s n'est pas dans votre dossier personnel : refusé." % shown,
                        "%s is not inside your home folder: refused." % shown)
        if stat.S_ISLNK(st.st_mode):
            st = os.stat(path)
        if not stat.S_ISDIR(st.st_mode) or st.st_uid != self.uid:
            return _err("bad_dir", "%s doit être un dossier qui vous appartient." % shown,
                        "%s must be a folder you own." % shown)
        return None

    def _tilde(self, path):
        if path.startswith(self.home + os.sep):
            return "~" + path[len(self.home):]
        return path

    async def install(self):
        """Installs or updates redeck from the plugin bundle (idempotent).

        A running daemon is stopped, then started again after the files
        are replaced; the app stays paired."""
        bad = self.refuse_root()
        if bad:
            return bad
        async with self._lock:
            res = await self._install_locked()
        if not res.get("ok"):
            return res
        st = await self.install_status()
        if st.get("ok"):
            st["restarted"] = res["restarted"]
        return st

    async def _install_locked(self):
        bundle = self._bundle()
        if not bundle["ok"]:
            return bundle["error"]
        bad = self._prepare_dirs()
        if bad:
            return bad
        was_running = await self.is_active() in RUNNING_STATES
        if was_running:
            bad = await self._systemctl("stop")
            if bad:
                return bad
        bad = self._copy_bundle(bundle)
        if bad:
            return bad
        bad = await self._systemctl("daemon-reload", unit=False)
        if bad:
            bad["message"]["fr"] += " Fichiers installés ; redémarrez le Deck si le problème persiste."
            bad["message"]["en"] += " Files installed; reboot the Deck if the problem persists."
            return bad
        _log("info", "redeck installed (%s)" % (bundle["version"] or "unknown version"))
        if was_running:
            bad = await self._systemctl("start")
            if bad:
                return bad
            await self._wait_pairing()
        return {"ok": True, "restarted": was_running}

    def _prepare_dirs(self):
        for path, mode in ((self.home, None), (self.bindir, 0o700), (self.unit_dir, 0o755)):
            bad = self._check_home_dir(path, create=mode is not None, mode=mode or 0)
            if bad:
                return bad
        return None

    def _copy_bundle(self, bundle):
        try:
            os.chmod(self.bindir, 0o700)
            _atomic_copy(os.path.join(self.bundle_dir, "redeck"), self.binary,
                         0o755, bundle["sha256"])
            _atomic_copy(os.path.join(self.bundle_dir, UNIT), self.unit_path,
                         0o644, bundle["unit_sha256"])
        except _CopyError as e:
            _log("error", "install: copy failed (%s)" % e.args[0])
            return _err("copy",
                        "Copie impossible (%s) : rien n'a été remplacé à moitié, réessayez." % e.args[0],
                        "Copy failed (%s): nothing was half-replaced, try again." % e.args[0])
        return None

    async def uninstall(self, remove_data=False):
        """Stops, disables and removes redeck. Data (configuration, TLS
        certificate, watch lists, scratch) is kept unless remove_data."""
        bad = self.refuse_root()
        if bad:
            return bad
        async with self._lock:
            return await self._uninstall_locked(remove_data is True)

    async def _uninstall_locked(self, remove_data):
        state = await self.is_active()
        if state in RUNNING_STATES or state == "deactivating":
            bad = await self._systemctl("stop")
            if bad:
                return bad
        removed, warnings = await self._remove_unit()
        for path in (self.binary, self.binary + ".new"):
            if _remove_file(path):
                removed.append(path)
        if _rmdir_if_empty(self.bindir):
            removed.append(self.bindir)
        kept = []
        if remove_data:
            removed += self._remove_data()
            for d in (self.config_dir, self.data_dir):
                kept += [self._tilde(os.path.join(d, name)) for name in _listdir(d)]
        _log("info", "redeck uninstalled (data %s)" % ("removed" if remove_data else "kept"))
        return {"ok": True, "removed": [self._tilde(p) for p in removed],
                "kept": sorted(kept), "warnings": warnings}

    async def _remove_unit(self):
        """Disables and deletes the user unit; returns the paths removed
        and the systemctl verbs that failed."""
        removed, warnings = [], []
        was_there = os.path.lexists(self.unit_path) or os.path.lexists(self.wants_link)
        if was_there:
            if await self._systemctl("disable"):
                warnings.append("disable")
            # Fallback when systemctl could not disable it: drop the
            # enablement symlink ourselves (never its target).
            if _remove_file(self.wants_link):
                removed.append(self.wants_link)
        for path in (self.unit_path, self.unit_path + ".new"):
            if _remove_file(path):
                removed.append(path)
        if was_there:
            if await self._systemctl("daemon-reload", unit=False):
                warnings.append("daemon-reload")
            # Clears a "failed" state; an error (nothing to reset) is ignored.
            argv = [self.systemctl, "--user", "reset-failed", UNIT]
            await self.runner(argv, self.env(), T_SYSTEMCTL)
        return removed, warnings

    def _remove_data(self):
        """Deletes the files redeck creates, then the folders left empty;
        returns the paths removed."""
        def config(rel):
            return os.path.join(self.config_dir, rel)

        def data(rel):
            return os.path.join(self.data_dir, rel)

        removed = [p for p in map(config, CONFIG_FILES) if _remove_file(p)]
        config_dirs = [config(rel) for rel in CONFIG_DIRS] + [self.config_dir]
        removed += [p for p in config_dirs if _rmdir_if_empty(p)]
        removed += [p for p in map(data, DATA_TREES) if _remove_tree(p)]
        if _rmdir_if_empty(self.data_dir):
            removed.append(self.data_dir)
        return removed

    async def selftest(self):
        """Summary of "redeck selftest --json" (engine test on a child)."""
        bad = self.refuse_root() or self.binary_problem()
        if bad:
            return bad
        rc, out, _ = await self.runner([self.binary, "selftest", "--json"], self.env(), T_SELFTEST)
        if rc is None:
            return _err("timeout", "selftest ne répond pas.", "selftest does not answer.")
        try:
            data = json.loads(out.decode("utf-8"))
        except (UnicodeDecodeError, ValueError):
            data = None
        if rc not in (0, 1) or not _has_list(data, "steps"):
            return _err("selftest", "redeck selftest a échoué (code %d)." % rc,
                        "redeck selftest failed (status %d)." % rc)
        # The details of a step are dropped (addresses, PIDs).
        steps = [{"id": _str(c.get("id")), "status": _str(c.get("status")),
                  "summary": _text(c.get("summary"))}
                 for c in data["steps"] if isinstance(c, dict)]
        failed = [s for s in steps if s["status"] != "ok"]
        return {"ok": True, "passed": data.get("ok") is True and rc == 0,
                "version": _str(data.get("version")), "total": len(steps),
                "passed_steps": len(steps) - len(failed), "failed": failed}


def _parse_rfc3339(s):
    """RFC 3339 date-time -> seconds since the epoch (float), or None.
    Written by hand: datetime.fromisoformat only accepts "Z" and more
    than 6 fraction digits from Python 3.11."""
    m = _RFC3339_RE.fullmatch(s)
    if m is None:
        return None
    year, month, day, hour, minute, sec = (int(m.group(i)) for i in range(1, 7))
    if not (1 <= month <= 12 and hour <= 23 and minute <= 59 and sec <= 60):
        return None
    try:
        if not 1 <= day <= calendar.monthrange(year, month)[1]:
            return None
        t = calendar.timegm((year, month, day, hour, minute, min(sec, 59), 0, 0, 0))
    except (ValueError, OverflowError):
        return None
    if m.group(7):
        t += float("0" + m.group(7))
    if m.group(9):
        if int(m.group(10)) > 23 or int(m.group(11)) > 59:
            return None
        off = int(m.group(10)) * 3600 + int(m.group(11)) * 60
        t -= off if m.group(9) == "+" else -off
    return float(t)


def _client_count(v):
    if isinstance(v, bool) or not isinstance(v, int) or not 0 <= v <= MAX_CLIENTS:
        return None
    return v


def _str(v):
    return v if isinstance(v, str) else None


def _has_list(data, key):
    return isinstance(data, dict) and isinstance(data.get(key), list)


def _doctor_check(c):
    """What the panel shows of a check. Its details are dropped: they may
    hold paths and command lines."""
    return {
        "id": _str(c.get("id")),
        "status": c.get("status"),
        "summary": _text(c.get("summary")),
        "hint": _text(c.get("hint")) if c.get("hint") else None,
    }


def _text(v):
    if not isinstance(v, dict):
        return {"fr": "", "en": ""}
    return {"fr": _str(v.get("fr")) or "", "en": _str(v.get("en")) or ""}


class _CopyError(Exception):
    pass


def _sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def _sha256_or_none(path):
    try:
        return _sha256_file(path)
    except OSError:
        return None


def _read_sums(path):
    """Parses a sha256sum file; returns {name: hex} or None."""
    try:
        with open(path, "r", encoding="utf-8") as f:
            text = f.read(1 << 16)
    except (OSError, UnicodeDecodeError):
        return None
    sums = {}
    for line in text.splitlines():
        m = re.match(r"^([0-9a-f]{64}) [ *]([A-Za-z0-9._-]+)$", line.strip())
        if m:
            sums[m.group(2)] = m.group(1)
    return sums


def _parse_version(out):
    """"redeck <version> (go..., linux/amd64)" -> "<version>"."""
    try:
        words = out.decode("utf-8").split()
    except UnicodeDecodeError:
        return None
    if len(words) >= 2 and words[0] == "redeck" and _VERSION_RE.match(words[1]):
        return words[1]
    return None


def _fsync_dir(path):
    try:
        fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY)
    except OSError:
        return
    try:
        os.fsync(fd)
    except OSError:
        pass
    finally:
        os.close(fd)


def _atomic_copy(src, dst, mode, want_sha):
    """Copies src to dst.new (mode, fsync), checks its SHA-256 then renames
    it over dst: a running process keeps the old inode and a failure never
    leaves a half-written dst. Raises _CopyError(reason)."""
    tmp = dst + ".new"
    _remove_file(tmp)
    try:
        if _copy_new(src, tmp, mode) != want_sha:
            raise _CopyError("checksum")
        os.replace(tmp, dst)
    except _CopyError:
        _remove_file(tmp)
        raise
    except OSError as e:
        _remove_file(tmp)
        raise _CopyError(errno.errorcode.get(e.errno, "error"))
    _fsync_dir(os.path.dirname(dst))


def _copy_new(src, dst, mode):
    """Copies src to dst, which must not exist, and syncs it to the disk;
    returns the SHA-256 of what was copied."""
    h = hashlib.sha256()
    with open(src, "rb") as fin:
        flags = os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC
        fd = os.open(dst, flags, 0o600)
        try:
            for chunk in iter(lambda: fin.read(1 << 20), b""):
                h.update(chunk)
                view = memoryview(chunk)
                while view:
                    view = view[os.write(fd, view):]
            os.fchmod(fd, mode)
            os.fsync(fd)
        finally:
            os.close(fd)
    return h.hexdigest()


def _remove_file(path):
    """Unlinks a file or symlink (never follows it); True if removed."""
    try:
        st = os.lstat(path)
    except OSError:
        return False
    if stat.S_ISDIR(st.st_mode):
        return False
    try:
        os.unlink(path)
        return True
    except OSError:
        return False


def _rmdir_if_empty(path):
    try:
        if stat.S_ISDIR(os.lstat(path).st_mode):
            os.rmdir(path)
            return True
    except OSError:
        pass
    return False


def _remove_tree(path):
    """Removes a directory tree without following symlinks (a symlink is
    unlinked, not its target); True if something was removed."""
    try:
        st = os.lstat(path)
    except OSError:
        return False
    if not stat.S_ISDIR(st.st_mode):
        return _remove_file(path)
    shutil.rmtree(path, ignore_errors=True)
    return not os.path.lexists(path)


def _listdir(path):
    try:
        return sorted(os.listdir(path))
    except OSError:
        return []


class Plugin:
    """Methods callable from the frontend (@decky/api callable)."""

    def _control(self):
        ctl = getattr(self, "_ctl", None)
        if ctl is None:
            # HOME from the password database of the effective user: no
            # user name nor /home/deck is assumed.
            ctl = Control()
            self._ctl = ctl
        return ctl

    async def get_status(self):
        return await self._control().status()

    async def start_daemon(self):
        return await self._control().start()

    async def stop_daemon(self):
        return await self._control().stop()

    async def get_pairing_qr(self):
        return await self._control().pairing_qr()

    async def reset_pairing(self):
        return await self._control().reset_pairing()

    async def get_pairing_state(self):
        return self._control().pairing_state()

    async def run_doctor(self):
        return await self._control().doctor()

    async def get_install_status(self):
        return await self._control().install_status()

    async def install_redeck(self):
        return await self._control().install()

    async def uninstall_redeck(self, remove_data=False):
        return await self._control().uninstall(remove_data is True)

    async def run_selftest(self):
        return await self._control().selftest()

    async def _main(self):
        ctl = self._control()
        if ctl.uid == 0:
            _log("error", "redeck plugin backend runs as root: every action is refused")
        else:
            _log("info", "redeck plugin backend ready")

    async def _unload(self):
        # The daemon is a separate user service: it keeps running.
        _log("info", "redeck plugin backend unloaded")

    async def _uninstall(self):
        # Removing the plugin leaves redeck installed (uninstall it from
        # the panel first to remove it); nothing is deleted behind the
        # user's back.
        _log("info", "redeck plugin uninstalled; ~/redeck and the user unit are kept")
