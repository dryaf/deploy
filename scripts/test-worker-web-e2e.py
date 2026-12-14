#!/usr/bin/env python3
"""Run production dashboard assets in Chromium with explicit synthetic views.

This fast B+F profile covers rendering boundaries; the server/collector/SSH path
is covered separately by test-worker-e2e.py --browser.
"""
import argparse
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import shutil
import sys
import tempfile
import threading

from e2e.browser import Browser
from e2e.catalog import CatalogScenarios

ROOT = Path(__file__).resolve().parents[1]


class Fixture(CatalogScenarios):
    def __init__(self):
        self.results = []

    def record(self, name, **details):
        self.results.append({"name": name, "status": "passed", **details})
        print("PASS " + name, flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--browser", required=True)
    args = parser.parse_args()
    if sys.flags.optimize:
        parser.error("Python optimization disables assertions")
    if not shutil.which(args.browser):
        parser.error("Chromium executable not found")
    parent = ROOT / "dist/e2e"
    parent.mkdir(parents=True, exist_ok=True)
    (parent / "go.mod").write_text("module deploy-e2e-evidence\n")
    directory = Path(tempfile.mkdtemp(prefix="web-", dir=parent))
    print("Browser evidence: " + str(directory), flush=True)

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_GET(self):
            if self.path == "/api/overview":
                now = datetime.now(timezone.utc)
                stamp, until = now.isoformat(), (now + timedelta(minutes=5)).isoformat()
                common = {"condition": "ok", "observed_at": stamp, "valid_until": until}
                body = json.dumps({"version": 1, "collected_at": stamp, "name": "Synthetic browser fixture",
                    "workers": [{**common, "name": kind, "state": "active", "service": "active"} for kind in ("backup-worker", "monitor-worker", "notification-worker")],
                    "servers": [{**common, "name": "fixture", "cpu": 15, "memory": 20, "disk": 30}],
                    "backups": [{**common, "application": "todo", "server": "fixture", "last_success": stamp}],
                    "incidents": [{**common, "subject": "fixture/service", "reason": "healthy"}],
                    "delivery": [{"producer": "fixture", "provider": "telegram", "state": "accepted", "at": stamp}]}).encode()
                mime = "application/json"
            elif self.path in ("/", "/app.js", "/app.css"):
                filename, mime = {"/": ("index.html", "text/html"), "/app.js": ("app.js", "text/javascript"), "/app.css": ("app.css", "text/css")}[self.path]
                body = (ROOT / "internal/workerweb/assets" / filename).read_bytes()
            else:
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", mime + "; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(body)

    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    fixture = Fixture()
    browser = None
    status = "failed"
    try:
        browser = Browser(args.browser, directory)
        browser.call("Page.navigate", {"url": "http://127.0.0.1:" + str(server.server_port)})
        browser.wait("document.getElementById('connection')?.textContent === 'View connected'")
        fixture.browser_catalog(browser)
        status = "passed"
    finally:
        if browser:
            try:
                (directory / "page.html").write_text(browser.evaluate("document.documentElement.outerHTML"))
            except Exception:
                pass  # A dead browser must not hide the assertion or cleanup.
            finally:
                browser.close()
        server.shutdown()
        server.server_close()
        thread.join(timeout=5)
        # Even responsive/keyboard variants use synthetic backend data here.
        for result in fixture.results:
            result["profile"] = "B+F"
        (directory / "results.json").write_text(json.dumps({"status": status, "profile": "B+F", "results": fixture.results}, indent=2) + "\n")


if __name__ == "__main__":
    main()
