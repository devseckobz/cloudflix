import {test} from 'node:test'
import assert from 'node:assert/strict'
import {setTimeout as wait} from 'node:timers/promises'
import {onlineTitle,scheduleSearch} from '../src/lib/live-search.js'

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
