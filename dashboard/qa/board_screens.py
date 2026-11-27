#!/usr/bin/env python3
"""Documentation screenshots from the live pilot board (DEPLOY_HOST).

Opens SSH tunnels to the board's operator (OPERATOR_PORT) and management
(MANAGEMENT_PORT) listeners on its loopback, pins the board's management TLS
key, and drives headless Chromium through pages that only read: the
dashboard, /kiosk, the classic admin page with the Hoseline player, Live
Logs, Configuration, Expert, Backup/Restore and Power. Nothing is clicked or
saved. The admin password is read over SSH into memory and never printed.
Pages that show secrets (Wi-Fi, API keys, the password form) are not taken.

  python3 qa/board_screens.py --out ../docs/screenshots
"""

import argparse
import base64
import hashlib
from pathlib import Path
import re
import socket
import subprocess
import sys
import time
from urllib.parse import quote

sys.path.insert(0, str(Path(__file__).resolve().parent))
from smoke import browser, wait  # noqa: E402

ROOT = Path(__file__).resolve().parents[1]
DESKTOP, MOBILE = (1366, 900), (390, 844)


def settings():
    out = {}
    for line in (ROOT / "gospot.conf").read_text().splitlines():
        if re.match(r"[A-Z0-9_]+=", line):
            k, v = line.split("=", 1)
            out[k] = v
    return out


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", type=Path, required=True)
    args = ap.parse_args()
    args.out.mkdir(parents=True, exist_ok=True)
    conf = settings()
    host = conf["DEPLOY_HOST"]
    ssh = ["ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", host]
    if subprocess.run(ssh + ["hostname -s"], capture_output=True, text=True, check=True).stdout.strip() != host:
        raise SystemExit(f"{host} answers with another hostname")
    cert = subprocess.run(ssh + [f"cat {conf['WIZARD_CONFIG_DIR']}/tls-cert.pem"], capture_output=True, check=True).stdout
    der = subprocess.run(["openssl", "x509", "-pubkey", "-noout"], input=cert, capture_output=True, check=True).stdout
    der = subprocess.run(["openssl", "pkey", "-pubin", "-outform", "der"], input=der, capture_output=True, check=True).stdout
    pin = base64.b64encode(hashlib.sha256(der).digest()).decode()
    password = subprocess.run(ssh + [f"sudo -n cat {conf['WIZARD_CONFIG_DIR']}/admin-password"],
                              capture_output=True, text=True, check=True).stdout.rstrip("\r\n")
    if not password:
        raise SystemExit("empty admin password")

    op_port, admin_port = free_port(), free_port()
    tunnel = subprocess.Popen(ssh[:-1] + ["-N", "-o", "ExitOnForwardFailure=yes",
                                          "-L", f"{op_port}:127.0.0.1:{conf['OPERATOR_PORT']}",
                                          "-L", f"{admin_port}:127.0.0.1:{conf['MANAGEMENT_PORT']}", host])
    try:
        def up():
            try:
                socket.create_connection(("127.0.0.1", admin_port), timeout=1).close()
                return True
            except OSError:
                return False
        wait("SSH tunnel", up, timeout=20)
        op = f"http://127.0.0.1:{op_port}"
        admin = f"https://127.0.0.1:{admin_port}"
        with browser(target_origin=admin, tls_pin=pin) as command:
            def cdp(cmd, **params):
                return command("/goog/cdp/execute", {"cmd": cmd, "params": params})

            def js(script):
                return command("/execute/sync", {"script": script, "args": []})

            def shot(name, url, ready, size=DESKTOP, element=None):
                cdp("Emulation.setDeviceMetricsOverride", width=size[0], height=size[1],
                    deviceScaleFactor=1, mobile=size[0] < 500)
                command("/url", {"url": url})
                wait(f"{name}: page content", lambda: js(f"return !!document.querySelector({ready!r})"), timeout=30)
                time.sleep(3)  # one or two polls of live data
                # Belt and braces: a field that may hold a secret is blanked
                # in the page before the picture (nothing is submitted).
                js("for (const i of document.querySelectorAll('input')) {"
                   " if (i.type === 'password' || /pass|key|token|psk|secret/i.test(i.name + ' ' + i.id + ' '"
                   " + (i.getAttribute('aria-label') ?? ''))) { i.type = 'password'; i.value = 'xxxxxxxx'; } }")
                params = {"format": "png", "captureBeyondViewport": True}
                if element:
                    r = js(f"const r = document.querySelector({element!r}).getBoundingClientRect();"
                           "return [r.x + scrollX, r.y + scrollY, r.width, r.height]")
                    params["clip"] = {"x": r[0], "y": r[1], "width": r[2], "height": r[3], "scale": 1}
                else:
                    h = js("return Math.min(document.documentElement.scrollHeight, 2400)")
                    params["clip"] = {"x": 0, "y": 0, "width": size[0], "height": h, "scale": 1}
                data = base64.b64decode(cdp("Page.captureScreenshot", **params)["data"])
                (args.out / f"{name}.png").write_bytes(data)
                print(f"saved {name}.png ({len(data) // 1024} KiB)", flush=True)

            shot("dashboard", op + "/", "#localTxs")
            shot("dashboard-mobile", op + "/", "#localTxs", size=MOBILE)
            shot("kiosk", op + "/kiosk", "body *", size=(1280, 720))
            # Management: Basic auth as a header for every request, and once
            # through the URL so the browser has it for the first page.
            token = base64.b64encode(f"gospot:{password}".encode()).decode()
            cdp("Network.enable")
            cdp("Network.setExtraHTTPHeaders", headers={"Authorization": "Basic " + token})
            command("/url", {"url": admin.replace("://", f"://gospot:{quote(password, safe='')}@", 1) + "/manage/"})
            del password, token
            shot("admin", admin + "/manage/", "#localTxs")
            shot("hoseline", admin + "/manage/", "select[name=hoselineTalkgroup] option", element="#hoseline")
            shot("live-logs", admin + "/manage/#logs", "#tail")
            shot("configuration", admin + "/manage/#configuration", "input[type=button]")
            shot("expert", admin + "/manage/#expert", "h2")
            shot("backup-restore", admin + "/manage/#backup", "button.icon")
            shot("power", admin + "/manage/#power", "button.icon")
    finally:
        tunnel.terminate()
        tunnel.wait(timeout=10)


if __name__ == "__main__":
    main()
