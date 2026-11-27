"""gospot-monitor: only the watched gateways, units only from the settings."""
import contextlib
import importlib.machinery
import importlib.util
import io
import json
import subprocess
import unittest
from pathlib import Path

loader = importlib.machinery.SourceFileLoader("monitor_helper", str(Path(__file__).with_name("gospot-monitor")))
m = importlib.util.module_from_spec(importlib.util.spec_from_loader(loader.name, loader))
loader.exec_module(m)

SETTINGS = Path(__file__).resolve().parents[2] / "dashboard" / "gospot.conf"


def shipped():
    values = {}
    for line in SETTINGS.read_text().splitlines():
        key, sep, value = line.partition("=")
        if sep and not line.startswith("#"):
            values[key] = value
    return values


def call(argv, values, run):
    out, err = io.StringIO(), io.StringIO()
    with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
        code = m.main(argv, values, run)
    return code, out.getvalue(), err.getvalue()


class Monitor(unittest.TestCase):
    def test_every_watched_process_has_a_unit_in_the_shipped_settings(self):
        units = m.units(shipped())
        self.assertEqual(set(units), set(m.WATCHED))
        self.assertEqual(units["YSFGateway"], "ysfgateway.service")
        self.assertEqual(units["ircddbgatewayd"], "ircddbgateway.service")

    def test_restart_runs_the_settings_unit(self):
        ran = []
        code, out, _ = call(["gospot-monitor", "restart", "DMRGateway"], shipped(), ran.append)
        self.assertEqual((code, ran, json.loads(out)), (0, ["dmrgateway.service"], {"ok": True, "unit": "dmrgateway.service"}))

    def test_refuses_anything_else(self):
        ran = []
        for argv in (["gospot-monitor"], ["gospot-monitor", "restart"], ["gospot-monitor", "stop", "YSFGateway"],
                     ["gospot-monitor", "restart", "sshd"], ["gospot-monitor", "restart", "YSFParrot"],
                     ["gospot-monitor", "restart", "ysfgateway.service"], ["gospot-monitor", "restart", "YSFGateway", "x"]):
            code, _, err = call(argv, shipped(), ran.append)
            self.assertEqual(code, 2, argv)
            self.assertIn("usage", err)
        self.assertEqual(ran, [])

    def test_units_come_only_from_the_settings(self):
        values = {"WATCHDOG_MMDVMHOST_PROCESSES": "YSFGateway:../../evil.service,P25Gateway:p25 gateway.service,"
                                                  "MMDVMHost:mmdvmhost.timer,NXDNGateway:nxdngateway.service"}
        self.assertEqual(m.units(values), {"NXDNGateway": "nxdngateway.service"})
        code, _, err = call(["gospot-monitor", "restart", "YSFGateway"], values, lambda u: None)
        self.assertEqual(code, 1)
        self.assertIn("no unit for YSFGateway", err)

    def test_a_failed_restart_is_reported(self):
        def fail(unit):
            raise subprocess.CalledProcessError(1, ["systemctl", "restart", unit])
        code, out, _ = call(["gospot-monitor", "restart", "YSFGateway"], shipped(), fail)
        self.assertEqual((code, json.loads(out)), (1, {"ok": False, "unit": "ysfgateway.service"}))


if __name__ == "__main__":
    unittest.main()
