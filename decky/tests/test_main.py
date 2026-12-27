# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Unit tests of the Decky backend (standard library only):
#   python3 -m unittest discover -s decky/tests -v

import asyncio
import inspect
import importlib.util
import io
import json
import logging
import os
import stat
import sys
import tempfile
import types
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))

# Synthetic secret: must never reach a log nor the status.
TOKEN = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
SVG = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><!-- ' + TOKEN + ' --></svg>'

LOG = io.StringIO()


def load_main():
    """Imports decky/main.py with a stub "decky" module whose logger writes
    to LOG."""
    stub = types.ModuleType("decky")
    logger = logging.getLogger("decky-test")
    logger.handlers[:] = [logging.StreamHandler(LOG)]
    logger.setLevel(logging.DEBUG)
    logger.propagate = False
    stub.logger = logger
    sys.modules["decky"] = stub
    spec = importlib.util.spec_from_file_location(
        "redeck_decky_main", os.path.join(HERE, "..", "main.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


main = load_main()


class FakeStat:
    def __init__(self, mode, uid):
        self.st_mode = mode
        self.st_uid = uid


class FakeRunner:
    """Records calls; answers from a table keyed by the command (argv
    without the binary path, or "systemctl <verb>")."""

    def __init__(self, answers):
        self.answers = answers
        self.calls = []

    async def __call__(self, argv, env, timeout):
        self.calls.append((list(argv), dict(env), timeout))
        if argv[0] == main.SYSTEMCTL:
            key = "systemctl " + argv[2]
        else:
            key = " ".join(argv[1:])
        ans = self.answers.get(key, (1, b"", b""))
        if isinstance(ans, Exception):
            raise ans
        return ans


class SequenceRunner(FakeRunner):
    """FakeRunner whose answers for some keys are consumed in order (the
    last one repeats)."""

    def __init__(self, answers, sequences):
        super().__init__(answers)
        self.sequences = {k: list(v) for k, v in sequences.items()}

    async def __call__(self, argv, env, timeout):
        key = " ".join(argv[1:])
        seq = self.sequences.get(key)
        if argv[0] != main.SYSTEMCTL and seq:
            self.calls.append((list(argv), dict(env), timeout))
            return seq.pop(0) if len(seq) > 1 else seq[0]
        return await super().__call__(argv, env, timeout)


UID = 1234
HOME = "/home/someone"


def fake_lstat(files):
    def lstat(path):
        if path in files:
            return files[path]
        raise FileNotFoundError(path)
    return lstat


def installed_files(bin_mode=stat.S_IFREG | 0o755, bin_uid=UID, unit=True):
    f = {HOME + "/redeck/redeck": FakeStat(bin_mode, bin_uid)}
    if unit:
        f[HOME + "/.config/systemd/user/redeck.service"] = FakeStat(stat.S_IFREG | 0o644, UID)
    return f


def pair_json():
    return json.dumps({"host": "192.0.2.17", "port": 7342, "secure": True,
                       "fingerprint": "ab" * 32, "listen": "https://192.0.2.17:7342",
                       "svg": SVG}).encode()


def game_json():
    return json.dumps({"app_id": "2379780", "name": "Balatro", "name_source": "appmanifest",
                       "source": "reaper",
                       "processes": [{"pid": 42, "cmdline": "secret --args"}]}).encode()


def run(coro):
    return asyncio.run(coro)


class ControlTest(unittest.TestCase):
    def setUp(self):
        LOG.seek(0)
        LOG.truncate()

    def tearDown(self):
        self.assertNotIn(TOKEN, LOG.getvalue(), "token leaked in the plugin log")

    def ctl(self, answers, files=None, uid=UID):
        r = FakeRunner(answers)
        c = main.Control(uid=uid, home=HOME, runner=r,
                         lstat=fake_lstat(installed_files() if files is None else files),
                         runtime_dir="/nonexistent-redeck-test/run")
        return c, r

    def test_env_is_explicit_user_session(self):
        c = main.Control(uid=UID, home=HOME, runner=FakeRunner({}))
        env = c.env()
        self.assertEqual(env["XDG_RUNTIME_DIR"], "/run/user/%d" % UID)
        self.assertEqual(env["DBUS_SESSION_BUS_ADDRESS"], "unix:path=/run/user/%d/bus" % UID)
        self.assertEqual(env["HOME"], HOME)
        self.assertEqual(env["PATH"], "/usr/bin:/bin")
        self.assertNotIn("LD_LIBRARY_PATH", env)

    def test_status_running(self):
        c, r = self.ctl({
            "systemctl is-active": (0, b"active\n", b""),
            "pair --json": (0, pair_json(), b""),
            "game --json --no-web": (0, game_json(), b""),
        })
        st = run(c.status())
        self.assertTrue(st["ok"])
        self.assertTrue(st["installed"])
        self.assertTrue(st["unit"])
        self.assertEqual(st["active"], "active")
        self.assertEqual(st["listen"], "https://192.0.2.17:7342")
        self.assertEqual(st["game"], {"name": "Balatro", "app_id": "2379780",
                                      "online_only": False})
        self.assertIsNone(st["clients"])
        dump = json.dumps(st)
        self.assertNotIn(TOKEN, dump)
        self.assertNotIn("<svg", dump)
        self.assertNotIn("cmdline", dump)
        # systemctl --user is used, never sudo nor a shell.
        argv = r.calls[0][0]
        self.assertEqual(argv, ["/usr/bin/systemctl", "--user", "is-active", "redeck.service"])
        for call in r.calls:
            self.assertNotIn("sudo", call[0])
            self.assertNotIn("--system", call[0])

    def test_status_stopped_no_game(self):
        c, r = self.ctl({
            "systemctl is-active": (3, b"inactive\n", b""),
            "game --json --no-web": (3, b"", b"No running game detected."),
        })
        st = run(c.status())
        self.assertEqual(st["active"], "inactive")
        self.assertIsNone(st["listen"])
        self.assertIsNone(st["game"])
        self.assertFalse(any(call[0][1:] == ["pair", "--json"] for call in r.calls))

    def test_status_not_installed(self):
        c, r = self.ctl({"systemctl is-active": (3, b"inactive\n", b"")}, files={})
        st = run(c.status())
        self.assertFalse(st["installed"])
        self.assertEqual(st["install_error"]["error"], "not_installed")
        self.assertFalse(st["unit"])
        self.assertEqual(len(r.calls), 1)  # only systemctl, never the missing binary

    def test_status_unknown_state_and_timeout(self):
        c, _ = self.ctl({"systemctl is-active": (None, b"", b"")}, files={})
        self.assertEqual(run(c.status())["active"], "unknown")
        c, _ = self.ctl({"systemctl is-active": (0, b"weird\n", b"")}, files={})
        self.assertEqual(run(c.status())["active"], "unknown")

    def test_start(self):
        c, r = self.ctl({
            "systemctl start": (0, b"", b""),
            "systemctl is-active": (0, b"active\n", b""),
            "pair --json": (0, pair_json(), b""),
            "game --json --no-web": (3, b"", b""),
        })
        st = run(c.start())
        self.assertTrue(st["ok"])
        self.assertEqual(st["active"], "active")
        self.assertEqual(r.calls[0][0], ["/usr/bin/systemctl", "--user", "start", "redeck.service"])

    def test_start_waits_for_pairing_file(self):
        # serve writes the pairing file a little after systemctl start
        # returns: start polls "pair" until it succeeds.
        now = [100.0]
        sleeps = []

        async def sleep(d):
            sleeps.append(d)
            now[0] += d

        answers = {
            "systemctl start": (0, b"", b""),
            "systemctl is-active": (0, b"active\n", b""),
            "game --json --no-web": (3, b"", b""),
        }
        r = SequenceRunner(answers, {"pair --json": [(1, b"", b"")] * 4 + [(0, pair_json(), b"")]})
        c = main.Control(uid=UID, home=HOME, runner=r, lstat=fake_lstat(installed_files()),
                         sleep=sleep, clock=lambda: now[0])
        st = run(c.start())
        self.assertTrue(st["ok"])
        self.assertEqual(st["listen"], "https://192.0.2.17:7342")
        self.assertEqual(sleeps, [main.PAIR_POLL] * 4)

    def test_start_pairing_wait_is_bounded(self):
        now = [0.0]
        sleeps = []

        async def sleep(d):
            sleeps.append(d)
            now[0] += d

        c = main.Control(uid=UID, home=HOME, lstat=fake_lstat(installed_files()),
                         runner=FakeRunner({
                             "systemctl start": (0, b"", b""),
                             "systemctl is-active": (0, b"active\n", b""),
                             "game --json --no-web": (3, b"", b""),
                         }), sleep=sleep, clock=lambda: now[0])
        st = run(c.start())
        self.assertTrue(st["ok"])
        self.assertIsNone(st["listen"])
        self.assertLessEqual(sum(sleeps), main.PAIR_WAIT + main.PAIR_POLL)
        self.assertGreaterEqual(sum(sleeps), main.PAIR_WAIT - main.PAIR_POLL)
        self.assertTrue(all(d == main.PAIR_POLL for d in sleeps))
        self.assertTrue(inspect.iscoroutinefunction(main.Control._wait_pairing))

    def test_start_failure_is_reported(self):
        c, _ = self.ctl({"systemctl start": (1, b"", b"Failed to connect to bus")})
        st = run(c.start())
        self.assertFalse(st["ok"])
        self.assertEqual(st["error"], "systemctl")
        self.assertIn("Failed to connect to bus", LOG.getvalue())

    def test_start_timeout(self):
        c, _ = self.ctl({"systemctl start": (None, b"", b"")})
        self.assertEqual(run(c.start())["error"], "timeout")

    def test_start_refuses_without_unit_or_binary(self):
        c, r = self.ctl({}, files=installed_files(unit=False))
        self.assertEqual(run(c.start())["error"], "no_unit")
        c, r = self.ctl({}, files={})
        self.assertEqual(run(c.start())["error"], "not_installed")
        self.assertEqual(r.calls, [])

    def test_bad_binary_refused(self):
        for files in (installed_files(bin_mode=stat.S_IFREG | 0o777),
                      installed_files(bin_mode=stat.S_IFREG | 0o644),
                      installed_files(bin_mode=stat.S_IFLNK | 0o777),
                      installed_files(bin_uid=UID + 1)):
            c, r = self.ctl({"systemctl start": (0, b"", b"")}, files=files)
            self.assertEqual(run(c.start())["error"], "bad_binary")
            self.assertEqual(r.calls, [])
            self.assertEqual(run(c.pairing_qr())["error"], "bad_binary")

    def test_stop(self):
        c, r = self.ctl({
            "systemctl stop": (0, b"", b""),
            "systemctl is-active": (3, b"inactive\n", b""),
            "game --json --no-web": (3, b"", b""),
        })
        st = run(c.stop())
        self.assertEqual(st["active"], "inactive")
        self.assertEqual(r.calls[0][0], ["/usr/bin/systemctl", "--user", "stop", "redeck.service"])

    def test_root_refused(self):
        c, r = self.ctl({}, uid=0)
        for coro in (c.status(), c.start(), c.stop(), c.pairing_qr(),
                     c.reset_pairing(), c.doctor()):
            res = run(coro)
            self.assertFalse(res["ok"])
            self.assertEqual(res["error"], "root")
        self.assertEqual(r.calls, [])

    def test_pairing_qr_returns_svg_not_url(self):
        c, r = self.ctl({"pair --json": (0, pair_json(), b"")})
        res = run(c.pairing_qr())
        self.assertTrue(res["ok"])
        self.assertEqual(res["svg"], SVG)
        self.assertEqual(res["listen"], "https://192.0.2.17:7342")
        self.assertEqual(set(res), {"ok", "svg", "listen"})
        self.assertNotIn("redeck://", json.dumps(res))
        self.assertEqual(r.calls[0][0], [HOME + "/redeck/redeck", "pair", "--json"])

    def test_pairing_qr_absent(self):
        for ans in ((3, b"", b"pair: no pairing file"), (0, b"not json", b""),
                    (0, b'{"svg": "<script>"}', b""), (None, b"", b"")):
            c, _ = self.ctl({"pair --json": ans})
            res = run(c.pairing_qr())
            self.assertFalse(res["ok"])
            self.assertEqual(res["error"], "no_pairing")

    def test_reset_pairing(self):
        for state, verbs in ((b"active\n", ["is-active", "stop", "start"]),
                             (b"inactive\n", ["is-active"])):
            c, r = self.ctl({"pair --reset": (0, b"", b""), "pair --json": (0, pair_json(), b""),
                             "systemctl is-active": (0, state, b""),
                             "systemctl stop": (0, b"", b""), "systemctl start": (0, b"", b"")})
            res = run(c.reset_pairing())
            self.assertEqual(res, {"ok": True, "restarted": len(verbs) > 1})
            self.assertEqual(r.calls[0][0], [HOME + "/redeck/redeck", "pair", "--reset"])
            self.assertEqual([a[2] for a, _, _ in r.calls if a[0] == main.SYSTEMCTL], verbs)

    def test_reset_pairing_failure_changes_nothing(self):
        c, r = self.ctl({"pair --reset": (2, b"", b"unknown flag")})
        self.assertEqual(run(c.reset_pairing())["error"], "reset")
        self.assertEqual(len(r.calls), 1)

    def test_doctor_filters_and_drops_details(self):
        report = {"version": "0.3.0", "checks": [
            {"id": "proc", "status": "ok", "summary": {"fr": "ok", "en": "ok"}},
            {"id": "ptrace_scope", "status": "warn", "summary": {"fr": "a", "en": "b"},
             "hint": {"fr": "faire", "en": "do"}, "details": {"path": HOME + "/secret"}},
            {"id": "scratch_dir", "status": "fail", "summary": {"fr": "c", "en": "d"}},
            {"id": "os", "status": "info", "summary": {"fr": "e", "en": "f"}},
            "garbage",
        ]}
        c, r = self.ctl({"doctor --json --no-web": (0, json.dumps(report).encode(), b"")})
        res = run(c.doctor())
        self.assertTrue(res["ok"])
        self.assertEqual(res["counts"], {"ok": 1, "warn": 1, "fail": 1, "info": 1})
        self.assertEqual([x["id"] for x in res["checks"]], ["ptrace_scope", "scratch_dir"])
        self.assertEqual(res["checks"][0]["hint"], {"fr": "faire", "en": "do"})
        self.assertIsNone(res["checks"][1]["hint"])
        self.assertNotIn("secret", json.dumps(res))
        self.assertEqual(r.calls[0][2], main.T_DOCTOR)

    def test_doctor_failure(self):
        c, _ = self.ctl({"doctor --json --no-web": (1, b"", b"boom")})
        self.assertEqual(run(c.doctor())["error"], "doctor")

    def test_nothing_logged_from_pair_output(self):
        c, _ = self.ctl({
            "systemctl is-active": (0, b"active\n", b""),
            "pair --json": (0, pair_json(), b""),
            "game --json --no-web": (0, game_json(), b""),
        })
        run(c.status())
        run(c.pairing_qr())
        self.assertNotIn("svg", LOG.getvalue())


RUNNING = {
    "systemctl is-active": (0, b"active\n", b""),
    "pair --json": (0, pair_json(), b""),
    "game --json --no-web": (0, game_json(), b""),
}

# 2026-12-23T18:37:15Z in seconds since the epoch.
T_AUTH = 1798051035.0


class PairingStateTest(unittest.TestCase):
    """The daemon's local state file closes the QR code."""

    def setUp(self):
        LOG.seek(0)
        LOG.truncate()
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.runtime = self.tmp.name
        self.dir = os.path.join(self.runtime, "redeck")
        os.mkdir(self.dir, 0o700)
        self.path = os.path.join(self.dir, "status.json")
        self.now = T_AUTH - 30

    def tearDown(self):
        self.assertNotIn(TOKEN, LOG.getvalue(), "token leaked in the plugin log")

    def ctl(self, uid=None):
        if uid is None:
            uid = os.getuid()
        return main.Control(uid=uid, home=HOME, runner=FakeRunner(RUNNING),
                            lstat=fake_lstat(installed_files(bin_uid=uid)),
                            wallclock=lambda: self.now, runtime_dir=self.runtime)

    def write(self, content, mode=0o600):
        if isinstance(content, (dict, list)):
            content = json.dumps(content)
        if isinstance(content, str):
            content = content.encode()
        with open(self.path, "wb") as f:
            f.write(content)
        os.chmod(self.path, mode)

    def state(self, clients=1, last="2026-12-23T18:37:15Z"):
        return {"clients": clients, "last_auth_at": last, "started_at": "2026-12-23T18:30:00Z"}

    def show_qr(self, c):
        res = run(c.pairing_qr())
        self.assertTrue(res["ok"])

    def test_parse_rfc3339(self):
        p = main._parse_rfc3339
        self.assertEqual(p("2026-12-23T18:37:15Z"), T_AUTH)
        self.assertEqual(p("2026-12-23T19:37:15+01:00"), T_AUTH)
        self.assertEqual(p("2026-12-23T17:37:15-01:00"), T_AUTH)
        self.assertAlmostEqual(p("2026-12-23T18:37:15.123456789Z"), T_AUTH + 0.123456789, places=5)
        for bad in ("", "2026-12-23", "2026-12-23 18:37:15Z", "2026-12-23T18:37:15",
                    "2026-02-30T00:00:00Z",
                    "2026-13-01T00:00:00Z", "2026-12-23T24:00:00Z", "2026-12-23T18:37:15Z\n",
                    "2026-12-23T18:37:15+24:00", "0000-01-01T00:00:00Z",
                    "\u0662026-12-23T18:37:15Z"):
            self.assertIsNone(p(bad), bad)

    def test_paired_after_qr(self):
        c = self.ctl()
        self.write(self.state(last="2026-12-23T18:36:00Z"))
        self.show_qr(c)  # t0 = T_AUTH - 30 = 18:36:45
        res = c.pairing_state()
        self.assertEqual(res, {"ok": True, "paired": False, "paired_at": None, "clients": 1})
        self.write(self.state(clients=2))
        res = c.pairing_state()
        self.assertEqual(res, {"ok": True, "paired": True, "paired_at": T_AUTH, "clients": 2})
        # Reported once per QR code.
        self.assertFalse(c.pairing_state()["paired"])
        dump = json.dumps(res)
        self.assertNotIn(TOKEN, dump)

    def test_auth_before_qr_is_not_pairing(self):
        c = self.ctl()
        self.now = T_AUTH + 1
        self.write(self.state())
        self.show_qr(c)
        self.assertFalse(c.pairing_state()["paired"])
        # Same second as t0 (truncated by the daemon): not after t0.
        self.now = T_AUTH
        self.show_qr(c)
        self.assertFalse(c.pairing_state()["paired"])

    def test_no_qr_shown_never_paired(self):
        c = self.ctl()
        self.write(self.state())
        self.assertFalse(c.pairing_state()["paired"])

    def test_null_last_auth(self):
        c = self.ctl()
        self.write(self.state(clients=0, last=None))
        self.show_qr(c)
        self.assertEqual(c.pairing_state(),
                         {"ok": True, "paired": False, "paired_at": None, "clients": 0})

    def test_missing_file(self):
        c = self.ctl()
        self.show_qr(c)
        self.assertIsNone(c.daemon_state())
        self.assertEqual(c.pairing_state(),
                         {"ok": True, "paired": False, "paired_at": None, "clients": None})
        os.rmdir(self.dir)
        self.assertIsNone(c.daemon_state())

    def test_invalid_contents(self):
        c = self.ctl()
        self.show_qr(c)
        for content in (b"", b"{", b"\xff\xfe", b"[1, 2]", b"null", b'"x"'):
            self.write(content)
            self.assertIsNone(c.daemon_state(), content)
            self.assertFalse(c.pairing_state()["paired"])
        for clients in (-1, True, 1.5, "3", 1 << 20, None):
            self.write(self.state(clients=clients))
            st = c.daemon_state()
            self.assertIsNone(st["clients"], clients)
        for last in (12345, "yesterday", "2026-12-23T18:37:15", ["x"]):
            self.write(self.state(last=last))
            self.assertIsNone(c.daemon_state()["last_auth_at"], last)
            self.assertFalse(c.pairing_state()["paired"])

    def test_symlink_refused(self):
        c = self.ctl()
        real = os.path.join(self.runtime, "elsewhere.json")
        with open(real, "w") as f:
            json.dump(self.state(), f)
        os.chmod(real, 0o600)
        os.symlink(real, self.path)
        self.show_qr(c)
        self.assertIsNone(c.daemon_state())
        self.assertFalse(c.pairing_state()["paired"])

    def test_symlinked_dir_refused(self):
        c = self.ctl()
        os.rename(self.dir, self.dir + ".real")
        os.symlink(self.dir + ".real", self.dir)
        self.write(self.state())
        self.assertIsNone(c.daemon_state())

    def test_not_regular_refused(self):
        c = self.ctl()
        os.mkfifo(self.path, 0o600)
        self.assertIsNone(c.daemon_state())  # and does not block
        os.unlink(self.path)
        os.mkdir(self.path, 0o700)
        self.assertIsNone(c.daemon_state())

    def test_wrong_owner_refused(self):
        # The files belong to the test user; a Control for another uid
        # must refuse them.
        c = self.ctl(uid=os.getuid() + 1)
        self.write(self.state())
        self.assertIsNone(c.daemon_state())

    def test_writable_by_others_refused(self):
        c = self.ctl()
        self.write(self.state(), mode=0o622)
        self.assertIsNone(c.daemon_state())
        self.write(self.state(), mode=0o600)
        os.chmod(self.dir, 0o777)
        self.assertIsNone(c.daemon_state())
        os.chmod(self.dir, 0o700)
        self.assertIsNotNone(c.daemon_state())

    def test_huge_file_refused(self):
        c = self.ctl()
        st = self.state()
        st["pad"] = "x" * main.MAX_STATE
        self.write(st)
        self.assertIsNone(c.daemon_state())
        with open(self.path, "wb") as f:
            f.truncate(1 << 30)  # sparse: refused without being read
        self.assertIsNone(c.daemon_state())

    def test_status_clients_from_file(self):
        c = self.ctl()
        self.write(self.state(clients=3))
        st = run(c.status())
        self.assertEqual(st["clients"], 3)
        self.assertEqual(st["active"], "active")

    def test_status_clients_ignored_when_stopped(self):
        c = self.ctl()
        c.runner.answers = dict(RUNNING, **{"systemctl is-active": (3, b"inactive\n", b"")})
        self.write(self.state(clients=3))
        self.assertIsNone(run(c.status())["clients"])

    def test_root_refused(self):
        c = self.ctl(uid=0)
        self.assertFalse(c.pairing_state()["ok"])

    def test_plugin_method(self):
        p = main.Plugin()
        p._ctl = self.ctl()
        self.write(self.state())
        res = run(p.get_pairing_state())
        self.assertTrue(res["ok"])
        self.assertEqual(res["clients"], 1)


class RunCommandTest(unittest.TestCase):
    """run_command with real, harmless processes (no shell)."""

    def test_output_and_env(self):
        env = {"PATH": "/usr/bin:/bin", "X_TEST": "1"}
        rc, out, _ = run(main.run_command(["/usr/bin/env"], env, 5))
        self.assertEqual(rc, 0)
        self.assertIn(b"X_TEST=1", out)
        self.assertNotIn(b"LD_LIBRARY_PATH", out)

    def test_timeout_kills(self):
        rc, out, err = run(main.run_command(["/bin/sleep", "5"], {"PATH": "/usr/bin:/bin"}, 0.2))
        self.assertIsNone(rc)


class PluginTest(unittest.TestCase):
    def test_methods_exist(self):
        for name in ("get_status", "start_daemon", "stop_daemon", "get_pairing_qr",
                     "get_pairing_state",
                     "run_doctor", "get_install_status", "install_redeck", "uninstall_redeck",
                     "run_selftest", "_main", "_unload", "_uninstall"):
            self.assertTrue(inspect.iscoroutinefunction(getattr(main.Plugin, name)), name)

    def test_plugin_json_has_no_root_flag(self):
        with open(os.path.join(HERE, "..", "plugin.json"), encoding="utf-8") as f:
            pj = json.load(f)
        self.assertEqual(pj["flags"], [])
        self.assertEqual(pj["api_version"], 1)

    def test_frontend_calls_match_backend(self):
        with open(os.path.join(HERE, "..", "src", "backend.ts"), encoding="utf-8") as f:
            src = f.read()
        import re
        names = set(re.findall(r'callable<[^>]*>\("([a-z_]+)"\)', src))
        self.assertEqual(names, {"get_status", "start_daemon", "stop_daemon", "get_pairing_qr",
                                 "reset_pairing",
                                 "get_pairing_state", "run_doctor",
                                 "get_install_status", "install_redeck",
                                 "uninstall_redeck", "run_selftest"})
        for n in names:
            self.assertTrue(hasattr(main.Plugin, n), n)


if __name__ == "__main__":
    unittest.main()
