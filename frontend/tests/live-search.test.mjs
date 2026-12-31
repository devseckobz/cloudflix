import {test} from 'node:test'
import assert from 'node:assert/strict'
import {setTimeout as wait} from 'node:timers/promises'
import {onlineTitle,scheduleSearch,findTitles,findSources,uniqueSources} from '../src/lib/live-search.js'

test('typing queries only TMDB and selecting a movie requests both catalogs with its year',async()=>{
 const calls=[]
 const request=async(source,query)=>{
  calls.push([source,query])
  return {results:[{title:'Sintel',year:'2010'}]}
 }
 assert.equal(findSources(undefined,request,()=>{}),undefined)
 assert.equal(findTitles('Si',request,()=>{}),undefined)
 const matches=await new Promise(resolve=>findTitles('  Sint ',request,resolve))
 assert.deepEqual(calls,[['tmdb','Sint']])
 await new Promise(resolve=>findSources(matches.results[0],request,resolve))
 assert.deepEqual(calls.slice(1),[['indexer','Sintel 2010'],['archive','Sintel 2010']])
})

test('closing the source dialog cancels both catalogs and ignores late matches',async()=>{
 const signals=[],results=[]
 const abort=findSources({title:'Movie'},(_,q,signal)=>{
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
 const hits=uniqueSources({archive:{results:[hit,{}]},indexer:{results:[hit]}})
 assert.equal(hits.length,1)
 assert.equal(hits[0].magnet,hit.magnet)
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
