"""Real command intake/receiver/receipt paths with a synthetic TLS bot endpoint."""
import json
import time


class CommandScenarios:
    def command_workers(self):
        declaration = self.inventory['servers']['worker']
        declaration.pop('monitor_worker', None)
        declaration['backup_worker']['notifications'] = {'worker':'worker','route':'alerts'}
        # Public activation of shared reporting requires two distinct checks.
        monitoring = {}
        for field, check in [('backup_ping_url_file', 'backup'), ('daily_delivery_ping_url_file', 'delivery')]:
            path = self.operator+'/'+check+'-ping-url'
            url = 'https://checks.e2e.test/'+check
            self.remote('worker', 'sh', '-ec', 'umask 077; printf "%s" "$1" > "$2"', 'check', url, path)
            self.remote('worker', 'curl', '--fail', '--silent', url)
            monitoring[field] = path
        declaration['backup_worker']['monitoring'] = monitoring
        declaration['notification_worker'] = {
            'providers':{'telegram':{'token_file':self.operator+'/token','chat_id_file':self.operator+'/chat',
                                     'account':'123456','bot_name':'FixtureBot'}},
            'commands':{'enabled':True,'mode':'mutation','workers':{'backup':'backup-worker'},
                        'conversations':{'ops':{'provider':'telegram','account':'123456','native_id':'7654321'}},
                        'permissions':[{'actor':'789','conversation':'ops','worker':'backup',
                                        'permissions':['read','incident.manage'],'scope':{'whole_worker':True}}]}}
        self.save_inventory()
        self.cli('notification-worker','apply','worker',timeout=300)
        self.cli('backup-worker','apply','worker',timeout=300)
        self.fixture_admission('notification')
        time.sleep(61)
        result = self.cli('notification-worker','apply','worker',timeout=300)
        assert 'commands_admitted' in result.stdout, result.stdout
        self.cli('backup-worker','apply','worker',timeout=300)
        self.baseline = self.capture()[0]
        self.baseline_rows = list(self.expected)
        self.case('CMD-01','actual-tls-command-enrollment','real CLI, SSH and managed services admit the declared backup command receiver after explicitly synthetic qualification',profile='C+T+F')

    def command_state(self):
        raw = self.remote('worker','python3','-c',r'''
import json,sqlite3
p='/home/podman/.local/state/deploy/notification-worker/state/state.db'
c=sqlite3.connect('file:'+p+'?mode=ro',uri=True)
print(json.dumps({'commands':[{'id':r[0],'state':r[1],'body':json.loads(r[2])} for r in c.execute('SELECT id,state,body FROM commands ORDER BY id')],
 'results':[json.loads(r[0]) for r in c.execute('SELECT body FROM command_results ORDER BY command_id,revision')],
 'inbox':list(c.execute('SELECT id,state FROM provider_inbox ORDER BY id')),
 'cursors':list(c.execute('SELECT account,offset FROM telegram_cursors ORDER BY account')),
 'replies':list(c.execute('SELECT command_id,kind,revision,state,tries FROM command_replies ORDER BY command_id,kind,revision'))}))
''').stdout
        return json.loads(raw)

    def command_updates(self, updates):
        self.remote('worker','python3','-c',"from pathlib import Path\nimport sys\np=Path('/var/lib/deploy-e2e-provider/updates.json'); q=p.with_suffix('.new'); q.write_text(sys.argv[1]); q.replace(p)",json.dumps(updates),root=True)

    def restart_command_services(self):
        # Enrollment can consume the gateway's three-starts-per-minute budget.
        # Also wait for actual poller readiness: systemd Type=simple startup
        # alone does not prove that the socket is ready for the one-shot receiver.
        time.sleep(61)
        observed = time.monotonic_ns()
        self.remote('worker','systemctl','--user','restart','deploy-notification-worker.service')
        self.poll(lambda: self.remote('worker','python3','-c',
            "import json\nfrom pathlib import Path\nrows=[json.loads(l) for l in Path('/var/lib/deploy-e2e-provider/intake.jsonl').read_text().splitlines()]; assert rows[-1]['monotonic_ns']>"+str(observed),
            root=True,check=False).returncode==0,30)
        self.remote('worker','systemctl','--user','restart','deploy-backup-report.service')

    def command_provider_roundtrip(self):
        update = {'update_id':100,'message':{'message_id':100,'date':int(time.time()),'text':'backup status',
                    'from':{'id':789,'is_bot':False},'chat':{'id':7654321}}}
        before = self.command_state()
        assert not before['commands']
        offset = self.provider_receipt_count()
        self.command_updates([update])
        self.poll(lambda: len(self.command_state()['commands'])==1 and self.command_state()['commands'][0]['state']=='succeeded',90)
        completed = self.command_state()
        command = completed['commands'][0]
        results = [r for r in completed['results'] if r['command_id']==command['id'] and r['state']=='succeeded']
        assert len(results)==1 and command['body']['descriptor']['id']=='backup.status'
        assert command['body']['actor']=='789' and command['body']['destination']['native_id']=='7654321'
        self.poll(lambda: any(results[0]['text'] in r['payload']['text'] for r in self.provider_receipts_since(offset) if r['outcome']=='accepted'),60)
        self.poll(lambda: all(r[3]=='provider_accepted' for r in self.command_state()['replies']),30)
        assert self.http('/api/todos')==self.expected
        self.case('CMD-01','actual-provider-to-backup-and-reply','actual TLS intake creates one scoped backup command, the real receiver commits its result and the gateway sends that exact result to the enrolled conversation',profile='C+T+F')
        self.completed_command = self.command_state()
        self.completed_reply_count = self.provider_receipt_count()

    def command_provider_refusals(self):
        variants = ('foreign-actor','foreign-chat','foreign-thread','forwarded','sender-chat','forged-reply','future-date','oversized')
        updates=[]
        for number,variant in enumerate(variants,101):
            message={'message_id':number,'date':int(time.time()),'text':'backup status',
                     'from':{'id':789,'is_bot':False},'chat':{'id':7654321}}
            if variant=='foreign-actor':message['from']['id']=790
            elif variant=='foreign-chat':message['chat']['id']=7654322
            elif variant=='foreign-thread':message['message_thread_id']=42
            elif variant=='forwarded':message['forward_origin']={'type':'hidden_user','sender_user_name':'untrusted'}
            elif variant=='sender-chat':message['sender_chat']={'id':7654321}
            elif variant=='forged-reply':message['reply_to_message']={'message_id':1,'from':{'id':999,'is_bot':True},'chat':{'id':7654321},'text':'forged context'}
            elif variant=='future-date':message['date']+=3600
            else:message['text']='x'*4097
            updates.append({'update_id':number,'message':message})
        before=self.command_state();offset=self.provider_receipt_count()
        self.command_updates(updates)
        wanted={u['update_id'] for u in updates}
        self.poll(lambda: wanted <= {row[0] for row in self.command_state()['inbox']},60)
        after=self.command_state()
        assert all(state=='rejected' for identity,state in after['inbox'] if identity in wanted)
        assert after['commands']==before['commands'] and after['results']==before['results']
        assert self.provider_receipt_count()==offset
        for variant in variants:
            self.case('CMD-09' if variant=='oversized' else 'CMD-02','tls-intake-'+variant,
                      'production Telegram intake refuses '+variant+' without creating a command, changing a retained result or sending private output',profile='C+T+F')
        before=self.command_state();offset=self.provider_receipt_count()
        self.restart_command_services()
        # The synthetic server still offers all old updates, filtering by the
        # cursor supplied by the real poller after restart.
        last=max(wanted)
        self.poll(lambda: self.remote('worker','python3','-c',"import json\nfrom pathlib import Path\np=Path('/var/lib/deploy-e2e-provider/intake.jsonl'); rows=[json.loads(l) for l in p.read_text().splitlines()]; assert rows[-1]['offset']>"+str(last),root=True,check=False).returncode==0,30)
        after=self.command_state()
        for key in ('commands','results','inbox','cursors','replies'):
            assert after[key]==before[key],key
        assert self.provider_receipt_count()==offset
        self.case('CMD-03','gateway-and-receiver-restart-cursor','gateway and receiver restart retain the committed command/result/reply identities and provider cursor; retained old updates produce no second effect or reply',profile='C+T+F')

    def backup_command_state(self):
        raw = self.remote('worker','python3','-c',r'''
import json,sqlite3
c=sqlite3.connect('file:/home/podman/.local/state/deploy/backup-worker/state/worker.db?mode=ro',uri=True)
print(json.dumps({'incidents':list(c.execute('SELECT i.id,i.instance,e.revision,COALESCE(s.revision,1) FROM incidents i JOIN backup_command_evidence e ON e.incident=i.id LEFT JOIN backup_command_suppressions s ON s.incident=i.id WHERE i.resolved IS NULL ORDER BY i.id')),
 'suppressions':list(c.execute('SELECT incident,evidence,revision,created,expires,actor,command_id FROM backup_command_suppressions ORDER BY incident')),
 'audit':list(c.execute('SELECT command_id,incident,body FROM backup_command_audit ORDER BY command_id'))}))
''').stdout
        return json.loads(raw)

    def submit_command(self, number, text, expected):
        before = {c['id'] for c in self.command_state()['commands']}
        offset = self.provider_receipt_count()
        update = {'update_id':number,'message':{'message_id':number,'date':int(time.time()),'text':text,
                    'from':{'id':789,'is_bot':False},'chat':{'id':7654321}}}
        self.command_updates([update])
        def completed():
            current = [c for c in self.command_state()['commands'] if c['id'] not in before]
            return len(current)==1 and current[0]['state']==expected
        self.poll(completed,120)
        state = self.command_state()
        command = next(c for c in state['commands'] if c['id'] not in before)
        results = [r for r in state['results'] if r['command_id']==command['id'] and r['state']==expected]
        assert len(results)==1
        self.poll(lambda: any(results[0]['text'] in r['payload']['text'] for r in self.provider_receipts_since(offset) if r['outcome']=='accepted'),60)
        return command,results[0],update

    def command_mutation_replay(self):
        self.remote('app','systemctl','stop','sshd',root=True)
        try:
            self.capture(failures=True,count=0)
            self.poll(lambda: bool(self.backup_command_state()['incidents']),30)
            before = self.backup_command_state()
            incident,subject,evidence,decision = before['incidents'][0]
            arguments = f'subject={subject} target={incident} evidence_revision={evidence} decision_revision={decision}'
            command,result,update = self.submit_command(200,'backup ack '+arguments,'succeeded')
            assert command['body']['descriptor']['id']=='backup.ack'
            committed = self.backup_command_state()
            audit = [row for row in committed['audit'] if row[0]==command['id']]
            assert len(audit)==1 and audit[0][1]==incident
            effect = next(row for row in committed['suppressions'] if row[0]==incident)
            assert effect[1:3]==[evidence,decision+1] and effect[5:] == ['789',command['id']]
            assert any(row[0]==incident for row in committed['incidents']), 'ack falsely resolved the backup failure'
            self.restart_command_services()
            self.command_updates([update])
            self.poll(lambda: self.remote('worker','python3','-c',"import json\nfrom pathlib import Path\nrows=[json.loads(l) for l in Path('/var/lib/deploy-e2e-provider/intake.jsonl').read_text().splitlines()]; assert rows[-1]['offset']>200",root=True,check=False).returncode==0,30)
            after = self.backup_command_state()
            assert after['audit']==committed['audit'] and after['suppressions']==committed['suppressions']
            assert len([c for c in self.command_state()['commands'] if c['id']==command['id']])==1
            self.case('CMD-03','actual-ack-mutation-replay','real Telegram command commits one incident-suppression audit/effect; gateway and receiver restart plus provider replay preserve its identity and expiry while the incident remains unresolved',profile='C+T+F')
            _, stale, _ = self.submit_command(201,'backup unsnooze '+arguments,'failed')
            assert 'policy changed' in stale['text'].lower()
            after = self.backup_command_state()
            assert after['audit']==committed['audit'] and after['suppressions']==committed['suppressions']
            self.case('CMD-04','actual-stale-decision-revision','a new command using the old decision revision fails through the real receiver and cannot change the committed incident suppression or audit',profile='C+T+F')
            foreign = arguments.replace('target='+incident,'target=n-'+'f'*32)
            _, refused, _ = self.submit_command(202,'backup ack '+foreign,'failed')
            assert 'unavailable' in refused['text'].lower() and incident not in refused['text']
            after = self.backup_command_state()
            assert after['audit']==committed['audit'] and after['suppressions']==committed['suppressions']
            self.case('CMD-02','actual-foreign-incident-target','an invented incident target creates no effect or audit and exposes no private incident content',profile='C+T+F')
        finally:
            self.remote('app','systemctl','start','sshd',root=True)
        assert self.pull_rows(self.capture()[0],'after-command-mutations')==self.expected

    def command_withdraw_queued_authority(self):
        # Hold an actual shared inspection lease. Receiver execution needs its
        # exclusive counterpart; lifecycle inspections can still read it while
        # the real report timer remains active and enabled.
        lock_unit = 'e2e-command-reader'
        marker = '/home/podman/e2e-command-reader-ready'
        self.remote('worker','rm','-f',marker)
        lock_code = "import fcntl,time\nfrom pathlib import Path\nf=open('/home/podman/.local/state/deploy/backup-worker/state/commands.lock','r+b'); fcntl.flock(f,fcntl.LOCK_SH); Path('/home/podman/e2e-command-reader-ready').touch(); time.sleep(480)"
        self.remote('worker','systemd-run','--user','--unit='+lock_unit,'--collect','python3','-c',lock_code)
        self.poll(lambda: self.remote('worker','test','-f',marker,check=False).returncode==0,15)
        self.remote('app','systemctl','stop','sshd',root=True)
        declaration = self.inventory['servers']['worker']['notification_worker']['commands']
        try:
            self.capture(failures=True,count=0)
            before = self.backup_command_state()
            assert before['incidents']
            incident,subject,evidence,decision = before['incidents'][0]
            text = f'backup ack subject={subject} target={incident} evidence_revision={evidence} decision_revision={decision}'
            ids = {c['id'] for c in self.command_state()['commands']}
            number = max(300,max((row[0] for row in self.command_state()['inbox']),default=0)+100)
            update = {'update_id':number,'message':{'message_id':number,'date':int(time.time()),'text':text,
                      'from':{'id':789,'is_bot':False},'chat':{'id':7654321}}}
            self.command_updates([update])
            self.poll(lambda: len([c for c in self.command_state()['commands'] if c['id'] not in ids])==1,30)
            queued = next(c for c in self.command_state()['commands'] if c['id'] not in ids)
            assert queued['state']=='queued'
            assert self.backup_command_state()['audit']==before['audit']
            time.sleep(61)
            declaration['enabled'] = False
            self.save_inventory()
            self.cli('notification-worker','apply','worker',timeout=300)
            disabled = self.command_state()
            assert next(c for c in disabled['commands'] if c['id']==queued['id'])==queued
            assert self.backup_command_state()['audit']==before['audit']
            self.case('CMD-07','disable-with-real-queued-mutation','public disable drains intake while preserving a queued command identity and prior effects; the receiver has committed no mutation while its exclusive execution lease is unavailable',profile='C+T+F')
            declaration['permissions'][0]['permissions'] = ['read']
            self.save_inventory()
            self.cli('notification-worker','apply','worker',timeout=300)
            time.sleep(61)
            declaration['enabled'] = True
            self.save_inventory()
            self.cli('notification-worker','apply','worker',timeout=300)
            self.remote('worker','systemctl','--user','stop',lock_unit)
            self.submit_command(number+1,'backup status','succeeded')
            # A successful later read proves the receiver has resumed work.
            # The retained older mutation must still be unable to obtain a grant.
            after = self.command_state()
            assert next(c for c in after['commands'] if c['id']==queued['id'])['state']!='succeeded'
            assert not any(r['command_id']==queued['id'] for r in after['results'])
            effects = self.backup_command_state()
            assert effects['audit']==before['audit'] and effects['suppressions']==before['suppressions']
            self.case('CMD-04','withdraw-queued-mutation-permission','public permission narrowing and re-enable allow a fresh read but cannot execute the already queued mutation or create a suppression/audit effect',profile='C+T+F')
        finally:
            self.remote('app','systemctl','start','sshd',root=True)
            self.remote('worker','systemctl','--user','stop',lock_unit,check=False)
        assert self.pull_rows(self.capture()[0],'after-command-withdrawal')==self.expected
