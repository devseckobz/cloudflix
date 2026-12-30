// A compatibility request should only pay for the codecs it needs. A copied
// video retains the original bitrate and cannot adapt to a congested link.
/** @typedef {{videoCodec?:string,width?:number,height?:number,bitrate?:number,frameRate?:number,copyVideo?:boolean,present?:boolean}} Source */
/** @typedef {{downlink?:number,saveData?:boolean,effectiveType?:string}} Link */
/** @param {{source?:Source|null,track?:{copyAudio?:boolean},auto:boolean,recovering:boolean,rejected:boolean,decoder?:boolean,link?:Link}} options
 * @returns {'audio'|'remux'|undefined} */
export function copyMode({source,track,auto,recovering,rejected,decoder,link}){
 if(!auto||recovering||rejected||!source?.copyVideo||decoder===false)return
 if(link?.saveData||link?.effectiveType?.endsWith('2g'))return
 if(link?.downlink&&link.downlink>0&&(source.bitrate??0)>link.downlink*800000)return
 return !source.present||track?.copyAudio?'remux':'audio'
}

// Capability probes never hold direct playback or make an older device
// unusable. Only test fully described streams, with a short planning budget.
/** @param {Source} info @param {Navigator} [device] @param {typeof globalThis} [browser] */
export async function assessDecoder(info,device=navigator,browser=globalThis){
 const {videoCodec:codec,width,height,bitrate,frameRate:framerate}=info
 if(!codec?.includes('.')||!width||!height||!bitrate||!framerate)return
 const probe=async()=>{
  if(device.mediaCapabilities?.decodingInfo){
   try{
    const video={contentType:'video/mp4; codecs="'+codec+'"',width,height,bitrate,framerate}
    const result=await device.mediaCapabilities.decodingInfo({type:'media-source',video})
    return {usable:result.supported&&result.smooth,efficient:result.powerEfficient}
   }catch{}
  }
  // WebCodecs is a secondary signal only. A decoder alone says nothing
  // about container support in the browser's built-in video element.
  try{
   const result=await browser.VideoDecoder?.isConfigSupported({codec,codedWidth:width,codedHeight:height})
   if(result)return {usable:result.supported}
  }catch{}
 }
 let timer
 try{
  return await Promise.race([probe(),new Promise(resolve=>{timer=setTimeout(()=>resolve(undefined),100)})])
 }finally{clearTimeout(timer)}
}

/** @param {{link?:Link,memory?:number,tv?:boolean,waits?:number}} hints */
export function bufferPolicy({link,memory,tv,waits=0}){
 const small=tv||Boolean(memory&&memory<=2)
 const mobile=link?.effectiveType==='3g'||Boolean(link?.downlink&&link.downlink<3)
 const saver=link?.saveData||link?.effectiveType?.endsWith('2g')
 const limit=saver?16:small?24:mobile||waits>=2?48:32
 return {
  maxBufferLength:Math.round(limit*0.625),maxMaxBufferLength:limit,
  backBufferLength:small||saver?8:24,maxBufferSize:(small||saver?6:16)*1024*1024
 }
}

// Keep counters on this media element only. Event-driven updates avoid a
// per-frame loop, logging URLs or persisting viewing history for diagnostics.
/** @param {HTMLVideoElement} video @param {string} mode @param {number} opened @param {()=>number} [now] */
export function monitorPlayback(video,mode,opened,now=()=>performance.now()){
 const data=video.dataset
 data.engineMode=mode
 const ms=value=>String(Math.max(0,Math.round(value)))
 let seek,wait,stalls=0,delay=0,frame
 const finishWait=()=>{
  if(wait===undefined)return
  delay+=now()-wait
  data.stallMs=ms(delay)
  wait=undefined
 }
 const events={
  playing(){
   data.playingMs??=ms(now()-opened)
   finishWait()
  },
  seeking(){
   finishWait()
   seek=now()
  },
  seeked(){
   if(seek!==undefined)data.lastSeekMs=ms(now()-seek)
   seek=undefined
  },
  waiting(){
   if(wait!==undefined||video.paused||video.seeking||video.ended||!data.playingMs)return
   wait=now()
   data.stalls=String(++stalls)
  },
  pause:finishWait,
  ended:finishWait
 }
 for(const [name,handler] of Object.entries(events))video.addEventListener(name,handler)
 if(video.requestVideoFrameCallback)frame=video.requestVideoFrameCallback(()=>{
  data.firstFrameMs=ms(now()-opened)
 })
 return ()=>{
  for(const [name,handler] of Object.entries(events))video.removeEventListener(name,handler)
  if(frame!==undefined)video.cancelVideoFrameCallback?.(frame)
 }
}
