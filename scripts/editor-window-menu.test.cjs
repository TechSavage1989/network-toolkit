'use strict';
const fs=require('node:fs'),vm=require('node:vm'),{test}=require('node:test'),assert=require('node:assert/strict');
const {document:makeDocument,Element}=require('./terminal-dom-fixture.cjs');
Element.prototype.after=function(node){const parent=this.parentElement;node.remove();node.parentElement=parent;parent.children.splice(parent.children.indexOf(this)+1,0,node);};
Element.prototype.replaceChildren=function(...children){this.children=[];this.append(...children);};
Object.defineProperty(Element.prototype,'options',{get(){return this.children;}});
Element.prototype.focus=function(){let top=this;while(top.parentElement)top=top.parentElement;top.activeElement=this;};
const source=fs.readFileSync(require.resolve('../web/assets/editor-windows.js'),'utf8');
function fixture(beforePoll,options={}){
 const document=makeDocument('<div class="nt-editor-window"><div class="nt-editor-toolbar"><button data-ed="compare">Compare documents</button></div></div>');
 const calls=[],docs=[{uid:'11111111-1111-4111-8111-111111111111',content:'synthetic retained draft',dirty:true}],events=[];let transfer='',viewName='Other window';
 const ctx={document,console,Uint8Array,AbortController,crypto:require('node:crypto').webcrypto,setTimeout:options.timers?setTimeout:()=>1,clearTimeout:options.timers?clearTimeout:()=>{}};vm.createContext(ctx);vm.runInContext(source,ctx);
 const adapter={documents:()=>docs,active:()=>docs[0]?.uid,canTransfer:()=>'',snapshot(ids){events.push('freeze');docs[0].frozen=true;return {documents:docs.map(d=>({...d})),active:docs[0].uid};},rollback(){docs[0].frozen=false;events.push('rollback');},release(){events.push('release');docs.splice(0);}};
 const controller=ctx.NetworkToolkitEditorWindows;controller.configure({adapter,available:()=>true,request:async(path,method,body)=>{calls.push({path,method,body});if(path.endsWith('/transfers')){transfer=body.id;if(options.beforeTransfer)await options.beforeTransfer();return {id:transfer,state:'offered'};}if(path.endsWith('/cancel'))return {id:transfer,state:'cancelled'};if(beforePoll)await beforePoll();return {available:true,ownerInstanceId:'engine',self:options.self||'',owned:{},incoming:[],outgoing:transfer?[{id:transfer,state:'offered'}]:[],views:[{id:'other',name:viewName,state:'ready'}]};}});
 return {document,controller,calls,docs,events,adapter,setName:v=>viewName=v,button:()=>document.querySelector('[data-editor-window-toggle]'),box:()=>document.querySelector('[data-editor-window-controls]')};
}
test('compact window action adds no row and opens a keyboard dialog without transfer side effects',async()=>{
 const f=fixture();await f.controller.poll();const button=f.button(),box=f.box();assert.equal(button.parentElement.className,'nt-editor-toolbar');assert.equal(button.parentElement.children[button.parentElement.children.indexOf(button)-1].dataset.editorWindowDetach,'','move access must remain beside the direct detach action');assert.equal(box.hidden,true);assert.equal(button.getAttribute('aria-expanded'),'false');assert.equal(box.getAttribute('role'),'dialog');assert.equal(box.getAttribute('aria-modal'),'true');assert.equal(f.calls.filter(x=>x.method==='POST').length,0);
 button.emit('click',button);assert.equal(box.hidden,false);assert.equal(button.getAttribute('aria-expanded'),'true');assert.equal(f.document.activeElement,box.querySelector('select'));assert.equal(f.calls.filter(x=>x.method==='POST').length,0);
 const firstOption=box.querySelector('select').children[0];await f.controller.poll();assert.equal(box.querySelector('select').children[0],firstOption,'unchanged polling must not rebuild the live destination chooser');
 box.emit('keydown',box.querySelector('select'),{key:'Escape'});assert.equal(box.hidden,true);assert.equal(f.document.activeElement,button);assert.equal(f.docs[0].content,'synthetic retained draft');f.controller.stop();
});
test('move and cancellation stay reachable through the compact dialog and retain original ownership rules',async()=>{
 const f=fixture();await f.controller.poll();const box=f.box();f.button().emit('click',f.button());box.querySelector('select').value='other';box.emit('click',box.querySelector('[data-editor-window-move="tab"]'));await new Promise(resolve=>setImmediate(resolve));assert.equal(box.hidden,true);assert.equal(f.docs[0].frozen,true);assert.equal(f.controller.state.outgoing,1);assert.equal(f.calls.find(x=>x.path.endsWith('/transfers')).body.destination,'other');assert.match(f.button().getAttribute('aria-label'),/protected/);assert.equal(f.button().querySelector('[data-editor-window-indicator]').textContent,'…');assert.equal(f.button().querySelector('[data-editor-window-label]').textContent,'Move pending · details');
 f.button().emit('click',f.button());assert.equal(box.hidden,false);const cancel=box.querySelector('[data-editor-window-cancel]');assert.equal(cancel.hidden,false);box.emit('click',cancel);await new Promise(resolve=>setImmediate(resolve));assert.equal(box.hidden,true);assert.equal(f.controller.state.outgoing,0);assert.equal(f.docs[0].frozen,false);assert.equal(f.docs[0].content,'synthetic retained draft');assert.deepEqual(f.events,['freeze','rollback']);f.controller.stop();
});
test('menu Escape and close restore focus; Tab stays inside enabled visible controls',async()=>{
 const f=fixture();await f.controller.poll();const box=f.box();f.button().emit('click',f.button());const select=box.querySelector('select');f.document.activeElement=select;let prevented=false;box.emit('keydown',select,{key:'Tab',preventDefault(){prevented=true;}});assert(prevented);assert.equal(f.document.activeElement,box.querySelector('[data-editor-window-move="tab"]'));
 box.emit('click',box.querySelector('[data-editor-window-dismiss]'));assert.equal(box.hidden,true);assert.equal(f.document.activeElement,f.button());assert.equal(f.calls.filter(c=>c.method==='POST').length,0);f.controller.stop();
});

test('an actionable move rejection stays visibly discoverable without relying on a tooltip',async()=>{
 const f=fixture();await f.controller.poll();f.adapter.canTransfer=()=> 'This document cannot move without losing its existing file access.';f.button().emit('click',f.button());f.box().emit('click',f.box().querySelector('[data-editor-window-move="tab"]'));await new Promise(resolve=>setImmediate(resolve));assert.equal(f.box().hidden,true);assert.equal(f.button().querySelector('[data-editor-window-label]').textContent,'Window needs attention');f.button().emit('click',f.button());assert.match(f.box().querySelector('[data-editor-window-message]').textContent,/cannot move/);assert.equal(f.events.length,0);assert.equal(f.docs[0].content,'synthetic retained draft');f.controller.stop();
});


test('direct detach uses the same protected all-document move without a menu',async()=>{
 const f=fixture();await f.controller.poll();const detach=f.document.querySelector('[data-editor-window-detach]');assert.equal(detach.getAttribute('aria-label'),'Detach editor');assert.equal(detach.parentElement.className,'nt-editor-toolbar');assert.equal(detach.parentElement.children[detach.parentElement.children.indexOf(detach)-1].dataset.ed,'compare');detach.emit('click',detach);await new Promise(resolve=>setImmediate(resolve));const sent=f.calls.filter(x=>x.path.endsWith('/transfers'));assert.equal(sent.length,1);assert.equal(sent[0].body.destination,'new');assert.equal(sent[0].body.batch.documents.length,1);assert(f.docs[0].frozen);assert.equal(f.box().hidden,true);assert.equal(detach.disabled,true);await f.controller.cancel();assert.equal(f.docs[0].frozen,false);f.controller.stop();
});
test('empty direct detach creates one blank draft and concurrent clicks cannot create competing copies',async()=>{
 const f=fixture();f.docs.splice(0);await f.controller.poll();let resolve,created=0;f.adapter.createBlankDocument=()=>{created++;return new Promise(r=>{resolve=r;});};const first=f.controller.detachEditor();assert(f.controller.state.detaching);await assert.rejects(f.controller.detachEditor(),/pending editor/);assert.equal(created,1);await f.controller.poll();assert.equal(f.calls.filter(c=>c.path.endsWith('/transfers')).length,0);const draft={uid:'22222222-2222-4222-8222-222222222222',content:'',dirty:false};f.docs.push(draft);resolve(draft);await first;assert.equal(f.calls.filter(c=>c.path.endsWith('/transfers')).length,1);assert(draft.frozen);await f.controller.cancel();assert.equal(draft.frozen,false);assert.equal(draft.content,'');assert.equal(f.docs.length,1);f.controller.stop();
});
test('empty detach failure keeps a newly edited draft and protected operations refuse before creating anything',async()=>{
 const f=fixture();f.docs.splice(0);await f.controller.poll();const draft={uid:'33333333-3333-4333-8333-333333333333',content:'new synthetic edit',dirty:true};f.adapter.createBlankDocument=async()=>{f.docs.push(draft);return draft;};f.adapter.canTransfer=()=> 'Synthetic launch cannot proceed';await assert.rejects(f.controller.detachEditor(),/cannot proceed/);assert.equal(f.docs[0],draft);assert.equal(draft.content,'new synthetic edit');assert.equal(f.calls.filter(c=>c.path.endsWith('/transfers')).length,0);draft.saving=true;await assert.rejects(f.controller.detachEditor(),/pending editor/);assert.equal(f.docs.length,1);f.controller.stop();
});

test('document model changes update direct-detach label synchronously without a transport call',async()=>{const f=fixture();await f.controller.poll();const button=f.document.querySelector('[data-editor-window-detach]'),kept=f.docs[0],calls=f.calls.length;assert.equal(button.getAttribute('aria-label'),'Detach editor');f.docs.splice(0);f.controller.notifyChanged();assert.equal(button.getAttribute('aria-label'),'Open separately');assert.equal(f.calls.length,calls);f.docs.push(kept);f.controller.notifyChanged();assert.equal(button.getAttribute('aria-label'),'Detach editor');assert.equal(f.calls.length,calls);assert.equal(f.docs[0],kept);assert.deepEqual(f.events,[]);f.controller.stop();});


test('Detach stays enabled during an ownership poll and a click waits for it',async()=>{
 let finish;
 const gate=new Promise(resolve=>{finish=resolve;});
 const f=fixture(()=>gate);
 const polling=f.controller.poll();
 const detach=f.document.querySelector('[data-editor-window-detach]');
 assert.equal(detach.disabled,false);
 const moving=f.controller.detachEditor();
 assert.equal(detach.disabled,true);
 assert.equal(f.calls.filter(call=>call.path.endsWith('/transfers')).length,0);
 finish();
 await Promise.all([polling,moving]);
 assert.equal(f.calls.filter(call=>call.path.endsWith('/transfers')).length,1);
 assert.equal(f.docs[0].frozen,true);
 f.controller.stop();
});

// While a move is pending the ownership poll runs every 100 ms. A Cancel that
// arrives during a poll (or during the move's own request) waits for it and
// then cancels; it is never dropped, so no tab stays frozen after Cancel.
test('Cancel during an ownership poll waits for the poll and still cancels the move',async()=>{
 let hold=false,finish=()=>{};
 const f=fixture(()=>hold?new Promise(resolve=>{finish=resolve;}):undefined);
 await f.controller.poll();
 await f.controller.move([f.docs[0].uid],'other');
 assert.equal(f.controller.state.outgoing,1);assert.equal(f.docs[0].frozen,true);
 hold=true;const polling=f.controller.poll();
 assert.equal(f.controller.state.running,true,'the poll is running');
 const cancelling=f.controller.cancel();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(f.calls.filter(c=>c.path.endsWith('/cancel')).length,0,'nothing is sent while the poll runs');
 hold=false;finish();await polling;await cancelling;
 assert.equal(f.calls.filter(c=>c.path.endsWith('/cancel')).length,1,'the cancel was sent once the poll finished');
 assert.equal(f.controller.state.outgoing,0);assert.equal(f.docs[0].frozen,false);assert.equal(f.docs[0].content,'synthetic retained draft');
 f.controller.stop();
});

// The move's own request runs with the same flag: a Cancel right after Move
// (the tab menu, or a test that sees the pending move at once) waits for the
// request to answer and then cancels.
test('Cancel while the move request is still unanswered waits for it and still cancels the move',async()=>{
 let answer=()=>{};
 const f=fixture(undefined,{timers:true,beforeTransfer:()=>new Promise(resolve=>{answer=resolve;})});
 await f.controller.poll();
 const moving=f.controller.move([f.docs[0].uid],'other');
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(f.controller.state.outgoing,1);assert.equal(f.controller.state.running,true,'the move request is unanswered');
 const cancelling=f.controller.cancel();
 await new Promise(resolve=>setTimeout(resolve,120));
 assert.equal(f.calls.filter(c=>c.path.endsWith('/cancel')).length,0,'nothing is sent before the move is answered');
 answer();await moving;await cancelling;
 assert.equal(f.calls.filter(c=>c.path.endsWith('/cancel')).length,1);
 assert.equal(f.controller.state.outgoing,0);assert.equal(f.docs[0].frozen,false);
 f.controller.stop();
});

// A detached window's close (WM_CLOSE) can arrive while its routine ownership
// poll runs. It waits for that poll and then returns the documents to the main
// window; it must not be refused with nothing moved (CI flake of
// TestNativeEditorTransferInstalledWebView2: "never recorded pending transfer").
test('closing a detached window during an ownership poll waits and returns its documents',async()=>{
 let hold=false,finish=()=>{};
 const f=fixture(()=>hold?new Promise(resolve=>{finish=resolve;}):undefined,{self:'child'});
 await f.controller.poll();
 hold=true;const polling=f.controller.poll();
 assert.equal(f.controller.state.running,true,'the poll is running');
 const closing=f.controller.beforeClose();
 await new Promise(resolve=>setImmediate(resolve));
 assert.equal(f.calls.filter(c=>c.path.endsWith('/transfers')).length,0,'nothing moves while the poll runs');
 hold=false;finish();await polling;
 assert.equal(await closing,false,'the window stays open until the return is acknowledged');
 const sent=f.calls.filter(c=>c.path.endsWith('/transfers'));
 assert.equal(sent.length,1,'the close started the return');assert.equal(sent[0].body.destination,'main');
 assert.equal(f.docs[0].frozen,true);assert.equal(f.docs[0].content,'synthetic retained draft');
 await f.controller.cancel();assert.equal(f.docs[0].frozen,false);
 f.controller.stop();
});
