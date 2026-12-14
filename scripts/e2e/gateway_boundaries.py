#!/usr/bin/env python3
"""Real gateway replay and authority probes, using committed monitor input."""
import copy
import json
from pathlib import Path
import socket
import sqlite3
import uuid

manifest = json.loads(Path('/home/podman/.local/share/deploy/notification-worker/installation/installation.json').read_text())
control = json.loads(Path('/home/podman/.local/state/deploy/monitor-worker/state/control.json').read_text())
producer = control['reservation']['producer']
db = sqlite3.connect('file:/home/podman/.local/state/deploy/notification-worker/state/state.db?mode=ro', uri=True)
row = db.execute("SELECT body FROM messages WHERE producer=? AND state='provider_accepted' AND json_extract(body,'$.kind')='failure' ORDER BY seq LIMIT 1", (producer['id'],)).fetchone()
assert row
message = json.loads(row[0])
snapshot = json.loads(db.execute('SELECT body FROM status WHERE producer=?', (producer['id'],)).fetchone()[0])
def authority():
    return {'producer': db.execute('SELECT submitted,acked FROM producers WHERE id=?', (producer['id'],)).fetchone(),
            'status': db.execute('SELECT seq,basis,hash FROM status WHERE producer=?', (producer['id'],)).fetchone(),
            'messages': db.execute('SELECT id,hash,state,tries,attempt FROM messages WHERE producer=? ORDER BY seq', (producer['id'],)).fetchall()}
before = authority()
def call(operation, **fields):
    request = dict(v=1, op=operation, expected=manifest['identity'], **fields)
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as peer:
        peer.settimeout(3)
        peer.connect(manifest['paths']['socket'])
        peer.sendall(json.dumps(request).encode()+b'\n')
        data = b''
        while not data.endswith(b'\n'):
            part = peer.recv(65536)
            assert part and len(data) < 1024*1024
            data += part
    return json.loads(data)
for _ in range(3):
    reply = call('message.enqueue', producer=producer, message=message)
    assert reply['ok'] and reply['result']['state']=='provider_accepted'
assert authority()==before
print('NOT-07 identical-accepted-replay')
for variant in ('changed-text','changed-sequence','foreign-producer','foreign-epoch','unknown-route','future-observation'):
    changed = copy.deepcopy(message)
    if variant=='changed-text': changed['text'] += ' conflicting content'
    elif variant=='changed-sequence': changed['sequence'] += 1
    elif variant=='foreign-producer': changed['producer']['id']='unenrolled-e2e-producer'
    elif variant=='foreign-epoch': changed['producer']['epoch']='n-'+uuid.uuid4().hex
    elif variant=='unknown-route': changed['route']='unenrolled-e2e-route'
    else: changed['observed_at']='2099-01-01T00:00:00Z'
    reply = call('message.enqueue', producer=changed['producer'], message=changed)
    assert not reply['ok'] and reply['error']=='operation_rejected', (variant, reply)
    assert authority()==before, variant
    print(('NOT-07' if variant.startswith('changed-') else 'NOT-08' if variant=='future-observation' else 'SEC-11')+' '+variant)
for variant in ('conflicting-snapshot','decreased-sequence','future-evaluation','excess-evidence-horizon'):
    changed = copy.deepcopy(snapshot)
    if variant=='conflicting-snapshot': changed['subjects'][0]['reason']='conflicting-replay'
    elif variant=='decreased-sequence': changed['sequence'] -= 1
    elif variant=='future-evaluation':
        changed['sequence']+=1; changed['basis_revision']+=1; changed['evaluated_at']='2099-01-01T00:00:00Z'
        for subject in changed['subjects']: subject['valid_until']='2099-01-01T00:00:30Z'
    else:
        changed['sequence']+=1; changed['basis_revision']+=1
        changed['subjects'][0]['valid_until']='2099-01-01T00:00:00Z'
    reply = call('status.replace', producer=producer, snapshot=changed)
    assert not reply['ok'] and reply['error']=='operation_rejected', (variant,reply)
    assert authority()==before, variant
    print('NOT-08 '+variant)
reply = call('system.status')
assert reply['ok']
assert authority()==before
