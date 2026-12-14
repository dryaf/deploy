#!/usr/bin/env python3
"""Disposable administrator SSH export fault; the real archive/helper are intact."""
import base64
import hashlib
import json
import os
from pathlib import Path
import struct
import shlex
import subprocess
import sys
import time

root = Path('/home/podman/operator/restore-wire')
original = os.environ['SSH_ORIGINAL_COMMAND']
arguments = shlex.split(original)
if 'backup-worker' not in arguments or arguments[arguments.index('backup-worker')+1:][:1] != ['__export']:
    os.execv('/bin/bash', ['bash', '-c', original])
result = subprocess.run(['bash', '-c', original], capture_output=True, timeout=30)
sys.stderr.buffer.write(result.stderr)
if result.returncode:
    sys.stdout.buffer.write(result.stdout)
    sys.exit(result.returncode)
wire = result.stdout
assert wire[:8] == b'DPLAR001'
n = struct.unpack('>I', wire[8:12])[0]
start = 12+n
header = json.loads(wire[12:start])
receipt = json.loads(base64.b64decode(header['receipt']))
end = start + receipt['header']['size']
assert end < len(wire)
mode = (root / 'mode').read_text()
if mode in ('header-only', 'stall-after-header'):
    wire = wire[:start]
elif mode in ('mid-payload', 'stall-mid-payload'):
    wire = wire[:start + receipt['header']['size']//2]
elif mode == 'missing-footer':
    wire = wire[:end]
elif mode == 'damaged-payload':
    wire = wire[:start+100] + bytes([wire[start+100]^255]) + wire[start+101:]
elif mode == 'trailing-bytes':
    wire += b'unexpected trailing archive bytes'
elif mode == 'foreign-nonce':
    header['nonce'] = 'n-' + 'f'*32
    encoded = json.dumps(header,separators=(',',':')).encode()
    footer = json.loads(wire[end+4:])
    footer['header_sha256'] = hashlib.sha256(encoded).hexdigest()
    footer = json.dumps(footer,separators=(',',':')).encode()
    wire = wire[:8]+struct.pack('>I',len(encoded))+encoded+wire[start:end]+struct.pack('>I',len(footer))+footer
else:
    raise RuntimeError('unknown fixture mode')
(root / 'observed').write_text(json.dumps({'mode':mode,'backup_id':receipt['backup_id'],'sent_bytes':len(wire)}))
sys.stdout.buffer.write(wire)
sys.stdout.buffer.flush()
if mode.startswith('stall-'):
    time.sleep(45)
# A clean SSH exit must never turn an incomplete or foreign stream into success.
