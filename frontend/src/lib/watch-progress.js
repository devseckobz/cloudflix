/** @typedef {{hash:string,path:string,position:number,duration:number}} PlaybackMarker */

/** @param {PlaybackMarker} entry */
function validMarker(entry){
 return !!entry&&typeof entry.hash==='string'&&!!entry.hash&&typeof entry.path==='string'&&!!entry.path&&
  Number.isFinite(entry.position)&&entry.position>0&&Number.isFinite(entry.duration)&&entry.position<entry.duration
}

/** @param {string} sessionId @param {Storage} [storage] @returns {PlaybackMarker[]} */
export function loadMarkers(sessionId,storage){
 if(!sessionId)return []
 try{
  const entries=JSON.parse((storage??localStorage).getItem('cloudflix.progress.'+sessionId)||'[]')
  return Array.isArray(entries)?entries.filter(validMarker).slice(0,100):[]
 }catch{return []}
}

/** @param {string} sessionId @param {PlaybackMarker[]} entries @param {Storage} [storage] */
export function storeMarkers(sessionId,entries,storage){
 if(!sessionId)return
 try{
  const key='cloudflix.progress.'+sessionId
  const target=storage??localStorage
  if(entries.length)target.setItem(key,JSON.stringify(entries))
  else target.removeItem(key)
 }catch{/* Private browsing can disable local persistence. */}
}

/** @param {PlaybackMarker[]} entries @param {PlaybackMarker} entry */
export function withMarker(entries,entry){
 const others=entries.filter(item=>item.hash!==entry.hash)
 if(validMarker(entry))others.unshift(entry)
 return others.slice(0,100)
}

/**
 * An ended video can also dispatch a pause. Only the ended event clears
 * progress. Ignore old timer ticks while paused or seeking.
 * @param {Pick<HTMLVideoElement,'currentTime'|'readyState'|'seeking'|'ended'|'paused'>} video
 * @param {'tick'|'pause'|'seeked'|'ended'|'dismiss'} reason
 */
export function progressPosition(video,reason){
 if(video.ended)return reason==='ended'||reason==='dismiss'?0:null
 if(reason==='ended'||video.seeking||video.readyState<1||!Number.isFinite(video.currentTime))return null
 if(reason==='tick'&&video.paused)return null
 if((reason==='pause'||reason==='seeked')&&!video.paused)return null
 if(video.currentTime<=0)return reason==='seeked'?0:null
 return video.currentTime
}

/**
 * The server has one active resume position per session. Send in order so
 * a slow save cannot arrive after a newer seek, close or completion.
 * @param {(hash:string,position:number,paused:boolean)=>Promise<void>} send
 */
export function createProgressWriter(send){
 /** @type {{hash:string,position:number,paused:boolean}|undefined} */
 let pending
 let writing=false
 return async (/** @type {string} */ hash,/** @type {number} */ position,paused=false)=>{
  pending={hash,position,paused}
  if(writing)return
  writing=true
  while(pending){
   const next=pending
   pending=undefined
   try{await send(next.hash,next.position,next.paused)}catch{/* A failed save must not block the latest position. */}
  }
  writing=false
 }
}
