'use strict';
const $ = id => document.getElementById(id);
const node = (tag, cls, text) => { const e=document.createElement(tag); if(cls)e.className=cls; if(text!==undefined)e.textContent=text; return e; };
const labels = new Map([
 ['qualification_or_setup_pending','Setup or verification pending'],
 ['needs_qualification','Verification needed'],
 ['needs_activation','Ready for activation'],
 ['waiting_for_producers','Waiting for backup or monitoring setup'],
 ['delivery_admitted','Alerts enabled'],
 ['declaration_changed','Configuration changes detected']
]);
const human = value => labels.get(value)||String(value||'unknown').replaceAll('_',' ');
const stamp = value => typeof value === 'string' && value && !value.startsWith('0001-') && Number.isFinite(Date.parse(value)) ? new Date(value) : null;
const age = value => {const d=stamp(value);if(!d)return 'No observation';const s=Math.floor((Date.now()-d)/1000);if(s < -5)return 'Future timestamp';if(s<60)return 'Just now';if(s<3600)return Math.floor(s/60)+'m ago';if(s<86400)return Math.floor(s/3600)+'h ago';return Math.floor(s/86400)+'d ago';};
const expired = value => !stamp(value) || stamp(value).getTime()<=Date.now();
const badge = (value,label) => node('span','badge '+(/^(ok|critical|warning|unknown|paused|failed)$/.test(value)?value:'unknown'),label||human(value));
const cell = (row,value) => {const c=node('td');c.append(value instanceof Node?value:node('span','',String(value)));row.append(c);return c;};
const timecell = value => {const e=node('span','',age(value));const d=stamp(value);if(d)e.title=d.toLocaleString();return e;};
let current=null,connected=false,inflight=false;
function condition(value,until,observed){const at=stamp(observed);return !at||at.getTime()>Date.now()+5000||expired(until)?'unknown':(value||'unknown');}
function backupCondition(b){
 const last=stamp(b.last_success), until=stamp(b.valid_until);
 if(!last||last.getTime()>Date.now()+5000||!until||until<=last)return 'unknown';
 if(expired(b.valid_until)&&['ok','warning'].includes(b.condition))return 'warning';
 return b.condition||'unknown';
}
function render(data){
 current=data;
 $('title').textContent=data.name?data.name+' · worker overview':'Pi & server overview';
 $('subtitle').textContent=data.host?'Running on '+data.host+' · private operational overview':'Reading existing worker observations. No jobs are started by this page.';
 const late=!stamp(data.collected_at)||stamp(data.collected_at).getTime()>Date.now()+5000||Date.now()-stamp(data.collected_at).getTime()>Math.max(45,(data.refresh_seconds||15)*3)*1000;
 const usable=connected&&!late&&!data.error;
 $('connection').textContent=usable?'View connected':connected?'Evidence unavailable':'Disconnected';
 $('connection').className='connection '+(usable?'ok':'unknown');
 $('notice').className='notice '+(usable?'':'warning');
 $('notice').textContent=!connected?'Connection lost. Displayed values are retained observations; check their timestamps.':data.error||late?'Observations are unavailable or old. Check the worker user, inventory and terminal status.':'Read-only overview. Verify message delivery and application restores separately.';
 if(data.error&&connected)$('notice').textContent=data.error;
 const workers=data.workers||[],servers=data.servers||[],backups=data.backups||[],incidents=data.incidents||[];
 const currentServers=servers.filter(s=>usable&&!expired(s.valid_until)&&condition(s.condition,s.valid_until,s.observed_at)!=='unknown').length;
 $('stat-servers').textContent=servers.length?currentServers+' / '+servers.length:'—';
 $('stat-server-detail').textContent='Fresh evidence · '+servers.length+' configured hosts';
 $('stat-backups').textContent=backups.length?backups.filter(b=>usable&&backupCondition(b)==='ok'&&!expired(b.valid_until)).length+' / '+backups.length:'—';
 const attention=incidents.filter(i=>condition(i.condition,i.valid_until,i.observed_at)!=='ok'&&i.condition!=='retired');
 $('stat-incidents').textContent=usable&&incidents.length?String(attention.length):'—';
 const gateway=workers.find(w=>w.name==='notification-worker');
 $('stat-delivery').textContent=gateway?human(usable?condition(gateway.condition,gateway.valid_until,gateway.observed_at):'unknown'):'Not configured';
 $('stat-delivery-detail').textContent=gateway?human(gateway.state):'No local notification declaration';
 $('workers').replaceChildren();
 for(const w of workers){const e=node('article','worker'),head=node('div','card-head');head.append(node('h3','',({'backup-worker':'Backups','monitor-worker':'Monitoring','notification-worker':'Notifications'}[w.name]||human(w.name))),badge(usable?condition(w.condition,w.valid_until,w.observed_at):'unknown'));e.append(head,node('p','state-line',human(w.state)+' · service '+human(w.service)),node('p','',w.detail||'No current worker evidence.'),node('div','timestamp','Observed '+age(w.observed_at)));if(w.pending!==undefined)e.append(node('p','',(w.name==='notification-worker'?'Pending jobs: ':'Pending batches: ')+w.pending));if(w.next){const next=node('div','next');next.append(node('span','timestamp','Inspect in terminal '),node('code','',w.next));e.append(next);}$('workers').append(e);}
 if(!workers.length)$('workers').append(node('p','empty','Waiting for worker observations.'));
 $('servers').replaceChildren();
 for(const s of servers){const e=node('article','server'),head=node('div','card-head');head.append(node('h3','',s.name),badge(usable?condition(s.condition,s.valid_until,s.observed_at):'unknown'));e.append(head);const fresh=usable&&!expired(s.valid_until)&&stamp(s.observed_at)&&stamp(s.observed_at).getTime()<=Date.now()+5000,metrics=node('div','metrics');for(const [label,key] of [['CPU','cpu'],['Memory','memory'],['Disk','disk']]){const m=node('div');const val=fresh&&Number.isFinite(s[key])?s[key]:null;m.append(node('span','metric-label',label),node('span','metric-value',val===null?'—':Math.round(val)+'%'));const meter=node('div','meter'+(val>85?' hot':'')),fill=node('span');if(val!==null)fill.style.width=Math.max(0,Math.min(100,val))+'%';meter.append(fill);m.append(meter);metrics.append(m);}e.append(metrics);const points=(s.history||[]).filter(p=>stamp(p.at)&&Number.isFinite(p.value));if(points.length>1){const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');svg.classList.add('sparkline');svg.setAttribute('viewBox','0 0 300 36');svg.setAttribute('preserveAspectRatio','none');svg.setAttribute('aria-label','Stored CPU samples');const line=document.createElementNS(svg.namespaceURI,'polyline');const start=stamp(points[0].at).getTime(),span=stamp(points.at(-1).at).getTime()-start||1;line.setAttribute('points',points.map(p=>((stamp(p.at).getTime()-start)/span*300).toFixed(1)+','+(34-Math.max(0,Math.min(100,p.value))*.32).toFixed(1)).join(' '));svg.append(line);e.append(svg);}else e.append(node('p','timestamp','CPU history appears after enough samples.'));const foot=node('div','server-foot');foot.append(timecell(s.observed_at),node('span','',fresh&&Number.isFinite(s.uptime)?'Uptime '+Math.floor(s.uptime/86400)+'d '+Math.floor(s.uptime%86400/3600)+'h':'Current uptime unavailable'));e.append(foot);$('servers').append(e);}
 if(!servers.length)$('servers').append(node('p','empty','No configured monitoring hosts.'));
 $('incidents').replaceChildren();$('attention-count').textContent=attention.length+(attention.length===1?' subject':' subjects');
 for(const i of attention){const row=node('tr');cell(row,i.subject);cell(row,badge(condition(i.condition,i.valid_until,i.observed_at)));cell(row,expired(i.valid_until)?'Evidence is stale':human(i.reason));cell(row,timecell(i.observed_at));$('incidents').append(row);}
 $('incidents-empty').hidden=attention.length>0;$('incidents-empty').textContent=usable&&incidents.length?'No current subject faults. Delivery and restore checks remain separate.':'No current subject observations available.';
 $('backups').replaceChildren();for(const b of backups){const row=node('tr'),name=node('span','',b.application);name.append(node('small','',b.server));cell(row,name);cell(row,timecell(b.last_success));const state=usable?backupCondition(b):'unknown';cell(row,badge(state,!usable?'Unknown':!stamp(b.last_success)?'No capture':state==='ok'?'On time':state==='warning'?'Overdue':'Unknown'));$('backups').append(row);}$('backups-empty').hidden=backups.length>0;
 $('delivery').replaceChildren();for(const d of data.delivery||[]){const row=node('tr');cell(row,d.producer);cell(row,d.provider||'—');cell(row,human(d.state));cell(row,timecell(d.at));$('delivery').append(row);}$('delivery-empty').hidden=(data.delivery||[]).length>0;
 $('notes').replaceChildren(...(data.notes||[]).map(n=>node('p','',n)));
 $('updated').textContent='View collected '+age(data.collected_at);
}
async function refresh(){if(inflight)return;inflight=true;$('refresh').disabled=true;const abort=new AbortController(),timer=setTimeout(()=>abort.abort(),5000);try{const r=await fetch('/api/overview',{cache:'no-store',credentials:'omit',signal:abort.signal});if(!r.ok)throw Error('unavailable');const data=await r.json();if(data.version!==1)throw Error('unsupported');connected=true;render(data);}catch{connected=false;if(current)render(current);else{$('connection').textContent='Disconnected';$('notice').textContent='Overview unavailable. Check the process or SSH tunnel.';}}finally{clearTimeout(timer);inflight=false;$('refresh').disabled=false;}}
$('refresh').addEventListener('click',refresh);refresh();setInterval(refresh,15000);setInterval(()=>{if(current)render(current);},10000);
