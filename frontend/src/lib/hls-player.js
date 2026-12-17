const mime='application/vnd.apple.mpegurl'

/** @param {HTMLVideoElement} video */
const hasNativeHLS=video=>Boolean(video.canPlayType(mime)||video.canPlayType('application/x-mpegURL'))
const hasMSE=()=>typeof MediaSource!=='undefined'&&MediaSource.isTypeSupported('video/mp4; codecs="avc1.42E01E"')

/** @param {HTMLVideoElement} video */
export function supportsHLS(video){
 return hasNativeHLS(video)||hasMSE()
}

/** @param {number} current @param {number} previousWait @param {number} now */
export function lowerQuality(current,previousWait,now){
 // A second interruption shortly after recovery suggests a sustained deficit.
 if(current===360)return current
 if(current===480||previousWait>0&&now-previousWait<15000)return 360
 return 480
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
    player=new Hls({startPosition:start,maxBufferLength:16,backBufferLength:30,enableWorker:false})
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
