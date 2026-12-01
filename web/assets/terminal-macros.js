(function(root){
'use strict';
// The runner lives in the app backend. This view never replays xterm protocol
// replies, changes a running job's targets, or owns a terminal's lifecycle.
const BASE='/terminal-automation';
const KEYS=['Enter','Tab','Escape','Ctrl+C','Ctrl+Z','Ctrl+D','Up','Down','Left','Right','Backspace'];
const KINDS={command:'Command + Enter',text:'Insert text',key:'Key',wait:'Wait for text / pattern',delay:'Delay',pause:'Pause for review'};
const BUILTINS=['host','username','session'];
const S={mounted:false,open:false,view:'library',composerExpanded:false,commandReview:null,composerRecovery:null,library:{macros:[],bindings:[],revision:''},targets:[],runs:[],runsEpoch:0,clearing:false,mode:'current',selected:new Set(),query:'',folder:'',loaded:false,libraryCheckedAt:0,polling:false,timer:null,editor:null,folderMove:null,preview:null,output:null,recording:null,last:new Map(),menu:null,menuReturn:null,disposed:false,startup:new Map()};
const pacedPending=new Set();
const $=(selector,scope=document)=>scope.querySelector(selector);
const $$=(selector,scope=document)=>Array.from(scope.querySelectorAll(selector));
const html=value=>typeof esc==='function'?esc(String(value??'')):String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const ico=name=>typeof icon==='function'?icon(name):'';
const model=()=>root.NetworkToolkitMacroModel;
const folderKit=()=>root.NetworkToolkitSessionFolders.withLimit(120);
const current=()=>typeof currentTerminal==='function'?currentTerminal():null;
const prefs=()=>typeof state!=='undefined'?state:{};
const notify=(message,type='')=>{if(typeof toast==='function')toast(message,type);};
const uid=prefix=>(prefix||'macro')+'-'+(root.crypto?.randomUUID?.()||Date.now().toString(36)+'-'+Math.random().toString(36).slice(2,10));
const clone=value=>JSON.parse(JSON.stringify(value));
const running=run=>['running','paused'].includes(run.state);
const targetName=t=>t.label||t.host||t.serialPort||t.id;
const button=(action,label,extra='',classes='btn small')=>'<button type="button" class="'+classes+'" data-macro-action="'+action+'" '+extra+'>'+label+'</button>';
const badge=text=>'<span class="macro-badge">'+html(text)+'</span>';
function call(path,method,body){if(typeof api!=='function')return Promise.reject(new Error('Terminal automation is unavailable.'));return api(BASE+path,method,body);}
function modal(title,body,footer='',wide=true){if(typeof openModal==='function')openModal(title,body,footer,wide);}
function close(){S.editor=null;S.folderMove=null;S.preview=null;S.output=null;S.commandReview=null;if(typeof closeModal==='function')closeModal();}
function error(message){const el=$('[data-macro-error]');if(el){el.textContent=message;el.classList.remove('hidden');}else notify(message,'error');}
function chosenTargets(){if(S.mode==='all')return S.targets.slice();if(S.mode==='selected')return S.targets.filter(t=>S.selected.has(t.id));const id=current()?.info?.id;return S.targets.filter(t=>t.id===id);}
function snapshotTargets(){return chosenTargets().map(t=>({...t}));}
function targetRefs(targets){return targets.map(t=>({id:t.id,generation:t.generation}));}
function prepareRunView(targets){const sessions=typeof terminalSessions!=='undefined'?terminalSessions:null;if(!sessions?.get)return;for(const target of targets){const entry=sessions.get(target.id);if(entry)root.NetworkToolkitTerminalExtras?.followCurrent?.(entry);}}
function targetsHTML(targets){return targets.length?targets.map(t=>'<span class="macro-target-name" title="'+html([t.type,t.host,t.username].filter(Boolean).join(' · '))+'">'+html(targetName(t))+'</span>').join(''):'<span class="muted">No connected terminals selected</span>';}
function sidebar(){return root.NetworkToolkitSessionSidebar;}
function sidebarOpen(){return sidebar()?.activeTab?.()==='macros'&&!$('#terminalSessionSidebar')?.classList.contains('is-collapsed');}
function mount(){
 if(S.disposed)S.disposed=false;
 const stage=$('#terminalStage'),tools=$('#terminalSessionToggle'),host=$('#terminalSidebarMacros');if(!stage||!host)return false;
 if(!$('#terminalMacroComposerToggle')){const el=document.createElement('button');el.id='terminalMacroComposerToggle';el.className='btn small ghost reveal-toggle';el.setAttribute('type','button');el.setAttribute('data-macro-action','toggle-composer');el.setAttribute('aria-controls','terminalMacroComposer');el.setAttribute('aria-expanded','true');el.setAttribute('title','Show or hide the command bar. Press again to hide it.');el.innerHTML=ico('terminal')+'Command bar';if(tools)tools.before(el);else ($('#terminalCommandBar .terminal-quick-tools')||$('#terminalCommandBar'))?.append(el);}
 if(!$('#terminalMacroActivity')){const el=document.createElement('button');el.id='terminalMacroActivity';el.className='btn small ghost macro-activity hidden';el.setAttribute('type','button');el.setAttribute('data-macro-action','activity');el.setAttribute('aria-live','polite');$('#terminalMacroComposerToggle').before(el);}
 if(!$('#terminalMacroComposer')){const el=document.createElement('section');el.id='terminalMacroComposer';el.className='terminal-macro-composer';el.setAttribute('aria-label','Send commands to terminals');el.innerHTML='<div class="macro-composer-scope"><label for="terminalMacroTargetMode">Send to</label><select id="terminalMacroTargetMode" data-macro-field="target-mode" title="Choose current, selected, or all connected terminals"><option value="current">Current terminal</option><option value="selected">Selected terminals</option><option value="all">All connected terminals</option></select></div><div class="macro-composer-recipients">'+button('choose-targets','View recipients','id="terminalMacroChooseTargets" aria-controls="terminalMacroTargetPicker" aria-expanded="false" title="Review terminal recipients"','btn small reveal-toggle')+'<span id="terminalMacroTargetCount" class="macro-recipient-count" aria-live="polite"></span></div>'+'<label class="sr-only" for="terminalMacroCommand">Command or text to send</label><textarea id="terminalMacroCommand" rows="1" spellcheck="false" placeholder="Enter a command to send to the chosen terminals" aria-describedby="terminalMacroSendHint"></textarea>'+button('insert','Insert only','title="Type one line into the chosen terminals without pressing Enter; this does not run the command"')+button('send','Run command','title="Send the command and press Enter in the chosen terminals (Ctrl+Enter)"','btn small primary')+button('expand-composer',ico('maximize'),'id="terminalMacroExpand" aria-label="Expand command input" aria-expanded="false" title="Expand command input for multiple lines"','iconbtn reveal-toggle')+'<span id="terminalMacroSendHint" class="sr-only">Insert only types without pressing Enter. Run command sends and executes each line. Ctrl+Enter runs from this input.</span><span id="terminalMacroSendResult" class="macro-send-result" role="status"></span><div id="terminalMacroTargetPicker" class="macro-target-picker hidden" role="dialog" aria-label="Terminal recipients"></div>';($('#terminalTabs')||stage).before(el);}
 if(!$('#terminalMacroPanel')){const el=document.createElement('section');el.id='terminalMacroPanel';el.className='terminal-macro-panel';el.setAttribute('aria-label','Macro library and runs');el.innerHTML='<div class="macro-panel-head"><div class="macro-panel-tabs" role="tablist" aria-label="Macros"><button type="button" role="tab" id="terminalMacroLibraryTab" data-macro-action="view-library" aria-controls="terminalMacroLibraryView">Library</button><button type="button" role="tab" id="terminalMacroRunsTab" data-macro-action="view-runs" aria-controls="terminalMacroRunsView">Runs</button></div></div><div id="terminalMacroRecording" class="macro-recording hidden" role="status"></div><div id="terminalMacroLibraryView" class="macro-sidebar-view" role="tabpanel" aria-labelledby="terminalMacroLibraryTab"><div class="macro-library-actions">'+button('new',ico('plus')+'New')+button('record','● Record','id="terminalMacroRecord"')+button('library-more','More','id="terminalMacroMore" aria-haspopup="menu" aria-expanded="false" aria-controls="terminalMacroMenu" title="Import macros or export the library"')+'</div><div id="terminalMacroPins" class="terminal-macro-pins hidden" aria-label="Pinned macros"></div><div class="macro-library-filters"><label class="sr-only" for="terminalMacroSearch">Search macros</label><input id="terminalMacroSearch" type="search" placeholder="Search macros…" data-macro-field="search"><label class="sr-only" for="terminalMacroFolder">Macro folder</label><select id="terminalMacroFolder" data-macro-field="folder"><option value="">All folders</option></select>'+button('refresh',ico('refresh'),'aria-label="Refresh macro library and runs" title="Refresh macro library and runs"','iconbtn')+'</div><div id="terminalMacroList" class="macro-library-list"></div></div><div id="terminalMacroRunsView" class="macro-sidebar-view hidden" role="tabpanel" aria-labelledby="terminalMacroRunsTab"><div class="macro-run-history-head"><span id="terminalMacroRunCount" class="muted" role="status"></span>'+button('clear-runs','Clear all','title="Clear finished runs and their captured output. Running and paused macros stay available." disabled')+'</div><p class="macro-run-heading muted" id="terminalMacroRunHint">Clear removes finished runs and their output. Stop an active run before clearing it.</p><div id="terminalMacroRuns" class="macro-runs" aria-live="polite"></div></div>';host.append(el);}else if($('#terminalMacroPanel').parentElement!==host)host.append($('#terminalMacroPanel'));
 if(!$('#terminalMacroRecentInput')){const el=document.createElement('div');el.id='terminalMacroRecentInput';el.className='macro-recent-input';el.innerHTML=[['save-command','Last command'],['save-paste','Last batch']].map(([action,label])=>button(action,label,'title="Save '+label.toLowerCase()+' as a macro"')).join('');$('#terminalMacroPins').before(el);}
 if(!$('#terminalMacroConfirmation')){const el=document.createElement('label');el.className='macro-confirmation-setting';el.setAttribute('for','terminalMacroConfirmation');el.title='Show terminal and command confirmation before running a macro. Required variable values are always requested.';el.innerHTML='<span>Confirm runs</span><select id="terminalMacroConfirmation" data-macro-field="confirmation" aria-describedby="terminalMacroConfirmationHint"><option value="always">On</option><option value="multiple">Multiple terminals only</option><option value="never">Off</option></select><span id="terminalMacroConfirmationHint" class="sr-only">Show terminal and command confirmation before running a macro. Required variable values are always requested.</span>';$('.macro-panel-head',$('#terminalMacroPanel')).append(el);}
 if(!S.mounted){document.addEventListener('click',onClick);document.addEventListener('change',onChange);document.addEventListener('input',onInputEvent);document.addEventListener('keydown',onKeyDown,true);document.addEventListener('contextmenu',onContextMenu);document.addEventListener('terminal-sidebar-tab-change',onSidebarChange);S.mounted=true;}
 render();if(!S.loaded&&!S.polling)refresh(true);else schedule();return true;
}
function sync(){if(!$('#terminalMacroComposer')){mount();return;}renderSidebarView();renderComposer();renderTargets();renderRecording();renderActivity();updateComposerReview();}
function toggle(force){const open=sidebarOpen(),want=force===undefined?!open:!!force;if(want){sidebar()?.activateTab?.('macros',{expand:true});sidebar()?.setCollapsed?.(false);}else if(sidebar()?.activeTab?.()==='macros')sidebar()?.setCollapsed?.(true);S.open=want;renderSidebarView();if(want&&!S.loaded)refresh(true);}
function openView(view){S.view=view;toggle(true);renderSidebarView();}
function onSidebarChange(event){S.open=event.detail?.tab==='macros'&&!event.detail?.collapsed;removeMenu();renderSidebarView();}
function renderSidebarView(){S.open=sidebarOpen();for(const [view,id] of [['library','Library'],['runs','Runs']]){$('#terminalMacro'+id+'View')?.classList.toggle('hidden',S.view!==view);const tab=$('#terminalMacro'+id+'Tab');tab?.setAttribute('aria-selected',String(S.view===view?'true':'false'));tab?.setAttribute('tabindex',S.view===view?'0':'-1');}const confirmation=$('#terminalMacroConfirmation');if(confirmation)confirmation.value=['always','multiple','never'].includes(prefs().terminalMacroConfirmation)?prefs().terminalMacroConfirmation:'always';}
function renderComposer(){const el=$('#terminalMacroComposer');if(!el)return;const visible=prefs().terminalComposerCollapsed!==true;el.classList.toggle('hidden',!visible);el.classList.toggle('is-expanded',S.composerExpanded);$('#terminalMacroComposerToggle')?.setAttribute('aria-expanded',String(visible));const send=$('[data-macro-action="send"]',el),value=$('#terminalMacroCommand')?.value||'',multiline=/[\r\n]/.test(value),many=value.replace(/\r\n?/g,'\n').split('\n').filter(line=>line.trim()).length>1;if(send){send.textContent=many?'Run commands':'Run command';send.title=multiline?'Review and run the command list in the chosen terminals (Ctrl+Enter)':'Send the command and press Enter in the chosen terminals (Ctrl+Enter)';}const insert=$('[data-macro-action="insert"]',el);if(insert){insert.textContent=multiline?'Review paste':'Insert only';insert.title=multiline?'Review multiline text before pasting; no extra Enter is added':'Type one line into the chosen terminals without pressing Enter; this does not run the command';}const expand=$('#terminalMacroExpand');if(expand){expand.setAttribute('aria-expanded',String(S.composerExpanded));expand.setAttribute('aria-label',S.composerExpanded?'Collapse command input':'Expand command input');expand.title=S.composerExpanded?'Collapse command input to one row':'Expand command input for multiple lines';}if(!visible)showTargetPicker(false);}
function setComposerVisible(visible){prefs().terminalComposerCollapsed=!visible;if(typeof saveState==='function')saveState();renderComposer();}
function showTargetPicker(open){const el=$('#terminalMacroTargetPicker');if(!el)return;const next=open===undefined?el.classList.contains('hidden'):!!open;el.classList.toggle('hidden',!next);$('#terminalMacroChooseTargets')?.setAttribute('aria-expanded',String(next));}
function render(){
 if(!$('#terminalMacroPanel'))return;renderSidebarView();renderComposer();renderTargets();renderLibrary();renderRuns();renderRecording();renderActivity();updateComposerReview();
}
function renderTargets(){
 const select=$('#terminalMacroTargetMode');if(!select)return;select.value=S.mode;
 const targets=chosenTargets(),count=targets.length+' terminal'+(targets.length===1?'':'s'),choose=$('#terminalMacroChooseTargets');$('#terminalMacroTargetCount').textContent=count;choose.textContent=S.mode==='selected'?'Choose terminals':'View recipients';choose.title=(S.mode==='all'?'All connected: ':S.mode==='selected'?'Selected: ':'Current: ')+(targets.map(targetName).join(', ')||'no connected terminal')+' · Click to review recipients';
 const picker=$('#terminalMacroTargetPicker'),signature=JSON.stringify([S.mode,targets.map(t=>t.id),S.targets.map(t=>[t.id,t.generation,targetName(t),S.selected.has(t.id)])]);
 if(picker&&picker.dataset.signature!==signature){const focused=document.activeElement?.dataset?.macroTarget;picker.innerHTML='<div class="macro-target-picker-heading"><strong>Sending to '+html(count)+'</strong>'+button('choose-targets',ico('close'),'aria-label="Close terminal recipients"','iconbtn')+'</div><div id="terminalMacroTargetNames" class="macro-target-recipients">'+targetsHTML(targets)+'</div><div class="macro-target-picker-heading"><span>Select terminals</span>'+button('select-all','All')+button('select-none','Clear')+'</div>'+(S.targets.length?S.targets.map(t=>'<label class="macro-target-option"><input type="checkbox" data-macro-target="'+html(t.id)+'" '+(S.selected.has(t.id)?'checked':'')+'><span><strong>'+html(targetName(t))+'</strong><small>'+html([t.type,t.host,t.username].filter(Boolean).join(' · '))+'</small></span></label>').join(''):'<p class="muted">Connect a terminal session first.</p>');picker.dataset.signature=signature;if(focused)$$('[data-macro-target]',picker).find(el=>el.dataset.macroTarget===focused)?.focus();}
 for(const b of $$('[data-macro-action="send"], [data-macro-action="insert"]'))b.disabled=!targets.length;
}
function filteredMacros(){const q=S.query.toLowerCase();return S.library.macros.filter(m=>folderKit().matches(m,S.folder)&&(!q||[m.name,m.description,m.folder,...m.tags,...m.steps.map(s=>s.text||'')].join(' ').toLowerCase().includes(q))).sort((a,b)=>Number(b.favorite)-Number(a.favorite)||a.name.localeCompare(b.name));}
function renderLibrary(){
 const list=$('#terminalMacroList');if(!list)return;
 const folders=folderKit().names(S.library.macros),select=$('#terminalMacroFolder');
 if(S.folder.startsWith('folder:')&&!folders.includes(S.folder.slice(7)))S.folder='';
 const signature=JSON.stringify([S.library.macros,S.query,S.folder,S.loaded]);if(list.dataset.signature===signature)return;list.dataset.signature=signature;
 select.innerHTML='<option value="">All folders</option><option value="unfiled">Unfiled</option>'+folders.map(f=>'<option value="'+html('folder:'+f)+'">'+html(f)+'</option>').join('');select.value=S.folder;select.title=S.folder.startsWith('folder:')?S.folder.slice(7):S.folder==='unfiled'?'Unfiled':'All folders';
 list.innerHTML=filteredMacros().map(m=>'<article class="macro-library-item" data-macro-id="'+html(m.id)+'" tabindex="0"><div class="macro-item-main"><button type="button" class="macro-item-name" data-macro-action="preview" data-macro-id="'+html(m.id)+'">'+(m.favorite?'<span aria-label="Pinned">★</span> ':'')+html(m.name)+'</button><span class="macro-item-meta">'+html([m.folder,m.steps.filter(s=>!s.disabled).length+' steps',m.shortcut].filter(Boolean).join(' · '))+'</span>'+(m.description?'<small>'+html(m.description)+'</small>':'')+'<div class="macro-tags">'+m.tags.map(badge).join('')+'</div></div><div class="macro-item-actions">'+button('preview',ico('play'),'data-macro-id="'+html(m.id)+'" aria-label="Preview and run '+html(m.name)+'"','iconbtn')+button('edit',ico('settings'),'data-macro-id="'+html(m.id)+'" aria-label="Edit '+html(m.name)+'"','iconbtn')+button('move-folder',ico('folder'),'data-macro-id="'+html(m.id)+'" aria-label="Move '+html(m.name)+' to folder" title="Move to folder"','iconbtn')+button('menu','⋯','data-macro-id="'+html(m.id)+'" aria-label="More actions for '+html(m.name)+'"','iconbtn')+'</div></article>').join('')||'<div class="macro-empty"><strong>'+(S.loaded?(S.library.macros.length?'No matching macros':'Create your first macro'):'Loading macros…')+'</strong><p>Save a command list, record a terminal task, or add waits and variables in the step editor.</p>'+button('new','New macro','', 'btn small primary')+'</div>';
 const pins=$('#terminalMacroPins'),favorites=S.library.macros.filter(m=>m.favorite);pins.classList.toggle('hidden',!favorites.length);pins.innerHTML='<span class="macro-pins-label">Pinned</span>'+favorites.map(m=>button('preview','★ '+html(m.name),'data-macro-id="'+html(m.id)+'" title="Preview '+html(m.name)+(m.shortcut?' · '+html(m.shortcut):'')+'"')).join('');
}
function renderRuns(){
 const el=$('#terminalMacroRuns');if(!el)return;
 const clearAll=$('[data-macro-action="clear-runs"]');if(clearAll)clearAll.disabled=S.clearing||!S.runs.some(run=>!running(run));const count=$('#terminalMacroRunCount');if(count)count.textContent=S.runs.length+' run'+(S.runs.length===1?'':'s');
 const signature=JSON.stringify([S.runs,S.clearing]);if(el.dataset.signature===signature)return;el.dataset.signature=signature;
 el.innerHTML=S.runs.map(run=>'<article class="macro-run" data-macro-run-id="'+html(run.id)+'"><div class="macro-run-title"><strong>'+html(run.name||'Macro')+'</strong>'+badge(run.state)+'</div>'+(run.targets||[]).map(t=>'<div class="macro-run-target"><span>'+html(t.label||t.id)+'</span><progress value="'+Number(t.step||0)+'" max="'+Math.max(1,Number(t.total||1))+'" aria-label="'+html(t.label||t.id)+' progress"></progress><small>'+html(t.error||t.waiting||(t.state||run.state)+' · '+Number(t.step||0)+'/'+Number(t.total||0))+'</small></div>').join('')+'<div class="macro-actions">'+(running(run)?button('control',run.state==='paused'?'Resume':'Pause','data-run="'+html(run.id)+'" data-control="'+(run.state==='paused'?'resume':'pause')+'"')+button('control','Step','data-run="'+html(run.id)+'" data-control="step" title="Run one step, then pause"')+button('control','Stop','data-run="'+html(run.id)+'" data-control="stop" title="Stop this macro; keep the terminals connected"')+button('control','Interrupt','data-run="'+html(run.id)+'" data-control="interrupt" title="Stop the macro and send Ctrl+C to its terminals"'):'')+button('output','Output','data-run="'+html(run.id)+'"')+button('clear-run','Clear','data-run="'+html(run.id)+'" aria-label="Clear run '+html(run.name||'Macro')+'" title="'+(running(run)?'Stop this run before clearing it':'Clear this run and its captured output')+'" '+(running(run)||S.clearing?'disabled':''))+'</div></article>').join('')||'<p class="macro-empty muted">No runs yet. Preview a macro to choose its terminals and parameters.</p>';
 renderActivity();
}
function renderActivity(){const el=$('#terminalMacroActivity');if(!el)return;const rec=S.recording,active=S.runs.filter(running);el.classList.toggle('hidden',!rec&&!active.length);if(rec){el.textContent=(rec.paused?'Paused recording ':'Recording ')+rec.steps.length;el.title=(rec.paused?'Recording paused: ':'Recording: ')+rec.label+' · Open recording controls';}else if(active.length){const run=active[0],step=(run.targets||[]).reduce((n,t)=>n+Number(t.step||0),0),total=(run.targets||[]).reduce((n,t)=>n+Number(t.total||0),0);el.textContent=active.length>1?'Runs '+active.length:(run.state==='paused'?'Paused ':'Run ')+step+'/'+total;el.title=active.map(r=>r.name+': '+r.state).join(' · ')+' · Open run controls';}else{el.textContent='';el.title='Macro activity';}}
function schedule(){if(S.timer||S.disposed)return;S.timer=setTimeout(()=>{S.timer=null;refresh(false);},S.open||S.runs.some(running)?1000:3000);S.timer?.unref?.();}
async function refresh(library=false){
 if(S.polling||S.disposed)return;S.polling=true;const runsEpoch=S.runsEpoch,libraryRevision=S.library.revision;
 const requests=[call('/targets'),call('/runs')];if(library||!S.loaded||Date.now()-S.libraryCheckedAt>5000)requests.push(call('/library'));
 const results=await Promise.allSettled(requests);S.polling=false;if(S.disposed)return;
 if(results[0].status==='fulfilled')S.targets=results[0].value.targets||[];
 if(results[1].status==='fulfilled'&&runsEpoch===S.runsEpoch){const next=results[1].value.runs||[];discardRunLinks(S.runs.filter(run=>!next.some(item=>item.id===run.id)).map(run=>run.id));S.runs=next;void collectPacedCaptures(next);}
 if(results[2]?.status==='fulfilled'&&S.library.revision===libraryRevision){S.library={macros:(results[2].value.macros||[]).map(m=>model().normalize(m)),bindings:results[2].value.bindings||[],revision:results[2].value.revision};S.loaded=true;S.libraryCheckedAt=Date.now();}
 if(library&&results.some(r=>r.status==='rejected'))notify(results.find(r=>r.status==='rejected').reason.message,'error');
 render();schedule();
}
async function store(next){
 const data=await call('/library','PUT',{...next,revision:S.library.revision});S.library={macros:(data.macros||next.macros).map(m=>model().normalize(m)),bindings:data.bindings||next.bindings||[],revision:data.revision};S.loaded=true;renderLibrary();return data;
}
function blank(){return model().normalize({id:uid(),name:'',folder:S.folder.startsWith('folder:')?S.folder.slice(7):'',steps:[],waitForPrompt:true});}
function editor(def){
 const draft=clone(def||blank());if(!draft.id)draft.id=uid();S.editor={draft,mode:draft.steps.some(s=>s.kind!=='command'||s.disabled)?'steps':'commands'};S.preview=null;renderEditor();
}
function field(label,name,value,type='text',extra=''){return '<label>'+html(label)+'<input type="'+type+'" data-macro-edit="'+name+'" value="'+html(value)+'" '+extra+'></label>';}
function checked(value){return value?' checked':'';}
function renderEditor(){
 const e=S.editor;if(!e)return;const m=e.draft;
 const profiles=(prefs().terminalProfiles||[]),bindings=e.bindings||S.library.bindings.filter(b=>b.macroId===m.id);
 const bindingsHTML=profiles.length?profiles.map(p=>{const binding=bindings.find(b=>b.profileId===p.id);return '<div class="macro-profile-binding" data-macro-binding-profile="'+html(p.id)+'"><strong>'+html(p.name||p.label||p.host||p.id)+'</strong><label class="macro-inline-check"><input type="checkbox" data-macro-binding="connect"'+checked(binding?.onConnect)+'>On connect</label><label class="macro-inline-check"><input type="checkbox" data-macro-binding="reconnect"'+checked(binding?.onReconnect)+'>On reconnect</label></div>';}).join(''):'<p class="muted">Create a saved session to use startup macros.</p>';
 const body='<div class="macro-editor"><p class="macro-error hidden" data-macro-error role="alert"></p><div class="macro-editor-grid">'+field('Name','name',m.name,'text','maxlength="200" required')+folderKit().inputHTML('terminalMacroEditorFolder',m.folder,folderKit().names(S.library.macros)).replace('id="terminalMacroEditorFolder"','id="terminalMacroEditorFolder" data-macro-edit="folder"')+field('Tags, separated by commas','tags',m.tags.join(', '))+field('Shortcut','shortcut',m.shortcut,'text','placeholder="Ctrl+Alt+1"')+'</div><label>Description<input data-macro-edit="description" value="'+html(m.description)+'"></label><label class="macro-inline-check"><input type="checkbox" data-macro-edit="favorite"'+checked(m.favorite)+'>Pin in Macros</label><div class="macro-paging-setting"><label class="macro-inline-check"><input type="checkbox" data-macro-edit="autoPager"'+checked(m.autoPager)+' aria-describedby="macroPagerHint">Automatically continue at --More-- prompts</label><small id="macroPagerHint">Continues paged device output automatically.</small></div><div class="macro-editor-tabs" role="tablist" aria-label="Macro editor"><button type="button" role="tab" aria-selected="'+(e.mode==='commands')+'" data-macro-action="editor-commands">Commands</button><button type="button" role="tab" aria-selected="'+(e.mode==='steps')+'" data-macro-action="editor-steps">Advanced steps</button></div>'+(e.mode==='commands'?'<label>Commands · one per line<textarea data-macro-edit="commands" rows="9" spellcheck="false" placeholder="show version&#10;show interfaces">'+html(m.steps.map(s=>s.text||'').join('\n'))+'</textarea></label><small class="muted">Each line sends Enter. Use {{host}}, {{username}}, {{session}}, or your own {{variable}}.</small>':'<div class="macro-step-list">'+m.steps.map(stepHTML).join('')+'</div>'+button('add-step',ico('plus')+'Add step'))+'<details class="macro-editor-section" open><summary>Variables</summary><p class="muted">Built in: {{host}}, {{username}}, {{session}}. Secret values are prompted at run time and are never saved as defaults.</p><div id="macroParameters">'+parameterHTML(m.parameters)+'</div>'+button('detect-params','Detect variables')+'</details><details class="macro-editor-section"><summary>Timing and terminal behavior</summary><div class="macro-editor-grid"><label class="macro-inline-check"><input type="checkbox" data-macro-edit="waitForPrompt"'+checked(m.waitForPrompt)+'>Wait for the prompt after commands</label>'+field('Timeout per step (seconds)','timeout',m.timeoutMs/1000,'number','min="1" max="3600"')+field('Delay between steps (milliseconds)','pacingMs',m.pacingMs,'number','min="0" max="60000"')+'</div>'+field('Prompt pattern (regular expression)','prompt',m.prompt)+'</details><details class="macro-editor-section"><summary>Run automatically for a saved session</summary><p class="muted">Optional. A startup binding uses the saved parameter defaults. Macros with required secret values must be run manually.</p>'+bindingsHTML+'</details></div>';
 modal(m.name?'Edit macro: '+m.name:'New macro',body,button('close','Cancel')+button('save-editor','Save macro','','btn primary'));
}
function parameterHTML(parameters){return parameters.length?parameters.map((p,i)=>'<div class="macro-param-row" data-param-index="'+i+'"><code>{{'+html(p.name)+'}}</code><label><span class="sr-only">Label for '+html(p.name)+'</span><input data-macro-param="label" value="'+html(p.label||p.name)+'" placeholder="Prompt label"></label><label><span class="sr-only">Default value for '+html(p.name)+'</span><input data-macro-param="defaultValue" value="'+html(p.secret?'':p.defaultValue)+'" placeholder="'+(p.secret?'Prompted each run':'Default value')+'" '+(p.secret?'disabled':'')+'></label><label class="macro-inline-check"><input type="checkbox" data-macro-param="secret"'+checked(p.secret)+'>Secret</label><label class="macro-inline-check"><input type="checkbox" data-macro-param="required"'+checked(p.required)+'>Required</label></div>').join(''):'<p class="muted">No custom variables detected.</p>';}
function stepHTML(s,i){const usesText=['command','text','wait'].includes(s.kind);return '<div class="macro-step" data-step-index="'+i+'"><div class="macro-step-head"><label class="macro-inline-check"><input type="checkbox" data-macro-step="enabled"'+checked(!s.disabled)+'>Step '+(i+1)+'</label><select data-macro-step="kind" aria-label="Step '+(i+1)+' type">'+Object.entries(KINDS).map(([k,v])=>'<option value="'+k+'" '+(k===s.kind?'selected':'')+'>'+v+'</option>').join('')+'</select><div class="macro-actions">'+button('step-up',ico('arrowUp'),'data-index="'+i+'" aria-label="Move step '+(i+1)+' up" '+(!i?'disabled':''),'iconbtn')+button('step-down',ico('arrowDown'),'data-index="'+i+'" aria-label="Move step '+(i+1)+' down" '+(i===S.editor.draft.steps.length-1?'disabled':''),'iconbtn')+button('step-delete',ico('trash'),'data-index="'+i+'" aria-label="Delete step '+(i+1)+'"','iconbtn')+'</div></div>'+(usesText?'<label class="sr-only" for="macroStepText'+i+'">Step '+(i+1)+' '+(s.kind==='wait'?'text or regular expression':'text')+'</label><textarea id="macroStepText'+i+'" data-macro-step="text" rows="2" spellcheck="false" placeholder="'+(s.kind==='wait'?'Text or regular expression to wait for':'Command or text')+'">'+html(s.text||'')+'</textarea>':s.kind==='key'?'<label>Key<select data-macro-step="key">'+KEYS.map(k=>'<option '+(s.key===k?'selected':'')+'>'+k+'</option>').join('')+'</select></label>':s.kind==='delay'?'<label>Delay (milliseconds)<input type="number" min="0" max="3600000" data-macro-step="delayMs" value="'+Number(s.delayMs||1000)+'"></label>':'<p class="muted">The run pauses here until you choose Resume or Step.</p>')+(s.kind==='command'?'<small class="muted">Each nonblank line becomes a separate command. Use Insert text to keep blank lines and literal text.</small>':'')+(s.kind==='wait'?'<label>Timeout (seconds)<input type="number" min="1" max="3600" data-macro-step="timeout" value="'+Number((s.timeoutMs||S.editor.draft.timeoutMs)/1000)+'"></label><small class="muted">Wait patterns use regular expressions. Escape punctuation to match it literally.</small>':'')+'</div>';}
function readEditor(){
 const e=S.editor;if(!e)return null;const m=e.draft;
 for(const name of ['name','description','folder','shortcut','prompt']){const el=$('[data-macro-edit="'+name+'"]');if(el)m[name]=el.value;}
 const tags=$('[data-macro-edit="tags"]');if(tags)m.tags=tags.value.split(',').map(t=>t.trim()).filter(Boolean);
 for(const name of ['favorite','waitForPrompt','autoPager']){const el=$('[data-macro-edit="'+name+'"]');if(el)m[name]=el.checked;}
 for(const [name,key,mult] of [['timeout','timeoutMs',1000],['pacingMs','pacingMs',1]]){const el=$('[data-macro-edit="'+name+'"]');if(el)m[key]=Number(el.value)*mult;}
 if(e.mode==='commands'){const el=$('[data-macro-edit="commands"]');if(el)m.steps=model().fromCommands(el.value);}
 else for(const row of $$('[data-step-index]')){const s=m.steps[Number(row.dataset.stepIndex)];if(!s)continue;for(const el of $$('[data-macro-step]',row)){const k=el.dataset.macroStep;if(k==='enabled')s.disabled=!el.checked;else if(k==='timeout')s.timeoutMs=Number(el.value)*1000;else s[k]=k==='delayMs'?Number(el.value):el.value;}}
 for(const row of $$('[data-param-index]')){const p=m.parameters[Number(row.dataset.paramIndex)];if(!p)continue;for(const el of $$('[data-macro-param]',row)){const k=el.dataset.macroParam;p[k]=['secret','required'].includes(k)?el.checked:el.value;}if(p.secret)p.defaultValue='';}
 e.bindings=$$('[data-macro-binding-profile]').map(row=>({profileId:row.dataset.macroBindingProfile,macroId:m.id,onConnect:!!$('[data-macro-binding="connect"]',row)?.checked,onReconnect:!!$('[data-macro-binding="reconnect"]',row)?.checked})).filter(b=>b.onConnect||b.onReconnect);return m;
}
function detectParameters(m){const names=new Set(m.steps.flatMap(s=>model().detectParams(s.text||'')).filter(n=>!BUILTINS.includes(n.toLowerCase())));m.parameters=m.parameters.filter(p=>names.has(p.name));for(const name of names)if(!m.parameters.some(p=>p.name===name))m.parameters.push({name,label:name,defaultValue:'',required:true,secret:/pass|secret|token/i.test(name)});}
function shortcut(value){
 if(!value.trim())return '';const parts=value.split('+').map(p=>p.trim()).filter(Boolean),key=parts.pop();if(!key||!parts.length)throw new Error('Use a shortcut with Ctrl+Alt or Ctrl+Shift, such as Ctrl+Alt+1.');
 const mods=new Set(parts.map(p=>p.toLowerCase())),ctrl=mods.has('ctrl')||mods.has('control'),alt=mods.has('alt'),shift=mods.has('shift'),meta=mods.has('meta')||mods.has('cmd');
 if(parts.some(p=>!['ctrl','control','alt','shift','meta','cmd'].includes(p.toLowerCase()))||(!ctrl&&!meta)||(!alt&&!shift)||['tab','enter','escape','arrowup','arrowdown','arrowleft','arrowright'].includes(key.toLowerCase())||(ctrl&&!alt&&['c','v','a','f','z','d','t','w','n','r','s','p','q'].includes(key.toLowerCase())))throw new Error('That shortcut conflicts with terminal or app controls. Use Ctrl+Alt plus a letter or number.');
 return model().normalizeShortcut([ctrl?'Ctrl':'',meta?'Meta':'',alt?'Alt':'',shift?'Shift':'',key.length===1?key.toUpperCase():key].filter(Boolean).join('+'));
}
async function saveEditor(){
 try{const m=readEditor();detectParameters(m);m.shortcut=shortcut(m.shortcut);if(m.shortcut&&S.library.macros.some(x=>x.id!==m.id&&x.shortcut.toLowerCase()===m.shortcut.toLowerCase()))throw new Error('Another macro already uses that shortcut.');const clean=model().validate(m);let bindings=S.library.bindings.filter(x=>x.macroId!==m.id);if(S.editor.bindings.length){if(clean.parameters.some(p=>p.secret&&p.required||p.required&&!p.defaultValue))throw new Error('Automatic runs need defaults for every required variable and cannot require a secret.');bindings=bindings.concat(S.editor.bindings);}const macros=S.library.macros.filter(x=>x.id!==m.id).concat(clean);await store({...S.library,macros,bindings});close();notify('Macro saved.');}
 catch(err){if(err.status===409)await refresh(true);error(err.message);}
}
function preview(def,force=false){
 try{const macro=model().validate(def),targets=snapshotTargets();if(!targets.length){notify('Choose at least one connected terminal.','error');return;}const policy=prefs().terminalMacroConfirmation||'always';S.preview={macro,targets,confirmationPolicy:policy,values:Object.fromEntries(macro.parameters.map(p=>[p.name,p.secret?'':p.defaultValue||'']))};S.editor=null;const needsValues=macro.parameters.some(p=>p.required&&(p.secret||!p.defaultValue));if(!force&&!needsValues&&(policy==='never'||policy==='multiple'&&targets.length===1))runPreview(false);else renderPreview();}catch(err){notify(err.message,'error');}
}
function expandedSteps(macro,target,values,mask=true){const resolved={...values,host:target.host||'',username:target.username||'',session:targetName(target)};for(const p of macro.parameters)if(p.secret&&mask)resolved[p.name]='••••••';return macro.steps.filter(s=>!s.disabled).map((s,i)=>{let detail;if(['command','text','wait'].includes(s.kind)){try{detail=model().expand(s.text,resolved);}catch{detail=s.text;}}else if(s.kind==='key')detail=s.key;else if(s.kind==='delay')detail=s.delayMs+' ms';else detail='Resume to continue';return '<li><span class="macro-preview-kind">'+html(KINDS[s.kind])+'</span><pre>'+html(detail)+'</pre></li>';}).join('');}
function renderPreview(){
 const p=S.preview;if(!p)return;const m=p.macro;
 modal('Run macro: '+m.name,'<div class="macro-preview"><p class="macro-error hidden" data-macro-error role="alert"></p><div class="macro-preview-targets"><strong>'+p.targets.length+' terminal'+(p.targets.length===1?'':'s')+'</strong>'+targetsHTML(p.targets)+'</div><p class="muted">These terminals are fixed for this run. Changing the active pane will not change the targets.</p><div class="macro-paging-summary"><label class="macro-run-pager-choice"><input type="checkbox" data-macro-run-pager'+checked(m.autoPager)+' aria-describedby="macroRunPagerHint">Automatically continue at --More-- prompts</label><small id="macroRunPagerHint">Continues paged device output automatically. Applies to this run.</small></div><label class="macro-run-prompt-choice"><input type="checkbox" data-macro-run-confirmation'+checked(p.confirmationPolicy!=='never')+' aria-describedby="terminalMacroRunPromptHint">Show this confirmation before running</label><small id="terminalMacroRunPromptHint" class="muted">Applies after you choose Run. Required variable values will still be requested when this is off.</small>'+(m.parameters.length?'<div class="macro-preview-params">'+m.parameters.map(p=>'<label>'+html(p.label||p.name)+(p.required?' *':'')+'<input data-macro-value="'+html(p.name)+'" type="'+(p.secret?'password':'text')+'" value="'+html(S.preview.values[p.name])+'" autocomplete="off" '+(p.secret?'data-secret="true"':'')+' '+(p.required?'required':'')+'></label>').join('')+'</div>':'')+'<div id="terminalMacroExpandedPreview">'+previewExpansion()+'</div></div>',button('close','Cancel')+button('run-preview','Run on '+p.targets.length+' terminal'+(p.targets.length===1?'':'s'),'','btn primary'));
}
function previewExpansion(){const p=S.preview;return p.targets.map((t,i)=>'<details class="macro-preview-device" '+(!i?'open':'')+'><summary>'+html(targetName(t))+' · '+p.macro.steps.filter(s=>!s.disabled).length+' steps</summary><ol>'+expandedSteps(p.macro,t,p.values)+'</ol></details>').join('');}
// Starting a run updates its history/activity without navigating away from the
// user-selected Library or Runs tab, including choices made while awaiting it.
async function runPreview(readValues=true){
 const p=S.preview;if(!p)return;try{if(readValues)for(const el of $$('[data-macro-value]'))p.values[el.dataset.macroValue]=el.value;for(const param of p.macro.parameters)if(param.required&&!String(p.values[param.name]||'').length)throw new Error('Enter '+(param.label||param.name)+'.');const confirmation=readValues?$('[data-macro-run-confirmation]'):null,nextPolicy=confirmation?(confirmation.checked?(p.confirmationPolicy==='multiple'?'multiple':'always'):'never'):null,pager=readValues?$('[data-macro-run-pager]'):null;if(pager)p.macro.autoPager=pager.checked;prepareRunView(p.targets);const blocks=noteRunBlocks(p.targets,macroCommands(p.macro));let result;try{result=await call('/runs','POST',{macro:p.macro,targets:targetRefs(p.targets),values:p.values});}catch(err){linkRunBlocks(blocks,null);throw err;}linkRunBlocks(blocks,result.run);if(nextPolicy&&prefs().terminalMacroConfirmation!==nextPolicy){prefs().terminalMacroConfirmation=nextPolicy;if(typeof saveState==='function')saveState();}p.values={};S.runs=[result.run,...S.runs.filter(r=>r.id!==result.run.id)];close();renderSidebarView();renderRuns();notify('Macro started on '+p.targets.length+' terminal'+(p.targets.length===1?'':'s')+'.');}catch(err){error(err.message);}
}
function composerPasteTools(){
 const tools=root.NetworkToolkitTerminalInteraction;
 if(!tools||['pasteStats','pasteWarnings','pacedTextReason','pacedPasteReason','pasteStartState','beginPasteStart','endPasteStart','resolvePasteStart'].some(name=>typeof tools[name]!=='function'))throw new Error('Paste review is unavailable. Reopen Network Toolkit before sending this command list.');
 return tools;
}
function composerEntry(target){
 if(typeof terminalSessions!=='undefined'&&terminalSessions?.get)return terminalSessions.get(target.id)||null;
 const entry=current();return entry?.info?.id===target.id?entry:null;
}
function composerTargetReason(targets){
 for(const target of targets){const live=S.targets.find(item=>item.id===target.id);if(!live||live.generation!==target.generation)return targetName(target)+': the connection changed. Cancel and review the intended recipients again.';}
 return '';
}
function composerPacedReason(targets,text,tools){
 const reason=tools.pacedTextReason(text,1);if(reason)return reason;
 for(const target of targets){
  if(target.type!=='ssh'&&target.type!=='serial')return targetName(target)+': one line at a time requires SSH or serial. Choose raw paste for this terminal.';
  const entry=composerEntry(target);
  // Group commands may include a terminal shown in another window. Keep that
  // capability without inventing its screen state; visible consoles use the
  // same prompt/input checks as direct terminal paste.
  if(entry?.xterm){const why=tools.pacedPasteReason({id:target.id,entry,xterm:entry.xterm},text,target,1);if(why)return targetName(target)+': '+why;}
 }
 return '';
}
function composerPagerOptions(targets){
 const entry=targets.length===1?composerEntry(targets[0]):null,p=entry?root.NetworkToolkitTerminalExtras?.prefs?.(entry):null;
 return {autoPager:p?.autoPager!==false,pagerKey:['space','enter'].includes(p?.pagerKey)?p.pagerKey:'auto'};
}
function composerReviewText(p){const field=p.form?.querySelector('#terminalCommandPasteText');return field&&field.value!==p.editorOriginal?field.value:p.text;}
function updateComposerReview(){
 const p=S.commandReview;if(!p)return;
 if(!p.form?.isConnected){S.commandReview=null;return;}
 let tools;try{tools=composerPasteTools();}catch(err){$('#terminalCommandPasteStatus',p.form).textContent=err.message;$('#terminalCommandPasteConfirm').disabled=true;return;}
 const text=composerReviewText(p),stats=tools.pasteStats(text),mode=$('#terminalCommandPasteMode',p.form),paced=mode.value==='paced',state=tools.pasteStartState(p.targets),reason=composerPacedReason(p.targets,text,tools),invalid=composerTargetReason(p.targets);
 p.invalid=p.invalid||invalid;p.pending=state.pending;p.uncertain=state.uncertain;
 const blocked=!!p.invalid||state.pending||state.uncertain||!text||stats.bytes>65536||paced&&!!reason;
 $('#terminalCommandPasteStats',p.form).textContent=stats.lines+(stats.lines===1?' line':' lines')+' · '+stats.breaks+(stats.breaks===1?' line break':' line breaks')+' · '+stats.bytes.toLocaleString()+' bytes'+(stats.trailing?' · Ends with a line break':'');
 const status=$('#terminalCommandPasteStatus',p.form);
 status.textContent=p.invalid|| (state.pending?'Send request pending. Closing this review does not stop commands. Do not submit again.':state.uncertain?(p.error||'Check the previous send in Runs and the recipient terminals before sending again. Some commands may already have run.'):stats.bytes>65536?'This command-bar paste exceeds 64 KiB. Reduce the text before sending.':paced&&reason?'Cannot send lines: '+reason:p.error|| (stats.breaks?'Line breaks may execute commands on the devices. Review or edit every line before sending.':'The edited text contains no line breaks. Raw paste adds no Enter.'));
 status.classList.toggle('terminal-paste-invalid',blocked&&!!text||!!p.error);
 const warnings=tools.pasteWarnings(text),alerts=$('#terminalCommandPasteAlerts',p.form);alerts.hidden=!warnings.length;
 const key=JSON.stringify(warnings);if(alerts.dataset.key!==key){alerts.dataset.key=key;alerts.innerHTML=warnings.length?'<strong>Check before sending</strong><ul>'+warnings.map(w=>'<li>'+html(w.message)+(w.sample?' <code>'+html(w.sample)+'</code>':'')+'</li>').join('')+'</ul><p class="hint">Sending is still allowed. Turn warnings off in Mouse and keyboard defaults.</p>':'';}
 const unseen=p.targets.some(target=>!composerEntry(target)?.xterm);
 $('#terminalCommandPasteModeHint',p.form).textContent=paced?(reason||'Sends each complete line literally and waits for a fresh prompt. Blank lines are kept. '+(unseen?'Start every recipient at an empty command prompt; terminals shown elsewhere cannot be checked here. ':'')+'Pause or Stop is available in Runs.'):'Sends all reviewed text at once without waiting for prompts. No additional Enter is added; existing line breaks may run commands.';
 mode.disabled=state.pending||state.uncertain;$('#terminalCommandPasteText',p.form).readOnly=state.pending||state.uncertain;
 $('#terminalCommandPasteResolve',p.form).hidden=!state.uncertain;
 const submit=$('#terminalCommandPasteConfirm');submit.disabled=!!blocked;submit.textContent=paced?'Send lines · wait for prompt':'Paste all at once';
 $('#terminalCommandPasteDismiss').textContent=state.pending||state.uncertain?'Close':'Cancel';
}
function openComposerReview(source,original,targets,execute,recovery=null){
 const tools=composerPasteTools(),text=recovery?recovery.text:execute&&!/[\r\n]$/.test(original)?original+'\n':original;
 if($('#modalRoot .modal')){if(S.commandReview?.form?.isConnected){updateComposerReview();return;}notify('Finish or close the current dialog before reviewing the command list.','error');return;}
 const title='Review '+(execute?'commands':'paste')+' to '+(targets.length===1?targetName(targets[0]):targets.length+' terminals');
 modal(title,'<form id="terminalCommandPasteForm" class="terminal-paste-review"><div class="terminal-paste-destination"><strong>Recipients: '+targets.length+' terminal'+(targets.length===1?'':'s')+'</strong></div><div class="macro-preview-targets">'+targetsHTML(targets)+'</div><p class="hint">These recipients are fixed for this send. Changing the active pane or selection will not change them.</p><p id="terminalCommandPasteStatus" class="terminal-paste-warning" role="status"></p><div id="terminalCommandPasteAlerts" class="terminal-paste-alerts" role="alert" hidden></div><div class="field"><label for="terminalCommandPasteText">Text to send</label><textarea id="terminalCommandPasteText" class="mono" spellcheck="false" autocomplete="off" autocapitalize="off" aria-describedby="terminalCommandPasteStats terminalCommandPasteStatus"></textarea></div><div id="terminalCommandPasteStats" class="terminal-paste-stats" aria-live="polite"></div><p id="terminalCommandPasteNote" class="hint">'+(recovery?'This is the exact text from the previous send. Check Runs and terminals before allowing another send.':text!==original?'Run commands added one final line break so the last command can run. The text above includes it.':'The text above keeps every original line break. No extra Enter is added when sent.')+'</p><div class="field mt"><label for="terminalCommandPasteMode">Send method</label><select id="terminalCommandPasteMode" aria-describedby="terminalCommandPasteModeHint"><option value="paced">One line at a time · wait for prompt</option><option value="raw">Raw paste · all at once</option></select><p id="terminalCommandPasteModeHint" class="help-line" role="status"></p>'+button('resolve-send','I checked Runs and terminals · allow a new paste','id="terminalCommandPasteResolve" hidden','btn small ghost')+'</div></form>',button('close','Cancel','id="terminalCommandPasteDismiss"')+button('send-review','Send','id="terminalCommandPasteConfirm"','btn primary'));
 const form=$('#terminalCommandPasteForm'),field=$('#terminalCommandPasteText',form);field.value=text;
 const p={source,original,text,editorOriginal:field.value,targets,execute,form,recovery,invalid:'',error:recovery?.error||'',options:recovery?.options||composerPagerOptions(targets)};S.commandReview=p;
 $('#terminalCommandPasteMode',form).value=recovery?(recovery.method||'raw'):composerPacedReason(targets,text,tools)?'raw':'paced';updateComposerReview();field.focus();field.setSelectionRange(0,0);
}
function offerComposerRecovery(p,text,method){
 if(p.form)return;
 S.composerRecovery={...p,text,method};
 const status=$('#terminalMacroSendResult');if(status&&!$('[data-macro-action="review-send"]',status))status.insertAdjacentHTML('beforeend',button('review-send','Check send status','title="Review the previous send before allowing another paste"'));
 if(!$('#modalRoot .modal'))openComposerRecovery();
}
function openComposerRecovery(){
 const p=S.composerRecovery;if(!p)return;
 try{if(!composerPasteTools().pasteStartState(p.targets).uncertain){S.composerRecovery=null;$('#terminalMacroSendResult [data-macro-action="review-send"]')?.remove();return;}openComposerReview(p.source,p.original,p.targets,p.execute,p);}catch(err){notify(err.message,'error');}
}
function noteComposerBlocks(targets,text){
 const blocks=[];for(const target of targets){const entry=composerEntry(target);if(!entry)continue;const block=root.NetworkToolkitTerminalExtras?.notePaste?.(entry,text);if(block)blocks.push({entry,block,id:target.id});}return blocks;
}
function discardComposerBlocks(blocks){for(const {entry,block} of blocks)root.NetworkToolkitTerminalExtras?.discardPacedPaste?.(entry,block);}
function composerResult(result,targets,method){
 const run=result?.run,rows=run?.targets||result?.targets,expected=new Map(targets.map(t=>[t.id,t])),seen=new Set();
 if(method==='paced'&&(!run?.id||!Array.isArray(rows)))throw new Error('The paced send was not confirmed. Check Runs and terminals before sending again.');
 if(!Array.isArray(rows)||rows.length!==targets.length)throw new Error('The send response did not confirm every recipient. Check Runs and terminals before sending again.');
 for(const row of rows){const target=expected.get(row.id);if(!target||seen.has(row.id)||run&&(!run.id||row.generation!==target.generation||!['running','paused','completed','failed','disconnected','stopped'].includes(row.state))||!run&&typeof row.sent!=='boolean')throw new Error('The send response did not match the reviewed connections. Check Runs and terminals before sending again.');seen.add(row.id);}
 const failures=rows.filter(row=>row.error||(run?['failed','disconnected','stopped'].includes(row.state):!row.sent));
 if(run?.state==='failed'&&!failures.length)throw new Error('The run failed without confirming its recipients. Check Runs before sending again.');
 return {run,failures,accepted:rows.filter(row=>!failures.includes(row))};
}
async function dispatchComposer(p,text,method){
 let tools;try{tools=composerPasteTools();}catch(err){notify(err.message,'error');return false;}
 const invalid=composerTargetReason(p.targets),reason=method==='paced'?composerPacedReason(p.targets,text,tools):'';
 if(invalid||reason||!text||tools.pasteStats(text).bytes>65536){p.error=invalid||reason||'Enter text no larger than 64 KiB.';updateComposerReview();if(!p.form)notify(p.error,'error');return false;}
 const handle=tools.beginPasteStart(p.targets);if(!handle){updateComposerReview();notify('Check the pending or previous send in Runs and the recipient terminals before sending again.','error');if(!p.form&&tools.pasteStartState(p.targets).uncertain){if(S.composerRecovery&&JSON.stringify(targetRefs(S.composerRecovery.targets))===JSON.stringify(targetRefs(p.targets)))openComposerRecovery();else offerComposerRecovery(p,text,method);}return false;}
 p.error='';updateComposerReview();
 const blocks=p.execute||/[\r\n]/.test(text)?noteComposerBlocks(p.targets,text):[];
 const body={targets:targetRefs(p.targets),text,execute:p.execute};
 if(method){Object.assign(body,{method,...(p.options||composerPagerOptions(p.targets))});const bracketed={};for(const target of p.targets)if(composerEntry(target)?.xterm?.modes?.bracketedPasteMode)bracketed[target.id]=true;if(method==='raw'&&(p.form||!p.execute)&&Object.keys(bracketed).length)body.bracketed=bracketed;}
 try{
  if(p.execute||method==='paced')prepareRunView(p.targets);
  const result=await call('/send','POST',body),outcome=composerResult(result,p.targets,method),failed=new Set(outcome.failures.map(row=>row.id));
  if(outcome.run){S.runs=[outcome.run,...S.runs.filter(run=>run.id!==outcome.run.id)];renderRuns();schedule();}
  for(const item of blocks){if(failed.has(item.id))discardComposerBlocks([item]);else if(outcome.run&&!trackPacedPaste(item.entry,item.block,outcome.run))discardComposerBlocks([item]);}
  const partial=outcome.failures.length>0&&outcome.accepted.length>0;
  tools.endPasteStart(handle,partial);
  const message=outcome.failures.length?outcome.failures.map(row=>(targetName(p.targets.find(t=>t.id===row.id)||row))+': '+(row.error||'Not sent')).join(' · '):(p.execute?'Sent to ':'Pasted into ')+p.targets.map(targetName).join(', ');
  const status=$('#terminalMacroSendResult');if(status)status.innerHTML=outcome.run?button('output',outcome.failures.length?'!':'✓','data-run="'+html(outcome.run.id)+'" title="'+html(message)+' · View output" aria-label="'+html(message)+'; view output"','iconbtn'):'<span title="'+html(message)+'" aria-label="'+html(message)+'">'+(outcome.failures.length?'!':'✓')+'</span>';
  if(outcome.failures.length){p.error=message+(partial?' Some recipients accepted this send. Check Runs and terminals before trying again.':'');notify(p.error,'error');updateComposerReview();if(partial)offerComposerRecovery(p,text,method);return false;}
  const reopened=S.commandReview;
  if(reopened&&reopened!==p&&reopened.source===p.source&&reopened.original===p.original&&composerReviewText(reopened)===text&&JSON.stringify(targetRefs(reopened.targets))===JSON.stringify(targetRefs(p.targets)))reopened.invalid='This command list was already accepted. Close this review before starting another send.';
  if(p.execute&&p.source?.isConnected&&p.source.value===p.original){p.source.value='';S.composerExpanded=false;renderComposer();}
  if(S.commandReview===p&&p.form?.isConnected){S.commandReview=null;closeModal();}
  updateComposerReview();return true;
 }catch(err){
  p.error=err.message||'Could not confirm the send.';const uncertain=!Number.isInteger(err.status)||err.status>=500;
  tools.endPasteStart(handle,uncertain);if(!uncertain)discardComposerBlocks(blocks);
  notify(p.error,'error');updateComposerReview();if(uncertain)offerComposerRecovery(p,text,method);return false;
 }finally{renderTargets();}
}
async function send(execute){
 const source=$('#terminalMacroCommand'),original=source?.value||'',targets=snapshotTargets();if(!original||!targets.length)return;
 try{
  if(/[\r\n]/.test(original)){openComposerReview(source,original,targets,execute);return;}
  // Run explicitly presses Enter. Use a literal raw send here rather than an
  // ordinary macro that would wait forever for an unrecognized ESXi prompt.
  const text=execute?original+'\n':original;
  await dispatchComposer({source,original,text,targets,execute,options:composerPagerOptions(targets)},text,execute?'raw':null);
 }catch(err){notify(err.message,'error');}
}
async function sendComposerReview(){
 const p=S.commandReview;if(!p?.form?.isConnected)return;updateComposerReview();if($('#terminalCommandPasteConfirm')?.disabled)return;
 await dispatchComposer(p,composerReviewText(p),$('#terminalCommandPasteMode',p.form).value);
}
function resolveComposerSend(){const p=S.commandReview;if(!p)return;try{if(composerPasteTools().resolvePasteStart(p.targets)){p.error='';if(p.recovery===S.composerRecovery){S.composerRecovery=null;$('#terminalMacroSendResult [data-macro-action="review-send"]')?.remove();}updateComposerReview();}}catch(err){notify(err.message,'error');}}
// The paste review captures one exact generation, independent of composer
// recipient settings. Never refresh or substitute this target during submission.
function pasteTarget(id){const t=S.targets.find(t=>t.id===id);return t&&Number.isSafeInteger(t.generation)?{id:t.id,generation:t.generation}:null;}
// options carry the session's Auto pager setting so the backend, which owns
// the pager while the run is active, can answer --More-- prompts the same way
// the console would. The terminal follows output like a macro run does.
async function startPacedPaste(target,text,revision,options){
 const body={target:{id:target.id,generation:target.generation},text};
 if(options&&typeof options==='object'){body.autoPager=options.autoPager!==false;body.pagerKey=['space','enter'].includes(options.pagerKey)?options.pagerKey:'auto';}
 if(typeof prepareRunView==='function')prepareRunView([target]);
 const result=await api(BASE+'/paste','POST',body,false,undefined,revision);
 if(!result?.run?.id)throw new Error('The paced paste response was not confirmed. Check Runs before sending again.');
 S.runs=[result.run,...S.runs.filter(r=>r.id!==result.run.id)];renderRuns();schedule();
 if(result.run.state==='failed'){const error=new Error((result.run.targets||[]).map(t=>t.error).filter(Boolean).join(' · ')||'Paced paste was not started. Review Runs for details.');error.status=409;throw error;}
 // Owner decision (2026-11-03): starting a paste or macro never switches the
 // Macros panel to Runs; the toast says where Pause and Stop live.
 notify('Paced paste started. Pause or Stop is available in Runs.');return result.run;
}
// Owner request: Last command, Last paste, Select output and Copy output work
// for macro runs too. Before the backend can send the first line, each target
// console gets a history block for the run's command lines (templates stay
// unexpanded; the verified capture replaces them). The blocks are linked to the
// run once it is accepted, or discarded if the start fails.
function noteRunBlocks(targets,commands){
 const lines=(commands||[]).map(c=>String(c??'')).filter(c=>c.trim());
 if(!lines.length||typeof terminalSessions==='undefined'||!terminalSessions?.get)return [];
 const blocks=[];
 for(const target of targets||[]){
  const entry=terminalSessions.get(target.id);if(!entry)continue;
  const block=root.NetworkToolkitTerminalExtras?.notePaste?.(entry,lines.join('\n')+'\n');
  if(block)blocks.push({entry,block});
 }
 return blocks;
}
function linkRunBlocks(blocks,run){
 const accepted=run?.id&&run.state!=='failed';
 for(const {entry,block} of blocks||[]){
  if(!accepted||!trackPacedPaste(entry,block,run))root.NetworkToolkitTerminalExtras?.discardPacedPaste?.(entry,block);
 }
}
function macroCommands(macro){return (macro?.steps||[]).filter(s=>s&&!s.disabled&&(s.kind||'command')==='command').map(s=>s.text);}
// The backend owns execution and output capture for one-line-at-a-time pastes.
// A browser tab keeps the original paste boundary, but only accepted steps from
// the verified run are added to Last command, Last paste and macro shortcuts.
function trackPacedPaste(entry,item,run){
 if(!entry||!item||item.kind!=='paste'||!run?.id)return false;
 const target=(run.targets||[]).find(t=>t.id===entry.info?.id);
 if(!target||!Number.isSafeInteger(target.generation))return false;
 if(!entry._ntOutputHistory?.includes(item))return false;
 item.pacedRunId=run.id;item.pacedGeneration=target.generation;
 void collectPacedCaptures([run]);return true;
}
async function collectPacedCaptures(runs){
 if(typeof terminalSessions==='undefined'||!terminalSessions?.get)return;
 for(const run of runs){
  if(!run||running(run))continue;
  for(const target of run.targets||[]){
   const entry=terminalSessions.get(target.id);
   const block=entry?._ntOutputHistory?.find(i=>i.pacedRunId===run.id&&!i.pacedCapture);
   if(!block||block.pacedGeneration!==undefined&&block.pacedGeneration!==target.generation)continue;
   const key=run.id+'\\x00'+target.id;
   if(pacedPending.has(key))continue;
   pacedPending.add(key);
   try{
    const response=await call('/runs/'+encodeURIComponent(run.id)+'/capture?sessionId='+encodeURIComponent(target.id));
    const capture=response?.capture;
    if(!capture||capture.runId!==run.id||capture.sessionId!==target.id||
       terminalSessions.get(target.id)!==entry||!entry._ntOutputHistory?.includes(block))continue;
    if(!root.NetworkToolkitTerminalExtras?.completePacedPaste?.(entry,block,capture))continue;
    // Macro shortcuts (save Last command / Last batch as a macro) stay about
    // what the user typed, pasted or entered in Run commands; a Library
    // macro's commands only feed the output tools.
    if(run.macroId!=='literal-paste'&&run.macroId!=='send-commands')continue;
    const steps=capture.steps||[],last=[...steps].reverse().find(s=>s.command?.trim());
    const history=S.last.get(target.id)||{draft:'',cursor:0,commands:[],paste:''};
    const currentPaste=root.NetworkToolkitTerminalExtras?.current?.(entry,'last-paste');
    const currentCommand=root.NetworkToolkitTerminalExtras?.current?.(entry,'last-command');
    if(currentPaste===block)history.paste=redact(steps.map(s=>s.command).join('\n'));
    if(last&&currentCommand?.pacedCapture?.steps?.[0]?.index===last.index&&currentCommand?.pacedCapture?.steps?.[0]?.command===last.command){
     history.commands.push(redact(last.command).trim());
     if(history.commands.length>50)history.commands.splice(0,history.commands.length-50);
    }
    S.last.set(target.id,history);
   }catch(e){/* Preserve the run and retry after another normal refresh. */}
   finally{pacedPending.delete(key);}
  }
 }
}
function findMacro(id){return S.library.macros.find(m=>m.id===id);}
function moveMacroFolder(id){
 const macro=findMacro(id);if(!macro)return;
 modal('Move macro to folder','<div id="terminalMacroFolderMove"><p class="macro-error hidden" data-macro-error role="alert"></p><p>Choose a folder for <strong>'+html(macro.name)+'</strong>.</p>'+folderKit().inputHTML('terminalMacroMoveFolder',macro.folder,folderKit().names(S.library.macros))+'</div>',button('close','Cancel')+button('move-folder-confirm','Move','data-macro-id="'+html(id)+'"','btn primary'),false);
 S.folderMove={id,revision:S.library.revision,form:$('#terminalMacroFolderMove'),saving:false};$('#terminalMacroMoveFolder')?.focus();
}
async function confirmMacroFolderMove(id){
 const pending=S.folderMove;if(!pending||pending.id!==id||!pending.form?.isConnected||pending.saving)return;
 if(pending.revision!==S.library.revision||!findMacro(id)){error('The macro library changed. Reopen Move to folder and try again.');return;}
 const folder=folderKit().normalize($('#terminalMacroMoveFolder')?.value);pending.saving=true;
 try{await store({...S.library,macros:S.library.macros.map(m=>m.id===id?{...m,folder}:m)});if(S.folderMove===pending&&pending.form.isConnected)close();notify(folder?'Macro moved to '+folder+'.':'Macro moved to Unfiled.');}
 catch(err){if(err.status===409)await refresh(true);if(S.folderMove===pending&&pending.form.isConnected)error(err.message);else notify(err.message,'error');}
 finally{pending.saving=false;}
}
function popupMenu(items,anchor,event){
 removeMenu();const el=document.createElement('div');el.id='terminalMacroMenu';el.className='macro-context-menu';el.setAttribute('role','menu');el.innerHTML=items.map(([action,label,extra=''])=>button(action,label,extra+' role="menuitem"','macro-menu-item')).join('');document.body.append(el);const rect=anchor?.getBoundingClientRect?.(),size=el.getBoundingClientRect?.(),width=size?.width||218,height=size?.height||items.length*36+12;el.style.left=Math.max(8,Math.min(event?.clientX??rect?.left??8,(root.innerWidth||1200)-width-8))+'px';el.style.top=Math.max(8,Math.min(event?.clientY??rect?.bottom??8,(root.innerHeight||900)-height-8))+'px';S.menu=el;S.menuReturn=anchor?.closest?.('.macro-library-item')||anchor;if(anchor?.id==='terminalMacroMore')anchor.setAttribute('aria-expanded','true');el.querySelector('button')?.focus();
}
function menu(id,anchor,event){
 const m=findMacro(id);if(!m)return;popupMenu([['preview-confirm','Preview and run'],['edit','Edit'],['duplicate','Duplicate'],['move-folder','Move to folder'],['favorite',m.favorite?'Unpin':'Pin in Macros'],['export-one','Export'],['delete','Delete']].map(([action,label])=>[action,label,'data-macro-id="'+html(id)+'"']),anchor,event);
}
function removeMenu(restore=false){const previous=S.menuReturn;S.menu?.remove();S.menu=null;S.menuReturn=null;$('#terminalMacroMore')?.setAttribute('aria-expanded','false');if(restore&&previous?.isConnected)previous.focus();}
async function removeMacro(id,confirmed=false){const m=findMacro(id);if(!m)return;if(!confirmed&&prefs().terminalSessionConfirmDelete!==false){modal('Delete macro?','<p>Delete <strong>'+html(m.name)+'</strong> from the shared macro library?</p><p class="muted">Existing run output will remain available.</p>',button('close','Cancel')+button('delete-confirm','Delete','data-macro-id="'+html(id)+'"','btn danger'));return;}try{await store({...S.library,macros:S.library.macros.filter(m=>m.id!==id),bindings:S.library.bindings.filter(b=>b.macroId!==id)});if(confirmed)close();notify('Macro deleted.');}catch(err){error(err.message);}}
function exportMacros(macros){const ids=new Set(macros.map(m=>m.id));const data={format:'network-toolkit-macros',version:1,macros:macros.map(m=>model().normalize(m)),bindings:S.library.bindings.filter(b=>ids.has(b.macroId))};if(typeof download==='function')download(JSON.stringify(data,null,2),(macros.length===1?macros[0].name.replace(/[^\w.-]+/g,'-'):'network-toolkit-macros')+'.json','application/json');}
function importDialog(){modal('Import macros','<p>Import a Network Toolkit macro JSON file. Existing macros are kept; imported macros receive new IDs.</p><p class="muted">Choose shortcuts and startup bindings after importing. Imported macros run when you choose them.</p><label>Macro JSON file<input type="file" id="terminalMacroImport" accept=".json,application/json"></label><p class="macro-error hidden" data-macro-error role="alert"></p>',button('close','Cancel')+button('import-file','Import','','btn primary'));}
async function importFile(){try{const file=$('#terminalMacroImport')?.files?.[0];if(!file)throw new Error('Choose a macro JSON file.');const parsed=JSON.parse(await file.text()),items=Array.isArray(parsed)?parsed:parsed.macros;if(!Array.isArray(items)||!items.length)throw new Error('The file does not contain any macros.');const macros=items.map(item=>model().validate({...item,id:uid(),shortcut:''}));await store({...S.library,macros:S.library.macros.concat(macros)});close();notify('Imported '+macros.length+' macro'+(macros.length===1?'':'s')+'.');}catch(err){error(err.message);}}
async function control(id,action){try{const result=await call('/runs/'+encodeURIComponent(id)+'/control','POST',{action});S.runs=S.runs.map(r=>r.id===id?result.run:r);renderRuns();}catch(err){notify(err.message,'error');}}
function discardRunLinks(ids){
 if(!ids.length)return;const removed=new Set(ids);if(S.output&&removed.has(S.output.id))close();const result=$('#terminalMacroSendResult');if(result&&$$('[data-run]',result).some(el=>removed.has(el.dataset.run)))result.innerHTML='';
}
async function clearRuns(id=''){
 if(S.clearing||id&&running(S.runs.find(run=>run.id===id)||{}))return;S.clearing=true;renderRuns();
 try{const result=await call('/runs'+(id?'/'+encodeURIComponent(id):''),'DELETE'),ids=result.cleared||[];S.runsEpoch++;discardRunLinks(ids);const removed=new Set(ids);S.runs=S.runs.filter(run=>!removed.has(run.id));notify(ids.length===1?'Run cleared.':ids.length?ids.length+' runs cleared.':'No finished runs to clear.');}
 catch(err){notify(err.message,'error');}
 finally{S.clearing=false;renderRuns();}
}
async function showOutput(id,sessionId=''){
 const run=S.runs.find(r=>r.id===id);if(!run)return;S.output={id,sessionId,text:''};modal('Macro output: '+run.name,'<div class="macro-output"><label>Terminal<select data-macro-field="output-target"><option value="">All run terminals</option>'+(run.targets||[]).map(t=>'<option value="'+html(t.id)+'" '+(t.id===sessionId?'selected':'')+'>'+html(t.label||t.id)+'</option>').join('')+'</select></label><p class="macro-error hidden" data-macro-error role="alert"></p><label class="sr-only" for="terminalMacroOutput">Complete macro output</label><textarea id="terminalMacroOutput" readonly rows="18" spellcheck="false" placeholder="Loading complete run output…"></textarea></div>',button('output-select','Select all')+button('output-copy','Copy')+button('output-export','Export output')+button('close','Close'));
 try{const result=await call('/runs/'+encodeURIComponent(id)+'/output?format=json'+(sessionId?'&sessionId='+encodeURIComponent(sessionId):''));if(S.output?.id!==id||S.output.sessionId!==sessionId)return;S.output.text=typeof result==='string'?result:result.text||result.output||'';const field=$('#terminalMacroOutput');if(field)field.value=S.output.text;}catch(err){error(err.message);}
}
async function copyOutput(){const field=$('#terminalMacroOutput');if(!field)return;try{if(root.navigator?.clipboard?.writeText)await root.navigator.clipboard.writeText(field.value);else{field.select();if(!document.execCommand?.('copy'))throw new Error('Select the output and use your system copy shortcut.');}notify('Macro output copied.');}catch(err){error(err.message);}}
function visibleCommand(entry){
 try{const buffer=entry.xterm?.buffer?.normal||entry.xterm?.buffer?.active;if(!buffer)return '';let at=buffer.baseY+buffer.cursorY,line=buffer.getLine(at),text=line?.translateToString(true)||'';while(line?.isWrapped&&at>0){line=buffer.getLine(--at);text=(line?.translateToString(false)||'')+text;}const match=text.match(/^(?:[^\r\n]{0,160}[#>$%]\s*)(.*)$/);return match?match[1]:'';}catch{return '';}
}
function sensitivePrompt(entry){try{const b=entry.xterm?.buffer?.normal||entry.xterm?.buffer?.active;return /(?:password|passphrase|secret|token)\s*[:>]\s*$/i.test(b?.getLine(b.baseY+b.cursorY)?.translateToString(true)||'');}catch{return false;}}
function redact(text){return text.replace(/\b(password|passwd|secret|token|community)(\s+(?:\d+\s+)?)([^\s;]+)/ig,(_,name,space)=>name+space+'{{secret}}');}
function onInput(entry,data,origin='user'){
 if(!entry?.info?.id||typeof data!=='string'||!['user','keyboard','paste','terminal','input','edit'].includes(origin||'user'))return;
 const id=entry.info.id,rec=S.recording,track=S.last.get(id)||{draft:'',cursor:0,commands:[],paste:''};
 if(sensitivePrompt(entry)){track.draft='';track.cursor=0;S.last.set(id,track);return;}
 const normalized=data.replace(/\x1b\[200~|\x1b\[201~/g,'');if(origin==='paste')track.paste=redact(normalized.replace(/\r\n/g,'\n').replace(/\r/g,'\n').trimEnd());
 for(let i=0;i<normalized.length;i++){
  const c=normalized[i];if(c==='\x1b'){const seq=normalized.slice(i).match(/^\x1b\[([0-9;]*)([A-Za-z~])/);if(seq){if(seq[2]==='D')track.cursor=Math.max(0,track.cursor-1);else if(seq[2]==='C')track.cursor=Math.min(track.draft.length,track.cursor+1);else if(seq[2]==='H')track.cursor=0;else if(seq[2]==='F')track.cursor=track.draft.length;else if(seq[2]==='~'&&seq[1]==='3')track.draft=track.draft.slice(0,track.cursor)+track.draft.slice(track.cursor+1);i+=seq[0].length-1;}continue;}
  if(c==='\x03'||c==='\x1a'){track.draft='';track.cursor=0;if(rec?.sessionId===id&&!rec.paused)rec.steps.push({id:uid('step'),kind:'key',key:c==='\x03'?'Ctrl+C':'Ctrl+Z'});continue;}
  if(c==='\x7f'||c==='\b'){if(track.cursor>0){track.draft=track.draft.slice(0,track.cursor-1)+track.draft.slice(track.cursor);track.cursor--;}continue;}
  if(c==='\x15'){track.draft=track.draft.slice(track.cursor);track.cursor=0;continue;}
  if(c==='\r'||c==='\n'){if(c==='\n'&&normalized[i-1]==='\r')continue;const visible=visibleCommand(entry),command=redact(visible||track.draft).trim();if(command){track.commands.push(command);if(track.commands.length>50)track.commands.shift();if(rec?.sessionId===id&&!rec.paused)rec.steps.push({id:uid('step'),kind:'command',text:command});}track.draft='';track.cursor=0;continue;}
  if(c>=' '){track.draft=track.draft.slice(0,track.cursor)+c+track.draft.slice(track.cursor);track.cursor++;}
 }
 S.last.set(id,track);if(rec?.sessionId===id)renderRecording();
}
function onOutput(){/* Output capture is owned by the shared backend runner. */}
async function onConnected(entry,reconnected=false){
 sync();const id=entry?.info?.id,profileId=entry?.info?.profileId;if(!id||!profileId){if(!S.polling)refresh(false);return;}
 try{
  const [library,available]=await Promise.all([call('/library'),call('/targets')]);S.library={macros:(library.macros||[]).map(m=>model().normalize(m)),bindings:library.bindings||[],revision:library.revision};S.targets=available.targets||[];S.loaded=true;render();const target=S.targets.find(t=>t.id===id);if(!target)return;
  const key=id+':'+target.generation+':'+(reconnected?'reconnect':'connect');if(S.startup.has(key))return;S.startup.set(key,true);
  const bindings=S.library.bindings.filter(b=>b.profileId===profileId&&(reconnected?b.onReconnect:b.onConnect));
  for(const binding of bindings){
   const macro=findMacro(binding.macroId);if(!macro)continue;if(macro.parameters.some(p=>p.required&&(p.secret||!p.defaultValue))){notify('Startup macro '+macro.name+' needs parameter values. Run it from Macros.','error');continue;}
   const values=Object.fromEntries(macro.parameters.map(p=>[p.name,p.secret?'':p.defaultValue||'']));prepareRunView([target]);const blocks=noteRunBlocks([target],macroCommands(macro));let run;try{run=(await call('/runs','POST',{macro,targets:targetRefs([target]),values})).run;}catch(err){linkRunBlocks(blocks,null);throw err;}linkRunBlocks(blocks,run);S.runs=[run,...S.runs.filter(r=>r.id!==run.id)];renderRuns();
   // Startup bindings for one profile run in order; the backend owns execution.
   while(running(run)&&!S.disposed){await new Promise(resolve=>setTimeout(resolve,750));run=(await call('/runs/'+encodeURIComponent(run.id))).run;}
   if(run.state!=='completed'){notify('Startup macro '+macro.name+' '+run.state+'. Remaining startup macros were skipped.','error');break;}
  }
 }catch(err){notify('Startup macro: '+err.message,'error');}
}
function record(){
 if(S.recording){stopRecording();return;}const entry=current();if(!entry||entry.info.state!=='connected'){notify('Connect a terminal before recording.','error');return;}
 S.recording={sessionId:entry.info.id,label:entry.info.label||entry.info.host||entry.info.serialPort||entry.info.id,steps:[],paused:false};openView('library');renderRecording();notify('Recording commands from '+S.recording.label+'. Review variables before saving.');
}
function renderRecording(){
 const el=$('#terminalMacroRecording');if(!el)return;const rec=S.recording;el.classList.toggle('hidden',!rec);const b=$('#terminalMacroRecord');if(b)b.textContent=rec?'■ Stop':'● Record';
 if(rec){
  // Polls, terminal status changes and every input chunk can render this view.
  // Keep actionable nodes intact so updates cannot swallow a pointer click or
  // remove keyboard focus between keydown and the button's activation.
  if(!$('[data-macro-recording-status]',el))el.innerHTML='<strong><span class="macro-record-dot"></span><span data-macro-recording-status></span></strong><div class="macro-actions">'+button('record-pause','Pause')+button('record-stop','Stop & review')+button('record-discard',ico('trash'),'aria-label="Discard recording" title="Discard recording"','iconbtn')+'</div>';
  $('strong',el).title=rec.label;$('[data-macro-recording-status]',el).textContent=(rec.paused?'Paused':'Recording')+' · '+rec.steps.length+' steps';$('[data-macro-action="record-pause"]',el).textContent=rec.paused?'Resume':'Pause';
 }
 renderActivity();
}
function stopRecording(){
 const rec=S.recording;if(!rec)return;
 if(!rec.steps.length){S.recording=null;renderRecording();notify('No commands were recorded.');return;}
 // Review construction may fail (for example while its host is unavailable).
 // Retain the captured steps until the editor has actually opened so a retry
 // can recover them; a second Stop after success remains an inert no-op.
 const m=blank();m.name='Recorded task';m.steps=rec.steps;detectParameters(m);editor(m);if(!$('.macro-editor'))throw new Error('The macro review could not be opened. Your recording was kept; try Stop & review again.');S.recording=null;renderRecording();
}
function saveLast(kind='command'){
 const entry=current(),history=S.last.get(entry?.info?.id),text=kind==='paste'?history?.paste:history?.commands.at(-1);if(!text){notify('No '+(kind==='paste'?'command batch':'command')+' has been captured in this terminal yet.','error');return;}const m=blank();m.name=kind==='paste'?'Saved command list':text.slice(0,60);m.steps=model().fromCommands(redact(text));detectParameters(m);editor(m);
}
function onContextMenu(event){const item=event.target?.closest?.('.macro-library-item');if(!item)return;event.preventDefault();event.stopPropagation();menu(item.dataset.macroId,item,event);}
function onInputEvent(event){const el=event.target;if(el?.id==='terminalCommandPasteText'){if(S.commandReview)S.commandReview.error='';updateComposerReview();}if(el?.id==='terminalMacroCommand'){if(/[\r\n]/.test(el.value)&&!S.composerExpanded)S.composerExpanded=true;renderComposer();}if(el?.dataset?.macroField==='search'){S.query=el.value;renderLibrary();}if(el?.hasAttribute?.('data-macro-value')&&S.preview){S.preview.values[el.dataset.macroValue]=el.value;const expanded=$('#terminalMacroExpandedPreview');if(expanded)expanded.innerHTML=previewExpansion();}}
function onChange(event){
 const el=event.target;if(!el)return;const field=el.dataset?.macroField;
 if(el.id==='terminalCommandPasteMode')updateComposerReview();
 if(field==='target-mode'){S.mode=el.value;renderTargets();showTargetPicker(S.mode==='selected');}
 if(el.hasAttribute?.('data-macro-target')){S.mode='selected';el.checked?S.selected.add(el.dataset.macroTarget):S.selected.delete(el.dataset.macroTarget);renderTargets();}
 if(field==='confirmation'){prefs().terminalMacroConfirmation=el.value;if(typeof saveState==='function')saveState();}
 if(field==='folder'){S.folder=el.value;renderLibrary();}
 if(field==='output-target'&&S.output)showOutput(S.output.id,el.value);
 if(el.dataset?.macroStep==='kind'&&S.editor){readEditor();renderEditor();}
 if(el.dataset?.macroParam==='secret'&&S.editor){readEditor();$('#macroParameters').innerHTML=parameterHTML(S.editor.draft.parameters);}
}
function onKeyDown(event){
 if(event.target?.id==='terminalMacroMoveFolder'&&event.key==='Enter'){event.preventDefault();event.stopImmediatePropagation();void confirmMacroFolderMove(S.folderMove?.id);return;}
 if(event.key==='Escape'){const menu=!!S.menu,picker=!$('#terminalMacroTargetPicker')?.classList.contains('hidden');removeMenu(true);showTargetPicker(false);if(menu||picker){event.preventDefault();event.stopImmediatePropagation();if(!menu)$('#terminalMacroChooseTargets')?.focus();}return;}
 const item=event.target?.closest?.('.macro-library-item');if(item&&(event.key==='ContextMenu'||event.key==='F10'&&event.shiftKey)){event.preventDefault();event.stopImmediatePropagation();menu(item.dataset.macroId,item);return;}
 if(S.menu?.contains(event.target)&&['ArrowUp','ArrowDown','Home','End'].includes(event.key)){event.preventDefault();event.stopImmediatePropagation();const items=$$('button',S.menu),at=items.indexOf(event.target),next=event.key==='Home'?0:event.key==='End'?items.length-1:(at+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;items[next]?.focus();return;}
 if(event.target?.closest?.('.macro-panel-tabs')&&['ArrowLeft','ArrowRight','Home','End'].includes(event.key)){event.preventDefault();event.stopImmediatePropagation();S.view=event.key==='Home'?'library':event.key==='End'?'runs':S.view==='library'?'runs':'library';renderSidebarView();$('#terminalMacro'+(S.view==='library'?'Library':'Runs')+'Tab')?.focus();return;}
 if(event.target?.id==='terminalMacroCommand'&&event.key==='Enter'&&(event.ctrlKey||event.metaKey)){event.preventDefault();event.stopImmediatePropagation();send(true);return;}
 if(event.repeat||event.target?.closest?.('.modal'))return;
 let key=[event.ctrlKey?'Ctrl':'',event.altKey?'Alt':'',event.shiftKey?'Shift':'',event.metaKey?'Meta':'',event.key?.length===1?event.key.toUpperCase():event.key].filter(Boolean).join('+');const macro=S.library.macros.find(m=>{try{return m.shortcut&&shortcut(m.shortcut).toLowerCase()===key.toLowerCase();}catch{return false;}});if(macro){event.preventDefault();event.stopImmediatePropagation();preview(macro);}
}
async function onClick(event){
 const el=event.target?.closest?.('[data-macro-action]');if(!el){if(S.menu&&!S.menu.contains(event.target))removeMenu();if(!$('#terminalMacroTargetPicker')?.contains(event.target))showTargetPicker(false);return;}event.preventDefault();event.stopPropagation();if(el.disabled)return;const action=el.dataset.macroAction,id=el.dataset.macroId,m=id?findMacro(id):null,closeMore=action==='library-more'&&S.menuReturn===el,fromMenu=!!S.menu?.contains(el);removeMenu(fromMenu);if(action!=='choose-targets'&&!$('#terminalMacroTargetPicker')?.contains(el))showTargetPicker(false);
 try{switch(action){
 case'toggle':toggle();break;case'view-library':S.view='library';renderSidebarView();break;case'view-runs':S.view='runs';renderSidebarView();break;case'activity':openView(S.recording?'library':'runs');break;case'toggle-composer':setComposerVisible(prefs().terminalComposerCollapsed===true);break;case'expand-composer':S.composerExpanded=!S.composerExpanded;renderComposer();break;case'close':close();break;case'move-folder':moveMacroFolder(id);break;case'move-folder-confirm':await confirmMacroFolderMove(id);break;case'new':editor();break;case'edit':if(m)editor(m);break;case'preview':if(m)preview(m);break;case'preview-confirm':if(m)preview(m,true);break;
 case'library-more':if(!closeMore)popupMenu([['import','Import macros'],['export-all','Export library']],el);break;case'menu':menu(id,el);break;case'duplicate':if(m)editor({...clone(m),id:uid(),name:m.name+' copy',shortcut:''});break;
 case'favorite':if(m)await store({...S.library,macros:S.library.macros.map(x=>x.id===id?{...x,favorite:!x.favorite}:x)});break;
 case'delete':await removeMacro(id);break;case'delete-confirm':await removeMacro(id,true);break;case'export-one':if(m)exportMacros([m]);break;case'export-all':exportMacros(S.library.macros);break;
 case'import':importDialog();break;case'import-file':await importFile();break;case'refresh':await refresh(true);break;
 case'choose-targets':showTargetPicker();break;case'select-all':S.mode='selected';S.selected=new Set(S.targets.map(t=>t.id));renderTargets();break;case'select-none':S.mode='selected';S.selected.clear();renderTargets();break;
 case'send':await send(true);break;case'insert':await send(false);break;case'send-review':await sendComposerReview();break;case'resolve-send':resolveComposerSend();break;case'review-send':openComposerRecovery();break;case'save-editor':await saveEditor();break;case'run-preview':await runPreview();break;
 case'editor-steps':readEditor();S.editor.mode='steps';renderEditor();break;
 case'editor-commands':readEditor();if(S.editor.draft.steps.some(s=>s.kind!=='command'||s.disabled)){error('This macro contains advanced steps. Keep using Advanced steps to preserve them.');break;}S.editor.mode='commands';renderEditor();break;
 case'detect-params':readEditor();detectParameters(S.editor.draft);$('#macroParameters').innerHTML=parameterHTML(S.editor.draft.parameters);break;
 case'add-step':readEditor();S.editor.draft.steps.push({id:uid('step'),kind:'command',text:'',key:'Enter',delayMs:1000});renderEditor();break;
 case'step-up':case'step-down':{readEditor();const i=Number(el.dataset.index),j=i+(action==='step-up'?-1:1),steps=S.editor.draft.steps;if(j>=0&&j<steps.length)[steps[i],steps[j]]=[steps[j],steps[i]];renderEditor();break;}
 case'step-delete':readEditor();S.editor.draft.steps.splice(Number(el.dataset.index),1);renderEditor();break;
 case'clear-run':await clearRuns(el.dataset.run);break;case'clear-runs':await clearRuns();break;case'control':await control(el.dataset.run,el.dataset.control);break;case'output':await showOutput(el.dataset.run);break;case'output-select':$('#terminalMacroOutput')?.select();break;case'output-copy':await copyOutput();break;case'output-export':if(S.output&&typeof download==='function')download(S.output.text,'macro-output-'+S.output.id+'.txt','text/plain');break;
 case'record':record();break;case'record-stop':stopRecording();break;case'record-pause':if(S.recording){S.recording.paused=!S.recording.paused;renderRecording();}break;case'record-discard':S.recording=null;renderRecording();break;case'save-command':saveLast('command');break;case'save-paste':saveLast('paste');break;
 }}catch(err){error(err.message);}
}
function ownsPager(entry){return S.runs.some(run=>running(run)&&(run.targets||[]).some(t=>t.id===entry?.info?.id&&['running','paused'].includes(t.state)));}
function dispose(){S.disposed=true;pacedPending.clear();if(S.timer)clearTimeout(S.timer);S.timer=null;removeMenu();if(S.mounted){document.removeEventListener('click',onClick);document.removeEventListener('change',onChange);document.removeEventListener('input',onInputEvent);document.removeEventListener('keydown',onKeyDown,true);document.removeEventListener('contextmenu',onContextMenu);document.removeEventListener('terminal-sidebar-tab-change',onSidebarChange);}S.mounted=false;}
root.NetworkToolkitTerminalMacros={mount,sync,toggle,onInput,onOutput,onConnected,saveLast,record,dispose,requestRun:preview,refresh,ownsPager,pasteTarget,startPacedPaste,trackPacedPaste};
})(typeof window!=='undefined'?window:globalThis);
