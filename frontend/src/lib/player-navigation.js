/** @param {string} userAgent */
export function isTVBrowser(userAgent){
 return /smart[- ]?tv|hbbtv|tizen|web[o0]s|netcast|google[ -]?tv|android[ -]?tv|bravia|viera|appletv|(?:^|[ ;])aft[a-z0-9]+(?:[ ;)]|$)/i.test(userAgent)
}

/** @param {KeyboardEvent} event */
export function playerKey(event){
 switch(event.keyCode){
 case 37:return 'ArrowLeft'
 case 38:return 'ArrowUp'
 case 39:return 'ArrowRight'
 case 40:return 'ArrowDown'
 case 461:case 10009:return 'BrowserBack'
 case 415:return 'MediaPlay'
 case 19:return 'MediaPause'
 case 10252:return 'MediaPlayPause'
 case 412:return 'MediaRewind'
 case 417:return 'MediaFastForward'
 default:return event.key
 }
}

/** @param {Element} container */
export function focusableControls(container){
 return Array.from(container.querySelectorAll('a[href],button,input,select,textarea,[tabindex]'))
  .filter(/** @returns {element is HTMLElement} */ (element)=>element instanceof HTMLElement&&element.tabIndex>=0&&
   !element.matches(':disabled,[aria-disabled=true]')&&!element.closest('[inert],[hidden]')&&element.getClientRects().length>0)
}

/** @template {{getBoundingClientRect:()=>DOMRect}} T @param {T[]} controls @param {T} from @param {string} key */
export function directionalControl(controls,from,key){
 const origin=from.getBoundingClientRect()
 const horizontal=key==='ArrowLeft'||key==='ArrowRight'
 const sign=key==='ArrowLeft'||key==='ArrowUp'?-1:1
 const x=origin.left+origin.width/2
 const y=origin.top+origin.height/2
 let closest
 let score=Infinity
 for(const control of controls){
  if(control===from)continue
  const rect=control.getBoundingClientRect()
  const dx=rect.left+rect.width/2-x
  const dy=rect.top+rect.height/2-y
  const forward=(horizontal?dx:dy)*sign
  if(forward<=1)continue
  const across=Math.abs(horizontal?dy:dx)
  const distance=forward+across*3
  if(distance<score){score=distance;closest=control}
 }
 return closest
}
