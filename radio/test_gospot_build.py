"""radio/build-radio.sh and radio/build-dstar.sh: every radio program comes
from an upstream source pinned in gospot.conf, the build stamp follows the
pins, and build-deb installs exactly the programs build-radio.sh builds."""
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
SETTINGS = HERE.parent / "dashboard" / "gospot.conf"


def settings():
    out = {}
    for line in SETTINGS.read_text().splitlines():
        if "=" in line and not line.startswith("#"):
            k, v = line.split("=", 1)
            out[k] = v
    return out


def bash_array(path, name):
    m = re.search(r"^%s=\((.*?)\)" % name, path.read_text(), re.S | re.M)
    assert m, f"{path.name} has no {name}=(...)"
    return m.group(1).split()


class Build(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        (root / "radio").mkdir()
        (root / "dashboard").mkdir()
        for script in ("build-radio.sh", "build-dstar.sh"):
            shutil.copy2(HERE / script, root / "radio" / script)
        self.conf = root / "dashboard" / "gospot.conf"
        shutil.copy2(SETTINGS, self.conf)
        self.root = root

    def tearDown(self):
        self.tmp.cleanup()

    def stamp(self, script, suite="bookworm"):
        return subprocess.run([str(self.root / "radio" / script), "--stamp", suite], capture_output=True, text=True)

    def set_conf(self, key, value):
        text = self.conf.read_text()
        new, n = re.subn(r"^%s=.*$" % key, f"{key}={value}", text, flags=re.M)
        self.assertEqual(n, 1, key)
        self.conf.write_text(new)

    def test_every_source_is_pinned_to_a_commit(self):
        s = settings()
        repos = {k[len("RADIO_SRC_"):-len("_REPO")] for k in s if k.startswith("RADIO_SRC_") and k.endswith("_REPO")}
        revs = {k[len("RADIO_SRC_"):-len("_REV")] for k in s if k.startswith("RADIO_SRC_") and k.endswith("_REV")}
        self.assertEqual(repos, revs)
        for name in repos:
            self.assertRegex(s[f"RADIO_SRC_{name}_REPO"], r"^https://github\.com/[\w.-]+/[\w.-]+\.git$")
            self.assertRegex(s[f"RADIO_SRC_{name}_REV"], r"^[0-9a-f]{40}$")
            self.assertNotRegex(s[f"RADIO_SRC_{name}_REPO"].lower(), r"pi-?star")
        # build-radio.sh and build-dstar.sh use every pinned source between them.
        used = set(bash_array(HERE / "build-radio.sh", "sources")) | {"IRCDDBGATEWAY", "DSTARREPEATER"}
        self.assertEqual(used, repos)
        self.assertIn("RADIO_SRC_IRCDDBGATEWAY_REV", (HERE / "build-dstar.sh").read_text())
        self.assertIn("RADIO_SRC_DSTARREPEATER_REV", (HERE / "build-dstar.sh").read_text())

    def test_stamp_follows_suite_and_pins(self):
        for script, key in (("build-radio.sh", "RADIO_SRC_MMDVMHOST_REV"), ("build-dstar.sh", "RADIO_SRC_IRCDDBGATEWAY_REV")):
            first = self.stamp(script)
            self.assertEqual(first.returncode, 0, first.stderr)
            self.assertRegex(first.stdout.strip(), r"^[0-9a-f]{64}$")
            self.assertEqual(self.stamp(script).stdout, first.stdout)
            self.assertNotEqual(self.stamp(script, "trixie").stdout, first.stdout)
            self.set_conf(key, "0" * 40)
            changed = self.stamp(script)
            self.assertEqual(changed.returncode, 0, changed.stderr)
            self.assertNotEqual(changed.stdout, first.stdout)

    def test_stamp_does_not_depend_on_the_working_directory(self):
        # CI runs "radio/build-radio.sh --stamp" from the repository root,
        # build-deb runs "./build-radio.sh" from radio/.
        for script in ("build-radio.sh", "build-dstar.sh"):
            runs = [subprocess.run([f"radio/{script}", "--stamp", "trixie"], cwd=self.root, capture_output=True, text=True),
                    subprocess.run([f"./{script}", "--stamp", "trixie"], cwd=self.root / "radio", capture_output=True, text=True)]
            for r in runs:
                self.assertEqual(r.returncode, 0, r.stderr)
                self.assertEqual(r.stderr, "")
            self.assertEqual(runs[0].stdout, runs[1].stdout)

    def test_refuses_unpinned_sources_and_unknown_suites(self):
        self.set_conf("RADIO_SRC_DMRGATEWAY_REV", "master")
        r = self.stamp("build-radio.sh")
        self.assertEqual(r.returncode, 1)
        self.assertIn("RADIO_SRC_DMRGATEWAY_REV", r.stderr)
        self.set_conf("RADIO_SRC_DSTARREPEATER_REV", "HEAD")
        self.assertEqual(self.stamp("build-dstar.sh").returncode, 1)
        for script in ("build-radio.sh", "build-dstar.sh"):
            self.assertEqual(self.stamp(script, "bullseye").returncode, 2)

    def test_build_deb_installs_exactly_the_built_programs(self):
        built = bash_array(HERE / "build-radio.sh", "programs")
        shipped = bash_array(HERE / "build-deb", "binaries")
        self.assertEqual(sorted(built), sorted(shipped))
        self.assertEqual(len(set(built)), len(built))
        deb = (HERE / "build-deb").read_text()
        # Nothing but the firmware and platformDetect.sh is taken from the
        # Pi-Star binary tree; the default configurations come from
        # radio/defaults (gospot-defaults).
        uses = set(re.findall(r'\$bin_src/([\w.]+)', deb))
        self.assertEqual(uses, {"platformDetect.sh", "firmware"})
        self.assertNotIn("config_clean", deb)
        self.assertIn('./gospot-defaults "$settings_dir/gospot.conf" defaults "$p$RADIO_DEFAULTS_ZIP"', deb)


if __name__ == "__main__":
    unittest.main()
