/* Suppress browser chrome without taking over the app's own context menus. */
(function () {
 'use strict';
 // Capture also covers plain controls and handlers that stop propagation.
 // Do not stop the event, move focus or intercept keys: editor/terminal/result
 // menus, their keyboard paths and normal text editing remain owned by them.
 document.addEventListener('contextmenu',event=>event.preventDefault(),{capture:true});

 // A press inside a dialog, popover or menu that is released outside it makes
 // the browser fire `click` on the nearest common ancestor: a dialog's
 // backdrop, a native <dialog>, or the document an outside-click menu listens
 // on (owner report: drag-selecting a field's text closed the dialog on
 // release). That click was never aimed at the ancestor, so drop it before any
 // app handler sees it: dialogs, popovers and menus close only when the press
 // and the release are both outside them. A click keeps its target when it
 // stays on the control it started on (a button's icon to its padding).
 // The pointer listeners only record where the press started.
 let press=null;
 const EDITABLE='input,textarea,select,[contenteditable]:not([contenteditable="false"])';
 const CONTROL='button,a[href],label,summary,select,input,textarea,[contenteditable]:not([contenteditable="false"]),[role="button"],[role="menuitem"],[role="menuitemcheckbox"],[role="menuitemradio"],[role="option"],[role="tab"],[role="checkbox"],[role="radio"],[role="switch"]';
 const control=node=>node?.closest?.(CONTROL)||null;
 const selectingFrom=from=>{
  if(from.closest?.(EDITABLE))return true;
  const selection=typeof document.getSelection==='function'?document.getSelection():null;
  if(!selection||selection.isCollapsed||!selection.anchorNode)return false;
  return from===selection.anchorNode||!!from.contains?.(selection.anchorNode);
 };
 const strayClick=(started,event)=>{
  const from=started.target,to=event.target;
  if(!from||!to||from===to||typeof to.contains!=='function'||!to.contains(from))return false;
  if(selectingFrom(from)||control(from)!==control(to))return true;
  return !control(to)&&Math.hypot(event.clientX-started.x,event.clientY-started.y)>4;
 };
 document.addEventListener('pointerdown',event=>{if(event.isPrimary!==false)press={target:event.target,x:event.clientX,y:event.clientY};},{capture:true,passive:true});
 document.addEventListener('pointercancel',()=>{press=null;},{capture:true,passive:true});
 window.addEventListener('click',event=>{
  const started=press;press=null;
  if(!started||event.detail===0||event.button!==0||!strayClick(started,event))return;
  event.preventDefault();event.stopImmediatePropagation();
 },{capture:true});
})();
