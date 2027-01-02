// Never forward pasted URLs or magnets to a search service.
export function onlineTitle(text){
 const query=text.trim().replace(/\s+/gu,' ')
 return [...query].length>=3 && [...query].length<=100 && /[\p{L}\p{N}]/u.test(query) && !/magnet:|:\/\//i.test(query)?query:''
}

export function searchPath(source,query,original){
 const params=new URLSearchParams({q:query})
 if(source==='knaben'&&original&&original.trim()&&!/magnet:|:\/\//i.test(original))params.set('original',original.trim())
 return 'search/'+source+'?'+params
}

export function findTitles(text,request,publish){
 const title=onlineTitle(text)
 if(title)return scheduleSearch(title,'tmdb',request,publish)
}

export function findSources(movie,request,publish){
 if(!movie)return
 const query=[movie.title,movie.year].filter(Boolean).join(' ')
 const original=movie.originalTitle!==movie.title?movie.originalTitle:undefined
 return scheduleSearch(query,'knaben',request,publish,0,original)
}

const playbackOrder={direct:4,remux:3,device:2,audio:1}
const qualityOrder={'4K':4,'1080p':3,'720p':2,'480p':1}
const playbackText={direct:'Direct play likely',remux:'Remux likely',device:'Device dependent',audio:'Audio conversion likely'}
export function playbackHint(type){
 return playbackText[type]||''
}

function seeds(hit){
 return hit.seeders==null||hit.seeders===''?-1:Number(hit.seeders)
}
function bestFirst(a,b){
 return (b.score??0)-(a.score??0)||seeds(b)-seeds(a)||a.hash.localeCompare(b.hash)
}

export function uniqueSources(results=[]){
 const seen=new Map()
 for(const hit of results){
  if(!hit?.hash||!hit.magnet)continue
  const hash=hit.hash.toLowerCase()
  const previous=seen.get(hash)
  if(!previous||bestFirst(hit,previous)<0)seen.set(hash,{...hit,hash})
 }
 return [...seen.values()].sort(bestFirst)
}

// Keep the server's relevance score primary. Preferences provide a small
// boost, so a poor match cannot win on playback or resolution alone.
export function rankSources(hits,{preferredQuality,preferDirect}){
 const relevance=hit=>{
  if(!(hit.score>0))return 0
  const quality=hit.quality===preferredQuality?10:0
  const direct=preferDirect?(hit.playback==='direct'?8:hit.playback==='remux'?4:0):0
  return hit.score+quality+direct
 }
 return [...hits].sort((a,b)=>relevance(b)-relevance(a)||bestFirst(a,b))
}

export function filterSources(hits,quality,sort,hideUnseeded=false){
 const results=hits.filter(hit=>(!quality||hit.quality===quality)&&(!hideUnseeded||String(hit.seeders)!=='0'))
 if(sort==='seeds')results.sort((a,b)=>seeds(b)-seeds(a))
 if(sort==='small')results.sort((a,b)=>(a.size||Infinity)-(b.size||Infinity))
 if(sort==='large')results.sort((a,b)=>(b.size||0)-(a.size||0))
 if(sort==='quality')results.sort((a,b)=>(qualityOrder[b.quality]??0)-(qualityOrder[a.quality]??0))
 if(sort==='playback')results.sort((a,b)=>(playbackOrder[b.playback]??0)-(playbackOrder[a.playback]??0))
 if(sort==='newest')results.sort((a,b)=>(b.published??0)-(a.published??0))
 return results
}

// A new query or closing the picker cancels queued and in-flight requests.
// Check the signal even after a response reaches the JSON parser.
export function scheduleSearch(query,source,request,publish,delay=220,original=undefined){
 const controller=new AbortController()
 const {signal}=controller
 const timer=setTimeout(async()=>{
  try{
   const page=await request(source,query,signal,original)
   if(!signal.aborted)publish(page)
  }catch{
   if(!signal.aborted)publish({error:true})
  }
 },delay)
 return ()=>{clearTimeout(timer);controller.abort()}
}
