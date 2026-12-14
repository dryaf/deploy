"""Actual monitor collection against independently controlled endpoints."""
import copy
import json
from pathlib import Path
import time


class MonitoringScenarios:
    def independent_heartbeat(self):
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        runtime = self.runtime()
        root = '/home/podman/e2e-heartbeat-observer'
        self.remote('app2', 'mkdir', root)
        self.copy(Path(__file__).with_name('heartbeat_observer.py'), 'app2', root+'/server.py')
        self.remote('app2', 'chown', '-R', '1000:1000', root, root=True)
        self.remote('app2', 'openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
                    '-subj', '/CN=app2', '-addext', 'subjectAltName=DNS:app2', '-keyout', root+'/key.pem', '-out', root+'/cert.pem')
        self.podman('cp', self.name+'-app2:'+root+'/cert.pem', self.root/'heartbeat-cert.pem')
        anchor = '/etc/pki/ca-trust/source/anchors/deploy-e2e-heartbeat.crt'
        self.copy(self.root/'heartbeat-cert.pem', 'worker', anchor)
        self.remote('worker', 'update-ca-trust', root=True)
        self.remote('app2', 'systemd-run', '--user', '--collect', '--unit=e2e-heartbeat-observer', 'python3', root+'/server.py', root)
        url_file = self.operator+'/heartbeat-url'
        self.remote('worker', 'python3', '-c', "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.write_text('https://app2:18443/heartbeat/E2E_HEARTBEAT_SECRET'); p.chmod(0o600)", url_file)
        self.inventory['servers']['worker']['monitor_worker']['heartbeat_url_file'] = url_file
        def observer():
            raw = self.remote('app2', 'curl', '--silent', '--show-error', '--fail', '--max-time', '3',
                              '--cacert', root+'/cert.pem', 'https://app2:18443/status').stdout
            return json.loads(raw)
        worker_stopped = False
        try:
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            self.poll(lambda: observer()['count'] >= 3 and observer()['condition'] == 'ok', 30)
            before = observer()
            assert 'E2E_HEARTBEAT_SECRET' not in json.dumps(self.monitor_status())
            worker_stopped = True
            self.podman('stop', '--time', '10', self.name+'-worker', timeout=30)
            self.poll(lambda: observer()['condition'] == 'missing', 45)
            missing = observer()
            assert self.podman('inspect', '--format', '{{.State.Running}}', self.name+'-worker').stdout.strip() == 'false'
            assert len(missing['incidents']) == len(before['incidents'])+1
            incident = missing['incidents'][-1]
            assert 30 <= incident['started']-missing['last_monotonic'] < 40
            self.podman('start', self.name+'-worker', timeout=30)
            worker_stopped = False
            self.poll(lambda: observer()['condition'] == 'ok' and observer()['count'] > missing['count'], 90)
            recovered = observer()
            assert recovered['incidents'][-1]['started'] == incident['started']
            assert recovered['incidents'][-1]['recovered'] > incident['started']
            assert self.runtime() == runtime
            entry = next(e for e in self.capture(count=len(runtime['sources'])) if e['source_alias'] == 'app')
            assert self.pull_rows(entry, 'after-worker-server-stop') == self.expected
            self.case('MON-18', 'independent-tls-observer-worker-stop', 'an independently running TLS heartbeat observer detects the stopped worker server within its 30-second budget and records recovery only after real monitor heartbeats resume', profile='C+F', detection_seconds=round(incident['started']-missing['last_monotonic'],3))
        finally:
            if worker_stopped:
                self.podman('start', self.name+'-worker', timeout=30)
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            self.remote('worker', 'rm', '--', url_file)
            self.remote('worker', 'rm', '--', anchor, root=True)
            self.remote('worker', 'update-ca-trust', root=True)
            self.remote('app2', 'systemctl', '--user', 'stop', 'e2e-heartbeat-observer.service', check=False)

    def monitoring_blocked_inspection(self):
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        root = '/home/podman/e2e-blocked-monitor'
        self.remote('app2', 'mkdir', '-p', root)
        self.copy(Path(__file__).with_name('http_probe.py'), 'app2', root+'/server.py')
        self.remote('app2', 'chown', '-R', '1000:1000', root, root=True)
        self.remote('app2', 'touch', root+'/release')
        self.remote('app2', 'systemd-run', '--user', '--collect', '--unit=e2e-blocked-monitor', 'python3', root+'/server.py', root)
        self.poll(lambda: self.remote('app2', 'curl', '-fsS', 'http://127.0.0.1:18083/ready', check=False).returncode == 0, 20)
        policy = self.inventory['servers']['worker']['monitor_worker']
        policy['probes']['e2e-blocked'] = {'kind':'http', 'url':'http://app2:18083/hold'}
        # Keep the collection budget valid for the deliberately slow endpoint.
        policy['interval'], policy['timeout'], policy['stale_after'] = '5s', '4s', '30s'
        stopped = False
        try:
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            self.remote('app2', 'rm', '--', root+'/entered', root+'/release')
            self.poll(lambda: self.remote('app2', 'test', '-e', root+'/entered', check=False).returncode == 0, 45)
            self.remote('worker', 'systemctl', '--user', 'kill', '--signal=STOP', '--kill-whom=main', 'deploy-monitor-worker.service')
            stopped = True
            def control_hash():
                return self.remote('worker', 'sha256sum', '/home/podman/.local/state/deploy/monitor-worker/state/control.json').stdout.strip()
            before = control_hash()
            started = time.monotonic()
            first = self.monitor_status()
            history = self.data('monitor-worker', 'history', '--limit', '100', 'worker')
            second = self.monitor_status()
            elapsed = time.monotonic()-started
            assert elapsed < 15, 'inspection waited for the suspended collector'
            assert history['monitor']['samples']
            assert first['state']['last_cycle'] == second['state']['last_cycle']
            assert first['state']['reservation'] == second['state']['reservation']
            assert control_hash() == before, 'inspection mutated durable collector authority'
            self.case('MON-17', 'actual-suspended-collector', 'status and history remain bounded and preserve committed timestamps/control bytes while the real collector is suspended inside a pending HTTP observation', profile='C+F', inspection_seconds=round(elapsed,3))
        finally:
            if stopped:
                self.remote('worker', 'systemctl', '--user', 'kill', '--signal=CONT', '--kill-whom=main', 'deploy-monitor-worker.service')
            self.remote('app2', 'touch', root+'/release')
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            self.remote('app2', 'systemctl', '--user', 'stop', 'e2e-blocked-monitor.service', check=False)

    def monitoring_history_repair(self):
        self.cli('monitor-worker', 'disable', 'worker')
        state = '/home/podman/.local/state/deploy/monitor-worker/state'
        self.remote('app', 'systemctl', '--user', 'stop', 'todo-e2e.service')
        try:
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            before = self.monitor_status()
            incidents = {k: s['incident'] for k, s in before['subjects'].items() if k.startswith('probe/todo-') and s.get('incident')}
            assert incidents, before
            # Retain the original sample database, then expose deliberately
            # damaged sample bytes. Never remove control or ownership files.
            self.remote('worker', 'python3', '-c', r'''
from pathlib import Path
import sys
p=Path(sys.argv[1]); saved=p/'e2e-history-before'; saved.mkdir(mode=0o700)
for name in ('history.db','history.db-wal','history.db-shm','history.db-journal'):
    source=p/name
    if source.exists(): source.rename(saved/name)
damaged=p/'history.db'; damaged.write_bytes(b'E2E-DAMAGED-SAMPLE-HISTORY'); damaged.chmod(0o600)
''', state)
            time.sleep(5)
            self.cli('monitor-worker', 'run', 'worker')
            broken = self.monitor_status()
            assert broken['state']['history_error'] == 'history_unavailable'
            assert broken['state']['reservation'] == before['state']['reservation']
            assert all(broken['subjects'][k]['incident'] == value for k, value in incidents.items())
            self.reject('monitor-worker', 'history', 'worker')
            self.remote('worker', 'python3', '-c', r'''
from pathlib import Path
import hashlib,sys,json
p=Path(sys.argv[1]); saved=p/'e2e-history-damaged'; saved.mkdir(mode=0o700)
before={x.name:hashlib.sha256(x.read_bytes()).hexdigest() for x in p.iterdir() if x.is_file() and not x.name.startswith('history.db')}
for name in ('history.db','history.db-wal','history.db-shm','history.db-journal'):
    source=p/name
    if source.exists(): source.rename(saved/name)
after={x.name:hashlib.sha256(x.read_bytes()).hexdigest() for x in p.iterdir() if x.is_file() and not x.name.startswith('history.db')}
assert before==after
assert (saved/'history.db').read_bytes()==b'E2E-DAMAGED-SAMPLE-HISTORY'
''', state)
            time.sleep(5)
            self.cli('monitor-worker', 'run', 'worker')
            repaired = self.monitor_status()
            assert not repaired['state'].get('history_error')
            assert repaired['state']['reservation'] == before['state']['reservation']
            assert all(repaired['subjects'][k]['incident'] == value for k, value in incidents.items())
            history = self.data('monitor-worker', 'history', '--limit', '100', 'worker')
            assert history['monitor']['samples']
            self.case('MON-16', 'history-only-repair', 'damaged monitor sample storage remains explicit; history-only repair preserves real active incidents and worker identity', profile='C')
        finally:
            self.remote('app', 'systemctl', '--user', 'start', 'todo-e2e.service')
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')

    def monitoring_probes(self):
        root = '/home/podman/e2e-http-probes'
        self.remote('app2', 'mkdir', '-p', root)
        self.copy(Path(__file__).with_name('http_probe.py'), 'app2', root + '/server.py')
        self.remote('app2', 'chown', '-R', '1000:1000', root, root=True)
        self.remote('app2', 'systemd-run', '--user', '--collect', '--unit=e2e-http-probes', 'python3', root + '/server.py', root)
        self.poll(lambda: self.remote('app2', 'curl', '-fsS', 'http://127.0.0.1:18083/ready', check=False).returncode == 0, 20)
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        probe_config = self.inventory['servers']['worker']['monitor_worker']
        headers = self.operator + '/probe-headers.json'
        def auth_file(path, token):
            self.remote('worker', 'python3', '-c', "from pathlib import Path\nimport json,sys\np=Path(sys.argv[1]); p.write_text(json.dumps({'Authorization':sys.argv[2]})); p.chmod(0o600)", path, token)
        def expected_auth(token):
            self.remote('app2', 'python3', '-c', "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", root + '/expected-auth', token)
        auth_file(headers, 'Bearer E2E_AUTH_CANARY_A')
        expected_auth('Bearer E2E_AUTH_CANARY_A')
        cases = {'success': 'ok', 'failure': 'critical', 'redirect': 'critical',
                 'slow': 'critical', 'disconnect': 'critical', 'head': 'ok', 'custom': 'ok', 'invalid-tls': 'critical', 'authenticated': 'ok'}
        for name in cases:
            probe = {'kind': 'http', 'url': 'http://app2:18083/' + name}
            if name == 'head':
                probe['method'] = 'HEAD'
            elif name == 'custom':
                probe.update(status_min=418, status_max=418)
            elif name == 'invalid-tls':
                probe['url'] = 'https://app2:18083/success'
            elif name == 'authenticated':
                probe['headers_file'] = headers
                probe['url'] += '?private=E2E_URL_CANARY'
            probe_config['probes']['e2e-' + name] = probe
        probe_config['probes']['e2e-missing-service'] = {'kind': 'service', 'server': 'app', 'unit': 'e2e-nonexistent.service'}
        probe_config['probes']['e2e-missing-container'] = {'kind': 'container', 'server': 'app', 'container': 'e2e-nonexistent'}
        metadata_file = '/home/podman/e2e-observed-file'
        self.remote('app', 'python3', '-c', "from pathlib import Path\nimport os,time,sys\np=Path(sys.argv[1]); p.write_bytes(b'literal-metadata'); os.utime(p,(time.time()-3600,time.time()-3600))", metadata_file)
        probe_config['probes']['e2e-file'] = {'kind': 'file', 'server': 'app', 'path': metadata_file}
        probe_config['probes']['e2e-sqlite'] = {'kind': 'sqlite', 'server': 'app', 'path': self.database_path}
        def database_metadata():
            return json.loads(self.remote('app', 'python3', '-c', r'''
from pathlib import Path
import hashlib,json,sys
files=[Path(sys.argv[1]+suffix) for suffix in ('','-wal')]
print(json.dumps({p.name:{'size':p.stat().st_size,'mtime':p.stat().st_mtime_ns,'hash':hashlib.sha256(p.read_bytes()).hexdigest()} for p in files if p.exists()}))
''', self.database_path).stdout)
        original_database = database_metadata()
        def samples():
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-monitor-worker.service')
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
        try:
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            samples()
            status = self.monitor_status()
            assert database_metadata() == original_database, 'monitoring modified the application database or WAL'
            history = self.data('monitor-worker', 'history', '--probe', 'probe/e2e-file', '--limit', '10', 'worker')['monitor']['samples']
            assert history and all(s['values']['size_bytes'] == len(b'literal-metadata') and s['values']['age_seconds'] >= 3600 for s in history)
            history = self.data('monitor-worker', 'history', '--probe', 'probe/e2e-sqlite', '--limit', '10', 'worker')['monitor']['samples']
            assert history and all(s['values']['size_bytes'] == original_database['todo.db']['size'] and s['values']['wal_bytes'] == original_database.get('todo.db-wal', {}).get('size', 0) for s in history)
            self.case('MON-07', 'literal-file-and-sqlite-metadata', 'real restricted probes report exact file/SQLite/WAL sizes and age without modifying or checkpointing application data', profile='C')
            for name, expected in cases.items():
                subject = status['subjects']['probe/e2e-' + name]
                assert subject['condition'] == expected, (name, subject)
                self.case('MON-09', name, 'actual HTTP probe classifies ' + name + ' as ' + expected, profile='C')
            for kind in ('service', 'container'):
                assert status['subjects']['probe/e2e-missing-' + kind]['condition'] != 'ok'
                self.case('MON-08', 'missing-' + kind, 'missing remote ' + kind + ' is not reported healthy or created', profile='C')
            requests = [json.loads(line) for line in self.remote('app2', 'cat', root + '/requests.jsonl').stdout.splitlines()]
            assert not any(r['path'] == '/must-never-follow' for r in requests)
            assert any(r['path'] == '/head' and r['method'] == 'HEAD' for r in requests)
            assert not any(r['path'] == '/head' and r['method'] != 'HEAD' for r in requests)
            assert 'E2E_PRIVATE_RESPONSE_BODY_CANARY' not in json.dumps(status)
            self.case('MON-09', 'request-oracle', 'independent HTTP request log proves HEAD semantics and refusal to follow redirects', profile='C')
            auth_file(headers, 'Bearer E2E_AUTH_CANARY_B')
            expected_auth('Bearer E2E_AUTH_CANARY_B')
            samples()
            assert self.monitor_status()['subjects']['probe/e2e-authenticated']['condition'] != 'ok'
            self.case('MON-10', 'changed-private-input', 'changed HTTP credential bytes cannot silently replace the enrolled private input', profile='C')
            auth_file(headers, 'Bearer E2E_AUTH_CANARY_A')
            auth_file(headers + '.next', 'Bearer E2E_AUTH_CANARY_B')
            probe_config['probes']['e2e-authenticated']['headers_file'] = headers + '.next'
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            samples()
            status = self.monitor_status()
            assert status['subjects']['probe/e2e-authenticated']['condition'] == 'ok'
            history = self.data('monitor-worker', 'history', '--since', '24h', '--limit', '100', 'worker')
            assert 'E2E_AUTH_CANARY' not in json.dumps(status) + json.dumps(history)
            assert 'E2E_URL_CANARY' not in json.dumps(status) + json.dumps(history)
            assert 'E2E_PRIVATE_RESPONSE_BODY_CANARY' not in json.dumps(history)
            self.case('MON-10', 'explicit-credential-rotation', 'applying the new private HTTP input restores the probe without exposing tokens or response bodies in status/history', profile='C')
            assert self.http('/api/todos') == self.expected
        finally:
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            samples()
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            self.remote('app2', 'systemctl', '--user', 'stop', 'e2e-http-probes.service')


    def monitoring_disk_thresholds(self):
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        root = '/home/podman/e2e-monitor-capacity'
        self.remote('app', 'mkdir', '-p', root)
        self.remote('app', 'mount', '-t', 'tmpfs', '-o', 'size=4m,nr_inodes=100,uid=1000,gid=1000,mode=0700', 'e2e-monitor-capacity', root, root=True)
        declaration = self.inventory['servers']['worker']['monitor_worker']
        declaration['probes']['e2e-capacity'] = {'kind': 'disk', 'server': 'app', 'path': root,
            'thresholds': {series: {'above': 60, 'recover_below': 20, 'breach_count': 2, 'recovery_count': 2, 'severity': 'critical'}
                           for series in ('disk_percent', 'inode_percent')}}
        keys = {series: 'probe/e2e-capacity/' + series for series in ('disk_percent', 'inode_percent')}
        def sample(count=1):
            for _ in range(count):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            return self.monitor_status()
        def resize(size, inodes):
            self.remote('app', 'python3', '-c', r'''
from pathlib import Path
import os,sys
p=Path(sys.argv[1]); size=int(sys.argv[2]); inodes=int(sys.argv[3])
payload=p/'payload'
if size:
 with payload.open('wb') as stream:
  stream.write(b'x'*size); stream.flush(); os.fsync(stream.fileno())
else: payload.unlink(missing_ok=True)
for path in p.glob('inode-*'): path.unlink()
for i in range(inodes): (p/('inode-'+str(i))).touch()
''', root, str(size), str(inodes))
        try:
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            self.cli('monitor-worker', 'disable', 'worker')
            healthy = sample(2)
            for key in keys.values():
                assert healthy['subjects'][key]['condition'] == 'ok'
                assert not healthy['subjects'][key].get('incident')
            reservation = healthy['state']['reservation']
            # Real block allocation alone breaches byte capacity. Empty files
            # then breach inode capacity independently on the same filesystem.
            for series, high, middle in (
                ('disk_percent', (3*1024*1024, 0), (2*1024*1024, 0)),
                ('inode_percent', (0, 80), (0, 40)),
            ):
                other = next(k for s,k in keys.items() if s != series)
                key = keys[series]
                resize(*high)
                first = sample()
                assert not first['subjects'][key].get('incident'), 'threshold ignored configured debounce'
                breached = sample()
                incident = breached['subjects'][key]['incident']
                assert incident and breached['subjects'][key]['condition'] == 'critical'
                assert breached['subjects'][other]['condition'] == 'ok'
                history = self.data('monitor-worker', 'history', '--probe', 'probe/e2e-capacity', '--limit', '20', 'worker')['monitor']['samples']
                assert any(s['values'][series] > 60 for s in history)
                resize(*middle)
                retained = sample(2)
                assert retained['subjects'][key]['incident'] == incident, 'dead band cleared an active incident'
                assert retained['subjects'][key]['condition'] == 'critical'
                resize(0, 0)
                first_recovery = sample()
                assert first_recovery['subjects'][key]['incident'] == incident, 'recovery ignored debounce'
                recovered = sample()
                assert recovered['subjects'][key]['condition'] == 'ok'
                assert not recovered['subjects'][key].get('incident')
                assert recovered['state']['reservation'] == reservation
                self.case('MON-06', 'actual-' + series + '-hysteresis', 'real ' + series + ' pressure opens one debounced incident, preserves it through the dead band and clears only after two recovery samples; the other resource remains healthy', profile='C+F')
        finally:
            resize(0, 0)
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-monitor-worker.service')
            sample(3)
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            self.remote('app', 'umount', root, root=True)


    def monitoring_history_limits(self):
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        declaration = self.inventory['servers']['worker']['monitor_worker']
        observed = '/home/podman/e2e-history-observation'
        self.remote('app', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text("bounded real observation")', observed)
        for index in range(60):
            declaration['probes']['e2e-history-'+str(index)] = {'kind': 'file', 'server': 'app', 'path': observed}
        declaration['history'] = {'retention': '24h', 'max_samples': 200, 'max_database_bytes': 4*1024*1024}
        def collect(count=1):
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-monitor-worker.service')
            for _ in range(count):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
            return self.monitor_status()
        def history():
            return self.data('monitor-worker', 'history', '--since', '24h', '--limit', '1000', 'worker')['monitor']['samples']
        def apply():
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            self.cli('monitor-worker', 'disable', 'worker')
        def authority(status):
            return status['state']['reservation'], {k:v.get('incident') for k,v in status['subjects'].items() if k.startswith('probe/todo-') and v.get('incident')}
        try:
            apply()
            self.remote('app', 'systemctl', '--user', 'stop', 'todo-e2e.service')
            before = collect(3)
            identity, incidents = authority(before)
            assert incidents, 'need a real retained outage while shrinking history'
            samples = history()
            assert 100 < len(samples) <= 200, len(samples)
            declaration['history']['max_samples'] = 100
            apply()
            reduced = collect()
            assert authority(reduced) == (identity, incidents)
            assert 0 < len(history()) <= 100
            self.case('MON-15', 'actual-count-budget-shrink', 'more than 100 real remote probe samples shrink to the declared history budget while active service incidents and monitor identity survive', profile='C')
            declaration['history']['min_free_bytes'] = 1 << 60
            apply()
            unavailable = collect()
            assert unavailable['state'].get('history_error') == 'history_unavailable'
            assert authority(unavailable) == (identity, incidents)
            assert 0 < len(history()) <= 100
            self.case('MON-15', 'history-free-space-budget', 'insufficient declared history free space remains explicit while live collection retains the existing incident and authority', profile='C')
            declaration['history'].pop('min_free_bytes')
            declaration['history']['retention'] = '1s'
            apply()
            recovered = collect(2)
            assert not recovered['state'].get('history_error')
            assert authority(recovered) == (identity, incidents)
            recent = history()
            assert 0 < len(recent) < 100
            self.case('MON-15', 'real-time-history-expiry', 'elapsed wall time expires old sample batches under the new retention window without clearing the ongoing application outage', profile='C')
        finally:
            self.remote('app', 'systemctl', '--user', 'start', 'todo-e2e.service')
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            collect(3)
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
