#!/usr/bin/env python3
"""Drop only a completed disposable lifecycle acknowledgement over real SSH."""
import json
import os
import re
from pathlib import Path
import shlex
import subprocess
import sys
import time

root = Path('/home/podman/e2e-lifecycle-ack')
original = os.environ['SSH_ORIGINAL_COMMAND']
arguments = shlex.split(original)
if not any(name in original for name in ('__lifecycle', '__source_admin')):
    os.execv('/bin/bash', ['bash', '-c', original])
body = sys.stdin.buffer.read(129*1024*1024+1)
assert len(body) <= 129*1024*1024
if body.startswith(b'\x7fELF'):
    # Initial enrollment carries the exact helper followed by its JSON request.
    # Execute the untouched bootstrap command; intercept only its final reply.
    match = re.search(r'\bsize=(\d+)', original)
    assert match
    mode = (root/'operation').read_text()
    if mode.startswith('truncate-helper-'):
        size = int(match.group(1))
        offset = {'first':1, 'middle':size//2, 'last':size-1}[mode.removeprefix('truncate-helper-')]
        before = set(Path('/tmp').glob('deploy-backup-bootstrap-*'))
        truncated = subprocess.run(['bash', '-c', original], input=body[:offset], capture_output=True, timeout=30)
        assert truncated.returncode != 0 and b'truncated helper artifact' in truncated.stderr
        assert set(Path('/tmp').glob('deploy-backup-bootstrap-*')) == before
        (root/'truncated').write_text(json.dumps({'offset':offset, 'expected':size, 'mode':mode, 'cleaned':True}))
        sys.stderr.write('Injected incomplete helper stream; bootstrap refused execution and removed its partial artifact\n')
        sys.exit(75)
    request = json.loads(body[int(match.group(1)):])
else:
    request = json.loads(body)
result = subprocess.run(['bash', '-c', original], input=body, capture_output=True, timeout=180)
sys.stderr.buffer.write(result.stderr)
mode = (root/'operation').read_text()
if mode == 'drop-inspect' and result.returncode == 0 and request.get('operation') == 'inspect':
    (root/'completed').write_text(json.dumps({'operation':'inspect','remote_exit':0}))
    sys.exit(75)
if result.returncode == 0 and request.get('operation') == (root/'operation').read_text():
    response = json.loads(result.stdout)
    (root/'completed').write_text(json.dumps({'operation': request['operation'], 'stage': response.get('stage'), 'remote_exit': 0,
        **{key:response[key] for key in ('source_id','worker_id','fingerprint') if key in response}}))
    # The controller observes this marker before killing the operator process.
    # No success acknowledgement has been emitted to that operator.
    time.sleep(60)
sys.stdout.buffer.write(result.stdout)
sys.exit(result.returncode)
