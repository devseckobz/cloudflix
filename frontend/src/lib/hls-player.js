const mime='application/vnd.apple.mpegurl'

/** @param {HTMLVideoElement} video */
const hasNativeHLS=video=>Boolean(video.canPlayType(mime)||video.canPlayType('application/x-mpegURL'))

/** @param {HTMLVideoElement} video */
export function supportsHLS(video){
 return hasNativeHLS(video)||
  (typeof MediaSource!=='undefined'&&MediaSource.isTypeSupported('video/mp4; codecs="avc1.42E01E"'))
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
  }).catch(()=>{if(!destroyed)onFailure()})
 }
 if(native&&preferNative)useNative()
 else useMSE()
 return ()=>{destroyed=true;video.removeEventListener('error',nativeFailed,true);player?.destroy()}
}
