#!/usr/bin/env python3
"""Hold an actual SSH source stream, then independently validate its snapshot."""
import fcntl
import hashlib
import json
from pathlib import Path
import struct
import subprocess
import sys
import time
import uuid

root = Path(sys.argv[1])
source, attempt = json.loads(sys.argv[2]), json.loads(sys.argv[3])
attempt.update(run_id='r-'+uuid.uuid4().hex, nonce='n-'+uuid.uuid4().hex)
request = json.dumps({'protocol': 1, 'operation': 'snapshot', 'attempt': attempt}).encode()
command = ['ssh', '-F', '/dev/null', '-T', '-o', 'BatchMode=yes', '-o', 'IdentitiesOnly=yes',
           '-o', 'IdentityAgent=none', '-o', 'StrictHostKeyChecking=yes',
           '-o', 'GlobalKnownHostsFile=/dev/null', '-o', 'ConnectTimeout=3',
           '-o', 'UserKnownHostsFile='+json.dumps(source['known_hosts']),
           '-i', source['key_file'], '-p', str(source['port']), source['user']+'@'+source['host']]
process = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                           stderr=subprocess.PIPE, bufsize=0)
try:
    fcntl.fcntl(process.stdout, fcntl.F_SETPIPE_SZ, 4096)
    process.stdin.write(struct.pack('>I', len(request))+request)
    process.stdin.close(); process.stdin = None
    def read_exact(count):
        result = b''
        while len(result) < count:
            part = process.stdout.read(count-len(result))
            assert part, 'source closed an incomplete header'
            result += part
        return result
    prefix = read_exact(12)
    assert prefix[:8] == b'DPLBK001'
    size = struct.unpack('>I', prefix[8:])[0]
    assert size <= 65536
    header_bytes = read_exact(size)
    header = json.loads(header_bytes)
    assert header['attempt'] == attempt and header['size'] >= 32*1024*1024
    time.sleep(.25)
    assert process.poll() is None, 'source stream did not remain in flight'
    (root/'ready').write_text(json.dumps(header))
    deadline = time.monotonic()+90
    while not (root/'release').exists():
        assert time.monotonic() < deadline, 'source reader release deadline exceeded'
        assert process.poll() is None, 'SSH exited while its stream was blocked'
        time.sleep(.1)
    rest, error = process.communicate(timeout=30)
    assert process.returncode == 0, error
    data = rest[:header['size']]
    end = header['size']
    footer_size = struct.unpack('>I', rest[end:end+4])[0]
    assert len(rest) == end+4+footer_size
    footer = json.loads(rest[end+4:])
    assert footer['complete'] and footer['sha256'] == header['sha256'] == hashlib.sha256(data).hexdigest()
    assert footer['header_sha256'] == hashlib.sha256(header_bytes).hexdigest()
    (root/'database.db').write_bytes(data)
    (root/'complete').write_text(json.dumps(header))
finally:
    if process.poll() is None:
        process.kill()
    process.wait(timeout=10)
