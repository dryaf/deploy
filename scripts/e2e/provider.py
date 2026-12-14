#!/usr/bin/env python3
"""Local HTTPS Telegram-compatible sink. Synthetic credentials and data only."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import ssl
import socket
import time
import threading

ROOT = Path("/var/lib/deploy-e2e-provider")
SEND_LOCK = threading.Lock()
(ROOT/"receipts.jsonl").touch(exist_ok=True)
with (ROOT/"receipts.jsonl").open() as stream:
    NEXT_MESSAGE_ID = sum(1 for _ in stream)+1


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.headers.get("Host") != "checks.e2e.test" or self.path.removesuffix("/fail") not in ("/backup", "/delivery"):
            self.send_error(404)
            return
        self.send_response(204)
        self.end_headers()

    def do_POST(self):
        global NEXT_MESSAGE_ID
        size = int(self.headers.get("Content-Length", "0"))
        if size <= 0 or size > 16384:
            self.send_error(400)
            return
        body = json.loads(self.rfile.read(size))
        method = self.path.removeprefix("/bot123456:e2eFixture/")
        if self.path.startswith("/bot123456:e2eFixture/") and method in ("getMe", "getWebhookInfo", "getUpdates"):
            if method == "getMe":
                value = {"id":123456, "is_bot":True, "username":"FixtureBot"}
            elif method == "getWebhookInfo":
                value = {"url":""}
            else:
                offset = int(body.get("offset",0))
                with (ROOT/"intake.jsonl").open("a") as stream:
                    stream.write(json.dumps({"offset":offset,"monotonic_ns":time.monotonic_ns()})+"\n")
                path = ROOT/"updates.json"
                updates = json.loads(path.read_text()) if path.exists() else []
                value = [update for update in updates if update["update_id"]>=offset][:16]
                if not value:
                    time.sleep(.25)
            result = json.dumps({"ok":True,"result":value}).encode()
            self.send_response(200)
            self.send_header("Content-Type","application/json")
            self.send_header("Content-Length",str(len(result)))
            self.end_headers()
            self.wfile.write(result)
            return
        if self.path != "/bot123456:e2eFixture/sendMessage" or body.get("chat_id") != "7654321" or not body.get("text"):
            self.send_error(403)
            return
        mode = (ROOT / "mode").read_text().strip() if (ROOT / "mode").exists() else "ok"
        with SEND_LOCK:
            receipts = ROOT/"receipts.jsonl"
            message_id = NEXT_MESSAGE_ID
            NEXT_MESSAGE_ID += 1
            with receipts.open("a") as stream:
                stream.write(json.dumps({"method": "sendMessage", "payload": body, "outcome": "accepted" if mode == "ok" else mode, "message_id":message_id, "monotonic_ns": time.monotonic_ns()}) + "\n")
        if mode == "lost-reply":
            self.connection.shutdown(socket.SHUT_RDWR)
            self.connection.close()
            return
        if mode == "hold-reply":
            # The sink has durably observed this request, but the production
            # gateway has not received its acceptance. The driver kills that
            # gateway process at this boundary before releasing the response.
            deadline = time.monotonic()+120
            while not (ROOT/"release-held").exists() and time.monotonic()<deadline:
                time.sleep(.05)
        if mode in ("429", "500", "401"):
            result = json.dumps({"ok": False, "parameters": {"retry_after": 8}}).encode()
            self.send_response(int(mode))
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(result)))
            self.end_headers()
            self.wfile.write(result)
            return
        message = {"message_id":message_id, "chat":{"id":int(body["chat_id"])},
                   "from":{"id":123456,"is_bot":True}}
        if "message_thread_id" in body:
            message["message_thread_id"] = int(body["message_thread_id"])
        result = b'{"ok":' if mode == "truncated-reply" else json.dumps({"ok": True, "result": message}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(result)))
        self.end_headers()
        self.wfile.write(result)


server = ThreadingHTTPServer(("127.0.0.1", 443), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain(ROOT / "cert.pem", ROOT / "key.pem")
server.socket = context.wrap_socket(server.socket, server_side=True)
server.serve_forever()
