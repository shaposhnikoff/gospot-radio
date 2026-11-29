"""Test-only stand-in for the GoSpot apt repository inside the isolated QA container.

Serves the files under --root (by their full URL path, so the repository is
--root/<path of APT_REPO_URL>/dists/...) at the host and port of APT_REPO_URL from
the stand's copy of gospot.conf (plain HTTP on the loopback; the update check
trusts the InRelease signature, not the transport). Every request is appended
to a JSON-lines log with its path and User-Agent.
"""
import argparse
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit


def settings(path):
    out = {}
    for line in Path(path).read_text().splitlines():
        if line and not line.startswith("#") and "=" in line:
            key, _, value = line.partition("=")
            out[key] = value
    return out


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--settings", required=True)
    parser.add_argument("--root", type=Path, required=True)
    parser.add_argument("--log", type=Path, required=True)
    args = parser.parse_args()
    url = urlsplit(settings(args.settings)["APT_REPO_URL"])
    assert url.scheme == "http" and url.hostname == "127.0.0.1", url
    prefix = url.path.rstrip("/") + "/"
    lock = threading.Lock()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def do_GET(self):
            with lock, args.log.open("a") as log:
                log.write(json.dumps({"path": self.path, "agent": self.headers.get("User-Agent", "")}) + "\n")
            rel = self.path.lstrip("/") if self.path.startswith(prefix) else None
            target = (args.root / rel).resolve() if rel and ".." not in rel.split("/") else None
            if target is None or not target.is_file() or args.root.resolve() not in target.parents:
                self.send_error(404)
                return
            body = target.read_bytes()
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    ThreadingHTTPServer(("127.0.0.1", url.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
