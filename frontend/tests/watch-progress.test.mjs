import {test} from 'node:test'
import assert from 'node:assert/strict'
import {createProgressWriter,loadMarkers,progressPosition,storeMarkers,withMarker} from '../src/lib/watch-progress.js'
import {createPoll} from '../src/lib/poll.js'

test('watching heartbeats skip pauses, seeking, teardown and natural completion',()=>{
 const movie={readyState:3,currentTime:42,paused:false,seeking:false,ended:false}
 assert.equal(progressPosition(movie,'tick'),42)
 assert.equal(progressPosition({...movie,readyState:0},'dismiss'),null)
 assert.equal(progressPosition({...movie,seeking:true},'tick'),null)
 const paused={...movie,paused:true}
 assert.equal(progressPosition(paused,'tick'),null)
 assert.equal(progressPosition(paused,'pause'),42)
 assert.equal(progressPosition({...paused,currentTime:17},'seeked'),17)
 assert.equal(progressPosition({...paused,currentTime:0},'seeked'),0)
 const ended={...paused,ended:true}
 assert.equal(progressPosition(ended,'pause'),null)
 assert.equal(progressPosition(ended,'tick'),null)
 assert.equal(progressPosition(ended,'ended'),0)
})

test('only the latest pending watch position follows an in-flight write',async()=>{
 const calls=[]
 let finish
 const slow=new Promise(resolve=>{finish=resolve})
 const post=createProgressWriter(async(hash,position)=>{
  calls.push([hash,position])
  if(calls.length===1)await slow
 })
 const saving=post('first',14)
 void post('first',19)
 void post('first',0)
 assert.deepEqual(calls,[['first',14]])
 finish()
 await saving
 assert.deepEqual(calls,[['first',14],['first',0]])
 await post('second',6)
 assert.deepEqual(calls.at(-1),['second',6])
})

test('the latest clear is sent even after a rejected progress request',async()=>{
 const calls=[]
 const post=createProgressWriter(async(hash,position)=>{
  calls.push(position)
  if(position>0)throw new Error('offline')
 })
 const saving=post('first',12)
 void post('first',0)
 await saving
 assert.deepEqual(calls,[12,0])
})

test('a paused seek is followed by an active heartbeat when playback resumes',async()=>{
 const states=[]
 const post=createProgressWriter(async(hash,position,paused)=>{states.push([position,paused])})
 await post('movie',10)
 await post('movie',11,true)
 await post('movie',31,true)
 await post('movie',31)
 assert.deepEqual(states,[[10,false],[11,true],[31,true],[31,false]])
})

test('per-movie positions follow recent playback and stay scoped to a signed-in session',()=>{
 const values=new Map()
 const storage={getItem:key=>values.get(key),setItem:(key,value)=>values.set(key,value),removeItem:key=>values.delete(key)}
 const a={hash:'a',path:'first.mp4',position:33,duration:90}
 const b={hash:'b',path:'second.mkv',position:44,duration:120}
 const first=withMarker([a],b)
 const latest=withMarker(first,{...a,position:57})
 assert.deepEqual(latest,[{...a,position:57},b])
 storeMarkers('session',latest,storage)
 assert.deepEqual(loadMarkers('session',storage),latest)
 assert.deepEqual(loadMarkers('newSession',storage),[])
 assert.deepEqual(withMarker(latest,{...a,position:0}),[b])
 assert.deepEqual(withMarker(latest,{...b,position:b.duration}),[latest[0]])
 storeMarkers('session',[],storage)
 assert.equal(values.size,0)
})

test('unavailable or malformed local storage cannot break playback',()=>{
 assert.deepEqual(loadMarkers('session',{getItem:()=>'{bad'}),[])
 assert.deepEqual(loadMarkers('session',{getItem:()=>'[{},null]'}),[])
 const unavailable=()=>{throw new Error('storage disabled')}
 assert.deepEqual(loadMarkers('session',{getItem:unavailable}),[])
 storeMarkers('session',[],{removeItem:unavailable})
})

test('quiet polls do not overlap and stale replies cannot finish a newer request',()=>{
 const poll=createPoll()
 const initial=poll.begin(true)
 assert.equal(poll.begin(true),undefined)
 const manual=poll.begin(false)
 assert.equal(initial.signal.aborted,true)
 assert.equal(initial.current(),false)
 initial.finish()
 assert.equal(manual.current(),true)
 assert.equal(poll.begin(true),undefined)
 manual.finish()
 const next=poll.begin(true)
 poll.cancel()
 assert.equal(next.signal.aborted,true)
 assert.equal(next.current(),false)
})

test('slow polls time out and release their slot for a new poll',async()=>{
 const poll=createPoll(5)
 const slow=poll.begin(true)
 await new Promise(resolve=>slow.signal.addEventListener('abort',resolve,{once:true}))
 slow.finish()
 const next=poll.begin(true)
 assert.equal(next.signal.aborted,false)
 next.finish()
})
