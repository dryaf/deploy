#!/usr/bin/env python3
"""Controlled HTTP observations; never a replacement for the monitor itself."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit

root = Path(sys.argv[1])


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_HEAD(self):
        self.respond(False)

    def do_GET(self):
        self.respond(True)

    def respond(self, body):
        with (root / 'requests.jsonl').open('a') as stream:
            stream.write(json.dumps({'method': self.command, 'path': self.path}) + '\n')
        path = urlsplit(self.path).path
        if path == '/hold':
            (root / 'entered').touch()
            deadline = time.monotonic() + 60
            while not (root / 'release').exists() and time.monotonic() < deadline:
                time.sleep(.1)
        if path == '/slow':
            time.sleep(5)
        if path == '/disconnect':
            self.close_connection = True
            return
        status = {'/failure': 503, '/redirect': 302, '/custom': 418}.get(path, 200)
        if path == '/authenticated':
            status = 200 if self.headers.get('Authorization') == (root / 'expected-auth').read_text() else 401
        self.send_response(status)
        if status == 302:
            self.send_header('Location', '/must-never-follow')
        self.end_headers()
        if body:
            try:
                self.wfile.write(b'E2E_PRIVATE_RESPONSE_BODY_CANARY')
            except (BrokenPipeError, ConnectionResetError):
                pass


ThreadingHTTPServer(('0.0.0.0', 18083), Handler).serve_forever()
