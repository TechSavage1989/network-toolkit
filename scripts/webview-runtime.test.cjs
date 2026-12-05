'use strict';
// The notice that offers Microsoft's WebView2 Runtime when Windows lacks it
// (web/assets/webview-runtime.js; cmd/network-toolkit/webview_runtime_install.go).
const test=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const {html}=require('../web/assets/webview-runtime.js');

test('offers the install and names a file the user placed',()=>{
 const plain=html({offer:true,phase:''});
 assert.match(plain,/Open Network Toolkit in its own window/);
 assert.match(plain,/data-webview-runtime="install"/);
 assert.match(plain,/data-webview-runtime="later"/);
 assert.match(plain,/about 2 MB/);
 assert.match(html({offer:true,phase:'',embedded:true}),/carries Microsoft's small WebView2 installer/);
 const file=html({offer:true,phase:'',file:'C:\\Users\\a\\Downloads\\MicrosoftEdgeWebView2RuntimeInstallerX64.exe'});
 assert.match(file,/found at C:\\Users\\a\\Downloads\\MicrosoftEdgeWebView2RuntimeInstallerX64\.exe/);
});

test('shows progress, failure and the restart',()=>{
 assert.match(html({phase:'downloading',received:1048576,total:2097152}),/<progress max="2097152" value="1048576"[^>]*aria-label="Download progress"><\/progress><p>1\.0 MB of 2\.0 MB/);
 assert.match(html({phase:'installing'}),/Installing the WebView2 Runtime/);
 const failed=html({offer:true,phase:'failed',message:'blocked <img src=x onerror=alert(1)>'});
 assert.match(failed,/role="alert">blocked &lt;img src=x onerror=alert\(1\)&gt;/);
 assert.match(failed,/Try again/);
 const done=html({offer:true,phase:'done',installed:true,restartAvailable:true});
 assert.match(done,/data-webview-runtime="restart"/);
 assert.doesNotMatch(done,/data-webview-runtime="install"/);
});

test('the page loads it and the engine serves it',()=>{
 const root=path.join(__dirname,'..');
 assert.match(fs.readFileSync(path.join(root,'web/index.html'),'utf8'),/<script src="assets\/webview-runtime\.js"><\/script>/);
 assert.match(fs.readFileSync(path.join(root,'cmd/network-toolkit/web_assets.go'),'utf8'),/"\/assets\/webview-runtime\.js"/);
});
