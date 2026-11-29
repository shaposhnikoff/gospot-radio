"""gospot-radio-condition: each unit starts exactly when its Pi-Star handler
would have started the daemon (SVC-01)."""
import importlib.machinery
import importlib.util
import os
from pathlib import Path
import re
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
loader = importlib.machinery.SourceFileLoader("condition", str(HERE / "sbin" / "gospot-radio-condition"))
c = importlib.util.module_from_spec(importlib.util.spec_from_loader(loader.name, loader))
loader.exec_module(c)
SETTINGS = HERE.parent / "dashboard" / "gospot.conf"

MMDVM = """[General]
Callsign=UT3UDX
Daemon=1
[Modem]
Port=/dev/ttyAMA0
Protocol=uart
UARTPort=/dev/ttyAMA0
[DMR]
Enable=1
[DMR Network]
Enable=1
Address=127.0.0.1
[System Fusion]
Enable=1
[System Fusion Network]
Enable=1
[P25]
Enable=0
[P25 Network]
Enable=0
[NXDN]
Enable=0
[NXDN Network]
Enable=0
[M17 Network]
Enable=0
[POCSAG]
Enable=0
[POCSAG Network]
Enable=0
[D-Star]
Enable=0
[D-Star Network]
Enable=0
GatewayAddress=127.0.0.1
"""


class Board:
    """A temporary board: binaries, configurations, markers and /proc."""

    def __init__(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.proc = self.root / "proc"
        self.proc.mkdir()
        self.paths = {"GOSPOT_BIN_DIR": str(self.bin),
                      "MARKER_MMDVMHOST": str(self.root / "dstar-radio.mmdvmhost"),
                      "MARKER_DSTARREPEATER": str(self.root / "dstar-radio.dstarrepeater"),
                      "FLAG_TIMESERVER_DISABLE": str(self.root / "timeserver.dissable")}
        for service, (daemon, conf, _) in c.SERVICES.items():
            (self.bin / daemon).write_text("#!/bin/sh\n")
            (self.bin / daemon).chmod(0o755)
        for key in ("MMDVMHOST", "DMRGATEWAY", "YSFGATEWAY", "P25GATEWAY", "NXDNGATEWAY", "NXDN2DMR", "DAPNETGATEWAY",
                    "M17GATEWAY", "DGIDGATEWAY", "APRSGATEWAY", "YSF2DMR", "YSF2NXDN", "YSF2P25", "DMR2YSF", "DMR2NXDN",
                    "MOBILEGPS", "IRCDDBGATEWAY", "TIMESERVER", "TIMERCONTROL", "DSTARREPEATER"):
            self.paths["CONF_" + key] = str(self.root / key.lower())
        self.write("CONF_MMDVMHOST", MMDVM)
        self.write("CONF_DMRGATEWAY", "[General]\nDaemon=1\nId=2550430\n[DMR Network 3]\nEnabled=0\n")
        self.write("CONF_YSFGATEWAY", "[General]\nCallsign=UT3UDX\nDaemon=1\n[FCS Network]\nEnable=1\n")
        Path(self.paths["MARKER_MMDVMHOST"]).touch()
        self.pid = 100

    def write(self, key, text):
        Path(self.paths[key]).write_text(text)

    def edit(self, key, old, new):
        p = Path(self.paths[key])
        text = p.read_text()
        assert old in text, (key, old)
        p.write_text(text.replace(old, new, 1))

    def process(self, comm, cgroup="0::/user.slice/session-1.scope"):
        self.pid += 1
        d = self.proc / str(self.pid)
        d.mkdir()
        (d / "comm").write_text(comm + "\n")
        (d / "cgroup").write_text(cgroup + "\n")

    def decide(self, service):
        return c.decide(service, self.paths, str(self.proc))


class Conditions(unittest.TestCase):
    def setUp(self):
        self.b = Board()

    def tearDown(self):
        self.b.tmp.cleanup()

    def runs(self, service):
        self.assertIsNone(self.b.decide(service), service)

    def skips(self, service, fragment):
        reason = self.b.decide(service)
        self.assertIsNotNone(reason, service)
        self.assertIn(fragment, reason)

    def test_mmdvmhost(self):
        self.runs("mmdvmhost")
        self.b.process("dstarrepeaterd")
        self.skips("mmdvmhost", "dstarrepeaterd is running")

    def test_mmdvmhost_needs_a_modem_port(self):
        # Issue #30: an empty UARTPort aborts MMDVMHost at start.
        self.b.edit("CONF_MMDVMHOST", "UARTPort=/dev/ttyAMA0\n", "UARTPort=\n")
        self.skips("mmdvmhost", "[Modem] UARTPort is empty: choose the Radio/Modem Type")
        self.b.edit("CONF_MMDVMHOST", "UARTPort=\n", "")
        self.skips("mmdvmhost", "UARTPort is empty")
        self.b.edit("CONF_MMDVMHOST", "Protocol=uart\n", "")  # uart is MMDVMHost's default
        self.skips("mmdvmhost", "UARTPort is empty")
        self.b.edit("CONF_MMDVMHOST", "Port=/dev/ttyAMA0\n", "Port=/dev/ttyAMA0\nProtocol=udp\n")
        self.runs("mmdvmhost")  # a UDP modem needs no UART

    def test_mmdvmhost_runs_in_the_foreground(self):
        # Its unit forces Daemon=0 on a copy (gospot-radio-foreground), so
        # either value of the INI is fine.
        self.assertNotIn("mmdvmhost", c.FORKING)
        self.b.edit("CONF_MMDVMHOST", "Daemon=1", "Daemon=0")
        self.runs("mmdvmhost")

    def test_mmdvmhost_markers(self):
        Path(self.b.paths["MARKER_MMDVMHOST"]).unlink()
        self.skips("mmdvmhost", "unconfigured")
        Path(self.b.paths["MARKER_DSTARREPEATER"]).touch()
        self.skips("mmdvmhost", "DStarRepeater")

    def test_dmrgateway(self):
        self.runs("dmrgateway")
        self.b.edit("CONF_MMDVMHOST", "Address=127.0.0.1", "Address=44.131.4.1")
        self.skips("dmrgateway", "local DMRGateway")
        self.b.edit("CONF_MMDVMHOST", "[DMR Network]\nEnable=1", "[DMR Network]\nEnable=0")
        self.skips("dmrgateway", "DMR network is off")

    def test_dmrgateway_placeholder(self):
        self.b.edit("CONF_DMRGATEWAY", "Id=2550430", "Id=1234567")
        self.skips("dmrgateway", "placeholder")

    def test_ysfgateway_and_parrot(self):
        self.runs("ysfgateway")
        self.runs("ysfparrot")
        self.b.edit("CONF_MMDVMHOST", "[System Fusion Network]\nEnable=1", "[System Fusion Network]\nEnable=0")
        self.skips("ysfgateway", "YSF network is off")
        self.skips("ysfparrot", "YSF network is off")
        self.b.write("CONF_DMR2YSF", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n")
        self.runs("ysfgateway")
        self.runs("ysfparrot")
        self.b.edit("CONF_YSFGATEWAY", "Callsign=UT3UDX", "Callsign=M1ABC")
        self.skips("ysfgateway", "placeholder")
        # NOCALL, the callsign of gospot-defaults.zip, as a whole word only.
        self.b.edit("CONF_YSFGATEWAY", "Callsign=M1ABC", "Callsign=NOCALL")
        self.skips("ysfgateway", "placeholder")
        self.b.edit("CONF_YSFGATEWAY", "Callsign=NOCALL", "Callsign=NOCALLX")
        self.runs("ysfgateway")

    def test_p25(self):
        self.b.write("CONF_P25GATEWAY", "[General]\nCallsign=UT3UDX\nDaemon=1\n")
        self.skips("p25gateway", "is not on")  # P25 off, YSF on, no YSF2P25
        self.b.write("CONF_YSF2P25", "[Enabled]\nEnabled=1\n")
        self.runs("p25gateway")
        self.runs("p25parrot")
        self.b.edit("CONF_MMDVMHOST", "[System Fusion]\nEnable=1", "[System Fusion]\nEnable=0")
        self.skips("p25parrot", "P25 network and YSF are off")
        self.b.edit("CONF_MMDVMHOST", "[P25 Network]\nEnable=0", "[P25 Network]\nEnable=1")
        self.runs("p25gateway")

    def test_nxdn(self):
        self.b.write("CONF_NXDNGATEWAY", "[General]\nCallsign=UT3UDX\nDaemon=1\n")
        self.skips("nxdngateway", "are off")
        self.skips("nxdnparrot", "are off")
        self.b.write("CONF_DMR2NXDN", "[Enabled]\nEnabled=1\n")
        self.runs("nxdngateway")
        self.runs("nxdnparrot")

    def test_nxdn2dmr(self):
        self.b.edit("CONF_MMDVMHOST", "[NXDN Network]\nEnable=0", "[NXDN Network]\nEnable=1")
        self.b.write("CONF_NXDN2DMR", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n")
        self.skips("nxdn2dmr", "point NXDN2DMR")
        self.b.edit("CONF_YSFGATEWAY", "Callsign=UT3UDX", "Callsign=UT3UDX\nNXDN2DMRAddress=127.0.0.1")
        self.runs("nxdn2dmr")

    def test_dapnet_m17_aprs_mobilegps(self):
        self.b.write("CONF_DAPNETGATEWAY", "[DAPNET]\nAuthKey=secret\n")
        self.skips("dapnetgateway", "POCSAG network is off")
        self.b.edit("CONF_MMDVMHOST", "[POCSAG Network]\nEnable=0", "[POCSAG Network]\nEnable=1")
        self.skips("dapnetgateway", "POCSAG mode is off")
        self.b.edit("CONF_MMDVMHOST", "[POCSAG]\nEnable=0", "[POCSAG]\nEnable=1")
        self.runs("dapnetgateway")
        self.b.write("CONF_DAPNETGATEWAY", "[DAPNET]\nAuthKey=TOPSECRET\n")
        self.skips("dapnetgateway", "placeholder")
        self.b.write("CONF_M17GATEWAY", "[General]\nCallsign=UT3UDX\nDaemon=1\n")
        self.skips("m17gateway", "M17 network is off")
        self.b.edit("CONF_MMDVMHOST", "[M17 Network]\nEnable=0", "[M17 Network]\nEnable=1")
        self.runs("m17gateway")
        self.b.write("CONF_APRSGATEWAY", "[Enabled]\nEnabled=0\n[General]\nDaemon=1\n")
        self.skips("aprsgateway", "not on")
        self.b.write("CONF_APRSGATEWAY", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n")
        self.runs("aprsgateway")
        self.skips("mobilegps", "no MobileGPS configuration")
        self.b.write("CONF_MOBILEGPS", "[Enabled]\nEnabled=1\n")
        self.runs("mobilegps")

    def test_dgidgateway(self):
        self.b.write("CONF_DGIDGATEWAY", "[Enabled]\nEnabled=0\n[General]\nDaemon=1\n")
        self.skips("dgidgateway", "not on")
        self.b.write("CONF_DGIDGATEWAY", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n")
        self.runs("dgidgateway")

    def test_ysf_bridges(self):
        self.b.write("CONF_YSF2DMR", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n")
        self.skips("ysf2dmr", "point YSF2DMR")
        self.b.edit("CONF_YSFGATEWAY", "Callsign=UT3UDX", "Callsign=UT3UDX\nYSF2DMRAddress=127.0.0.1")
        self.runs("ysf2dmr")
        self.b.write("CONF_YSF2NXDN", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n[NXDN Network]\nId=12345\n")
        self.skips("ysf2nxdn", "placeholder")

    def test_dmr_bridges(self):
        self.b.write("CONF_DMR2YSF", "[Enabled]\nEnabled=1\n[General]\nDaemon=1\n")
        self.skips("dmr2ysf", "network 3 is off")
        self.b.edit("CONF_DMRGATEWAY", "[DMR Network 3]\nEnabled=0", "[DMR Network 3]\nEnabled=1")
        self.runs("dmr2ysf")
        self.skips("dmr2nxdn", "not readable")

    def test_dstar(self):
        self.b.write("CONF_IRCDDBGATEWAY", "gatewayCallsign=UT3UDX\nrepeaterType1=0\n")
        self.b.write("CONF_TIMESERVER", "callsign=UT3UDX\n")
        self.skips("ircddbgateway", "D-Star network is off")
        self.skips("timeserver", "D-Star network is off")
        self.b.edit("CONF_MMDVMHOST", "[D-Star Network]\nEnable=0", "[D-Star Network]\nEnable=1")
        self.runs("ircddbgateway")
        self.runs("timeserver")
        Path(self.b.paths["FLAG_TIMESERVER_DISABLE"]).touch()
        self.skips("timeserver", "switched off")
        self.b.edit("CONF_MMDVMHOST", "GatewayAddress=127.0.0.1", "GatewayAddress=192.0.2.1")
        self.skips("ircddbgateway", "local ircDDBGateway")

    def test_dstarrepeater(self):
        self.b.write("CONF_DSTARREPEATER", "callsign=UT3UDX\ngatewayAddress=127.0.0.1\n")
        self.b.write("CONF_IRCDDBGATEWAY", "gatewayCallsign=UT3UDX\nrepeaterType1=0\n")
        self.skips("dstarrepeater", "controller is MMDVMHost")
        Path(self.b.paths["MARKER_MMDVMHOST"]).unlink()
        Path(self.b.paths["MARKER_DSTARREPEATER"]).touch()
        self.runs("dstarrepeater")
        self.runs("ircddbgateway")  # DStarRepeater mode: its gatewayAddress
        self.b.process("MMDVMHost")
        self.skips("dstarrepeater", "MMDVMHost is running")

    def test_a_forking_daemon_needs_daemon_1(self):
        self.b.edit("CONF_YSFGATEWAY", "Daemon=1", "Daemon=0")
        self.skips("ysfgateway", "must say Daemon=1")
        self.runs("ysfparrot")  # Type=simple: runs in the foreground anyway

    def test_binary_and_configuration_must_exist(self):
        (self.b.bin / "YSFGateway").unlink()
        self.skips("ysfgateway", "not installed")
        Path(self.b.paths["CONF_DMRGATEWAY"]).unlink()
        self.skips("dmrgateway", "not readable")
        self.skips("nosuch", "unknown service")

    def test_a_daemon_running_outside_its_unit_is_not_started_twice(self):
        self.b.process("YSFGateway", "0::/system.slice/gospot-legacy.scope")
        self.skips("ysfgateway", "already runs outside ysfgateway.service")
        self.skips("ysfgateway", "gospot-radio-takeover")
        # Its own unit's process (systemd restarting it) is not a stranger.
        b = Board()
        b.process("YSFGateway", "0::/system.slice/ysfgateway.service")
        self.assertIsNone(b.decide("ysfgateway"))
        b.tmp.cleanup()


class Settings(unittest.TestCase):
    def test_every_configuration_key_is_in_gospot_conf(self):
        keys = set(re.findall(r"^([A-Z0-9_]+)=", SETTINGS.read_text(), re.M))
        for service, (daemon, conf, _) in c.SERVICES.items():
            if conf:
                self.assertIn(conf, keys, service)
        source = (HERE / "sbin" / "gospot-radio-condition").read_text()
        for key in set(re.findall(r'"((?:CONF|MARKER|FLAG)_[A-Z0-9_]+)"', source)):
            self.assertIn(key, keys)


if __name__ == "__main__":
    unittest.main()
