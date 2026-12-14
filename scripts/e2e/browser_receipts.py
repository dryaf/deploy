#!/usr/bin/env python3
"""Synthetic retained projection data for an owned disposable gateway (C+B+F).

The production gateway RPC, overview reader and browser remain real. These
records test pagination, not message admission or provider delivery. The runner
stops the gateway and producers before installation/removal of this fixture.
"""
import hashlib
import json
from pathlib import Path
import sqlite3
import sys

root = Path('/home/podman/.local/state/deploy/notification-worker/state')
record = Path('/home/podman/operator/browser-receipt-fixture.json')
db = sqlite3.connect(root/'state.db')
prefix = 'e2e-browser-window-'
if sys.argv[1] == 'install':
    assert not record.exists()
    assert not db.execute('SELECT 1 FROM messages WHERE id LIKE ?', (prefix+'%',)).fetchone()
    producer, body = db.execute('SELECT producer,body FROM messages ORDER BY seq LIMIT 1').fetchone()
    original = json.loads(body)
    receipt = json.loads(db.execute('SELECT body FROM receipts WHERE producer=? ORDER BY position LIMIT 1', (producer,)).fetchone()[0])
    sequence = db.execute('SELECT max(seq) FROM messages WHERE producer=?', (producer,)).fetchone()[0]
    positions = []
    for i in range(513):
        message = dict(original, id=prefix+str(i), sequence=sequence+i+1, text='Synthetic browser pagination fixture '+str(i))
        raw = json.dumps(message, separators=(',', ':'))
        db.execute('INSERT INTO messages(producer,id,seq,hash,body,generation,route_revision,state) SELECT producer,?,?,?, ?,generation,route_revision,? FROM messages WHERE producer=? ORDER BY seq LIMIT 1',
                   (message['id'], message['sequence'], hashlib.sha256(raw.encode()).hexdigest(), raw, 'blocked', producer))
        row = dict(receipt, event_id=message['id'], sequence=message['sequence'], state='blocked')
        row.pop('acceptance', None)
        positions.append(db.execute('INSERT INTO receipts(producer,body) VALUES(?,?)', (producer, json.dumps(row))).lastrowid)
    db.commit()
    record.write_text(json.dumps({'positions': positions, 'producer': producer}))
    record.chmod(0o600)
elif sys.argv[1] == 'remove':
    fixture = json.loads(record.read_text())
    db.executemany('DELETE FROM receipts WHERE position=? AND producer=?', [(p, fixture['producer']) for p in fixture['positions']])
    db.execute('DELETE FROM messages WHERE producer=? AND id LIKE ?', (fixture['producer'], prefix+'%'))
    db.commit()
    record.unlink()
elif sys.argv[1] == 'authority':
    print(json.dumps(db.execute('SELECT id,epoch,submitted,acked,listed FROM producers ORDER BY id').fetchall()))
else:
    raise SystemExit('unknown fixture operation')
db.close()
