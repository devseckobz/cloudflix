// Never forward pasted URLs or magnets to providers.
export function onlineTitle(text){
 const query=text.trim().replace(/\s+/gu,' ')
 return [...query].length>=3 && [...query].length<=100 && /[\p{L}\p{N}]/u.test(query) && !/magnet:|:\/\//i.test(query)?query:''
}

export function findTitles(text,request,publish){
 const title=onlineTitle(text)
 if(title)return scheduleSearch(title,['tmdb'],request,(_,page)=>publish(page))
}

export function findSources(movie,providers,request,publish){
 if(!movie)return
 const sources=providers.filter(provider=>provider.enabled).map(provider=>provider.id)
 if(!sources.length)return
 const query=[movie.title,movie.year].filter(Boolean).join(' ')
 return scheduleSearch(query,sources,request,publish,0)
}

// Use a deterministic order even when independent provider requests finish out of order.
function bestFirst(a,b){
 return (b.score??0)-(a.score??0)||Number(b.seeders??-1)-Number(a.seeders??-1)||a.hash.localeCompare(b.hash)
}

export function uniqueSources(pages,providers){
 const seen=new Map()
 for(const {id,name,enabled} of providers){
  if(!enabled)continue
  for(const hit of pages[id]?.results??[]){
   if(!hit.hash||!hit.magnet)continue
   const hash=hit.hash.toLowerCase()
   const previous=seen.get(hash)
   if(!previous||bestFirst(hit,previous)<0){
    seen.set(hash,{...hit,hash,provider:hit.provider||name})
   }
  }
 }
 return [...seen.values()].sort(bestFirst)
}

export function filterSources(hits,quality,sort){
 const results=hits.filter(hit=>!quality||hit.quality===quality)
 if(sort==='seeds')results.sort((a,b)=>Number(b.seeders??-1)-Number(a.seeders??-1))
 if(sort==='small')results.sort((a,b)=>(a.size||Infinity)-(b.size||Infinity))
 if(sort==='large')results.sort((a,b)=>(b.size||0)-(a.size||0))
 return results
}

// Each provider publishes independently. Check the signal even if a response
// has already reached the JSON parser by the time the next key is pressed.
export function scheduleSearch(query,sources,request,publish,delay=220){
 const controller=new AbortController()
 const {signal}=controller
 const timer=setTimeout(()=>{
  for(const source of sources){
   request(source,query,signal).then(page=>{
    if(!signal.aborted)publish(source,page)
   }).catch(()=>{
    if(!signal.aborted)publish(source,{error:true})
   })
  }
 },delay)
 return ()=>{
  clearTimeout(timer)
  controller.abort()
 }
}
