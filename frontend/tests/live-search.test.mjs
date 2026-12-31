import {test} from 'node:test'
import assert from 'node:assert/strict'
import {setTimeout as wait} from 'node:timers/promises'
import {onlineTitle,scheduleSearch,findTitles,findSources,uniqueSources,filterSources} from '../src/lib/live-search.js'

const providers=[
 {id:'indexer',name:'Indexer',enabled:true},
 {id:'archive',name:'Internet Archive',enabled:true},
 {id:'managed',name:'Managed Prowlarr',enabled:false}
]

test('typing queries only TMDB and selecting a movie requests both catalogs with its year',async()=>{
 const calls=[]
 const request=async(source,query)=>{
  calls.push([source,query])
  return {results:[{title:'Sintel',year:'2010'}]}
 }
 assert.equal(findSources(undefined,providers,request,()=>{}),undefined)
 assert.equal(findTitles('Si',request,()=>{}),undefined)
 const matches=await new Promise(resolve=>findTitles('  Sint ',request,resolve))
 assert.deepEqual(calls,[['tmdb','Sint']])
 await new Promise(resolve=>findSources(matches.results[0],providers,request,resolve))
 assert.deepEqual(calls.slice(1),[['indexer','Sintel 2010'],['archive','Sintel 2010']])
})

test('closing the source dialog cancels both catalogs and ignores late matches',async()=>{
 const signals=[],results=[]
 const abort=findSources({title:'Movie'},providers,(_,q,signal)=>{
  signals.push(signal)
  return wait(20,{results:[q]})
 },(_,page)=>results.push(page))
 await wait(5)
 abort()
 await wait(30)
 assert.equal(signals.length,2)
 assert.ok(signals.every(s=>s.aborted))
 assert.deepEqual(results,[])
})

test('the source dialog excludes invalid matches and offers each torrent once',()=>{
 const hit={magnet:'magnet:?xt=urn:btih:example',hash:'example'}
 const hits=uniqueSources({archive:{results:[hit,{}]},indexer:{results:[hit]}},providers)
 assert.equal(hits.length,1)
 assert.equal(hits[0].magnet,hit.magnet)
})

test('selected movie searches custom and managed providers concurrently, never disabled ones',async()=>{
 const configured=['open','managed','custom-north'].map(id=>({id,enabled:true}))
 configured.push({id:'archive',enabled:false})
 const calls=[]
 let finish
 const first=await new Promise(resolve=>{
  finish=findSources({title:'Sintel',year:'2010'},configured,async id=>{
   calls.push(id)
   if(id==='custom-north')return {results:[]}
   return new Promise(()=>{})
  },resolve)
 })
 assert.deepEqual(calls,['open','managed','custom-north'])
 assert.equal(first,'custom-north')
 finish()
 assert.equal(findSources({title:'Test'},[],()=>assert.fail(),()=>assert.fail()),undefined)
})

test('dedupe keeps the highest scoring release and respects provider labels regardless of arrival order',()=>{
 const low={hash:'abc',magnet:'magnet:?xt=urn:btih:abc',score:40,seeders:'500'}
 const high={...low,hash:'ABC',score:95,provider:'Prowlarr · Example'}
 const archive={results:[low,{...low,score:75,hash:'b'}]}
 const indexer={results:[high]}
 const managed={results:[{...high,hash:'c'}]}
 const hits=uniqueSources({archive,indexer,managed},providers)
 assert.deepEqual(hits,uniqueSources({indexer,managed,archive},providers))
 assert.deepEqual(hits.map(hit=>hit.hash),['abc','b'])
 assert.equal(hits[0].provider,high.provider)
 assert.equal(hits[1].provider,'Internet Archive')
 assert.equal(hits[0].score,95)
})

test('quality filters and numeric sorting keep unknown values last and preserve the best match order',()=>{
 const hits=[{quality:'4K',hash:'a'},{quality:'720p',hash:'b',seeders:'2',size:125},{quality:'4K',hash:'c',seeders:'12',size:150}]
 const hashes=(q,sort)=>filterSources(hits,q,sort).map(hit=>hit.hash)
 assert.deepEqual(hashes('4K','best'),['a','c'])
 assert.deepEqual(hashes('','seeds'),['c','b','a'])
 assert.deepEqual(hashes('','small'),['b','c','a'])
 assert.deepEqual(hashes('','large'),['c','b','a'])
 assert.deepEqual(hashes('','best'),['a','b','c'])
 assert.deepEqual(hashes('1080p','seeds'),[])
})

test('only movie titles go online, including non-Latin titles',()=>{
 for(const q of ['ab','...','magnet:?xt=urn:btih:123','https://example.com','a'.repeat(101)])assert.equal(onlineTitle(q),'')
 assert.equal(onlineTitle('  Big  Buck Bunny '),'Big Buck Bunny')
 assert.equal(onlineTitle('千と千尋'),'千と千尋')
})

test('typing cancels queued searches and a late response cannot replace a newer one',async()=>{
 const observed=[]
 let complete
 let signal
 const cancel=scheduleSearch('Bun',['archive'],()=>assert.fail('stale search'),()=>{},0)
 cancel()
 const abort=scheduleSearch('Bunny',['tmdb'],(_,q,s)=>{
  signal=s
  return new Promise(resolve=>complete=resolve)
 },(_,result)=>observed.push(result),0)
 await wait(10)
 abort()
 assert.equal(signal.aborted,true)
 complete('stale')
 await wait(0)
 assert.deepEqual(observed,[])
})

test('one slow or failed source does not hold up the others',async()=>{
 const observed=[]
 let complete
 scheduleSearch('Bunny',['tmdb','archive','indexer'],async source=>{
  if(source==='archive')return new Promise(resolve=>complete=resolve)
  if(source==='indexer')throw new Error('unavailable')
  return {results:['Bunny']}
 },(name,result)=>observed.push([name,result]),0)
 await wait(10)
 assert.deepEqual(observed,[['tmdb',{results:['Bunny']}],['indexer',{error:true}]])
 complete({results:[]})
 await wait(0)
 assert.equal(observed.length,3)
})
