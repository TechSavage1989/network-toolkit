/* Windows integration of the main window (App settings), docs/guide/editor.md
 * and docs/guide/settings-and-updates.md:
 * - Editor: "Use this copy's Text Editor in Windows". Register writes Setup's
 *   per-user registrations for this copy, Remove takes back what it wrote
 *   (cmd/network-toolkit/text_editor_registration.go). Replacing another
 *   copy's registration needs a second click. The installed program's
 *   registration is never changed from here.
 * - Updates: "Install the full version" (portable copy only). Find Setup of
 *   this version, download it after the user agreed, verified against
 *   SHA256SUMS, then start it after a second confirmation (full_install.go).
 * - Updates and Editor of the installed program, when its Setup registered the
 *   Text Editor for only some file types (text_editor_types.go): a notice whose
 *   "Run Setup" takes the same steps and then closes the app through its
 *   normal close, so that Setup can update the programs.
 * Shown only in the Windows main window: the standalone Text Editor and
 * Terminal have no App settings, and the Linux edition has no such section.
 * Nothing here writes anything without a click; the startup check only reads,
 * and offers to clean up a registration whose program was moved or deleted. */
(function(root){
'use strict';
const esc=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const bytes=n=>{n=Math.max(0,Number(n)||0);return n<1048576?Math.max(1,Math.round(n/1024))+' KiB':(n/1048576).toFixed(1)+' MiB';};

// The Text Editor section, from the status the engine reports.
function editorHTML(view){
 const data=view.data,s=data?.textEditor,busy=view.busy,dis=busy?' disabled':'';
 let body='<h4>Use this copy\'s Text Editor in Windows</h4><p class="help-line">Lets Windows offer this copy\'s Text Editor the way the installed program does: under <strong>Open with</strong> for every file, in <strong>Settings &gt; Apps &gt; Default apps</strong> for text, configuration, script and source files, and, if you want, as <strong>Edit with Network Toolkit Text Editor</strong> when you right-click a file. Only your Windows account is changed and no administrator approval is needed. Windows never makes it the default by itself: you choose in Windows.</p>';
 if(!data)return body+'<p class="help-line" role="status">'+esc(view.error||'Checking…')+'</p>';
 if(!s||data.error&&!s.state)return body+'<div class="notice warn" role="alert">'+esc(data.error||'The registration could not be read.')+'</div>';
 body+='<p class="help-line" id="windowsEditorStatus" role="status" data-state="'+esc(s.state)+'">'+esc(s.message)+'</p>';
 if(s.state==='this'&&s.openWithElsewhere)body+='<p class="help-line">Open with for files of other types still starts '+esc(s.openWithElsewhere)+', which another program registered; the listed types, Default apps and the right-click entry use this copy.</p>';
 if(s.canRegister&&!s.needsTakeover||s.state==='this')body+='<label class="toggle-row"><input type="checkbox" data-windows-editor-menu'+(view.menu??s.contextMenu?' checked':'')+dis+'><span><strong>Right-click menu: Edit with Network Toolkit Text Editor</strong><p>Adds the entry for every file. On Windows 11 it is under Show more options.</p></span></label>';
 const buttons=[];
 if(s.canRegister&&!s.needsTakeover)buttons.push('<button type="button" class="btn small" data-windows-editor="register"'+dis+'>'+(s.state==='this'?'Register again':'Register')+'</button>');
 if(s.canRegister&&s.needsTakeover&&!view.confirmTakeover)buttons.push('<button type="button" class="btn small" data-windows-editor="takeover"'+dis+'>Use this copy instead…</button>');
 if(s.canRemove)buttons.push('<button type="button" class="btn small ghost" data-windows-editor="'+(s.state==='this'?'remove':'cleanup')+'"'+(s.state==='this'?'':' data-owner="'+esc(s.owner||'')+'"')+dis+'>'+(s.state==='this'?'Remove':'Clean up')+'</button>');
 if(buttons.length)body+='<div class="button-row">'+buttons.join('')+'</div>';
 if(view.confirmTakeover)body+='<div class="mt" data-windows-editor-confirm><div class="notice info"><span>Replace the registration of '+esc(s.owner||'the other copy')+' with this copy? Windows will open files with this copy from now on, and the other copy shows that it is no longer registered.</span></div><label class="toggle-row"><input type="checkbox" data-windows-editor-menu'+(view.menu?' checked':'')+dis+'><span><strong>Right-click menu: Edit with Network Toolkit Text Editor</strong></span></label><div class="button-row"><button type="button" class="btn small primary" data-windows-editor="takeover-confirm"'+dis+'>Replace it</button><button type="button" class="btn small ghost" data-windows-editor="takeover-cancel"'+dis+'>Cancel</button></div></div>';
 if(s.state==='this')body+='<p class="help-line">Before you move or delete this folder, choose Remove. Otherwise Windows keeps pointing at the missing program and says it cannot find the app; another copy can then clean up the registration. Running Setup takes the registration over for the installed program.</p>';
 if(view.message)body+='<p class="help-line" role="status">'+esc(view.message)+'</p>';
 if(view.error)body+='<div class="notice warn mt" role="alert">'+esc(view.error)+'</div>';
 return body;
}

// The "Replace Windows Notepad" controls and the separate "default for text
// files" button, from the notepad status the engine reports (notepad_redirect.go).
function notepadHTML(view){
 const s=view.data?.notepad;
 if(!s||!s.supported)return '';
 const busy=view.busy,dis=busy?' disabled':'';
 let body='<h4>Replace Windows Notepad</h4><p class="help-line">Makes Windows open this copy\'s Text Editor wherever it would open Notepad, including when another program opens Notepad, by setting it as Notepad\'s launcher. This needs administrator approval. It does not change the Windows&nbsp;11 Store Notepad opened from its own Start menu tile. Restore Notepad puts it back.</p>';
 if(s.error)return body+'<div class="notice warn" role="alert">'+esc(s.error)+'</div>';
 let state;
 if(s.here)state='This copy now opens in place of Notepad.';
 else if(s.managed)state='Another Network Toolkit copy opens in place of Notepad'+(s.target?' ('+esc(s.target)+')':'')+'.';
 else if(s.foreign)state='Notepad is already redirected by another program'+(s.target?': '+esc(s.target):'')+'. Network Toolkit will not change it.';
 else state='Notepad opens normally.';
 body+='<p class="help-line" id="windowsNotepadStatus" role="status" data-state="'+(s.here?'here':s.managed?'other':s.foreign?'foreign':'off')+'">'+esc(state)+'</p>';
 if(!s.canSet&&!s.here&&!s.foreign&&s.reason)body+='<p class="help-line">'+esc(s.reason)+'</p>';
 const buttons=[];
 if(s.canSet)buttons.push('<button type="button" class="btn small" data-windows-notepad="set"'+dis+'>'+(s.managed&&!s.here?'Use this copy instead':'Replace Notepad with this copy')+'</button>');
 if(s.canRemove)buttons.push('<button type="button" class="btn small ghost" data-windows-notepad="remove"'+dis+'>Restore Notepad</button>');
 if(buttons.length)body+='<div class="button-row">'+buttons.join('')+'</div>';
 // The separate, unrelated Default apps control: make the editor the Windows
 // default for text files without redirecting Notepad. Windows asks the user
 // to choose; the app only opens the page.
 body+='<p class="help-line mt">Or make the Text Editor the Windows default for text files, without replacing Notepad. This opens Windows Settings, where you choose it yourself.</p><div class="button-row"><button type="button" class="btn small ghost" data-windows-notepad="default-apps"'+dis+'>Set as the Windows default for text files…</button></div>';
 if(view.notepadMessage)body+='<p class="help-line" role="status">'+esc(view.notepadMessage)+'</p>';
 if(view.notepadError)body+='<div class="notice warn mt" role="alert">'+esc(view.notepadError)+'</div>';
 return body;
}

// The install section, for a portable copy.
function installHTML(view){
 const data=view.data,i=data?.install,busy=view.busy||i?.busy,dis=busy?' disabled':'';
 if(!data||!i||!i.portable)return '';
 let body='<h4>Install the full version</h4><p class="help-line">The installed version adds Start menu entries for Network Toolkit, its Text Editor and its Terminal, lets Windows offer the Text Editor for files and the Terminal for SSH, Telnet and serial links, and comes with an uninstaller. It uses the same data folder, so your settings and saved data stay as they are. This portable copy is left where it is; you can close or delete it after installing.</p>';
 if(i.data?.note)body+='<p class="help-line" data-windows-install-data="'+(i.data.same?'same':'different')+'">'+esc(i.data.note)+'</p>';
 if(!i.supported)return body+'<p class="help-line">Setup runs on Windows x64.</p>';
 if(i.installed&&!view.reinstall){
  body+='<div class="notice info" data-windows-install-installed><span>Network Toolkit is already installed'+(i.installLocation?' at '+esc(i.installLocation):'')+'.'+(i.installedExists?'':' Its program file is missing; run Setup to repair it.')+'</span></div><div class="button-row">'+(i.installedExists?'<button type="button" class="btn small primary" data-windows-install="open-installed"'+dis+'>Open the installed program</button>':'')+'<button type="button" class="btn small ghost" data-windows-install="reinstall"'+dis+'>Reinstall or repair anyway</button></div>';
  return body+statusLines(view);
 }
 return body+setupSteps(view,false)+statusLines(view);
}

// Whether the engine found a Setup it offers: this version's, or a newer
// release's when this version's release has none (never an older one).
const setupOffered=(found,version)=>!!found&&(found.fallback?found.newer===true:found.version===version);

// The steps to Setup: find it, download and verify it after the first
// confirmation, start it after the second (full_install.go). Shared by the
// portable copy's "Install the full version" and the installed program's
// notice (refresh), whose start also closes Network Toolkit.
function setupSteps(view,refresh){
 const i=view.data.install,busy=view.busy||i.busy,dis=busy?' disabled':'';
 const found=i.found,download=i.download,p=i.progress;let body='';
 if(!download){
  if(!found)body+='<div class="button-row"><button type="button" class="btn small'+(refresh?' primary':'')+'" data-windows-install="find"'+dis+'>'+(refresh?'Run Setup '+esc(i.version)+'…':'Find Setup for version '+esc(i.version))+'</button></div>';
  else if(!setupOffered(found,i.version)){
   // Never offered by the engine; never shown as an update either.
   body+='<div class="notice warn" data-windows-install-none><span>No installer was found for version '+esc(i.version)+'.</span></div><div class="button-row"><button type="button" class="btn small ghost" data-windows-install="find"'+dis+'>Look again</button></div>';
  }else{
   // The wording follows the engine's comparison: a fallback is only ever a newer version.
   body+=found.fallback?'<div class="notice warn" data-windows-install-fallback><span>This copy is version '+esc(found.running||i.version)+'. Its release has no Windows Setup. The '+(found.beta?'beta':'stable')+' release '+esc(found.version)+' is newer and has one: installing it also updates the program from '+esc(found.running||i.version)+' to '+esc(found.version)+'.</span></div>':'<p class="help-line">Found '+esc(found.name)+' ('+bytes(found.size)+'), the Setup of this version, on the official release page.</p>';
   if(view.confirmDownload)body+='<div data-windows-install-confirm="download"><div class="notice info"><span>Download '+esc(found.name)+' ('+bytes(found.size)+') from the official release page and check it against the release\'s SHA256SUMS? Nothing is installed yet; Setup starts only when you choose to start it.</span></div><div class="button-row"><button type="button" class="btn small primary" data-windows-install="download-confirm" data-version="'+esc(found.version)+'"'+dis+'>Download and verify</button><button type="button" class="btn small ghost" data-windows-install="cancel"'+dis+'>Cancel</button></div></div>';
   else body+='<div class="button-row"><button type="button" class="btn small" data-windows-install="download"'+dis+'>Download Setup ('+bytes(found.size)+')…</button><button type="button" class="btn small ghost" data-windows-install="find"'+dis+'>Look again</button></div>';
  }
 }else{
  body+='<p class="help-line">'+esc(download.name)+' ('+bytes(download.size)+') was downloaded and matches the release\'s SHA256SUMS.</p><p class="help-line" style="overflow-wrap:anywhere">SHA-256: '+esc(download.sha256)+'</p>';
  // Setup of the installed program stops while one of its programs is open,
  // and closing this window does not close popped-out windows or the
  // standalone apps: the engine names them and refuses the start until they
  // are closed (full_install.go). The verified download is kept meanwhile.
  const others=Array.isArray(i.otherWindows)?i.otherWindows:[];
  if(!i.started&&others.length)body+='<div class="notice warn" data-windows-install-blocked><span>Close all Network Toolkit windows first, including popped-out Text Editor and Terminal windows and the separate Text Editor and Terminal programs. Still open: '+others.map(esc).join(', ')+'. Setup starts only when they are closed; the download is kept.</span></div><div class="button-row"><button type="button" class="btn small" data-windows-install="check"'+dis+'>Check again</button><button type="button" class="btn small ghost" data-windows-install="discard"'+dis+'>Delete the download</button></div>';
  else if(i.started)body+=refresh?'<div class="notice info" data-windows-install-started><span>Setup is running in its own window. Network Toolkit closes so that Setup can update it; choose Install in Setup once it has closed. Your settings and saved data stay.</span></div>':'<div class="notice info" data-windows-install-started><span>Setup is running in its own window. When it has finished, open Network Toolkit from the Start menu. You can then close this portable copy and delete its folder; your settings and saved data stay in the data folder.</span></div>';
  else if(view.confirmStart)body+=refresh?'<div data-windows-install-confirm="start"><div class="notice info"><span>Start Network Toolkit Setup '+esc(download.version)+' now? Network Toolkit then closes so that Setup can update it: you are asked about unsaved documents first, and your settings and saved data stay. Close the separate Text Editor and Terminal windows too. Setup asks before it changes anything.</span></div><div class="button-row"><button type="button" class="btn small primary" data-windows-install="start-confirm" data-version="'+esc(download.version)+'"'+dis+'>Start Setup and close Network Toolkit</button><button type="button" class="btn small ghost" data-windows-install="cancel"'+dis+'>Cancel</button></div></div>':'<div data-windows-install-confirm="start"><div class="notice info"><span>Start Network Toolkit Setup '+esc(download.version)+' now? It opens in its own window and asks before it installs anything. This copy keeps running.</span></div><div class="button-row"><button type="button" class="btn small primary" data-windows-install="start-confirm" data-version="'+esc(download.version)+'"'+dis+'>Start Setup</button><button type="button" class="btn small ghost" data-windows-install="cancel"'+dis+'>Cancel</button></div></div>';
  else body+='<div class="button-row"><button type="button" class="btn small primary" data-windows-install="start"'+dis+'>Start Setup…</button><button type="button" class="btn small ghost" data-windows-install="discard"'+dis+'>Delete the download</button></div>';
 }
 if(p&&(p.phase==='checksums'||p.phase==='download'||p.phase==='verifying')){
  const total=Number(p.total)||0,received=Number(p.received)||0,known=p.phase==='download'&&total>0&&received<=total;
  const label={checksums:'Preparing download',download:'Downloading Setup',verifying:'Verifying Setup'}[p.phase];
  body+='<div class="app-update-progress" data-windows-install-progress><div class="row between gap6"><span>'+label+'</span>'+(p.phase==='download'?'<span>'+(known?bytes(received)+' of '+bytes(total)+' ('+Math.floor(received/total*100)+'%)':bytes(received)+' received')+'</span>':'')+'</div><progress aria-label="'+label+'"'+(known?' value="'+received+'" max="'+total+'"':'')+'></progress></div>';
 }
 return body;
}

// The installed program whose Setup registered the Text Editor for only some
// file types (Setup up to 1.21.43; an update from inside the app does not
// change what Windows has registered, text_editor_types.go): a plain notice in
// App settings > Updates (heading) and > Editor, with the steps to run this
// version's verified Setup, which then closes the app through its normal close.
function typesHTML(view,heading){
 const data=view.data,i=data?.install,t=data?.types;
 if(!data||!i||i.portable||!t)return '';
 const added=Number(t.added)>0?'<p class="help-line" data-windows-types-added>After the update, Windows also offers the Text Editor for '+Number(t.added)+' more file '+(Number(t.added)===1?'type':'types')+'.</p>':'';
 if(t.setupNeeded!==true)return added;
 let body=(heading?'<h4>Windows integration</h4>':'')+'<div class="notice warn" data-windows-types-notice><span>Windows lists the Text Editor for only some file types. Run Setup '+esc(i.version)+' once to update Windows integration (your settings and data stay).</span></div>'+added;
 if(!i.supported)return body+'<p class="help-line">Setup runs on Windows x64.</p>';
 return body+setupSteps(view,true)+statusLines(view);
}
function statusLines(view){return (view.message?'<p class="help-line" role="status">'+esc(view.message)+'</p>':'')+(view.error?'<div class="notice warn mt" role="alert">'+esc(view.error)+'</div>':'');}

if(typeof module==='object'&&module.exports){module.exports={editorHTML,notepadHTML,installHTML,typesHTML};return;}
const document=root.document;if(!document)return;
// The page's globals (index.html): status, api, state, toast.
const mainWindow=()=>{try{return typeof status!=='undefined'&&!!status&&status.os==='windows'&&status.windowMode==='main';}catch{return false;}};
const call=(path,method,body)=>typeof api==='function'?api(path,method,body):Promise.reject(new Error('The app is not ready.'));
const channel=()=>{try{return typeof state!=='undefined'&&state?.appUpdatePreferences?.beta===true?'beta':'stable';}catch{return 'stable';}};
const editorView={data:null,busy:false,error:'',message:'',menu:null,confirmTakeover:false,notepadMessage:'',notepadError:''};
const installView={busy:false,error:'',message:'',reinstall:false,confirmDownload:false,confirmStart:false};
let shared=null;
// Both sections stay hidden until the engine says it supports them (the
// Windows main window); a read that fails is shown in the Editor section.
function render(){
 installView.data=editorView.data=shared;
 const supported=shared?.supported===true;
 const e=document.getElementById('windowsTextEditorSettings');if(e){e.innerHTML=supported||editorView.error?editorHTML(editorView)+(supported?notepadHTML(editorView)+typesHTML(installView,false):''):'';e.hidden=!e.innerHTML;}
 const i=document.getElementById('windowsFullInstall');if(i){i.innerHTML=supported?installHTML(installView)||typesHTML(installView,true):'';i.hidden=!i.innerHTML;}
 document.querySelector('[data-windows-editor-confirm],[data-windows-install-confirm]')?.scrollIntoView?.({block:'nearest'});
}
async function refresh(){
 try{shared=await call('/windows-integration');}
 catch(error){if(shared?.supported===true)editorView.error='The Windows registration could not be read: '+(error.message||error);}
 render();return shared;
}
function inject(){
 if(!mainWindow())return;
 const editor=document.querySelector('[data-settings-panel="editor"]'),updates=document.querySelector('[data-settings-panel="updates"]');
 let added=false;
 if(editor&&!editor.querySelector('#windowsTextEditorSettings')){const block=document.createElement('section');block.id='windowsTextEditorSettings';block.className='data-section';const heading=editor.querySelector(':scope>h3');if(heading)heading.after(block);else editor.prepend(block);added=true;}
 if(updates&&!updates.querySelector('#windowsFullInstall')){const block=document.createElement('section');block.id='windowsFullInstall';block.className='data-section';updates.append(block);added=true;}
 if(added){editorView.message='';editorView.error='';installView.message='';installView.error='';render();void refresh();}
}
async function editorAction(action,owner){
 const menu=document.querySelector('[data-windows-editor-menu]');if(menu)editorView.menu=menu.checked;
 if(action==='takeover'){editorView.confirmTakeover=true;editorView.menu=!!shared?.textEditor?.contextMenu;render();return;}
 if(action==='takeover-cancel'){editorView.confirmTakeover=false;render();return;}
 editorView.busy=true;editorView.error='';editorView.message='';render();
 try{
  // Clean up names the program the user saw; the engine refuses if the
  // registration has changed since (security review 11).
  if(action==='cleanup'){const result=await call('/windows-integration/text-editor/cleanup','POST',{owner:owner??''});shared={...shared,textEditor:result.textEditor};editorView.message='The registration of the missing program was removed.';}
  else if(action==='remove'){const result=await call('/windows-integration/text-editor/remove','POST',{});shared={...shared,textEditor:result.textEditor};editorView.message=result.textEditor?.state==='none'?'Removed. Windows no longer offers this copy\'s Text Editor.':'Removed what this registration had written.';}
  else{const result=await call('/windows-integration/text-editor/register','POST',{contextMenu:editorView.menu===true,takeover:action==='takeover-confirm'});shared={...shared,textEditor:result.textEditor};editorView.message='Registered. Choose Network Toolkit Text Editor in Open with or in Settings > Apps > Default apps to use it.';}
  editorView.confirmTakeover=false;
 }catch(error){editorView.error=error.message||String(error);}
 finally{editorView.busy=false;editorView.menu=null;await refresh();}
}
// Set, remove or open Default apps for Notepad. Set and remove raise the
// Windows administrator prompt in the engine's one-shot; the status is read
// again afterwards (notepad_redirect.go).
async function notepadAction(action){
 editorView.busy=true;editorView.notepadError='';editorView.notepadMessage='';render();
 try{
  const result=await call('/windows-integration/notepad-redirect','POST',{action});
  if(result?.notepad)shared={...shared,notepad:result.notepad};
  if(action==='set')editorView.notepadMessage='Done. Windows now opens this copy\'s Text Editor in place of Notepad.';
  else if(action==='remove')editorView.notepadMessage='Done. Windows Notepad is restored.';
  else editorView.notepadMessage='Windows Default apps opened. Choose Network Toolkit Text Editor there to set it as the default for text files.';
 }catch(error){editorView.notepadError=error.message||String(error);}
 finally{editorView.busy=false;await refresh();}
}
let progressTimer=null;
function watchProgress(on){
 if(progressTimer){root.clearTimeout(progressTimer);progressTimer=null;}
 if(!on)return;
 const tick=async()=>{try{const data=await call('/windows-integration');if(installView.busy){shared=data;render();}}catch{}if(installView.busy)progressTimer=root.setTimeout(tick,400);};
 progressTimer=root.setTimeout(tick,400);
}
// The installed program's notice runs Setup and then closes the app, so that
// Setup can replace the programs (it refuses while one of them is open). The
// close is the app's own: it asks about unsaved documents and saves settings,
// and the user can keep the app open.
const refreshing=()=>shared?.install?.portable===false&&shared?.types?.setupNeeded===true;
async function closeForSetup(){
 installView.message='Setup is running in its own window. Network Toolkit is closing so that Setup can update it.';render();
 let closed=false;
 try{const close=root.__networkToolkitClose;closed=typeof close==='function'&&await close()===true;}catch{}
 if(!closed){installView.message='Setup is running in its own window. Close Network Toolkit, and its separate Text Editor and Terminal windows, before you choose Install in Setup.';render();}
}
async function installAction(action,version){
 if(action==='reinstall'){installView.reinstall=true;render();return;}
 if(action==='download'){installView.confirmDownload=true;render();return;}
 if(action==='start'){installView.confirmStart=true;render();return;}
 if(action==='check'){installView.error='';installView.message='';installView.busy=true;render();try{await refresh();}finally{installView.busy=false;render();}return;}
 if(action==='cancel'){installView.confirmDownload=installView.confirmStart=false;render();return;}
 installView.busy=true;installView.error='';installView.message='';render();
 const notice=refreshing();let closeAfter=false;
 try{
  let result;
  // The notice's steps ask each confirmation as soon as the step before it is done.
  if(action==='find'){installView.message='Looking for Setup on the official release page…';render();result=await call('/windows-integration/full-install/find','POST',{channel:channel()});installView.message='';if(notice&&setupOffered(result?.install?.found,result?.install?.version))installView.confirmDownload=true;}
  else if(action==='download-confirm'){installView.confirmDownload=false;installView.message='Downloading and verifying Setup. Nothing is installed.';watchProgress(true);result=await call('/windows-integration/full-install/download','POST',{version,confirm:true});installView.message='Setup was downloaded and verified.';if(notice&&result?.install?.download)installView.confirmStart=true;}
  else if(action==='start-confirm'){installView.confirmStart=false;result=await call('/windows-integration/full-install/start','POST',{version,confirm:true});installView.message='';closeAfter=notice&&result?.install?.started===true;}
  else if(action==='discard'){result=await call('/windows-integration/full-install/discard','POST',{});installView.message='The downloaded Setup was deleted.';}
  else if(action==='open-installed'){await call('/windows-integration/open-installed','POST',{confirm:true});installView.message='The installed program is starting. You can close this portable copy.';}
  if(result?.install)shared={...shared,install:result.install};
 }catch(error){installView.error=(action==='download-confirm'?'Setup was not downloaded: ':action==='find'?'Setup could not be found: ':'')+(error.message||String(error));installView.message='';}
 finally{installView.busy=false;watchProgress(false);await refresh();
  // A start refused because other windows are open is said once, by the notice that names them.
  // The confirmation comes back once they are closed (Check again).
  if(action==='start-confirm'&&shared?.install?.otherWindows?.length){installView.error='';installView.confirmStart=true;render();}
  if(closeAfter)await closeForSetup();}
}
document.addEventListener('click',event=>{
 const editor=event.target.closest?.('[data-windows-editor]');
 if(editor&&!editor.disabled){event.preventDefault();void editorAction(editor.dataset.windowsEditor,editor.dataset.owner);return;}
 const notepad=event.target.closest?.('[data-windows-notepad]');
 if(notepad&&!notepad.disabled){event.preventDefault();void notepadAction(notepad.dataset.windowsNotepad);return;}
 const install=event.target.closest?.('[data-windows-install]');
 if(install&&!install.disabled){event.preventDefault();void installAction(install.dataset.windowsInstall,install.dataset.version);return;}
 const clean=event.target.closest?.('[data-windows-cleanup]');
 if(clean){event.preventDefault();const toast=clean.closest('.toast');if(clean.dataset.windowsCleanup==='later'){toast?.remove();return;}
  clean.disabled=true;call('/windows-integration/text-editor/cleanup','POST',{owner:clean.dataset.owner??''}).then(result=>{shared={...shared,textEditor:result.textEditor};toast?.remove();notify('The registration of the missing program was removed.');render();},error=>{toast?.remove();notify('The registration could not be cleaned up: '+(error.message||error),'error');});}
},true);
document.addEventListener('change',event=>{if(event.target.matches?.('[data-windows-editor-menu]'))editorView.menu=event.target.checked;});
function notify(message,kind){try{if(typeof toast==='function')toast(message,kind);}catch{}}
// Startup: read only. A registration that names a program that no longer
// exists is offered for clean up once per run, as a notice that never covers
// a dialog.
let checked=false;
async function startupCheck(attempt=0){
 if(checked)return;
 if(!mainWindow()){if(attempt<60)root.setTimeout(()=>startupCheck(attempt+1),1000);return;}
 checked=true;
 let data;try{data=await call('/windows-integration');}catch{return;}
 shared=data;const s=data?.textEditor;
 if(!s||!(s.state==='other'||s.state==='unrecorded')||!s.ownerMissing)return;
 const host=document.getElementById('toastStack');if(!host)return;
 const box=document.createElement('div');box.className='toast info';box.id='windowsEditorCleanup';box.setAttribute('role','status');
 box.innerHTML='<span>Windows still offers a Network Toolkit Text Editor at '+esc(s.owner||'a missing location')+', which no longer exists. Clean up that registration?</span><button type="button" class="btn small" data-windows-cleanup="now" data-owner="'+esc(s.owner||'')+'">Clean up</button><button type="button" class="btn small ghost" data-windows-cleanup="later">Not now</button>';
 host.append(box);
}
const watch=()=>{const target=document.getElementById('modalRoot');if(!target){root.setTimeout(watch,500);return;}new MutationObserver(()=>inject()).observe(target,{childList:true,subtree:true});};watch();
root.addEventListener('load',()=>root.setTimeout(()=>startupCheck(),1500));
root.NetworkToolkitWindowsIntegration=Object.freeze({inject,refresh,startupCheck,editorHTML,notepadHTML,installHTML});
})(typeof window==='object'?window:globalThis);
