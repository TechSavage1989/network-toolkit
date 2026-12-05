// Writes internal/nativeui/syntax/testdata/spans.json: samples coloured by the
// page's own Prism (as editor-language-worker.js renders them), which the
// native port must reproduce (TestSpansMatchThePage).
//   node scripts/prism-spans.cjs
'use strict';
const fs=require('fs'),path=require('path'),vm=require('vm');
const root=path.resolve(__dirname,'..'),assets=path.join(root,'web/assets');
const ctx={console};ctx.self=ctx;vm.createContext(ctx);
for(const f of ['editor-vendor/prism.js','editor-vendor/languages.js','network-config-language.js','editor-languages.js'])vm.runInContext(fs.readFileSync(path.join(assets,f),'utf8'),ctx,{filename:f});
vm.runInContext(`Prism.languages.jsonc=Prism.languages.extend('json',{'comment':{pattern:/\\/\\/[^\\n]*|\\/\\*[\\s\\S]*?(?:\\*\\/|$)/,greedy:true}});
Prism.languages.registry={comment:/^[\\t ]*;.*/m,keyword:/^Windows Registry Editor Version[^\\n]*/m,property:/^\\[[^\\n]*\\]/m,string:/"(?:\\\\.|[^"\\\\])*"/,number:/\\b(?:dword|hex)(?:\\([a-f\\d]+\\))?:[a-f\\d,\\\\\\s]+/i};`,ctx);
const tokenKind={comment:'comment',prolog:'comment',doctype:'comment',cdata:'string',string:'string',char:'string','template-string':'string','raw-string':'string',regex:'string','attr-value':'string',url:'string',keyword:'keyword',boolean:'keyword',builtin:'keyword',tag:'keyword',important:'keyword',number:'number',property:'property','attr-name':'property',variable:'variable',parameter:'property',function:'function','class-name':'type',namespace:'type',operator:'operator',punctuation:'punctuation',selector:'property',constant:'number',symbol:'number',deleted:'comment',inserted:'string',title:'keyword'};
function spans(text,id){const P=ctx.Prism,out=[];let at=0;
 const walk=(tokens,kind)=>{for(const t of tokens){if(typeof t==='string'){if(kind)push(at,at+t.length,kind);at+=t.length;continue;}
  const k=tokenKind[t.type]||[t.alias||[]].flat().map(a=>tokenKind[a]).find(Boolean)||kind;
  if(Array.isArray(t.content))walk(t.content,k);else{if(k)push(at,at+t.content.length,k);at+=t.content.length;}}};
 const push=(f,e,k)=>{if(e<=f)return;const l=out[out.length-1];if(l&&l[2]===k&&l[1]===f)l[1]=e;else out.push([f,e,k]);};
 walk(P.tokenize(text,P.languages[id]),'');return out;}
const samples=[
 ['javascript','web/assets/editor-find.js'],['css','web/assets/editor-find.css'],['markup','web/index.html'],
 ['go','internal/nativeui/syntax/jsregex.go'],['python','scripts/github_release.py'],['bash','build.sh'],
 ['powershell','scripts/installer/verify-windows.ps1'],['batch','BUILD_WINDOWS.cmd'],['nsis','scripts/installer/windows.nsi'],
 ['yaml','.github/workflows/checks.yml'],['json','web/assets/editor-vendor/SOURCE.json'],['markdown','README.md'],
 ['ini',null,'; made-up settings\n[server]\nhost = 192.0.2.10\nport=8080 ; inline\n\n[paths]\nroot="C:\\\\Data"\n'],
 ['sql',null,"SELECT id, name FROM hosts WHERE addr = '192.0.2.1' -- one host\nAND port IN (22, 23) /* ssh or telnet */;\n"],
 ['diff',null,'--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n-old line\n+new line\n context\n'],
 ['registry',null,'Windows Registry Editor Version 5.00\n\n[HKEY_CURRENT_USER\\Software\\Example]\n"Name"="value"\n"Count"=dword:00000010\n; comment\n'],
 ['jsonc',null,'{\n  // comment\n  "a": [1, 2.5, true, null], /* block */\n  "b": "x\\"y"\n}\n'],
 ['csharp',null,'using System;\nnamespace Demo { class A { static void Main() { var s = $"x {1}"; Console.WriteLine(@"c:\\t"); } } }\n'],
 ['xml',null,'<?xml version="1.0"?>\n<!-- note -->\n<root a="1"><child>text &amp; more</child><![CDATA[raw]]></root>\n'],
];
const out=[];
for(const [id,file,inline] of samples){let text=inline??fs.readFileSync(path.join(root,file),'utf8');text=text.replace(/\r\n/g,'\n');if(text.length>12000){text=text.slice(0,12000);text=text.slice(0,text.lastIndexOf('\n')+1);}out.push({language:id,text,spans:spans(text,id)});}
// Network configurations (made-up, 192.0.2.x): the lexer's HTML as spans.
const network={
 'network-aruba-cx':'!Version AOS-CX 10.17.0001\nhostname LAB-SW\ninterface 1/1/3\n    no routing\n    vlan access 20\n    description uplink "to core"\n',
 'network-aruba-switch':'; LAB Configuration Editor; Created on release #WC.16.11\nhostname LAB-SW\nvlan 20\n name "Test VLAN"\n untagged 1-4\n exit\npassword manager user-name admin sha1 0123abcd\n',
 'network-comware':'#\n version 7.1.070, Release 2702\n sysname LAB-SW\n#\ninterface GigabitEthernet1/0/1\n port link-type access\n undo shutdown\n#\nreturn\n',
 'network-fortios':'#config-version=FGT60F-7.4.0-FW-build0000\nconfig system interface\n edit "port1"\n  set alias "Test interface"\n  set ip 192.0.2.1 255.255.255.0\n  set comments "multi\nline"\n next\nend\n',
 'network-sonicos':'firmware-version "SonicOS 7.1"\naddress-object ipv4 "Test Host"\n host 192.0.2.4\n exit\nnat-policy\n exit\nchecksum 00000000\nend\n',
 'network-panos-set':'set deviceconfig system hostname LAB-FW\nset network interface ethernet ethernet1/1 layer3 ip 192.0.2.1/24\nset rulebase security rules Test action allow\n',
 'network-panos-xml':'<?xml version="1.0"?>\n<config version="11.1"><devices><entry name="localhost.localdomain"><deviceconfig><system><hostname>LAB-FW</hostname></system></deviceconfig><network/><vsys/><!-- note --><![CDATA[x]]></entry></devices></config>',
 'network-cisco-ios':'version 17.12\nhostname LAB-SW\nservice timestamps log datetime msec\nbanner motd ^C\nHello & welcome\n^C\ninterface GigabitEthernet1/0/1\n switchport mode access\n switchport access vlan 20\n!\nline vty 0 4\nusername admin secret 5 $1$abc\n',
 'network-cisco-nxos':'version 10.4(1) Bios:version 1.0\nboot nxos bootflash:/nxos.10.4.bin\nfeature bgp\ninterface Ethernet1/1\n no shutdown\n',
 'network-cisco-asa':'ASA Version 9.20(1)\nhostname LAB-FW\ninterface GigabitEthernet0/0\n nameif inside\n security-level 100\n ip address 192.0.2.1 255.255.255.0\n',
 'network-sonicos-exp':'checksumVersion=3\nshortProdName=TZ%20270\naddrObjId_0=LAN%20Subnets\naddrObjType_0=8\naddrObjIp1_0=192.0.2.0\naddrObjIp2_0=255.255.255.0\nsvcObjId_0=HTTP\nsvcObjPort1_0=80\nprefsPassword=abc%3D\nbypassPassword_1=on\nzoneObjId_2=LAN&zoneObjType_2=1\n',
};
const unhtml=html=>{const out=[];let at=0,i=0,kind='';const ent={'&amp;':1,'&lt;':1,'&gt;':1,'&quot;':1};
 while(i<html.length){if(html.startsWith('<span class="nt-ed-',i)){const e=html.indexOf('">',i);kind=html.slice(i+19,e);i=e+2;continue;}if(html.startsWith('</span>',i)){kind='';i+=7;continue;}
  let n=1;if(html[i]==='&'){const e=html.indexOf(';',i);n=e-i+1;}const c=html.codePointAt(i)>0xffff?2:1;if(kind){const l=out[out.length-1];if(l&&l[2]===kind&&l[1]===at)l[1]+=c;else out.push([at,at+c,kind]);}at+=c;i+=html[i]==='&'?n:c;}
 return out;};
const networkOut=[];
for(const [id,text] of Object.entries(network)){networkOut.push({language:id,text,spans:unhtml(ctx.NTKNetworkConfig.paint(text,id).html),detect:ctx.NTKNetworkConfig.detect(text)});
 networkOut.push({language:'network',text,spans:unhtml(ctx.NTKNetworkConfig.paint(text,'network').html),detect:ctx.NTKNetworkConfig.detect(text)});}
const detectCases=[['a.js',''],['a.ts',''],['a.h','class A {};'],['a.h','int x;'],['a.m','x = 1;'],['a.m','#import <x>'],['a.cfg','ordinary prose'],['a.txt','ordinary prose'],['a.conf','<?xml version="1.0"?><a/>'],['a.inc','<?php echo 1;'],
 ['Dockerfile',''],['dockerfile.dev',''],['.env.local',''],['noext','#!/usr/bin/env python3\nprint(1)'],['noext','#!/bin/sh\necho'],['run','#!/usr/bin/pwsh\n'],['x','<!DOCTYPE html><html></html>'],['x','<?xml version="1.0"?>'],['x','Windows Registry Editor Version 5.00\n'],['x','{"a":1}'],['x','{"a":'],
 ['hosts',''],['go.mod',''],['README.md',''],['a.ps1',''],['a.yml',''],['a.nsi',''],['a.exp',network['network-sonicos-exp']],['settings.txt',network['network-sonicos-exp']],['sw.cfg',network['network-cisco-ios']],['source.js',network['network-aruba-cx']],['a.sh',''],['CMakeLists.txt',''],['a.unknownext','plain'],['a.vb',''],['a.pp',''],['a.v',''],['a.raku','']]
 .map(([p,t])=>[p,t,ctx.NTKEditorLanguages.detect(p,t)]);
fs.mkdirSync(path.join(root,'internal/nativeui/syntax/testdata'),{recursive:true});
fs.writeFileSync(path.join(root,'internal/nativeui/syntax/testdata/network.json'),JSON.stringify({samples:networkOut,detect:detectCases}));
fs.mkdirSync(path.join(root,'internal/nativeui/syntax/testdata'),{recursive:true});
fs.writeFileSync(path.join(root,'internal/nativeui/syntax/testdata/spans.json'),JSON.stringify(out));
