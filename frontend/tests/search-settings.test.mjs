import test from 'node:test'
import assert from 'node:assert/strict'
import {preferences,qualities,searchSettings,searchStatus} from '../src/lib/search-providers.ts'

const defaults={enabled:true,preferredQuality:'auto',preferDirect:true,hideUnseeded:true}
const config={...defaults,health:'unknown',cacheEntries:3}

test('loading search settings is read only and forwards the cancellation signal',async()=>{
 const {signal}=new AbortController()
 const calls=[]
 const loaded=await searchSettings(async(...args)=>{
  calls.push(args)
  return config
 },signal)
 assert.deepEqual(calls,[['search-providers','GET',undefined,signal]])
 assert.deepEqual(loaded,config)
})

test('each preference update posts all four preferences with no health or cache fields',async()=>{
 const {signal}=new AbortController()
 for(const change of [{enabled:false},{preferDirect:false},{hideUnseeded:false},...qualities.map(preferredQuality=>({preferredQuality}))]){
  const data=preferences(config,change)
  const calls=[]
  const saved=await searchSettings(async(...args)=>{
   calls.push(args)
   return {...config,...change}
  },signal,data)
  assert.deepEqual(calls,[['search-providers','POST',{...defaults,...change},signal]])
  assert.deepEqual(saved,{...config,...change})
 }
 assert.deepEqual(preferences(config,{}),defaults)
})

test('cache clearing is a separate command preserving non-default options',async()=>{
 const {signal}=new AbortController()
 const server={...config,enabled:false,preferredQuality:'720p',cacheEntries:0}
 const calls=[]
 const saved=await searchSettings(async(...args)=>{
  calls.push(args)
  return server
 },signal,{clearCache:true})
 assert.deepEqual(calls,[['search-providers','POST',{clearCache:true},signal]])
 assert.deepEqual(saved,server)
})

test('invalid settings do not silently enable external requests or discard preferences',async()=>{
 const {signal}=new AbortController()
 for(const bad of [null,{}, {enabled:true}, {...config,enabled:'true'}, {...config,preferredQuality:'8K'}, {...config,preferDirect:null}, {...config,hideUnseeded:1}]){
  await assert.rejects(searchSettings(async()=>bad,signal),/could not load search settings/)
 }
})

test('status reflects known service health and disabled takes priority',()=>{
 for(const [health,label] of Object.entries({unknown:'Ready',healthy:'Online',degraded:'Recent error',cooldown:'Paused'})){
  assert.equal(searchStatus({...config,health}),label)
  assert.equal(searchStatus({...config,health,enabled:false}),'Off')
 }
})
