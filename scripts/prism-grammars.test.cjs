'use strict';
// The native editor's embedded grammars (internal/nativeui/syntax/prism.json.gz)
// must be what scripts/prism-grammars.cjs makes from web/assets today:
// regenerate with `node scripts/prism-grammars.cjs` after changing Prism,
// network-config-language.js or editor-languages.js.
const fs=require('node:fs'),zlib=require('node:zlib'),assert=require('node:assert/strict'),{test}=require('node:test');
test('the native grammars match the page',()=>{
 const {output,target}=require('./prism-grammars.cjs');
 const committed=zlib.gunzipSync(fs.readFileSync(target)).toString('utf8');
 assert.ok(committed===output,'internal/nativeui/syntax/prism.json.gz is out of date: run node scripts/prism-grammars.cjs');
});
