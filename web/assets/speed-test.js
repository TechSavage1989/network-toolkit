/* Speed test (Diagnose): Internet test against Cloudflare's speed test service
 * and LAN test between two copies of Network Toolkit. All measuring happens in
 * the engine (internal/speedtest); this page only starts, stops and shows it.
 * Results live in the engine's memory; only the form choices are saved. */
(function(root){
'use strict';
const model={status:null,timer:null,busy:false,error:'',mode:'internet',loadedAt:0,request:0};
const POLL_RUNNING=300,POLL_IDLE=2000;
const defaults=Object.freeze({mode:'internet',streams:4,seconds:10,download:true,upload:true,lanHost:'',lanPort:5299,lanCode:'',serverPort:5299});
function prefs(){
 const s=state.speedTest&&typeof state.speedTest==='object'?state.speedTest:{};
 const int=(v,lo,hi,d)=>Number.isInteger(v)&&v>=lo&&v<=hi?v:d;
 return {mode:s.mode==='lan'?'lan':'internet',streams:int(s.streams,1,16,defaults.streams),seconds:int(s.seconds,3,30,defaults.seconds),download:s.download!==false,upload:s.upload!==false,lanHost:typeof s.lanHost==='string'?s.lanHost.slice(0,253):'',lanPort:int(s.lanPort,1,65535,defaults.lanPort),lanCode:typeof s.lanCode==='string'?s.lanCode.replace(/\D/g,'').slice(0,6):'',serverPort:int(s.serverPort,1,65535,defaults.serverPort)};
}
// Only safe, plain values are kept; the access code of the other computer is
// a short-lived pairing value, so it is never saved.
function mergePreferences(saved){
 if(!saved||typeof saved.speedTest!=='object'||!saved.speedTest||Array.isArray(saved.speedTest))return;
 state.speedTest={...saved.speedTest};
 const p=prefs();delete p.lanCode;state.speedTest=p;
}
function keep(changes){const p={...prefs(),...changes};delete p.lanCode;state.speedTest=p;saveState();}
const page=()=>state.activePage==='speedtest';
const body=()=>document.getElementById('speedTestRoot');
function mbps(v){if(!Number.isFinite(v)||v<=0)return '—';if(v>=1000)return (v/1000).toFixed(v>=10000?1:2)+' Gbps';if(v>=100)return v.toFixed(0)+' Mbps';if(v>=10)return v.toFixed(1)+' Mbps';return v.toFixed(2)+' Mbps';}
function ms(v){if(!Number.isFinite(v)||v<=0)return '—';if(v<0.01)return '<0.01 ms';return (v>=100?v.toFixed(0):v>=1?v.toFixed(1):v.toFixed(2))+' ms';}
function bytes(v){if(!Number.isFinite(v)||v<=0)return '0 MB';if(v>=1e9)return (v/1e9).toFixed(2)+' GB';return (v/1e6).toFixed(1)+' MB';}
function clock(iso){const d=new Date(iso);return Number.isNaN(d.getTime())?'':d.toLocaleTimeString();}
function when(iso){const d=new Date(iso);return Number.isNaN(d.getTime())?'':d.toLocaleString();}
const PHASES={connecting:'Connecting',latency:'Measuring latency',download:'Measuring download',upload:'Measuring upload'};

async function poll(force){
 clearTimeout(model.timer);model.timer=null;
 if(!page())return;
 const request=++model.request;
 try{
  const status=await api('/speed-test');
  if(request!==model.request||!page())return;
  model.status=status;model.error='';model.loadedAt=Date.now();
 }catch(err){if(request!==model.request)return;model.error=err.message||'The speed test is unavailable.';}
 paint();
 schedule();
}
function schedule(){
 clearTimeout(model.timer);
 if(!page())return;
 const running=model.status?.run?.status==='running';
 model.timer=setTimeout(()=>poll(false),running?POLL_RUNNING:(model.status?.server?POLL_IDLE:POLL_IDLE*3));
}
async function act(path,payload,okMessage){
 if(model.busy)return;
 model.busy=true;paint();
 try{model.status=await api(path,'POST',payload||{});model.error='';if(okMessage)toast(okMessage,'success');}
 catch(err){toast(err.message||'The speed test request failed.','error');}
 finally{model.busy=false;paint();schedule();}
}

function readForm(){
 const root=body();if(!root)return prefs();
 const num=id=>{const el=root.querySelector('#'+id);const n=Number(el?.value);return Number.isInteger(n)?n:NaN;};
 const p=prefs();
 const out={...p};
 const st=num('speedStreams'),sec=num('speedSeconds');
 if(Number.isInteger(st))out.streams=Math.min(16,Math.max(1,st));
 if(Number.isInteger(sec))out.seconds=Math.min(30,Math.max(3,sec));
 const dl=root.querySelector('#speedDownload'),ul=root.querySelector('#speedUpload');
 if(dl)out.download=dl.checked;if(ul)out.upload=ul.checked;
 const host=root.querySelector('#speedLanHost');if(host)out.lanHost=host.value.trim();
 const port=num('speedLanPort');if(Number.isInteger(port))out.lanPort=port;
 const code=root.querySelector('#speedLanCode');if(code)out.lanCode=code.value.replace(/\D/g,'').slice(0,6);
 const sp=num('speedServerPort');if(Number.isInteger(sp))out.serverPort=sp;
 return out;
}
function start(){
 const f=readForm();
 if(!f.download&&!f.upload){toast('Choose download, upload or both.','error');return;}
 const payload={kind:model.mode,streams:f.streams,seconds:f.seconds,download:f.download,upload:f.upload};
 if(model.mode==='lan'){
  if(!f.lanHost){toast('Enter the address of the computer running the LAN speed test server.','error');body()?.querySelector('#speedLanHost')?.focus();return;}
  if(!/^\d{6}$/.test(f.lanCode)){toast('Enter the six digit access code shown on the other computer.','error');body()?.querySelector('#speedLanCode')?.focus();return;}
  if(!(f.lanPort>=1&&f.lanPort<=65535)){toast('Choose a port from 1 to 65535.','error');return;}
  Object.assign(payload,{host:f.lanHost,port:f.lanPort,code:f.lanCode});
 }
 keep(f);model.lanCode=f.lanCode;
 act('/speed-test/start',payload);
}

function tile(id,label,ico,value,foot,live){
 return '<section class="panel stat speed-stat'+(live?' is-live':'')+'" data-speed-stat="'+id+'"><div class="stat-top"><span>'+esc(label)+'</span>'+icon(ico)+'</div><div class="value">'+esc(value)+'</div><div class="foot">'+esc(foot||'')+'</div></section>';
}
function chart(series,label){
 const pts=(series||[]).filter(p=>Number.isFinite(p?.t)&&Number.isFinite(p?.mbps));
 if(pts.length<2)return '<div class="chart speed-chart"><span class="chart-label">'+esc(label)+'</span></div>';
 const maxT=Math.max(...pts.map(p=>p.t),1),maxV=Math.max(...pts.map(p=>p.mbps),1)*1.1;
 const line=pts.map((p,i)=>(i?'L':'M')+(p.t/maxT*1000).toFixed(1)+','+(300-p.mbps/maxV*290).toFixed(1)).join(' ');
 return '<div class="chart speed-chart"><span class="chart-label">'+esc(label)+' · peak '+esc(mbps(Math.max(...pts.map(p=>p.mbps))))+'</span><svg viewBox="0 0 1000 300" preserveAspectRatio="none" aria-hidden="true"><path d="'+line+' L1000,300 L0,300 Z" class="speed-area"/><path d="'+line+'" class="speed-line" vector-effect="non-scaling-stroke"/></svg></div>';
}
function resultView(run){
 const live=run?.status==='running',p=run?.progress,r=live?p?.partial:run?.result;
 const phase=live?p?.phase:'';
 const current=live&&Number.isFinite(p?.currentMbps)?p.currentMbps:0;
 const down=phase==='download'?current:r?.downloadMbps,up=phase==='upload'?current:r?.uploadMbps;
 const tiles='<div class="grid stats-grid speed-stats">'+
  tile('download','Download','download',mbps(down),r?.downloadLatencyMs?'Latency while downloading '+ms(r.downloadLatencyMs):(r?.downloadBytes?bytes(r.downloadBytes)+' received':''),phase==='download')+
  tile('upload','Upload','upload',mbps(up),r?.uploadLatencyMs?'Latency while uploading '+ms(r.uploadLatencyMs):(r?.uploadBytes?bytes(r.uploadBytes)+' sent':''),phase==='upload')+
  tile('latency','Latency','clock',ms(r?.latencyMs),r?.latencySamples?'Idle, median of '+r.latencySamples+(r.latencyMinMs?' · '+ms(r.latencyMinMs)+' to '+ms(r.latencyMaxMs):''):'',phase==='latency')+
  tile('jitter','Jitter','pulse',ms(r?.jitterMs),r?.latencyLost?r.latencyLost+' of '+(r.latencySamples+r.latencyLost)+' replies missing':'Change between replies',false)+
  '</div>';
 let head='';
 if(live){
  const pct=Math.round((p?.fraction||0)*100);
  head='<div class="speed-progress" role="status" aria-live="polite"><div class="row between"><strong>'+esc(PHASES[phase]||'Measuring')+'…</strong><span class="muted">'+pct+'%</span></div><progress max="100" value="'+pct+'" aria-label="Speed test progress"></progress></div>';
 }else if(run?.status==='failed'){
  head='<div class="notice bad speed-message" role="alert">'+icon('alert')+'<span>'+esc(run.error||'The speed test failed.')+'</span></div>';
 }else if(run?.status==='cancelled'){
  head='<div class="notice speed-message">'+icon('info')+'<span>The speed test was stopped. Results so far are shown below and are not added to the history.</span></div>';
 }
 const series=live?(phase==='download'||phase==='upload'?p?.series:[]):null;
 const charts=live?(phase==='download'||phase==='upload'?chart(series,phase==='download'?'Download':'Upload'):'')
  :(r&&(r.downloadSeries?.length||r.uploadSeries?.length)?'<div class="speed-charts">'+(r.downloadSeries?.length?chart(r.downloadSeries,'Download'):'')+(r.uploadSeries?.length?chart(r.uploadSeries,'Upload'):'')+'</div>':'');
 const notes=(r?.notes||[]).map(n=>'<div class="notice warn">'+icon('alert')+'<span>'+esc(n)+'</span></div>').join('');
 const meta=r&&(r.server||r.clientIp)?'<div class="speed-meta muted">'+[r.server?'Server: '+esc(r.server):'',r.clientIp?'Your public address: <span class="mono">'+esc(r.clientIp)+'</span>':'',r.streams?esc(r.streams+' connection'+(r.streams===1?'':'s')+', '+r.durationSeconds+' s each way'):'',!live&&r.finished?esc(when(r.finished)):''].filter(Boolean).join(' · ')+'</div>':'';
 if(!run)return tiles+'<p class="help-line">Results appear here while the test runs.</p>';
 return head+tiles+meta+notes+charts;
}
function historyView(history){
 if(!history?.length)return '<p class="muted speed-empty">Finished tests from this session are listed here. They are kept until you close the app.</p>';
 return '<div class="table-wrap"><table class="speed-history"><thead><tr><th>Time</th><th>Test</th><th>Server</th><th>Download</th><th>Upload</th><th>Latency</th><th>Jitter</th></tr></thead><tbody>'+history.map(r=>'<tr><td class="nowrap">'+esc(when(r.finished))+'</td><td>'+(r.kind==='lan'?'LAN':'Internet')+'</td><td class="mono">'+esc(r.server||'')+'</td><td class="nowrap">'+esc(mbps(r.downloadMbps))+'</td><td class="nowrap">'+esc(mbps(r.uploadMbps))+'</td><td class="nowrap">'+esc(ms(r.latencyMs))+'</td><td class="nowrap">'+esc(ms(r.jitterMs))+'</td></tr>').join('')+'</tbody></table></div>';
}
function summaryText(r){
 return ['Network Toolkit speed test ('+(r.kind==='lan'?'LAN':'Internet')+')',when(r.finished),r.server?'Server: '+r.server:'','Download: '+mbps(r.downloadMbps),'Upload: '+mbps(r.uploadMbps),'Latency: '+ms(r.latencyMs)+' (jitter '+ms(r.jitterMs)+')',r.downloadLatencyMs?'Latency while downloading: '+ms(r.downloadLatencyMs):'',r.uploadLatencyMs?'Latency while uploading: '+ms(r.uploadLatencyMs):'',r.streams?'Connections: '+r.streams+', '+r.durationSeconds+' s each way':''].filter(Boolean).join('\n');
}
function optionsView(f,running,label){
 const dis=running||model.busy?' disabled':'';
 return '<div class="speed-options"><div class="field"><label for="speedSeconds">Seconds each way</label><input id="speedSeconds" type="number" min="3" max="30" step="1" value="'+f.seconds+'"'+dis+'></div><div class="field"><label for="speedStreams">Connections</label><input id="speedStreams" type="number" min="1" max="16" step="1" value="'+f.streams+'"'+dis+'></div><fieldset class="speed-directions"><legend class="field-label">Measure</legend><label class="speed-check"><input id="speedDownload" type="checkbox"'+(f.download?' checked':'')+dis+'>Download</label><label class="speed-check"><input id="speedUpload" type="checkbox"'+(f.upload?' checked':'')+dis+'>Upload</label></fieldset><div class="speed-run">'+runButton(running,label)+'</div></div>';
}
function runButton(running,label){
 return running?'<button class="btn danger" data-speed-action="stop"'+(model.busy?' disabled':'')+'>'+icon('stop')+'Stop test</button>':'<button class="btn primary" data-speed-action="start"'+(model.busy?' disabled':'')+'>'+icon('play')+esc(label)+'</button>';
}
function serverView(server,f,addresses){
 if(!server){
  return '<p class="muted">Start the server here, then run the LAN test from Network Toolkit on another computer. Windows may ask whether this app may accept connections on your network.</p><div class="tool-options mt"><div class="field narrow"><label for="speedServerPort">Port</label><input id="speedServerPort" type="number" min="1" max="65535" value="'+f.serverPort+'"'+(model.busy?' disabled':'')+'></div><button class="btn" data-speed-action="server-start"'+(model.busy?' disabled':'')+'>'+icon('server')+'Start server</button></div>';
 }
 const addrs=(server.addresses&&server.addresses.length?server.addresses:addresses)||[];
 const events=(server.events||[]).slice(0,8);
 return '<div class="notice info" role="status">'+icon('server')+'<span>Server running on port <strong>'+esc(server.port)+'</strong>. On the other computer, enter one of the addresses below, this port and the access code.</span></div>'+
  '<div class="data-grid mt"><div class="data-item"><div class="key">Access code</div><div class="val speed-code" data-speed-code>'+esc(server.code)+'</div></div><div class="data-item"><div class="key">This computer\'s addresses</div><div class="val">'+(addrs.length?addrs.map(esc).join('\n'):'No network address found')+'</div></div></div>'+
  '<div class="row wrap gap6"><button class="btn danger" data-speed-action="server-stop"'+(model.busy?' disabled':'')+'>'+icon('stop')+'Stop server</button><span class="muted">'+(server.active?esc(server.active+' connection'+(server.active===1?'':'s')+' now'):'Waiting for a test')+'</span></div>'+
  (events.length?'<div class="data-section"><h3>Recent tests</h3><ul class="speed-events">'+events.map(e=>'<li><span class="mono">'+esc(e.remote)+'</span><span>'+esc(e.refused?'Refused: '+e.refused:(e.mode==='download'?'Download':'Upload')+(e.streams>1?', '+e.streams+' connections':'')+', '+bytes(e.bytes))+'</span><span class="faint">'+esc(clock(e.time))+'</span></li>').join('')+'</ul></div>':'');
}
function paint(){
 const root=body();if(!root)return;
 const s=model.status,running=s?.run?.status==='running',f=prefs();
 // Each tab shows its own kind of result; a running test is always shown.
 const run=s?.run&&(running||s.run.kind===model.mode)?s.run:null;
 if(model.lanCode!==undefined)f.lanCode=model.lanCode;
 const active=document.activeElement&&root.contains(document.activeElement)?document.activeElement.id:'';
 const tabs='<div class="tabs" role="tablist" aria-label="Speed test">'+[['internet','Internet','globe'],['lan','LAN','network']].map(([id,name,ico])=>'<button class="tab '+(model.mode===id?'active':'')+'" role="tab" aria-selected="'+(model.mode===id)+'" data-speed-mode="'+id+'"'+(running?' disabled':'')+'>'+icon(ico)+name+'</button>').join('')+'</div>';
 let setup='';
 if(model.mode==='internet'){
  setup='<section class="panel"><div class="panel-head"><div><h2>Internet speed</h2><div class="sub">Measures your connection to the Internet through Cloudflare\'s public speed test service (speed.cloudflare.com).</div></div>'+icon('globe')+'</div><div class="panel-body">'+optionsView(f,running,'Start Internet test')+'<p class="help-line">The test moves real data: about <span data-speed-estimate>'+esc(estimate(f))+'</span> on a 100 Mbps connection, more on faster ones. Results depend on Wi-Fi, other traffic, VPNs and the path to Cloudflare.</p></div></section>';
 }else{
  setup='<div class="speed-lan-grid"><section class="panel"><div class="panel-head"><div><h2>Test to another computer</h2><div class="sub">Measures the network between this computer and another one running Network Toolkit\'s LAN speed test server.</div></div>'+icon('network')+'</div><div class="panel-body form-stack"><div class="form-row"><div class="field"><label for="speedLanHost">Other computer</label><input id="speedLanHost" class="mono" value="'+esc(f.lanHost)+'" placeholder="192.0.2.20" autocomplete="off" spellcheck="false"'+(running?' disabled':'')+'></div><div class="field narrow"><label for="speedLanPort">Port</label><input id="speedLanPort" type="number" min="1" max="65535" value="'+f.lanPort+'"'+(running?' disabled':'')+'></div><div class="field narrow"><label for="speedLanCode">Access code</label><input id="speedLanCode" class="mono" inputmode="numeric" maxlength="6" value="'+esc(f.lanCode||'')+'" placeholder="000000" autocomplete="off"'+(running?' disabled':'')+'></div></div>'+optionsView(f,running,'Start LAN test')+'<p class="help-line">Download is data sent from the other computer to this one; upload is the reverse. Both computers need Network Toolkit; no other program is installed.</p></div></section>'+
  '<section class="panel"><div class="panel-head"><div><h2>Let other computers test to this one</h2><div class="sub">LAN speed test server</div></div>'+icon('server')+'</div><div class="panel-body">'+serverView(s?.server,f,s?.addresses)+'</div></section></div>';
 }
 const runKind=run?.kind==='lan'?'LAN':'Internet';
 const results='<section class="panel mt speed-results"><div class="panel-head"><div><h2>'+(run?esc(runKind)+' result':'Result')+'</h2></div>'+(run?.result&&!running&&run.status==='completed'?'<button class="btn small" data-speed-action="copy">'+icon('copy')+'Copy result</button>':'')+'</div><div class="panel-body">'+resultView(run)+'</div></section>';
 const history='<section class="panel mt"><div class="panel-head"><div><h2>History</h2><div class="sub">This session only</div></div>'+(s?.history?.length?'<button class="btn small ghost" data-speed-action="clear"'+(model.busy?' disabled':'')+'>'+icon('trash')+'Clear</button>':'')+'</div><div class="panel-body">'+historyView(s?.history)+'</div></section>';
 const error=model.error?'<div class="notice bad mb" role="alert">'+icon('alert')+'<span>'+esc(model.error)+'</span></div>':'';
 const html=error+tabs+setup+results+history;
 if(root.__speedHTML===html)return;
 // Keep typed text and focus across the live redraws of a running test.
 const typed={};for(const el of root.querySelectorAll('input'))typed[el.id]=el.type==='checkbox'?el.checked:el.value;
 const hadForm=root.__speedMode===model.mode;
 root.innerHTML=html;root.__speedHTML=html;root.__speedMode=model.mode;
 if(hadForm)for(const [id,v] of Object.entries(typed)){const el=root.querySelector('#'+id);if(!el)continue;if(el.type==='checkbox')el.checked=v;else el.value=v;}
 if(active){const el=root.querySelector('#'+active);if(el&&!el.disabled)el.focus();}
}
function estimate(f){const mb=100/8*f.seconds*((f.download?1:0)+(f.upload?1:0));return mb>=1000?(mb/1000).toFixed(1)+' GB':Math.round(mb)+' MB';}

function render(){
 model.mode=prefs().mode;
 const content=document.getElementById('pageContent');if(!content)return;
 content.innerHTML='<div id="speedTestRoot" class="speed-test"></div>';
 paint();
 poll(true);
}
function onClick(e){
 const root=body();if(!root||!root.contains(e.target))return;
 const mode=e.target.closest('[data-speed-mode]');
 if(mode&&!mode.disabled){model.mode=mode.dataset.speedMode;keep({...readForm(),mode:model.mode});paint();return;}
 const button=e.target.closest('[data-speed-action]');if(!button||button.disabled)return;
 const action=button.dataset.speedAction;
 if(action==='start')start();
 else if(action==='stop')act('/speed-test/stop');
 else if(action==='server-start'){const f=readForm();if(!(f.serverPort>=1&&f.serverPort<=65535)){toast('Choose a port from 1 to 65535.','error');return;}keep(f);act('/speed-test/server/start',{port:f.serverPort},'LAN speed test server started.');}
 else if(action==='server-stop')act('/speed-test/server/stop',{},'LAN speed test server stopped.');
 else if(action==='clear')act('/speed-test/history/clear');
 else if(action==='copy'){const r=model.status?.run?.result;if(!r)return;navigator.clipboard?.writeText(summaryText(r)).then(()=>toast('Result copied.','success'),()=>toast('The result could not be copied.','error'));}
}
function onChange(e){
 const root=body();if(!root||!root.contains(e.target)||!e.target.id?.startsWith('speed'))return;
 if(e.target.id==='speedLanCode'){model.lanCode=e.target.value.replace(/\D/g,'').slice(0,6);if(e.target.value!==model.lanCode)e.target.value=model.lanCode;return;}
 // No redraw here: a redraw between a field's change and a click on a
 // button would replace the button under the pointer.
 const f=readForm();keep(f);
 const est=root.querySelector('[data-speed-estimate]');if(est)est.textContent=estimate(f);
}
function onKey(e){
 const root=body();if(!root||e.key!=='Enter'||!root.contains(e.target)||e.target.tagName!=='INPUT'||e.target.type==='checkbox')return;
 if(model.status?.run?.status==='running')return;
 e.preventDefault();
 if(e.target.id==='speedServerPort')root.querySelector('[data-speed-action="server-start"]')?.click();
 else start();
}
document.addEventListener('click',onClick);
document.addEventListener('change',onChange);
document.addEventListener('input',e=>{if(e.target?.id==='speedLanCode')onChange(e);});
document.addEventListener('keydown',onKey);
root.NetworkToolkitSpeedTest=Object.freeze({render,refresh:()=>poll(true),mergePreferences,model,summaryText,format:{mbps,ms}});
})(window);
