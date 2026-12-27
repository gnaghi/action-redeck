# Copyright (C) 2026 gnaghi
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Install / update / uninstall tests of the Decky backend, on a real file
# system: a temporary HOME, a fake bundle (shell-script "binary") and a
# fake systemctl (shell script keeping its state next to itself). Real
# processes, no sudo, nothing outside the temporary directory.
#   python3 -m unittest discover -s decky/tests -v

import asyncio
import hashlib
import json
import os
import shutil
import stat
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from test_main import main  # noqa: E402  (stubbed decky module)

FAKE_SYSTEMCTL = r"""#!/bin/sh
# Fake "systemctl --user VERB [UNIT]": state in ./state, calls in ./calls.
d=$(dirname "$0")
verb=$2
echo "$verb" >> "$d/calls"
if [ -f "$d/fail_$verb" ]; then echo "fake failure" >&2; exit 1; fi
unit="$HOME/.config/systemd/user/redeck.service"
case $verb in
is-active)
	s=$(cat "$d/state" 2>/dev/null || echo inactive)
	echo "$s"
	[ "$s" = active ] && exit 0
	exit 3 ;;
stop) echo inactive > "$d/state" ;;
start)
	[ -f "$unit" ] || { echo "Unit redeck.service not found." >&2; exit 5; }
	echo active > "$d/state" ;;
daemon-reload) ;;
disable) rm -f "$HOME/.config/systemd/user/default.target.wants/redeck.service" ;;
reset-failed) exit 1 ;;
*) exit 1 ;;
esac
exit 0
"""


def fake_binary(version):
    return ("""#!/bin/sh
case $1 in
version) echo "redeck %s (go1.25.0, linux/amd64)" ;;
selftest) echo '{"version": "%s", "ok": true, "steps": [{"id": "child", "status": "ok", "summary": {"fr": "a", "en": "b"}}]}' ;;
*) exit 1 ;;
esac
""" % (version, version)).encode()


UNIT_TEXT = b"[Unit]\nDescription=fake redeck\n[Service]\nExecStart=%h/redeck/redeck serve\n"


def sha(b):
    return hashlib.sha256(b).hexdigest()


def make_bundle(path, version="1.0.0", unit=UNIT_TEXT, corrupt=None):
    os.makedirs(path, exist_ok=True)
    files = {
        "redeck": fake_binary(version),
        "redeck.service": unit,
        "VERSION": (version + "\n").encode(),
    }
    with open(os.path.join(path, "SHA256SUMS"), "w") as f:
        for name, data in files.items():
            f.write("%s  %s\n" % (sha(data), name))
    for name, data in files.items():
        if name == corrupt:
            data += b"#tampered\n"
        p = os.path.join(path, name)
        with open(p, "wb") as f:
            f.write(data)
        # Decky may drop the exec bit: the bundle is never executed.
        os.chmod(p, 0o644)
    return files


def run(coro):
    return asyncio.run(coro)


async def no_sleep(_):
    return None


class InstallTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="redeck-decky-test-")
        self.home = os.path.join(self.tmp, "home")
        os.mkdir(self.home, 0o700)
        self.sysdir = os.path.join(self.tmp, "sys")
        os.mkdir(self.sysdir)
        self.systemctl = os.path.join(self.sysdir, "systemctl")
        with open(self.systemctl, "w") as f:
            f.write(FAKE_SYSTEMCTL)
        os.chmod(self.systemctl, 0o755)
        self.bundle = os.path.join(self.tmp, "plugin", "bin")
        self.files = make_bundle(self.bundle)
        self.now = [0.0]

    def tearDown(self):
        shutil.rmtree(self.tmp, ignore_errors=True)

    def ctl(self, uid=None, bundle=None):
        def clock():
            self.now[0] += 1.0
            return self.now[0]
        return main.Control(uid=os.getuid() if uid is None else uid, home=self.home,
                            bundle_dir=bundle or self.bundle, systemctl=self.systemctl,
                            sleep=no_sleep, clock=clock)

    def calls(self):
        try:
            with open(os.path.join(self.sysdir, "calls")) as f:
                return f.read().split()
        except FileNotFoundError:
            return []

    def set_state(self, s):
        with open(os.path.join(self.sysdir, "state"), "w") as f:
            f.write(s + "\n")

    def state(self):
        with open(os.path.join(self.sysdir, "state")) as f:
            return f.read().strip()

    def h(self, *p):
        return os.path.join(self.home, *p)

    def read(self, *p):
        with open(self.h(*p), "rb") as f:
            return f.read()

    def mode(self, *p):
        return stat.S_IMODE(os.lstat(self.h(*p)).st_mode)

    # install / update ------------------------------------------------------

    def test_fresh_install(self):
        c = self.ctl()
        before = run(c.install_status())
        self.assertTrue(before["ok"])
        self.assertFalse(before["installed"])
        self.assertFalse(before["update_available"])
        self.assertTrue(before["bundled_ok"])
        self.assertEqual(before["bundled_version"], "1.0.0")

        res = run(c.install())
        self.assertTrue(res["ok"], res)
        self.assertTrue(res["installed"])
        self.assertFalse(res["restarted"])
        self.assertFalse(res["update_available"])
        self.assertEqual(res["installed_version"], "1.0.0")
        self.assertEqual(res["installed_sha256"], res["bundled_sha256"])
        self.assertEqual(self.read("redeck", "redeck"), self.files["redeck"])
        self.assertEqual(self.read(".config", "systemd", "user", "redeck.service"), UNIT_TEXT)
        self.assertEqual(self.mode("redeck", "redeck"), 0o755)
        self.assertEqual(self.mode("redeck"), 0o700)
        self.assertEqual(self.mode(".config", "systemd", "user", "redeck.service"), 0o644)
        self.assertFalse(os.path.lexists(self.h("redeck", "redeck.new")))
        calls = self.calls()
        self.assertIn("daemon-reload", calls)
        self.assertNotIn("start", calls)
        self.assertNotIn("stop", calls)
        # The installed binary is usable by the rest of the backend.
        self.assertIsNone(c.binary_problem())
        self.assertTrue(c.unit_installed())

    def test_install_is_idempotent(self):
        c = self.ctl()
        self.assertTrue(run(c.install())["ok"])
        res = run(c.install())
        self.assertTrue(res["ok"], res)
        self.assertTrue(res["installed"])
        self.assertEqual(sorted(os.listdir(self.h("redeck"))), ["redeck"])
        unit_dir = self.h(".config", "systemd", "user")
        self.assertEqual(sorted(os.listdir(unit_dir)), ["redeck.service"])

    def test_install_tightens_existing_dir(self):
        os.mkdir(self.h("redeck"), 0o755)
        self.assertTrue(run(self.ctl().install())["ok"])
        self.assertEqual(self.mode("redeck"), 0o700)

    def test_sha_mismatch_refused(self):
        for name in ("redeck", "redeck.service", "VERSION"):
            bundle = os.path.join(self.tmp, "bad-" + name)
            make_bundle(bundle, corrupt=name)
            c = self.ctl(bundle=bundle)
            res = run(c.install())
            self.assertFalse(res["ok"])
            self.assertEqual(res["error"], "bundle_corrupt")
            st = run(c.install_status())
            self.assertFalse(st["bundled_ok"])
            self.assertEqual(st["bundled_error"]["error"], "bundle_corrupt")
        self.assertFalse(os.path.exists(self.h("redeck")))
        self.assertFalse(os.path.exists(self.h(".config")))
        self.assertEqual(self.calls(), ["is-active", "is-active", "is-active"])

    def test_missing_bundle_refused(self):
        c = self.ctl(bundle=os.path.join(self.tmp, "nothing"))
        res = run(c.install())
        self.assertEqual(res["error"], "bundle_missing")
        os.unlink(os.path.join(self.bundle, "redeck"))
        self.assertEqual(run(self.ctl().install())["error"], "bundle_missing")
        self.assertFalse(os.path.exists(self.h("redeck")))

    def test_root_refused(self):
        c = self.ctl(uid=0)
        for coro in (c.install(), c.uninstall(True), c.install_status(), c.selftest()):
            res = run(coro)
            self.assertFalse(res["ok"])
            self.assertEqual(res["error"], "root")
        self.assertEqual(os.listdir(self.home), [])
        self.assertEqual(self.calls(), [])

    def test_update_restarts_only_if_running(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        files2 = make_bundle(os.path.join(self.tmp, "v2"), version="2.0.0")
        c2 = self.ctl(bundle=os.path.join(self.tmp, "v2"))
        st = run(c2.install_status())
        self.assertTrue(st["update_available"])
        self.assertTrue(st["binary_differs"])
        self.assertFalse(st["unit_differs"])
        self.assertEqual((st["installed_version"], st["bundled_version"]), ("1.0.0", "2.0.0"))

        # Stopped: files replaced, never started.
        os.unlink(os.path.join(self.sysdir, "calls"))
        res = run(c2.install())
        self.assertTrue(res["ok"], res)
        self.assertFalse(res["restarted"])
        self.assertEqual(self.read("redeck", "redeck"), files2["redeck"])
        self.assertNotIn("start", self.calls())
        self.assertNotIn("stop", self.calls())
        self.assertFalse(res["update_available"])

        # Running: stopped, replaced, started again.
        make_bundle(os.path.join(self.tmp, "v3"), version="3.0.0")
        c3 = self.ctl(bundle=os.path.join(self.tmp, "v3"))
        self.set_state("active")
        os.unlink(os.path.join(self.sysdir, "calls"))
        res = run(c3.install())
        self.assertTrue(res["ok"], res)
        self.assertTrue(res["restarted"])
        self.assertEqual(res["installed_version"], "3.0.0")
        calls = self.calls()
        self.assertLess(calls.index("stop"), calls.index("daemon-reload"))
        self.assertLess(calls.index("daemon-reload"), calls.index("start"))
        self.assertEqual(self.state(), "active")

    def test_unit_differs(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        with open(self.h(".config", "systemd", "user", "redeck.service"), "ab") as f:
            f.write(b"# edited\n")
        st = run(self.ctl().install_status())
        self.assertTrue(st["unit_differs"])
        self.assertFalse(st["binary_differs"])
        self.assertTrue(st["update_available"])
        self.assertTrue(run(self.ctl().install())["ok"])
        self.assertEqual(self.read(".config", "systemd", "user", "redeck.service"), UNIT_TEXT)

    def test_partial_install_offers_repair(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        os.unlink(self.h(".config", "systemd", "user", "redeck.service"))
        st = run(self.ctl().install_status())
        self.assertFalse(st["installed"])
        self.assertTrue(st["update_available"])

    def test_stop_failure_aborts_update(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        make_bundle(os.path.join(self.tmp, "v2"), version="2.0.0")
        self.set_state("active")
        open(os.path.join(self.sysdir, "fail_stop"), "w").close()
        res = run(self.ctl(bundle=os.path.join(self.tmp, "v2")).install())
        self.assertFalse(res["ok"])
        self.assertEqual(res["error"], "systemctl")
        self.assertEqual(self.read("redeck", "redeck"), self.files["redeck"])

    def test_daemon_reload_failure_reported(self):
        open(os.path.join(self.sysdir, "fail_daemon-reload"), "w").close()
        res = run(self.ctl().install())
        self.assertFalse(res["ok"])
        self.assertEqual(res["error"], "systemctl")
        self.assertIn("installed", res["message"]["en"])

    def test_bindir_outside_home_refused(self):
        outside = os.path.join(self.tmp, "outside")
        os.mkdir(outside)
        os.symlink(outside, self.h("redeck"))
        res = run(self.ctl().install())
        self.assertEqual(res["error"], "outside_home")
        self.assertEqual(os.listdir(outside), [])

    def test_bindir_not_a_dir_refused(self):
        with open(self.h("redeck"), "w") as f:
            f.write("x")
        self.assertEqual(run(self.ctl().install())["error"], "bad_dir")

    def test_atomic_copy_checks_sha(self):
        src = os.path.join(self.bundle, "redeck")
        dst = self.h("target")
        with open(dst, "wb") as f:
            f.write(b"old")
        with self.assertRaises(main._CopyError):
            main._atomic_copy(src, dst, 0o755, "0" * 64)
        self.assertEqual(self.read("target"), b"old")
        self.assertFalse(os.path.lexists(dst + ".new"))
        # A planted symlink at dst.new is removed, never followed.
        victim = os.path.join(self.tmp, "victim")
        with open(victim, "wb") as f:
            f.write(b"keep")
        os.symlink(victim, dst + ".new")
        main._atomic_copy(src, dst, 0o755, sha(self.files["redeck"]))
        with open(victim, "rb") as f:
            self.assertEqual(f.read(), b"keep")
        self.assertEqual(self.read("target"), self.files["redeck"])

    # uninstall -------------------------------------------------------------

    def populate_data(self):
        cfg = self.h(".config", "redeck")
        os.makedirs(os.path.join(cfg, "tls"))
        for rel in ("config.json", "pairing.txt", "token", "tls/cert.pem", "tls/key.pem",
                    "android-release.jks", "key.properties"):
            with open(os.path.join(cfg, rel), "w") as f:
                f.write("x")
        data = self.h(".local", "share", "redeck")
        for sub in ("watchlists", "scratch/run1"):
            os.makedirs(os.path.join(data, sub))
        with open(os.path.join(data, "watchlists", "2379780.json"), "w") as f:
            f.write("{}")
        with open(os.path.join(data, "scratch", "run1", "snap"), "w") as f:
            f.write("x")

    def test_uninstall_keeps_data_by_default(self):
        c = self.ctl()
        self.assertTrue(run(c.install())["ok"])
        self.populate_data()
        wants = self.h(".config", "systemd", "user", "default.target.wants")
        os.makedirs(wants)
        os.symlink("../redeck.service", os.path.join(wants, "redeck.service"))
        self.set_state("active")
        res = run(c.uninstall())
        self.assertTrue(res["ok"], res)
        self.assertEqual(self.state(), "inactive")
        self.assertFalse(os.path.lexists(self.h("redeck")))
        self.assertFalse(os.path.lexists(self.h(".config", "systemd", "user", "redeck.service")))
        self.assertFalse(os.path.lexists(os.path.join(wants, "redeck.service")))
        for rel in ("config.json", "tls/key.pem", "android-release.jks"):
            self.assertTrue(os.path.exists(self.h(".config", "redeck", rel)), rel)
        watchlist = self.h(".local", "share", "redeck", "watchlists", "2379780.json")
        self.assertTrue(os.path.exists(watchlist))
        self.assertEqual(res["kept"], [])
        self.assertIn("~/redeck/redeck", res["removed"])
        calls = self.calls()
        self.assertLess(calls.index("stop"), calls.index("disable"))
        self.assertIn("daemon-reload", calls[calls.index("disable"):])
        st = run(c.install_status())
        self.assertFalse(st["installed"])
        self.assertFalse(st["update_available"])

    def test_uninstall_with_data_removes_only_redeck_files(self):
        c = self.ctl()
        self.assertTrue(run(c.install())["ok"])
        self.populate_data()
        outside = os.path.join(self.tmp, "outside")
        os.mkdir(outside)
        with open(os.path.join(outside, "precious"), "w") as f:
            f.write("x")
        # A symlinked scratch is unlinked, its target left alone.
        shutil.rmtree(self.h(".local", "share", "redeck", "scratch"))
        os.symlink(outside, self.h(".local", "share", "redeck", "scratch"))
        res = run(c.uninstall(True))
        self.assertTrue(res["ok"], res)
        cfg = self.h(".config", "redeck")
        self.assertEqual(sorted(os.listdir(cfg)), ["android-release.jks", "key.properties"])
        self.assertEqual(res["kept"], ["~/.config/redeck/android-release.jks",
                                       "~/.config/redeck/key.properties"])
        self.assertFalse(os.path.lexists(self.h(".local", "share", "redeck")))
        self.assertTrue(os.path.exists(os.path.join(outside, "precious")))
        for rel in ("~/.config/redeck/config.json", "~/.config/redeck/tls/key.pem",
                    "~/.config/redeck/tls", "~/.local/share/redeck/watchlists",
                    "~/.local/share/redeck/scratch", "~/.local/share/redeck"):
            self.assertIn(rel, res["removed"])
        self.assertNotIn("~/.config/redeck", res["removed"])

    def test_uninstall_with_data_removes_empty_config_dir(self):
        c = self.ctl()
        self.assertTrue(run(c.install())["ok"])
        os.makedirs(self.h(".config", "redeck", "tls"))
        res = run(c.uninstall(True))
        self.assertIn("~/.config/redeck", res["removed"])
        self.assertFalse(os.path.exists(self.h(".config", "redeck")))

    def test_uninstall_when_not_installed(self):
        res = run(self.ctl().uninstall())
        self.assertTrue(res["ok"], res)
        self.assertEqual(res["removed"], [])
        self.assertEqual(self.calls(), ["is-active"])
        res = run(self.ctl().uninstall(True))
        self.assertTrue(res["ok"])
        self.assertEqual(os.listdir(self.home), [])

    def test_uninstall_only_true_removes_data(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        self.populate_data()
        # A truthy non-boolean from the frontend is not consent.
        run(self.ctl().uninstall("yes"))
        self.assertTrue(os.path.exists(self.h(".config", "redeck", "config.json")))

    def test_uninstall_keeps_foreign_files_in_bindir(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        with open(self.h("redeck", "notes.txt"), "w") as f:
            f.write("mine")
        res = run(self.ctl().uninstall())
        self.assertTrue(res["ok"])
        self.assertEqual(os.listdir(self.h("redeck")), ["notes.txt"])

    def test_disable_failure_falls_back(self):
        self.assertTrue(run(self.ctl().install())["ok"])
        wants = self.h(".config", "systemd", "user", "default.target.wants")
        os.makedirs(wants)
        os.symlink("../redeck.service", os.path.join(wants, "redeck.service"))
        open(os.path.join(self.sysdir, "fail_disable"), "w").close()
        res = run(self.ctl().uninstall())
        self.assertTrue(res["ok"])
        self.assertEqual(res["warnings"], ["disable"])
        self.assertFalse(os.path.lexists(os.path.join(wants, "redeck.service")))

    # other actions on the installed binary ---------------------------------

    def test_selftest_and_doctor_paths_use_installed_binary(self):
        c = self.ctl()
        self.assertTrue(run(c.install())["ok"])
        res = run(c.selftest())
        self.assertTrue(res["ok"], res)
        self.assertTrue(res["passed"])
        self.assertEqual((res["passed_steps"], res["total"]), (1, 1))
        self.assertEqual(res["failed"], [])


@unittest.skipUnless(os.environ.get("REDECK_DECKY_ZIP"),
                     "set REDECK_DECKY_ZIP=dist/redeck-decky-<v>.zip")
class ZipBundleTest(InstallTest.__base__):
    """End to end with the real zip: extract it like Decky (exec bit
    dropped), install the real binary into a temporary HOME (fake
    systemctl), run "version" and the real selftest, then uninstall."""

    setUp = InstallTest.setUp
    tearDown = InstallTest.tearDown
    ctl = InstallTest.ctl
    calls = InstallTest.calls
    h = InstallTest.h

    def test_zip_install_selftest_uninstall(self):
        import zipfile
        plugin = os.path.join(self.tmp, "plugins")
        with zipfile.ZipFile(os.environ["REDECK_DECKY_ZIP"]) as z:
            for name in z.namelist():
                self.assertFalse(name.startswith("/") or ".." in name.split("/"), name)
            z.extractall(plugin)
        bundle = os.path.join(plugin, "redeck", "bin")
        for name in os.listdir(bundle):
            os.chmod(os.path.join(bundle, name), 0o644)
        with open(os.path.join(bundle, "VERSION")) as f:
            version = f.read().strip()
        c = self.ctl(bundle=bundle)
        res = run(c.install())
        self.assertTrue(res["ok"], res)
        self.assertEqual(res["installed_version"], version)
        self.assertEqual(res["bundled_version"], version)
        self.assertFalse(res["update_available"])
        st = run(c.selftest())
        self.assertTrue(st["ok"], st)
        self.assertTrue(st["passed"], st)
        res = run(c.uninstall())
        self.assertTrue(res["ok"], res)
        self.assertFalse(os.path.exists(self.h("redeck")))


class SelftestParseTest(unittest.TestCase):
    def ctl(self, ans):
        from test_main import FakeRunner, fake_lstat, installed_files, UID, HOME
        r = FakeRunner({"selftest --json": ans})
        return main.Control(uid=UID, home=HOME, runner=r, lstat=fake_lstat(installed_files()))

    def test_failed_step(self):
        rep = {"version": "x", "ok": False, "steps": [
            {"id": "child", "status": "ok", "summary": {"fr": "a", "en": "a"}},
            {"id": "write", "status": "fail", "summary": {"fr": "b", "en": "b"},
             "details": {"addr": "0x7fff"}}]}
        res = run(self.ctl((1, json.dumps(rep).encode(), b"")).selftest())
        self.assertTrue(res["ok"])
        self.assertFalse(res["passed"])
        self.assertEqual(res["failed"], [
            {"id": "write", "status": "fail", "summary": {"fr": "b", "en": "b"}},
        ])
        self.assertNotIn("0x7fff", json.dumps(res))

    def test_errors(self):
        self.assertEqual(run(self.ctl((None, b"", b"")).selftest())["error"], "timeout")
        self.assertEqual(run(self.ctl((2, b"", b"")).selftest())["error"], "selftest")
        self.assertEqual(run(self.ctl((0, b"nope", b"")).selftest())["error"], "selftest")


class HelpersTest(unittest.TestCase):
    def test_parse_version(self):
        self.assertEqual(main._parse_version(b"redeck dev+abc123-dirty (go1.25.0, linux/amd64)\n"),
                         "dev+abc123-dirty")
        self.assertIsNone(main._parse_version(b"something else"))
        self.assertIsNone(main._parse_version(b"redeck $(rm) x"))
        self.assertIsNone(main._parse_version(b"\xff\xfe"))

    def test_read_sums(self):
        d = tempfile.mkdtemp()
        try:
            p = os.path.join(d, "SHA256SUMS")
            with open(p, "w") as f:
                f.write("%s  redeck\n%s *VERSION\ngarbage\n%s  ../evil\n"
                        % ("a" * 64, "b" * 64, "c" * 64))
            self.assertEqual(main._read_sums(p), {"redeck": "a" * 64, "VERSION": "b" * 64})
            self.assertIsNone(main._read_sums(os.path.join(d, "missing")))
        finally:
            shutil.rmtree(d)


if __name__ == "__main__":
    unittest.main()
