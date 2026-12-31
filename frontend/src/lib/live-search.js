// Local filtering has no timer. Never forward pasted URLs or magnets to providers.
export function onlineTitle(text){
 const query=text.trim().replace(/\s+/gu,' ')
 return [...query].length>=3 && [...query].length<=100 && /[\p{L}\p{N}]/u.test(query) && !/magnet:|:\/\//i.test(query)?query:''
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
