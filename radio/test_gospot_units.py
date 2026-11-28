"""radio-units, gospot-radio-foreground and gospot-radio-alive (issue #30): a
radio daemon that dies right after its start is a failed unit, so systemd
restarts it (Restart=on-failure) and the dashboard and doctor see it.

MMDVMHost runs in the foreground (Type=exec, on a copy of its INI with
Daemon=0); the gateways keep Type=forking (they drop root to RADIO_USER in
daemon mode) with a post-start check. The tests drive fake daemons; where a
systemd user manager is available they also run them as transient units."""
import importlib.machinery
import importlib.util
import os
from pathlib import Path
import shutil
import stat
import subprocess
import tempfile
import time
import unittest
import uuid

HERE = Path(__file__).resolve().parent
SETTINGS = HERE.parent / "dashboard" / "gospot.conf"
FOREGROUND = HERE / "sbin" / "gospot-radio-foreground"
ALIVE = HERE / "sbin" / "gospot-radio-alive"
loader = importlib.machinery.SourceFileLoader("foreground", str(FOREGROUND))
fg = importlib.util.module_from_spec(importlib.util.spec_from_loader(loader.name, loader))
loader.exec_module(fg)


def settings(text=None):
    values = {}
    for line in (text if text is not None else SETTINGS.read_text()).splitlines():
        key, sep, value = line.partition("=")
        if sep and not line.startswith("#"):
            values[key] = value
    return values


def unit(text):
    """{section: {key: [values]}}: systemd keys may repeat."""
    out, section = {}, None
    for line in text.splitlines():
        if line.startswith("["):
            section = out.setdefault(line.strip("[]"), {})
        elif "=" in line:
            k, _, v = line.partition("=")
            section.setdefault(k, []).append(v)
    return out


S = settings()
FORKING = ("dmrgateway", "ysfgateway", "p25gateway", "nxdngateway", "nxdn2dmr", "m17gateway", "dgidgateway",
           "aprsgateway", "ysf2dmr", "ysf2nxdn", "ysf2p25", "dmr2ysf", "dmr2nxdn")
SIMPLE = ("ysfparrot", "p25parrot", "nxdnparrot", "dapnetgateway", "mobilegps", "ircddbgateway", "timeserver",
          "timercontrol", "dstarrepeater")


class Units(unittest.TestCase):
    def generate(self, conf=None):
        d = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, d)
        path = SETTINGS
        if conf is not None:
            path = d / "gospot.conf"
            path.write_text(conf)
        root = d / "root"
        root.mkdir()
        r = subprocess.run([str(HERE / "radio-units"), str(path), str(root)], capture_output=True, text=True)
        return r, root

    def read(self, root, name):
        return unit((root / S["SYSTEMD_UNIT_DIR"].lstrip("/") / name).read_text())

    def test_mmdvmhost_runs_in_the_foreground(self):
        r, root = self.generate()
        self.assertEqual(r.returncode, 0, r.stderr)
        svc = self.read(root, "mmdvmhost.service")["Service"]
        self.assertEqual(svc["Type"], ["exec"])
        self.assertEqual(svc["ExecStart"], [f"{S['RADIO_SHARE_DIR']}/gospot-radio-foreground "
                                            f"{S['GOSPOT_BIN_DIR']}/MMDVMHost {S['CONF_MMDVMHOST']}"])
        self.assertEqual(svc["RuntimeDirectory"], [f"{S['RADIO_RUNTIME_DIR']}/mmdvmhost"])
        self.assertEqual(svc["RuntimeDirectoryMode"], ["0700"])
        self.assertEqual(svc["ExecCondition"], [f"+{S['RADIO_SHARE_DIR']}/gospot-radio-condition mmdvmhost"])
        self.assertEqual(svc["Restart"], ["on-failure"])
        self.assertNotIn("ExecStartPost", svc)
        # Root, as in daemon mode (the display build never drops it).
        self.assertNotIn("User", svc)
        self.assertEqual(svc["Nice"], ["-10"])

    def test_forking_units_check_their_daemon_after_the_start(self):
        r, root = self.generate()
        self.assertEqual(r.returncode, 0, r.stderr)
        for name in FORKING:
            svc = self.read(root, name + ".service")["Service"]
            self.assertEqual(svc["Type"], ["forking"], name)
            self.assertEqual(svc["ExecStartPost"], [f"{S['RADIO_SHARE_DIR']}/gospot-radio-alive {S['RADIO_START_CHECK_SECONDS']}"], name)
            self.assertEqual(svc["Restart"], ["on-failure"], name)
            self.assertNotIn("RuntimeDirectory", svc, name)
        for name in SIMPLE + ("gospot-watchdog", "gospot-remote"):
            svc = self.read(root, name + ".service")["Service"]
            self.assertEqual(svc["Type"], ["simple"], name)
            self.assertNotIn("ExecStartPost", svc, name)

    def test_units_list_handlers_and_radio_units(self):
        r, root = self.generate()
        self.assertEqual(r.returncode, 0, r.stderr)
        radio = r.stdout.strip().split(",")
        self.assertEqual(radio[0], "mmdvmhost.service")
        self.assertEqual(set(radio), {n + ".service" for n in ("mmdvmhost",) + FORKING + SIMPLE})
        lines = (root / S["RADIO_SHARE_DIR"].lstrip("/") / "units").read_text().splitlines()
        self.assertIn("mmdvmhost.service MMDVMHost", lines)
        self.assertIn(f"{S['UNIT_GOSPOT_WATCHDOG']} gospot-watchdog", lines)
        self.assertEqual(len(lines), len(radio) + 2)
        handler = root / S["GOSPOT_SBIN_DIR"].lstrip("/") / "mmdvmhost.service"
        self.assertIn('exec /bin/systemctl "$1" mmdvmhost.service', handler.read_text())
        self.assertTrue(handler.stat().st_mode & stat.S_IXUSR)
        wants = self.read(root, "mmdvmhost.service")["Unit"]["Wants"][0].split()
        self.assertIn("dmrgateway.service", wants)

    def test_every_unit_reads_the_radio_configurations_through_the_group(self):
        # SEC-01: CONF_* and the markers are root:RADIO_CONFIG_GROUP, not world-readable.
        r, root = self.generate()
        self.assertEqual(r.returncode, 0, r.stderr)
        for name in ("mmdvmhost",) + FORKING + SIMPLE + ("gospot-watchdog", "gospot-remote"):
            svc = self.read(root, name + ".service")["Service"]
            self.assertEqual(svc["SupplementaryGroups"], [S["RADIO_CONFIG_GROUP"]], name)

    def test_refuses_bad_settings(self):
        base = SETTINGS.read_text()
        for key, value, why in (("RADIO_START_CHECK_SECONDS", "0", "1-99 seconds"),
                                ("RADIO_START_CHECK_SECONDS", "2s", "1-99 seconds"),
                                ("RADIO_RUNTIME_DIR", "/run/gospot", "plain name"),
                                ("RADIO_RUNTIME_DIR", "", "has no RADIO_RUNTIME_DIR")):
            conf = "\n".join(f"{key}={value}" if l.startswith(key + "=") else l for l in base.splitlines()) + "\n"
            r, _ = self.generate(conf)
            self.assertEqual(r.returncode, 1, (key, value))
            self.assertIn(why, r.stderr)

    def test_build_deb_uses_radio_units(self):
        text = (HERE / "build-deb").read_text()
        self.assertIn('radio_units=$(./radio-units "$settings_dir/gospot.conf" "$p")', text)
        self.assertIn("RADIO_UNITS=$radio_units", text)
        for tool in ("gospot-radio-foreground", "gospot-radio-alive"):
            self.assertIn(f'{tool}:"$RADIO_SHARE_DIR"', text)


FAKE_MMDVMHOST = """#!/bin/sh
# A fake MMDVMHost: [General] Daemon=1 forks (the parent exits 0 at once,
# after the child); an empty [Modem] UARTPort fails as the real one does.
ini=$1
port=$(sed -n 's/^UARTPort=//p' "$ini")
run() {
  echo "ini=$ini" >"$FAKE_OUT"
  cat "$ini" >>"$FAKE_OUT"
  if [ -z "$port" ]; then
    echo "MMDVMHost: UARTController.cpp:237: Assertion \\`!device.empty()' failed." >&2
    exit 134
  fi
  exec sleep 300
}
if sed -n '/^\\[General\\]/,/^\\[/p' "$ini" | grep -q '^Daemon=1'; then
  ( run ) &
  sleep 0.3
  exit 0
fi
run
"""

INI = """[General]
Callsign=UT3UDX
Daemon=1
# Daemon=1 in a comment stays
[Log]
DisplayLevel=1
FileLevel=1
[Modem]
Port=/dev/ttyACM0
UARTPort={port}
[DMR Network]
Daemon=1
"""


class Foreground(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.fake = self.tmp / "MMDVMHost"
        self.fake.write_text(FAKE_MMDVMHOST)
        self.fake.chmod(0o755)
        self.runtime = self.tmp / "run"
        self.runtime.mkdir(mode=0o700)
        self.out = self.tmp / "out"

    def ini(self, port):
        p = self.tmp / "mmdvmhost"
        p.write_text(INI.format(port=port))
        return p

    def run_fg(self, ini, env=None):
        e = {"PATH": os.environ["PATH"], "FAKE_OUT": str(self.out), "RUNTIME_DIRECTORY": str(self.runtime)}
        e.update(env or {})
        return subprocess.run([str(FOREGROUND), str(self.fake), str(ini)], capture_output=True, text=True, env=e, timeout=10)

    def test_rewrite(self):
        text = INI.format(port="/dev/ttyAMA0")
        got = fg.foreground(text)
        want = text.replace("Daemon=1\n# Daemon", "Daemon=0\n# Daemon", 1).replace("DisplayLevel=1", "DisplayLevel=0")
        self.assertEqual(got, want)
        self.assertIn("[DMR Network]\nDaemon=1\n", got)  # only [General] Daemon
        self.assertEqual(fg.foreground("[General]\r\nDaemon = 1\r\n"), "[General]\r\nDaemon=0\n")
        self.assertEqual(fg.foreground("[Modem]\nPort=/dev/ttyACM0\n"), "[Modem]\nPort=/dev/ttyACM0\n")

    def test_the_daemon_failure_reaches_systemd(self):
        # Daemon mode: the parent exits 0 although the daemon failed.
        bad = self.ini("")
        r = subprocess.run([str(self.fake), str(bad)], env={"PATH": os.environ["PATH"], "FAKE_OUT": str(self.out)},
                           capture_output=True, text=True, timeout=10)
        self.assertEqual(r.returncode, 0)
        # In the foreground the unit's main process is the daemon itself.
        r = self.run_fg(bad)
        self.assertEqual(r.returncode, 134)
        self.assertIn("Assertion `!device.empty()' failed.", r.stderr)
        copy = self.runtime / "mmdvmhost"
        self.assertEqual(self.out.read_text().splitlines()[0], f"ini={copy}")
        self.assertEqual(stat.S_IMODE(copy.stat().st_mode), 0o600)
        self.assertIn("[General]\nCallsign=UT3UDX\nDaemon=0\n", copy.read_text())
        self.assertEqual(bad.read_text(), INI.format(port=""))  # the configuration itself is untouched

    def test_a_good_daemon_keeps_running_in_the_foreground(self):
        p = subprocess.Popen([str(FOREGROUND), str(self.fake), str(self.ini("/dev/ttyAMA0"))],
                             env={"PATH": os.environ["PATH"], "FAKE_OUT": str(self.out), "RUNTIME_DIRECTORY": str(self.runtime)})
        try:
            for _ in range(50):
                if self.out.exists() and "sleep" in Path(f"/proc/{p.pid}/cmdline").read_text():
                    break
                time.sleep(0.1)
            self.assertIsNone(p.poll())  # the same PID: exec, no fork
            self.assertIn("sleep", Path(f"/proc/{p.pid}/cmdline").read_text())
        finally:
            p.kill()
            p.wait()

    def test_refusals(self):
        r = self.run_fg(self.ini("/dev/ttyAMA0"), {"RUNTIME_DIRECTORY": ""})
        self.assertEqual(r.returncode, 1)
        self.assertIn("no RuntimeDirectory=", r.stderr)
        r = self.run_fg(self.tmp / "missing")
        self.assertEqual(r.returncode, 1)
        self.assertIn("cannot read", r.stderr)
        r = subprocess.run([str(FOREGROUND)], capture_output=True, text=True)
        self.assertEqual(r.returncode, 2)


class Alive(unittest.TestCase):
    def alive(self, env):
        e = {"PATH": os.environ["PATH"]}
        e.update(env)
        return subprocess.run([str(ALIVE), "0"], capture_output=True, text=True, env=e, timeout=10)

    def test_main_pid(self):
        p = subprocess.Popen(["sleep", "30"])
        try:
            self.assertEqual(self.alive({"MAINPID": str(p.pid)}).returncode, 0)
        finally:
            p.kill()
            p.wait()
        r = self.alive({"MAINPID": str(p.pid)})
        self.assertEqual(r.returncode, 1)
        self.assertIn("the daemon exited within 0 s of its start", r.stderr)

    def test_without_main_pid_the_cgroup_decides(self):
        # The test runs in a cgroup with other processes (this one at least).
        self.assertEqual(self.alive({}).returncode, 0)


def user_systemd():
    if not shutil.which("systemd-run"):
        return False
    r = subprocess.run(["systemctl", "--user", "is-system-running"], capture_output=True, text=True)
    return r.stdout.strip() in ("running", "degraded")


@unittest.skipUnless(user_systemd(), "no systemd user manager")
class Systemd(unittest.TestCase):
    """The fake daemons as transient units of the user's systemd: what the
    board's systemd reports for each unit type."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.fake = self.tmp / "fake-gateway"
        # Daemon=1 gateway whose child exits before the parent: what systemd
        # saw on the board (no process left to take as the main one).
        self.fake.write_text("#!/bin/sh\n( echo 'E: cannot start' >&2; exit 1 ) &\nsleep 0.3\nexit 0\n")
        self.fake.chmod(0o755)
        self.mm = self.tmp / "MMDVMHost"
        self.mm.write_text(FAKE_MMDVMHOST)
        self.mm.chmod(0o755)
        self.ini = self.tmp / "mmdvmhost"
        self.ini.write_text(INI.format(port=""))

    def start(self, *props, cmd):
        name = f"gospot-test-{uuid.uuid4().hex[:8]}.service"
        self.addCleanup(subprocess.run, ["systemctl", "--user", "stop", name], capture_output=True)
        self.addCleanup(subprocess.run, ["systemctl", "--user", "reset-failed", name], capture_output=True)
        args = ["systemd-run", "--user", "--quiet", "--no-block", f"--unit={name}", "-E", f"FAKE_OUT={self.tmp / 'out'}"]
        for p in props:
            args += ["-p", p]
        subprocess.run(args + cmd, check=True, capture_output=True)
        return name

    def state(self, name, until=lambda s: s["ActiveState"] in ("failed", "inactive")):
        s = {}
        for _ in range(60):
            out = subprocess.run(["systemctl", "--user", "show", "-p", "ActiveState,Result,NRestarts", name],
                                 capture_output=True, text=True).stdout
            s = dict(line.split("=", 1) for line in out.splitlines() if "=" in line)
            if until(s):
                break
            time.sleep(0.2)
        return s

    def test_forking_without_the_check_reports_success(self):
        name = self.start("Type=forking", "Restart=no", cmd=[str(self.fake)])
        s = self.state(name)
        self.assertEqual((s["ActiveState"], s["Result"]), ("inactive", "success"))  # the bug of issue #30

    def test_forking_with_the_check_fails_and_restarts(self):
        name = self.start("Type=forking", "Restart=no", f"ExecStartPost={ALIVE} 1", cmd=[str(self.fake)])
        s = self.state(name)
        self.assertEqual((s["ActiveState"], s["Result"]), ("failed", "exit-code"))
        name = self.start("Type=forking", "Restart=on-failure", "RestartSec=1", f"ExecStartPost={ALIVE} 1", cmd=[str(self.fake)])
        s = self.state(name, until=lambda s: int(s.get("NRestarts", "0")) >= 1)
        self.assertGreaterEqual(int(s["NRestarts"]), 1)

    def test_foreground_mmdvmhost_fails(self):
        name = self.start("Type=exec", "Restart=no", f"RuntimeDirectory=gospot-test/{uuid.uuid4().hex[:8]}",
                          "RuntimeDirectoryMode=0700", cmd=[str(FOREGROUND), str(self.mm), str(self.ini)])
        s = self.state(name)
        self.assertEqual((s["ActiveState"], s["Result"]), ("failed", "exit-code"))
        log = subprocess.run(["journalctl", "--user", "-u", name, "-o", "cat", "--no-pager"], capture_output=True, text=True).stdout
        self.assertIn("Assertion `!device.empty()' failed.", log)


if __name__ == "__main__":
    unittest.main()
