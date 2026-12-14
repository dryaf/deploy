"""Additional catalog cases against real disposable servers.

Faults affect only run-owned files, processes and SSH grants. Explicit F profiles
use a separate test admission helper; production code has no bypass. Each variant reports its own ID;
passing a variant does not imply completion of the entire catalog family.
"""
import json
import time


class CatalogScenarios:
    def case(self, identifier, variant, description, **details):
        self.record(description, catalog_id=identifier, variant=variant, **details)

    def fixture_admission(self, scope):
        result = self.remote("worker", self.operator + "/fixture-admission", scope, self.name)
        evidence = json.loads(result.stdout)
        assert evidence["synthetic"] and evidence["profile"] == "F" and evidence["run"] == self.name
        (self.root / (scope + "-synthetic-admission.json")).write_text(json.dumps(evidence, indent=2))

    def administrator_ssh(self):
        # Non-default transport remains in use for subsequent application
        # updates, monitor enrollment and backup capture in this realm.
        self.remote("app", "python3", "-c", "from pathlib import Path\nPath('/etc/ssh/sshd_config.d/02-e2e-port.conf').write_text('Port 2222\\n')", root=True)
        self.remote("app", "sshd", "-t", root=True)
        self.remote("app", "systemctl", "restart", "sshd", root=True)
        public = self.remote("app", "cat", "/etc/ssh/ssh_host_ed25519_key.pub", root=True).stdout.split()
        self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.write_text(p.read_text()+sys.argv[2])", self.operator + "/known_hosts", "\n[app]:2222 " + " ".join(public[:2]) + "\n")
        self.inventory["servers"]["app"]["ssh_port"] = 2222
        self.save_inventory()
        key = self.operator + "/unrelated-admin-key"
        socket = self.operator + "/ssh-agent.sock"
        self.remote("worker", "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
        self.remote("worker", "systemd-run", "--user", "--unit=e2e-ssh-agent", "--collect", "ssh-agent", "-D", "-a", socket)
        self.poll(lambda: self.remote("worker", "test", "-S", socket, check=False).returncode == 0, 15)
        def inspect():
            return self.remote("worker", "env", "SSH_AUTH_SOCK=" + socket, self.operator + "/deploy", "--servers", self.operator + "/server.yaml", "ls", "--json", "app", check=False)
        original = self.inventory["servers"]["app"]["ssh_key"]
        try:
            self.remote("worker", "env", "SSH_AUTH_SOCK=" + socket, "ssh-add", key)
            result = inspect()
            assert result.returncode == 0 and json.loads(result.stdout)["complete"], result.stdout
            self.case("ENV-04", "non-default-port-unrelated-agent", "actual inventory SSH uses the configured administrator identity and pinned trust on port 2222 despite an unrelated loaded agent", profile="C")
            # Even an agent carrying the valid identity cannot rescue an
            # explicitly incorrect administrator key.
            self.remote("worker", "env", "SSH_AUTH_SOCK=" + socket, "ssh-add", original)
            self.inventory["servers"]["app"]["ssh_key"] = key
            self.save_inventory()
            result = inspect()
            assert result.returncode != 0 and "inventory probe failed" in result.stdout.lower(), result.stdout
            assert self.http("/api/todos") == self.expected
            self.case("ENV-04", "no-administrator-agent-fallback", "wrong explicit administrator key is refused despite a valid agent identity; application data and activity remain usable", profile="C")
        finally:
            self.inventory["servers"]["app"]["ssh_key"] = original
            self.save_inventory()
            self.remote("worker", "systemctl", "--user", "stop", "e2e-ssh-agent.service")
        # OpenSSH parses -o values again after argv parsing. Spaces in the
        # trust-file value must remain one path at that second boundary.
        admin = self.inventory["servers"]["app"]
        for field, suffix in (("ssh_key", "administrator key with spaces"), ("ssh_known_hosts", "administrator trust with spaces")):
            destination = self.operator + "/" + suffix
            self.remote("worker", "cp", admin[field], destination)
            admin[field] = destination
        self.save_inventory()
        assert self.cli("ls", "--json", "app").returncode == 0
        self.case("ENV-06", "administrator-ssh-paths-with-spaces", "real SSH authentication and pinned host verification retain literal administrator key and trust paths containing spaces", profile="C")

    def automatic_pause_expiry(self):
        # Use public pause and real health timer dispatch; never edit scheduler
        # state or manually request the catch-up capture.
        # A preceding policy update stages the worker and stops its timers.
        # Requalify that exact policy before testing automatic supervision.
        self.capture(count=len(self.runtime()['sources']))
        self.fixture_admission('backup')
        self.cli('backup-worker','activate','worker')
        assert self.remote('worker','systemctl','--user','is-active','--quiet','deploy-backup-health.timer',check=False).returncode==0
        for restart in (False, True):
            before = self.backup_status()["run"]["id"]
            entries_before = {e["backup_id"] for e in self.archive()["entries"]}
            until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 30))
            self.cli("backup-worker", "pause", "--until", until, "worker")
            self.reject("backup-worker", "run", "worker", contains="paused")
            assert self.backup_status()["run"]["id"] == before
            if restart:
                self.podman("restart", self.name + "-worker", timeout=120)
                self.poll(lambda: self.remote("worker", "systemctl", "--user", "is-active", "deploy-backup-health.timer", check=False).returncode == 0, 60)
            def complete():
                state = self.backup_status()
                run = state["run"]
                return state["paused_until"].startswith("0001-") and run["id"] != before and run["complete"] and not run["finished_at"].startswith("0001-")
            self.poll(complete, 150)
            completed = self.backup_status()["run"]["id"]
            after = self.archive()["entries"]
            entries = [e for e in after if e["backup_id"] not in entries_before]
            assert len(entries) == len(self.runtime()["sources"]), entries
            entry = next(e for e in entries if e["source_alias"] == "app")
            assert self.pull_rows(entry, "automatic-pause-expiry-" + str(restart)) == self.expected
            # A second real supervisor invocation cannot repeat the completed
            # catch-up. It is safe to trigger health, which is not a capture.
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-health.service")
            assert self.backup_status()["run"]["id"] == completed
            self.case("SCH-06", "automatic-pause-expiry" + ("-worker-restart" if restart else ""), "actual supervisor clears expired pause and completes one restorable catch-up" + (" across worker restart" if restart else ""), profile="C+F")

    def scheduled_captures(self):
        # Earlier policy/retention cases can invalidate the prior manual run's
        # configuration hash. Activation requires a fresh pass of this policy.
        self.capture(count=len(self.runtime()["sources"]))
        self.fixture_admission("backup")
        previous = self.backup_status()["run"]["id"]
        # Persistent=true must react to a real missed occurrence. Change only
        # this run's timer timestamp, never the host clock or generated unit.
        self.remote("worker", "python3", "-c", r'''
from pathlib import Path
import os,time
p=Path('/home/podman/.local/share/systemd/timers/stamp-deploy-backup.timer')
p.parent.mkdir(parents=True,exist_ok=True); p.touch(mode=0o600); os.utime(p,(time.time()-7200,time.time()-7200))
''')
        self.cli("backup-worker", "activate", "worker")
        def triggered():
            run = self.backup_status()["run"]
            return run["id"] != previous and run["complete"] and not run["finished_at"].startswith("0001-")
        self.poll(triggered, 150)
        trigger = self.remote("worker", "systemctl", "--user", "show", "deploy-backup.timer", "--property=LastTriggerUSec", "--value").stdout.strip()
        assert trigger and trigger != "n/a", trigger
        self.poll(lambda: self.remote("worker", "systemctl", "--user", "show", "deploy-backup.service", "--property=ActiveState", "--value").stdout.strip() == "inactive", 30)
        latest = max((e for e in self.archive()["entries"] if e["source_alias"] == "app"), key=lambda e: e["publication_sequence"])
        assert self.pull_rows(latest, "timer-capture") == self.expected
        self.case("SCH-01", "persistent-systemd-timer", "actual backup timer catches a missed occurrence and publishes a restorable snapshot after synthetic fixture admission", profile="C+F")

    def reporting_workers(self):
        # Monitor apply reserves its own identity before recursively reserving
        # backup; the gateway must see the complete declared consumer set.
        staged = self.cli("monitor-worker", "apply", "worker", timeout=300, check=False)
        assert staged.returncode == 0 or "qualification_required" in staged.stdout, staged.stdout
        self.fixture_admission("notification")
        # Real operator observations take longer than the manager's default
        # start-rate window. Synthetic admission must not compress several
        # valid staged transitions into that window or disable the limiter.
        time.sleep(61)
        self.cli("backup-worker", "apply", "worker", timeout=300)
        self.cli("monitor-worker", "apply", "worker", timeout=300)
        self.baseline = self.capture()[0]
        self.baseline_rows = list(self.expected)
        for _ in range(3):
            self.cli("monitor-worker", "run", "worker")
            time.sleep(5)
        self.cli("monitor-worker", "qualify", "worker")
        self.cli("monitor-worker", "activate", "worker")
        self.case("NOT-01", "real-managed-enrollment", "real backup and monitor producers connect to the actual managed gateway after explicit synthetic admission", profile="C+T+F")

    def provider_receipts(self):
        raw = self.remote("worker", "cat", "/var/lib/deploy-e2e-provider/receipts.jsonl", root=True).stdout
        return [json.loads(line) for line in raw.splitlines()]

    def managed_reporting(self):
        def accepted_since(offset, word):
            return [r for r in self.provider_receipts()[offset:] if r.get("outcome", "accepted") == "accepted" and word.lower() in r["payload"]["text"].lower()]
        targets = ('probe/todo-http', 'probe/todo-service')
        self.poll(lambda: all(self.monitor_status()['subjects'][key]['condition']=='ok' for key in targets), 60)
        before = len(self.provider_receipts())
        self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
        try:
            # Earlier policy cases can still have historical failure reports
            # in transit. Bind this assertion to the actual induced incidents.
            self.poll(lambda: all(self.monitor_status()['subjects'][key]['condition']=='critical' for key in targets), 60)
            subjects = self.monitor_status()['subjects']
            incidents = {key:subjects[key]['incident'] for key in targets}
            assert all(incidents.values())
            def delivered(kind):
                jobs = [job for job in self.gateway_jobs() if job['kind']==kind and job['state']=='provider_accepted'
                        and any(ref['subject'] in incidents and ref['id']==incidents[ref['subject']] for ref in job['incidents'])]
                receipts = accepted_since(before, 'monitor')
                return (set(job['subject'] for job in jobs)==set(targets)
                        and all(sum(job['text'] in row['payload']['text'] for row in receipts)==1 for job in jobs))
            self.poll(lambda: delivered('failure'), 120)
            self.case("NOT-02", "monitor-incident-through-gateway", "actual application outage travels through monitor, durable outbox, gateway and real Telegram adapter with matching incident identities", profile="C+T+F")
        finally:
            self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
        self.poll(lambda: all(self.monitor_status()['subjects'][key]['condition']=='ok' for key in targets), 45)
        self.poll(lambda: delivered('recovery'), 90)
        self.case("NOT-02", "monitor-recovery-through-gateway", "debounced recovery for the same induced incidents reaches the provider exactly once after the actual application returns", profile="C+T+F")
        before = len(self.provider_receipts())
        self.remote("app", "systemctl", "stop", "sshd", root=True)
        try:
            self.capture(failures=True, count=0)
            self.poll(lambda: accepted_since(before, "backup"), 120)
            source_id = self.runtime()["sources"][0]["source_id"]
            assert any(source_id in r["payload"]["text"] and "Incident " in r["payload"]["text"] for r in accepted_since(before, "backup"))
            self.case("NOT-01", "backup-incident-through-gateway", "source outage reaches the gateway as a backup producer incident independently of monitoring", profile="C+T+F")
            self.poll(lambda: any("failure" in r["payload"]["text"] for r in accepted_since(before, "monitor")), 60)
            self.case("NOT-03", "simultaneous-source-outage", "the same SSH outage produces separately identified backup and monitor reports", profile="C+T+F")
        finally:
            self.remote("app", "systemctl", "start", "sshd", root=True)
        assert self.pull_rows(self.capture()[0], "reporting-recovery") == self.expected
        self.case("NOT-01", "backup-data-after-delivery", "incident delivery leaves source data and archive recovery usable", profile="C+T+F")
        # Definite provider rejection is retryable, including across an actual
        # managed-service restart. Capture continues while delivery is delayed.
        offset = len(self.provider_receipts())
        self.remote("worker", "python3", "-c", "from pathlib import Path\nPath('/var/lib/deploy-e2e-provider/mode').write_text('429')", root=True)
        self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
        try:
            def rejected():
                return [r for r in self.provider_receipts()[offset:] if r["outcome"] == "429" and "monitor" in r["payload"]["text"].lower() and "failure" in r["payload"]["text"].lower()]
            self.poll(rejected, 90)
            first = rejected()[0]
            self.remote("worker", "systemctl", "--user", "restart", "deploy-notification-worker.service")
            assert self.pull_rows(self.capture()[0], "while-provider-rejected") == self.expected
            self.case("NOT-04", "capture-during-provider-rejection", "backup capture and restore continue while the real adapter receives provider rate limits", profile="C+T+F")
            self.remote("worker", "python3", "-c", "from pathlib import Path\nPath('/var/lib/deploy-e2e-provider/mode').write_text('ok')", root=True)
            def delivered():
                return [r for r in self.provider_receipts()[offset:] if r["outcome"] == "accepted" and r["payload"] == first["payload"]]
            self.poll(delivered, 90)
            assert len(delivered()) == 1
            assert delivered()[0]["monotonic_ns"] - first["monotonic_ns"] >= 8_000_000_000
            self.case("TEL-02", "managed-rate-limit-restart", "managed gateway retains Telegram retry deadline across real service restart and sends once when eligible", profile="C+T+F")
        finally:
            self.remote("worker", "python3", "-c", "from pathlib import Path\nPath('/var/lib/deploy-e2e-provider/mode').write_text('ok')", root=True)
            self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")

    def artifact_refusals(self):
        before = self.runtime()
        original = self.remote("worker", "cat", self.operator + "/workers/catalog.json").stdout
        for variant in ("bad-checksum", "missing-architecture", "path-traversal", "mutable-image", "unknown-schema"):
            changed = json.loads(original)
            if variant == "bad-checksum":
                changed["linux"]["amd64"]["helper"]["sha256"] = "0" * 64
            elif variant == "missing-architecture":
                changed["linux"]["arm64"] = changed["linux"].pop("amd64")
            elif variant == "path-traversal":
                changed["linux"]["amd64"]["helper"]["file"] = "../deploy"
            elif variant == "mutable-image":
                changed["linux"]["amd64"]["backup_image"] = "localhost/incorrect:latest"
            else:
                changed["version"] = 99
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", self.operator + "/workers/catalog.json", json.dumps(changed))
            try:
                self.reject("backup-worker", "apply", "worker")
                assert self.runtime() == before
            finally:
                self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", self.operator + "/workers/catalog.json", original)
            self.cli("workers", "check", "worker")
            self.case("PKG-02", variant, "artifact " + variant + " is refused without changing the installed worker")
        helper = self.operator + "/workers/deploy"
        self.remote("worker", "cp", helper, helper + ".e2e-original")
        try:
            for variant in ("changed-helper-bytes", "non-elf-helper", "wrong-elf-architecture", "missing-helper"):
                self.remote("worker", "python3", "-c", r'''
from pathlib import Path
import hashlib,json,sys
p=Path(sys.argv[1]); variant=sys.argv[2]; catalog=p.parent/'catalog.json'
body=bytearray(Path(str(p)+'.e2e-original').read_bytes())
if variant=='changed-helper-bytes': body.extend(b'E2E-corruption')
elif variant=='non-elf-helper': body=bytearray(b'not an executable')
elif variant=='wrong-elf-architecture': body[18:20]=(183).to_bytes(2,'little')
if variant=='missing-helper': p.unlink()
else: p.write_bytes(body)
if variant in ('non-elf-helper','wrong-elf-architecture'):
    record=json.loads(catalog.read_text()); record['linux']['amd64']['helper']['sha256']=hashlib.sha256(body).hexdigest(); catalog.write_text(json.dumps(record))
''', helper, variant)
                try:
                    self.reject("backup-worker", "apply", "worker")
                    assert self.runtime() == before
                    self.case("PKG-02", variant, "actual " + variant + " is rejected before installed identity or runtime changes")
                finally:
                    self.remote("worker", "cp", helper + ".e2e-original", helper)
                    self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", self.operator + "/workers/catalog.json", original)
        finally:
            self.remote("worker", "rm", helper + ".e2e-original")
        bundle = self.operator + "/workers"
        self.remote("worker", "mount", "--bind", bundle, bundle, root=True)
        try:
            self.remote("worker", "mount", "-o", "remount,bind,ro", bundle, root=True)
            assert self.remote("worker", "touch", bundle + "/e2e-must-not-write", check=False).returncode != 0
            self.cli("workers", "check", "worker")
            self.cli("backup-worker", "apply", "worker", timeout=300)
            assert self.runtime() == before
            assert self.remote("worker", "cat", bundle + "/catalog.json").stdout == original
            self.case("PKG-05", "readonly-operator-helper-bundle", "catalog/helper verification and idempotent installation work from a kernel read-only bundle", profile="C")
        finally:
            self.remote("worker", "umount", bundle, root=True)

    def archive_listing(self):
        while len(self.archive()["entries"]) < 3:
            self.capture()
        expected = {e["backup_id"] for e in self.archive()["entries"]}
        cursor, seen = "", []
        first_cursor = None
        for _ in range(len(expected) + 1):
            args = ["backup-worker", "list", "--archive", self.archive_path, "--limit", "1"]
            if cursor:
                args.extend(("--cursor", cursor))
            page = json.loads(self.cli(*args, "--json", "worker").stdout)
            assert page["complete"] and len(page["entries"]) <= 1, page
            seen.extend(e["backup_id"] for e in page["entries"])
            cursor = page.get("next_cursor", "")
            first_cursor = first_cursor or cursor
            if not cursor:
                break
        assert len(seen) == len(set(seen)) and set(seen) == expected, seen
        self.case("ARC-14", "one-item-pages", "actual archive pagination returns every snapshot exactly once", profile="C")
        assert first_cursor
        new_entry = self.capture()[0]
        next_page = json.loads(self.cli("backup-worker", "list", "--archive", self.archive_path, "--limit", "500", "--cursor", first_cursor, "--json", "worker").stdout)
        assert new_entry["backup_id"] not in {e["backup_id"] for e in next_page["entries"]}
        for variant, extra in (("changed-filter", ("--source", "app", "--cursor", first_cursor)),
                               ("invalid-cursor", ("--cursor", "invalid!")),
                               ("zero-limit", ("--limit", "0")), ("excess-limit", ("--limit", "501"))):
            self.reject("backup-worker", "list", "--archive", self.archive_path, *extra, "worker")
            self.case("ARC-14", variant, "archive listing refuses " + variant + " without changing history", profile="C")
        assert {e["backup_id"] for e in self.archive()["entries"]} == expected | {new_entry["backup_id"]}
        self.case("ARC-14", "concurrent-publication-watermark", "pagination retains its original publication watermark while new capture succeeds", profile="C")

    def retention_reader(self):
        from pathlib import Path
        policy = self.inventory["servers"]["worker"]["backup_worker"]
        prior = policy.get("retention")
        policy["retention"] = {"keep_last": 2}
        self.save_inventory()
        self.cli("backup-worker", "apply", "worker", timeout=300)
        self.remote("worker", "systemctl", "--user", "stop", "deploy-backup-maintenance.timer", "deploy-backup-maintenance.service")
        target = self.capture()[0]
        for _ in range(3):
            self.capture()
        root = self.operator + "/leased-export-" + self.root.name
        self.remote("worker", "mkdir", root)
        self.copy(Path(__file__).with_name("export_reader.py"), "worker", root + "/reader.py")
        self.remote("worker", "chown", "1000:1000", root + "/reader.py", root=True)
        self.remote("worker", "systemd-run", "--user", "--collect", "--unit=e2e-export-reader", "python3", root + "/reader.py", root, self.operator + "/deploy", self.archive_path, target["backup_id"])
        try:
            self.poll(lambda: self.remote("worker", "test", "-f", root + "/ready", check=False).returncode == 0, 20)
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-health.service")
            until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 3600))
            self.cli("backup-worker", "pause", "--until", until, "worker")
            try:
                args = ("backup-worker", "prune", "--apply", "--source", target["header"]["attempt"]["source_id"], "--instance", "todo-e2e", "worker")
                self.cli(*args, check=False)
                assert target["backup_id"] in {e["backup_id"] for e in self.archive()["entries"]}
                assert self.remote("worker", "systemctl", "--user", "is-active", "--quiet", "e2e-export-reader.service", check=False).returncode == 0
                self.remote("worker", "touch", root + "/release")
                self.poll(lambda: self.remote("worker", "test", "-f", root + "/complete", check=False).returncode == 0, 30)
                assert self.restored_rows(root) == self.expected
                # A pin admitted after the first prune's busy observation must
                # be re-read by the next prune, rather than using stale candidates.
                pin = ('--backup', target['backup_id'], '--pin-label', 'manual/e2e-reader', '--reason', 'pin before prune retry')
                self.cli('backup-worker', 'pin', *pin, 'worker')
                self.cli(*args)
                assert target['backup_id'] in {e['backup_id'] for e in self.archive()['entries']}
                assert self.pull_rows(target, 'pin-after-busy-prune-'+self.root.name) == self.expected
                self.case('RET-06', 'pin-before-busy-prune-retry', 'a newly admitted protection pin survives the next public prune after an actual export lease made the original prune busy', profile='C')
                self.cli('backup-worker', 'unpin', *pin, 'worker')
                self.cli(*args)
                assert target["backup_id"] not in {e["backup_id"] for e in self.archive()["entries"]}
                self.case("RET-04", "real-blocked-export", "prune preserves an active export, whose exact SQLite data completes before the unpinned old snapshot is removed", profile="C")
            finally:
                self.resume_maintenance()
        finally:
            self.remote("worker", "systemctl", "--user", "stop", "e2e-export-reader.service", check=False)
            if prior is None:
                policy.pop("retention", None)
            else:
                policy["retention"] = prior
            self.save_inventory()
            self.cli("backup-worker", "apply", "worker", timeout=300)
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-maintenance.timer")

    def retention_concurrency(self):
        policy = self.inventory['servers']['worker']['backup_worker']
        prior = policy.get('retention')
        policy['retention'] = {'keep_last': 2}
        self.save_inventory()
        self.cli('backup-worker', 'apply', 'worker', timeout=300)
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-backup-maintenance.timer', 'deploy-backup-maintenance.service')
        try:
            for iteration in range(3):
                target = self.capture()[0]
                self.capture(); self.capture()
                self.remote('worker', 'systemctl', '--user', 'start', 'deploy-backup-health.service')
                self.cli('backup-worker', 'pause', '--until', time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time()+3600)), 'worker')
                base = [self.operator+'/deploy', '--servers', self.operator+'/server.yaml', 'backup-worker']
                pin = ['--backup', target['backup_id'], '--pin-label', 'manual/e2e-concurrent', '--reason', 'concurrent public pin/prune']
                prune = ['prune', '--apply', '--source', target['header']['attempt']['source_id'], '--instance', 'todo-e2e', 'worker']
                outcomes = json.loads(self.remote('worker', 'python3', '-c', r'''
import json,os,subprocess,sys
commands=json.loads(sys.argv[1]); children=[]
try:
 for command in commands:
  read,write=os.pipe()
  child=subprocess.Popen([sys.executable,'-c','import os,sys; os.read(int(sys.argv[1]),1); os.execv(sys.argv[2],sys.argv[2:])',str(read),*command],pass_fds=(read,),stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True)
  os.close(read); children.append((child,write))
 for child,write in children: os.write(write,b'x'); os.close(write)
 results=[]
 for child,_ in children:
  output,_=child.communicate(timeout=90)
  results.append({'code':child.returncode,'output':output[-8192:]})
 print(json.dumps(results))
finally:
 for child,_ in children:
  if child.poll() is None: child.kill(); child.wait()
''', json.dumps([base+['pin']+pin+['worker'], base+prune]), timeout=100).stdout)
                assert any(result['code']==0 for result in outcomes), outcomes
                remaining = {entry['backup_id'] for entry in self.archive()['entries']}
                if outcomes[0]['code']==0:
                    assert target['backup_id'] in remaining, outcomes
                    assert self.pull_rows(target, 'concurrent-pin-'+self.root.name+'-'+str(iteration)) == self.expected
                    self.cli('backup-worker', 'prune', *prune[1:])
                    assert target['backup_id'] in {entry['backup_id'] for entry in self.archive()['entries']}
                    self.cli('backup-worker', 'unpin', *pin, 'worker')
                elif target['backup_id'] in remaining:
                    # The competing writer can win only the lease, leaving no
                    # deletion. A later valid pin must still protect this data.
                    self.cli('backup-worker', 'pin', *pin, 'worker')
                    self.cli('backup-worker', *prune)
                    assert target['backup_id'] in {entry['backup_id'] for entry in self.archive()['entries']}
                    self.cli('backup-worker', 'unpin', *pin, 'worker')
                self.cli('backup-worker', *prune)
                self.case('RET-06', 'concurrent-public-pin-prune-'+str(iteration), 'independent public pin/prune processes contend from a common barrier; every acknowledged pin preserves exact data and the losing operation cannot bypass writer authority', profile='C', pin_exit=outcomes[0]['code'], prune_exit=outcomes[1]['code'])
                self.resume_maintenance()
        finally:
            if not self.backup_status()['paused_until'].startswith('0001-'):
                self.resume_maintenance()
            if prior is None: policy.pop('retention', None)
            else: policy['retention'] = prior
            self.save_inventory()
            self.cli('backup-worker', 'apply', 'worker', timeout=300)
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-backup-maintenance.timer')

    def archive_authority_faults(self):
        # Work on detached copies: neither recovery nor inspection may repair
        # ambiguous archive authority by silently inventing a replacement.
        for variant in ("missing-checkpoint", "damaged-checkpoint", "foreign-checkpoint", "missing-identity", "unknown-identity-schema"):
            archive = self.operator + "/authority-" + variant
            state = archive + "-state"
            self.remote("worker", "cp", "-a", self.archive_path, archive)
            self.remote("worker", "python3", "-c", r'''
import hashlib,json,sys
from pathlib import Path
root=Path(sys.argv[1]); variant=sys.argv[2]
p=root/('archive.json' if 'identity' in variant else 'control/recovery.json')
if variant.startswith('missing-'): p.unlink()
elif variant=='damaged-checkpoint': p.write_text('{broken')
else:
 value=json.loads(p.read_text())
 if variant=='unknown-identity-schema': value['schema']=999
 else:
  value['control']['archive_id']='a-'+'f'*32
  value['sha256']=hashlib.sha256(json.dumps(value['control'],separators=(',',':')).encode()).hexdigest()
 p.write_text(json.dumps(value))
''', archive, variant)
            def digest():
                return self.remote("worker", "python3", "-c", r'''
import hashlib,sys
from pathlib import Path
root=Path(sys.argv[1]); result=hashlib.sha256()
for p in sorted(root.rglob('*')):
 if p.is_file(): result.update(str(p.relative_to(root)).encode()+b'\0'+hashlib.sha256(p.read_bytes()).digest())
print(result.hexdigest())
''', archive).stdout
            before = digest()
            result = self.cli("backup-worker", "recover", "--archive", archive, "--apply", "--state-dir", state, "--json", "worker", check=False)
            assert result.returncode != 0, result.stdout
            assert digest() == before, "recovery changed damaged authority evidence"
            if "identity" not in variant:
                self.remote("worker", "python3", "-c", r'''
import json,sqlite3,sys
from pathlib import Path
c=sqlite3.connect('file:'+str(Path(sys.argv[1])/'worker.db')+'?mode=ro',uri=True)
assert json.loads(c.execute("select value from meta where key='mode'").fetchone()[0])=='recovery'
assert c.execute("select count(*) from meta where key in ('control','recovered_control')").fetchone()[0]==0
report=json.loads(c.execute("select value from meta where key='recovery_report'").fetchone()[0])
assert report['complete'] is False and report['diagnostics']
''', state)
                destination = archive + "-restore"
                self.cli("backup-worker", "pull", "--archive", archive, "--backup", self.baseline["backup_id"], "--output", destination, "worker")
                assert self.restored_rows(destination) == self.baseline_rows
            else:
                self.reject("backup-worker", "list", "--archive", archive, "worker")
                assert self.remote("worker", "test", "!", "-e", state, check=False).returncode == 0
            self.case("ARC-13", variant, "damaged archive authority remains unchanged; recovery refuses current writer authority for " + variant, profile="C")
        self.case("REC-10", "incomplete-control-read-recovery", "missing or conflicting control produces explicit incomplete read-mode recovery while exact historical SQLite data remains retrievable", profile="C")

    def restore_destination_refusals(self):
        target = self.operator + "/restore-private-canary"
        link = self.operator + "/restore-symlink"
        self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.mkdir(); (p/'canary').write_text('retain exact destination'); Path(sys.argv[2]).symlink_to(p)", target, link)
        for name, destination in (("existing-directory", target), ("symlink-directory", link), ("existing-file", target + "/canary")):
            self.reject("backup-worker", "pull", "--archive", self.archive_path, "--backup", self.baseline["backup_id"], "--output", destination, "worker")
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); assert sorted(x.name for x in p.iterdir())==['canary']; assert (p/'canary').read_text()=='retain exact destination'", target)
            self.case("RST-02", name, "restore refuses " + name + " and preserves exact unrelated bytes", profile="C")
        for identity in ("../control", self.baseline["backup_id"][:12], "b-" + "f" * 32):
            destination = self.operator + "/restore-invalid-selection"
            self.reject("backup-worker", "pull", "--archive", self.archive_path, "--backup", identity, "--output", destination, "worker")
            assert self.remote("worker", "test", "!", "-e", destination, check=False).returncode == 0
        assert self.pull_rows(self.baseline, "after-destination-refusals") == self.baseline_rows
        self.case("SEC-06", "restore-selection", "path, abbreviated and absent snapshot identities publish no destination; exact identity still restores", profile="C")

    def foreign_unit_refusals(self):
        before = self.runtime()
        for kind, path in (
            ("backup-worker", "/home/podman/.config/containers/systemd/deploy-backup.container"),
            ("monitor-worker", "/home/podman/.config/systemd/user/deploy-monitor-worker.service"),
            ("notification-worker", "/home/podman/.config/systemd/user/deploy-notification-worker.service"),
        ):
            original = self.remote("worker", "cat", path).stdout
            foreign = original + "\n# E2E third-party edit must survive refusal\n"
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", path, foreign)
            try:
                self.reject(kind, "apply", "worker")
                assert self.remote("worker", "cat", path).stdout == foreign
                assert self.runtime() == before
                self.case("INV-05", kind + "-foreign-unit", "apply refuses the changed " + kind + " unit and preserves third-party bytes and enrolled identities", profile="C")
            finally:
                self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", path, original)
                self.remote("worker", "systemctl", "--user", "daemon-reload")
            self.cli(kind, "apply", "worker", timeout=300)
            for link in ('symlink', 'hardlink'):
                saved = path+'.e2e-original'
                self.remote('worker', 'mv', path, saved)
                self.remote('worker', 'ln', *(['-s'] if link == 'symlink' else []), saved, path)
                try:
                    self.reject(kind, 'apply', 'worker')
                    assert self.remote('worker', 'cat', saved).stdout == original
                    assert self.remote('worker', 'cat', path).stdout == original
                    assert self.runtime() == before
                    self.case('ENV-07', kind+'-unit-'+link, 'actual apply refuses an unsafe '+link+' at the managed unit path without changing the referenced bytes or existing worker authority', profile='C')
                finally:
                    self.remote('worker', 'rm', '--', path)
                    self.remote('worker', 'mv', saved, path)
                    self.remote('worker', 'systemctl', '--user', 'daemon-reload')
                self.cli(kind, 'apply', 'worker', timeout=300)
        assert self.runtime() == before

    def sandbox_contracts(self):
        # Run the opt-in supervisor probe in this disposable supported user
        # manager, never in the developer's unrelated desktop service realm.
        executable = self.root / "notification-sandbox.test"
        self.command(["env", "CGO_ENABLED=0", "go", "test", "-tags=notificationintegration", "-c", "-o", executable,
                      "./internal/notification/install"], timeout=180)
        target = self.operator + "/notification-sandbox.test"
        self.copy(executable, "worker", target)
        self.remote("worker", "chown", "1000:1000", target, root=True)
        result = self.remote("worker", "env", "DEPLOY_QUALIFY_USER_SYSTEMD=1", target,
                             "-test.run=^TestNotificationRealUserSandbox$", "-test.v", "-test.timeout=90s", timeout=100)
        assert "--- PASS: TestNotificationUserSandboxProbe" in result.stdout
        self.case("SEC-04", "real-user-service-sandbox", "actual user service permits its state and Unix sockets while denying excluded synthetic credentials, outside writes and IP sockets", profile="C+F")

    def restricted_monitor_access(self):
        from pathlib import Path
        runtime = json.loads(self.remote("worker", "python3", "-c", r'''
from pathlib import Path
import shlex
unit=Path('/home/podman/.config/systemd/user/deploy-monitor-worker.service').read_text()
command=next(shlex.split(line.removeprefix('ExecStart=')) for line in unit.splitlines() if line.startswith('ExecStart='))
print(Path(command[command.index('--config')+1]).read_text())
''').stdout)
        source = next(s for s in self.runtime()["sources"] if s["alias"] == "app")
        path = self.operator + "/restricted-access.py"
        self.copy(Path(__file__).with_name("access.py"), "worker", path)
        result = self.remote("worker", "python3", path, json.dumps(runtime["remotes"]["app"]), json.dumps(source), timeout=180)
        for variant in result.stdout.splitlines():
            identifier = "SEC-03" if "-key-cannot-" in variant else "SEC-02" if "-no-" in variant else "MON-11"
            self.case(identifier, variant, "real restricted SSH access rejects " + variant + " while the next valid monitor collection succeeds", profile="C")
        # Require positive administrator controls so a daemon-wide refusal
        # cannot masquerade as key-specific forwarding isolation.
        executable = self.root / 'ssh-capabilities'
        self.build_executable(Path(__file__).with_name('ssh-capabilities.go'), executable)
        target = self.operator + '/ssh-capabilities'
        self.copy(executable, 'worker', target)
        configuration = '/etc/ssh/sshd_config.d/01-e2e-forwarding-control.conf'
        self.remote('app', 'python3', '-c', "from pathlib import Path; import sys; Path(sys.argv[1]).write_text('AllowAgentForwarding yes\\nX11Forwarding yes\\nXAuthLocation /usr/bin/true\\n')", configuration, root=True)
        try:
            self.remote('app', 'sshd', '-t', root=True)
            self.remote('app', 'systemctl', 'reload', 'sshd', root=True)
            monitor = runtime['remotes']['app']
            admin = dict(monitor, key_file=self.inventory['servers']['app']['ssh_key'])
            result = self.remote('worker', target, json.dumps(monitor), json.dumps(dict(monitor, key_file=source['key_file'])), json.dumps(admin), timeout=90)
            for variant in result.stdout.splitlines():
                self.case('SEC-02', variant, 'real SSH channel request refuses '+variant+' while the identical administrator request succeeds', profile='C')
        finally:
            self.remote('app', 'rm', configuration, root=True)
            self.remote('app', 'systemctl', 'reload', 'sshd', root=True)
        assert self.remote("app", "test", "!", "-e", "/home/podman/monitor-key-escaped", check=False).returncode == 0

    def archive_write_faults(self):
        # Only .incoming is replaced inside this disposable container. The
        # enrolled archive and capacity probe remain on their original ext4
        # filesystem, so these are actual write failures after admission, not
        # merely an impossible min_free_bytes preflight requirement.
        incoming = self.archive_path + "/.incoming"
        dropin = "/home/podman/.config/containers/systemd/deploy-backup.container.d/e2e-storage.conf"
        self.remote("worker", "test", "-f", "/etc/deploy-e2e", root=True)
        self.remote("worker", "systemctl", "--user", "stop", "deploy-backup-maintenance.timer")
        try:
            for variant, options in (("data-blocks", "size=4096,nr_inodes=128"), ("inodes", "size=8m,nr_inodes=2")):
                before = {e["backup_id"] for e in self.archive()["entries"]}
                self.remote("worker", "mount", "-t", "tmpfs", "-o", options + ",mode=0700,uid=1000,gid=1000", "e2e-incoming", incoming, root=True)
                try:
                    # Podman's archive bind does not include child mounts.
                    # Explicitly expose this fault filesystem to the unchanged
                    # production capture command, only in this disposable unit.
                    self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.parent.mkdir(exist_ok=True); p.write_text('[Container]\\nVolume='+sys.argv[2]+':/archive/.incoming:rw\\n')", dropin, incoming)
                    self.remote("worker", "systemctl", "--user", "daemon-reload")
                    self.remote("worker", "python3", "-c", r'''
import errno,sys
from pathlib import Path
p=Path(sys.argv[1]); kind=sys.argv[2]
try:
 if kind=='data-blocks': (p/'probe').write_bytes(b'x'*8192)
 else: (p/'probe').mkdir(); (p/'probe'/'file').touch()
except OSError as e: assert e.errno==errno.ENOSPC,e
else: raise AssertionError('fault filesystem did not produce ENOSPC')
finally:
 q=p/'probe'
 if q.is_dir(): q.rmdir()
 else: q.unlink(missing_ok=True)
''', incoming, variant)
                    self.capture(failures=True, count=0)
                    assert {e["backup_id"] for e in self.archive()["entries"]} == before
                    self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nassert not list(Path(sys.argv[1]).iterdir()),'failed capture left incoming files'", incoming)
                    assert self.pull_rows(self.baseline, "enospc-" + variant) == self.baseline_rows
                    self.case("ARC-05" if variant == "data-blocks" else "ARC-06", "incoming-" + variant,
                              "actual " + variant + " exhaustion during archive staging preserves history and cleans partial data", profile="C+F")
                finally:
                    self.remote("worker", "rm", "-f", dropin)
                    self.remote("worker", "systemctl", "--user", "daemon-reload")
                    self.remote("worker", "umount", incoming, root=True)
                assert self.pull_rows(self.capture()[0], "after-enospc-" + variant) == self.expected
        finally:
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-maintenance.timer")

    def sqlite_formats(self):
        self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
        try:
            for journal in ("delete", "wal"):
                self.remote("app", "python3", "-c", r'''
import sqlite3,sys
c=sqlite3.connect(sys.argv[1]); c.execute('pragma wal_checkpoint(truncate)')
assert c.execute('pragma journal_mode='+sys.argv[2]).fetchone()[0]==sys.argv[2]
c.execute('pragma foreign_keys=on')
c.executescript('create table e2e_parent(id integer primary key, name text unique not null);'
 'create table e2e_blob(id integer primary key, parent integer references e2e_parent(id), payload blob, amount real);'
 'create index e2e_blob_parent on e2e_blob(parent);')
with c:
 c.execute('insert into e2e_parent values (?,?)',(17,'Grüße 👋 <script>literal</script>'))
 c.execute('insert into e2e_blob values (?,?,?,?)',(23,17,bytes(range(256))*4096,3.25))
c.close()
''', self.database_path, journal)
                try:
                    entry = self.capture()[0]
                    destination = self.operator + "/format-" + journal
                    self.cli("backup-worker", "pull", "--archive", self.archive_path,
                             "--backup", entry["backup_id"], "--output", destination, "worker")
                    self.remote("worker", "python3", "-c", r'''
import sqlite3,sys
c=sqlite3.connect('file:'+sys.argv[1]+'/database.db?mode=ro',uri=True)
assert c.execute('pragma integrity_check').fetchall()==[('ok',)]
assert c.execute('pragma foreign_key_check').fetchall()==[]
assert c.execute('select * from e2e_parent').fetchall()==[(17,'Grüße 👋 <script>literal</script>')]
assert c.execute('select * from e2e_blob').fetchall()==[(23,17,bytes(range(256))*4096,3.25)]
assert c.execute("select count(*) from sqlite_master where type='index' and name='e2e_blob_parent'").fetchone()==(1,)
''', destination)
                    assert self.restored_rows(destination) == self.expected
                    self.case("CAP-03", journal + "-blobs-indexes-foreign-keys",
                              "SQLite " + journal + " snapshots preserve Unicode, BLOBs, indexes and foreign keys")
                finally:
                    self.remote("app", "python3", "-c", "import sqlite3,sys\nc=sqlite3.connect(sys.argv[1]); c.executescript('drop table e2e_blob; drop table e2e_parent;'); c.close()", self.database_path)

            self.remote("app", "python3", "-c", r'''
import sqlite3,sys
c=sqlite3.connect(sys.argv[1]); c.execute('pragma wal_checkpoint(truncate)'); c.execute('pragma journal_mode=delete')
with c: c.execute('delete from todos')
c.close()
''', self.database_path)
            try:
                entry = self.capture()[0]
                assert self.pull_rows(entry, "empty-schema") == []
                self.case("CAP-03", "empty-valid-schema", "empty valid SQLite schema remains a restorable backup")
            finally:
                self.remote("app", "python3", "-c", r'''
import sqlite3,json,sys
c=sqlite3.connect(sys.argv[1])
with c: c.executemany('insert into todos(id,title,done) values (?,?,?)',[(r['id'],r['title'],r['done']) for r in json.loads(sys.argv[2])])
c.close()
''', self.database_path, json.dumps(self.expected))
        finally:
            self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
        self.poll(lambda: self.http("/api/todos") == self.expected, 30)

    def snapshot_limits(self):
        policy = self.inventory["servers"]["worker"]["backup_worker"]
        previous = policy["max_snapshot_bytes"]
        before = {e["backup_id"] for e in self.archive()["entries"]}
        # The live main file may contain only one page while committed pages
        # remain in WAL. Measure the logical snapshot, not just main-file size.
        self.remote("app", "python3", "-c", "import sqlite3,sys\nc=sqlite3.connect('file:'+sys.argv[1]+'?mode=ro',uri=True)\nassert c.execute('pragma page_count').fetchone()[0]*c.execute('pragma page_size').fetchone()[0] > 4096\nc.close()", self.database_path)
        policy["max_snapshot_bytes"] = 4096
        self.save_inventory()
        try:
            self.cli("backup-worker", "apply", "worker", timeout=300)
            started = time.monotonic()
            self.capture(failures=True, count=0)
            assert time.monotonic() - started < 75
            assert {e["backup_id"] for e in self.archive()["entries"]} == before
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nassert not list((Path(sys.argv[1])/'.incoming').iterdir())", self.archive_path)
            assert self.pull_rows(self.baseline, "oversized-source-baseline") == self.baseline_rows
            self.case("CAP-12", "snapshot-byte-budget", "actual oversized SQLite snapshot fails within the run budget, cleans its spool and preserves existing restores", profile="C")
        finally:
            policy["max_snapshot_bytes"] = previous
            self.save_inventory()
            self.cli("backup-worker", "apply", "worker", timeout=300)
        assert self.pull_rows(self.capture()[0], "after-snapshot-limit") == self.expected

    def unsafe_source_files(self):
        self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
        self.remote("app", "python3", "-c", r'''
import sqlite3,sys
from pathlib import Path
p=Path(sys.argv[1]); c=sqlite3.connect(p); c.execute('pragma wal_checkpoint(truncate)'); c.close()
p.rename(str(p)+'.e2e-original')
''', self.database_path)
        try:
            for kind in ("symlink", "hardlink", "directory", "invalid-sqlite", "missing"):
                self.remote("app", "python3", "-c", r'''
import os,sys
from pathlib import Path
p=Path(sys.argv[1]); original=Path(str(p)+'.e2e-original'); kind=sys.argv[2]
if kind=='symlink': p.symlink_to(original)
elif kind=='hardlink': os.link(original,p)
elif kind=='directory': p.mkdir()
elif kind=='invalid-sqlite': p.write_bytes(b'not a SQLite database\n'*1024)
''', self.database_path, kind)
                before = {e["backup_id"] for e in self.archive()["entries"]}
                try:
                    self.capture(failures=True, count=0)
                    assert {e["backup_id"] for e in self.archive()["entries"]} == before
                    assert self.pull_rows(self.baseline, "unsafe-" + kind) == self.baseline_rows
                    self.case("CAP-11" if kind == "missing" else "CAP-09", kind,
                              "unsafe source " + kind + " refuses capture and preserves readable history")
                finally:
                    self.remote("app", "python3", "-c", r'''
from pathlib import Path
import sys
p=Path(sys.argv[1])
if p.is_dir() and not p.is_symlink(): p.rmdir()
else: p.unlink(missing_ok=True)
''', self.database_path)
        finally:
            self.remote("app", "mv", self.database_path + ".e2e-original", self.database_path)
            self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
        self.poll(lambda: self.http("/api/todos") == self.expected, 30)
        assert self.pull_rows(self.capture()[0], "after-unsafe-source") == self.expected

    def source_protocol(self):
        source = self.runtime()["sources"][0]
        result = self.remote("worker", "python3", "-c", r'''
import json,struct,subprocess,sys
s=json.loads(sys.argv[1])
a=['ssh','-F','/dev/null','-T','-o','BatchMode=yes','-o','IdentitiesOnly=yes','-o','IdentityAgent=none',
 '-o','StrictHostKeyChecking=yes','-o','GlobalKnownHostsFile=/dev/null','-o','ConnectTimeout=3',
 '-o','UserKnownHostsFile='+json.dumps(s['known_hosts']),'-i',s['key_file'],'-p',str(s['port']),s['user']+'@'+s['host']]
def frame(body): return struct.pack('>I',len(body))+body
cases={
 'zero-length':struct.pack('>I',0), 'oversized':struct.pack('>I',65537),
 'truncated-length':b'\x00\x01', 'truncated-body':struct.pack('>I',512)+b'{}',
 'malformed-json':frame(b'{'),
 'duplicate-keys':frame(b'{"protocol":1,"protocol":1,"operation":"capabilities"}'),
 'unknown-field':frame(b'{"protocol":1,"operation":"capabilities","exec":"id"}'),
 'wrong-version':frame(b'{"protocol":2,"operation":"capabilities"}'),
 'unauthorized-operation':frame(b'{"protocol":1,"operation":"read-file"}'),
 'missing-attempt':frame(b'{"protocol":1,"operation":"snapshot"}'),
 'invalid-attempt':frame(b'{"protocol":1,"operation":"snapshot","attempt":{}}'),
}
for name,payload in cases.items():
 r=subprocess.run(a,input=payload,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15)
 assert r.returncode!=0,(name,'unexpected success')
 assert not r.stdout.startswith(b'DPLBK001'),name
 assert b'Permission denied (publickey)' not in r.stderr,(name,'test did not reach the protocol')
 # The same credential must still reach the helper after each malformed request.
 r=subprocess.run(a,input=frame(b'{"protocol":1,"operation":"capabilities"}'),stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=15)
 assert r.returncode==0,(name,r.stderr.decode())
 n=struct.unpack('>I',r.stdout[:4])[0]; assert len(r.stdout)==n+4
 assert json.loads(r.stdout[4:])['protocol']==1
 print(name)
''', json.dumps(source), timeout=200)
        for variant in result.stdout.splitlines():
            self.case("TRN-04", "source-request-" + variant,
                      "restricted SSH protocol rejects " + variant + " and accepts the next valid request")
        assert self.http("/api/todos") == self.expected

    def interrupted_transfers(self):
        # The injected forced-command wrapper runs the real source helper, reads
        # its actual framed snapshot, and cuts only snapshot output. Inventory
        # and capability requests still use the unchanged production helper.
        from pathlib import Path
        self.copy(Path(__file__).with_name("transfer_fault.py"), "app", "/home/podman/e2e-transfer-fault.py")
        self.remote("app", "chown", "1000:1000", "/home/podman/e2e-transfer-fault.py", root=True)
        self.remote("app", "python3", "-c", r'''
import json,re
from pathlib import Path
p=Path('/home/podman/.ssh/authorized_keys'); original=p.read_text()
Path('/home/podman/e2e-original-authorized-keys').write_text(original)
pattern=r'command="([^"\n]+ source-serve [^"\n]+)"'
found=re.findall(pattern,original); assert len(found)==1,found
Path('/home/podman/e2e-source-command.json').write_text(json.dumps(found[0]))
p.write_text(re.sub(pattern,'command="/usr/bin/python3 /home/podman/e2e-transfer-fault.py"',original))
''')
        try:
            for variant in ("header", "first-byte", "mid-payload", "last-byte", "missing-footer", "wrong-checksum", "trailing-bytes",
                            "foreign-source_id", "foreign-service", "foreign-generation", "foreign-run_id", "foreign-nonce", "slow-trickle"):
                self.remote("app", "python3", "-c", "from pathlib import Path\nimport sys\nPath('/home/podman/e2e-transfer-mode').write_text(sys.argv[1]); Path('/home/podman/e2e-transfer-observed').unlink(missing_ok=True)", variant)
                before = {e["backup_id"] for e in self.archive()["entries"]}
                started = time.monotonic()
                self.capture(failures=True, count=0)
                assert time.monotonic() - started < 75, "capture exceeded its total failure budget"
                assert {e["backup_id"] for e in self.archive()["entries"]} == before
                fault = json.loads(self.remote("app", "cat", "/home/podman/e2e-transfer-observed").stdout)
                assert fault["mode"] == variant and fault["original_bytes"] > 512, fault
                assert self.pull_rows(self.baseline, "transfer-" + variant) == self.baseline_rows
                self.case("TRN-03" if variant == "slow-trickle" else "TRN-05" if variant == "wrong-checksum" or variant.startswith("foreign-") else "TRN-02" if variant in ("header", "first-byte", "mid-payload", "last-byte", "missing-footer") else "TRN-04",
                          variant, "real SSH snapshot " + variant + " publishes no backup and preserves prior restores", profile="C+F")
        finally:
            self.remote("app", "python3", "-c", "from pathlib import Path\nPath('/home/podman/.ssh/authorized_keys').write_bytes(Path('/home/podman/e2e-original-authorized-keys').read_bytes())")
        assert self.pull_rows(self.capture()[0], "after-transfer-faults") == self.expected

    def source_discovery_race(self):
        from pathlib import Path
        source_count = len(self.runtime()['sources'])
        helper = '/home/podman/e2e-transfer-fault.py'
        unit = '/home/podman/.config/containers/systemd/todo-e2e.container'
        original = self.remote('app', 'cat', '/home/podman/.ssh/authorized_keys').stdout
        self.copy(Path(__file__).with_name('transfer_fault.py'), 'app', helper)
        self.remote('app', 'chown', '1000:1000', helper, root=True)
        self.remote('app', 'python3', '-c', r'''
import json,re
from pathlib import Path
p=Path('/home/podman/.ssh/authorized_keys'); original=p.read_text()
pattern=r'command="([^"\n]+ source-serve [^"\n]+)"'
commands=re.findall(pattern,original); assert len(commands)==1
Path('/home/podman/e2e-source-command.json').write_text(json.dumps(commands[0]))
Path('/home/podman/e2e-transfer-mode').write_text('retired-before-capture')
for name in ('observed','release','result'): Path('/home/podman/e2e-transfer-'+name).unlink(missing_ok=True)
p.write_text(re.sub(pattern,'command="/usr/bin/python3 /home/podman/e2e-transfer-fault.py"',original))
''')
        before = {e['backup_id'] for e in self.archive()['entries']}
        previous = self.backup_status()['run']['id']
        moved = False
        try:
            self.cli('backup-worker', 'run', 'worker')
            self.poll(lambda: self.remote('app', 'test', '-s', '/home/podman/e2e-transfer-observed', check=False).returncode==0, 15)
            observed = json.loads(self.remote('app', 'cat', '/home/podman/e2e-transfer-observed').stdout)
            assert observed['attempt']['service']=='todo-e2e'
            self.remote('app', 'mv', unit, unit+'.e2e-retired')
            moved = True
            self.remote('app', 'systemctl', '--user', 'daemon-reload')
            self.remote('app', 'touch', '/home/podman/e2e-transfer-release')
            self.poll(lambda: self.backup_status()['run']['id']!=previous and not self.backup_status()['run']['finished_at'].startswith('0001-'), 90)
            run = self.backup_status()['run']
            result = json.loads(self.remote('app', 'cat', '/home/podman/e2e-transfer-result').stdout)
            assert result['exit_code']!=0, 'real source helper exported a binding removed after discovery'
            assert run['captured']==source_count-1 and run['failures'] and not run['complete'], run
            after = self.archive()['entries']
            assert before <= {e['backup_id'] for e in after}
            fresh = [e for e in after if e['backup_id'] not in before]
            assert len(fresh)==source_count-1 and all(e['source_alias']!='app' for e in fresh)
            self.case('CAP-08', 'binding-removed-after-discovery', 'the actual source helper rejects a discovered instance whose owned Quadlet disappears before materialization; the real capture reports failure and publishes no backup for that binding', profile='C+F')
        finally:
            self.remote('app', 'touch', '/home/podman/e2e-transfer-release')
            if moved:
                self.remote('app', 'mv', unit+'.e2e-retired', unit)
                self.remote('app', 'systemctl', '--user', 'daemon-reload')
            self.remote('app', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath("/home/podman/.ssh/authorized_keys").write_text(sys.argv[1])', original)
        self.poll(lambda: self.remote('worker', 'systemctl', '--user', 'show', 'deploy-backup.service', '--property=ActiveState', '--value').stdout.strip() in ('inactive','failed'), 30)
        assert self.http('/api/todos')==self.expected
        entry = next(e for e in self.capture(count=source_count) if e['source_alias']=='app')
        assert self.pull_rows(entry, 'after-discovery-race')==self.expected

    def readonly_archive(self):
        detached = self.operator + "/readonly-archive"
        self.remote("worker", "cp", "-a", self.archive_path, detached)
        self.remote("worker", "mount", "--bind", detached, detached, root=True)
        try:
            self.remote("worker", "mount", "-o", "remount,bind,ro", detached, root=True)
            result = self.remote("worker", "python3", "-c", r'''
import errno,sys
from pathlib import Path
try: (Path(sys.argv[1])/'must-not-write').write_text('no')
except OSError as e: assert e.errno==errno.EROFS,e; print('read-only filesystem confirmed')
else: raise AssertionError('archive is writable')
''', detached)
            assert "read-only filesystem confirmed" in result.stdout
            self.remote("app", "systemctl", "stop", "sshd", root=True)
            self.remote("worker", "systemctl", "--user", "stop", "deploy-backup.service", "deploy-backup-maintenance.timer")
            try:
                destination = self.operator + "/from-readonly-media"
                self.cli("backup-worker", "pull", "--archive", detached, "--backup", self.baseline["backup_id"],
                         "--output", destination, "worker")
                assert self.restored_rows(destination) == self.baseline_rows
                self.case("RST-05", "readonly-media-source-offline", "exact restore succeeds from a kernel read-only archive with source SSH stopped")
            finally:
                self.remote("app", "systemctl", "start", "sshd", root=True)
                self.remote("worker", "systemctl", "--user", "start", "deploy-backup-maintenance.timer")
        finally:
            self.remote("worker", "umount", detached, root=True)
        assert self.pull_rows(self.capture()[0], "after-readonly-restore") == self.expected

    def ssh_host_key_change(self):
        before = self.runtime()
        source = next(s for s in before["sources"] if s["alias"] == "app")
        trust = self.remote("worker", "cat", source["known_hosts"]).stdout
        grant = self.remote("app", "cat", "/home/podman/.ssh/authorized_keys").stdout
        assert self.source_ssh(source).returncode == 0
        # Restart the real disposable sshd with a new, exclusive host identity.
        # Neither the worker's pinned trust nor its enrolled grants are edited.
        key = "/etc/ssh/e2e_changed_host_key"
        config = "/etc/ssh/sshd_config.d/01-e2e-host-identity.conf"
        self.remote("app", "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key, root=True)
        self.remote("app", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text('HostKey '+sys.argv[2]+'\\n')", config, key, root=True)
        try:
            self.remote("app", "sshd", "-t", root=True)
            self.remote("app", "systemctl", "restart", "sshd", root=True)
            denied = self.source_ssh(source)
            assert denied.returncode != 0 and "Host key verification failed" in denied.stdout, denied.stdout
            self.capture(failures=True, count=0)
            assert self.runtime() == before
            assert self.remote("worker", "cat", source["known_hosts"]).stdout == trust
            assert self.remote("app", "cat", "/home/podman/.ssh/authorized_keys").stdout == grant
            assert self.pull_rows(self.baseline, "changed-host-key") == self.baseline_rows
            self.case("TRN-07", "actual-sshd-host-identity-change", "changed SSH host identity refuses capture without trust repair, identity changes or loss of earlier restores", profile="C")
        finally:
            self.remote("app", "rm", "-f", config, key, key + ".pub", root=True)
            self.remote("app", "systemctl", "restart", "sshd", root=True)
        assert self.source_ssh(source).returncode == 0
        entry = self.capture()[0]
        assert self.pull_rows(entry, "restored-host-identity") == self.expected

    def alias_retargeting(self):
        original = dict(self.inventory["servers"]["app"])
        before = self.runtime()
        try:
            self.inventory["servers"]["app"]["host"] = "app2"
            self.save_inventory()
            self.reject("backup-worker", "apply", "worker")
            assert self.runtime() == before, "alias replacement changed enrolled source authority"
            self.case("INV-07", "existing-alias-different-host", "enrolled source alias cannot silently retarget another SSH host")
        finally:
            self.inventory["servers"]["app"] = original
            self.save_inventory()
        self.cli("backup-worker", "apply", "worker")
        assert self.pull_rows(self.capture()[0], "after-retarget-refusal") == self.expected

    def web_listener_refusals(self):
        before = self.backup_status()["run"]["id"]
        for address in ("0.0.0.0:18763", "[::]:18763", "app:18763"):
            self.reject("workers", "web", "worker", "--listen", address, contains="loopback")
            self.case("WEB-04", "refuse-" + address, "web service refuses non-loopback listener " + address)
        assert self.backup_status()["run"]["id"] == before

    def browser_catalog(self, browser):
        # The page and its JS are production assets fetched from the real web
        # server. These edge projections are deliberately synthetic (B+F), not
        # evidence that backend collection generated these states.
        browser.evaluate("window.e2eOriginal=structuredClone(current)")
        for variant, timestamp in (("stale", "new Date(Date.now()-3600000).toISOString()"),
                                   ("future", "new Date(Date.now()+3600000).toISOString()"),
                                   ("missing", "null")):
            browser.evaluate("{let d=structuredClone(window.e2eOriginal); d.collected_at=" + timestamp + "; connected=true; render(d)}")
            assert browser.evaluate("document.getElementById('connection').textContent") == "Evidence unavailable", variant
            assert browser.evaluate("document.querySelectorAll('#workers .badge:not(.unknown)').length") == 0, variant
            self.case("WEB-06", "projection-" + variant, "browser treats " + variant + " collection evidence as unknown", profile="B+F")
        browser.evaluate("""{
const d=structuredClone(window.e2eOriginal); d.collected_at=new Date().toISOString();
for(const b of d.backups){b.condition='ok';b.last_success=new Date(Date.now()+3600000).toISOString();b.valid_until=new Date(Date.now()+7200000).toISOString();}
connected=true;render(d);
}""")
        assert browser.evaluate("document.querySelectorAll('#backups .badge:not(.unknown)').length") == 0
        assert browser.evaluate("document.getElementById('stat-backups').textContent.startsWith('0 /')")
        self.case("WEB-06", "projection-future-backup", "future backup timestamps never produce a healthy browser count", profile="B+F")
        for variant, field, value in (("missing-observation", "observed_at", None),
                                      ("malformed-observation", "observed_at", "invalid-time"),
                                      ("numeric-observation", "observed_at", 42),
                                      ("missing-expiry", "valid_until", None),
                                      ("expired-observation", "valid_until", "2000-01-01T00:00:00Z")):
            browser.evaluate("""{
const d=structuredClone(window.e2eOriginal);d.collected_at=new Date().toISOString();
for(const collection of [d.workers,d.servers,d.backups])for(const row of collection){
 row.condition='ok';row.observed_at=new Date().toISOString();row.last_success=row.observed_at;
 row.valid_until=new Date(Date.now()+60000).toISOString();row[FIELD]=VALUE;
 if(FIELD==='observed_at')row.last_success=VALUE;
}
connected=true;render(d);
}""".replace("FIELD", json.dumps(field)).replace("VALUE", json.dumps(value)))
            assert browser.evaluate("document.querySelectorAll('#workers .badge.ok,#servers .badge.ok,#backups .badge.ok').length") == 0, variant
            assert browser.evaluate("!Array.from(document.querySelectorAll('#servers .metric-value')).some(e=>e.textContent.includes('%'))"), variant
            self.case("WEB-06", "projection-" + variant, "missing or invalid evidence cannot produce healthy cards or current metrics: " + variant, profile="B+F")
        hostile = '<img src=x onerror="window.e2eXSS=true"><script>window.e2eXSS=true</script>'
        browser.evaluate("""{
const d=structuredClone(window.e2eOriginal), evil=EVIL;
d.collected_at=new Date().toISOString();d.name=evil;d.host=evil;d.notes=[evil];
if(!d.incidents?.length)d.incidents=[{subject:evil,reason:evil}];
if(!d.delivery?.length)d.delivery=[{producer:evil,provider:evil,state:evil}];
for(const w of d.workers){w.detail=evil;w.next=evil;}
for(const s of d.servers)s.name=evil;
for(const b of d.backups){b.application=evil;b.server=evil;}
for(const i of d.incidents){i.subject=evil;i.reason=evil;i.condition='critical';}
for(const r of d.delivery){r.producer=evil;r.state=evil;}
connected=true;render(d);
}""".replace("EVIL", json.dumps(hostile)))
        assert browser.evaluate("document.getElementById('title').textContent.startsWith(" + json.dumps(hostile) + ")")
        assert browser.evaluate("document.querySelectorAll('main img,main script').length") == 0
        assert not browser.evaluate("window.e2eXSS === true")
        self.case("WEB-08", "projection-hostile-text", "browser renders hostile names and diagnostics as literal text", profile="B+F")
        browser.evaluate("connected=true;render({version:1,collected_at:new Date().toISOString(),workers:[],servers:[],backups:[],incidents:[],delivery:[]})")
        assert browser.evaluate("document.getElementById('workers').textContent.includes('Waiting')")
        assert browser.evaluate("!document.getElementById('backups-empty').hidden && !document.getElementById('delivery-empty').hidden")
        self.case("WEB-09", "projection-empty", "browser shows honest empty states with no invented healthy evidence", profile="B+F")
        browser.evaluate("connected=true;render(window.e2eOriginal)")
        for width in (360, 768, 1440):
            browser.call("Emulation.setDeviceMetricsOverride", {"width": width, "height": 900, "deviceScaleFactor": 1, "mobile": width == 360})
            assert browser.evaluate("document.documentElement.scrollWidth <= window.innerWidth+1"), width
            browser.evaluate("document.getElementById('refresh').focus()")
            assert browser.evaluate("document.activeElement.id") == "refresh"
            browser.call("Input.dispatchKeyEvent", {"type": "keyDown", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13})
            browser.call("Input.dispatchKeyEvent", {"type": "keyUp", "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13})
            browser.wait("!document.getElementById('refresh').disabled && document.getElementById('connection').textContent === 'View connected'")
            self.case("WEB-10", "width-" + str(width) + "-keyboard-refresh", "browser keyboard refresh works at " + str(width) + "px without page overflow", profile="C+B")
        browser.call("Emulation.clearDeviceMetricsOverride")

    def browser_history_revision(self, browser):
        import copy
        original = copy.deepcopy(self.inventory['servers']['worker']['monitor_worker'])
        def samples():
            return self.data('monitor-worker', 'history', '--limit', '1000', 'worker')['monitor']['samples']
        def collect():
            for _ in range(3):
                time.sleep(5.1)
                self.cli('monitor-worker', 'run', 'worker')
        def refresh():
            browser.evaluate("document.getElementById('refresh').click()")
            browser.wait("!document.getElementById('refresh').disabled && document.getElementById('connection').textContent === 'View connected'")
            return browser.evaluate('current')
        # Earlier source expansion changes the shared declaration fingerprint.
        # Admit that public update before requesting observations under it.
        self.cli('monitor-worker', 'apply', 'worker', timeout=300)
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-monitor-worker.service')
        collect()
        old_revision = self.monitor_status()['state']['runtime_hash']
        old = [s for s in samples() if s.get('config_revision') == old_revision and 'cpu_percent' in s.get('values', {})]
        assert len(old) >= 2, 'real old-revision CPU history missing'
        try:
            self.inventory['servers']['worker']['monitor_worker']['failure_count'] = original.get('failure_count', 2)+1
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-monitor-worker.service')
            collect()
            revision = self.monitor_status()['state']['runtime_hash']
            assert revision != old_revision
            history = samples()
            retained = [s for s in history if s.get('config_revision') == old_revision]
            assert {s['at'] for s in old} <= {s['at'] for s in retained}
            expected = {}
            for s in history:
                if s.get('config_revision') == revision and 'cpu_percent' in s.get('values', {}):
                    name = 'worker' if s['key'] == 'local/host' else s['key'].removeprefix('host/')
                    expected.setdefault(name, []).append({'at': s['at'], 'value': s['values']['cpu_percent']})
            assert expected and all(len(v) >= 2 for v in expected.values())
            def current_history():
                view = refresh()
                return all(sorted(server.get('history') or [], key=lambda p:p['at']) == sorted(expected.get(server['name'], []), key=lambda p:p['at']) for server in view['servers'])
            self.poll(current_history, 45)
            assert browser.evaluate("document.querySelectorAll('#servers svg.sparkline polyline').length") == len(expected)
            assert browser.evaluate("Array.from(document.querySelectorAll('#servers svg.sparkline')).every(e=>e.getAttribute('aria-label')==='Stored CPU samples')")
            self.case('WEB-11', 'actual-policy-revision-history', 'real CPU samples from both policy revisions remain in history; actual HTTP overview and browser graphs contain exactly the new revision without joining old samples', profile='C+B')
        finally:
            self.inventory['servers']['worker']['monitor_worker'] = original
            self.save_inventory()
            self.cli('monitor-worker', 'apply', 'worker', timeout=300)
            collect()
            self.cli('monitor-worker', 'qualify', 'worker')
            self.cli('monitor-worker', 'activate', 'worker')
            refresh()

    def browser_cached_clients(self, browser, url):
        original_session = browser.session
        sessions = [original_session]
        targets = []
        run = self.backup_status()["run"]["id"]
        receipts = self.provider_receipts()
        self.remote("worker", "systemctl", "--user", "stop", "deploy-monitor-worker.service")
        for role in ("app", "app2"):
            self.remote(role, "systemctl", "stop", "sshd", root=True)
        self.remote("worker", "systemctl", "stop", "deploy-e2e-provider.service", root=True, check=False)
        try:
            browser.session = None
            for _ in range(3):
                target = browser.call("Target.createTarget", {"url": "about:blank"})["targetId"]
                targets.append(target)
                sessions.append(browser.call("Target.attachToTarget", {"targetId": target, "flatten": True})["sessionId"])
            for session in sessions:
                browser.session = session
                browser.call("Page.navigate", {"url": url})
                browser.wait("document.getElementById('connection')?.textContent === 'View connected'")
            for _ in range(3):
                # Initiate each tab before waiting, so independent clients
                # contend for the production server's bounded cached view.
                for session in sessions:
                    browser.session = session
                    browser.evaluate("document.getElementById('refresh').click()")
                for session in sessions:
                    browser.session = session
                    browser.wait("!document.getElementById('refresh').disabled")
                    assert browser.evaluate("document.getElementById('connection').textContent") == "View connected"
                    assert browser.evaluate("document.querySelectorAll('#workers > article').length") == 3
            assert self.backup_status()["run"]["id"] == run
            assert self.provider_receipts() == receipts
            self.case("WEB-05", "cached-refresh-source-and-provider-offline", "real browser refresh remains available with both source SSH services and provider stopped; no capture or delivery is initiated", profile="C+B")
            self.case("WEB-12", "four-concurrent-browser-clients", "four real tabs repeatedly refresh the bounded local view without losing sections or changing the backup run", profile="C+B")
        finally:
            browser.session = None
            for target in targets:
                browser.call("Target.closeTarget", {"targetId": target})
            browser.session = original_session
            self.remote("worker", "systemctl", "start", "deploy-e2e-provider.service", root=True)
            for role in ("app", "app2"):
                self.remote(role, "systemctl", "start", "sshd", root=True)
            self.remote("worker", "systemctl", "--user", "start", "deploy-monitor-worker.service")
        browser.call("Page.navigate", {"url": url})
        browser.wait("document.getElementById('connection')?.textContent === 'View connected'")


    def retire_replacement_source(self, command, inventory):
        before = json.loads(self.remote("replacement", "cat", self.runtime_path).stdout)
        source = next(s for s in before["sources"] if s["alias"] == "app2")
        key = "/home/podman/e2e-retired-source-key"
        trust = "/home/podman/e2e-retired-source-trust"
        self.remote("replacement", "cp", source["key_file"], key)
        self.remote("replacement", "cp", source["known_hosts"], trust)
        assert self.source_ssh(source, key=key, known=trust, role="replacement").returncode == 0
        entries = json.loads(command("backup-worker", "list", "--archive", self.archive_path, "--json", "replacement").stdout)["entries"]
        retained = next(e for e in entries if e["source_alias"] == "app2")
        policy = inventory["servers"]["replacement"]["backup_worker"]
        policy["sources"] = ["app"]
        policy["retire_sources"] = {"app2": "E2E explicit source retirement"}
        def save():
            path = self.root / "replacement-inventory.json"
            path.write_text(json.dumps(inventory))
            self.copy(path, "app", self.operator + "/replacement-inventory.json")
        save()
        command("backup-worker", "apply", "replacement", timeout=300)
        after = json.loads(self.remote("replacement", "cat", self.runtime_path).stdout)
        assert [s["alias"] for s in after["sources"]] == ["app"]
        assert (after["worker_id"], after["archive_id"]) == (before["worker_id"], before["archive_id"])
        denied = self.source_ssh(source, key=key, known=trust, role="replacement")
        assert denied.returncode != 0 and "Permission denied" in denied.stdout, denied.stdout
        # An identical public retry cannot generate another identity/grant.
        command("backup-worker", "apply", "replacement", timeout=300)
        assert json.loads(self.remote("replacement", "cat", self.runtime_path).stdout) == after
        command("backup-worker", "pull", "--archive", self.archive_path, "--backup", retained["backup_id"], "--output", self.operator + "/retired-scope-restore", "replacement")
        assert self.restored_rows(self.operator + "/retired-scope-restore", role="app") == self.second_rows
        self.case("ENR-05", "replacement-source-retirement-and-retry", "public source retirement revokes a retained credential once, preserves worker/archive identity and leaves the retired scope restorable", profile="C")
        policy["sources"] = ["app", "app2"]
        del policy["retire_sources"]
        save()
        try:
            rejected = command("backup-worker", "apply", "replacement", check=False, timeout=300)
            assert rejected.returncode != 0, rejected.stdout
            assert json.loads(self.remote("replacement", "cat", self.runtime_path).stdout) == after
            assert self.source_ssh(source, key=key, known=trust, role="replacement").returncode != 0
            self.case("INV-07", "retired-source-alias-reuse", "a retired source alias cannot silently regain authority or reactivate its old credential", profile="C")
        finally:
            policy["sources"] = ["app"]
            policy["retire_sources"] = {"app2": "E2E explicit source retirement"}
            save()
        command("backup-worker", "apply", "replacement", timeout=300)
        def status():
            return json.loads(self.remote("replacement", "/tmp/recovery-deploy", "backup-worker", "status", "--local", "--json").stdout)
        previous = status()["run"]["id"]
        command("backup-worker", "run", "replacement")
        def completed():
            run = status()["run"]
            return run["id"] != previous and run["complete"] and run["captured"] == 1
        self.poll(completed, 150)
        self.remote("replacement", "systemctl", "--user", "stop", "deploy-backup-maintenance.timer", "deploy-backup-maintenance.service")
        try:
            entries = json.loads(command("backup-worker", "list", "--archive", self.archive_path, "--json", "replacement").stdout)["entries"]
            retired = {e["backup_id"] for e in entries if e["source_alias"] == "app2"}
            assert len(retired) >= 3 and policy.get("retention"), "exercise retired retention with enough historical snapshots and an enabled count policy"
            args = ("backup-worker", "prune", "--source", source["source_id"], "--instance", "todo-e2e")
            preview = json.loads(command(*args, "--list", "replacement").stdout)
            assert {r["receipt"]["backup_id"] for r in preview["candidates"]} == retired
            assert all(not r["eligible"] and "retired history" in r["reason"] for r in preview["candidates"])
            self.remote("replacement", "systemctl", "--user", "start", "deploy-backup-health.service")
            until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time()+3600))
            command("backup-worker", "pause", "--until", until, "replacement")
            try:
                command(*args, "--apply", "replacement")
                after_prune = json.loads(command("backup-worker", "list", "--archive", self.archive_path, "--json", "replacement").stdout)["entries"]
                assert {e["backup_id"] for e in after_prune} == {e["backup_id"] for e in entries}
                destination = self.operator+"/retired-scope-after-prune"
                command("backup-worker", "pull", "--archive", self.archive_path, "--backup", retained["backup_id"], "--output", destination, "replacement")
                assert self.restored_rows(destination, role="app") == self.second_rows
                self.case("RET-08", "retired-source-history-after-takeover", "enabled retention preserves every retired-source snapshot after real writer takeover and source revocation; exact historical bytes remain restorable", profile="C")
            finally:
                prior_run = status()["run"]["id"]
                command("backup-worker", "resume", "--config", self.runtime_path, "--state-dir", self.state_path, "replacement")
                self.poll(lambda: status()["run"]["id"] != prior_run and status()["run"]["complete"], 150)
        finally:
            self.remote("replacement", "systemctl", "--user", "start", "deploy-backup-maintenance.timer")


    def declaration_boundaries(self):
        original = json.loads(json.dumps(self.inventory))
        runtime = self.runtime()
        monitor_unit = "/home/podman/.config/systemd/user/deploy-monitor-worker.service"
        unit = self.remote("worker", "cat", monitor_unit).stdout
        reservation = self.monitor_status()["state"]["reservation"]
        marker = "/home/podman/e2e-declaration-escape"
        cases = [
            ("OPS-02", "backup-source-count", "backup_worker", {"sources": ["app"] * 129}, "1 to 128"),
            ("OPS-02", "monitor-probe-count", "monitor_worker", {"probes": {"probe-" + str(i): {"kind": "http", "url": "http://app:8080/healthz"} for i in range(65)}}, "bounded 128-subject budget"),
            ("OPS-02", "monitor-concurrency", "monitor_worker", {"concurrency": 17}, "concurrency must be"),
            ("OPS-02", "monitor-history-count", "monitor_worker", {"history": {"max_samples": 99}}, "history storage limits"),
            ("OPS-02", "monitor-history-bytes", "monitor_worker", {"history": {"max_database_bytes": 1024}}, "history storage limits"),
            ("OPS-02", "monitor-debounce", "monitor_worker", {"failure_count": 101}, "failure_count and recovery_count"),
            ("SEC-06", "service-shell-metacharacters", "monitor_worker", {"probes": {"unsafe": {"kind": "service", "server": "app", "unit": "todo.service;touch " + marker}}}, "one literal .service unit"),
            ("SEC-06", "container-shell-substitution", "monitor_worker", {"probes": {"unsafe": {"kind": "container", "server": "app", "container": "$(touch " + marker + ")"}}}, "one literal container name"),
            ("SEC-06", "probe-path-traversal", "monitor_worker", {"probes": {"unsafe": {"kind": "file", "server": "app", "path": "/home/podman/../private"}}}, "absolute or ~/path"),
            ("SEC-07", "private-http-userinfo", "monitor_worker", {"probes": {"unsafe": {"kind": "http", "url": "http://E2E_PRIVATE_USER:E2E_PRIVATE_PASSWORD@app/healthz"}}}, "without userinfo or fragment"),
        ]
        try:
            for identifier, variant, family, change, reason in cases:
                self.inventory = json.loads(json.dumps(original))
                self.inventory["servers"]["worker"][family].update(change)
                self.save_inventory()
                rejected = self.reject(family.replace("_", "-"), "apply", "worker", contains=reason)
                assert "E2E_PRIVATE_USER" not in rejected.stdout and "E2E_PRIVATE_PASSWORD" not in rejected.stdout
                # Read through the retained valid declaration; a malformed
                # candidate must not make the independent oracle unreadable.
                self.inventory = json.loads(json.dumps(original))
                self.save_inventory()
                assert self.runtime() == runtime
                assert self.remote("worker", "cat", monitor_unit).stdout == unit
                assert self.monitor_status()["state"]["reservation"] == reservation
                for role in ("app", "worker"):
                    assert self.remote(role, "test", "-e", marker, check=False).returncode != 0
                self.case(identifier, variant, "public apply refuses " + variant + " with the expected diagnostic, unchanged installed identity/units and no injected command execution", profile="C")
        finally:
            self.inventory = original
            self.save_inventory()
        self.cli("monitor-worker", "apply", "worker")
        assert self.pull_rows(self.capture()[0], "after-declaration-refusals") == self.expected


    def source_network_partitions(self):
        runtime = self.runtime()
        source = next(s for s in runtime["sources"] if s["alias"] == "app")
        addresses = {}
        for role in ("app", "worker"):
            network = json.loads(self.podman("inspect", "--format", "{{json .NetworkSettings.Networks}}", self.name + "-" + role).stdout)
            addresses[role] = network[self.name]["IPAddress"]
            assert addresses[role]
        table = "deploy_e2e_partition"
        for role, peer, port_field, variant in (("worker", "app", "dport", "worker-to-source"), ("app", "worker", "sport", "source-to-worker")):
            rule = ("table inet " + table + " {\n chain output { type filter hook output priority -10; policy accept; "
                    + "ip daddr " + addresses[peer] + " tcp " + port_field + " " + str(source["port"]) + " counter drop; }\n}\n")
            self.remote(role, "nft", "-f", "-", input=rule, root=True)
            try:
                started = time.monotonic()
                denied = self.source_ssh(source)
                assert denied.returncode != 0 and "timed out" in denied.stdout.lower(), denied.stdout
                self.capture(failures=True, count=0)
                assert time.monotonic() - started < 75
                counters = json.loads(self.remote(role, "nft", "--json", "list", "table", "inet", table, root=True).stdout)
                dropped = sum(expr["counter"]["packets"] for entry in counters["nftables"] for expr in entry.get("rule", {}).get("expr", []) if "counter" in expr)
                assert dropped > 0, "network fault did not intercept any actual packets"
                assert self.runtime() == runtime
                assert self.pull_rows(self.baseline, "partition-" + variant) == self.baseline_rows
                self.case("TRN-10", variant, "kernel packet loss in " + variant + " direction fails boundedly without publication or loss of previous restores", profile="C", dropped_packets=dropped)
            finally:
                self.remote(role, "nft", "delete", "table", "inet", table, root=True)
            assert self.pull_rows(self.capture()[0], "after-partition-" + variant) == self.expected
        resolver = self.remote("worker", "cat", "/etc/resolv.conf", root=True).stdout
        def resolver_write(value):
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath('/etc/resolv.conf').write_text(sys.argv[1])", value, root=True)
        resolver_write("nameserver 127.0.0.254\noptions attempts:1 timeout:1\n")
        try:
            denied = self.source_ssh(source)
            assert denied.returncode != 0 and any(text in denied.stdout.lower() for text in ("could not resolve", "name resolution")), denied.stdout
            started = time.monotonic()
            self.capture(failures=True, count=0)
            assert time.monotonic() - started < 75
            assert self.runtime() == runtime
            self.case("TRN-08", "worker-dns-unavailable", "actual name-resolution failure records unavailable source coverage and publishes no empty or successful snapshot", profile="C")
        finally:
            resolver_write(resolver)
        assert self.pull_rows(self.capture()[0], "after-dns-recovery") == self.expected


    def custom_path_declaration(self):
        paths = {"config": "~/e2e custom/config", "state": "~/e2e custom/state", "data": "~/e2e custom/data",
                 "installation": "~/e2e custom/artifacts", "runtime": "~/e2e custom/config/runtime file.json"}
        self.inventory["servers"]["worker"]["backup_worker"]["paths"] = paths
        self.inventory["servers"]["worker"]["monitor_worker"]["paths"] = {
            "config": "~/e2e custom/monitor config", "state": "~/e2e custom/monitor state",
            "data": "~/e2e custom/monitor data", "installation": "~/e2e custom/monitor artifacts"}
        self.runtime_path = "/home/podman/e2e custom/config/runtime file.json"
        self.state_path = "/home/podman/e2e custom/state"
        self.archive_path = "/home/podman/e2e custom/data/archive"
        self.save_inventory()

    def custom_paths_restart(self):
        before = self.runtime()
        assert self.remote("worker", "test", "-e", "/home/podman/.config/deploy/backup-worker/runtime.json", check=False).returncode != 0
        self.remote("worker", "systemctl", "restart", "user@1000.service", root=True)
        self.poll(lambda: self.remote("worker", "systemctl", "--user", "is-active", "deploy-monitor-worker.service", check=False).returncode == 0, 45)
        assert self.runtime() == before
        assert self.pull_rows(self.capture()[0], "custom-spaces-restart") == self.expected
        assert self.pull_rows(self.baseline, "custom-spaces-history") == self.baseline_rows
        self.case("ENV-06", "custom-paths-with-spaces", "real capture services, administrator operations and restore retain explicit config/runtime/state/data/helper paths containing spaces across user-manager restart", profile="C")
        policy = self.inventory["servers"]["worker"]["backup_worker"]
        previous = policy["paths"]["state"]
        policy["paths"]["state"] = "~/e2e custom/other state"
        self.save_inventory()
        try:
            self.reject("backup-worker", "apply", "worker")
            assert self.runtime() == before
            assert self.remote("worker", "test", "-e", "/home/podman/e2e custom/other state/worker.db", check=False).returncode != 0
            self.case("ENV-06", "retained-path-relocation-refused", "ordinary apply refuses relocation of retained state without creating an empty replacement database", profile="C")
        finally:
            policy["paths"]["state"] = previous
            self.save_inventory()
        self.cli("backup-worker", "apply", "worker")
        assert self.runtime() == before
        self.cli("monitor-worker", "uninstall", "worker")
        self.cli("backup-worker", "uninstall", "worker")
        assert self.pull_rows(self.baseline, "custom-spaces-uninstalled") == self.baseline_rows
        self.case("ENR-08", "custom-paths-uninstall", "removal stops owned services at custom paths while historical snapshots remain readable", profile="C")


    def retained_state_schema(self):
        runtime = self.runtime()
        database = self.state_path + "/worker.db"
        def inspect(version=None):
            return json.loads(self.remote("worker", "python3", "-c", r'''
import hashlib,json,sqlite3,sys
c=sqlite3.connect('file:'+sys.argv[1]+'?mode=rw',uri=True)
if sys.argv[2]:
 c.execute('pragma user_version='+str(int(sys.argv[2]))); c.commit()
version=c.execute('pragma user_version').fetchone()[0]
# Logical contents include retained identities, runs, receipts and outbox work;
# WAL housekeeping may change physical bytes without changing these records.
rows=list(c.iterdump())
print(json.dumps({'version':version,'contents':hashlib.sha256('\n'.join(rows).encode()).hexdigest()}))
''', database, "" if version is None else str(version)).stdout)
        original = inspect()
        for version in (0, 999):
            inspect(version)
            try:
                for _ in range(2):
                    rejected = self.remote("worker", self.operator + "/deploy", "backup-worker", "status", "--local", "--config", self.runtime_path, "--state-dir", self.state_path, "--json", check=False)
                    assert rejected.returncode != 0 and "schema" in rejected.stdout.lower(), rejected.stdout
                    retained = inspect()
                    assert retained["version"] == version and retained["contents"] == original["contents"], retained
                    assert self.runtime() == runtime
                self.case("PKG-07", "retained-backup-schema-" + str(version), "actual helper repeatedly refuses unsupported retained schema without resetting identities, runs or pending work", profile="C+F")
            finally:
                inspect(original["version"])
            assert self.pull_rows(self.baseline, "after-schema-" + str(version)) == self.baseline_rows
        assert self.pull_rows(self.capture()[0], "after-schema-refusals") == self.expected

    def host_prerequisite_refusals(self):
        runtime = self.runtime()
        grants = {role: self.remote(role, "cat", "/home/podman/.ssh/authorized_keys").stdout for role in ("app", "app2")}
        def unchanged():
            assert self.runtime() == runtime
            for role, expected in grants.items():
                assert self.remote(role, "cat", "/home/podman/.ssh/authorized_keys").stdout == expected
        def refused(name, reason="missing_input"):
            self.reject("backup-worker", "apply", "worker", contains=reason)
            result = self.cli("--json", "workers", "check", "worker", check=False)
            assert result.returncode != 0, result.stdout
            report = json.loads(result.stdout.splitlines()[0])
            assert any(check["name"] == name and not check["passed"] for check in report["checks"]), report
            unchanged()
        def manager_ready():
            self.remote("worker", "systemctl", "start", "user@1000.service", root=True)
            self.poll(lambda: self.remote("worker", "systemctl", "--user", "is-active", "deploy-monitor-worker.service", check=False).returncode == 0, 45)
        self.remote("worker", "loginctl", "disable-linger", "podman", root=True)
        try:
            refused("Background services after logout (lingering)")
            self.case("ENV-02", "missing-user-linger", "public apply refuses missing linger without replacing installed authority or source grants", profile="C")
        finally:
            self.remote("worker", "loginctl", "enable-linger", "podman", root=True)
            manager_ready()
        self.remote("worker", "systemctl", "stop", "user@1000.service", root=True)
        try:
            refused("systemd user manager")
            self.case("ENV-02", "unavailable-user-manager", "public apply refuses a stopped user manager without partial enrollment or new source credentials", profile="C")
        finally:
            manager_ready()
        self.remote("worker", "mv", "/usr/bin/bwrap", "/usr/bin/bwrap.e2e-unavailable", root=True)
        try:
            refused("bwrap", "setup coordinator rejected")
            self.case("ENV-02", "unavailable-sandbox-executable", "public apply requires the actual isolation executable and preserves existing ownership when it is unavailable", profile="C")
        finally:
            self.remote("worker", "mv", "/usr/bin/bwrap.e2e-unavailable", "/usr/bin/bwrap", root=True)
        self.cli("backup-worker", "apply", "worker")
        unchanged()
        assert self.pull_rows(self.capture()[0], "after-host-prerequisites") == self.expected


    def retention_uncertainty(self):
        policy = self.inventory["servers"]["worker"]["backup_worker"]
        prior = policy.get("retention")
        policy["retention"] = {"keep_last": 2}
        self.save_inventory()
        self.cli("backup-worker", "apply", "worker", timeout=300)
        self.remote("worker", "systemctl", "--user", "stop", "deploy-backup-maintenance.timer", "deploy-backup-maintenance.service")
        target = self.capture()[0]
        for _ in range(3):
            self.capture()
        self.remote("worker", "systemctl", "--user", "start", "deploy-backup-health.service")
        until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 3600))
        self.cli("backup-worker", "pause", "--until", until, "worker")
        expected = {e["backup_id"] for e in self.archive()["entries"]}
        args = ("backup-worker", "prune", "--apply", "--source", target["header"]["attempt"]["source_id"], "--instance", "todo-e2e", "worker")
        try:
            for area in (".incoming", ".trash"):
                foreign = self.archive_path + "/" + area + "/e2e-foreign-retain"
                self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.parent.mkdir(exist_ok=True); p.open('x').write('retain exact unrelated bytes')", foreign)
                try:
                    self.reject(*args)
                    assert self.remote("worker", "cat", foreign).stdout == "retain exact unrelated bytes"
                    assert {e["backup_id"] for e in self.archive()["entries"]} == expected
                    assert self.pull_rows(target, "uncertain-" + area[1:]) == self.expected
                    self.case("ARC-11", "foreign-" + area[1:], "actual prune preserves foreign " + area + " bytes and every published snapshot instead of guessing ownership", profile="C+F")
                finally:
                    self.remote("worker", "rm", "--", foreign)
            self.cli(*args)
            assert target["backup_id"] not in {e["backup_id"] for e in self.archive()["entries"]}
            self.case("RET-07", "uncertainty-blocks-deletion", "identical prune becomes eligible only after the injected foreign archive entries are explicitly removed", profile="C+F")
        finally:
            self.resume_maintenance()
            if prior is None:
                policy.pop("retention", None)
            else:
                policy["retention"] = prior
            self.save_inventory()
            self.cli("backup-worker", "apply", "worker", timeout=300)
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-maintenance.timer")


    def restore_wire_failures(self):
        from pathlib import Path
        fixture = self.operator + "/restore-wire"
        self.remote("worker", "mkdir", "-p", fixture)
        self.copy(Path(__file__).with_name("restore_wire_fault.py"), "worker", fixture + "/fault.py")
        self.remote("worker", "chown", "1000:1000", fixture + "/fault.py", root=True)
        keys = "/home/podman/.ssh/authorized_keys"
        original = self.remote("worker", "cat", keys).stdout
        public = (self.root / "admin-key.pub").read_text().split()[1]
        lines = original.splitlines()
        matching = [i for i, line in enumerate(lines) if public in line.split()]
        assert len(matching) == 1
        lines[matching[0]] = 'restrict,command="/usr/bin/python3 ' + fixture + '/fault.py" ' + lines[matching[0]]
        def write_keys(value):
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", keys, value)
        def temporary_paths():
            return set(json.loads(self.remote("worker", "python3", "-c", "from pathlib import Path\nimport json,sys\nprint(json.dumps(sorted(p.name for p in Path(sys.argv[1]).glob('.deploy-pull-*'))))", self.operator).stdout))
        before = temporary_paths()
        sibling = fixture + "/unrelated"
        self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text('preserve unrelated restore bytes')", sibling)
        write_keys("\n".join(lines) + "\n")
        try:
            for variant in ("header-only", "mid-payload", "missing-footer", "damaged-payload", "trailing-bytes", "foreign-nonce"):
                self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/'mode').write_text(sys.argv[2]); (p/'observed').unlink(missing_ok=True)", fixture, variant)
                destination = self.operator + "/restore-wire-" + variant
                self.reject("backup-worker", "pull", "--archive", self.archive_path, "--backup", self.baseline["backup_id"], "--output", destination, "worker")
                observed = json.loads(self.remote("worker", "cat", fixture + "/observed").stdout)
                assert observed["mode"] == variant and observed["backup_id"] == self.baseline["backup_id"]
                assert self.remote("worker", "test", "-e", destination, check=False).returncode != 0
                assert temporary_paths() == before, "refused transfer left a partial publication"
                assert self.remote("worker", "cat", sibling).stdout == "preserve unrelated restore bytes"
                self.case("RST-04", "archive-ssh-" + variant, "public pull refuses " + variant + " over actual SSH with a clean remote exit; no restore directory or temporary publication remains", profile="C+F")
        finally:
            write_keys(original)
        assert self.pull_rows(self.baseline, "after-restore-wire-faults") == self.baseline_rows
        for variant in ("stall-after-header", "stall-mid-payload"):
            before = temporary_paths()
            destination = self.operator + "/restore-wire-" + variant
            unit = "e2e-pull-" + variant
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/'mode').write_text(sys.argv[2]); (p/'observed').unlink(missing_ok=True)", fixture, variant)
            write_keys("\n".join(lines) + "\n")
            try:
                self.remote("worker", "systemd-run", "--user", "--unit=" + unit,
                            self.operator + "/deploy", "--servers", self.operator + "/server.yaml",
                            "backup-worker", "pull", "--archive", self.archive_path,
                            "--backup", self.baseline["backup_id"], "--output", destination, "worker")
                def receiving():
                    paths = temporary_paths() - before
                    if len(paths) != 1:
                        return False
                    database = self.operator + "/" + next(iter(paths)) + "/database.db"
                    return self.remote("worker", "test", "-s" if variant == "stall-mid-payload" else "-f", database, check=False).returncode == 0
                self.poll(receiving, 20)
                observed = json.loads(self.remote("worker", "cat", fixture + "/observed").stdout)
                assert observed["mode"] == variant and observed["backup_id"] == self.baseline["backup_id"]
                self.remote("worker", "systemctl", "--user", "kill", "--kill-whom=main", "--signal=KILL", unit)
                self.poll(lambda: self.remote("worker", "systemctl", "--user", "show", unit, "--property=ActiveState", "--value").stdout.strip() == "failed", 20)
                assert self.remote("worker", "systemctl", "--user", "show", unit, "--property=ExecMainStatus", "--value").stdout.strip() == "9"
            finally:
                write_keys(original)
                self.remote("worker", "systemctl", "--user", "stop", unit, check=False)
                self.remote("worker", "systemctl", "--user", "reset-failed", unit, check=False)
            assert self.remote("worker", "test", "-e", destination, check=False).returncode != 0
            partials = temporary_paths() - before
            assert len(partials) == 1, "SIGKILL must exercise an actual unpublished download"
            partial = self.operator + "/" + next(iter(partials)) + "/database.db"
            digest = self.remote("worker", "sha256sum", partial).stdout
            self.cli("backup-worker", "pull", "--archive", self.archive_path,
                     "--backup", self.baseline["backup_id"], "--output", destination, "worker")
            assert self.restored_rows(destination) == self.baseline_rows
            assert self.remote("worker", "sha256sum", partial).stdout == digest
            assert temporary_paths() == before | partials
            assert self.remote("worker", "cat", sibling).stdout == "preserve unrelated restore bytes"
            self.case("RST-04", "cli-sigkill-" + variant, "actual downloading CLI dies by SIGKILL before publication; retry restores exact bytes at the same destination and preserves the abandoned private partial", profile="C+F")



    def lifecycle_lost_acknowledgements(self):
        from pathlib import Path
        root = '/home/podman/e2e-lifecycle-ack'
        journal_path = '/home/podman/.local/state/deploy/backup-worker/lifecycle.json'
        before = self.runtime()
        public = (self.root/'admin-key.pub').read_text().split()[1]
        for role, operation, stage in (
            ('worker', 'rotate-key-prepare', 'prepared'),
            ('app', 'rotate', 'prepared'),
            ('worker', 'rotate-key-finish', 'complete'),
        ):
            source = next(s for s in self.runtime()['sources'] if s['alias'] == 'app')
            old_key = self.operator + '/old-key-before-' + operation
            self.remote('worker', 'cp', source['key_file'], old_key)
            self.remote(role, 'mkdir', '-p', root)
            self.copy(Path(__file__).with_name('lifecycle_ack_fault.py'), role, root+'/fault.py')
            self.remote(role, 'chown', '1000:1000', root+'/fault.py', root=True)
            self.remote(role, 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/"operation").write_text(sys.argv[2]); (p/"completed").unlink(missing_ok=True)', root, operation)
            keys = '/home/podman/.ssh/authorized_keys'
            original = self.remote(role, 'cat', keys).stdout
            lines = original.splitlines()
            matches = [i for i,line in enumerate(lines) if public in line.split()]
            assert len(matches) == 1
            lines[matches[0]] = 'restrict,command="/usr/bin/python3 ' + root + '/fault.py" ' + lines[matches[0]]
            def write_keys(value):
                self.remote(role, 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, value)
            unit = 'e2e-lifecycle-' + operation
            write_keys('\n'.join(lines)+'\n')
            try:
                self.remote('worker', 'systemd-run', '--user', '--unit='+unit, self.operator+'/deploy', '--servers', self.operator+'/server.yaml', 'backup-worker', 'rotate-key', '--source', 'app', 'worker')
                self.poll(lambda: self.remote(role, 'test', '-s', root+'/completed', check=False).returncode == 0, 180)
                observed = json.loads(self.remote(role, 'cat', root+'/completed').stdout)
                assert observed['operation'] == operation and observed['remote_exit'] == 0
                prepared = json.loads(self.remote('worker', 'cat', journal_path).stdout)
                assert prepared['stage'] == stage and prepared['operation'] == 'rotate-key'
                self.remote('worker', 'systemctl', '--user', 'kill', '--kill-whom=main', '--signal=KILL', unit)
                self.poll(lambda: self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=ActiveState', '--value').stdout.strip() == 'failed', 20)
                assert self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=ExecMainStatus', '--value').stdout.strip() == '9'
            finally:
                # Remove only the injected administrator restriction, retaining
                # the source grants the real rotation already committed.
                current = self.remote(role, 'cat', keys).stdout
                injected = 'restrict,command="/usr/bin/python3 ' + root + '/fault.py" '
                restored = [line.removeprefix(injected) if public in line.split() else line for line in current.splitlines()]
                assert sum(public in line.split() for line in restored) == 1
                write_keys('\n'.join(restored)+'\n')
                self.remote('worker', 'systemctl', '--user', 'stop', unit, check=False)
                self.remote('worker', 'systemctl', '--user', 'reset-failed', unit, check=False)
            if stage != 'complete':
                self.cli('backup-worker', 'rotate-key', '--source', 'app', 'worker', timeout=300)
            # A new rotate command after completed rotation intentionally starts
            # a new operation. Inspect completed retained evidence instead of
            # treating an unobserved reply as permission to rotate again.
            completed = json.loads(self.remote('worker', 'cat', journal_path).stdout)
            assert completed['stage'] == 'complete'
            assert completed['public_key'] == prepared['public_key']
            assert completed['previous'] == prepared['previous']
            after = self.runtime()
            assert (after['worker_id'], after['archive_id']) == (before['worker_id'], before['archive_id'])
            source = next(s for s in after['sources'] if s['alias'] == 'app')
            assert self.source_ssh(source).returncode == 0
            denied = self.source_ssh(source, key=old_key)
            assert denied.returncode != 0 and 'Permission denied' in denied.stdout
            assert self.remote('worker', 'test', '-e', source['key_file']+'.next', check=False).returncode != 0
            assert self.pull_rows(self.capture()[0], 'after-lost-'+operation) == self.expected
            self.case('ENR-07' if stage != 'complete' else 'OPS-07', 'lost-ack-'+operation, 'real remote '+operation+' commits before the operator is killed without its acknowledgement; retained evidence converges to the same prepared key and exact capture remains usable', profile='C+F')

    def enroll_second_source_lost_ack(self):
        from pathlib import Path
        root = '/home/podman/e2e-lifecycle-ack'
        keys = '/home/podman/.ssh/authorized_keys'
        public = (self.root/'admin-key.pub').read_text().split()[1]
        before = self.runtime()
        original_source = self.remote('app', 'sha256sum', keys).stdout.strip()
        self.remote('app2', 'mkdir', '-p', root)
        self.copy(Path(__file__).with_name('lifecycle_ack_fault.py'), 'app2', root+'/fault.py')
        self.remote('app2', 'chown', '1000:1000', root+'/fault.py', root=True)
        self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/"operation").write_text("enroll"); (p/"completed").unlink(missing_ok=True)', root)
        original = self.remote('app2', 'cat', keys).stdout
        injected = 'restrict,command="/usr/bin/python3 '+root+'/fault.py" '
        lines = original.splitlines()
        matches = [i for i,line in enumerate(lines) if public in line.split()]
        assert len(matches)==1
        lines[matches[0]] = injected+lines[matches[0]]
        self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, '\n'.join(lines)+'\n')
        unit = 'e2e-source-enrollment-ack'
        try:
            retained_setup = None
            for offset in ('first', 'middle', 'last'):
                mode = 'truncate-helper-'+offset
                self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/"operation").write_text(sys.argv[2]); (p/"truncated").unlink(missing_ok=True)', root, mode)
                self.reject('backup-worker', 'apply', 'worker')
                observed = json.loads(self.remote('app2', 'cat', root+'/truncated').stdout)
                assert observed['cleaned'] and observed['mode']==mode and 0 < observed['offset'] < observed['expected']
                partial = json.loads(self.remote('worker', 'cat', '/home/podman/.local/state/deploy/backup-worker/setup.json').stdout)
                assert partial['stage'] != 'complete'
                if retained_setup is None:
                    retained_setup = partial['id']
                assert partial['id'] == retained_setup
                assert self.runtime() == before
                assert self.remote('app', 'sha256sum', keys).stdout.strip() == original_source
                assert self.remote('app2', 'cat', keys).stdout == '\n'.join(lines)+'\n'
                self.case('PKG-08', 'source-bootstrap-truncated-'+offset, 'actual SSH bootstrap receives an incomplete ELF stream at '+offset+' offset, refuses execution, removes only its partial artifact and retains the same setup intent without publishing source grants', profile='C+F')
            self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\n(Path(sys.argv[1])/"operation").write_text("enroll")', root)
            self.remote('worker', 'systemd-run', '--user', '--unit='+unit, self.operator+'/deploy', '--servers', self.operator+'/server.yaml', 'backup-worker', 'apply', 'worker')
            self.poll(lambda: self.remote('app2', 'test', '-s', root+'/completed', check=False).returncode==0, 180)
            committed = json.loads(self.remote('app2', 'cat', root+'/completed').stdout)
            assert committed['operation']=='enroll' and committed['worker_id']==before['worker_id']
            pending = json.loads(self.remote('worker', 'cat', '/home/podman/.local/state/deploy/backup-worker/setup.json').stdout)
            assert pending['id'] == retained_setup
            self.remote('worker', 'systemctl', '--user', 'kill', '--signal=KILL', '--kill-whom=main', unit)
            self.poll(lambda: self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=ActiveState', '--value').stdout.strip()=='failed', 20)
            assert self.remote('worker', 'systemctl', '--user', 'show', unit, '--property=ExecMainStatus', '--value').stdout.strip()=='9'
        finally:
            current = self.remote('app2', 'cat', keys).stdout
            restored = [line.removeprefix(injected) if public in line.split() else line for line in current.splitlines()]
            assert sum(public in line.split() for line in restored)==1
            self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, '\n'.join(restored)+'\n')
            self.remote('worker', 'systemctl', '--user', 'stop', unit, check=False)
            self.remote('worker', 'systemctl', '--user', 'reset-failed', unit, check=False)
        enrolled_grants = self.remote('app2', 'cat', keys).stdout
        self.poll(lambda: self.remote('worker', 'python3', '-c', 'import fcntl\nf=open("/home/podman/.local/state/deploy/locks/backup-worker-setup.lock","rb"); fcntl.flock(f,fcntl.LOCK_EX|fcntl.LOCK_NB)', check=False).returncode==0, 180)
        self.cli('backup-worker', 'apply', 'worker', timeout=300)
        after = self.runtime()
        source = next(s for s in after['sources'] if s['alias']=='app2')
        assert source['source_id']==committed['source_id']
        assert (after['worker_id'],after['archive_id'])==(before['worker_id'],before['archive_id'])
        assert self.remote('app2', 'cat', keys).stdout==enrolled_grants
        assert self.remote('app', 'sha256sum', keys).stdout.strip()==original_source
        completed = json.loads(self.remote('worker', 'cat', '/home/podman/.local/state/deploy/backup-worker/setup.json').stdout)
        assert completed['id']==pending['id'] and completed['stage']=='complete'
        assert completed['source_enrollments']['app2']['fingerprint']==committed['fingerprint']
        assert self.source_ssh(source).returncode==0
        self.case('ENR-03', 'source-enrollment-committed-without-ack', 'actual second-source enrollment commits before the operator is killed; identical retry retains the source identity and exact grants without changing the first source', profile='C+F')


    def installation_resource_failures(self):
        from pathlib import Path
        root = '/home/podman/e2e-setup-resource'
        keys = '/home/podman/.ssh/authorized_keys'
        public = (self.root/'admin-key.pub').read_text().split()[1]
        before = self.runtime()
        source_grants = self.remote('app', 'cat', keys).stdout
        self.remote('app2', 'mkdir', '-p', root+'/scratch')
        self.copy(Path(__file__).with_name('setup_resource_fault.py'), 'app2', root+'/fault.py')
        self.remote('app2', 'chown', '1000:1000', root+'/fault.py', root=True)
        original = self.remote('app2', 'cat', keys).stdout
        lines = original.splitlines()
        matches = [i for i, line in enumerate(lines) if public in line.split()]
        assert len(matches) == 1
        lines[matches[0]] = 'restrict,command="/usr/bin/python3 '+root+'/fault.py" '+lines[matches[0]]
        self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, '\n'.join(lines)+'\n')
        try:
            for mode in ('memory', 'tasks', 'space'):
                mounted = False
                self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/"mode").write_text(sys.argv[2]); (p/"entered").unlink(missing_ok=True)', root, mode)
                try:
                    if mode == 'space':
                        self.remote('app2', 'mount', '-t', 'tmpfs', '-o', 'size=1m,mode=0700,uid=1000,gid=1000', 'tmpfs', root+'/scratch', root=True)
                        mounted = True
                    result = self.cli('backup-worker', 'apply', 'app2', check=False, timeout=180)
                    assert result.returncode != 0, result.stdout
                    assert self.remote('app2', 'cat', root+'/entered').stdout == mode
                    observed = json.loads(self.remote('app2', 'cat', root+'/result.json').stdout)
                    assert observed['code'] != 0
                    if mode == 'memory':
                        assert self.remote('app2', 'systemctl', '--user', 'show', 'e2e-setup-memory.service', '--property=Result', '--value').stdout.strip() == 'oom-kill'
                    elif mode == 'tasks':
                        assert self.remote('app2', 'systemctl', '--user', 'show', 'e2e-setup-tasks.service', '--property=TasksMax', '--value').stdout.strip() == '1'
                        assert observed['tasks_exhausted'], observed
                    else:
                        assert observed['no_space'], observed
                        assert self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nassert not list(Path(sys.argv[1]).iterdir())', root+'/scratch').returncode == 0
                    assert self.runtime() == before
                    assert self.remote('app', 'cat', keys).stdout == source_grants
                    assert self.remote('app2', 'systemctl', '--user', 'is-active', '--quiet', 'deploy-backup.timer', check=False).returncode != 0
                    self.case('ENV-10', 'actual-bootstrap-'+mode, 'kernel '+mode+' exhaustion aborts real SSH helper installation without changing existing worker/source authority or activating a partial target', profile='C+F')
                finally:
                    if mounted:
                        self.remote('app2', 'umount', root+'/scratch', root=True)
                    if mode != 'space':
                        self.remote('app2', 'systemctl', '--user', 'stop', 'e2e-setup-'+mode+'.service', check=False)
                        self.remote('app2', 'systemctl', '--user', 'reset-failed', 'e2e-setup-'+mode+'.service', check=False)
        finally:
            self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, original)

    def platform_refusals(self):
        from pathlib import Path
        root = '/home/podman/e2e-platform-fault'
        keys = '/home/podman/.ssh/authorized_keys'
        public = (self.root/'admin-key.pub').read_text().split()[1]
        before = self.runtime()
        grants = self.remote('app', 'cat', keys).stdout
        original = self.remote('app2', 'cat', keys).stdout
        self.remote('app2', 'mkdir', '-p', root)
        self.copy(Path(__file__).with_name('platform_fault.py'), 'app2', root+'/fault.py')
        self.remote('app2', 'chown', '1000:1000', root+'/fault.py', root=True)
        lines = original.splitlines()
        selected = [i for i,line in enumerate(lines) if public in line.split()]
        assert len(selected)==1
        lines[selected[0]] = 'restrict,command="/usr/bin/python3 '+root+'/fault.py" '+lines[selected[0]]
        self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, '\n'.join(lines)+'\n')
        try:
            for field, value in (('os','freebsd'), ('arch','386'), ('arch','riscv64'), ('uid',0)):
                self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/"mode").write_text(sys.argv[2]); (p/"entered").unlink(missing_ok=True); (p/"unexpected-command").unlink(missing_ok=True)', root, json.dumps([field,value]))
                result = self.reject('backup-worker', 'apply', 'app2')
                assert '93' not in result.stdout, result.stdout
                assert self.remote('app2', 'cat', root+'/entered').stdout==field
                assert self.remote('app2', 'test', '-e', root+'/unexpected-command', check=False).returncode != 0
                assert self.remote('app2', 'test', '-e', '/home/podman/.local/state/deploy/backup-worker/setup.json', check=False).returncode != 0
                assert self.runtime()==before and self.remote('app', 'cat', keys).stdout==grants
                self.case('ENV-05', 'ssh-platform-'+field+'-'+str(value), 'public setup refuses unsupported '+field+' inspection facts before any bootstrap command, ownership journal or source grant; only the SSH inspection facts are synthetic', profile='C+F')
        finally:
            self.remote('app2', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, original)

    def missing_runtime_image(self):
        import copy
        installed = self.runtime()
        catalog = json.loads(self.remote('worker', 'cat', self.operator+'/workers/catalog.json').stdout)
        reference = catalog['linux']['amd64']['backup_image']
        image_id = self.remote('worker', 'podman', 'image', 'inspect', '--format', '{{.Id}}', reference).stdout.strip()
        snapshots = {entry['backup_id'] for entry in self.archive()['entries']}
        source_grants = self.remote('app', 'cat', '/home/podman/.ssh/authorized_keys').stdout
        assert 'backup_worker' not in self.inventory['servers']['app2']
        policy = copy.deepcopy(self.inventory['servers']['worker']['backup_worker'])
        policy.pop('restore_checks', None)
        self.inventory['servers']['app2']['backup_worker'] = policy
        self.save_inventory()
        completed = False
        try:
            self.platform_refusals()
            self.installation_resource_failures()
            assert self.remote('app2', 'podman', 'image', 'exists', reference, check=False).returncode == 1
            self.reject('backup-worker', 'apply', 'app2')
            assert self.runtime() == installed
            assert self.remote('app2', 'podman', 'image', 'exists', reference, check=False).returncode == 1
            assert self.remote('app2', 'systemctl', '--user', 'is-active', '--quiet', 'deploy-backup.timer', check=False).returncode != 0
            assert {entry['backup_id'] for entry in self.archive()['entries']} == snapshots
            retained = json.loads(self.remote('app2', 'cat', '/home/podman/.local/state/deploy/backup-worker/setup.json').stdout)
            assert retained['stage'] != 'complete'
            self.copy(self.root/'backup.oci.tar', 'app2', '/tmp/e2e-backup.oci.tar')
            self.remote('app2', 'podman', 'load', '--input', '/tmp/e2e-backup.oci.tar', timeout=300)
            assert self.remote('app2', 'podman', 'image', 'inspect', '--format', '{{.Id}}', reference).stdout.strip() == image_id
            self.cli('backup-worker', 'apply', 'app2', timeout=300)
            completed = True
            final = json.loads(self.remote('app2', 'cat', '/home/podman/.local/state/deploy/backup-worker/setup.json').stdout)
            assert final['stage'] == 'complete' and final['id'] == retained['id']
            assert final['worker_id'] == retained['worker_id']
            self.cli('backup-worker', 'run', 'app2')
            def finished():
                status = json.loads(self.remote('app2', '/home/podman/.local/lib/deploy/backup-worker/deploy', 'backup-worker', 'status', '--local', '--json').stdout)
                return status['run']['complete'] and status['run']['captured'] == 1
            self.poll(finished, 150)
            entries = json.loads(self.cli('backup-worker', 'list', '--archive', self.archive_path, '--json', 'app2').stdout)['entries']
            assert len(entries) == 1
            destination = self.operator+'/fresh-worker-restored'
            self.cli('backup-worker', 'pull', '--archive', self.archive_path, '--backup', entries[0]['backup_id'], '--output', destination, 'app2')
            assert self.restored_rows(destination) == self.expected
            self.case('PKG-04', 'fresh-worker-missing-runtime-offline', 'missing immutable runtime prevents fresh installation; importing the exact OCI image resumes the same retained setup and worker identity and produces an exact restore', profile='C')
        finally:
            if completed:
                self.cli('backup-worker', 'uninstall', 'app2', timeout=300)
            del self.inventory['servers']['app2']['backup_worker']
            self.save_inventory()
        assert self.remote('app', 'cat', '/home/podman/.ssh/authorized_keys').stdout == source_grants
        assert self.runtime() == installed
        assert self.pull_rows(self.capture()[0], 'after-runtime-image-restored') == self.expected

    def restore_checker_adversaries(self):
        import copy
        from pathlib import Path
        root = self.operator + '/checker-adversaries'
        executable = self.root/'restore-checker-probe'
        self.build_executable(Path(__file__).with_name('restore-checker-probe.go'), executable)
        self.remote('worker', 'mkdir', '-p', root)
        self.copy(executable, 'worker', root+'/checker')
        self.remote('worker', 'chown', '1000:1000', root+'/checker', root=True)
        self.remote('worker', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', root+'/Containerfile', 'FROM '+self.todo_image+'\nCOPY checker /checker\n')
        tag = 'localhost/e2e-checker-adversary:latest'
        self.remote('worker', 'podman', 'build', '--pull=never', '--timestamp=0', '-t', tag, '-f', root+'/Containerfile', root, timeout=180)
        digest = self.remote('worker', 'podman', 'image', 'inspect', '--format', '{{.Digest}}', tag).stdout.strip()
        image = tag.split(':')[0]+'@'+digest
        policy = self.inventory['servers']['worker']['backup_worker']
        original = copy.deepcopy(policy['restore_checks'])
        snapshots = {e['backup_id'] for e in self.archive()['entries']}
        try:
            for mode in ('no-op', 'malformed', 'wrong-input', 'no-startup', 'no-query', 'wrong-schema', 'unknown-field', 'sandbox'):
                policy['restore_checks'] = [dict(original[0], image=image, command=['/checker', mode])]
                self.save_inventory()
                self.cli('backup-worker', 'apply', 'worker', timeout=300)
                self.remote('worker', 'systemctl', '--user', 'start', 'deploy-backup-health.service')
                until = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time()+3600))
                self.cli('backup-worker', 'pause', '--until', until, 'worker')
                args = ('backup-worker', 'restore-check', '--source', 'app', '--instance', 'todo-e2e', '--backup', self.baseline['backup_id'], 'worker')
                result = self.cli(*args) if mode == 'sandbox' else self.reject(*args)
                record = json.loads(result.stdout.splitlines()[0])
                assert record['backup_id'] == self.baseline['backup_id']
                assert (record['result'] == 'passed') == (mode == 'sandbox'), record
                if mode == 'sandbox':
                    assert record['negative_controls'] and record['tested_input_sha256'] == self.baseline['header']['sha256']
                assert {e['backup_id'] for e in self.archive()['entries']} == snapshots
                assert self.pull_rows(self.baseline, 'checker-'+mode) == self.baseline_rows
                self.case('RST-08' if mode == 'sandbox' else 'RST-06', 'actual-checker-'+mode,
                          'actual isolated checker '+mode+' cannot fabricate recovery evidence or modify the archive; exact snapshot remains restorable', profile='C+F')
        finally:
            policy['restore_checks'] = original
            self.save_inventory()
            self.cli('backup-worker', 'apply', 'worker', timeout=300)
            self.resume_maintenance()
        assert self.pull_rows(self.capture()[0], 'after-adversarial-checkers') == self.expected

    def large_dataset_restore(self):
        import hashlib
        # A bounded, deterministic payload exercises more than tiny fixtures.
        # Target-specific RTO/throughput qualification remains separate.
        blocks, block_bytes = 32, 1024*1024
        expected = {str(i): hashlib.sha256(hashlib.shake_256(('deploy-e2e-blob-'+str(i)).encode()).digest(block_bytes)).hexdigest() for i in range(blocks)}
        self.remote('app', 'python3', '-c', r'''
import hashlib,sqlite3,sys
c=sqlite3.connect(sys.argv[1],timeout=10)
c.execute('CREATE TABLE e2e_large_payload (id INTEGER PRIMARY KEY, body BLOB NOT NULL, bytes INTEGER NOT NULL CHECK(length(body)=bytes))')
c.execute('CREATE INDEX e2e_large_sizes ON e2e_large_payload(bytes)')
for i in range(int(sys.argv[2])):
 body=hashlib.shake_256(('deploy-e2e-blob-'+str(i)).encode()).digest(int(sys.argv[3]))
 c.execute('INSERT INTO e2e_large_payload VALUES (?,?,?)',(i,body,len(body)))
c.commit(); c.close()
''', self.database_path, str(blocks), str(block_bytes), timeout=60)
        try:
            started = time.monotonic()
            entry = self.capture()[0]
            capture_seconds = time.monotonic()-started
            assert entry['header']['size'] >= blocks*block_bytes
            destination = self.operator+'/large-dataset-restored'
            started = time.monotonic()
            self.cli('backup-worker', 'pull', '--archive', self.archive_path, '--backup', entry['backup_id'], '--output', destination, 'worker', timeout=120)
            restore_seconds = time.monotonic()-started
            actual = json.loads(self.remote('worker', 'python3', '-c', r'''
import hashlib,json,sqlite3,sys
c=sqlite3.connect('file:'+sys.argv[1]+'/database.db?mode=ro',uri=True)
assert c.execute('pragma integrity_check').fetchone()==('ok',)
assert c.execute("SELECT count(*) FROM sqlite_master WHERE type='index' AND name='e2e_large_sizes'").fetchone()==(1,)
print(json.dumps({str(i):hashlib.sha256(body).hexdigest() for i,body in c.execute('SELECT id,body FROM e2e_large_payload ORDER BY id')}))
''', destination).stdout)
            assert actual == expected
            assert self.restored_rows(destination) == self.expected
            assert self.http('/api/todos') == self.expected
            self.case('RST-09', '32mib-independent-blob-oracle', 'actual 32 MiB multi-table/indexed snapshot restores every independently generated BLOB and unchanged application rows', profile='C+F', payload_bytes=entry['header']['size'], capture_seconds=round(capture_seconds,3), restore_seconds=round(restore_seconds,3))
            self.source_stream_during_deployment(entry, expected)
        finally:
            self.remote('app', 'python3', '-c', 'import sqlite3,sys\nc=sqlite3.connect(sys.argv[1],timeout=10); c.execute("DROP TABLE e2e_large_payload"); c.commit(); c.execute("VACUUM"); c.close()', self.database_path, timeout=60)
        assert self.http('/api/todos') == self.expected
        assert self.pull_rows(self.capture()[0], 'after-large-dataset') == self.expected

    def source_stream_during_deployment(self, entry, expected_blobs):
        from pathlib import Path
        root = self.operator+'/source-reader'
        self.remote('worker', 'mkdir', root)
        self.copy(Path(__file__).with_name('source_reader.py'), 'worker', root+'/reader.py')
        self.remote('worker', 'chown', '1000:1000', root+'/reader.py', root=True)
        self.remote('worker', 'systemd-run', '--user', '--unit=e2e-source-reader', '--collect',
                    'python3', root+'/reader.py', root, json.dumps(self.runtime()['sources'][0]),
                    json.dumps(entry['header']['attempt']))
        try:
            self.poll(lambda: self.remote('worker', 'test', '-f', root+'/ready', check=False).returncode == 0, 30)
            # The reader retains backpressure through SSH, so only completed
            # materialization can have released the real deployment locks.
            self.remote('app', 'python3', '-c', r'''
import fcntl,hashlib
from pathlib import Path
locks=[]
for value,prefix in (('todo-e2e',''),('/home/podman/apps/todo','target-')):
 p=Path('/home/podman/.local/state/deploy/locks')/(prefix+hashlib.sha256(value.encode()).hexdigest()+'.lock')
 f=p.open('rb'); fcntl.flock(f,fcntl.LOCK_EX|fcntl.LOCK_NB); locks.append(f)
''')
            project = self.operator+'/project'
            # Use the known good original recipe, preserving the database mount.
            self.remote('worker', 'bash', '-c', 'set -eu; cd /home/podman/operator/project; git show v0.0.1:deploy.yaml > deploy.yaml; git add deploy.yaml; git -c user.name=Deploy-E2E -c user.email=e2e@localhost commit --allow-empty -qm stream-deployment; git tag v0.0.4; ../deploy --servers ../server.yaml release v0.0.4 test', timeout=90)
            assert self.remote('worker', 'systemctl', '--user', 'is-active', '--quiet', 'e2e-source-reader.service', check=False).returncode == 0
            assert self.remote('worker', 'test', '-e', root+'/complete', check=False).returncode != 0
            assert self.http('/api/todos') == self.expected
            self.inspection_during_io(root)
            self.remote('worker', 'touch', root+'/release')
            self.poll(lambda: self.remote('worker', 'test', '-f', root+'/complete', check=False).returncode == 0, 35)
            streamed = json.loads(self.remote('worker', 'cat', root+'/complete').stdout)
            assert streamed['release_id'] == entry['header']['release_id']
            actual = json.loads(self.remote('worker', 'python3', '-c', r'''
import hashlib,json,sqlite3,sys
c=sqlite3.connect('file:'+sys.argv[1]+'/database.db?mode=ro',uri=True)
assert c.execute('pragma integrity_check').fetchone()==('ok',)
print(json.dumps({str(i):hashlib.sha256(body).hexdigest() for i,body in c.execute('SELECT id,body FROM e2e_large_payload')}))
''', root).stdout)
            assert actual == expected_blobs
            after = self.capture()[0]
            assert after['header']['release_id'] != streamed['release_id']
            assert self.pull_rows(after, 'after-deploy-during-source-stream') == self.expected
            self.case('CAP-07', 'deploy-during-actual-ssh-backpressure', 'actual release completes while a materialized 32 MiB source stream is blocked; old stream and new capture retain their respective release identity and exact data', profile='C')
        finally:
            self.remote('worker', 'touch', root+'/release')
            self.remote('worker', 'systemctl', '--user', 'stop', 'e2e-source-reader.service', check=False)

    def inspection_during_io(self, root):
        self.remote('worker', 'systemd-run', '--user', '--unit=e2e-io-pressure', '--collect',
                    'python3', '-c', r'''
import os,sys
from pathlib import Path
p=Path(sys.argv[1]); block=b'x'*(1024*1024); count=0
with (p/'io-pressure').open('xb',buffering=0) as out:
 while True:
  out.seek(0)
  for _ in range(16):
   out.write(block); os.fdatasync(out.fileno()); count+=len(block)
  (p/'io-progress-next').write_text(str(count)); (p/'io-progress-next').replace(p/'io-progress')
''', root)
        try:
            self.poll(lambda: self.remote('worker', 'test', '-f', root+'/io-progress', check=False).returncode==0, 20)
            before = int(self.remote('worker', 'cat', root+'/io-progress').stdout)
            runtime = self.runtime()
            durations = []
            for _ in range(3):
                started = time.monotonic()
                self.backup_status()
                monitor = self.monitor_status()
                assert monitor.get('state'), monitor
                assert self.archive()['complete']
                elapsed = time.monotonic()-started
                assert elapsed < 15, elapsed
                durations.append(round(elapsed,3))
            after = int(self.remote('worker', 'cat', root+'/io-progress').stdout)
            assert after > before
            assert self.runtime()==runtime
            assert self.remote('worker', 'systemctl', '--user', 'is-active', '--quiet', 'e2e-source-reader.service', check=False).returncode==0
            assert self.remote('worker', 'test', '-e', root+'/complete', check=False).returncode != 0
            self.case('OPS-04', 'inspection-under-ssh-backpressure-and-fsync', 'status, monitor and archive inspection stay within declared bounds while a real SSH snapshot stream is backpressured and an independent bounded file is repeatedly written and synced; exact stream restoration follows', profile='C', inspection_seconds=durations, concurrent_synced_bytes=after-before, temporary_file_bytes=16*1024*1024)
        finally:
            self.remote('worker', 'systemctl', '--user', 'stop', 'e2e-io-pressure.service', check=False)
            self.remote('worker', 'rm', '-f', '--', root+'/io-pressure', root+'/io-progress', root+'/io-progress-next')

    def inventory_classification(self):
        import shlex
        directory = '/home/podman/.config/containers/systemd'
        names = ('e2e-unmarked', 'e2e-malformed')
        image = self.remote('app', 'podman', 'image', 'inspect', 'localhost/todo-e2e:latest', '--format', '{{.Id}}').stdout.strip()
        body = '[Container]\nImage='+image+'\nPull=never\nNetwork=none\nEnvironment=DB_PATH=/tmp/todo.db\n[Service]\nTimeoutStartSec=30\n'
        for name in names:
            content = ('# deploy:metadata {broken}\n' if name.endswith('malformed') else '')+body
            self.remote('app', 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]); assert not p.exists(); p.write_text(sys.argv[2])', directory+'/'+name+'.container', content)
        self.remote('app', 'systemctl', '--user', 'daemon-reload')
        self.remote('app', 'systemctl', '--user', 'start', 'e2e-unmarked.service')
        self.poll(lambda: 'Disposable todo fixture listening' in self.remote('app', 'podman', 'logs', 'systemd-e2e-unmarked', check=False).stdout, 30)
        def inspect():
            result = json.loads(self.cli('ls', '--json', 'app').stdout)
            assert result['complete']
            return {entry['service']:entry for entry in result['entries'] if entry.get('service')}
        def activity():
            return self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', 'e2e-unmarked.service', '--property=Id,ActiveState,MainPID').stdout
        def action(verb):
            return self.remote('worker', 'bash', '-c', 'cd '+shlex.quote(self.operator+'/project')+' && ../deploy --servers ../server.yaml '+verb+' test')
        try:
            before = activity()
            unit_hash = self.remote('app', 'sha256sum', directory+'/todo-e2e.container').stdout
            for _ in range(3):
                entries = inspect()
                assert entries['todo-e2e']['management']=='deploy' and entries['todo-e2e']['ownership']=='confirmed'
                assert entries['todo-e2e']['state']=='running'
                assert entries['e2e-unmarked']['management']=='unmarked' and entries['e2e-unmarked']['ownership']=='unproven'
                assert entries['e2e-malformed']['management']=='malformed-marker'
                assert 'e2e-absent' not in entries
                assert activity()==before
                assert self.remote('app', 'sha256sum', directory+'/todo-e2e.container').stdout==unit_hash
            fresh = self.capture(count=len(self.runtime()['sources']))
            assert all(entry['header']['attempt']['service'] not in names for entry in fresh)
            self.case('INV-01', 'owned-unmarked-malformed-absent', 'real inventory distinguishes committed application ownership, an unmarked running container, malformed metadata and absence; capture publishes only enrolled bindings', profile='C')
            self.case('INV-02', 'repeat-inventory-read-only', 'repeated public inventory reads preserve application unit bytes, service activity and process identities', profile='C')
            self.inventory_partial()
            foreign_before = self.remote('app', 'systemctl', '--user', 'show', 'e2e-unmarked.service', '--property=MainPID,ActiveState').stdout
            action('stop')
            stopped = self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', '--property=ActiveState', '--value').stdout.strip()
            assert stopped in ('inactive', 'failed')
            assert inspect()['todo-e2e']['state'] == stopped
            assert self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', '--property=MainPID', '--value').stdout.strip() == '0'
            assert self.remote('app', 'systemctl', '--user', 'is-active', '--quiet', 'todo-e2e.service', check=False).returncode!=0
            assert self.remote('app', 'systemctl', '--user', 'show', 'e2e-unmarked.service', '--property=MainPID,ActiveState').stdout==foreign_before
            action('start')
            self.poll(lambda: self.http('/api/todos')==self.expected, 30)
            old_pid = self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', '--property=MainPID', '--value').stdout.strip()
            action('restart')
            self.poll(lambda: self.http('/api/todos')==self.expected, 30)
            new_pid = self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', '--property=MainPID', '--value').stdout.strip()
            assert old_pid!='0' and new_pid!='0' and old_pid!=new_pid
            assert self.remote('app', 'systemctl', '--user', 'show', 'e2e-unmarked.service', '--property=MainPID,ActiveState').stdout==foreign_before
            self.case('INV-06', 'public-stop-start-restart-scoping', 'public service commands change only the addressed owned application; independent running container identity and exact SQLite rows survive', profile='C')
        finally:
            self.remote('app', 'systemctl', '--user', 'start', 'todo-e2e.service')
            self.remote('app', 'systemctl', '--user', 'stop', 'e2e-unmarked.service', 'e2e-malformed.service', check=False)
            self.remote('app', 'rm', '--', *(directory+'/'+name+'.container' for name in names))
            self.remote('app', 'systemctl', '--user', 'daemon-reload')

    def inventory_partial(self):
        # Replace only the disposable host tool's read-only ps response. Every
        # other invocation reaches the actual Podman executable unchanged.
        path = '/usr/bin/podman'
        saved = path+'.e2e-inventory-original'
        wrapper = r'''#!/usr/bin/python3
import os,sys,time
from pathlib import Path
if sys.argv[1:3] == ['ps','--all']:
 mode=Path('/tmp/e2e-inventory-mode').read_text()
 Path('/tmp/e2e-inventory-entered').write_text(str(os.getpid()))
 if mode=='hung': time.sleep(60)
 else: print('{malformed inventory response')
 sys.exit(0)
os.execv('/usr/bin/podman.e2e-inventory-original',['podman',*sys.argv[1:]])
'''
        unit = '/home/podman/.config/containers/systemd/todo-e2e.container'
        before = self.remote('app', 'sha256sum', unit).stdout
        pid = self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', '--property=MainPID', '--value').stdout
        self.remote('app', 'mv', path, saved, root=True)
        try:
            self.remote('app', 'python3', '-c', 'from pathlib import Path\nimport sys\np=Path(sys.argv[1]);p.write_text(sys.argv[2]);p.chmod(0o755)', path, wrapper, root=True)
            for mode in ('malformed', 'hung'):
                self.remote('app', 'python3', '-c', "from pathlib import Path; import sys; Path('/tmp/e2e-inventory-mode').write_text(sys.argv[1]); Path('/tmp/e2e-inventory-entered').unlink(missing_ok=True)", mode)
                started = time.monotonic()
                result = self.cli('ls', '--json', 'app', check=False, timeout=40)
                elapsed = time.monotonic()-started
                report = json.loads(result.stdout)
                assert not report['complete'] and report['diagnostics'], report
                assert any(row.get('service')=='todo-e2e' for row in report['entries']), report
                assert elapsed < 30, elapsed
                child = self.remote('app', 'cat', '/tmp/e2e-inventory-entered').stdout.strip()
                assert child.isdigit()
                assert self.remote('app', 'test', '-d', '/proc/'+child, check=False).returncode != 0
                assert self.remote('app', 'sha256sum', unit).stdout == before
                assert self.remote('app', 'systemctl', '--user', 'show', 'todo-e2e.service', '--property=MainPID', '--value').stdout == pid
                assert self.http('/api/todos') == self.expected
                self.case('INV-08', 'actual-inventory-'+mode, 'public SSH inventory bounds a '+mode+' Podman response, reaps the failing read process, retains independent service rows and exposes incomplete discovery without changing application activity', profile='C+F', elapsed_seconds=round(elapsed,3))
        finally:
            self.remote('app', 'mv', '-f', saved, path, root=True)
            self.remote('app', 'rm', '-f', '/tmp/e2e-inventory-mode', '/tmp/e2e-inventory-entered')
        assert json.loads(self.cli('ls', '--json', 'app').stdout)['complete']

    def restore_checker_images(self):
        import copy
        policy = self.inventory['servers']['worker']['backup_worker']
        original = copy.deepcopy(policy['restore_checks'])
        snapshots = {e['backup_id'] for e in self.archive()['entries']}
        runtime = self.runtime()
        args = ('backup-worker', 'restore-check', '--source', 'app', '--instance', 'todo-e2e', '--backup', self.baseline['backup_id'], 'worker')
        try:
            policy['restore_checks'] = [dict(original[0], image='localhost/todo-e2e:latest')]
            self.save_inventory()
            self.reject('backup-worker', 'apply', 'worker')
            assert self.runtime()==runtime
            self.case('RST-07', 'mutable-checker-declaration', 'a mutable restore-check image is refused before installed worker policy changes', profile='C')
            policy['restore_checks'] = original
            self.save_inventory()
            # Remove only the run-owned check image; the capture helper is a
            # different immutable artifact and remains usable.
            self.remote('worker', 'podman', 'rmi', '--force', self.todo_image)
            assert self.remote('worker', 'podman', 'image', 'exists', self.todo_image, check=False).returncode!=0
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-backup-health.service')
            until = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time()+3600))
            self.cli('backup-worker', 'pause', '--until', until, 'worker')
            result = self.reject(*args)
            assert 'inconclusive/execution-failed' in result.stdout, result.stdout
            assert self.remote('worker', 'podman', 'image', 'exists', self.todo_image, check=False).returncode!=0
            assert {e['backup_id'] for e in self.archive()['entries']}==snapshots
            assert self.pull_rows(self.baseline, 'missing-checker-image')==self.baseline_rows
            self.case('RST-07', 'missing-pinned-checker-image', 'missing exact checker image cannot grant restore evidence or trigger an implicit image substitution; historical bytes remain restorable', profile='C')
        finally:
            self.remote('worker', 'podman', 'load', '--input', '/tmp/todo.oci.tar')
            policy['restore_checks'] = original
            self.save_inventory()
            self.cli('backup-worker', 'apply', 'worker', timeout=300)
            self.resume_maintenance()
        assert self.remote('worker', 'podman', 'image', 'exists', self.todo_image, check=False).returncode==0

    def scheduled_capture_overlap(self):
        # Trigger real Persistent= timer misses while the original source call
        # is held. The forced-command gate is explicit fault injection; the
        # timer, capture process, archive and restore are production paths.
        from pathlib import Path
        import copy
        policy = self.inventory['servers']['worker']['backup_worker']
        original_policy = copy.deepcopy(policy)
        policy['max_run_time'] = '5m'
        policy['timeouts']['snapshot'] = '3m'
        policy['timeouts']['transfer'] = '3m'
        self.save_inventory()
        self.cli('backup-worker', 'apply', 'worker', timeout=300)
        self.capture(count=len(self.runtime()['sources']))
        self.fixture_admission('backup')
        self.cli('backup-worker', 'activate', 'worker')
        helper = '/home/podman/e2e-transfer-fault.py'
        keys = '/home/podman/.ssh/authorized_keys'
        original = self.remote('app', 'cat', keys).stdout
        self.copy(Path(__file__).with_name('transfer_fault.py'), 'app', helper)
        self.remote('app', 'chown', '1000:1000', helper, root=True)
        self.remote('app', 'python3', '-c', r'''
import json,re
from pathlib import Path
p=Path('/home/podman/.ssh/authorized_keys'); original=p.read_text()
pattern=r'command="([^"\n]+ source-serve [^"\n]+)"'
commands=re.findall(pattern,original); assert len(commands)==1
Path('/home/podman/e2e-source-command.json').write_text(json.dumps(commands[0]))
Path('/home/podman/e2e-transfer-mode').write_text('scheduled-overlap')
for name in ('observed','release','result'): Path('/home/podman/e2e-transfer-'+name).unlink(missing_ok=True)
p.write_text(re.sub(pattern,'command="/usr/bin/python3 /home/podman/e2e-transfer-fault.py"',original))
''')
        def missed_occurrence():
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-backup.timer')
            self.remote('worker', 'python3', '-c', "from pathlib import Path\nimport os,time\np=Path('/home/podman/.local/share/systemd/timers/stamp-deploy-backup.timer'); assert p.is_file(); os.utime(p,(time.time()-7200,time.time()-7200))")
            self.remote('worker', 'systemctl', '--user', 'start', 'deploy-backup.timer')
        def invocation():
            return self.remote('worker', 'systemctl', '--user', 'show', 'deploy-backup.service', '--property=InvocationID', '--value').stdout.strip()
        entries = {e['backup_id'] for e in self.archive()['entries']}
        previous = self.backup_status()['run']['id']
        try:
            missed_occurrence()
            self.poll(lambda: self.remote('app', 'test', '-s', '/home/podman/e2e-transfer-observed', check=False).returncode==0, 90)
            active = self.backup_status()['run']
            assert active['id'] != previous and active['finished_at'].startswith('0001-')
            first_invocation = invocation()
            assert first_invocation
            for _ in range(2):
                missed_occurrence()
                # The generated timer randomizes each missed occurrence by at
                # most 60 seconds. Observe its actual elapsed/running state,
                # rather than mistaking a previous LastTrigger for a new miss.
                self.poll(lambda: self.remote('worker', 'systemctl', '--user', 'show', 'deploy-backup.timer', '--property=SubState', '--value').stdout.strip() in ('running','elapsed'), 75)
                assert invocation() == first_invocation
                assert self.backup_status()['run']['id'] == active['id']
                assert {e['backup_id'] for e in self.archive()['entries']} == entries
            self.remote('app', 'touch', '/home/podman/e2e-transfer-release')
            self.poll(lambda: self.backup_status()['run']['id']==active['id'] and self.backup_status()['run']['complete'], 90)
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-backup.timer')
            after = [e for e in self.archive()['entries'] if e['backup_id'] not in entries]
            assert len(after)==len(self.runtime()['sources'])
            assert self.pull_rows(next(e for e in after if e['source_alias']=='app'), 'scheduled-overlap')==self.expected
            self.case('SCH-09', 'persistent-timer-misses-during-capture', 'repeated real timer misses during a blocked source call retain one systemd invocation and run identity and publish exactly one complete source set', profile='C+F')
        finally:
            self.remote('app', 'touch', '/home/podman/e2e-transfer-release')
            self.remote('app', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', keys, original)
            self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-backup.timer')
            self.poll(lambda: not self.backup_status()['run']['finished_at'].startswith('0001-'), 210)
            policy.clear()
            policy.update(original_policy)
            self.save_inventory()
            self.cli('backup-worker', 'apply', 'worker', timeout=300)
