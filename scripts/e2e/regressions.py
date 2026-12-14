"""Cross-server regressions, using public CLI operations and real persisted data.

Faults are confined to the disposable servers. No qualification reports or
production authority are synthesized. Recovery assertions inspect the actual
archive and restored SQLite databases, not just command exit status.
"""
import json
import shlex
import time
from collections import Counter


class RegressionScenarios:
    archive_path = "/home/podman/.local/share/deploy/backup-worker/archive"
    runtime_path = "/home/podman/.config/deploy/backup-worker/runtime.json"
    state_path = "/home/podman/.local/state/deploy/backup-worker/state"
    database_path = "/home/podman/apps/todo/data/todo.db"

    def reject(self, *args, contains=None):
        result = self.cli(*args, check=False)
        assert result.returncode != 0, f"unexpected success: {args}"
        if contains:
            assert contains.lower() in result.stdout.lower(), result.stdout
        return result

    def runtime(self):
        return json.loads(self.remote("worker", "cat", self.runtime_path).stdout)

    def backup_status(self):
        return json.loads(self.remote("worker", self.operator + "/deploy", "backup-worker", "status",
            "--local", "--config", self.runtime_path, "--state-dir", self.state_path, "--json").stdout)

    def resume_maintenance(self):
        previous = self.backup_status()["run"]["id"]
        # Bare `resume WORKER` resumes declarative setup. Explicit runtime paths
        # select the maintenance operation, which schedules one catch-up pass.
        self.cli("backup-worker", "resume", "--config", self.runtime_path,
                 "--state-dir", self.state_path, "worker")
        def complete():
            status = self.backup_status()
            return (status["paused_until"].startswith("0001-") and status["run"]["id"] != previous
                    and status["run"]["complete"] and not status["run"]["finished_at"].startswith("0001-"))
        self.poll(complete, 150)
        self.poll(lambda: self.remote("worker", "systemctl", "--user", "show", "deploy-backup.service",
            "--property=ActiveState", "--value").stdout.strip() == "inactive", 30)

    def capture(self, *, failures=False, count=1, timeout=150):
        previous = self.backup_status()["run"]["id"]
        existing = {e["backup_id"] for e in self.archive()["entries"]}
        self.cli("backup-worker", "run", "worker")
        observed = {}
        def finished():
            nonlocal observed
            observed = self.backup_status()["run"]
            return observed["id"] != previous and not observed["finished_at"].startswith("0001-")
        self.poll(finished, timeout)
        assert observed["captured"] == count, observed
        assert bool(observed["failures"]) == failures, observed
        assert observed["complete"] == (not failures), observed
        listing = self.archive()
        assert listing["complete"], listing
        entries = [e for e in listing["entries"] if e["backup_id"] not in existing]
        assert len(entries) == count, (observed, entries)
        # Waiting for the durable outcome alone can race systemd's final cleanup.
        self.poll(lambda: self.remote("worker", "systemctl", "--user", "show", "deploy-backup.service",
            "--property=ActiveState", "--value").stdout.strip() in ("inactive", "failed"), 30)
        return entries

    def pull_rows(self, entry, label):
        destination = self.operator + "/restore-" + label
        self.cli("backup-worker", "pull", "--archive", self.archive_path, "--backup", entry["backup_id"],
                 "--output", destination, "worker")
        return self.restored_rows(destination)

    def restored_rows(self, destination, *, role="worker"):
        result = self.remote(role, "python3", "-c", r"""
import hashlib,json,sqlite3,sys
from pathlib import Path
p=Path(sys.argv[1]); db=p/'database.db'; receipt=json.loads((p/'receipt.json').read_text())
assert hashlib.sha256(db.read_bytes()).hexdigest()==receipt['header']['sha256']
c=sqlite3.connect('file:'+str(db)+'?mode=ro',uri=True)
assert c.execute('pragma integrity_check').fetchone()==('ok',)
print(json.dumps([dict(id=i,title=t,done=bool(d)) for i,t,d in c.execute('select id,title,done from todos order by id')]))
""", destination)
        return json.loads(result.stdout)

    def source_ssh(self, source, command=None, *, key=None, operation="capabilities", known=None, role="worker"):
        # Frame the real restricted protocol inside the disposable worker. Never
        # copy or print the private key into operator logs.
        script = r"""
import json,struct,subprocess,sys
s=json.loads(sys.argv[1]); payload=json.dumps({'protocol':1,'operation':sys.argv[4]}).encode()
a=['ssh','-F','/dev/null','-T','-o','BatchMode=yes','-o','IdentitiesOnly=yes','-o','IdentityAgent=none',
'-o','StrictHostKeyChecking=yes','-o','GlobalKnownHostsFile=/dev/null','-o','ConnectTimeout=3',
'-o','UserKnownHostsFile='+json.dumps(sys.argv[5]),'-i',sys.argv[2],'-p',str(s['port']),s['user']+'@'+s['host']]
if sys.argv[3]: a.append(sys.argv[3])
r=subprocess.run(a,input=struct.pack('>I',len(payload))+payload,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=10)
if r.returncode==0:
 assert len(r.stdout)>=4
 n=struct.unpack('>I',r.stdout[:4])[0]; assert len(r.stdout)==n+4
 print(r.stdout[4:].decode())
else: print(r.stderr.decode())
sys.exit(r.returncode)
"""
        return self.remote(role, "python3", "-c", script, json.dumps(source), key or source["key_file"],
                           command or "", operation, known or source["known_hosts"], check=False)

    def enrollment_and_activation(self):
        before = self.runtime()
        for kind in ("backup-worker", "monitor-worker", "notification-worker"):
            self.cli(kind, "apply", "worker")
        after = self.runtime()
        for key in ("worker_id", "archive_id", "config_hash", "sources"):
            assert before[key] == after[key], key
        self.reject("backup-worker", "apply", "--recover", "--fenced", "worker", contains="setup coordinator rejected")
        assert self.runtime() == before, "takeover flags replaced an existing installation"
        assert self.pull_rows(self.baseline, "baseline") == self.baseline_rows
        self.reject("backup-worker", "activate", "worker", contains="qualification")
        active = self.remote("worker", "systemctl", "--user", "is-active", "deploy-backup.timer", check=False)
        assert active.returncode != 0 and active.stdout.strip() != "active", active.stdout
        source = before["sources"][0]
        good = self.source_ssh(source)
        assert good.returncode == 0 and json.loads(good.stdout)["protocol"] == 1, good.stdout
        for command in ("id", "cat /home/podman/operator/admin-key", "touch /home/podman/escaped-worker-key"):
            denied = self.source_ssh(source, command)
            assert denied.returncode != 0 and "does not accept commands" in denied.stdout, denied.stdout
        assert self.remote("app", "test", "!", "-e", "/home/podman/escaped-worker-key", check=False).returncode == 0
        denied = self.source_ssh(source, operation="read-file")
        assert denied.returncode != 0, denied.stdout
        empty = self.operator + "/untrusted-hosts"
        self.remote("worker", "touch", empty)
        denied = self.source_ssh(source, known=empty)
        assert denied.returncode != 0 and "Host key verification failed" in denied.stdout, denied.stdout
        assert self.source_ssh(source).returncode == 0
        self.record("idempotent apply preserves identities; unqualified scheduling and restricted-key escape are refused")

    def release_updates(self):
        project = self.operator + "/project"
        for version, unhealthy in (("v0.0.2", False), ("v0.0.3", True)):
            self.remote("worker", "python3", "-c", r"""
from pathlib import Path
import sys
p=Path(sys.argv[1])/'deploy.yaml'; s=p.read_text()
s='\n'.join(line for line in s.splitlines() if 'env_vars:' not in line)+'\n'
s=s.replace('      health_required:', '      env_vars: ["E2E_RELEASE='+sys.argv[2]+'"]\n      health_required:')
if sys.argv[3]=='True':
 s=s.replace('/healthz','/missing-health').replace('health_timeout: 30s','health_timeout: 2s\n      health_stable_for: 100ms\n      health_interval: 100ms\n      health_successes: 2')
p.write_text(s)
""", project, version, str(unhealthy))
            self.remote("worker", "git", "-C", project, "-c", "user.name=Deploy-E2E", "-c", "user.email=e2e@localhost",
                        "commit", "-am", version)
            self.remote("worker", "git", "-C", project, "tag", version)
            result = self.remote("worker", "bash", "-c", "cd " + shlex.quote(project) +
                " && ../deploy --servers ../server.yaml release " + version + " test", check=False, timeout=300)
            assert (result.returncode != 0) == unhealthy, result.stdout
            if unhealthy:
                assert "readiness deadline exceeded" in result.stdout.lower(), result.stdout
            self.poll(lambda: self.http("/healthz")["release"] == "v0.0.2", 30)
            assert self.http("/api/todos") == self.expected
            entry = self.capture()[0]
            assert self.pull_rows(entry, version) == self.expected
            if not unhealthy:
                self.upgrade_entry = entry
                assert entry["header"]["release_id"] != self.baseline["header"]["release_id"], entry
            else:
                assert entry["header"]["release_id"] == self.upgrade_entry["header"]["release_id"], entry
        self.record("release update and unhealthy rollback preserve application rows and backup release identity")

    def concurrent_sqlite(self):
        # The writer keeps its connection open and disables auto-checkpointing,
        # making committed WAL data mandatory. Every transaction inserts a pair.
        self.remote('app', 'rm', '-f', '--', '/home/podman/writer-progress', '/home/podman/writer-metrics')
        self.remote("app", "systemd-run", "--user", "--unit=e2e-writer", "--collect", "python3", "-c", r"""
import sqlite3,time,json,resource,os
from pathlib import Path
c=sqlite3.connect('/home/podman/apps/todo/data/todo.db',timeout=10)
c.execute('pragma wal_autocheckpoint=0')
started=time.monotonic(); latencies=[]; peak_wal=0
for n in range(3000):
 transaction_started=time.monotonic()
 with c:
  c.execute('insert into todos(title) values (?)',(f'pair:{n}:a',))
  c.execute('insert into todos(title) values (?)',(f'pair:{n}:b',))
 latencies.append(time.monotonic()-transaction_started)
 peak_wal=max(peak_wal,Path('/home/podman/apps/todo/data/todo.db-wal').stat().st_size)
 ordered=sorted(latencies); cpu=os.times()
 metrics=dict(transactions=n+1,elapsed_seconds=time.monotonic()-started,max_write_seconds=max(latencies),
  p95_write_seconds=ordered[int((len(ordered)-1)*.95)],cpu_seconds=cpu.user+cpu.system,
  peak_rss_bytes=resource.getrusage(resource.RUSAGE_SELF).ru_maxrss*1024,peak_wal_bytes=peak_wal)
 for name,body in [('writer-progress',str(n)),('writer-metrics',json.dumps(metrics))]:
  p=Path('/home/podman')/name; temporary=p.with_suffix('.tmp'); temporary.write_text(body); temporary.replace(p)
 time.sleep(.05)
""")
        try:
            self.poll(lambda: self.remote("app", "test", "-s", "/home/podman/writer-progress", check=False).returncode == 0, 20)
            before = int(self.remote("app", "cat", "/home/podman/writer-progress").stdout)
            assert int(self.remote("app", "stat", "-c", "%s", self.database_path + "-wal").stdout) > 32
            capture_started = time.monotonic()
            entry = self.capture()[0]
            capture_seconds = time.monotonic()-capture_started
            after = int(self.remote("app", "cat", "/home/podman/writer-progress").stdout)
            assert after > before, (before, after)
            metrics = json.loads(self.remote('app', 'cat', '/home/podman/writer-metrics').stdout)
            # Declared bounds for this reproducible small AMD64 workload; these
            # are not hardware-specific throughput or recovery objectives.
            assert metrics['max_write_seconds'] < 10 and metrics['p95_write_seconds'] < 1, metrics
            assert metrics['peak_rss_bytes'] < 128 << 20 and metrics['peak_wal_bytes'] < 64 << 20, metrics
            assert metrics['cpu_seconds'] < metrics['elapsed_seconds']+1 and capture_seconds < 60, metrics
            self.case('CAP-14', 'measured-concurrent-sqlite-workload', 'real transactional WAL writer remains within declared latency, CPU, RSS and WAL-growth budgets during capture; recorded values describe this bounded software fixture', profile='C', capture_seconds=round(capture_seconds,3), writer_metrics=metrics)
            rows = self.pull_rows(entry, "concurrent")
            pairs = Counter(row["title"].rsplit(":", 1)[0] for row in rows if row["title"].startswith("pair:"))
            assert pairs and all(count == 2 for count in pairs.values()), pairs
            assert all(row in rows for row in self.baseline_rows)
            assert self.http("/healthz")["status"] == "ok"
        finally:
            self.remote("app", "systemctl", "--user", "stop", "e2e-writer.service", check=False)
        self.expected = self.http("/api/todos")
        self.record("capture under concurrent SQLite WAL writes restores complete transactions without stopping the app")

    def capture_failures(self):
        before = {e["backup_id"] for e in self.archive()["entries"]}
        self.remote("app", "systemctl", "stop", "sshd", root=True)
        try:
            self.capture(failures=True, count=0)
        finally:
            self.remote("app", "systemctl", "start", "sshd", root=True)
        assert {e["backup_id"] for e in self.archive()["entries"]} == before
        assert self.pull_rows(self.baseline, "after-outage-"+self.root.name) == self.baseline_rows
        entry = self.capture()[0]
        assert self.pull_rows(entry, "after-reconnect-"+self.root.name) == self.expected
        self.record("unreachable source records a failed capture, preserves backups, and recovers on the next run")

        # Hold SQLite's writer transaction to make capture observably in flight;
        # terminate the actual worker container, then let the next run reconcile.
        self.remote('app', 'rm', '-f', '/home/podman/db-lock-ready')
        self.remote("app", "systemd-run", "--user", "--unit=e2e-db-lock", "--collect", "python3", "-c", r"""
import sqlite3,time,fcntl,hashlib
from pathlib import Path
# Hold the real deployment lock: the source must refuse to export while a
# deployment owns this scope. This keeps the worker in its bounded retry loop.
lock=open('/home/podman/.local/state/deploy/locks/'+hashlib.sha256(b'todo-e2e').hexdigest()+'.lock','rb')
fcntl.flock(lock,fcntl.LOCK_EX)
c=sqlite3.connect('/home/podman/apps/todo/data/todo.db'); c.execute('begin exclusive')
c.execute("insert into todos(title) values ('UNCOMMITTED-E2E')")
Path('/home/podman/db-lock-ready').touch(); time.sleep(90)
""")
        try:
            self.poll(lambda: self.remote("app", "test", "-e", "/home/podman/db-lock-ready", check=False).returncode == 0, 10)
            previous = self.backup_status()["run"]["id"]
            self.cli("backup-worker", "run", "worker")
            self.poll(lambda: self.backup_status()["run"]["id"] != previous, 30)
            # Killing a completed run is not evidence of interruption.
            run = self.backup_status()["run"]
            assert run["finished_at"].startswith("0001-"), run
            busy = self.data("backup-worker", "run", "worker")
            assert busy["state"] == "running_or_busy", busy
            assert self.backup_status()["run"]["id"] == run["id"], "overlapping run replaced the active capture"
            alias = self.operator+'/same-archive-mount'
            self.remote('worker', 'mkdir', '-p', alias)
            self.remote('worker', 'mount', '--bind', self.archive_path, alias, root=True)
            try:
                denied = self.reject('backup-worker', 'prune', '--archive', alias, '--apply', '--source', self.runtime()['sources'][0]['source_id'], '--instance', 'todo-e2e', 'worker')
                assert any(word in denied.stdout.lower() for word in ('lock', 'busy', 'temporarily unavailable')), denied.stdout
                active = self.backup_status()['run']
                assert active['id']==run['id'] and active['finished_at'].startswith('0001-'), active
                assert {entry['backup_id'] for entry in self.archive()['entries']} == {entry['backup_id'] for entry in json.loads(self.cli('backup-worker', 'list', '--archive', alias, '--json', 'worker').stdout)['entries']}
                self.case('ARC-12', 'capture-versus-prune-through-bind-alias', 'actual capture retains the physical archive writer lease; an independent public prune through a different bind-mount path is refused without replacing the active run or hiding historical snapshots', profile='C')
            finally:
                self.remote('worker', 'umount', alias, root=True)
            # Inspect the actual in-flight capture process, not just rendered
            # Quadlet text. This rootless image has only its declared mounts.
            self.remote("worker", "podman", "exec", "systemd-deploy-backup", "/bin/sh", "-ec", """
test "$(id -u)" = 1000
test ! -e /home/podman/operator/admin-key
test ! -e /home/podman/.ssh/authorized_keys
test ! -e /home/podman/.config/deploy/notification-worker/runtime.json
test ! -e /home/podman/apps/todo/data/todo.db
test -r /config/runtime.json
test -d /keys
if touch /etc/e2e-must-not-write 2>/dev/null; then exit 1; fi
if touch /keys/e2e-must-not-write 2>/dev/null; then exit 1; fi
""")
            proc = self.remote("worker", "podman", "exec", "systemd-deploy-backup", "cat", "/proc/1/status").stdout
            fields = dict(line.split(":", 1) for line in proc.splitlines() if ":" in line)
            assert fields["NoNewPrivs"].strip() == "1" and int(fields["CapEff"].strip(), 16) == 0
            self.case("CAP-16", "actual-capture-container", "running capture has non-root UID, no effective capabilities, read-only keys/root and no admin, provider or application filesystem access", profile="C")
            self.remote("worker", "podman", "kill", "--signal=KILL", "systemd-deploy-backup")
        finally:
            self.remote("app", "systemctl", "--user", "stop", "e2e-db-lock.service", check=False)
        self.poll(lambda: self.remote("worker", "systemctl", "--user", "show", "deploy-backup.service",
            "--property=ActiveState", "--value").stdout.strip() in ("inactive", "failed"), 30)
        entry = self.capture()[0]
        rows = self.pull_rows(entry, "after-kill-"+self.root.name)
        assert rows == self.expected and not any(r["title"] == "UNCOMMITTED-E2E" for r in rows)
        self.record("killed capture releases locks and the next run restores only committed data")

    def monitor_status(self):
        return self.data("monitor-worker", "status", "worker")["monitor"]["status"]

    def monitor_boundaries(self):
        # Stop automatic collection while retaining its activation authority, so
        # each sample has an exact, deterministic place in the debounce sequence.
        self.remote("worker", "systemctl", "--user", "stop", "deploy-monitor-worker.service")
        def sample():
            time.sleep(5)
            self.cli("monitor-worker", "run", "worker")
            return self.monitor_status()["subjects"]
        try:
            sample(); sample()
            self.remote("app", "systemctl", "--user", "stop", "todo-e2e.service")
            first = sample()
            assert all(first[k]["condition"] != "critical" for k in ("probe/todo-http", "probe/todo-service")), first
            second = sample()
            assert all(second[k]["condition"] == "critical" for k in ("probe/todo-http", "probe/todo-service")), second
            self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
            self.poll(lambda: self.http("/healthz")["status"] == "ok", 20)
            first = sample()
            assert all(first[k]["condition"] != "ok" for k in ("probe/todo-http", "probe/todo-service")), first
            second = sample()
            assert all(second[k]["condition"] == "ok" for k in ("probe/todo-http", "probe/todo-service")), second
            # Losing remote SSH must not make a reachable HTTP endpoint unhealthy.
            self.remote("app", "systemctl", "stop", "sshd", root=True)
            try:
                sample(); remote_lost = sample()
                assert remote_lost["probe/todo-http"]["condition"] == "ok", remote_lost
                assert remote_lost["probe/todo-service"]["condition"] != "ok", remote_lost
            finally:
                self.remote("app", "systemctl", "start", "sshd", root=True)
            sample(); sample()
            self.poll(lambda: self.monitor_status()["stale"], 45)
        finally:
            self.remote("app", "systemctl", "--user", "start", "todo-e2e.service")
            self.remote("worker", "systemctl", "--user", "start", "deploy-monitor-worker.service")
        self.poll(lambda: not self.monitor_status()["stale"], 30)
        self.record("monitor enforces failure/recovery debounce, independent probes, stale evidence and resumed collection")

    def archive_boundaries(self):
        # Pull may never overwrite a caller's directory, even with a valid ID.
        destination = self.operator + "/restore-baseline"
        self.reject("backup-worker", "pull", "--archive", self.archive_path, "--backup", self.baseline["backup_id"],
                    "--output", destination, "worker")
        self.remote("worker", "python3", "-c", r"""
from pathlib import Path
import sys
p=Path(sys.argv[1]); matches=list(p.glob('sources/**/'+sys.argv[2]+'/database.db'))
assert len(matches)==1,matches
print(matches[0])
""", self.archive_path, self.baseline["backup_id"])
        # Damage a disposable copy: the retained demo and primary archive keep
        # their original bytes and verification history.
        detached = self.operator + "/damaged-archive"
        self.remote("worker", "cp", "-a", self.archive_path, detached)
        self.remote("worker", "python3", "-c", r"""
from pathlib import Path
import sys
matches=list(Path(sys.argv[1]).glob('sources/**/'+sys.argv[2]+'/database.db')); assert len(matches)==1
p=matches[0]; p.chmod(0o600)
with p.open('r+b') as f: f.seek(100); b=f.read(1); f.seek(100); f.write(bytes([b[0]^255])); f.flush()
""", detached, self.baseline["backup_id"])
        failed_dest = self.operator + "/must-not-publish"
        self.reject("backup-worker", "pull", "--archive", detached, "--backup", self.baseline["backup_id"],
                    "--output", failed_dest, "worker")
        assert self.remote("worker", "test", "!", "-e", failed_dest, check=False).returncode == 0
        self.cli("backup-worker", "pull", "--archive", detached, "--backup", self.upgrade_entry["backup_id"],
                 "--output", self.operator + "/healthy-from-damaged-archive", "worker")
        self.record("corrupt bundle refuses publication; unrelated exact snapshot remains readable; pull cannot overwrite a destination")

        # A lost newest bundle must not silently turn --latest into an older
        # restore. Preserve exact-ID access for deliberate disaster recovery.
        latest = max(self.archive()["entries"], key=lambda e: e["publication_sequence"])
        missing = self.operator + "/missing-newest-archive"
        self.remote("worker", "cp", "-a", self.archive_path, missing)
        self.cli("backup-worker", "pull", "--archive", missing, "--latest", "--source", "app",
                 "--instance", "todo-e2e", "--output", self.operator + "/latest-before-loss", "worker")
        self.remote("worker", "python3", "-c", r"""
from pathlib import Path
import sys
p=Path(sys.argv[1]); matches=list(p.glob('sources/**/'+sys.argv[2])); assert len(matches)==1
matches[0].rename(p/'removed-newest')
""", missing, latest["backup_id"])
        self.reject("backup-worker", "pull", "--archive", missing, "--latest", "--source", "app",
                    "--instance", "todo-e2e", "--output", self.operator + "/must-not-fallback", "worker")
        assert self.remote("worker", "test", "!", "-e", self.operator + "/must-not-fallback", check=False).returncode == 0
        self.cli("backup-worker", "pull", "--archive", missing, "--backup", self.upgrade_entry["backup_id"],
                 "--output", self.operator + "/explicit-older-after-loss", "worker")
        # Reconstruct historical state from a clean detached archive without
        # granting it writer authority or relying on the source server.
        recovered = self.operator + "/recovered-archive"
        self.remote("worker", "cp", "-a", self.archive_path, recovered)
        self.cli("backup-worker", "recover", "--archive", recovered, "--apply",
                 "--state-dir", self.operator + "/recovered-state", "worker")
        self.cli("backup-worker", "pull", "--archive", recovered, "--backup", self.baseline["backup_id"],
                 "--output", self.operator + "/reconstructed-restore", "worker")
        self.record("missing newest snapshot cannot fall back silently; detached archive reconstructs historical state")

    def multiple_sources(self):
        project = self.operator + "/project-second"
        self.remote("worker", "cp", "-a", self.operator + "/project", project)
        self.remote("worker", "git", "-C", project, "checkout", "v0.0.1")
        self.remote("worker", "python3", "-c", "from pathlib import Path; import sys; p=Path(sys.argv[1])/'deploy.yaml'; p.write_text(p.read_text().replace('server: app','server: app2'))", project)
        self.remote("worker", "git", "-C", project, "-c", "user.name=Deploy-E2E", "-c", "user.email=e2e@localhost", "commit", "-am", "second source")
        self.remote("worker", "git", "-C", project, "tag", "v0.1.0")
        self.remote("worker", "bash", "-c", "cd " + shlex.quote(project) + " && ../deploy --servers ../server.yaml release v0.1.0 test", timeout=300)
        original_url = self.url
        try:
            self.url = f"http://127.0.0.1:{self.ports['app2']['http']}"
            self.http("/api/todos", {"title": "ONLY on the second application server"})
            second_rows = self.http("/api/todos")
            self.second_rows = second_rows
        finally:
            self.url = original_url
        before = self.runtime()
        self.inventory["servers"]["worker"]["backup_worker"]["sources"] = ["app", "app2"]
        self.save_inventory()
        self.enroll_second_source_lost_ack()
        after = self.runtime()
        assert (before["worker_id"], before["archive_id"]) == (after["worker_id"], after["archive_id"])
        entries = self.capture(count=2)
        by_source = {e["source_alias"]: e for e in entries}
        assert set(by_source) == {"app", "app2"}, entries
        assert by_source["app"]["header"]["attempt"]["source_id"] != by_source["app2"]["header"]["attempt"]["source_id"]
        assert self.pull_rows(by_source["app"], "multi-first") == self.expected
        assert self.pull_rows(by_source["app2"], "multi-second") == second_rows
        self.remote("app", "systemctl", "stop", "sshd", root=True)
        try:
            entries = self.capture(failures=True, count=1)
            assert entries[0]["source_alias"] == "app2", entries
        finally:
            self.remote("app", "systemctl", "start", "sshd", root=True)
        self.capture(count=2)
        self.record("source expansion preserves identities; same-named apps stay isolated and one failed source does not block the other")

    def capacity_and_retention(self):
        policy = self.inventory["servers"]["worker"]["backup_worker"]
        self.cli("backup-worker", "apply", "worker", timeout=300)
        before = self.runtime()
        old_storage = policy.get("storage")
        policy["storage"] = {"min_free_bytes": 1 << 60}
        self.save_inventory()
        try:
            # The coordinator intentionally redacts remote error details. The
            # same declaration must apply before and after changing only space.
            self.reject("backup-worker", "apply", "worker", contains="setup coordinator rejected")
            assert self.runtime() == before, "failed capacity preflight changed installed policy"
        finally:
            if old_storage is None:
                del policy["storage"]
            else:
                policy["storage"] = old_storage
            self.save_inventory()
        self.cli("backup-worker", "apply", "worker", timeout=300)
        self.capture(count=2)
        self.record("insufficient-capacity update preserves the prior installation and subsequent capture")

        policy["retention"] = {"keep_last": 2}
        self.save_inventory()
        self.cli("backup-worker", "apply", "worker", timeout=300)
        self.remote("worker", "systemctl", "--user", "stop", "deploy-backup-maintenance.timer", "deploy-backup-maintenance.service")
        try:
            pinned = next(e for e in self.capture(count=2) if e["source_alias"] == "app2")
            self.cli("backup-worker", "pin", "--backup", pinned["backup_id"], "--pin-label", "manual/e2e",
                     "--reason", "E2E retention hold", "worker")
            captures = []
            for _ in range(3):
                captures.append(next(e for e in self.capture(count=2) if e["source_alias"] == "app2"))
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-health.service")
            until = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + 3600))
            self.cli("backup-worker", "pause", "--until", until, "worker")
            try:
                before_prune = self.archive()['entries']
                before_ids = {e['backup_id'] for e in before_prune}
                other_ids = {e['backup_id'] for e in before_prune if e['source_alias'] == 'app'}
                control = self.backup_status()['control']
                args = ('backup-worker', 'prune', '--source', pinned['header']['attempt']['source_id'], '--instance', 'todo-e2e')
                preview = json.loads(self.cli(*args, '--list', 'worker').stdout)
                eligible = {row['receipt']['backup_id'] for row in preview['candidates'] if row['eligible']}
                assert captures[0]['backup_id'] in eligible and pinned['backup_id'] not in eligible
                assert {e['backup_id'] for e in self.archive()['entries']} == before_ids
                assert self.backup_status()['control'] == control
                self.cli(*args, '--apply', 'worker')
                after_prune = {e['backup_id'] for e in self.archive()['entries']}
                assert before_ids - after_prune == eligible
                assert other_ids <= after_prune
                self.case('RET-10', 'nonmutating-scoped-preview', 'public retention preview preserves archive and control records; explicit pruning deletes exactly its eligible set and preserves every other source snapshot', profile='C')
            finally:
                self.resume_maintenance()
            remaining = {e["backup_id"] for e in self.archive()["entries"]}
            assert pinned["backup_id"] in remaining and self.baseline["backup_id"] in remaining
            assert all(e["backup_id"] in remaining for e in captures[-2:])
            assert captures[0]["backup_id"] not in remaining, "retention did not remove the unprotected older snapshot"
            self.record("retention removes older unprotected snapshots while preserving newest captures and recovery/manual pins")
            assert self.pull_rows(pinned, 'retained-manual-pin') == self.second_rows
            assert self.pull_rows(self.baseline, 'retained-recovery-pin') == self.baseline_rows
            self.retention_pinned = pinned
        finally:
            self.remote("worker", "systemctl", "--user", "start", "deploy-backup-maintenance.timer")

    def worker_restart(self):
        before = self.runtime()
        snapshots = {e["backup_id"] for e in self.archive()["entries"]}
        # Restart the real user manager, which owns all worker services. Outer
        # container recreation/power-loss is exercised by the separate VM gate.
        self.remote("worker", "systemctl", "restart", "user@1000.service", root=True)
        self.poll(lambda: self.remote("worker", "systemctl", "--user", "is-active", "deploy-monitor-worker.service", check=False).returncode == 0, 45)
        after = self.runtime()
        assert before == after
        assert {e["backup_id"] for e in self.archive()["entries"]} == snapshots
        assert self.remote("worker", "systemctl", "--user", "is-active", "deploy-backup.timer", check=False).returncode != 0
        self.capture(count=2)
        assert self.pull_rows(self.baseline, "after-restart") == self.baseline_rows
        if hasattr(self, 'retention_pinned'):
            assert self.pull_rows(self.retention_pinned, 'manual-pin-after-restart') == self.second_rows
            self.case('RET-02', 'manual-pin-after-capture-and-manager-restart', 'pinned exact bytes survive scoped pruning, subsequent captures and a real user-manager restart', profile='C')
        self.record("user-manager restart restores monitoring, preserves archive/identity and keeps unqualified schedules disabled")

    def dashboard_boundaries(self, url):
        self.remote("worker", "python3", "-c", r"""
import json,urllib.request,urllib.error,sys
base=sys.argv[1]
cases=[('/', 'GET', {},200),('/app.js','GET',{},200),('/app.css','GET',{},200),
('/api/overview','HEAD',{},200),('/api/overview','DELETE',{},405),
('/api/overview','GET',{'Origin':'https://attacker.invalid'},403),
('/api/overview','GET',{'Host':'attacker.invalid'},403),('/api/overview?path=/private','GET',{},404)]
for path,method,headers,wanted in cases:
 req=urllib.request.Request(base+path,method=method,headers=headers)
 try: response=urllib.request.urlopen(req,timeout=5)
 except urllib.error.HTTPError as e: response=e
 with response:
  assert response.status==wanted,(path,response.status)
  assert response.headers['Cache-Control']=='no-store'
  assert "frame-ancestors 'none'" in response.headers['Content-Security-Policy']
  if method=='HEAD': assert response.read()==b''
""", url)
        self.record("dashboard serves assets and enforces read-only methods, exact Host/Origin and privacy headers")

    def lifecycle(self):
        before = self.runtime()
        self.retired_runtime = before
        self.retired_control = self.backup_status()["control"]
        source = next(s for s in before["sources"] if s["alias"] == "app")
        old_key = self.operator + "/retired-source-key"
        self.remote("worker", "cp", source["key_file"], old_key)
        self.cli("backup-worker", "rotate-key", "--source", "app", "worker", timeout=300)
        source = next(s for s in self.runtime()["sources"] if s["alias"] == "app")
        assert self.source_ssh(source).returncode == 0
        denied = self.source_ssh(source, key=old_key)
        assert denied.returncode != 0 and "Permission denied" in denied.stdout, denied.stdout
        self.capture(count=2)
        self.record("source-key rotation admits the replacement, rejects the retired key and preserves capture")
        # Destructive lifecycle tests run last. --keep leaves a working demo;
        # removal has its own explicit skip in evidence rather than a false PASS.
        if self.args.keep:
            self.results.append({"name": "uninstall revokes source access and preserves archive", "status": "skipped", "reason": "--keep retains the working demo; mandatory in the release gate"})
            return
        sources = self.runtime()["sources"]
        for source in sources:
            self.remote("worker", "cp", source["key_file"], self.operator + "/removed-key-" + source["alias"])
            self.remote("worker", "cp", source["known_hosts"], self.operator + "/removed-trust-" + source["alias"])
        monitor_keys = self.data("monitor-worker", "status", "worker")["monitor"]["public_keys"]
        def refuse_changed_unit(kind, path):
            original = self.remote("worker", "cat", path).stdout
            foreign = original + "\n# E2E third-party modification: preserve during removal\n"
            def write(body):
                self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", path, body)
            write(foreign)
            try:
                self.reject(kind, "uninstall", "worker")
                assert self.remote("worker", "cat", path).stdout == foreign
                self.case("SEC-12", kind + "-uninstall-foreign-unit", "uninstall reports incomplete removal and preserves third-party " + kind + " unit bytes", profile="C")
            finally:
                # Explicitly restore the owned bytes before retrying this
                # disposable removal; production never adopts the edit.
                write(original)
                self.remote("worker", "systemctl", "--user", "daemon-reload")
        refuse_changed_unit("monitor-worker", "/home/podman/.config/systemd/user/deploy-monitor-worker.service")
        self.cli("monitor-worker", "uninstall", "worker", timeout=300)
        for alias, public in monitor_keys.items():
            keys = self.remote(alias, "cat", "/home/podman/.ssh/authorized_keys").stdout
            assert public.split()[1] not in keys, "monitor key remains authorized"
        refuse_changed_unit("backup-worker", "/home/podman/.config/containers/systemd/deploy-backup.container")
        self.cli("backup-worker", "uninstall", "worker", timeout=300)
        for source in sources:
            denied = self.source_ssh(source, key=self.operator + "/removed-key-" + source["alias"],
                                     known=self.operator + "/removed-trust-" + source["alias"])
            assert denied.returncode != 0 and "Permission denied" in denied.stdout, denied.stdout
        self.cli("backup-worker", "uninstall", "worker", timeout=300)
        assert self.pull_rows(self.baseline, "after-uninstall") == self.baseline_rows
        assert self.remote("worker", "systemctl", "--user", "is-active", "deploy-backup.timer", check=False).returncode != 0
        self.record("uninstall revokes real source access, is retryable, stops scheduling and preserves readable backups")

    def replacement_worker(self):
        if self.args.keep:
            self.results.append({"name": "replacement worker takeover", "status": "skipped", "reason": "--keep retains the original worker; mandatory in the release gate"})
            return
        # Save the archive and move the disposable operator to a source host.
        # Stop the retired worker before starting its replacement, keeping only
        # three systemd hosts alive and making fencing observable.
        self.remote("worker", "tar", "-C", "/home/podman/.local/share/deploy/backup-worker",
                    "-cf", "/tmp/takeover.tar", "archive")
        self.podman("cp", self.name + "-worker:/tmp/takeover.tar", self.root / "takeover.tar")
        self.remote("worker", "tar", "-C", "/home/podman", "-cf", "/tmp/operator.tar", "operator")
        self.podman("cp", self.name + "-worker:/tmp/operator.tar", self.root / "operator.tar")
        self.copy(self.root / "operator.tar", "app", "/tmp/operator.tar")
        self.remote("app", "tar", "--no-same-owner", "-C", "/home/podman", "-xf", "/tmp/operator.tar")
        self.podman("stop", self.name + "-worker", timeout=90)
        assert self.podman("inspect", "--format", "{{.State.Running}}", self.name + "-worker").stdout.strip() == "false"
        trust = self.start_server("replacement")
        self.remote("app", "python3", "-c",
                    "from pathlib import Path; import sys; p=Path(sys.argv[1]); p.write_text(p.read_text()+sys.argv[2])",
                    self.operator + "/known_hosts", "\n".join(trust) + "\n")
        self.copy(self.root / "takeover.tar", "replacement", "/tmp/takeover.tar")
        self.remote("replacement", "mkdir", "-p", "/home/podman/.local/share/deploy/backup-worker")
        self.remote("replacement", "tar", "--no-same-owner", "-C", "/home/podman/.local/share/deploy/backup-worker",
                    "-xf", "/tmp/takeover.tar")
        for name in ("backup.oci.tar", "todo.oci.tar"):
            self.copy(self.root / name, "replacement", "/tmp/" + name)
            self.remote("replacement", "podman", "load", "--input", "/tmp/" + name, timeout=300)
        self.copy(self.root / "deploy", "replacement", "/tmp/recovery-deploy")
        self.remote("replacement", "mkdir", "-p", self.state_path.rsplit("/", 1)[0])
        self.remote("replacement", "/tmp/recovery-deploy", "backup-worker", "recover", "--local",
                    "--archive", self.archive_path, "--apply", "--state-dir", self.state_path)
        policy = self.inventory["servers"]["worker"]["backup_worker"]
        inventory = {"version": 3, "servers": {alias: dict(self.inventory["servers"][alias]) for alias in ("app", "app2")}}
        inventory["servers"]["replacement"] = dict(inventory["servers"]["app2"], host="replacement", backup_worker=policy)
        path = self.root / "replacement-inventory.json"
        path.write_text(json.dumps(inventory))
        self.copy(path, "app", self.operator + "/replacement-inventory.json")
        def command(*args, **kwargs):
            return self.remote("app", self.operator + "/deploy", "--servers", self.operator + "/replacement-inventory.json", *args, **kwargs)
        setup = ["backup-worker", "apply", "--recover"]
        denied = command(*setup, "replacement", check=False, timeout=300)
        assert denied.returncode != 0 and "--fenced" in denied.stdout, denied.stdout
        command(*setup, "--fenced", "replacement", timeout=300)
        after = json.loads(self.remote("replacement", "cat", self.runtime_path).stdout)
        assert after["archive_id"] == self.retired_runtime["archive_id"]
        assert after["worker_id"] != self.retired_runtime["worker_id"]
        def status():
            return json.loads(self.remote("replacement", "/tmp/recovery-deploy", "backup-worker", "status", "--local", "--json").stdout)
        control = status()["control"]
        assert control["epoch"] > self.retired_control["epoch"], control
        assert control["writer_id"] == after["worker_id"], control
        assert self.remote("replacement", "systemctl", "--user", "is-active", "deploy-backup.timer", check=False).returncode != 0
        self.remote("replacement", "/tmp/recovery-deploy", "backup-worker", "run", "--local")
        self.poll(lambda: status()["run"]["complete"] and status()["run"]["captured"] == 2, 150)
        command("backup-worker", "pull", "--archive", self.archive_path, "--backup", self.baseline["backup_id"],
                "--output", self.operator + "/restored-after-takeover", "replacement")
        assert self.restored_rows(self.operator + "/restored-after-takeover", role="app") == self.baseline_rows
        # An exact completed retry must not create a third writer or epoch.
        command(*setup, "--fenced", "replacement", timeout=300)
        unchanged = json.loads(command("--json", "backup-worker", "apply", "replacement", timeout=300).stdout)
        assert unchanged["state"] == "unchanged", unchanged
        assert status()["control"]["epoch"] == control["epoch"]
        self.record("fenced replacement reconstructs the archive, advances writer epoch, captures both sources and preserves old restores")
        self.retire_replacement_source(command, inventory)
