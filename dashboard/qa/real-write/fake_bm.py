"""Test-only stand-in for the BrandMeister API v2 inside the isolated QA container.

Listens on the host and port of BM_API_URL (HTTPS) from the stand's copy of
gospot.conf and serves what the BrandMeister page uses:

  GET    <url>device/<id>/profile                 public, no key
  POST   <url>device/<id>/talkgroup/              {"slot": "...", "group": "..."}
  DELETE <url>device/<id>/talkgroup/<slot>/<group>

Changes need "Authorization: Bearer <test key>"; the expected key is read on
each request from --expect (a root-only file the QA script writes), so the
script can store a wrong key in BM_API_KEY_FILE. When --fail exists, changes
answer with the HTTP status written in it. Every request is appended to a
JSON-lines log with the method, path, body and whether Authorization was the
test key ("key"), something else ("other") or absent (""); never its value.
"""
import argparse
import json
import re
import ssl
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlsplit

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--settings", required=True)
parser.add_argument("--cert", required=True)
parser.add_argument("--key", required=True)
parser.add_argument("--log", required=True)
parser.add_argument("--expect", required=True, help="file holding the test API key")
parser.add_argument("--fail", required=True, help="file holding an HTTP status for changes, when present")
args = parser.parse_args()

settings = {}
with open(args.settings, encoding="utf-8") as f:
    for line in f:
        line = line.strip()
        if line and not line.startswith("#"):
            k, _, v = line.partition("=")
            settings[k] = v
api = urlsplit(settings["BM_API_URL"])
assert api.scheme == "https" and api.hostname == "127.0.0.1" and api.path.endswith("/"), api

lock = threading.Lock()
# The stand peer is simplex: BrandMeister reports its subscriptions on slot 0.
static = [{"talkgroup": "91", "slot": "0", "repeaterid": "234123401"}]
dynamic = [{"talkgroup": "9990", "slot": "0"}]


def read(path):
    try:
        with open(path, encoding="utf-8") as f:
            return f.read().strip()
    except OSError:
        return ""


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def reply(self, status, body):
        data = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def handle_any(self):
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length).decode() if length else ""
        auth = self.headers.get("Authorization")
        expected = read(args.expect)
        auth = "" if auth is None else ("key" if expected and auth == "Bearer " + expected else "other")
        with lock, open(args.log, "a", encoding="utf-8") as log:
            print(json.dumps({"method": self.command, "path": self.path, "body": body, "auth": auth}), file=log)
        base = re.escape(api.path) + r"device/([0-9]+)/"
        if self.command == "GET" and re.fullmatch(base + "profile", self.path):
            with lock:
                return self.reply(200, {"autoStatic": None, "blockedGroups": [], "clusters": [], "timedSubscriptions": [],
                                        "staticSubscriptions": static, "dynamicSubscriptions": dynamic})
        add = re.fullmatch(base + "talkgroup/", self.path)
        drop = re.fullmatch(base + r"talkgroup/([0-9]+)/([0-9]+)", self.path)
        if not ((self.command == "POST" and add) or (self.command == "DELETE" and drop)):
            return self.reply(404, {"message": "not found"})
        if auth != "key":
            return self.reply(401, {"message": "Unauthenticated."})
        fail = read(args.fail)
        if fail:
            return self.reply(int(fail), {"message": "unavailable"})
        if add:
            try:
                req = json.loads(body)
                slot, group = str(int(req["slot"])), str(int(req["group"]))
            except (ValueError, KeyError, TypeError):
                return self.reply(422, {"message": "invalid"})
            peer = add.group(1)
        else:
            peer, slot, group = drop.groups()
        with lock:
            static[:] = [s for s in static if (s["slot"], s["talkgroup"]) != (slot, group)]
            if add:
                static.append({"talkgroup": group, "slot": slot, "repeaterid": peer})
        return self.reply(200, {})

    do_GET = do_POST = do_DELETE = handle_any


server = ThreadingHTTPServer(("127.0.0.1", api.port), Handler)
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(args.cert, args.key)
server.socket = ctx.wrap_socket(server.socket, server_side=True)
server.serve_forever()
