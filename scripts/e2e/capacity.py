"""Configurable capture/restore objectives against an actual large SQLite DB."""
import copy
import hashlib
import json
import time


class CapacityScenarios:
    def capacity_objectives(self):
        mib = self.args.dataset_mib
        capture_budget = self.args.capture_budget_seconds
        restore_budget = self.args.restore_budget_seconds
        payload_bytes = mib * 1024 * 1024
        required_free = 5 * payload_bytes + (512 << 20)
        free = {}
        for role in ('app', 'worker'):
            free[role] = int(self.remote(role, 'python3', '-c', "import os; s=os.statvfs('/home/podman'); print(s.f_bavail*s.f_frsize)").stdout)
            assert free[role] >= required_free, (role, 'insufficient disposable fixture space', free[role], required_free)
        declaration = self.inventory['servers']['worker']['backup_worker']
        original = copy.deepcopy(declaration)
        declaration['max_snapshot_bytes'] = payload_bytes + (32 << 20)
        declaration['max_run_time'] = str(capture_budget)+'s'
        for key in ('snapshot', 'transfer', 'verify'):
            declaration['timeouts'][key] = str(capture_budget)+'s'
        self.save_inventory()
        self.cli('backup-worker', 'apply', 'worker', timeout=300)
        destination = self.operator+'/capacity-restore-'+self.root.name
        expected = {str(i): hashlib.sha256(hashlib.shake_256(('capacity-block-'+str(i)).encode()).digest(1<<20)).hexdigest() for i in range(mib)}
        created = False
        try:
            # Keep every block independent and bounded in memory. The expected
            # content is generated on the controller, never from archived data.
            self.remote('app', 'python3', '-c', r'''
import hashlib,sqlite3,sys
c=sqlite3.connect(sys.argv[1],timeout=30)
c.execute('CREATE TABLE e2e_capacity (id INTEGER PRIMARY KEY, payload BLOB NOT NULL, bytes INTEGER NOT NULL)')
c.execute('CREATE INDEX e2e_capacity_bytes ON e2e_capacity(bytes)')
for i in range(int(sys.argv[2])):
 body=hashlib.shake_256(('capacity-block-'+str(i)).encode()).digest(1<<20)
 c.execute('INSERT INTO e2e_capacity VALUES (?,?,?)',(i,body,len(body)))
c.commit(); c.execute('PRAGMA wal_checkpoint(TRUNCATE)'); c.close()
''', self.database_path, str(mib), timeout=max(180,capture_budget))
            created = True
            assert self.http('/api/todos') == self.expected
            started = time.monotonic()
            entry = self.capture(timeout=capture_budget)[0]
            capture_seconds = time.monotonic()-started
            assert capture_seconds <= capture_budget, capture_seconds
            assert payload_bytes <= entry['header']['size'] <= declaration['max_snapshot_bytes']
            # Stop all source SSH access: measured recovery depends only on the
            # selected archive, including application startup and exact checks.
            self.remote('app', 'systemctl', 'stop', 'sshd', root=True)
            started = time.monotonic()
            try:
                self.cli('backup-worker', 'pull', '--archive', self.archive_path, '--backup', entry['backup_id'], '--output', destination, 'worker', timeout=restore_budget)
                actual = json.loads(self.remote('worker', 'python3', '-c', r'''
import hashlib,json,sqlite3,sys
c=sqlite3.connect('file:'+sys.argv[1]+'/database.db?mode=ro',uri=True)
assert c.execute('PRAGMA integrity_check').fetchone()==('ok',)
assert c.execute("SELECT count(*) FROM sqlite_master WHERE type='index' AND name='e2e_capacity_bytes'").fetchone()==(1,)
print(json.dumps({str(i):hashlib.sha256(body).hexdigest() for i,body in c.execute('SELECT id,payload FROM e2e_capacity ORDER BY id')}))
''', destination, timeout=restore_budget).stdout)
                assert actual == expected
                self.remote('worker', 'podman', 'run', '-d', '--name', 'e2e-capacity-restored', '--pull=never', '--network=host', '--env', 'LISTEN_ADDR=127.0.0.1:18082', '--volume', destination+':/restore:rw', '--env', 'DB_PATH=/restore/database.db', self.todo_image)
                def usable():
                    result = self.remote('worker', 'python3', '-c', "import urllib.request; print(urllib.request.urlopen('http://127.0.0.1:18082/api/todos',timeout=3).read().decode())")
                    return json.loads(result.stdout) == self.expected
                self.poll(usable, min(30,restore_budget))
                restore_seconds = time.monotonic()-started
                assert restore_seconds <= restore_budget, restore_seconds
            finally:
                self.remote('app', 'systemctl', 'start', 'sshd', root=True)
                self.remote('worker', 'podman', 'rm', '-f', '--ignore', 'e2e-capacity-restored', check=False)
            measurements = dict(dataset_bytes=payload_bytes, snapshot_bytes=entry['header']['size'], capture_seconds=round(capture_seconds,3), restore_and_application_seconds=round(restore_seconds,3), capture_budget_seconds=capture_budget, restore_budget_seconds=restore_budget, required_fixture_free_bytes=required_free, available_before_bytes=free)
            for identifier in ('RST-12', 'OPS-06'):
                self.case(identifier, 'configured-large-dataset-objectives', 'configured large SQLite dataset meets explicit capture and source-independent recovery deadlines, every independent BLOB hash and schema check, and actual restored application API usability; physical target qualification remains separate', profile='C+F', **measurements)
        finally:
            self.remote('worker', 'podman', 'rm', '-f', '--ignore', 'e2e-capacity-restored', check=False)
            if created:
                self.remote('app', 'python3', '-c', 'import sqlite3,sys\nc=sqlite3.connect(sys.argv[1],timeout=30); c.execute("DROP TABLE e2e_capacity"); c.commit(); c.execute("VACUUM"); c.close()', self.database_path, timeout=180)
            self.inventory['servers']['worker']['backup_worker'] = original
            self.save_inventory()
            self.cli('backup-worker', 'apply', 'worker', timeout=300)
        assert self.http('/api/todos') == self.expected
        assert self.pull_rows(self.capture()[0], 'after-capacity-'+self.root.name) == self.expected
