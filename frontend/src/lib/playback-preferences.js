/** @typedef {{index:number, language?:string, title?:string}} AudioPreference */
/** @typedef {{path:string, language?:string, label?:string}} CaptionPreference */
/** @typedef {{audio?:AudioPreference, caption?:CaptionPreference|null}} PlaybackPreferences */

const preferenceKey=hash=>'cloudflix.playback.'+hash

/** @param {string} hash @param {Storage} [storage] @returns {PlaybackPreferences} */
export function loadPlaybackPreferences(hash,storage){
 try{
  const value=JSON.parse((storage??globalThis.localStorage).getItem(preferenceKey(hash))??'null')
  const audio=value?.audio
  const caption=value?.caption
  return {
   ...(Number.isInteger(audio?.index)&&audio.index>=0?{audio:{index:audio.index,
    language:typeof audio.language==='string'?audio.language:undefined,title:typeof audio.title==='string'?audio.title:undefined}}:{}),
   ...(caption===null?{caption:null}:typeof caption?.path==='string'&&caption.path?{caption:{path:caption.path,
    language:typeof caption.language==='string'?caption.language:undefined,label:typeof caption.label==='string'?caption.label:undefined}}:{})
  }
 }catch{return {}}
}

/** @param {string} hash @param {PlaybackPreferences} preferences @param {Storage} [storage] */
export function savePlaybackPreferences(hash,preferences,storage){
 try{(storage??globalThis.localStorage).setItem(preferenceKey(hash),JSON.stringify(preferences))}catch{}
}

/** @template {AudioPreference} T @param {T[]} tracks @param {AudioPreference} [saved] */
export function findSavedAudio(tracks,saved){
 if(!saved)return undefined
 const matches=tracks.filter(track=>(track.language??'')===(saved.language??'')&&(track.title??'')===(saved.title??''))
 // Conversion can change stream indexes while keeping language and title.
 return matches.find(track=>track.index===saved.index)??(matches.length===1?matches[0]:undefined)
}

/** @param {{index:number,default:boolean,needsCompatibility?:boolean}[]} tracks @param {AudioPreference|undefined} saved @param {number} [nativeCount] @param {boolean} [defaultNeedsCompatibility] */
export function needsExplicitAudioSelection(tracks,saved,nativeCount,defaultNeedsCompatibility=false){
 const primary=tracks.find(track=>track.default)??tracks[0]
 const desired=tracks.find(track=>track.index===saved?.index)??primary
 if(desired?.needsCompatibility??defaultNeedsCompatibility)return true
 if(tracks.length<2||nativeCount===tracks.length)return false
 // Without a selectable native track list, pin the saved track even when it
 // is first. The browser may prefer a different track marked as default.
 return !!saved||primary.index!==tracks[0].index
}

/** @param {{audioTracks?:ArrayLike<unknown>,mozHasAudio?:boolean,webkitAudioDecodedByteCount?:number}} video */
export function missingNativeAudio(video){
 // Never use volume or waveform levels. A quiet scene still decodes audio.
 if(video.audioTracks)return video.audioTracks.length===0
 if(typeof video.mozHasAudio==='boolean')return !video.mozHasAudio
 return video.webkitAudioDecodedByteCount===0
}

/** @param {CaptionPreference[]} tracks @param {CaptionPreference|null} [saved] */
export function findSavedCaption(tracks,saved){
 if(!saved)return -1
 const exact=tracks.findIndex(track=>track.path===saved.path)
 if(exact>=0)return exact
 const matches=tracks.flatMap((track,index)=>saved.language&&saved.label&&track.language===saved.language&&track.label===saved.label?[index]:[])
 return matches.length===1?matches[0]:-1
}
