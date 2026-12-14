#!/usr/bin/env python3
"""Hold a real archive export at pipe backpressure, then verify its exact bytes."""
import base64
import fcntl
import hashlib
import json
from pathlib import Path
import struct
import subprocess
import sys
import time

root, executable, archive, backup = sys.argv[1:]
root = Path(root)
nonce = 'n-' + 'e' * 32
process = subprocess.Popen([executable, 'backup-worker', '__export', '--local', '--archive', archive,
                            '--backup', backup, '--nonce', nonce], stdout=subprocess.PIPE, stderr=subprocess.PIPE, bufsize=0)
try:
    fcntl.fcntl(process.stdout, fcntl.F_SETPIPE_SZ, 4096)
    prefix = process.stdout.read(8)
    assert prefix == b'DPLAR001', prefix
    time.sleep(.2)
    assert process.poll() is None, 'export too small to hold its read lease'
    (root / 'ready').write_text(str(process.pid))
    deadline = time.monotonic() + 120
    while not (root / 'release').exists():
        assert time.monotonic() < deadline, 'reader release deadline exceeded'
        assert process.poll() is None, 'export died while blocked'
        time.sleep(.1)
    rest, error = process.communicate(timeout=30)
    assert process.returncode == 0, error
    wire = prefix + rest
    n = struct.unpack('>I', wire[8:12])[0]
    header_bytes = wire[12:12+n]
    header = json.loads(header_bytes)
    receipt_bytes = base64.b64decode(header['receipt'])
    receipt = json.loads(receipt_bytes)
    assert header['nonce'] == nonce and receipt['backup_id'] == backup
    size = receipt['header']['size']
    data = wire[12+n:12+n+size]
    footer_start = 12+n+size
    footer_size = struct.unpack('>I', wire[footer_start:footer_start+4])[0]
    assert len(wire) == footer_start + 4 + footer_size
    footer = json.loads(wire[footer_start+4:])
    assert footer['complete'] and footer['sha256'] == receipt['header']['sha256'] == hashlib.sha256(data).hexdigest()
    assert footer['header_sha256'] == hashlib.sha256(header_bytes).hexdigest()
    (root / 'database.db').write_bytes(data)
    (root / 'receipt.json').write_bytes(receipt_bytes)
    (root / 'complete').write_text(backup)
finally:
    if process.poll() is None:
        process.kill()
    process.wait(timeout=10)
