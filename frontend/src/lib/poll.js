// A quiet poll never overlaps a pending read. Foreground reads and mutations
// invalidate older responses, even if the network finishes after cancellation.
export function createPoll(timeout=12000){
 /** @type {AbortController|undefined} */
 let current
 /** @type {ReturnType<typeof setTimeout>|undefined} */
 let timer
 const cancel=()=>{
  clearTimeout(timer)
  current?.abort()
  current=undefined
 }
 return {
  cancel,
  begin(/** @type {boolean} */ quiet){
   if(quiet&&current)return
   cancel()
   const controller=new AbortController()
   current=controller
   timer=setTimeout(()=>controller.abort(),timeout)
   return {
    signal:controller.signal,
    current:()=>current===controller,
    finish(){
     if(current!==controller)return
     clearTimeout(timer)
     current=undefined
    }
   }
  }
 }
}
