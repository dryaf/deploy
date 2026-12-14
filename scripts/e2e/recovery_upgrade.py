"""Fresh rootless setup, interrupted helper upgrade and mixed archive recovery."""
import copy
import hashlib
import json
from pathlib import Path
import shutil
import time


class RecoveryUpgradeScenarios:
    def fresh_rootless_prerequisites(self):
        keys = '/home/podman/.ssh/authorized_keys'
        grants = self.remote('app', 'cat', keys).stdout
        def system(*args):
            self.remote('worker', 'systemctl', *args, root=True)

        def write(path, content):
            self.remote('worker', 'python3', '-c',
                        'import pathlib,sys; p=pathlib.Path(sys.argv[1]); p.parent.mkdir(parents=True,exist_ok=True); p.write_text(sys.argv[2])',
                        path, content, root=True)

        def refused(variant, reason):
            self.reject('backup-worker', 'apply', 'worker', contains=reason)
            for path in ('.local/state/deploy/backup-worker/setup.json',
                         '.local/state/deploy/locks/backup-worker-setup.lock',
                         '.config/deploy/backup-worker/runtime.json',
                         '.local/lib/deploy/backup-worker/deploy'):
                self.remote('worker', 'test', '!', '-e', '/home/podman/'+path)
            assert self.remote('app', 'cat', keys).stdout == grants
            self.case('ENV-02', variant, 'fresh setup refuses '+variant+' before reservation or source enrollment', profile='C')

        try:
            self.remote('worker','loginctl','disable-linger','podman',root=True)
            refused('fresh-linger-disabled','lingering')
        finally:
            self.remote('worker','loginctl','enable-linger','podman',root=True)
            system('start','user@1000.service')
        try:
            system('stop','user@1000.service')
            refused('fresh-manager-stopped','systemd manager')
        finally:
            system('start','user@1000.service')

        for path, kind in (('/etc/subuid', 'UID'), ('/etc/subgid', 'GID')):
            original = self.remote('worker', 'cat', path, root=True).stdout
            stripped = ''.join(line for line in original.splitlines(True) if line.split(':')[0] not in ('1000', 'podman'))
            assert stripped != original
            try:
                write(path, stripped)
                refused('fresh-missing-sub'+kind.lower(), 'subordinate '+kind+' mappings')
            finally:
                write(path, original)

        for unit, setting, variant, reason in (
                ('sshd', 'RestrictNamespaces=~user', 'fresh-userns-disabled', 'permission to create user namespaces'),
                ('user@1000', 'Delegate=no', 'fresh-delegation-disabled', 'cgroup delegation')):
            path = '/etc/systemd/system/'+unit+'.service.d/99-e2e-rootless.conf'
            self.remote('worker', 'test', '!', '-e', path, root=True)
            try:
                write(path, '[Service]\n'+setting+'\n')
                system('daemon-reload')
                if unit == 'user@1000':
                    # Some managers cannot start at all without a delegated subtree.
                    self.remote('worker','systemctl','restart',unit+'.service',root=True,check=False)
                    assert self.remote('worker', 'systemctl', 'show', unit+'.service', '--property=Delegate', '--value').stdout.strip() == 'no'
                else:
                    system('restart', unit+'.service')
                refused(variant, reason)
            finally:
                self.remote('worker', 'rm', '--', path, root=True)
                system('daemon-reload')
                system('restart', unit+'.service')

    def mixed_archive_generations(self):
        stale = self.operator+'/earlier-checkpoint.json'
        self.remote('worker', 'cp', self.archive_path+'/control/recovery.json', stale)
        todo = self.http('/api/todos', {'title':'recovery generation marker'})
        try:
            newer = self.capture()[0]
        finally:
            self.http('/api/todos/'+str(todo['id']), method='DELETE')
        older = self.baseline
        assert older['header']['size'] == newer['header']['size']
        assert older['header']['sha256'] != newer['header']['sha256']
        for variant in ('older-control', 'other-payload', 'other-receipt'):
            archive = self.operator+'/mixed-'+variant
            self.remote('worker', 'cp', '-a', self.archive_path, archive)
            self.remote('worker', 'python3', '-c', '''
from pathlib import Path
import shutil,sys
root, before, after, variant, checkpoint=sys.argv[1:]
def bundle(identity):
    path, = Path(root).glob('sources/**/'+identity)
    return path
if variant=='older-control':
    shutil.copyfile(checkpoint, Path(root)/'control/recovery.json')
else:
    name='database.db' if variant=='other-payload' else 'receipt.json'
    target=bundle(after)/name
    target.chmod(0o600)
    shutil.copyfile(bundle(before)/name,target)
''', archive, older['backup_id'], newer['backup_id'], variant, stale)
            def contents():
                return self.remote('worker', 'bash', '-ec',
                                   'cd "$1"; find . -type f -print0 | sort -z | xargs -0 sha256sum',
                                   'digest', archive).stdout
            before = contents()
            for flags in (['--scan'], ['--apply','--state-dir',archive+'-state']):
                self.reject('backup-worker','recover','--archive',archive,*flags,'--json','worker',
                            contains='incomplete evidence')
            self.remote('worker','python3','-c', '''
import json,sqlite3,sys
c=sqlite3.connect('file:'+sys.argv[1]+'/worker.db?mode=ro',uri=True)
assert json.loads(c.execute("select value from meta where key='mode'").fetchone()[0])=='recovery'
assert not c.execute("select value from meta where key in ('control','recovered_control')").fetchall()
''', archive+'-state')
            assert contents() == before
            self.case('REC-09',variant,'reconstruction refuses mixed '+variant+' and preserves the conflicting archive bytes',profile='C')
        # Reconstruct the genuine older catalog on a fresh worker, then attach
        # the later archive and retain both generations as conflicting evidence.
        target = self.inventory['servers']['app2']
        target['backup_worker'] = copy.deepcopy(self.inventory['servers']['worker']['backup_worker'])
        target['backup_worker'].pop('restore_checks', None)
        fixture = '/home/podman/e2e-mixed-recovery'
        state = fixture+'/state'
        archive = fixture+'/data/archive'
        target['backup_worker']['paths'] = {'state': state, 'data': fixture+'/data'}
        self.save_inventory()
        try:
            self.remote('worker','tar','-C',self.archive_path,'-cf','/tmp/recovery-history.tar','.')
            self.podman('cp',self.name+'-worker:/tmp/recovery-history.tar',self.root/'recovery-history.tar')
            self.copy(self.root/'recovery-history.tar','app2','/tmp/recovery-history.tar')
            self.copy(self.root/'deploy','app2','/tmp/recovery-cli')
            self.remote('app2','chmod','0755','/tmp/recovery-cli',root=True)
            self.remote('app2','mkdir','-p',archive,str(Path(state).parent))
            self.remote('app2','tar','-C',archive,'-xf','/tmp/recovery-history.tar')
            # Remove the later publication from a detached copy, using its own
            # matching checkpoint from before the later capture.
            self.remote('app2','cp','-a',archive,archive+'-earlier')
            self.podman('cp',self.name+'-worker:'+stale,self.root/'earlier.json')
            self.copy(self.root/'earlier.json','app2','/tmp/earlier.json')
            self.remote('app2','chown','1000:1000','/tmp/earlier.json',root=True)
            self.remote('app2','python3','-c',
                        'import pathlib,shutil,sys; p=pathlib.Path(sys.argv[1]); b,=p.glob("sources/**/"+sys.argv[2]); shutil.rmtree(b); shutil.copyfile("/tmp/earlier.json",p/"control/recovery.json")',
                        archive+'-earlier',newer['backup_id'])
            self.remote('app2','/tmp/recovery-cli','backup-worker','recover','--local','--apply','--archive',
                        archive+'-earlier','--state-dir',state)
            keys='/home/podman/.ssh/authorized_keys'
            grants=self.remote('app','cat',keys).stdout
            self.reject('backup-worker','apply','--recover','--fenced','app2',contains='recovered control differs from current archive checkpoint')
            self.remote('app2','test','!','-e',str(Path(self.state_path).parent/'setup.json'))
            assert self.remote('app','cat',keys).stdout==grants
            # Pair the later matching checkpoint with that older report and
            # SQLite catalog. A checkpoint-only comparison would accept it.
            self.remote('app2','python3','-c', """
import json,pathlib,sqlite3,sys
checkpoint=json.loads((pathlib.Path(sys.argv[1])/'control/recovery.json').read_text())
with sqlite3.connect(pathlib.Path(sys.argv[2])/'worker.db') as db:
    assert db.execute("update meta set value=? where key='recovered_control'",(json.dumps(checkpoint['control']),)).rowcount==1
""",archive,state)
            self.reject('backup-worker','apply','--recover','--fenced','app2',contains='reconstructed catalog conflicts with current archive')
            self.remote('app2','test','!','-e',str(Path(self.state_path).parent/'setup.json'))
            self.remote('app2','test','!','-e','/home/podman/.local/state/deploy/locks/backup-worker-setup.lock')
            assert self.remote('app','cat',keys).stdout==grants
            self.case('REC-09','older-reconstructed-catalog','fresh fenced takeover refuses mismatched reconstructed state before reserving a worker or changing source grants',profile='C')
        finally:
            del target['backup_worker']
            self.save_inventory()
        assert self.pull_rows(older,'original-after-mixed-archive') == self.baseline_rows
        assert self.pull_rows(newer,'newer-after-mixed-archive') == self.expected+[todo]

    def interrupted_helper_upgrade(self):
        work = self.operator+'/helper-upgrade'
        self.remote('worker','mkdir',work)
        candidate = self.root/'upgrade-helper'
        shutil.copy2(self.root/'deploy',candidate)
        with candidate.open('ab') as stream:
            stream.write(b'\nDeploy E2E second ELF build\n')
        digest = hashlib.sha256(candidate.read_bytes()).hexdigest()
        self.copy(candidate,'worker',work+'/deploy')
        self.remote('worker','chown','1000:1000',work+'/deploy',root=True)
        self.remote('worker','tee',work+'/Containerfile',input='FROM '+self.backup_image+'\nCOPY deploy /usr/local/bin/deploy\n')
        tag = 'localhost/e2e-helper-upgrade:local'
        self.remote('worker','podman','build','--pull=never','-t',tag,work,timeout=300)
        image = 'localhost/e2e-helper-upgrade@'+self.remote('worker','podman','image','inspect','--format','{{.Digest}}',tag).stdout.strip()

        setup = '/home/podman/.local/state/deploy/backup-worker/setup.json'
        def journal():
            return json.loads(self.remote('worker','cat',setup).stdout)
        before = journal()
        history = self.command_state()
        assert history['results']
        old_ids = {row['id'] for row in history['commands']}
        keys = '/home/podman/.ssh/authorized_keys'
        original = self.remote('app','cat',keys).stdout
        public = (self.root/'admin-key.pub').read_text().split()[1]
        fault = '/home/podman/e2e-lifecycle-ack'
        prefix = 'restrict,command="/usr/bin/python3 '+fault+'/fault.py" '
        assert sum(public in line.split() for line in original.splitlines()) == 1
        self.remote('app','mkdir','-p',fault)
        self.copy(Path(__file__).with_name('lifecycle_ack_fault.py'),'app',fault+'/fault.py')
        self.remote('app','tee',fault+'/operation',input='drop-inspect')
        unit = 'e2e-upgrade-reader'
        marker = work+'/locked'
        self.remote('worker','systemd-run','--user','--unit='+unit,'--collect','flock','-s',
                    self.state_path+'/commands.lock','sh','-c','touch "$1"; exec sleep 600','reader',marker)
        try:
            self.poll(lambda: self.remote('worker','test','-e',marker,check=False).returncode == 0,15)
            number = max(row[0] for row in history['inbox'])+1
            self.command_updates([{'update_id':number,'message':{'message_id':number,'date':int(time.time()),'text':'backup status',
                                  'from':{'id':789,'is_bot':False},'chat':{'id':7654321}}}])
            def pending():
                return [c for c in self.command_state()['commands'] if c['id'] not in old_ids and c['state']=='queued']
            self.poll(pending,30)
            queued, = pending()
            decl = self.inventory['servers']['worker']['backup_worker']
            decl['artifacts'] = {**decl.get('artifacts',{}),'helper':work+'/deploy','helper_sha256':digest,'image':image}
            self.save_inventory()
            self.remote('app','tee',keys,input=''.join((prefix if public in line.split() else '')+line for line in original.splitlines(True)))
            try:
                self.reject('backup-worker','apply','worker')
                observed = json.loads(self.remote('app','cat',fault+'/completed').stdout)
                assert observed['operation']=='inspect' and observed['remote_exit']==0
            finally:
                self.remote('app','tee',keys,input=original)
            intent = journal()['shared_policy_update']
            assert intent['version']==8
            self.cli('backup-worker','resume','worker',timeout=300)
            after = journal()
            assert after['shared_policy_history']['operation'] == intent['operation']
            assert after['stage']=='complete' and after['declaration']['helper_sha256']==digest
            for key in ('worker_id','archive_id','producer','source_enrollments'):
                assert after[key]==before[key],key
            installed = '/home/podman/.local/lib/deploy/backup-worker'
            assert self.remote('worker','sha256sum',installed+'/deploy').stdout.split()[0]==digest
            assert json.loads(self.remote('worker','cat',installed+'/artifact.json').stdout)['current']==digest
            assert pending()==[queued]
            assert self.command_state()['results']==history['results']
            offset = self.provider_receipt_count()
        finally:
            self.remote('worker','systemctl','--user','stop',unit)
        # The changed artifact deliberately stages capture for qualification.
        # Resume through public activation so the timer can drain pending work.
        assert self.pull_rows(self.capture()[0],'upgraded-helper')==self.expected
        self.fixture_admission('backup')
        self.cli('backup-worker','activate','worker')
        self.remote('worker','systemctl','--user','is-active','--quiet','deploy-backup-report.timer')
        def completed():
            return [r for r in self.command_state()['results'] if r['command_id']==queued['id'] and r['state']=='succeeded']
        self.poll(completed,90)
        result, = completed()
        self.poll(lambda: any(r['outcome']=='accepted' and result['text'] in r['payload']['text'] for r in self.provider_receipts_since(offset)),90)
        self.case('PKG-06','interrupted-helper-with-queued-command','the matching helper and OCI image resume one interrupted upgrade; after synthetic qualification, public activation delivers the retained command result',profile='C+T+F')
