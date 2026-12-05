// Writes internal/nativeui/syntax/prism.json.gz: Prism's grammars as the
// editor's language worker builds them, and the language list, extension
// and file name tables of editor-languages.js, for the native editor.
//   node scripts/prism-grammars.cjs
'use strict';
const fs=require('fs'),path=require('path'),vm=require('vm');
const assets=path.resolve(__dirname,'../web/assets');
const ctx={console};ctx.self=ctx;ctx.window=undefined;vm.createContext(ctx);
for(const f of ['editor-vendor/prism.js','editor-vendor/languages.js','network-config-language.js','editor-languages.js']){let src=fs.readFileSync(path.join(assets,f),'utf8');
 // The language list's private tables (the page's own byExtension and filenames).
 if(f==='editor-languages.js')src=src.replace('root.NTKEditorLanguages=Object.freeze({','root.__tables={byExtension:[...byExtension],filenames};root.NTKEditorLanguages=Object.freeze({');
 vm.runInContext(src,ctx,{filename:f});}
vm.runInContext(`
Prism.languages.jsonc=Prism.languages.extend('json',{'comment':{pattern:/\\/\\/[^\\n]*|\\/\\*[\\s\\S]*?(?:\\*\\/|$)/,greedy:true}});
Prism.languages.jsonlines=Prism.languages.json;
Prism.languages.vue=Prism.languages.markup;
Prism.languages.registry={comment:/^[\\t ]*;.*/m,keyword:/^Windows Registry Editor Version[^\\n]*/m,property:/^\\[[^\\n]*\\]/m,string:/"(?:\\\\.|[^"\\\\])*"/,number:/\\b(?:dword|hex)(?:\\([a-f\\d]+\\))?:[a-f\\d,\\\\\\s]+/i};
`,ctx);
const P=ctx.Prism,ids=new Map(),grammars=[],pids=new Map(),patterns=[],sources=new Map(),regexes=[];
function grammar(g){
 if(ids.has(g))return ids.get(g);
 const id=grammars.length;ids.set(g,id);grammars.push(null);
 // Prism.tokenize merges rest into the grammar on first use; do it here.
 const rest=g.rest;const keys=Object.keys(g).filter(k=>k!=='rest');
 const out=[];
 const add=(k,v)=>{if(!v)return;const list=(Array.isArray(v)?v:[v]).map(pattern);out.push([k,list]);};
 for(const k of keys)add(k,g[k]);
 if(rest)for(const k of Object.keys(rest)){const i=out.findIndex(r=>r[0]===k);const list=(Array.isArray(rest[k])?rest[k]:[rest[k]]).map(pattern);if(i>=0)out[i][1]=list;else out.push([k,list]);}
 grammars[id]=out;return id;
}
function pattern(p){
 if(pids.has(p))return pids.get(p);const id=patterns.length;pids.set(p,id);patterns.push(null);patterns[id]=build(p);return id;
}
function source(re){const key=re.flags.replace('g','')+'/'+re.source;if(!sources.has(key)){sources.set(key,regexes.length);regexes.push([re.source,re.flags.replace('g','')]);}return sources.get(key);}
function build(p){
 const re=p instanceof RegExp||Object.prototype.toString.call(p)==='[object RegExp]'?p:p.pattern;
 const o={r:source(re)};
 if(p!==re){if(p.lookbehind)o.lb=1;if(p.greedy)o.g=1;if(p.alias)o.a=p.alias;if(p.inside)o.in=grammar(p.inside);}
 return o;
}
const languages={};
for(const k of Object.keys(P.languages).sort()){const g=P.languages[k];if(typeof g!=='object'||!g||k==='extend'||k==='insertBefore'||k==='DFS')continue;languages[k]=grammar(g);}
const output=JSON.stringify({prism:'1.30.0',languages,grammars,patterns,regexes,editor:{languages:ctx.NTKEditorLanguages.languages.map(l=>[l.id,l.label]),byExtension:ctx.__tables.byExtension,filenames:ctx.__tables.filenames}});
const target=path.resolve(__dirname,'../internal/nativeui/syntax/prism.json.gz');
module.exports={output,target};
if(require.main===module)fs.writeFileSync(target,require('zlib').gzipSync(output,{level:9}));
