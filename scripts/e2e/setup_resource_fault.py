#!/usr/bin/env python3
"""Apply actual kernel resource limits only to this realm's bootstrap helper."""
import os
import json
from pathlib import Path
import re
import subprocess
import sys

root = Path('/home/podman/e2e-setup-resource')
original = os.environ['SSH_ORIGINAL_COMMAND']
if '__worker_setup' not in original:
    os.execv('/bin/bash', ['bash', '-c', original])
mode = (root/'mode').read_text()
(root/'entered').write_text(mode)
os.environ['XDG_RUNTIME_DIR'] = '/run/user/1000'
os.environ['DBUS_SESSION_BUS_ADDRESS'] = 'unix:path=/run/user/1000/bus'
# Worker setup is a bidirectional session: the operator waits for the helper
# before sending its next request. Read the declared ELF length, never EOF.
size = int(re.search(r'\bsize=(\d+)', original).group(1))
assert 0 < size <= 128*1024*1024
body = sys.stdin.buffer.read(size)
assert len(body) == size
if mode == 'space':
    os.environ['TMPDIR'] = str(root/'scratch')
    command = ['bash', '-c', original]
    result = subprocess.run(command, input=body, capture_output=True, timeout=45)
else:
    property = {'memory':'MemoryMax=16M', 'tasks':'TasksMax=1'}[mode]
    # Regular private files avoid passing an SSH channel's descriptors through
    # the user bus; the tested helper still receives the exact transport bytes.
    for name, data in [('input',body), ('output',b''), ('errors',b'')]:
        path = root/name
        path.write_bytes(data)
        path.chmod(0o600)
    command = ['systemd-run', '--user', '--wait', '--unit=e2e-setup-'+mode,
               '--property='+property, '--property=MemorySwapMax=0',
               '--property=StandardInput=file:'+str(root/'input'),
               '--property=StandardOutput=file:'+str(root/'output'),
               '--property=StandardError=file:'+str(root/'errors'),
               '--', 'bash', '-c', original]
    try:
        result = subprocess.run(command, capture_output=True, timeout=45)
        result.stdout += (root/'output').read_bytes()
        result.stderr += (root/'errors').read_bytes()
    finally:
        for name in ('input','output','errors'):
            (root/name).unlink(missing_ok=True)
(root/'result.json').write_text(json.dumps({'code':result.returncode,
    'no_space':b'No space left on device' in result.stderr,
    'tasks_exhausted':b'Resource temporarily unavailable' in result.stderr}))
sys.stdout.buffer.write(result.stdout)
sys.stderr.buffer.write(result.stderr)
sys.exit(result.returncode if result.returncode > 0 else 1)
