"""Minimal Chromium DevTools pipe client; no browser profile or pip dependency."""
import json
import os
from pathlib import Path
import select
import subprocess
import time


class Browser:
    def __init__(self, executable, directory):
        self.buffer = b""
        self.sequence = 0
        self.session = None
        self.log = (Path(directory) / "browser.log").open("w")
        self.process = subprocess.Popen([
            "bash", "-c", 'exec 3<&0 4>&1 1>/dev/null; exec "$@"', "browser-pipe",
            executable, "--headless", "--remote-debugging-pipe", "--no-first-run",
            "--no-default-browser-check", "--disable-background-networking",
            "--disable-component-update", "--disable-sync", "--disable-extensions",
            "--disable-dev-shm-usage", "--user-data-dir=" + str(Path(directory) / "browser-profile"),
        ], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=self.log)
        try:
            target = self.call("Target.createTarget", {"url": "about:blank"})["targetId"]
            self.session = self.call("Target.attachToTarget", {"targetId": target, "flatten": True})["sessionId"]
        except BaseException:
            self.close()
            raise

    def call(self, method, params=None):
        self.sequence += 1
        message = {"id": self.sequence, "method": method, "params": params or {}}
        if self.session:
            message["sessionId"] = self.session
        self.process.stdin.write(json.dumps(message).encode() + b"\0")
        self.process.stdin.flush()
        deadline = time.monotonic() + 30
        while time.monotonic() < deadline:
            if b"\0" not in self.buffer:
                if not select.select([self.process.stdout], [], [], max(0, deadline - time.monotonic()))[0]:
                    break
                data = os.read(self.process.stdout.fileno(), 65536)
                if not data:
                    raise RuntimeError("Chromium exited; inspect browser.log")
                self.buffer += data
                continue
            raw, self.buffer = self.buffer.split(b"\0", 1)
            result = json.loads(raw)
            if result.get("id") == self.sequence:
                if "error" in result:
                    raise RuntimeError(result["error"])
                return result.get("result", {})
        raise TimeoutError("Chromium command timed out: " + method)

    def evaluate(self, expression):
        result = self.call("Runtime.evaluate", {"expression": expression, "returnByValue": True, "awaitPromise": True})
        if "exceptionDetails" in result:
            raise AssertionError(result["exceptionDetails"])
        return result["result"].get("value")

    def wait(self, expression):
        self.evaluate("""new Promise((resolve,reject)=>{const until=Date.now()+20000;
const check=()=>{if (EXPRESSION) resolve(true); else if(Date.now()>until) reject(Error('Browser assertion timed out')); else setTimeout(check,100)}; check()})""".replace("EXPRESSION", expression))

    def close(self):
        if self.process.poll() is None:
            self.process.terminate()
            try:
                self.process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait(timeout=5)
        self.process.stdin.close()
        self.process.stdout.close()
        self.log.close()
