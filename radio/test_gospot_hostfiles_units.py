"""hostfiles-units and postinst: host files arrive a minute after boot when
they are missing, the daily run keeps its random spread (issue #27)."""
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
SETTINGS = HERE.parent / "dashboard" / "gospot.conf"
UNITS = ("gospot-hostfiles.service", "gospot-hostfiles.timer",
         "gospot-hostfiles-missing.service", "gospot-hostfiles-missing.timer")


def settings(text=None):
    values = {}
    for line in (text if text is not None else SETTINGS.read_text()).splitlines():
        key, sep, value = line.partition("=")
        if sep and not line.startswith("#"):
            values[key] = value
    return values


def unit(text):
    """{section: {key: [values]}}: systemd keys may repeat."""
    out = {}
    section = None
    for line in text.splitlines():
        if line.startswith("["):
            section = out.setdefault(line.strip("[]"), {})
        elif "=" in line:
            k, _, v = line.partition("=")
            section.setdefault(k, []).append(v)
    return out


class HostfilesUnits(unittest.TestCase):
    def generate(self, conf=None):
        d = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, d)
        path = SETTINGS
        if conf is not None:
            path = d / "gospot.conf"
            path.write_text(conf)
        out = d / "units"
        out.mkdir()
        r = subprocess.run([str(HERE / "hostfiles-units"), str(path), str(out)], capture_output=True, text=True)
        return r, out

    def test_units(self):
        r, out = self.generate()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(sorted(p.name for p in out.iterdir()), sorted(UNITS))
        s = settings()
        hosts, sbin, interval = s["GOSPOT_HOSTS_DIR"], s["GOSPOT_SBIN_DIR"], int(s["HOSTFILES_MIN_INTERVAL"])
        for name in UNITS:
            self.assertEqual((out / name).stat().st_mode & 0o777, 0o644, name)

        svc = unit((out / "gospot-hostfiles.service").read_text())
        self.assertEqual(svc["Service"]["ExecStart"], [f"{sbin}/HostFilesUpdate.sh"])
        self.assertEqual(svc["Service"]["Type"], ["oneshot"])
        self.assertIn("network-online.target", svc["Unit"]["After"][0])

        # The daily run keeps its spread over two hours.
        daily = unit((out / "gospot-hostfiles.timer").read_text())
        self.assertEqual(daily["Timer"]["OnCalendar"], ["daily"])
        self.assertEqual(daily["Timer"]["RandomizedDelaySec"], ["2h"])
        self.assertEqual(daily["Timer"]["Persistent"], ["true"])
        self.assertEqual(daily["Install"]["WantedBy"], ["timers.target"])

        # The trigger: a minute after boot, no random delay.
        boot = unit((out / "gospot-hostfiles-missing.timer").read_text())
        self.assertEqual(boot["Timer"]["OnBootSec"], ["1min"])
        self.assertNotIn("RandomizedDelaySec", boot["Timer"])
        self.assertNotIn("OnCalendar", boot["Timer"])
        self.assertEqual(boot["Install"]["WantedBy"], ["timers.target"])

        # It runs the update unit only while either list is missing, and
        # retries a failed run every HOSTFILES_MIN_INTERVAL, for about 6 hours.
        miss = unit((out / "gospot-hostfiles-missing.service").read_text())
        self.assertEqual(sorted(miss["Unit"]["ConditionPathExists"]),
                         sorted([f"|!{hosts}/DMRIds.dat", f"|!{hosts}/DMR_Hosts.txt"]))
        self.assertEqual(miss["Service"]["ExecStart"], ["/usr/bin/systemctl start gospot-hostfiles.service"])
        self.assertEqual(miss["Service"]["Type"], ["oneshot"])
        self.assertEqual(miss["Service"]["Restart"], ["on-failure"])
        self.assertEqual(miss["Service"]["RestartSec"], [str(max(60, interval))])
        self.assertEqual(miss["Unit"]["StartLimitIntervalSec"], ["1d"])
        burst = int(miss["Unit"]["StartLimitBurst"][0])
        self.assertEqual(burst, 6 * 3600 // max(60, interval) + 1)
        self.assertNotIn("Install", miss, "started by its timer only")

        if shutil.which("systemd-analyze"):
            # The update unit names a program only the board has.
            r = subprocess.run(["systemd-analyze", "verify", "gospot-hostfiles-missing.service",
                                "gospot-hostfiles-missing.timer", "gospot-hostfiles.timer"],
                               cwd=out, capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stderr)

    def test_retry_never_below_a_minute(self):
        conf = re.sub(r"(?m)^HOSTFILES_MIN_INTERVAL=.*$", "HOSTFILES_MIN_INTERVAL=0", SETTINGS.read_text())
        r, out = self.generate(conf)
        self.assertEqual(r.returncode, 0, r.stderr)
        miss = unit((out / "gospot-hostfiles-missing.service").read_text())
        self.assertEqual(miss["Service"]["RestartSec"], ["60"])
        self.assertEqual(miss["Unit"]["StartLimitBurst"], ["361"])

    def test_bad_interval_refused(self):
        conf = re.sub(r"(?m)^HOSTFILES_MIN_INTERVAL=.*$", "HOSTFILES_MIN_INTERVAL=10m", SETTINGS.read_text())
        r, out = self.generate(conf)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("HOSTFILES_MIN_INTERVAL", r.stderr)

    def test_build_deb_uses_it(self):
        text = (HERE / "build-deb").read_text()
        self.assertIn('./hostfiles-units "$settings_dir/gospot.conf" "$p$SYSTEMD_UNIT_DIR"', text)
        self.assertNotIn("OnBootSec", text, "the units are written by hostfiles-units only")

    def test_postinst_and_image(self):
        text = (HERE / "debian" / "postinst").read_text()
        block = text[text.rindex('if [ -d /run/systemd/system ]; then'):]
        self.assertIn("systemctl enable --now gospot-hostfiles.timer gospot-hostfiles-missing.timer", block)
        # On install or upgrade a board without host files fetches them now;
        # --no-block: dpkg does not wait for the download.
        self.assertIn("systemctl start --no-block gospot-hostfiles-missing.service", block)
        units = settings()["IMAGE_ENABLE_UNITS"].split(",")
        self.assertIn("gospot-hostfiles.timer", units)
        self.assertIn("gospot-hostfiles-missing.timer", units)


if __name__ == "__main__":
    unittest.main()
