"""Registry-image deployment cases over actual CLI, SSH, Podman and systemd."""
import json
from pathlib import Path
import shlex


class DeploymentScenarios:
    def parallel_instances(self):
        import time
        # Admit retention before the new instance exists, then keep scheduled
        # maintenance stopped until its first explicit automatic pass. Its
        # capture token therefore cannot be consumed by a calendar race.
        policy = self.inventory['servers']['worker']['backup_worker']
        policy['retention'] = {'keep_last':1}
        self.save_inventory()
        self.cli('backup-worker', 'apply', 'worker', timeout=300)
        self.remote('worker', 'systemctl', '--user', 'stop', 'deploy-backup-maintenance.timer', 'deploy-backup-maintenance.service')
        project = self.operator+'/project-prod'
        self.remote('worker','mkdir','-p',project+'/.fixture')
        self.remote('worker','cp',self.operator+'/project/.fixture/todo',project+'/.fixture/todo')
        self.remote('worker','cp',self.operator+'/project/Dockerfile.vps',project+'/Dockerfile.vps')
        config = {'app_name':'todo-e2e','binary_name':'todo','build':{'arch':'amd64','cmd':'cp .fixture/todo build/todo'},
                  'artifacts':{'include':['Dockerfile.vps']},'environments':{'prod':{
                    'server':'app','target_dir':'/home/podman/apps/todo-prod',
                    'database':{'driver':'sqlite','source':'data/todo.db','backup':{'enabled':True}},
                    'quadlet':{'service_name':'todo-e2e-prod','image':'localhost/todo-e2e-prod:latest','dockerfile':'Dockerfile.vps',
                        'router':{'enabled':False},'env_file':'','network':'bridge','volumes':['./data:/data'],
                        'ports':['18083:8080'],'auto_restart':True,'health_url':'http://127.0.0.1:18083/healthz',
                        'health_required':True,'health_timeout':'30s'}}}}
        self.remote('worker','python3','-c',"from pathlib import Path\nimport sys\np=Path(sys.argv[1]); (p/'deploy.yaml').write_text(sys.argv[2]); (p/'.gitignore').write_text('.fixture/\\nbuild/\\n.deploy/\\n')",project,json.dumps(config))
        self.remote('worker','bash','-c','cd '+shlex.quote(project)+' && git init -q && git add . && git -c user.name=Deploy-E2E -c user.email=e2e@localhost commit -qm fixture && git tag v0.0.1 && ../deploy --servers ../server.yaml release v0.0.1 prod',timeout=300)
        def prod_rows(create=False):
            body = "import json,urllib.request\nu='http://app:18083/api/todos'\n"
            if create:
                body += "r=urllib.request.Request(u,data=json.dumps({'title':'Independent production instance: '+"+repr(self.name)+"}).encode(),headers={'Content-Type':'application/json'}); urllib.request.urlopen(r,timeout=3).read()\n"
            body += "print(urllib.request.urlopen(u,timeout=3).read().decode())"
            return json.loads(self.remote('worker','python3','-c',body).stdout)
        production = prod_rows(True)
        assert production and production!=self.expected and self.http('/api/todos')==self.expected
        inventory = json.loads(self.cli('ls','--json','app').stdout)
        entries = {row['service']:row for row in inventory['entries'] if row.get('service')}
        for service,environment in (('todo-e2e','test'),('todo-e2e-prod','prod')):
            row = entries[service]
            assert row['ownership']=='confirmed' and row['state']=='running'
            assert row['metadata']['app']=='todo-e2e' and row['metadata']['environment']==environment
        captures = self.capture(count=2)
        by_service = {row['header']['attempt']['service']:row for row in captures}
        assert set(by_service)=={'todo-e2e','todo-e2e-prod'}
        assert len({row['header']['attempt']['source_id'] for row in captures})==1
        assert len({row['header']['attempt']['binding_hash'] for row in captures})==2
        assert self.pull_rows(by_service['todo-e2e'],'instance-test')==self.expected
        assert self.pull_rows(by_service['todo-e2e-prod'],'instance-prod')==production
        for row in by_service.values():
            self.cli('backup-worker', 'pin', '--backup', row['backup_id'], '--pin-label', 'manual/equivalence', '--reason', 'E2E automatic/manual retention comparison', 'worker')
        self.case('INV-03','same-host-prod-test-capture-restore','public deployment creates two instances of the same app on one source; inventory, binding identities and exact SQLite restores remain distinct',profile='C')
        main_pid = self.remote('app','systemctl','--user','show','todo-e2e.service','--property=MainPID','--value').stdout.strip()
        for action in ('stop','start','restart'):
            self.remote('worker','bash','-c','cd '+shlex.quote(project)+' && ../deploy --servers ../server.yaml '+action+' prod')
            assert self.remote('app','systemctl','--user','show','todo-e2e.service','--property=MainPID','--value').stdout.strip()==main_pid
            assert self.http('/api/todos')==self.expected
            if action!='stop':
                self.poll(lambda: prod_rows()==production,30)
        self.case('INV-06','two-owned-instances-service-scoping','stop/start/restart of prod retains the independently running test process and both databases',profile='C')
        try:
            for _ in range(3):
                self.capture(count=2)
            self.remote('worker','systemctl','--user','start','deploy-backup-health.service')
            until = time.strftime('%Y-%m-%dT%H:%M:%SZ',time.gmtime(time.time()+3600))
            self.cli('backup-worker','pause','--until',until,'worker')
            try:
                automatic_before = self.archive()['entries']
                args = ('backup-worker','prune','--source',captures[0]['header']['attempt']['source_id'],'--instance','todo-e2e-prod')
                preview = json.loads(self.cli(*args,'--list','worker').stdout)
                automatic_eligible = {row['receipt']['backup_id'] for row in preview['candidates'] if row['eligible']}
                assert automatic_eligible and by_service['todo-e2e-prod']['backup_id'] not in automatic_eligible
                for _ in range(6):
                    # Each production maintenance invocation handles at most
                    # one pending verification before it can prune.
                    self.remote('worker','systemctl','--user','start','deploy-backup-maintenance.service',timeout=180)
                    automatic_remaining = {row['backup_id'] for row in self.archive()['entries']}
                    if not automatic_eligible.intersection(automatic_remaining):
                        break
                prod_before = {row['backup_id'] for row in automatic_before if row['header']['attempt']['service']=='todo-e2e-prod'}
                assert prod_before-automatic_remaining == automatic_eligible
                assert {row['backup_id'] for row in by_service.values()} <= automatic_remaining
                assert self.pull_rows(by_service['todo-e2e-prod'],'automatic-retention-pin') == production
                self.case('RET-12','actual-maintenance-matches-public-preview','real maintenance service deletes exactly the public manual preview for a fresh instance, preserves protection pins and newest data, and restores exact application rows',profile='C')
                # A second automatic invocation cannot consume the same capture
                # again. Explicit manual pruning remains independently usable.
                self.remote('worker','systemctl','--user','start','deploy-backup-maintenance.service',timeout=180)
                assert {row['backup_id'] for row in self.archive()['entries']} == automatic_remaining
                self.resume_maintenance()
                for _ in range(3):
                    self.capture(count=2)
                self.remote('worker','systemctl','--user','start','deploy-backup-health.service')
                self.cli('backup-worker','pause','--until',until,'worker')
                before = self.archive()['entries']
                test_ids = {row['backup_id'] for row in before if row['header']['attempt']['service']=='todo-e2e'}
                args = ('backup-worker','prune','--source',captures[0]['header']['attempt']['source_id'],'--instance','todo-e2e-prod')
                preview = json.loads(self.cli(*args,'--list','worker').stdout)
                eligible = {row['receipt']['backup_id'] for row in preview['candidates'] if row['eligible']}
                assert eligible and not eligible.intersection(test_ids)
                self.cli(*args,'--apply','worker')
                after = self.archive()['entries']
                remaining = {row['backup_id'] for row in after}
                assert {row['backup_id'] for row in before}-remaining==eligible and test_ids<=remaining
                latest = max((row for row in after if row['header']['attempt']['service']=='todo-e2e-prod'),key=lambda row:row['publication_sequence'])
                assert self.pull_rows(latest,'instance-prod-after-prune')==production
                assert self.pull_rows(by_service['todo-e2e'],'instance-test-after-prod-prune')==self.expected
                self.case('INV-03','same-host-instance-scoped-retention','explicit prod retention removes exactly its previewed eligible backups and preserves every test snapshot and both restore contents',profile='C')
            finally:
                self.resume_maintenance()
        finally:
            self.remote('worker','systemctl','--user','start','deploy-backup-maintenance.timer')

    def registry_deployments(self):
        registry = "/home/podman/e2e-registry"
        self.remote("app2", "mkdir", "-p", registry)
        self.copy(Path(__file__).with_name("registry.py"), "app2", registry + "/server.py")
        self.copy(self.root / "todo.oci.tar", "app2", registry + "/todo.oci.tar")
        self.remote("app2", "chown", "-R", "1000:1000", registry, root=True)
        self.remote("app2", "python3", "-c", "from pathlib import Path\np=Path('/home/podman/e2e-registry'); (p/'mode').write_text('ok'); (p/'selected').write_text('a')")
        self.remote("app2", "mkdir", "-p", "/home/podman/.config/containers/registries.conf.d")
        self.remote("app2", "python3", "-c", "from pathlib import Path\nPath('/home/podman/.config/containers/registries.conf.d/e2e.conf').write_text('[[registry]]\\nlocation=\"app2:5000\"\\ninsecure=true\\n')")
        self.remote("app2", "systemd-run", "--user", "--unit=e2e-registry", "--collect", "python3", registry + "/server.py", registry)
        self.poll(lambda: self.remote("app2", "test", "-s", registry + "/digests.json", check=False).returncode == 0, 20)
        project = self.operator + "/image-project"
        target = "/home/podman/apps/registry-e2e"
        self.remote("worker", "mkdir", "-p", project)
        self.remote("worker", "git", "-C", project, "init", "-q")
        self.remote("app2", "mkdir", "-p", target + "/data")
        config = {"app_name": "registry-e2e", "deployment": {"mode": "image"}, "environments": {"test": {
            "server": "app2", "target_dir": target,
            "quadlet": {"service_name": "registry-e2e", "image": "app2:5000/todo:candidate", "router": {"enabled": False},
                "env_file": "", "network": "bridge", "volumes": ["./data:/data"], "ports": ["18082:8080"], "auto_restart": True,
                "health_url": "http://127.0.0.1:18082/healthz", "health_required": True, "health_timeout": "10s", "health_stable_for": "100ms", "health_interval": "100ms", "health_successes": 2}}}}
        revision = 0
        def save():
            nonlocal revision
            revision += 1
            self.remote("worker", "python3", "-c", "from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])", project + "/deploy.yaml", json.dumps(config))
            self.remote("worker", "git", "-C", project, "add", "deploy.yaml")
            self.remote("worker", "git", "-C", project, "-c", "user.name=Deploy-E2E", "-c", "user.email=e2e@localhost", "commit", "-qm", "registry configuration")
            self.remote("worker", "git", "-C", project, "tag", "v0.0." + str(revision))
        def release(success=True, dry=False):
            result = self.remote("worker", "bash", "-c", "cd " + shlex.quote(project) + " && ../deploy --servers ../server.yaml " + ("--dry-run " if dry else "") + "release v0.0." + str(revision) + " test", check=False, timeout=180)
            assert (result.returncode == 0) == success, result.stdout
            return result
        def select(version, mode="ok"):
            self.remote("app2", "python3", "-c", "from pathlib import Path\nimport sys\np=Path('/home/podman/e2e-registry'); (p/'selected').write_text(sys.argv[1]); (p/'mode').write_text(sys.argv[2])", version, mode)
        def health():
            return json.loads(self.remote("worker", "python3", "-c", "import urllib.request\nprint(urllib.request.urlopen('http://app2:18082/healthz',timeout=3).read().decode())").stdout)
        def current():
            return self.remote("app2", "cat", target + "/.deploy/image/current.json").stdout
        def image():
            return self.remote("app2", "podman", "inspect", "--format", "{{.Image}}", "systemd-registry-e2e").stdout.strip()
        config["environments"]["test"]["quadlet"].update(health_url="http://127.0.0.1:18082/missing", health_timeout="2s")
        save()
        select("a", "500")
        release(dry=True)
        assert self.remote("app2", "test", "-e", target + "/.deploy/image/current.json", check=False).returncode != 0
        assert self.remote("app2", "test", "-e", "/home/podman/.config/containers/systemd/registry-e2e.container", check=False).returncode != 0
        assert self.remote("app2", "podman", "container", "exists", "systemd-registry-e2e", check=False).returncode != 0
        self.case("DEP-14", "image-absent-dry-run", "first-release dry run succeeds with the registry unavailable and publishes no release, unit or container")
        select("a")
        failed = release(False)
        assert "readiness deadline exceeded" in failed.stdout.lower(), failed.stdout
        assert self.remote("app2", "test", "-e", target + "/.deploy/image/current.json", check=False).returncode != 0
        assert self.remote("app2", "test", "-e", "/home/podman/.config/containers/systemd/registry-e2e.container", check=False).returncode != 0
        assert self.remote("app2", "systemctl", "--user", "is-active", "--quiet", "registry-e2e.service", check=False).returncode != 0
        self.case("DEP-05", "first-image-release-unhealthy", "failed first image activation leaves no committed release, owned unit or running failed service")
        config["environments"]["test"]["quadlet"].update(health_url="http://127.0.0.1:18082/healthz", health_timeout="10s")
        save()
        # Git versions the deployment configuration; the application is pulled
        # from the registry without a local application build.
        release()
        assert health()["release"] == "registry-a"
        image_a = image()
        self.remote("worker", "python3", "-c", "import urllib.request,json\nr=urllib.request.Request('http://app2:18082/api/todos',data=json.dumps({'title':'registry persistent row'}).encode(),headers={'Content-Type':'application/json'}); urllib.request.urlopen(r).read()")
        self.case("DEP-02", "private-registry-first-release", "image release pulls a real OCI image and serves the selected candidate")
        select("b")
        release()
        assert health()["release"] == "registry-b" and image() != image_a
        image_b, before = image(), current()
        # Keep a real candidate inside its readiness interval so two independent
        # operator processes contend on the actual remote service lock.
        import copy
        def concurrent_project(label, service, directory, port):
            destination = self.operator + '/' + label
            self.remote('worker', 'cp', '-a', project, destination)
            selected = copy.deepcopy(config)
            selected['app_name'] = service
            environment = selected['environments']['test']
            environment['target_dir'] = directory
            environment['quadlet'].update(service_name=service, ports=[str(port)+':8080'],
                health_url='http://127.0.0.1:'+str(port)+'/healthz', health_timeout='10s')
            self.remote('app2', 'mkdir', '-p', directory+'/data')
            self.remote('worker', 'python3', '-c', 'from pathlib import Path\nimport sys\nPath(sys.argv[1]).write_text(sys.argv[2])', destination+'/deploy.yaml', json.dumps(selected))
            self.remote('worker', 'git', '-C', destination, '-c', 'user.name=Deploy-E2E', '-c', 'user.email=e2e@localhost', 'commit', '-qam', 'concurrent target')
            self.remote('worker', 'git', '-C', destination, 'tag', 'v0.9.1')
            return destination
        other_target = '/home/podman/apps/registry-alternate'
        collision = concurrent_project('image-collision', 'registry-e2e', other_target, 18082)
        independent = concurrent_project('image-independent', 'registry-independent', '/home/podman/apps/registry-independent', 18084)
        config['environments']['test']['quadlet'].update(health_url='http://127.0.0.1:18082/missing', health_timeout='60s')
        save()
        select('a')
        transaction_unit = 'e2e-concurrent-deployment'
        try:
            self.remote('worker', 'systemd-run', '--user', '--unit='+transaction_unit, '--working-directory='+project,
                        self.operator+'/deploy', '--servers', self.operator+'/server.yaml', 'release', 'v0.0.'+str(revision), 'test')
            self.poll(lambda: self.remote('app2', 'test', '-f', target+'/.deploy/image/pending.json', check=False).returncode == 0 and image() == image_a, 30)
            busy = self.remote('worker', 'bash', '-c', 'cd '+shlex.quote(collision)+' && ../deploy --servers ../server.yaml release v0.9.1 test', check=False, timeout=90)
            assert busy.returncode != 0 and 'Deployment lock is busy for registry-e2e' in busy.stdout, busy.stdout
            assert self.remote('app2', 'test', '-e', other_target+'/.deploy/image/current.json', check=False).returncode != 0
            self.remote('worker', 'bash', '-c', 'cd '+shlex.quote(independent)+' && ../deploy --servers ../server.yaml release v0.9.1 test', timeout=90)
            assert self.remote('worker', 'systemctl', '--user', 'is-active', '--quiet', transaction_unit, check=False).returncode == 0, 'independent deployment did not finish while the first transaction held its lock'
            assert json.loads(self.remote('worker', 'curl', '-fsS', 'http://app2:18084/healthz').stdout)['release'] == 'registry-a'
            self.poll(lambda: self.remote('worker', 'systemctl', '--user', 'show', transaction_unit, '--property=ActiveState', '--value').stdout.strip() == 'failed', 100)
            assert current() == before and image() == image_b and health()['release'] == 'registry-b'
            self.case('DEP-13', 'same-service-different-path-and-independent-service', 'real concurrent release refuses the same service through another target path while an unrelated service deploys; failed candidate restores the exact predecessor')
        finally:
            self.remote('worker', 'systemctl', '--user', 'stop', transaction_unit, check=False)
            self.remote('worker', 'systemctl', '--user', 'reset-failed', transaction_unit, check=False)
            self.remote('app2', 'systemctl', '--user', 'stop', 'registry-independent.service', check=False)
            config['environments']['test']['quadlet'].update(health_url='http://127.0.0.1:18082/healthz', health_timeout='10s')
            save()
            select('b')
        self.remote("worker", "bash", "-c", "cd " + shlex.quote(project) + " && ../deploy --servers ../server.yaml prune test", timeout=180)
        for retained_image in (image_a, image_b):
            assert self.remote("app2", "podman", "image", "exists", retained_image, check=False).returncode == 0
        assert current() == before and image() == image_b and health()["release"] == "registry-b"
        self.case("DEP-19", "prune-current-and-predecessor-images", "public image pruning preserves actual current and predecessor images, committed release and serving activity")
        config["environments"]["test"]["sync_env_file"] = "missing-e2e.env"
        config["environments"]["test"]["quadlet"]["env_file"] = ".env"
        save()
        release(False)
        assert current() == before and image() == image_b and health()["release"] == "registry-b"
        self.case("DEP-12", "missing-synchronized-env-input", "missing local environment input is refused while the existing release remains active and unchanged")
        del config["environments"]["test"]["sync_env_file"]
        config["environments"]["test"]["quadlet"]["env_file"] = ""
        save()
        for mode in ("401", "500"):
            select("a", mode)
            release(False)
            assert current() == before and image() == image_b and health()["release"] == "registry-b"
            self.case("DEP-08", "registry-" + mode, "registry " + mode + " preserves the current image, activity and committed release")
        select("wrong-architecture")
        release(False)
        assert current() == before and image() == image_b
        self.case("DEP-08", "registry-wrong-architecture", "wrong architecture candidate is refused before stopping the predecessor")
        select("a")
        config["environments"]["test"]["quadlet"].update(health_url="http://127.0.0.1:18082/missing", health_timeout="2s")
        save()
        release(False)
        assert current() == before and image() == image_b and health()["release"] == "registry-b"
        self.case("DEP-09", "mutable-tag-rollback", "rollback uses the retained predecessor image after the registry tag points elsewhere")
        self.remote("app2", "systemctl", "--user", "stop", "registry-e2e.service")
        unit = "/home/podman/.config/containers/systemd/registry-e2e.container"
        original_unit = self.remote("app2", "cat", unit).stdout
        try:
            release(False)
            assert current() == before and self.remote("app2", "cat", unit).stdout == original_unit
            assert self.remote("app2", "systemctl", "--user", "is-active", "--quiet", "registry-e2e.service", check=False).returncode != 0
            self.case("DEP-06", "inactive-image-predecessor", "failed image deployment restores exact unit bytes and preserves inactive state")
        finally:
            self.remote("app2", "systemctl", "--user", "start", "registry-e2e.service")
        self.poll(lambda: health()["release"] == "registry-b", 20)
        # Change the actual running image while the candidate is inside its
        # stable-health interval. The replacement serves HTTP 200, but cannot
        # satisfy the transaction's independently pinned image identity.
        config['environments']['test']['quadlet'].update(health_url='http://127.0.0.1:18082/healthz',
            health_timeout='30s', health_stable_for='10s')
        save()
        select('a')
        transaction_unit = 'e2e-wrong-running-image'
        try:
            self.remote('worker','systemd-run','--user','--unit='+transaction_unit,'--working-directory='+project,
                        self.operator+'/deploy','--servers',self.operator+'/server.yaml','release','v0.0.'+str(revision),'test')
            self.poll(lambda: self.remote('app2','test','-f',target+'/.deploy/image/pending.json',check=False).returncode==0 and image()==image_a,30)
            self.remote('app2','python3','-c',"from pathlib import Path\nimport sys\np=Path(sys.argv[1]); s=p.read_text(); old='Image=sha256:'+sys.argv[2].removeprefix('sha256:'); assert s.count(old)==1; p.write_text(s.replace(old,'Image=sha256:'+sys.argv[3].removeprefix('sha256:')))",unit,image_a,image_b)
            self.remote('app2','systemctl','--user','daemon-reload')
            self.remote('app2','systemctl','--user','restart','registry-e2e.service')
            self.poll(lambda: health()['release']=='registry-b' and image()==image_b,20)
            assert current()==before and self.remote('app2','test','-f',target+'/.deploy/image/pending.json',check=False).returncode==0
            self.poll(lambda: self.remote('worker','systemctl','--user','show',transaction_unit,'--property=ActiveState','--value').stdout.strip()=='failed',60)
            # The CLI collects the remote transaction output before returning;
            # its journal contains the detailed readiness cause only at exit.
            assert 'Waiting for readiness: image identity' in self.remote('worker','journalctl','--user','-u',transaction_unit,'--no-pager').stdout
            assert current()==before and image()==image_b and health()['release']=='registry-b'
            assert self.remote('app2','cat',unit).stdout==original_unit
            assert self.remote('app2','test','-e',target+'/.deploy/image/pending.json',check=False).returncode!=0
            self.case('DEP-10','http-success-from-wrong-running-image','real replacement container serves HTTP success during candidate readiness; pinned image checks refuse commitment and restore the exact predecessor',profile='C')
        finally:
            self.remote('worker','systemctl','--user','stop',transaction_unit,check=False)
            self.remote('worker','systemctl','--user','reset-failed',transaction_unit,check=False)
        # Retain the live database directory intact while both new processes
        # see a deliberately invalid SQLite input. This exercises a genuine
        # activation failure followed by a genuine predecessor failure.
        config['environments']['test']['quadlet'].update(health_timeout='2s',health_stable_for='100ms')
        save()
        self.remote('app2','python3','-c',"from pathlib import Path\nimport sys\np=Path(sys.argv[1]); p.rename(p.with_name('data-e2e-saved')); p.mkdir(mode=0o700); (p/'todo.db').write_bytes(b'not a SQLite database')",target+'/data')
        try:
            failed = release(False)
            assert 'ROLLBACK FAILED' in failed.stdout and 'Image rollout failed' in failed.stdout, failed.stdout
            pending = json.loads(self.remote('app2','cat',target+'/.deploy/image/pending.json').stdout)
            recovery = target+'/.deploy/image/releases/'+pending['release_id']
            assert self.remote('app2','cat',recovery+'/before/active.container').stdout==original_unit
            assert self.remote('app2','cat',recovery+'/before/current.json').stdout==before
            assert current()==before
            for retained_image in (image_a,image_b):
                assert self.remote('app2','podman','image','exists',retained_image,check=False).returncode==0
            self.case('DEP-07','candidate-and-predecessor-process-fail','real invalid database prevents candidate and predecessor startup; CLI reports rollout and rollback failure, retains pending recovery, exact managed snapshot and both images',profile='C')
        finally:
            self.remote('app2','systemctl','--user','stop','registry-e2e.service',check=False)
            self.remote('app2','python3','-c',"from pathlib import Path\nimport shutil,sys\np=Path(sys.argv[1]); shutil.rmtree(p); p.with_name('data-e2e-saved').rename(p)",target+'/data')
        # Allow the real restart-rate limiter to expire before public recovery.
        import time
        time.sleep(61)
        recovered = self.remote('worker','bash','-c','cd '+shlex.quote(project)+' && ../deploy --servers ../server.yaml start test',timeout=180)
        assert 'Recovering interrupted release' in recovered.stdout
        assert current()==before and image()==image_b and health()['release']=='registry-b'
        assert self.remote('app2','test','-e',target+'/.deploy/image/pending.json',check=False).returncode!=0
        rows = self.remote("worker", "python3", "-c", "import urllib.request,json\nr=json.load(urllib.request.urlopen('http://app2:18082/api/todos')); assert len(r)==1 and r[0]['title']=='registry persistent row'")
        assert rows.returncode == 0
        self.case('DEP-07','repair-and-public-recovery','after repairing only the injected database fault, public start reconciles retained pending state to the exact predecessor and its original data',profile='C')
        # The real application drops its table during candidate startup. With
        # the default/manual contract, restoring executable/unit files cannot
        # safely restart the predecessor against that changed database.
        config['environments']['test']['database'] = {'driver':'sqlite', 'source':'data/todo.db'}
        config['environments']['test']['quadlet'].update(health_url='http://127.0.0.1:18082/healthz', health_timeout='10s')
        select('b')
        save()
        release()
        before = current()
        config['environments']['test']['quadlet'].update(env_vars=['E2E_MIGRATION=drop-todos'], health_timeout='2s')
        select('a')
        save()
        failed = release(False)
        assert 'Database changed during startup; service remains stopped' in failed.stdout, failed.stdout
        assert 'database.rollback: restore' in failed.stdout and 'ROLLBACK FAILED' in failed.stdout, failed.stdout
        assert current() == before
        assert self.remote('app2','systemctl','--user','is-active','--quiet','registry-e2e.service',check=False).returncode != 0
        pending = json.loads(self.remote('app2','cat',target+'/.deploy/image/pending.json').stdout)
        recovery = target+'/.deploy/image/releases/'+pending['release_id']
        self.remote('app2','python3','-c',"import sqlite3,sys\nfrom pathlib import Path\np=Path(sys.argv[1]); old=sqlite3.connect('file:'+str(p/'before/database.db')+'?mode=ro',uri=True); assert old.execute('SELECT title FROM todos').fetchall()==[('registry persistent row',)]; changed=sqlite3.connect('file:'+sys.argv[2]+'?mode=ro',uri=True); assert changed.execute(\"SELECT name FROM sqlite_master WHERE name='todos'\").fetchall()==[]", recovery, target+'/data/todo.db')
        self.case('DEP-17','irreversible-migration-manual-rewind-refusal','actual candidate drops the application table; default rollback refuses restart, retains pending recovery and exact pre-migration snapshot, and explicitly warns that file restoration did not restore data',profile='C')
        # Fulfil the documented manual recovery instruction using SQLite's
        # backup API, preserving the changed database as separate evidence.
        self.remote('app2','python3','-c',"import sqlite3,sys\nfrom pathlib import Path\np=Path(sys.argv[1]); p.rename(p.with_name('migration-evidence.db')); [p.with_name(p.name+s).unlink(missing_ok=True) for s in ('-wal','-shm')]; src=sqlite3.connect('file:'+sys.argv[2]+'?mode=ro',uri=True); dst=sqlite3.connect(p); src.backup(dst); dst.close(); src.close()", target+'/data/todo.db', recovery+'/before/database.db')
        time.sleep(61)
        self.remote('worker','bash','-c','cd '+shlex.quote(project)+' && ../deploy --servers ../server.yaml start test',timeout=180)
        assert current()==before and image()==image_b and health()['release']=='registry-b'
        self.remote('worker','python3','-c',"import json,urllib.request\nr=json.load(urllib.request.urlopen('http://app2:18082/api/todos')); assert len(r)==1 and r[0]['title']=='registry persistent row'")
        assert self.remote('app2','test','-e',target+'/.deploy/image/pending.json',check=False).returncode != 0
        self.case('DEP-17','explicit-manual-snapshot-recovery','following the documented manual snapshot restoration permits public recovery to restore the predecessor and its exact API rows while retaining migrated-data evidence',profile='C')
        # Dry run must not pull even when the registry deliberately refuses all
        # requests, and must not publish the currently unhealthy declaration.
        select("a", "500")
        release(dry=True)
        assert current() == before and image() == image_b
        self.case("DEP-14", "image-existing-dry-run", "image dry run preserves committed files and running container with registry offline")
        select("b")
        self.remote("app2", "systemctl", "--user", "stop", "registry-e2e.service", "e2e-registry.service")
