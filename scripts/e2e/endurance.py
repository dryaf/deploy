"""Bounded-duration workload against real services, with durable resource samples."""
import json
import os
import socket
import subprocess
import time

from e2e.browser import Browser


class EnduranceScenarios:
    def capture_resource_exhaustion(self):
        unit = 'deploy-backup.service'
        for prop, value, event_file, event in (('MemoryMax', '1M', 'memory.events', 'oom_kill'), ('TasksMax', '1', 'pids.events', 'max')):
            before = {e['backup_id'] for e in self.archive()['entries']}
            original = self.remote('worker', 'systemctl', '--user', 'show', unit, '--property='+prop, '--value').stdout.strip()
            prior_dropins = self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=DropInPaths', '--value').stdout.strip().split()
            invocation = self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=InvocationID', '--value').stdout.strip()
            def events():
                # The parent retains hierarchical kernel counters after the
                # failed unit's cgroup has been removed by systemd.
                values = self.remote('worker', 'cat', '/sys/fs/cgroup/user.slice/user-1000.slice/user@1000.service/app.slice/'+event_file).stdout
                return int(dict(line.split() for line in values.splitlines())[event])
            before_event = events()
            created = []
            try:
                self.remote('worker', 'systemctl', '--user', 'set-property', '--runtime', unit, prop+'='+value)
                dropins = self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=DropInPaths', '--value').stdout.strip().split()
                created = [path for path in dropins if path not in prior_dropins]
                assert created and all(path.startswith('/run/user/1000/systemd/user.control/'+unit+'.d/') for path in created)
                # Deliberately ask the real manager to run its owned unit under
                # a fixture resource limit. Public admission correctly refuses
                # this temporary drop-in; no production bypass is introduced.
                started = self.remote('worker', 'systemctl', '--user', 'start', unit, check=False, timeout=60)
                assert started.returncode != 0, 'resource-starved capture unexpectedly succeeded'
                observed = dict(line.split('=',1) for line in self.remote('worker', 'systemctl', '--user', 'show', unit,
                    '--property=Result,ActiveState,InvocationID,ExecMainCode,ExecMainStatus').stdout.splitlines())
                assert observed['InvocationID'] != invocation
                assert observed['ActiveState'] == 'failed' and observed['Result'] != 'success', observed
                after_event = events()
                assert after_event > before_event, (event, before_event, after_event, observed)
                if prop == 'MemoryMax':
                    assert observed['Result'] in ('signal', 'oom-kill') and observed['ExecMainStatus'] == '9', observed
                assert {e['backup_id'] for e in self.archive()['entries']} == before
                self.case('OPS-03', 'capture-'+prop.lower(), 'actual capture unit fails under '+prop+'='+value+' with a kernel '+event+' event and publishes no backup', profile='C+F', manager=observed, kernel_event_delta=after_event-before_event)
            finally:
                self.remote('worker', 'systemctl', '--user', 'stop', unit, check=False)
                for path in created:
                    self.remote('worker', 'rm', '--', path)
                self.remote('worker', 'systemctl', '--user', 'daemon-reload')
                self.remote('worker', 'systemctl', '--user', 'reset-failed', unit, check=False)
                assert self.remote('worker', 'systemctl', '--user', 'show', unit, '--property='+prop, '--value').stdout.strip() == original
                assert self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=DropInPaths', '--value').stdout.strip().split() == prior_dropins
            assert self.pull_rows(self.capture()[0], 'after-resource-'+prop) == self.expected

    def endurance(self):
        # The caller must opt into a duration. Short runs exercise this driver;
        # only an actual >=48-hour run supplies multi-day endurance evidence.
        duration = self.args.soak_seconds
        with socket.socket() as listener:
            listener.bind(('127.0.0.1', 0))
            port = listener.getsockname()[1]
        address = '127.0.0.1:' + str(port)
        url = 'http://' + address
        self.remote('worker', 'systemd-run', '--user', '--unit', 'deploy-e2e-soak-web', '--collect',
                    self.operator+'/deploy', '--servers', self.operator+'/server.yaml',
                    'workers', 'web', 'worker', '--listen', address)
        tunnel_log = (self.root/'soak-tunnel.log').open('w')
        tunnel = subprocess.Popen(['ssh', '-F', '/dev/null', '-N', '-o', 'BatchMode=yes',
            '-o', 'IdentitiesOnly=yes', '-o', 'IdentityAgent=none', '-o', 'StrictHostKeyChecking=yes',
            '-o', 'ExitOnForwardFailure=yes', '-o', 'UserKnownHostsFile='+str(self.root/'known_hosts'),
            '-i', str(self.root/'admin-key'), '-p', str(self.ports['worker']['ssh']),
            '-L', address+':'+address, 'podman@127.0.0.1'],
            stdout=subprocess.DEVNULL, stderr=tunnel_log)
        browser = None
        started = time.monotonic()
        cycles = 0
        identities = {key: self.runtime()[key] for key in ('worker_id', 'archive_id')}
        samples = self.root/'endurance.jsonl'
        try:
            self.poll(lambda: self.command(['curl', '--silent', '--fail', '--max-time', '3', url+'/api/overview'], check=False).returncode == 0, 30)
            browser = Browser(self.args.browser, self.root)
            browser.call('Page.navigate', {'url': url})
            browser.wait("document.getElementById('connection')?.textContent === 'View connected'")
            while time.monotonic()-started < duration or cycles < 2:
                cycle_start = time.monotonic()
                cycles += 1
                entry = self.capture()[0]
                assert self.pull_rows(entry, 'soak-latest') == self.expected
                # Remove only this driver's successfully verified restore.
                self.remote('worker', 'rm', '-r', '--', self.operator+'/restore-soak-latest')
                self.remote('worker', 'systemctl', '--user', 'start', 'deploy-backup-health.service')
                until = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time()+3600))
                self.cli('backup-worker', 'pause', '--until', until, 'worker')
                try:
                    self.cli('backup-worker', 'prune', '--source', entry['header']['attempt']['source_id'],
                             '--instance', 'todo-e2e', '--apply', 'worker')
                finally:
                    self.resume_maintenance()
                assert {key: self.runtime()[key] for key in identities} == identities
                before = self.provider_receipt_count()
                self.remote('app', 'systemctl', '--user', 'stop', 'todo-e2e.service')
                def received(word):
                    return [r for r in self.provider_receipts_since(before)
                            if r['outcome']=='accepted' and word in r['payload']['text'].lower()
                            and 'monitor' in r['payload']['text'].lower()]
                try:
                    self.poll(lambda: received('failure'), 120)
                finally:
                    self.remote('app', 'systemctl', '--user', 'start', 'todo-e2e.service')
                self.poll(lambda: received('recovery'), 120)
                assert self.http('/api/todos') == self.expected
                browser.evaluate("document.getElementById('refresh').click()")
                browser.wait("!document.getElementById('refresh').disabled && document.getElementById('connection').textContent === 'View connected'")
                assert browser.evaluate("document.querySelectorAll('#workers > article').length") == 3
                sample = json.loads(self.remote('worker', 'python3', '-c', r'''
import json,subprocess
from pathlib import Path
out={'services':{},'storage':{}}
for unit in ('deploy-monitor-worker.service','deploy-notification-worker.service','deploy-e2e-soak-web.service'):
 raw=subprocess.check_output(['systemctl','--user','show',unit,'--property=MainPID,ActiveState,MemoryCurrent,TasksCurrent,CPUUsageNSec,NRestarts'],text=True)
 values=dict(line.split('=',1) for line in raw.splitlines())
 assert values['ActiveState']=='active',values
 pid=int(values['MainPID']); assert pid>0
 values['open_fds']=len(list(Path('/proc',str(pid),'fd').iterdir()))
 # Missing accounting is a failed qualification, never an invented zero.
 for key in ('MemoryCurrent','TasksCurrent','CPUUsageNSec','NRestarts'): values[key]=int(values[key])
 assert 0 < values['MemoryCurrent'] < 512*1024*1024,values
 assert 0 < values['TasksCurrent'] < 256,values
 assert values['open_fds'] < 1024,values
 assert values['NRestarts']==0,values
 out['services'][unit]=values
for name,path in (('state','/home/podman/.local/state/deploy'),('archive','/home/podman/.local/share/deploy/backup-worker/archive'),('temporary','/tmp')):
 total=count=0
 for p in Path(path).rglob('*'):
  if p.is_file() and not p.is_symlink():
   st=p.stat(); total+=st.st_size; count+=1
 out['storage'][name]={'bytes':total,'files':count}
 assert total < 512*1024*1024,(name,total)
print(json.dumps(out))
''').stdout)
                sample.update(cycle=cycles, elapsed_seconds=round(time.monotonic()-started, 3),
                              backup_id=entry['backup_id'], archive_entries=len(self.archive()['entries']))
                assert sample['archive_entries'] < 20, 'retention is not bounding the soak archive'
                with samples.open('a') as output:
                    output.write(json.dumps(sample)+'\n'); output.flush(); os.fsync(output.fileno())
                print('SOAK cycle %d complete after %.1fs' % (cycles, sample['elapsed_seconds']), flush=True)
                # Avoid an unbounded hot loop while keeping shutdown responsive.
                while time.monotonic()-cycle_start < 60 and time.monotonic()-started < duration:
                    time.sleep(1)
            elapsed = time.monotonic()-started
            self.case('OPS-01', 'multi-day' if duration >= 172800 else 'short-driver-validation',
                      'real capture/restore, monitor incident/recovery, gateway delivery and browser reads complete with durable resource samples',
                      profile='C+B+T+F', requested_seconds=duration, elapsed_seconds=round(elapsed,3),
                      cycles=cycles, multi_day=duration >= 172800 and elapsed >= 172800,
                      resource_samples='endurance.jsonl')
        finally:
            if browser is not None:
                browser.close()
            tunnel.terminate()
            try:
                tunnel.wait(timeout=10)
            except subprocess.TimeoutExpired:
                tunnel.kill(); tunnel.wait(timeout=5)
            tunnel_log.close()
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-e2e-soak-web.service', check=False)
