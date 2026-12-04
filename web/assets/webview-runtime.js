/* Own window on Windows Server (webview_runtime_install.go). When Windows
 * lacks Microsoft's WebView2 Runtime (Windows Server never gets it), the app
 * opens in an Edge or Chrome window. This notice offers to install the
 * runtime, on the user's click only, then to restart Network Toolkit in its own
 * window. "Not now" hides it until the next start. Nothing here runs in the
 * native window or outside Windows. */
(function(root){
'use strict';
const document=root.document;
const escape=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'})[c]);
function size(bytes){return bytes>=1048576?(bytes/1048576).toFixed(1)+' MB':Math.max(1,Math.round(bytes/1024))+' KB';}
function html(s){
 const phase=s.phase||'';
 if(phase==='downloading')return '<h3 role="status">Downloading Microsoft\'s WebView2 installer</h3>'+(s.total?'<progress max="'+s.total+'" value="'+(s.received||0)+'" aria-label="Download progress"></progress><p>'+size(s.received||0)+' of '+size(s.total)+'</p>':'<p>Starting the download…</p>');
 if(phase==='verifying'||phase==='installing')return '<h3 role="status">Installing the WebView2 Runtime</h3><p>Microsoft\'s installer is running. This usually takes a minute or two. You can keep working.</p>';
 if(phase==='done'||s.installed&&s.restartAvailable)return '<h3 role="status">Ready to open in its own window</h3><p>The WebView2 Runtime is installed. Restart Network Toolkit to leave this browser window. Settings, saved connections and unsaved Text Editor work are kept; connected terminal sessions disconnect.</p><div class="button-row"><button type="button" class="btn small ghost" data-webview-runtime="later">Later</button><button type="button" class="btn small primary" data-webview-runtime="restart">Restart now</button></div>';
 const failed=phase==='failed'?'<p class="webview-runtime-error" role="alert">'+escape(s.message)+'</p>':'';
 const from=s.file?'Network Toolkit will use the installer it found at '+escape(s.file)+'.':s.embedded?'Network Toolkit carries Microsoft\'s small WebView2 installer, which gets the runtime from Microsoft\'s update servers.':'Network Toolkit downloads Microsoft\'s small WebView2 installer (about 2 MB).';
 return '<h3 role="status">'+(phase==='failed'?'The WebView2 Runtime was not installed':'Open Network Toolkit in its own window')+'</h3>'+
  '<p>This computer does not have Microsoft\'s WebView2 Runtime (Windows Server never includes it), so Network Toolkit opens in a browser window. '+from+'</p>'+failed+
  '<div class="button-row"><button type="button" class="btn small ghost" data-webview-runtime="later">Not now</button><button type="button" class="btn small primary" data-webview-runtime="install">'+(phase==='failed'?'Try again':'Open in its own window')+'</button></div>';
}
if(typeof module==='object'&&module.exports)module.exports={html};
if(!document)return;
const statusOf=()=>{try{return typeof status!=='undefined'?status:null;}catch{return null;}};
const call=(method,body)=>typeof api==='function'?api('/webview-runtime',method,body):Promise.reject(new Error('The app is not ready.'));
let state=null,dismissed=false,busy=false,timer=0,checked=false;
function css(){
 if(document.getElementById('webviewRuntimeStyle'))return;
 const style=document.createElement('style');style.id='webviewRuntimeStyle';
 style.textContent='.webview-runtime-notice{position:fixed;right:23px;bottom:22px;z-index:190;width:380px;max-width:calc(100vw - 32px);border:1px solid var(--border);border-top:3px solid var(--accent);border-radius:12px;background:var(--panel);box-shadow:var(--shadow);padding:14px 16px;font-size:12px;display:flex;flex-direction:column;gap:8px}'+
  '.webview-runtime-notice.is-done{border-top-color:var(--good)}.webview-runtime-notice.is-failed{border-top-color:var(--bad)}.webview-runtime-notice h3{font-size:14px;font-weight:650}.webview-runtime-notice p{color:var(--muted);font-size:11px;line-height:1.55;overflow-wrap:anywhere}'+
  '.webview-runtime-notice .webview-runtime-error{color:var(--bad)}.webview-runtime-notice progress{width:100%;height:8px}.webview-runtime-notice .button-row{display:flex;gap:8px;justify-content:flex-end;flex-wrap:wrap}';
 document.head.append(style);
}
function eligible(){const s=statusOf();return !!s&&s.os==='windows'&&(s.uiHost==='browser-window'||s.uiHost==='browser-tab');}
function render(){
 let notice=document.getElementById('webviewRuntimeNotice');
 const show=state&&state.offer&&!dismissed;
 if(!show){notice?.remove();return;}
 css();
 if(!notice){notice=document.createElement('section');notice.id='webviewRuntimeNotice';notice.className='webview-runtime-notice';notice.setAttribute('aria-label','Open in its own window');document.body.append(notice);}
 const focused=document.activeElement?.closest?.('#webviewRuntimeNotice')?document.activeElement.dataset.webviewRuntime:'';
 const markup=html(state);
 if(notice.__markup!==markup){notice.innerHTML=markup;notice.__markup=markup;if(focused)notice.querySelector('[data-webview-runtime="'+focused+'"]')?.focus();}
 notice.classList.toggle('is-done',state.phase==='done'||!!state.installed);notice.classList.toggle('is-failed',state.phase==='failed');
}
async function refresh(){
 try{state=await call('GET');}catch{return;}
 render();
 clearTimeout(timer);
 if(['downloading','verifying','installing'].includes(state?.phase))timer=setTimeout(refresh,800);
}
async function install(){
 if(busy)return;busy=true;
 try{
  const from=state?.file?'the WebView2 installer found at '+state.file:state?.embedded?'Microsoft\'s WebView2 installer, which it carries,':'Microsoft\'s WebView2 installer from Microsoft\'s website';
  const ok=await root.NetworkToolkitDialogs.confirm({title:'Install the Microsoft Edge WebView2 Runtime',acceptLabel:'Install',message:'Network Toolkit opens in its own window through Microsoft\'s WebView2 Runtime, a free Windows component that Microsoft keeps up to date. Network Toolkit uses '+from+', starts it only after Windows confirms it is signed by Microsoft, and installs it silently for your account (no administrator approval is needed). Then you can restart Network Toolkit in its own window. Your settings and saved data stay as they are.'});
  if(!ok)return;
  state=await call('POST',{action:'install',confirm:true});render();refresh();
 }catch(error){state={...(state||{}),offer:true,phase:'failed',message:error.message||String(error)};render();}
 finally{busy=false;}
}
async function restart(){
 if(busy)return;busy=true;
 try{
  const started=await call('POST',{action:'restart',confirm:true});
  if(!started?.started)return;
  if(typeof closeApp==='function'&&await closeApp())return;
  try{await call('POST',{action:'cancel'});}catch{}
  if(typeof toast==='function')toast('Network Toolkit stays open; it did not restart.');
 }catch(error){if(typeof toast==='function')toast(error.message||String(error),'error');}
 finally{busy=false;}
}
document.addEventListener('click',event=>{
 const button=event.target.closest?.('[data-webview-runtime]');if(!button)return;event.preventDefault();
 const action=button.dataset.webviewRuntime;
 if(action==='later'){dismissed=true;render();}
 else if(action==='install')void install();
 else if(action==='restart')void restart();
});
function start(){
 if(checked)return;
 if(!statusOf()?.os){root.setTimeout(start,1000);return;}
 checked=true;if(eligible())void refresh();
}
if(document.readyState==='complete')start();else root.addEventListener('load',start);
root.NetworkToolkitWebViewRuntime=Object.freeze({refresh,render,state:()=>state});
})(typeof window!=='undefined'?window:globalThis);
