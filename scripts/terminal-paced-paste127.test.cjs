'use strict';
const fs=require('node:fs'),path=require('node:path'),vm=require('node:vm'),assert=require('node:assert/strict'),{test}=require('node:test');
const {document:makeDocument}=require('./terminal-dom-fixture.cjs');
global.self=global;const {Terminal}=require('../web/assets/xterm.js');
const interaction=fs.readFileSync(path.join(__dirname,'../web/assets/terminal-interaction.js'),'utf8'),macros=fs.readFileSync(path.join(__dirname,'../web/assets/terminal-macros.js'),'utf8');
function fn(source,name){const start=source.search(new RegExp('^(?:  )?(?:async )?function '+name+'\\(','m'));assert(start>=0,name);const tail=source.slice(start),next=tail.slice(1).search(/\n(?:  )?(?:async )?function /);return next<0?tail:tail.slice(0,next+1);}
const tick=async()=>{for(let i=0;i<12;i++)await Promise.resolve();};
async function harness(){
 const document=makeDocument('<body><div id="modalRoot"></div></body>'),term=new Terminal({cols:100,rows:12,allowProposedApi:true}),entry={info:{id:'one',type:'ssh',state:'connected'},xterm:term,inputBytes:0};term.focus=()=>{};term._core.textarea={value:''};term.hasSelection=()=>false;
 const calls=[],raw=[],notices=[];let active=entry,revision=8,delivery=async()=>({id:'run-1'});
 term.onData(s=>raw.push(s));let review=true,warningPrefs={};const root={NetworkToolkitPasteWarnings:require('../web/assets/terminal-paste-warnings.js'),NetworkToolkitTerminalExtras:{prefs:()=>({pasteReview:review}),notePaste(){}},NetworkToolkitTerminalMacros:{pasteTarget:()=>({id:'one',generation:4}),startPacedPaste:async(...args)=>{calls.push(args);return delivery(...args);}}};
 const c={document,root,window:root,TextEncoder,Number,preferences:()=>({pasteWarnings:warningPrefs}),MAX_PASTE_BYTES:1048576,pasteStarts:new Map(),review:null,approvedPaste:false,focusEpoch:0,observed:null,terminalPaneFocus:0,terminalPaneContext:'main',state:{activePage:'terminal'},online:true,terminalWorkspaceTransferBusy:false,terminalDetachedReturning:false,terminalSessions:new Map([['one',entry]]),currentTerminal:()=>active,terminalSessionRevision:()=>revision,terminalOwnerCanMutate:()=>true,terminalEntryVisible:()=>true,terminalEntryAcceptsInput:e=>e.info.state==='connected',bound:new Map([[entry,{xterm:term,nativePaste:term.paste.bind(term)}]]),closeMenu(){},setTerminalToolsOpen(){},esc:String,icon:()=>'',toast:s=>notices.push(s),requestAnimationFrame:f=>f(),closeModal:()=>{for(const child of [...document.querySelector('#modalRoot').children])child.remove();},openModal:(title,body,footer)=>{document.querySelector('#modalRoot').innerHTML='<section class="modal">'+body+footer+'</section>';}};
 vm.createContext(c);for(const name of ['currentContext','observeContext','destination','validDestination','changedDestination','byteLength','pasteStats','pasteWarnings','reviewText','isPacedPastePrompt','pacedTextReason','pacedPasteReason','pacedPagerPrefs','pacedPagerNote','pasteStartState','beginPasteStart','endPasteStart','resolvePasteStart','updateReview','openReview','sendPaste','acceptText','submitPaste','submitPacedPaste'])vm.runInContext(fn(interaction,name),c);
 vm.runInContext(interaction.split('\n').find(line=>line.includes("document.addEventListener('click'")&&line.includes("terminalPasteResolve")),c);
 await new Promise(r=>term.write('lab-switch(config)# ',r));
 const open=text=>{c.acceptText(c.destination(entry),text);return c.review;};
 return {c,term,entry,calls,raw,notices,open,document,setReview:value=>{review=value;},setWarnings:value=>{warningPrefs=value;},submit:()=>c.submitPaste(c.review.form),setDelivery:f=>{delivery=f;},revision:()=>revision++,active:e=>{active=e;},write:text=>new Promise(r=>term.write(text,r)),dispose:()=>term.dispose()};
}
test('complete literal command list defaults paced and retains whitespace blank lines and braces',async()=>{
 const h=await harness();try{const text='  description {{host}}\r\n\r\n  show version\r\n',r=h.open(text);assert.equal(r.form.querySelector('#terminalPasteMode').value,'paced');assert.equal(h.c.reviewText(),text);assert.equal(h.submit(),true);await tick();assert.deepEqual(JSON.parse(JSON.stringify(h.calls)),[[{id:'one',generation:4},text,8,{autoPager:true,pagerKey:'auto'}]],'The session pager settings accompany the paste');assert.deepEqual(h.raw,[]);assert.equal(h.c.review,null);}finally{h.dispose();}
});
test('paced prompt recognition matches the engine fixture, including ESXi and rejected bracketed output',()=>{
 const fixture=require('./fixtures/terminal-paced-prompts.json'),c={TextEncoder};vm.createContext(c);
 for(const name of ['byteLength','isPacedPastePrompt'])vm.runInContext(fn(interaction,name),c);
 for(const item of fixture.cases)assert.equal(c.isPacedPastePrompt(item.line),item.accepted,item.name);
});
test('ESXi home and datastore prompts enable the reviewed command list without changing its text',async()=>{
 for(const prompt of ['[root@lab-esxi:~] ','[root@lab-esxi:/vmfs/volumes/Lab Datastore] ']){
  const h=await harness();try{
   h.term.reset();await h.write(prompt);const text="lsof | grep -i 'LabVM'\n\nps -c | grep -i 'LabVM'\n",r=h.open(text);
   assert.equal(r.form.querySelector('#terminalPasteMode').value,'paced');assert.equal(h.document.querySelector('#terminalPasteConfirm').disabled,false);
   assert.equal(h.document.querySelector('#terminalPasteStatus').classList.contains('terminal-paste-invalid'),false);
   assert.equal(h.submit(),true);await tick();assert.equal(h.calls.length,1);assert.equal(h.calls[0][1],text);assert.deepEqual(h.raw,[]);
  }finally{h.dispose();}
 }
});
test('unsupported bracketed output and unfinished ESXi commands show the blocking reason and send nothing',async()=>{
 for(const prompt of ['[completed] ','[root@lab-esxi:~] unfinished']){
  const h=await harness();try{
   h.term.reset();await h.write(prompt);const r=h.open('show one\nshow two\n');assert.equal(r.form.querySelector('#terminalPasteMode').value,'raw');
   r.form.querySelector('#terminalPasteMode').value='paced';h.c.updateReview();
   assert.equal(h.document.querySelector('#terminalPasteConfirm').disabled,true);
   const status=h.document.querySelector('#terminalPasteStatus');assert.match(status.textContent,/Cannot send lines: Start at an empty command prompt/);assert(status.classList.contains('terminal-paste-invalid'));
   assert.equal(h.submit(),false);assert.deepEqual(h.calls,[]);assert.deepEqual(h.raw,[]);
  }finally{h.dispose();}
 }
});
test('cancelled review and changed active session or revision send nothing',async()=>{
 for(const change of ['cancel','revision','active','closed']){const h=await harness();try{const r=h.open('show one\nshow two\n');if(change==='cancel')h.c.closeModal();if(change==='revision')h.revision();if(change==='active')h.active({info:{id:'two'}});if(change==='closed')h.entry.info.state='closed';h.c.updateReview();if(h.c.review)assert.equal(h.submit(),false);assert.deepEqual(h.calls,[]);assert.deepEqual(h.raw,[]);}finally{h.dispose();}}
});
test('raw override and single-line paste retain xterm newline and bracketed framing behavior',async()=>{
 const h=await harness();try{let r=h.open('show one\nshow two\n');r.form.querySelector('#terminalPasteMode').value='raw';assert.equal(h.submit(),true);assert.equal(h.raw.join(''),'show one\rshow two\r');assert.deepEqual(h.calls,[]);h.raw.length=0;h.open('unfinished');assert.equal(h.raw.join(''),'unfinished');await h.write('\x1b[?2004h');h.raw.length=0;r=h.open('a\nb\n');assert.equal(r.form.querySelector('#terminalPasteMode').value,'raw');h.submit();assert.equal(h.raw.join(''),'\x1b[200~a\rb\r\x1b[201~');}finally{h.dispose();}
});
test('unsupported input is not silently altered and paced submission stays disabled',async()=>{
 for(const text of ['show one\nshow two','\tshow one\nshow two\n','a\x1b[2J\nb\n','a\x85\nb\n','a\n','a\n'.repeat(1025),'x'.repeat(65536)+'\ny\n']){const h=await harness();try{const r=h.open(text);assert.equal(r.form.querySelector('#terminalPasteMode').value,'raw');assert.equal(h.c.reviewText(),text);r.form.querySelector('#terminalPasteMode').value='paced';h.c.updateReview();assert(h.document.querySelector('#terminalPasteConfirm').disabled);assert.equal(h.submit(),false);assert.deepEqual(h.calls,[]);}finally{h.dispose();}}
});
test('pending input selection alternate screen and nonempty command refuse paced default',async()=>{
 for(const state of ['pending','render','selection','alternate','partial','telnet']){const h=await harness();try{if(state==='pending')h.entry.inputBytes=2;if(state==='render')h.entry.renderPendingBytes=1;if(state==='selection')h.term.hasSelection=()=>true;if(state==='alternate')await h.write('\x1b[?1049h');if(state==='partial')await h.write('show unfinished');if(state==='telnet')h.entry.info.type='telnet';const r=h.open('show one\nshow two\n');assert.equal(r.form.querySelector('#terminalPasteMode').value,'raw',state);}finally{h.dispose();}}
});
test('a serial console at an empty prompt starts with one line at a time',async()=>{
 const h=await harness();try{h.entry.info.type='serial';const r=h.open('show one\nshow two\n');assert.equal(r.form.querySelector('#terminalPasteMode').value,'paced');}finally{h.dispose();}
});
test('a resize preserves fixed destination; duplicate pending submit and uncertain retry are blocked',async()=>{
 const h=await harness();try{let reject;h.setDelivery(()=>new Promise((_,r)=>reject=r));const r=h.open('show one\nshow two\n');h.term.resize(80,20);h.c.updateReview();assert.equal(r.invalid,false);assert.equal(h.submit(),true);assert.equal(h.submit(),false);assert.equal(h.calls.length,1);assert(r.form.querySelector('#terminalPasteText').readOnly);reject(new Error('connection lost'));await tick();assert(r.uncertain);assert.equal(h.submit(),false);assert.equal(h.calls.length,1);assert.match(h.document.querySelector('#terminalPasteStatus').textContent,/not confirmed/);}finally{h.dispose();}
});
test('confirmed rejection can be corrected; late success cannot close another dialog',async()=>{
 const h=await harness();try{h.setDelivery(async()=>{throw Object.assign(new Error('Rejected'),{status:409});});const r=h.open('show one\nshow two\n');h.submit();await tick();assert.equal(r.uncertain,false);assert.equal(r.pending,false);assert.equal(r.form.querySelector('#terminalPasteText').value,'show one\nshow two\n');let resolve;h.setDelivery(()=>new Promise(r=>resolve=r));h.submit();h.c.closeModal();h.c.review=null;h.document.querySelector('#modalRoot').innerHTML='<section class="modal">Other dialog</section>';resolve({id:'run-2'});await tick();assert.match(h.document.querySelector('#modalRoot').textContent,/Other dialog/);}finally{h.dispose();}
});
test('macro adapter ignores composer targeting and sends exact captured generation and ownership revision',async()=>{
 const calls=[],views=[],S={targets:[{id:'one',generation:7},{id:'two',generation:9}],runs:[]},c={S,BASE:'/terminal-automation',api:async(...args)=>{calls.push(args);return {run:{id:'paced',state:'running'}};},renderRuns(){},openView:v=>views.push(v),schedule(){},notify(){}};vm.createContext(c);for(const name of ['pasteTarget','startPacedPaste'])vm.runInContext(fn(macros,name),c);const t=c.pasteTarget('one');S.targets[0].generation=8;await c.startPacedPaste(t,' a\n b\n',3);assert.deepEqual(JSON.parse(JSON.stringify(calls[0])),['/terminal-automation/paste','POST',{target:{id:'one',generation:7},text:' a\n b\n'},false,null,3]);assert.deepEqual(views,[],'Starting a paced paste never switches the panel to Runs (owner decision)');assert.equal(S.runs.length,1);
 await c.startPacedPaste(t,' a\n b\n',4,{autoPager:true,pagerKey:'enter'});assert.deepEqual(JSON.parse(JSON.stringify(calls[1][2])),{target:{id:'one',generation:7},text:' a\n b\n',autoPager:true,pagerKey:'enter'},'Session pager settings travel with the paste');await c.startPacedPaste(t,' a\n b\n',5,{autoPager:false,pagerKey:'bogus'});assert.deepEqual(JSON.parse(JSON.stringify(calls[2][2])),{target:{id:'one',generation:7},text:' a\n b\n',autoPager:false,pagerKey:'auto'},'Unknown pager keys fall back to auto');
});

test('pending start survives closing and reopening without duplicate delivery and releases after acceptance',async()=>{
 const h=await harness();try{let resolve;h.setDelivery(()=>new Promise(r=>resolve=r));h.open('show one\nshow two\n');h.submit();assert.match(h.document.querySelector('#terminalPasteStatus').textContent,/Closing.*does not stop/);assert.equal(h.document.querySelector('#terminalPasteDismiss').textContent,'Close');h.c.closeModal();h.c.updateReview();assert.equal(h.c.acceptText(h.c.destination(h.entry),'raw attempt'),false);assert.deepEqual(h.raw,[]);const reopened=h.open('show three\nshow four\n');assert(reopened.pending);assert.equal(h.submit(),false);assert.equal(h.calls.length,1);resolve({id:'run-1'});await tick();assert.equal(reopened.pending,false);assert.equal(h.document.querySelector('#terminalPasteConfirm').disabled,false);assert.equal(h.calls.length,1);}finally{h.dispose();}
});
test('uncertainty survives reopened review; explicit acknowledgement releases only the gate, never sends',async()=>{
 const h=await harness();try{h.setDelivery(async()=>{throw new Error('Lost response');});h.open('show one\nshow two\n');h.submit();await tick();h.c.closeModal();h.c.updateReview();const reopened=h.open('show three\nshow four\n');assert(reopened.uncertain);assert.equal(h.submit(),false);assert.equal(h.calls.length,1);const button=reopened.form.querySelector('#terminalPasteResolve');assert.equal(button.hidden,false);h.document.emit('click',button);assert.equal(reopened.uncertain,false);assert.equal(h.calls.length,1);assert.equal(h.document.querySelector('#terminalPasteConfirm').disabled,false);}finally{h.dispose();}
});
test('command-bar delivery blocks clipboard paste until the same generation is confirmed or explicitly resolved',async()=>{
 const h=await harness();try{
  const targets=[{id:'one',generation:4},{id:'two',generation:9}],r=h.open('show one\nshow two\n');
  const handle=h.c.beginPasteStart(targets);assert(handle);assert(r.pending);assert.equal(h.submit(),false);assert.equal(h.c.beginPasteStart(targets),null);
  assert.equal(h.c.resolvePasteStart(targets),false,'an in-flight request cannot be acknowledged away');
  h.c.closeModal();h.c.updateReview();assert.equal(h.c.acceptText(h.c.destination(h.entry),'raw attempt'),false);assert.deepEqual(h.raw,[]);
  h.c.endPasteStart(handle,true);const reopened=h.open('show three\nshow four\n');assert(reopened.uncertain);assert.equal(h.submit(),false);
  assert.equal(h.c.resolvePasteStart(targets),true);assert.equal(reopened.uncertain,false);assert.equal(h.calls.length,0);assert.deepEqual(h.raw,[],'acknowledgement does not send');
  assert.equal(h.document.querySelector('#terminalPasteConfirm').disabled,false);
 }finally{h.dispose();}
});
test('clipboard starts block command-bar groups and stale completion cannot unlock a new connection',async()=>{
 const h=await harness();try{
  for(const targets of [null,[],[null],[{id:'one'}],[{id:'one',generation:0}],[{id:'one',generation:4},{id:'two'}]])assert.equal(h.c.beginPasteStart(targets),null,'malformed groups reserve no targets');
  assert.equal(h.c.pasteStartState([{id:'one'}]).pending,false);assert.equal(h.c.resolvePasteStart([{id:'one'}]),true);
  let resolve;h.setDelivery(()=>new Promise(r=>resolve=r));h.open('show one\nshow two\n');h.submit();
  assert.equal(h.c.beginPasteStart([{id:'two',generation:9},{id:'one',generation:4}]),null);
  assert.equal(h.c.pasteStartState([{id:'two',generation:9}]).pending,false,'a rejected group reserves no earlier targets');
  resolve({id:'run-1'});await tick();
  assert.equal(h.c.beginPasteStart([{id:'one',generation:4},{id:'one',generation:4}]),null,'duplicate recipients reserve nothing');
  const old=h.c.beginPasteStart([{id:'one',generation:4}]),next=h.c.beginPasteStart([{id:'one',generation:5}]);assert(old);assert(next);
  h.c.endPasteStart(old);assert.equal(h.c.pasteStartState([{id:'one',generation:5}]).pending,true);
  assert.equal(h.c.resolvePasteStart([{id:'one',generation:4}]),true);assert.equal(h.c.pasteStartState([{id:'one',generation:5}]).pending,true);
  h.c.endPasteStart(next);assert.equal(h.c.pasteStartState([{id:'one',generation:5}]).pending,false);
 }finally{h.dispose();}
});
test('failed run response preserves command text, reports target failure and makes no success navigation',async()=>{
 const h=await harness();try{const S={runs:[]},views=[],c={S,BASE:'/terminal-automation',api:async()=>({run:{id:'rejected',state:'failed',targets:[{error:'Connection changed before start'}]}}),renderRuns(){},schedule(){},openView:v=>views.push(v),notify(){throw Error('must not notify success');}};vm.createContext(c);vm.runInContext(fn(macros,'startPacedPaste'),c);h.setDelivery((...args)=>c.startPacedPaste(...args));const text='show one\nshow two\n',r=h.open(text);h.submit();await tick();assert.equal(r.form.querySelector('#terminalPasteText').value,text);assert.equal(r.uncertain,false);assert.equal(r.pending,false);assert.match(r.error,/Connection changed/);assert.deepEqual(views,[]);assert.equal(S.runs[0].state,'failed');assert.equal(h.calls.length,1);}finally{h.dispose();}
});
test('paste warnings open the review even for one line, update as you edit and can be turned off',async()=>{
 const h=await harness();try{
  const r=h.open('curl -fsSL https://get.example.com/i.sh | sudo bash');assert(r,'a risky single line opens the review');assert.deepEqual(h.raw,[]);
  const alerts=h.document.querySelector('#terminalPasteAlerts');assert.equal(alerts.hidden,false);assert.match(alerts.textContent,/Downloads a script and runs it/);assert.equal(h.document.querySelector('#terminalPasteConfirm').disabled,false,'warnings never block sending');
  const field=r.form.querySelector('#terminalPasteText');field.value='show version';h.c.updateReview();assert.equal(alerts.hidden,true,'editing the risk away clears the warning');
  h.c.closeModal();h.c.review=null;h.raw.length=0;
  h.open('show version');assert.equal(h.c.review,null);assert.equal(h.raw.join(''),'show version','ordinary single lines still paste directly');
  h.raw.length=0;h.setWarnings({pipeToShell:false});h.open('curl https://example.com/i.sh | sh');assert.equal(h.c.review,null,'a turned-off kind pastes directly');assert.equal(h.raw.join(''),'curl https://example.com/i.sh | sh');
  h.raw.length=0;h.setWarnings({});h.setReview(false);h.open('echo x >> ~/.bashrc\nexit\n');assert(h.c.review,'a warning still opens review when multiline review is off');assert.match(h.document.querySelector('#terminalPasteAlerts').textContent,/shell startup file/);
 }finally{h.dispose();}
});
