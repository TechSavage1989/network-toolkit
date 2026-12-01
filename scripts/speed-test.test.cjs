'use strict';
// Speed test page (web/assets/speed-test.js): what is saved and how values read.
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict'),{test}=require('node:test');
const source=fs.readFileSync(require.resolve('../web/assets/speed-test.js'),'utf8');
function harness(saved){
 let saves=0;
 const context={console,Promise,Date,Number,Math,setTimeout:()=>0,clearTimeout:()=>{},document:{addEventListener(){},getElementById:()=>null},state:{},saveState:()=>{saves++;}};
 context.window=context;vm.createContext(context);vm.runInContext(source,context);
 const api=context.NetworkToolkitSpeedTest;if(saved)api.mergePreferences(saved);
 return {api,context,get saves(){return saves;}};
}
test('saved choices are restored within their ranges and the access code is never kept',()=>{
 const h=harness({speedTest:{mode:'lan',streams:99,seconds:1,download:false,upload:true,lanHost:'192.0.2.20',lanPort:70000,lanCode:'123456',serverPort:6000,extra:'x'}});
 assert.deepEqual(JSON.parse(JSON.stringify(h.context.state.speedTest)),{mode:'lan',streams:4,seconds:10,download:false,upload:true,lanHost:'192.0.2.20',lanPort:5299,serverPort:6000});
 const empty=harness({speedTest:'nonsense'});assert.equal(empty.context.state.speedTest,undefined);
 const odd=harness({speedTest:{mode:'other',lanHost:42}});assert.equal(odd.context.state.speedTest.mode,'internet');assert.equal(odd.context.state.speedTest.lanHost,'');
});
test('speeds and times read plainly at every scale',()=>{
 const {mbps,ms}=harness().api.format;
 assert.equal(mbps(0),'—');assert.equal(mbps(4.567),'4.57 Mbps');assert.equal(mbps(45.67),'45.7 Mbps');assert.equal(mbps(456.7),'457 Mbps');assert.equal(mbps(2345),'2.35 Gbps');assert.equal(mbps(23456),'23.5 Gbps');
 assert.equal(ms(0),'—');assert.equal(ms(0.004),'<0.01 ms');assert.equal(ms(0.42),'0.42 ms');assert.equal(ms(12.34),'12.3 ms');assert.equal(ms(250.4),'250 ms');
});
test('the copied summary names the test, the server and every measured value',()=>{
 const text=harness().api.summaryText({kind:'lan',finished:'2026-12-01T10:00:00Z',server:'192.0.2.20:5299',downloadMbps:941.2,uploadMbps:938.7,latencyMs:0.42,jitterMs:0.05,downloadLatencyMs:1.8,uploadLatencyMs:2.1,streams:4,durationSeconds:10});
 for(const part of ['(LAN)','Server: 192.0.2.20:5299','Download: 941 Mbps','Upload: 939 Mbps','Latency: 0.42 ms (jitter 0.05 ms)','while downloading: 1.8 ms','while uploading: 2.1 ms','Connections: 4, 10 s each way'])assert.ok(text.includes(part),part);
});
