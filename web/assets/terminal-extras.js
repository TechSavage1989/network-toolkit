/* Per-session output blocks and frequently used terminal controls.
 * History is transient. Ordinary blocks transfer markers; completed paced
 * captures transfer a bounded, memory-only copy of the run's output.
 */
(function(root){
'use strict';
const MAX_HISTORY=50, bindings=new WeakSet();
let sessionOpen=false, initialized=false, outputSyncFrame=null;
function withoutInput(entry,callback){return root.NetworkToolkitTerminalCopy?.withInputSuppressed?root.NetworkToolkitTerminalCopy.withInputSuppressed(entry,callback):callback();}
function prefs(entry){return {...(root.NetworkToolkitTerminalInteraction?.preferences?.()||{}),autoScroll:true,...entry?._ntSessionPrefs};}
function history(entry){return entry?(entry._ntOutputHistory||(entry._ntOutputHistory=[])):[];}
function marker(entry,line){try{const b=entry.xterm.buffer.active;return entry.xterm.registerMarker(line===undefined?0:line-b.baseY-b.cursorY)||null}catch{return null}}
function boundaryMarker(entry){try{return normal(entry)?marker(entry,promptBoundary(entry)):marker(entry);}catch{return marker(entry);}}
// Cleanup keeps its narrower conventional prompt rule. Only the bracket-only
// ESXi form reuses the execution grammar and byte bound; ordinary bracketed
// output must never become a prompt just because it ends with ']'.
function esxiPrompt(text){return typeof text==='string'&&text.startsWith('[')&&/\][ ]*$/.test(text)&&!/[\r\n]/.test(text)&&root.NetworkToolkitTerminalInteraction?.isPacedPastePrompt?.(text)===true;}
function idlePrompt(text){return /^[\w.@:/()~\[\] -]{0,150}[#>$%]\s*$/.test(text)||esxiPrompt(text);}
function echoMatches(line,echo){return echo.text===undefined||line.text.trimEnd()===echo.text.trimEnd()||echo.prefix&&line.text.startsWith(echo.text);}
function live(m){return !!m&&!m.isDisposed&&m.line>=0;}
function normal(entry){return !!entry?.xterm&&entry.xterm.buffer.active===entry.xterm.buffer.normal;}
function disposeItem(item){for(const m of [item.start,item.end,...(item.echo||[]).flatMap(e=>[e.start,e.end])])try{m?.dispose()}catch{}}
function touch(entry){entry.outputRevision=(entry.outputRevision||0)+1;}
function finalize(entry){const item=history(entry).at(-1);if(item&&!item.closed){item.end=boundaryMarker(entry);item.closed=true;root.NetworkToolkitTerminalOutputArchive?.close(entry,item);}}
function add(entry,kind,start,expected=[]){const list=history(entry);const item={id:'block-'+Date.now().toString(36)+'-'+Math.random().toString(36).slice(2,7),kind,start,end:null,closed:false,at:Date.now(),echo:[],expected,submitted:kind==='command'};list.push(item);while(list.length>MAX_HISTORY){const old=list.shift();root.NetworkToolkitTerminalOutputArchive?.dispose(entry,old);disposeItem(old);}entry._ntOutputChoice=kind==='paste'?'last-paste':'last-command';touch(entry);sync();return item;}
function notePaste(entry,text){if(!normal(entry)||!text)return;if(pagerInput(entry,text)&&/^[ \r\nqQ\x03]+$/.test(text)){consumePagerInput(entry);return;}entry._ntInputDraft?.start?.dispose();entry._ntInputDraft=null;finalize(entry);const expected=String(text).replace(/\r\n?/g,'\n').split('\n').map(s=>s.trim()).filter(Boolean);const item=add(entry,'paste',boundaryMarker(entry),expected);root.NetworkToolkitTerminalOutputArchive?.begin(entry,item,inputLine(entry,entry.xterm.buffer.normal.baseY+entry.xterm.buffer.normal.cursorY).text,expected);item.submitted=/[\r\n]/.test(text);entry._ntPendingPaste=item.submitted?null:item;return item;}
function lineText(buffer,row){
 const line=buffer.getLine(row),next=buffer.getLine(row+1);if(!line)return '';
 const wrapped=next?.isWrapped,last=line.getCell(line.length-1);
 // A wide glyph can leave an empty padding cell at a wrapped row's end.
 // It is not a printed space and must not be added to the logical text.
 const padding=wrapped&&last?.getWidth()===1&&last.getCode()===0&&next.getCell(0)?.getWidth()===2;
 return line.translateToString(!wrapped,0,line.length-(padding?1:0));
}
function logicalLine(entry,row){const b=entry.xterm.buffer.normal;let start=row,end=row;while(start>0&&b.getLine(start)?.isWrapped)start--;while(end+1<b.length&&b.getLine(end+1)?.isWrapped)end++;let text='';for(let y=start;y<=end;y++)text+=lineText(b,y);return{start,end,text};}
// A datastore prompt can wrap before any input is entered. Keep that complete
// prompt on the input side of a boundary; never rewind over unrelated output.
function promptBoundary(entry){const b=entry.xterm.buffer.normal,row=b.baseY+b.cursorY;if(!normal(entry))return row;const line=logicalLine(entry,row);return idlePrompt(line.text)?line.start:row;}
function inputLine(entry,row){
 const line=logicalLine(entry,row),b=entry.xterm.buffer.normal;
 if(line.end===row){const beforeCursor=b.getLine(row)?.translateToString(false,0,b.cursorX)||'',tail=lineText(b,row);if(beforeCursor.length>tail.length)line.text+=' '.repeat(beforeCursor.length-tail.length);}
 return line;
}
function noteManualInput(entry,data){
 if(!normal(entry)||!data||!terminalEntryAcceptsInput(entry)||root.NetworkToolkitTerminalInteraction?.suppressesInput?.())return;
 // Pager responses, mouse reports, focus reports and terminal replies are not commands.
 if(pagerInput(entry,data)){consumePagerInput(entry);return;}
 if(data.startsWith('\x1b')&&!/^\x1b(?:\[(?:[ABCDHF]|[1-8](?:;\d+)?[~ABCDHF])|O[ABCDHF])$/.test(data))return;
 if(entry.xterm.buffer.active.type==='alternate')return;
 if(/^[\x03\x04\x1a]$/.test(data)){entry._ntInputDraft?.start?.dispose();entry._ntInputDraft=null;entry._ntPendingPaste=null;return;}
 if(/^[\x11\x13\t]$/.test(data))return;
 const enter=/[\r\n]/.test(data), b=entry.xterm.buffer.normal;
 if(entry._ntPendingPaste&&history(entry).includes(entry._ntPendingPaste)){
   if(enter){const item=entry._ntPendingPaste,line=logicalLine(entry,b.baseY+b.cursorY);if(line.text.trim())item.echo.push({start:marker(entry,line.start),end:marker(entry,line.end),text:line.text,prefix:idlePrompt(line.text)});item.submitted=true;entry._ntPendingPaste=null;touch(entry);sync();}return;
 }
 let draft=entry._ntInputDraft;
 if(!draft){
   if(/^[\x08\x7f]$/.test(data))return;
   finalize(entry);draft=entry._ntInputDraft={start:boundaryMarker(entry),row:b.baseY+b.cursorY};
 }
 if(enter){
   const line=logicalLine(entry,b.baseY+b.cursorY),item=add(entry,'command',draft.start);root.NetworkToolkitTerminalOutputArchive?.begin(entry,item,inputLine(entry,b.baseY+b.cursorY).text,[],true);
   // Save the displayed echo's positions, never keystrokes or hidden password input.
   if(line.text.trim())item.echo.push({start:marker(entry,line.start),end:marker(entry,line.end),text:line.text,prefix:idlePrompt(line.text)});
   entry._ntInputDraft=null;
 }
}
// Structured backend captures represent only lines accepted by this run.
// Do not infer command boundaries from delayed browser output or a displayed
// prompt. The live console block remains available while the run is active.
function discardPacedPaste(entry,item){
 const list=history(entry),at=list.indexOf(item);if(at<0||item.pacedCapture)return false;
 root.NetworkToolkitTerminalOutputArchive?.dispose(entry,item);disposeItem(item);list.splice(at,1);
 if(entry._ntPendingPaste===item)entry._ntPendingPaste=null;
 if(entry._ntOutputChoice==='last-paste'&&!list.some(i=>i.kind==='paste'))entry._ntOutputChoice='last-command';
 touch(entry);sync();return true;
}
// A paced step has one known command and a separate device-output stream.
// Always use the submitted text for Include commands; device echoes may be
// prompt-prefixed or bare (for example, Aruba CX indented config commands).
// Suppress only the initial matching echo, never a later output line that
// happens to contain the same words.
function pacedOutput(item,includeCommands){
 const capture=item?.pacedCapture;if(!capture)return null;
 const parts=[];
 for(const step of capture.steps){
  const command=String(step.command??''),cmd=command.trim();
  const lines=String(step.output??'').replace(/\r\n?/g,'\n').split('\n');
  const shown=[];let outputStarted=false,afterPager=false;
  for(const line of lines){
   // A device prints its pager prompt after a line break and erases it with a
   // carriage return and a row of spaces before continuing (AOS-CX, Cisco).
   // The whitespace-only line directly before the prompt and those directly
   // after it are the prompt's residue, not output; dropping them removes the
   // gaps the owner saw in a copied batch. Blank lines elsewhere are preserved.
   if(matchPagerLine(line)){afterPager=true;if(shown.length&&!shown.at(-1).trim())shown.pop();continue;}
   if(afterPager&&!line.trim())continue;
   afterPager=false;
   if(!outputStarted){
    // Initial empty lines and the previous idle prompt delimit the command,
    // not its output. Preserve all blank lines once the response has begun.
    if(!line.trim()||idlePrompt(line))continue;
    outputStarted=true;
    const printed=line.trimEnd(),candidate=printed.trim();
    const at=printed.length-cmd.length,prefix=at>=0?printed.slice(0,at):'';
    const echoed=!!cmd&&(candidate===cmd||
      at>0&&printed.endsWith(cmd)&&(/^[^\r\n]{1,160}[#>$%]\s*$/.test(prefix)||esxiPrompt(prefix)));
    if(echoed)continue;
   }
   shown.push(line);
  }
  while(shown.length&&!shown.at(-1).trim())shown.pop();
  if(shown.length&&idlePrompt(shown.at(-1)))shown.pop();
  while(shown.length&&!shown.at(-1).trim())shown.pop();
  // The submitted command appears exactly once, without artificial
  // "Command N:" headings and without a second device echo.
  if(includeCommands)parts.push(command);
  if(shown.length)parts.push(shown.join('\n'));
 }
 return {text:parts.join('\n'),truncated:!!capture.truncated,archived:true};
}
function completePacedPaste(entry,item,capture){
 const list=history(entry),at=list.indexOf(item);
 if(at<0||item.pacedCapture||item.kind!=='paste'||!capture||capture.runId!==item.pacedRunId||
    capture.sessionId!==entry?.info?.id||!Array.isArray(capture.steps))return false;
 const steps=capture.steps.filter(s=>s&&Number.isSafeInteger(s.index)&&s.index>0&&typeof s.command==='string'&&typeof s.output==='string')
   .map(s=>({index:s.index,command:s.command,output:s.output}));
 if(!steps.length){discardPacedPaste(entry,item);return true;}
 item.pacedCapture={steps,state:capture.state||'completed',truncated:!!capture.truncated};
 if(!item.closed){item.end=boundaryMarker(entry);item.closed=true;root.NetworkToolkitTerminalOutputArchive?.close(entry,item);}
 const last=[...steps].reverse().find(s=>s.command.trim());
 if(last){
  const commandItem={id:'block-'+Date.now().toString(36)+'-'+Math.random().toString(36).slice(2,7),
   kind:'command',start:null,end:null,closed:true,at:Date.now(),echo:[],expected:[],
   pacedCapture:{steps:[last],state:item.pacedCapture.state,truncated:item.pacedCapture.truncated}};
  // Insert beside the paste, not after later manually executed commands.
  list.splice(list.indexOf(item)+1,0,commandItem);
  while(list.length>MAX_HISTORY){const old=list.shift();root.NetworkToolkitTerminalOutputArchive?.dispose(entry,old);disposeItem(old);}
 }
 touch(entry);sync();return true;
}
function current(entry,choice=entry?._ntOutputChoice||'last-command'){
 const list=history(entry);if(choice==='last-command')return [...list].reverse().find(i=>i.kind==='command')||null;
 if(choice==='last-paste')return [...list].reverse().find(i=>i.kind==='paste')||null;
 return list.find(i=>i.id===choice)||null;
}
function rows(entry,item){
 if(!normal(entry)||!live(item?.start))return null;
 const b=entry.xterm.buffer.normal,start=item.start.line;
 let end=item.closed?(live(item.end)?item.end.line-1:-1):b.baseY+b.cursorY;
 if(end<start)return {buffer:b,start,end,lines:[]};
 end=Math.min(end,b.length-1);const lines=[];
 for(let y=start;y<=end;y++){
   const line=b.getLine(y);if(!line)continue;const text=lineText(b,y);
   if(line.isWrapped&&lines.length){lines.at(-1).text+=text;lines.at(-1).end=y;}
   else lines.push({start:y,end:y,text});
 }
 // Recognize pasted echoes in their original order. Do not strip arbitrary suffixes
 // or bare output lines that happen to repeat a submitted command. Without a
 // visible prompt prefix an echo cannot safely be distinguished from real output.
 if(item.expected?.length){let next=item.matched||0;for(const line of lines){
   if(item.echo.some(e=>live(e.start)&&line.start===e.start.line))continue;
   const cmd=item.expected[next];if(!cmd)break;
   const t=line.text.trim();const at=t.length-cmd.length;
   const prefix=at>=0?t.slice(0,at):'';
   if(at>0&&t.endsWith(cmd)&&(/^[^\r\n]{1,160}[#>$%]\s*$/.test(prefix)||esxiPrompt(prefix))){
     item.echo.push({start:marker(entry,line.start),end:marker(entry,line.end),text:line.text,prefix:idlePrompt(line.text)});next++;
   }
 }item.matched=next;if(next>=item.expected.length){item.expected=[];item.matched=0;}}
 return {buffer:b,start,end,lines};
}
function screenOutput(entry,item,includeCommands=false){
 const range=rows(entry,item);if(!range)return null;
 let lines=range.lines.filter(line=>!matchPagerLine(line.text));
 if(!includeCommands&&lines[0]?.start===range.start&&idlePrompt(lines[0].text))lines=lines.slice(1);
 if(!includeCommands)lines=lines.filter(line=>!item.echo.some(e=>live(e.start)&&live(e.end)&&line.start>=e.start.line&&line.start<=e.end.line&&echoMatches(line,e)));
 // The final idle prompt is a boundary, rather than generated command output.
 if(lines.length&&!item.closed&&idlePrompt(lines.at(-1).text))lines=lines.slice(0,-1);
 while(lines.length&&!lines.at(-1).text.trim())lines=lines.slice(0,-1);
 return {...range,lines,text:lines.map(l=>l.text).join('\n')};
}
function output(entry,item,includeCommands=false){return pacedOutput(item,includeCommands)||root.NetworkToolkitTerminalOutputArchive?.read(entry,item,includeCommands)||screenOutput(entry,item,includeCommands);}
function available(entry,item){if(item?.pacedCapture)return !!pacedOutput(item,true)?.text;return root.NetworkToolkitTerminalOutputArchive?.has(entry,item)??!!screenOutput(entry,item,true)?.text;}
function afterCapture(entry,item,action){
 const archive=root.NetworkToolkitTerminalOutputArchive;
 if(!archive?.pending(entry,item))return action();
 return archive.flush(entry,item).then(()=>history(entry).includes(item)?action():false).catch(error=>{toast(error.message,'error');return false;});
}
function outputLabel(includeCommands){return includeCommands?'Output with command lines included':'Output with recognized command echoes excluded';}
function preview(entry,item,which='select',includeCommands=prefs(entry).pasteIncludeCommands===true){const result=output(entry,item,includeCommands);if(!result?.text){toast('No captured output is available for this block yet.');return false;}withoutInput(entry,()=>{openModal('Command output','<p class="hint">'+(result.truncated?'This window received a shortened output archive. The retained portion is shown.':'This output is retained separately from the console scrollback.')+'</p><div class="field"><label for="terminalSelectedOutput">'+outputLabel(includeCommands)+'</label><textarea id="terminalSelectedOutput" class="mono terminal-selected-output" readonly spellcheck="false"></textarea></div>','<button class="btn ghost" data-action="close-modal">Close</button><button class="btn primary" data-terminal-extra="copy-selection-preview">'+icon('copy')+'Copy output</button>',true);const field=document.querySelector('#terminalSelectedOutput');field.value=result.text;field.focus();if(which==='select')field.select();else{const end=which==='end',firstBreak=field.value.indexOf('\n');const start=end?field.value.lastIndexOf('\n')+1:0,finish=end||firstBreak<0?field.value.length:firstBreak;field.setSelectionRange(start,finish);field.scrollTop=end?field.scrollHeight:0;}});return true;}
function nativeFollow(entry,enabled){const service=entry?.xterm?._core?._bufferService;if(service)service.isUserScrolling=!enabled;}
function followCurrent(entry){if(!entry?.xterm)return;const follow=prefs(entry).autoScroll;nativeFollow(entry,follow);if(follow)entry.xterm.scrollToBottom();}
function beforeFit(entry){if(!entry?.xterm)return null;const follow=prefs(entry).autoScroll;nativeFollow(entry,follow);const buffer=!follow&&normal(entry)?entry.xterm.buffer.normal:null;return {epoch:entry._ntScrollEpoch||0,anchor:buffer?marker(entry,buffer.viewportY):null,viewportY:buffer?buffer.viewportY:null};}
function afterFit(entry,position){try{if(!entry?.xterm||!position)return;const follow=prefs(entry).autoScroll;nativeFollow(entry,follow);if(position.epoch!==(entry._ntScrollEpoch||0))return;if(follow){entry.xterm.scrollToBottom();return;}if(!normal(entry))return;const buffer=entry.xterm.buffer.normal;const row=live(position.anchor)?position.anchor.line:position.viewportY;if(!Number.isSafeInteger(row)||row<0)return;const target=Math.min(row,buffer.baseY);if(root.NetworkToolkitTerminalState?.restoreViewport)root.NetworkToolkitTerminalState.restoreViewport(entry.xterm,target);else entry.xterm.scrollToLine(target);}finally{position?.anchor?.dispose();}}
function setFollow(entry,enabled){if(!entry)return;entry._ntScrollEpoch=(entry._ntScrollEpoch||0)+1;entry._ntSessionPrefs={...entry._ntSessionPrefs,autoScroll:!!enabled};nativeFollow(entry,enabled);touch(entry);}
function pauseFollow(entry){setFollow(entry,false);sync();}
function followInput(entry,data){if(!entry||!data)return;if(data.startsWith('\x1b')&&!/^\x1b(?:\[(?:[ABCDHF]|[1-8](?:;\d+)?[~ABCDHF])|O[ABCDHF]|\[200~)/.test(data))return;if(/^[\x00\x05\x11\x13]$/.test(data))return;setFollow(entry,true);entry.xterm.scrollToBottom();sync();}
function jump(entry,which='start',choice){
 const item=current(entry,choice);return afterCapture(entry,item,()=>{
  const includeCommands=prefs(entry).pasteIncludeCommands===true,range=screenOutput(entry,item,includeCommands);pauseFollow(entry);
  if(!range)return preview(entry,item,which,includeCommands);
  // Use the same echo/prompt boundaries as Select and Copy. A wrapped output
  // line is one destination even when it occupies several terminal rows.
  const line=which==='end'?range.lines.at(-1):range.lines[0],fallback=which==='end'?Math.max(range.start,range.end):range.start;
  const start=line?.start??fallback,end=line?.end??start;
  withoutInput(entry,()=>{entry.xterm.selectLines(start,end);entry.xterm.scrollToLine(which==='end'?end:start);entry.xterm.focus();});return true;
 });
}
function pasteChoice(entry){const item=current(entry);return item?.kind==='paste'?item.id:'last-paste';}
function step(entry,delta){const list=history(entry).filter(i=>i.kind==='paste');if(!list.length)return false;const old=current(entry,'last-paste'),selected=current(entry),at=Math.max(0,list.indexOf(selected?.kind==='paste'?selected:old)),item=list[Math.max(0,Math.min(list.length-1,at+delta))];entry._ntOutputChoice=item.id;return jump(entry,'start');}
function select(entry,includeCommands=prefs(entry).pasteIncludeCommands===true,choice){
 const item=current(entry,choice);return afterCapture(entry,item,()=>selectReady(entry,item,includeCommands));
}
function selectReady(entry,item,includeCommands){
 if(!rows(entry,item)&&available(entry,item))return preview(entry,item,'select',includeCommands);
 const result=output(entry,item,includeCommands);
 if(!result?.text){toast('No retained output is available for this block yet.');return false;}
 pauseFollow(entry);const displayed=screenOutput(entry,item,includeCommands),contiguous=displayed?.text===result.text&&displayed.lines.every((line,i)=>!i||line.start===displayed.lines[i-1].end+1);
 if(contiguous){withoutInput(entry,()=>{entry.xterm.selectLines(displayed.lines[0].start,displayed.lines.at(-1).end);entry.xterm.scrollToLine(displayed.lines[0].start);entry.xterm.focus();});return true;}
 // xterm supports one continuous selection. A plain-text selection preserves
 // output without reintroducing interleaved command echoes.
 const label=outputLabel(includeCommands);
 const reason=displayed?.text===result.text?'The output is separated by other terminal lines. Select it here without including those lines.':'The captured output differs from the text still in the terminal. Select or copy it here.';
 withoutInput(entry,()=>{openModal('Select output','<p class="hint">'+(result.truncated?'This window received a shortened output archive. The retained portion is shown. ':'')+reason+'</p><div class="field"><label for="terminalSelectedOutput">'+label+'</label><textarea id="terminalSelectedOutput" class="mono terminal-selected-output" readonly spellcheck="false"></textarea></div>','<button class="btn ghost" data-action="close-modal">Close</button><button class="btn primary" type="button" data-terminal-extra="copy-selection-preview">'+icon('copy')+'Copy output</button>',true);
 const field=document.querySelector('#terminalSelectedOutput');field.value=result.text;field.focus();field.select();});return true;
}
// Text of the chosen output block (Last command / Last batch, with or without
// command echoes as set), for Send to editor. Resolves to {text,truncated,kind}
// or null when nothing is retained.
async function capture(entry,includeCommands=prefs(entry).pasteIncludeCommands===true,choice){const item=current(entry,choice);if(!item)return null;const result=await afterCapture(entry,item,()=>output(entry,item,includeCommands)||null);return result?.text?{text:result.text,truncated:!!result.truncated,kind:item.kind||entry?._ntOutputChoice||'last-command'}:null;}
async function copy(entry,includeCommands=prefs(entry).pasteIncludeCommands===true,choice){const item=current(entry,choice);return afterCapture(entry,item,async()=>{const result=output(entry,item,includeCommands);if(!result?.text){toast('No retained output is available for this block yet.');return false;}const copied=await root.NetworkToolkitTerminalInteraction.copyValue(result.text,{entry});if(copied&&result.truncated)toast('Copied the retained portion. This window received a shortened output archive.');return copied;});}
function scrollTop(entry){pauseFollow(entry);withoutInput(entry,()=>{entry?.xterm?.scrollToTop?.();entry?.xterm?.focus?.();});}
function scrollBottom(entry){setFollow(entry,true);withoutInput(entry,()=>{entry?.xterm?.scrollToBottom?.();entry?.xterm?.focus?.();});sync();}
// Match complete visible pager lines, never prose suffixes or confirmation prompts.
// In particular, a bare "Press Enter to continue" is ambiguous and is NOT paging.
function matchPagerLine(text){
 const line=String(text||'').trim();if(!line||line.length>512)return null;
 const marker='(?:-{2,}\\s*More\\s*-{2,}|<-{2,}\\s*More\\s*-{2,}>|\\(more\\)|More:)';
 // Vendor help after the marker: ArubaOS-Switch/ProCurve, AOS-CX, ICX/FastIron, Comware.
 const help='(?:,?\\s*next\\s+page:\\s*(?:Space|<space>)(?:\\s+key)?,\\s*next\\s+line:\\s*(?:Enter|Return|<cr>)(?:\\s+key)?,\\s*quit:\\s*(?:q|Esc|Control-C|Ctrl-C|Ctrl\\+C|\\^C)|\\s+or\\s+\\(q\\)uit|\\s*\\(q\\)uit)?';
 if(new RegExp('^'+marker+help+'$','i').test(line)||/^---\(more(?:\s+\d{1,3}%)?\)---$/i.test(line)||/^--More--\(\d{1,3}%\)$/i.test(line))return {key:'space',signature:line};
 // Cisco Small Business / SG: "More: <space>,  Quit: q or CTRL+Z, One line: <return>".
 if(/^More:\s*<space>\s*,\s*Quit:\s*q(?:\s+or\s+CTRL\+Z)?\s*,\s*One\s+line:\s*<return>$/i.test(line))return {key:'space',signature:line};
 if(/^\[?Press\s+(?:the\s+)?space(?:bar)?\s+(?:to\s+continue,?\s*['"]?q['"]?\s+to\s+quit\.?|for\s+(?:the\s+)?(?:next\s+)?page)\]?$/i.test(line))return {key:'space',signature:line};
 // ExtremeXOS: "Press <SPACE> to continue or <Q> to quit:".
 if(/^Press\s+<SPACE>\s+to\s+continue\s+or\s+<Q>\s+to\s+quit:?$/i.test(line))return {key:'space',signature:line};
 if(/^Press\s+(?:Enter|Return)\s+(?:for\s+more|for\s+(?:the\s+)?next\s+(?:page|line))$/i.test(line))return {key:'enter',signature:line};
 return null;
}
// Small incremental visible-line parser. It is intentionally not a second terminal:
// xterm remains authoritative for cells/selection/archive. This parser only recognizes
// bounded pager lines, handling split UTF-8, CSI/OSC, CR overwrite and backspace.
function createPagerRecognizer(){
 // row is the screen row the line was drawn on when a cursor position set it,
 // null when unknown (a line feed may have scrolled the screen).
 let cells=[],column=0,row=null,state='text',sequence='',overflow=false,epoch=0,used=-1,rewrite=false,decoder=new TextDecoder();
 const reset=()=>{cells=[];column=0;row=null;overflow=false;rewrite=false;epoch++;};
 // A cursor position on the line's own row (ProCurve parks the cursor at column 1
 // of its -- MORE -- row with ESC[<row>;1H) moves within the line like CR; another
 // row starts a new line. A row is never guessed: an unknown row keeps the line.
 const place=(target,col)=>{if(row!==null&&row!==target){reset();}else{rewrite=true;}row=target;column=Math.max(0,Math.min(4096,col));};
 function csi(final){
  const values=sequence.split(';').map(n=>Number(n)||0),n=values[0]||1;
  if(final==='K'){
   const before=cells.join('').trimEnd();
   if(values[0]===2){cells=[];overflow=false;}else if(values[0]===1){for(let i=0;i<=column&&i<cells.length;i++)cells[i]=' ';}else cells.length=Math.min(cells.length,column);
   if(cells.join('').trimEnd()!==before)epoch++;rewrite=false;
  }else if(final==='J'){reset();}
  else if(final==='G'||final==='`')column=Math.max(0,n-1);
  else if(final==='D')column=Math.max(0,column-n);
  else if(final==='C')column=Math.min(4096,column+n);
  else if(final==='H'||final==='f'){place(values[0]||1,(values[1]||1)-1);}
  else if(final==='d'){place(n,column);}
  else if('ABEF'.includes(final)){reset();}
  else if(!'mhlcn'.includes(final)){reset();}
  // SGR, private modes and reports change no visible pager characters.
 }
 function feed(bytes){
  const text=typeof bytes==='string'?bytes:decoder.decode(bytes,{stream:true});
  for(const c of text){
   if(state==='osc'||state==='string'){if(c==='\x9c'||c==='\x07'&&state==='osc')state='text';else if(c==='\x1b')state=state==='osc'?'osc-escape':'string-escape';continue;}
   if(state==='osc-escape'||state==='string-escape'){state=c==='\\'?'text':state==='osc-escape'?'osc':'string';continue;}
   if(state==='escape'){
    if(c==='['){state='csi';sequence='';}else if(c===']')state='osc';else if('P_^X'.includes(c))state='string';else if('()*+-./'.includes(c))state='charset';else{state='text';if(c==='c'||c==='D'||c==='E')reset();}continue;
   }
   if(state==='charset'){state='text';continue;}
   if(state==='csi'){
    if(c>='@'&&c<='~'){csi(c);state='text';sequence='';}
    else if(sequence.length<128)sequence+=c;else{state='text';reset();overflow=true;}continue;
   }
   if(c==='\x1b'){state='escape';continue;}
   if(c==='\x9b'){state='csi';sequence='';continue;}
   if(c==='\x9d'){state='osc';continue;}
   if(c==='\x90'){state='string';continue;}
   if(c==='\r'){column=0;rewrite=true;continue;}
   if(c==='\n'){reset();continue;}
   if(c==='\b'||c==='\x7f'){column=Math.max(0,column-1);rewrite=true;continue;}
   if(c==='\t'){column=Math.min(4096,(Math.floor(column/8)+1)*8);continue;}
   if(c<' '||c==='\x9c')continue;
   if(column>=4096){overflow=true;continue;}
   if(rewrite&&used===epoch&&cells[column]!==c){epoch++;rewrite=false;}
   while(cells.length<column)cells.push(' ');cells[column++]=c;
  }
  return current();
 }
 function current(){return overflow||state!=='text'?null:matchPagerLine(cells.join(''));}
 return {feed,current,consume(){used=epoch;},ready(){return used!==epoch&&!!current();},reset(){reset();state='text';sequence='';decoder=new TextDecoder();},get epoch(){return epoch;}};
}
function pagerPrompt(text){return createPagerRecognizer().feed(String(text||''));}
function pagerState(entry){return entry._ntPagerState||(entry._ntPagerState=createPagerRecognizer());}
function pagerInput(entry,data){return !!data&&!!entry?._ntPagerState?.current();}
function cancelPagerTimer(entry){if(entry?._ntPagerTimer){clearTimeout(entry._ntPagerTimer);entry._ntPagerTimer=null;}}
function consumePagerInput(entry){cancelPagerTimer(entry);entry._ntPagerState?.consume();root.NetworkToolkitTerminalInput?.clear(entry);}
function schedulePager(entry){
 cancelPagerTimer(entry);const state=pagerState(entry),match=state.current(),p=prefs(entry);
 if(!match||!p.autoPager||!state.ready()||root.NetworkToolkitTerminalMacros?.ownsPager?.(entry)||!terminalEntryAcceptsInput(entry))return;
 const epoch=state.epoch;
 // Allow a split explanatory suffix or confirmation to finish before deciding.
 entry._ntPagerTimer=setTimeout(()=>{
  entry._ntPagerTimer=null;const now=state.current(),settings=prefs(entry);
  if(entry._ntPagerState!==state||state.epoch!==epoch||!now||!state.ready()||!settings.autoPager||root.NetworkToolkitTerminalMacros?.ownsPager?.(entry)||!terminalEntryAcceptsInput(entry))return;
  const key=['space','enter'].includes(settings.pagerKey)?settings.pagerKey:now.key;
  if(enqueueTerminalInput(entry,key==='enter'?'\r':' ',false,'pager')===true)state.consume();
 },35);
}
function observeOutput(entry,bytes){
 root.NetworkToolkitTerminalOutputArchive?.feed(entry,bytes);
 if(!entry||!bytes)return;try{pagerState(entry).feed(bytes);}catch{return;}
 schedulePager(entry);
}
function beforeOutput(entry){if(!entry?.xterm)return null;nativeFollow(entry,prefs(entry).autoScroll);return {epoch:entry._ntScrollEpoch||0};}
function afterOutput(entry,position){if(!entry?.xterm||!position)return;const follow=prefs(entry).autoScroll;nativeFollow(entry,follow);if(follow&&position.epoch===(entry._ntScrollEpoch||0))entry.xterm.scrollToBottom();scheduleOutputSync(entry);}
function clear(entry){if(!entry)return;cancelPagerTimer(entry);entry._ntPagerState?.reset();root.NetworkToolkitTerminalInput?.clear(entry);for(const item of history(entry)){root.NetworkToolkitTerminalOutputArchive?.dispose(entry,item);disposeItem(item);}entry._ntOutputHistory=[];entry._ntInputDraft?.start?.dispose();entry._ntInputDraft=null;entry._ntPendingPaste=null;touch(entry);sync();}
function snapshot(entry){
 const list=history(entry);for(const item of list)rows(entry,item);let budget=4*1024*1024;const saved=new Map(),pacedSaved=new Map();
 for(const item of [...list].reverse()){const value=root.NetworkToolkitTerminalOutputArchive?.snapshot(entry,item);if(!value)continue;const bytes=new TextEncoder().encode(value.screen).length;if(bytes<=budget){saved.set(item,value);budget-=bytes;}}
 for(const item of [...list].reverse()){if(!item.pacedCapture)continue;const bytes=new TextEncoder().encode(JSON.stringify(item.pacedCapture)).length;if(bytes<=budget){pacedSaved.set(item,item.pacedCapture);budget-=bytes;}}
 return {version:1,input:root.NetworkToolkitTerminalInput?.snapshot(entry),choice:entry._ntOutputChoice||'last-command',settings:{...entry._ntSessionPrefs},blocks:list.filter(i=>live(i.start)&&(!i.closed||live(i.end))||saved.has(i)||pacedSaved.has(i)).map(i=>({id:i.id,kind:i.kind,start:live(i.start)?i.start.line:-1,end:i.closed&&live(i.end)?i.end.line:-1,closed:i.closed,at:i.at,archive:saved.get(i),pacedRunId:i.pacedRunId||undefined,pacedCapture:pacedSaved.get(i),echo:i.echo.filter(e=>live(e.start)&&live(e.end)).slice(0,1024).map(e=>({start:e.start.line,end:e.end.line}))}))};
}
function restore(entry,value){clear(entry);entry._ntSessionPrefs={};if(!value||value.version!==1)return;
 for(const k of ['autoPager','autoScroll','pasteReview','pasteIncludeCommands'])if(typeof value.settings?.[k]==='boolean')entry._ntSessionPrefs[k]=value.settings[k];
 if(['auto','space','enter'].includes(value.settings?.pagerKey))entry._ntSessionPrefs.pagerKey=value.settings.pagerKey;
 for(const i of (value.blocks||[]).slice(-MAX_HISTORY)){if(!['paste','command'].includes(i.kind)||!Number.isInteger(i.start)||i.start<0&&!i.archive&&!i.pacedCapture&&!i.pacedRunId||i.start>=entry.xterm.buffer.normal.length)continue;
 history(entry).push({...i,start:i.start>=0?marker(entry,i.start):null,end:i.closed&&i.end>=0?marker(entry,i.end):null,echo:(i.echo||[]).filter(e=>e.start>=0&&e.end>=e.start&&e.end<entry.xterm.buffer.normal.length).map(e=>({start:marker(entry,e.start),end:marker(entry,e.end)})),expected:[],pacedRunId:typeof i.pacedRunId==='string'?i.pacedRunId:'',pacedCapture:i.pacedCapture&&Array.isArray(i.pacedCapture.steps)?i.pacedCapture:null});root.NetworkToolkitTerminalOutputArchive?.restore(entry,history(entry).at(-1),i.archive);}
 entry._ntOutputChoice=value.choice||'last-command';root.NetworkToolkitTerminalInput?.restore(entry,value.input);
 // A restored screen can already be paused at a pager with no new bytes due.
 // Recognize manual responses, but do not replay an automatic key that the old
 // window may already have queued before handing ownership over.
 if(normal(entry)){const b=entry.xterm.buffer.normal,line=logicalLine(entry,b.baseY+b.cursorY).text;if(matchPagerLine(line)){pagerState(entry).feed(line);pagerState(entry).consume();}}
 sync();}
function bottomHTML(){return '<div id="terminalConsoleBar" class="terminal-consolebar" aria-label="Console output controls"><div class="terminal-output-actions" role="group" aria-label="Command and batch output"><div id="terminalOutputBlock" class="terminal-output-switch" role="group" aria-label="Output source"><button type="button" class="btn small ghost" data-terminal-output-kind="last-command" aria-pressed="true" title="Use the latest typed command output">Last command</button><button type="button" class="btn small ghost" data-terminal-output-kind="last-paste" aria-pressed="false" title="Use the output of the latest command batch: a paste, a macro or a Run commands list">Last batch</button></div><button class="iconbtn" data-terminal-extra="output-start" aria-label="Jump to selected output start" title="Jump to selected output start">'+icon('outputStart')+'</button><button class="iconbtn" data-terminal-extra="output-end" aria-label="Jump to selected output end" title="Jump to selected output end">'+icon('outputEnd')+'</button><button class="btn small ghost" data-terminal-extra="select-output" title="Select the chosen command or batch output">Select output</button><button class="btn small ghost" data-terminal-extra="copy-output" title="Copy the chosen command or batch output">'+icon('copy')+'Copy output</button><button class="iconbtn" data-terminal-extra="send-editor" aria-label="Send output to Text Editor" title="Send to Text Editor: the chosen command or batch output, or the selected terminal text">'+icon('sendEditor')+'</button><label class="terminal-quick-check" title="Include recognized command echoes when selecting or copying"><input type="checkbox" id="terminalIncludeInput">Include commands</label></div><div class="terminal-live-actions" role="group" aria-label="Active session controls"><label class="terminal-quick-check" title="Automatically continue --More-- prompts for manually entered commands. Macros use their own automatic paging setting."><input type="checkbox" id="terminalQuickPager">Auto pager</label><label class="sr-only" for="terminalQuickPagerKey">Pager key</label><select id="terminalQuickPagerKey" title="Pager advance key for this session"><option value="auto">Auto key</option><option value="space">Space</option><option value="enter">Enter</option></select><label class="terminal-quick-check" title="Follow new output in this session. Jumping to earlier output pauses this."><input type="checkbox" id="terminalQuickFollow">Auto scroll</label><label class="terminal-quick-check" title="Review and edit multiline pastes before sending in this session"><input type="checkbox" id="terminalQuickReview">Review paste</label><div class="terminal-scroll-actions" role="group" aria-label="Scroll console"><button class="iconbtn" data-terminal-extra="scroll-top" aria-label="Scroll to top" title="Scroll to top">'+icon('arrowUp')+'</button><button class="iconbtn" data-terminal-extra="scroll-bottom" aria-label="Scroll to bottom" title="Scroll to bottom">'+icon('arrowDown')+'</button></div></div></div>';}
// Highlighting is part of Appearance (owner request, v1.21.19), so the live
// preview shows a new highlighting profile or color as soon as it is chosen.
// 'highlighting' still opens Appearance at the Syntax highlighting picker.
const SETTINGS_TABS=[{id:'appearance',label:'Appearance'},{id:'behavior',label:'Features'},{id:'input',label:'Mouse & keyboard'}];
let settingsTab='appearance';
function selectSettingsTab(id,focus=false){
 const highlighting=id==='highlighting';if(highlighting)id='appearance';
 if(!SETTINGS_TABS.some(tab=>tab.id===id))return;settingsTab=id;
 for(const tab of document.querySelectorAll('[data-terminal-settings-tab]')){const on=tab.dataset.terminalSettingsTab===id;tab.setAttribute('aria-selected',String(on));tab.tabIndex=on?0:-1;if(on&&focus)tab.focus();}
 for(const page of document.querySelectorAll('[data-terminal-settings-panel]'))page.hidden=page.dataset.terminalSettingsPanel!==id;
 const panel=document.querySelector('#terminalSessionPanel');if(panel){panel.scrollTop=0;stickyOffset(panel);}
 if(id==='appearance')root.updateTerminalHighlightStatus?.();
 root.NetworkToolkitTerminalAppearance?.sync?.();root.NetworkToolkitTerminalBehavior?.sync?.();
}
function openSettings(tab){if(tab)selectSettingsTab(tab);setSessionOpen(true);if(tab==='highlighting')document.querySelector('#terminalSessionPanel .terminal-highlight-profile')?.scrollIntoView({block:'nearest'});}
// The Appearance preview stays in view below the sticky tabs while the settings under it scroll.
function stickyOffset(panel){const tabs=panel?.querySelector('.terminal-settings-tabs');if(tabs&&tabs.offsetHeight)panel.style.setProperty('--terminal-settings-tabs-height',tabs.offsetHeight+'px');}
function setSessionOpen(open){sessionOpen=!!open;const panel=document.querySelector('#terminalSessionPanel'),button=document.querySelector('#terminalSessionToggle');if(!panel||!button)return;panel.classList.toggle('hidden',!sessionOpen);button.setAttribute('aria-expanded',String(sessionOpen));if(sessionOpen)root.NetworkToolkitTerminalAppearance?.sync?.();const r=button.getBoundingClientRect(),width=panel.getBoundingClientRect().width;panel.style.top=Math.min(innerHeight-100,r.bottom+5)+'px';panel.style.right=Math.max(6,Math.min(innerWidth-width-6,innerWidth-r.right))+'px';panel.style.maxHeight=Math.max(100,innerHeight-r.bottom-12)+'px';if(sessionOpen){stickyOffset(panel);panel.querySelector('button,select,input')?.focus({preventScroll:true});}}
// Parsing and output callbacks can arrive many times per frame across sessions.
// Draw the active session's controls once; inactive sessions do not own the toolbar.
function scheduleOutputSync(entry){
 if(!entry||currentTerminal()!==entry)return;
 if(typeof root.requestAnimationFrame!=='function'){sync();return;}
 if(outputSyncFrame!==null)return;
 outputSyncFrame=root.requestAnimationFrame(()=>{
  outputSyncFrame=null;
  if(currentTerminal())sync();
 });
}
function sync(){
 if(outputSyncFrame!==null){root.cancelAnimationFrame?.(outputSyncFrame);outputSyncFrame=null;}
 const bar=document.querySelector('#terminalCommandBar'),tools=document.querySelector('#terminalToolsPanel');if(!bar||!tools)return;
 if(!document.querySelector('#terminalConsoleBar')){
   document.querySelector('.terminal-statusbar').insertAdjacentHTML('beforebegin',bottomHTML());
   // Keep the output itself free of hovering navigation and copy buttons.
   for(const action of ['scroll-top','scroll-bottom','paste-start'])bar.querySelector('[data-terminal-action="'+action+'"]')?.remove();
   bar.querySelector('.terminal-quick-tools').insertAdjacentHTML('beforeend','<button class="btn small ghost reveal-toggle" id="terminalSessionToggle" data-terminal-extra="session" aria-haspopup="dialog" aria-expanded="false" aria-controls="terminalSessionPanel" title="Terminal settings: appearance and highlighting, features, mouse and keyboard">'+icon('settings')+'Settings</button>');
   // Terminal settings (owner request, v1.21.11): one panel with tabs like
   // MobaXterm's settings instead of one long page. Pieces of the Tools panel
   // markup marked data-terminal-settings-target move into their tab.
   const panel=document.createElement('div');panel.id='terminalSessionPanel';panel.className='terminal-session-panel hidden';panel.setAttribute('role','dialog');panel.setAttribute('aria-label','Terminal settings');
   panel.innerHTML='<div class="terminal-tools-heading"><strong>Terminal settings</strong><button class="iconbtn" data-terminal-extra="close-session" aria-label="Close terminal settings">'+icon('close')+'</button></div>'
    +'<div class="terminal-settings-tabs" role="tablist" aria-label="Terminal settings sections">'+SETTINGS_TABS.map(tab=>'<button type="button" role="tab" id="terminalSettingsTab-'+tab.id+'" aria-controls="terminalSettings-'+tab.id+'" aria-selected="'+(tab.id===settingsTab)+'" tabindex="'+(tab.id===settingsTab?0:-1)+'" data-terminal-settings-tab="'+tab.id+'">'+tab.label+'</button>').join('')+'</div>'
    +SETTINGS_TABS.map(tab=>'<div class="terminal-settings-page" role="tabpanel" id="terminalSettings-'+tab.id+'" aria-labelledby="terminalSettingsTab-'+tab.id+'" data-terminal-settings-panel="'+tab.id+'"'+(tab.id===settingsTab?'':' hidden')+'></div>').join('');
   for(const section of [...tools.children]){
     const heading=section.querySelector('h3')?.textContent;
     if(heading==='Active session'){
       section.id='terminalActiveActions';section.className='terminal-active-actions';section.setAttribute('aria-label','Active session commands');
       section.insertAdjacentHTML('beforeend','<label class="terminal-active-position" for="terminalActiveActionsPosition"><span>Position</span><select id="terminalActiveActionsPosition" aria-label="Active session button position"><option value="top">Top</option><option value="bottom">Bottom</option></select></label>');
     }
   }
   for(const piece of [...tools.querySelectorAll('[data-terminal-settings-target]')])panel.querySelector('[data-terminal-settings-panel="'+piece.dataset.terminalSettingsTarget+'"]')?.append(piece);
   panel.querySelector('[data-terminal-settings-panel="input"]').insertAdjacentHTML('beforeend','<p class="hint terminal-settings-scope">Auto pager, Auto scroll, Review paste and Include commands in the console bar change only the focused session; these are the defaults.</p>');
   const input=document.querySelector('#terminalInteractionSettings');if(input)panel.querySelector('[data-terminal-settings-panel="input"]').append(input);
   document.querySelector('.terminal-panel').append(panel);
   root.NetworkToolkitTerminalAppearance?.mount(panel);
   root.NetworkToolkitTerminalBehavior?.mount(panel);root.NetworkToolkitTerminalBehavior?.apply();
   root.NetworkToolkitTerminalLinks?.mount(panel);
 }
 const entry=currentTerminal(),p=prefs(entry),choice=entry?._ntOutputChoice||'last-command';
 const actions=document.querySelector('#terminalActiveActions');
 const position=state.terminalActiveActionsPosition==='bottom'?'bottom':'top',anchor=position==='bottom'?document.querySelector('#terminalConsoleBar'):(document.querySelector('#terminalTabs')||document.querySelector('#terminalStage'));
 if(anchor&&[...anchor.parentElement.children][[...anchor.parentElement.children].indexOf(anchor)-1]!==actions)anchor.before(actions);
 actions.dataset.position=position;
 const positionPicker=document.querySelector('#terminalActiveActionsPosition');if(positionPicker&&document.activeElement!==positionPicker)positionPicker.value=position;
 // The appearance editor lives in the Terminal tools panel. Syncing its
 // colour buttons, previews and shell settings on every output batch was the
 // largest per-keystroke cost in the profile; do it only while it is shown.
 // sync() returns at once while its editor is hidden; it is caught up when
 // the session panel opens (setSessionOpen) or the tools panel opens.
 root.NetworkToolkitTerminalAppearance?.sync();
 for(const el of actions.querySelectorAll('[data-terminal-session]'))el.disabled=!entry?.xterm;
 for(const el of actions.querySelectorAll('[data-terminal-input]'))el.disabled=!terminalEntryAcceptsInput(entry);
 for(const el of actions.querySelectorAll('[data-terminal-action="open-sftp"],[data-terminal-action="browse-files"]'))el.disabled=!online||!entry||entry.info.type!=='ssh'||entry.info.state!=='connected'||!terminalOwnerCanMutate(entry)||!!entry.transferBusy||TERMINAL_ONLY&&(el.dataset.terminalAction==='open-sftp'||!root.NetworkToolkitTerminalSFTP?.available?.(entry));
 for(const el of actions.querySelectorAll('[data-terminal-connected]'))el.disabled=!entry||!terminalLive(entry)||entry.info.state==='disconnecting'||!online||!terminalOwnerCanMutate(entry)||!!entry.transferBusy;
 const selectedKind=choice==='last-paste'||current(entry)?.kind==='paste'?'last-paste':'last-command';
 for(const button of document.querySelectorAll('[data-terminal-output-kind]')){button.disabled=!entry;button.setAttribute('aria-pressed',String(button.dataset.terminalOutputKind===selectedKind));}
 for(const [id,value]of [['terminalQuickPager',p.autoPager],['terminalQuickFollow',p.autoScroll],['terminalQuickReview',p.pasteReview],['terminalIncludeInput',p.pasteIncludeCommands]]){const el=document.getElementById(id);el.checked=!!value;el.disabled=!entry;}
 const key=document.querySelector('#terminalQuickPagerKey');key.value=p.pagerKey||'auto';key.disabled=!entry||!p.autoPager;
 const item=current(entry),range=rows(entry,item);for(const el of document.querySelectorAll('[data-terminal-extra]'))if(['output-start','output-end','select-output','copy-output'].includes(el.dataset.terminalExtra))el.disabled=!available(entry,item);else if(el.dataset.terminalExtra==='send-editor')el.disabled=!(available(entry,item)||entry?.xterm?.hasSelection?.())||!root.NetworkToolkitTerminalSendEditor?.available?.();
 for(const el of document.querySelectorAll('.terminal-scroll-actions button'))el.disabled=!entry?.xterm;
 const old=tools.querySelector('#terminalPasteTools');if(old)old.remove();
 if(!initialized){initialized=true;document.addEventListener('pointerdown',e=>{if(e.target.closest('[data-terminal-extra="output-start"],[data-terminal-extra="output-end"],[data-terminal-extra="select-output"],[data-terminal-extra="copy-output"],[data-terminal-extra="send-editor"],[data-terminal-extra="scroll-top"],[data-terminal-extra="scroll-bottom"]'))e.preventDefault();},true);document.addEventListener('change',changed);document.addEventListener('click',clicked);document.addEventListener('keydown',e=>{const tab=e.target.closest?.('[data-terminal-settings-tab]');if(!tab||!['ArrowLeft','ArrowRight','Home','End'].includes(e.key))return;e.preventDefault();const ids=SETTINGS_TABS.map(t=>t.id),i=ids.indexOf(tab.dataset.terminalSettingsTab);selectSettingsTab(e.key==='Home'?ids[0]:e.key==='End'?ids.at(-1):ids[(i+(e.key==='ArrowRight'?1:-1)+ids.length)%ids.length],true);});document.addEventListener('keydown',e=>{if(e.key==='Escape'&&sessionOpen&&!document.querySelector('.modal')){e.preventDefault();setSessionOpen(false);document.querySelector('#terminalSessionToggle')?.focus();}});document.addEventListener('pointerdown',e=>{if(sessionOpen&&!e.target.closest('#terminalSessionPanel,#terminalSessionToggle,.combobox-popup'))setSessionOpen(false);});root.addEventListener('resize',()=>{if(sessionOpen)setSessionOpen(false);});}
 bind(entry);
 const tabs=root.NetworkToolkitTerminalTabs,bulkBusy=tabs?.reconnectAllBusy?.()===true||tabs?.windowBulkBusy?.()===true;
 for(const button of document.querySelectorAll('[data-terminal-action="reconnect"]')){
   const target=button.dataset.terminalId?terminalSessions.get(button.dataset.terminalId):entry;
   button.disabled=bulkBusy||!terminalReconnectAllowed(target);
 }
 const allEnabled=tabs?.reconnectAllAvailable?.()===true;
 for(const button of actions.querySelectorAll('[data-terminal-action="reconnect-options"],[data-terminal-action="reconnect-all"]'))button.disabled=!allEnabled;
 if(!allEnabled)tabs?.setReconnectOptions?.(false);
 const disconnectBulkBusy=tabs?.windowBulkBusy?.()===true||tabs?.reconnectAllBusy?.()===true;
 for(const button of actions.querySelectorAll('[data-terminal-action="disconnect"]'))button.disabled=disconnectBulkBusy||button.disabled;
 // The Disconnect menu holds Disconnect all and Close all tabs; its arrow is
 // available while either applies (Close all also covers disconnected tabs).
 const disconnectAllEnabled=tabs?.disconnectAllAvailable?.()===true,closeAllEnabled=!disconnectBulkBusy&&tabs?.closeAllAvailable?.()===true;
 for(const button of actions.querySelectorAll('[data-terminal-action="disconnect-all"]'))button.disabled=!disconnectAllEnabled;
 for(const button of actions.querySelectorAll('[data-terminal-action="close-all"]'))button.disabled=!closeAllEnabled;
 for(const button of actions.querySelectorAll('[data-terminal-action="disconnect-options"]'))button.disabled=!(disconnectAllEnabled||closeAllEnabled);
 if(!disconnectAllEnabled&&!closeAllEnabled)tabs?.setDisconnectOptions?.(false);
}
function changed(event){const entry=currentTerminal(),el=event.target;if(el.id==='terminalActiveActionsPosition'){state.terminalActiveActionsPosition=el.value==='bottom'?'bottom':'top';saveState();sync();scheduleTerminalFit();return;}
 const fields={terminalQuickPager:'autoPager',terminalQuickFollow:'autoScroll',terminalQuickReview:'pasteReview',terminalIncludeInput:'pasteIncludeCommands',terminalQuickPagerKey:'pagerKey'},key=fields[el.id];if(!key||!entry)return;
 entry._ntSessionPrefs={...entry._ntSessionPrefs,[key]:el.type==='checkbox'?el.checked:el.value};touch(entry);if(key==='autoScroll'){setFollow(entry,el.checked);if(el.checked)entry.xterm.scrollToBottom();}if(key==='autoPager'||key==='pagerKey')schedulePager(entry);sync();
}
function clicked(event){const settings=event.target.closest?.('[data-terminal-settings-tab]');if(settings){event.preventDefault();selectSettingsTab(settings.dataset.terminalSettingsTab);return;}const source=event.target.closest('[data-terminal-output-kind]');if(source){event.preventDefault();const entry=currentTerminal(),kind=source.dataset.terminalOutputKind;if(!source.disabled&&entry&&['last-command','last-paste'].includes(kind)){entry._ntOutputChoice=kind;touch(entry);sync();}return;}const button=event.target.closest('[data-terminal-extra]');if(!button||button.disabled)return;event.preventDefault();const entry=currentTerminal();switch(button.dataset.terminalExtra){
 case'session':setTerminalToolsOpen(false,false);setSessionOpen(!sessionOpen);return;
 case'close-session':setSessionOpen(false);document.querySelector('#terminalSessionToggle')?.focus();return;
 case'mouse-settings':setTerminalToolsOpen(false,false);openSettings('input');return;
 case'copy-selection-preview':void root.NetworkToolkitTerminalInteraction.copyValue(document.querySelector('#terminalSelectedOutput')?.value||'',{entry});return;
 case'output-start':jump(entry);break;case'output-end':jump(entry,'end');break;case'select-output':select(entry);break;case'copy-output':void copy(entry);break;case'send-editor':void root.NetworkToolkitTerminalSendEditor?.open(entry);break;case'scroll-top':scrollTop(entry);break;case'scroll-bottom':scrollBottom(entry);break;
 }sync();
}
function bind(entry){if(!entry?.xterm||bindings.has(entry))return;bindings.add(entry);
 const wheel=e=>{if(!e.ctrlKey&&e.deltaY)pauseFollow(entry);};
 const pointer=e=>{const target=e.target;if(target?.closest?.('.scrollbar,.slider')||target?.classList?.contains('xterm-viewport')&&e.clientX>=target.getBoundingClientRect().right-Math.max(16,target.offsetWidth-target.clientWidth))pauseFollow(entry);};
 const key=e=>{if(e.shiftKey&&['PageUp','PageDown','Home'].includes(e.key))pauseFollow(entry);if(e.shiftKey&&e.key==='End')scrollBottom(entry);};
 entry.element.addEventListener('wheel',wheel,{capture:true,passive:true});entry.element.addEventListener('pointerdown',pointer,true);entry.element.addEventListener('keydown',key,true);
 const scrolled=entry.xterm.onScroll?.(()=>{if(!prefs(entry).autoScroll)nativeFollow(entry,false);});const parsed=entry.xterm.onWriteParsed?.(()=>scheduleOutputSync(entry));
 entry.disposables.push({dispose(){entry.element?.removeEventListener('wheel',wheel,true);entry.element?.removeEventListener('pointerdown',pointer,true);entry.element?.removeEventListener('keydown',key,true);scrolled?.dispose();parsed?.dispose();clear(entry);}});
}
root.NetworkToolkitTerminalExtras=Object.freeze({openSettings,selectSettingsTab,settingsTab:()=>settingsTab,capture,notePaste,discardPacedPaste,completePacedPaste,noteManualInput,observeOutput,beforeOutput,afterOutput,beforeFit,afterFit,followCurrent,scrollTop,scrollBottom,jump,step,select,copy,sync,finalize,prefs,clear,snapshot,restore,current,output,rows,lineText,promptBoundary,screenOutput,followInput,pauseFollow,flush:entry=>root.NetworkToolkitTerminalOutputArchive?.flush(entry),pagerPrompt,matchPagerLine,idlePrompt,echoMatches,createPagerRecognizer,pagerInput,pasteChoice});
})(window);
