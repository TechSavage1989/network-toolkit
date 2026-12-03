'use strict';
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict'),{test}=require('node:test');
const source=fs.readFileSync(require.resolve('../web/assets/app-interaction.js'),'utf8');

function harness(){
 const listeners=[];
 const add=scope=>(type,listener,options)=>listeners.push({scope,type,listener,options});
 vm.runInNewContext(source,{document:{addEventListener:add('document')},window:{addEventListener:add('window')}});
 return listeners;
}

test('browser context menus are cancelled for chrome, editable fields and output without consuming app handlers',()=>{
 const listeners=harness().filter(item=>item.type==='contextmenu');
 assert.equal(listeners.length,1);assert.equal(listeners[0].options.capture,true);
 for(const tag of ['BUTTON','INPUT','TEXTAREA','DIV','TD']){
  const event=new Event('contextmenu',{cancelable:true,bubbles:true});
  Object.defineProperty(event,'target',{value:{tagName:tag}});
  event.stopPropagation=()=>assert.fail('App handlers must still receive '+tag+' contextmenu');
  event.stopImmediatePropagation=event.stopPropagation;
  listeners[0].listener(event);
  assert.equal(event.defaultPrevented,true,tag);
  let opened=false;
  const appHandler=received=>{assert.equal(received,event);opened=true;};
  appHandler(event);assert.equal(opened,true);
 }
});

test('already handled and keyboard-origin context menus remain cancelled without changing their target',()=>{
 const {listener}=harness().find(item=>item.type==='contextmenu'),target={tagName:'TEXTAREA'},event=new Event('contextmenu',{cancelable:true});
 Object.defineProperties(event,{target:{value:target},clientX:{value:0},clientY:{value:0}});
 event.preventDefault();listener(event);
 assert.equal(event.defaultPrevented,true);assert.equal(event.target,target);assert.equal(event.clientX,0);assert.equal(event.clientY,0);
});

test('the shared guard leaves native edit, selection, clipboard and keyboard events unregistered',()=>{
 const listeners=harness(),types=listeners.map(item=>item.type);
 for(const type of ['keydown','keyup','mousedown','mouseup','pointerup','selectstart','selectionchange','copy','cut','paste','beforeinput','input'])assert(!types.includes(type),type);
 // The stray-click guard only observes presses: passive, so it can never cancel a selection or a drag.
 for(const item of listeners.filter(item=>item.type.startsWith('pointer'))){assert.equal(item.options.passive,true,item.type);assert.equal(item.options.capture,true,item.type);}
 assert.deepEqual(listeners.map(item=>item.scope+':'+item.type).sort(),['document:contextmenu','document:pointercancel','document:pointerdown','window:click']);
});

function strayHarness(){
 const listeners=harness(),on=type=>listeners.find(item=>item.type===type).listener;
 const node=(name,parent,attrs={})=>{const n={name,parent,attrs,contains(other){for(let x=other;x;x=x.parent)if(x===this)return true;return false;},closest(selector){for(let x=this;x;x=x.parent)if(selector.split(',').some(s=>x.matches(s)))return x;return null;},matches(s){return s===name||(s.startsWith('[role=')&&s==='[role="'+attrs.role+'"]');}};return n;};
 const click=(target,x=0,y=0,extra={})=>{let stopped=false;const event={target,clientX:x,clientY:y,detail:1,button:0,...extra,preventDefault(){},stopImmediatePropagation(){stopped=true;}};on('click')(event);return stopped;};
 const down=(target,x=0,y=0)=>on('pointerdown')({target,clientX:x,clientY:y,isPrimary:true});
 return {node,click,down};
}

test('a press inside a dialog released on its backdrop never reaches the backdrop',()=>{
 const {node,click,down}=strayHarness();
 const backdrop=node('div',null),dialog=node('section',backdrop),input=node('input',dialog),text=node('p',dialog),button=node('button',dialog),icon=node('svg',button);
 down(input,10,10);assert.equal(click(backdrop,400,10),true,'field drag');
 down(text,10,10);assert.equal(click(backdrop,400,10),true,'text drag');
 down(icon,10,10);assert.equal(click(backdrop,400,10),true,'button press released outside');
 down(icon,10,10);assert.equal(click(button,12,11),false,'a button still clicks when the press stays on it');
 down(backdrop,1,1);assert.equal(click(backdrop,2,2),false,'a real backdrop click');
 down(input,10,10);assert.equal(click(backdrop,400,10,{detail:0}),false,'keyboard or scripted clicks are never dropped');
 assert.equal(click(backdrop,1,1),false,'a click without a recorded press');
});

test('all app window modes receive the common interaction assets once',()=>{
 const html=fs.readFileSync(require.resolve('../web/index.html'),'utf8');
 assert.equal((html.match(/href="assets\/app-interaction\.css"/g)||[]).length,1);
 assert.equal((html.match(/src="assets\/app-interaction\.js"/g)||[]).length,1);
 assert(html.indexOf('assets/app-interaction.js')<html.indexOf('assets/editor-context-menu.js'),'The guard is present before app menus initialize');
});
