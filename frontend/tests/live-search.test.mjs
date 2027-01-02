import {test} from 'node:test'
import assert from 'node:assert/strict'
import {setTimeout as wait} from 'node:timers/promises'
import {onlineTitle,searchPath,scheduleSearch,findTitles,findSources,uniqueSources,rankSources,filterSources,playbackHint} from '../src/lib/live-search.js'

test('only movie titles go online, including non-Latin titles',()=>{
 for(const q of ['ab','...','magnet:?xt=urn:btih:123','https://example.com','a'.repeat(101)]){
  assert.equal(onlineTitle(q),'')
  assert.equal(findTitles(q,assert.fail,assert.fail),undefined)
 }
 assert.equal(onlineTitle('  Big  Buck Bunny '),'Big Buck Bunny')
 assert.equal(onlineTitle('千と千尋'),'千と千尋')
})

test('typing contacts only TMDB after debounce, picking one movie requests Knaben once with its original title',async()=>{
 const calls=[]
 const movie={title:'Example',year:'2023',originalTitle:'映画 & Movies'}
 const request=async(source,q,signal,original)=>{
  calls.push([source,q,original])
  return {results:[movie]}
 }
 const stop=findTitles('Exa',request,assert.fail)
 stop()
 const titles=await new Promise(resolve=>findTitles('Example',request,resolve))
 assert.deepEqual(calls,[['tmdb','Example',undefined]])
 await new Promise(resolve=>findSources(titles.results[0],request,resolve))
 assert.deepEqual(calls.at(1),['knaben','Example 2023','映画 & Movies'])
 assert.equal(calls.length,2)
})

test('original titles are encoded as a separate argument for source requests only',()=>{
 const query='I + You & Us?'
 const original='私とあなた & #1'
 const path=new URL(searchPath('knaben',query,original),'https://example.org/api/')
 assert.equal(path.pathname,'/api/search/knaben')
 assert.deepEqual([...path.searchParams],[['q',query],['original',original]])
 assert.equal(searchPath('tmdb','Movie',original),'search/tmdb?q=Movie')
 assert.equal(searchPath('knaben','Movie','https://private'),'search/knaben?q=Movie')
})

test('movies without years and duplicate original titles use just the selected title',async()=>{
 const movie={title:'Example',originalTitle:'Example'}
 const result=await new Promise(resolve=>findSources(movie,async(source,q,signal,original)=>[source,q,original],resolve))
 assert.deepEqual(result,['knaben','Example',undefined])
 assert.equal(findSources(undefined,assert.fail,assert.fail),undefined)
})

test('closing the source dialog aborts in-flight work and suppresses a late rejection',async()=>{
 const started=Promise.withResolvers()
 const pending=Promise.withResolvers()
 const delivered=[]
 const close=findSources({title:'Movie'},(source,q,signal)=>{
  started.resolve(signal)
  return pending.promise
 },value=>delivered.push(value))
 const signal=await started.promise
 close()
 assert.equal(signal.aborted,true)
 pending.reject(new Error('aborted'))
 await wait(0)
 assert.deepEqual(delivered,[])
})

test('a response still being parsed cannot replace a newer result',async()=>{
 const started=Promise.withResolvers()
 const pending=Promise.withResolvers()
 const delivered=[]
 const cancel=scheduleSearch('old','tmdb',()=>{
  started.resolve()
  return pending.promise
 },value=>delivered.push(value),0)
 await started.promise
 cancel()
 await new Promise(resolve=>scheduleSearch('new','tmdb',async()=>({results:['new']}),value=>{
  delivered.push(value)
  resolve()
 },0))
 pending.resolve({results:['old']})
 await wait(0)
 assert.deepEqual(delivered,[{results:['new']}])
})

test('disabled, stale and unavailable sources stay distinct from an empty success',async()=>{
 const run=request=>new Promise(resolve=>findSources({title:'Example'},request,resolve))
 for(const response of [{results:[]},{unconfigured:true},{results:['saved'],cachedAt:123,stale:true}]){
  assert.deepEqual(await run(async()=>response),response)
 }
 assert.deepEqual(await run(async()=>{throw new Error('unreachable')}),{error:true})
})

test('only usable magnets appear, once per hash, with the highest ranked duplicate',()=>{
 const low={hash:'abc',title:'Low',score:80,magnet:'magnet:?abc'}
 const high={...low,hash:'ABC',title:'High',score:95,provider:'Knaben'}
 for(const items of [[low,high],[high,low]]){
  assert.deepEqual(uniqueSources([...items,{},null,{hash:'def'},{magnet:'magnet:?ghi'}]),[{...high,hash:'abc'}])
 }
 assert.equal(high.hash,'ABC')
})

const releases=[
 {hash:'a',score:95,quality:'720p',seeders:'4',playback:'audio',size:200,published:100},
 {hash:'b',score:90,quality:'1080p',seeders:'100',playback:'direct',size:300,published:300},
 {hash:'c',score:88,quality:'4K',seeders:'0',playback:'remux',size:100,published:200},
 {hash:'d',score:30,seeders:'',playback:'unknown'}
]
const order=results=>results.map(hit=>hit.hash).join('')

test('quality and direct play preferences raise close matches while keeping poor matches below them',()=>{
 assert.equal(order(rankSources(releases,{preferredQuality:'auto',preferDirect:false})),'abcd')
 assert.equal(order(rankSources(releases,{preferredQuality:'4K',preferDirect:false})),'cabd')
 assert.equal(order(rankSources(releases,{preferredQuality:'auto',preferDirect:true})),'bacd')
 const poor={hash:'e',score:1,quality:'4K',playback:'direct'}
 assert.equal(order(rankSources([...releases,poor],{preferredQuality:'4K',preferDirect:true})),'cbade')
 assert.equal(order(releases),'abcd')
})

test('hide unseeded only hides known zero counts and quality filtering composes with it',()=>{
 assert.equal(order(filterSources(releases,'','best',true)),'abd')
 assert.equal(order(filterSources(releases,'4K','best',true)),'')
 assert.equal(order(filterSources(releases,'4K','best',false)),'c')
 assert.equal(order(filterSources(releases,'1080p','best',true)),'b')
})

test('all seven sort modes handle numeric values and put unknowns last without changing the original order',()=>{
 const expected={seeds:'bacd',newest:'bcad',quality:'cbad',playback:'bcad',small:'cabd',large:'bacd',best:'abcd'}
 for(const [mode,sequence] of Object.entries(expected)){
  assert.equal(order(filterSources(releases,'',mode)),sequence,mode)
 }
 assert.equal(order(filterSources([...releases].reverse(),'','seeds')),'bacd')
 assert.equal(order(releases),'abcd')
})

test('playback predictions are distinct and absent for unknown formats',()=>{
 const labels=['direct','remux','device','audio'].map(playbackHint)
 assert.equal(new Set(labels).size,4)
 assert.ok(labels.every(Boolean))
 assert.equal(playbackHint('unknown'),'')
 assert.equal(playbackHint(undefined),'')
})
