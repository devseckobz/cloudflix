const audioLanguageNames=typeof Intl.DisplayNames==='function'?new Intl.DisplayNames(['en'],{type:'language',fallback:'none'}):null

/** @param {{index:number,language?:string,title?:string,channels?:number,channelLayout?:string,default:boolean,needsCompatibility?:boolean,codec?:string,copyAudio?:boolean}[]} tracks */
export function audioTrackOptions(tracks){
 const names=new Map()
 const options=tracks.map((track,i)=>{
  const tag=track.language?.trim()
  const language=tag&&tag!=='und'?(audioLanguageNames?.of(tag)||tag.toUpperCase()):''
  const title=track.title?.trim()
  const name=[language,title&&title.toLowerCase()!==language.toLowerCase()?title:''].filter(Boolean).join(' · ')||'Track '+(i+1)
  const layout=track.channelLayout?.replace(/\(.*\)$/,'')?.trim()
  const channels=track.channels===1?'Mono':track.channels===2?'Stereo':layout|| (track.channels?track.channels+' channels':'')
  const label=channels?name+' · '+channels:name
  names.set(label,(names.get(label)||0)+1)
  return {...track,label}
 })
 return options.map((track,i)=>names.get(track.label)>1?{...track,label:track.label+' · Track '+(i+1)}:track)
}

const subtitleLanguages={
 en:['en','English'],eng:['en','English'],english:['en','English'],
 da:['da','Danish'],dan:['da','Danish'],danish:['da','Danish'],
 fi:['fi','Finnish'],fin:['fi','Finnish'],finnish:['fi','Finnish'],
 no:['no','Norwegian'],nor:['no','Norwegian'],norwegian:['no','Norwegian'],
 sv:['sv','Swedish'],swe:['sv','Swedish'],swedish:['sv','Swedish'],
 fr:['fr','French'],fre:['fr','French'],fra:['fr','French'],french:['fr','French'],
 es:['es','Spanish'],spa:['es','Spanish'],spanish:['es','Spanish'],
 de:['de','German'],ger:['de','German'],deu:['de','German'],german:['de','German'],
 pt:['pt','Portuguese'],por:['pt','Portuguese'],portuguese:['pt','Portuguese'],
 it:['it','Italian'],ita:['it','Italian'],italian:['it','Italian'],
 nl:['nl','Dutch'],dut:['nl','Dutch'],nld:['nl','Dutch'],dutch:['nl','Dutch'],
 ja:['ja','Japanese'],jpn:['ja','Japanese'],japanese:['ja','Japanese'],
 ko:['ko','Korean'],kor:['ko','Korean'],korean:['ko','Korean'],
 zh:['zh','Chinese'],chi:['zh','Chinese'],zho:['zh','Chinese'],chinese:['zh','Chinese'],
 ar:['ar','Arabic'],ara:['ar','Arabic'],arabic:['ar','Arabic'],
 hi:['hi','Hindi'],hin:['hi','Hindi'],hindi:['hi','Hindi'],
 // YTS-style releases ship a track per language with 3-letter filenames. Without
 // these the chip fell back to the raw code ("gre", "cze", "nno", "ice"), which
 // is unreadable in a picker that can hold dozens of tracks.
 bg:['bg','Bulgarian'],bul:['bg','Bulgarian'],bulgarian:['bg','Bulgarian'],
 cs:['cs','Czech'],cze:['cs','Czech'],ces:['cs','Czech'],czech:['cs','Czech'],
 el:['el','Greek'],gre:['el','Greek'],ell:['el','Greek'],greek:['el','Greek'],
 et:['et','Estonian'],est:['et','Estonian'],estonian:['et','Estonian'],
 he:['he','Hebrew'],heb:['he','Hebrew'],hebrew:['he','Hebrew'],
 hr:['hr','Croatian'],hrv:['hr','Croatian'],croatian:['hr','Croatian'],
 hu:['hu','Hungarian'],hun:['hu','Hungarian'],hungarian:['hu','Hungarian'],
 is:['is','Icelandic'],ice:['is','Icelandic'],isl:['is','Icelandic'],icelandic:['is','Icelandic'],
 lt:['lt','Lithuanian'],lit:['lt','Lithuanian'],lithuanian:['lt','Lithuanian'],
 lv:['lv','Latvian'],lav:['lv','Latvian'],latvian:['lv','Latvian'],
 nb:['nb','Norwegian'],nno:['nb','Norwegian'],nn:['nb','Norwegian'],nob:['nb','Norwegian'],
 pl:['pl','Polish'],pol:['pl','Polish'],polish:['pl','Polish'],
 ro:['ro','Romanian'],rum:['ro','Romanian'],ron:['ro','Romanian'],romanian:['ro','Romanian'],
 ru:['ru','Russian'],rus:['ru','Russian'],russian:['ru','Russian'],
 sk:['sk','Slovak'],slo:['sk','Slovak'],slk:['sk','Slovak'],slovak:['sk','Slovak'],
 sl:['sl','Slovenian'],slv:['sl','Slovenian'],slovenian:['sl','Slovenian'],
 sr:['sr','Serbian'],srp:['sr','Serbian'],serbian:['sr','Serbian'],
 th:['th','Thai'],tha:['th','Thai'],thai:['th','Thai'],
 tr:['tr','Turkish'],tur:['tr','Turkish'],turkish:['tr','Turkish'],
 uk:['uk','Ukrainian'],ukr:['uk','Ukrainian'],ukrainian:['uk','Ukrainian'],
 vi:['vi','Vietnamese'],vie:['vi','Vietnamese'],vietnamese:['vi','Vietnamese'],
 id:['id','Indonesian'],ind:['id','Indonesian'],indonesian:['id','Indonesian'],
 ms:['ms','Malay'],may:['ms','Malay'],msa:['ms','Malay'],malay:['ms','Malay'],
 fa:['fa','Persian'],per:['fa','Persian'],fas:['fa','Persian'],persian:['fa','Persian'],
} 
/**
 * @param {string} name A subtitle filename without its .srt extension.
 */
function detectSubtitleLanguage(name){
 const tokens=name.toLowerCase().split(/[.\s_-]+/)
 for(let i=tokens.length-1;i>=0;i--){
  const lang=subtitleLanguages[tokens[i]]
  if(lang)return {language:lang[0],label:lang[1]}
 }
 return null
}

/**
 * Rank full features before sample clips. Prefer a native MP4 within each group.
 * Match subtitles to the selected file, including language-suffixed companions.
 * @param {{path:string,size:number,completed?:number}[]} files
 * @param {string} [requestedPath]
 */
export function findPlayback(files,requestedPath){
 const preview=/(?:^|[^a-z0-9])(?:samples?|trailers?|preview)(?:$|[^a-z0-9])/i
 const videos=files.filter(f=>/\.(mp4|mkv)$/i.test(f.path)&&f.size>0)
   .sort((a,b)=>{
     const sample=Number(preview.test(a.path))-Number(preview.test(b.path))
     const aNative=/\.mp4$/i.test(a.path),bNative=/\.mp4$/i.test(b.path)
     return sample||Number(bNative)-Number(aNative)||b.size-a.size||a.path.localeCompare(b.path)
   })
 const video=videos.find(file=>file.path===requestedPath)??videos[0]??null
 if(!video)return {video,subtitles:[],videos}
 const base=video.path.replace(/\.(mp4|mkv)$/i,'')
 const videoFile=base.split('/').pop()||base
 const videoDir=base.slice(0,base.length-videoFile.length)
 const subtitles=files.filter(f=>/\.(srt|vtt)$/i.test(f.path)&&f.size>0)
   .map(f=>{
     const stem=f.path.replace(/\.(srt|vtt)$/i,'')
     const file=stem.split('/').pop()||stem
     const directory=stem.slice(0,stem.length-file.length)
     const exact=stem.toLowerCase()===base.toLowerCase()
     const langSuffix=directory.toLowerCase()===videoDir.toLowerCase()&&file.toLowerCase().startsWith(videoFile.toLowerCase()+'.')
     const loose=directory.toLowerCase()===videoDir.toLowerCase()
     // A track in a Subs/ folder is a per-language companion, not a whole
     // release: it only belongs to this movie when its name is a language. A
     // stray "Scene.Notes.srt" next to the movie must not become a caption.
     const score=exact?4:langSuffix?3:loose?2:1
     // Recognize language codes (including ISO-639-2 aliases such as
     // dan/fin/nor/swe) and descriptive names in nested Subs/ folders.
     const recognized=detectSubtitleLanguage(file)
     const language=recognized?.language||'en'
     let label=recognized?.label||(exact?'Default':file.replace(/[._-]/g,' ').slice(0,48)||'Subtitles')
     return {...f,language,label,score}
   })
   // YTS releases ship the same language more than once: "Subs/European.por.srt"
   // and "Subs/Brazilian.por.srt" are both Portuguese, and "Subs/por.srt" can
   // be a third. Those collapse into one chip, which is what stops a 35-track
   // release from repeating "Portuguese" and burying English 28 tracks deep.
   //
   // The key includes rank: a movie's own companion subtitle and a subtitle in
   // another folder are different files that merely share a language, and the
   // player offers both. Collapsing on language alone silently dropped real
   // English subtitles behind a higher-ranked French one.
   .sort((a,b)=>b.score-a.score||a.path.localeCompare(b.path))
   .filter((sub,i,all)=>all.findIndex(s=>s.language===sub.language&&s.score===sub.score)===i)
 return {video,subtitles,videos}
}

/** @param {string} hash @param {string} path */
export function mediaURL(hash,path){
 return '/api/media/'+encodeURIComponent(hash)+'?path='+encodeURIComponent(path)
}

/**
 * Original file download. Distinct from mediaURL: that one serves the browser
 * player inline, while this one returns Content-Disposition: attachment so the
 * untouched MKV/MP4 with its subtitles lands on disk instead of being decoded.
 * @param {string} hash @param {string} path
 */
export function downloadURL(hash,path){
 return '/api/files/'+encodeURIComponent(hash)+'?path='+encodeURIComponent(path)
}

/**
 * Save the original media file, keeping its real filename instead of the
 * sanitized one the server supplies for the Content-Disposition header.
 * @param {string} hash @param {string} path @param {string} [name]
 */
export function saveMedia(hash,path,name){
 const link=document.createElement('a')
 link.href=downloadURL(hash,path)
 link.rel='noopener'
 if(name)link.download=name
 document.body.appendChild(link)
 link.click()
 link.remove()
}
