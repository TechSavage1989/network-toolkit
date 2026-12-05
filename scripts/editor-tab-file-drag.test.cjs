'use strict';
// Dragging a Text Editor tab's file icon out as a file (editor-drag.js,
// editor_tab_export.go): the page prepares a private copy, arms the native
// window's copy-only drag only while the button is held, and never moves,
// reorders or detaches the tab.
const test=require('node:test'),assert=require('node:assert/strict');
const {create}=require('../web/assets/editor-drag.js');
const flush=async(n=20)=>{for(let i=0;i<n;i++)await new Promise(resolve=>setImmediate(resolve));};

function fixture({states=['preparing','ready'],watch=['claimed','dragging','finished'],native=true}={}){
 globalThis.__networkToolkitNativeSession=native?'ab'.repeat(32):undefined;
 const calls=[],messages=[],listeners={};
 const node=(kind,extra={})=>({kind,style:{},dataset:{},draggable:true,isConnected:true,setAttribute(k,v){this[k]=v;},removeAttribute(k){delete this[k];},remove(){this.isConnected=false;},append(){},setPointerCapture(){calls.push(['capture',kind]);},hasPointerCapture:()=>false,releasePointerCapture(){},getBoundingClientRect:()=>({left:0,right:100,top:0,bottom:28,width:100,height:28}),...extra});
 const strip=node('strip',{querySelectorAll:()=>[tab]});
 const tab=node('tab');tab.dataset.edUid='a';
 tab.closest=selector=>selector==='[data-ed-uid]'?tab:selector==='[data-ed-tabs]'?strip:null;
 const icon=node('icon',{closest:selector=>selector==='[data-ed-tab-file]'?icon:tab.closest(selector)});
 const name=node('name',{closest:selector=>selector==='[data-ed-tab-file]'?null:tab.closest(selector)});
 const document={querySelector:()=>null,querySelectorAll:()=>[],createElement:()=>node('indicator'),body:{append(){}},addEventListener(type,callback){listeners[type]=callback;}};
 const doc={uid:'a',path:'C:/fixtures/router.cfg'};
 let status=[...states],after=[...watch];
 const editor={documents:new Map([['local:a',doc]]),canReorderDocuments:()=>'',reorderDocument:(...args)=>calls.push(['reorder',...args]),tabFileName:()=>'router.cfg',tabFileSource:async uid=>{calls.push(['source',uid]);return {name:'router.cfg',data:'aGVsbG8='};}};
 const api=async(path,method='GET',body)=>{
  calls.push([method,path,body?.action||'']);
  if(method==='GET'){const next=(body===undefined&&status.length?status.shift():after.shift())||'finished';return {state:next,message:''};}
  if(body.action==='document')return {id:'f'.repeat(32),state:'preparing'};
  if(body.action==='disarm')return {state:'ready'};
  return {state:'ready'};
 };
 const drag=create({document,editor:()=>editor,windows:()=>({state:{enabled:true,owned:{a:1}}}),api,message:m=>messages.push(m),setTimeout:fn=>{fn();return 0;}});
 const ev=(target,extra={})=>({target,button:0,buttons:1,isTrusted:true,isPrimary:true,pointerType:'mouse',pointerId:7,clientX:10,clientY:10,preventDefault(){this.prevented=true;},stopPropagation(){},...extra});
 return {drag,calls,messages,listeners,tab,icon,name,ev,setWatch:list=>{after=[...list];}};
}
const actions=calls=>calls.filter(c=>c[0]==='POST').map(c=>c[2]);

test('dragging the file icon prepares a copy, arms the native drag and reports the saved file',async()=>{
 const f=fixture();
 f.drag.begin(f.ev(f.icon));
 assert.equal(f.drag.state.file,true);assert.equal(f.tab.draggable,false,'no HTML tab drag starts alongside');
 f.drag.pointerMove(f.ev(f.icon,{clientX:40}));
 await flush();
 assert.deepEqual(actions(f.calls),['document','arm']);
 assert(f.calls.some(c=>c[0]==='source'&&c[1]==='a'));
 assert(!f.calls.some(c=>c[0]==='capture'),'the page never captures the pointer Windows takes over');
 assert(!f.calls.some(c=>c[0]==='reorder'));
 assert.match(f.messages.at(-1),/Saved a copy of router\.cfg/);
 assert.equal(f.drag.state.armed,false);assert.equal(f.tab.draggable,true);
});

test('releasing before Windows takes the drag saves nothing and removes the copy',async()=>{
 const f=fixture({states:['preparing','preparing','preparing']});
 f.drag.begin(f.ev(f.icon));f.drag.pointerMove(f.ev(f.icon,{clientX:40}));
 await flush(3);
 assert(actions(f.calls).includes('document'),'the copy was being prepared');
 f.drag.up(f.ev(f.icon,{buttons:0}));
 await flush();
 assert(!actions(f.calls).includes('arm'));
 assert(actions(f.calls).includes('cancel'));
 assert.equal(f.drag.state.armed,false);
});

test('a click on the file icon without moving sends nothing',async()=>{
 const f=fixture();
 f.drag.begin(f.ev(f.icon));f.drag.pointerMove(f.ev(f.icon,{clientX:12}));f.drag.up(f.ev(f.icon,{buttons:0}));
 await flush();
 assert.deepEqual(f.calls,[]);assert.equal(f.tab.draggable,true);
});

test('a drop nowhere that accepts files says nothing was saved; Escape before arming cancels',async()=>{
 const f=fixture({watch:['dragging','cancelled']});
 f.drag.begin(f.ev(f.icon));f.drag.pointerMove(f.ev(f.icon,{clientX:40}));await flush();
 assert.match(f.messages.at(-1),/No file was saved/);
 const g=fixture({states:['preparing','preparing']});
 g.drag.begin(g.ev(g.icon));g.drag.pointerMove(g.ev(g.icon,{clientX:40}));
 g.drag.escape({key:'Escape',preventDefault(){},stopImmediatePropagation(){}});await flush();
 assert(!actions(g.calls).includes('arm'));assert.equal(g.drag.state.armed,false);
});

test('the rest of the tab keeps its ordinary drag, and the icon does nothing outside the native window',()=>{
 const f=fixture();
 f.drag.begin(f.ev(f.name,{altKey:false}));
 assert.equal(f.drag.state.mode,'pointer');assert.equal(f.drag.state.file,false);
 const g=fixture({native:false});
 g.drag.begin(g.ev(g.icon,{altKey:false}));
 assert.equal(g.drag.state.file,false);
 delete globalThis.__networkToolkitNativeSession;
});
