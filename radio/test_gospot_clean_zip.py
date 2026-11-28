"""radio/gospot-clean-zip: the config_clean.zip gospot-radio ships (seeded by
postinst, restored by Factory Reset) has GoSpot names and paths only and
makes every program GoSpot reads write its log (issue #26)."""
import configparser
import io
import re
import subprocess
import tempfile
import unittest
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
TOOL = HERE / "gospot-clean-zip"
REBRAND = HERE / "gospot-rebrand"
SETTINGS = HERE.parent / "dashboard" / "gospot.conf"


def settings():
    out = {}
    for line in SETTINGS.read_text().splitlines():
        if "=" in line and not line.startswith("#"):
            k, v = line.split("=", 1)
            out[k] = v
    return out


S = settings()
LOG = S["GOSPOT_LOG_DIR"]
ZIP = (SETTINGS.parent / S["REFERENCE_BINARIES_BIN_DIR"]).resolve() / "config_clean.zip"


def log_section(text):
    p = configparser.ConfigParser(strict=False, interpolation=None)
    p.optionxform = str
    try:
        p.read_string(text)
    except configparser.MissingSectionHeaderError:
        return None  # flat files (ircddbgateway, timeserver, ...)
    return dict(p["Log"]) if p.has_section("Log") else None


class CleanZip(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.tmp = tempfile.TemporaryDirectory()
        cls.dir = Path(cls.tmp.name)
        cls.table = cls.dir / "table"
        r = subprocess.run([str(REBRAND), "resolve", str(HERE / "gospot-rename.table"), str(SETTINGS)], capture_output=True)
        assert r.returncode == 0, r.stderr
        cls.table.write_bytes(r.stdout)

    @classmethod
    def tearDownClass(cls):
        cls.tmp.cleanup()

    def build(self, members, name="src.zip"):
        src, out = self.dir / name, self.dir / ("out-" + name)
        out.unlink(missing_ok=True)
        with zipfile.ZipFile(src, "w") as z:
            for member, text in members.items():
                z.writestr(zipfile.ZipInfo(member, (2023, 5, 6, 7, 8, 10)), text)
        r = subprocess.run([str(TOOL), str(self.table), LOG, str(src), str(out)], capture_output=True)
        return r, out

    def test_names_paths_and_log_levels(self):
        r, out = self.build({
            "ysfgateway": "[Info]\nDescription=M1ABC_Pi-Star\n\n[Log]\nDisplayLevel=1\nFileLevel=0\nFilePath=/var/log/pi-star\nFileRoot=YSFGateway\n",
            "p25gateway": "[General]\nCallsign=M1ABC\n\n[Log]\nFilePath=/var/log/pi-star\nFileRoot=P25Gateway\n\n[Network]\nStatic=10\n",
            "mmdvmhost": "[Log]\nDisplayLevel=0\nFileLevel=2\nFilePath=/var/log/pi-star\nFileRoot=MMDVM\n\n"
                         "[Modem]\nPort=/dev/ttyACM0\nTXInvert=1\n",
            "pistar-remote": "# Pi-Star Remote config file\n[enable]\nenabled=false\n",
            "ircddbgateway": "gatewayCallsign=M1ABC\nlogEnabled=0\n",
        })
        self.assertEqual(r.returncode, 0, r.stderr)
        with zipfile.ZipFile(out) as z:
            self.assertEqual(z.namelist(), ["ysfgateway", "p25gateway", "mmdvmhost", "gospot-remote", "ircddbgateway"])
            got = {n: z.read(n).decode() for n in z.namelist()}
            for info in z.infolist():
                self.assertEqual(info.date_time, (2023, 5, 6, 7, 8, 10))
                self.assertEqual(info.external_attr >> 16, 0o100644)
        self.assertEqual(got["ysfgateway"], "[Info]\nDescription=M1ABC_GoSpot\n\n[Log]\nDisplayLevel=1\nFileLevel=1\n"
                         f"FilePath={LOG}\nFileRoot=YSFGateway\n")
        self.assertEqual(got["p25gateway"], f"[General]\nCallsign=M1ABC\n\n[Log]\nFileLevel=1\nFilePath={LOG}\nFileRoot=P25Gateway\n\n[Network]\nStatic=10\n")
        self.assertEqual(got["mmdvmhost"], f"[Log]\nDisplayLevel=0\nFileLevel=2\nFilePath={LOG}\nFileRoot=MMDVM\n\n"
                         "[Modem]\nPort=/dev/ttyACM0\nProtocol=uart\nUARTPort=/dev/ttyACM0\nTXInvert=1\n")
        self.assertEqual(got["gospot-remote"], "# GoSpot Remote config file\n[enable]\nenabled=false\n")
        self.assertEqual(got["ircddbgateway"], "gatewayCallsign=M1ABC\nlogEnabled=0\n")

    def test_modem_port_of_mmdvmhost(self):
        # Issue #30: MMDVMHost aborts with an empty UARTPort; keys already there are kept.
        r, out = self.build({"mmdvmhost": "[Modem]\nPort=/dev/ttyAMA0\nProtocol=i2c\nTXInvert=1\n"}, "proto.zip")
        self.assertEqual(r.returncode, 0, r.stderr)
        with zipfile.ZipFile(out) as z:
            self.assertEqual(z.read("mmdvmhost").decode(), "[Modem]\nPort=/dev/ttyAMA0\nUARTPort=/dev/ttyAMA0\nProtocol=i2c\nTXInvert=1\n")
        r, out = self.build({"mmdvmhost": "[Modem]\nUARTPort=/dev/ttyUSB0\nProtocol=uart\n"}, "new.zip")
        self.assertEqual(r.returncode, 0, r.stderr)
        with zipfile.ZipFile(out) as z:
            self.assertEqual(z.read("mmdvmhost").decode(), "[Modem]\nUARTPort=/dev/ttyUSB0\nProtocol=uart\n")
        for text in ("[General]\nDaemon=1\n", "[Modem]\nTXInvert=1\n", "[Modem]\nPort=\n"):
            r, out = self.build({"mmdvmhost": text}, "noport.zip")
            self.assertEqual(r.returncode, 1, text)
            self.assertIn(b"mmdvmhost: ", r.stderr)
            self.assertFalse(out.exists())

    def test_refuses_what_the_table_cannot_rewrite(self):
        r, out = self.build({"mmdvmhost": "[General]\nPath=/opt/pistar-unknown\n"}, "bad.zip")
        self.assertEqual(r.returncode, 1)
        self.assertIn(b"not in gospot-rename.table", r.stderr)
        self.assertFalse(out.exists())
        r, out = self.build({"dmrgateway": "[Log]\nFileLevel=1\nFilePath=/var/log\nFileRoot=DMRGateway\n"}, "elsewhere.zip")
        self.assertEqual(r.returncode, 1)
        self.assertIn(f"[Log] FilePath=/var/log, not {LOG}".encode(), r.stderr)
        self.assertFalse(out.exists())

    @unittest.skipUnless(ZIP.is_file(), f"{ZIP} not present")
    def test_the_shipped_zip(self):
        out = self.dir / "config_clean.zip"
        r = subprocess.run([str(TOOL), str(self.table), LOG, str(ZIP), str(out)], capture_output=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        with zipfile.ZipFile(ZIP) as z:
            source = z.namelist()
        with zipfile.ZipFile(out) as z:
            names = z.namelist()
            self.assertEqual(len(names), len(source))
            self.assertIn("gospot-remote", names)
            logs = 0
            for name in names:
                self.assertIsNone(re.search(r"pistar|pi-star|pi_star", name, re.I), name)
                self.assertIn("CONF_" + name.upper().replace("-", "_"), S, name)
                text = z.read(name).decode()
                self.assertNotIn("/var/log/pi-star", text, name)
                # Clean for the table: only what it explicitly allows remains.
                c = subprocess.run([str(REBRAND), "check", str(self.table), name], input=text.encode(), capture_output=True)
                self.assertEqual(c.returncode, 0, c.stderr)
                log = log_section(text)
                if log and "FilePath" in log:
                    logs += 1
                    self.assertEqual(log["FilePath"], LOG, name)
                    self.assertGreaterEqual(int(log.get("FileLevel", "0")), 1, name)
            # Every program GoSpot reads from LOG_SOURCES that the zip configures.
            ids = [e.split(":")[0] for e in S["LOG_SOURCES"].split(",") if e.split(":")[1] == "file"]
            for name in ("mmdvmhost", "dmrgateway", "ysfgateway", "p25gateway", "nxdngateway", "dgidgateway",
                         "ysf2dmr", "ysf2nxdn", "ysf2p25", "dmr2ysf", "dmr2nxdn"):
                self.assertIn(name, ids)
                self.assertIn(name, names)
            self.assertEqual(logs, 11)
            p = configparser.ConfigParser(strict=False, interpolation=None)
            p.optionxform = str
            p.read_string(z.read("mmdvmhost").decode())
            self.assertEqual(p["Modem"]["Protocol"], "uart")
            self.assertEqual(p["Modem"]["UARTPort"], p["Modem"]["Port"])
            self.assertTrue(p["Modem"]["UARTPort"])
        # Seeding the clean zip again is a no-op rewrite (seed-configs applies the table once more).
        with zipfile.ZipFile(out) as z:
            for name in z.namelist():
                a = subprocess.run([str(REBRAND), "apply", str(self.table), name], input=z.read(name), capture_output=True)
                self.assertEqual((a.returncode, a.stdout), (0, z.read(name)), name)


if __name__ == "__main__":
    unittest.main()
