#!/usr/bin/env python3
"""Disposable SSH forced-command fault injector; never installed by Deploy.

Uses a real production helper and snapshot. This fixture changes the response
stream after source capture; it does not manufacture successful snapshots.
"""
import json
import hashlib
from pathlib import Path
import shlex
import struct
import subprocess
import sys
import time

HOME = Path("/home/podman")
request = sys.stdin.buffer.read()
command = shlex.split(json.loads((HOME / "e2e-source-command.json").read_text()))
mode = (HOME / "e2e-transfer-mode").read_text()
delayed = False
if mode in ('retired-before-capture', 'scheduled-overlap'):
    n = struct.unpack('>I', request[:4])[0]
    assert len(request) == n+4
    parsed = json.loads(request[4:])
    if parsed['operation'] == 'snapshot':
        delayed = True
        (HOME/'e2e-transfer-observed').write_text(json.dumps({'mode':mode, 'attempt':parsed['attempt']}))
        deadline = time.monotonic()+(180 if mode == 'scheduled-overlap' else 20)
        while not (HOME/'e2e-transfer-release').exists():
            assert time.monotonic() < deadline
            time.sleep(.05)
result = subprocess.run(command, input=request, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=120)
sys.stderr.buffer.write(result.stderr)
body = result.stdout
if delayed:
    (HOME/'e2e-transfer-result').write_text(json.dumps({'exit_code':result.returncode, 'bytes':len(body)}))
    sys.stdout.buffer.write(body)
    sys.exit(result.returncode)
if result.returncode == 0 and body.startswith(b"DPLBK001"):
    header_size = struct.unpack(">I", body[8:12])[0]
    start = 12 + header_size
    header = json.loads(body[12:start])
    end = start + header["size"]
    assert len(body) > end and header["size"] >= 512
    original_size = len(body)
    if mode == "header":
        body = body[:start]
    elif mode == "mid-payload":
        body = body[:start + header["size"] // 2]
    elif mode == "first-byte":
        body = body[:start + 1]
    elif mode == "last-byte":
        body = body[:end - 1]
    elif mode == "missing-footer":
        body = body[:end]
    elif mode == "wrong-checksum":
        body = body[:start + 100] + bytes([body[start + 100] ^ 255]) + body[start + 101:]
    elif mode == "trailing-bytes":
        body += b"unexpected trailing bytes"
    elif mode.startswith("foreign-"):
        field = mode.removeprefix("foreign-")
        header['attempt'][field] = {
            'source_id': 's-' + 'f' * 32, 'run_id': 'r-' + 'f' * 32,
            'nonce': 'n-' + 'f' * 32, 'generation': 'g-' + 'f' * 32,
            'service': 'unrelated-e2e-service',
        }[field]
        encoded = json.dumps(header, separators=(',', ':')).encode()
        # Keep both payload checksum and footer internally consistent: the
        # receiver must reject the foreign request identity itself.
        footer = json.loads(body[end + 4:])
        footer['header_sha256'] = hashlib.sha256(encoded).hexdigest()
        footer = json.dumps(footer, separators=(',', ':')).encode()
        body = body[:8] + struct.pack('>I', len(encoded)) + encoded + body[start:end] + struct.pack('>I', len(footer)) + footer
    elif mode == "slow-trickle":
        (HOME / "e2e-transfer-observed").write_text(json.dumps({"mode": mode, "original_bytes": original_size, "started_ns": time.monotonic_ns()}))
        sys.stdout.buffer.write(body[:start])
        sys.stdout.buffer.flush()
        # Every second delivers data, but the total transfer budget must still
        # expire. Never retain an unbounded fixture if the receiver is broken.
        for byte in body[start:start + 45]:
            time.sleep(1)
            sys.stdout.buffer.write(bytes([byte]))
            sys.stdout.buffer.flush()
        sys.exit(0)
    else:
        raise RuntimeError("unknown transfer fault")
    (HOME / "e2e-transfer-observed").write_text(json.dumps({"mode": mode, "original_bytes": original_size, "sent_bytes": len(body)}))
sys.stdout.buffer.write(body)
# Deliberately retain success exit status: a clean SSH exit must not turn a
# truncated or malformed snapshot into a valid backup.
sys.exit(result.returncode)
