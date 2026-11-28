"""radio/gospot-defaults and radio/defaults: the default radio configurations
gospot-radio ships (gospot-defaults.zip, seeded by postinst and restored by
Factory Reset) are the upstream defaults of each daemon at the revision
GoSpot builds it from, plus the GoSpot overlay and nothing else (issue #35)."""
import difflib
import hashlib
import re
import shutil
import subprocess
import tempfile
import unittest
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
TOOL = HERE / "gospot-defaults"
DEFAULTS = HERE / "defaults"
SETTINGS = HERE.parent / "dashboard" / "gospot.conf"
HELPER = HERE.parent / "panel" / "helper" / "gospot-configure"


def settings():
    out = {}
    for line in SETTINGS.read_text().splitlines():
        if "=" in line and not line.startswith("#"):
            k, v = line.split("=", 1)
            out[k] = v
    return out


S = settings()


def sources(path=DEFAULTS / "SOURCES"):
    out = []
    for line in path.read_text().splitlines():
        if line.strip() and not line.startswith("#"):
            member, source, rev, origin, blob = line.split()
            out.append({"member": member, "source": source, "rev": rev, "from": origin, "blob": blob})
    return out


def overlay():
    """[(member, section, key, resolved value)] of radio/defaults/overlay."""
    out, current = [], None
    for line in (DEFAULTS / "overlay").read_text().splitlines():
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        m = re.fullmatch(r"\[([a-z0-9-]+):([^\]]*)\]", line)
        if m:
            current = m.groups()
            continue
        key, _, value = line.partition("=")
        value = re.sub(r"@([A-Z0-9_]+)@", lambda m: S[m.group(1)], value.strip())
        out.append((current[0], current[1], key.strip(), value))
    return out


def ini(text):
    """{(section, key): first value}; keys before the first section are in ""."""
    out, section = {}, ""
    for line in text.splitlines():
        s = line.strip()
        if s.startswith("[") and s.endswith("]"):
            section = s[1:-1]
        elif s and s[0] not in "#;" and "=" in s:
            k, _, v = s.partition("=")
            out.setdefault((section, k.strip()), v.strip())
    return out


def blob_id(data):
    return hashlib.sha1(b"blob %d\0" % len(data) + data).hexdigest()


def build(defaults=DEFAULTS, settings_file=SETTINGS):
    d = Path(tempfile.mkdtemp())
    out = d / "gospot-defaults.zip"
    r = subprocess.run([str(TOOL), str(settings_file), str(defaults), str(out)], capture_output=True, text=True)
    return r, out


class Sources(unittest.TestCase):
    def test_copies_are_the_pinned_upstream_blobs(self):
        listed = set()
        for e in sources():
            listed.add(e["member"])
            if e["source"] == "gospot":
                path = DEFAULTS / e["from"]
                self.assertEqual(e["rev"], "-")
                self.assertTrue(e["from"].startswith("gospot/"), e)
            else:
                path = DEFAULTS / "upstream" / e["member"]
                self.assertEqual(e["rev"], S[f"RADIO_SRC_{e['source']}_REV"], e["member"])
                self.assertTrue(re.fullmatch(r"[A-Za-z0-9_./-]+\.ini|write:C[A-Za-z]+Config", e["from"]), e)
            self.assertEqual(blob_id(path.read_bytes()), e["blob"], e["member"])
            self.assertIn("CONF_" + e["member"].upper().replace("-", "_"), S)
        on_disk = {p.name for p in (DEFAULTS / "upstream").iterdir()} | {p.name for p in (DEFAULTS / "gospot").iterdir()}
        self.assertEqual(on_disk, listed)

    def test_every_configuration_factory_reset_restores(self):
        """The archive holds a default for each configuration of the
        Configuration helper's FILES (what Factory Reset restores)."""
        names = re.search(r'FILES = \{name: .*? for name in \((.*?)\)\}', HELPER.read_text(), re.S).group(1)
        self.assertEqual({n.strip().strip('"') for n in names.replace("\n", " ").split(",") if n.strip()},
                         {e["member"] for e in sources()})


class Archive(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        r, out = build()
        assert r.returncode == 0, r.stderr
        with zipfile.ZipFile(out) as z:
            cls.members = {i.filename: z.read(i).decode() for i in z.infolist()}
            cls.infos = z.infolist()
        cls.zip_bytes = out.read_bytes()

    def upstream(self, member):
        e = next(e for e in sources() if e["member"] == member)
        path = DEFAULTS / ("upstream/" + member if e["source"] != "gospot" else e["from"])
        return path.read_text()

    def test_members_modes_and_determinism(self):
        self.assertEqual([i.filename for i in self.infos], [e["member"] for e in sources()])
        for i in self.infos:
            self.assertEqual(i.external_attr >> 16, 0o100644, i.filename)
        r, out = build()
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertEqual(out.read_bytes(), self.zip_bytes)

    def test_upstream_plus_overlay_only(self):
        """Line by line, each member is its upstream file; a changed or added
        line is exactly one KEY=VALUE of the overlay, and every overlay key
        ends up with its value."""
        changes = overlay()
        for member, text in self.members.items():
            mine = {(sec, key): value for m, sec, key, value in changes if m == member}
            allowed = {f"{key}={value}" for (sec, key), value in mine.items()}
            up, now = self.upstream(member).split("\n"), text.split("\n")
            for tag, i1, i2, j1, j2 in difflib.SequenceMatcher(a=up, b=now, autojunk=False).get_opcodes():
                if tag == "equal":
                    continue
                for line in now[j1:j2]:
                    self.assertTrue(line in allowed or line == "" or re.fullmatch(r"\[[^\]]+\]", line),
                                    f"{member}: {line!r} is not an overlay key")
                if tag in ("replace", "delete"):
                    for line in up[i1:i2]:
                        key = line.partition("=")[0].strip()
                        self.assertTrue(any(k == key for (_, k) in mine), f"{member}: upstream line {line!r} lost")
            got = ini(text)
            for (sec, key), value in mine.items():
                self.assertEqual(got.get((sec, key)), value, f"{member} [{sec}] {key}")
            # Everything else keeps the upstream value.
            for k, v in ini(self.upstream(member)).items():
                if k not in mine:
                    self.assertEqual(got.get(k), v, f"{member} {k}")

    def test_gospot_layout(self):
        log = S["GOSPOT_LOG_DIR"]
        kinds = {conf.lower(): kind for kind, conf in re.findall(r'"[a-z0-9]+:[A-Za-z0-9]+:([a-z]+):-?\d+:\$CONF_([A-Z0-9_]+)"',
                                                                (HERE / "radio-units").read_text())}
        self.assertGreater(len(kinds), 15)
        for member, text in self.members.items():
            v = ini(text)
            if ("Log", "FilePath") in v:
                self.assertEqual(v["Log", "FilePath"], log, member)
                self.assertGreaterEqual(int(v["Log", "FileLevel"]), 1, member)
            daemon = [value for (sec, key), value in v.items() if key == "Daemon"]
            if kinds.get(member) == "forking":
                self.assertEqual(daemon, ["1"], f"{member}: a Type=forking unit needs Daemon=1")
            elif member in kinds and daemon:
                self.assertEqual(daemon, ["0"], f"{member}: a {kinds[member]} unit runs in the foreground")
            for (sec, key), value in v.items():
                if key.lower().endswith("callsign") and value:
                    self.assertEqual(value.split()[0], "NOCALL", f"{member} [{sec}] {key}")
                if key in ("File", "Hosts", "Rooms", "HostsFile1", "HostsFile2", "TGListFile", "RSSIMappingFile", "FCSRooms") \
                        and sec not in ("Voice", "Lock File") and not (member == "dmr2ysf" and key == "TGListFile"):
                    self.assertTrue(value.startswith(S["GOSPOT_HOSTS_DIR"] + "/"), f"{member} [{sec}] {key}={value}")
            if ("Enabled", "Enabled") in v:
                self.assertEqual(v["Enabled", "Enabled"], "0", member)
            self.assertNotRegex(text, re.compile(r"pi-?star", re.I), member)
            # Upstream's own callsigns stay only in comments (a display layout is "G4KLX").
            settings_lines = "\n".join(l for l in text.splitlines() if not l.lstrip().startswith(("#", ";")))
            self.assertNotRegex(settings_lines, re.compile(r"G4KLX|G9BF|GB3IN", re.I), member)
        self.assertIn("NOCALL", S["SETUP_FACTORY_CALLSIGNS"].split(","))
        mm = ini(self.members["mmdvmhost"])
        enables = {sec: value for (sec, key), value in mm.items() if key == "Enable"}
        self.assertEqual(set(enables.values()), {"0"}, enables)
        self.assertGreaterEqual(len(enables), 19)  # every mode and mode network, CW Id, ...
        # MMDVMHost 218a017 reads Protocol and UARTPort and aborts on an empty port (issue #30).
        self.assertEqual(mm["Modem", "Protocol"], "uart")
        self.assertTrue(mm["Modem", "UARTPort"].startswith("/dev/"))
        # The DMR2YSF/DMR2NXDN ports Configuration's cross-over network uses.
        self.assertEqual((ini(self.members["dmr2ysf"])["DMR Network", "LocalPort"], ini(self.members["dmr2ysf"])["DMR Network", "RptPort"]), ("62033", "62034"))
        self.assertEqual((ini(self.members["dmr2nxdn"])["DMR Network", "LocalPort"], ini(self.members["dmr2nxdn"])["DMR Network", "RptPort"]), ("62035", "62036"))
        irc = ini(self.members["ircddbgateway"])
        self.assertEqual((irc["", "logEnabled"], irc["", "remoteEnabled"], irc["", "remotePort"], irc["", "remotePassword"]), ("1", "1", "10022", ""))
        # The link managers' remote command ports (links.go): on, at the upstream ports.
        for gw, port in (("ysfgateway", "6073"), ("p25gateway", "6074"), ("nxdngateway", "6075")):
            g = ini(self.members[gw])
            self.assertEqual((g["Remote Commands", "Enable"], g["Remote Commands", "Port"]), ("1", port), gw)
        # DMRGateway's repeated rewrite keys stay as upstream has them.
        self.assertEqual(self.members["dmrgateway"].count("TGRewrite="), self.upstream("dmrgateway").count("TGRewrite="))


class Refusals(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.d = self.tmp / "defaults"
        shutil.copytree(DEFAULTS, self.d)

    def tearDown(self):
        shutil.rmtree(self.tmp)

    def refused(self, needle, settings_file=SETTINGS):
        r, out = build(self.d, settings_file)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn(needle, r.stderr)
        self.assertFalse(out.exists())

    def test_changed_copy(self):
        p = self.d / "upstream" / "ysfgateway"
        p.write_text(p.read_text().replace("Port=42000", "Port=42001"))
        self.refused("is not blob")

    def test_moved_pin(self):
        conf = self.tmp / "gospot.conf"
        conf.write_text(SETTINGS.read_text().replace(f"RADIO_SRC_MMDVMHOST_REV={S['RADIO_SRC_MMDVMHOST_REV']}",
                                                     "RADIO_SRC_MMDVMHOST_REV=" + "0" * 40))
        self.refused("run radio/defaults/refresh", conf)

    def test_overlay_without_effect_or_member(self):
        (self.d / "overlay").write_text((self.d / "overlay").read_text() + "\n[mmdvmhost:Modem]\nProtocol=uart\n")
        self.refused("already the upstream value")
        shutil.copy(DEFAULTS / "overlay", self.d / "overlay")
        (self.d / "overlay").write_text((self.d / "overlay").read_text() + "\n[nosuch:General]\nDaemon=1\n")
        self.refused("SOURCES does not have")

    def test_layout_checks(self):
        base = (DEFAULTS / "overlay").read_text()
        (self.d / "overlay").write_text(base.replace("[mmdvmhost:Log]\n# path\nFilePath=@GOSPOT_LOG_DIR@", "[mmdvmhost:Log]\nFilePath=/tmp"))
        self.refused("[Log] FilePath=/tmp")
        (self.d / "overlay").write_text(base.replace("[mmdvmhost:General]\n# identity\nCallsign=NOCALL", "[mmdvmhost:General]\nCallsign=G4XYZ"))
        self.refused("only NOCALL may ship")
        (self.d / "overlay").write_text(base.replace("FilePath=@GOSPOT_LOG_DIR@\nFileLevel=1", "FilePath=@GOSPOT_LOG_DIR@"))
        self.refused("[Log] FileLevel=None")


if __name__ == "__main__":
    unittest.main()
