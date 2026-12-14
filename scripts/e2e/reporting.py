"""Managed gateway fault cases with real producers and a synthetic TLS service."""
import json
import time
import copy


class ReportingScenarios:
    def browser_receipt_window(self):
        from pathlib import Path
        import socket
        import subprocess
        from e2e.browser import Browser
        if not self.args.browser:
            raise RuntimeError('receipt-window profile requires --browser')
        fixture = self.operator+'/browser-receipts.py'
        self.copy(Path(__file__).with_name('browser_receipts.py'), 'worker', fixture)
        self.remote('worker', 'chown', '1000:1000', fixture, root=True)
        self.poll(lambda: not self.monitor_outbox()['outbox'] and not self.monitor_outbox()['needs_catchup'], 60)
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-monitor-worker.service', 'deploy-backup-maintenance.timer', 'deploy-backup-maintenance.service', 'deploy-backup-health.timer', 'deploy-backup-health.service')
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-notification-worker.service')
        installed = False
        browser = tunnel = None
        def authority():
            return self.remote('worker', 'python3', fixture, 'authority').stdout
        before = authority()
        with socket.socket() as listener:
            listener.bind(('127.0.0.1', 0))
            address = '127.0.0.1:'+str(listener.getsockname()[1])
        url = 'http://'+address
        try:
            self.remote('worker', 'python3', fixture, 'install')
            installed = True
            assert authority() == before
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-notification-worker.service')
            self.remote('worker', 'systemd-run', '--user', '--collect', '--unit=deploy-e2e-receipt-web', self.operator+'/deploy', '--servers', self.operator+'/server.yaml', 'workers', 'web', 'worker', '--listen', address)
            tunnel = subprocess.Popen(['ssh', '-F', '/dev/null', '-N', '-o', 'BatchMode=yes', '-o', 'IdentitiesOnly=yes', '-o', 'IdentityAgent=none', '-o', 'StrictHostKeyChecking=yes', '-o', 'ExitOnForwardFailure=yes', '-o', 'UserKnownHostsFile='+str(self.root/'known_hosts'), '-i', str(self.root/'admin-key'), '-p', str(self.ports['worker']['ssh']), '-L', address+':'+address, 'podman@127.0.0.1'], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            self.poll(lambda: self.command(['curl', '--silent', '--fail', '--max-time', '3', url+'/api/overview'], check=False).returncode == 0, 30)
            browser = Browser(self.args.browser, self.root)
            browser.call('Page.navigate', {'url':url})
            browser.wait("document.getElementById('connection')?.textContent === 'View connected'")
            for _ in range(3):
                browser.evaluate("document.getElementById('refresh').click()")
                browser.wait("!document.getElementById('refresh').disabled")
                view = browser.evaluate('current')
                gateway = next(w for w in view['workers'] if w['name']=='notification-worker')
                assert 'pending' not in gateway and gateway['condition'] != 'ok', gateway
                assert any('bounded inspected window' in n for n in view['notes']), view['notes']
                assert any('clear queue is not established' in n for n in view['notes']), view['notes']
                assert len(view['delivery']) == 20, 'overview did not enforce its bounded display window'
                assert browser.evaluate("document.querySelectorAll('#delivery tr').length") == len(view['delivery'])
                assert browser.evaluate("document.getElementById('notes').textContent.includes('clear queue is not established')")
                assert not browser.evaluate("document.querySelectorAll('#workers > article')[2].textContent.includes('Pending jobs: 0')")
                assert authority() == before, 'inspection advanced a producer cursor or acknowledgement'
            self.case('WEB-07', 'actual-rpc-bounded-browser-window', '513 explicitly synthetic retained messages and receipts exceed the real RPC pagination window; browser exposes truncation, cannot claim a clear queue and preserves all producer cursors across refreshes', profile='C+B+F')
        finally:
            if browser:
                browser.close()
            if tunnel:
                tunnel.terminate()
                tunnel.wait(timeout=10)
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-e2e-receipt-web.service', 'deploy-notification-worker.service', check=False)
            if installed:
                self.remote('worker', 'python3', fixture, 'remove')
                assert authority() == before
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-notification-worker.service', 'deploy-monitor-worker.service', 'deploy-backup-maintenance.timer', 'deploy-backup-health.timer')

    def monitor_outbox(self):
        raw = self.remote('worker', 'python3', '-c', "import json\nfrom pathlib import Path\ns=json.loads(Path('/home/podman/.local/state/deploy/monitor-worker/state/control.json').read_text())\nprint(json.dumps({'outbox':s.get('outbox') or [], 'needs_catchup':s.get('needs_catchup',False)}))").stdout
        return json.loads(raw)

    def provider_receipt_count(self):
        return int(self.remote('worker', 'python3', '-c', "from pathlib import Path\nwith Path('/var/lib/deploy-e2e-provider/receipts.jsonl').open() as stream: print(sum(1 for _ in stream))", root=True).stdout)

    def provider_receipts_since(self, offset):
        # Long runs must not copy the complete, ever-growing provider history
        # into another command log on every poll.
        raw = self.remote('worker', 'python3', '-c', "from pathlib import Path\nimport itertools,sys\nwith Path('/var/lib/deploy-e2e-provider/receipts.jsonl').open() as stream:\n for line in itertools.islice(stream,int(sys.argv[1]),None): print(line,end='')", str(offset), root=True).stdout
        return [json.loads(line) for line in raw.splitlines()]

    def shared_contract_refusals(self):
        original = copy.deepcopy(self.inventory['servers']['worker'])
        def authority():
            manifest = self.remote('worker', 'sha256sum', '/home/podman/.local/share/deploy/notification-worker/installation/installation.json').stdout.strip()
            services = self.remote('worker', 'systemctl', '--user', 'show', 'deploy-notification-worker.service',
                                   'deploy-monitor-worker.service', '--property=Id,MainPID,ActiveState').stdout
            grants = self.remote('app', 'sha256sum', '/home/podman/.ssh/authorized_keys').stdout.strip()
            return (manifest, services, grants, self.runtime(), self.monitor_status()['state']['reservation'])
        before = authority()
        target = self.operator+'/e2e-alternate-chat'
        self.remote('worker', 'python3', '-c', "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.write_text('7654322'); p.chmod(0o600)", target)
        try:
            for variant in ('destination', 'freshness', 'consumer-activity'):
                changed = copy.deepcopy(original)
                if variant == 'destination':
                    changed['notification_worker']['providers']['telegram']['chat_id_file'] = target
                elif variant == 'freshness':
                    changed['monitor_worker']['stale_after'] = '45s'
                else:
                    changed['monitor_worker']['enabled'] = False
                self.inventory['servers']['worker'] = changed
                self.save_inventory()
                self.reject('notification-worker', 'apply', 'worker', contains='monitoring shares this gateway')
                assert authority() == before, 'refused shared change modified producer/gateway authority or service activity'
                self.case('NOT-13', 'shared-'+variant+'-refusal', 'unsupported shared '+variant+' change is refused before changing gateway manifest, source grants, worker identity or running service processes', profile='C+T+F')
        finally:
            self.inventory['servers']['worker'] = original
            self.save_inventory()
            self.remote('worker', 'rm', '--', target)
        assert self.pull_rows(self.capture()[0], 'after-shared-contract-refusals') == self.expected

    def gateway_outage_backlog(self):
        def messages(state):
            return {m['id']:m for frame in (state.get('outbox') or []) for m in (frame.get('messages') or [])}
        def condition(wanted):
            selected = [s for k,s in self.monitor_status()['subjects'].items() if k.startswith('probe/todo-')]
            return len(selected)==2 and all(s['condition']==wanted for s in selected)
        self.poll(lambda: condition('ok'), 60)
        self.poll(lambda: not self.monitor_outbox()['outbox'] and not self.monitor_outbox()['needs_catchup'], 60)
        before = self.monitor_status()['state']
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-notification-worker.service')
        offset = len(self.provider_receipts())
        stopped_at = time.monotonic()
        try:
            self.remote('app', 'systemctl', '--user', 'stop', 'todo-e2e.service')
            try:
                self.poll(lambda: condition('critical'), 60)
                queued = messages(self.monitor_outbox())
                assert len(queued) >= 2
            finally:
                self.remote('app', 'systemctl', '--user', 'start', 'todo-e2e.service')
            self.poll(lambda: condition('ok'), 60)
            assert self.pull_rows(self.capture()[0], 'gateway-offline-capture-'+self.root.name) == self.expected
            healthy = self.monitor_status()['state']
            assert healthy['last_cycle'] > before['last_cycle'] and healthy.get('delivery_error')
            queued.update(messages(self.monitor_outbox()))
            assert any('recovery' in m['text'].lower() for m in queued.values())
            self.remote('worker', 'systemctl', '--user', 'restart', 'deploy-monitor-worker.service')
            self.poll(lambda: self.monitor_status()['state']['last_cycle'] > healthy['last_cycle'], 30)
            retained = messages(self.monitor_outbox())
            assert all(retained.get(key)==message for key,message in queued.items())
            # Recovery expires with evidence freshness. Failure reports remain
            # historical events and may still be delivered with their original
            # observation time; a catch-up summary establishes current state.
            newest = max(m['observed_at'] for m in queued.values())
            import datetime
            expiry = datetime.datetime.fromisoformat(newest.replace('Z','+00:00')).timestamp()+35
            while time.time() < expiry:
                time.sleep(1)
            assert len(self.provider_receipts()) == offset
            self.case('NOT-04', 'gateway-offline-producer-restart', 'actual gateway outage preserves immutable monitor reports across producer restart while capture, restore and fresh observations continue', profile='C+T+F', outage_seconds=round(time.monotonic()-stopped_at,3))
        finally:
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-notification-worker.service')
        self.poll(lambda: not self.monitor_outbox()['outbox'] and not self.monitor_outbox()['needs_catchup'], 90)
        def summaries():
            return [r for r in self.provider_receipts()[offset:] if r['outcome']=='accepted'
                    and 'Current monitoring after delivery backlog:' in r['payload']['text']]
        self.poll(summaries, 60)
        assert len(summaries()) == 1
        receipts = [r for r in self.provider_receipts()[offset:] if r['outcome']=='accepted']
        expired = {key:message for key,message in queued.items() if message['kind']=='recovery'}
        historical = {key:message for key,message in queued.items() if message['kind']=='failure'}
        assert expired and historical
        assert all(not any(message['text'] in receipt['payload']['text'] for receipt in receipts) for message in expired.values())
        assert all(sum(message['text'] in receipt['payload']['text'] for receipt in receipts)==1 for message in historical.values())
        jobs = {job['id']:job for job in self.gateway_jobs()}
        assert set(queued) <= set(jobs), 'expired report identities disappeared'
        assert all(jobs[key]['state'] != 'provider_accepted' for key in expired)
        assert all(jobs[key]['state'] == 'provider_accepted' for key in historical)
        cursor = self.monitor_status()['state']['receipt_cursor']
        assert cursor['identity'] == before['receipt_cursor']['identity']
        assert cursor['position'] > before['receipt_cursor']['position']
        self.remote('worker', 'systemctl', '--user', 'restart', 'deploy-monitor-worker.service')
        self.poll(lambda: self.monitor_status()['state']['receipt_cursor']['position'] >= cursor['position'], 30)
        assert len(summaries()) == 1
        self.case('NOT-05', 'expired-backlog-current-summary', 'gateway recovery preserves historical failure reports, suppresses expired recovery and emits one current summary; report identities and the receipt cursor survive producer restart', profile='C+T+F')

    def monitoring_policy_identity(self):
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        policy = self.inventory['servers']['worker']['monitor_worker']
        def samples():
            for _ in range(3):
                time.sleep(5)
                self.cli('monitor-worker', 'run', 'worker')
        try:
            for variant in ('endpoint', 'criterion'):
                name = 'e2e-policy-'+variant
                key = 'probe/'+name
                policy['probes'][name] = {'kind':'http', 'url':'http://app:8080/missing-policy-endpoint'} if variant == 'endpoint' else {
                    'kind':'http', 'url':'http://app:8080/healthz', 'status_min':500, 'status_max':599}
                self.save_inventory()
                self.cli('monitor-worker', 'apply', 'worker', timeout=300)
                samples()
                before = self.monitor_status()
                old = before['subjects'][key]
                assert old['condition'] == 'critical' and old['incident']
                if variant == 'endpoint':
                    policy['probes'][name]['url'] = 'http://app:8080/healthz'
                else:
                    policy['probes'][name].update(status_min=200, status_max=299)
                self.save_inventory()
                self.cli('monitor-worker', 'apply', 'worker', timeout=300)
                changed = self.monitor_status()
                assert changed['state']['reservation'] == before['state']['reservation']
                assert not changed['state'].get('qualified_hash') and not changed['state']['active']
                retired = changed['subjects'][key]
                assert retired['condition'] == 'retired' and retired['incident'] == old['incident'], retired
                assert retired['reason'] == 'policy_removed'
                epoch = changed['state']['subject_epochs'][key]
                assert epoch and epoch != before['state']['subject_epochs'].get(key)
                samples()
                current = self.monitor_status()
                new = current['subjects'][key+'/'+epoch]
                assert new['condition'] == 'ok' and not new.get('incident'), new
                assert not [job for job in self.gateway_jobs() if key+':' in job['text'] and 'recovery' in job['text'].lower()]
                self.case('MON-12', 'changed-'+variant+'-retirement', 'changing a real HTTP '+variant+' retires the old incident and creates a new healthy subject without claiming the old endpoint recovered', profile='C+T+F')
        finally:
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            samples()
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')

    def gateway_jobs(self):
        # Independent read-only oracle: do not obtain a producer receipt cursor
        # or edit gateway authority to force a desired state.
        result = self.remote("worker", "python3", "-c", r'''
import json,sqlite3
db=sqlite3.connect('file:/home/podman/.local/state/deploy/notification-worker/state/state.db?mode=ro',uri=True,timeout=3)
rows=[]
for body,state,tries,attempt in db.execute('SELECT body,state,tries,attempt FROM messages'):
    message=json.loads(body)
    rows.append(dict(id=message['id'],text=message['text'],kind=message['kind'],subject=message['subject'],incidents=message.get('incident_refs') or [],state=state,tries=tries,attempt=attempt))
print(json.dumps(rows))
''')
        return json.loads(result.stdout)

    def managed_provider_faults(self):
        def mode(value):
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath('/var/lib/deploy-e2e-provider/mode').write_text(sys.argv[1])", value, root=True)
        def recovered():
            return all(s["condition"] == "ok" for k, s in self.monitor_status()["subjects"].items() if k.startswith("probe/todo-"))
        for fault, state, identifier in (("500", "retry_wait", "TEL-03"), ("401", "blocked", "TEL-04"),
                                         ("truncated-reply", "ambiguous", "TEL-05"), ("lost-reply", "ambiguous", "TEL-05")):
            self.poll(recovered, 90)
            before = {j["id"] for j in self.gateway_jobs()}
            offset = len(self.provider_receipts())
            mode(fault)
            self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
            try:
                def failed():
                    return [j for j in self.gateway_jobs() if j["id"] not in before and j["state"] == state and "failure" in j["text"].lower()]
                self.poll(failed, 120)
                job = failed()[0]
                observed = [r for r in self.provider_receipts()[offset:] if r["outcome"] == fault and job["text"] in r["payload"]["text"]]
                assert observed, "durable job lacks an independently observed provider request"
                payload = observed[0]["payload"]
                self.remote("worker", "systemctl", "--user", "restart", "deploy-notification-worker.service")
                mode("ok")
                def current():
                    return next(j for j in self.gateway_jobs() if j["id"] == job["id"])
                if fault == "500":
                    self.poll(lambda: current()["state"] == "provider_accepted", 120)
                    accepted = [r for r in self.provider_receipts()[offset:] if r["outcome"] == "accepted" and r["payload"] == payload]
                    assert len(accepted) == 1 and current()["tries"] > job["tries"]
                else:
                    # Observe beyond ordinary retry eligibility and across a
                    # process restart while fresh producer evidence continues.
                    deadline = time.monotonic() + 35
                    while time.monotonic() < deadline:
                        retained = current()
                        assert (retained["state"], retained["tries"], retained["attempt"]) == (job["state"], job["tries"], job["attempt"])
                        assert not [r for r in self.provider_receipts()[offset:] if r["outcome"] == "accepted" and r["payload"] == payload]
                        time.sleep(2)
                self.case(identifier, "managed-" + fault + "-restart", "real gateway retains " + state + " after " + fault + " and restart; only definite transient failures retry", profile="C+T+F")
            finally:
                mode("ok")
                self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
        self.poll(recovered, 90)


    def gateway_peer_isolation(self):
        # Exercise filesystem protection first, then expose only the socket
        # inode inside this disposable server to reach SO_PEERCRED rejection.
        # No provider input or private state directory becomes accessible.
        path = self.remote('worker', 'python3', '-c', r'''
from pathlib import Path
import json,shlex
unit=Path('/home/podman/.config/systemd/user/deploy-notification-worker.service').read_text()
args=next(shlex.split(line.removeprefix('ExecStart=')) for line in unit.splitlines() if line.startswith('ExecStart='))
root=Path(args[args.index('--root')+1])
manifest=json.loads((root/'installation.json').read_text())
assert manifest['revision']==args[args.index('--revision')+1]
print(manifest['paths']['socket'])
''').stdout.strip()
        ping = r'''
import errno,json,socket,sys
mode=sys.argv[2]
with socket.socket(socket.AF_UNIX,socket.SOCK_STREAM) as connection:
 connection.settimeout(3)
 if mode=='private-denied':
  try: connection.connect(sys.argv[1])
  except PermissionError: sys.exit(0)
  raise AssertionError('foreign UID reached private socket')
 connection.connect(sys.argv[1])
 try:
  connection.sendall(b'{"v":1,"op":"system.ping"}\n')
  response=connection.recv(8192)
 except (BrokenPipeError,ConnectionResetError): response=b''
 if mode=='peer-denied': assert response==b'',response
 else: assert json.loads(response)['result']['alive'] is True
'''
        def foreign(socket_path, mode):
            self.podman('exec', '--user', '1001:1001', self.name+'-worker', 'python3', '-c', ping, socket_path, mode)
        self.remote('worker', 'python3', '-c', ping, path, 'owner')
        foreign(path, 'private-denied')
        exposed = '/tmp/e2e-gateway-peer.sock'
        self.remote('worker', 'touch', exposed, root=True)
        self.remote('worker', 'mount', '--bind', path, exposed, root=True)
        try:
            self.remote('worker', 'chmod', '666', path)
            self.remote('worker', 'python3', '-c', ping, exposed, 'owner')
            foreign(exposed, 'peer-denied')
            self.remote('worker', 'python3', '-c', ping, exposed, 'owner')
        finally:
            self.remote('worker', 'chmod', '600', path)
            self.remote('worker', 'umount', exposed, root=True)
            self.remote('worker', 'rm', '--', exposed, root=True)
        self.remote('worker', 'python3', '-c', ping, path, 'owner')
        assert self.remote('worker', 'systemctl', '--user', 'is-active', '--quiet', 'deploy-notification-worker.service', check=False).returncode == 0
        self.case('SEC-08', 'actual-foreign-uid-gateway-socket', 'actual gateway rejects another Unix UID both at the private directory and through an explicitly exposed fixture socket; owner requests remain usable', profile='C+F')

    def gateway_storage_unavailable(self):
        # A read-only bind mount changes only this realm's gateway state. Keep
        # the original inode/data so recovery tests use the same database.
        state = '/home/podman/.local/state/deploy/notification-worker/state'
        offset = self.provider_receipt_count()
        identity = self.monitor_status()['state']['reservation']
        mounted = False
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-notification-worker.service')
        try:
            self.remote('worker', 'mount', '--bind', state, state, root=True)
            mounted = True
            self.remote('worker', 'mount', '-o', 'remount,bind,ro', state, root=True)
            self.remote('worker', 'python3', '-c', "from pathlib import Path\nimport errno,sys\ntry: (Path(sys.argv[1])/'e2e-write-probe').write_text('no')\nexcept OSError as e: assert e.errno==errno.EROFS,e\nelse: raise AssertionError('gateway storage remained writable')", state)
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-notification-worker.service', check=False)
            assert self.pull_rows(self.capture()[0], 'gateway-storage-unavailable')==self.expected
            self.remote('app', 'systemctl', '--user', 'stop', 'todo-e2e.service')
            try:
                self.poll(lambda: any(s['condition']=='critical' for k,s in self.monitor_status()['subjects'].items() if k.startswith('probe/todo-')), 60)
                self.poll(lambda: self.monitor_outbox()['outbox'] and self.monitor_status()['state'].get('delivery_error'), 30)
                queued = self.monitor_outbox()['outbox']
                assert self.provider_receipt_count()==offset
                assert self.monitor_status()['state']['reservation']==identity
                self.case('NOT-11', 'kernel-readonly-gateway-state', 'kernel read-only gateway state prevents accepted delivery while the producer retains its outbox and capture/restore continue with unchanged producer identity', profile='C+T+F')
            finally:
                self.remote('app', 'systemctl', '--user', 'start', 'todo-e2e.service')
        finally:
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-notification-worker.service')
            if mounted:
                self.remote('worker', 'umount', state, root=True)
            self.remote('worker', 'systemctl', '--user', 'reset-failed', 'deploy-notification-worker.service')
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-notification-worker.service')
        self.poll(lambda: not self.monitor_outbox()['outbox'] and not self.monitor_outbox()['needs_catchup'], 90)
        assert self.monitor_status()['state']['reservation']==identity
        ids = {m['id'] for frame in queued for m in (frame.get('messages') or [])}
        assert ids and ids <= {job['id'] for job in self.gateway_jobs()}
        self.case('NOT-11', 'gateway-storage-recovery', 'restoring writable gateway storage drains retained report identities through the same gateway database and producer reservation', profile='C+T+F')

    def gateway_protocol_boundaries(self):
        from pathlib import Path
        path = self.operator+'/gateway-boundaries.py'
        self.copy(Path(__file__).with_name('gateway_boundaries.py'),'worker',path)
        self.remote('worker','chown','1000:1000',path,root=True)
        self.poll(lambda: not self.monitor_outbox()['outbox'] and not self.monitor_outbox()['needs_catchup'],60)
        self.remote('worker','systemctl','--user','stop','deploy-monitor-worker.service')
        try:
            result = self.remote('worker','python3',path)
            for line in result.stdout.splitlines():
                identifier,variant=line.split(' ',1)
                self.case(identifier,'actual-rpc-'+variant,'actual gateway RPC '+variant+' preserves committed producer sequence, status and immutable message attempts',profile='C+T+F')
        finally:
            self.remote('worker','systemctl','--user','start','deploy-monitor-worker.service')

    def gateway_sigkill_after_acceptance(self):
        def gateway_pid():
            value = self.remote('worker','systemctl','--user','show','deploy-notification-worker.service','--property=MainPID','--value').stdout.strip()
            return int(value) if value.isdecimal() else 0
        def condition(wanted):
            subjects = [row for key,row in self.monitor_status()['subjects'].items() if key.startswith('probe/todo-')]
            return len(subjects)==2 and all(row['condition']==wanted for row in subjects)
        self.poll(lambda: condition('ok'),60)
        self.poll(lambda: not self.monitor_outbox()['outbox'] and not self.monitor_outbox()['needs_catchup'],60)
        time.sleep(61)  # Respect the production restart-rate bound.
        offset = self.provider_receipt_count()
        before_pid = gateway_pid()
        assert before_pid > 0
        self.remote('worker','python3','-c',"from pathlib import Path\np=Path('/var/lib/deploy-e2e-provider'); (p/'release-held').unlink(missing_ok=True); (p/'mode').write_text('hold-reply')",root=True)
        self.remote('app','systemctl','--user','stop','todo-e2e.service')
        try:
            def held():
                return [r for r in self.provider_receipts_since(offset) if r['outcome']=='hold-reply' and 'failure' in r['payload']['text'].lower()]
            self.poll(held,90)
            receipt = held()[0]
            sending = [job for job in self.gateway_jobs() if job['state']=='sending' and job['text'] in receipt['payload']['text']]
            assert len(sending)==1, sending
            job = sending[0]
            self.remote('worker','systemctl','--user','kill','--kill-whom=main','--signal=KILL','deploy-notification-worker.service')
            self.remote('worker','python3','-c',"from pathlib import Path\np=Path('/var/lib/deploy-e2e-provider'); (p/'mode').write_text('ok'); (p/'release-held').touch()",root=True)
            self.poll(lambda: gateway_pid() not in (0,before_pid),30)
            self.poll(lambda: next(row for row in self.gateway_jobs() if row['id']==job['id'])['state']=='ambiguous',30)
            retained = next(row for row in self.gateway_jobs() if row['id']==job['id'])
            assert job['attempt'] and retained['tries']==job['tries']==1
            assert sum(r['payload']==receipt['payload'] for r in self.provider_receipts_since(offset))==1
            self.case('NOT-06','actual-sigkill-after-provider-observation','actual gateway SIGKILL after the TLS sink receives the payload but before its reply leaves a durable ambiguous attempt through automatic systemd restart',profile='C+T+F')
            time.sleep(61)
            before_pid = gateway_pid()
            self.remote('worker','systemctl','--user','restart','deploy-notification-worker.service')
            self.poll(lambda: gateway_pid() not in (0,before_pid),30)
            self.poll(lambda: next(row for row in self.gateway_jobs() if row['id']==job['id'])['state']=='ambiguous',30)
            # Observe beyond a complete provider request timeout; reading the
            # unchanged database immediately after Type=simple starts is weak.
            time.sleep(15)
            assert next(row for row in self.gateway_jobs() if row['id']==job['id'])==retained
            assert sum(r['payload']==receipt['payload'] for r in self.provider_receipts_since(offset))==1
            self.case('TEL-05','ambiguous-process-death-no-resend','a second actual gateway restart preserves the same unresolved send attempt and never repeats its provider payload',profile='C+T+F')
        finally:
            self.remote('worker','python3','-c',"from pathlib import Path\np=Path('/var/lib/deploy-e2e-provider'); (p/'mode').write_text('ok'); (p/'release-held').touch()",root=True)
            self.remote('app','systemctl','--user','start','todo-e2e.service')
        self.poll(lambda: condition('ok'),60)
        assert self.pull_rows(self.capture()[0],'after-gateway-sigkill')==self.expected
