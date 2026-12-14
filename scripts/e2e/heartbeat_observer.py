#!/usr/bin/env python3
"""Independent TLS heartbeat fixture, running on a different disposable server."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import ssl
import sys
import threading
import time

root = Path(sys.argv[1])
state = {'count': 0, 'last_monotonic': None, 'condition': 'unarmed', 'incidents': []}
lock = threading.Lock()


def watchdog():
    while True:
        with lock:
            last = state['last_monotonic']
            if last is not None and time.monotonic()-last >= 30 and state['condition'] != 'missing':
                state['condition'] = 'missing'
                state['incidents'].append({'started': time.monotonic(), 'recovered': None})
        time.sleep(.1)


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        with lock:
            if self.path == '/heartbeat/E2E_HEARTBEAT_SECRET':
                if state['condition'] == 'missing':
                    state['incidents'][-1]['recovered'] = time.monotonic()
                state.update(count=state['count']+1, last_monotonic=time.monotonic(), condition='ok')
            elif self.path != '/status':
                self.send_error(404); return
            body = json.dumps(state).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)


server = ThreadingHTTPServer(('0.0.0.0', 18443), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(root/'cert.pem', root/'key.pem')
server.socket = context.wrap_socket(server.socket, server_side=True)
threading.Thread(target=watchdog, daemon=True).start()
server.serve_forever()
