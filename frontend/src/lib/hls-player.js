const mime='application/vnd.apple.mpegurl'

/** @param {HTMLVideoElement} video */
const hasNativeHLS=video=>Boolean(video.canPlayType(mime)||video.canPlayType('application/x-mpegURL'))
const hasMSE=()=>typeof MediaSource!=='undefined'&&MediaSource.isTypeSupported('video/mp4; codecs="avc1.42E01E"')

/** @param {HTMLVideoElement} video */
export function supportsHLS(video){
 return hasNativeHLS(video)||hasMSE()
}

/** @param {boolean} startup @param {number} started @param {number} previousWait @param {number} now */
export function directRecovery(startup,started,previousWait,now){
 // Give the browser at least 600ms to fetch samples after parsing metadata.
 if(startup)return {delay:Math.max(600,1600-(now-started)),quality:360}
 // Don't let repeated short interruptions evade the sustained-stall timer.
 if(previousWait>0&&now-previousWait<15000)return {delay:500,quality:360}
 return {delay:1800,quality:480}
}

/** @param {number} bytes @param {number} seconds @param {number|undefined} downlink Mbps */
export function constrainedSource(bytes,seconds,downlink){
 // Use the estimate only with a wide margin. The player also checks that
 // the original has still not produced metadata before switching.
 return Boolean(downlink&&downlink>0&&downlink<=2&&seconds>=30&&bytes*8/seconds>=downlink*2e6)
}

/** @param {number} preferred @param {number|undefined} downlink Mbps @param {boolean} recovering */
export function initialQuality(preferred,downlink,recovering=false){
 // Use the browser estimate only to choose the first segment. Subsequent
 // choices belong to the HLS client, which sees actual download times.
 if(!downlink||downlink<=0)return recovering?240:preferred
 if(downlink<1.15)return 240
 if(downlink<2.1)return Math.min(360,preferred)
 if(downlink<5.5)return Math.min(480,preferred)
 return preferred
}

/** @param {TimeRanges} buffered @param {number} position */
export function playableAhead(buffered,position){
 for(let i=0;i<buffered.length;i++){
  if(buffered.start(i)>position+0.05)break
  if(buffered.end(i)>position)return buffered.end(i)-position
 }
 return 0
}

/** @param {number} ahead @param {number} elapsed @param {number} remaining */
export function slowStart(ahead,elapsed,remaining){
 // Require sustained delivery below playback speed. Short clips may
 // already be completely buffered by the time this check runs.
 return remaining>4&&elapsed>=1.5&&ahead<elapsed*0.65
}

/** @param {HTMLVideoElement} video @param {{url:string,start:number,preferNative:boolean,onFailure:()=>void}} options */
export function attachHLS(video,{url,start,preferNative,onFailure}){
 let destroyed=false
 let triedNative=false
 let triedMSE=false
 /** @type {import('hls.js').default|undefined} */
 let player
 const native=hasNativeHLS(video)
 const useNative=()=>{
  triedNative=true
  if(!triedMSE)video.addEventListener('error',nativeFailed,{once:true,capture:true})
  video.src=url
 }
 /** @param {Event} event */
 const nativeFailed=(event)=>{
  if(destroyed||triedMSE)return
  event.stopImmediatePropagation()
  video.removeAttribute('src')
  video.load()
  useMSE()
 }
 const useMSE=()=>{
  triedMSE=true
  void import('hls.js/light').then(({default:Hls})=>{
   if(destroyed)return
   if(Hls.isSupported()){
    // Bound speculative downloads even at low bitrates where hls.js's
    // default byte budget can cover many minutes of on-demand encoding.
    player=new Hls({startPosition:start,maxBufferLength:20,maxMaxBufferLength:40,backBufferLength:30,enableWorker:false})
    player.on(Hls.Events.ERROR,(_event,data)=>{if(data.fatal&&!destroyed)onFailure()})
    player.loadSource(url)
    player.attachMedia(video)
   }else if(native&&!triedNative)useNative()
   else onFailure()
  }).catch(()=>{
   if(destroyed)return
   player?.destroy()
   player=undefined
   if(native&&!triedNative)useNative()
   else onFailure()
  })
 }
 // Native-only browsers can start without fetching the JS demuxer.
 if(native&&(preferNative||!hasMSE()))useNative()
 else useMSE()
 return ()=>{destroyed=true;video.removeEventListener('error',nativeFailed,true);player?.destroy()}
}
